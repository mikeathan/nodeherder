import { test, expect, signIn, resetMockState, HUB_API } from './support/fixtures';
import type { Page } from '@playwright/test';

/** Open the filter fields on a phone. On desktop they are always visible. */
async function revealFilters(page: Page): Promise<void> {
  const disclosure = page.locator('.observation-filters__disclosure');
  await disclosure.waitFor({ state: 'attached' });
  if (await disclosure.isVisible()) await disclosure.click();
}

/*
 * One-proxy wireless viewer: stable-device list, range bands, detail panel and source diagnostics.
 *
 * Rotating advertisers are deliberately collapsed into an anonymous summary, and the old fake
 * polar radar is not part of the page.
 */
test.describe('wireless viewer', () => {
  test.afterEach(async ({ page }) => {
    await page.request.post(`${HUB_API}/__test/reset`).catch(() => undefined);
    await page.request.post(`${HUB_API}/__test/observation`, { data: { enabled: true } }).catch(() => undefined);
  });

  test('turned off observation is explained and links to the fix', async ({ page }) => {
    await signIn(page, '/wireless');
    await expect(page.locator('.observation-groups').getByText('Front door tag')).toBeVisible();

    await page.request.post(`${HUB_API}/__test/observation`, { data: { enabled: false } });
    const notice = page.getByRole('status').filter({ hasText: 'Observation is turned off' });
    await expect(notice).toBeVisible();
    const fix = page.getByRole('link', { name: 'Turn it on in the integration settings', exact: true });
    await expect(fix).toBeVisible();
    await expect(page.getByRole('link', { name: 'Integration settings', exact: true })).toBeVisible();
    await expect(fix).toHaveAttribute('href', /^\/integrations/);
  });

  test('shows stable devices, range bands, source strip and anonymous rotating summary', async ({ page }) => {
    await signIn(page, '/wireless');
    await expect(page.getByRole('heading', { name: 'Wireless observation', exact: true })).toBeVisible();

    const list = page.locator('.observation-groups');
    await expect(list.getByText('Front door tag')).toBeVisible();
    await expect(list.getByText('Hallway tracker')).toBeVisible();
    await expect(list.getByText('Near · < 2 m').first()).toBeVisible();
    await expect(list.getByText('Range unknown')).toBeVisible();

    // Rotating addresses are counted, not listed as separate fake devices.
    await expect(page.locator('.observation-row__tag')).toHaveCount(0);
    await expect(list.getByText(/fp:crowd/)).toHaveCount(0);
    await expect(page.locator('.wireless-viewer__anon summary')).toContainText(
      '15 unidentified advertisers nearby',
    );
    await expect(page.locator('.observation-radar')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Radar', exact: true })).toHaveCount(0);

    // Source health and silent-source notice stay visible without opening a hidden panel.
    await expect(page.locator('.wireless-viewer__source-main').first()).toContainText('Mock hall proxy');
    await expect(page.getByText(/One source is connected but not sending advertisements/)).toBeVisible();

    await expect(page.getByText(/ESPHome rejected the advertisement subscription/).first()).toBeVisible();
    await expect(page.getByText(/Last advertisement:/)).toHaveCount(0);
    await page.getByRole('button', { name: 'Details', exact: true }).first().click();
    await expect(page.locator('.wireless-viewer__source-details').first()).toContainText('Raw advertisements');
    await expect(page.locator('.wireless-viewer__source-details').first()).toContainText('Last advertisement:');
    await expect(page.locator('.wireless-viewer__source-details').first()).toContainText('Path-loss exponent');
  });

  test('anonymous rotating summary expands to friendly vendor/type groups', async ({ page }) => {
    await signIn(page, '/wireless');
    const summary = page.locator('.wireless-viewer__anon summary');
    await expect(summary).toContainText('15 unidentified advertisers nearby');
    await summary.click();
    const groups = page.locator('.wireless-viewer__anon-groups');
    await expect(groups).toContainText('Apple · Audio ×');
    await expect(groups).toContainText('Apple · Phone / tablet ×');
    await expect(page.locator('.wireless-viewer__anon')).toContainText(/not devices/);
  });

  test('selecting a device opens detail as the main page; Back and Escape return to the list', async ({ page }) => {
    await signIn(page, '/wireless');
    const list = page.locator('.observation-groups');
    await expect(list.locator('.observation-row').filter({ hasText: 'Front door tag' })).toContainText(
      '2f234454…ffa6',
    );
    await expect(list.locator('.observation-row').filter({ hasText: 'Hallway tracker' })).toContainText(
      'aa:bb:cc:dd:ee:01',
    );
    await expect(list.locator('.observation-row').filter({ hasText: 'Hallway tracker' })).toContainText(
      'Sports watch',
    );
    await list.getByRole('button', { name: /^Open details for Front door tag, iBeacon / }).click();

    const detailPane = page.locator('.wireless-viewer__detail');
    const detail = detailPane.locator('.observation-focus');
    await expect(detailPane).toBeVisible();
    await expect(detailPane).toBeFocused();
    await expect(detail).toBeVisible();
    await expect(detail.getByRole('heading', { name: 'Front door tag' })).toBeVisible();
    await expect(detail).toContainText('2f234454-cf6d-4a0f-adf2-f4911ba9ffa6');
    await expect(detail).toContainText('Technical ID');
    await expect(detail).toContainText('ibeacon:2f234454-cf6d-4a0f-adf2-f4911ba9ffa6:1:2');
    await expect(detail).toContainText('First seen');
    await expect(detail.getByText(/Single receiver estimates range from signal strength only/)).toBeVisible();
    const gauge = detail.locator('.observation-focus__gauge');
    await expect(gauge).toBeVisible();
    await expect(gauge.locator('.observation-focus__gauge-seg')).toHaveCount(3);
    await expect(gauge.locator('.observation-focus__gauge-band')).toBeVisible();
    await expect(gauge.locator('.observation-focus__gauge-marker')).toBeVisible();
    await expect(detail.locator('.observation-focus__gauge-labels')).toContainText('Near · < 2 m');
    const spark = detail.locator('.observation-focus__spark');
    await expect(spark.locator('svg[aria-label="Recent signal strength"]')).toBeVisible();
    await expect(spark.locator('.observation-focus__spark-line')).toHaveAttribute('d', / C /);
    await expect(spark.locator('.observation-focus__spark-area')).toHaveAttribute('fill', /^url\(#/);
    await expect(spark.locator('.observation-focus__spark-dot')).toBeVisible();
    await expect(spark.locator('.observation-focus__spark-meta')).toContainText('-74 to -62 dBm');
    await expect(detail.locator('.observation-focus__facts')).toContainText('Smoothed');

    // The list, filters and toolbar are hidden while the main-page detail is shown.
    await expect(list).not.toBeVisible();
    await expect(page.locator('.observation-filters')).not.toBeVisible();
    await expect(page.locator('.wireless-viewer__toolbar')).not.toBeVisible();

    await page.keyboard.press('Escape');
    await expect(detailPane).toHaveCount(0);
    await expect(list).toBeVisible();
    await expect(page.locator('.wireless-viewer__list-pane')).toBeFocused();

    await list.getByRole('button', { name: /^Open details for Front door tag, / }).click();
    await page.getByRole('button', { name: 'Back to devices', exact: true }).click();
    await expect(detailPane).toHaveCount(0);
    await expect(list).toBeVisible();
  });

  test('returning from detail preserves list search, sort and filters', async ({ page }) => {
    await resetMockState(page);
    await signIn(page, '/wireless');
    await revealFilters(page);
    await page.getByPlaceholder('Name, address or vendor').fill('Hallway tracker');
    await page.getByLabel('Sort devices').selectOption('name');
    const list = page.locator('.observation-groups');
    await list.getByRole('button', { name: /^Open details for Hallway tracker, Bluetooth address aa:bb:cc:dd:ee:01/ }).click();
    await page.getByRole('button', { name: 'Back to devices', exact: true }).click();
    await expect(page.getByPlaceholder('Name, address or vendor')).toHaveValue('Hallway tracker');
    await expect(page.getByLabel('Sort devices')).toHaveValue('name');
    await expect(list.getByText('Hallway tracker')).toBeVisible();
    await expect(list.getByText('Front door tag')).toHaveCount(0);
  });

  test('unknown range explains why instead of inventing metres', async ({ page }) => {
    await signIn(page, '/wireless');
    const list = page.locator('.observation-groups');
    await list.getByRole('button', { name: /^Open details for Hallway tracker, / }).click();
    const detail = page.locator('.observation-focus');
    await expect(detail.locator('.observation-focus__value')).toHaveText('Range unknown');
    await expect(detail.getByText(/Needs at least 3 fresh readings/)).toBeVisible();
    await expect(detail.getByText(/Single receiver estimates range from signal strength only/)).toBeVisible();
    await expect(detail).toContainText('Appearance');
    await expect(detail).toContainText('Sports watch');
    await expect(detail).toContainText('Services');
    await expect(detail).toContainText('Heart rate · Battery');
  });

  test('filters isolate devices by search, class, range band, status and friendly vendor', async ({ page }) => {
    await resetMockState(page);
    await signIn(page, '/wireless');
    await revealFilters(page);
    const list = page.locator('.observation-groups');

    // Range band filter.
    await page.getByRole('button', { name: 'Near · < 2 m', exact: true }).click();
    await expect(list.getByText('Front door tag')).toBeVisible();
    await expect(list.getByText('Hallway tracker')).toHaveCount(0);

    // Clear all returns everything.
    await page.getByRole('button', { name: 'Clear all filters', exact: true }).click();
    await expect(list.getByText('Hallway tracker')).toBeVisible();

    // Class filter reveals installed only when explicitly selected.
    await page.getByRole('button', { name: /^Installed, / }).click();
    await expect(list.getByText('Office hub')).toBeVisible();
    await page.getByRole('button', { name: 'Any class', exact: true }).click();

    // Friendly vendor names appear instead of raw company hex; multiple values can compose.
    const filters = page.locator('.observation-filters');
    await expect(filters.getByText('Sonos', { exact: true })).toBeVisible();
    await expect(filters.getByText('Sony', { exact: true })).toBeVisible();
    await expect(filters.getByText('0x05A7')).toHaveCount(0);
    const sonos = filters.locator('.observation-filters__option').filter({ hasText: 'Sonos' });
    await sonos.locator('input').check();
    await expect(list.getByText('Living room speaker').first()).toBeVisible();
    await expect(list.getByText('Hallway tracker')).toHaveCount(0);
    await page.getByRole('button', { name: 'Clear all filters', exact: true }).click();

    // Search narrows and clearing restores.
    await page.getByPlaceholder('Name, address or vendor').fill('Front door');
    await expect(list.getByText('Front door tag')).toBeVisible();
    await expect(list.getByText('Hallway tracker')).toHaveCount(0);
    await page.getByRole('button', { name: 'Clear search', exact: true }).click();
    await expect(list.getByText('Hallway tracker')).toBeVisible();

    // Needs triage removes known Front door tag and drops a device once triaged.
    await page.getByRole('button', { name: 'Needs triage', exact: true }).click();
    await expect(list.getByText('Front door tag')).toHaveCount(0);
    const trackerRow = list.locator('.observation-row').filter({ hasText: 'Hallway tracker' });
    await trackerRow.getByRole('button', { name: 'Known', exact: true }).click();
    await expect(list.getByText('Hallway tracker')).toHaveCount(0);
  });

  test('no-match search explains the empty state', async ({ page }) => {
    await signIn(page, '/wireless');
    await page.getByPlaceholder('Name, address or vendor').fill('no-such-device');
    await expect(page.getByText('No devices match “no-such-device”.', { exact: true })).toBeVisible();
  });

  test('installed equipment is hidden by default with a reveal action', async ({ page }) => {
    await signIn(page, '/wireless');
    const list = page.locator('.observation-groups');
    await expect(list.getByText('Office hub')).toHaveCount(0);
    await expect(page.getByText(/1 of 11 devices hidden/)).toBeVisible();
    await page.getByRole('button', { name: 'Show them', exact: true }).click();
    await expect(list.getByText('Office hub')).toBeVisible();
  });

  test('pausing freezes the list and updates can resume', async ({ page }) => {
    await signIn(page, '/wireless');
    await page.getByRole('button', { name: 'Pause updates', exact: true }).click();
    await expect(page.getByRole('button', { name: 'Resume updates', exact: true })).toBeVisible();
    await expect(page.getByText('Frozen', { exact: true })).toBeVisible();
    await expect(page.locator('.observation-row').getByText('Front door tag')).toBeVisible();
    await page.getByRole('button', { name: 'Resume updates', exact: true }).click();
    await expect(page.getByRole('button', { name: 'Pause updates', exact: true })).toBeVisible();
  });

  test('operator label saves from detail and appears in the list', async ({ page }) => {
    await resetMockState(page);
    await signIn(page, '/wireless');
    const list = page.locator('.observation-groups');
    await list.getByRole('button', { name: /^Open details for Hallway tracker, / }).click();
    const detail = page.locator('.observation-focus');
    const label = detail.getByLabel('Operator label');
    await label.fill('Kitchen tracker');
    await detail.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(detail.getByRole('heading', { name: 'Kitchen tracker' })).toBeVisible();
    await detail.getByRole('button', { name: 'Back to devices', exact: true }).click();
    await expect(list.getByText('Kitchen tracker')).toBeVisible();
  });

  test('operator label draft survives observation snapshots while typing', async ({ page, ws }) => {
    await resetMockState(page);
    await signIn(page, '/wireless');
    const list = page.locator('.observation-groups');
    await list.getByRole('button', { name: /^Open details for Hallway tracker, / }).click();
    const detail = page.locator('.observation-focus');
    const label = detail.getByLabel('Operator label');
    await label.fill('Kitchen tracker');
    const before = ws.received.filter((frame) => frame.type === 'observations').length;
    const published = await page.request.post(`${HUB_API}/__test/observations/publish`);
    expect(published.ok()).toBeTruthy();
    await expect
      .poll(() => ws.received.filter((frame) => frame.type === 'observations').length)
      .toBeGreaterThan(before);
    await page.evaluate(
      () => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))),
    );
    await expect(label).toHaveValue('Kitchen tracker');

    await detail.getByRole('button', { name: 'Back to devices', exact: true }).click();
    await list.getByRole('button', { name: /^Open details for Front door tag, / }).click();
    await expect(detail.getByLabel('Operator label')).toHaveValue('Front door tag');
  });

  test('source diagnostics reject a missing bluetooth proxy rather than pretending radar silence', async ({ page }) => {
    await signIn(page, '/wireless');
    await expect(page.getByText(/Connected, but no advertisements received/)).toBeVisible();
    await page.getByRole('button', { name: 'Details', exact: true }).first().click();
    await expect(page.getByText(/Counters are lifetime totals for this hub run and reset on restart/)).toBeVisible();
  });

  test('range calibration saves, updates range bands and resets to defaults', async ({ page }) => {
    await resetMockState(page);
    await signIn(page, '/wireless');
    const editor = page.locator('.wireless-viewer__calibration-editor');
    await editor.getByText('Range calibration', { exact: true }).click();
    const txPower = editor.getByLabel('TX power at 1 m (dBm)');
    const exponent = editor.getByLabel('Path-loss exponent');
    await expect(txPower).toHaveValue('-59');
    await expect(exponent).toHaveValue('2.5');
    await txPower.fill('-45');
    await editor.getByRole('button', { name: 'Save calibration', exact: true }).click();

    const list = page.locator('.observation-groups');
    const tagRow = list.locator('.observation-row').filter({ hasText: 'Front door tag' });
    await expect(tagRow.locator('.observation-row__band')).toHaveText('Far · ≥ 6 m');

    await tagRow.locator('.observation-row__main').click();
    await expect(page.locator('.observation-focus__facts')).toContainText('-45 dBm · n 2.5 · offset 0 dB');
    await page.getByRole('button', { name: 'Back to devices', exact: true }).click();

    const reopened = page.locator('.wireless-viewer__calibration-editor');
    if (!(await reopened.evaluate((element) => element.hasAttribute('open')))) {
      await reopened.getByText('Range calibration', { exact: true }).click();
    }
    await reopened.getByRole('button', { name: 'Reset to defaults', exact: true }).click();
    await expect(tagRow.locator('.observation-row__band')).toHaveText('Near · < 2 m');
    await expect(reopened.getByLabel('TX power at 1 m (dBm)')).toHaveValue('-59');
  });

  test('calibration derivation previews before applying explicitly', async ({ page }) => {
    await resetMockState(page);
    await signIn(page, '/wireless');
    const editor = page.locator('.wireless-viewer__calibration-editor');
    await editor.getByText('Range calibration', { exact: true }).click();
    await editor.locator('.calibration-editor__derive > summary').click();
    await editor.getByLabel('RSSI at 1 m (dBm)').fill('-59');
    await editor.getByLabel('RSSI at second distance (dBm)').fill('-79');
    await editor.getByLabel('Second distance (m)').fill('10');
    await editor.getByRole('button', { name: 'Preview exponent', exact: true }).click();
    await expect(editor.getByText('Preview: n 2', { exact: false })).toBeVisible();
    const exponent = editor.getByLabel('Path-loss exponent');
    await expect(exponent).toHaveValue('2.5');
    await editor.getByRole('button', { name: 'Apply exponent', exact: true }).click();
    await expect(exponent).toHaveValue('2');
  });

  test('Escape while editing the operator label does not close the detail panel', async ({ page }) => {
    await resetMockState(page);
    await signIn(page, '/wireless');
    const list = page.locator('.observation-groups');
    await list.getByRole('button', { name: /^Open details for Hallway tracker, / }).click();
    const detail = page.locator('.observation-focus');
    const label = detail.getByLabel('Operator label');
    await label.fill('Draft name');
    await label.press('Escape');
    await expect(detail).toBeVisible();
    await expect(label).toHaveValue('Draft name');
  });

  test('layout fits at desktop and phone widths in list and detail views without overflow', { tag: '@responsive' }, async ({ page }) => {
    for (const viewport of [
      { width: 1280, height: 800 },
      { width: 390, height: 844 },
    ]) {
      await page.setViewportSize(viewport);
      await signIn(page, '/wireless');
      await revealFilters(page);
      const listOverflow = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      );
      expect(listOverflow, `list horizontal overflow at ${viewport.width}px`).toBeLessThanOrEqual(1);
      await expect(page.locator('.observation-filters')).toBeVisible();

      await page.locator('.observation-row').filter({ hasText: 'Front door tag' }).locator('.observation-row__main').click();
      await expect(page.locator('.wireless-viewer__detail')).toBeVisible();
      await expect(page.locator('.observation-focus__spark-line')).toHaveAttribute('d', / C /);
      await expect(page.locator('.observation-focus__spark-dot')).toBeVisible();
      await expect(page.locator('.observation-focus__gauge-band')).toBeVisible();
      await expect(page.locator('.observation-focus__gauge-marker')).toBeVisible();
      const detailOverflow = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      );
      expect(detailOverflow, `detail horizontal overflow at ${viewport.width}px`).toBeLessThanOrEqual(1);
      await expect(page.getByRole('button', { name: 'Back to devices', exact: true })).toBeVisible();
      await page.getByRole('button', { name: 'Back to devices', exact: true }).click();
      await expect(page.locator('.wireless-viewer__detail')).toHaveCount(0);
      await expect(page.locator('.observation-filters__fields')).toBeVisible();
    }
  });

  test('phone filters open from disclosure and filtering works there too', { tag: '@responsive' }, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await signIn(page, '/wireless');
    await expect(page.getByRole('button', { name: 'Needs triage', exact: true })).toHaveCount(0);
    await revealFilters(page);
    await expect(page.getByRole('button', { name: 'Needs triage', exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Near · < 2 m', exact: true }).click();
    await expect(page.locator('.observation-groups').getByText('Front door tag')).toBeVisible();
  });
});
