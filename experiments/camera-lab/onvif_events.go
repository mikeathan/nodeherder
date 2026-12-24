package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// The lease is short because ONVIF cannot list forgotten subscriptions and
	// cameras allow only a few; one left by a crash ends by itself.
	subscriptionLease   = 10 * time.Minute
	minRenewInterval    = 10 * time.Second
	firstRetry          = 5 * time.Second
	longestRetry        = 5 * time.Minute
	stableSubscription  = time.Minute
	unsubscribeTimeout  = 3 * time.Second
	maxNotificationSize = 256 << 10
	maxNotifications    = 4 // handled at the same time

	wsaAnonymous      = "http://www.w3.org/2005/08/addressing/anonymous"
	actionSubscribe   = "http://docs.oasis-open.org/wsn/bw-2/NotificationProducer/SubscribeRequest"
	actionRenew       = "http://docs.oasis-open.org/wsn/bw-2/SubscriptionManager/RenewRequest"
	actionUnsubscribe = "http://docs.oasis-open.org/wsn/bw-2/SubscriptionManager/UnsubscribeRequest"
)

// signalItems maps the data item of a notification to what it means. Cameras
// publish the same item under different topics, so the item decides.
var signalItems = map[string]signalKind{
	"IsMotion":    signalMotion,
	"IsPeople":    signalPerson,
	"IsPet":       signalPet,
	"IsVehicle":   signalVehicle,
	"IsLineCross": signalLineCross,
	"IsIntrusion": signalIntrusion,
	"IsTamper":    signalTamper,
}

// signalTopics are the topic families in which those items are accepted.
var signalTopics = []string{
	"RuleEngine/CellMotionDetector/", "RuleEngine/PeopleDetector/", "RuleEngine/TPSmartEventDetector/",
	"RuleEngine/TamperDetector/", "RuleEngine/LineCrossDetector/", "RuleEngine/IntrusionDetector/",
}

const motionAlarmTopic = "VideoSource/MotionAlarm" // carries State instead of a named item

type notificationItem struct {
	Name  string `xml:"Name,attr"`
	Value string `xml:"Value,attr"`
}

// parseNotify reads every message of a Notify request. Unknown items are
// returned by name for diagnostics and never change any state.
func parseNotify(body []byte) (signals []cameraSignal, unknown []string, err error) {
	var envelope struct {
		Body struct {
			Notify *struct {
				Messages []struct {
					Topic   string `xml:"Topic"`
					Message struct {
						Content struct {
							Operation string             `xml:"PropertyOperation,attr"`
							Source    []notificationItem `xml:"Source>SimpleItem"`
							Data      []notificationItem `xml:"Data>SimpleItem"`
						} `xml:"Message"`
					} `xml:"Message"`
				} `xml:"NotificationMessage"`
			} `xml:"Notify"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(body, &envelope); err != nil {
		return nil, nil, fmt.Errorf("parse notification: %w", err)
	}
	if envelope.Body.Notify == nil {
		return nil, nil, errors.New("not a notification")
	}
	for _, message := range envelope.Body.Notify.Messages {
		topic := plainTopic(message.Topic)
		content := message.Message.Content
		var rule string
		for _, item := range content.Source {
			if item.Name == "Rule" {
				rule = shorten(item.Value, 80)
			}
		}
		for _, item := range content.Data {
			kind, known := kindOf(topic, item.Name)
			active, valid := parseXMLBool(item.Value)
			if !known || !valid {
				unknown = append(unknown, shorten(topic+" "+item.Name, 120))
				continue
			}
			// A deleted property no longer holds, whatever its last value.
			active = active && content.Operation != "Deleted"
			signals = append(signals, cameraSignal{Kind: kind, Active: active, Topic: shorten(topic, 120), Rule: rule})
		}
	}
	return signals, unknown, nil
}

func kindOf(topic, item string) (signalKind, bool) {
	if topic == motionAlarmTopic {
		return signalMotion, item == "State"
	}
	if !slices.ContainsFunc(signalTopics, func(family string) bool { return strings.HasPrefix(topic, family) }) {
		return "", false
	}
	kind, known := signalItems[item]
	return kind, known
}

// plainTopic drops the namespace prefixes, which each camera chooses itself.
func plainTopic(topic string) string {
	parts := strings.Split(strings.TrimSpace(topic), "/")
	for i, part := range parts {
		if at := strings.LastIndex(part, ":"); at >= 0 {
			parts[i] = part[at+1:]
		}
	}
	return strings.Join(parts, "/")
}

func parseXMLBool(value string) (active, valid bool) {
	switch strings.TrimSpace(value) {
	case "true", "1":
		return true, true
	case "false", "0":
		return false, true
	}
	return false, false
}

func shorten(text string, limit int) string {
	text = strings.ToValidUTF8(text, "")
	if len(text) > limit {
		return strings.ToValidUTF8(text[:limit], "")
	}
	return text
}

// notifyHandler accepts notifications from the camera only. The path is a
// random token, because the camera cannot sign in.
func notifyHandler(token string, cameraIPs []string, apply func([]cameraSignal, []string, time.Time)) http.Handler {
	slots := make(chan struct{}, maxNotifications)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if !slices.Contains(cameraIPs, host) || subtle.ConstantTimeCompare([]byte(r.URL.Path), []byte("/"+token)) != 1 {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "xml") {
			http.Error(w, "unsupported content type", http.StatusUnsupportedMediaType)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxNotificationSize))
		if err != nil {
			http.Error(w, "unreadable notification", http.StatusRequestEntityTooLarge)
			return
		}
		signals, unknown, err := parseNotify(body)
		if err != nil {
			http.Error(w, "invalid notification", http.StatusBadRequest)
			return
		}
		apply(signals, unknown, time.Now())
		w.WriteHeader(http.StatusOK)
	})
}

// onvifEventManager keeps one push subscription to the camera while camera
// signals are in use, and passes what arrives to signals.
type onvifEventManager struct {
	config  func() Config
	signals *cameraSignals

	mu     sync.Mutex // guards the lifecycle
	parent context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

func newONVIFEventManager(config func() Config, signals *cameraSignals) *onvifEventManager {
	return &onvifEventManager{config: config, signals: signals}
}

// Start subscribes unless camera signals are off. The subscription ends with
// ctx or Stop.
func (m *onvifEventManager) Start(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.parent = ctx
	m.startLocked()
}

// Restart applies a changed mode. It does nothing before Start.
func (m *onvifEventManager) Restart() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
	m.startLocked()
}

// Stop releases the subscription and waits for it, for a bounded time.
func (m *onvifEventManager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
	m.parent = nil
}

func (m *onvifEventManager) startLocked() {
	if m.parent == nil || m.cancel != nil || m.signals.Mode() == modePixel {
		return
	}
	ctx, cancel := context.WithCancel(m.parent)
	done := make(chan struct{})
	m.cancel, m.done = cancel, done
	go func() {
		defer close(done)
		m.run(ctx)
	}()
}

func (m *onvifEventManager) stopLocked() {
	if m.cancel == nil {
		return
	}
	m.cancel()
	select {
	case <-m.done:
	case <-time.After(2 * unsubscribeTimeout):
		log.Printf("signals: subscription did not stop in time")
	}
	m.cancel, m.done = nil, nil
}

func (m *onvifEventManager) run(ctx context.Context) {
	wait := firstRetry
	for ctx.Err() == nil {
		started := time.Now()
		err := m.subscribe(ctx)
		if ctx.Err() != nil {
			break
		}
		reason := "subscription ended"
		if err != nil {
			reason = safeError(err)
		}
		m.signals.Disconnected(reason)
		if time.Since(started) > stableSubscription {
			wait = firstRetry
		}
		log.Printf("signals: %s (retry in %s)", redactSecrets(reason), wait)
		if !sleepContext(ctx, wait) {
			break
		}
		wait = min(2*wait, longestRetry)
	}
	m.signals.Disconnected("")
}

// subscribe runs one subscription until it fails or ctx ends.
func (m *onvifEventManager) subscribe(ctx context.Context) error {
	cfg := m.config()
	if !cfg.hasCredentials() {
		return errors.New("camera login missing")
	}
	client := newONVIFClient(cfg.User, cfg.Password)
	device, err := findONVIFDevice(ctx, client, cfg)
	if err != nil {
		return err
	}
	if device.events == "" {
		return errors.New("this camera offers no ONVIF events")
	}
	m.signals.SetCamera(device.identity, device.topics)

	listener, err := listenForCamera(cfg, device.events)
	if err != nil {
		return err
	}
	token, err := newCallbackToken()
	if err != nil {
		_ = listener.Close()
		return err
	}
	server := &http.Server{
		Handler:           notifyHandler(token, device.addresses, m.signals.Apply),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	subscription := &onvifSubscription{client: client}
	callback := "http://" + listener.Addr().String() + "/" + token
	lease, err := subscription.create(ctx, device, callback)
	if err != nil {
		return err
	}
	defer subscription.release()
	m.signals.Subscribed(time.Now().Add(lease))
	log.Printf("signals: subscribed to camera events for %s", lease.Round(time.Second))
	for sleepContext(ctx, renewAfter(lease)) {
		if lease, err = subscription.renew(ctx); err != nil {
			return err
		}
		m.signals.Renewed(time.Now().Add(lease))
	}
	return nil
}

func renewAfter(lease time.Duration) time.Duration {
	return max(lease*8/10, minRenewInterval)
}

type onvifDevice struct {
	endpoint  string
	events    string // address of the event service; empty when there is none
	ptz       string
	identity  string
	topics    []string
	addresses []string
}

// findONVIFDevice locates the camera's services. Addresses it names on another
// host are refused, since signed requests are sent there.
func findONVIFDevice(ctx context.Context, client *onvifClient, cfg Config) (onvifDevice, error) {
	addresses, err := net.DefaultResolver.LookupHost(ctx, cfg.CameraHost)
	if err != nil {
		return onvifDevice{}, errors.New("camera address cannot be resolved")
	}
	lastErr := errors.New("no ONVIF port configured")
	for _, port := range cfg.ONVIFPorts {
		scheme := "http"
		if port == 443 || port == 8443 {
			scheme = "https"
		}
		endpoint := fmt.Sprintf("%s://%s/onvif/device_service", scheme, hostWithPort(cfg.CameraHost, port))
		body, err := client.request(ctx, endpoint, "GetCapabilities", "", `<tds:GetCapabilities xmlns:tds="http://www.onvif.org/ver10/device/wsdl"><tds:Category>All</tds:Category></tds:GetCapabilities>`)
		if err != nil {
			lastErr = err
			continue
		}
		var capabilities struct {
			Events string `xml:"Body>GetCapabilitiesResponse>Capabilities>Events>XAddr"`
			PTZ    string `xml:"Body>GetCapabilitiesResponse>Capabilities>PTZ>XAddr"`
		}
		if err := xml.Unmarshal(body, &capabilities); err != nil {
			return onvifDevice{}, fmt.Errorf("parse GetCapabilities: %w", err)
		}
		device := onvifDevice{
			endpoint:  endpoint,
			events:    strings.TrimSpace(capabilities.Events),
			ptz:       strings.TrimSpace(capabilities.PTZ),
			addresses: addresses,
		}
		for _, address := range []string{device.events, device.ptz} {
			if address != "" {
				if err := device.checkAddress(ctx, address); err != nil {
					return onvifDevice{}, err
				}
			}
		}
		var info ONVIFResult
		if body, err := client.request(ctx, endpoint, "GetDeviceInformation", "", `<tds:GetDeviceInformation xmlns:tds="http://www.onvif.org/ver10/device/wsdl"/>`); err == nil {
			parseDeviceInformation(body, &info)
		}
		device.identity = strings.Join([]string{info.Manufacturer, info.Model, info.Firmware, cfg.CameraHost}, "|")
		if device.events != "" {
			if body, err := client.request(ctx, device.events, "GetEventProperties", "", `<tev:GetEventProperties xmlns:tev="http://www.onvif.org/ver10/events/wsdl"/>`); err == nil {
				device.topics = extractEventTopics(body)
			}
		}
		return device, nil
	}
	return onvifDevice{}, lastErr
}

// checkAddress accepts only addresses on the camera itself.
func (d onvifDevice) checkAddress(ctx context.Context, address string) error {
	parsed, err := url.Parse(address)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return errors.New("the camera returned an invalid service address")
	}
	hosts, err := net.DefaultResolver.LookupHost(ctx, parsed.Hostname())
	if err != nil || !slices.ContainsFunc(hosts, func(host string) bool { return slices.Contains(d.addresses, host) }) {
		return errors.New("the camera returned a service address on another host")
	}
	return nil
}

// request posts and turns HTTP and SOAP failures into errors.
func (c *onvifClient) request(ctx context.Context, endpoint, action, headers, body string) ([]byte, error) {
	response, status, err := c.post(ctx, endpoint, action, headers, body)
	name := action[strings.LastIndex(action, "/")+1:]
	switch {
	case err != nil:
		return nil, fmt.Errorf("%s failed: %w", name, err)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return nil, fmt.Errorf("%s: camera login refused", name)
	case isSOAPFault(response):
		return nil, fmt.Errorf("%s: %s", name, shorten(soapFaultSummary(response), 200))
	case status != http.StatusOK:
		return nil, fmt.Errorf("%s returned HTTP %d", name, status)
	}
	return response, nil
}

// listenForCamera opens the notification listener on the one local address that
// leads to the camera, never on all interfaces.
func listenForCamera(cfg Config, service string) (net.Listener, error) {
	address := cfg.ONVIFCallbackAddr
	if address == "" {
		parsed, err := url.Parse(service)
		if err != nil {
			return nil, err
		}
		// Connecting UDP sends nothing; it only selects the route.
		route, err := net.Dial("udp", net.JoinHostPort(parsed.Hostname(), "9"))
		if err != nil {
			return nil, errors.New("no network route to the camera")
		}
		local := route.LocalAddr().(*net.UDPAddr).IP.String()
		_ = route.Close()
		address = net.JoinHostPort(local, "0")
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("ONVIF_CALLBACK_ADDR: %w", err)
	}
	if ip := net.ParseIP(host); ip == nil || ip.IsUnspecified() {
		return nil, errors.New("ONVIF_CALLBACK_ADDR must name one local IP address")
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("cannot listen for the camera: %w", err)
	}
	return listener, nil
}

// newCallbackToken returns a secret path and registers it for redaction. It is
// short because some cameras limit the length of the callback address.
func newCallbackToken() (string, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	token := hex.EncodeToString(random)
	registerSecretValue(token)
	return token, nil
}

// onvifSubscription is one WS-BaseNotification subscription.
type onvifSubscription struct {
	client  *onvifClient
	address string
}

func (s *onvifSubscription) create(ctx context.Context, device onvifDevice, callback string) (time.Duration, error) {
	body, err := s.client.request(ctx, device.events, actionSubscribe, addressing(device.events, actionSubscribe),
		`<wsnt:Subscribe xmlns:wsnt="http://docs.oasis-open.org/wsn/b-2"><wsnt:ConsumerReference><wsa:Address xmlns:wsa="http://www.w3.org/2005/08/addressing">`+xmlEscape(callback)+
			`</wsa:Address></wsnt:ConsumerReference><wsnt:InitialTerminationTime>`+xmlDuration(subscriptionLease)+`</wsnt:InitialTerminationTime></wsnt:Subscribe>`)
	if err != nil {
		return 0, err
	}
	var response struct {
		Address string `xml:"Body>SubscribeResponse>SubscriptionReference>Address"`
	}
	if err := xml.Unmarshal(body, &response); err != nil {
		return 0, fmt.Errorf("parse SubscribeResponse: %w", err)
	}
	address := strings.TrimSpace(response.Address)
	if err := device.checkAddress(ctx, address); err != nil {
		return 0, err
	}
	s.address = address
	return leaseFrom(body, "SubscribeResponse"), nil
}

func (s *onvifSubscription) renew(ctx context.Context) (time.Duration, error) {
	body, err := s.client.request(ctx, s.address, actionRenew, addressing(s.address, actionRenew),
		`<wsnt:Renew xmlns:wsnt="http://docs.oasis-open.org/wsn/b-2"><wsnt:TerminationTime>`+xmlDuration(subscriptionLease)+`</wsnt:TerminationTime></wsnt:Renew>`)
	if err != nil {
		return 0, err
	}
	return leaseFrom(body, "RenewResponse"), nil
}

// release unsubscribes. It has its own deadline because it also runs when the
// lab is stopping.
func (s *onvifSubscription) release() {
	ctx, cancel := context.WithTimeout(context.Background(), unsubscribeTimeout)
	defer cancel()
	if _, err := s.client.request(ctx, s.address, actionUnsubscribe, addressing(s.address, actionUnsubscribe),
		`<wsnt:Unsubscribe xmlns:wsnt="http://docs.oasis-open.org/wsn/b-2"/>`); err != nil {
		log.Printf("signals: unsubscribe failed, it ends by itself: %s", redactSecrets(safeError(err)))
	}
}

// addressing returns the WS-Addressing headers; the lab camera was tested with
// exactly this set.
func addressing(to, action string) string {
	id := make([]byte, 16)
	_, _ = rand.Read(id) // never fails, and only has to differ
	return `<wsa:Action xmlns:wsa="http://www.w3.org/2005/08/addressing">` + action + `</wsa:Action>` +
		`<wsa:MessageID xmlns:wsa="http://www.w3.org/2005/08/addressing">` + fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]) + `</wsa:MessageID>` +
		`<wsa:ReplyTo xmlns:wsa="http://www.w3.org/2005/08/addressing"><wsa:Address>` + wsaAnonymous + `</wsa:Address></wsa:ReplyTo>` +
		`<wsa:To xmlns:wsa="http://www.w3.org/2005/08/addressing">` + xmlEscape(to) + `</wsa:To>`
}

func xmlDuration(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("PT%dM", int(d.Minutes()))
	}
	return fmt.Sprintf("PT%dS", int(d.Seconds()))
}

// leaseFrom returns how long the camera granted. Both times come from the
// camera, so its clock does not have to be right.
func leaseFrom(body []byte, response string) time.Duration {
	var current, end time.Time
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	inside := false
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local == response {
			inside = true
		}
		if !inside || (start.Name.Local != "CurrentTime" && start.Name.Local != "TerminationTime") {
			continue
		}
		var text string
		if decoder.DecodeElement(&text, &start) != nil {
			break
		}
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(text))
		if err != nil {
			continue
		}
		if start.Name.Local == "CurrentTime" {
			current = at
		} else {
			end = at
		}
	}
	if current.IsZero() || !end.After(current) {
		return subscriptionLease
	}
	return min(end.Sub(current), subscriptionLease)
}
