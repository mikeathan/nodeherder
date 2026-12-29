import { test, expect, signIn, waitForContentReady, resetMockState, APP_WS_URL } from './support/fixtures';

const NETWORK_PATH = '/settings?section=zigbee-network';

test.beforeEach(async ({ page }) => {
  await resetMockState(page);
});

test('permit join lives in Zigbee network settings and its active countdown survives navigation', async ({ page }) => {
  await signIn(page, NETWORK_PATH);
  await waitForContentReady(page);
  await expect(page.getByRole('heading', { level: 2, name: 'Zigbee network', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { level: 3, name: 'Permit join', exact: true })).toBeVisible();
  // The global navigation no longer hosts the pairing button.
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('button', { name: /permit join/i })).toHaveCount(0);
  const start = page.getByRole('button', { name: 'Start permit join', exact: true });
  await expect(start).toBeVisible();

  await start.click();
  const dialog = page.getByRole('dialog', { name: 'Allow new Zigbee devices?' });
  await expect(dialog).toBeVisible();
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Start permit join', exact: true })).toBeVisible();

  await page.getByRole('button', { name: 'Start permit join', exact: true }).click();
  await page.getByRole('dialog', { name: 'Allow new Zigbee devices?' }).getByRole('button', { name: 'Start permit join', exact: true }).click();
  const banner = page.getByRole('status').filter({ hasText: 'Permit join is open' });
  await expect(banner).toBeVisible();
  await expect(banner).toContainText(/1:5\d|2:00/);
  await expect(page.getByRole('button', { name: 'Stop permit join', exact: true })).toBeVisible();

  // Navigate inside the app: the countdown and Stop action remain reachable.
  await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Home', exact: true }).click();
  await expect(page).toHaveURL(/\/groupdashboard$/);
  await expect(banner).toBeVisible();
  await expect(banner).toContainText(/1:5\d|2:00/);

  // A reload keeps the absolute deadline instead of restarting the countdown.
  await page.goto('/panel');
  const panelBanner = page.getByRole('status').filter({ hasText: 'Permit join is open' });
  await expect(panelBanner).toBeVisible();
  await expect(panelBanner).toContainText(/1:5\d|2:00/);
  await panelBanner.getByRole('button', { name: 'Stop', exact: true }).click();
  await expect(panelBanner).toHaveCount(0);
  await page.goto(NETWORK_PATH);
  await expect(page.getByRole('button', { name: 'Start permit join', exact: true })).toBeVisible();
});

test('permit join control is disabled while the hub socket is unavailable', { tag: '@responsive' }, async ({ page }) => {
  let close!: () => void;
  await page.routeWebSocket(APP_WS_URL, (socket) => {
    socket.connectToServer();
    close = () => socket.close();
  });
  await signIn(page, NETWORK_PATH);
  await expect(page.getByRole('button', { name: 'Start permit join', exact: true })).toBeEnabled();
  close();
  const start = page.getByRole('button', { name: 'Start permit join', exact: true });
  await expect(start).toBeDisabled();
  await expect(page.getByText('Connect to the hub to control permit join.')).toBeVisible();
});
