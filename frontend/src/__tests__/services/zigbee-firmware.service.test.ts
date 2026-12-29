import { checkDeviceFirmware, FirmwareCheckError } from '@/services/zigbee-firmware.service';

afterEach(() => jest.restoreAllMocks());

test('posts one device check with auth and mutation marker', async () => {
  const fetch = jest
    .spyOn(global, 'fetch')
    .mockResolvedValue(new Response(JSON.stringify({ deviceId: '0x1', status: 'checking' }), { status: 202 }));
  await expect(checkDeviceFirmware('0x1')).resolves.toBeUndefined();
  const [url, options] = fetch.mock.calls[0];
  expect(String(url)).toContain('/zigbee/firmware/check');
  expect(options).toMatchObject({
    method: 'POST',
    credentials: 'include',
    headers: expect.objectContaining({ 'X-NodeHerder-Request': '1' }),
    body: JSON.stringify({ deviceId: '0x1' }),
  });
});

test('maps 401 to bounded unauthorized guidance', async () => {
  jest
    .spyOn(global, 'fetch')
    .mockResolvedValueOnce(new Response(JSON.stringify({ error: 'missing token' }), { status: 401 }));
  await expect(checkDeviceFirmware('0x1')).rejects.toMatchObject({
    category: 'unauthorized',
    message: expect.stringContaining('Sign in again'),
  });
});

test.each([
  ['not_supported', 409, 'OTA support'],
  ['device_updating', 409, 'already in progress'],
  ['check_in_progress', 409, 'already running'],
  ['rate_limited', 429, 'Wait a few seconds'],
  ['too_many_requests', 429, 'Too many firmware checks'],
  ['mqtt_unavailable', 503, 'MQTT'],
])('maps %s to an actionable message', async (category, status, text) => {
  jest
    .spyOn(global, 'fetch')
    .mockResolvedValueOnce(new Response(JSON.stringify({ error: category }), { status }));
  await expect(checkDeviceFirmware('0x1')).rejects.toMatchObject({
    category,
    message: expect.stringContaining(text),
  });
});

test('falls back safely for unknown categories and unreadable bodies', async () => {
  jest.spyOn(global, 'fetch').mockResolvedValueOnce(new Response('not json', { status: 500 }));
  await expect(checkDeviceFirmware('0x1')).rejects.toMatchObject({
    category: 'http_500',
    message: 'Could not complete the firmware request. Try again.',
  });
  jest
    .spyOn(global, 'fetch')
    .mockResolvedValueOnce(new Response(JSON.stringify({ error: 'private_detail' }), { status: 503 }));
  const failure = await checkDeviceFirmware('0x1').catch((error) => error);
  expect(failure).toBeInstanceOf(FirmwareCheckError);
  expect(failure.category).toBe('private_detail');
  expect(failure.message).not.toContain('private_detail');
});

test('maps network failures to offline and preserves abort errors', async () => {
  jest.spyOn(global, 'fetch').mockRejectedValueOnce(new TypeError('failed'));
  await expect(checkDeviceFirmware('0x1')).rejects.toMatchObject({ category: 'offline' });

  const aborted = new DOMException('cancelled', 'AbortError');
  jest.spyOn(global, 'fetch').mockRejectedValueOnce(aborted);
  await expect(checkDeviceFirmware('0x1', new AbortController().signal)).rejects.toBe(aborted);
});

test('posts install and abort requests to their standalone endpoints with guards', async () => {
  const {
    abortDeviceFirmwareUpdate,
    requestDeviceFirmwareUpdate,
  } = jest.requireActual('@/services/zigbee-firmware.service') as typeof import('@/services/zigbee-firmware.service');
  const fetch = jest
    .spyOn(global, 'fetch')
    .mockResolvedValue(new Response(JSON.stringify({ deviceId: '0x1', status: 'requesting' }), { status: 202 }));
  await expect(requestDeviceFirmwareUpdate('0x1')).resolves.toBeUndefined();
  expect(String(fetch.mock.calls[0][0])).toMatch(/\/zigbee\/firmware\/update$/);
  expect(fetch.mock.calls[0][1]).toMatchObject({
    method: 'POST',
    credentials: 'include',
    headers: expect.objectContaining({ 'X-NodeHerder-Request': '1' }),
    body: JSON.stringify({ deviceId: '0x1' }),
  });
  fetch.mockResolvedValueOnce(new Response(JSON.stringify({ deviceId: '0x1', status: 'aborting' }), { status: 202 }));
  await expect(abortDeviceFirmwareUpdate('0x1')).resolves.toBeUndefined();
  expect(String(fetch.mock.calls[1][0])).toMatch(/\/zigbee\/firmware\/update\/abort$/);
});

test.each([
  ['update_not_available', 409, 'No firmware update'],
  ['update_busy', 409, 'Another firmware update'],
  ['battery_low', 409, '70%'],
  ['abort_not_allowed', 409, 'not currently updating'],
  ['abort_in_progress', 409, 'abort request'],
])('maps install/abort error %s to actionable copy', async (category, status, text) => {
  const { requestDeviceFirmwareUpdate } = jest.requireActual(
    '@/services/zigbee-firmware.service'
  ) as typeof import('@/services/zigbee-firmware.service');
  jest
    .spyOn(global, 'fetch')
    .mockResolvedValueOnce(new Response(JSON.stringify({ error: category }), { status }));
  await expect(requestDeviceFirmwareUpdate('0x1')).rejects.toMatchObject({
    category,
    message: expect.stringContaining(text),
  });
});
