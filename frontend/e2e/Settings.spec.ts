import { test, expect, signIn, waitForContentReady, resetMockState, APP_WS_URL } from './support/fixtures';

// Spec 059 US-01: one rail, two scopes, stable ids and browser-back-safe links.
test.beforeEach(async ({ page }) => {
  await resetMockState(page);
});
test('settings rail groups sections and keeps the open one in the URL', async ({ page }) => {
  await signIn(page, '/settings');
  const rail = page.getByRole('navigation', { name: 'Settings sections' });

  await expect(rail.getByRole('heading')).toHaveCount(0);
  await expect(rail.getByText('This browser', { exact: true })).toBeVisible();
  await expect(rail.getByText('Hub', { exact: true })).toBeVisible();
  const hubGroup = rail.getByRole('list', { name: 'Hub' });
  await expect(hubGroup.getByRole('link')).toHaveText([
    /Hub & MQTT/,
    /Device defaults/,
    /Groups/,
    /ESPHome devices/,
    /Zigbee network/,
    /System health/,
    /Storage & retention/,
    /Logs & diagnostics/,
    /MCP server/,
    /Assistant/,
    /Notifications/,
  ]);

  await expect(rail.getByRole('link', { name: 'Appearance' })).toHaveAttribute('aria-current', 'page');
  await expect(page).toHaveURL(/\/settings$/);
  await expect(page.getByRole('heading', { level: 2, name: 'Appearance', exact: true })).toHaveCount(1);

  await rail.getByRole('link', { name: /Logs & diagnostics/ }).click();
  await expect(page).toHaveURL(/section=logger$/);
  await expect(rail.getByRole('link', { name: /Logs & diagnostics/ })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
});

test('each section is reachable by URL and exposes exactly one section heading', { tag: '@smoke' }, async ({ page }) => {
  const sections: [string, string][] = [
    ['appearance', 'Appearance'],
    ['general', 'Hub & MQTT'],
    ['device-defaults', 'Device defaults'],
    ['groups', 'Groups'],
    ['esphome', 'ESPHome devices'],
    ['zigbee-network', 'Zigbee network'],
    ['system', 'System health'],
    ['storage', 'Storage & retention'],
    ['logger', 'Logs & diagnostics'],
    ['cleanup', 'Data & cleanup'],
    ['mcp', 'MCP server'],
    ['assistant', 'Assistant'],
    ['notifications', 'Notifications'],
  ];
  for (const [id, heading] of sections) {
    await signIn(page, `/settings?section=${id}`);
    await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
    await expect(page.getByRole('heading', { level: 2, name: heading, exact: true })).toHaveCount(1);
    await expect(page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: heading })).toHaveAttribute('aria-current', 'page');
  }
});

test('hub timezone and base topic save with inline validation', async ({ page }) => {
  await signIn(page, '/settings?section=general');
  await expect(page.getByRole('heading', { level: 2, name: 'Hub & MQTT' })).toBeVisible();
  await expect(page.getByLabel('Hub timezone')).toHaveAttribute('aria-describedby', 'hub-timezone-help');
  await expect(page.getByLabel('Zigbee2MQTT base topic')).toHaveAttribute('aria-describedby', 'mqtt-base-topic-help');

  const topic = page.getByLabel('Zigbee2MQTT base topic');
  await topic.fill('home/#');
  await expect(page.getByRole('button', { name: 'Save hub settings' })).toBeDisabled();

  await topic.fill('home/zigbee');
  await page.getByLabel('Hub timezone').selectOption('Europe/Berlin');
  await page.getByRole('button', { name: 'Save hub settings' }).click();
  await expect(page.getByText(/Hub settings saved/)).toBeVisible();
});

// Spec 104: pick a place by town/postcode search; coordinates are never typed.
test('hub location picker searches, picks and saves a place', { tag: '@responsive' }, async ({ page }) => {
  await page.route('**/system/hub/location/search', (route) =>
    route.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({ places: [{ label: 'Sheffield, England', latitude: 53.3811, longitude: -1.4701 }] }),
    })
  );
  await signIn(page, '/settings?section=general');
  await expect(page.getByText('No place saved yet')).toBeVisible();

  // Dirty the timezone first: searching must NOT submit the outer settings
  // form as a side effect (nested-form regression, review M4).
  await page.getByLabel('Hub timezone').selectOption('Europe/Berlin');
  await page.getByLabel('Town or postcode').fill('Sheffield');
  await page.getByRole('button', { name: 'Search' }).click();
  await page.getByRole('button', { name: 'Sheffield, England', exact: true }).click();
  await expect(page.getByText('Sheffield, England')).toBeVisible();
  await expect(page.getByText(/Hub settings saved/)).toHaveCount(0);

  await page.getByRole('button', { name: 'Save hub settings' }).click();
  await expect(page.getByText(/Hub settings saved/)).toBeVisible();
  await expect(page.getByText('Sheffield, England')).toBeVisible();

  // Timezone-only save while a place is stored must still confirm (review H5).
  await page.getByLabel('Hub timezone').selectOption('Europe/London');
  await page.getByRole('button', { name: 'Save hub settings' }).click();
  await expect(page.getByText(/Hub settings saved/)).toBeVisible();

  // Clearing drafts the removal; saving persists it.
  await page.getByRole('button', { name: 'Remove place' }).click();
  await expect(page.getByText('No place saved yet')).toBeVisible();
  await page.getByRole('button', { name: 'Save hub settings' }).click();
  await expect(page.getByText(/Hub settings saved/)).toBeVisible();
});

// Spec 105/134: configure the channel and device alerts, save, reload, send a test.
test('notifications section saves channel and alert types and reports test delivery', { tag: '@responsive' }, async ({ page }) => {
  await signIn(page, '/settings?section=notifications');
  await expect(page.getByRole('heading', { level: 2, name: 'Notifications' })).toBeVisible();
  await expect(page.getByRole('heading', { level: 3, name: 'Notification channel' })).toBeVisible();
  await expect(page.getByRole('heading', { level: 3, name: 'Alert types' })).toBeVisible();
  await expect(page.getByText(/already offline when the hub starts/i)).toBeVisible();
  await expect(page.getByText(/drops below 20%/i)).toBeVisible();

  const offlineSwitch = page.getByRole('switch', { name: 'Device goes offline' });
  const batterySwitch = page.getByRole('switch', { name: 'Low battery' });
  await expect(offlineSwitch).not.toBeChecked();
  await expect(batterySwitch).not.toBeChecked();

  // Keyboard operation of a shared switch row.
  await offlineSwitch.focus();
  await expect(offlineSwitch).toBeFocused();
  await offlineSwitch.press('Space');
  await expect(offlineSwitch).toBeChecked();
  await offlineSwitch.press('Space');
  await expect(offlineSwitch).not.toBeChecked();

  await page.getByRole('switch', { name: 'Send notifications' }).check();
  await offlineSwitch.check();
  await batterySwitch.check();
  await page.getByLabel('Topic').fill('home-alerts-test');
  await page.getByRole('button', { name: 'Save notifications' }).click();
  await expect(page.getByText(/Saved\. Send a test/)).toBeVisible();

  await page.reload();
  await waitForContentReady(page);
  await expect(page.getByRole('switch', { name: 'Send notifications' })).toBeChecked();
  await expect(page.getByRole('switch', { name: 'Device goes offline' })).toBeChecked();
  await expect(page.getByRole('switch', { name: 'Low battery' })).toBeChecked();
  await expect(page.getByLabel('Topic')).toHaveValue('home-alerts-test');

  await page.getByRole('button', { name: 'Send test' }).click();
  await expect(page.getByText('Test notification sent by the hub.')).toBeVisible();
  await expect(page.getByText('Configured')).toBeVisible();
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
});

test('retired and unknown section ids resolve instead of failing', async ({ page }) => {
  await signIn(page, '/settings?section=history');
  await expect(page.getByRole('heading', { level: 2, name: 'Storage & retention' })).toBeVisible();
  await page.goto('/settings?section=system');
  await expect(page.getByRole('heading', { level: 2, name: 'System health' })).toBeVisible();
  await page.goto('/settings?section=does-not-exist');
  await expect(page.getByRole('heading', { level: 2, name: 'Appearance' })).toBeVisible();
});

test('rail is keyboard operable and scrolls horizontally on a phone', { tag: '@responsive' }, async ({ page }) => {
  await signIn(page, '/settings');
  const rail = page.getByRole('navigation', { name: 'Settings sections' });
  const assistant = rail.getByRole('link', { name: 'Assistant' });
  await assistant.focus();
  await expect(assistant).toBeFocused();
  await assistant.press('Enter');
  await expect(page).toHaveURL(/section=assistant$/);
  await expect(assistant).toHaveAttribute('aria-current', 'page');

  await page.setViewportSize({ width: 390, height: 844 });
  const box = await rail.boundingBox();
  expect(box!.height).toBeLessThan(140);
  expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false);
});

test('no settings section nests a card inside another card', async ({ page }) => {
  for (const id of ['appearance', 'cleanup', 'device-defaults', 'groups', 'esphome', 'zigbee-network', 'storage', 'logger', 'mcp', 'assistant', 'notifications']) {
    await signIn(page, `/settings?section=${id}`);
    await waitForContentReady(page);
    const nested = await page.evaluate(() => document.querySelectorAll('.nh-card .nh-card').length);
    expect(nested, `nested cards in ${id}`).toBe(0);
  }
});


test('notifications controls are disabled while the hub socket is unavailable', { tag: '@responsive' }, async ({ page }) => {
  await page.routeWebSocket(APP_WS_URL, (socket) => socket.close({ code: 1012 }));
  await signIn(page, '/settings?section=notifications');
  await expect(page.getByRole('heading', { level: 2, name: 'Notifications' })).toBeVisible();
  await expect(page.getByText('Connect to the hub to change notification settings.')).toBeVisible();
  for (const name of ['Send notifications', 'System health problems', 'Device goes offline', 'Low battery']) {
    await expect(page.getByRole('switch', { name })).toBeDisabled();
  }
  await expect(page.getByRole('button', { name: 'Save notifications' })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Send test' })).toBeDisabled();
});

test('saved notification changes converge from another tab without overwriting an active edit', { tag: '@responsive' }, async ({ page, context }) => {
  await signIn(page, '/settings?section=notifications');
  await expect(page.getByRole('switch', { name: 'Device goes offline' })).toBeVisible();
  await page.getByLabel('Topic').fill('draft-not-saved');

  const other = await context.newPage();
  await other.goto('/settings?section=notifications');
  await other.getByRole('switch', { name: 'Device goes offline' }).check();
  await other.getByLabel('Topic').fill('saved-other-tab');
  await other.getByRole('button', { name: 'Save notifications' }).click();
  await expect(other.getByText(/Saved\. Send a test/)).toBeVisible();

  // This tab has an active edit, so the broadcast must not replace its draft.
  await expect(page.getByLabel('Topic')).toHaveValue('draft-not-saved');
  await expect(page.getByRole('switch', { name: 'Device goes offline' })).not.toBeChecked();
  await expect(page.getByRole('button', { name: 'Save notifications' })).toBeEnabled();
  await other.close();
});
