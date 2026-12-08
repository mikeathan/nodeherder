import { test, expect, signIn } from './support/fixtures';

// Spec 072: the mobile All devices lens starts compact; filters expand on demand.
test('mobile All devices keeps filters collapsed until requested', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page, '/groupdashboard?lens=devices');

  const toggle = page.locator('.nh-filter-toggle');
  await expect(toggle).toBeVisible();
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(page.locator('#nh-device-filters')).toBeHidden();
  await expect(page.locator('.nh-dcards .nh-dcard').first()).toBeVisible();

  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await expect(page.locator('#nh-device-filters')).toBeVisible();
  await expect(page.getByRole('search')).toBeVisible();
  await expect(page.getByRole('combobox', { name: 'Status' })).toBeVisible();

  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(page.locator('#nh-device-filters')).toBeHidden();
});

test('mobile deep links with active filters open the panel', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page, '/groupdashboard?lens=devices&status=offline');
  await expect(page.locator('.nh-filter-toggle')).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('combobox', { name: 'Status' }).locator('option:checked')).toHaveText('Offline');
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
