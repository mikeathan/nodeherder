package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// notification builds a Notify body the way the lab camera sends it.
func notification(messages ...string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><env:Envelope xmlns:env="http://www.w3.org/2003/05/soap-envelope" xmlns:wsnt="http://docs.oasis-open.org/wsn/b-2" xmlns:tns1="http://www.onvif.org/ver10/topics" xmlns:tt="http://www.onvif.org/ver10/schema"><env:Body><wsnt:Notify>` +
		strings.Join(messages, "") + `</wsnt:Notify></env:Body></env:Envelope>`
}

func message(topic, operation, item, value string) string {
	return fmt.Sprintf(`<wsnt:NotificationMessage><wsnt:Topic Dialect="http://www.onvif.org/ver10/tev/topicExpression/ConcreteSet">%s</wsnt:Topic><wsnt:Message><tt:Message UtcTime="2020-01-01T00:00:00Z" PropertyOperation="%s"><tt:Source><tt:SimpleItem Name="Rule" Value="MyRule"/></tt:Source><tt:Data><tt:SimpleItem Name="%s" Value="%s"/></tt:Data></tt:Message></wsnt:Message></wsnt:NotificationMessage>`, topic, operation, item, value)
}

const (
	motionTopic = "tns1:RuleEngine/CellMotionDetector/Motion"
	personTopic = "tns1:RuleEngine/PeopleDetector/People"
)

func TestParseNotifyReadsKnownSignals(t *testing.T) {
	for name, test := range map[string]struct {
		message string
		want    string // kind and state, or the unknown item
	}{
		"motion":                 {message(motionTopic, "Changed", "IsMotion", "true"), "motion true"},
		"motion ended":           {message(motionTopic, "Changed", "IsMotion", "false"), "motion false"},
		"motion alarm":           {message("tns1:VideoSource/MotionAlarm", "Changed", "State", "1"), "motion true"},
		"person":                 {message(personTopic, "Changed", "IsPeople", "true"), "person true"},
		"person, older topic":    {message("tns1:RuleEngine/CellMotionDetector/People", "Changed", "IsPeople", "true"), "person true"},
		"first state is a state": {message(personTopic, "Initialized", "IsPeople", "true"), "person true"},
		"deleted property ended": {message(personTopic, "Deleted", "IsPeople", "true"), "person false"},
		"line crossing":          {message("tns1:RuleEngine/LineCrossDetector/LineCross", "Changed", "IsLineCross", "true"), "lineCross true"},
		"pet":                    {message("tns1:RuleEngine/TPSmartEventDetector/TPSmartEvent", "Changed", "IsPet", "true"), "pet true"},
		"vehicle":                {message("tns1:RuleEngine/TPSmartEventDetector/TPSmartEvent", "Changed", "IsVehicle", "true"), "vehicle true"},
		"intrusion":              {message("tns1:RuleEngine/CellMotionDetector/Intrusion", "Changed", "IsIntrusion", "true"), "intrusion true"},
		"tamper":                 {message("tns1:RuleEngine/CellMotionDetector/Tamper", "Changed", "IsTamper", "true"), "tamper true"},
		"unexplained item":       {message("tns1:RuleEngine/TPSmartEventDetector/TPSmartEvent", "Changed", "IsTPSmartEvent", "true"), "unknown RuleEngine/TPSmartEventDetector/TPSmartEvent IsTPSmartEvent"},
		"known item elsewhere":   {message("tns1:Device/Trigger", "Changed", "IsPeople", "true"), "unknown Device/Trigger IsPeople"},
		"unreadable value":       {message(personTopic, "Changed", "IsPeople", "maybe"), "unknown RuleEngine/PeopleDetector/People IsPeople"},
	} {
		signals, unknown, err := parseNotify([]byte(notification(test.message)))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := ""
		if len(signals) == 1 {
			got = fmt.Sprintf("%s %v", signals[0].Kind, signals[0].Active)
		} else if len(unknown) == 1 {
			got = "unknown " + unknown[0]
		}
		if got != test.want {
			t.Errorf("%s: got %q, want %q", name, got, test.want)
		}
	}
	signals, _, err := parseNotify([]byte(notification(message(motionTopic, "Changed", "IsMotion", "true"), message(personTopic, "Changed", "IsPeople", "true"))))
	if err != nil || len(signals) != 2 || signals[1].Rule != "MyRule" {
		t.Fatalf("both messages must be read: %+v %v", signals, err)
	}
	for _, body := range []string{"", "<broken", `<Envelope><Body><Other/></Body></Envelope>`} {
		if _, _, err := parseNotify([]byte(body)); err == nil {
			t.Errorf("accepted %q", body)
		}
	}
}

func TestNotifyHandlerAcceptsOnlyTheCamera(t *testing.T) {
	applied := 0
	handler := notifyHandler("secret", []string{"192.0.2.10"}, func([]cameraSignal, []string, time.Time) { applied++ })
	valid := notification(message(motionTopic, "Changed", "IsMotion", "true"))
	for name, test := range map[string]struct {
		method, path, from, contentType, body string
		want                                  int
	}{
		"valid":        {http.MethodPost, "/secret", "192.0.2.10:999", "application/soap+xml; charset=utf-8", valid, http.StatusOK},
		"other host":   {http.MethodPost, "/secret", "192.0.2.11:999", "application/soap+xml", valid, http.StatusNotFound},
		"wrong token":  {http.MethodPost, "/other", "192.0.2.10:999", "application/soap+xml", valid, http.StatusNotFound},
		"wrong method": {http.MethodGet, "/secret", "192.0.2.10:999", "application/soap+xml", "", http.StatusMethodNotAllowed},
		"not XML":      {http.MethodPost, "/secret", "192.0.2.10:999", "application/json", "{}", http.StatusUnsupportedMediaType},
		"too large":    {http.MethodPost, "/secret", "192.0.2.10:999", "text/xml", strings.Repeat(" ", maxNotificationSize+1), http.StatusRequestEntityTooLarge},
		"malformed":    {http.MethodPost, "/secret", "192.0.2.10:999", "text/xml", "<broken", http.StatusBadRequest},
	} {
		request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		request.RemoteAddr = test.from
		request.Header.Set("Content-Type", test.contentType)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != test.want {
			t.Errorf("%s: got %d, want %d", name, recorder.Code, test.want)
		}
	}
	if applied != 1 {
		t.Fatalf("applied %d notifications, want only the valid one", applied)
	}
}

// fakeCamera is an ONVIF camera with events and PTZ on the loopback address.
type fakeCamera struct {
	server *httptest.Server

	mu         sync.Mutex
	callback   string
	manager    string // subscription address to hand out; empty means its own
	faults     map[string]string
	calls      []string
	pan, tilt  float64
	stuck      bool // moves without reporting a new position
	presets    int
	noEvents   bool
	noPTZ      bool
	lastBodies map[string]string
}

func newFakeCamera(t *testing.T) *fakeCamera {
	t.Helper()
	camera := &fakeCamera{faults: map[string]string{}, lastBodies: map[string]string{}, presets: 1}
	camera.server = httptest.NewServer(http.HandlerFunc(camera.serve))
	t.Cleanup(camera.server.Close)
	return camera
}

func (c *fakeCamera) config(t *testing.T) Config {
	t.Helper()
	parsed, err := url.Parse(c.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatal(err)
	}
	return Config{CameraHost: "127.0.0.1", ONVIFPorts: []int{port}, User: "tester", Password: "test-only", PTZEnabled: true}
}

func (c *fakeCamera) serve(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	body := string(data)
	c.mu.Lock()
	defer c.mu.Unlock()
	reply := func(name, content string) {
		_, _ = fmt.Fprintf(w, `<env:Envelope xmlns:env="http://www.w3.org/2003/05/soap-envelope"><env:Body><%sResponse>%s</%sResponse></env:Body></env:Envelope>`, name, content, name)
	}
	for _, name := range []string{"GetCapabilities", "GetDeviceInformation", "GetEventProperties", "GetProfiles", "GetNodes", "GetStatus", "GetPresets",
		"SetPreset", "GotoPreset", "RemovePreset", "ContinuousMove", "Stop", "Unsubscribe", "Subscribe", "Renew"} {
		if !strings.Contains(body, ":"+name+" ") && !strings.Contains(body, ":"+name+">") && !strings.Contains(body, ":"+name+"/>") {
			continue
		}
		c.calls = append(c.calls, name)
		c.lastBodies[name] = body
		fault := c.faults[name]
		if name == "Subscribe" || name == "Renew" || name == "Unsubscribe" {
			for _, header := range []string{"Action", "MessageID", "ReplyTo", "To"} {
				if !strings.Contains(body, "<wsa:"+header+" ") {
					fault = "missing " + header
				}
			}
		}
		if fault != "" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprintf(w, `<env:Envelope xmlns:env="http://www.w3.org/2003/05/soap-envelope"><env:Body><env:Fault><env:Reason><env:Text xml:lang="en">%s</env:Text></env:Reason></env:Fault></env:Body></env:Envelope>`, fault)
			return
		}
		address := func(path string) string { return "<XAddr>" + c.server.URL + path + "</XAddr>" }
		switch name {
		case "GetCapabilities":
			content := ""
			if !c.noEvents {
				content += "<Events>" + address("/events") + "</Events>"
			}
			if !c.noPTZ {
				content += "<PTZ>" + address("/ptz") + "</PTZ>"
			}
			reply(name, "<Capabilities>"+content+"</Capabilities>")
		case "GetDeviceInformation":
			reply(name, "<Manufacturer>Fake</Manufacturer><Model>One</Model><FirmwareVersion>1</FirmwareVersion>")
		case "Subscribe":
			_, rest, _ := strings.Cut(body, "<wsa:Address xmlns:wsa=\"http://www.w3.org/2005/08/addressing\">")
			c.callback, _, _ = strings.Cut(rest, "<")
			manager := c.manager
			if manager == "" {
				manager = c.server.URL + "/subscription"
			}
			reply(name, "<SubscriptionReference><Address>"+manager+"</Address></SubscriptionReference><CurrentTime>2020-01-01T00:00:00Z</CurrentTime><TerminationTime>2020-01-01T00:05:00Z</TerminationTime>")
		case "Renew":
			reply(name, "<TerminationTime>2020-01-01T00:08:00Z</TerminationTime><CurrentTime>2020-01-01T00:04:00Z</CurrentTime>")
		case "GetProfiles":
			reply(name, `<Profiles token="video"/><Profiles token="main"><PTZConfiguration/></Profiles>`)
		case "GetNodes":
			reply(name, "<PTZNode><SupportedPTZSpaces><ContinuousPanTiltVelocitySpace><XRange><Min>-1</Min><Max>1</Max></XRange><YRange><Min>-1</Min><Max>1</Max></YRange></ContinuousPanTiltVelocitySpace></SupportedPTZSpaces><MaximumNumberOfPresets>2</MaximumNumberOfPresets></PTZNode>")
		case "GetStatus":
			reply(name, fmt.Sprintf(`<PTZStatus><Position><PanTilt x="%g" y="%g"/></Position></PTZStatus>`, c.pan, c.tilt))
		case "GetPresets":
			content := ""
			for i := range c.presets {
				content += fmt.Sprintf(`<Preset token="%d"><Name>View %d</Name><PTZPosition><PanTilt x="0.%d" y="0"/></PTZPosition></Preset>`, i+1, i+1, i)
			}
			reply(name, content)
		case "SetPreset":
			c.presets++
			reply(name, "")
		case "RemovePreset":
			c.presets--
			reply(name, "")
		case "ContinuousMove":
			if !c.stuck {
				c.pan += 0.5
			}
			reply(name, "")
		default:
			reply(name, "")
		}
		return
	}
	w.WriteHeader(http.StatusBadRequest)
}

func (c *fakeCamera) count(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	count := 0
	for _, call := range c.calls {
		if call == name {
			count++
		}
	}
	return count
}

func (c *fakeCamera) set(change func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	change()
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSubscriptionLifecycle(t *testing.T) {
	camera := newFakeCamera(t)
	cfg := camera.config(t)
	signals := newCameraSignals("", modeONVIF, defaultDetectorClasses)
	manager := newONVIFEventManager(func() Config { return cfg }, signals)
	manager.Start(context.Background())
	waitFor(t, "subscription", func() bool { return signals.Status(time.Now()).State == "waiting" })
	if signals.FindsMotion(time.Now()) {
		t.Fatal("a subscription alone must not replace local motion detection")
	}
	camera.mu.Lock()
	callback := camera.callback
	camera.mu.Unlock()
	if redactSecrets(callback) == callback {
		t.Fatal("the callback token must be redacted")
	}
	response, err := http.Post(callback, "application/soap+xml", strings.NewReader(notification(message(motionTopic, "Changed", "IsMotion", "true"))))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || !signals.FindsMotion(time.Now()) {
		t.Fatalf("got HTTP %d, status %+v", response.StatusCode, signals.Status(time.Now()))
	}
	camera.mu.Lock()
	body := camera.lastBodies["Subscribe"]
	camera.mu.Unlock()
	if !strings.Contains(body, "InitialTerminationTime>PT10M<") {
		t.Fatalf("got %s", body)
	}
	manager.Stop()
	if camera.count("Unsubscribe") != 1 || signals.FindsMotion(time.Now()) {
		t.Fatal("stopping must release the subscription and return to local detection")
	}
	if _, err := http.Post(callback, "text/xml", strings.NewReader("")); err == nil {
		t.Fatal("the listener is still open")
	}
}

func TestNoListenerWhenSignalsAreOff(t *testing.T) {
	camera := newFakeCamera(t)
	cfg := camera.config(t)
	manager := newONVIFEventManager(func() Config { return cfg }, newCameraSignals("", modePixel, nil))
	manager.Start(context.Background())
	manager.Stop()
	if len(camera.calls) != 0 {
		t.Fatalf("camera was contacted: %v", camera.calls)
	}
}

func TestSubscribeFailuresAreExplained(t *testing.T) {
	for name, test := range map[string]struct {
		prepare func(*fakeCamera)
		want    string
	}{
		"fault":         {func(c *fakeCamera) { c.faults["Subscribe"] = "too many subscribers" }, "too many subscribers"},
		"no events":     {func(c *fakeCamera) { c.noEvents = true }, "offers no ONVIF events"},
		"foreign host":  {func(c *fakeCamera) { c.manager = "http://192.0.2.1/subscription" }, "another host"},
		"odd addresses": {func(c *fakeCamera) { c.manager = "file:///etc/hosts" }, "invalid service address"},
	} {
		camera := newFakeCamera(t)
		test.prepare(camera)
		cfg := camera.config(t)
		manager := newONVIFEventManager(func() Config { return cfg }, newCameraSignals("", modeONVIF, nil))
		if err := manager.subscribe(context.Background()); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestRenewUsesTheGrantedTime(t *testing.T) {
	camera := newFakeCamera(t)
	subscription := &onvifSubscription{client: newONVIFClient("tester", "test-only"), address: camera.server.URL + "/subscription"}
	lease, err := subscription.renew(context.Background())
	if err != nil || lease != 4*time.Minute {
		t.Fatalf("got %s, %v", lease, err)
	}
	if renewAfter(lease) >= lease || renewAfter(time.Second) != minRenewInterval {
		t.Fatal("renewal must come before the end, but not constantly")
	}
	camera.set(func() { camera.faults["Renew"] = "unknown subscription" })
	if _, err := subscription.renew(context.Background()); err == nil {
		t.Fatal("a refused renewal must end the subscription")
	}
}

func TestListenerNeverOpensOnAllInterfaces(t *testing.T) {
	for _, address := range []string{"0.0.0.0:0", "[::]:0", ":0", "camera.example:80", "nonsense"} {
		if listener, err := listenForCamera(Config{ONVIFCallbackAddr: address}, "http://127.0.0.1/events"); err == nil {
			_ = listener.Close()
			t.Errorf("listening on %q", address)
		}
	}
}
