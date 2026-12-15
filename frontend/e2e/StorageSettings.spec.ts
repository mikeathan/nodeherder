import { test, expect, signIn, APP_WS_URL } from './support/fixtures';

function localDateDaysAgo(days: number): string {
  const date = new Date();
  date.setDate(date.getDate() - days);
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`;
}

function localMidnightISO(date: string): string {
  const [year, month, day] = date.split('-').map(Number);
  return new Date(year, month - 1, day).toISOString();
}

// Spec 059 US-02: retention and usage in one section, with real saves and inline errors.
test('retention edits save without rewriting the other field', async ({ page, ws }) => {
  await signIn(page, '/settings?section=storage');
  await expect(page.getByRole('heading', { level: 2, name: 'Storage & retention' })).toBeVisible();

  const cleanup = page.getByRole('spinbutton', { name: 'Cleanup interval' });
  const keep = page.getByRole('spinbutton', { name: 'Keep history for' });
  await expect(cleanup).toHaveValue('12');
  await expect(keep).toHaveValue('10');
  await expect(page.getByRole('combobox', { name: 'Cleanup interval unit' })).toHaveValue('1');
  await expect(page.getByRole('combobox', { name: 'Keep history for unit' })).toHaveValue('2');

  const before = ws.sentOf('saveHistoryConfig').length;
  await cleanup.fill('6');
  await cleanup.press('Tab');
  await expect.poll(() => ws.sentOf('saveHistoryConfig').at(-1)?.payload.expireAt.value).toBe(10);
  expect(ws.sentOf('saveHistoryConfig')).toHaveLength(before + 1);
  expect(ws.sentOf('saveHistoryConfig').at(-1)?.payload.sleepTimeout).toEqual({ value: 6, unit: 'hours' });

  await keep.fill('30');
  await keep.press('Tab');
  await expect.poll(() => ws.sentOf('saveHistoryConfig').at(-1)?.payload.expireAt).toEqual({ value: 30, unit: 'days' });
  expect(ws.sentOf('saveHistoryConfig').at(-1)?.payload.sleepTimeout).toEqual({ value: 6, unit: 'hours' });

  await page.reload();
  await expect(page.getByRole('spinbutton', { name: 'Cleanup interval' })).toHaveValue('6');
  await expect(page.getByRole('spinbutton', { name: 'Keep history for' })).toHaveValue('30');

  // Restore the fixture values for other tests.
  await page.getByRole('spinbutton', { name: 'Cleanup interval' }).fill('12');
  await page.getByRole('spinbutton', { name: 'Cleanup interval' }).press('Tab');
  await page.getByRole('spinbutton', { name: 'Keep history for' }).fill('10');
  await page.getByRole('spinbutton', { name: 'Keep history for' }).press('Tab');
});

test('changing the unit keeps the value and saved unit', async ({ page, ws }) => {
  await signIn(page, '/settings?section=storage');
  const unit = page.getByRole('combobox', { name: 'Keep history for unit' });
  await unit.selectOption('hours');
  await expect.poll(() => ws.sentOf('saveHistoryConfig').at(-1)?.payload.expireAt).toEqual({ value: 10, unit: 'hours' });
  await unit.selectOption('days');
  await expect.poll(() => ws.sentOf('saveHistoryConfig').at(-1)?.payload.expireAt).toEqual({ value: 10, unit: 'days' });
});

test('invalid retention values report an inline error and send nothing', async ({ page, ws }) => {
  await signIn(page, '/settings?section=storage');
  const cleanup = page.getByRole('spinbutton', { name: 'Cleanup interval' });
  const before = ws.sentOf('saveHistoryConfig').length;
  await cleanup.fill('0');
  await cleanup.press('Tab');
  await expect(page.getByRole('alert')).toContainText('at least one minute');
  expect(ws.sentOf('saveHistoryConfig')).toHaveLength(before);
  await cleanup.fill('1.5');
  await cleanup.press('Tab');
  await expect(page.getByRole('alert')).toContainText('whole number');
  expect(ws.sentOf('saveHistoryConfig')).toHaveLength(before);
});

test('usage is read-only, formatted with units and refreshable', async ({ page }) => {
  await signIn(page, '/settings?section=storage');
  const usage = page.getByRole('heading', { level: 3, name: 'Usage' });
  await expect(usage).toBeVisible();
  await expect(page.getByText('Metrics database', { exact: true })).toBeVisible();
  await expect(page.getByText('1 MB', { exact: false }).first()).toBeVisible();
  await expect(page.getByText('Data directory', { exact: true })).toBeVisible();
  await expect(page.getByText(/free of/)).toBeVisible();

  await page.getByRole('button', { name: 'Refresh', exact: true }).click();
  await expect(page.getByText('Metrics database', { exact: true })).toBeVisible();
});

test('retention controls are disabled while the hub is disconnected', { tag: '@responsive' }, async ({ page }) => {
  let disconnected = false;
  let disconnect: (() => Promise<void>) | undefined;
  await page.routeWebSocket(APP_WS_URL, (socket) => {
    if (disconnected) { void socket.close(); return; }
    socket.connectToServer(); disconnect = () => socket.close();
  });
  await signIn(page, '/settings?section=storage');
  await expect(page.getByRole('spinbutton', { name: 'Cleanup interval' })).toBeEnabled();
  disconnected = true;
  await disconnect?.();
  await expect(page.getByRole('spinbutton', { name: 'Cleanup interval' })).toBeDisabled();
  await expect(page.getByText('Connect to the hub to change retention.', { exact: false })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false);
});

test('history purge sends an explicit cutoff and confirms the result', async ({ page }) => {
  let payload: unknown;
  await page.route('**/api/history/purge', async (route) => {
    payload = route.request().postDataJSON();
    await route.fulfill({ status: 200, contentType: 'application/json', json: { purgedBefore: '2026-11-25T00:00:00Z', purgedAt: '2026-11-26T10:00:00Z' } });
  });
  await signIn(page, '/settings?section=storage');
  const date = localDateDaysAgo(1);
  await page.getByLabel('Delete readings before').fill(date);
  await page.getByRole('button', { name: 'Delete history', exact: true }).click();

  const dialog = page.getByRole('dialog', { name: /Delete history before/ });
  await expect(dialog).toBeVisible();
  await dialog.getByRole('button', { name: 'Delete history', exact: true }).click();
  await expect(page.getByText(`History before ${date} was deleted.`)).toBeVisible();
  expect(payload).toEqual({ before: localMidnightISO(date) });
});

test('position history purge sends an explicit cutoff and confirms the result', { tag: '@responsive' }, async ({ page }) => {
  let payload: unknown;
  await page.route('**/api/spatial/history/purge', async (route) => {
    payload = route.request().postDataJSON();
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      json: { purgedBefore: '2026-11-25T00:00:00Z', purgedAt: '2026-11-26T10:00:00Z' },
    });
  });
  await signIn(page, '/settings?section=storage');
  const date = localDateDaysAgo(1);
  await page.getByLabel('Delete position history before').fill(date);
  await page.getByRole('button', { name: 'Delete position history', exact: true }).click();

  const dialog = page.getByRole('dialog', { name: /Delete position history before/ });
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText('crossing that boundary is removed with it');
  await dialog.getByRole('button', { name: 'Delete position history', exact: true }).click();
  await expect(page.getByText(`Position history before ${date} was deleted.`)).toBeVisible();
  expect(payload).toEqual({ before: localMidnightISO(date) });
  expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false);
});

test('position history purge failure reports an inline alert', async ({ page }) => {
  await page.route('**/api/spatial/history/purge', (route) =>
    route.fulfill({ status: 503, contentType: 'text/plain', body: 'Spatial history is unavailable' })
  );
  await signIn(page, '/settings?section=storage');
  const date = localDateDaysAgo(1);
  await page.getByLabel('Delete position history before').fill(date);
  await page.getByRole('button', { name: 'Delete position history', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: /Delete position history before/ });
  await dialog.getByRole('button', { name: 'Delete position history', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('could not delete that position history');
});

test('online compaction failure reports an alert', { tag: '@responsive' }, async ({ page }) => {
  await page.route('**/api/system/storage/compact', (route) =>
    route.fulfill({ status: 500, contentType: 'application/json', json: { error: 'compaction_failed' } })
  );
  await signIn(page, '/settings?section=storage');
  await page.getByRole('button', { name: 'Compact database', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: /Compact the metrics database/ });
  await dialog.getByRole('button', { name: 'Compact database', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('could not compact the database');
});

test('online compaction confirms, reports freed bytes and refreshes usage', { tag: '@responsive' }, async ({ page }) => {
  let calls = 0;
  let gets = 0;
  let bytes = 1_048_576;
  await page.route('**/api/system/storage', async (route) => {
    gets += 1;
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      json: {
        entries: [{ label: 'Metrics database', bytes, retentionDays: 10 }],
        dataDirBytes: bytes,
        diskFreeBytes: 1_000_000,
        diskTotalBytes: 2_000_000,
        metricsRetentionDays: 10,
        positionsRetentionDays: 7,
      },
    });
  });
  await page.route('**/api/system/storage/compact', async (route) => {
    calls += 1;
    bytes = 524_288;
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      json: { before: 1_048_576, after: 524_288, freed: 524_288 },
    });
  });
  await signIn(page, '/settings?section=storage');
  const usageCard = page.locator('.nh-card', { has: page.getByRole('heading', { level: 3, name: 'Usage' }) });
  await expect(usageCard.locator('.nh-kv dd').first()).toContainText('1 MB');
  await page.getByRole('button', { name: 'Compact database', exact: true }).click();

  const dialog = page.getByRole('dialog', { name: /Compact the metrics database/ });
  await expect(dialog).toBeVisible();
  await dialog.getByRole('button', { name: 'Compact database', exact: true }).click();
  await expect(page.getByText(/Reclaimed/)).toBeVisible();
  expect(calls).toBe(1);
  await expect(usageCard.locator('.nh-kv dd').first()).toContainText('512 KB');
  expect(gets).toBeGreaterThanOrEqual(2);
});

test('compact all databases confirms, reports per-database freed bytes and refreshes usage', { tag: '@responsive' }, async ({ page }) => {
  let calls = 0;
  let gets = 0;
  await page.route('**/api/system/storage', async (route) => {
    gets += 1;
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      json: {
        entries: [{ label: 'Metrics database', bytes: calls ? 524_288 : 1_048_576, retentionDays: 10 }],
        dataDirBytes: calls ? 524_288 : 1_048_576,
        diskFreeBytes: 1_000_000,
        diskTotalBytes: 2_000_000,
        metricsRetentionDays: 10,
        positionsRetentionDays: 7,
      },
    });
  });
  await page.route('**/api/system/storage/compact/all', async (route) => {
    calls += 1;
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      json: {
        results: [
          { id: 'metrics', label: 'Metrics database', before: 1_048_576, after: 524_288, freed: 524_288 },
          { id: 'devices', label: 'Device state', before: 2048, after: 2048, freed: 0 },
        ],
        before: 1_050_624,
        after: 526_336,
        freed: 524_288,
      },
    });
  });
  await signIn(page, '/settings?section=storage');
  await page.getByRole('button', { name: 'Compact all databases', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Compact all databases?' });
  await expect(dialog).toBeVisible();
  await dialog.getByRole('button', { name: 'Compact all databases', exact: true }).click();
  await expect(page.getByText(/Reclaimed .* across 2 databases/)).toBeVisible();
  await expect(page.locator('.compact-results')).toContainText('Metrics database');
  await expect(page.locator('.compact-results')).toContainText('Device state');
  expect(calls).toBe(1);
  expect(gets).toBeGreaterThanOrEqual(2);
  expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false);
});

test('compact all databases failure reports an inline error', async ({ page }) => {
  await page.route('**/api/system/storage/compact/all', (route) =>
    route.fulfill({ status: 409, contentType: 'application/json', json: { error: 'compaction_busy' } })
  );
  await signIn(page, '/settings?section=storage');
  await page.getByRole('button', { name: 'Compact all databases', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Compact all databases?' });
  await dialog.getByRole('button', { name: 'Compact all databases', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('could not compact every database');
});

test('failed staged restore banner reports the quarantine', async ({ page }) => {
  await page.route('**/api/system/backup/status', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      json: {
        schedule: { enabled: false, retentionCount: 7, running: false, lastRunAt: null, nextRunAt: null, lastError: '', scheduledCount: 0 },
        stagedRestore: { present: false, failedCount: 1 },
      },
    })
  );
  await signIn(page, '/settings?section=storage');
  await expect(page.getByText(/staged restore failed at the last startup/)).toBeVisible();
});

test('backup download saves the hub archive', async ({ page }) => {
  await page.route('**/api/system/backup', (route) =>
    route.fulfill({
      status: 200,
      headers: {
        'content-disposition': 'attachment; filename="nodeherder-backup-3.2.0-20261209T000000Z.tar.gz"',
        'content-type': 'application/gzip',
        'access-control-expose-headers': 'content-disposition',
      },
      body: Buffer.from('archive-bytes'),
    })
  );
  await signIn(page, '/settings?section=storage');
  const downloading = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Download backup', exact: true }).click();
  const download = await downloading;
  expect(download.suggestedFilename()).toBe('nodeherder-backup-3.2.0-20261209T000000Z.tar.gz');
  await expect(page.getByText(/Backup downloaded/)).toBeVisible();
});

test('backup download busy state reports inline', async ({ page }) => {
  await page.route('**/api/system/backup', (route) =>
    route.fulfill({ status: 409, contentType: 'text/plain', body: 'a backup is already running' })
  );
  await signIn(page, '/settings?section=storage');
  await page.getByRole('button', { name: 'Download backup', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('already running');
});

test('scheduled backup settings save toggle and retention', async ({ page }) => {
  let saved: unknown;
  let enabled = false;
  let retentionCount = 7;
  await page.route('**/api/system/backup/status', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      json: {
        schedule: {
          enabled,
          retentionCount,
          running: false,
          lastRunAt: null,
          nextRunAt: enabled ? '2026-12-10T03:00:00Z' : null,
          lastError: '',
          scheduledCount: 0,
        },
        stagedRestore: { present: false, failedCount: 0 },
      },
    })
  );
  await page.route('**/api/system/backup/config', async (route) => {
    saved = route.request().postDataJSON();
    ({ enabled, retentionCount } = saved as { enabled: boolean; retentionCount: number });
    await route.fulfill({ status: 200, contentType: 'application/json', json: saved });
  });
  await signIn(page, '/settings?section=storage');
  await expect(page.getByRole('heading', { level: 3, name: 'Backup' })).toBeVisible();

  await page.getByRole('switch', { name: 'Scheduled backups' }).click();
  await page.getByLabel('Backups to keep').fill('3');
  await page.getByRole('button', { name: 'Save schedule', exact: true }).click();
  await expect(page.getByText('Scheduled backups on — keeping the newest 3.')).toBeVisible();
  expect(saved).toEqual({ enabled: true, retentionCount: 3 });
});

test('restore validates, stages with confirmation, and discards', async ({ page }) => {
  let staged = false;
  const summary = {
    archiveVersion: 1,
    appVersion: '3.2.0',
    createdAt: '2026-12-09T00:00:00Z',
    includeKeys: false,
    sources: ['settings.db'],
  };
  await page.route('**/api/system/backup/status', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      json: {
        schedule: { enabled: false, retentionCount: 7, running: false, lastRunAt: null, nextRunAt: null, lastError: '', scheduledCount: 0 },
        stagedRestore: { present: staged, failedCount: 0 },
      },
    })
  );
  await page.route('**/api/system/backup/restore/validate', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', json: summary })
  );
  await page.route('**/api/system/backup/restore/stage', async (route) => {
    staged = true;
    await route.fulfill({ status: 200, contentType: 'application/json', json: { ...summary, staged: true } });
  });
  await page.route('**/api/system/backup/restore/staged', async (route) => {
    staged = false;
    await route.fulfill({ status: 200, contentType: 'application/json', json: { staged: false } });
  });
  await signIn(page, '/settings?section=storage');

  await page.getByLabel('Backup archive file').setInputFiles({
    name: 'nodeherder-backup-3.2.0-20261209T000000Z.tar.gz',
    mimeType: 'application/gzip',
    buffer: Buffer.from('archive-bytes'),
  });
  await page.getByRole('button', { name: 'Check and stage restore', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: /Restore this backup/ });
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText('backend next starts');
  await dialog.getByRole('button', { name: 'Stage restore', exact: true }).click();

  await expect(page.getByText(/Restore staged\. Restart the backend/)).toBeVisible();
  await expect(page.getByText(/A restore is staged/)).toBeVisible();

  await page.getByRole('button', { name: 'Discard staged restore', exact: true }).click();
  await expect(page.getByText(/Staged restore discarded/)).toBeVisible();
  await expect(page.getByText(/A restore is staged/)).toHaveCount(0);
});
