import { test, expect, signIn } from './support/fixtures';
import { MOCK } from './support/mock';

test('panel card opens details without a command and keeps confirmed power state', async ({ page }) => {
  const commands: { id: string; name: string; value: unknown }[] = [];
  let confirm!: () => void;
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
    light.availability = 'online';
    light.exposes.state.data = 'ON';
    light.exposes.brightness.data = 184;
    await route.fulfill({ response, json: body });
  });
  await page.routeWebSocket('ws://localhost:4110/ws', (socket) => {
    socket.onMessage((raw) => {
      const frame = JSON.parse(String(raw));
      if (frame.type === 'deviceSetValue') commands.push(frame.payload);
    });
    confirm = () => socket.send(JSON.stringify({ type: 'deviceUpdated', payload: {
      id: MOCK.livingRoomLight.id, data: { state: commands[0].value },
    } }));
  });
  await signIn(page, '/panel');
  await page.getByRole('tab', { name: 'living room group', exact: true }).click();
  const card = page.locator('.pb').filter({ hasText: MOCK.livingRoomLight.name }).first();
  const open = card.locator('.pb-open');
  const power = card.locator('.pb-power');

  // Opening details must not send a command, and closing returns focus to the card.
  await open.click();
  const sheet = page.getByRole('dialog', { name: `${MOCK.livingRoomLight.name} details` });
  await expect(sheet).toBeVisible();
  await expect(sheet.getByRole('link', { name: 'Open full device' })).toBeVisible();
  expect(commands).toHaveLength(0);
  await sheet.getByRole('button', { name: 'Close details' }).click();
  await expect(sheet).toHaveCount(0);
  await expect(open).toBeFocused();

  // The dedicated power control keeps the existing one-command, confirmed-state behaviour.
  const before = await card.locator('.pb-txt').innerText();
  await power.click();
  await expect(power).toHaveAttribute('aria-busy', 'true');
  await expect(power).toHaveAttribute('aria-pressed', 'true');
  await expect(card.locator('.pb-txt')).toHaveText(before);
  await expect(power).toHaveCSS('animation-name', 'none');
  await expect(card.getByText(/Sending|Waiting for device confirmation/)).toHaveCount(0);
  await expect.poll(() => commands.length).toBe(1);
  expect(commands[0]).toEqual({ id: MOCK.livingRoomLight.id, name: 'state', value: 'OFF' });
  confirm();
  await expect(power).toHaveAttribute('aria-pressed', 'false');
  await expect(card.locator('.pb-txt')).toHaveText('Off');
});
