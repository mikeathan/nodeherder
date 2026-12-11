import { test, expect, signIn, APP_WS_URL } from './support/fixtures';
import type { Locator } from '@playwright/test';
import { ui } from './support/ui';
import { MOCK } from './support/mock';
import { expectColorToken, expectContrast, expectDarkSurface, expectFlatSurface } from './support/contrast';

/** True when an overflow-hidden, nowrap element still fits on one rendered line. */
async function isOneLine(locator: Locator): Promise<boolean> {
  return locator.evaluate((element) => element.scrollHeight <= element.clientHeight + 1);
}

test('Home tile footer shows only the report age', async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = 'online';
    light.last_seen = new Date().toISOString();
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  const meta = tile.locator('.nh-tile-meta');
  await expect(meta).toBeVisible();
  await expect(meta).not.toContainText(/Test Light 4/i);
  await expect(meta).toContainText('Report age');
  await expect(meta.locator('time')).toBeVisible();
  await expect(meta.locator('svg.nh-ic')).toHaveCount(1);
  await expect(tile).toHaveAttribute('data-presentation', 'online');
  await expectFlatSurface(tile);
  await page.setViewportSize({ width: 360, height: 800 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await isOneLine(tile.locator('.nh-tile-value'))).toBe(true);
  expect(await isOneLine(meta)).toBe(true);
});

test('online device with no last_seen keeps its normal icon and flat tile', async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = 'online';
    light.last_seen = '';
    light.exposes.state.data = 'ON';
    light.exposes.brightness.data = 184;
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  await expect(tile).toHaveClass(/is-online/);
  await expect(tile).toHaveClass(/is-freshness-unknown/);
  await expect(tile).not.toHaveClass(/is-unknown/);
  await expect(tile).toHaveAttribute('data-presentation', 'online');
  await expect(tile.locator('.nh-tile-ic')).toHaveCSS('color', 'rgb(242, 176, 30)');
  await expectFlatSurface(tile);
  await page.setViewportSize({ width: 360, height: 800 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await isOneLine(tile.locator('.nh-tile-value'))).toBe(true);
  expect(await isOneLine(tile.locator('.nh-tile-meta'))).toBe(true);
});

test('Home tile retains its confirmed reading and appearance while a toggle awaits confirmation', async ({ page }) => {
  const commands: { id: string; name: string; value: unknown }[] = [];
  let confirm!: () => void;
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = 'online';
    light.exposes.state.data = 'ON';
    light.exposes.brightness.data = 184;
    await route.fulfill({ response, json: body });
  });
  await page.routeWebSocket(APP_WS_URL, (socket) => {
    socket.onMessage((raw) => {
      const frame = JSON.parse(String(raw));
      if (frame.type === 'deviceSetValue') commands.push(frame.payload);
    });
    confirm = () => socket.send(JSON.stringify({ type: 'deviceUpdated', payload: {
      id: MOCK.livingRoomLight.id, data: { state: commands[0].value },
    } }));
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  const toggle = tile.locator('button.nh-tile-ic');
  const value = tile.locator('.nh-tile-value');
  await expect(value).toHaveText(/72\s*%/);
  const before = { text: await value.innerText(), color: await value.evaluate((el) => getComputedStyle(el).color) };
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-busy', 'true');
  await expect(toggle).toHaveAttribute('aria-pressed', 'true');
  await expect(value).toHaveText(before.text);
  await expect(value).toHaveCSS('color', before.color);
  await expect(tile.getByText(/Sending|Waiting for device confirmation/)).toHaveCount(0);
  await expect(tile.locator('.nh-spin')).toHaveCount(0);
  await toggle.click();
  await expect.poll(() => commands.length).toBe(1);
  expect(commands[0]).toEqual({ id: MOCK.livingRoomLight.id, name: 'state', value: 'OFF' });
  confirm();
  await expect(toggle).toHaveAttribute('aria-pressed', 'false');
  await expect(toggle).not.toHaveAttribute('aria-busy', 'true');
});

test('restored device past the grace is not reporting, not live', async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = 'unknown';
    light.last_seen = new Date(Date.now() - 22 * 60 * 1000).toISOString();
    light.exposes.brightness.data = 184;
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  await expect(tile).toHaveClass(/is-not-reporting/);
  await expect(tile).toHaveAttribute('data-presentation', 'not-reporting');
  await expect(tile).toHaveAttribute('data-tone', 'warn');
  await expectFlatSurface(tile);
  await expect(tile.locator('.nh-tile-last-known')).toHaveCount(0);
  await expect(tile.getByText('Last known', { exact: true })).toHaveCount(0);
  const value = tile.locator('.nh-tile-value');
  await expect(value).toContainText(/72\s*%/);
  const meta = tile.locator('.nh-tile-meta');
  await expect(meta).toHaveClass(/is-not-reporting/);
  await expectColorToken(meta, '--nh-warn-strong');
  await expect(meta.locator('.nh-tile-status-icon')).toBeVisible();
  await expect(meta.locator('.sr-only')).toContainText('Not reporting');
  await expect(meta).toContainText(/min ago/);
  expect(await isOneLine(value)).toBe(true);
  expect(await isOneLine(meta)).toBe(true);
  await expectContrast(meta, tile, 4.5);
  await expectContrast(meta.locator('.nh-tile-status-icon'), meta.locator('.nh-tile-status-icon'), 3, tile);
  await expectColorToken(tile.locator('.nh-tile-ic'), '--nh-warn-strong');
  await expectContrast(tile.locator('.nh-tile-ic'), tile.locator('.nh-tile-ic'), 3, tile);
  await expect(tile.locator('.nh-tile-body')).toHaveAccessibleName(
    /^Brightness 72\s*% Not reporting: last known \d+ min ago$/
  );
  await expect(tile.locator('button.nh-tile-ic')).toBeDisabled();

  await tile.locator('.nh-tile-body').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.locator('.entity-warning')).toContainText('Not reporting');
  await expect(dialog.locator('.entity-last-known')).toContainText('Last known');
  await expect(dialog.getByRole('slider')).toBeDisabled();
});

test('restored, unknown and offline home tiles stay compact and explicit', { tag: '@responsive' }, async ({ page }) => {
  let mode: 'starting' | 'unknown' | 'offline' = 'starting';
  const lastSeen = (): string => {
    if (mode === 'starting') return new Date().toISOString();
    if (mode === 'unknown') return '';
    return new Date(Date.now() - 13 * 60 * 1000).toISOString();
  };
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = mode === 'offline' ? 'offline' : 'unknown';
    light.last_seen = lastSeen();
    light.exposes.brightness.data = 184;
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  const value = tile.locator('.nh-tile-value');
  const meta = tile.locator('.nh-tile-meta');

  await expect(tile).toHaveClass(/is-starting/);
  await expect(tile).toHaveAttribute('data-presentation', 'starting');
  await expect(tile).toHaveAttribute('data-tone', 'info');
  await expectFlatSurface(tile);
  await expect(value).toContainText(/72\s*%/);
  await expect(meta).toHaveClass(/is-starting/);
  await expect(meta).toContainText('waiting');
  await expect(meta.locator('.sr-only')).toContainText('Starting');
  await expectColorToken(meta, '--nh-info-strong');
  await expect(tile.locator('.nh-tile-status-icon')).toHaveCount(0);
  await expect(tile.locator('button.nh-tile-ic')).toBeDisabled();
  expect(await isOneLine(value)).toBe(true);
  expect(await isOneLine(meta)).toBe(true);
  await expectContrast(meta, tile, 4.5);
  await expectColorToken(tile.locator('.nh-tile-ic'), '--nh-info-strong');
  await expectContrast(tile.locator('.nh-tile-ic'), tile.locator('.nh-tile-ic'), 3, tile);
  await expect(tile.locator('.nh-tile-body')).toHaveAccessibleName(
    /^Brightness 72\s*% Starting: Waiting for first report$/
  );
  await page.setViewportSize({ width: 360, height: 800 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await isOneLine(value)).toBe(true);
  expect(await isOneLine(meta)).toBe(true);

  mode = 'unknown';
  await page.reload();
  await expect(tile).toHaveClass(/is-unknown/);
  await expect(tile).toHaveAttribute('data-presentation', 'unknown');
  await expect(tile).toHaveAttribute('data-tone', 'muted');
  await expectFlatSurface(tile);
  await expectColorToken(tile.locator('.nh-tile-ic'), '--nh-text-muted');
  await expect(value).toContainText('—');
  await expect(meta).toContainText('no updates');
  await expect(meta.locator('.sr-only')).toContainText('Unknown');
  await expectColorToken(meta, '--nh-text-muted');
  await expect(tile.locator('button.nh-tile-ic')).toBeDisabled();
  expect(await isOneLine(value)).toBe(true);
  expect(await isOneLine(meta)).toBe(true);
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  await expectContrast(meta, tile, 4.5);
  await expectContrast(tile.locator('.nh-tile-ic'), tile.locator('.nh-tile-ic'), 3, tile);
  await expect(tile.locator('.nh-tile-body')).toHaveAccessibleName(/^Brightness — Unknown: No updates yet$/);

  mode = 'offline';
  await page.reload();
  await expect(tile).toHaveClass(/is-offline/);
  await expect(tile).toHaveAttribute('data-presentation', 'offline');
  await expect(tile).toHaveAttribute('data-tone', 'danger');
  await expect(value).toContainText('Offline');
  await expect(meta).toContainText(/min ago/);
  await expect(meta.locator('.sr-only')).toContainText('Last seen');
  await expectColorToken(meta, '--nh-text-muted');
  await expect(tile.locator('button.nh-tile-ic')).toBeDisabled();
  await expectFlatSurface(tile);
  await expect(tile).toHaveCSS('opacity', '1');
  await expect(tile.locator('.nh-tile-ic')).toHaveCSS('filter', 'none');
  await expectColorToken(tile.locator('.nh-tile-ic'), '--nh-danger-strong');
  await expectColorToken(value, '--nh-danger-strong');
  expect(await isOneLine(value)).toBe(true);
  expect(await isOneLine(meta)).toBe(true);
  await expectContrast(value, tile, 4.5);
  await expectContrast(meta, tile, 4.5);
  await expectContrast(tile.locator('.nh-tile-ic'), tile.locator('.nh-tile-ic'), 3, tile);
  await expect(tile.locator('.nh-tile-body')).toHaveAccessibleName(
    /^Brightness Offline Last seen \d+ min ago$/
  );

  await page.setViewportSize({ width: 360, height: 800 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await isOneLine(value)).toBe(true);
  expect(await isOneLine(meta)).toBe(true);
});

test('offline tile without a last-seen timestamp avoids a dash', async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = 'offline';
    light.last_seen = '';
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  const meta = tile.locator('.nh-tile-meta');
  await expect(tile).toHaveClass(/is-offline/);
  await expect(tile).toHaveAttribute('data-tone', 'danger');
  await expect(meta).toContainText('last seen unknown');
  await expect(meta).not.toContainText('—');
  expect(await isOneLine(meta)).toBe(true);
  await expect(tile.locator('.nh-tile-body')).toHaveAccessibleName(/^Brightness Offline last seen unknown$/);
});

test('tile status stays readable in dark mode', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('nodeherder_theme', JSON.stringify({
      v: 1,
      mode: 'dark',
      theme: 'fleece',
      accent: 'theme',
      density: 'comfortable',
      radius: 14,
      fontScale: 100,
      effects: true,
    }));
  });
  let mode: 'not-reporting' | 'starting' | 'unknown' | 'offline' = 'not-reporting';
  const lastSeen = (): string => {
    if (mode === 'starting') return new Date().toISOString();
    if (mode === 'unknown') return '';
    return new Date(Date.now() - (mode === 'offline' ? 13 : 22) * 60 * 1000).toISOString();
  };
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = mode === 'offline' ? 'offline' : 'unknown';
    light.last_seen = lastSeen();
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  await expect(page.locator('html')).toHaveAttribute('data-mode', 'dark');
  const iconTokens = {
    'not-reporting': '--nh-warn-strong',
    starting: '--nh-info-strong',
    unknown: '--nh-text-muted',
    offline: '--nh-danger-strong',
  } as const;
  const metaTokens = {
    'not-reporting': '--nh-warn-strong',
    starting: '--nh-info-strong',
    unknown: '--nh-text-muted',
    offline: '--nh-text-muted',
  } as const;
  for (const next of ['not-reporting', 'starting', 'unknown', 'offline'] as const) {
    mode = next;
    if (next !== 'not-reporting') await page.reload();
    await expect(tile).toHaveAttribute('data-presentation', next);
    const meta = tile.locator('.nh-tile-meta');
    const icon = tile.locator('.nh-tile-ic');
    await expectColorToken(meta, metaTokens[next]);
    await expectColorToken(icon, iconTokens[next]);
    await expectContrast(meta, tile, 4.5);
    await expectContrast(icon, icon, 3, tile);
    await expectDarkSurface(tile);
    if (next === 'offline') {
      await expectColorToken(tile.locator('.nh-tile-value'), '--nh-danger-strong');
      await expectContrast(tile.locator('.nh-tile-value'), tile, 4.5);
    }
  }
});

test('disabled home tile keeps its value and unavailable control', async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const overrides = body.config.hub.devices.overrides ?? (body.config.hub.devices.overrides = {});
    overrides[MOCK.livingRoomLight.id] = { ...(overrides[MOCK.livingRoomLight.id] ?? {}), id: MOCK.livingRoomLight.id, disabled: true };
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  await expect(tile).toHaveClass(/is-disabled/);
  await expect(tile).toHaveAttribute('data-presentation', 'disabled');
  await expect(tile).toHaveAttribute('data-tone', 'muted');
  await expectFlatSurface(tile);
  await expect(tile.locator('.nh-tile-value')).toContainText('Disabled');
  await expect(tile.locator('.nh-tile-meta')).toHaveCount(0);
  await expect(tile.locator('.nh-tile-ic')).toHaveCSS('filter', 'grayscale(1)');
  await expect(tile.locator('button.nh-tile-ic')).toBeDisabled();
  await page.setViewportSize({ width: 360, height: 800 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await isOneLine(tile.locator('.nh-tile-value'))).toBe(true);
});

test('removed home tile says Device removed without a status line', async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    body.devices = body.devices.filter((device: { id: string }) => device.id !== MOCK.livingRoomLight.id);
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  await expect(tile).toHaveClass(/is-missing/);
  await expect(tile).toHaveAttribute('data-presentation', 'missing');
  await expect(tile).toHaveAttribute('data-tone', 'muted');
  await expectFlatSurface(tile);
  await expect(tile.locator('.nh-tile-value')).toContainText('Device removed');
  await expectColorToken(tile.locator('.nh-tile-value'), '--nh-danger-strong');
  await expect(tile.locator('.nh-tile-meta')).toHaveCount(0);
  await expect(tile.locator('button.nh-tile-ic')).toHaveCount(0);
  await page.setViewportSize({ width: 360, height: 800 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await isOneLine(tile.locator('.nh-tile-value'))).toBe(true);
});

test('long home tile labels truncate without hiding the state', { tag: '@responsive' }, async ({ page }) => {
  const longLabel = 'Brightness of the very long living room ceiling light';
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = 'unknown';
    light.last_seen = new Date(Date.now() - 22 * 60 * 1000).toISOString();
    light.exposes.brightness.data = 184;
    light.exposes.brightness.attributes = { ...(light.exposes.brightness.attributes ?? {}), label: longLabel };
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = page.locator('section[data-area="Test Area 1"] .nh-tile[data-expose="brightness"]').first();
  const label = tile.locator('.nh-tile-label');
  const value = tile.locator('.nh-tile-value');
  const meta = tile.locator('.nh-tile-meta');
  await expect(label).toHaveAttribute('title', longLabel);
  await expect(label).toHaveCSS('text-overflow', 'ellipsis');
  await expect(label).toHaveCSS('white-space', 'nowrap');
  await expect(tile.locator('.nh-tile-status-icon')).toBeVisible();
  await expect(meta).toContainText(/min ago/);
  await expect(tile.locator('.nh-tile-body')).toHaveAccessibleName(new RegExp(longLabel));
  expect(await tile.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
  expect(await isOneLine(value)).toBe(true);
  expect(await isOneLine(meta)).toBe(true);
  await expectContrast(meta, tile, 4.5);

  for (const width of [360, 390, 1280]) {
    await page.setViewportSize({ width, height: 800 });
    expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
    await expect(label).toBeVisible();
    await expect(tile.locator('.nh-tile-status-icon')).toBeVisible();
    expect(await isOneLine(value)).toBe(true);
    expect(await isOneLine(meta)).toBe(true);
  }
});
