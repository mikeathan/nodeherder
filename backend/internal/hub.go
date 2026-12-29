package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"node-herder/internal/api"
	"node-herder/internal/auth"
	"node-herder/internal/automations"
	"node-herder/internal/backup"
	"node-herder/internal/controllers"
	"node-herder/internal/deviceproviders"
	"node-herder/internal/deviceproviders/esphome"
	"node-herder/internal/firmware"
	"node-herder/internal/fs"
	"node-herder/internal/hublocation"
	"node-herder/internal/integrations"
	mcpserver "node-herder/internal/mcp/server"
	mcphttp "node-herder/internal/mcp/transport/http"
	"node-herder/internal/meshmap"
	"node-herder/internal/notify"

	metrics "node-herder/internal/metrics/services"
	"node-herder/internal/mqtt"
	"node-herder/internal/observations"
	"node-herder/internal/observations/summaries"
	"node-herder/internal/ratelimiter"
	"node-herder/internal/spatialhistory"
	"node-herder/internal/storage/compaction"
	"node-herder/internal/systemhealth"
	"node-herder/internal/ws"
	devicemodel "node-herder/models/devices"
	observationsmodel "node-herder/models/observations"
	appstore "node-herder/store"
	"node-herder/utils"
	"node-herder/utils/storage"
	"os"
	"path/filepath"
	"time"
)

func registerApi(port int, eventHub ws.EventHub, hub *controllers.HubController, store appstore.AppStore, mcpServer *mcpserver.Server, ctx context.Context, options ...Option) (*api.ApiServer, error) {
	router, err := newRouter(port, eventHub, hub, store, mcpServer, ctx, options...)
	if err != nil {
		return nil, err
	}
	return api.NewHttpServer(port, api.WithContext(ctx), api.WithRouter(router)), nil
}

func newRouter(port int, ws ws.EventHub, hub *controllers.HubController, store appstore.AppStore, mcpServer *mcpserver.Server, ctx context.Context, options ...Option) (*api.Router, error) {

	router := api.NewRouter()
	// Log routes read only the directory the logger writes to (LOGS_DIR), never the working directory.
	fservice := fs.NewLogDirectory(utils.GetLogsDir(), utils.LogExtension)

	// Build OAuth callback URL from env with port substitution
	callbackURL, err := utils.GetAuthCallbackURL(port)
	if err != nil {
		return nil, fmt.Errorf("failed to get OAuth callback URL: %w", err)
	}

	authProvider := auth.NewProvider(auth.WithDefaultJWTConfig(), callbackURL,
		auth.WithRevocationStore(filepath.Join(utils.GetDataDir(), "revoked-sessions.json")))
	// middlewares

	router.UseGlobal(api.CORS)
	router.UseProtected(authProvider.Middleware())
	configuration := optionsConfig{}
	for _, option := range options {
		option(&configuration)
	}
	if configuration.connections != nil {
		api.RegisterIntegrationRoutes(router, configuration.connections)
	}
	api.RegisterESPHomeRoutes(router, configuration.providers)
	var homeSources api.HomeIntegrations
	if configuration.connections != nil {
		homeSources = configuration.connections
	}
	homeLayout := api.NewHomeLayoutHandler(store.AppConfig(), store, homeSources)
	router.GET("/api/home/layout", homeLayout)
	router.PUT("/api/home/layout", homeLayout)
	deviceGroups := api.NewDeviceGroupsHandler(store.AppConfig(), store)
	router.GET("/api/groups", deviceGroups)
	router.PUT("/api/groups", deviceGroups)

	// websocket routing
	router.GET("/ws", api.NewWsHandler(ws))

	// api routing
	// protected routes
	router.POST("/api/metrics/query", api.NewMetricsQueryHandler(ratelimiter.NewWindowRateLimiter(4, 1*time.Second), store))
	router.GET("/api/spatial/history", api.NewSpatialHistoryHandler(func() api.SpatialHistorySource {
		if service := hub.SpatialHistoryService(); service != nil {
			return service
		}
		return nil
	}))
	router.GET("/api/observations/history", api.NewObservationHistoryHandler(func() api.ObservationHistorySource {
		// Captured from the already-resolved configuration rather than re-applying every option
		// per request, which allocated a whole optionsConfig on each call for a static value.
		return configuration.summaryHistory
	}))
	storageUsage := configuration.storageUsage
	if storageUsage == nil {
		// Test routers may omit the shared provider; production always injects one.
		storageUsage = systemhealth.NewStorageUsageProvider(utils.GetDataDir(), utils.GetLogsDir(), func() int { return 0 }, 0)
	}
	router.GET("/api/system/storage", api.NewSystemStorageHandler(storageUsage))
	router.POST("/api/system/storage/compact", api.NewSystemStorageCompactHandler(ratelimiter.NewWindowRateLimiter(1, 10*time.Second), store, storageUsage))
	router.POST("/api/system/storage/compact/all", api.NewSystemStorageCompactAllHandler(ratelimiter.NewWindowRateLimiter(1, 10*time.Second), configuration.databaseCompactor, storageUsage))
	// Position history has its own explicit-cutoff purge route (spec 114); registering it
	// beside storage gives successful deletes the same usage-cache invalidation.
	router.POST("/api/spatial/history/purge", api.NewPurgeSpatialHistoryHandler(ratelimiter.NewWindowRateLimiter(1, 10*time.Second), hub, storageUsage))
	if configuration.backup != nil {
		router.GET("/api/system/backup", api.NewSystemBackupHandler(configuration.backup))
		// Spec 103 maintenance routes: all behind the same protected middleware.
		// Uploads stream past the 1 MiB wrapper under their own 2 GiB cap.
		maintenance := api.NewBackupMaintenance(configuration.backupScheduler, store.AppConfig(),
			ratelimiter.NewWindowRateLimiter(1, 10*time.Second), ratelimiter.NewWindowRateLimiter(1, 10*time.Second), utils.GetDataDir())
		router.GET("/api/system/backup/status", api.NewBackupStatusHandler(maintenance))
		router.POST("/api/system/backup/config", api.NewBackupConfigHandler(maintenance))
		router.POSTStreaming("/api/system/backup/restore/validate", api.NewBackupRestoreValidateHandler(maintenance))
		router.POSTStreaming("/api/system/backup/restore/stage", api.NewBackupRestoreStageHandler(maintenance))
		router.DELETE("/api/system/backup/restore/staged", api.NewBackupRestoreDiscardHandler(maintenance))
	}
	health := configuration.systemHealth
	if health == nil {
		health = systemhealth.NewCollector(systemhealth.Sources{}, "", time.Now())
	}
	router.GET("/api/system/health", api.NewSystemHealthHandler(health))
	router.GET("/metrics", api.NewPrometheusMetricsHandler(health))
	// Zigbee mesh map: on-demand Zigbee2MQTT request/state. Both routes stay
	// protected; refresh is rate-limited and guarded inside the handler.
	meshMapHandler := api.NewZigbeeNetworkMapHandler(configuration.meshMap, ratelimiter.NewDeviceRateLimiter())
	router.GET("/api/zigbee/network-map", meshMapHandler)
	router.POST("/api/zigbee/network-map/refresh", meshMapHandler)
	// Per-device Zigbee2MQTT OTA check (spec 156) and install/abort (spec 157).
	router.POST("/api/zigbee/firmware/check", api.NewZigbeeFirmwareCheckHandler(configuration.firmware))
	router.POST("/api/zigbee/firmware/update", api.NewZigbeeFirmwareUpdateHandler(configuration.firmware))
	router.POST("/api/zigbee/firmware/update/abort", api.NewZigbeeFirmwareAbortHandler(configuration.firmware))
	// Hub location place search (spec 104) and outbound notifications
	// (spec 105): protected like every other system route.
	router.POST("/api/system/hub/location/search", api.NewLocationSearchHandler(ratelimiter.NewWindowRateLimiter(10, time.Minute), hublocation.NewService(nil)))
	if configuration.notify != nil {
		router.GET("/api/system/notify/status", api.NewNotifyStatusHandler(configuration.notify))
		router.POST("/api/system/notify/config", api.NewNotifyConfigHandler(configuration.notify, ratelimiter.NewWindowRateLimiter(10, time.Minute)))
		router.POST("/api/system/notify/test", api.NewNotifyTestHandler(configuration.notify, ratelimiter.NewWindowRateLimiter(3, time.Minute)))
	}
	// Hub-wide electricity tariff for Power-lens cost estimates (spec 153).
	energyTariffLimiter := ratelimiter.NewWindowRateLimiter(10, time.Minute)
	router.POST("/api/system/energy-tariff", api.NewEnergyTariffSaveHandler(configuration.energyTariff, energyTariffLimiter))
	router.DELETE("/api/system/energy-tariff", api.NewEnergyTariffDeleteHandler(configuration.energyTariff, energyTariffLimiter))
	// Public probes are fixed booleans for container healthchecks. Detail stays on the
	// authenticated snapshot above (spec 083).
	router.PublicGET("/healthz", api.NewLivenessHandler())
	router.PublicGET("/readyz", api.NewReadinessHandler(health))
	router.POST("/api/collect", api.NewDataCollectorHandler(hub))
	router.POST("/api/logfile", api.NewLogFileHandler(fservice))
	router.POST("/api/history/purge", api.NewPurgeMetricsHandler(ratelimiter.NewWindowRateLimiter(1, 10*time.Second), store))
	router.POST("/api/automation/trigger", api.NewAutomationTriggerHandler(hub, 1*time.Second))
	router.GET("/api/automations/history/summary", api.NewAutomationHistorySummaryHandler(hub))
	router.POST("/api/automations/history/clear", api.NewClearAutomationHistoryHandler(ratelimiter.NewWindowRateLimiter(1, 10*time.Second), hub))
	var integrationSignals api.AutomationSignalCatalog
	if configuration.connections != nil {
		integrationSignals = configuration.connections
	}
	router.GET("/api/automations/integration-signals", api.NewAutomationSignalsHandler(integrationSignals))
	router.POST("/api/assistant/message", api.NewAssistantMessageHandler(store))
	router.GET("/api/listlogs", api.NewListFileLogsHandler(fservice))
	router.GET("/api/logfiles", api.NewListLogFilesHandler(fservice))
	router.GET("/api/hubstate", api.NewHubStateHandler(store, 15*time.Minute))
	router.GET("/api/assistant/conversations", api.NewAssistantConversationsHandler(store))
	router.GET("/api/assistant/history/:id", api.NewAssistantHistoryHandler(store))
	router.DELETE("/api/assistant/history/:id", api.NewAssistantDeleteHandler(store))

	// Device context and MCP: admitted by ContextAccess rather than the session middleware, so
	// local-network clients keep tokenless access while other clients need a bearer token
	// (spec 075). They are registered as router-public to avoid running authentication twice.
	contextPolicy, policyWarnings := auth.ContextAccessPolicyFromEnv()
	for _, warning := range append(policyWarnings, utils.NetworkConfigWarnings()...) {
		utils.LogWarn(warning)
	}
	utils.LogInfof("MCP/context access: %s", contextPolicy.Mode)
	contextAccess := authProvider.ContextAccess(contextPolicy)
	router.PublicGET("/api/context/devices", contextAccess(api.NewDeviceContextHandler(publicDevices{source: store}, 1*time.Second)))
	router.PublicPOST("/api/auth/token", authProvider.ServiceTokenHandler())

	// MCP routes
	if mcpServer != nil {
		sseHandler := mcphttp.NewSSEHandler(mcpServer)
		context.AfterFunc(ctx, sseHandler.Close)
		router.PublicPOST("/api/mcp", contextAccess(mcphttp.NewMCPHandler(mcpServer, sseHandler)))
		router.PublicGET("/api/mcp", contextAccess(sseHandler))
		router.PublicGET("/api/mcp/events", contextAccess(sseHandler))
	}

	// authentication routes
	router.AddAuthentication(authProvider.OAuth())

	return router, nil
}

func Register(port int, store appstore.AppStore, ctx context.Context, options ...Option) (*api.ApiServer, error) {
	startedAt := time.Now()
	// Applied before anything is constructed rather than only inside the router, because the
	// observation service needs to ask the integration runtime whether observation is wanted —
	// and it starts before routing exists.
	configuration := optionsConfig{}
	for _, option := range options {
		option(&configuration)
	}

	// Validate broker TLS before any background resource starts, so a configuration
	// error returns without leaving an event hub or logger hook running.
	tlsConfig, err := mqtt.TLSConfigFromEnv()
	if err != nil {
		return nil, fmt.Errorf("MQTT TLS configuration: %w", err)
	}
	automations.SetScheduleTimezone(store.AppConfig().HubTimezone())

	eventHub := ws.NewWsHub()
	eventHub.Start()
	context.AfterFunc(ctx, func() { _ = eventHub.Close() })

	utils.RegisterRemoteLoggerHook(eventHub)

	mqtt := mqtt.NewMqttClient(
		mqtt.WithDefaultMqttConfig(),
		mqtt.WithBaseTopic(store.AppConfig().MQTTBaseTopic()),
		mqtt.WithTLSConfig(tlsConfig),
		mqtt.WithTopicAuthority(mqtt.TopicAuthorityFunc(store.HasDeviceFriendlyName)),
	)

	meshMapService := meshmap.NewService(meshmap.Options{
		Clock:   utils.NewRealClock(),
		Timeout: meshmap.DefaultRequestTimeout,
		Send: func(transaction string) error {
			if !mqtt.Status().Connected {
				return meshmap.ErrMQTTUnavailable
			}
			payload, err := json.Marshal(struct {
				Type        string `json:"type"`
				Routes      bool   `json:"routes"`
				Transaction string `json:"transaction"`
			}{Type: "raw", Routes: false, Transaction: transaction})
			if err != nil {
				return err
			}
			mqtt.Publish("bridge/request/networkmap", payload)
			return nil
		},
		Broadcast: func(state meshmap.State) {
			if err := eventHub.Broadcast(ws.ZigbeeNetworkMap, state); err != nil {
				utils.LogWarnf("Failed to broadcast zigbee network map: %v", err)
			}
		},
	})

	firmwareService := firmware.NewService(firmware.Options{
		Clock: utils.NewRealClock(),
		Lookup: func(id string) (*devicemodel.Device, error) {
			return store.FindDeviceById(id)
		},
		Send: func(deviceID string, transaction string) error {
			if !mqtt.Status().Connected {
				return fmt.Errorf("mqtt is not connected")
			}
			payload, err := json.Marshal(struct {
				ID          string `json:"id"`
				Transaction string `json:"transaction"`
			}{ID: deviceID, Transaction: transaction})
			if err != nil {
				return err
			}
			mqtt.Publish("bridge/request/device/ota_update/check", payload)
			return nil
		},
		OnChecking: func(deviceID string, summary *devicemodel.FirmwareSummary) {
			update := devicemodel.NewUpdatePackage(deviceID)
			// A checking marker is not a device liveness report: leave last_seen
			// empty so clients do not treat it as a fresh device report.
			update.LastSeen = ""
			update.Firmware = summary
			if err := eventHub.Broadcast(ws.DeviceUpdated, update); err != nil {
				utils.LogWarnf("Failed to broadcast firmware checking state: %v", err)
			}
		},
		OnComplete: func(deviceID string, check devicemodel.FirmwareCheck) {
			device, err := store.FindDeviceById(deviceID)
			if err != nil || device == nil {
				utils.LogDebugf("firmware check completed for missing device %s", deviceID)
				return
			}
			summary, changed := device.SetFirmwareCheck(check)
			if !changed {
				return
			}
			update := devicemodel.NewUpdatePackage(deviceID)
			update.LastSeen = ""
			update.Firmware = summary
			if err := eventHub.Broadcast(ws.DeviceUpdated, update); err != nil {
				utils.LogWarnf("Failed to broadcast firmware check result: %v", err)
			}
			if err := store.StoreDevice(device.GetFriendlyName(), device); err != nil {
				utils.LogErrorf("Failed to store firmware check result for %s: %v", deviceID, err)
			}
		},
		List: func() ([]*devicemodel.Device, error) {
			return store.AllDevices()
		},
		SendUpdate: func(deviceID string, abort bool, transaction string) error {
			if !mqtt.Status().Connected {
				return fmt.Errorf("mqtt is not connected")
			}
			topic := "bridge/request/device/ota_update/update"
			if abort {
				topic = "bridge/request/device/ota_update/update/abort"
			}
			payload, err := json.Marshal(struct {
				ID          string `json:"id"`
				Transaction string `json:"transaction"`
			}{ID: deviceID, Transaction: transaction})
			if err != nil {
				return err
			}
			mqtt.Publish(topic, payload)
			return nil
		},
		OnUpdateStatus: func(deviceID string, summary *devicemodel.FirmwareSummary) {
			update := devicemodel.NewUpdatePackage(deviceID)
			update.LastSeen = ""
			update.Firmware = summary
			if err := eventHub.Broadcast(ws.DeviceUpdated, update); err != nil {
				utils.LogWarnf("Failed to broadcast firmware update status: %v", err)
			}
		},
	})

	public := publicDevices{source: store}
	querier := metrics.NewQueryService(public)
	var mcpOptions []mcpserver.Option
	if configuration.connections != nil {
		mcpOptions = append(mcpOptions, mcpserver.WithIntegrations(integrations.NewMCPSource(configuration.connections)))
	}
	mcpServer := mcpserver.New(public, store.AppConfig(), querier, mcpOptions...)

	utils.LogInfo("Initializing MCP Server")
	if err := mcpServer.Initialize(); err != nil {
		utils.LogErrorf("Failed to initialize MCP server: %v", err)
	}

	// Outbound notifications (spec 105): one dispatcher shared by the
	// automation engine (notify actions), the health watcher below, and
	// the status/config/test routes. Config reads go through the settings
	// cache provider, so saves apply live with no restart.
	notifyDispatcher := notify.NewDispatcher(store.AppConfig().LoadNotifyConfig, utils.NewRealClock())
	deviceAlertWatcher := notify.NewDeviceWatcher(notifyDispatcher, store.AppConfig().LoadNotifyConfig, utils.NewRealClock())
	// Sun triggers (spec 104): the handler reads the saved place and
	// resolves the host device fresh at fire time through the store.
	automationHandlers := automations.DefaultAutomationHandlers(ctx,
		automations.WithSunLocationProvider(store.AppConfig().HubLocation),
		automations.WithSunDeviceLookup(store.FindDeviceById),
	)
	controllerOpts := []controllers.HubControllerOption{
		controllers.WithContext(ctx),
		controllers.WithMeshMap(meshMapService),
		controllers.WithFirmware(firmwareService),
		controllers.WithAutomationHandlers(automationHandlers),
		controllers.WithAutomationNotifier(func(nctx context.Context, n automations.Notification) error {
			return notifyDispatcher.Send(nctx, notify.Message{Title: n.Title, Body: n.Body, Priority: n.Priority})
		}),
		controllers.WithDeviceAlertObserver(deviceAlertWatcher),
	}
	if configuration.connections != nil {
		controllerOpts = append(controllerOpts, controllers.WithAutomationIntegrationSignals(configuration.connections))
	}
	controllerOpts = append(controllerOpts, controllers.WithMCPServer(mcpServer))
	// Run history persistence is optional/observational: if the database cannot be
	// opened, the controller continues with in-memory history and the error is logged.
	var historyStore *automations.RunHistoryStore
	if opened, openErr := automations.OpenRunHistoryStore(); openErr != nil {
		utils.LogWarnf("automation run history: persistence disabled: %v", openErr)
	} else {
		historyStore = opened
		controllerOpts = append(controllerOpts, controllers.WithAutomationHistoryStore(historyStore))
	}
	var spatialRepo *spatialhistory.Store
	if repo, err := spatialhistory.NewStore(); err != nil {
		utils.LogErrorf("spatial history: open store: %v", err)
	} else {
		spatialRepo = repo
		recorder := spatialhistory.NewRecorder(repo, store.AppConfig().GetDeviceConfigCache().IsMetricsEnabled, utils.NewRealClock())
		recorder.Start()
		controllerOpts = append(controllerOpts, controllers.WithSpatialRecorder(recorder))
	}
	// One-time recipe migration into DATA_DIR (spec 106): production
	// composition root only, so test harnesses with temp DATA_DIRs never
	// ingest a developer checkout's legacy recipes. Never blocks startup;
	// legacy files remain as the recovery source on failure.
	if migrated, err := automations.MigrateLegacyAutomations(automations.LegacyAutomationDir, automations.AutomationsDir()); err != nil {
		utils.LogWarnf("automation recipe migration incomplete (%d copied): %v", migrated, err)
	} else if migrated > 0 {
		utils.LogInfof("migrated %d automation recipes into DATA_DIR/automations", migrated)
	}
	hub := controllers.RegisterHubController(eventHub, store, mqtt, controllerOpts...)
	if hub == nil {
		// The controller closes the injected history store when registration
		// fails; closing it again could race a retryable close.
		return nil, fmt.Errorf("failed to register hub controller")
	}
	// Live observation state is memory-only; a restart loses the live view and nothing else.
	// Daily evidence is the exception: it is stored so classification can reason across days,
	// which is the whole point of spec 065.
	observationDeps := observations.Deps{
		Store:       store.AppConfig(),
		Calibration: store.AppConfig().ObservationCalibration,
		Clock:       utils.NewRealClock(),
		// A saturated queue must be observable rather than silent: the counter reaches the
		// per-source diagnostics the viewer renders (NH-06).
		Dropped: func() { utils.LogLocalDebug("Observations queue full; a batch was dropped") },
		Publish: func(snapshot observationsmodel.Snapshot) {
			if err := eventHub.Broadcast(ws.Observations, snapshot); err != nil {
				utils.LogLocalWarnf("Failed to broadcast observations: %v", err)
			}
		},
	}
	// Evidence storage is optional by design. If it cannot be opened, the viewer still works: it
	// falls back to the first-packet pre-filter, which is the same state as a first-day install.
	// Refusing to start would turn a decomposition problem into an outage.
	var summaryRecorder *observations.SummarisingRecorder
	var summaryStore *summaries.Store
	if opened, err := summaries.Open(); err != nil {
		utils.LogErrorf("observation summaries: open store, classification disabled: %v", err)
	} else {
		summaryStore = opened
		summaryRecorder = observations.NewSummarisingRecorder(opened, utils.NewRealClock())
		summaryRecorder.Start()
		observationDeps.History = opened
		observationDeps.Transitions = opened
		observationDeps.Recorder = summaryRecorder
		options = append(options, WithObservationHistory(opened))
	}
	// Observation runs only while an integration wants it. The gate is wired before construction
	// because the service reads it from the first advertisement, and a hub with no integration
	// configured observes nothing — which is the default, not a special case.
	if configuration.connections != nil {
		observationDeps.Active = integrations.ObservationEnabled(configuration.connections)
	}
	observationService := observations.NewService(observationDeps)
	observationService.Start(ctx)
	// The runtime publishes the hub's live view instead of re-deriving it: the aggregation already
	// happened here, and reading it twice would give the integration a different answer.
	if configuration.connections != nil {
		if e := integrations.WithObservationSource(configuration.connections, func() (any, error) {
			return observationService.Snapshot(), nil
		}); e != nil {
			utils.LogErrorf("observation integration source: %v", e)
		}
	}
	registerObservationHandlers(eventHub, store.AppConfig())
	providerManager := startDeviceProviders(ctx, hub, observationService)
	if providerManager != nil {
		hub.SetProviderCommands(providerManager)
		options = append(options, WithDeviceProviders(providerManager))
	}
	storageUsage := systemhealth.NewStorageUsageProvider(
		utils.GetDataDir(),
		utils.GetLogsDir(),
		func() int { return int(store.AppConfig().HistoryRetention().Hours() / 24) },
		int(spatialhistory.Retention.Hours()/24),
	)
	healthSources := systemhealth.Sources{
		MQTT: func() systemhealth.MQTTTelemetry {
			status := mqtt.Status()
			return systemhealth.MQTTTelemetry{
				Connected:          status.Connected,
				Reconnects:         status.Reconnects,
				LastConnectedAt:    status.LastConnectedAt,
				LastErrorAt:        status.LastErrorAt,
				LastError:          status.LastError,
				LastMessageAt:      status.LastMessageAt,
				BridgeState:        status.BridgeState,
				BridgeStateAt:      status.BridgeStateAt,
				LastDevicesAt:      status.LastDevicesAt,
				ConnectAttemptedAt: status.ConnectAttemptedAt,
			}
		},
		Storage: storageUsage.Usage,
		Maintenance: func() systemhealth.MaintenanceTelemetry {
			status := store.MetricsMaintenance()
			return systemhealth.MaintenanceTelemetry{
				LastStartedAt:  status.LastStartedAt,
				LastFinishedAt: status.LastFinishedAt,
				LastError:      status.LastError,
				WriteCount:     status.WriteCount,
				WriteFailures:  status.WriteFailures,
				FlushCount:     status.FlushCount,
				QueryCount:     status.QueryCount,
				PrunedReadings: status.PrunedReadings,
				LastWriteAt:    status.LastWriteAt,
				LastWriteError: status.LastWriteError,
				MigrationState: status.MigrationState,
				MigrationError: status.MigrationError,
				RollupState:    status.RollupState,
				RollupThrough:  status.RollupThrough,
				RollupFailures: status.RollupFailures,
				RollupError:    status.RollupError,
			}
		},
		Lanes: func() systemhealth.LanesStatus {
			stats := hub.LaneStats()
			return systemhealth.LanesStatus{
				Busy:     stats.Busy,
				Queued:   stats.Queued,
				Capacity: stats.Capacity,
				Rejected: stats.Rejected,
			}
		},
		WebSocket: func() systemhealth.WebSocketStatus {
			diagnostics := eventHub.Diagnostics()
			return systemhealth.WebSocketStatus{
				SessionErrors:   diagnostics.SessionErrors,
				ClientDrops:     diagnostics.ClientDrops,
				DroppedFrames:   diagnostics.DroppedFrames,
				OversizedFrames: diagnostics.OversizedFrames,
			}
		},
	}
	if configuration.connections != nil {
		healthSources.Integrations = func() systemhealth.IntegrationsTelemetry {
			status := configuration.connections.Status()
			return systemhealth.IntegrationsTelemetry{
				Available:  status.Available,
				Error:      status.Error,
				QueueDepth: status.QueueDepth,
				Running:    status.Running,
				Capacity:   status.Capacity,
			}
		}
	}
	healthSources.Notifications = func() systemhealth.NotificationsTelemetry {
		status := notifyDispatcher.Status()
		return systemhealth.NotificationsTelemetry{
			Configured:      status.Configured,
			LastError:       status.LastError,
			LastSentAt:      status.LastSentAt,
			SentCount:       status.SentCount,
			SuppressedCount: status.SuppressedCount,
		}
	}
	healthCollector := systemhealth.NewCollector(healthSources, configuration.version, startedAt)
	healthMonitor := systemhealth.NewMonitor(healthCollector, utils.NewRealClock(), 0, func(snapshot systemhealth.Snapshot) error {
		return eventHub.Broadcast(ws.SystemHealth, snapshot)
	})
	healthMonitor.Start(ctx)
	context.AfterFunc(ctx, healthMonitor.Wait)
	// Health-transition alerts (spec 105): polls the same collector the
	// monitor broadcasts, sends only on component transitions.
	notifyWatcher := notify.NewWatcher(
		func() systemhealth.Snapshot { return healthCollector.Snapshot(time.Now()) },
		notifyDispatcher,
		store.AppConfig().LoadNotifyConfig,
		utils.NewRealClock(), 0,
	)
	notifyWatcher.Start(ctx)
	context.AfterFunc(ctx, notifyWatcher.Wait)
	deviceAlertWatcher.Start(ctx)
	context.AfterFunc(ctx, func() {
		deviceAlertWatcher.Shutdown()
		deviceAlertWatcher.Wait()
	})
	eventHub.OnLoadSystemHealth(func() (interface{}, error) {
		return healthCollector.Snapshot(time.Now()), nil
	})
	options = append(options, WithSystemHealth(healthCollector), WithStorageUsage(storageUsage), WithMeshMap(meshMapService), WithFirmware(firmwareService))

	// Online compaction covers every key-value database plus the lifecycle-gated
	// encrypted integration and device-provider databases (spec 118).
	compactionTargets := make([]compaction.OnlineDatabase, 0, 9)
	if compactor, ok := store.(appstore.DatabaseCompactor); ok {
		for _, target := range []struct{ id, label string }{
			{"metrics", "Metrics database"},
			{"devices", "Device state"},
			{"settings", "Hub settings"},
			{"assistant", "Assistant conversations"},
		} {
			target := target
			compactionTargets = append(compactionTargets, compaction.OnlineDatabase{
				ID: target.id, Label: target.label,
				Compact: func() (storage.CompactionResult, error) {
					return compactor.CompactDatabase(target.id)
				},
			})
		}
	}
	if spatialRepo != nil {
		compactionTargets = append(compactionTargets, compaction.OnlineDatabase{
			ID: "spatial", Label: "Spatial history",
			Compact: spatialRepo.Compact,
		})
	}
	if summaryStore != nil {
		compactionTargets = append(compactionTargets, compaction.OnlineDatabase{
			ID: "observation-summaries", Label: "Observation summaries",
			Compact: summaryStore.Compact,
		})
	}
	if history := hub.AutomationHistory(); history != nil && hub.AutomationHistoryStore() != nil {
		compactionTargets = append(compactionTargets, compaction.OnlineDatabase{
			ID: "automation-history", Label: "Automation run history",
			Compact: history.Compact,
		})
	}
	compactionTargets = append(compactionTargets, encryptedStorageCompactionTargets(configuration.connections, providerManager)...)
	options = append(options, WithDatabaseCompactor(compaction.NewOnlineCoordinator(compactionTargets...)))

	// Every repository that owns household state contributes one snapshot source. Device
	// snapshots are included by the store (spec 102); bridge inventory is memory-only and
	// rebuilt from retained MQTT messages, so it stays absent.
	backupSources := store.BackupSources()
	// Automation recipes are plain files under DATA_DIR since spec 106;
	// the directory source expands to data/automations/*.json entries.
	backupSources = append(backupSources, backup.Source{
		Name:     "automations",
		File:     automations.AutomationsDir(),
		Optional: true,
	})
	if store := hub.AutomationHistoryStore(); store != nil {
		backupSources = append(backupSources, backup.Source{Name: "automation-history.db", Snapshotter: store})
	}
	if spatialRepo != nil {
		backupSources = append(backupSources, backup.Source{Name: "spatial.db", Snapshotter: spatialRepo})
	}
	if summaryStore != nil {
		backupSources = append(backupSources, backup.Source{Name: "observation-summaries.db", Snapshotter: summaryStore})
	}
	if configuration.connections != nil {
		backupSources = append(backupSources, backup.Source{Name: "integrations.db", Snapshotter: configuration.connections})
	}
	if providerManager != nil {
		backupSources = append(backupSources, backup.Source{Name: "device-providers/integrations.db", Snapshotter: providerManager})
	}
	backupService := backup.NewService(configuration.version, "configs", backupSources...)
	backupScheduler := backup.NewScheduler(backupService, backup.BackupsDir(utils.GetDataDir()), utils.NewRealClock())
	scheduleConfig := backup.ScheduleConfig{Enabled: false, RetentionCount: 7}
	if cache := store.AppConfig(); cache != nil {
		saved := cache.LoadBackupConfig()
		scheduleConfig = backup.ScheduleConfig{Enabled: saved.Enabled, RetentionCount: saved.RetentionCount}
	}
	// The scheduler starts only after registration succeeds (below) and stops
	// via a shutdown hook ordered before the store close, so an in-flight run
	// can never snapshot a closing store (spec 103 review).
	options = append(options, WithBackup(backupService), WithBackupScheduler(backupScheduler))
	broadcastAppConfig := func(label string) {
		config, err := store.AppConfig().LoadAppConfig()
		if err != nil {
			utils.LogWarnf("broadcast %s: %v", label, err)
			return
		}
		if err := eventHub.Broadcast(ws.AppConfig, config); err != nil {
			utils.LogWarnf("broadcast %s: %v", label, err)
		}
	}
	options = append(options, WithNotify(&api.NotifyMaintenance{
		Config:               store.AppConfig(),
		Dispatcher:           notifyDispatcher,
		OnConfigSaved:        deviceAlertWatcher.Reset,
		BroadcastConvergence: func() { broadcastAppConfig("notification settings") },
	}))
	options = append(options, WithEnergyTariff(&api.EnergyTariffMaintenance{
		Config:               store.AppConfig(),
		BroadcastConvergence: func() { broadcastAppConfig("energy tariff") },
	}))

	server, err := registerApi(port, eventHub, hub, store, mcpServer, ctx, options...)
	if err != nil {
		_ = meshMapService.Close()
	}
	if err != nil && providerManager != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = providerManager.Close(closeCtx)
	}
	if err != nil {
		if history := hub.AutomationHistory(); history != nil {
			if closeErr := history.Close(); closeErr != nil {
				utils.LogWarnf("close automation history after failed server registration: %v", closeErr)
			}
		}
	}
	// A failed registration returns a nil server, so shutdown hooks may only be attached once it
	// succeeded. Close the recorder directly in the failure path instead, or the day in progress
	// would be lost and the database left locked.
	if summaryRecorder != nil {
		if err == nil {
			server.AddShutdownHook(func(hookCtx context.Context) error {
				// The observation service reads the summary store on its classification pass, so it
				// must stop before the store closes. Without this ordering a shutdown would close
				// the database underneath an in-flight read and turn a clean exit into a burst of
				// errors from a closed file.
				//
				// Bounded rather than unbounded: the worker stops on its own context, but a failed
				// Listen never cancels that context, so waiting forever there would hang the
				// shutdown instead of completing it. A timeout is logged because it means the
				// ordering did not hold and the close below may race a read.
				if !observationService.WaitContext(hookCtx) {
					utils.LogErrorf("observation service did not stop before the summary store closed")
				}
				// The recorder owns the store's lifetime; closing it flushes the day in progress
				// and releases the database, in that order.
				summaryRecorder.Close()
				return nil
			})
		} else {
			observationService.Wait()
			summaryRecorder.Close()
		}
	}
	if err == nil {
		if sweepErr := backup.SweepBackupsDir(backup.BackupsDir(utils.GetDataDir())); sweepErr != nil {
			utils.LogWarnf("sweep leftover backup temp files failed: %v", sweepErr)
		}
		backupScheduler.Start(scheduleConfig)
		server.AddShutdownHook(backupScheduler.Stop)
	}
	if err == nil && providerManager != nil {
		server.AddShutdownHook(providerManager.Close)
	}
	if err == nil && configuration.connections != nil {
		configuration.connections.SetPublicationObserver(func(event integrations.PublicationEvent) {
			hub.HandleIntegrationPublication(automations.IntegrationPublication{
				InstanceID: event.InstanceID, ContractVersion: event.ContractVersion,
				Revision: event.Revision, Resource: event.Resource, At: event.At,
			})
		})
		configuration.connections.SetSignalConfigObserver(func(event integrations.SignalConfigChange) {
			hub.HandleIntegrationSignalChange(event.InstanceID, event.Removed)
		})
		server.AddShutdownHook(func(context.Context) error {
			configuration.connections.SetPublicationObserver(nil)
			configuration.connections.SetSignalConfigObserver(nil)
			return nil
		})
	}
	if err == nil {
		server.AddShutdownHook(func(context.Context) error { return meshMapService.Close() })
		server.AddShutdownHook(func(context.Context) error { return firmwareService.Close() })
		server.AddShutdownHook(func(hookCtx context.Context) error {
			deviceAlertWatcher.Shutdown()
			if !deviceAlertWatcher.WaitContext(hookCtx) {
				utils.LogErrorf("device alert watcher did not stop before shutdown timeout")
			}
			return nil
		})
		// Stop lanes and flush persisted automation history before the store closes.
		server.AddShutdownHook(hub.Shutdown)
	}
	if err == nil {
		switch closer := store.(type) {
		case appstore.ContextCloser:
			server.AddShutdownHook(closer.CloseContext)
		case interface{ Close() error }:
			server.AddShutdownHook(func(context.Context) error { return closer.Close() })
		}
	}
	return server, err
}

type optionsConfig struct {
	connections       *integrations.Service
	providers         *deviceproviders.Manager
	summaryHistory    api.ObservationHistorySource
	systemHealth      *systemhealth.Collector
	storageUsage      *systemhealth.StorageUsageProvider
	databaseCompactor api.DatabaseCompactor
	backup            *backup.Service
	backupScheduler   *backup.Scheduler
	notify            *api.NotifyMaintenance
	energyTariff      *api.EnergyTariffMaintenance
	meshMap           *meshmap.Service
	firmware          *firmware.Service
	version           string
}

// WithSystemHealth injects the collector shared by the HTTP route and WS event.
func WithSystemHealth(collector *systemhealth.Collector) Option {
	return func(c *optionsConfig) { c.systemHealth = collector }
}

// WithStorageUsage injects the cached filesystem report shared by both routes.
func WithStorageUsage(provider *systemhealth.StorageUsageProvider) Option {
	return func(c *optionsConfig) { c.storageUsage = provider }
}

// WithDatabaseCompactor injects the online all-database compaction coordinator.
func WithDatabaseCompactor(compactor api.DatabaseCompactor) Option {
	return func(c *optionsConfig) { c.databaseCompactor = compactor }
}

// WithBackup injects the archive service used by the protected backup route.
func WithBackup(service *backup.Service) Option {
	return func(c *optionsConfig) { c.backup = service }
}

// WithBackupScheduler injects the scheduled-backup scheduler shared by the
// status/config routes (spec 103). It may be nil in test routers.
func WithBackupScheduler(scheduler *backup.Scheduler) Option {
	return func(c *optionsConfig) { c.backupScheduler = scheduler }
}

// WithNotify injects the notification maintenance bundle (settings +
// dispatcher) shared by the status/config/test routes (spec 105).
func WithNotify(maintenance *api.NotifyMaintenance) Option {
	return func(c *optionsConfig) { c.notify = maintenance }
}

// WithEnergyTariff injects the hub-wide energy tariff maintenance bundle shared by the
// save and clear routes (spec 153).
func WithEnergyTariff(maintenance *api.EnergyTariffMaintenance) Option {
	return func(c *optionsConfig) { c.energyTariff = maintenance }
}

// WithMeshMap injects the Zigbee mesh map service shared by the API routes
// and the MQTT response handler.
func WithMeshMap(service *meshmap.Service) Option {
	return func(c *optionsConfig) { c.meshMap = service }
}

// WithFirmware injects the Zigbee2MQTT OTA check service shared by the check
// route and the MQTT response handler (spec 156).
func WithFirmware(service *firmware.Service) Option {
	return func(c *optionsConfig) { c.firmware = service }
}

// WithVersion sets the backend version reported by system health.
func WithVersion(version string) Option {
	return func(c *optionsConfig) { c.version = version }
}

// WithObservationHistory adds the protected observation history route.
func WithObservationHistory(source api.ObservationHistorySource) Option {
	return func(c *optionsConfig) { c.summaryHistory = source }
}

// Option composes optional features without expanding AppStore or device test doubles.
type Option func(*optionsConfig)

// WithConnections adds protected connection routes without changing AppStore or device payloads.
func WithConnections(service *integrations.Service) Option {
	return func(c *optionsConfig) { c.connections = service }
}

// WithDeviceProviders supplies the independently owned device provider manager.
func WithDeviceProviders(manager *deviceproviders.Manager) Option {
	return func(c *optionsConfig) { c.providers = manager }
}

// encryptedStorageCompactionTargets registers the encrypted integration and
// device-provider databases only when their owners actually opened storage.
// Degraded or absent optional stores are not advertised as empty targets.
func encryptedStorageCompactionTargets(service *integrations.Service, providers *deviceproviders.Manager) []compaction.OnlineDatabase {
	targets := make([]compaction.OnlineDatabase, 0, 2)
	if service != nil && service.StorageAvailable() {
		targets = append(targets, compaction.OnlineDatabase{
			ID: "integrations", Label: "Integrations",
			Compact: service.Compact,
		})
	}
	if providers != nil {
		targets = append(targets, compaction.OnlineDatabase{
			ID: "device-providers", Label: "Device providers",
			Compact: providers.Compact,
		})
	}
	return targets
}

func startDeviceProviders(ctx context.Context, pipeline *controllers.HubController, observations *observations.Service) *deviceproviders.Manager {
	data := os.Getenv("DATA_DIR")
	if data == "" {
		data = "./data"
	}
	repo, err := deviceproviders.OpenConfiguredEnrollments(data)
	if err != nil {
		utils.LogErrorf("Device provider storage unavailable; check key and data paths: %v", err)
		return nil
	}
	driver := esphome.NewDriver(pipeline)
	// Observation is opt-in per hub: a nil service keeps every provider state-only.
	if observations != nil {
		driver = driver.WithObservationConsumer(observations)
	}
	manager, err := deviceproviders.NewManager(ctx, repo, map[string]deviceproviders.Driver{esphome.ProviderName: driver})
	if err != nil {
		_ = repo.Close()
		utils.LogError("Device provider startup unavailable; check saved configuration and keys")
		return nil
	}
	return manager
}
