import { parseZigbeeNetworkMapState } from '@/contracts/zigbee-network-map';

function stateFixture() {
  return {
    status: 'ready',
    map: {
      nodes: [
        { id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName: 'Coordinator', model: 'CC1352P_2', manufacturer: 'Texas Instruments' },
        { id: '0x0000000000000009', networkAddress: 9, type: 'router', friendlyName: 'Hall light', model: 'Bulb', manufacturer: 'Ikea' },
        { id: '0x0000000000000013', networkAddress: 19, type: 'end_device', friendlyName: '', model: '', manufacturer: '' },
      ],
      links: [
        { source: '0x0000000000000000', target: '0x0000000000000009', lqi: 142 },
        { source: '0x0000000000000009', target: '0x0000000000000013', lqi: 42 },
      ],
    },
    updatedAt: '2026-12-20T12:00:00Z',
  };
}

test('parses a valid map state and normalizes mixed-case addresses', () => {
  const parsed = parseZigbeeNetworkMapState({
    ...stateFixture(),
    map: {
      ...stateFixture().map,
      nodes: stateFixture().map.nodes.map((node, index) =>
        index === 0 ? { ...node, id: '0x00000000000000AA' } : node
      ),
      links: stateFixture().map.links.map((link, index) =>
        index === 0 ? { ...link, source: '0x00000000000000AA' } : link
      ),
    },
  });
  expect(parsed?.map?.nodes[0].id).toBe('0x00000000000000aa');
  expect(parsed?.map?.nodes[2].friendlyName).toBe('');
  expect(parsed?.map?.links[1].lqi).toBe(42);
});

test('accepts absent map/optional fields and requesting/failed states', () => {
  expect(parseZigbeeNetworkMapState({ status: 'idle' })).toEqual({ status: 'idle' });
  expect(parseZigbeeNetworkMapState({ status: 'requesting', requestedAt: '2026-12-20T12:00:00Z' })).toEqual({
    status: 'requesting',
    requestedAt: '2026-12-20T12:00:00Z',
  });
  expect(parseZigbeeNetworkMapState({ status: 'failed', error: 'timeout' })).toEqual({
    status: 'failed',
    error: 'timeout',
  });
});

test('rejects malformed or over-limit payloads rather than publishing partial state', () => {
  const base = stateFixture();
  const cases: unknown[] = [
    null,
    {},
    { status: 'broken' },
    { ...base, updatedAt: 'not-a-date' },
    { ...base, error: 'secret value' },
    { ...base, map: { ...base.map, nodes: [] } },
    { ...base, map: { ...base.map, nodes: base.map.nodes.slice(0, 2) } },
    { ...base, map: { ...base.map, links: [...base.map.links, { source: base.map.nodes[0].id, target: '0xbeef', lqi: 20 }] } },
    { ...base, map: { ...base.map, links: [{ ...base.map.links[0], lqi: 256 }] } },
    { ...base, map: { ...base.map, nodes: [...base.map.nodes, { ...base.map.nodes[0] }] } },
    { ...base, map: { ...base.map, nodes: base.map.nodes.map((node) => ({ ...node, type: 'mystery' })) } },
    { ...base, map: { ...base.map, nodes: base.map.nodes.map((node) => ({ ...node, friendlyName: 'bad\u0007name' })) } },
    { ...base, map: { ...base.map, links: [{ ...base.map.links[0], lqi: 1.5 }] } },
    { ...base, map: { ...base.map, nodes: base.map.nodes.map((node) => ({ ...node, networkAddress: 65536 })) } },
  ];
  for (const value of cases) expect(parseZigbeeNetworkMapState(value)).toBeNull();
});

test('bounds text to 128 Unicode code points including astral characters', () => {
  const base = stateFixture();
  const atLimit = '😀'.repeat(128);
  const nodes = base.map.nodes.map((node, index) =>
    index === 0 ? { ...node, friendlyName: atLimit } : node
  );
  expect(parseZigbeeNetworkMapState({ ...base, map: { ...base.map, nodes } })?.map?.nodes[0].friendlyName).toBe(atLimit);
  const overLimit = '😀'.repeat(129);
  const overNodes = base.map.nodes.map((node, index) =>
    index === 0 ? { ...node, friendlyName: overLimit } : node
  );
  expect(parseZigbeeNetworkMapState({ ...base, map: { ...base.map, nodes: overNodes } })).toBeNull();
});

test('ignores unknown extra fields while keeping the canonical shape', () => {
  const parsed = parseZigbeeNetworkMapState({
    ...stateFixture(),
    extra: 'ignored',
    map: {
      ...stateFixture().map,
      nodes: stateFixture().map.nodes.map((node) => ({ ...node, extra: 'ignored' })),
    },
  });
  expect(parsed).not.toBeNull();
  expect(parsed).not.toHaveProperty('extra');
  expect(parsed?.map?.nodes[0]).not.toHaveProperty('extra');
});
