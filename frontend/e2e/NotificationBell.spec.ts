import { test, expect, signIn, APP_WS_URL } from './support/fixtures';

// Spec 070 US-02: operation failures survive the toast and are readable after reload.
test('operation failures stay in the inbox and read state persists', { tag: '@smoke' }, async ({ page }) => {
  let send: ((data: string) => void) | undefined;
  await page.routeWebSocket(APP_WS_URL, (route) => {
    route.connectToServer();
    send = (data) => route.send(data);
  });
  await signIn(page, '/overview');
  await expect.poll(() => typeof send).toBe('function');

  send!(JSON.stringify({ type: 'operationFailed', payload: 'Bridge rejected the request' }));

  const bell = page.getByRole('button', { name: /Notifications, 1 unread/ });
  await expect(bell).toBeVisible();
  await bell.click();
  const dialog = page.getByRole('dialog', { name: 'Notifications' });
  await expect(dialog.getByText('Operation failed')).toBeVisible();
  await expect(dialog.getByText('Bridge rejected the request')).toBeVisible();

  await dialog.getByRole('button', { name: 'Mark all read' }).click();
  await expect(page.getByRole('button', { name: 'Notifications', exact: true })).toBeVisible();
  await dialog.getByRole('button', { name: 'Done' }).click();

  await page.reload();
  await expect(page.getByRole('button', { name: 'Notifications', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Notifications', exact: true }).click();
  const reopened = page.getByRole('dialog', { name: 'Notifications' });
  await expect(reopened.getByText('Operation failed')).toBeVisible();
  await expect(reopened.getByText('All caught up')).toBeVisible();
});

test('the Overview digest dismisses, stays dismissed and returns for a new event', { tag: '@smoke' }, async ({ page }) => {
  let send: ((data: string) => void) | undefined;
  await page.routeWebSocket(APP_WS_URL, (route) => {
    route.connectToServer();
    send = (data) => route.send(data);
  });
  await signIn(page, '/overview');
  await expect.poll(() => typeof send).toBe('function');

  send!(JSON.stringify({ type: 'operationFailed', payload: 'First failure' }));
  const digest = page.getByRole('region', { name: 'While you were away' });
  await expect(digest).toBeVisible();
  await digest.getByRole('button', { name: 'Dismiss' }).click();
  await expect(digest).toHaveCount(0);
  send = undefined;
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Home' })).toBeVisible();
  await expect(page.locator('.nh-conn.is-connected')).toBeVisible();
  await expect(page.getByRole('region', { name: 'While you were away' })).toHaveCount(0);

  await expect.poll(() => typeof send).toBe('function');
  send!(JSON.stringify({ type: 'operationFailed', payload: 'Second failure' }));
  await expect(page.getByRole('region', { name: 'While you were away' })).toBeVisible();
  await page.getByRole('region', { name: 'While you were away' }).getByRole('button', { name: 'Review all' }).click();
  await expect(page.getByRole('dialog', { name: 'Notifications' })).toBeVisible();
});

// Spec 074: connection transitions never create inbox rows.
test('a quick reconnect produces no notification', async ({ page }) => {
  let close: (() => void) | undefined;
  await page.routeWebSocket(APP_WS_URL, (route) => {
    route.connectToServer();
    close = () => route.close({ code: 1012 });
  });
  await signIn(page, '/overview');
  const chip = page.locator('.nh-conn:not([aria-hidden="true"])');
  await expect(chip).toHaveClass(/is-connected/);
  close?.();
  await expect(chip).toHaveClass(/is-reconnecting/);
  await expect(chip).toHaveClass(/is-connected/, { timeout: 10_000 });

  await page.getByRole('button', { name: 'Notifications', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Notifications' });
  await expect(dialog.getByText('No notifications yet')).toBeVisible();
});


test('automation run failures create an actioned inbox item while no history dialog is open', { tag: '@responsive' }, async ({ page }) => {
  let send: ((data: string) => void) | undefined;
  await page.routeWebSocket(APP_WS_URL, (route) => {
    route.connectToServer();
    send = (data) => route.send(data);
  });
  await signIn(page, '/overview');
  await expect.poll(() => typeof send).toBe('function');

  const run = {
    id: 1,
    automationId: '0x0000000000000001',
    triggerName: 'action',
    at: new Date().toISOString(),
    origin: 'device',
    outcome: 'failure',
    error: 'publish failed',
  };
  send!(JSON.stringify({ type: 'automationRun', payload: { ...run, outcome: 'success' } }));
  await expect(page.getByRole('button', { name: 'Notifications', exact: true })).toBeVisible();

  send!(JSON.stringify({ type: 'automationRun', payload: run }));
  const bell = page.getByRole('button', { name: /Notifications, 1 unread/ });
  await expect(bell).toBeVisible();
  // A repeat of the same unread failure updates one row instead of stacking.
  send!(JSON.stringify({ type: 'automationRun', payload: { ...run, id: 2, error: 'publish failed again' } }));
  await bell.click();
  const dialog = page.getByRole('dialog', { name: 'Notifications' });
  await expect(dialog.locator('.nh-notif-item')).toHaveCount(1);
  await expect(dialog).toContainText('Automation failed');
  await expect(dialog).toContainText('Trigger “action” failed: publish failed again');

  await dialog.getByRole('link', { name: 'View automations' }).click();
  await expect(page).toHaveURL(/\/viewer$/);
});

test('legacy connection inbox rows are purged while other notifications survive', async ({ page }) => {
  const at = Date.now();
  await page.addInitScript((now) => {
    localStorage.setItem('nodeherder_notifications', JSON.stringify({
      notifications: {
        items: [
          { id: 'legacy-connection', at: now, read: false, severity: 'warn', category: 'connection', title: 'Hub connection lost', body: 'Old alert' },
          { id: 'device-alert', at: now, read: false, severity: 'error', category: 'device', title: 'Device alert', body: 'Keep me' },
        ],
      },
    }));
  }, at);
  await signIn(page, '/overview');
  const bell = page.getByRole('button', { name: /Notifications, 1 unread/ });
  await expect(bell).toBeVisible();
  await bell.click();
  const dialog = page.getByRole('dialog', { name: 'Notifications' });
  await expect(dialog.getByText('Device alert')).toBeVisible();
  await expect(dialog.getByText('Hub connection lost')).toHaveCount(0);
});
