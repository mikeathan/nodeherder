import { test, expect, signIn, waitForContentReady, HUB_API } from './support/fixtures';
import { ui } from './support/ui';
import { APP_ORIGIN } from './support/ports';
import { MOCK } from './support/mock';

const groupSelect = (page: import('@playwright/test').Page) => page.getByRole('combobox', { name: 'Group' });
const openFilters = async (page: import('@playwright/test').Page) => {
  const toggle = page.locator('.nh-filter-toggle');
  if ((await toggle.getAttribute('aria-expanded')) !== 'true') await toggle.click();
  await expect(page.locator('#nh-device-filters')).toBeVisible();
  return toggle;
};
const openGroups = async (page: import('@playwright/test').Page) => {
  const dialog = page.getByRole('dialog', { name: 'Groups' });
  await openFilters(page);
  await page.locator('#nh-device-filters').getByRole('button', { name: 'Manage groups' }).click();
  await expect(dialog).toBeVisible();
  return dialog;
};

test('Groups entry lives in Settings and the All devices filter panel', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  const groupsButton = page.getByRole('button', { name: 'Groups', exact: true });
  await expect(page.getByRole('tab', { name: 'Rooms' })).toHaveAttribute('aria-selected', 'true');
  await expect(groupsButton).toHaveCount(0);

  await page.getByRole('tab', { name: 'All devices' }).click();
  await expect(groupsButton).toHaveCount(0);
  await expect(page.locator('.nh-lens-toolbar').getByRole('button', { name: 'Manage groups' })).toHaveCount(0);
  const toggle = await openFilters(page);
  await expect(page.locator('#nh-device-filters').getByRole('button', { name: 'Manage groups' })).toBeVisible();
  await toggle.click();
  await expect(page.locator('#nh-device-filters')).toBeHidden();

  await page.getByRole('tab', { name: 'Needs a look' }).click();
  await expect(groupsButton).toHaveCount(0);

  await page.goto('/settings?section=groups');
  await expect(page.getByRole('heading', { level: 2, name: 'Groups', exact: true })).toBeVisible();
  await expect(
    page.getByRole('navigation', { name: 'Settings categories' }).getByRole('link', { name: 'Devices', exact: true })
  ).toHaveAttribute('aria-current', 'true');
  await expect(
    page.getByRole('navigation', { name: 'Devices settings' }).getByRole('link', { name: 'Groups', exact: true })
  ).toHaveAttribute('aria-current', 'page');
  await expect(page.locator('.nh-settings-body').getByRole('button', { name: 'Groups', exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Manage groups' }).click();
  await expect(page.getByRole('dialog', { name: 'Groups' })).toBeVisible();
});

test('Settings group changes refresh the All devices group filter', async ({ page }) => {
  await signIn(page, '/settings?section=groups');
  await page.getByRole('button', { name: 'Manage groups' }).click();
  const dialog = page.getByRole('dialog', { name: 'Groups' });
  await dialog.getByRole('button', { name: /New group/ }).click();
  await dialog.getByLabel('New group name').fill('Settings Loft');
  await dialog.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(dialog.getByRole('heading', { name: 'Settings Loft' })).toBeVisible();
  await dialog.getByRole('button', { name: 'Done', exact: true }).click();
  await expect(dialog).toBeHidden();

  await page.goto('/groupdashboard?lens=devices');
  await openFilters(page);
  await expect(groupSelect(page).locator('option', { hasText: 'Settings Loft' })).toHaveCount(1);
});

test('confirm over a Settings-hosted group dialog receives Escape and focus trapping', async ({ page }) => {
  await signIn(page, '/settings?section=groups');
  await page.getByRole('button', { name: 'Manage groups' }).click();
  const manager = page.getByRole('dialog', { name: 'Groups' });
  await manager.getByRole('button', { name: /Test Area 2/ }).click();
  await manager.getByRole('button', { name: 'Delete', exact: true }).click();
  const confirm = page.getByRole('dialog', { name: 'Delete Test Area 2?' });
  await expect(confirm).toBeVisible();
  await expect(confirm.getByRole('button', { name: 'Delete group', exact: true })).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(confirm.getByRole('button', { name: 'Close' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(confirm).toBeHidden();
  await expect(manager).toBeVisible();
});

test('Devices group filter narrows cards and keeps the selection across reload', async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices');
  await expect(page.locator('.nh-dcard').first()).toBeVisible();
  await openFilters(page);
  await expect(groupSelect(page).locator('option', { hasText: 'Test Area 2' })).toHaveCount(1);

  await groupSelect(page).selectOption({ label: 'Test Area 2' });
  await expect(page).toHaveURL(/group=/);
  await expect(page.locator('.nh-dcard')).toHaveCount(2);
  await expect(page.locator('.nh-dcard[data-device="0x000000000000000f"]')).toBeVisible();
  await expect(page.locator(`.nh-dcard[data-device="${MOCK.livingRoomLight.id}"]`)).toHaveCount(0);

  await page.reload();
  await waitForContentReady(page);
  await expect(groupSelect(page).locator('option:checked')).toHaveText('Test Area 2');
  await expect(page.locator('.nh-dcard')).toHaveCount(2);

  await groupSelect(page).selectOption({ label: 'Ungrouped' });
  await expect(page.locator('.nh-dcard')).toHaveCount(7);
  await groupSelect(page).selectOption({ label: 'All groups' });
  await expect(page.locator('.nh-dcard')).toHaveCount(13);
});

test('mock Home API rejects an unknown group binding', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  const current = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
  const response = await page.request.put(`${HUB_API}/home/layout`, {
    headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': current.etag },
    data: {
      ...current,
      blocks: [{ id: 'test-group', kind: 'group', name: 'Test', group_id: 'missing', cards: [] }],
    },
  });
  expect(response.status()).toBe(400);
});

test('stale group deep link falls back to All groups instead of an empty filtered list', async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices&group=missing-group');
  await expect(page.locator('.nh-dcard').first()).toBeVisible();
  await expect(groupSelect(page).locator('option:checked')).toHaveText('All groups');
  await expect(page.locator('.nh-dcard')).toHaveCount(13);
  await expect(page).not.toHaveURL(/group=/);
});

test('Groups dialog creates, assigns, renames and deletes groups without auto-adding Home areas', async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices');
  await expect(page.locator('.nh-dcard').first()).toBeVisible();
  const dialog = await openGroups(page);

  await dialog.getByRole('button', { name: /New group/ }).click();
  await dialog.getByLabel('New group name').fill('Attic');
  await dialog.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(dialog.getByRole('heading', { name: 'Attic' })).toBeVisible();
  await expect(dialog.getByRole('button', { name: /Attic/ })).toContainText('0');

  await dialog.getByRole('button', { name: /All devices/ }).click();
  await dialog.getByLabel('Search devices').fill('smoke');
  const smokeRow = dialog.locator(`.nh-groups-device[data-device="${MOCK.smokeAlarm.id}"]`);
  await expect(smokeRow).toBeVisible();
  const smokeGroup = smokeRow.getByLabel(`Group for ${MOCK.smokeAlarm.name}`);
  await smokeGroup.selectOption({ label: 'Attic' });
  await expect(smokeGroup.locator('option:checked')).toHaveText('Attic');

  await dialog.getByRole('button', { name: /Attic/ }).click();
  await expect(dialog.locator(`.nh-groups-device[data-device="${MOCK.smokeAlarm.id}"]`)).toBeVisible();
  await dialog.getByRole('button', { name: 'Rename', exact: true }).click();
  await dialog.getByLabel('Group name').fill('Loft');
  await dialog.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dialog.getByRole('heading', { name: 'Loft' })).toBeVisible();

  await dialog.getByRole('button', { name: 'Done', exact: true }).click();
  await expect(dialog).toBeHidden();
  await groupSelect(page).selectOption({ label: 'Loft' });
  await expect(page.locator('.nh-dcard')).toHaveCount(1);
  await expect(page.locator(`.nh-dcard[data-device="${MOCK.smokeAlarm.id}"]`)).toBeVisible();

  await page.getByRole('tab', { name: 'Rooms' }).click();
  await expect(page.locator('.nh-area')).toHaveCount(3);
  await expect(page.locator('.nh-area', { hasText: 'Loft' })).toHaveCount(0);

  await page.getByRole('tab', { name: 'All devices' }).click();
  const reopened = await openGroups(page);
  await reopened.getByRole('button', { name: /Loft/ }).click();
  await reopened.getByRole('button', { name: 'Delete', exact: true }).click();
  const confirm = page.getByRole('dialog', { name: 'Delete Loft?' });
  await expect(confirm).toContainText('1 device returns to Ungrouped');
  await confirm.getByRole('button', { name: 'Delete group', exact: true }).click();
  await expect(reopened.getByRole('button', { name: /Loft/ })).toHaveCount(0);
  await reopened.getByRole('button', { name: /Ungrouped/ }).click();
  await expect(reopened.locator(`.nh-groups-device[data-device="${MOCK.smokeAlarm.id}"]`)).toBeVisible();
});

test('Groups dialog icon picker updates the group and bound Home area', { tag: '@responsive' }, async ({ page }) => {
  await signIn(page, ui.home.path);
  const section = ui.home.area(page, 'Test Area 1');
  const before = await section.locator('.q-section-mark path').getAttribute('d');
  await page.getByRole('tab', { name: /All devices/ }).click();
  const dialog = await openGroups(page);
  await dialog.getByRole('button', { name: /Test Area 1/ }).click();
  await dialog.getByRole('button', { name: 'Change icon', exact: true }).click();
  const picker = dialog.getByRole('group', { name: 'Choose icon for Test Area 1' });
  await expect(picker).toBeVisible();
  const garden = picker.getByRole('button', { name: 'Garden', exact: true });
  await garden.click();
  await expect(garden).toHaveAttribute('aria-pressed', 'true');
  const gardenPath = await garden.locator('path').getAttribute('d');
  expect(gardenPath).toBeTruthy();
  await expect(dialog.locator('.nh-groups-title-icon path')).toHaveAttribute('d', gardenPath!);
  await dialog.getByRole('button', { name: 'Done', exact: true }).click();
  await page.getByRole('tab', { name: 'Rooms' }).click();
  await expect.poll(() => section.locator('.q-section-mark path').getAttribute('d')).not.toBe(before);
  const after = await section.locator('.q-section-mark path').getAttribute('d');
  await page.reload();
  await expect(ui.home.area(page, 'Test Area 1').locator('.q-section-mark path')).toHaveAttribute('d', after!);

  await page.getByRole('tab', { name: /All devices/ }).click();
  const reopened = await openGroups(page);
  await reopened.getByRole('button', { name: /Test Area 1/ }).click();
  await reopened.getByRole('button', { name: 'Change icon', exact: true }).click();
  const reopenPicker = reopened.getByRole('group', { name: 'Choose icon for Test Area 1' });
  const home = reopenPicker.getByRole('button', { name: 'Home', exact: true });
  await home.click();
  await expect(home).toHaveAttribute('aria-pressed', 'true');
  await reopened.getByRole('button', { name: 'Done', exact: true }).click();
  await page.getByRole('tab', { name: 'Rooms' }).click();
  await expect.poll(() => ui.home.area(page, 'Test Area 1').locator('.q-section-mark path').getAttribute('d')).toBe(before);
  await page.reload();
  await expect(ui.home.area(page, 'Test Area 1').locator('.q-section-mark path')).toHaveAttribute('d', before!);
});

test('Groups dialog resets an unknown stored icon token to Home', async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices');
  const current = (await (await page.request.get(`${HUB_API}/groups`)).json()).data;
  const groups = current.groups.map((group: { id: string; name: string; icon?: string }) =>
    group.name === 'Test Area 1' ? { ...group, icon: 'future-token' } : group
  );
  const saved = await page.request.put(`${HUB_API}/groups`, {
    headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': current.etag },
    data: { ...current, groups },
  });
  expect(saved.status()).toBe(200);
  const dialog = await openGroups(page);
  await dialog.getByRole('button', { name: /Test Area 1/ }).click();
  await dialog.getByRole('button', { name: 'Change icon', exact: true }).click();
  const picker = dialog.getByRole('group', { name: 'Choose icon for Test Area 1' });
  const home = picker.getByRole('button', { name: 'Home', exact: true });
  await expect(home).toHaveAttribute('aria-pressed', 'true');
  await home.click();
  await expect
    .poll(async () => {
      const latest = (await (await page.request.get(`${HUB_API}/groups`)).json()).data;
      return latest.groups.find((group: { name: string }) => group.name === 'Test Area 1')?.icon ?? '';
    })
    .toBe('');
});

test('Home area create, rename and delete stay unified with canonical groups', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  await expect(page.getByRole('button', { name: 'Edit layout' })).toBeEnabled();
  await page.getByRole('button', { name: 'Edit layout' }).click();
  await page.getByRole('button', { name: 'New area', exact: true }).click();
  await page.getByLabel('Area name').fill('Study');
  await page.getByRole('button', { name: 'Create area', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Study', exact: true })).toBeVisible();

  await page.getByRole('button', { name: 'Rename Study' }).click();
  await page.getByLabel('Area name').fill('Office');
  await page.getByRole('button', { name: 'Rename', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Office', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Done', exact: true }).click();
  await page.getByRole('tab', { name: 'All devices' }).click();
  const dialog = await openGroups(page);
  await expect(dialog.getByRole('button', { name: /Office/ })).toBeVisible();
  await expect(dialog.getByRole('button', { name: /Study/ })).toHaveCount(0);
  await dialog.getByRole('button', { name: /Office/ }).click();
  await dialog.getByRole('button', { name: 'Rename', exact: true }).click();
  await dialog.getByLabel('Group name').fill('Studio');
  await dialog.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dialog.getByRole('heading', { name: 'Studio' })).toBeVisible();
  await dialog.getByRole('button', { name: 'Done', exact: true }).click();
  await page.getByRole('tab', { name: 'Rooms' }).click();
  await expect(page.getByRole('heading', { name: 'Studio', exact: true })).toBeVisible();

  await page.getByRole('button', { name: 'Edit layout' }).click();
  await page.getByRole('button', { name: 'Delete Studio' }).click();
  await page.getByRole('button', { name: 'Delete area', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Studio', exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Done', exact: true }).click();
  await page.getByRole('tab', { name: 'All devices' }).click();
  const reopened = await openGroups(page);
  await expect(reopened.getByRole('button', { name: /Studio/ })).toBeVisible();
  await expect(reopened.getByRole('button', { name: /Office/ })).toHaveCount(0);
});

test('mobile Groups dialog fits without horizontal overflow', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page, '/groupdashboard?lens=devices');
  const dialog = await openGroups(page);
  await expect(dialog.getByRole('button', { name: /Ungrouped/ })).toBeVisible();
  await dialog.getByRole('button', { name: /Ungrouped/ }).click();
  await expect(dialog.getByLabel('Search devices')).toBeVisible();
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await dialog.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
});
