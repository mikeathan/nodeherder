import { effectScope, nextTick } from 'vue';
import { store } from '@/store';
import { useGlobalSearch } from '@/composables/useGlobalSearch';
import { searchCandidates } from '@/domain/global-search';
import { SETTINGS_GROUP_LABELS, SETTINGS_SECTIONS } from '@/components/hub/settings/sections';
import { RouteName } from '@/types/router';
import type { Device } from '@/types/device';
import type { Automation } from '@/types/automation.type';
import type { ConnectionCatalog, ConnectionInstance } from '@/types/integrations';

function device(): Device {
  return {
    id: 'device-1',
    friendly_name: 'Hall light',
    description: 'Ceiling',
    connection_type: 'mqtt',
    power_source: 'mains',
    last_seen: '2026-12-20T10:00:00Z',
    availability: 'online',
    exposes: {
      state: { name: 'state', description: 'Power state', data: 'ON' },
      temperature: { name: 'temperature', description: 'Room temperature', data: 21 },
    },
    properties: {},
  } as unknown as Device;
}

function automation(): Automation {
  return {
    id: 'auto-1',
    friendlyname: 'Night light',
    type: 'device',
    description: 'Turns on at dusk',
    enabled: true,
    schedules: [],
    triggers: [{ name: 'presence' }],
  } as unknown as Automation;
}

function instance(): ConnectionInstance {
  return {
    id: 'int-1',
    name: 'Home weather',
    provider_key: 'weather/met_office',
    revision: 1,
    etag: '"synthetic-1"',
    enabled: true,
    status: 'ready',
    postcode: 'XX1 1XX',
    credential_slots: [],
    credential_configured: true,
    runs: [],
    resources: [],
    schedule: null,
    last_error: null,
    updated_at: '2026-12-20T10:00:00Z',
  };
}

function catalog(): ConnectionCatalog {
  return {
    available: true,
    availability_error: null,
    types: [{ id: 'weather', name: 'Weather', description: 'Forecast' }],
    providers: [
      {
        key: 'weather/met_office',
        id: 'met_office',
        name: 'Met Office',
        integration_type: 'weather',
        origin: 'remote',
        available: true,
        requires_credential: true,
        refresh_default_seconds: 3600,
        refresh_min_seconds: 300,
      },
    ],
  };
}

beforeEach(() => {
  store.commit('hub/clear');
  store.commit('automations/clear');
  store.commit('integrations/clear');
  store.commit('ws/setConnectionStatus', 'disconnected');
  jest.restoreAllMocks();
});

afterEach(() => {
  store.commit('hub/clear');
  store.commit('automations/clear');
  store.commit('integrations/clear');
  store.commit('ws/setConnectionStatus', 'disconnected');
  jest.restoreAllMocks();
});

test('builds navigation candidates from loaded devices, automations, integrations and settings', () => {
  store.commit('hub/setDevices', [device()]);
  store.commit('automations/init', [automation()]);
  store.commit('integrations/catalog', catalog());
  store.commit('integrations/instances', [instance()]);

  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  const candidates = search.candidates.value;

  const deviceResult = candidates.find((item) => item.category === 'device')!;
  expect(deviceResult).toMatchObject({
    id: 'device-1',
    title: 'Hall light',
    description: 'Zigbee · Ceiling',
    to: { name: RouteName.DevicePage, params: { id: 'device-1' } },
  });
  expect(deviceResult.keywords).toEqual(
    expect.arrayContaining(['device-1', 'Zigbee', 'state', 'Power state', 'temperature', 'Room temperature'])
  );

  const automationResult = candidates.find((item) => item.category === 'automation')!;
  expect(automationResult).toMatchObject({
    id: 'auto-1',
    title: 'Night light',
    description: 'Turns on at dusk',
    to: { name: RouteName.Editor, params: { id: 'auto-1' } },
  });
  expect(automationResult.keywords).toEqual(expect.arrayContaining(['auto-1', 'Turns on at dusk']));
  expect(automationResult.keywords).not.toContain('presence');
  expect(automationResult.keywords).not.toContain('device');

  const integrationResult = candidates.find((item) => item.category === 'integration')!;
  expect(integrationResult).toMatchObject({
    id: 'int-1',
    title: 'Home weather',
    description: 'Met Office · Weather',
    to: { name: RouteName.Integration, params: { id: 'int-1' } },
  });
  expect(integrationResult.keywords).toContain('XX1 1XX');

  const pageResults = candidates.filter((item) => item.category === 'page');
  expect(pageResults).toHaveLength(1);
  expect(pageResults[0]).toMatchObject({
    id: 'power',
    title: 'Power',
    description: 'Live electricity and recorded consumption',
    to: { name: RouteName.GroupDashboard, query: { lens: 'power' } },
  });
  expect(pageResults[0].keywords).toEqual(expect.arrayContaining(['power', 'energy', 'consumption']));

  const settings = candidates.filter((item) => item.category === 'setting');
  expect(settings).toHaveLength(SETTINGS_SECTIONS.length);
  for (const section of SETTINGS_SECTIONS) {
    const result = settings.find((item) => item.id === section.id)!;
    const label = SETTINGS_GROUP_LABELS[section.group];
    expect(result.description).toBe(`${label} settings`);
    expect(result.keywords).toEqual(expect.arrayContaining([section.id, section.title, label]));
  }
  expect(settings.find((item) => item.id === 'storage')).toMatchObject({
    title: 'Storage & retention',
    description: 'Hub settings',
    to: { name: RouteName.Settings, query: { section: 'storage' } },
  });
  expect(settings.find((item) => item.id === 'groups')).toMatchObject({
    description: 'Devices settings',
    to: { name: RouteName.Settings, query: { section: 'groups' } },
  });
  expect(settings.find((item) => item.id === 'assistant')).toMatchObject({
    description: 'Services settings',
    to: { name: RouteName.Settings, query: { section: 'assistant' } },
  });
  expect(settings.find((item) => item.id === 'appearance')?.to).toEqual({ name: RouteName.Settings });
  expect(settings.find((item) => item.id === 'appearance')?.description).toBe('This browser settings');
  scope.stop();
});

test('automation diagnostic remains searchable when a description exists', () => {
  store.commit('automations/init', [
    {
      ...automation(),
      status: 'missing-device',
      issue: 'Replacement device missing',
    },
  ]);
  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  const result = search.candidates.value.find((item) => item.category === 'automation')!;
  expect(result.description).toBe('Turns on at dusk');
  expect(result.keywords).toEqual(expect.arrayContaining(['missing-device', 'Replacement device missing']));
  expect(searchCandidates('replacement', search.candidates.value).map((item) => item.id)).toEqual(['auto-1']);
  scope.stop();
});

test('requests automations and integrations only while active and aborts pending integrations', async () => {
  store.commit('ws/setConnectionStatus', 'connected');
  let signal: AbortSignal | undefined;
  let resolveLoad!: () => void;
  const pending = new Promise<void>((resolve) => {
    resolveLoad = resolve;
  });
  let resolveAutomation!: (accepted: boolean) => void;
  const automationPending = new Promise<boolean>((resolve) => {
    resolveAutomation = resolve;
  });
  const calls: Array<{ type: string; payload: unknown }> = [];
  jest.spyOn(store, 'dispatch').mockImplementation(((type: string, payload?: unknown) => {
    calls.push({ type, payload });
    if (type === 'integrations/load') {
      signal = payload as AbortSignal;
      return pending;
    }
    if (type === 'ws/request') return automationPending;
    return Promise.resolve(true);
  }) as typeof store.dispatch);

  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  expect(calls).toEqual([]);
  search.start();

  expect(search.integrationState.value).toBe('loading');
  expect(search.automationState.value).toBe('loading');
  expect(search.automationsLoading.value).toBe(true);
  expect(calls).toContainEqual({ type: 'integrations/load', payload: signal });
  expect(calls).toContainEqual({ type: 'ws/request', payload: { event: 'loadAutomations' } });
  expect(signal).toBeInstanceOf(AbortSignal);
  expect(signal?.aborted).toBe(false);

  scope.stop();
  expect(signal?.aborted).toBe(true);
  expect(search.integrationState.value).toBe('idle');
  expect(search.automationState.value).toBe('idle');
  resolveLoad();
  resolveAutomation(true);
  await nextTick();
  await Promise.resolve();
  expect(search.integrationState.value).toBe('idle');
  expect(search.automationState.value).toBe('idle');
});

test('does not reload integrations when catalog and instances are already loaded', () => {
  store.commit('integrations/catalog', catalog());
  store.commit('integrations/instances', []);
  store.commit('automations/init', []);
  store.commit('ws/setConnectionStatus', 'connected');
  const dispatch = jest.spyOn(store, 'dispatch').mockResolvedValue(true);

  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  search.start();
  expect(dispatch).not.toHaveBeenCalled();
  expect(search.integrationState.value).toBe('ready');
  scope.stop();
});

test('catalog-only discovery still loads configured instances', async () => {
  store.commit('integrations/catalog', catalog());
  store.commit('automations/init', []);
  store.commit('ws/setConnectionStatus', 'disconnected');
  let resolveLoad!: () => void;
  const pending = new Promise<void>((resolve) => {
    resolveLoad = resolve;
  });
  const dispatch = jest.spyOn(store, 'dispatch').mockImplementation(((type: string) => {
    if (type === 'integrations/load') return pending;
    return Promise.resolve(true);
  }) as typeof store.dispatch);

  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  search.start();
  expect(search.integrationState.value).toBe('loading');
  expect(dispatch).toHaveBeenCalledWith('integrations/load', expect.any(AbortSignal));
  resolveLoad();
  store.commit('integrations/instances', []);
  await Promise.resolve();
  await Promise.resolve();
  expect(search.integrationState.value).toBe('ready');
  scope.stop();
});

test('a resolved integration load without loaded instances stays retryable', async () => {
  store.commit('integrations/catalog', catalog());
  store.commit('automations/init', []);
  store.commit('ws/setConnectionStatus', 'disconnected');
  let resolveLoad!: () => void;
  const pending = new Promise<void>((resolve) => {
    resolveLoad = resolve;
  });
  jest.spyOn(store, 'dispatch').mockImplementation(((type: string) => {
    if (type === 'integrations/load') return pending;
    return Promise.resolve(true);
  }) as typeof store.dispatch);

  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  search.start();
  resolveLoad();
  await Promise.resolve();
  await Promise.resolve();
  expect(search.integrationState.value).toBe('error');
  scope.stop();
});

test('loaded integration state aborts a pending read and wins over a stale rejection', async () => {
  store.commit('integrations/catalog', catalog());
  store.commit('automations/init', []);
  store.commit('ws/setConnectionStatus', 'disconnected');
  let signal: AbortSignal | undefined;
  let rejectLoad!: (error: Error) => void;
  jest.spyOn(store, 'dispatch').mockImplementation(((type: string, payload?: unknown) => {
    if (type !== 'integrations/load') return Promise.resolve(true);
    signal = payload as AbortSignal;
    return new Promise((_, reject) => {
      rejectLoad = reject;
    });
  }) as typeof store.dispatch);

  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  search.start();
  expect(search.integrationState.value).toBe('loading');
  expect(signal?.aborted).toBe(false);
  store.commit('integrations/instances', []);
  await nextTick();
  expect(signal?.aborted).toBe(true);
  expect(search.integrationState.value).toBe('ready');
  rejectLoad(new Error('late'));
  await Promise.resolve();
  await Promise.resolve();
  expect(search.integrationState.value).toBe('ready');
  scope.stop();
});

test('loaded integration state clears an earlier failure while active', async () => {
  store.commit('integrations/catalog', catalog());
  store.commit('automations/init', []);
  store.commit('ws/setConnectionStatus', 'disconnected');
  let rejectLoad!: (error: Error) => void;
  jest.spyOn(store, 'dispatch').mockImplementation(((type: string) => {
    if (type !== 'integrations/load') return Promise.resolve(true);
    return new Promise((_, reject) => {
      rejectLoad = reject;
    });
  }) as typeof store.dispatch);

  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  search.start();
  rejectLoad(new Error('offline'));
  await Promise.resolve();
  await Promise.resolve();
  expect(search.integrationState.value).toBe('error');
  store.commit('integrations/instances', []);
  await nextTick();
  expect(search.integrationState.value).toBe('ready');
  scope.stop();
});

test('a failed integration load is observable and retried on the next start', async () => {
  store.commit('ws/setConnectionStatus', 'disconnected');
  let attempt = 0;
  let rejectFirst!: (error: Error) => void;
  const dispatch = jest.spyOn(store, 'dispatch').mockImplementation(((type: string) => {
    if (type !== 'integrations/load') return Promise.resolve(true);
    attempt += 1;
    if (attempt === 1) {
      return new Promise((_, reject) => {
        rejectFirst = reject;
      });
    }
    store.commit('integrations/catalog', catalog());
    store.commit('integrations/instances', []);
    return Promise.resolve();
  }) as typeof store.dispatch);

  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  search.start();
  expect(search.integrationState.value).toBe('loading');
  rejectFirst(new Error('offline'));
  await Promise.resolve();
  await Promise.resolve();
  expect(search.integrationState.value).toBe('error');
  expect(dispatch).toHaveBeenCalledTimes(1);

  search.stop();
  search.start();
  expect(integrationLoadCalls(dispatch)).toBe(2);
  await Promise.resolve();
  await Promise.resolve();
  expect(search.integrationState.value).toBe('ready');
  scope.stop();
});

function integrationLoadCalls(dispatch: jest.SpyInstance): number {
  return dispatch.mock.calls.filter(([type]) => type === 'integrations/load').length;
}

test('offline start skips automation requests and marks automations as not loading', () => {
  store.commit('automations/clear');
  const dispatch = jest.spyOn(store, 'dispatch').mockResolvedValue(true);
  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  search.start();
  expect(dispatch).not.toHaveBeenCalledWith('ws/request', expect.anything());
  expect(search.connected.value).toBe(false);
  expect(search.automationsLoading.value).toBe(false);
  scope.stop();
});

test('automation load failure is observable and retried on the next start', async () => {
  store.commit('integrations/catalog', catalog());
  store.commit('integrations/instances', []);
  store.commit('automations/clear');
  store.commit('ws/setConnectionStatus', 'connected');
  let attempts = 0;
  jest.spyOn(store, 'dispatch').mockImplementation(((type: string) => {
    if (type === 'ws/request') {
      attempts += 1;
      return Promise.resolve(attempts > 1);
    }
    return Promise.resolve(true);
  }) as typeof store.dispatch);

  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  search.start();
  expect(search.automationState.value).toBe('loading');
  await Promise.resolve();
  await Promise.resolve();
  expect(search.automationState.value).toBe('error');
  expect(search.automationsLoading.value).toBe(false);

  search.stop();
  search.start();
  expect(attempts).toBe(2);
  await Promise.resolve();
  await Promise.resolve();
  expect(search.automationState.value).toBe('ready');
  scope.stop();
});

test('reconnect while active requests the automation inventory', async () => {
  store.commit('integrations/catalog', catalog());
  store.commit('integrations/instances', []);
  store.commit('automations/clear');
  const dispatch = jest.spyOn(store, 'dispatch').mockResolvedValue(true);
  const scope = effectScope();
  const search = scope.run(() => useGlobalSearch())!;
  search.start();
  expect(dispatch).not.toHaveBeenCalled();
  store.commit('ws/setConnectionStatus', 'connected');
  await nextTick();
  expect(dispatch).toHaveBeenCalledWith('ws/request', { event: 'loadAutomations' });
  scope.stop();
});
