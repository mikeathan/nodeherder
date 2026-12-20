import { zigbeeNetworkMapApi, ZigbeeNetworkMapError } from '@/services/zigbee-network-map.service';

function stateFixture() {
  return {
    status: 'ready',
    map: {
      nodes: [
        { id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName: 'Coordinator', model: '', manufacturer: '' },
      ],
      links: [],
    },
    updatedAt: '2026-12-20T12:00:00Z',
  };
}

afterEach(() => jest.restoreAllMocks());

test('reads map state with auth and validates the payload', async () => {
  const fetch = jest
    .spyOn(global, 'fetch')
    .mockResolvedValue(new Response(JSON.stringify(stateFixture()), { status: 200 }));
  await expect(zigbeeNetworkMapApi.read()).resolves.toEqual(stateFixture());
  expect(fetch.mock.calls[0][1]).toMatchObject({ method: 'GET', credentials: 'include' });
});

test('refresh sends the mutation marker and returns requesting state', async () => {
  const fetching = { status: 'requesting', requestedAt: '2026-12-20T12:00:00Z' };
  const fetch = jest
    .spyOn(global, 'fetch')
    .mockResolvedValue(new Response(JSON.stringify(fetching), { status: 202 }));
  await expect(zigbeeNetworkMapApi.refresh()).resolves.toEqual(fetching);
  expect(fetch.mock.calls[0][1]).toMatchObject({
    method: 'POST',
    credentials: 'include',
    headers: expect.objectContaining({ 'X-NodeHerder-Request': '1' }),
  });
});

test.each(['read', 'refresh'] as const)('maps a 401 auth-middleware body to bounded unauthorized guidance for %s', async (operation) => {
  jest.spyOn(global, 'fetch').mockResolvedValueOnce(
    new Response(JSON.stringify({ error: 'missing token' }), { status: 401 })
  );
  const request = operation === 'read' ? zigbeeNetworkMapApi.read() : zigbeeNetworkMapApi.refresh();
  await expect(request).rejects.toMatchObject({
    category: 'unauthorized',
    message: expect.stringContaining('Sign in again'),
  });
});

test('maps refresh error categories to bounded actionable messages', async () => {
  jest.spyOn(global, 'fetch').mockResolvedValueOnce(
    new Response(JSON.stringify({ error: 'mqtt_unavailable' }), { status: 503 })
  );
  await expect(zigbeeNetworkMapApi.refresh()).rejects.toMatchObject({
    category: 'mqtt_unavailable',
    message: expect.stringContaining('MQTT'),
  });
  jest.spyOn(global, 'fetch').mockResolvedValueOnce(
    new Response(JSON.stringify({ error: 'request_in_progress' }), { status: 409 })
  );
  await expect(zigbeeNetworkMapApi.refresh()).rejects.toMatchObject({
    category: 'request_in_progress',
  });
});

test('rejects malformed success payloads without partial state', async () => {
  for (const payload of [null, { status: 'ready' }, { status: 'ready', map: [] }]) {
    jest.spyOn(global, 'fetch').mockResolvedValueOnce(
      new Response(JSON.stringify(payload), { status: 200 })
    );
    await expect(zigbeeNetworkMapApi.read()).rejects.toBeInstanceOf(ZigbeeNetworkMapError);
  }
});

test('preserves abort errors and maps network failures', async () => {
  const aborted = new DOMException('cancelled', 'AbortError');
  jest.spyOn(global, 'fetch').mockRejectedValueOnce(aborted);
  await expect(zigbeeNetworkMapApi.read()).rejects.toBe(aborted);

  jest.spyOn(global, 'fetch').mockRejectedValueOnce(new TypeError('failed'));
  await expect(zigbeeNetworkMapApi.read()).rejects.toMatchObject({
    category: 'offline',
  });
});
