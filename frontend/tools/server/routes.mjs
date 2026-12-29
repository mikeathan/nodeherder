/* eslint-disable no-console */
import {
  hubStatePayload,
  resetFirmwareFixtures,
  resetPermitJoin,
  clearAllAutomationHistory,
  getAutomationHistoryTotals,
  automationMap,
  getAutomations,
} from './state.mjs';
import { appendAutomationRun } from './state.mjs';
import { createMockToken } from './utils.mjs';
import { registerHistoryRoute } from './history.mjs';
import { getMetricsForDevice } from './metrics-mock.mjs';
import { registerHomeRoutes } from './home.mjs';
import { getAutomationSignalCatalog } from './automation-signals.mjs';
import {
  broadcastMessage,
  broadcastObservationSnapshot,
  resetObservationDecisions,
  resetSystemHealth,
  setObservationEnabled,
  setSystemHealthDegraded,
} from './ws.mjs';
import { CORS_ORIGIN } from './config.mjs';

/** Increases on every fixture state change, so a test can prove which snapshot it observed. */
let fixtureVersion = 0;

const defaultNotifyConfig = () => ({
  enabled: false,
  serverUrl: 'https://ntfy.sh',
  topic: '',
  healthAlerts: true,
  deviceOfflineAlerts: false,
  deviceBatteryAlerts: false,
});

const meshMapFixture = () => ({
  nodes: [
    { id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName: 'Coordinator', model: 'CC1352P_2', manufacturer: 'Texas Instruments' },
    { id: '0x0000000000000009', networkAddress: 0x0009, type: 'router', friendlyName: 'Test Light 4', model: 'LED1545G12', manufacturer: 'IKEA' },
    { id: '0x0000000000000013', networkAddress: 0x0013, type: 'end_device', friendlyName: 'Test Presence Automation', model: 'E1', manufacturer: 'Acme' },
    { id: '0x00000000000000ff', networkAddress: 0x00ff, type: 'end_device', friendlyName: 'Attic Sensor', model: 'Unknown', manufacturer: '' },
  ],
  links: [
    { source: '0x0000000000000000', target: '0x0000000000000009', lqi: 142 },
    { source: '0x0000000000000009', target: '0x0000000000000013', lqi: 42 },
    { source: '0x0000000000000009', target: '0x00000000000000ff', lqi: 70 },
  ],
});
let meshMapState = {
  status: 'ready',
  map: meshMapFixture(),
  updatedAt: new Date().toISOString(),
};
let meshMapTimer = null;
const firmwareCheckTimers = new Map();
const firmwareUpdateTimers = new Map();

function clearFirmwareTimers() {
  for (const timer of firmwareCheckTimers.values()) clearTimeout(timer);
  firmwareCheckTimers.clear();
  for (const timers of firmwareUpdateTimers.values()) {
    for (const timer of timers) clearTimeout(timer);
  }
  firmwareUpdateTimers.clear();
}

function trackFirmwareUpdateTimer(deviceId, timer) {
  const timers = firmwareUpdateTimers.get(deviceId) ?? new Set();
  timers.add(timer);
  firmwareUpdateTimers.set(deviceId, timers);
  return timer;
}

export function registerRoutes(app) {
  // Notification fixture state (spec 105): stateful config + counters so the settings
  // section can save, test-send and read status against the mock hub.
  let energyTariff = hubStatePayload?.config?.hub?.energyTariff ?? null;
  let notifyConfig = defaultNotifyConfig();
  let notifySent = 0;
  let notifySuppressed = 0;
  let notifyLastSentAt = null;
  registerHomeRoutes(app, () => hubStatePayload);
  app.get('/api/__test/health', (_req, res) =>
    res.json({ fixture: 'nodeherder-node-browser', run_id: process.env.NODEHERDER_E2E_RUN_ID ?? 'manual-mock' })
  );
  // The mock server outlives a single spec, so state written by one test would be visible to the
  // next. Tests that mutate state reset here to start from the fixture.
  app.post('/api/__test/reset', (_req, res) => {
    resetObservationDecisions();
    resetSystemHealth();
    energyTariff = null;
    notifyConfig = defaultNotifyConfig();
    notifySent = 0;
    notifySuppressed = 0;
    notifyLastSentAt = null;
    resetPermitJoin();
    if (hubStatePayload?.config?.hub) {
      hubStatePayload.config.hub.energyTariff = energyTariff;
      hubStatePayload.config.hub.notify = notifyConfig;
      broadcastMessage('appConfig', hubStatePayload.config);
    }
    if (meshMapTimer) clearTimeout(meshMapTimer);
    meshMapTimer = null;
    meshMapState = { status: 'ready', map: meshMapFixture(), updatedAt: new Date().toISOString() };
    clearFirmwareTimers();
    resetFirmwareFixtures();
    res.json({ reset: true, version: ++fixtureVersion });
  });
  // Spec 137: on-demand Zigbee mesh map fixture. State changes broadcast exactly
  // like the hub's validated websocket event so open tabs converge.
  app.get('/api/zigbee/network-map', (_req, res) =>
    res.set('Cache-Control', 'private, no-store').json(meshMapState)
  );
  app.post('/api/zigbee/network-map/refresh', (req, res) => {
    if (meshMapState.status === 'requesting') {
      return res.status(409).set('Cache-Control', 'private, no-store').json({ error: 'request_in_progress' });
    }
    meshMapState = {
      ...meshMapState,
      status: 'requesting',
      requestedAt: new Date().toISOString(),
    };
    broadcastMessage('zigbeeNetworkMap', meshMapState);
    if (meshMapTimer) clearTimeout(meshMapTimer);
    meshMapTimer = setTimeout(() => {
      meshMapTimer = null;
      meshMapState = { status: 'ready', map: meshMapFixture(), updatedAt: new Date().toISOString() };
      broadcastMessage('zigbeeNetworkMap', meshMapState);
    }, 120);
    res.status(202).set('Cache-Control', 'private, no-store').json(meshMapState);
  });
  // Spec 156: mock per-device firmware check. Accepts eligible online devices,
  // broadcasts the transient checking marker, then completes after a short delay.
  app.post('/api/zigbee/firmware/check', (req, res) => {
    const noStore = (status, body) =>
      res.status(status).set('Cache-Control', 'private, no-store').json(body);
    const deviceId = typeof req.body?.deviceId === 'string' ? req.body.deviceId.trim() : '';
    if (!deviceId || deviceId.length > 256) return noStore(400, { error: 'invalid_request' });
    const device = hubStatePayload?.devices?.find((candidate) => candidate.id === deviceId);
    if (!device || device.connection_type !== 'mqtt' || device.provider) {
      return noStore(404, { error: device ? 'not_zigbee_device' : 'device_not_found' });
    }
    const firmware = device.firmware;
    if (!firmware || !firmware.otaSupported) return noStore(409, { error: 'not_supported' });
    if (device.availability !== 'online') return noStore(409, { error: 'device_offline' });
    if (firmware.state === 'updating') return noStore(409, { error: 'device_updating' });
    if (firmwareCheckTimers.has(deviceId) || firmware.check?.status === 'checking') {
      return noStore(409, { error: 'check_in_progress' });
    }
    device.firmware = { ...firmware, check: { status: 'checking' } };
    fixtureVersion++;
    broadcastMessage('deviceUpdated', {
      id: deviceId,
      last_seen: '',
      data: {},
      firmware: device.firmware,
    });
    const timer = setTimeout(() => {
      firmwareCheckTimers.delete(deviceId);
      const current = hubStatePayload?.devices?.find((candidate) => candidate.id === deviceId);
      if (!current?.firmware) return;
      const available = current.firmware.state === 'available';
      const check = available
        ? {
          status: 'idle',
          checkedAt: new Date().toISOString(),
          updateAvailable: true,
          downgrade: false,
          source: `https://example.test/firmware/${deviceId}.ota`,
          releaseNotes: `Mock release notes for ${current.friendly_name}.`,
        }
        : { status: 'idle', checkedAt: new Date().toISOString(), updateAvailable: false };
      current.firmware = { ...current.firmware, check };
      broadcastMessage('deviceUpdated', {
        id: deviceId,
        last_seen: '',
        data: {},
        firmware: current.firmware,
      });
    }, 200);
    firmwareCheckTimers.set(deviceId, timer);
    return noStore(202, { deviceId, status: 'checking' });
  });
  // Spec 157: mock install/abort flow. Mains/battery-eligible devices move through
  // requesting -> updating/progress -> idle (new installed version), or abort back
  // to available. Fixtures are partial coverage; real eligibility is server-side.
  const firmwareNoStore = (res, status, body) =>
    res.status(status).set('Cache-Control', 'private, no-store').json(body);
  const broadcastFirmware = (deviceId, firmware) => {
    fixtureVersion++;
    broadcastMessage('deviceUpdated', { id: deviceId, last_seen: '', data: {}, firmware });
  };
  app.post('/api/zigbee/firmware/update', (req, res) => {
    const deviceId = typeof req.body?.deviceId === 'string' ? req.body.deviceId.trim() : '';
    if (!deviceId || deviceId.length > 256) return firmwareNoStore(res, 400, { error: 'invalid_request' });
    const device = hubStatePayload?.devices?.find((candidate) => candidate.id === deviceId);
    if (!device || device.connection_type !== 'mqtt' || device.provider) {
      return firmwareNoStore(res, 404, { error: device ? 'not_zigbee_device' : 'device_not_found' });
    }
    const firmware = device.firmware;
    if (!firmware || !firmware.otaSupported) return firmwareNoStore(res, 409, { error: 'not_supported' });
    if (device.availability !== 'online') return firmwareNoStore(res, 409, { error: 'device_offline' });
    if (firmware.state === 'updating') return firmwareNoStore(res, 409, { error: 'device_updating' });
    if (firmware.state !== 'available') return firmwareNoStore(res, 409, { error: 'update_not_available' });
    if (String(device.power_source ?? '').toLowerCase().includes('battery')) {
      const battery = device.exposes?.battery?.data;
      if (typeof battery !== 'number' || battery < 70) {
        return firmwareNoStore(res, 409, { error: 'battery_low' });
      }
    }
    if (firmwareUpdateTimers.has(deviceId)) return firmwareNoStore(res, 409, { error: 'update_busy' });

    device.firmware = {
      ...firmware,
      updateRequest: { state: 'requesting', action: 'update' },
    };
    broadcastFirmware(deviceId, device.firmware);
    const startTimer = trackFirmwareUpdateTimer(deviceId, setTimeout(() => {
      const current = hubStatePayload?.devices?.find((candidate) => candidate.id === deviceId);
      if (!current?.firmware) return;
      const latest = current.firmware.latestVersion ?? current.firmware.installedVersion ?? 'unknown';
      current.firmware = {
        ...current.firmware,
        state: 'updating',
        progress: 0,
        remainingSeconds: 2,
        reportReceivedAt: new Date().toISOString(),
        check: undefined,
        updateRequest: undefined,
      };
      broadcastFirmware(deviceId, current.firmware);
      let progress = 0;
      const progressTimer = setInterval(() => {
        const live = hubStatePayload?.devices?.find((candidate) => candidate.id === deviceId);
        if (!live?.firmware || live.firmware.state !== 'updating') {
          clearInterval(progressTimer);
          return;
        }
        progress += 50;
        if (progress >= 100) {
          clearInterval(progressTimer);
          firmwareUpdateTimers.delete(deviceId);
          live.firmware = {
            ...live.firmware,
            state: 'idle',
            installedVersion: latest,
            latestVersion: latest,
            progress: undefined,
            remainingSeconds: undefined,
            check: undefined,
            updateRequest: undefined,
            reportReceivedAt: new Date().toISOString(),
          };
        } else {
          live.firmware = {
            ...live.firmware,
            progress,
            remainingSeconds: Math.max(1, Math.round((2 * (100 - progress)) / 100)),
            reportReceivedAt: new Date().toISOString(),
          };
        }
        broadcastFirmware(deviceId, live.firmware);
      }, 1500);
      trackFirmwareUpdateTimer(deviceId, progressTimer);
    }, 150));
    void startTimer;
    return firmwareNoStore(res, 202, { deviceId, status: 'requesting' });
  });
  app.post('/api/zigbee/firmware/update/abort', (req, res) => {
    const deviceId = typeof req.body?.deviceId === 'string' ? req.body.deviceId.trim() : '';
    if (!deviceId || deviceId.length > 256) return firmwareNoStore(res, 400, { error: 'invalid_request' });
    const device = hubStatePayload?.devices?.find((candidate) => candidate.id === deviceId);
    if (!device || device.connection_type !== 'mqtt' || device.provider) {
      return firmwareNoStore(res, 404, { error: device ? 'not_zigbee_device' : 'device_not_found' });
    }
    const firmware = device.firmware;
    if (!firmware || !firmware.otaSupported) return firmwareNoStore(res, 409, { error: 'not_supported' });
    if (device.availability !== 'online') return firmwareNoStore(res, 409, { error: 'device_offline' });
    if (firmware.state !== 'updating') return firmwareNoStore(res, 409, { error: 'abort_not_allowed' });
    if (firmware.updateRequest?.state === 'aborting') {
      return firmwareNoStore(res, 409, { error: 'abort_in_progress' });
    }
    device.firmware = {
      ...firmware,
      updateRequest: { state: 'aborting', action: 'abort' },
    };
    broadcastFirmware(deviceId, device.firmware);
    trackFirmwareUpdateTimer(deviceId, setTimeout(() => {
      const timers = firmwareUpdateTimers.get(deviceId);
      if (timers) {
        for (const timer of timers) clearTimeout(timer);
        firmwareUpdateTimers.delete(deviceId);
      }
      const current = hubStatePayload?.devices?.find((candidate) => candidate.id === deviceId);
      if (!current?.firmware) return;
      current.firmware = {
        ...current.firmware,
        state: 'available',
        progress: undefined,
        remainingSeconds: undefined,
        updateRequest: undefined,
        reportReceivedAt: new Date().toISOString(),
      };
      broadcastFirmware(deviceId, current.firmware);
    }, 150));
    return firmwareNoStore(res, 202, { deviceId, status: 'aborting' });
  });
  // Spec 082: put the header/page into the degraded state, then clear it without a reload.
  app.post('/api/__test/system-health', (req, res) => {
    const degraded = req.body?.degraded === true;
    setSystemHealthDegraded(degraded);
    res.json({ degraded, version: ++fixtureVersion });
  });
  // Let a spec put the fixture into the state the radar has to explain: observation turned off.
  // The browser only learns about it through a broadcast, exactly as the hub announces a state
  // change, so publish the snapshot rather than waiting for a periodic tick (E2E-03).
  app.post('/api/__test/observation', (req, res) => {
    const enabled = req.body?.enabled !== false;
    setObservationEnabled(enabled);
    broadcastObservationSnapshot();
    res.json({ observing: enabled, version: ++fixtureVersion });
  });
  // Spec 122: synthetic list fixture for wide/many-automation layout assertions.
  // The automation id stays synthetic (no matching device) because the UI only needs
  // card labels/triggers for geometry/search; reset clears these exact prefix ids.
  const manyAutomationPrefix = '0x000000000000e2';
  const clearManyAutomations = () => {
    for (const id of [...automationMap.keys()]) {
      if (id.startsWith(manyAutomationPrefix)) automationMap.delete(id);
    }
  };
  app.post('/api/__test/automations-many', (req, res) => {
    const requested = Number(req.body?.count ?? 12);
    const count = Number.isInteger(requested) ? Math.max(5, Math.min(requested, 20)) : 12;
    clearManyAutomations();
    for (let index = 1; index <= count; index += 1) {
      const id = `${manyAutomationPrefix}${String(index).padStart(2, '0')}`;
      automationMap.set(id, {
        id,
        friendlyname: `Test automation ${String(index).padStart(2, '0')}`,
        description: index % 2 ? 'Synthetic card fixture' : '',
        enabled: index % 3 !== 0,
        schedules: index % 5 === 0 ? [{ startAt: '11:30', type: 'enable' }] : [],
        triggers: [{
          name: index % 2 ? 'state' : 'presence',
          conditions: [],
          actions: [{ id: '0x0000000000000009', type: 'trigger', exposes: [{ name: 'state', data: 'TOGGLE' }], publishMode: 'batch' }],
        }],
      });
    }
    broadcastMessage('automations', getAutomations());
    res.status(204).end();
  });
  app.post('/api/__test/automations-many/clear', (_req, res) => {
    clearManyAutomations();
    broadcastMessage('automations', getAutomations());
    res.status(204).end();
  });
  // Deterministic pushes replace the mock's background update timers in browser tests.
  app.post('/api/__test/device/:id/update', (req, res) => {
    const id = req.params.id;
    const payload = { id, data: req.body?.data ?? {} };
    if (typeof req.body?.availability === 'string') payload.availability = req.body.availability;
    if (typeof req.body?.last_seen === 'string') payload.last_seen = req.body.last_seen;
    if (req.body?.firmware && typeof req.body.firmware === 'object') payload.firmware = req.body.firmware;
    fixtureVersion++;
    broadcastMessage('deviceUpdated', payload);
    res.status(204).end();
  });
  app.post('/api/__test/observations/publish', (_req, res) => {
    broadcastObservationSnapshot();
    res.status(204).end();
  });
  app.post('/api/__test/console/log', (req, res) => {
    const level = ['info', 'warning', 'error', 'critical'].includes(req.body?.level) ? req.body.level : 'info';
    const message = typeof req.body?.message === 'string' ? req.body.message : `${level} message`;
    // `count` lets browser tests fill the bounded log window in one fixture call.
    const requested = Number.isInteger(req.body?.count) ? req.body.count : 1;
    const count = Math.max(1, Math.min(requested, 1000));
    for (let index = 1; index <= count; index += 1) {
      broadcastMessage('logger', {
        level,
        message: count > 1 ? `${message} ${index}` : message,
        timestamp: Date.now(),
      });
    }
    res.status(204).end();
  });
  // The ordinary Node mock exposes the same optional-feature degraded contract. Full Connections
  // browser flows use the production Go API with synthetic provider/temp repositories instead.
  const connectionUnavailable = {
    code: 'service_unavailable',
    message: 'Connections are unavailable in this device mock. Use the isolated Go fixture for connection flows.',
  };
  app.get('/api/integrations/catalog', (_req, res) =>
    res.set('Cache-Control', 'private, no-store').json({
      data: {
        available: false,
        availability_error: connectionUnavailable,
        types: [{ id: 'waste_collection', name: 'Bin collections', description: 'Collection dates for your address.' }],
        providers: [],
      },
      error: null,
    })
  );
  app.use('/api/integrations', (_req, res) =>
    res.status(503).set('Cache-Control', 'private, no-store').json({ data: null, error: connectionUnavailable })
  );
  registerHistoryRoute(app, () => hubStatePayload.devices);
  app.get('/api/auth/mode', (req, res) => {
    res.set('Cache-Control', 'no-store').json({ mode: 'google' });
  });
  // Helpers for mock PKCE/state
  const base64Url = (buf) => buf.toString('base64').replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '');
  const randomString = (len = 32) =>
    base64Url(Buffer.from(Array.from({ length: len }, () => Math.floor(Math.random() * 256))));
  // Register HTTP GET route for /hubstate

  // Recorded spatial history fixture shaped like a real day: one three-minute recording holding
  // most of the movement, a one-minute one, two single-sample ones, and a deliberately short
  // "night" recording so a browser test can watch playback finish it and cross into "morning"
  // without waiting. Stretches are in milliseconds from each recording's start.
  const spatialOffsets = {
    'mock-session-night': [0, 1_000, 2_000],
    // Morning keeps a long pause (AC-11) but few marks, so its short segment still has room for
    // one mark per movement; afternoon is denser than its width allows and is sampled down.
    'mock-session-morning': [0, 20_000, 40_000, 143_000, 144_000],
    'mock-session-afternoon': [0, 3_000, 6_000, 9_000, 12_000, 15_000, 18_000, 21_000],
    'mock-session-evening': [0],
  };
  const spatialBases = (now) => ({
    'mock-session-night': now - 10_800_000,
    'mock-session-morning': now - 7_200_000,
    'mock-session-afternoon': now - 3_600_000,
    'mock-session-evening': now - 900_000,
  });
  // One epoch for the whole process: deriving bases from Date.now() per request made a session's
  // summary and its points disagree by however long the test had been running, so a point could
  // fall outside its recording and the scrubber would clamp to an edge.
  const spatialEpoch = Date.now();
  const spatialSessions = (now) => {
    const bases = spatialBases(now);
    return Object.entries(spatialOffsets).map(([id, offsets]) => ({
      id,
      from: bases[id],
      to: bases[id] + offsets[offsets.length - 1],
      points: offsets.length,
      slots: [1],
      capped: false,
      // Every recorded offset is activity: the recorder only stores on movement, so the stored
      // positions ARE the movement. Marking only episode starts made recordings look empty.
      samples: offsets.map((offset) => bases[id] + offset),
    }));
  };
  const spatialPoints = (now, session) => {
    const base = spatialBases(now)[session];
    const offsets = spatialOffsets[session];
    if (base === undefined || !offsets) return [];
    return offsets.map((offset, index) => ({
      at: base + offset,
      slot: 1,
      x: index * 400,
      y: 2000,
    }));
  };
  app.get('/api/spatial/history', (req, res) => {
    const now = spatialEpoch;
    const mode = String(req.query.mode ?? 'sessions');
    if (mode === 'sessions') {
      return res.json(spatialSessions(now));
    }
    if (mode === 'points') {
      return res.json(spatialPoints(now, String(req.query.session ?? '')));
    }
    return res.json([{ x: 0, y: 2000, count: 2 }]);
  });
  app.get('/api/system/storage', (_req, res) => res.json({
    entries: [
      { label: 'Metrics database', bytes: 1024 * 1024, retentionDays: 10 },
      { label: 'Spatial history', bytes: 64 * 1024, retentionDays: 7 },
      { label: 'Logs', bytes: 2 * 1024 },
    ],
    dataDirBytes: 2 * 1024 * 1024,
    diskFreeBytes: 10 * 1024 ** 3,
    diskTotalBytes: 100 * 1024 ** 3,
    metricsRetentionDays: 10,
    positionsRetentionDays: 7,
  }));
  // Backup maintenance stubs (spec 103): status loads with the Storage section,
  // so a default disabled schedule keeps unrelated settings tests alert-free.
  // Browser tests intercept these routes to script busy/staged states.
  const backupStatus = () => ({
    schedule: {
      enabled: false,
      retentionCount: 7,
      running: false,
      lastRunAt: null,
      nextRunAt: null,
      lastError: '',
      scheduledCount: 0,
    },
    stagedRestore: { present: false, failedCount: 0 },
  });
  app.get('/api/system/backup/status', (_req, res) => res.json(backupStatus()));
  app.post('/api/system/backup/config', (req, res) => res.json({
    enabled: req.body?.enabled ?? false,
    retentionCount: req.body?.retentionCount ?? 7,
  }));
  app.get('/api/system/backup', (_req, res) => {
    res.set('Content-Disposition', 'attachment; filename="nodeherder-backup-mock.tar.gz"');
    res.set('Content-Type', 'application/gzip');
    res.send(Buffer.from('mock-archive-bytes'));
  });
  const manifestSummary = {
    archiveVersion: 1,
    appVersion: 'mock',
    createdAt: '2026-12-09T00:00:00Z',
    includeKeys: false,
    sources: ['settings.db', 'metrics.db'],
  };
  app.post('/api/system/backup/restore/validate', (_req, res) => res.json(manifestSummary));
  app.post('/api/system/backup/restore/stage', (_req, res) => res.json({ ...manifestSummary, staged: true }));
  app.delete('/api/system/backup/restore/staged', (_req, res) => res.json({ staged: false }));
  // Notification stubs (spec 105): stateful config + counters so the settings
  // section can save, test-send and read status against the mock hub.
  app.get('/api/system/notify/status', (_req, res) => res.json({
    configured: notifyConfig.enabled && Boolean(notifyConfig.topic),
    lastSentAt: notifyLastSentAt,
    lastError: '',
    sentCount: notifySent,
    suppressedCount: notifySuppressed,
  }));
  app.post('/api/system/notify/config', (req, res) => {
    notifyConfig = {
      enabled: req.body?.enabled ?? false,
      serverUrl: req.body?.serverUrl || 'https://ntfy.sh',
      topic: req.body?.topic ?? '',
      healthAlerts: req.body?.healthAlerts ?? true,
      // Additive device alerts (spec 134): omitted fields keep the saved choice,
      // matching the real hub's legacy-client compatibility.
      deviceOfflineAlerts:
        typeof req.body?.deviceOfflineAlerts === 'boolean'
          ? req.body.deviceOfflineAlerts
          : notifyConfig.deviceOfflineAlerts,
      deviceBatteryAlerts:
        typeof req.body?.deviceBatteryAlerts === 'boolean'
          ? req.body.deviceBatteryAlerts
          : notifyConfig.deviceBatteryAlerts,
    };
    // Mirror the real hub's convergence broadcast so other views/tabs see
    // the saved channel (review M4).
    if (hubStatePayload?.config?.hub) {
      hubStatePayload.config.hub.notify = notifyConfig;
      broadcastMessage('appConfig', hubStatePayload.config);
    }
    res.json(notifyConfig);
  });
  // Energy tariff stubs (spec 153): save/clear with the same appConfig convergence
  // broadcast as the real hub, so Power-lens cost estimates converge in the mock UI.
  app.post('/api/system/energy-tariff', (req, res) => {
    const body = req.body;
    const valid =
      body &&
      typeof body === 'object' &&
      /^[A-Za-z]{3}$/.test(String(body.currency ?? '').trim()) &&
      Number.isFinite(body.unitRate) && body.unitRate >= 0 &&
      Number.isFinite(body.standingChargePerDay) && body.standingChargePerDay >= 0 &&
      body.source &&
      (body.source.kind === 'manual' || body.source.kind === 'uk-price-cap') &&
      typeof body.source.label === 'string' && body.source.label.trim() !== '' &&
      (body.bands === undefined ||
        (Array.isArray(body.bands) && body.bands.every((band) => Array.isArray(band.days) && band.days.length > 0 && typeof band.start === 'string' && typeof band.end === 'string' && Number.isFinite(band.rate) && band.rate >= 0)));
    if (!valid) return res.status(400).json({ error: 'invalid_energy_tariff' });
    energyTariff = {
      currency: body.currency.trim().toUpperCase(),
      unitRate: body.unitRate,
      standingChargePerDay: body.standingChargePerDay,
      ...(body.bands?.length ? { bands: body.bands } : {}),
      source: { ...body.source, label: body.source.label.trim() },
    };
    if (hubStatePayload?.config?.hub) {
      hubStatePayload.config.hub.energyTariff = energyTariff;
      broadcastMessage('appConfig', hubStatePayload.config);
    }
    res.json(energyTariff);
  });
  app.delete('/api/system/energy-tariff', (_req, res) => {
    energyTariff = null;
    if (hubStatePayload?.config?.hub) {
      hubStatePayload.config.hub.energyTariff = null;
      broadcastMessage('appConfig', hubStatePayload.config);
    }
    res.status(204).end();
  });
  app.post('/api/system/notify/test', (_req, res) => {
    if (!notifyConfig.enabled) return res.status(409).json({ error: 'disabled' });
    if (!notifyConfig.topic) return res.status(409).json({ error: 'not_configured' });
    // Mirror the hub's 60s dedupe: an immediate repeat transmits nothing.
    const now = Date.now();
    if (notifyLastSentAt && now - Date.parse(notifyLastSentAt) < 60_000) {
      notifySuppressed += 1;
      return res.json({ sent: false, suppressed: true });
    }
    notifySent += 1;
    notifyLastSentAt = new Date(now).toISOString();
    return res.json({ sent: true });
  });
  app.get('/api/hubstate', (req, res) => {
    console.log('hubstate GET request');
    res.json(hubStatePayload);
  });

  // Register HTTP POST route for /auth/login - sets state/PKCE cookies, returns OAuth URL
  app.post('/api/auth/login', (req, res) => {
    console.log('login POST request - issuing mock state + PKCE and returning OAuth URL');

    const state = randomString(16);
    const verifier = randomString(64);

    res.cookie('oauthstate', state, {
      httpOnly: true,
      sameSite: 'lax',
      secure: false,
      maxAge: 5 * 60 * 1000,
      path: '/',
    });

    // Bind PKCE to state
    res.cookie('oauthpkce', `${state}.${verifier}`, {
      httpOnly: true,
      sameSite: 'lax',
      secure: false,
      maxAge: 5 * 60 * 1000,
      path: '/',
    });

    const port = app.get('port') || 4110;
    const mockOAuthUrl = `http://localhost:${port}/api/auth/callback?code=mockcode&state=${encodeURIComponent(state)}`;
    res.json({ url: mockOAuthUrl });
  });

  // Register HTTP GET route for /auth/callback - simulates OAuth provider callback
  app.get('/api/auth/callback', (req, res) => {
    console.log('OAuth callback GET request');
    const code = req.query.code;
    const state = req.query.state;

    const stateCookie = req.cookies?.oauthstate;
    const pkceCookie = req.cookies?.oauthpkce;

    if (!code || !state || !stateCookie || !pkceCookie) {
      console.log('Missing code/state or cookies');
      return res.status(400).json({ error: 'invalid_request' });
    }

    if (stateCookie !== state) {
      console.log('State mismatch');
      return res.status(400).json({ error: 'invalid_state' });
    }

    if (!pkceCookie.startsWith(`${state}.`)) {
      console.log('PKCE cookie not bound to state');
      return res.status(400).json({ error: 'invalid_pkce' });
    }
    const user = {
      id: '123',
      username: 'mockuser',
    };

    const token = createMockToken(user, 1440);
    res.cookie('session', token, {
      httpOnly: true,
      secure: false,
      sameSite: 'lax',
      maxAge: 1440 * 60 * 1000, // 1 day
    });

    // Clear temporary cookies
    res.cookie('oauthstate', '', { httpOnly: true, sameSite: 'lax', secure: false, path: '/', maxAge: 0 });
    res.cookie('oauthpkce', '', { httpOnly: true, sameSite: 'lax', secure: false, path: '/', maxAge: 0 });

    // Redirect back to frontend with success flag
    res.redirect(`${CORS_ORIGIN}/?auth=success`);
  });

  // Register HTTP GET route for /auth/me - returns current user session
  app.get('/api/auth/me', (req, res) => {
    console.log('auth/me GET request');
    const sessionCookie = req.cookies?.session;

    if (sessionCookie) {
      // In a real app, you'd verify the token here
      res.json({
        id: '123',
        username: 'mockuser',
      });
    } else {
      res.status(401).json({ error: 'Not authenticated' });
    }
  });

  // Register HTTP POST route for /auth/logout
  app.post('/api/auth/logout', (req, res) => {
    console.log('logout POST request');
    res.clearCookie('session');
    res.json({ status: 'ok' });
  });

  app.get('/api/automations/integration-signals', (_req, res) =>
    res.set('Cache-Control', 'private, no-store').json(getAutomationSignalCatalog())
  );

  app.get('/api/automations/history/summary', (_req, res) => res.json(getAutomationHistoryTotals()));

  app.post('/api/automations/history/clear', (_req, res) => {
    const result = clearAllAutomationHistory();
    broadcastMessage('automationHistoryCleared', result);
    const { runs, automations } = result;
    res.json({ runs, automations });
  });

  app.post('/api/automation/trigger', (req, res) => {
    console.log('automation trigger POST request');
    const { triggerName, automationId } = req.body || {};
    console.log('triggerName:', triggerName);
    console.log('automationId:', automationId);
    const run = appendAutomationRun({ automationId, triggerName, origin: 'manual', outcome: 'success' });
    if (run) broadcastMessage('automationRun', run);
    res.json({ success: true });
  });

  // Register HTTP GET route for /metrics
  app.get('/api/metrics', (req, res) => {
    console.log('metrics GET request');
    const { deviceId, expose, from, to } = req.query;

    if (!deviceId || !expose || !from || !to) {
      return res.status(400).json({
        error: 'Missing required parameters: deviceId, expose, from, to',
      });
    }

    const fromMs = parseInt(from);
    const toMs = parseInt(to);

    const metricsData = getMetricsForDevice(deviceId, expose, fromMs, toMs);

    if (!metricsData) {
      return res.status(404).json({
        error: `No metrics data available for device ${deviceId}, expose ${expose}`,
      });
    }

    // Return in the expected format
    res.json({
      type: 'metrics',
      payload: {
        deviceId: deviceId,
        exposes: [metricsData],
      },
    });
  });
}
