import { test, expect, signIn, waitForContentReady, HUB_API } from './support/fixtures';
import { ui } from './support/ui';
import { APP_ORIGIN } from './support/ports';
import { MOCK } from './support/mock';

const groupSelect = (page: import('@playwright/test').Page) => page.getByRole('combobox', { name: 'Device group' });
const openFilters = async (page: import('@playwright/test').Page) => {
  const toggle = page.locator('.nh-filter-toggle');
  if ((await toggle.getAttribute('aria-expanded')) !== 'true') await toggle.click();
  await expect(page.locator('#nh-device-filters')).toBeVisible();
  return toggle;
};
const openGroups = async (page: import('@playwright/test').Page) => {
  const dialog = page.getByRole('dialog', { name: 'Device groups' });
  await openFilters(page);
  await page.locator('#nh-device-filters').getByRole('button', { name: 'Manage device groups' }).click();
  await expect(dialog).toBeVisible();
  return dialog;
};

test('Groups entry lives in Settings and the All devices filter panel', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  const groupsButton = page.getByRole('button', { name: 'Device groups', exact: true });
  await expect(page.getByRole('tab', { name: 'Rooms' })).toHaveAttribute('aria-selected', 'true');
  await expect(groupsButton).toHaveCount(0);

  await page.getByRole('tab', { name: 'All devices' }).click();
  await expect(groupsButton).toHaveCount(0);
  await expect(page.locator('.nh-lens-toolbar').getByRole('button', { name: 'Manage device groups' })).toHaveCount(0);
  const toggle = await openFilters(page);
  await expect(page.locator('#nh-device-filters').getByRole('button', { name: 'Manage device groups' })).toBeVisible();
  await toggle.click();
  await expect(page.locator('#nh-device-filters')).toBeHidden();

  await page.getByRole('tab', { name: 'Needs a look' }).click();
  await expect(groupsButton).toHaveCount(0);

  await page.goto('/settings?section=groups');
  await expect(page.getByRole('heading', { level: 2, name: 'Device groups', exact: true })).toBeVisible();
  await expect(
    page.getByRole('navigation', { name: 'Settings categories' }).getByRole('link', { name: 'Devices', exact: true })
  ).toHaveAttribute('aria-current', 'true');
  await expect(
    page.getByRole('navigation', { name: 'Devices settings' }).getByRole('link', { name: 'Device groups', exact: true })
  ).toHaveAttribute('aria-current', 'page');
  await expect(page.locator('.nh-settings-body').getByRole('button', { name: 'Device groups', exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Manage device groups' }).click();
  await expect(page.getByRole('dialog', { name: 'Device groups' })).toBeVisible();
});

test('Settings group changes refresh the All devices group filter', async ({ page }) => {
  await signIn(page, '/settings?section=groups');
  await page.getByRole('button', { name: 'Manage device groups' }).click();
  const dialog = page.getByRole('dialog', { name: 'Device groups' });
  await dialog.getByRole('button', { name: /New group/ }).click();
  await dialog.getByLabel('New device group name').fill('Settings Loft');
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
  await page.getByRole('button', { name: 'Manage device groups' }).click();
  const manager = page.getByRole('dialog', { name: 'Device groups' });
  await manager.getByRole('button', { name: /Test Area 2/ }).click();
  await manager.getByRole('button', { name: 'Delete', exact: true }).click();
  const confirm = page.getByRole('dialog', { name: 'Delete Test Area 2?' });
  await expect(confirm).toBeVisible();
  await expect(confirm.getByRole('button', { name: 'Delete device group', exact: true })).toBeFocused();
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
  await groupSelect(page).selectOption({ label: 'All device groups' });
  await expect(page.locator('.nh-dcard')).toHaveCount(13);
});

test('mock Home API strips legacy group_id bindings instead of resolving them', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  const current = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
  const response = await page.request.put(`${HUB_API}/home/layout`, {
    headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': current.etag },
    data: {
      ...current,
      blocks: [{ id: 'test-group', kind: 'group', name: 'Test', group_id: 'missing', icon: 'services', cards: [] }],
    },
  });
  try {
    expect(response.status()).toBe(200);
    const saved = (await response.json()).data;
    expect(saved.blocks[0]).toMatchObject({ id: 'test-group', kind: 'group', name: 'Test', icon: 'services' });
    expect(saved.blocks[0]).not.toHaveProperty('group_id');
    for (const legacy of [null, '']) {
      const latest = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
      const accepted = await page.request.put(`${HUB_API}/home/layout`, {
        headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': latest.etag },
        data: { ...latest, blocks: [{ ...latest.blocks[0], group_id: legacy }] },
      });
      expect(accepted.status()).toBe(200);
      expect((await accepted.json()).data.blocks[0]).not.toHaveProperty('group_id');
    }
    const latest = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
    const malformed = await page.request.put(`${HUB_API}/home/layout`, {
      headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': latest.etag },
      data: { ...latest, blocks: [{ ...latest.blocks[0], group_id: {} }] },
    });
    expect(malformed.status()).toBe(400);
  } finally {
    await page.request.post(`${HUB_API}/__test/home/reset`);
  }
});

test('mock Home save freezes Device group bootstrap and keeps later group saves valid', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  const current = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
  const groupsBefore = (await (await page.request.get(`${HUB_API}/groups`)).json()).data;
  try {
    const saved = await page.request.put(`${HUB_API}/home/layout`, {
      headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': current.etag },
      data: {
        ...current,
        blocks: [
          ...current.blocks,
          {
            id: 'services-section',
            kind: 'group',
            name: 'Services',
            icon: 'services',
            cards: [{ id: 'service-device', kind: 'device', panel: true, device_id: MOCK.livingRoomLight.id, expose: 'state' }],
          },
        ],
      },
    });
    expect(saved.status()).toBe(200);
    const groupsAfterHome = (await (await page.request.get(`${HUB_API}/groups`)).json()).data;
    expect(groupsAfterHome.groups).toEqual(groupsBefore.groups);
    expect(groupsAfterHome.etag).toBe(groupsBefore.etag);
    expect(groupsAfterHome.groups.some((group: { name: string }) => group.name === 'Services')).toBe(false);
    const groupSave = await page.request.put(`${HUB_API}/groups`, {
      headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': groupsAfterHome.etag },
      data: { ...groupsAfterHome, groups: groupsAfterHome.groups.map((group: { name: string }) => ({ ...group, name: `${group.name} renamed` })) },
    });
    expect(groupSave.status()).toBe(200);
  } finally {
    await page.request.post(`${HUB_API}/__test/home/reset`);
  }
});

test('stale group deep link falls back to All device groups instead of an empty filtered list', async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices&group=missing-group');
  await expect(page.locator('.nh-dcard').first()).toBeVisible();
  await expect(groupSelect(page).locator('option:checked')).toHaveText('All device groups');
  await expect(page.locator('.nh-dcard')).toHaveCount(13);
  await expect(page).not.toHaveURL(/group=/);
});

test('Groups dialog creates, assigns, renames and deletes groups without auto-adding Home sections', async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices');
  await expect(page.locator('.nh-dcard').first()).toBeVisible();
  const dialog = await openGroups(page);

  await dialog.getByRole('button', { name: /New group/ }).click();
  await dialog.getByLabel('New device group name').fill('Attic');
  await dialog.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(dialog.getByRole('heading', { name: 'Attic' })).toBeVisible();
  await expect(dialog.getByRole('button', { name: /Attic/ })).toContainText('0');

  await dialog.getByRole('button', { name: /All devices/ }).click();
  await dialog.getByLabel('Search devices').fill('smoke');
  const smokeRow = dialog.locator(`.nh-groups-device[data-device="${MOCK.smokeAlarm.id}"]`);
  await expect(smokeRow).toBeVisible();
  const smokeGroup = smokeRow.getByLabel(`Device group for ${MOCK.smokeAlarm.name}`);
  await smokeGroup.selectOption({ label: 'Attic' });
  await expect(smokeGroup.locator('option:checked')).toHaveText('Attic');

  await dialog.getByRole('button', { name: /Attic/ }).click();
  await expect(dialog.locator(`.nh-groups-device[data-device="${MOCK.smokeAlarm.id}"]`)).toBeVisible();
  await dialog.getByRole('button', { name: 'Rename', exact: true }).click();
  await dialog.getByLabel('Device group name').fill('Loft');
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
  await expect(confirm).toContainText('Home sections and their cards are kept');
  await confirm.getByRole('button', { name: 'Delete device group', exact: true }).click();
  await expect(reopened.getByRole('button', { name: /Loft/ })).toHaveCount(0);
  await reopened.getByRole('button', { name: /Ungrouped/ }).click();
  await expect(reopened.locator(`.nh-groups-device[data-device="${MOCK.smokeAlarm.id}"]`)).toBeVisible();
});

test('Device groups icon picker updates only the group, not the Home section', { tag: '@responsive' }, async ({ page }) => {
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
  await expect.poll(() => section.locator('.q-section-mark path').getAttribute('d')).toBe(before);
  await page.reload();
  await expect(ui.home.area(page, 'Test Area 1').locator('.q-section-mark path')).toHaveAttribute('d', before!);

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

test('Home sections create, edit and delete with their own icon without creating Device groups', { tag: '@responsive' }, async ({ page }) => {
  await signIn(page, '/groupdashboard');
  await expect(page.getByRole('button', { name: 'Edit layout' })).toBeEnabled();
  await page.getByRole('button', { name: 'Edit layout' }).click();
  await page.getByRole('button', { name: 'New section', exact: true }).click();
  await page.getByLabel('Section name').fill('Services');
  const picker = page.getByRole('group', { name: 'Choose section icon' });
  await expect(picker.getByRole('button')).toHaveCount(16);
  await expect(picker.getByRole('button', { name: 'Home', exact: true })).toHaveAttribute('aria-pressed', 'true');
  const services = picker.getByRole('button', { name: 'Services', exact: true });
  await expect(services).toHaveAttribute('aria-description', 'New section icon');
  await services.focus();
  await page.keyboard.press('Enter');
  await expect(services).toHaveAttribute('aria-pressed', 'true');
  expect(await page.getByRole('dialog', { name: 'New section' }).evaluate((node) => node.scrollWidth <= node.clientWidth + 1)).toBe(true);
  await page.getByRole('button', { name: 'Create section', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Services', exact: true })).toBeVisible();
  const servicesIcon = await page.locator('.q-edit-section', { hasText: 'Services' }).locator('.q-edit-mark path').getAttribute('d');
  expect(servicesIcon).toBeTruthy();

  await page.getByRole('button', { name: 'Edit section Services' }).click();
  await page.getByLabel('Section name').fill('Home services');
  const editPicker = page.getByRole('group', { name: 'Choose section icon' });
  await expect(editPicker.getByRole('button', { name: 'Services', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(editPicker.getByRole('button', { name: 'Home', exact: true })).toHaveAttribute('aria-pressed', 'false');
  const climate = editPicker.getByRole('button', { name: 'Climate', exact: true });
  await climate.focus();
  await page.keyboard.press('Enter');
  await expect(climate).toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('button', { name: 'Save changes', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Home services', exact: true })).toBeVisible();
  await expect(page.locator('.q-edit-section', { hasText: 'Home services' }).locator('.q-edit-mark path')).not.toHaveAttribute('d', servicesIcon!);
  await page.getByRole('button', { name: 'Done', exact: true }).click();
  await expect(ui.home.area(page, 'Home services').locator('.q-section-mark path')).toBeVisible();

  await page.getByRole('tab', { name: 'All devices' }).click();
  const dialog = await openGroups(page);
  await expect(dialog.getByRole('button', { name: /Home services/ })).toHaveCount(0);
  await expect(dialog.getByRole('button', { name: /Services/ })).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Done', exact: true }).click();

  await page.getByRole('tab', { name: 'Rooms' }).click();
  await page.getByRole('button', { name: 'Edit layout' }).click();
  await page.getByRole('button', { name: 'Delete Home services' }).click();
  const confirm = page.getByRole('dialog', { name: 'Delete Home services?' });
  await expect(confirm).toContainText('Devices, integrations, saved results and device groups are kept');
  await confirm.getByRole('button', { name: 'Delete section', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Home services', exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Done', exact: true }).click();
  await page.getByRole('tab', { name: 'All devices' }).click();
  const reopened = await openGroups(page);
  await expect(reopened.getByRole('button', { name: /Home services/ })).toHaveCount(0);
});

test('Device group rename and icon changes leave Home sections untouched', async ({ page }) => {
  await signIn(page, ui.home.path);
  await page.getByRole('tab', { name: /All devices/ }).click();
  const dialog = await openGroups(page);
  await dialog.getByRole('button', { name: /Test Area 1/ }).click();
  await dialog.getByRole('button', { name: 'Rename', exact: true }).click();
  await dialog.getByLabel('Device group name').fill('Renamed group');
  await dialog.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dialog.getByRole('heading', { name: 'Renamed group' })).toBeVisible();
  await dialog.getByRole('button', { name: 'Change icon', exact: true }).click();
  await dialog.getByRole('group', { name: 'Choose icon for Renamed group' }).getByRole('button', { name: 'Garden', exact: true }).click();
  await dialog.getByRole('button', { name: 'Done', exact: true }).click();
  await page.getByRole('tab', { name: 'Rooms' }).click();
  await expect(ui.home.area(page, 'Test Area 1')).toBeVisible();
  await expect(ui.home.area(page, 'Renamed group')).toHaveCount(0);
});

test('mobile Device groups dialog fits without horizontal overflow', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page, '/groupdashboard?lens=devices');
  const dialog = await openGroups(page);
  await expect(dialog.getByRole('button', { name: /Ungrouped/ })).toBeVisible();
  await dialog.getByRole('button', { name: /Ungrouped/ }).click();
  await expect(dialog.getByLabel('Search devices')).toBeVisible();
  expect(await page.locator('html').evaluate((html) => html.scrollWidth <= html.clientWidth)).toBe(true);
  expect(await dialog.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true);
});
