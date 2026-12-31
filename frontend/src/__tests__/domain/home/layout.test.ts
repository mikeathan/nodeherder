import type { HomeLayout } from '@/types/home';
import {
  addHomeCards,
  homeAreaNameError,
  homeCardSizeError,
  homeCardSizeOptions,
  nameHomeArea,
  reorderHomeBlocks,
  reorderHomeCards,
  withoutHomeBlock,
  homeSourceKey,
  moveHomeBlock,
  moveHomeCard,
  withoutHomeCard,
} from '@/domain/home/layout';

const layout = (): HomeLayout => ({
  version: 1,
  revision: 1,
  etag: '"layout"',
  blocks: [
    {
      id: 'kitchen',
      kind: 'group',
      name: 'Test Area 2',
      cards: [{ id: 'lamp', kind: 'device', device_id: 'device', expose: 'state', panel: true }],
    },
    {
      id: 'standalone',
      kind: 'card',
      name: '',
      cards: [
        {
          id: 'black',
          kind: 'waste_service',
          instance_id: 'bins',
          resource_id: 'calendar',
          service_id: 'black',
          panel: true,
        },
      ],
    },
    { id: 'garden', kind: 'group', name: 'Garden', cards: [] },
  ],
});

test('moves individual cards atomically without mutating accepted source/order', () => {
  const current = layout();
  const before = structuredClone(current);
  const moved = moveHomeCard(current, 'black', 'garden', false);
  expect(moved.blocks.map((block) => block.id)).toEqual(['kitchen', 'garden']);
  expect(moved.blocks[1].cards[0]).toMatchObject({ id: 'black', panel: false, service_id: 'black' });
  expect(current).toEqual(before);
  expect(homeSourceKey(moved.blocks[1].cards[0])).toBe(homeSourceKey(current.blocks[1].cards[0]));
  const direct = moveHomeCard(moved, 'black', null, true);
  expect(direct.blocks.at(-1)).toMatchObject({ kind: 'card', name: '', cards: [{ id: 'black', panel: true }] });
});

test('visibility-only standalone changes never recreate or reorder the card block', () => {
  const current = layout();
  const next = moveHomeCard(current, 'black', null, false);
  expect(next.blocks.map((block) => block.id)).toEqual(current.blocks.map((block) => block.id));
  expect(next.blocks[1].cards[0].panel).toBe(false);
  expect(withoutHomeCard(current, 'black').blocks.map((block) => block.id)).toEqual(['kitchen', 'garden']);
  expect(moveHomeBlock(current, 0, 2).blocks.map((block) => block.id)).toEqual(['standalone', 'garden', 'kitchen']);
});

test('area/card commands own proposals and reject transient reorder membership', () => {
  const current = layout();
  const before = structuredClone(current);
  const card = current.blocks[0].cards[0];
  expect(addHomeCards(current, 'garden', [card, card]).blocks[2].cards).toHaveLength(1);
  expect(nameHomeArea(current, 'Lounge', 'kitchen').blocks[0]).toMatchObject({ id: 'kitchen', name: 'Lounge' });
  const created = nameHomeArea(current, 'Services', undefined, 'services');
  expect(created.blocks.at(-1)).toMatchObject({ kind: 'group', name: 'Services', icon: 'services' });
  const createdId = created.blocks.at(-1)!.id;
  expect(nameHomeArea(created, 'Services', createdId, 'home').blocks.at(-1)).not.toHaveProperty('icon');
  expect(nameHomeArea(created, 'Home services', createdId).blocks.at(-1)).toMatchObject({ name: 'Home services', icon: 'services' });
  expect(reorderHomeBlocks(current, ['garden', 'standalone', 'kitchen']).blocks[0].id).toBe('garden');
  expect(reorderHomeBlocks(current, ['kitchen'])).toEqual(current);
  expect(reorderHomeBlocks(current, ['garden', 'garden', 'kitchen'])).toEqual(current);
  expect(reorderHomeCards(current, 'kitchen', ['unknown'])).toEqual(current);
  expect(withoutHomeBlock(current, 'kitchen').blocks.map((block) => block.id)).toEqual(['standalone', 'garden']);
  expect(homeAreaNameError(current, 'Garden')).toBe('A section already has this name.');
  expect(homeAreaNameError(current, 'Test Area 2', 'kitchen')).toBeNull();
  expect(current).toEqual(before);
});

test('presence identity is the whole device, not one of its values', () => {
  expect(homeSourceKey({ kind: 'presence', device_id: 'radar' })).not.toBe(
    homeSourceKey({ kind: 'device', device_id: 'radar', expose: 'target_active' })
  );
  expect(homeSourceKey({ kind: 'presence', device_id: 'radar' })).not.toBe(
    homeSourceKey({ kind: 'presence', device_id: 'other' })
  );
});


test('card size belongs to the placement and never to order or source identity', () => {
  const current = layout();
  const before = structuredClone(current);
  const featured = moveHomeCard(current, 'lamp', 'kitchen', true, undefined, 'featured');
  expect(featured.blocks[0].cards[0].size).toBe('featured');
  expect(current).toEqual(before);
  expect(homeSourceKey(featured.blocks[0].cards[0])).toBe(homeSourceKey(current.blocks[0].cards[0]));
  expect(moveHomeCard(featured, 'lamp', 'kitchen', true, undefined, null).blocks[0].cards[0]).not.toHaveProperty('size');

  const options = homeCardSizeOptions(featured.blocks[0].cards[0], featured.blocks[0]);
  expect(options.map((option) => option.value)).toEqual([null, 'featured', 'compact', 'tall', 'wide']);
  expect(homeCardSizeOptions(featured.blocks[1].cards[0], featured.blocks[0])).toEqual([]);
  expect(homeCardSizeOptions(current.blocks[0].cards[0], current.blocks[1])).toEqual([]);
});

test('only one card per group can be featured and invalid size targets stay unchanged', () => {
  const current = layout();
  current.blocks[0].cards.push({ id: 'dial', kind: 'device', device_id: 'dial', expose: 'brightness', panel: true });
  const featured = moveHomeCard(current, 'lamp', 'kitchen', true, undefined, 'featured');
  expect(homeCardSizeError(featured, 'dial', 'featured')).toBe(
    'Only one reading per group can be featured. Choose another featured reading first.'
  );
  expect(homeCardSizeOptions(featured.blocks[0].cards[1], featured.blocks[0]).map((option) => option.value)).toEqual([
    null,
    'compact',
    'tall',
    'wide',
  ]);
  expect(homeCardSizeError(featured, 'lamp', 'featured')).toBeNull();
  expect(homeCardSizeError(featured, 'black', 'compact')).toBe('Only device readings inside a group can change size.');
});

test('moving cards preserves size, applies explicit choices and clears it outside a device group', () => {
  const current = layout();
  current.blocks[0].cards[0].size = 'featured';
  current.blocks[2].cards.push({ id: 'dial', kind: 'device', device_id: 'dial', expose: 'brightness', panel: true });

  const gardenCard = (blocks: HomeLayout['blocks'], id: string) =>
    blocks.flatMap((block) => block.cards).find((card) => card.id === id)!;
  const preserved = moveHomeCard(current, 'lamp', 'garden', true);
  expect(gardenCard(preserved.blocks, 'lamp').size).toBe('featured');
  const switched = moveHomeCard(current, 'lamp', 'garden', true, 0, 'tall');
  expect(gardenCard(switched.blocks, 'lamp').size).toBe('tall');
  const auto = moveHomeCard(current, 'lamp', 'garden', true, 0, null);
  expect(gardenCard(auto.blocks, 'lamp')).not.toHaveProperty('size');
  const standalone = moveHomeCard(current, 'lamp', null, true);
  expect(standalone.blocks.at(-1)?.cards[0]).not.toHaveProperty('size');
  const integration = moveHomeCard(current, 'black', 'garden', true, 0, 'compact');
  expect(gardenCard(integration.blocks, 'black')).not.toHaveProperty('size');
});

test('tall is not offered for binary/long values and drag transfer never duplicates featured', () => {
  const source = layout();
  source.blocks[0].cards.push({ id: 'dial', kind: 'device', device_id: 'dial', expose: 'brightness', panel: true, size: 'featured' });
  source.blocks[0].cards[0].size = 'featured';
  source.blocks[2].cards.push({ id: 'garden-lamp', kind: 'device', device_id: 'lamp2', expose: 'state', panel: true, size: 'featured' });
  expect(homeCardSizeOptions(source.blocks[0].cards[0], source.blocks[0], false).map((option) => option.value)).toEqual([
    null,
    'compact',
    'wide',
  ]);
  const moved = moveHomeCard(source, 'dial', 'garden', true, 0);
  const garden = moved.blocks.find((block) => block.id === 'garden')!;
  expect(garden.cards.find((card) => card.id === 'dial')).not.toHaveProperty('size');
  expect(garden.cards.find((card) => card.id === 'garden-lamp')?.size).toBe('featured');
  expect(moved.blocks[0].cards.find((card) => card.id === 'dial')).toBeUndefined();
});

test('a stale binary featured role does not block numeric Featured and explicit Featured clears the old role', () => {
  const current = layout();
  current.blocks[0].cards = [
    { id: 'smoke', kind: 'device', device_id: 'probe', expose: 'smoke', panel: true, size: 'featured' },
    { id: 'temp', kind: 'device', device_id: 'probe', expose: 'temperature', panel: true },
  ];
  const factsFor = (card: { expose?: string }) =>
    card.expose === 'smoke'
      ? { binary: true, safety: true, shortValue: false }
      : { binary: false, safety: false, shortValue: true };
  expect(
    homeCardSizeOptions(current.blocks[0].cards[1] as never, current.blocks[0], true, true, factsFor as never).map(
      (option) => option.value
    )
  ).toEqual([null, 'featured', 'compact', 'tall', 'wide']);
  expect(
    homeCardSizeError(current, 'temp', 'featured', { binary: false, safety: false, shortValue: true }, factsFor as never)
  ).toBeNull();
  expect(homeCardSizeError(current, 'smoke', 'featured', { binary: true, safety: true, shortValue: false })).toBe(
    'Binary readings cannot be featured.'
  );
  const updated = moveHomeCard(current, 'temp', 'kitchen', true, undefined, 'featured');
  expect(updated.blocks[0].cards.find((card) => card.id === 'temp')?.size).toBe('featured');
  expect(updated.blocks[0].cards.find((card) => card.id === 'smoke')).not.toHaveProperty('size');
});

test('moving explicitly featured to standalone never clears the source group featured card', () => {
  const current = layout();
  current.blocks[0].cards = [
    { id: 'keep', kind: 'device', device_id: 'probe', expose: 'temperature', panel: true, size: 'featured' },
    { id: 'move', kind: 'device', device_id: 'probe', expose: 'humidity', panel: true },
  ];
  const moved = moveHomeCard(current, 'move', null, true, undefined, 'featured');
  expect(moved.blocks[0].cards.find((card) => card.id === 'keep')?.size).toBe('featured');
  expect(moved.blocks.at(-1)?.cards[0]).not.toHaveProperty('size');
});

test('unknown sibling facts do not occupy the Featured slot', () => {
  const current = layout();
  current.blocks[0].cards = [
    { id: 'unknown', kind: 'device', device_id: 'missing', expose: 'state', panel: true, size: 'featured' },
    { id: 'temp', kind: 'device', device_id: 'probe', expose: 'temperature', panel: true },
  ];
  expect(
    homeCardSizeOptions(current.blocks[0].cards[1], current.blocks[0], true, true, () => undefined).map(
      (option) => option.value
    )
  ).toContain('featured');
});
