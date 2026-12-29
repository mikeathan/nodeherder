import AxeBuilder from '@axe-core/playwright';
import {
  test,
  expect,
  signIn,
  waitForContentReady,
  resetMockState,
  HUB_API,
} from './support/fixtures';

const FIRMWARE_PATH = '/settings?section=firmware';
const TEMPERATURE_ID = '0x0000000000000005';
const PRESENCE_ID = '0x0000000000000013';
const SOCKET_ID = '0x0000000000000011';
const LIGHT_ID = '0x0000000000000009';

async function pushFirmware(
  page: import('@playwright/test').Page,
  id: string,
  firmware: Record<string, unknown>,
  availability?: string
) {
  const response = await page.request.post(`${HUB_API}/__test/device/${encodeURIComponent(id)}/update`, {
    data: { data: {}, firmware, ...(availability ? { availability } : {}) },
  });
  expect(response.ok()).toBeTruthy();
}

test.beforeEach(async ({ page }) => {
  await resetMockState(page);
});

test('firmware settings overview, filters and live updates stay honest', async ({ page }) => {
  await signIn(page, FIRMWARE_PATH);
  await waitForContentReady(page);
  await expect(page.getByRole('heading', { level: 2, name: 'Firmware', exact: true })).toBeVisible();

  const summary = page.getByRole('list', { name: 'Firmware summary' });
  await expect(page.locator('.nh-fw-total')).toHaveText('13 Zigbee devices');
  await expect(summary.getByText('updates available')).toContainText('1');
  await expect(summary.getByText('updating or checking')).toContainText('1');
  await expect(summary.getByText('up to date')).toContainText('1');
  await expect(summary.getByText('offline')).toContainText('10');
  await expect(page.getByRole('button', { name: /check all/i })).toHaveCount(0);

  const presence = page.locator(`.nh-fw-row[data-device-id="${PRESENCE_ID}"]`);
  await expect(presence).toContainText('Update available');
  await expect(presence).toContainText('2.3.093 → 2.3.095');
  await expect(presence).toContainText('Last check found an update');
  await expect(presence).toContainText('Fixes battery reporting.');
  const source = presence.getByRole('link', { name: 'https://example.test/firmware/presence-2.3.095.ota' });
  await expect(source).toHaveAttribute('href', 'https://example.test/firmware/presence-2.3.095.ota');
  await expect(source).toHaveAttribute('rel', 'noopener noreferrer nofollow');

  const socket = page.locator(`.nh-fw-row[data-device-id="${SOCKET_ID}"]`);
  await expect(socket).toContainText('Updating');
  await expect(socket).toContainText('42%');
  await expect(socket).toContainText('about 2 min left');
  await expect(socket.getByRole('button', { name: /Check for updates for Test Socket 1/ })).toBeDisabled();

  const temperature = page.locator(`.nh-fw-row[data-device-id="${TEMPERATURE_ID}"]`);
  await expect(temperature).toContainText('Up to date');
  await expect(temperature).toContainText('Last check found no update');

  const offline = page.locator(`.nh-fw-row[data-device-id="${LIGHT_ID}"]`);
  await expect(offline).toContainText('Offline');
  await expect(offline.getByRole('button', { name: /Check for updates for Test Light 4/ })).toBeDisabled();
  await expect(offline).toContainText('offline');

  await page.getByLabel('Filter by firmware status').selectOption({ label: 'Updates available' });
  await expect(page.locator('.nh-fw-row')).toHaveCount(1);
  await expect(page.locator('.nh-fw-count')).toContainText('Showing 1 of 13 devices');

  await page.getByLabel('Filter by firmware status').selectOption({ label: 'All devices' });
  await page.getByRole('searchbox').fill('Test Socket 1');
  await expect(page.locator('.nh-fw-row')).toHaveCount(1);
  await expect(page.locator('.nh-fw-row')).toContainText('Test Socket 1');
  await page.getByRole('searchbox').fill('');

  // A pushed firmware report refreshes the summary without a reload.
  await pushFirmware(page, TEMPERATURE_ID, {
    version: 1,
    otaSupported: true,
    state: 'available',
    installedVersion: '1.0.0',
    latestVersion: '1.1.0',
    reportReceivedAt: new Date().toISOString(),
  });
  await expect(temperature).toContainText('Update available');
  await expect(summary.getByText('updates available')).toContainText('2');
});

test('per-device check posts once with guards and shows the completed result', async ({ page }) => {
  await signIn(page, FIRMWARE_PATH);
  await waitForContentReady(page);

  let release!: () => void;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  let body: unknown;
  let marker: string | undefined;
  let requests = 0;
  await page.route('**/api/zigbee/firmware/check', async (route) => {
    requests += 1;
    body = route.request().postDataJSON();
    marker = route.request().headers()['x-nodeherder-request'];
    await gate;
    await route.continue();
  });

  const presence = page.locator(`.nh-fw-row[data-device-id="${PRESENCE_ID}"]`);
  const check = presence.getByRole('button', { name: /Check for updates for Test Presence Sensor/ });
  await check.click();
  await expect(check).toBeDisabled();
  await expect(check).toContainText('Checking…');
  await expect.poll(() => body).toEqual({ deviceId: PRESENCE_ID });
  expect(marker).toBe('1');
  expect(requests).toBe(1);

  release();
  await expect(presence).toContainText('Last check found an update');
  await expect(presence).toContainText('Checked');
  await expect(check).toContainText('Check for updates');
  await expect(check).toBeEnabled();
  await page.unroute('**/api/zigbee/firmware/check');
});

test('device page shows read-only firmware details and safe untrusted check text', async ({ page }) => {
  await signIn(page, `/devicepage/${PRESENCE_ID}`);
  await waitForContentReady(page);
  await page.getByRole('tab', { name: 'About', exact: true }).click();
  const firmware = page.locator('.nh-dev-firmware');
  await expect(firmware).toContainText('Update available');
  await expect(firmware).toContainText('2.3.093 → 2.3.095');
  await expect(firmware).toContainText('Last check found an update');
  await expect(firmware.getByRole('button', { name: /Check for updates/ })).toHaveCount(0);

  await firmware.getByRole('link', { name: 'Open firmware settings' }).click();
  await expect(page).toHaveURL(/\/settings\?section=firmware$/);
  await expect(page.getByRole('heading', { level: 2, name: 'Firmware', exact: true })).toBeVisible();

  // Untrusted release notes render as plain text and unsafe sources never become links.
  await pushFirmware(page, PRESENCE_ID, {
    version: 1,
    otaSupported: true,
    state: 'unknown',
    reportReceivedAt: new Date().toISOString(),
    check: {
      status: 'idle',
      checkedAt: new Date().toISOString(),
      updateAvailable: true,
      source: 'javascript:alert(1)',
      releaseNotes: '<img src=x onerror="window.__xss=1"> plain note',
    },
  });
  const presence = page.locator(`.nh-fw-row[data-device-id="${PRESENCE_ID}"]`);
  await expect(presence).toContainText('<img src=x onerror="window.__xss=1"> plain note');
  await expect(presence.locator('img')).toHaveCount(0);
  await expect(presence.getByRole('link', { name: /javascript:/i })).toHaveCount(0);
  await expect(presence.locator('code', { hasText: 'javascript:alert(1)' })).toBeVisible();
  expect(await page.evaluate(() => (window as unknown as { __xss?: number }).__xss)).toBeUndefined();
});

test('firmware section is accessible and fits a narrow phone', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 720 });
  await signIn(page, FIRMWARE_PATH);
  await waitForContentReady(page);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)).toBe(true);

  await page.getByRole('searchbox').focus();
  await page.keyboard.press('Tab');
  await expect(page.getByLabel('Filter by firmware status')).toBeFocused();
  await page.keyboard.press('Tab');
  const focusVisible = await page.evaluate(() => {
    const el = document.activeElement as HTMLElement | null;
    if (!el) return false;
    const style = getComputedStyle(el);
    return style.outlineStyle !== 'none' && style.outlineWidth !== '0px';
  });
  expect(focusVisible).toBe(true);

  const results = await new AxeBuilder({ page }).include('.nh-settings-body').analyze();
  expect(results.violations.filter((violation) => ['serious', 'critical'].includes(violation.impact ?? ''))).toEqual([]);
});

test('install and abort firmware updates require confirmation and follow reported progress', { tag: '@responsive' }, async ({ page }) => {
  await signIn(page, FIRMWARE_PATH);
  await waitForContentReady(page);
  const presence = page.locator(`.nh-fw-row[data-device-id="${PRESENCE_ID}"]`);
  const install = presence.getByRole('button', { name: /Install update for Test Presence Sensor/ });
  await expect(install).toBeVisible();

  // Cancelling the confirmation sends nothing and keeps the row unchanged.
  await install.click();
  const installDialog = page.getByRole('dialog', { name: 'Install firmware update?' });
  await expect(installDialog).toBeVisible();
  await expect(installDialog).toContainText('2.3.093');
  await expect(installDialog).toContainText('2.3.095');
  await expect(installDialog).toContainText('10–100 minutes');
  await installDialog.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(installDialog).toHaveCount(0);
  await expect(install).toBeEnabled();

  // Confirming moves through updating/progress and exposes Abort update.
  await install.click();
  await page.getByRole('dialog', { name: 'Install firmware update?' }).getByRole('button', { name: 'Install update', exact: true }).click();
  await expect(presence).toContainText('Updating');
  const abort = presence.getByRole('button', { name: /Abort update for Test Presence Sensor/ });
  await expect(abort).toBeVisible();
  await expect(presence.locator('progress')).toBeVisible();

  await abort.click();
  const abortDialog = page.getByRole('dialog', { name: 'Abort firmware update?' });
  await expect(abortDialog).toBeVisible();
  await abortDialog.getByRole('button', { name: 'Abort update', exact: true }).click();
  await expect(presence).toContainText('Update available');
  await expect(install).toBeVisible();
  await expect(abort).toHaveCount(0);
});

test('battery-powered install confirmation states the power requirement', async ({ page }) => {
  await signIn(page, FIRMWARE_PATH);
  await waitForContentReady(page);
  await pushFirmware(page, TEMPERATURE_ID, {
    version: 1,
    otaSupported: true,
    state: 'available',
    installedVersion: '1.0.0',
    latestVersion: '1.1.0',
    reportReceivedAt: new Date().toISOString(),
  });
  const temperature = page.locator(`.nh-fw-row[data-device-id="${TEMPERATURE_ID}"]`);
  const install = temperature.getByRole('button', { name: /Install update for Test Temperature Sensor/ });
  await expect(install).toBeEnabled();
  await install.click();
  const dialog = page.getByRole('dialog', { name: 'Install firmware update?' });
  await expect(dialog).toContainText('Battery-powered device');
  await expect(dialog).toContainText('70%');
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
});
