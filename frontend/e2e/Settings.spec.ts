import { test, expect, signIn, waitForContentReady, resetMockState, APP_WS_URL } from './support/fixtures';

// Spec 145: categories drive the primary nav; the active category exposes section tabs.
test.beforeEach(async ({ page }) => {
  await resetMockState(page);
});
test('settings categories and section tabs keep the open section in the URL', async ({ page }) => {
  await signIn(page, '/settings');
  const categories = page.getByRole('navigation', { name: 'Settings categories' });
  const catLinks = categories.getByRole('link');

  await expect(catLinks).toHaveText(['This browser', 'Devices', 'Hub', 'Services']);
  await expect(categories.getByRole('link', { name: 'This browser', exact: true })).toHaveAttribute('aria-current', 'true');
  await expect(page.getByRole('navigation', { name: 'This browser settings' }).getByRole('link')).toHaveText([
    'Appearance',
    'Data & cleanup',
  ]);
  await expect(page.getByRole('link', { name: 'Appearance', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(page).toHaveURL(/\/settings$/);
  await expect(page.getByRole('heading', { level: 2, name: 'Appearance', exact: true })).toHaveCount(1);

  await categories.getByRole('link', { name: 'Devices', exact: true }).click();
  const devicesTabs = page.getByRole('navigation', { name: 'Devices settings' });
  await expect(devicesTabs.getByRole('link')).toHaveText([
    'Device defaults',
    'Device groups',
    'ESPHome devices',
    'Zigbee network',
    'Firmware',
  ]);
  await expect(page).toHaveURL(/section=device-defaults$/);
  await expect(categories.getByRole('link', { name: 'Devices', exact: true })).toHaveAttribute('aria-current', 'true');
  await expect(page.getByRole('heading', { level: 2, name: 'Device defaults', exact: true })).toHaveCount(1);

  await devicesTabs.getByRole('link', { name: 'Device groups', exact: true }).click();
  await expect(page).toHaveURL(/section=groups$/);
  await expect(devicesTabs.getByRole('link', { name: 'Device groups', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('heading', { level: 2, name: 'Device groups', exact: true })).toHaveCount(1);

  await categories.getByRole('link', { name: 'Hub', exact: true }).click();
  const hubTabs = page.getByRole('navigation', { name: 'Hub settings' });
  await expect(hubTabs.getByRole('link')).toHaveText([
    'Hub & MQTT',
    'System health',
    'Storage & retention',
    'Logs & diagnostics',
    'Energy tariff',
  ]);
  await hubTabs.getByRole('link', { name: /Logs & diagnostics/ }).click();
  await expect(page).toHaveURL(/section=logger$/);
  await expect(categories.getByRole('link', { name: 'Hub', exact: true })).toHaveAttribute('aria-current', 'true');
  await expect(hubTabs.getByRole('link', { name: /Logs & diagnostics/ })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();

  await categories.getByRole('link', { name: 'Services', exact: true }).click();
  await expect(page.getByRole('navigation', { name: 'Services settings' }).getByRole('link')).toHaveText([
    'Notifications',
    'MCP server',
    'Assistant',
  ]);
  await expect(categories.getByRole('link', { name: 'Services', exact: true })).toHaveAttribute('aria-current', 'true');

  await categories.getByRole('link', { name: 'This browser', exact: true }).click();
  await expect(page).toHaveURL(/\/settings$/);
  await expect(categories.getByRole('link', { name: 'This browser', exact: true })).toHaveAttribute('aria-current', 'true');
  await expect(
    page.getByRole('navigation', { name: 'This browser settings' }).getByRole('link', { name: 'Appearance', exact: true })
  ).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('heading', { level: 2, name: 'Appearance', exact: true })).toHaveCount(1);
});

test('each section is reachable by URL and exposes exactly one section heading', { tag: '@smoke' }, async ({ page }) => {
  const sections: [string, string, string][] = [
    ['appearance', 'Appearance', 'This browser'],
    ['general', 'Hub & MQTT', 'Hub'],
    ['device-defaults', 'Device defaults', 'Devices'],
    ['groups', 'Device groups', 'Devices'],
    ['esphome', 'ESPHome devices', 'Devices'],
    ['zigbee-network', 'Zigbee network', 'Devices'],
    ['firmware', 'Firmware', 'Devices'],
    ['system', 'System health', 'Hub'],
    ['storage', 'Storage & retention', 'Hub'],
    ['logger', 'Logs & diagnostics', 'Hub'],
    ['energy', 'Energy tariff', 'Hub'],
    ['cleanup', 'Data & cleanup', 'This browser'],
    ['mcp', 'MCP server', 'Services'],
    ['assistant', 'Assistant', 'Services'],
    ['notifications', 'Notifications', 'Services'],
  ];
  for (const [id, heading, group] of sections) {
    await signIn(page, `/settings?section=${id}`);
    await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
    await expect(page.getByRole('heading', { level: 2, name: heading, exact: true })).toHaveCount(1);
    await expect(
      page.getByRole('navigation', { name: 'Settings categories' }).getByRole('link', { name: group, exact: true })
    ).toHaveAttribute('aria-current', 'true');
    await expect(
      page.getByRole('navigation', { name: `${group} settings` }).getByRole('link', { name: heading, exact: true })
    ).toHaveAttribute('aria-current', 'page');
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
  await expect(
    page.getByRole('navigation', { name: 'Settings categories' }).getByRole('link', { name: 'Hub', exact: true })
  ).toHaveAttribute('aria-current', 'true');
  await expect(
    page.getByRole('navigation', { name: 'Hub settings' }).getByRole('link', { name: 'Storage & retention', exact: true })
  ).toHaveAttribute('aria-current', 'page');
  await page.goto('/settings?section=system');
  await expect(page.getByRole('heading', { level: 2, name: 'System health' })).toBeVisible();
  await page.goto('/settings?section=does-not-exist');
  await expect(page.getByRole('heading', { level: 2, name: 'Appearance' })).toBeVisible();
  await expect(
    page.getByRole('navigation', { name: 'Settings categories' }).getByRole('link', { name: 'This browser', exact: true })
  ).toHaveAttribute('aria-current', 'true');
});

test('categories and section tabs are keyboard operable and scroll horizontally on a phone', { tag: '@responsive' }, async ({ page }) => {
  await signIn(page, '/settings');
  const categories = page.getByRole('navigation', { name: 'Settings categories' });
  const first = categories.getByRole('link', { name: 'This browser', exact: true });
  await first.focus();
  await expect(first).toBeFocused();
  await page.keyboard.press('Tab');
  const devices = categories.getByRole('link', { name: 'Devices', exact: true });
  await expect(devices).toBeFocused();
  await expect(devices).toHaveCSS('outline-style', 'solid');
  await expect(devices).toHaveCSS('outline-offset', '-2px');
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/section=device-defaults$/);
  await expect(devices).toHaveAttribute('aria-current', 'true');

  await page.keyboard.press('Tab');
  const hub = categories.getByRole('link', { name: 'Hub', exact: true });
  await expect(hub).toBeFocused();
  const services = categories.getByRole('link', { name: 'Services', exact: true });
  await page.keyboard.press('Tab');
  await expect(services).toBeFocused();
  await page.keyboard.press('Tab');
  const deviceDefaultsTab = page
    .getByRole('navigation', { name: 'Devices settings' })
    .getByRole('link', { name: 'Device defaults', exact: true });
  await expect(deviceDefaultsTab).toBeFocused();
  await expect(deviceDefaultsTab).toHaveCSS('outline-style', 'solid');
  await expect(deviceDefaultsTab).toHaveCSS('outline-offset', '-2px');

  await services.focus();
  await services.press('Enter');
  await expect(page).toHaveURL(/section=notifications$/);
  await expect(services).toHaveAttribute('aria-current', 'true');
  const activeCategoryStyle = await services.evaluate((el) => {
    const style = getComputedStyle(el);
    return { weight: Number(style.fontWeight), background: style.backgroundColor };
  });
  expect(activeCategoryStyle.weight).toBeGreaterThan(500);
  expect(activeCategoryStyle.background).not.toBe('rgba(0, 0, 0, 0)');

  const tabs = page.getByRole('navigation', { name: 'Services settings' });
  const assistant = tabs.getByRole('link', { name: 'Assistant', exact: true });
  await assistant.focus();
  await expect(assistant).toBeFocused();
  await assistant.press('Enter');
  await expect(page).toHaveURL(/section=assistant$/);
  await expect(assistant).toHaveAttribute('aria-current', 'page');
  const activeTabStyle = await assistant.evaluate((el) => {
    const style = getComputedStyle(el);
    return { weight: Number(style.fontWeight), border: style.borderBottomColor };
  });
  const inactiveTabStyle = await tabs
    .getByRole('link', { name: 'Notifications', exact: true })
    .evaluate((el) => {
      const style = getComputedStyle(el);
      return { weight: Number(style.fontWeight), border: style.borderBottomColor };
    });
  expect(activeTabStyle.weight).toBeGreaterThan(inactiveTabStyle.weight);
  expect(activeTabStyle.border).not.toBe(inactiveTabStyle.border);

  for (const width of [360, 390]) {
    await page.setViewportSize({ width, height: 844 });
    const categoriesBox = await categories.boundingBox();
    expect(categoriesBox!.height).toBeLessThan(80);
    const servicesBox = await services.boundingBox();
    expect(servicesBox!.x).toBeGreaterThanOrEqual(0);
    expect(servicesBox!.x + servicesBox!.width).toBeLessThanOrEqual(width + 1);
    const tabsBox = await tabs.boundingBox();
    expect(tabsBox!.height).toBeLessThan(80);
    const assistantBox = await assistant.boundingBox();
    expect(assistantBox!.x).toBeGreaterThanOrEqual(0);
    expect(assistantBox!.x + assistantBox!.width).toBeLessThanOrEqual(width + 1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false);
  }
});

test('no settings section nests a card inside another card', async ({ page }) => {
  for (const id of ['appearance', 'cleanup', 'device-defaults', 'groups', 'esphome', 'zigbee-network', 'firmware', 'storage', 'logger', 'energy', 'mcp', 'assistant', 'notifications']) {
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


test('energy tariff UK preset saves, reloads and clears with confirmation', { tag: '@responsive' }, async ({ page }) => {
  await signIn(page, '/settings?section=energy');
  await expect(page.getByRole('heading', { level: 2, name: 'Energy tariff' })).toBeVisible();
  await expect(page.getByRole('heading', { level: 3, name: 'Electricity prices' })).toBeVisible();
  expect(await page.locator('.nh-card .nh-card').count()).toBe(0);

  await page.getByLabel('Price source').selectOption({ label: 'UK price cap estimate' });
  await page.getByLabel('Cap period').selectOption({ label: '1 Jan – 31 Mar 2027' });
  await page.getByLabel('Region').selectOption({ label: 'Yorkshire' });
  await page.getByLabel('Payment method').selectOption({ label: 'Direct Debit' });
  await expect(page.getByLabel('Standard unit rate')).toHaveValue('32.11');
  await expect(page.getByLabel('Standing charge')).toHaveValue('61.59');
  await page.getByRole('button', { name: 'Save tariff' }).click();
  await expect(page.getByText(/Tariff saved/)).toBeVisible();
  await expect(page.getByText(/Saved:.*UK price cap estimate · Yorkshire, Direct Debit · 1 Jan – 31 Mar 2027/)).toBeVisible();

  await page.reload();
  await waitForContentReady(page);
  await expect(page.getByLabel('Price source').locator('option:checked')).toHaveText('UK price cap estimate');
  await expect(page.getByLabel('Cap period').locator('option:checked')).toHaveText('1 Jan – 31 Mar 2027');
  await expect(page.getByLabel('Region').locator('option:checked')).toHaveText('Yorkshire');
  await expect(page.getByLabel('Payment method').locator('option:checked')).toHaveText('Direct Debit');
  await expect(page.getByLabel('Standard unit rate')).toHaveValue('32.11');
  await expect(page.getByLabel('Standing charge')).toHaveValue('61.59');

  await page.getByRole('button', { name: 'Remove tariff' }).click();
  const dialog = page.getByRole('dialog', { name: 'Remove energy tariff?' });
  await expect(dialog).toBeVisible();
  await dialog.getByRole('button', { name: 'Remove tariff', exact: true }).click();
  await expect(page.getByText(/Tariff removed/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Remove tariff' })).toHaveCount(0);
  await expect(page.getByLabel('Standard unit rate')).toHaveValue('');
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
});

test('energy tariff manual time-of-use bands validate and save', { tag: '@responsive' }, async ({ page }) => {
  await signIn(page, '/settings?section=energy');
  await page.getByLabel('Standard unit rate').fill('30');
  await page.getByLabel('Standing charge').fill('50');
  await page.getByRole('button', { name: 'Add off-peak band' }).click();
  await expect(page.getByLabel('Band 1 rate')).toBeVisible();
  await page.getByLabel('Band 1 rate').fill('10');
  // Overlapping second band blocks save with a clear validation message.
  await page.getByRole('button', { name: 'Add off-peak band' }).click();
  await page.getByLabel('Band 2 start').fill('04:00');
  await page.getByLabel('Band 2 end').fill('05:00');
  await page.getByLabel('Band 2 rate').fill('12');
  await expect(page.getByText('Off-peak bands must not overlap.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Save tariff' })).toBeDisabled();
  await page.getByRole('button', { name: 'Remove off-peak band 2' }).click();
  await page.getByLabel('Band 1 start').fill('00:30');
  await page.getByLabel('Band 1 end').fill('04:30');
  await page.getByRole('button', { name: 'Save tariff' }).click();
  await expect(page.getByText(/Tariff saved/)).toBeVisible();

  await page.reload();
  await waitForContentReady(page);
  await expect(page.getByLabel('Standard unit rate')).toHaveValue('30');
  await expect(page.getByLabel('Standing charge')).toHaveValue('50');
  await expect(page.getByLabel('Band 1 start')).toHaveValue('00:30');
  await expect(page.getByLabel('Band 1 end')).toHaveValue('04:30');
  await expect(page.getByLabel('Band 1 rate')).toHaveValue('10');
  await expect(page.getByText(/Saved:.*Manual/)).toBeVisible();
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
});

test('saved energy tariff converges in another tab without overwriting an active edit', { tag: '@responsive' }, async ({ page, context }) => {
  await signIn(page, '/settings?section=energy');
  await expect(page.getByLabel('Standard unit rate')).toBeVisible();
  await page.getByLabel('Standard unit rate').fill('30');
  await page.getByLabel('Standing charge').fill('50');

  const other = await context.newPage();
  await other.goto('/settings?section=energy');
  await other.getByLabel('Standard unit rate').fill('42');
  await other.getByLabel('Standing charge').fill('55');
  await other.getByRole('button', { name: 'Save tariff' }).click();
  await expect(other.getByText(/Tariff saved/)).toBeVisible();

  // This tab has an active edit, so the broadcast must not replace its draft.
  await expect(page.getByLabel('Standard unit rate')).toHaveValue('30');
  await expect(page.getByLabel('Standing charge')).toHaveValue('50');
  await expect(page.getByRole('button', { name: 'Save tariff' })).toBeEnabled();
  await other.close();
});

test('energy tariff controls are disabled while the hub socket is unavailable', { tag: '@responsive' }, async ({ page }) => {
  await page.routeWebSocket(APP_WS_URL, (socket) => socket.close({ code: 1012 }));
  await signIn(page, '/settings?section=energy');
  await expect(page.getByText('Connect to the hub to change the energy tariff.')).toBeVisible();
  await expect(page.getByLabel('Standard unit rate')).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Save tariff' })).toBeDisabled();
});
