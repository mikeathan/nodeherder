import { isHubStateSnapshot } from '@/contracts/hub';
import { createAppconfig } from '@/contracts/settings';
test('snapshot guards accept empty registries and preserve missing versus zero/false samples', () => {
  expect(isHubStateSnapshot({ devices: [], config: createAppconfig() })).toBe(true);
  expect(isHubStateSnapshot({ devices: [{ id: 'd', exposes: { temperature: { data: 0 }, contact: { data: false }, absent: { data: null } } }], config: createAppconfig() })).toBe(true);
});
test.each([null, {}, { devices: [], config: {} }, { devices: [null], config: createAppconfig() }, { devices: [{ id: 'd', exposes: { value: null } }], config: createAppconfig() }])('rejects malformed shared-state containers', (value) => {
  expect(isHubStateSnapshot(value)).toBe(false);
});

test('validates and tolerates legacy notification config containers', () => {
  const config = createAppconfig();
  (config.hub as unknown as { notify: unknown }).notify = {
    enabled: false,
    serverUrl: 'https://ntfy.sh',
    topic: '',
    healthAlerts: true,
  };
  expect(isHubStateSnapshot({ devices: [], config })).toBe(true);

  (config.hub as unknown as { notify: unknown }).notify = { ...((config.hub as unknown as { notify: object }).notify), deviceOfflineAlerts: 'yes' };
  expect(isHubStateSnapshot({ devices: [], config })).toBe(false);
});

test('rejects a malformed saved energy tariff while accepting absence', () => {
  const config = createAppconfig();
  expect(isHubStateSnapshot({ devices: [], config })).toBe(true);
  config.hub.energyTariff = {
    currency: 'GBP',
    unitRate: 0.3,
    standingChargePerDay: 0.5,
    source: { kind: 'manual', label: 'Manual' },
  };
  expect(isHubStateSnapshot({ devices: [], config })).toBe(true);
  (config.hub as unknown as { energyTariff: unknown }).energyTariff = { currency: 'GBP', unitRate: -1 };
  expect(isHubStateSnapshot({ devices: [], config })).toBe(false);
});
