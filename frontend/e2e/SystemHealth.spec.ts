import { test, expect, signIn, HUB_API } from './support/fixtures';

// Spec 082: the snapshot, the Settings page and the degraded header indicator.
test('system health renders the snapshot and the header indicator follows changes', async ({ page }) => {
  await signIn(page, '/settings?section=system');
  await expect(page.getByRole('heading', { level: 2, name: 'System health' })).toBeVisible();
  const content = page.locator('#nh-content');
  await expect(content.getByText('Healthy', { exact: true })).toBeVisible();
  await expect(content.getByText('1.0.0-mock', { exact: false })).toBeVisible();
  await expect(content.getByText('connected', { exact: true }).first()).toBeVisible();

  const indicator = page.getByRole('link', { name: /Hub health degraded/ });
  await expect(indicator).toHaveCount(0);

  await page.request.post(`${HUB_API}/__test/system-health`, { data: { degraded: true } });
  await expect(content.getByText('Degraded', { exact: true })).toBeVisible();
  await expect(indicator).toBeVisible();
  await expect(indicator).toHaveAttribute('href', /section=system/);

  await page.request.post(`${HUB_API}/__test/system-health`, { data: { degraded: false } });
  await expect(content.getByText('Healthy', { exact: true })).toBeVisible();
  await expect(indicator).toHaveCount(0);
});

test('system health page is keyboard reachable and reports counters since start', async ({ page }) => {
  await signIn(page, '/settings?section=system');
  const refresh = page.getByRole('button', { name: 'Refresh' });
  await refresh.focus();
  await expect(refresh).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByText(/since hub start/).first()).toBeVisible();
});
