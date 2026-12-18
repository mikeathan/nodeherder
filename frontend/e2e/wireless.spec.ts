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

  test('selecting a device opens detail without hiding the list; Escape and All devices clear it', async ({ page }) => {
    await signIn(page, '/wireless');
    const list = page.locator('.observation-groups');
    await list.getByRole('button', { name: /^Isolate Front door tag, / }).click();

    const detail = page.locator('.observation-focus');
    await expect(detail).toBeVisible();
    await expect(detail.getByRole('heading', { name: 'Front door tag' })).toBeVisible();
    await expect(detail.getByText(/Single receiver estimates range from signal strength only/)).toBeVisible();
    await expect(detail.locator('.observation-focus__gauge')).toBeVisible();
    await expect(detail.locator('.observation-focus__facts')).toContainText('Smoothed');
    await expect(list.locator('.observation-row')).toHaveCount(10);

    await page.keyboard.press('Escape');
    await expect(detail).toHaveCount(0);

    await list.getByRole('button', { name: /^Isolate Front door tag, / }).click();
    await page.getByRole('button', { name: '‹ All devices', exact: true }).click();
    await expect(detail).toHaveCount(0);
  });

  test('unknown range explains why instead of inventing metres', async ({ page }) => {
    await signIn(page, '/wireless');
    const list = page.locator('.observation-groups');
    await list.getByRole('button', { name: /^Isolate Hallway tracker, / }).click();
    const detail = page.locator('.observation-focus');
    await expect(detail.locator('.observation-focus__value')).toHaveText('Range unknown');
    await expect(detail.getByText(/Needs at least 3 fresh readings/)).toBeVisible();
    await expect(detail.getByText(/Single receiver estimates range from signal strength only/)).toBeVisible();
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
    await list.getByRole('button', { name: /^Isolate Hallway tracker, / }).click();
    const detail = page.locator('.observation-focus');
    const label = detail.getByLabel('Operator label');
    await label.fill('Kitchen tracker');
    await detail.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(list.getByText('Kitchen tracker')).toBeVisible();
  });

  test('source diagnostics reject a missing bluetooth proxy rather than pretending radar silence', async ({ page }) => {
    await signIn(page, '/wireless');
    await expect(page.getByText(/Connected, but no advertisements received/)).toBeVisible();
    await page.getByRole('button', { name: 'Details', exact: true }).first().click();
    await expect(page.getByText(/Counters are lifetime totals for this hub run and reset on restart/)).toBeVisible();
  });

  test('Escape while editing the operator label does not close the detail panel', async ({ page }) => {
    await resetMockState(page);
    await signIn(page, '/wireless');
    const list = page.locator('.observation-groups');
    await list.getByRole('button', { name: /^Isolate Hallway tracker, / }).click();
    const detail = page.locator('.observation-focus');
    const label = detail.getByLabel('Operator label');
    await label.fill('Draft name');
    await label.press('Escape');
    await expect(detail).toBeVisible();
    await expect(label).toHaveValue('Draft name');
  });

  test('layout fits at desktop and phone widths without overflow', { tag: '@responsive' }, async ({ page }) => {
    for (const viewport of [
      { width: 1280, height: 800 },
      { width: 390, height: 844 },
    ]) {
      await page.setViewportSize(viewport);
      await signIn(page, '/wireless');
      await revealFilters(page);
      const overflow = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      );
      expect(overflow, `horizontal overflow at ${viewport.width}px`).toBeLessThanOrEqual(1);
      await expect(page.locator('.observation-filters')).toBeVisible();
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
