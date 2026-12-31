import { test, expect, signIn, APP_WS_URL } from './support/fixtures';
import type { Locator } from '@playwright/test';
import { ui } from './support/ui';
import { MOCK } from './support/mock';
import { expectContrast } from './support/contrast';

/** True when an overflow-hidden, nowrap element still fits on one rendered line. */
async function isOneLine(locator: Locator): Promise<boolean> {
  return locator.evaluate((element) => element.scrollHeight <= element.clientHeight + 1);
}

test('Home tile shows a quiet online reading without a timestamp', async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = 'online';
    light.last_seen = new Date().toISOString();
    light.exposes.brightness.data = 184;
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  await expect(tile).toHaveAttribute('data-presentation', 'online');
  await expect(tile).toHaveAttribute('data-tone', 'neutral');
  await expect(tile.locator('.nh-tile-value')).toContainText(/72\s*%/);
  await expect(tile.locator('.q-chip')).toHaveCount(0);
  await expect(tile.locator('.q-cue')).toHaveCount(0);
  await expect(tile.locator('.q-more')).toHaveCount(0);
  await expect(tile.locator('.q-foot')).toHaveCount(0);
  await expect(tile.locator('.q-label svg')).toHaveCount(0);
  await expect(tile.locator('.nh-tile-body')).toHaveAttribute('aria-label', /^Brightness: 72\s*%, open details$/);
  await expect(tile.locator('.nh-tile-meta')).toHaveCount(0);
  await expect(tile.getByText(/Report age|min ago/)).toHaveCount(0);
  await expect(tile).toHaveAttribute('aria-label', /^Brightness: 72\s*%$/);
  await page.setViewportSize({ width: 360, height: 800 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await isOneLine(tile.locator('.nh-tile-value'))).toBe(true);
});

test('clicking anywhere on a Home tile opens the reading detail dialog', async ({ page }) => {
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  await tile.locator('.q-label').click();
  await expect(page.getByRole('dialog', { name: 'Brightness', exact: true })).toBeVisible();
});

test('online device with no last_seen keeps its normal icon and quiet surface', async ({ page }) => {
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
  await expect(tile).toHaveAttribute('data-presentation', 'online');
  await expect(tile).toHaveAttribute('data-tone', 'neutral');
  await expect(tile.locator('.q-chip')).toHaveCount(0);
  await expect(tile.locator('.q-label svg')).toHaveCount(0);
  await expect(tile.locator('.q-cue')).toHaveCount(0);
  await expect(tile.locator('button.nh-tile-ic')).toHaveAttribute('aria-pressed', 'true');
  await expect(tile.locator('.q-icon-btn svg')).toHaveCount(1);
  await expect(tile.locator('.q-more')).toHaveCount(0);
  await page.setViewportSize({ width: 360, height: 800 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await isOneLine(tile.locator('.nh-tile-value'))).toBe(true);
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
  await expect(toggle).toBeDisabled();
  await expect(value).toHaveText(before.text);
  await expect(value).toHaveCSS('color', before.color);
  await expect(tile.getByText(/Sending|Waiting for device confirmation/)).toHaveCount(0);
  await expect(tile.locator('.nh-spin')).toHaveCount(0);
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
  await expect(tile).toHaveAttribute('data-presentation', 'not-reporting');
  await expect(tile).toHaveAttribute('data-tone', 'warn');
  await expect(tile).toHaveClass(/is-stale/);
  const value = tile.locator('.nh-tile-value');
  await expect(value).toContainText(/72\s*%/);
  const surface = await tile.evaluate((element) => {
    const probe = document.createElement('span');
    probe.style.color = 'var(--nh-surface)';
    element.append(probe);
    const colour = getComputedStyle(probe).color;
    probe.remove();
    return colour;
  });
  await expect(tile).toHaveCSS('background-color', surface);
  await expect(tile.locator('.q-chip')).toHaveCount(0);
  await expect(tile.locator('.q-note')).toHaveCount(0);
  await expect(tile.locator('.q-more')).toHaveCount(0);
  const age = tile.locator('.q-foot');
  await expect(age).toBeVisible();
  await expect(age).toContainText(/22 min/);
  await expect(age.locator('svg')).toHaveCount(1);
  await expect(tile.locator('.q-head .q-foot, .q-head .q-age')).toHaveCount(0);
  await expect(tile.locator('.q-cue')).toHaveCount(0);
  await expect(tile.locator('.q-ring')).toHaveCount(0);
  await expect(tile.locator('button.nh-tile-ic')).toHaveCount(0);
  await expect(tile).toHaveAttribute('aria-label', /^Brightness: 72\s*%, Stale$/);
  await expect(tile.locator('.sr-only')).toHaveText('Stale');
  expect(await isOneLine(value)).toBe(true);
  await expect(age).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  const footerBox = await tile.evaluate((element) => {
    const card = element.getBoundingClientRect();
    const foot = element.querySelector('.q-foot')!.getBoundingClientRect();
    const row = element.querySelector('.q-row')!.getBoundingClientRect();
    return {
      left: foot.left - card.left,
      bottom: card.bottom - foot.bottom,
      belowRow: foot.top >= row.bottom - 1,
    };
  });
  expect(footerBox.left).toBeLessThanOrEqual(20);
  expect(footerBox.bottom).toBeLessThanOrEqual(20);
  expect(footerBox.belowRow).toBe(true);
  await expectContrast(age, tile, 4.5);
  await expectContrast(value, tile, 4.5);
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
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

  await expect(tile).toHaveAttribute('data-presentation', 'starting');
  await expect(tile).toHaveAttribute('data-tone', 'warn');
  await expect(value).toContainText(/72\s*%/);
  await expect(tile.locator('.q-chip')).toHaveCount(0);
  await expect(tile.locator('.q-note')).toHaveCount(0);
  await expect(tile.locator('.q-cue')).toBeVisible();
  await expect(tile.locator('.q-cue')).toHaveClass(/is-warn/);
  await expect(tile.locator('button.nh-tile-ic')).toHaveCount(0);
  await expect(tile.locator('.nh-tile-meta')).toHaveCount(0);
  await expect(tile).toHaveAttribute('aria-label', /^Brightness: 72\s*%, Starting$/);
  expect(await isOneLine(value)).toBe(true);
  await expectContrast(tile.locator('.q-cue'), tile, 3);
  await expectContrast(value, tile, 4.5);
  await page.setViewportSize({ width: 360, height: 800 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await isOneLine(value)).toBe(true);

  mode = 'unknown';
  await page.reload();
  await expect(tile).toHaveAttribute('data-presentation', 'unknown');
  await expect(tile).toHaveAttribute('data-tone', 'muted');
  await expect(value).toContainText('—');
  await expect(tile.locator('.q-chip')).toHaveCount(0);
  await expect(tile.locator('.q-note')).toHaveCount(0);
  await expect(tile.locator('.q-cue')).toBeVisible();
  await expect(tile.locator('.q-cue')).toHaveClass(/is-muted/);
  await expect(tile.locator('button.nh-tile-ic')).toHaveCount(0);
  await expect(tile).toHaveAttribute('aria-label', 'Brightness: —, No updates');
  const mutedTint = await tile.evaluate((element) => {
    const probe = document.createElement('span');
    probe.style.color = 'color-mix(in srgb, var(--nh-warn) 4%, var(--nh-surface))';
    element.append(probe);
    const colour = getComputedStyle(probe).color;
    probe.remove();
    return colour;
  });
  await expect(tile).toHaveCSS('background-color', mutedTint);
  expect(await isOneLine(value)).toBe(true);
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  await expectContrast(tile.locator('.q-cue'), tile, 3);
  await expectContrast(value, tile, 4.5);

  mode = 'offline';
  await page.reload();
  await expect(tile).toHaveAttribute('data-presentation', 'offline');
  await expect(tile).toHaveAttribute('data-tone', 'muted');
  await expect(value).toContainText('Offline');
  await expect(tile.locator('.q-chip')).toHaveCount(0);
  await expect(tile.locator('.q-note')).toHaveCount(0);
  await expect(tile.locator('.q-cue')).toBeVisible();
  await expect(tile.locator('.q-cue')).toHaveClass(/is-muted/);
  await expect(tile.locator('button.nh-tile-ic')).toHaveCount(0);
  await expect(tile).toHaveAttribute('aria-label', 'Brightness: Offline');
  expect(await isOneLine(value)).toBe(true);
  await expectContrast(value, tile, 4.5);

  await page.setViewportSize({ width: 360, height: 800 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await isOneLine(value)).toBe(true);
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
  const value = tile.locator('.nh-tile-value');
  await expect(tile).toHaveAttribute('data-presentation', 'offline');
  await expect(tile).toHaveAttribute('data-tone', 'muted');
  await expect(value).toContainText('Offline');
  await expect(value).not.toContainText('—');
  await expect(tile.locator('.q-chip')).toHaveCount(0);
  await expect(tile.locator('.q-cue')).toBeVisible();
  await expect(tile).toHaveAttribute('aria-label', 'Brightness: Offline');
  expect(await isOneLine(value)).toBe(true);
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
    light.exposes.brightness.data = 184;
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  await expect(page.locator('html')).toHaveAttribute('data-mode', 'dark');
  const expected = {
    'not-reporting': { stale: true, value: /72\s*%/ },
    starting: { cue: 'is-warn', value: /72\s*%/ },
    unknown: { cue: 'is-muted', value: /—/ },
    offline: { cue: 'is-muted', value: /Offline/ },
  } as const;
  for (const next of ['not-reporting', 'starting', 'unknown', 'offline'] as const) {
    mode = next;
    if (next !== 'not-reporting') await page.reload();
    await expect(tile).toHaveAttribute('data-presentation', next);
    const value = tile.locator('.nh-tile-value');
    await expect(tile.locator('.q-chip')).toHaveCount(0);
    await expect(tile.locator('.q-note')).toHaveCount(0);
    if ('stale' in expected[next]) {
      await expect(tile).toHaveClass(/is-stale/);
      await expect(tile.locator('.q-cue')).toHaveCount(0);
      const age = tile.locator('.q-foot');
      await expect(age).toBeVisible();
      await expect(age).toContainText(/22 min/);
      await expectContrast(age, tile, 4.5);
    } else {
      const cue = tile.locator('.q-cue');
      await expect(cue).toBeVisible();
      await expect(cue).toHaveClass(new RegExp(expected[next].cue));
      await expectContrast(cue, tile, 3);
    }
    await expect(value).toContainText(expected[next].value);
    await expectContrast(value, tile, 4.5);
  }
});

test('disabled home tile keeps its value and hides the control', async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const overrides = body.config.hub.devices.overrides ?? (body.config.hub.devices.overrides = {});
    overrides[MOCK.livingRoomLight.id] = { ...(overrides[MOCK.livingRoomLight.id] ?? {}), id: MOCK.livingRoomLight.id, disabled: true };
    await route.fulfill({ response, json: body });
  });
  await signIn(page, ui.home.path);
  const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
  await expect(tile).toHaveAttribute('data-presentation', 'disabled');
  await expect(tile).toHaveAttribute('data-tone', 'muted');
  await expect(tile.locator('.nh-tile-value')).toContainText('Disabled');
  await expect(tile.locator('.q-chip')).toHaveCount(0);
  await expect(tile.locator('.q-note')).toHaveCount(0);
  await expect(tile.locator('.q-cue')).toBeVisible();
  await expect(tile.locator('.q-cue')).toHaveClass(/is-muted/);
  await expect(tile.locator('.nh-tile-meta')).toHaveCount(0);
  await expect(tile.locator('button.nh-tile-ic')).toHaveCount(0);
  await expect(tile.locator('.q-icon-plain')).toBeVisible();
  await expect(tile).toHaveAttribute('aria-label', 'Brightness: Disabled');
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
  await expect(tile).toHaveAttribute('data-presentation', 'missing');
  await expect(tile).toHaveAttribute('data-tone', 'muted');
  await expect(tile.locator('.nh-tile-value')).toContainText('Device removed');
  await expect(tile.locator('.q-chip')).toHaveCount(0);
  await expect(tile.locator('.q-note')).toHaveCount(0);
  await expect(tile.locator('.q-cue')).toBeVisible();
  await expect(tile.locator('.q-cue')).toHaveClass(/is-muted/);
  await expect(tile.locator('.nh-tile-meta')).toHaveCount(0);
  await expect(tile.locator('button.nh-tile-ic')).toHaveCount(0);
  await expect(tile).toHaveAttribute('aria-label', 'Brightness: Device removed');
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
  const age = tile.locator('.q-foot');
  await expect(label).toHaveAttribute('title', longLabel);
  await expect(label).toHaveCSS('text-overflow', 'ellipsis');
  await expect(label).toHaveCSS('white-space', 'nowrap');
  await expect(tile.locator('.q-chip')).toHaveCount(0);
  await expect(tile.locator('.q-note')).toHaveCount(0);
  await expect(tile.locator('.q-more')).toHaveCount(0);
  await expect(tile.locator('.q-cue')).toHaveCount(0);
  await expect(age).toBeVisible();
  await expect(age).toContainText(/22 min/);
  await expect(tile).toHaveAttribute('aria-label', new RegExp(longLabel));
  expect(await tile.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
  expect(await isOneLine(value)).toBe(true);
  await expectContrast(age, tile, 4.5);

  for (const width of [360, 390, 1280]) {
    await page.setViewportSize({ width, height: 800 });
    expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
    await expect(label).toBeVisible();
    await expect(age).toBeVisible();
    expect(await isOneLine(value)).toBe(true);
  }
});
