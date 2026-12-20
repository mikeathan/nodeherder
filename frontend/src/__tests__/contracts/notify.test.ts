import { DEFAULT_NOTIFY_CONFIG, parseNotifyConfig } from '@/contracts/notify';

describe('parseNotifyConfig', () => {
  test('normalizes additive device alert fields missing on older hubs to false', () => {
    const legacy = { enabled: true, serverUrl: 'https://ntfy.example.com', topic: 'home-alerts', healthAlerts: true };
    expect(parseNotifyConfig(legacy)).toEqual({
      ...legacy,
      deviceOfflineAlerts: false,
      deviceBatteryAlerts: false,
    });
  });

  test('preserves explicit booleans and defaults', () => {
    expect(parseNotifyConfig({ ...DEFAULT_NOTIFY_CONFIG, deviceOfflineAlerts: true })).toMatchObject({
      deviceOfflineAlerts: true,
      deviceBatteryAlerts: false,
    });
  });

  test.each([
    null,
    [],
    { ...DEFAULT_NOTIFY_CONFIG, enabled: 'yes' },
    { ...DEFAULT_NOTIFY_CONFIG, deviceOfflineAlerts: 'yes' },
    { ...DEFAULT_NOTIFY_CONFIG, deviceBatteryAlerts: 1 },
  ])('rejects malformed configuration %p', (value) => {
    expect(parseNotifyConfig(value)).toBeNull();
  });
});
