import { test, expect, signIn, HUB_API } from './support/fixtures';

type FixtureLog = { level?: string; message?: string; count?: number };

async function pushLogs(page: Parameters<typeof signIn>[0], payload: FixtureLog) {
  const response = await page.request.post(`${HUB_API}/__test/console/log`, { data: payload });
  expect(response.ok()).toBeTruthy();
}

async function openLogs(page: Parameters<typeof signIn>[0]) {
  await signIn(page, '/consoleviewer');
  await expect(page.getByRole('button', { name: /Hub: Connected/ })).toBeVisible();
}

test('bounds the rendered window and loads older rows', { tag: '@responsive' }, async ({ page }) => {
  await openLogs(page);
  await pushLogs(page, { level: 'info', message: 'bulk log', count: 350 });

  await expect(page.locator('.log-entry')).toHaveCount(300);
  const foot = page.locator('.nh-log-foot');
  await expect(foot).toContainText('Showing latest 300 of 350 matching');
  await expect(page.locator('.log-message').first()).toHaveText('bulk log 51');
  expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false);

  const container = page.locator('.message-container');
  const scrollBefore = await container.evaluate((element) => element.scrollTop);
  await page.getByRole('button', { name: 'Show older (50)' }).click();
  await expect(page.locator('.log-entry')).toHaveCount(350);
  await expect(foot).toContainText('Showing latest 350 of 350 matching');
  await expect(page.getByRole('button', { name: /Show older/ })).toHaveCount(0);
  // Older rows are prepended; the offset must move so the same row stays in view.
  const scrollAfter = await container.evaluate((element) => element.scrollTop);
  expect(scrollAfter).toBeGreaterThan(scrollBefore);
});

test('groups warning and critical levels with counts and filtering', async ({ page }) => {
  await openLogs(page);
  await pushLogs(page, { level: 'warning', message: 'warn event' });
  await pushLogs(page, { level: 'critical', message: 'critical event' });
  await pushLogs(page, { level: 'info', message: 'info event' });
  await expect(page.locator('.log-entry')).toHaveCount(3);

  const level = page.getByRole('combobox', { name: 'Filter by level' });
  await expect(level.locator('option')).toHaveText([
    'All levels (3)',
    'trace (0)',
    'debug (0)',
    'info (1)',
    'warn (1)',
    'error (0)',
    'fatal (1)',
  ]);

  await level.selectOption({ label: 'warn (1)' });
  await expect(page.locator('.log-message')).toHaveText(['warn event']);
  await level.selectOption({ label: 'fatal (1)' });
  await expect(page.locator('.log-message')).toHaveText(['critical event']);
  await level.selectOption({ label: 'All levels (3)' });
  await page.getByRole('button', { name: 'Problems' }).click();
  await expect(page.locator('.log-message')).toHaveText(['warn event', 'critical event']);
});

test('announces new matching messages while follow is paused', async ({ page }) => {
  await openLogs(page);
  const follow = page.getByRole('button', { name: 'Follow', exact: true });
  await follow.click();
  await expect(page.getByRole('button', { name: 'Paused', exact: true })).toBeVisible();
  await expect(page.locator('.nh-log-foot')).toContainText('not following new messages');

  await pushLogs(page, { level: 'info', message: 'while paused' });
  const jump = page.getByRole('button', { name: '1 new message · Jump to latest' });
  await expect(jump).toBeVisible();
  await expect(page.locator('.log-message')).toHaveText(['while paused']);
  await jump.click();
  await expect(jump).toHaveCount(0);
  await expect(page.locator('.nh-log-foot')).toContainText('following');
  await expect(page.getByRole('button', { name: 'Follow', exact: true })).toBeVisible();
});

test('announces new matching messages at the 1,000-message cap while paused', async ({ page }) => {
  test.setTimeout(45_000);
  await openLogs(page);
  await pushLogs(page, { level: 'info', message: 'cap log', count: 1000 });
  await expect(page.locator('.nh-log-foot')).toContainText('Showing latest 300 of 1000 matching');

  const follow = page.getByRole('button', { name: 'Follow', exact: true });
  await follow.click();
  await expect(page.getByRole('button', { name: 'Paused', exact: true })).toBeVisible();

  await pushLogs(page, { level: 'info', message: 'after cap' });
  const jump = page.getByRole('button', { name: '1 new message · Jump to latest' });
  await expect(jump).toBeVisible();
  await expect(page.locator('.log-message').last()).toHaveText('after cap');
  await expect(page.locator('.nh-log-foot')).toContainText('Showing latest 300 of 1000 matching');
});

test('clearing the log buffer resets a paused unseen indicator', async ({ page }) => {
  await openLogs(page);
  const follow = page.getByRole('button', { name: 'Follow', exact: true });
  await follow.click();
  await expect(page.getByRole('button', { name: 'Paused', exact: true })).toBeVisible();
  await pushLogs(page, { level: 'info', message: 'before clear' });
  await expect(page.getByRole('button', { name: '1 new message · Jump to latest' })).toBeVisible();

  await page.getByRole('button', { name: 'Clear', exact: true }).click();
  await expect(page.getByText('Browser log streaming is off. Turn on Send hub logs to this browser in Log settings.')).toBeVisible();
  await expect(page.getByRole('button', { name: /Jump to latest/ })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Follow', exact: true })).toBeVisible();
});

test('empty state names the hub minimum level when streaming is enabled', async ({ page, ws }) => {
  await signIn(page, '/settings?section=logger');
  const toggle = page.getByRole('switch', { name: 'Send hub logs to this browser' });
  await expect(toggle).toHaveAttribute('aria-checked', 'false');
  await toggle.click();
  await expect.poll(() => ws.sentOf('saveLoggerConfig').at(-1)?.payload).toEqual({ enableRemoteLogger: true, level: 'info' });

  const level = page.getByRole('combobox', { name: 'Minimum level' });
  await level.selectOption('debug');
  await expect.poll(() => ws.sentOf('saveLoggerConfig').at(-1)?.payload).toEqual({ enableRemoteLogger: true, level: 'debug' });

  await page.goto('/consoleviewer');
  await expect(
    page.getByText('No logs yet. New hub messages at or above the debug level appear here while this tab is open.')
  ).toBeVisible();

  // Restore the fixture settings for other specs sharing this worker.
  await page.goto('/settings?section=logger');
  await page.getByRole('switch', { name: 'Send hub logs to this browser' }).click();
  await page.getByRole('combobox', { name: 'Minimum level' }).selectOption('info');
  await expect.poll(() => ws.sentOf('saveLoggerConfig').at(-1)?.payload).toEqual({ enableRemoteLogger: false, level: 'info' });
});
