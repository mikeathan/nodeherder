package mqtt

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"node-herder/models/settings"
	"node-herder/utils"
	"os"
	"strings"
	"sync"
	"time"

	mqttlib "github.com/eclipse/paho.mqtt.golang"
)

type MqttClient interface {
	Connect() error
	Disconnect()
	OnMessageHandler(handler func(string, []byte))
	Publish(friendlyName string, payload interface{})
	Status() Status
}

// TopicAuthority reports whether a sanitized topic name belongs to a current device.
// The MQTT wildcard handler consults it for every message; implementations must be safe
// for concurrent use from paho's router goroutine.
type TopicAuthority interface {
	IsKnownTopic(name string) bool
}

// TopicAuthorityFunc adapts a lookup function to TopicAuthority.
type TopicAuthorityFunc func(name string) bool

// IsKnownTopic calls the wrapped lookup.
func (f TopicAuthorityFunc) IsKnownTopic(name string) bool {
	return f(name)
}

// Status is a transport-safe view of the broker link and the Zigbee2MQTT bridge.
// Times are local clock values; zero means the event has not happened since start.
// LastError and BridgeState are bounded categories, never raw broker text/payloads.
// LastError stays after recovery as history; compare LastErrorAt with LastConnectedAt.
type Status struct {
	Connected          bool
	Reconnects         uint64
	LastConnectedAt    time.Time
	LastErrorAt        time.Time
	LastError          string
	LastMessageAt      time.Time
	BridgeState        string
	BridgeStateAt      time.Time
	LastDevicesAt      time.Time
	ConnectAttemptedAt time.Time
}

var bridgeTopics = []string{
	"bridge/state",
	"bridge/info",
	"bridge/devices",
	"bridge/response/device/rename",
	"bridge/response/device/remove",
	"bridge/response/device/interview",
	"bridge/response/permit_join",
	"bridge/response/networkmap",
	"bridge/response/device/ota_update/check",
	"bridge/response/device/ota_update/update",
	"bridge/response/device/ota_update/update/abort",
	"bridge/logging",
}

// bridgeTopicSet is the fixed allow-list every connection accepts regardless of the
// device registry. It is immutable after init.
var bridgeTopicSet = func() map[string]struct{} {
	topics := make(map[string]struct{}, len(bridgeTopics))
	for _, topic := range bridgeTopics {
		topics[topic] = struct{}{}
	}
	return topics
}()

type MqttConfig struct {
	Broker     string
	Username   string
	Password   string
	ClientType string
	ClientId   string
	// BaseTopic is the Zigbee2MQTT prefix without a trailing slash. Empty uses the
	// settings default so existing tests and callers keep the historical value.
	BaseTopic string
	// TLSConfig is applied when the broker URL uses ssl://, tls:// or wss://.
	TLSConfig *tls.Config
	// TopicAuthority resolves a device name against the live registry. A nil authority
	// accepts only the fixed bridge topics, which is the safe default for isolated tests.
	TopicAuthority TopicAuthority
	newClient      ClientFactory
}

// ClientFactory builds the underlying paho client from the prepared options.
type ClientFactory func(options *mqttlib.ClientOptions) mqttlib.Client

// WithClientFactory replaces the paho client constructor; tests use it to
// substitute an in-memory client. The default is mqttlib.NewClient.
func WithClientFactory(factory ClientFactory) func(c *MqttConfig) {
	return func(c *MqttConfig) {
		c.newClient = factory
	}
}

// WithBaseTopic sets the Zigbee2MQTT topic prefix. The value is normalised by
// NewMqttClient; an empty value keeps the default.
func WithBaseTopic(baseTopic string) func(c *MqttConfig) {
	return func(c *MqttConfig) {
		c.BaseTopic = baseTopic
	}
}

// WithTLSConfig applies a TLS configuration loaded from the MQTT_TLS_* environment
// files. A nil config leaves the connection as configured by the broker URL.
func WithTLSConfig(config *tls.Config) func(c *MqttConfig) {
	return func(c *MqttConfig) {
		c.TLSConfig = config
	}
}

// WithTopicAuthority resolves device topic names against the live controller registry.
// The wildcard handler accepts only the fixed bridge topics when the authority is nil.
func WithTopicAuthority(authority TopicAuthority) func(c *MqttConfig) {
	return func(c *MqttConfig) {
		c.TopicAuthority = authority
	}
}

// TLSConfigFromEnv builds a client TLS configuration from MQTT_TLS_CA_FILE,
// MQTT_TLS_CERT_FILE, MQTT_TLS_KEY_FILE and MQTT_TLS_SERVER_NAME. It returns
// (nil, nil) when none are set. A configured but unreadable/unparsable file, or a
// half-specified client certificate pair, returns an error so startup fails closed
// instead of silently using system roots or cleartext.
func TLSConfigFromEnv() (*tls.Config, error) {
	caFile := strings.TrimSpace(os.Getenv("MQTT_TLS_CA_FILE"))
	certFile := strings.TrimSpace(os.Getenv("MQTT_TLS_CERT_FILE"))
	keyFile := strings.TrimSpace(os.Getenv("MQTT_TLS_KEY_FILE"))
	serverName := strings.TrimSpace(os.Getenv("MQTT_TLS_SERVER_NAME"))
	if caFile == "" && certFile == "" && keyFile == "" && serverName == "" {
		return nil, nil
	}

	config := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: serverName}
	if caFile != "" {
		pem, err := os.ReadFile(caFile) //nolint:gosec // operator-provided MQTT_TLS_CA_FILE, not user input
		if err != nil {
			return nil, fmt.Errorf("MQTT_TLS_CA_FILE: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("MQTT_TLS_CA_FILE: no certificates found in %s", caFile)
		}
		config.RootCAs = pool
	}
	if (certFile == "") != (keyFile == "") {
		return nil, fmt.Errorf("MQTT_TLS_CERT_FILE and MQTT_TLS_KEY_FILE must be set together")
	}
	if certFile != "" {
		pair, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, fmt.Errorf("MQTT TLS client certificate: %w", err)
		}
		config.Certificates = []tls.Certificate{pair}
	}
	return config, nil
}

// brokerUsesTLS reports whether the broker URL selects a TLS transport. A TLS
// config with a cleartext URL is a configuration error, not a silent downgrade.
func brokerUsesTLS(broker string) bool {
	lower := strings.ToLower(broker)
	return strings.HasPrefix(lower, "ssl://") || strings.HasPrefix(lower, "tls://") || strings.HasPrefix(lower, "wss://")
}

// normalizeBaseTopic removes surrounding slashes so topic composition has one
// canonical prefix, and falls back to the Zigbee2MQTT default when empty.
func normalizeBaseTopic(baseTopic string) string {
	baseTopic = strings.Trim(strings.TrimSpace(baseTopic), "/")
	if baseTopic == "" {
		return settings.DefaultMQTTBaseTopic
	}
	if err := settings.ValidateMQTTBaseTopic(baseTopic); err != nil {
		utils.LogWarnf("invalid MQTT base topic %q (%v); using %s", baseTopic, err, settings.DefaultMQTTBaseTopic)
		return settings.DefaultMQTTBaseTopic
	}
	return baseTopic
}

// publishWaitTimeout bounds how long a background check waits for a publish to be written.
const publishWaitTimeout = 5 * time.Second

// onConnectedHandler runs on paho's goroutine after every (re)connect and restores the
// subscriptions. Zigbee2MQTT publishes bridge/devices as a retained message, so resubscribing
// delivers the current device list again, even when the broker was down at startup (spec 075 AC-22).
func (m *MqttService) onConnectedHandler() func(client mqttlib.Client) {
	return func(client mqttlib.Client) {
		utils.LogInfof("mqtt Client connected")
		now := time.Now()
		m.statusMu.Lock()
		m.status.Connected = true
		m.connections++
		m.status.LastConnectedAt = now
		m.statusMu.Unlock()
		m.subscribeWildcard()
	}
}

func (m *MqttService) connectionLostHandler() func(client mqttlib.Client, err error) {
	return func(client mqttlib.Client, err error) {
		utils.LogWarnf("mqtt connection lost: %v", err)
		m.recordConnectionError(err)
	}
}

func (m *MqttService) messagePubHandler() func(client mqttlib.Client, msg mqttlib.Message) {
	return func(client mqttlib.Client, msg mqttlib.Message) {
		topic := msg.Topic()
		if !strings.HasPrefix(topic, m.baseTopic+"/") {
			return
		}
		m.recordInbound(topic, msg.Payload())

		name := m.sanitizeTopic(topic)
		// Bridge state describes the link, not a device; it is recorded above and
		// must not reach the controller, which would log it as an unknown topic.
		if name == "bridge/state" {
			return
		}
		// The wildcard subscription also receives our own command echoes and
		// Zigbee2MQTT bookkeeping (bridge health) that no handler owns.
		// Dropping them here keeps unknown topics out of device creation.
		if strings.HasSuffix(name, "/set") || strings.HasSuffix(name, "/get") {
			return
		}
		// A real state topic wins when a friendly name itself ends with /availability;
		// otherwise the suffix routes known devices to the liveness-only callback.
		if m.isKnownTopic(name) {
			m.messageHandler(name, msg.Payload())
			return
		}
		if deviceName, ok := strings.CutSuffix(name, "/availability"); ok && m.isKnownDevice(deviceName) {
			if handler := m.availabilityHandler; handler != nil {
				handler(deviceName, msg.Payload())
			}
		}
	}
}

func WithDefaultMqttConfig() func(c *MqttConfig) {
	return func(c *MqttConfig) {
		broker, err := utils.GetMQTTBrokerURL()
		if err != nil {
			utils.LogErrorf("error getting MQTT broker URL: %v", err.Error())
			broker = "tcp://localhost:1883"
		}

		username, password := utils.GetMQTTBrokerCredentials()
		if username == "" || password == "" {
			utils.LogError("MQTT broker username or password is not set")
		}

		clientId := utils.GetMQTTClientID()
		if clientId == "" {
			utils.LogError("MQTT_CLIENT_ID is not set")
		}
		c.Password = password
		c.Username = username
		c.Broker = broker

		// In development mode, append -dev to client ID to avoid conflicts with other running instances
		if strings.ToLower(os.Getenv("APP_ENV")) == "development" {
			clientId = fmt.Sprintf("%s-dev", clientId)
			utils.LogInfof("Using Development MQTT Client ID: %s", clientId)
		}
		c.ClientId = clientId
	}
}

func NewMqttClient(opts ...func(*MqttConfig)) MqttClient {

	var config = &MqttConfig{newClient: mqttlib.NewClient}
	for _, opt := range opts {
		opt(config)
	}

	var client = &MqttService{
		broker:         config.Broker,
		username:       config.Username,
		password:       config.Password,
		client:         nil,
		clientId:       config.ClientId,
		newClient:      config.newClient,
		messageHandler: func(s string, b []byte) {},
		baseTopic:      normalizeBaseTopic(config.BaseTopic),
		tlsConfig:      config.TLSConfig,
		topicAuthority: config.TopicAuthority,
	}

	if config.ClientType != "" {
		client.clientId += "-" + config.ClientType
	}

	return client
}

type MqttService struct {
	client              mqttlib.Client
	broker              string
	username            string
	password            string
	clientId            string
	newClient           ClientFactory
	messageHandler      func(string, []byte)
	availabilityHandler func(string, []byte)
	baseTopic           string
	tlsConfig           *tls.Config
	topicAuthority      TopicAuthority

	statusMu    sync.RWMutex
	status      Status
	connections uint64
}

// fullTopic and sanitizeTopic are the single mapping between hub topic names and
// broker topics; subscribe, publish and receive must agree on it.
func (m *MqttService) fullTopic(topic string) string {
	return m.baseTopic + "/" + strings.TrimPrefix(topic, "/")
}

func (m *MqttService) sanitizeTopic(topic string) string {
	return strings.TrimPrefix(topic, m.baseTopic+"/")
}

// isKnownTopic reports whether a message belongs to a fixed bridge topic or a device
// currently present in the controller registry. The wildcard subscription sees every
// broker topic, so unknown topics must be dropped before the controller can create a
// device from them.
func (m *MqttService) isKnownTopic(topic string) bool {
	if _, known := bridgeTopicSet[topic]; known {
		return true
	}
	return m.isKnownDevice(topic)
}

// isKnownDevice reports whether name is a registered MQTT device, never bridge metadata
// or a derived availability topic name.
func (m *MqttService) isKnownDevice(name string) bool {
	return m.topicAuthority != nil && m.topicAuthority.IsKnownTopic(name)
}

// KnowsTopic reports whether the wildcard handler currently accepts topic, including a
// known device's /availability topic. It is a read-only diagnostic for composition tests
// and never subscribes to the broker.
func (m *MqttService) KnowsTopic(topic string) bool {
	if m.isKnownTopic(topic) {
		return true
	}
	if deviceName, ok := strings.CutSuffix(topic, "/availability"); ok {
		return m.isKnownDevice(deviceName)
	}
	return false
}

// OnMessageHandler sets the handler for inbound device and bridge state. It runs on paho's
// router goroutine in arrival order and must return without blocking.
func (m *MqttService) OnMessageHandler(handler func(string, []byte)) {
	m.messageHandler = handler
}

// OnDeviceAvailabilityHandler sets the callback for inbound
// <base>/<registered-device>/availability frames. It receives the sanitized friendly name
// (without the /availability suffix) and the raw payload. Unknown device names and
// /set, /get, bridge and state topics never reach it. A nil handler drops them.
// Install it before Connect; it runs on paho's router goroutine and must not block.
func (m *MqttService) OnDeviceAvailabilityHandler(handler func(deviceName string, payload []byte)) {
	m.availabilityHandler = handler
}

// Publish sends payload to the topic without waiting. Delivery stays QoS 0 with no retry
// (NH-02); a failed write is logged in the background, bounded by publishWaitTimeout.
func (m *MqttService) Publish(friendlyName string, payload interface{}) {
	topic := m.fullTopic(friendlyName)

	utils.LogDebugf("Publish: %s", topic)
	token := m.client.Publish(topic, 0, false, payload)
	go func() {
		if token.WaitTimeout(publishWaitTimeout) && token.Error() != nil {
			utils.LogWarnf("mqtt publish to %s failed: %v", topic, token.Error())
		}
	}()
}

func (m *MqttService) Connect() error {
	attempted := time.Now()
	m.statusMu.Lock()
	m.status.ConnectAttemptedAt = attempted
	m.statusMu.Unlock()

	if m.tlsConfig != nil && !brokerUsesTLS(m.broker) {
		return fmt.Errorf("MQTT TLS is configured but the broker URL does not use ssl://, tls:// or wss://")
	}

	options := mqttlib.NewClientOptions()
	options.AddBroker(m.broker)
	options.SetClientID(m.clientId)
	options.Username = m.username
	options.Password = m.password
	if m.tlsConfig != nil {
		options.SetTLSConfig(m.tlsConfig)
	}
	// Deliver messages in arrival order on paho's router goroutine. The handler must
	// not block (it would stall delivery and subscription acks): it only enqueues
	// onto the hub's ordered ingress lane.
	options.SetOrderMatters(true)
	options.ConnectTimeout = time.Second // Minimal delays on connect
	options.WriteTimeout = time.Second   // Minimal delays on writes
	options.KeepAlive = 10               // Keepalive every 10 seconds so we quickly detect network outages
	options.PingTimeout = time.Second    // local broker so response should be quick

	options.ConnectRetry = true
	options.AutoReconnect = true

	options.SetDefaultPublishHandler(m.messagePubHandler())
	options.OnConnect = m.onConnectedHandler()
	options.OnConnectionLost = m.connectionLostHandler()
	options.SetReconnectingHandler(func(c mqttlib.Client, options *mqttlib.ClientOptions) {
		utils.LogInfo("mqtt reconnecting")
	})

	utils.LogInfof("Connecting to MQTT broker: %s", m.broker)
	m.client = m.newClient(options)
	token := m.client.Connect()

	// With ConnectRetry the token completes only once connected (or on Disconnect), so the hub
	// starts without waiting for the broker; OnConnect subscribes and requests the device list.
	go func() {
		if token.Wait() && token.Error() != nil {
			utils.LogErrorf("mqtt connect to %s failed: %v", m.broker, token.Error())
			m.recordConnectionError(token.Error())
		}
	}()
	return nil
}

// recordConnectionError stores a bounded category for health reporting. The full
// error stays in the log because broker URLs and transport text are not browser data.
func (m *MqttService) recordConnectionError(err error) {
	now := time.Now()
	m.statusMu.Lock()
	m.status.Connected = false
	m.status.LastErrorAt = now
	m.status.LastError = classifyConnectionError(err)
	m.statusMu.Unlock()
}

func classifyConnectionError(err error) string {
	if err == nil {
		return ""
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "not authorized"), strings.Contains(message, "bad username"), strings.Contains(message, "unauthorized"):
		return "not_authorized"
	case strings.Contains(message, "refused"):
		return "connection_refused"
	case strings.Contains(message, "timeout"), strings.Contains(message, "timed out"):
		return "timeout"
	case strings.Contains(message, "connection lost"), strings.Contains(message, "network error"), strings.Contains(message, "broken pipe"), strings.Contains(message, "eof"):
		return "connection_lost"
	default:
		return "unknown"
	}
}

// recordInbound updates message and bridge timestamps on paho's router goroutine.
func (m *MqttService) recordInbound(topic string, payload []byte) {
	now := time.Now()
	m.statusMu.Lock()
	defer m.statusMu.Unlock()
	m.status.LastMessageAt = now
	switch topic {
	case m.baseTopic + "/bridge/devices":
		m.status.LastDevicesAt = now
	case m.baseTopic + "/bridge/state":
		m.status.BridgeStateAt = now
		m.status.BridgeState = classifyBridgeState(payload)
	}
}

func classifyBridgeState(payload []byte) string {
	switch strings.ToLower(strings.TrimSpace(string(payload))) {
	case "online":
		return "online"
	case "offline":
		return "offline"
	default:
		return "unknown"
	}
}

// Status reports the current broker and bridge telemetry. It never calls the
// broker and never returns raw errors or payloads.
func (m *MqttService) Status() Status {
	m.statusMu.RLock()
	defer m.statusMu.RUnlock()
	status := m.status
	if m.connections > 0 {
		status.Reconnects = m.connections - 1
	}
	return status
}

// subscribeWildcard opens the single subscription used for every bridge and device
// topic. The controller registry filters device names; the broker no longer sees one
// subscription per device, which removes the reconnect iteration and its race.
func (m *MqttService) subscribeWildcard() {
	topic := m.baseTopic + "/#"
	utils.LogInfof("Subscribe topic: %s", topic)
	if err := m.subscribe(topic); err != nil {
		utils.LogErrorf("%s failed: %s", topic, err.Error())
	}
}

func (m *MqttService) subscribe(topic string) error {
	token := m.client.Subscribe(topic, 1, nil)
	if token.Wait() && token.Error() != nil {
		return token.Error()
	}
	return nil
}

func (m *MqttService) Disconnect() {
	m.client.Disconnect(100)
	m.statusMu.Lock()
	m.status.Connected = false
	m.statusMu.Unlock()
	utils.LogInfo("zigbee2mqtt client disconnected")
}
