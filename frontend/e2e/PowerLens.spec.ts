import type { Page } from '@playwright/test';
import { test, expect, signIn, APP_WS_URL } from './support/fixtures';

type HistoryRequest = {
  history: boolean;
  deviceIds: string[];
  exposes: string[];
  time: { from: string; to: string };
};

type ExposeFixture = {
  name: string;
  unit: string;
  data: number;
};

function numeric(name: string, unit: string, data: number): ExposeFixture & Record<string, unknown> {
  return {
    name,
    description: '',
    unit,
    data,
    type: 'numeric',
    category: 'measurement',
    access_mode: 'read',
    attributes: null,
    values: null,
  };
}

const DEVICE_DEFS = [
  {
    id: 'meter-a',
    friendly_name: 'Kitchen meter',
    availability: 'online',
    exposes: [
      numeric('power', 'W', 1200),
      numeric('energy', 'kWh', 10),
      numeric('current', 'A', 5.2),
      numeric('voltage', 'V', 230),
      numeric('frequency', 'Hz', 50),
      numeric('power_factor', '%', 95),
    ],
  },
  {
    id: 'meter-b',
    friendly_name: 'Utility plug',
    availability: 'online',
    exposes: [
      numeric('power', 'kW', 0.3),
      numeric('energy', 'Wh', 1800),
      numeric('energy_today', 'kWh', 1.2),
      numeric('voltage', 'V', 240),
      numeric('frequency', 'Hz', 60),
      numeric('power_factor', '%', 85),
    ],
  },
  {
    id: 'meter-c',
    friendly_name: 'Offline meter',
    availability: 'offline',
    exposes: [numeric('power', 'W', 500), numeric('energy', 'kWh', 50)],
  },
] as const;

const COUNTERS: Record<string, { start: number; end: number }> = {
  'meter-a': { start: 10, end: 15 },
  'meter-b': { start: 1800, end: 2300 },
  'meter-c': { start: 50, end: 51 },
};

function historySeries(deviceId: string, exposeName: string, from: number, to: number) {
  const device = DEVICE_DEFS.find((item) => item.id === deviceId);
  const expose = device?.exposes.find((item) => item.name === exposeName);
  if (!device || !expose) return null;
  const counter = exposeName === 'energy' ? COUNTERS[deviceId] : undefined;
  const points = Array.from({ length: 25 }, (_, index) => {
    const progress = index / 24;
    const raw = counter ? counter.start + (counter.end - counter.start) * progress : expose.data + progress;
    return { timestamp: from + Math.round((to - from) * progress), value: raw };
  });
  if (counter) {
    // Place boundary samples exactly where the bucket helper splits the range so the
    // fixture exercises complete 12-bucket coverage like an aligned backend rollup.
    const width = (to - from) / 12;
    const timestamps: number[] = [];
    for (let index = 0; index < 12; index++) {
      const start = from + index * width;
      const end = start + width;
      timestamps.push(start);
      if (index === 11 || end !== from + (index + 1) * width) timestamps.push(end);
    }
    return {
      expose: exposeName,
      query_start_timestamp: from,
      query_end_timestamp: to,
      values: [
        {
          device_id: deviceId,
          unit: expose.unit,
          timestamp: 0,
          value: {
            name: exposeName,
            type: 'numeric',
            from,
            to,
            partial: false,
            data: timestamps.map((timestamp) => ({
              timestamp,
              value: counter.start + (counter.end - counter.start) * ((timestamp - from) / (to - from)),
            })),
          },
        },
      ],
    };
  }
  return {
    expose: exposeName,
    query_start_timestamp: from,
    query_end_timestamp: to,
    values: [
      {
        device_id: deviceId,
        unit: expose.unit,
        timestamp: 0,
        value: { name: exposeName, type: 'numeric', from, to, partial: false, data: points },
      },
    ],
  };
}

type HoldRequests = {
  active: () => boolean;
  skip: number;
  started: () => void;
  wait: Promise<void>;
};

type TariffFixture = {
  currency: string;
  unitRate: number;
  standingChargePerDay: number;
  bands?: Array<{ days: number[]; start: string; end: string; rate: number }>;
  source: { kind: 'manual' | 'uk-price-cap'; label: string };
};

async function installPowerFixture(
  page: Page,
  options: { failFirst?: string; hold?: HoldRequests; tariff?: TariffFixture | null } = {}
) {
  const requests: HistoryRequest[] = [];
  let failures = options.failFirst ? 1 : 0;
  let heldRequests = 0;
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const lastSeen = new Date().toISOString();
    if (options.tariff !== undefined) {
      body.config.hub.energyTariff = options.tariff;
    }
    body.devices = DEVICE_DEFS.map((device) => ({
      ...device,
      description: '',
      connection_type: 'mqtt',
      power_source: 'mains (single phase)',
      last_seen: lastSeen,
      exposes: Object.fromEntries(device.exposes.map((expose) => [expose.name, expose])),
      properties: {},
    }));
    await route.fulfill({ response, json: body });
  });
  await page.route('**/api/metrics/query', async (route) => {
    const request = route.request().postDataJSON() as HistoryRequest;
    if (request.history !== true || request.deviceIds.length !== 1 || request.exposes.length !== 1) {
      await route.fallback();
      return;
    }
    requests.push(request);
    const deviceId = request.deviceIds[0];
    const expose = request.exposes[0];
    if (failures > 0 && `${deviceId}:${expose}` === options.failFirst) {
      failures -= 1;
      await route.fulfill({ status: 500, json: { error: 'history failed' } });
      return;
    }
    if (options.hold?.active() && ++heldRequests > options.hold.skip) {
      options.hold.started();
      await options.hold.wait;
    }
    const from = Date.parse(request.time.from);
    const to = Date.parse(request.time.to);
    const series = historySeries(deviceId, expose, from, to);
    await route.fulfill({ json: series ? [series] : [] });
  });
  return { requests };
}

test('Power lens shows generic electricity gauges, summaries, charts and device links', { tag: '@responsive' }, async ({ page }) => {
  const { requests } = await installPowerFixture(page);
  await signIn(page, '/power');
  await expect(page).toHaveURL(/\/groupdashboard\?lens=power$/);
  await expect(page.getByRole('tab', { name: 'Power', exact: true })).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByRole('heading', { level: 1, name: 'Home' })).toBeVisible();
  const pin = page.getByRole('button', { name: 'Pin view as the default on this browser' });
  await pin.click();
  await expect(page.getByRole('button', { name: 'Unpin view as the default on this browser' })).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem('nodeherder_default_view'))).toBe('power');

  const powerGauge = page.getByRole('img', {
    name: /Power total: 1500 W\. 2 of 3 included sensors reporting\. Reporting: Kitchen meter · Power, Utility plug · Power\. Not reporting: Offline meter · Power\./,
  });
  await expect(powerGauge).toBeVisible();
  await expect(powerGauge).toContainText('Reporting: Kitchen meter · Power, Utility plug · Power');
  await expect(powerGauge).toContainText('Not reporting: Offline meter · Power');
  await expect(page.getByRole('img', { name: /Current total: 5\.2 A\./ })).toBeVisible();
  await expect(page.getByRole('img', { name: /Voltage average: 235 V\./ })).toBeVisible();
  await expect(page.getByRole('img', { name: /Frequency average: 55 Hz\./ })).toBeVisible();
  await expect(page.getByRole('img', { name: /Power factor average: 90%\./ })).toBeVisible();
  await expect(page.locator('.nh-power-total-value')).toHaveText('6.5 kWh');
  await expect(page.locator('.nh-power-total-note')).toContainText('complete coverage');
  const energyCard = page.locator('.nh-card', { has: page.getByRole('heading', { name: 'Energy consumption' }) });
  const includedCounters = energyCard.getByRole('list', { name: 'Included energy counters' });
  await expect(includedCounters).toContainText('Kitchen meter · Energy');
  await expect(includedCounters).toContainText('Utility plug · Energy');
  await expect(includedCounters).toContainText('Offline meter · Energy');
  await expect(includedCounters.getByRole('link', { name: 'Kitchen meter · Energy' })).toHaveAttribute(
    'href',
    '/devicepage/meter-a?tab=history&expose=energy'
  );
  await expect(page.getByRole('img', { name: /Household energy consumption: 12 buckets with data/ })).toBeVisible();
  await expect(page.locator('.nh-power-bars-canvas[data-ready="true"]')).toBeVisible();
  await expect(page.getByRole('img', { name: /Consumption by sensor:.*Kitchen meter · Energy 5 kWh/ })).toBeVisible();
  const rows = page.locator('.nh-power-sensor-row');
  await expect(rows).toHaveCount(14);
  await expect(page.locator('[data-device-id="meter-b"][data-expose="energy_today"]')).toContainText('Period reading · not summed');
  await expect(page.locator('[data-device-id="meter-b"][data-expose="power"]')).toContainText('300 W');
  await expect(page.locator('[data-device-id="meter-c"][data-expose="power"]')).toContainText('Last known · offline');
  await expect(page.locator('[data-device-id="meter-a"][data-expose="energy"] a.nh-power-device-link')).toHaveAttribute(
    'href',
    '/devicepage/meter-a?tab=history&expose=energy'
  );
  // Only cumulative energy counters fetch history; period readings and instantaneous sensors do not.
  await expect.poll(() => requests.map((request) => `${request.deviceIds[0]}:${request.exposes[0]}`).sort()).toEqual([
    'meter-a:energy',
    'meter-b:energy',
    'meter-c:energy',
  ]);
  await page.getByText('Show bucket values', { exact: true }).click();
  await expect(page.locator('.nh-power-chart-data table')).toContainText('Complete');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('excluding one overlapping energy sensor updates totals/charts and persists locally', async ({ page }) => {
  await installPowerFixture(page);
  await signIn(page, '/power');
  await expect(page.locator('.nh-power-total-value')).toHaveText('6.5 kWh');
  const row = page.locator('[data-device-id="meter-b"][data-expose="energy"]');
  const toggle = row.getByRole('checkbox');
  await expect(toggle).toBeChecked();
  await toggle.uncheck();
  await expect(page.locator('.nh-power-total-value')).toHaveText('6 kWh');
  await expect(page.locator('.nh-power-total-note')).toContainText('Observed across 2 included counters');
  const energyCard = page.locator('.nh-card', { has: page.getByRole('heading', { name: 'Energy consumption' }) });
  await expect(energyCard.getByRole('list', { name: 'Included energy counters' })).not.toContainText('Utility plug');
  await expect(page.getByRole('img', { name: /Consumption by sensor:/ })).not.toContainText('Utility plug · Energy');
  const stored = await page.evaluate(() => JSON.parse(localStorage.getItem('nodeherder_power_excluded') ?? '{}'));
  expect(stored).toEqual({ v: 1, excluded: [{ deviceId: 'meter-b', expose: 'energy' }] });
  await page.reload();
  await expect(page.locator('.nh-power-total-value')).toHaveText('6 kWh');
  await expect(page.locator('[data-device-id="meter-b"][data-expose="energy"]').getByRole('checkbox')).not.toBeChecked();
  await page.getByRole('button', { name: 'Include all', exact: true }).click();
  await expect(page.locator('.nh-power-total-value')).toHaveText('6.5 kWh');
  await expect(page.locator('[data-device-id="meter-b"][data-expose="energy"]').getByRole('checkbox')).toBeChecked();
  expect(await page.evaluate(() => localStorage.getItem('nodeherder_power_excluded'))).toBeNull();
});

test('period selection, sensor history charts and per-meter failure retry work', async ({ page }) => {
  const { requests } = await installPowerFixture(page, { failFirst: 'meter-b:energy' });
  await signIn(page, '/power');
  await expect(page.locator('.nh-power-total-value')).toHaveText('6 kWh');
  const failedRow = page.locator('[data-device-id="meter-b"][data-expose="energy"]');
  await expect(failedRow).toContainText('Could not load history');
  await expect(page.locator('.nh-power-total-note')).toContainText('total is incomplete');
  const updatedEnergyCard = page.locator('.nh-card', { has: page.getByRole('heading', { name: 'Energy consumption' }) });
  await expect(updatedEnergyCard.getByText('Partial coverage', { exact: true })).toBeVisible();
  await failedRow.getByRole('button', { name: /Retry history for Utility plug/ }).click();
  await expect(page.locator('.nh-power-total-value')).toHaveText('6.5 kWh');
  await expect(page.locator('.nh-power-total-note')).toContainText('complete coverage');

  const historyCard = page.locator('.nh-card', { has: page.getByRole('heading', { name: 'Sensor history' }) });
  const sensorSelect = historyCard.getByRole('combobox', { name: 'Sensor to chart' });
  await sensorSelect.selectOption({ label: 'Kitchen meter · Power' });
  await expect(historyCard.locator('.nh-history-canvas[data-ready="true"]')).toBeVisible();
  await expect.poll(() => requests.at(-1)).toMatchObject({ deviceIds: ['meter-a'], exposes: ['power'] });

  await sensorSelect.selectOption({ label: 'Kitchen meter · Energy' });
  await expect(historyCard.locator('.nh-power-bars-canvas[data-ready="true"]')).toBeVisible();
  await expect.poll(() => requests.at(-1)).toMatchObject({ deviceIds: ['meter-a'], exposes: ['energy'] });

  const before = requests.length;
  const period = page.getByRole('combobox', { name: 'Period' });
  await period.selectOption({ label: '7d' });
  await expect.poll(() => requests.length).toBeGreaterThanOrEqual(before + 3);
  for (const request of requests.slice(before)) {
    expect(Date.parse(request.time.to) - Date.parse(request.time.from)).toBeGreaterThan(6.9 * 24 * 3_600_000);
  }
  await expect(period.locator('option:checked')).toHaveText('7d');
  await page.reload();
  await expect(page.locator('.nh-power-total-value')).toHaveText('6.5 kWh');
  await expect(page.getByRole('combobox', { name: 'Period' }).locator('option:checked')).toHaveText('7d');
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem('nodeherder_power_period') ?? '{}'))).toEqual({
    v: 1,
    preset: '168',
  });

  const customPeriod = page.getByRole('combobox', { name: 'Period' });
  const beforeCustom = requests.length;
  await customPeriod.selectOption({ label: 'Custom' });
  await expect(page.getByText('Choose a valid period of at most 31 days.')).toBeVisible();
  await page.getByLabel('From', { exact: true }).fill('2026-12-20T10:00');
  await page.getByLabel('To', { exact: true }).fill('2026-12-21T10:00');
  await expect(page.getByText('Choose a valid period of at most 31 days.')).toHaveCount(0);
  await expect.poll(() => requests.length).toBeGreaterThanOrEqual(beforeCustom + 3);
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem('nodeherder_power_period') ?? '{}'))).toEqual({
    v: 1,
    preset: 'custom',
    custom: { from: '2026-12-20T10:00', to: '2026-12-21T10:00' },
  });
  await page.reload();
  await expect(page.getByRole('combobox', { name: 'Period' }).locator('option:checked')).toHaveText('Custom');
  await expect(page.getByLabel('From', { exact: true })).toHaveValue('2026-12-20T10:00');
  await expect(page.getByLabel('To', { exact: true })).toHaveValue('2026-12-21T10:00');
  await expect(page.getByText('Choose a valid period of at most 31 days.')).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('recorded period is separated from live gauges and pending history never shows a partial total', { tag: '@responsive' }, async ({ page }) => {
  let holdActive = false;
  let holdStarted!: () => void;
  let releaseHold!: () => void;
  const started = new Promise<void>((resolve) => {
    holdStarted = resolve;
  });
  const wait = new Promise<void>((resolve) => {
    releaseHold = resolve;
  });
  await installPowerFixture(page, {
    hold: { active: () => holdActive, skip: 1, started: () => holdStarted(), wait },
  });
  await signIn(page, '/power');
  await expect(page.locator('.nh-power-total-value')).toHaveText('6.5 kWh');

  const live = page.locator('section[aria-labelledby="power-live-heading"]');
  const recorded = page.locator('section.nh-power-recorded');
  await expect(recorded.getByRole('heading', { name: 'Recorded consumption' })).toBeVisible();
  await expect(recorded.getByRole('combobox', { name: 'Period' })).toBeVisible();
  await expect(live.getByRole('combobox', { name: 'Period' })).toHaveCount(0);
  await expect(live).toContainText('not filtered by the recorded period below');
  const livePower = live.locator('.nh-power-gauge').first();
  await expect(livePower).toContainText('1500 W');
  const energyCard = page.locator('.nh-card', { has: page.getByRole('heading', { name: 'Energy consumption' }) });

  holdActive = true;
  await recorded.getByRole('combobox', { name: 'Period' }).selectOption({ label: '7d' });
  await started;
  await expect(page.locator('.nh-power-total-note')).toContainText('Loading history');
  await expect(page.locator('.nh-power-total-value')).toHaveText('—');
  await expect(energyCard.getByText('Partial coverage', { exact: true })).toHaveCount(0);
  await expect(livePower).toContainText('1500 W');

  releaseHold();
  await expect(page.locator('.nh-power-total-value')).toHaveText('6.5 kWh');
  await expect(page.locator('.nh-power-total-note')).toContainText('complete coverage');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('all sensors excluded shows an explicit state and Include all restores totals and gauges', async ({ page }) => {
  await installPowerFixture(page);
  await signIn(page, '/power');
  await expect(page.locator('.nh-power-total-value')).toHaveText('6.5 kWh');
  await expect(page.locator('.nh-power-gauge')).toHaveCount(5);
  const boxes = page.locator('.nh-power-sensor-row input[type=checkbox]');
  const count = await boxes.count();
  expect(count).toBe(14);
  for (let index = 0; index < count; index += 1) await boxes.nth(index).uncheck();
  await expect(page.getByText('All power sensors are excluded from totals and charts.')).toBeVisible();
  await expect(page.locator('.nh-power-total-value')).toHaveText('—');
  await expect(page.getByText('Include cumulative energy counters to chart consumption over this period.')).toBeVisible();
  await expect(page.locator('.nh-power-gauge')).toHaveCount(0);
  const includeAll = page.getByRole('button', { name: 'Include all', exact: true });
  await expect(includeAll.first()).toBeVisible();
  await includeAll.first().click();
  await expect(page.locator('.nh-power-total-value')).toHaveText('6.5 kWh');
  await expect(page.locator('.nh-power-gauge')).toHaveCount(5);
  await expect(page.getByText('All power sensors are excluded from totals and charts.')).toHaveCount(0);
});

test('offline snapshot retains live rows without requesting history', async ({ page }) => {
  const { requests } = await installPowerFixture(page);
  await page.routeWebSocket(APP_WS_URL, (route) => {
    route.close({ code: 1012 });
  });
  await signIn(page, '/power');
  await expect(page.getByText(/Offline — showing the last hub snapshot/)).toBeVisible();
  await expect(page.locator('.nh-power-total-value')).toHaveText('—');
  await expect(page.locator('.nh-power-total-note')).toContainText('Connect to the hub to load recorded consumption.');
  await expect(page.getByText('Connect to load recorded consumption.')).toBeVisible();
  await expect(page.locator('.nh-power-gauge')).toHaveCount(5);
  await expect(page.locator('.nh-power-sensor-row')).toHaveCount(14);
  expect(requests).toHaveLength(0);
});


test('power lens shows no cost without a tariff and links to tariff settings', async ({ page }) => {
  await installPowerFixture(page);
  await signIn(page, '/power');
  await expect(page.locator('.nh-power-total-value')).toHaveText('6.5 kWh');
  const costBlock = page.locator('.nh-power-cost');
  await expect(costBlock).toHaveAttribute('data-tariff-state', 'unset');
  await expect(costBlock).toContainText('Add a tariff to estimate the cost of this period.');
  await expect(costBlock.getByRole('link', { name: 'Set up tariff' })).toHaveAttribute('href', '/settings?section=energy');
  await expect(page.locator('.nh-power-cost-value')).toHaveCount(0);
  await expect(costBlock).not.toContainText('£');
});

test('flat tariff shows estimated cost, standing charge and per-sensor costs', { tag: '@responsive' }, async ({ page }) => {
  await installPowerFixture(page, {
    tariff: {
      currency: 'GBP',
      unitRate: 0.3,
      standingChargePerDay: 0.5,
      source: { kind: 'manual', label: 'Manual' },
    },
  });
  await signIn(page, '/power');
  const energyCard = page.locator('.nh-card', { has: page.getByRole('heading', { name: 'Energy consumption' }) });
  const costBlock = energyCard.locator('.nh-power-cost');
  await expect(costBlock).toHaveAttribute('data-tariff-state', 'configured');
  await expect(costBlock.locator('.nh-power-cost-value')).toHaveText('£2.45');
  await expect(costBlock).toContainText('Energy £1.95 + standing charge £0.50');
  await expect(costBlock).toContainText('Manual');
  await expect(costBlock).toContainText('Tariff: 30.00p/kWh · standing charge 50.00p/day');
  await expect(costBlock.getByRole('link', { name: 'Edit tariff' })).toHaveAttribute('href', '/settings?section=energy');
  await expect(page.locator('[data-device-id="meter-a"][data-expose="energy"]')).toContainText('5 kWh · £1.50');
  await expect(page.locator('[data-device-id="meter-b"][data-expose="energy"]')).toContainText('0.5 kWh · £0.15');
  await expect(page.locator('[data-device-id="meter-c"][data-expose="energy"]')).toContainText('1 kWh · £0.30');
  await expect(page.locator('[data-device-id="meter-b"][data-expose="energy_today"]')).not.toContainText('£');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('time-of-use tariff cost and partial coverage are disclosed truthfully', { tag: '@responsive' }, async ({ page }) => {
  await installPowerFixture(page, {
    tariff: {
      currency: 'GBP',
      unitRate: 0.3,
      standingChargePerDay: 0.5,
      bands: [{ days: [1, 2, 3, 4, 5, 6, 7], start: '00:30', end: '04:30', rate: 0.1 }],
      source: { kind: 'manual', label: 'Manual' },
    },
  });
  await signIn(page, '/power');
  const period = page.getByRole('combobox', { name: 'Period' });
  await period.selectOption({ label: 'Custom' });
  await page.getByLabel('From', { exact: true }).fill('2026-12-21T00:00');
  await page.getByLabel('To', { exact: true }).fill('2026-12-22T00:00');
  const costBlock = page.locator('.nh-power-cost');
  await expect(costBlock.locator('.nh-power-cost-value')).not.toHaveText('—');
  await expect(costBlock).toContainText('Some readings span a price change; those parts use a time-weighted estimate.');
  // The off-peak band appears in the tariff summary and row details mark mixed pricing.
  await expect(costBlock).toContainText('Off-peak 10.00p/kWh Every day 00:30–04:30');
  await expect(page.locator('[data-device-id="meter-a"][data-expose="energy"]')).toContainText('mixed-price estimate');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});
