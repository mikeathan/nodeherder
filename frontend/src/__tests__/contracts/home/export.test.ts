import { parseHomeExport, serializeHomeExport } from '@/contracts/home/export';
import type { HomeLayout } from '@/types/home';

const current = (): HomeLayout => ({
  version: 1,
  revision: 7,
  etag: 'current',
  blocks: [
    {
      id: 'area',
      kind: 'group',
      name: 'Test Area 2',
      cards: [{ id: 'private', kind: 'waste_summary', instance_id: 'bins', resource_id: 'calendar', panel: false }],
    },
  ],
});

test('Home import uses the captured accepted revision, not metadata supplied by the file', () => {
  const exported = JSON.parse(serializeHomeExport({ ...current(), revision: 1, etag: 'old' }));
  const proposal = parseHomeExport(exported, current());
  expect(proposal).toMatchObject({ etag: 'current', revision: 7 });
  expect(proposal.blocks[0].cards[0]).toMatchObject({ id: 'private', panel: false });
  expect(Object.keys(exported.layout.blocks[0].cards[0]).sort()).toEqual([
    'id',
    'instance_id',
    'kind',
    'panel',
    'resource_id',
  ]);
});

test('legacy import preserves integration placements displaced by the device-only export', () => {
  const accepted = current();
  const proposal = parseHomeExport({ dashboardGroups: { Garden: { name: 'Garden', deviceGroup: {} } } }, accepted);
  expect(proposal.blocks[0].name).toBe('Garden');
  expect(proposal.blocks[1]).toMatchObject({ kind: 'card', cards: [{ id: 'private', panel: false }] });
  expect(accepted.blocks[0].name).toBe('Test Area 2');
  expect(() => parseHomeExport({ format: 'unsupported', layout: accepted }, accepted)).toThrow();
  expect(() => parseHomeExport({ dashboardGroups: { Garden: null } }, accepted)).toThrow();
});


test('device card size survives export/import but is rejected outside group device placements', () => {
  const source = current();
  source.blocks[0].cards = [
    { id: 'reading', kind: 'device', panel: true, size: 'featured', device_id: 'probe', expose: 'temperature' },
  ];
  const proposal = parseHomeExport(JSON.parse(serializeHomeExport(source)), current());
  expect(proposal.blocks[0].cards[0]).toMatchObject({ id: 'reading', size: 'featured' });

  const duplicate = JSON.parse(serializeHomeExport(source));
  duplicate.layout.blocks[0].cards.push({
    id: 'second', kind: 'device', panel: true, size: 'featured', device_id: 'probe', expose: 'humidity',
  });
  expect(() => parseHomeExport(duplicate, current())).toThrow('Duplicate featured Home card');
});

test('legacy area import preserves accepted card size for matching device placements', () => {
  const accepted = current();
  accepted.blocks[0] = {
    id: 'living',
    kind: 'group',
    name: 'Living room',
    cards: [{ id: 'temp', kind: 'device', panel: true, size: 'featured', device_id: 'probe', expose: 'temperature' }],
  };
  const proposal = parseHomeExport(
    { dashboardGroups: { 'Living room': { name: 'Living room', deviceGroup: { probe: { deviceId: 'probe', exposes: ['temperature'] } } } } },
    accepted
  );
  expect(proposal.blocks[0].cards[0]).toMatchObject({ id: 'temp', panel: true, size: 'featured' });
});
