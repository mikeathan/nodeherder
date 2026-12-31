import AxeBuilder from '@axe-core/playwright';
import type { Page, TestInfo } from '@playwright/test';
import { test, expect, signIn, waitForContentReady, APP_WS_URL, HUB_API } from './support/fixtures';
import { MOCK } from './support/mock';

const INPUT_NAME = 'Search devices, automations, integrations, pages and settings';

async function openSearch(page: Page, testInfo?: TestInfo): Promise<void> {
  if (testInfo?.project.name === 'mobile') {
    await page.getByRole('button', { name: 'Open navigation', exact: true }).click();
    await page
      .getByRole('navigation', { name: 'Main' })
      .getByRole('button', { name: 'Search', exact: true })
      .click();
  } else {
    await page.getByRole('button', { name: 'Command palette', exact: true }).click();
  }
  await expect(page.getByRole('dialog', { name: 'Search' })).toBeVisible();
}

test('global search finds a device and a settings section from header or drawer', { tag: ['@smoke', '@responsive'] }, async ({
  page,
}, testInfo) => {
  await signIn(page, '/groupdashboard');
  await waitForContentReady(page);
  await openSearch(page, testInfo);
  const dialog = page.getByRole('dialog', { name: 'Search' });
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await expect(input).toBeFocused();

  await input.fill('test socket');
  const deviceOption = dialog.getByRole('option', { name: /Test Socket 1/ });
  await expect(deviceOption).toBeVisible();
  if (testInfo.project.name === 'mobile') {
    const optionBox = await deviceOption.boundingBox();
    expect(optionBox!.height).toBeGreaterThanOrEqual(44);
    const dialogBox = await dialog.boundingBox();
    expect(dialogBox).toEqual({ x: 0, y: 0, width: 390, height: 844 });
  }
  await deviceOption.click();
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(new RegExp(`/devicepage/${MOCK.atticSocket.id}$`));
  await expect(page.getByRole('heading', { name: MOCK.atticSocket.name, level: 1 })).toBeVisible();

  await openSearch(page, testInfo);
  const reopened = page.getByRole('dialog', { name: 'Search' });
  const reopenedInput = reopened.getByRole('combobox', { name: INPUT_NAME });
  await reopenedInput.fill('storage');
  const settingOption = reopened.getByRole('option', { name: /Storage & retention/ });
  await expect(settingOption).toBeVisible();
  await settingOption.click();
  await expect(reopened).toHaveCount(0);
  await expect(page).toHaveURL(/\/settings\?section=storage$/);
  await expect(page.getByRole('heading', { name: 'Storage & retention', level: 2 })).toBeVisible();
});

test('search by a settings category label opens its category and section tab', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  await openSearch(page);
  const dialog = page.getByRole('dialog', { name: 'Search' });
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await input.fill('Devices');
  const settingOption = dialog.getByRole('option', { name: /Device groups/ });
  await expect(settingOption).toBeVisible();
  await expect(settingOption).toContainText('Devices settings');
  await settingOption.click();
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(/\/settings\?section=groups$/);
  await expect(page.getByRole('heading', { level: 2, name: 'Device groups', exact: true })).toBeVisible();
  await expect(
    page.getByRole('navigation', { name: 'Settings categories' }).getByRole('link', { name: 'Devices', exact: true })
  ).toHaveAttribute('aria-current', 'true');
  await expect(
    page.getByRole('navigation', { name: 'Devices settings' }).getByRole('link', { name: 'Device groups', exact: true })
  ).toHaveAttribute('aria-current', 'page');
});

test('keyboard shortcut opens the palette, arrows move the active option, Escape restores focus', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  const trigger = page.getByRole('button', { name: 'Command palette', exact: true });
  await trigger.focus();
  await page.keyboard.press('Control+k');

  const dialog = page.getByRole('dialog', { name: 'Search' });
  await expect(dialog).toBeVisible();
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await expect(input).toBeFocused();
  await input.fill('test light');

  const options = dialog.getByRole('listbox', { name: 'Search results' }).getByRole('option');
  await expect(options.nth(1)).toBeVisible();
  await expect(options.first()).toHaveAttribute('aria-selected', 'true');
  const firstId = await options.first().getAttribute('id');
  const secondId = await options.nth(1).getAttribute('id');
  await expect(input).toHaveAttribute('aria-activedescendant', firstId!);

  await page.keyboard.press('ArrowDown');
  await expect(options.nth(1)).toHaveAttribute('aria-selected', 'true');
  await expect(options.first()).toHaveAttribute('aria-selected', 'false');
  await expect(input).toHaveAttribute('aria-activedescendant', secondId!);
  await page.keyboard.press('ArrowUp');
  await expect(options.first()).toHaveAttribute('aria-selected', 'true');

  // Wrapping moves from first to last and back to first.
  await page.keyboard.press('ArrowUp');
  await expect(options.last()).toHaveAttribute('aria-selected', 'true');
  await page.keyboard.press('ArrowDown');
  await expect(options.first()).toHaveAttribute('aria-selected', 'true');

  // A new query resets the active option to the first result.
  await input.fill('test socket');
  const socketOptions = dialog.getByRole('listbox', { name: 'Search results' }).getByRole('option');
  await expect(socketOptions.nth(1)).toBeVisible();
  await expect(socketOptions.first()).toHaveAttribute('aria-selected', 'true');
  const socketFirstId = await socketOptions.first().getAttribute('id');
  await expect(input).toHaveAttribute('aria-activedescendant', socketFirstId!);
  await socketOptions.nth(1).hover();
  await expect(socketOptions.nth(1)).toHaveAttribute('aria-selected', 'true');

  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(trigger).toBeFocused();
});

test('Enter opens the hover-selected option among multiple results', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  await expect(page.getByRole('button', { name: 'Command palette', exact: true })).toBeVisible();
  await page.keyboard.press('Control+k');
  const dialog = page.getByRole('dialog', { name: 'Search' });
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await input.fill('test light');
  const options = dialog.getByRole('listbox', { name: 'Search results' }).getByRole('option');
  await expect(options.nth(1)).toBeVisible();
  await options.nth(1).hover();
  await expect(options.nth(1)).toHaveAttribute('aria-selected', 'true');
  await expect(options.first()).toHaveAttribute('aria-selected', 'false');
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(new RegExp(`/devicepage/${MOCK.livingRoomLight.id}$`));
});

test('keyboard shortcut Enter opens a matching settings section with the canonical query', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  const trigger = page.getByRole('button', { name: 'Command palette', exact: true });
  await expect(trigger).toBeVisible();
  await page.keyboard.press('Control+k');
  const dialog = page.getByRole('dialog', { name: 'Search' });
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await input.fill('storage');
  await expect(dialog.getByRole('option', { name: /Storage & retention/ })).toBeVisible();
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(/\/settings\?section=storage$/);
  await expect(page.getByRole('heading', { name: 'Storage & retention', level: 2 })).toBeVisible();
});

test('search finds the Power page and opens its Home lens', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  await openSearch(page);
  const dialog = page.getByRole('dialog', { name: 'Search' });
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await input.fill('power');
  const option = dialog.getByRole('option', { name: /Power.*Pages/ });
  await expect(option).toBeVisible();
  await option.click();
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(/\/groupdashboard\?lens=power$/);
  await expect(page.getByRole('tab', { name: 'Power', exact: true })).toHaveAttribute('aria-selected', 'true');
});

test('search opens an automation editor from the loaded WebSocket inventory', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  await openSearch(page);
  const dialog = page.getByRole('dialog', { name: 'Search' });
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await input.fill('Test Presence Automation');
  const option = dialog.getByRole('option', { name: /Test Presence Automation/ });
  await expect(option).toBeVisible();
  await option.click();
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(new RegExp(`/editor/${MOCK.presenceAutomation.id}$`));
});

test('search loads configured integrations through the existing read and opens their detail route', async ({ page }) => {
  const instance = {
    id: 'int-weather',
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
  const catalog = {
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
  let release!: () => void;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/integrations/catalog', async (route) => {
    await gate;
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: catalog, error: null }) });
  });
  await page.route('**/api/integrations/instances', async (route) => {
    await gate;
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: [instance], error: null }) });
  });
  await page.route('**/api/integrations/instances/int-weather', async (route) => {
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: instance, error: null }) });
  });

  await signIn(page, '/groupdashboard');
  await openSearch(page);
  const dialog = page.getByRole('dialog', { name: 'Search' });
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await input.fill('Home weather');
  await expect(dialog.getByRole('status').filter({ hasText: 'Loading integrations…' })).toBeVisible();
  await expect(dialog.getByText('Searching available sources…')).toBeVisible();
  await expect(dialog.getByRole('heading', { name: 'No matches' })).toHaveCount(0);
  release();
  const option = dialog.getByRole('option', { name: /Home weather/ });
  await expect(option).toBeVisible();
  await expect(option).toContainText('Met Office · Weather');
  await input.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(/\/integrations\/int-weather$/);
});

test('integration failure and unmatched queries show bounded states without fake rows', async ({ page }) => {
  await page.route('**/api/integrations/catalog', (route) =>
    route.fulfill({ status: 500, contentType: 'application/json', body: '{}' })
  );
  await signIn(page, '/groupdashboard');
  await openSearch(page);
  const dialog = page.getByRole('dialog', { name: 'Search' });
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await expect(dialog.getByRole('status').filter({ hasText: 'Integrations could not be loaded.' })).toBeVisible();
  await input.fill('no-such-household-item');
  await expect(dialog.getByRole('heading', { name: 'No matches' })).toBeVisible();
  await expect(dialog.getByText(/Nothing matches “no-such-household-item”/)).toBeVisible();
  await expect(dialog.getByRole('option')).toHaveCount(0);
});

test('offline search still finds loaded devices and reports loaded-data scope', async ({ page }) => {
  await page.routeWebSocket(APP_WS_URL, (route) => {
    // Refuse the socket while leaving the HTTP snapshot available.
    route.close({ code: 1012 });
  });
  await signIn(page, '/groupdashboard');
  await waitForContentReady(page);
  await openSearch(page);
  const dialog = page.getByRole('dialog', { name: 'Search' });
  await expect(dialog.getByRole('status').filter({ hasText: 'Live updates paused' })).toBeVisible();
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await input.fill('Test Socket 1');
  const option = dialog.getByRole('option', { name: /Test Socket 1/ });
  await expect(option).toBeVisible();
  await option.click();
  await expect(page).toHaveURL(new RegExp(`/devicepage/${MOCK.atticSocket.id}$`));
});

test('mobile search sheet stays inside the viewport and returns focus to the drawer trigger', { tag: '@responsive' }, async ({
  page,
}, testInfo) => {
  test.skip(testInfo.project.name !== 'mobile', 'Narrow drawer behavior');
  await signIn(page, '/groupdashboard');
  await waitForContentReady(page);
  await page.getByRole('button', { name: 'Open navigation', exact: true }).click();
  const navSearch = page
    .getByRole('navigation', { name: 'Main' })
    .getByRole('button', { name: 'Search', exact: true });
  await navSearch.click();
  const dialog = page.getByRole('dialog', { name: 'Search' });
  await expect(dialog).toBeVisible();
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await input.fill('test light');
  const option = dialog.getByRole('option').first();
  await expect(option).toBeVisible();
  const metrics = await dialog.evaluate((element) => ({
    scrollWidth: element.scrollWidth,
    clientWidth: element.clientWidth,
    inputFontSize: parseFloat(getComputedStyle(element.querySelector('input')!).fontSize),
    optionHeight: element.querySelector('[role="option"]')!.getBoundingClientRect().height,
  }));
  expect(metrics.scrollWidth).toBeLessThanOrEqual(metrics.clientWidth);
  expect(metrics.inputFontSize).toBeGreaterThanOrEqual(16);
  expect(metrics.optionHeight).toBeGreaterThanOrEqual(44);
  const closeBox = await dialog.getByRole('button', { name: 'Close' }).boundingBox();
  expect(closeBox!.height).toBeGreaterThanOrEqual(44);
  expect(closeBox!.width).toBeGreaterThanOrEqual(44);
  await expect(dialog.getByText('Tap a result to open')).toBeVisible();

  await page.setViewportSize({ width: 320, height: 568 });
  const compact = await dialog.evaluate((element) => ({
    scrollWidth: element.scrollWidth,
    clientWidth: element.clientWidth,
    inputFontSize: parseFloat(getComputedStyle(element.querySelector('input')!).fontSize),
    optionHeight: element.querySelector('[role="option"]')!.getBoundingClientRect().height,
  }));
  expect(compact.scrollWidth).toBeLessThanOrEqual(compact.clientWidth);
  expect(compact.inputFontSize).toBeGreaterThanOrEqual(16);
  expect(compact.optionHeight).toBeGreaterThanOrEqual(44);
  const compactBox = await dialog.boundingBox();
  expect(compactBox).toEqual({ x: 0, y: 0, width: 320, height: 568 });

  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(navSearch).toBeFocused();
});

test('coarse-pointer tablet keeps the header trigger and dialog close at touch size', { tag: '@responsive' }, async ({
  page,
  browser,
}, testInfo) => {
  test.skip(testInfo.project.name !== 'desktop', 'Coarse-pointer emulation only');
  const cookies = await page.context().cookies();
  const baseURL = testInfo.project.use.baseURL;
  const context = await browser.newContext({ baseURL, viewport: { width: 1024, height: 768 }, hasTouch: true });
  try {
    await context.addCookies(cookies);
    const tablet = await context.newPage();
    const login = await context.request.post(`${HUB_API}/auth/login`);
    expect(login.ok()).toBeTruthy();
    const { url } = await login.json();
    expect((await context.request.get(url)).ok()).toBeTruthy();
    await tablet.goto('/groupdashboard');
    await waitForContentReady(tablet);
    expect(await tablet.evaluate(() => matchMedia('(pointer: coarse)').matches)).toBe(true);
    const trigger = tablet.getByRole('button', { name: 'Command palette', exact: true });
    const triggerBox = await trigger.boundingBox();
    expect(triggerBox!.width).toBeGreaterThanOrEqual(44);
    expect(triggerBox!.height).toBeGreaterThanOrEqual(44);
    await trigger.click();
    const dialog = tablet.getByRole('dialog', { name: 'Search' });
    await expect(dialog).toBeVisible();
    const closeBox = await dialog.getByRole('button', { name: 'Close' }).boundingBox();
    expect(closeBox!.width).toBeGreaterThanOrEqual(44);
    expect(closeBox!.height).toBeGreaterThanOrEqual(44);
  } finally {
    await context.close();
  }
});

test('panel mode has no search trigger, shortcut or dialog', async ({ page }) => {
  await signIn(page, '/panel');
  await expect(page.getByRole('heading', { name: 'Panel', exact: true }).or(page.getByRole('navigation', { name: 'Panel', exact: true }))).toBeVisible();
  await expect(page.locator('.nh-header-search')).toHaveCount(0);
  await page.keyboard.press('Control+k');
  await expect(page.getByRole('dialog', { name: 'Search' })).toHaveCount(0);
});

test('an open palette state is cleared when the shell unmounts for panel mode', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  await waitForContentReady(page);
  await openSearch(page);
  await expect(page.getByRole('dialog', { name: 'Search' })).toBeVisible();
  await page.evaluate(() => (document.querySelector('a[href^="/panel"]') as HTMLElement | null)?.click());
  await expect(page).toHaveURL(/\/panel/);
  await expect(page.getByRole('dialog', { name: 'Search' })).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL(/\/groupdashboard$/);
  await expect(page.getByRole('heading', { name: 'Home', level: 1 })).toBeVisible();
  await expect(page.getByRole('dialog', { name: 'Search' })).toHaveCount(0);
});

test('search dialog has no serious or critical axe violations', { tag: '@responsive' }, async ({ page }, testInfo) => {
  await signIn(page, '/groupdashboard');
  await openSearch(page, testInfo);
  const dialog = page.getByRole('dialog', { name: 'Search' });
  const input = dialog.getByRole('combobox', { name: INPUT_NAME });
  await input.fill('test');
  await expect(dialog.getByRole('option').first()).toBeVisible();
  const results = await new AxeBuilder({ page }).analyze();
  const serious = results.violations
    .filter((violation) => violation.impact === 'serious' || violation.impact === 'critical')
    .map((violation) => ({
      id: violation.id,
      impact: violation.impact,
      targets: violation.nodes.map((node) => node.target),
      summaries: violation.nodes.map((node) => node.failureSummary),
    }));
  expect(serious).toEqual([]);
});
