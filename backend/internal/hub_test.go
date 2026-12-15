package hub

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/stretchr/testify/require"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	defaults "node-herder/configs/integrations"
	"node-herder/internal/automations"
	"node-herder/internal/controllers"
	"node-herder/internal/deviceproviders"
	connections "node-herder/internal/integrations"
	mcpserver "node-herder/internal/mcp/server"
	metricservices "node-herder/internal/metrics/services"
	"node-herder/internal/storage/compaction"
	"node-herder/internal/ws"
	"node-herder/models/devices"
	observationsmodel "node-herder/models/observations"
	"node-herder/repository"
	"node-herder/testing/hubharness"
	"node-herder/utils"
	"node-herder/utils/storage"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	browserDialID   = "0x0000000000000001"
	browserLightID  = "0x0000000000000002"
	browserOrphanID = "0x0000000000000004"
)

// drainChannel empties a buffered fixture queue without blocking.
func drainChannel[T any](ch <-chan T) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

// Synthetic Zigbee2MQTT metadata. This fixture never creates a network MQTT client.
var browserBridge = []byte(`[
 {"ieee_address":"0x0000000000000001","friendly_name":"Test dial","type":"EndDevice","power_source":"Battery","interview_completed":true,
  "definition":{"description":"Test dial","exposes":[
   {"type":"enum","name":"action","property":"action","access":1,"values":["idle","button_1_press_release"]},
   {"type":"numeric","name":"linkquality","property":"linkquality","access":1,"value_min":0,"value_max":255}]}},
 {"ieee_address":"0x0000000000000002","friendly_name":"Test light","type":"Router","power_source":"Mains (single phase)","interview_completed":true,
  "definition":{"description":"Test light","exposes":[{"type":"light","features":[
   {"type":"binary","name":"state","property":"state","access":7,"value_on":"ON","value_off":"OFF","value_toggle":"TOGGLE"},
   {"type":"numeric","name":"brightness","property":"brightness","access":7,"value_min":0,"value_max":254}]}]}}
]`)

// TestAutomationBrowserHub is an opt-in server owned by Playwright's webServer.
// It runs production auth, HTTP, WS, ingestion and automations over fake MQTT.
// Ordinary go test runs skip it. Signals and the Go test timeout bound its lifetime.
func TestAutomationBrowserHub(t *testing.T) {
	if os.Getenv("NODEHERDER_BROWSER_HUB") != "1" {
		t.Skip("only run as an isolated Playwright fixture")
	}
	// The browser fixture owns isolated data/log roots even when the caller
	// exported DATA_DIR or LOGS_DIR for another purpose.
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("LOGS_DIR", t.TempDir())
	hubPort := envInt("NODEHERDER_E2E_HUB_PORT", 4120)
	frontendOrigin := envString("NODEHERDER_E2E_FRONTEND_ORIGIN", "http://localhost:4100")
	for key, value := range map[string]string{
		"APP_ENV": "development", "FRONTEND_BASE_URL": frontendOrigin,
		"FRONTEND_ALLOWED_ORIGINS": frontendOrigin, "JWT_SECRET_KEY": "isolated-browser-fixture-only",
		"OAUTH_CALLBACK_URL": fmt.Sprintf("http://localhost:%d/api/auth/callback", hubPort), "OFFLINE_STRICT_LOCAL": "true",
		"AUTH_COOKIE_SECURE": "false", "TRUSTED_PROXY_CIDRS": "",
	} {
		t.Setenv(key, value)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	bus := ws.NewWsHub()
	bus.Start()
	t.Cleanup(func() { _ = bus.Close() })
	h := hubharness.NewFromBridgeWithEventHub(t, browserBridge, 2, bus,
		controllers.WithContext(ctx), controllers.WithAutomationHandlers(automations.DefaultAutomationHandlers(ctx)))
	// Use the real disk-backed recipe store so the test routes can seed an
	// orphaned recipe and survive a reload (spec 107).
	serializer := automations.NewAutomationSerialiser()
	automationStorage := storage.NewJsonDiskStorage(automations.AutomationsDir(), nil, serializer.Unmarshal)
	h.Hub.WithAutomationStorage(automationStorage)
	h.Hub.ReloadAutomations()
	h.Seed(t, map[string]map[string]any{
		"Test dial":  {"action": "idle", "linkquality": 100.0},
		"Test light": {"state": "OFF", "brightness": 100.0},
	})

	commands := make(chan map[string]any, 16)
	reports := make(chan string, 16)
	dialDone := make(chan struct{}, 16)
	var lightMu sync.Mutex
	lightOn := false
	h.Paho.OnPublish(func(topic string, payload []byte) {
		if topic != "zigbee2mqtt/Test light/set" {
			return
		}
		var command map[string]any
		if err := json.Unmarshal(payload, &command); err != nil {
			t.Errorf("invalid MQTT command: %v", err)
			return
		}
		select {
		case commands <- command:
		default:
			t.Error("unexpected MQTT command overflow")
		}
		if command["state"] != "TOGGLE" {
			return // a wrong command must not receive a fake successful toggle report
		}
		lightMu.Lock()
		lightOn = !lightOn
		state := "OFF"
		if lightOn {
			state = "ON"
		}
		lightMu.Unlock()
		payload, _ = json.Marshal(map[string]any{"state": state})
		h.Paho.Deliver("zigbee2mqtt/Test light", payload)
	})
	h.EventHub.OnBroadcast(func(event string, data interface{}) {
		p, ok := data.(*devices.UpdatePackage)
		if !ok || event != ws.DeviceUpdated {
			return
		}
		if p.Id == browserDialID {
			select {
			case dialDone <- struct{}{}:
			default:
				t.Error("unexpected dial event overflow")
			}
		} else if state, ok := p.Data["state"].(string); ok {
			select {
			case reports <- state:
			default:
				t.Error("unexpected light report overflow")
			}
		}
	})
	connectionService := browserConnectionService(t, ctx)
	// The fixture serves the same local provider the hub does, and feeds it a fixed census so the
	// browser tests can exercise add, disable and remove without a radio. Without this the provider
	// is still listed, but adding it records a source failure instead of publishing anything.
	browserObservationSource(t, connectionService)
	router, err := newRouter(hubPort, bus, h.Hub, h.Store, nil, ctx, WithConnections(connectionService))
	if err != nil {
		t.Fatal(err)
	}
	router.PublicGET("/api/__test/health", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"fixture": "nodeherder-go-browser", "run_id": os.Getenv("NODEHERDER_E2E_RUN_ID")})
	}))

	router.POST("/api/__test/connections/reset", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items, e := connectionService.Instances()
		if e != nil {
			http.Error(w, "reset failed", 500)
			return
		}
		for _, item := range items {
			if e = connectionService.DeleteInstance(item.ID, item.ETag); e != nil {
				http.Error(w, "reset failed", 500)
				return
			}
		}
		definition, e := connectionService.Definition("waste_collection/whenisbins")
		if e != nil {
			http.Error(w, "reset failed", 500)
			return
		}
		seed, _ := defaults.Files.ReadFile("waste_collection/whenisbins.yaml")
		if _, e = connectionService.SaveDefinition(definition.Key, string(seed), definition.ETag, false, nil); e != nil {
			http.Error(w, "reset failed", 500)
			return
		}
		w.WriteHeader(204)
	}))
	// Serialize fixture controls. Queues are consumed before a response, so the
	// next identical press cannot observe the previous event or acknowledgement.
	var controlMu sync.Mutex
	router.POST("/api/__test/reset", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		controlMu.Lock()
		defer controlMu.Unlock()
		drainChannel(commands)
		drainChannel(reports)
		drainChannel(dialDone)
		// Remove recipes created by the automation browser specs and reload so
		// their handlers are retired too.
		for _, id := range []string{browserDialID, browserOrphanID, browserLightID} {
			_ = automationStorage.Delete(id)
			h.Hub.ClearAutomationHistory(id)
		}
		h.Hub.ReloadAutomations()
		// A failed run can leave the light ON. Report it OFF through the same lane
		// as a device confirmation so the next case starts from the seeded state.
		lightMu.Lock()
		wasOn := lightOn
		lightOn = false
		lightMu.Unlock()
		if !wasOn {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h.Paho.Deliver("zigbee2mqtt/Test light", []byte(`{"state":"OFF"}`))
		timeout := time.After(hubharness.Timeout)
		for {
			select {
			case state := <-reports:
				if state == "OFF" {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			case <-timeout:
				http.Error(w, "light did not confirm OFF during reset", http.StatusGatewayTimeout)
				return
			}
		}
	}))
	router.POST("/api/__test/orphan", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		controlMu.Lock()
		defer controlMu.Unlock()
		recipe := automations.NewDevice(browserOrphanID)
		recipe.FriendlyName = "Orphaned dial"
		recipe.SetEnabled(true)
		trigger := automations.NewDeviceTrigger("state")
		trigger.Conditions = []automations.Condition{&automations.ExposeCondition{
			BaseCondition: *automations.NewBaseCondition(automations.ExposeConditionType, utils.Equals),
			Name:          "state",
			Value:         "ON",
		}}
		action := automations.NewTriggerAction()
		action.Id = browserLightID
		action.Exposes = []*automations.MqttTriggerActionExpose{{Name: "state", Data: "OFF"}}
		trigger.Actions = []automations.MqttAction{action}
		recipe.Triggers = automations.TriggerList{trigger}
		if err := automationStorage.Store(browserOrphanID, recipe); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		h.Hub.ReloadAutomations()
		w.WriteHeader(http.StatusNoContent)
	}))
	router.POST("/api/__test/seed-dial", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		controlMu.Lock()
		defer controlMu.Unlock()
		recipe := automations.NewDevice(browserDialID)
		recipe.FriendlyName = "Seeded dial"
		recipe.SetEnabled(true)
		trigger := automations.NewDeviceTrigger("action")
		trigger.Conditions = []automations.Condition{&automations.ExposeCondition{
			BaseCondition: *automations.NewBaseCondition(automations.ExposeConditionType, utils.Equals),
			Name:          "action",
			Value:         "button_1_press_release",
		}}
		action := automations.NewTriggerAction()
		action.Id = browserLightID
		action.Exposes = []*automations.MqttTriggerActionExpose{{Name: "state", Data: "TOGGLE"}}
		trigger.Actions = []automations.MqttAction{action}
		recipe.Triggers = automations.TriggerList{trigger}
		if err := automationStorage.Store(browserDialID, recipe); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		h.Hub.ReloadAutomations()
		w.WriteHeader(http.StatusNoContent)
	}))
	router.POST("/api/__test/record-failure", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		controlMu.Lock()
		defer controlMu.Unlock()
		h.Hub.AutomationHistory().Record(automations.AutomationRun{
			AutomationID: browserDialID,
			TriggerName:  "action",
			Origin:       automations.AutomationOriginManual,
			Outcome:      automations.AutomationOutcomeFailure,
			Error:        "publish failed",
		})
		w.WriteHeader(http.StatusNoContent)
	}))
	router.POST("/api/__test/dial", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		controlMu.Lock()
		defer controlMu.Unlock()
		requestCtx, stop := context.WithTimeout(r.Context(), hubharness.Timeout)
		defer stop()
		h.Paho.Deliver("zigbee2mqtt/Test dial", []byte(`{"action":"button_1_press_release"}`))
		select {
		case <-dialDone: // automation execution precedes this broadcast
		case <-requestCtx.Done():
			http.Error(w, "dial event was not processed", http.StatusGatewayTimeout)
			return
		}
		var command map[string]any
		select {
		case command = <-commands:
		case <-requestCtx.Done():
			http.Error(w, "automation did not publish", http.StatusGatewayTimeout)
			return
		}
		select {
		case <-commands:
			http.Error(w, "one dial event published duplicate commands", http.StatusConflict)
			return
		default:
		}
		select {
		case state := <-reports:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"command": command, "confirmedState": state})
		case <-requestCtx.Done():
			http.Error(w, "light did not confirm", http.StatusGatewayTimeout)
		}
	}))
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", hubPort))
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: router, ReadHeaderTimeout: 5 * time.Second}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	select {
	case <-ctx.Done():
	case err := <-served:
		t.Errorf("browser hub stopped unexpectedly: %v", err)
	}
	stopCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if err := server.Shutdown(stopCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Error(err)
	}
}

// Connections browser traffic uses a synthetic provider and temp encrypted storage, never the network.
type browserProvider struct{}

func (browserProvider) Do(r *http.Request) (*http.Response, error) {
	var body string
	switch {
	case r.URL.Host == "geocoding-api.open-meteo.com":
		body = `{"results":[{"name":"Bristol","latitude":51.45,"longitude":-2.59}]}`
	case r.URL.Host == "api.open-meteo.com":
		now := time.Now().UTC().Truncate(time.Second)
		// Daily entries are anchored to UTC midnight. Deriving sunrise/sunset from the current
		// instant made their local clock strings wrap past midnight for part of the day, which
		// the weather contract correctly rejects (sunset must follow sunrise).
		dayStart := now.Truncate(24 * time.Hour)
		result := map[string]any{"timezone": "Europe/London", "utc_offset_seconds": 0}
		current := map[string]any{"time": now.Unix()}
		for _, key := range strings.Split(r.URL.Query().Get("current"), ",") {
			current[key] = 14.0
		}
		current["weather_code"] = 2
		result["current"] = current
		for _, kind := range []string{"hourly", "daily"} {
			count, step := 24, time.Hour
			if kind == "daily" {
				count = 15
				step = 24 * time.Hour
			}
			columns := map[string]any{}
			times := []int64{}
			base := now
			if kind == "daily" {
				base = dayStart
			}
			for n := 0; n < count; n++ {
				times = append(times, base.Add(time.Duration(n)*step).Unix())
			}
			columns["time"] = times
			for _, key := range strings.Split(r.URL.Query().Get(kind), ",") {
				values := []float64{}
				for n := 0; n < count; n++ {
					v := 14.0
					if key == "weather_code" {
						v = 2
					}
					if key == "temperature_2m_min" {
						v = 9
					}
					if kind == "daily" && key == "sunrise" {
						v = float64(dayStart.Add(6 * time.Hour).Unix())
					}
					if kind == "daily" && key == "sunset" {
						v = float64(dayStart.Add(18 * time.Hour).Unix())
					}
					values = append(values, v)
				}
				columns[key] = values
			}
			result[kind] = columns
		}
		raw, _ := json.Marshal(result)
		body = string(raw)
	case strings.HasSuffix(r.URL.Path, "/addresses"):
		body = `{"required_input":"property_id","candidates":[{"id":"p:synthetic","label":"1 Synthetic Street, Test Town"}]}`
	case strings.HasSuffix(r.URL.Path, "/lookups"), strings.Contains(r.URL.Path, "/schedules/"):
		now := time.Now().UTC()
		result := map[string]any{"property_id": "p:synthetic", "address_match": "exact", "evidence_granularity": "property", "date_confidence": "published_calendar", "date_completeness": "limited_horizon", "retrieved_at": now.Format(time.RFC3339), "refresh_due_at": now.Add(24 * time.Hour).Format(time.RFC3339), "collections": []any{map[string]any{"name": "Paper and card", "waste_type": "paper_card", "bin_colour": "blue", "dates": []string{now.AddDate(0, 0, 7).Format("2006-01-02")}, "dates_complete": true}}}
		result["bins"] = result["collections"]
		value := any(result)
		if strings.HasSuffix(r.URL.Path, "/lookups") {
			value = map[string]any{"id": "synthetic-lookup", "status": "done", "result": result}
		}
		raw, _ := json.Marshal(value)
		body = string(raw)
	default:
		body = `{"problem":"not_found"}`
		return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// browserObservationSource gives the fixture's local provider a stable value to publish.
//
// It is a snapshot rather than live observation because the browser tests are about the integration
// lifecycle, not about a radio: the radar has its own viewer fixture.
func browserObservationSource(t *testing.T, service *connections.Service) {
	t.Helper()
	snapshot := observationsmodel.Snapshot{
		At: time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC),
		// Delivery counters, because they are what distinguishes a working sensor from one that has
		// never delivered. A source with identities but zero advertisements is not a realistic
		// fixture: it describes devices heard by something that has not spoken, and the page is
		// right to call that "heard earlier" instead of "in range".
		Sources: []observationsmodel.SourceDescriptor{{
			ID:          "browser-proxy",
			Name:        "Browser proxy",
			Diagnostics: observationsmodel.SourceDiagnostics{Advertisements: 120, Decoded: 118},
		}},
		Identities: []observationsmodel.IdentityView{
			{Key: "aa:bb:cc:dd:ee:01", Stable: true, LastSeen: time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)},
		},
		// Set the way the running service sets it, so the page under test sees a real payload
		// rather than one that happens to omit the gate flag.
		Observing: true,
	}
	if e := connections.WithObservationSource(service, func() (any, error) { return snapshot, nil }); e != nil {
		t.Fatal(e)
	}
}

func browserConnectionService(t *testing.T, ctx context.Context) *connections.Service {
	t.Helper()
	repo, e := repository.OpenIntegrationRepository(t.TempDir(), repository.IntegrationKeyring{ActiveKeyID: "fixture", Keys: map[string]string{"fixture": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))}})
	if e != nil {
		t.Fatal(e)
	}
	files, e := repository.OpenIntegrationDefinitions(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	service, e := connections.NewService(ctx, connections.Options{Repository: repo, Definitions: files, HTTP: browserProvider{}})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if e := service.Close(closeCtx); e != nil {
			t.Error(e)
		}
	})
	return service
}

func TestConnectionsDoNotEnterPublicDevicesOrMCP(t *testing.T) {
	for key, value := range map[string]string{"APP_ENV": "development", "OAUTH_CALLBACK_URL": "http://localhost:4120/api/auth/callback", "JWT_SECRET_KEY": "isolated-public-boundary"} {
		t.Setenv(key, value)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := hubharness.NewFromBridge(t, browserBridge, 2)
	service := browserConnectionService(t, ctx)
	p, e := service.CreateSetup("waste_collection/whenisbins", "", "")
	require.NoError(t, e)
	_, e = service.SearchSetup(p.ID, "XX1 1XX", p.ETag)
	require.NoError(t, e)
	require.Eventually(t, func() bool { var e error; p, e = service.Setup(p.ID); return e == nil && p.Status == "choose" }, 3*time.Second, 10*time.Millisecond)
	p, e = service.SaveSetup(p.ID, "p:synthetic", "Private schedule sentinel", p.ETag)
	require.NoError(t, e)
	require.Eventually(t, func() bool { i, e := service.Instance(p.InstanceID); return e == nil && len(i.Resources) == 1 }, 3*time.Second, 10*time.Millisecond)
	mcp := mcpserver.New(h.Store, h.Store.AppConfig(), metricservices.NewQueryService(h.Store))
	router, e := newRouter(4120, h.EventHub, h.Hub, h.Store, mcp, ctx, WithConnections(service))
	require.NoError(t, e)
	requests := []struct{ method, path, body string }{{"GET", "/api/context/devices", ""}, {"POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`}, {"POST", "/api/mcp", `{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"nodeherder://system-prompt"}}`}}
	for _, request := range requests {
		r := httptest.NewRequest(request.method, request.path, strings.NewReader(request.body))
		r.RemoteAddr = "192.168.1.20:5000" // LAN client: admitted without a token (spec 075)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), `"error"`)
		for _, private := range []string{"Private schedule sentinel", "waste_schedule/v1", "p:synthetic"} {
			require.NotContains(t, w.Body.String(), private)
		}
	}
	denied := httptest.NewRecorder()
	router.ServeHTTP(denied, httptest.NewRequest("GET", "/api/integrations/catalog", nil))
	require.Equal(t, 401, denied.Code)
	state, e := h.Store.LoadHubState()
	require.NoError(t, e)
	wire, e := json.Marshal(state)
	require.NoError(t, e)
	require.NotContains(t, string(wire), "Private schedule sentinel")
	require.NotContains(t, string(wire), "waste_schedule/v1")
}

func TestProviderDevicesExcludedFromPublicContextAndMCP(t *testing.T) {
	for key, value := range map[string]string{"APP_ENV": "development", "OAUTH_CALLBACK_URL": "http://localhost:4120/api/auth/callback", "JWT_SECRET_KEY": "isolated-public-boundary"} {
		t.Setenv(key, value)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := hubharness.NewFromBridge(t, browserBridge, 2)
	private := devices.NewDevice("private-provider-id")
	private.FriendlyName = "Private radar sentinel"
	private.Provider = "esphome"
	private.ConnectionType = "esphome"
	require.NoError(t, h.Store.StoreDevice(private.FriendlyName, private))
	public := publicDevices{source: h.Store}
	mcp := mcpserver.New(public, h.Store.AppConfig(), metricservices.NewQueryService(public))
	router, err := newRouter(4120, h.EventHub, h.Hub, h.Store, mcp, ctx)
	require.NoError(t, err)
	requests := []struct{ method, path, body string }{
		{"GET", "/api/context/devices", ""},
		{"POST", "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"nodeherder://system-prompt"}}`},
	}
	for _, request := range requests {
		r := httptest.NewRequest(request.method, request.path, strings.NewReader(request.body))
		r.RemoteAddr = "192.168.1.20:5000" // LAN client: admitted without a token (spec 075)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "Private radar sentinel")
		require.NotContains(t, w.Body.String(), "private-provider-id")
	}
	// Spec 075 AC-02: the same routes refuse an anonymous client outside the local network.
	for _, request := range requests {
		r := httptest.NewRequest(request.method, request.path, strings.NewReader(request.body))
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = "203.0.113.9:5000"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, 401, w.Code, request.path)
		require.NotContains(t, w.Body.String(), "Private radar sentinel")
	}
	state, err := h.Store.LoadHubState()
	require.NoError(t, err)
	encoded, err := json.Marshal(state)
	require.NoError(t, err)
	require.Contains(t, string(encoded), "Private radar sentinel")
}

func TestSystemHealthRouteRequiresAuthentication(t *testing.T) {
	for key, value := range map[string]string{"APP_ENV": "development", "OAUTH_CALLBACK_URL": "http://localhost:4120/api/auth/callback", "JWT_SECRET_KEY": "isolated-health-boundary"} {
		t.Setenv(key, value)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := hubharness.NewFromBridge(t, browserBridge, 2)
	router, err := newRouter(4120, h.EventHub, h.Hub, h.Store, nil, ctx)
	require.NoError(t, err)

	for _, probe := range []struct{ path, secret string }{
		{"/api/system/health", "uptimeSeconds"},
		{"/metrics", "nodeherder_info"},
	} {
		r := httptest.NewRequest(http.MethodGet, probe.path, nil)
		r.RemoteAddr = "203.0.113.9:5000"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, http.StatusUnauthorized, w.Code, probe.path)
		require.NotContains(t, w.Body.String(), probe.secret)
	}
}

func TestPrometheusMetricsScrapeUsesProtectedServiceToken(t *testing.T) {
	for key, value := range map[string]string{
		"APP_ENV":                "development",
		"OAUTH_CALLBACK_URL":     "http://localhost:4120/api/auth/callback",
		"JWT_SECRET_KEY":         "isolated-metrics-scrape-boundary",
		"SERVICE_CLIENTS":        "scraper",
		"SERVICE_SECRET_scraper": "scrape-secret",
	} {
		t.Setenv(key, value)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := hubharness.NewFromBridge(t, browserBridge, 2)
	router, err := newRouter(4120, h.EventHub, h.Hub, h.Store, nil, ctx)
	require.NoError(t, err)

	tokenRequest := httptest.NewRequest(http.MethodPost, "/api/auth/token", strings.NewReader(`{"client_id":"scraper","client_secret":"scrape-secret"}`))
	tokenRequest.RemoteAddr = "203.0.113.9:5000"
	tokenResponse := httptest.NewRecorder()
	router.ServeHTTP(tokenResponse, tokenRequest)
	require.Equal(t, http.StatusOK, tokenResponse.Code, tokenResponse.Body.String())
	var token struct {
		AccessToken string `json:"access_token"`
	}
	require.NoError(t, json.Unmarshal(tokenResponse.Body.Bytes(), &token))
	require.NotEmpty(t, token.AccessToken)

	scrapeRequest := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	scrapeRequest.RemoteAddr = "203.0.113.9:5000"
	scrapeRequest.Header.Set("Authorization", "Bearer "+token.AccessToken)
	scrapeResponse := httptest.NewRecorder()
	router.ServeHTTP(scrapeResponse, scrapeRequest)
	require.Equal(t, http.StatusOK, scrapeResponse.Code, scrapeResponse.Body.String())
	require.Equal(t, "text/plain; version=0.0.4; charset=utf-8", scrapeResponse.Header().Get("Content-Type"))
	require.Equal(t, "no-store", scrapeResponse.Header().Get("Cache-Control"))
	body := scrapeResponse.Body.String()
	require.Contains(t, body, "nodeherder_info{version=")
	require.Contains(t, body, "nodeherder_hub_status{status=\"unknown\"} 1")
	require.Contains(t, body, "# HELP nodeherder_storage_bytes")
	require.NotContains(t, body, "Test light")
	require.NotContains(t, body, "Test dial")
}

func TestEncryptedStorageCompactionTargetsSkipDegradedAndCompactOpenStores(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	degraded := connections.DegradedService("key_unavailable")
	require.Empty(t, encryptedStorageCompactionTargets(degraded, nil))

	service := browserConnectionService(t, ctx)
	keys := repository.IntegrationKeyring{ActiveKeyID: "fixture", Keys: map[string]string{"fixture": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32))}}
	repo, err := deviceproviders.OpenEnrollments(t.TempDir(), keys)
	require.NoError(t, err)
	manager, err := deviceproviders.NewManager(ctx, repo, map[string]deviceproviders.Driver{})
	require.NoError(t, err)
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer closeCancel()
		if closeErr := manager.Close(closeCtx); closeErr != nil {
			t.Error(closeErr)
		}
	})

	targets := encryptedStorageCompactionTargets(service, manager)
	require.Len(t, targets, 2)
	results, err := compaction.NewOnlineCoordinator(targets...).CompactAll()
	require.NoError(t, err)
	require.Len(t, results, 2)
	require.Equal(t, "integrations", results[0].ID)
	require.Equal(t, "device-providers", results[1].ID)
	require.Equal(t, "Integrations", results[0].Label)
	require.Equal(t, "Device providers", results[1].Label)
}

func TestClearAutomationHistoryRouteRequiresAuthentication(t *testing.T) {
	for key, value := range map[string]string{"APP_ENV": "development", "OAUTH_CALLBACK_URL": "http://localhost:4120/api/auth/callback", "JWT_SECRET_KEY": "isolated-history-boundary"} {
		t.Setenv(key, value)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := hubharness.NewFromBridge(t, browserBridge, 2)
	h.Hub.AutomationHistory().Record(automations.AutomationRun{
		AutomationID: "a", TriggerName: "action", Origin: automations.AutomationOriginManual, Outcome: automations.AutomationOutcomeSuccess,
	})
	router, err := newRouter(4120, h.EventHub, h.Hub, h.Store, nil, ctx)
	require.NoError(t, err)
	for _, request := range []struct{ method, path string }{
		{http.MethodGet, "/api/automations/history/summary"},
		{http.MethodPost, "/api/automations/history/clear"},
	} {
		r := httptest.NewRequest(request.method, request.path, nil)
		r.RemoteAddr = "203.0.113.9:5000"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, http.StatusUnauthorized, w.Code, request.path)
	}
	require.Len(t, h.Hub.AutomationHistory().List("a"), 1)
	require.Equal(t, 1, h.Hub.AutomationHistory().Summary("a").Total)
}

// envString returns a trimmed environment value or fallback when it is empty.
func envString(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

// envInt returns a positive integer environment value or fallback when it is absent or
// invalid. Browser fixtures use it for the worker-specific listen port.
func envInt(key string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key)))
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}
