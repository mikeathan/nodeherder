import { test, expect, signIn, waitForContentReady } from './support/fixtures';
import type { Locator } from '@playwright/test';
import { MOCK } from './support/mock';
import { expectColorToken, expectContrast, expectDarkSurface, expectFlatSurface } from './support/contrast';

/** Asserts the visible status chip contributes once to the card link's accessible name. */
async function expectHiddenStatusChip(card: Locator): Promise<void> {
  await expect(card.locator('.nh-dcard-head .nh-chip')).toHaveCount(1);
}

// Spec 072: the mobile All devices lens starts compact; filters expand on demand.
test('All devices keeps filters collapsed until requested and shows one compact toolbar', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page, '/groupdashboard?lens=devices');

  const toolbar = page.locator('.nh-lens-toolbar');
  const toggle = page.locator('.nh-filter-toggle');
  await expect(toggle).toBeVisible();
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(page.locator('#nh-device-filters')).toBeHidden();
  await expect(page.getByRole('search')).toBeVisible();
  await expect(page.getByRole('search').getByRole('searchbox')).toBeVisible();
  await expect(page.locator('.nh-dcards .nh-dcard').first()).toBeVisible();

  await expect(toolbar.getByRole('button', { name: 'Device groups', exact: true })).toHaveCount(0);
  await expect(toolbar.getByRole('button', { name: 'Add ESPHome device' })).toHaveCount(0);
  await expect(toolbar.getByRole('button', { name: 'Manage ESPHome' })).toHaveCount(0);
  await expect(toolbar.getByRole('button', { name: 'Mesh map' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: /New section|Edit layout|Add cards to Home/ })).toHaveCount(0);
  const layout = toolbar.getByRole('group', { name: 'Device layout' });
  await expect(layout.getByRole('button')).toHaveCount(2);
  await expect(layout.getByRole('button', { name: 'Cards', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(layout.getByRole('button', { name: 'Table', exact: true })).toHaveAttribute('aria-pressed', 'false');

  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await expect(page.locator('#nh-device-filters')).toBeVisible();
  await expect(page.getByRole('combobox', { name: 'Status' })).toBeVisible();
  await expect(page.locator('#nh-device-filters').getByRole('button', { name: 'Manage device groups' })).toBeVisible();

  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(page.locator('#nh-device-filters')).toBeHidden();
});

test('mobile deep links with active filters open the panel', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page, '/groupdashboard?lens=devices&status=offline');
  await expect(page.locator('.nh-filter-toggle')).toHaveAttribute('aria-expanded', 'true');
  await expect(page.locator('.nh-filter-toggle .nh-filter-count-badge')).toHaveText('1');
  await expect(page.getByRole('combobox', { name: 'Status' }).locator('option:checked')).toHaveText('Offline');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test('toolbar search updates results and keeps the filter summary when collapsed', async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices');
  const toolbar = page.locator('.nh-lens-toolbar');
  const search = toolbar.getByRole('searchbox', { name: 'Search devices' });
  await search.fill('smoke');
  await expect(page).toHaveURL(/q=smoke/);
  await expect(page.locator('.nh-dcard')).toHaveCount(1);
  await expect(page.locator('.nh-dcard')).toContainText(MOCK.smokeAlarm.name);
  await expect(toolbar.locator('.nh-filter-count-badge')).toHaveText('1');
  await expect(toolbar.locator('.nh-filter-count')).toContainText('1 of 13');
  await expect(page.locator('#nh-device-filters')).toBeHidden();

  await search.fill('');
  await expect(page).not.toHaveURL(/q=/);
  await toolbar.locator('.nh-filter-toggle').click();
  await page.getByRole('combobox', { name: 'Status' }).selectOption({ label: 'Offline' });
  await expect(page).toHaveURL(/status=offline/);
  await toolbar.locator('.nh-filter-toggle').click();
  await expect(page.locator('#nh-device-filters')).toBeHidden();
  await expect(toolbar.locator('.nh-filter-count-badge')).toHaveText('1');
  await expect(toolbar.locator('.nh-filter-count')).toContainText('of 13');
});

test('long search query keeps the toolbar inside a phone viewport', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const longQuery = 'very-long-device-name-'.repeat(12);
  await signIn(page, `/groupdashboard?lens=devices&q=${encodeURIComponent(longQuery)}`);
  await expect(page.locator('.nh-lens-toolbar .nh-filter-count-badge')).toHaveText('1');
  await page.locator('.nh-filter-toggle').click();
  for (const width of [390, 360]) {
    await page.setViewportSize({ width, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  }
});

test('device toolbar filters and view switch are keyboard operable', { tag: '@responsive' }, async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices');
  const toggle = page.locator('.nh-filter-toggle');
  await toggle.focus();
  await expect(toggle).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await expect(page.locator('#nh-device-filters')).toBeVisible();
  await page.keyboard.press('Space');
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(page.locator('#nh-device-filters')).toBeHidden();

  const table = page.getByRole('group', { name: 'Device layout' }).getByRole('button', { name: 'Table', exact: true });
  await table.focus();
  await expect(table).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/layout=table/);
  await expect(table).toHaveAttribute('aria-pressed', 'true');
});

test('table header and row column counts match', async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices&layout=table');
  const table = page.locator('.nh-table');
  await expect(table).toBeVisible();
  const headerCount = await table.locator('thead tr th').count();
  const rowSpan = await table
    .locator('tbody tr')
    .first()
    .locator('td')
    .evaluateAll((cells) => cells.reduce((total, cell) => total + (cell as HTMLTableCellElement).colSpan, 0));
  expect(rowSpan).toBe(headerCount);
  await expect(table.locator('tbody tr').first().locator('td[colspan="2"]')).toHaveCount(1);
});

// Spec 111/112: a restored device past the restore grace is Not reporting, not
// Unknown or Offline; its flat card keeps values visible, labels them last-known,
// and shows the status chip without a gradient wash.
test('restored unknown device becomes not reporting with last-known values', { tag: '@responsive' }, async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const state = await response.json();
    const device = state.devices.find((d: { id: string }) => d.id === MOCK.livingRoomLight.id);
    device.availability = 'unknown';
    device.last_seen = new Date(Date.now() - 30 * 60 * 1000).toISOString();
    device.exposes.brightness.data = 184;
    await route.fulfill({ status: 200, contentType: 'application/json', json: state });
  });
  await signIn(page, '/groupdashboard?lens=devices');
  const card = page.locator(`.nh-dcard[data-device="${MOCK.livingRoomLight.id}"]`);
  const icon = card.locator('.nh-dcard-ic');
  const chip = card.locator('.nh-dcard-head .nh-chip');
  await expect(card).toBeVisible();
  await expect(card).toHaveClass(/is-not-reporting/);
  await expect(card).toHaveAttribute('data-presentation', 'not-reporting');
  await expect(card).toHaveAttribute('data-tone', 'warn');
  await expectFlatSurface(card);
  await expect(card.getByText('Not reporting', { exact: true })).toBeVisible();
  await expect(card.locator('.nh-dcard-head')).toHaveAccessibleName(/^Open device page: Test Light 4.*Not reporting/);
  await expectHiddenStatusChip(card);
  await expect(chip).toBeVisible();
  await expect(chip).toContainText('Not reporting');
  await expect(card).toContainText(/72\s*%/);
  await expectColorToken(icon, '--nh-warn-strong');
  await expectColorToken(chip.locator('.nh-ic'), '--nh-warn-strong');
  await expectContrast(icon, icon, 3, card);
  await expectContrast(chip, chip, 4.5, card);
  await expectContrast(chip.locator('.nh-ic'), chip, 3, card);
  await expect(card).toContainText('Last known');
  await expect(card).not.toContainText('Updated');
  // Values stay visible for not-reporting (restored) devices — no offline overlay.
  await expect(card).not.toContainText('Offline');
  await expect(card).not.toContainText('No live values');

  await page.goto('/groupdashboard?lens=devices&status=not-reporting');
  await waitForContentReady(page);
  await expect(page.getByRole('combobox', { name: 'Status' }).locator('option:checked')).toHaveText('Not reporting');
  await expect(card).toBeVisible();
  await page.goto('/groupdashboard?lens=devices&status=offline');
  await waitForContentReady(page);
  await expect(page.getByRole('combobox', { name: 'Status' }).locator('option:checked')).toHaveText('Offline');
  await expect(page.locator('.nh-dcard').first()).toBeVisible();
  await expect(card).toHaveCount(0);
});

test('starting device card uses the neutral state cue', { tag: '@responsive' }, async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const state = await response.json();
    const device = state.devices.find((d: { id: string }) => d.id === MOCK.livingRoomLight.id);
    device.availability = 'unknown';
    device.last_seen = new Date().toISOString();
    device.exposes.brightness.data = 184;
    await route.fulfill({ response, json: state });
  });
  await signIn(page, '/groupdashboard?lens=devices');
  const card = page.locator(`.nh-dcard[data-device="${MOCK.livingRoomLight.id}"]`);
  const icon = card.locator('.nh-dcard-ic');
  const chip = card.locator('.nh-dcard-head .nh-chip');
  await expect(card).toHaveClass(/is-starting/);
  await expect(card).toHaveAttribute('data-presentation', 'starting');
  await expect(card).toHaveAttribute('data-tone', 'muted');
  await expect(card.locator('.nh-dcard-head')).toHaveAccessibleName(/^Open device page: Test Light 4.*Starting/);
  await expectHiddenStatusChip(card);
  await expect(chip).toContainText('Starting');
  await expect(card).toContainText(/72\s*%/);
  await expect(card).toContainText('Last known');
  await expect(card).not.toContainText('Updated');
  await expectFlatSurface(card);
  await expectColorToken(icon, '--nh-text-muted');
  await expectColorToken(chip.locator('.nh-ic'), '--nh-text-muted');
  await expectContrast(icon, icon, 3, card);
  await expectContrast(chip.locator('.nh-ic'), chip, 3, card);
  await page.setViewportSize({ width: 360, height: 900 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await card.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
  await expect(chip).toBeVisible();
});

test('offline device card keeps the red state cue and overlay', { tag: '@responsive' }, async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const state = await response.json();
    const device = state.devices.find((d: { id: string }) => d.id === MOCK.livingRoomLight.id);
    device.availability = 'offline';
    device.last_seen = new Date(Date.now() - 13 * 60 * 1000).toISOString();
    await route.fulfill({ response, json: state });
  });
  await signIn(page, '/groupdashboard?lens=devices');
  const card = page.locator(`.nh-dcard[data-device="${MOCK.livingRoomLight.id}"]`);
  const icon = card.locator('.nh-dcard-ic');
  const chip = card.locator('.nh-dcard-head .nh-chip');
  await expect(card).toHaveClass(/is-offline/);
  await expect(card).toHaveAttribute('data-presentation', 'offline');
  await expect(card).toHaveAttribute('data-tone', 'danger');
  await expect(card.locator('.nh-dcard-head')).toHaveAccessibleName(/^Open device page: Test Light 4.*Offline/);
  await expectHiddenStatusChip(card);
  await expect(chip).toContainText('Offline');
  await expect(card.locator('.nh-overlay')).toContainText('Offline');
  await expectFlatSurface(card);
  await expectColorToken(icon, '--nh-danger-strong');
  await expectColorToken(chip.locator('.nh-ic'), '--nh-danger-strong');
  await expectColorToken(card.locator('.nh-overlay .nh-ic'), '--nh-danger-strong');
  await expectContrast(icon, icon, 3, card);
  await expectContrast(card.locator('.nh-overlay .nh-ic'), card.locator('.nh-overlay'), 3, card);
  await expectContrast(chip.locator('.nh-ic'), chip, 3, card);
  await page.setViewportSize({ width: 360, height: 900 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await card.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
  await expect(chip).toBeVisible();
});

test('not-reporting card keeps a normal device name readable beside the status chip', { tag: '@responsive' }, async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const state = await response.json();
    const device = state.devices.find((d: { id: string }) => d.id === MOCK.livingRoomLight.id);
    device.friendly_name = 'Attic smoke alarm';
    device.availability = 'unknown';
    device.last_seen = new Date(Date.now() - 2 * 60 * 60 * 1000).toISOString();
    await route.fulfill({ response, json: state });
  });
  await signIn(page, '/groupdashboard?lens=devices');
  const card = page.locator(`.nh-dcard[data-device="${MOCK.livingRoomLight.id}"]`);
  const name = card.locator('.nh-dcard-t b');
  const chip = card.locator('.nh-dcard-head .nh-chip');
  await expect(name).toHaveText('Attic smoke alarm');
  await expect(chip).toContainText('Not reporting');
  expect(await name.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
  const nameBox = await name.boundingBox();
  const chipBox = await chip.boundingBox();
  expect(nameBox && chipBox).toBeTruthy();
  if (nameBox && chipBox) {
    expect(nameBox.width).toBeGreaterThan(chipBox.width);
    const overlaps =
      nameBox.x < chipBox.x + chipBox.width &&
      nameBox.x + nameBox.width > chipBox.x &&
      nameBox.y < chipBox.y + chipBox.height &&
      nameBox.y + nameBox.height > chipBox.y;
    expect(overlaps).toBe(false);
  }
});

test('long device names keep the not-reporting card header stable', { tag: '@responsive' }, async ({ page }) => {
  const longName = 'Test Light with an unusually long living room ceiling name';
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const state = await response.json();
    const device = state.devices.find((d: { id: string }) => d.id === MOCK.livingRoomLight.id);
    device.friendly_name = longName;
    device.availability = 'unknown';
    device.last_seen = new Date(Date.now() - 30 * 60 * 1000).toISOString();
    await route.fulfill({ response, json: state });
  });
  await signIn(page, '/groupdashboard?lens=devices');
  const card = page.locator(`.nh-dcard[data-device="${MOCK.livingRoomLight.id}"]`);
  const name = card.locator('.nh-dcard-t b');
  const icon = card.locator('.nh-dcard-ic');
  const chip = card.locator('.nh-dcard-head .nh-chip');
  await expect(card.locator('.nh-dcard-head')).toHaveAttribute('title', longName);
  await expect(card.locator('.nh-dcard-head')).toHaveAccessibleName(
    new RegExp(`^Open device page: ${longName}.*Not reporting`)
  );
  await expect(name).toHaveCSS('text-overflow', 'ellipsis');
  await expect(name).toHaveCSS('white-space', 'nowrap');
  await expectHiddenStatusChip(card);
  await expect(chip).toContainText('Not reporting');
  await expect(card).toHaveAttribute('data-tone', 'warn');
  await expectColorToken(icon, '--nh-warn-strong');
  await expectColorToken(chip.locator('.nh-ic'), '--nh-warn-strong');
  await expectContrast(icon, icon, 3, card);
  expect(await card.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);

  for (const width of [360, 390, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
    expect(await card.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
    expect(await card.locator('.nh-dcard-head').evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
    await expect(name).toBeVisible();
    await expect(chip).toBeVisible();
    await expectColorToken(icon, '--nh-warn-strong');
    const nameBox = await name.boundingBox();
    const chipBox = await chip.boundingBox();
    expect(nameBox && chipBox).toBeTruthy();
    if (nameBox && chipBox) {
      expect(nameBox.width).toBeGreaterThan(chipBox.width);
      const overlaps =
        nameBox.x < chipBox.x + chipBox.width &&
        nameBox.x + nameBox.width > chipBox.x &&
        nameBox.y < chipBox.y + chipBox.height &&
        nameBox.y + nameBox.height > chipBox.y;
      expect(overlaps).toBe(false);
    }
  }
});

test('unknown restore without a timestamp does not show values', async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const state = await response.json();
    const device = state.devices.find((d: { id: string }) => d.id === MOCK.livingRoomLight.id);
    device.availability = 'unknown';
    device.last_seen = '';
    await route.fulfill({ status: 200, contentType: 'application/json', json: state });
  });
  await signIn(page, '/groupdashboard?lens=devices');
  const card = page.locator(`.nh-dcard[data-device="${MOCK.livingRoomLight.id}"]`);
  const icon = card.locator('.nh-dcard-ic');
  await expect(card).toHaveAttribute('data-presentation', 'unknown');
  await expect(card).toHaveAttribute('data-tone', 'muted');
  await expectFlatSurface(card);
  await expect(card.getByText('Unknown', { exact: true })).toBeVisible();
  await expect(card.locator('.nh-dcard-head')).toHaveAccessibleName(/^Open device page: Test Light 4.*Unknown/);
  await expect(card).toContainText('No live values');
  await expect(card.locator('.nh-dcard-rows')).toHaveCount(0);
  await expectHiddenStatusChip(card);
  await expectColorToken(icon, '--nh-text-muted');
  await expectColorToken(card.locator('.nh-dcard-head .nh-chip .nh-ic'), '--nh-text-muted');
  await expectContrast(icon, icon, 3, card);
  await page.setViewportSize({ width: 360, height: 900 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await card.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
  await expect(card.locator('.nh-dcard-head .nh-chip')).toBeVisible();
});

test('disabled device card keeps the existing overlay and status cue', { tag: '@responsive' }, async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const state = await response.json();
    const overrides = state.config.hub.devices.overrides ?? (state.config.hub.devices.overrides = {});
    overrides[MOCK.livingRoomLight.id] = { ...(overrides[MOCK.livingRoomLight.id] ?? {}), id: MOCK.livingRoomLight.id, disabled: true };
    await route.fulfill({ response, json: state });
  });
  await signIn(page, '/groupdashboard?lens=devices');
  const card = page.locator(`.nh-dcard[data-device="${MOCK.livingRoomLight.id}"]`);
  await expect(card).toHaveClass(/is-disabled/);
  await expect(card).toHaveAttribute('data-presentation', 'disabled');
  await expect(card).toHaveAttribute('data-tone', 'muted');
  await expect(card.locator('.nh-dcard-head')).toHaveAccessibleName(/^Open device page: Test Light 4.*Disabled/);
  await expectHiddenStatusChip(card);
  await expect(card.locator('.nh-dcard-head .nh-chip')).toContainText('Disabled');
  await expect(card.locator('.nh-overlay')).toContainText('Disabled in device settings');
  await expect(card.locator('.nh-dcard-rows')).toHaveCount(0);
  await expectFlatSurface(card);
  await expectColorToken(card.locator('.nh-dcard-head .nh-chip .nh-ic'), '--nh-text-muted');
  await expectContrast(card.locator('.nh-dcard-head .nh-chip'), card.locator('.nh-dcard-head .nh-chip'), 4.5, card);
  await expectContrast(card.locator('.nh-dcard-head .nh-chip .nh-ic'), card.locator('.nh-dcard-head .nh-chip'), 3, card);
  await page.setViewportSize({ width: 360, height: 900 });
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await card.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
  await expect(card.locator('.nh-dcard-head .nh-chip')).toBeVisible();
});

test('card status stays readable in dark mode', async ({ page }) => {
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
    return new Date(Date.now() - 30 * 60 * 1000).toISOString();
  };
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const state = await response.json();
    const device = state.devices.find((d: { id: string }) => d.id === MOCK.livingRoomLight.id);
    device.availability = mode === 'offline' ? 'offline' : 'unknown';
    device.last_seen = lastSeen();
    await route.fulfill({ response, json: state });
  });
  await signIn(page, '/groupdashboard?lens=devices');
  await expect(page.locator('html')).toHaveAttribute('data-mode', 'dark');
  const card = page.locator(`.nh-dcard[data-device="${MOCK.livingRoomLight.id}"]`);
  const iconTokens = {
    'not-reporting': '--nh-warn-strong',
    starting: '--nh-text-muted',
    unknown: '--nh-text-muted',
    offline: '--nh-danger-strong',
  } as const;
  const chipIconTokens = {
    'not-reporting': '--nh-warn-strong',
    starting: '--nh-text-muted',
    unknown: '--nh-text-muted',
    offline: '--nh-danger-strong',
  } as const;
  for (const next of ['not-reporting', 'starting', 'unknown', 'offline'] as const) {
    mode = next;
    if (next !== 'not-reporting') await page.reload();
    await expect(card).toHaveAttribute('data-presentation', next);
    const icon = card.locator('.nh-dcard-ic');
    const chip = card.locator('.nh-dcard-head .nh-chip');
    await expectColorToken(icon, iconTokens[next]);
    await expectColorToken(chip.locator('.nh-ic'), chipIconTokens[next]);
    await expectContrast(icon, icon, 3, card);
    await expectContrast(chip, chip, 4.5, card);
    await expectContrast(chip.locator('.nh-ic'), chip, 3, card);
    await expectDarkSurface(card);
    if (next === 'offline') {
      await expectColorToken(card.locator('.nh-overlay .nh-ic'), '--nh-danger-strong');
      await expectContrast(card.locator('.nh-overlay .nh-ic'), card.locator('.nh-overlay'), 3, card);
    }
  }
});

test('device lens has one Cards/Table view switch and redirects the retired mesh map layout', async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices');
  const layout = page.locator('.nh-lens-toolbar').getByRole('group', { name: 'Device layout' });
  await expect(layout.getByRole('button')).toHaveCount(2);
  await expect(layout.getByRole('button', { name: 'Cards', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('button', { name: 'Table', exact: true }).click();
  await expect(page).toHaveURL(/layout=table/);
  await expect(page.locator('.nh-table')).toBeVisible();
  await page.reload();
  await expect(page.getByRole('button', { name: 'Table', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('button', { name: 'Cards', exact: true }).click();
  await expect(page).not.toHaveURL(/layout=/);
  await expect(page.locator('.nh-zigbee-map')).toHaveCount(0);

  await page.goto('/groupdashboard?lens=devices&layout=map');
  await expect(page).toHaveURL(/\/settings\?section=zigbee-network$/);
  await expect(page.locator('.nh-zigbee-map')).toBeVisible();
  await expect(page.locator('.nh-settings-body')).toHaveClass(/is-wide/);
});

test('not-reporting devices stay visible in the table layout', async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const state = await response.json();
    const device = state.devices.find((d: { id: string }) => d.id === MOCK.livingRoomLight.id);
    device.availability = 'unknown';
    device.last_seen = new Date(Date.now() - 30 * 60 * 1000).toISOString();
    await route.fulfill({ status: 200, contentType: 'application/json', json: state });
  });
  await signIn(page, '/devicelist');
  const row = page.locator(`tr[data-device="${MOCK.livingRoomLight.id}"]`);
  await expect(row).toContainText('Not reporting');
  await expect(row).toContainText('Last known');
});
