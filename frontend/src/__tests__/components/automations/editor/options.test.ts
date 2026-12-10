import { sourceDeviceOptions } from '@/components/automations/editor/options';
import { Device } from '@/types/device';

const devices = [
  { id: 'a', friendly_name: 'A' },
  { id: 'b', friendly_name: 'B' },
  { id: 'c', friendly_name: 'C' },
] as Device[];

test('excludes devices that already own an automation', () => {
  expect(sourceDeviceOptions(devices, ['b']).map((option) => option.value)).toEqual(['a', 'c']);
});

test('excludes disabled devices from replacement choices', () => {
  expect(sourceDeviceOptions(devices, [], (id) => id === 'c').map((option) => option.value)).toEqual(['a', 'b']);
});
