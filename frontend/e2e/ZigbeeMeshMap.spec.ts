import AxeBuilder from '@axe-core/playwright';
import { test, expect, signIn, waitForContentReady, APP_WS_URL } from './support/fixtures';
import { MOCK } from './support/mock';

const MAP_PATH = '/settings?section=zigbee-network';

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

function denseState() {
  return {
    status: 'ready',
    map: {
      nodes: [
        { id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName: 'Coordinator', model: 'CC1352P_2', manufacturer: 'Texas Instruments' },
        { id: '0x0000000000000001', networkAddress: 1, type: 'router', friendlyName: 'Living Room Light', model: 'Bulb', manufacturer: 'Ikea' },
        { id: '0x0000000000000002', networkAddress: 2, type: 'router', friendlyName: 'Kitchen power socket', model: 'Plug', manufacturer: 'Acme' },
        { id: '0x0000000000000003', networkAddress: 3, type: 'end_device', friendlyName: 'Attic room temperature', model: 'Sensor', manufacturer: 'Acme' },
        { id: '0x0000000000000004', networkAddress: 4, type: 'end_device', friendlyName: 'Attic smoke alarm', model: 'Alarm', manufacturer: 'Acme' },
      ],
      links: [
        { source: '0x0000000000000000', target: '0x0000000000000001', lqi: 200 },
        { source: '0x0000000000000001', target: '0x0000000000000000', lqi: 190 },
        { source: '0x0000000000000001', target: '0x0000000000000003', lqi: 38 },
        { source: '0x0000000000000003', target: '0x0000000000000001', lqi: 150 },
        { source: '0x0000000000000000', target: '0x0000000000000002', lqi: 120 },
        { source: '0x0000000000000002', target: '0x0000000000000004', lqi: 80 },
      ],
    },
    updatedAt: '2026-12-20T12:00:00Z',
  };
}

test('dense mesh map groups reciprocal links and focuses a traced weak connection', async ({ page }) => {
  const dense = denseState();
  await page.route(/\/api\/zigbee\/network-map$/, (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(dense) })
  );
  await signIn(page, MAP_PATH);
  const map = page.locator('.nh-zigbee-map');
  await expect(map.getByText('5 nodes', { exact: true })).toBeVisible();
  await expect(map.getByText('4 links', { exact: true })).toBeVisible();
  await expect(map.getByText('1 weak link', { exact: true })).toBeVisible();
  await expect(map.locator('.nh-mesh-svg-links line')).toHaveCount(4);
  await expect(map.locator('.nh-mesh-svg-links line.is-weak')).toHaveCount(1);

  const weakRow = map.locator('.nh-mesh-link-row', { hasText: 'Attic room temperature' });
  await expect(weakRow).toContainText('↔');
  await expect(weakRow).toContainText('38 LQI');
  await expect(weakRow).toContainText('150 LQI');
  await weakRow.click();

  await expect(map.getByRole('heading', { name: 'Living Room Light', exact: true })).toBeVisible();
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(1);
  await expect(map.locator('.nh-mesh-node.is-neighbor')).toHaveCount(2);
  await expect(map.locator('.nh-mesh-node.is-dimmed')).toHaveCount(2);
  await expect(map.locator('.nh-mesh-svg-links-focus line')).toHaveCount(2);
  await expect(map.locator('.nh-mesh-svg-links-focus line.is-traced')).toHaveCount(1);
  await expect(map.locator('.nh-mesh-svg-links-base line.is-dimmed')).toHaveCount(2);
  await expect(map.locator('.nh-mesh-svg-labels text')).toHaveCount(3);
  await expect(map.getByRole('button', { name: 'Clear focus', exact: true })).toBeVisible();

  // Focus stays on the weak-link row button; Escape must still clear the map focus.
  await page.keyboard.press('Escape');
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(0);
  await expect(map.locator('.nh-mesh-node.is-dimmed')).toHaveCount(0);
  await expect(map.locator('.nh-mesh-svg-links-focus')).toHaveCount(0);
  await expect(map.getByRole('button', { name: 'Clear focus', exact: true })).toHaveCount(0);

  const coordinator = map.locator('.nh-mesh-node[data-node-id="0x0000000000000000"]');
  await weakRow.click();
  await expect(map.locator('.nh-mesh-svg-links-focus line.is-traced')).toHaveCount(1);
  await coordinator.click();
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(1);
  await expect(map.locator('.nh-mesh-svg-links-focus line.is-traced')).toHaveCount(0);
  await map.locator('.nh-mesh-svg').click({ position: { x: 8, y: 8 } });
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(0);

  await coordinator.focus();
  await page.keyboard.press('Enter');
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(1);
  await map.getByRole('button', { name: 'Clear focus', exact: true }).click();
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(0);
});

test('mesh map focus survives zoom and pan drags without accidental clearing', async ({ page }) => {
  const dense = denseState();
  await page.route(/\/api\/zigbee\/network-map$/, (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(dense) })
  );
  await signIn(page, MAP_PATH);
  const map = page.locator('.nh-zigbee-map');
  const svg = map.locator('.nh-mesh-svg');
  await map.locator('.nh-mesh-node[data-node-id="0x0000000000000001"]').click();
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(1);
  await map.getByRole('button', { name: 'Zoom in', exact: true }).click();
  await expect(map.locator('.nh-mesh-zoom')).toHaveText('125%');
  const box = await svg.boundingBox();
  expect(box).not.toBeNull();
  if (!box) throw new Error('mesh map SVG is not visible');
  await page.mouse.move(box.x + 12, box.y + box.height * 0.5);
  await page.mouse.down();
  await page.mouse.move(box.x + 72, box.y + box.height * 0.5 - 20, { steps: 4 });
  await page.mouse.up();
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(1);
  await expect(map.locator('.nh-mesh-svg-links-focus line')).toHaveCount(2);
});

test('mesh map appearance of dense reciprocal and weak links stays accessible on a phone', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const dense = denseState();
  await page.route(/\/api\/zigbee\/network-map$/, (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(dense) })
  );
  await signIn(page, MAP_PATH);
  const map = page.locator('.nh-zigbee-map');
  await expect(map.getByText('4 links', { exact: true })).toBeVisible();
  await map.locator('.nh-mesh-link-row', { hasText: 'Attic room temperature' }).click();
  await expect(map.getByRole('button', { name: 'Clear focus', exact: true })).toBeVisible();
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

test('mesh map layout renders validated topology, diagnostics and device navigation', { tag: ['@smoke', '@responsive'] }, async ({ page }) => {
  await signIn(page, MAP_PATH);
  const map = page.locator('.nh-zigbee-map');
  await expect(map).toBeVisible();
  await expect(page.getByRole('heading', { level: 2, name: 'Zigbee network', exact: true })).toBeVisible();
  await expect(page.getByText(/On-demand topology from Zigbee2MQTT/)).toBeVisible();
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

test('mesh map zooms, pans and centres while keeping node selection usable', async ({ page }) => {
  await signIn(page, MAP_PATH);
  const map = page.locator('.nh-zigbee-map');
  const svg = map.locator('.nh-mesh-svg');
  const viewport = map.locator('.nh-mesh-viewport');
  const zoom = map.locator('.nh-mesh-zoom');
  await expect(map.getByText('4 nodes', { exact: true })).toBeVisible();
  await map.scrollIntoViewIfNeeded();
  await expect(zoom).toHaveText('100%');
  await expect(viewport).toHaveAttribute('transform', 'translate(0 0) scale(1)');

  await map.getByRole('button', { name: 'Zoom in', exact: true }).click();
  await expect(zoom).toHaveText('125%');
  await expect(viewport).toHaveAttribute('transform', 'translate(-125 -87.5) scale(1.25)');

  const box = await svg.boundingBox();
  expect(box).not.toBeNull();
  if (!box) throw new Error('mesh map SVG is not visible');
  await page.mouse.move(box.x + box.width * 0.5, box.y + box.height * 0.5);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width * 0.5 - 80, box.y + box.height * 0.5 - 40, { steps: 4 });
  await page.mouse.up();
  const panned = await viewport.getAttribute('transform');
  const match = panned?.match(/^translate\(([-\d.]+) ([-\d.]+)\) scale\(([-\d.]+)\)$/);
  expect(match).toBeTruthy();
  expect(Number(match?.[1])).toBeLessThan(-125);
  expect(Number(match?.[2])).toBeLessThan(-87.5);
  expect(Number(match?.[3])).toBeCloseTo(1.25);
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(0);
  await expect(map.locator('.nh-mesh-node[aria-pressed="true"]')).toHaveCount(0);
  await expect(map.getByRole('heading', { name: 'Coordinator', exact: true })).toHaveCount(0);

  const coordinatorNode = map.locator('.nh-mesh-node[data-node-id="0x0000000000000000"]');
  await coordinatorNode.click();
  await expect(map.getByRole('heading', { name: 'Coordinator', exact: true })).toBeVisible();

  await map.getByRole('button', { name: 'Centre map', exact: true }).click();
  await expect(zoom).toHaveText('100%');
  await expect(viewport).toHaveAttribute('transform', 'translate(0 0) scale(1)');

  await map.getByRole('button', { name: 'Zoom out', exact: true }).click();
  await expect(zoom).toHaveText('80%');
  await expect(viewport).toHaveAttribute('transform', 'translate(100 70) scale(0.8)');
  await map.getByRole('button', { name: 'Centre map', exact: true }).click();

  await svg.focus();
  await page.keyboard.press('=');
  await expect(zoom).toHaveText('125%');
  await page.keyboard.press('ArrowLeft');
  expect(await viewport.getAttribute('transform')).toMatch(/^translate\(-/);
  await page.keyboard.press('0');
  await expect(zoom).toHaveText('100%');
  await expect(viewport).toHaveAttribute('transform', 'translate(0 0) scale(1)');
});

test('mesh map wheel zoom anchors on the pointer without scrolling and enforces zoom limits', async ({ page }) => {
  await signIn(page, MAP_PATH);
  const map = page.locator('.nh-zigbee-map');
  const svg = map.locator('.nh-mesh-svg');
  const viewport = map.locator('.nh-mesh-viewport');
  const zoom = map.locator('.nh-mesh-zoom');
  const zoomIn = map.getByRole('button', { name: 'Zoom in', exact: true });
  const zoomOut = map.getByRole('button', { name: 'Zoom out', exact: true });
  const centre = map.getByRole('button', { name: 'Centre map', exact: true });
  await expect(map.getByText('4 nodes', { exact: true })).toBeVisible();
  await map.scrollIntoViewIfNeeded();
  const box = await svg.boundingBox();
  expect(box).not.toBeNull();
  if (!box) throw new Error('mesh map SVG is not visible');
  const target = { x: Math.round(box.x + box.width * 0.25), y: Math.round(box.y + box.height * 0.25) };
  const focus = await svg.evaluate((element, point) => {
    const svgElement = element as SVGSVGElement;
    const ctm = svgElement.getScreenCTM();
    if (!ctm) return null;
    const svgPoint = svgElement.createSVGPoint();
    svgPoint.x = point.x;
    svgPoint.y = point.y;
    const mapped = svgPoint.matrixTransform(ctm.inverse());
    return { x: mapped.x, y: mapped.y };
  }, target);
  expect(focus).not.toBeNull();
  if (!focus) throw new Error('could not resolve SVG pointer coordinates');

  await page.evaluate(() => {
    const state = window as unknown as { nhMeshWheelPrevented?: boolean };
    state.nhMeshWheelPrevented = false;
    window.addEventListener(
      'wheel',
      (event) => {
        state.nhMeshWheelPrevented = event.defaultPrevented;
      },
      { passive: true }
    );
  });
  const scrollBefore = await page.evaluate(() => window.scrollY);
  await page.mouse.move(target.x, target.y);
  await page.mouse.wheel(0, -120);
  await expect(zoom).toHaveText('125%');
  expect(
    await page.evaluate(() => (window as unknown as { nhMeshWheelPrevented?: boolean }).nhMeshWheelPrevented)
  ).toBe(true);
  expect(await page.evaluate(() => window.scrollY)).toBe(scrollBefore);
  const wheelMatch = (await viewport.getAttribute('transform'))?.match(
    /^translate\(([-\d.]+) ([-\d.]+)\) scale\(([-\d.]+)\)$/
  );
  expect(wheelMatch).toBeTruthy();
  expect(Number(wheelMatch?.[1])).toBeCloseTo(-0.25 * focus.x, 2);
  expect(Number(wheelMatch?.[2])).toBeCloseTo(-0.25 * focus.y, 2);

  await centre.click();
  for (let i = 0; i < 7; i += 1) await zoomIn.click();
  await expect(zoom).toHaveText('400%');
  await expect(zoomIn).toBeDisabled();
  await centre.click();
  for (let i = 0; i < 4; i += 1) await zoomOut.click();
  await expect(zoom).toHaveText('50%');
  await expect(zoomOut).toBeDisabled();
});

test('mesh map view resets when a new map snapshot arrives', async ({ page }) => {
  let send: ((data: string) => void) | undefined;
  await page.routeWebSocket(APP_WS_URL, (route) => {
    route.connectToServer();
    send = (data) => route.send(data);
  });
  await signIn(page, MAP_PATH);
  const map = page.locator('.nh-zigbee-map');
  const viewport = map.locator('.nh-mesh-viewport');
  const zoom = map.locator('.nh-mesh-zoom');
  await expect(map.getByText('4 nodes', { exact: true })).toBeVisible();
  await expect.poll(() => typeof send).toBe('function');
  await map.locator(`.nh-mesh-node[data-node-id="${MOCK.livingRoomLight.id}"]`).click();
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(1);
  await map.getByRole('button', { name: 'Zoom in', exact: true }).click();
  await expect(zoom).toHaveText('125%');
  await expect(viewport).toHaveAttribute('transform', 'translate(-125 -87.5) scale(1.25)');

  const next = readyState();
  next.updatedAt = '2026-12-20T12:05:00Z';
  send!(JSON.stringify({ type: 'zigbeeNetworkMap', payload: next }));
  await expect(zoom).toHaveText('100%');
  await expect(viewport).toHaveAttribute('transform', 'translate(0 0) scale(1)');
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(1);

  const trimmed = {
    ...readyState(),
    map: { nodes: [readyState().map.nodes[0]], links: [] },
    updatedAt: '2026-12-20T12:10:00Z',
  };
  send!(JSON.stringify({ type: 'zigbeeNetworkMap', payload: trimmed }));
  await expect(map.locator('.nh-mesh-node.is-selected')).toHaveCount(0);
  await expect(map.getByRole('button', { name: 'Clear focus', exact: true })).toHaveCount(0);
  await expect(map.getByText('1 node', { exact: true })).toBeVisible();
});

test('mesh map ignores stale pointer drag after release outside the map', async ({ page }) => {
  await signIn(page, MAP_PATH);
  const map = page.locator('.nh-zigbee-map');
  const svg = map.locator('.nh-mesh-svg');
  const viewport = map.locator('.nh-mesh-viewport');
  await expect(map.getByText('4 nodes', { exact: true })).toBeVisible();
  await map.scrollIntoViewIfNeeded();
  await map.getByRole('button', { name: 'Zoom in', exact: true }).click();
  const zoomed = 'translate(-125 -87.5) scale(1.25)';
  await expect(viewport).toHaveAttribute('transform', zoomed);
  const box = await svg.boundingBox();
  expect(box).not.toBeNull();
  if (!box) throw new Error('mesh map SVG is not visible');

  const start = { x: box.x + 1, y: box.y + box.height / 2 };
  const hitsSvg = await page.evaluate(({ x, y }) => {
    return Boolean(document.elementFromPoint(x, y)?.closest('.nh-mesh-svg'));
  }, start);
  expect(hitsSvg).toBe(true);
  await page.mouse.move(start.x, start.y);
  await page.mouse.down();
  await page.mouse.move(box.x - 1, start.y);
  await page.mouse.up();
  await page.mouse.move(box.x + box.width * 0.5, box.y + box.height * 0.5, { steps: 4 });
  await expect(viewport).toHaveAttribute('transform', zoomed);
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
  await expect(mapRegion.getByRole('heading', { level: 3, name: 'No mesh map yet', exact: true })).toBeVisible();
  await expect(page.locator('.nh-settings-body h2')).toHaveCount(1);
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
