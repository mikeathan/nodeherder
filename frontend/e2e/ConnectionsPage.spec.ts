import { test, expect, HUB_API, AUTOMATION_HUB_API } from './support/fixtures';
import { ui } from './support/ui';
import type { Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import type { ConnectionInstance } from '../src/types/integrations';

async function signInConnections(page: Page) {
  // Keep Node device fixtures unchanged; only Connections uses the real isolated Go API.
  await page.route(`${HUB_API}/integrations/**`, async (route) => {
    const response = await route.fetch({ url: route.request().url().replace(HUB_API, AUTOMATION_HUB_API) });
    await route.fulfill({ response });
  });
  const response = await page.request.post(`${AUTOMATION_HUB_API}/auth/login`);
  expect(response.ok()).toBeTruthy();
  const { url } = await response.json();
  const callback = await page.request.get(url);
  expect(callback.ok()).toBeTruthy();
  expect((await page.request.post(`${AUTOMATION_HUB_API}/__test/connections/reset`)).status()).toBe(204);
  await page.goto('/integrations');
  await expect(page.getByRole('heading', { name: 'Integrations', exact: true })).toBeVisible();
}

test('Integrations naming keeps legacy list, detail and provider bookmarks usable', async ({ page }) => {
  await signInConnections(page);
  await page.goto('/connections');
  await expect(page.getByRole('heading', { name: 'Integrations', exact: true })).toBeVisible();
  await addConnection(page);
  const detail = new URL(page.url()).pathname;
  expect(detail).toMatch(/^\/integrations\//);
  await page.goto(detail.replace('/integrations/', '/connections/'));
  await expect(page.getByRole('heading', { name: 'Blue bin', exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Integrations', exact: true }).last().click();
  await expect(page).toHaveURL(/\/integrations$/);
  await page.goto('/connections/providers/waste_collection/whenisbins');
  await expect(page.getByRole('textbox', { name: 'Provider URL', exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Help', exact: true }).click();
  await expect(page).toHaveURL(/\/integrations\/providers\/waste_collection\/whenisbins\/help$/);
  await expect(page.getByRole('heading', { name: 'Integrations help', exact: true })).toBeVisible();
});
async function addConnection(page: Page, openDetails = true) {
  await ui.integrations.setup(page, 'Bin collections', 'WhenIsBins');
  await page.getByRole('textbox', { name: 'Postcode', exact: true }).fill('XX1 1XX');
  await page.getByRole('button', { name: 'Find address' }).click();
  await page
    .getByRole('combobox', { name: 'Choose your address' })
    .selectOption({ label: '1 Synthetic Street, Test Town' });
  await page.getByRole('button', { name: 'Save integration' }).click();
  await expect(page.getByRole('link', { name: 'Open WhenIsBins integration', exact: true })).toBeVisible();
  if (openDetails) {
    await page.getByRole('link', { name: 'Open WhenIsBins integration', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Blue bin', exact: true })).toBeVisible();
  }
}

test('selected section has clear space above the saved schedule', { tag: '@responsive' }, async ({ page }) => {
  await signInConnections(page);
  await addConnection(page);
  const tabs = page.getByRole('navigation', { name: 'Integration sections' });
  const gap = await tabs.evaluate((element) => {
    const schedule = document.querySelector('.waste-schedule-status')!;
    return schedule.getBoundingClientRect().top - element.getBoundingClientRect().bottom;
  });
  expect(gap).toBeGreaterThanOrEqual(12);
});

test('operations and Help retain header, tabs and cached draft geometry during delayed reads', { tag: '@responsive' }, async ({ page }) => {
  await signInConnections(page);
  await addConnection(page);
  await expect(page.locator('.connection-detail')).toHaveAttribute('aria-busy', 'false');
  const tabs = page.getByRole('navigation', { name: 'Integration sections' });
  const geometry = () =>
    page.locator('.connections .nh-page-head').evaluate((header) => {
      const bounds = header.getBoundingClientRect();
      const navigation = document.querySelector('.connection-tabs')!.getBoundingClientRect();
      return { y: bounds.y, height: bounds.height, tabsY: navigation.y, tabsHeight: navigation.height };
    });
  const detailGeometry = await geometry();
  let release!: () => void;
  let pending = true;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/integrations/definitions/waste_collection/whenisbins', async (route) => {
    if (pending && route.request().method() === 'GET') await gate;
    await route.fallback();
  });
  try {
    await tabs.getByRole('link', { name: 'Configure operations', exact: true }).click();
    await expect(tabs.getByRole('link', { name: 'Configure operations', exact: true })).toHaveAttribute(
      'aria-current',
      'page'
    );
    expect(await geometry()).toEqual(detailGeometry);
    const field = page.getByRole('textbox', { name: 'Display name', exact: true });
    await expect(field).toHaveValue('WhenIsBins');
    const pendingField = await field.boundingBox();
    pending = false;
    release();
    await expect(field).toBeEnabled();
    expect(await geometry()).toEqual(detailGeometry);
    expect(await field.boundingBox()).toEqual(pendingField);
    await field.fill('A draft kept while switching sections');
    await tabs.getByRole('link', { name: 'Help', exact: true }).click();
    await expect(tabs.getByRole('link', { name: 'Help', exact: true })).toHaveAttribute('aria-current', 'page');
    expect(await geometry()).toEqual(detailGeometry);
    await tabs.getByRole('link', { name: 'Configure operations', exact: true }).click();
    await expect(field).toHaveValue('A draft kept while switching sections');
    expect(await geometry()).toEqual(detailGeometry);
  } finally {
    pending = false;
    release();
  }
});

test('integration sections persist through operations, Help, reload and history', { tag: '@responsive' }, async ({ page }, testInfo) => {
  await signInConnections(page);
  await addConnection(page);
  const tabs = page.getByRole('navigation', { name: 'Integration sections' });
  await tabs.getByRole('link', { name: 'Configure operations', exact: true }).click();
  await expect(tabs).toBeVisible();
  await expect(tabs.getByRole('link', { name: 'Configure operations', exact: true })).toHaveAttribute(
    'aria-current',
    'page'
  );
  await expect(tabs.getByRole('link')).toHaveCount(4);
  await page.getByRole('textbox', { name: 'Display name', exact: true }).fill('My provider draft');
  await tabs.getByRole('link', { name: 'Help', exact: true }).click();
  await expect(tabs.getByRole('link', { name: 'Help', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(tabs.getByRole('link')).toHaveCount(4);
  await tabs.getByRole('link', { name: 'Configure operations', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Display name', exact: true })).toHaveValue('My provider draft');
  // A data-section link retains the existing draft leave confirmation, including cancellation.
  await tabs.getByRole('link', { name: 'Setup', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Leave provider editor?' })).toBeVisible();
  await page.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(tabs.getByRole('link', { name: 'Configure operations', exact: true })).toHaveAttribute(
    'aria-current',
    'page'
  );
  await tabs.getByRole('link', { name: 'Help', exact: true }).click();
  await page.screenshot({
    path: testInfo.outputPath('sections-help.png'),
    fullPage: true,
  });
  await page.reload();
  await expect(tabs.getByRole('link')).toHaveCount(4);
  await tabs.getByRole('link', { name: 'Configure operations', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Display name', exact: true })).toHaveValue('WhenIsBins');
  await tabs.getByRole('link', { name: 'Setup', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Integration name', exact: true })).toBeVisible();
  await expect(tabs.getByRole('link', { name: 'Setup', exact: true })).toHaveAttribute('aria-current', 'page');
  await page.reload();
  await expect(page.getByRole('textbox', { name: 'Integration name', exact: true })).toBeVisible();
  await tabs.getByRole('link', { name: 'Results', exact: true }).focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: 'Blue bin', exact: true })).toBeVisible();
  await expect(tabs.locator('[aria-current="page"]')).toHaveCount(1);
  await page.goBack();
  await expect(tabs.getByRole('link', { name: 'Setup', exact: true })).toHaveAttribute('aria-current', 'page');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test('direct provider entry exposes shared provider sections without guessing an integration', async ({ page }) => {
  await signInConnections(page);
  await addConnection(page, false);
  await page.goto('/integrations/providers/waste_collection/whenisbins');
  const tabs = page.getByRole('navigation', { name: 'Integration sections' });
  await expect(tabs.getByRole('link')).toHaveCount(2);
  await expect(tabs.getByRole('link', { name: 'Results', exact: true })).toHaveCount(0);
  await tabs.getByRole('link', { name: 'Help', exact: true }).click();
  await expect(tabs.getByRole('link')).toHaveCount(2);
  await expect(tabs.getByRole('link', { name: 'Help', exact: true })).toHaveAttribute('aria-current', 'page');
});
test('manual setup, results and settings stay inside Integrations', async ({ page }, testInfo) => {
  await signInConnections(page);
  await addConnection(page);
  await page.screenshot({ path: testInfo.outputPath('results.png'), fullPage: true });
  await page.locator('.waste-schedule-status > summary').click();
  await expect(page.getByText(/Refresh is manual/)).toBeVisible();
  await page.locator('.waste-schedule-status > summary').click();
  const persisted = await page.evaluate(() => JSON.stringify(localStorage));
  expect(persisted).not.toContain('XX1');
  expect(persisted).not.toContain('p:synthetic');
  await page.getByRole('button', { name: 'Refresh', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Blue bin', exact: true })).toBeVisible();
  await page.goto('/groupdashboard');
  await expect(page.locator('.nh-tile')).toHaveCount(18);
  await expect(page.getByRole('heading', { name: 'Blue bin' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: /manage addons|manage connections/i })).toHaveCount(0);
  await page.goto('/devicedashboard');
  await expect(page.locator('main').getByRole('link', { name: 'Integrations', exact: true })).toHaveCount(0);
  await page.goto('/overview');
  await expect(page.getByRole('heading', { name: 'Bin collections', exact: true })).toHaveCount(0);
  await page.goto('/panel');
  await expect(page.getByRole('heading', { name: 'Blue bin' })).toHaveCount(0);
});
test('Form and YAML repair share a draft across Help and work without horizontal overflow', { tag: '@responsive' }, async ({
  page,
}, testInfo) => {
  await signInConnections(page);
  await addConnection(page);
  await page.getByRole('link', { name: 'Configure operations', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Display name', exact: true })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('editor.png'), fullPage: true });
  await page.getByRole('textbox', { name: 'Display name', exact: true }).fill('Waste dates provider');
  await page.getByRole('textbox', { name: 'Display name', exact: true }).press('Tab');
  await expect(page.getByRole('textbox', { name: 'Provider URL', exact: true })).toBeFocused();
  await page.getByRole('link', { name: 'Help', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'WhenIsBins notes' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Shared guidance' })).toBeVisible();
  await page.getByRole('searchbox', { name: 'Find help' }).fill('schema');
  await expect(page.getByText('1 matching topic', { exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Map the response fields' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Clear search', exact: true })).toBeVisible();
  // Deliberately hold instance loading open: focus must be restored after the fieldset reopens.
  let releaseInstances!: () => void;
  let requestInstances!: () => void;
  const instancesGate = new Promise<void>((resolve) => { releaseInstances = resolve; });
  const instancesRequested = new Promise<void>((resolve) => { requestInstances = resolve; });
  await page.route('**/api/integrations/instances', async (route) => {
    requestInstances();
    await instancesGate;
    await route.fallback();
  });
  const configure = page.getByRole('link', { name: 'Configure operations', exact: true }).click();
  await instancesRequested;
  releaseInstances();
  await configure;
  await expect(page.getByRole('textbox', { name: 'Display name', exact: true })).toHaveValue('Waste dates provider');
  await expect(page.getByRole('textbox', { name: 'Provider URL', exact: true })).toBeFocused();
  await page.getByRole('button', { name: 'YAML', exact: true }).click();
  const yaml = page.getByRole('textbox', { name: 'Provider YAML' });
  await expect(yaml).toHaveValue(/Waste dates provider/);
  const source = await yaml.inputValue();
  await yaml.fill(source.replace('items: /collections', 'items: /bins'));
  await page.getByRole('button', { name: 'Save changes', exact: true }).click();
  await expect(page.getByText('Saved on the host and applied. Existing collection dates were kept.')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await ui.shell.openNav(page);
  await expect(ui.shell.nav(page).getByRole('link', { name: 'Integrations', exact: true })).toHaveAttribute(
    'aria-current',
    'page'
  );
});
test('signed-out deep links require sign in', async ({ page }) => {
  await page.goto('/integrations');
  await expect(page.getByRole('button', { name: /Sign in with Google/i })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Add integration', exact: true })).toHaveCount(0);
});

test('invalid YAML and a feature network failure keep the editable draft', async ({ page }) => {
  await signInConnections(page);
  await ui.integrations.configure(page, 'Bin collections', 'WhenIsBins');
  await page.getByRole('button', { name: 'YAML', exact: true }).click();
  const editor = page.getByRole('textbox', { name: 'Provider YAML' });
  const valid = await editor.inputValue();
  await editor.fill(valid + '\nunknown_field: true\n');
  await page.getByRole('button', { name: 'Validate', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('Check the provider configuration');
  await expect(editor).toHaveValue(valid + '\nunknown_field: true\n');
  await editor.fill(valid);
  await page.route('**/api/integrations/**', (route) => route.abort());
  await page.getByRole('button', { name: 'Validate', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('NodeHerder could not be reached');
  await expect(editor).toHaveValue(valid);
});

test('integration settings preserve saved results when renamed or disabled', async ({ page }) => {
  await signInConnections(page);
  await addConnection(page);
  await page.getByRole('link', { name: 'Setup', exact: true }).click();
  await page.getByRole('textbox', { name: 'Integration name', exact: true }).fill('My collection dates');
  await page.getByRole('button', { name: 'Save name', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'My collection dates', exact: true })).toBeVisible();
  // Enabling and disabling is a labelled switch, not one of several peer buttons: it is the only
  // control that changes what the integration does, and it used to be the hardest to find.
  const observing = page.getByRole('switch', { name: 'Observing', exact: true });
  await expect(observing).toBeChecked();
  await observing.click();
  await expect(observing).not.toBeChecked();
  await expect(page.getByRole('button', { name: 'Refresh', exact: true })).toBeDisabled();
  await page.getByRole('link', { name: 'Results', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Blue bin', exact: true })).toBeVisible();
});

test('an expired login during catalog loading returns to sign in', async ({ page }) => {
  await signInConnections(page);
  await page.context().clearCookies({ name: 'session' });
  await page.route('**/api/integrations/**', (route) =>
    route.fulfill({
      status: 401,
      contentType: 'application/json',
      body: JSON.stringify({ data: null, error: { code: 'unauthorized', message: 'Expired' } }),
    })
  );
  await page.reload();
  await expect(page.getByRole('button', { name: /Sign in with Google/i })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Add integration', exact: true })).toHaveCount(0);
});

test('an expired editor session discards private drafts without a leave confirmation', async ({ page }) => {
  await signInConnections(page);
  await ui.integrations.configure(page, 'Bin collections', 'WhenIsBins');
  await page.getByRole('textbox', { name: 'Display name', exact: true }).fill('Unsaved editor draft');
  // Expire the session in both the real feature API and the separate shell auth fixture.
  await page.context().clearCookies({ name: 'session' });
  await page.route('**/api/integrations/**', (route) =>
    route.fulfill({
      status: 401,
      contentType: 'application/json',
      body: JSON.stringify({ data: null, error: { code: 'unauthorized', message: 'Expired' } }),
    })
  );
  await page.getByRole('button', { name: 'Validate', exact: true }).click();
  await expect(page.getByRole('button', { name: /Sign in with Google/i })).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
});

test('three collection headers and dates align with colour-matched bin illustrations', { tag: '@responsive' }, async ({ page }, testInfo) => {
  await signInConnections(page);
  await addConnection(page);
  // Change only the isolated read DTO: no extra remote lookup or household data is involved.
  await page.route('**/api/integrations/instances/*', async (route) => {
    const response = await route.fetch({ url: route.request().url().replace(HUB_API, AUTOMATION_HUB_API) });
    const payload = (await response.json()) as { data: ConnectionInstance; error: null };
    const resource = payload.data.resources[0];
    if (!resource || resource.contract_version !== 'waste_schedule/v1') throw new Error('Expected a bin schedule');
    const original = resource.services[0];
    resource.services = [
      {
        ...original,
        service_id: '00000000-0000-4000-8000-000000000001',
        name: 'Black Bin - Non-recyclable waste',
        waste_type: 'refuse',
        bin_colour: 'black',
      },
      {
        ...original,
        service_id: '00000000-0000-4000-8000-000000000002',
        name: 'Blue Bin - Paper and card',
        bin_colour: 'blue',
      },
      {
        ...original,
        service_id: '00000000-0000-4000-8000-000000000003',
        name: 'Brown Bin - Glass bottles, jars, tins, cans, foil, plastic and cartons',
        waste_type: 'glass',
        bin_colour: 'brown',
      },
    ];
    await route.fulfill({ response, json: payload });
  });
  await page.reload();
  const cards = page.locator('.waste-collection-card');
  await expect(cards).toHaveCount(3);
  for (const [index, name] of ['Black bin', 'Blue bin', 'Brown bin'].entries())
    await expect(cards.nth(index).getByRole('heading', { name, exact: true })).toBeVisible();
  await expect(cards.getByText(/Limited dates/)).toHaveCount(0);
  for (const [index, colour] of ['#343e48', '#307fbd', '#95633e'].entries()) {
    await expect(cards.nth(index).locator('.waste-bin-icon')).toBeVisible();
    await expect(cards.nth(index).locator('.waste-bin-body')).toHaveAttribute('fill', colour);
    await expect(cards.nth(index).locator('.waste-bin-icon')).toHaveAttribute('aria-hidden', 'true');
  }
  const bounds = await cards.evaluateAll((elements) =>
    elements.map((card) => {
      const box = card.getBoundingClientRect();
      const header = card.querySelector('header')!.getBoundingClientRect();
      const date = card.querySelector('.connection-date')!.getBoundingClientRect();
      return {
        top: box.top,
        left: box.left,
        width: box.width,
        headerHeight: header.height,
        headerBottom: header.bottom,
        dateTop: date.top,
      };
    })
  );
  const status = page.locator('.waste-schedule-status');
  await expect(status).not.toHaveAttribute('open');
  expect((await status.boundingBox())!.height).toBeLessThanOrEqual(48);
  for (const box of bounds) {
    expect(box.headerHeight).toBeGreaterThanOrEqual(70);
    expect(box.headerHeight).toBeLessThanOrEqual(88);
  }
  await status.locator('summary').focus();
  await page.keyboard.press('Enter');
  await expect(page.getByText(/Refresh is manual/)).toBeVisible();
  await expect(
    status.getByText('Brown Bin - Glass bottles, jars, tins, cans, foil, plastic and cartons', { exact: true })
  ).toBeVisible();
  await page.keyboard.press('Enter');
  await expect(status).not.toHaveAttribute('open');
  if (testInfo.project.name === 'desktop') {
    for (const box of bounds.slice(1)) {
      expect(Math.abs(box.top - bounds[0].top)).toBeLessThan(1);
      expect(Math.abs(box.headerBottom - bounds[0].headerBottom)).toBeLessThan(1);
      expect(Math.abs(box.dateTop - bounds[0].dateTop)).toBeLessThan(1);
    }
  } else {
    for (const [index, box] of bounds.entries()) {
      expect(Math.abs(box.left - bounds[0].left)).toBeLessThan(1);
      expect(Math.abs(box.width - bounds[0].width)).toBeLessThan(1);
      if (index) expect(box.top).toBeGreaterThan(bounds[index - 1].top);
    }
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.screenshot({
    path: testInfo.outputPath('colour-bins.png'),
    fullPage: true,
  });
  await page.getByRole('button', { name: 'Switch to dark mode', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-mode', 'dark');
  await page.screenshot({
    path: testInfo.outputPath('colour-bins-dark.png'),
    fullPage: true,
  });
});

test('board shows saved results and direct row navigation', async ({ page }, testInfo) => {
  await signInConnections(page);
  await addConnection(page, false);
  const widget = page.locator('.inv-row');
  await expect(widget).toHaveCount(1);
  await expect(widget.getByText('Blue bin', { exact: true })).toBeVisible();
  await expect(widget.locator('.inv-icon svg')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Details', exact: true })).toHaveCount(0);
  await expect(widget.getByRole('combobox')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Reload providers', exact: true })).toHaveCount(0);
  const bounds = await widget.boundingBox();
  expect(bounds!.width).toBeGreaterThan(500);
  await page.screenshot({ path: testInfo.outputPath('board.png'), fullPage: true });
  await widget.getByRole('button', { name: 'Refresh Bin collections', exact: true }).click();
  await expect(page).toHaveURL(/\/integrations$/);
  const link = widget.getByRole('link', { name: 'Open WhenIsBins integration', exact: true });
  await link.focus();
  await link.press('Enter');
  await expect(page.getByRole('heading', { name: 'Blue bin', exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Integrations', exact: true }).last().click();
  await expect(link).toBeFocused();
  await link.click();
  await expect(page).toHaveURL(/\/integrations\/[^/]+$/);
  await page.getByRole('link', { name: 'Setup', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Integration name', exact: true })).toBeVisible();
});

test('page summary, attention review, filters and compact mobile attention reflect configured entries', async ({ page }) => {
  await signInConnections(page);
  await addConnection(page, false);
  await page.route('**/api/integrations/instances', async (route) => {
    const response = await route.fetch({ url: route.request().url().replace(HUB_API, AUTOMATION_HUB_API) });
    const payload = (await response.json()) as { data: ConnectionInstance[]; error: null };
    payload.data[0].last_error = { code: 'offline', message: 'Provider timeout' };
    await route.fulfill({ response, json: payload });
  });
  await page.reload();
  await expect(page.getByText('1 integration · 0 ready · 1 needs attention · 0 disabled')).toBeVisible();
  const banner = page.getByRole('region', { name: 'Integrations needing attention' });
  await expect(banner).toContainText('1 integration needs attention');
  await expect(banner).toContainText('Bin collections: Provider timeout');
  await expect(page.locator('.inv-row')).toHaveClass(/tone-error/);
  await expect(page.locator('.inv-row .status-pill')).toContainText('Error');
  await expect(page.locator('.inv-row .inv-reason')).toContainText('Provider timeout');
  await banner.getByRole('button', { name: 'Review', exact: true }).click();
  await expect(page.locator('.chip.attention-chip')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.inv-row')).toHaveCount(1);
  await page.locator('.chip', { hasText: 'Ready' }).click();
  await expect(page.locator('.inv-row')).toHaveCount(0);
  const empty = page.locator('.empty-state');
  await expect(empty).toContainText('No integrations match these filters');
  await expect(empty.getByRole('button', { name: 'Clear filters', exact: true })).toHaveCount(1);
  await empty.getByRole('button', { name: 'Clear filters', exact: true }).click();
  await expect(page.locator('.inv-row')).toHaveCount(1);
  await page.getByRole('button', { name: /^Bin collections \(1\)/ }).click();
  await expect(page.locator('.inv-row')).toHaveCount(1);
  await page.getByRole('button', { name: /^All integrations \(1\)/ }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(banner.locator('.banner-details')).toBeHidden();
  await expect(page.getByRole('combobox', { name: 'Filter by type' })).toBeVisible();
});

test('mobile inventory uses selects and compact cards without overflow', { tag: '@responsive' }, async ({ page }) => {
  await signInConnections(page);
  await addConnection(page, false);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.locator('.type-rail')).toBeHidden();
  await expect(page.locator('.c-desktop-toolbar')).toBeHidden();
  await expect(page.locator('.inv-head')).toBeHidden();
  await expect(page.locator('.inv-group-row')).toHaveCount(0);
  const typeSelect = page.getByRole('combobox', { name: 'Filter by type' });
  const statusSelect = page.getByRole('combobox', { name: 'Filter by status' });
  await expect(typeSelect).toBeVisible();
  await expect(statusSelect).toBeVisible();
  await expect(page.locator('.inv-type-label')).toBeVisible();
  await typeSelect.selectOption({ label: 'Bin collections (1)' });
  await expect(page.locator('.inv-row')).toHaveCount(1);
  await statusSelect.selectOption('disabled');
  await expect(page.locator('.empty-state')).toBeVisible();
  await page.locator('.empty-state').getByRole('button', { name: 'Clear filters', exact: true }).click();
  await expect(page.locator('.inv-row')).toHaveCount(1);
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    expect(
      await page.locator('.inv-row').evaluate((element) => element.scrollWidth <= element.clientWidth)
    ).toBe(true);
    const smallTargets = await page
      .locator('.connections-board-page button, .connections-board-page select')
      .evaluateAll((elements) =>
        elements
          .filter((element) => (element as HTMLElement).offsetParent !== null)
          .map((element) => ({
            label: element.getAttribute('aria-label') || element.textContent?.trim() || '',
            height: element.getBoundingClientRect().height,
          }))
          .filter((entry) => entry.height < 43.5)
      );
    expect(smallTargets).toEqual([]);
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole('button', { name: 'Edit layout', exact: true }).click();
  await page.getByRole('button', { name: 'Hide Bin collections from page', exact: true }).click();
  await page.getByRole('button', { name: 'Save layout', exact: true }).click();
  await expect(page.locator('.inv-row')).toHaveCount(0);
  await page.getByRole('button', { name: 'Show hidden (1)', exact: true }).click();
  await expect(page.getByRole('region', { name: 'Hidden integrations' })).toBeVisible();
  await page.getByRole('button', { name: 'Show Bin collections on page', exact: true }).click();
  await expect(page.locator('.inv-row')).toHaveCount(1);
});

test('add integration uses type then provider steps', async ({ page }) => {
  await signInConnections(page);
  await page.getByRole('button', { name: 'Add integration', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Add integration' })).toBeVisible();
  await expect(page.getByText('Step 1 of 2')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Back to integration types', exact: true })).toHaveCount(0);
  await ui.integrations.selectType(page, 'Weather');
  const dialog = page.getByRole('dialog', { name: 'Weather · choose a provider' });
  await expect(dialog).toBeVisible();
  await expect(page.getByText('Step 2 of 2')).toBeVisible();
  await dialog.getByRole('searchbox', { name: 'Search providers' }).fill('Met Office');
  await expect(dialog.locator('.catalog-provider-row')).toHaveCount(1);
  await expect(dialog.getByRole('button', { name: 'Set up', exact: true })).toBeVisible();
  await dialog.getByRole('button', { name: 'Back to integration types', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Add integration' })).toBeVisible();
  await expect(page.locator('.catalog-provider-row')).toHaveCount(0);
  await page.getByRole('dialog').getByRole('button', { name: 'Close', exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
});

test('inventory defaults to List and switches to persisted Card view with repeated types', { tag: '@responsive' }, async ({ page }, testInfo) => {
  await signInConnections(page);
  await addConnection(page, false);
  const weatherFixture = JSON.parse(
    readFileSync(resolve(process.cwd(), 'src/__tests__/fixtures/integrations/weather.json'), 'utf8')
  ) as Record<string, unknown>;
  await page.route('**/api/integrations/instances', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const response = await route.fetch({ url: route.request().url().replace(HUB_API, AUTOMATION_HUB_API) });
    const payload = (await response.json()) as { data: ConnectionInstance[]; error: null };
    const base = payload.data[0];
    if (!base) throw new Error('Expected the added integration');
    const weather = (id: string, providerKey: string): ConnectionInstance => ({
      ...base,
      id,
      name: 'Weather',
      provider_key: providerKey,
      postcode: 'S8 9ED',
      resources: [{ ...weatherFixture, instance_id: id }] as unknown as ConnectionInstance['resources'],
      operation_id: undefined,
      last_error: null,
    });
    payload.data = [
      weather('weather-met', 'weather/met_office'),
      weather('weather-open', 'weather/open_meteo'),
      base,
    ];
    await route.fulfill({ response, json: payload });
  });
  await page.reload();
  const viewSwitch = page.getByRole('group', { name: 'Integration view' });
  await expect(viewSwitch.getByRole('button', { name: 'List', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(viewSwitch.getByRole('button', { name: 'Card', exact: true })).toHaveAttribute('aria-pressed', 'false');
  await expect(page.locator('.inv-group-row')).toHaveCount(0);
  await expect(page.locator('.inv-head')).toHaveCount(1);
  await expect(page.locator('.inv-row')).toHaveCount(3);
  await expect(page.locator('.inv-card')).toHaveCount(0);
  const weatherRows = page
    .locator('.inv-row')
    .filter({ has: page.locator('.inv-type-label', { hasText: /^Weather$/ }) });
  await expect(weatherRows).toHaveCount(2);
  await expect(weatherRows.nth(0).locator('.inv-link')).toContainText('Met Office (UK)');
  await expect(weatherRows.nth(1).locator('.inv-link')).toContainText('Open-Meteo');
  await expect(weatherRows.locator('.inv-type-label')).toHaveText(['Weather', 'Weather']);

  const search = page.getByRole('searchbox', { name: 'Search integrations' });
  await search.fill('Weather');
  await expect(page.locator('.inv-row')).toHaveCount(2);
  await viewSwitch.getByRole('button', { name: 'Card', exact: true }).click();
  await expect(viewSwitch.getByRole('button', { name: 'Card', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.inv-card')).toHaveCount(2);
  await expect(page.locator('.inv-row')).toHaveCount(0);
  await expect(search).toHaveValue('Weather');
  const weatherCards = page
    .locator('.inv-card')
    .filter({ has: page.locator('.inv-type-label', { hasText: /^Weather$/ }) });
  await expect(weatherCards.nth(0).locator('.inv-link')).toContainText('Met Office (UK)');
  await expect(weatherCards.nth(1).locator('.inv-link')).toContainText('Open-Meteo');
  await expect(weatherCards.locator('.inv-type-label')).toHaveText(['Weather', 'Weather']);
  await page.screenshot({ path: testInfo.outputPath('board-cards.png'), fullPage: true, animations: 'disabled' });
  await search.fill('');
  await expect(page.locator('.inv-card')).toHaveCount(3);
  expect(await page.evaluate(() => localStorage.getItem('nodeherder_integrations_view'))).toBe('card');

  await page.reload();
  await expect(page.locator('.inv-card')).toHaveCount(3);
  await expect(page.locator('.inv-row')).toHaveCount(0);
  await expect(
    page.getByRole('group', { name: 'Integration view' }).getByRole('button', { name: 'Card', exact: true })
  ).toHaveAttribute('aria-pressed', 'true');

  for (const width of [1280, 736, 390, 320]) {
    await page.setViewportSize({ width, height: 900 });
    await expect(page.locator('.inv-card')).toHaveCount(3);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    expect(
      await page.locator('.inv-card').evaluateAll((cards) => cards.every((card) => card.scrollWidth <= card.clientWidth))
    ).toBe(true);
  }
  await page.setViewportSize({ width: 390, height: 844 });
  const smallCardTargets = await page
    .locator('.connections-board-page .inv-card button, .connections-board-page .view-toggle button')
    .evaluateAll((buttons) =>
      buttons
        .filter((button) => (button as HTMLElement).offsetParent !== null)
        .map((button) => ({
          label: button.getAttribute('aria-label') || button.textContent?.trim() || '',
          height: button.getBoundingClientRect().height,
        }))
        .filter((entry) => entry.height < 43.5)
    );
  expect(smallCardTargets).toEqual([]);
  await page.getByRole('button', { name: 'Edit layout', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Hide Weather from page', exact: true }).first()).toBeVisible();
  await expect(page.getByRole('button', { name: 'Save layout', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Cancel', exact: true }).click();
  await page.getByRole('group', { name: 'Integration view' }).getByRole('button', { name: 'List', exact: true }).click();
  await expect(page.locator('.inv-row')).toHaveCount(3);
  expect(await page.evaluate(() => localStorage.getItem('nodeherder_integrations_view'))).toBeNull();
});

test('hide/save survives reload and restore keeps the existing configured address', async ({ page }) => {
  await signInConnections(page);
  await addConnection(page, false);
  await page.getByRole('button', { name: 'Edit layout', exact: true }).click();
  await expect(page.getByRole('link', { name: 'Open WhenIsBins integration', exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Hide Bin collections from page', exact: true }).click();
  await page.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(page.locator('.inv-row')).toHaveCount(1);
  await page.getByRole('button', { name: 'Edit layout', exact: true }).click();
  await page.getByRole('button', { name: 'Hide Bin collections from page', exact: true }).click();
  await page.getByRole('button', { name: 'Save layout', exact: true }).click();
  await expect(page.locator('.inv-row')).toHaveCount(0);
  await page.reload();
  await expect(page.locator('.inv-row')).toHaveCount(0);
  await page.getByRole('button', { name: 'Add integration', exact: true }).click();
  await expect(page.getByRole('dialog')).not.toContainText('Hidden integrations');
  await expect(page.getByRole('dialog').getByRole('button', { name: /Show .* on page/ })).toHaveCount(0);
  await page.getByRole('dialog').getByRole('button', { name: 'Close', exact: true }).click();
  const revealHidden = async () => {
    await page.getByRole('button', { name: 'Show hidden (1)', exact: true }).click();
    await expect(page.getByRole('region', { name: 'Hidden integrations' })).toBeVisible();
    await page.getByRole('button', { name: 'Show Bin collections on page', exact: true }).click();
  };
  await revealHidden();
  await expect(page.locator('.inv-row').getByText('Blue bin', { exact: true })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Hidden integrations' })).toHaveCount(0);
  const persisted = await page.evaluate(() => JSON.stringify(localStorage));
  expect(persisted).not.toContain('XX1');
  expect(persisted).not.toContain('p:synthetic');
});

test('board layout conflict preserves the draft and narrow layouts fit', { tag: '@responsive' }, async ({ page }) => {
  await signInConnections(page);
  await addConnection(page, false);
  await page.route('**/api/integrations/board', async (route) => {
    if (route.request().method() !== 'PUT') return route.fallback();
    await route.fulfill({
      status: 409,
      contentType: 'application/json',
      body: JSON.stringify({
        data: null,
        error: { code: 'revision_conflict', message: 'This layout changed in another session. Reload before saving.' },
      }),
    });
  });
  await page.getByRole('button', { name: 'Edit layout', exact: true }).click();
  await page.getByRole('button', { name: 'Hide Bin collections from page', exact: true }).click();
  await page.getByRole('button', { name: 'Save layout', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('changed in another session');
  await expect(page.getByRole('button', { name: 'Save layout', exact: true })).toBeVisible();
  await expect(page.locator('.inv-row')).toHaveCount(0);
  await page.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(page.locator('.inv-row')).toHaveCount(1);
  for (const width of [736, 390, 320]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    const widget = page.locator('.inv-row');
    expect(await widget.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
  }
});

test('layout arrows save the displayed order without exposing navigation', async ({ page }) => {
  await signInConnections(page);
  await addConnection(page, false);
  // Isolated read fixtures exercise multi-entry presentation; Go companions cover atomic persistence.
  let entries = [
    { instance_id: 'board-a', hidden: false },
    { instance_id: 'board-b', hidden: false },
    { instance_id: 'board-c', hidden: false },
  ];
  await page.route('**/api/integrations/instances', async (route) => {
    const response = await route.fetch({ url: route.request().url().replace(HUB_API, AUTOMATION_HUB_API) });
    const payload = (await response.json()) as { data: ConnectionInstance[]; error: null };
    const original = payload.data[0];
    payload.data = entries.map((entry, index) => ({
      ...original,
      id: entry.instance_id,
      name: ['Bins A', 'Bins B', 'Bins C'][index],
    }));
    await route.fulfill({ response, json: payload });
  });
  await page.route('**/api/integrations/board', async (route) => {
    if (route.request().method() === 'PUT')
      entries = (route.request().postDataJSON() as { entries: typeof entries }).entries;
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ data: { etag: 'synthetic-layout', entries }, error: null }),
    });
  });
  await page.reload();
  await page.getByRole('button', { name: 'Edit layout', exact: true }).click();
  await page.getByRole('button', { name: 'Move Bins A later', exact: true }).click();
  await expect(page.locator('.inv-row').first()).toHaveAttribute('data-instance-id', 'board-b');
  await expect(page.getByRole('link', { name: /Open Bins/ })).toHaveCount(0);
  await page.getByRole('button', { name: 'Save layout', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Edit layout', exact: true })).toBeVisible();
  const displayed = await page
    .locator('.inv-row')
    .evaluateAll((items) => items.map((item) => (item as HTMLElement).dataset.instanceId));
  expect(entries.map((entry) => entry.instance_id)).toEqual(displayed);
  expect(displayed[0]).toBe('board-b');
});

test('removing an integration requires confirmation and it can be configured again', async ({ page }) => {
  await signInConnections(page);
  await addConnection(page);
  await page.getByRole('link', { name: 'Setup', exact: true }).click();
  await page.getByRole('button', { name: 'Remove integration', exact: true }).click();
  const confirm = page.getByRole('dialog');
  await expect(confirm).toContainText('saved inputs, credentials and results');
  await confirm.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Integration name', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Remove integration', exact: true }).click();
  await confirm.getByRole('button', { name: 'Remove integration', exact: true }).click();
  await expect(page).toHaveURL(/\/integrations$/);
  await expect(page.locator('.inv-row')).toHaveCount(0);
  await addConnection(page, false);
  await expect(page.locator('.inv-row')).toHaveCount(1);
});

test('compact integration entries fit long names in both themes and restore board position', { tag: '@responsive' }, async ({
  page,
}, testInfo) => {
  await signInConnections(page);
  await addConnection(page, false);
  await page.route('**/api/integrations/instances', async (route) => {
    const response = await route.fetch({ url: route.request().url().replace(HUB_API, AUTOMATION_HUB_API) });
    const payload = (await response.json()) as { data: ConnectionInstance[]; error: null };
    const instance = payload.data[0];
    instance.name = 'Collection dates for the property with a longer integration name';
    const resource = instance.resources[0];
    if (!resource || resource.contract_version !== 'waste_schedule/v1') throw new Error('Expected a bin schedule');
    const original = resource.services[0];
    resource.services = ['black', 'blue', 'brown'].map((colour) => ({
      ...original,
      service_id: `service-${colour}`,
      bin_colour: colour,
      name: `${colour} service`,
    }));
    await route.fulfill({ response, json: payload });
  });
  await page.reload();
  const widget = page.locator('.inv-row');
  await expect(widget.getByText('Collection dates for the property with a longer integration name')).toBeVisible();
  await expect(widget.getByText('Black bin', { exact: true })).toBeVisible();
  for (const width of [1280, 390, 320]) {
    await page.setViewportSize({ width, height: 844 });
    expect(await widget.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
  }
  await page.setViewportSize({ width: testInfo.project.name === 'desktop' ? 1280 : 390, height: 844 });
  for (const theme of ['dark', 'light']) {
    await page.getByRole('button', { name: `Switch to ${theme} mode`, exact: true }).click();
    await page.screenshot({
      path: testInfo.outputPath(`board-three-${theme}.png`),
      fullPage: true,
      animations: 'disabled',
    });
  }
  await page.setViewportSize({ width: 320, height: 420 });
  await expect(page.locator('.nh-app-nav')).toBeHidden();
  await page.locator('.nh-app-main').evaluate((element) => {
    element.scrollTop = 80;
  });
  const previous = await page.locator('.nh-app-main').evaluate((element) => element.scrollTop);
  expect(previous).toBeGreaterThan(0);
  await widget.locator('.inv-link').click();
  await expect(page.locator('.connection-detail')).toBeVisible();
  expect(await page.locator('.nh-app-main').evaluate((element) => element.scrollTop)).toBe(0);
  await page.getByRole('link', { name: 'Integrations', exact: true }).last().click();
  await expect(widget.locator('.inv-link')).toBeFocused();
  await expect
    .poll(async () =>
      Math.abs((await page.locator('.nh-app-main').evaluate((element) => element.scrollTop)) - previous)
    )
    .toBeLessThanOrEqual(40);
});

test('cached navigation keeps the header and content stable while reads are pending', { tag: '@responsive' }, async ({ page }) => {
  await signInConnections(page);
  await addConnection(page, false);
  let releaseInstance!: () => void;
  let releaseProvider!: () => void;
  let releaseBoard!: () => void;
  const instanceGate = new Promise<void>((resolve) => {
    releaseInstance = resolve;
  });
  const providerGate = new Promise<void>((resolve) => {
    releaseProvider = resolve;
  });
  const boardGate = new Promise<void>((resolve) => {
    releaseBoard = resolve;
  });
  await page.route('**/api/integrations/instances/*', async (route) => {
    if (route.request().method() === 'GET') await instanceGate;
    await route.fallback();
  });
  await page.route('**/api/integrations/definitions/waste_collection/whenisbins', async (route) => {
    if (route.request().method() === 'GET') await providerGate;
    await route.fallback();
  });
  const bounds = () =>
    page.locator('.connection-detail .nh-page-head').evaluate((element) => {
      const rectangle = element.getBoundingClientRect();
      const tabs = document.querySelector('.connection-detail .connection-tabs')?.getBoundingClientRect();
      return { y: rectangle.y, height: rectangle.height, tabsY: tabs?.y };
    });
  try {
    await page.getByRole('link', { name: 'Open WhenIsBins integration', exact: true }).click();
    // The real saved identity and data are already available from the board; no placeholder flash.
    await expect(page.locator('.connection-detail h1')).toHaveText('Bin collections');
    await expect(page.locator('.connection-detail .nh-sub')).toHaveText('WhenIsBins · XX1 1XX');
    await expect(page.locator('.connection-detail')).toHaveAttribute('aria-busy', 'true');
    const pendingInstance = await bounds();
    await page.getByRole('link', { name: 'Setup', exact: true }).click();
    await page.getByRole('textbox', { name: 'Integration name', exact: true }).fill('My collection dates');
    releaseInstance();
    await expect(page.getByRole('link', { name: 'Setup', exact: true })).toBeVisible();
    const pendingProvider = await bounds();
    expect(pendingProvider).toEqual(pendingInstance);
    await expect(page.getByRole('textbox', { name: 'Integration name', exact: true })).toHaveValue(
      'My collection dates'
    );
    releaseProvider();
    await expect(page.locator('.connection-detail')).toHaveAttribute('aria-busy', 'false');
    await expect(page.getByRole('textbox', { name: 'Integration name', exact: true })).toHaveValue(
      'My collection dates'
    );
    expect(await bounds()).toEqual(pendingInstance);
    await page.route('**/api/integrations/board', async (route) => {
      if (route.request().method() === 'GET') await boardGate;
      await route.fallback();
    });
    await page.getByRole('link', { name: 'Integrations', exact: true }).last().click();
    await expect(page.locator('.connections-board-page')).toHaveAttribute('aria-busy', 'true');
    const pendingCard = await page.locator('.inv-row').boundingBox();
    const pendingHeader = await page.locator('.connections-board-page .nh-page-head').boundingBox();
    releaseBoard();
    await expect(page.locator('.connections-board-page')).toHaveAttribute('aria-busy', 'false');
    expect(await page.locator('.inv-row').boundingBox()).toEqual(pendingCard);
    expect(await page.locator('.connections-board-page .nh-page-head').boundingBox()).toEqual(pendingHeader);
  } finally {
    releaseInstance();
    releaseProvider();
    releaseBoard();
  }
});

test('a missing cached integration never reuses another detail or clears the lookup error', async ({ page }) => {
  await signInConnections(page);
  await addConnection(page);
  await page.route('**/api/integrations/instances', async (route) => {
    const response = await route.fetch({ url: route.request().url().replace(HUB_API, AUTOMATION_HUB_API) });
    const payload = (await response.json()) as { data: ConnectionInstance[]; error: null };
    payload.data.push({
      ...payload.data[0],
      id: 'missing-connection',
      name: 'Different property',
      postcode: 'YY2 2YY',
      resources: [],
    });
    await route.fulfill({ response, json: payload });
  });
  await page.getByRole('link', { name: 'Integrations', exact: true }).last().click();
  await expect(page.getByRole('link', { name: 'Open Different property integration', exact: true })).toBeVisible();
  let release!: () => void;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  let providerReads = 0;
  await page.route('**/api/integrations/definitions/waste_collection/whenisbins', async (route) => {
    providerReads++;
    await route.fallback();
  });
  await page.route('**/api/integrations/instances/missing-connection', async (route) => {
    await gate;
    await route.fulfill({
      status: 404,
      contentType: 'application/json',
      body: JSON.stringify({ data: null, error: { code: 'not_found', message: 'This integration no longer exists.' } }),
    });
  });
  try {
    await page.getByRole('link', { name: 'Open Different property integration', exact: true }).click();
    await expect(page.locator('.connection-detail h1')).toHaveText('Different property');
    await expect(page.locator('.connection-detail .nh-sub')).toHaveText('WhenIsBins · YY2 2YY');
    await expect(page.getByRole('heading', { name: 'Blue bin', exact: true })).toHaveCount(0);
    release();
    await expect(page.getByRole('alert')).toContainText('no longer exists');
    await expect(page.locator('.connection-detail')).toHaveAttribute('aria-busy', 'false');
    await expect(page.locator('.connection-detail h1')).toHaveText('Integration');
    // The stable header keeps a hidden empty subtitle line, never the deleted property's value.
    await expect(page.locator('.connection-detail .nh-sub')).toHaveText('');
    await expect(page.locator('.connection-detail .nh-sub [aria-hidden="true"]')).toHaveCount(1);
    expect(providerReads).toBe(0);
  } finally {
    release();
  }
});

test('widget and full results show bins in upcoming collection-date order', async ({ page }) => {
  await signInConnections(page);
  await addConnection(page, false);
  await page.route(/\/api\/integrations\/instances(?:\/[^/?]+)?$/, async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const response = await route.fetch({ url: route.request().url().replace(HUB_API, AUTOMATION_HUB_API) });
    const payload = (await response.json()) as { data: ConnectionInstance | ConnectionInstance[]; error: null };
    for (const item of Array.isArray(payload.data) ? payload.data : [payload.data]) {
      const resource = item.resources[0];
      if (!resource || resource.contract_version !== 'waste_schedule/v1') continue;
      resource.evaluated_at = '2026-10-26T12:00:00Z';
      const original = resource.services[0];
      resource.services = [
        { ...original, service_id: 'service-blue', bin_colour: 'blue', dates: ['2026-11-17'] },
        { ...original, service_id: 'service-black', bin_colour: 'black', dates: ['2026-10-27'] },
        { ...original, service_id: 'service-brown', bin_colour: 'brown', dates: ['2026-11-03'] },
      ];
    }
    await route.fulfill({ response, json: payload });
  });
  await page.reload();
  const widget = page.locator('.inv-row');
  await expect(widget.locator('.inv-result')).toContainText('Black bin');
  await expect(widget.locator('.inv-result')).toContainText('27 Oct');
  await widget.locator('.inv-link').click();
  await expect(page.locator('.waste-collection-card .nh-card-title')).toHaveText([
    'Black bin',
    'Brown bin',
    'Blue bin',
  ]);
  await expect(page.locator('.waste-collection-card .connection-date')).toContainText([
    '27 October',
    '3 November',
    '17 November',
  ]);
});

test('alerts, air quality and fuel results share summaries without narrow overflow', { tag: '@responsive' }, async ({
  page,
}) => {
  await signInConnections(page);
  const cases = [
    { id: 'air-layout', name: 'Air layout', provider: 'air_quality/open_meteo', fixture: 'airquality' },
    { id: 'alerts-layout', name: 'Alerts layout', provider: 'alerts/met_office', fixture: 'alerts' },
    { id: 'fuel-layout', name: 'Fuel layout', provider: 'fuel_prices/fuel_finder', fixture: 'fuel' },
  ] as const;
  for (const entry of cases) {
    const resource = JSON.parse(
      readFileSync(resolve(process.cwd(), `src/__tests__/fixtures/integrations/${entry.fixture}.json`), 'utf8')
    ) as Record<string, unknown>;
    const instance = {
      id: entry.id, name: entry.name, provider_key: entry.provider, revision: 1, etag: '"synthetic-1"',
      enabled: true, status: 'ready', postcode: '', credential_slots: [], runs: [],
      credential_configured: false, resources: [{ ...resource, instance_id: entry.id }],
      schedule: null, last_error: null, updated_at: '2026-10-29T14:05:00Z',
    };
    await page.route(`**/api/integrations/instances/${entry.id}`, async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: instance, error: null }),
      });
    });
  }
  for (const width of [320, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    for (const entry of cases) {
      await page.goto(`/integrations/${entry.id}`);
      await expect(page.getByRole('heading', { name: entry.name, exact: true })).toBeVisible();
      const summary = page.locator('.integration-summary');
      await expect(summary).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      expect(await summary.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
    }
  }
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/integrations/alerts-layout');
  await expect(page.getByText('1 active warning', { exact: true }).first()).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Strong winds may cause disruption on Thursday' })).toBeVisible();
  await page.goto('/integrations/air-layout');
  await expect(page.getByText('European AQI · Fair', { exact: true })).toBeVisible();
  await expect(page.getByText(/Europe\/London/)).toBeVisible();
  await page.goto('/integrations/fuel-layout');
  await expect(page.getByRole('heading', { name: 'Shell Abbeydale' })).toBeVisible();
  await expect(page.getByText('Lowest', { exact: true })).toBeVisible();
});

test('weather details retain five-day mobile pages and desktop scrolling', { tag: '@responsive' }, async ({ page }, testInfo) => {
  await signInConnections(page);
  await ui.integrations.setup(page, 'Weather', 'Open-Meteo');
  await expect(page.getByRole('textbox', { name: 'API key / token' })).toHaveCount(0);
  await page.getByRole('textbox', { name: 'Town or postcode' }).fill('Bristol');
  await page.getByRole('button', { name: 'Find location' }).click();
  await page.getByRole('combobox', { name: 'Choose your location' }).selectOption({ label: 'Bristol' });
  await page.getByRole('button', { name: 'Save integration', exact: true }).click();
  await page.getByRole('link', { name: 'Open Open-Meteo integration', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Weather', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: '15-day forecast' })).toBeVisible();
  const days = page.getByRole('region', { name: 'Daily forecast' });
  await days.locator('.weather-day-card').nth(1).click();
  await expect(page.getByRole('heading', { name: /Selected day · / })).toBeVisible();
  await expect(page.locator('.weather-day-summary')).toBeVisible();
  await expect(page.locator('.weather-hour').first()).toBeVisible();
  await page.locator('.weather-hour').first().click();
  await expect(page.locator('.weather-hour-detail h3')).toBeVisible();
  await page.locator('.weather-hour-detail').getByRole('button', { name: 'Hide', exact: true }).click();
  await expect(page.locator('.weather-hour-detail')).toHaveCount(0);
  await page.locator('.weather-hour').first().click();
  await expect(page.locator('.weather-hour-detail h3')).toBeVisible();
  await page.getByRole('button', { name: 'Next day', exact: true }).click();
  await expect(page.locator('.weather-hour-detail')).toHaveCount(0);
  await expect(page.getByRole('heading', { name: /Selected day · / })).toBeVisible();
  await page.getByRole('button', { name: 'Previous day', exact: true }).click();
  await expect(page.getByRole('heading', { name: /Selected day · / })).toBeVisible();
  await page.getByRole('button', { name: 'Previous day', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Selected day · Today' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Today', exact: true })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Previous day', exact: true })).toBeDisabled();
  await page.getByRole('button', { name: 'Next day', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Today', exact: true })).toBeEnabled();
  await page.getByRole('button', { name: 'Next day', exact: true }).click();
  await page.getByRole('button', { name: 'Today', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Selected day · Today' })).toBeVisible();
  await page.getByRole('button', { name: 'Next 24 hours', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Next 24 hours' })).toBeVisible();
  for (const width of [320, 375, 768, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    const days = page.getByRole('region', { name: 'Daily forecast' });
    await expect(days.locator('.weather-day-card:visible')).toHaveCount(5);
    await page.getByRole('button', { name: 'Next', exact: true }).focus();
    await page.keyboard.press('Enter');
    await expect(page.getByText('Days 6–10 of 15', { exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Previous', exact: true }).click();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy();
    await page.screenshot({ path: testInfo.outputPath(`weather-${width}.png`), fullPage: true });
  }
});

for (const provider of ['met_office', 'weatherapi'])
  test(`weather ${provider} setup offers a provider key link`, async ({ page }) => {
    await signInConnections(page);
    await ui.integrations.setup(
      page,
      'Weather',
      provider === 'met_office' ? 'Met Office (UK)' : 'WeatherAPI.com'
    );
    await expect(page.getByRole('heading', { name: 'Provider credentials' })).toBeVisible();
    await expect(page.getByRole('textbox', { name: 'API key / token' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Get credentials' })).toHaveAttribute(
      'href',
      provider === 'met_office'
        ? 'https://datahub.metoffice.gov.uk/docs/getting-started'
        : 'https://www.weatherapi.com/signup.aspx'
    );
  });

/**
 * Wireless observation is an integration like any other: added on demand, enablable, removable.
 *
 * This is the behaviour the feature did not have when it was device-backed — it appeared by itself
 * and could only be hidden. The assertions are deliberately about the operator's actions rather than
 * about internal state, because "always added and always on" is exactly what went wrong.
 */
test('wireless observation is added, disabled and removed like any other integration', async ({
  page,
}) => {
  await signInConnections(page);

  // Absent until added: nothing here is on the page by default. `setup` opens the dialog itself.
  await ui.integrations.setup(page, 'Wireless observation', 'Enrolled sensors');
  // The entry is labelled by the instance name, which defaults to the provider name, and it leads
  // straight to the radar rather than to a summary of it.
  const entry = page.getByRole('link', { name: 'Open Enrolled sensors radar', exact: true });
  await expect(entry).toBeVisible();

  // One click, not two: the board entry IS the way into the radar.
  await entry.click();
  await expect(page).toHaveURL(/\/wireless$/);
  await expect(page.getByRole('heading', { name: 'Wireless observation', exact: true })).toBeVisible();

  // With a real instance behind it, the radar's link names that instance rather than falling back
  // to the catalog.
  await expect(
    page.getByRole('link', { name: 'Integration settings', exact: true })
  ).toHaveAttribute('href', /\/integrations\/.+#setup$/);

  // The radar links back to the integration, so its controls are always one step away. It lands on
  // Setup, because turning observation on and off is what that link is for.
  await page.getByRole('link', { name: 'Integration settings', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Enrolled sensors', exact: true })).toBeVisible();
  await expect(page.getByRole('switch', { name: 'Observing', exact: true })).toBeChecked();
  await expect(page.getByRole('button', { name: 'Refresh', exact: true })).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Configure operations' })).toHaveCount(0);

  // Results is the live census and still points at the radar.
  await page.getByRole('link', { name: 'Results', exact: true }).click();
  await expect(page.getByRole('link', { name: 'Open the radar' })).toBeVisible();
  // The count and its unit are one string; Vue condensed the whitespace and rendered "1device".
  await expect(page.getByText(/1 device in range/)).toBeVisible();

  // Disabling is real state, not a hidden view. The control lives in the settings section, and the
  // address and schedule controls must be absent rather than present-and-failing.
  await page.getByRole('link', { name: 'Setup', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Change address', exact: true })).toHaveCount(0);
  await expect(page.getByText('Automatic refresh', { exact: true })).toHaveCount(0);
  await expect(page.getByRole('switch', { name: 'Observing', exact: true })).toBeChecked();
  await page.getByRole('switch', { name: 'Observing', exact: true }).click();
  await expect(page.getByRole('switch', { name: 'Observing', exact: true })).not.toBeChecked();

  // Removing is a delete, and the integration is gone from the board.
  await page.getByRole('button', { name: 'Remove integration', exact: true }).click();
  await page.goto('/integrations');
  await expect(entry).toHaveCount(0);
});

test('the board keeps the integration page reachable when the entry leads elsewhere', async ({ page }) => {
  await signInConnections(page);
  await ui.integrations.setup(page, 'Wireless observation', 'Enrolled sensors');

  // The entry itself opens the radar, so the settings action is what keeps the integration page
  // from becoming unreachable from the board.
  const settings = page.getByRole('link', { name: 'Open Enrolled sensors settings', exact: true });
  await expect(settings).toBeVisible();
  await settings.click();
  await expect(page.getByRole('heading', { name: 'Enrolled sensors', exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Results', exact: true })).toBeVisible();
});

/**
 * A local provider has no definition document, and asking for one used to say it did not exist.
 *
 * The page decided this from the catalog, and `provider?.origin !== 'local'` is true when the
 * catalog has not loaded — so opening the integration any way that skipped the catalog (a Home card,
 * a bookmark, or after disabling) requested a definition that cannot exist. The operator saw
 * "Provider not found" on a working integration until an unrelated reload happened to fetch the
 * catalog. The instance's own `continuous` flag now answers it without the catalog at all.
 */
test('a local provider never reports its missing definition as an error', async ({ page }) => {
  await signInConnections(page);
  await ui.integrations.setup(page, 'Wireless observation', 'Enrolled sensors');

  // Take the board entry's settings link, which is a direct deep link to this instance.
  const settings = page.getByRole('link', { name: 'Open Enrolled sensors settings', exact: true });
  const href = await settings.getAttribute('href');
  expect(href).toMatch(/^\/integrations\/[^/]+$/);

  // A full load of that URL, so the catalog is not warm in the store. This is the condition the bug
  // needed: the page decided "has a document" from a catalog it had never fetched.
  await page.goto(href!);
  await expect(page.getByRole('heading', { name: 'Enrolled sensors', exact: true })).toBeVisible();
  await expect(page.getByText('Provider not found')).toHaveCount(0);
  await expect(page.getByRole('alert')).toHaveCount(0);

  // Disabling is the path that surfaced it: it reloads the instance without reloading the catalog.
  await page.getByRole('link', { name: 'Setup', exact: true }).click();
  await page.getByRole('switch', { name: 'Observing', exact: true }).click();
  await expect(page.getByRole('switch', { name: 'Observing', exact: true })).not.toBeChecked();
  await expect(page.getByText('Provider not found')).toHaveCount(0);
  await expect(page.getByRole('alert')).toHaveCount(0);
  // The pane still renders its own copy, so "no error" is not "a blank page".
  await expect(page.getByText(/Reads every enrolled sensor directly/)).toBeVisible();
});
