package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type ONVIFResult struct {
	Endpoint      string         `json:"endpoint,omitempty"`
	Reachable     bool           `json:"reachable"`
	Authenticated bool           `json:"authenticated"`
	Manufacturer  string         `json:"manufacturer,omitempty"`
	Model         string         `json:"model,omitempty"`
	Firmware      string         `json:"firmware,omitempty"`
	Profiles      []ONVIFProfile `json:"profiles,omitempty"`
	Events        ONVIFEvents    `json:"events"`
	Error         string         `json:"error,omitempty"`
}

type ONVIFEvents struct {
	ServiceURL  string   `json:"serviceUrl,omitempty"`
	Reachable   bool     `json:"reachable"`
	Supported   bool     `json:"supported"`
	MotionTopic string   `json:"motionTopic,omitempty"`
	Topics      []string `json:"topics,omitempty"`
	Error       string   `json:"error,omitempty"`
}

type ONVIFProfile struct {
	Token         string `json:"token"`
	Name          string `json:"name,omitempty"`
	Encoding      string `json:"encoding,omitempty"`
	Width         int    `json:"width,omitempty"`
	Height        int    `json:"height,omitempty"`
	FrameRate     int    `json:"frameRateLimit,omitempty"`
	SnapshotURI   string `json:"snapshotUri,omitempty"`
	StreamURI     string `json:"streamUri,omitempty"`
	SnapshotError string `json:"snapshotError,omitempty"`
	StreamError   string `json:"streamError,omitempty"`
}

type onvifClient struct {
	user     string
	password string
	http     *http.Client
}

func newONVIFClient(user, password string) *onvifClient {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // LAN cameras use self-signed certificates.
		// Cameras drop idle connections without notice, which would fail the next request.
		DisableKeepAlives: true,
	}
	return &onvifClient{
		user:     user,
		password: password,
		http:     &http.Client{Timeout: 6 * time.Second, Transport: transport},
	}
}

func (c *onvifClient) probe(host string, ports []int) ONVIFResult {
	var last ONVIFResult
	for _, port := range ports {
		scheme := "http"
		if port == 443 || port == 8443 {
			scheme = "https"
		}
		endpoint := fmt.Sprintf("%s://%s/onvif/device_service", scheme, hostWithPort(host, port))
		result := c.probeEndpoint(endpoint)
		if result.Reachable || result.Authenticated {
			return result
		}
		last = result
	}
	return last
}

func (c *onvifClient) probeEndpoint(endpoint string) ONVIFResult {
	result := ONVIFResult{Endpoint: sanitizeURI(endpoint)}
	body, status, err := c.call(endpoint, "GetDeviceInformation", `<tds:GetDeviceInformation xmlns:tds="http://www.onvif.org/ver10/device/wsdl"/>`)
	if err != nil {
		result.Error = "unreachable: " + err.Error()
		return result
	}
	result.Reachable = true

	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		result.Error = "authentication failed"
		return result
	}
	if status != http.StatusOK {
		result.Error = fmt.Sprintf("device information returned HTTP %d", status)
		return result
	}
	if isSOAPFault(body) {
		result.Error = "GetDeviceInformation failed: " + soapFaultSummary(body)
		return result
	}
	if c.user != "" && c.password != "" {
		result.Authenticated = true
	}
	parseDeviceInformation(body, &result)

	profilesBody, status, err := c.call(endpoint, "GetProfiles", `<trt:GetProfiles xmlns:trt="http://www.onvif.org/ver10/media/wsdl"/>`)
	if err != nil {
		result.Error = "GetProfiles failed: " + err.Error()
		return result
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		result.Authenticated = false
		result.Error = "authentication failed"
		return result
	}
	if status != http.StatusOK || isSOAPFault(profilesBody) {
		result.Error = "GetProfiles failed: " + soapFaultSummary(profilesBody)
		return result
	}
	profiles := parseProfiles(profilesBody)
	for i := range profiles {
		token := xmlEscape(profiles[i].Token)
		if snapshot, err := c.getSnapshotURI(endpoint, token); err != nil {
			profiles[i].SnapshotError = err.Error()
		} else {
			profiles[i].SnapshotURI = sanitizeURI(snapshot)
		}
		if stream, err := c.getStreamURI(endpoint, token); err != nil {
			profiles[i].StreamError = err.Error()
		} else {
			profiles[i].StreamURI = sanitizeURI(stream)
		}
	}
	result.Profiles = profiles
	result.Events = c.probeEvents(endpoint)
	return result
}

func (c *onvifClient) probeEvents(deviceEndpoint string) ONVIFEvents {
	var events ONVIFEvents
	body, status, err := c.call(deviceEndpoint, "GetCapabilities", `<tds:GetCapabilities xmlns:tds="http://www.onvif.org/ver10/device/wsdl"><tds:Category>All</tds:Category></tds:GetCapabilities>`)
	if err != nil {
		events.Error = "GetCapabilities failed: " + safeError(err)
		return events
	}
	if status != http.StatusOK || isSOAPFault(body) {
		events.Error = "GetCapabilities failed: " + soapFaultSummary(body)
		return events
	}
	var caps struct {
		Body struct {
			Response struct {
				Capabilities struct {
					Events struct {
						XAddr string `xml:"XAddr"`
					} `xml:"Events"`
				} `xml:"Capabilities"`
			} `xml:"GetCapabilitiesResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(body, &caps); err != nil {
		events.Error = "parse GetCapabilities: " + err.Error()
		return events
	}
	xaddr := strings.TrimSpace(caps.Body.Response.Capabilities.Events.XAddr)
	if xaddr == "" {
		events.Error = "camera advertises no ONVIF Events service"
		return events
	}
	events.ServiceURL = sanitizeURI(xaddr)
	eventBody, status, err := c.call(xaddr, "GetEventProperties", `<tev:GetEventProperties xmlns:tev="http://www.onvif.org/ver10/events/wsdl"/>`)
	if err != nil {
		events.Error = "GetEventProperties failed: " + safeError(err)
		return events
	}
	events.Reachable = true
	if status != http.StatusOK || isSOAPFault(eventBody) {
		events.Error = "GetEventProperties failed: " + soapFaultSummary(eventBody)
		return events
	}
	events.Topics = extractEventTopics(eventBody)
	events.Supported = len(events.Topics) > 0
	for _, topic := range events.Topics {
		if strings.Contains(strings.ToLower(topic), "motion") {
			events.MotionTopic = topic
			if strings.Contains(strings.ToLower(topic), "cellmotion") {
				break
			}
		}
	}
	return events
}

func extractEventTopics(body []byte) []string {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	var stack []string
	inTopicSet := false
	var topics []string
	seen := map[string]bool{}
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch t := token.(type) {
		case xml.StartElement:
			if t.Name.Local == "TopicSet" {
				inTopicSet = true
				stack = stack[:0]
				continue
			}
			if !inTopicSet {
				continue
			}
			stack = append(stack, t.Name.Local)
			path := strings.Join(stack, "/")
			if path != "" && !seen[path] && len(topics) < 150 {
				seen[path] = true
				topics = append(topics, path)
			}
		case xml.EndElement:
			if !inTopicSet {
				continue
			}
			if t.Name.Local == "TopicSet" {
				inTopicSet = false
				continue
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return topics
}

func safeError(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return fmt.Sprintf("%s %s: %v", urlErr.Op, sanitizeURI(urlErr.URL), urlErr.Err)
	}
	return err.Error()
}

func (c *onvifClient) getSnapshotURI(endpoint, token string) (string, error) {
	body := `<trt:GetSnapshotUri xmlns:trt="http://www.onvif.org/ver10/media/wsdl"><trt:ProfileToken>` + token + `</trt:ProfileToken></trt:GetSnapshotUri>`
	response, status, err := c.call(endpoint, "GetSnapshotUri", body)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK || isSOAPFault(response) {
		return "", errors.New("GetSnapshotUri failed: " + soapFaultSummary(response))
	}
	var parsed struct {
		Body struct {
			Response struct {
				MediaUri struct {
					Uri string `xml:"Uri"`
				} `xml:"MediaUri"`
			} `xml:"GetSnapshotUriResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(response, &parsed); err != nil {
		return "", fmt.Errorf("parse GetSnapshotUri response: %w", err)
	}
	if parsed.Body.Response.MediaUri.Uri == "" {
		return "", errors.New("empty snapshot URI")
	}
	return parsed.Body.Response.MediaUri.Uri, nil
}

func (c *onvifClient) getStreamURI(endpoint, token string) (string, error) {
	body := `<trt:GetStreamUri xmlns:trt="http://www.onvif.org/ver10/media/wsdl" xmlns:tt="http://www.onvif.org/ver10/schema">` +
		`<trt:StreamSetup><tt:Stream>RTP-Unicast</tt:Stream><tt:Transport><tt:Protocol>RTSP</tt:Protocol></tt:Transport></trt:StreamSetup>` +
		`<trt:ProfileToken>` + token + `</trt:ProfileToken></trt:GetStreamUri>`
	response, status, err := c.call(endpoint, "GetStreamUri", body)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK || isSOAPFault(response) {
		return "", errors.New("GetStreamUri failed: " + soapFaultSummary(response))
	}
	var parsed struct {
		Body struct {
			Response struct {
				MediaUri struct {
					Uri string `xml:"Uri"`
				} `xml:"MediaUri"`
			} `xml:"GetStreamUriResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(response, &parsed); err != nil {
		return "", fmt.Errorf("parse GetStreamUri response: %w", err)
	}
	if parsed.Body.Response.MediaUri.Uri == "" {
		return "", errors.New("empty stream URI")
	}
	return parsed.Body.Response.MediaUri.Uri, nil
}

func (c *onvifClient) call(endpoint, action, actionBody string) ([]byte, int, error) {
	return c.post(context.Background(), endpoint, action, "", actionBody)
}

// post sends one signed SOAP request. extraHeaders goes into the SOAP header
// unchanged, so callers must escape it.
func (c *onvifClient) post(ctx context.Context, endpoint, action, extraHeaders, actionBody string) ([]byte, int, error) {
	header := "<s:Header>" + extraHeaders
	if c.user != "" && c.password != "" {
		nonce := make([]byte, 16)
		if _, err := rand.Read(nonce); err != nil {
			return nil, 0, err
		}
		created := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		digestInput := append(append(append([]byte{}, nonce...), []byte(created)...), []byte(c.password)...)
		digest := sha1.Sum(digestInput)
		header += `<wsse:Security s:mustUnderstand="1" xmlns:wsse="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd" xmlns:wsu="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd">` +
			`<wsse:UsernameToken><wsse:Username>` + xmlEscape(c.user) + `</wsse:Username>` +
			`<wsse:Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">` + base64.StdEncoding.EncodeToString(digest[:]) + `</wsse:Password>` +
			`<wsse:Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">` + base64.StdEncoding.EncodeToString(nonce) + `</wsse:Nonce>` +
			`<wsu:Created>` + created + `</wsu:Created></wsse:UsernameToken></wsse:Security>`
	}
	envelope := `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tds="http://www.onvif.org/ver10/device/wsdl" xmlns:trt="http://www.onvif.org/ver10/media/wsdl" xmlns:tt="http://www.onvif.org/ver10/schema">` +
		header + `</s:Header><s:Body>` + actionBody + `</s:Body></s:Envelope>`

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(envelope))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", `application/soap+xml; charset=utf-8`)
	req.Header.Set("SOAPAction", action)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func parseDeviceInformation(body []byte, result *ONVIFResult) {
	var parsed struct {
		Body struct {
			Response struct {
				Manufacturer    string `xml:"Manufacturer"`
				Model           string `xml:"Model"`
				FirmwareVersion string `xml:"FirmwareVersion"`
			} `xml:"GetDeviceInformationResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(body, &parsed); err != nil {
		return
	}
	result.Manufacturer = strings.TrimSpace(parsed.Body.Response.Manufacturer)
	result.Model = strings.TrimSpace(parsed.Body.Response.Model)
	result.Firmware = strings.TrimSpace(parsed.Body.Response.FirmwareVersion)
}

func parseProfiles(body []byte) []ONVIFProfile {
	var parsed struct {
		Body struct {
			Response struct {
				Profiles []struct {
					Token                     string `xml:"token,attr"`
					Name                      string `xml:"Name"`
					VideoEncoderConfiguration struct {
						Encoding   string `xml:"Encoding"`
						Resolution struct {
							Width  int `xml:"Width"`
							Height int `xml:"Height"`
						} `xml:"Resolution"`
						RateControl struct {
							FrameRateLimit int `xml:"FrameRateLimit"`
						} `xml:"RateControl"`
					} `xml:"VideoEncoderConfiguration"`
				} `xml:"Profiles"`
			} `xml:"GetProfilesResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(body, &parsed); err != nil {
		return nil
	}
	profiles := make([]ONVIFProfile, 0, len(parsed.Body.Response.Profiles))
	for _, profile := range parsed.Body.Response.Profiles {
		profiles = append(profiles, ONVIFProfile{
			Token:     strings.TrimSpace(profile.Token),
			Name:      strings.TrimSpace(profile.Name),
			Encoding:  strings.TrimSpace(profile.VideoEncoderConfiguration.Encoding),
			Width:     profile.VideoEncoderConfiguration.Resolution.Width,
			Height:    profile.VideoEncoderConfiguration.Resolution.Height,
			FrameRate: profile.VideoEncoderConfiguration.RateControl.FrameRateLimit,
		})
	}
	return profiles
}

func isSOAPFault(body []byte) bool {
	return bytes.Contains(body, []byte("Fault>"))
}

// soapFaultSummary returns the reason text of a SOAP 1.1 or 1.2 fault, whatever
// namespace prefix the camera uses.
func soapFaultSummary(body []byte) string {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	for {
		token, err := decoder.Token()
		if err != nil {
			return "SOAP fault"
		}
		start, ok := token.(xml.StartElement)
		if !ok || (start.Name.Local != "Text" && start.Name.Local != "faultstring") {
			continue
		}
		var text string
		if decoder.DecodeElement(&text, &start) == nil && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
}

func xmlEscape(value string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(value))
	return buf.String()
}

func hostWithPort(host string, port int) string {
	return fmt.Sprintf("%s:%d", host, port)
}

func sanitizeURI(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "(invalid uri)"
	}
	parsed.User = nil
	return parsed.String()
}

func fetchSnapshot(client *onvifClient, snapshotURI string) ([]byte, string, error) {
	if snapshotURI == "" {
		return nil, "", errors.New("no snapshot URI")
	}
	do := func(auth string) (*http.Response, error) {
		req, err := http.NewRequest(http.MethodGet, snapshotURI, nil)
		if err != nil {
			return nil, err
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		return client.http.Do(req)
	}
	resp, err := do("")
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		auth := authHeader(resp.Header, http.MethodGet, snapshotURI, client.user, client.password)
		resp.Body.Close()
		if auth == "" {
			return nil, "", errors.New("snapshot authentication required")
		}
		resp, err = do(auth)
		if err != nil {
			return nil, "", err
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("snapshot returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	if err != nil {
		return nil, "", err
	}
	contentType := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(strings.ToLower(contentType), "image/") {
		contentType = http.DetectContentType(data)
	}
	if !strings.HasPrefix(strings.ToLower(contentType), "image/") {
		return nil, "", fmt.Errorf("snapshot response is not an image (%s)", contentType)
	}
	return data, contentType, nil
}
