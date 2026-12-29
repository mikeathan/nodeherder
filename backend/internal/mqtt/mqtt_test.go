package mqtt_test

import (
	"crypto/tls"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"node-herder/internal/mqtt"
	"node-herder/mocks"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	mqttlib "github.com/eclipse/paho.mqtt.golang"
)

func StartMqttNodeClient(cfg mqtt.MqttConfig, topic string, message string, nEvents int) {

	// some fake external device mqqtclient
	var opts = mqttlib.NewClientOptions()
	opts.AddBroker(cfg.Broker)
	opts.Username = cfg.Username
	opts.Password = cfg.Password
	opts.SetDefaultPublishHandler(messagePubHandler)
	opts.OnConnectionLost = connectLostHandler
	opts.OnConnect = connectHandler

	var client = mqttlib.NewClient(opts)
	var token = client.Connect()
	token.Wait()
	if token.Error() != nil {
		panic(token.Error())
	}

	//
	var t = fmt.Sprintf("zigbee2mqtt/%s", topic)
	var closeChan = make(chan bool)

	go publishFunc(closeChan, client, t, message, nEvents)

	<-closeChan
	fmt.Printf("Device Shutdown \n")
}

var messagePubHandler mqttlib.MessageHandler = func(client mqttlib.Client, msg mqttlib.Message) {
	fmt.Printf("Device Message = Topic: %s, Payload: %s\n", msg.Topic(), msg.Payload())
}

var connectHandler mqttlib.OnConnectHandler = func(client mqttlib.Client) {
	fmt.Println("Device Connected")
}

var connectLostHandler mqttlib.ConnectionLostHandler = func(client mqttlib.Client, err error) {
	fmt.Printf("Device Connection lost: %v", err)
}

func publishFunc(closeChan chan bool, client mqttlib.Client, topic string, message string, numOfEvents int) {

	for i := 1; i <= numOfEvents; i++ {
		var token = client.Publish(topic, 2, false, message)
		token.Wait()
		if token.Error() != nil {
			panic(token.Error())
		}

		fmt.Printf("Device publish: %s \n", message)

		time.Sleep(2 * time.Second)
	}

	closeChan <- true

}

// testAuthority is the MQTT handler's device allow-list in tests. Production uses the
// controller store; this keeps filtering tests independent of a database.
type testAuthority struct {
	mu    sync.RWMutex
	names map[string]struct{}
}

func newTestAuthority() *testAuthority {
	return &testAuthority{names: map[string]struct{}{}}
}

func (a *testAuthority) IsKnownTopic(name string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	_, known := a.names[name]
	return known
}

func (a *testAuthority) add(name string) {
	a.mu.Lock()
	a.names[name] = struct{}{}
	a.mu.Unlock()
}

func (a *testAuthority) remove(name string) {
	a.mu.Lock()
	delete(a.names, name)
	a.mu.Unlock()
}

func newFakeMqttService(t *testing.T) (mqtt.MqttClient, *mocks.FakePahoClient, *testAuthority) {
	t.Helper()
	var paho *mocks.FakePahoClient
	authority := newTestAuthority()
	client := mqtt.NewMqttClient(
		mqtt.WithClientFactory(func(options *mqttlib.ClientOptions) mqttlib.Client {
			paho = mocks.NewFakePahoClient(options)
			return paho
		}),
		mqtt.WithTopicAuthority(authority),
	)
	if err := client.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { paho.Disconnect(250) })
	// OnConnect opens one wildcard subscription on its own goroutine.
	select {
	case <-paho.Subscriptions():
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the wildcard subscription")
	}
	return client, paho, authority
}

func TestAuthorityRemovalStopsAcceptingTheTopic(t *testing.T) {
	client, paho, authority := newFakeMqttService(t)
	authority.add("fixture")
	received := make(chan string, 2)
	client.OnMessageHandler(func(topic string, _ []byte) { received <- topic })
	paho.Deliver("zigbee2mqtt/fixture", []byte(`{}`))
	select {
	case got := <-received:
		if got != "fixture" {
			t.Fatalf("handler topic = %q, want fixture", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("known topic did not reach the handler")
	}

	authority.remove("fixture")
	authority.add("marker")
	// The ordered router delivers the removed topic (if it leaked) before the marker,
	// so the marker is a deterministic barrier instead of a sleep.
	paho.Deliver("zigbee2mqtt/fixture", []byte(`{}`))
	paho.Deliver("zigbee2mqtt/marker", []byte(`{}`))
	if got := <-received; got != "marker" {
		t.Fatalf("removed topic still reached the handler as %q", got)
	}
	if !slices.Contains(paho.Subscribed(), "zigbee2mqtt/#") {
		t.Fatalf("wildcard subscription was lost: %v", paho.Subscribed())
	}
}

func TestInboundTopicStripsOnlyTheBasePrefix(t *testing.T) {
	client, paho, authority := newFakeMqttService(t)
	authority.add("garage/zigbee2mqtt/sensor")
	received := make(chan string, 1)
	client.OnMessageHandler(func(topic string, _ []byte) { received <- topic })

	paho.Deliver("zigbee2mqtt/garage/zigbee2mqtt/sensor", []byte(`{}`))
	select {
	case got := <-received:
		if got != "garage/zigbee2mqtt/sensor" {
			t.Fatalf("handler topic = %q, want %q", got, "garage/zigbee2mqtt/sensor")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the message")
	}
}

func TestWildcardDropsEchoesAndUnknownTopics(t *testing.T) {
	client, paho, authority := newFakeMqttService(t)
	for _, topic := range []string{"known", "marker"} {
		authority.add(topic)
	}
	received := make(chan string, 8)
	client.OnMessageHandler(func(topic string, _ []byte) { received <- topic })

	paho.Deliver("zigbee2mqtt/unknown", []byte(`{}`))
	paho.Deliver("zigbee2mqtt/known/set", []byte(`{}`))
	paho.Deliver("zigbee2mqtt/known/get", []byte(`{}`))
	// Without an availability handler, a known device's availability frame stays out of
	// the state-report handler; spec 133 routes it separately.
	paho.Deliver("zigbee2mqtt/known/availability", []byte(`{}`))
	paho.Deliver("zigbee2mqtt/known", []byte(`{}`))
	paho.Deliver("zigbee2mqtt/marker", []byte(`{}`))

	if got := <-received; got != "known" {
		t.Fatalf("first accepted topic = %q, want known", got)
	}
	if got := <-received; got != "marker" {
		t.Fatalf("second accepted topic = %q, want marker", got)
	}
}

// Spec 133 FR-01/AC-09: per-device availability reaches only the dedicated callback,
// never the state-report handler, and unknown devices are still dropped.
func TestDeviceAvailabilityRoutesOnlyToDedicatedHandler(t *testing.T) {
	client, paho, authority := newFakeMqttService(t)
	for _, topic := range []string{"door", "marker"} {
		authority.add(topic)
	}
	type availabilityFrame struct {
		device  string
		payload string
	}
	state := make(chan string, 4)
	availability := make(chan availabilityFrame, 4)
	client.OnMessageHandler(func(topic string, _ []byte) { state <- topic })
	setter, ok := client.(interface{ OnDeviceAvailabilityHandler(func(string, []byte)) })
	if !ok {
		t.Fatal("client does not expose OnDeviceAvailabilityHandler")
	}
	setter.OnDeviceAvailabilityHandler(func(deviceName string, payload []byte) {
		availability <- availabilityFrame{device: deviceName, payload: string(payload)}
	})

	paho.Deliver("zigbee2mqtt/unknown/availability", []byte(`{"state":"online"}`))
	paho.Deliver("zigbee2mqtt/door/availability", []byte(`{"state":"online"}`))
	paho.Deliver("zigbee2mqtt/door/availability", []byte(`not-json`))
	paho.Deliver("zigbee2mqtt/marker", []byte(`{}`))

	if got := <-state; got != "marker" {
		t.Fatalf("state handler topic = %q, want marker only", got)
	}
	select {
	case got := <-state:
		t.Fatalf("availability frame reached state handler as %q", got)
	default:
	}
	want := []availabilityFrame{
		{device: "door", payload: `{"state":"online"}`},
		{device: "door", payload: `not-json`},
	}
	for _, expected := range want {
		select {
		case got := <-availability:
			if got != expected {
				t.Fatalf("availability frame = %+v, want %+v", got, expected)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for availability frame %+v", expected)
		}
	}
	select {
	case got := <-availability:
		t.Fatalf("unexpected extra availability frame: %+v", got)
	default:
	}
	known, ok := client.(interface{ KnowsTopic(string) bool })
	if !ok {
		t.Fatal("client does not expose KnowsTopic")
	}
	if !known.KnowsTopic("door/availability") {
		t.Fatal("known device availability topic was not accepted")
	}
	if known.KnowsTopic("unknown/availability") {
		t.Fatal("unknown device availability topic was accepted")
	}
}

// A friendly name that itself ends with /availability keeps its state topic; only the
// extra /availability suffix is treated as the availability channel.
func TestAvailabilitySuffixDoesNotShadowAStateTopic(t *testing.T) {
	client, paho, authority := newFakeMqttService(t)
	authority.add("sensor")
	authority.add("sensor/availability")
	state := make(chan string, 2)
	availability := make(chan string, 2)
	client.OnMessageHandler(func(topic string, _ []byte) { state <- topic })
	setter := client.(interface{ OnDeviceAvailabilityHandler(func(string, []byte)) })
	setter.OnDeviceAvailabilityHandler(func(deviceName string, _ []byte) { availability <- deviceName })

	paho.Deliver("zigbee2mqtt/sensor/availability", []byte(`{"state":"ON"}`))
	paho.Deliver("zigbee2mqtt/sensor/availability/availability", []byte(`{"state":"online"}`))
	if got := <-state; got != "sensor/availability" {
		t.Fatalf("state topic = %q, want sensor/availability", got)
	}
	select {
	case got := <-availability:
		if got != "sensor/availability" {
			t.Fatalf("availability device = %q, want sensor/availability", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for availability callback")
	}
	select {
	case got := <-state:
		t.Fatalf("availability frame reached state handler as %q", got)
	default:
	}
}

func TestBaseTopicOptionChangesSubscriptionAndMapping(t *testing.T) {
	var paho *mocks.FakePahoClient
	authority := newTestAuthority()
	client := mqtt.NewMqttClient(
		mqtt.WithBaseTopic("home/zigbee"),
		mqtt.WithClientFactory(func(options *mqttlib.ClientOptions) mqttlib.Client {
			paho = mocks.NewFakePahoClient(options)
			return paho
		}),
		mqtt.WithTopicAuthority(authority),
	)
	if err := client.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { paho.Disconnect(250) })
	select {
	case <-paho.Subscriptions():
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the wildcard subscription")
	}
	if !slices.Contains(paho.Subscribed(), "home/zigbee/#") {
		t.Fatalf("subscriptions %v lack home/zigbee/#", paho.Subscribed())
	}
	for _, topic := range []string{"lamp", "marker"} {
		authority.add(topic)
	}
	received := make(chan string, 2)
	client.OnMessageHandler(func(topic string, _ []byte) { received <- topic })
	paho.Deliver("home/zigbee/lamp", []byte(`{}`))
	// The wrong-base topic would arrive before the marker if it were accepted.
	paho.Deliver("zigbee2mqtt/lamp", []byte(`{}`))
	paho.Deliver("home/zigbee/marker", []byte(`{}`))
	if got := <-received; got != "lamp" {
		t.Fatalf("first handler topic = %q, want lamp", got)
	}
	if got := <-received; got != "marker" {
		t.Fatalf("wrong-base topic reached the handler as %q", got)
	}
}

func TestInvalidBaseTopicOptionFallsBack(t *testing.T) {
	var paho *mocks.FakePahoClient
	client := mqtt.NewMqttClient(
		mqtt.WithBaseTopic("zigbee/#"),
		mqtt.WithClientFactory(func(options *mqttlib.ClientOptions) mqttlib.Client {
			paho = mocks.NewFakePahoClient(options)
			return paho
		}),
	)
	if err := client.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { paho.Disconnect(250) })
	select {
	case <-paho.Subscriptions():
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the wildcard subscription")
	}
	if !slices.Contains(paho.Subscribed(), "zigbee2mqtt/#") {
		t.Fatalf("subscriptions %v lack the fallback wildcard", paho.Subscribed())
	}
}

func TestTLSConfigFromEnv(t *testing.T) {
	t.Setenv("MQTT_TLS_CA_FILE", "")
	t.Setenv("MQTT_TLS_CERT_FILE", "")
	t.Setenv("MQTT_TLS_KEY_FILE", "")
	t.Setenv("MQTT_TLS_SERVER_NAME", "")
	if config, err := mqtt.TLSConfigFromEnv(); err != nil || config != nil {
		t.Fatalf("empty environment = (%v, %v), want (nil, nil)", config, err)
	}

	t.Setenv("MQTT_TLS_CA_FILE", filepath.Join(t.TempDir(), "missing.pem"))
	if _, err := mqtt.TLSConfigFromEnv(); err == nil {
		t.Fatal("missing CA file did not fail")
	}

	t.Setenv("MQTT_TLS_CA_FILE", "")
	t.Setenv("MQTT_TLS_CERT_FILE", "client.pem")
	if _, err := mqtt.TLSConfigFromEnv(); err == nil {
		t.Fatal("cert without key did not fail")
	}

	t.Setenv("MQTT_TLS_CERT_FILE", "")
	t.Setenv("MQTT_TLS_KEY_FILE", "")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)
	caPath := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MQTT_TLS_CA_FILE", caPath)
	t.Setenv("MQTT_TLS_SERVER_NAME", "broker.example")
	config, err := mqtt.TLSConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if config == nil || config.RootCAs == nil || config.ServerName != "broker.example" {
		t.Fatalf("TLS config = %+v", config)
	}
}

func TestConnectRejectsTLSWithCleartextBroker(t *testing.T) {
	t.Setenv("MQTT_BROKER", "tcp://localhost:1883")
	client := mqtt.NewMqttClient(
		mqtt.WithDefaultMqttConfig(),
		mqtt.WithTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12}),
	)
	if err := client.Connect(); err == nil {
		t.Fatal("TLS config with a cleartext broker did not fail")
	}
}

func TestNilAuthorityAcceptsOnlyBridgeTopics(t *testing.T) {
	var paho *mocks.FakePahoClient
	client := mqtt.NewMqttClient(mqtt.WithClientFactory(func(options *mqttlib.ClientOptions) mqttlib.Client {
		paho = mocks.NewFakePahoClient(options)
		return paho
	}))
	if err := client.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { paho.Disconnect(250) })
	known, ok := client.(interface{ KnowsTopic(string) bool })
	if !ok {
		t.Fatal("client does not expose KnowsTopic")
	}
	if !known.KnowsTopic("bridge/devices") {
		t.Fatal("nil authority rejected a bridge topic")
	}
	if known.KnowsTopic("device") {
		t.Fatal("nil authority accepted a device topic")
	}
}

func TestEmptyAuthorityAcceptsOnlyBridgeTopics(t *testing.T) {
	client, _, _ := newFakeMqttService(t)
	known, ok := client.(interface{ KnowsTopic(string) bool })
	if !ok {
		t.Fatal("client does not expose KnowsTopic")
	}
	for _, topic := range []string{
		"bridge/devices", "bridge/state", "bridge/info", "bridge/response/permit_join",
		"bridge/response/networkmap", "bridge/response/device/ota_update/check",
		"bridge/response/device/ota_update/update", "bridge/response/device/ota_update/update/abort",
	} {
		if !known.KnowsTopic(topic) {
			t.Fatalf("bridge topic %q was not accepted", topic)
		}
	}
	// Spec 156 allows only the OTA check response, never update/schedule/abort topics.
	for _, topic := range []string{
		"bridge/response/device/ota_update/schedule",
		"bridge/response/device/ota_update/unschedule",
		"bridge/response/device/ota_update/update/downgrade",
		"bridge/response/device/ota_update/check/downgrade",
		"bridge/response/device/ota_update/schedule/downgrade",
	} {
		if known.KnowsTopic(topic) {
			t.Fatalf("unsupported OTA topic %q was accepted", topic)
		}
	}
	if known.KnowsTopic("fixture-device") {
		t.Fatal("a device topic was accepted without an authority")
	}
}

// A registry update while another goroutine reconnects is visible immediately and does
// not race the wildcard subscription.
func TestAuthorityUpdatesDuringReconnectAreRaceFree(t *testing.T) {
	client, paho, authority := newFakeMqttService(t)
	go func() {
		for range paho.Subscriptions() {
		}
	}()
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			authority.add(fmt.Sprintf("device-%d", i))
		}(i)
	}
	// A reconnect runs OnConnect again, which reopens the single wildcard subscription.
	paho.Connect()
	wg.Wait()
	paho.Connect()
	known, ok := client.(interface{ KnowsTopic(string) bool })
	if !ok {
		t.Fatal("client does not expose KnowsTopic")
	}
	for i := 0; i < 40; i++ {
		if !known.KnowsTopic(fmt.Sprintf("device-%d", i)) {
			t.Fatalf("device-%d was not kept", i)
		}
	}
	if !slices.Contains(paho.Subscribed(), "zigbee2mqtt/#") {
		t.Fatalf("wildcard subscription lost after reconnect: %v", paho.Subscribed())
	}
}

// A registry entry added while disconnected is accepted after the next connect; the
// broker still sees only the wildcard subscription.
func TestAuthorityEntryWhileDisconnectedIsAcceptedOnConnect(t *testing.T) {
	client, paho, authority := newFakeMqttService(t)
	paho.Disconnect(250)
	authority.add("late-device")
	if slices.Contains(paho.Subscribed(), "zigbee2mqtt/late-device") {
		t.Fatal("per-device subscription was created")
	}
	paho.Connect()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case topic := <-paho.Subscriptions():
			if topic == "#" {
				known, ok := client.(interface{ KnowsTopic(string) bool })
				if !ok {
					t.Fatal("client does not expose KnowsTopic")
				}
				if !known.KnowsTopic("late-device") {
					t.Fatal("late-device was not accepted after reconnect")
				}
				return
			}
		case <-timeout:
			t.Fatal("wildcard was not subscribed after reconnect")
		}
	}
}

// Every (re)connect reopens the single wildcard subscription, which delivers the
// retained bridge/devices message, and publishes nothing (paho rejects a nil payload).
func TestConnectResubscribesWildcardOnEveryConnect(t *testing.T) {
	published := make(chan string, 8)
	var paho *mocks.FakePahoClient
	client := mqtt.NewMqttClient(mqtt.WithClientFactory(func(options *mqttlib.ClientOptions) mqttlib.Client {
		paho = mocks.NewFakePahoClient(options)
		paho.OnPublish(func(topic string, _ []byte) { published <- topic })
		return paho
	}))
	if err := client.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { paho.Disconnect(250) })
	for attempt := 1; attempt <= 2; attempt++ {
		if attempt > 1 {
			paho.Connect() // reconnect
		}
		select {
		case topic := <-paho.Subscriptions():
			if topic != "#" {
				t.Fatalf("connect %d subscribed %q, want #", attempt, topic)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("connect %d did not subscribe", attempt)
		}
	}
	select {
	case topic := <-published:
		t.Fatalf("connect published %q", topic)
	default:
	}
}

// pendingConnectClient never completes its connect token, like paho with ConnectRetry while
// the broker is down.
type pendingConnectClient struct {
	*mocks.FakePahoClient
	token pendingToken
}

func (c *pendingConnectClient) Connect() mqttlib.Token { return c.token }

type pendingToken struct{ done chan struct{} }

func (p pendingToken) Wait() bool { <-p.done; return true }
func (p pendingToken) WaitTimeout(d time.Duration) bool {
	select {
	case <-p.done:
		return true
	case <-time.After(d):
		return false
	}
}
func (p pendingToken) Done() <-chan struct{} { return p.done }
func (p pendingToken) Error() error          { return nil }

// Spec 075 AC-22: the hub starts while the broker is unreachable.
func TestConnectDoesNotWaitForTheBroker(t *testing.T) {
	token := pendingToken{done: make(chan struct{})}
	defer close(token.done)
	client := mqtt.NewMqttClient(mqtt.WithClientFactory(func(options *mqttlib.ClientOptions) mqttlib.Client {
		return &pendingConnectClient{FakePahoClient: mocks.NewFakePahoClient(options), token: token}
	}))
	returned := make(chan error, 1)
	go func() { returned <- client.Connect() }()
	select {
	case err := <-returned:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Connect waited for an unreachable broker")
	}
}

// waitForTopic lets the ordered fake router finish earlier deliveries; the marker
// arrives after the topic under test, so status reads happen-after it.
func waitForTopic(t *testing.T, received <-chan string, want string) {
	t.Helper()
	select {
	case got := <-received:
		if got != want {
			t.Fatalf("handler topic = %q, want %q", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %q", want)
	}
}

func TestStatusTracksBridgeStateAndConnectionLoss(t *testing.T) {
	client, paho, authority := newFakeMqttService(t)
	authority.add("marker")
	received := make(chan string, 16)
	client.OnMessageHandler(func(topic string, _ []byte) { received <- topic })

	if status := client.Status(); !status.Connected || status.ConnectAttemptedAt.IsZero() {
		t.Fatalf("initial status = %+v, want connected after Connect", status)
	}

	paho.Deliver("zigbee2mqtt/bridge/state", []byte("offline"))
	paho.Deliver("zigbee2mqtt/marker", []byte(`{}`))
	waitForTopic(t, received, "marker")
	if status := client.Status(); status.BridgeState != "offline" || status.BridgeStateAt.IsZero() {
		t.Fatalf("bridge status = %+v, want offline with a timestamp", status)
	}

	paho.Deliver("zigbee2mqtt/bridge/devices", []byte(`[]`))
	paho.Deliver("zigbee2mqtt/marker", []byte(`{}`))
	waitForTopic(t, received, "bridge/devices")
	waitForTopic(t, received, "marker")
	if status := client.Status(); status.LastDevicesAt.IsZero() {
		t.Fatal("bridge/devices receipt was not recorded")
	}

	paho.Deliver("zigbee2mqtt/bridge/state", []byte("nonsense"))
	paho.Deliver("zigbee2mqtt/marker", []byte(`{}`))
	waitForTopic(t, received, "marker")
	if status := client.Status(); status.BridgeState != "unknown" {
		t.Fatalf("bridge state = %q, want unknown for an unrecognised payload", status.BridgeState)
	}

	paho.LoseConnection(errors.New("connection refused"))
	status := client.Status()
	if status.Connected || status.LastError != "connection_refused" || status.LastErrorAt.IsZero() {
		t.Fatalf("status after loss = %+v", status)
	}

	paho.Reconnect()
	status = client.Status()
	if !status.Connected || status.Reconnects != 1 || status.LastConnectedAt.IsZero() {
		t.Fatalf("status after reconnect = %+v, want connected with one reconnect", status)
	}

	client.Disconnect()
	if status := client.Status(); status.Connected {
		t.Fatalf("status after Disconnect = %+v, want disconnected", status)
	}

	// bridge/state is link metadata and must not reach the controller/topic handler.
	select {
	case topic := <-received:
		t.Fatalf("bridge state reached the message handler as %q", topic)
	default:
	}
}
