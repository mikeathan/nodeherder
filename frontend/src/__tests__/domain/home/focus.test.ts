import type { Device } from '@/types/device';
import type { DeviceGroupsLayout } from '@/types/groups';
import type { HomeBlock } from '@/types/home';
import { quietFocusBlock } from '@/domain/home/focus';

const expose = (name: string, category: string, type = 'numeric') => ({ name, category, type, access_mode: 'r', data: 1 });
const device = (id: string, exposes: Record<string, unknown>): Device => ({ id, exposes }) as unknown as Device;

const block: HomeBlock = {
  id: 'kitchen',
  kind: 'group',
  name: 'Kitchen',
  group_id: 'canonical-kitchen',
  cards: [{ id: 'curated-temp', kind: 'device', device_id: 'probe', expose: 'temperature', panel: true }],
};
const layout: DeviceGroupsLayout = {
  version: 1,
  revision: 3,
  etag: 'groups',
  groups: [{ id: 'canonical-kitchen', name: 'Kitchen' }],
  assignments: { probe: 'canonical-kitchen', meter: 'canonical-kitchen', garden: 'garden' },
};
const devices = [
  device('probe', {
    temperature: expose('temperature', 'measurement'),
    humidity: expose('humidity', 'measurement'),
    rssi: expose('rssi', 'diagnostic'),
  }),
  device('meter', { power: expose('power', 'measurement'), energy: expose('energy', 'measurement') }),
  device('garden', { soil: expose('soil_moisture', 'measurement') }),
];

test('focus expansion appends canonical device-group measurement sensors without duplicating curated ones', () => {
  const focused = quietFocusBlock(block, layout, devices);
  expect(focused.cards.map((card) => card.kind === 'device' && `${card.device_id}:${card.expose}`)).toEqual([
    'probe:temperature',
    'probe:humidity',
    'meter:power',
    'meter:energy',
  ]);
  expect(focused.cards[1]).toMatchObject({ id: 'focus:probe:humidity', panel: true });
  expect(block.cards).toHaveLength(1);
});

test('focus expansion leaves blocks untouched without a loaded layout or matching assignment', () => {
  expect(quietFocusBlock(block, null, devices)).toBe(block);
  const virtualHome: HomeBlock = { ...block, id: '__home__', group_id: undefined };
  expect(quietFocusBlock(virtualHome, layout, devices)).toBe(virtualHome);
  expect(virtualHome.cards).toHaveLength(1);
});
