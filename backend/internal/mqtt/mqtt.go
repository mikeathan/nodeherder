package mqtt

import (
	"fmt"
	"node-herder/utils"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	mqttlib "github.com/eclipse/paho.mqtt.golang"
)

type MqttClient interface {
	Connect() error
	AddTopic(topic string) error
	RemoveTopic(topic string) error
	Disconnect()
	OnMessageHandler(handler func(string, []byte))
	Publish(friendlyName string, payload interface{})
	Status() Status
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

const baseTopic string = "zigbee2mqtt/"

var bridgeTopics = []string{
	"bridge/state",
	"bridge/devices",
	"bridge/response/device/rename",
	"bridge/response/device/remove",
	"bridge/response/device/interview",
	"bridge/response/permit_join",
	"bridge/logging",
}

type MqttConfig struct {
	Broker     string
	Username   string
	Password   string
	ClientType string
	ClientId   string
	newClient  ClientFactory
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
		m.subscribeTopics()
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
		//fmt.Printf("mqtt Message => Topic: %s, Payload; %s\n", msg.Topic(), msg.Payload())

		m.recordInbound(msg.Topic(), msg.Payload())
		// Bridge state describes the link, not a device; it is recorded above and
		// must not reach the controller, which would log it as an unknown topic.
		if msg.Topic() == fullTopic("bridge/state") {
			return
		}

		var name = sanitizeTopic(msg.Topic())
		var payload = msg.Payload()
		m.messageHandler(name, payload)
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
		topics:         slices.Clone(bridgeTopics), // RemoveTopic edits in place
		mu:             sync.Mutex{},
	}

	if config.ClientType != "" {
		client.clientId += "-" + config.ClientType
	}

	return client
}

type MqttService struct {
	client         mqttlib.Client
	broker         string
	username       string
	password       string
	clientId       string
	newClient      ClientFactory
	messageHandler func(string, []byte)
	topics         []string
	mu             sync.Mutex

	statusMu    sync.RWMutex
	status      Status
	connections uint64
}

// fullTopic and sanitizeTopic are the single mapping between hub topic names and
// broker topics; subscribe, unsubscribe, publish and receive must agree on it.
func fullTopic(topic string) string {
	return baseTopic + topic
}

func sanitizeTopic(topic string) string {
	return strings.TrimPrefix(topic, baseTopic)
}

// OnMessageHandler sets the handler for inbound messages. It runs on paho's
// router goroutine in arrival order and must return without blocking.
func (m *MqttService) OnMessageHandler(handler func(string, []byte)) {
	m.messageHandler = handler
}

// Publish sends payload to the topic without waiting. Delivery stays QoS 0 with no retry
// (NH-02); a failed write is logged in the background, bounded by publishWaitTimeout.
func (m *MqttService) Publish(friendlyName string, payload interface{}) {
	topic := fullTopic(friendlyName)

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

	options := mqttlib.NewClientOptions()
	options.AddBroker(m.broker)
	options.SetClientID(m.clientId)
	options.Username = m.username
	options.Password = m.password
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
	case fullTopic("bridge/devices"):
		m.status.LastDevicesAt = now
	case fullTopic("bridge/state"):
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

func (m *MqttService) subscribeTopics() {
	m.mu.Lock()
	topics := slices.Clone(m.topics)
	m.mu.Unlock()

	for _, topic := range topics {
		utils.LogInfof("Subscribe topic: %s", topic)
		err := m.subscribe(topic)
		if err != nil {
			utils.LogErrorf("%s failed: %s", topic, err.Error())
		}
	}
}

func (m *MqttService) subscribe(topic string) error {

	token := m.client.Subscribe(fullTopic(topic), 1, nil)

	if token.Wait() && token.Error() != nil {
		return token.Error()
	}
	return nil
}

// RemoveTopic unsubscribes topic and stops resubscribing it on reconnect. The lock is not held
// while waiting for the broker, so message handling and OnConnect are never blocked by it.
func (m *MqttService) RemoveTopic(topic string) error {
	m.mu.Lock()
	known := slices.Contains(m.topics, topic)
	m.mu.Unlock()
	if !known {
		return fmt.Errorf("topic %s not found", topic)
	}

	if token := m.client.Unsubscribe(fullTopic(topic)); token.Wait() && token.Error() != nil {
		return token.Error()
	}

	m.mu.Lock()
	m.topics = slices.DeleteFunc(m.topics, func(t string) bool { return t == topic })
	m.mu.Unlock()
	utils.LogInfof("Remove topic: %s", topic)
	return nil
}

// AddTopic records topic so every (re)connect subscribes it, and subscribes now when the
// connection is open. While disconnected the topic is only recorded: OnConnect subscribes it.
func (m *MqttService) AddTopic(topic string) error {
	m.mu.Lock()
	if slices.Contains(m.topics, topic) {
		m.mu.Unlock()
		return nil
	}
	// Recorded before subscribing, so a connect racing with this call cannot miss it.
	m.topics = append(m.topics, topic)
	m.mu.Unlock()

	utils.LogInfof("Add topic: %s", topic)
	if !m.client.IsConnectionOpen() {
		return nil
	}
	// A failed subscribe stays recorded, so the next (re)connect retries it.
	if err := m.subscribe(topic); err != nil {
		utils.LogErrorf("%s failed: %s", topic, err.Error())
		return fmt.Errorf("%s failed: %s", topic, err.Error())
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
