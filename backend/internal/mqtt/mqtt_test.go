package mqtt_test

import (
	"errors"
	"fmt"
	"node-herder/internal/mqtt"
	"node-herder/mocks"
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

func newFakeMqttService(t *testing.T) (mqtt.MqttClient, *mocks.FakePahoClient) {
	t.Helper()
	var paho *mocks.FakePahoClient
	client := mqtt.NewMqttClient(mqtt.WithClientFactory(func(options *mqttlib.ClientOptions) mqttlib.Client {
		paho = mocks.NewFakePahoClient(options)
		return paho
	}))
	if err := client.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { paho.Disconnect(250) })
	// OnConnect subscribes the seven bridge topics on its own goroutine.
	for i := 0; i < 7; i++ {
		select {
		case <-paho.Subscriptions():
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for bridge subscription %d", i+1)
		}
	}
	return client, paho
}

func TestRemoveTopicUnsubscribesTheSubscribedTopic(t *testing.T) {
	client, paho := newFakeMqttService(t)
	if err := client.AddTopic("fixture"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(paho.Subscribed(), "zigbee2mqtt/fixture") {
		t.Fatalf("subscriptions %v lack zigbee2mqtt/fixture", paho.Subscribed())
	}
	if err := client.RemoveTopic("fixture"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(paho.Subscribed(), "zigbee2mqtt/fixture") {
		t.Fatalf("zigbee2mqtt/fixture still subscribed after RemoveTopic: %v", paho.Subscribed())
	}
}

func TestInboundTopicStripsOnlyTheBasePrefix(t *testing.T) {
	client, paho := newFakeMqttService(t)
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

func TestRemoveTopicLeavesOtherClientsBridgeTopics(t *testing.T) {
	client, _ := newFakeMqttService(t)
	if err := client.RemoveTopic("bridge/devices"); err != nil {
		t.Fatal(err)
	}
	_, other := newFakeMqttService(t)
	if !slices.Contains(other.Subscribed(), "zigbee2mqtt/bridge/devices") {
		t.Fatalf("a new client's bridge subscriptions %v lack zigbee2mqtt/bridge/devices", other.Subscribed())
	}
}

// Spec 075 AC-22: topic additions racing a reconnect neither race nor get lost.
func TestAddTopicDuringReconnectIsRaceFreeAndKept(t *testing.T) {
	client, paho := newFakeMqttService(t)
	go func() {
		for range paho.Subscriptions() {
		}
	}()
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := client.AddTopic(fmt.Sprintf("device-%d", i)); err != nil {
				t.Error(err)
			}
		}(i)
	}
	// A reconnect runs OnConnect again, which resubscribes every recorded topic.
	paho.Connect()
	wg.Wait()
	paho.Connect()
	deadline := time.Now().Add(5 * time.Second)
	for {
		subscribed := paho.Subscribed()
		missing := 0
		for i := 0; i < 40; i++ {
			if !slices.Contains(subscribed, fmt.Sprintf("zigbee2mqtt/device-%d", i)) {
				missing++
			}
		}
		if missing == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d topics never subscribed", missing)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Spec 075 AC-22: a topic added while disconnected is subscribed by the next connect.
func TestAddTopicWhileDisconnectedSubscribesOnConnect(t *testing.T) {
	client, paho := newFakeMqttService(t)
	paho.Disconnect(250)
	if err := client.AddTopic("late-device"); err != nil {
		t.Fatalf("AddTopic while disconnected = %v, want nil", err)
	}
	if slices.Contains(paho.Subscribed(), "zigbee2mqtt/late-device") {
		t.Fatal("subscribed without a connection")
	}
	paho.Connect()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case topic := <-paho.Subscriptions():
			if topic == "late-device" {
				return
			}
		case <-timeout:
			t.Fatal("late-device was not subscribed after reconnect")
		}
	}
}

// Spec 075 AC-22: every (re)connect resubscribes bridge/devices, whose retained message carries
// the device list, and publishes nothing (paho rejects a nil payload).
func TestConnectResubscribesBridgeDevicesOnEveryConnect(t *testing.T) {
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
		// Wait for all seven bridge subscriptions so this connect's OnConnect has finished.
		timeout := time.After(5 * time.Second)
		var topics []string
		for len(topics) < 7 {
			select {
			case topic := <-paho.Subscriptions():
				topics = append(topics, topic)
			case <-timeout:
				t.Fatalf("connect %d subscribed only %v", attempt, topics)
			}
		}
		if !slices.Contains(topics, "bridge/devices") {
			t.Fatalf("connect %d did not resubscribe bridge/devices: %v", attempt, topics)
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
	client, paho := newFakeMqttService(t)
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
