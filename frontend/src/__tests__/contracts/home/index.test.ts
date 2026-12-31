import { parseHomeLayout, parseLegacyHomeGroups } from '@/contracts/home';

const valid = () => ({
  version: 1,
  revision: 0,
  etag: '"test"',
  blocks: [
    {
      id: 'kitchen',
      kind: 'group',
      name: 'Test Area 2',
      cards: [{ id: 'one', kind: 'device', panel: true, device_id: 'lamp', expose: 'state' }],
    },
  ],
});

test('layout parsing owns references and preserves false panel choices and empty arrays', () => {
  const raw = valid();
  raw.blocks[0].cards[0].panel = false;
  const layout = parseHomeLayout(raw);
  layout.blocks[0].cards[0].panel = true;
  expect(raw.blocks[0].cards[0].panel).toBe(false);
  expect(parseHomeLayout({ version: 1, revision: 0, etag: '', blocks: [] }).blocks).toEqual([]);
});

test('group blocks validate and drop legacy group_id while card blocks reject one', () => {
  const raw = valid();
  (raw.blocks[0] as Record<string, unknown>).group_id = 'attic';
  expect(parseHomeLayout(raw).blocks[0]).not.toHaveProperty('group_id');
  for (const legacy of [null, '']) {
    const accepted = valid();
    (accepted.blocks[0] as Record<string, unknown>).group_id = legacy;
    expect(parseHomeLayout(accepted).blocks[0]).not.toHaveProperty('group_id');
  }
  for (const legacy of [{}, 42, 'x'.repeat(300), 'Bad\u0000']) {
    const malformed = valid();
    (malformed.blocks[0] as Record<string, unknown>).group_id = legacy;
    expect(() => parseHomeLayout(malformed)).toThrow();
  }
  expect(() =>
    parseHomeLayout({
      version: 1,
      revision: 0,
      etag: '',
      blocks: [{ id: 'card', kind: 'card', name: '', group_id: 'attic', cards: [{ id: 'one', kind: 'device', panel: true, device_id: 'lamp', expose: 'state' }] }],
    })
  ).toThrow();
});

test('group blocks own their section icon without a binding while card blocks reject one', () => {
  const raw = valid();
  (raw.blocks[0] as Record<string, unknown>).icon = 'services';
  expect(parseHomeLayout(raw).blocks[0]).toMatchObject({ icon: 'services' });
  expect(parseHomeLayout(raw).blocks[0]).not.toHaveProperty('group_id');
  const legacy = valid();
  (legacy.blocks[0] as Record<string, unknown>).group_id = 'kitchen';
  (legacy.blocks[0] as Record<string, unknown>).icon = 'kitchen';
  expect(parseHomeLayout(legacy).blocks[0]).toMatchObject({ icon: 'kitchen' });
  expect(parseHomeLayout(legacy).blocks[0]).not.toHaveProperty('group_id');
  expect(() => parseHomeLayout({ ...raw, blocks: [{ ...raw.blocks[0], icon: 'Bad Icon' }] })).toThrow();
  const optional = valid();
  const nullIcon = parseHomeLayout({ ...optional, blocks: [{ ...optional.blocks[0], icon: null }] });
  expect(nullIcon.blocks[0].icon).toBeUndefined();
  const card = parseHomeLayout({
    version: 1,
    revision: 0,
    etag: '',
    blocks: [{ id: 'card', kind: 'card', name: '', icon: '', cards: [{ id: 'one', kind: 'device', panel: true, device_id: 'lamp', expose: 'state' }] }],
  });
  expect(card.blocks[0].icon).toBeUndefined();
  expect(() =>
    parseHomeLayout({
      version: 1,
      revision: 0,
      etag: '',
      blocks: [{ id: 'card', kind: 'card', name: '', icon: 'garden', cards: [{ id: 'one', kind: 'device', panel: true, device_id: 'lamp', expose: 'state' }] }],
    })
  ).toThrow();
});

test('two Home sections still require distinct names and legacy bindings do not collide', () => {
  const raw = valid();
  raw.blocks.push({ id: 'second', kind: 'group', name: 'Second', group_id: 'kitchen', cards: [] } as never);
  expect(parseHomeLayout(raw).blocks).toHaveLength(2);
  const duplicate = valid();
  duplicate.blocks.push({ id: 'second', kind: 'group', name: 'test area 2', cards: [] } as never);
  expect(() => parseHomeLayout(duplicate)).toThrow();
});

test('presence cards decode with a device reference and no expose', () => {
  const raw = valid();
  raw.blocks[0].cards.push({ id: 'presence', kind: 'presence', panel: true, device_id: 'radar' } as never);
  const layout = parseHomeLayout(raw);
  expect(layout.blocks[0].cards[1]).toEqual({ id: 'presence', panel: true, kind: 'presence', device_id: 'radar' });
});

test('presence overview cards decode without any source reference', () => {
  const raw = {
    version: 1, revision: 0, etag: '', blocks: [{ id: 'b', kind: 'group', name: 'Area', cards: [
      { id: 'overview', kind: 'presence_overview', panel: true },
    ] }],
  };
  expect(parseHomeLayout(raw).blocks[0].cards[0]).toEqual({ id: 'overview', panel: true, kind: 'presence_overview' });
});

test('presence cards reject mixed device, expose and integration references', () => {
  const base = { version: 1, revision: 0, etag: '', blocks: [{ id: 'b', kind: 'group', name: 'Area', cards: [] }] };
  for (const extra of [
    { expose: 'occupied' },
    { instance_id: 'instance' },
    { resource_id: 'resource' },
    { service_id: 'service' },
  ]) {
    const raw = {
      ...base,
      blocks: [{ ...base.blocks[0], cards: [{ id: 'p', kind: 'presence', panel: true, device_id: 'radar', ...extra }] }],
    };
    expect(() => parseHomeLayout(raw)).toThrow();
  }
});

test('text ingress uses server byte bounds and full Unicode control checks', () => {
  const raw = valid();
  raw.blocks[0].name = '🏠'.repeat(60);
  expect(parseHomeLayout(raw).blocks[0].name).toBe(raw.blocks[0].name);
  raw.blocks[0].id = '🏠'.repeat(65);
  expect(() => parseHomeLayout(raw)).toThrow();
  raw.blocks[0].id = 'group';
  raw.blocks[0].name = 'Test Area 2\u0085';
  expect(() => parseHomeLayout(raw)).toThrow();
});

test.each([
  null,
  {},
  { ...valid(), blocks: null },
  { ...valid(), version: 2 },
  { ...valid(), revision: 1.5 },
  { ...valid(), blocks: [...valid().blocks, ...valid().blocks] },
  { ...valid(), blocks: [{ ...valid().blocks[0], cards: [{ ...valid().blocks[0].cards[0], panel: null }] }] },
  {
    ...valid(),
    blocks: [{ ...valid().blocks[0], cards: [{ ...valid().blocks[0].cards[0], instance_id: 'private' }] }],
  },
  { ...valid(), blocks: [{ ...valid().blocks[0], cards: [{ ...valid().blocks[0].cards[0], kind: 'script' }] }] },
])('rejects malformed/ambiguous wire state %p', (value) => {
  expect(() => parseHomeLayout(value)).toThrow();
});

test('legacy conversion ingress rejects null, duplicate values and unsafe order before mutation', () => {
  const good = {
    'Test Area 2': { name: 'Test Area 2', deviceGroup: { lamp: { deviceId: 'lamp', exposes: ['state'] } }, order: 0 },
  };
  expect(parseLegacyHomeGroups(good)).toEqual(good);
  for (const value of [
    null,
    { 'Test Area 2': null },
    { 'Test Area 2': { ...good['Test Area 2'], order: 0.5 } },
    { 'Test Area 2': { ...good['Test Area 2'], deviceGroup: { lamp: { deviceId: 'other', exposes: ['state'] } } } },
  ])
    expect(() => parseLegacyHomeGroups(value)).toThrow();
});

test.each([null, false, 0])('rejects non-string fields from another reference kind: %p', (value) => {
  const raw = valid();
  const card = { ...raw.blocks[0].cards[0], instance_id: value };
  expect(() => parseHomeLayout({ ...raw, blocks: [{ ...raw.blocks[0], cards: [card] }] })).toThrow(
    'Mixed Home references'
  );
});


test('card sizes are bounded to device placements in groups and at most one featured per group', () => {
  const deviceCard = (id: string, size: string) => ({ id, kind: 'device', panel: true, size, device_id: 'lamp', expose: 'state' });
  const groupWith = (cards: unknown[]) => ({
    ...valid(),
    blocks: [{ id: 'kitchen', kind: 'group', name: 'Test Area 2', cards }],
  });
  expect(parseHomeLayout(groupWith([deviceCard('one', 'featured'), deviceCard('two', 'tall')])).blocks[0].cards[0]).toMatchObject({
    size: 'featured',
  });

  const cases: Record<string, unknown> = {
    'unknown size': groupWith([deviceCard('one', 'giant')]),
    'two featured': groupWith([deviceCard('one', 'featured'), deviceCard('two', 'featured')]),
    'size on integration card': groupWith([
      { id: 'one', kind: 'waste_summary', panel: true, size: 'compact', instance_id: 'i', resource_id: 'r' },
    ]),
    'size on standalone card': {
      ...valid(),
      blocks: [{ id: 'solo', kind: 'card', name: '', cards: [deviceCard('one', 'compact')] }],
    },
  };
  for (const [name, raw] of Object.entries(cases)) {
    expect(() => parseHomeLayout(raw)).toThrow();
    expect(name).toBeTruthy();
  }
});
