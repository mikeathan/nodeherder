import { test, expect, signIn } from './support/fixtures';
import { MOCK } from './support/mock';

// Spec 073: the panel detail sheet is usable on a phone as well as a wall tablet.
test('panel details fit a 390 px screen, expose a full-device link and return focus', { tag: '@responsive' }, async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = 'online';
    light.exposes.state.data = 'ON';
    light.exposes.brightness.data = 184;
    await route.fulfill({ response, json: body });
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page, '/panel');
  await page.getByRole('tab', { name: 'living room group', exact: true }).click();
  const card = page.locator('.pb').filter({ hasText: MOCK.livingRoomLight.name }).first();
  const opener = card.locator('.pb-open');
  await opener.click();

  const sheet = page.getByRole('dialog', { name: `${MOCK.livingRoomLight.name} details` });
  await expect(sheet).toBeVisible();
  const box = (await sheet.boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.width).toBeLessThanOrEqual(390);
  expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false);

  const full = sheet.getByRole('link', { name: 'Open full device' });
  await expect(full).toBeVisible();
  const target = await full.getAttribute('href');
  expect(target).toBe(`/devicepage/${MOCK.livingRoomLight.id}`);
  const fullBox = (await full.boundingBox())!;
  expect(fullBox.height).toBeGreaterThanOrEqual(44);
  expect(fullBox.height).toBeLessThanOrEqual(72);

  await sheet.getByRole('button', { name: 'Close details' }).click();
  await expect(sheet).toHaveCount(0);
  await expect(opener).toBeFocused();
});

test('offline details keep the last-known reading', { tag: '@responsive' }, async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = 'offline';
    light.last_seen = new Date().toISOString();
    light.exposes.brightness.data = 184;
    await route.fulfill({ response, json: body });
  });
  await signIn(page, '/panel');
  await page.getByRole('tab', { name: 'living room group', exact: true }).click();
  const card = page.locator('.pb').filter({ hasText: MOCK.livingRoomLight.name }).first();
  await expect(card.locator('.pb-status')).toHaveText('Offline');
  await card.locator('.pb-open').click();

  const sheet = page.getByRole('dialog', { name: `${MOCK.livingRoomLight.name} details` });
  await expect(sheet.locator('.nh-ps-state')).toContainText('Offline');
  await expect(sheet.locator('.nh-ps-kicker')).toHaveText('Last known');
  await expect(sheet.locator('.nh-ps-hero strong')).toHaveText('72 %');
});

test('unknown availability is not labelled removed', { tag: '@responsive' }, async ({ page }) => {
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = 'unknown';
    light.exposes.state.data = 'ON';
    await route.fulfill({ response, json: body });
  });
  await signIn(page, '/panel');
  await page.getByRole('tab', { name: 'living room group', exact: true }).click();
  const card = page.locator('.pb').filter({ hasText: MOCK.livingRoomLight.name }).first();
  await expect(card.locator('.pb-status')).toHaveText('Unknown');
  await card.locator('.pb-open').click();

  const sheet = page.getByRole('dialog', { name: `${MOCK.livingRoomLight.name} details` });
  await expect(sheet.locator('.nh-ps-state')).toContainText('Unknown');
  await expect(sheet.locator('.nh-ps-state')).not.toContainText('Removed');
});
