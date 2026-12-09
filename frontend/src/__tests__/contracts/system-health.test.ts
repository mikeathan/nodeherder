import { parseSystemHealth } from '@/contracts/system-health';

function healthFixture() {
  return {
    status: 'ok',
    generatedAt: '2026-12-05T12:00:00Z',
    uptimeSeconds: 60,
    version: '1.2.3',
    mqtt: {
      status: 'connected',
      connected: true,
      reconnects: 0,
      lastConnectedAt: '2026-12-05T11:59:00Z',
      lastErrorAt: null,
      lastError: null,
      lastMessageAt: null,
    },
    zigbee2mqtt: { status: 'ok', state: 'online', stateAt: null, lastDevicesAt: null },
    storage: {
      status: 'ok',
      entries: [{ id: 'metrics', label: 'Metrics database', bytes: 12, retentionDays: 10 }],
      dataDirBytes: 100,
      diskFreeBytes: 50,
      diskTotalBytes: 100,
      metricsRetentionDays: 10,
      positionsRetentionDays: 2,
      lowDisk: false,
      lastMetricsPruneAt: null,
      lastMetricsPruneError: null,
      metricsRollupState: null,
      metricsRollupThrough: null,
      metricsRollupFailures: 0,
      metricsRollupError: null,
    },
    lanes: { busy: 1, queued: 0, capacity: 1000, rejected: 0 },
    websocket: { sessionErrors: 0, clientDrops: 0, droppedFrames: 0, oversizedFrames: 0 },
    integrations: { status: 'ok', available: true, queueDepth: 0, running: 0, capacity: 64, error: null },
  };
}

test('parses a complete health snapshot and normalizes nullable fields', () => {
  expect(parseSystemHealth(healthFixture())).toEqual(healthFixture());
});

test('rejects malformed snapshots instead of publishing partial state', () => {
  const cases: unknown[] = [
    null,
    {},
    { ...healthFixture(), status: 'broken' },
    { ...healthFixture(), generatedAt: 'not-a-date' },
    { ...healthFixture(), uptimeSeconds: -1 },
    { ...healthFixture(), mqtt: { status: 'connected' } },
    { ...healthFixture(), storage: { ...healthFixture().storage, entries: 'nope' } },
    { ...healthFixture(), lanes: { ...healthFixture().lanes, queued: -1 } },
  ];
  for (const value of cases) expect(parseSystemHealth(value)).toBeNull();
});

test('ignores unknown fields while keeping the canonical shape', () => {
  const parsed = parseSystemHealth({ ...healthFixture(), deviceId: 'secret', nested: { value: 1 } });
  expect(parsed).not.toBeNull();
  expect(parsed).not.toHaveProperty('deviceId');
  expect(parsed).not.toHaveProperty('nested');
});

test('parses the optional notifications section (spec 105) without requiring it', () => {
  const withNotify = {
    ...healthFixture(),
    notifications: {
      configured: true,
      lastError: 'send_failed',
      lastSentAt: '2026-12-09T12:00:00Z',
      sentCount: 4,
      suppressedCount: 2,
    },
  };
  expect(parseSystemHealth(withNotify)?.notifications).toEqual({
    configured: true,
    lastError: 'send_failed',
    lastSentAt: '2026-12-09T12:00:00Z',
    sentCount: 4,
    suppressedCount: 2,
  });
  // Counters default to 0 for hubs that only send the earlier shape.
  const legacy = parseSystemHealth({
    ...healthFixture(),
    notifications: { configured: true, lastError: null, lastSentAt: null },
  });
  expect(legacy?.notifications).toMatchObject({ sentCount: 0, suppressedCount: 0 });
  // Absent or malformed notifications stay absent; the snapshot still parses.
  expect(parseSystemHealth(healthFixture())?.notifications).toBeUndefined();
  const malformed = parseSystemHealth({ ...healthFixture(), notifications: { configured: 'yes' } });
  expect(malformed).not.toBeNull();
  expect(malformed?.notifications).toBeUndefined();
});

test('truncates an overlong optional error instead of rejecting the snapshot', () => {
  const base = healthFixture();
  const payload = { ...base, integrations: { ...base.integrations, error: 'x'.repeat(500) } };
  const parsed = parseSystemHealth(payload);
  expect(parsed).not.toBeNull();
  expect(parsed!.integrations.error).toHaveLength(256);
});
