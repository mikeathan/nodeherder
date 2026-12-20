import AxeBuilder from '@axe-core/playwright';
import { test, expect, signIn, waitForContentReady, APP_WS_URL } from './support/fixtures';
import { MOCK } from './support/mock';

const MAP_PATH = '/groupdashboard?lens=devices&layout=map';

function readyState() {
  return {
    status: 'ready',
    map: {
      nodes: [
        { id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName: 'Coordinator', model: 'CC1352P_2', manufacturer: 'Texas Instruments' },
        { id: MOCK.livingRoomLight.id, networkAddress: 9, type: 'router', friendlyName: MOCK.livingRoomLight.name, model: 'Bulb', manufacturer: 'Ikea' },
        { id: MOCK.presenceAutomation.id, networkAddress: 19, type: 'end_device', friendlyName: MOCK.presenceAutomation.name, model: 'Sensor', manufacturer: 'Acme' },
        { id: '0x00000000000000ff', networkAddress: 255, type: 'unknown', friendlyName: 'Attic Sensor', model: '', manufacturer: '' },
      ],
      links: [
        { source: '0x0000000000000000', target: MOCK.livingRoomLight.id, lqi: 142 },
        { source: MOCK.livingRoomLight.id, target: MOCK.presenceAutomation.id, lqi: 42 },
        { source: MOCK.livingRoomLight.id, target: '0x00000000000000ff', lqi: 70 },
      ],
    },
    updatedAt: '2026-12-20T12:00:00Z',
  };
}

test('mesh map layout renders validated topology, diagnostics and device navigation', { tag: ['@smoke', '@responsive'] }, async ({ page }) => {
  await signIn(page, MAP_PATH);
  const map = page.locator('.nh-zigbee-map');
  await expect(map).toBeVisible();
  await expect(map.getByRole('heading', { name: 'Mesh map', exact: true })).toBeVisible();
  await expect(map.getByText('4 nodes', { exact: true })).toBeVisible();
  await expect(map.getByText('3 links', { exact: true })).toBeVisible();
  await expect(map.locator('.nh-mesh-node')).toHaveCount(4);
  await expect(map.locator('.nh-mesh-svg-links line.is-weak')).toHaveCount(1);
  await expect(map.getByText('42 LQI', { exact: true })).toBeVisible();
  await expect(map.getByText('1 weak link', { exact: true })).toBeVisible();
  await expect(map.getByText('2 not in device list', { exact: true })).toBeVisible();
  await expect(map.getByText(/Weak link \(LQI below 50\)/)).toBeVisible();

  const unknown = map.locator(`.nh-mesh-node-row[data-node-id="0x00000000000000ff"]`).last();
  await unknown.click();
  await expect(map.getByText('Not in device list', { exact: true }).last()).toBeVisible();
  await expect(map.getByRole('link', { name: 'Open device page' })).toHaveCount(0);

  const light = map.locator(`.nh-mesh-node-row[data-node-id="${MOCK.livingRoomLight.id}"]`);
  await light.focus();
  await light.press('Enter');
  await expect(map.getByRole('heading', { name: MOCK.livingRoomLight.name, exact: true })).toBeVisible();
  await expect(map.locator('.nh-mesh-details').getByText('42 LQI', { exact: true })).toBeVisible();
  await map.getByRole('link', { name: 'Open device page' }).click();
  await expect(page).toHaveURL(new RegExp(`/devicepage/${MOCK.livingRoomLight.id}$`));
});

test('mesh map requests on demand, keeps the previous map on timeout and rejects malformed pushes', async ({ page }) => {
  let send: ((data: string) => void) | undefined;
  await page.routeWebSocket(APP_WS_URL, (route) => {
    route.connectToServer();
    send = (data) => route.send(data);
  });
  let refreshes = 0;
  const ready = readyState();
  await page.route(/\/api\/zigbee\/network-map$/, (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ready) })
  );
  await page.route(/\/api\/zigbee\/network-map\/refresh$/, (route) => {
    refreshes += 1;
    return route.fulfill({
      status: 202,
      contentType: 'application/json',
      body: JSON.stringify({ status: 'requesting', map: ready.map, updatedAt: ready.updatedAt, requestedAt: '2026-12-20T12:01:00Z' }),
    });
  });
  await signIn(page, MAP_PATH);
  await expect.poll(() => typeof send).toBe('function');
  await expect(page.locator('.nh-zigbee-map').getByText('4 nodes', { exact: true })).toBeVisible();

  await page.getByRole('button', { name: 'Refresh map', exact: true }).click();
  await expect.poll(() => refreshes).toBe(1);
  const mapRegion = page.locator('.nh-zigbee-map');
  await expect(mapRegion.getByText(/Requesting a fresh map/)).toBeVisible();
  await expect(mapRegion.getByText('4 nodes', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Refresh map', exact: true })).toBeDisabled();

  send!(JSON.stringify({ type: 'zigbeeNetworkMap', payload: { ...ready, status: 'failed', error: 'timeout' } }));
  await expect(mapRegion.getByText(/did not answer the network map request in time/)).toBeVisible();
  await expect(mapRegion.getByText('4 nodes', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Refresh map', exact: true })).toBeEnabled();

  // A malformed pushed state must not replace the valid snapshot.
  send!(JSON.stringify({ type: 'zigbeeNetworkMap', payload: { status: 'ready', map: [] } }));
  await expect(mapRegion.getByText('4 nodes', { exact: true })).toBeVisible();
});

test('idle mesh map exposes an explicit load action and keeps topology out of browser storage', async ({ page }) => {
  let send: ((data: string) => void) | undefined;
  await page.routeWebSocket(APP_WS_URL, (route) => {
    route.connectToServer();
    send = (data) => route.send(data);
  });
  let refreshes = 0;
  await page.route(/\/api\/zigbee\/network-map$/, (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ status: 'idle' }) })
  );
  await page.route(/\/api\/zigbee\/network-map\/refresh$/, (route) => {
    refreshes += 1;
    return route.fulfill({
      status: 202,
      contentType: 'application/json',
      body: JSON.stringify({ status: 'requesting', requestedAt: '2026-12-20T12:00:00Z' }),
    });
  });
  await signIn(page, MAP_PATH);
  await expect.poll(() => typeof send).toBe('function');
  const mapRegion = page.locator('.nh-zigbee-map');
  await expect(mapRegion.getByRole('heading', { name: 'No mesh map yet', exact: true })).toBeVisible();
  expect(refreshes).toBe(0);

  await page.getByRole('button', { name: 'Load map', exact: true }).click();
  await expect.poll(() => refreshes).toBe(1);
  await expect(mapRegion.getByText(/Requesting a fresh map/)).toBeVisible();

  send!(JSON.stringify({ type: 'zigbeeNetworkMap', payload: readyState() }));
  await expect(mapRegion.getByText('4 nodes', { exact: true })).toBeVisible();
  const stored = await page.evaluate(() =>
    Object.keys(localStorage).filter((key) => JSON.stringify(localStorage.getItem(key)).includes('0x0000000000000000'))
  );
  expect(stored).toEqual([]);
});

test('mesh map refresh rejection keeps the map and reports a bounded error', async ({ page }) => {
  const ready = readyState();
  await page.route(/\/api\/zigbee\/network-map$/, (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ready) })
  );
  await page.route(/\/api\/zigbee\/network-map\/refresh$/, (route) =>
    route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ error: 'mqtt_unavailable' }) })
  );
  await signIn(page, MAP_PATH);
  await expect(page.locator('.nh-zigbee-map').getByText('4 nodes', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Refresh map', exact: true }).click();
  const mapRegion = page.locator('.nh-zigbee-map');
  await expect(mapRegion.getByText(/MQTT broker is not connected/)).toBeVisible();
  await expect(mapRegion.getByText('4 nodes', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Refresh map', exact: true })).toBeEnabled();
});

test('a failed state read shows a retryable error and recovers without requesting a map', async ({ page }) => {
  let reads = 0;
  await page.route(/\/api\/zigbee\/network-map$/, (route) => {
    reads += 1;
    if (reads === 1) {
      return route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ error: 'service_unavailable' }) });
    }
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(readyState()) });
  });
  await signIn(page, MAP_PATH);
  const mapRegion = page.locator('.nh-zigbee-map');
  await expect(mapRegion.getByText(/unavailable on this hub/)).toBeVisible();
  const retry = page.getByRole('button', { name: 'Retry loading map state', exact: true });
  await expect(retry).toBeEnabled();
  await retry.click();
  await expect(mapRegion.getByText('4 nodes', { exact: true })).toBeVisible();
  await expect(mapRegion.getByText(/unavailable on this hub/)).toHaveCount(0);
});

test('a websocket reconnect reloads stale requesting state without requesting a new map', async ({ page }) => {
  let send: ((data: string) => void) | undefined;
  let closeSocket: (() => void) | undefined;
  await page.routeWebSocket(APP_WS_URL, (route) => {
    route.connectToServer();
    send = (data) => route.send(data);
    closeSocket = () => route.close({ code: 1012 });
  });
  let reads = 0;
  const stale = {
    ...readyState(),
    status: 'requesting',
    requestedAt: '2026-12-20T12:01:00Z',
  };
  await page.route(/\/api\/zigbee\/network-map$/, (route) => {
    reads += 1;
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(reads === 1 ? stale : readyState()),
    });
  });
  await signIn(page, MAP_PATH);
  await expect.poll(() => typeof send).toBe('function');
  const mapRegion = page.locator('.nh-zigbee-map');
  await expect(mapRegion.getByText(/Requesting a fresh map/)).toBeVisible();
  await expect(mapRegion.getByText('4 nodes', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Refresh map', exact: true })).toBeDisabled();

  closeSocket!();
  await expect.poll(() => reads, { timeout: 10_000 }).toBeGreaterThanOrEqual(2);
  await expect(mapRegion.getByText(/Requesting a fresh map/)).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Refresh map', exact: true })).toBeEnabled();
});

test('mesh map fits a phone viewport and has no serious automated accessibility violations', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page, MAP_PATH);
  const map = page.locator('.nh-zigbee-map');
  await expect(map.getByText('4 nodes', { exact: true })).toBeVisible();
  await waitForContentReady(page);
  const overflow = await page.evaluate(() => {
    const scrollers = [document.documentElement, ...Array.from(document.querySelectorAll<HTMLElement>('.nh-app-main'))];
    return scrollers.map((element) => element.scrollWidth - element.clientWidth).filter((delta) => delta > 1);
  });
  expect(overflow).toEqual([]);
  const results = await new AxeBuilder({ page }).analyze();
  const serious = results.violations.filter((violation) => violation.impact === 'serious' || violation.impact === 'critical');
  expect(serious).toEqual([]);
});
