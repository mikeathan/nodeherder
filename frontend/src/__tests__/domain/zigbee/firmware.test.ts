import {
  FIRMWARE_FILTERS,
  filterFirmwareDevices,
  firmwareAbortAvailability,
  firmwareBatteryPercent,
  firmwareCategory,
  firmwareCategoryLabel,
  firmwareCheckAvailability,
  firmwareCheckErrorText,
  firmwareProgressLabel,
  firmwareRemainingLabel,
  firmwareStateLabel,
  firmwareUpdateAvailability,
  firmwareUpdateRequestText,
  firmwareVersionsLabel,
  isBatteryPoweredFirmwareDevice,
  isZigbeeFirmwareDevice,
  safeFirmwareSourceUrl,
  summarizeFirmware,
} from '@/domain/zigbee/firmware';
import type { Device, FirmwareSummary } from '@/types/device';

function firmware(overrides: Partial<FirmwareSummary> = {}): FirmwareSummary {
  return {
    version: 1,
    otaSupported: true,
    state: 'idle',
    installedVersion: '1.0',
    latestVersion: '1.0',
    ...overrides,
  };
}

function device(id: string, name: string, overrides: Partial<Device> = {}): Device {
  return {
    id,
    friendly_name: name,
    description: '',
    connection_type: 'mqtt',
    power_source: 'mains',
    last_seen: '2026-12-29T10:00:00Z',
    availability: 'online',
    exposes: {},
    properties: {},
    firmware: firmware(),
    ...overrides,
  } as Device;
}

test('identifies Zigbee2MQTT devices and excludes providers', () => {
  expect(isZigbeeFirmwareDevice(device('0x1', 'Light'))).toBe(true);
  expect(isZigbeeFirmwareDevice(device('0x2', 'ESP', { connection_type: 'esphome', provider: 'esphome' }))).toBe(false);
  expect(isZigbeeFirmwareDevice(device('0x3', 'HTTP', { connection_type: 'http' }))).toBe(false);
  expect(isZigbeeFirmwareDevice(undefined)).toBe(false);
});

test('classifies each device into one category with offline first', () => {
  expect(firmwareCategory(device('1', 'a', { availability: 'offline', firmware: firmware({ state: 'available' }) }))).toBe('offline');
  expect(firmwareCategory(device('2', 'b', { firmware: firmware({ otaSupported: false }) }))).toBe('unsupported');
  expect(firmwareCategory(device('3', 'c', { firmware: firmware({ check: { status: 'checking' } }) }))).toBe('checking');
  expect(firmwareCategory(device('4', 'd', { firmware: firmware({ state: 'updating', progress: 20 }) }))).toBe('updating');
  expect(firmwareCategory(device('5', 'e', { firmware: firmware({ state: 'available' }) }))).toBe('available');
  expect(firmwareCategory(device('6', 'f', { firmware: firmware({ state: 'scheduled' }) }))).toBe('scheduled');
  expect(firmwareCategory(device('7', 'g', { firmware: firmware({ state: 'idle' }) }))).toBe('up-to-date');
  expect(firmwareCategory(device('8', 'h', { firmware: firmware({ state: 'unknown' }) }))).toBe('unknown');
  expect(firmwareCategory(device('9', 'i', { firmware: undefined }))).toBe('unknown');
  expect(firmwareCategoryLabel('available')).toBe('Update available');
  expect(firmwareCategoryLabel('up-to-date')).toBe('Up to date');
});

test('summarizes counts, failed checks and filters/search/sort deterministically', () => {
  const devices = [
    device('0xb', 'Beta Light', { firmware: firmware({ state: 'available', model: 'Bulb' }) }),
    device('0xa', 'alpha Socket', { firmware: firmware({ state: 'updating', progress: 42, remainingSeconds: 90 }) }),
    device('0xc', 'Checking Sensor', { firmware: firmware({ state: 'idle', check: { status: 'checking' } }) }),
    device('0xd', 'Failed Check', { firmware: firmware({ state: 'idle', check: { status: 'failed', error: 'timeout' } }) }),
    device('0xe', 'Not Supported', { firmware: firmware({ otaSupported: false }) }),
    device('0xf', 'Offline Plug', { availability: 'offline', firmware: firmware({ state: 'available' }) }),
    device('0x10', 'No Firmware', { firmware: undefined }),
    device('esp', 'ESPHome', { connection_type: 'esphome', provider: 'esphome', firmware: undefined }),
  ];
  expect(summarizeFirmware(devices)).toEqual({
    total: 7,
    available: 1,
    updating: 1,
    checking: 1,
    scheduled: 0,
    upToDate: 1,
    unknown: 1,
    unsupported: 1,
    offline: 1,
    failedChecks: 1,
  });

  expect(filterFirmwareDevices(devices).map((d) => d.friendly_name)).toEqual([
    'alpha Socket',
    'Beta Light',
    'Checking Sensor',
    'Failed Check',
    'No Firmware',
    'Not Supported',
    'Offline Plug',
  ]);
  expect(filterFirmwareDevices(devices, { filter: 'available' }).map((d) => d.friendly_name)).toEqual(['Beta Light']);
  expect(filterFirmwareDevices(devices, { filter: 'updating' }).map((d) => d.friendly_name)).toEqual([
    'alpha Socket',
    'Checking Sensor',
  ]);
  expect(filterFirmwareDevices(devices, { filter: 'unknown' }).map((d) => d.friendly_name)).toEqual(['No Firmware']);
  expect(filterFirmwareDevices(devices, { filter: 'unsupported' }).map((d) => d.friendly_name)).toEqual(['Not Supported']);
  expect(filterFirmwareDevices(devices, { filter: 'offline' }).map((d) => d.friendly_name)).toEqual(['Offline Plug']);
  expect(filterFirmwareDevices(devices, { query: 'BULB' }).map((d) => d.friendly_name)).toEqual(['Beta Light']);
  expect(filterFirmwareDevices(devices, { query: '0x10' }).map((d) => d.friendly_name)).toEqual(['No Firmware']);
  expect(FIRMWARE_FILTERS.map((f) => f.id)).toEqual(['all', 'available', 'updating', 'unknown', 'unsupported', 'offline']);
});

test('check availability explains disabled reasons', () => {
  const online = device('0x1', 'Light', { firmware: firmware({ state: 'idle' }) });
  expect(firmwareCheckAvailability(online, true)).toEqual({ allowed: true });
  expect(firmwareCheckAvailability(online, false)).toMatchObject({ allowed: false, reason: expect.stringContaining('Connect') });
  expect(firmwareCheckAvailability({ ...online, availability: 'offline' }, true).allowed).toBe(false);
  expect(firmwareCheckAvailability({ ...online, availability: 'unknown' }, true).allowed).toBe(false);
  expect(firmwareCheckAvailability({ ...online, firmware: undefined }, true).allowed).toBe(false);
  expect(firmwareCheckAvailability({ ...online, firmware: firmware({ otaSupported: false }) }, true).allowed).toBe(false);
  expect(firmwareCheckAvailability({ ...online, firmware: firmware({ state: 'updating' }) }, true).allowed).toBe(false);
  expect(
    firmwareCheckAvailability({ ...online, firmware: firmware({ check: { status: 'checking' } }) }, true).allowed
  ).toBe(false);
  expect(firmwareCheckAvailability({ ...online, connection_type: 'esphome' }, true).allowed).toBe(false);
});

test('formats state, versions, progress, remaining and check errors', () => {
  expect(firmwareStateLabel('available')).toBe('Update available');
  expect(firmwareStateLabel('mystery')).toBe('Unknown');
  expect(firmwareVersionsLabel(firmware({ installedVersion: '2.3.093', latestVersion: '2.3.095' }))).toBe('2.3.093 → 2.3.095');
  expect(firmwareVersionsLabel(firmware({ installedVersion: '1.0', latestVersion: '1.0' }))).toBe('1.0');
  expect(firmwareVersionsLabel(firmware({ installedVersion: undefined, latestVersion: '3.0' }))).toBe('Latest 3.0');
  expect(firmwareVersionsLabel(firmware({ installedVersion: undefined, latestVersion: undefined }))).toBe('Unknown');
  expect(firmwareProgressLabel(firmware({ state: 'updating', progress: 42.4 }))).toContain('42');
  expect(firmwareProgressLabel(firmware({ state: 'idle', progress: 42 }))).toBeNull();
  expect(firmwareRemainingLabel(undefined)).toBeNull();
  expect(firmwareRemainingLabel(30)).toBe('less than a minute left');
  expect(firmwareRemainingLabel(180)).toBe('about 3 min left');
  expect(firmwareRemainingLabel(3900)).toBe('about 1 h 5 min left');
  expect(firmwareRemainingLabel(7200)).toBe('about 2 h left');
  expect(firmwareCheckErrorText('timeout')).toContain('did not answer');
  expect(firmwareCheckErrorText('unknown')).toBe('The last check did not complete.');
});

test('only http(s) sources become links', () => {
  expect(safeFirmwareSourceUrl('https://example.test/fw.ota')).toBe('https://example.test/fw.ota');
  expect(safeFirmwareSourceUrl('http://example.test/fw.ota')).toBe('http://example.test/fw.ota');
  expect(safeFirmwareSourceUrl('/local/ota/file.ota')).toBeNull();
  expect(safeFirmwareSourceUrl('file:///tmp/fw.ota')).toBeNull();
  expect(safeFirmwareSourceUrl('javascript:alert(1)')).toBeNull();
  expect(safeFirmwareSourceUrl('https://example.test/has space')).toBeNull();
  expect(safeFirmwareSourceUrl('')).toBeNull();
  expect(safeFirmwareSourceUrl(undefined)).toBeNull();
});

test('battery helpers mirror hub thresholds and update availability reasons', () => {
  const mains = device('0x1', 'Light', { firmware: firmware({ state: 'available' }) });
  expect(firmwareBatteryPercent(mains)).toBeUndefined();
  expect(isBatteryPoweredFirmwareDevice(mains)).toBe(false);
  expect(firmwareUpdateAvailability(mains, true)).toEqual({ allowed: true });
  expect(firmwareUpdateAvailability(mains, false).allowed).toBe(false);
  expect(firmwareUpdateAvailability({ ...mains, availability: 'offline' }, true).allowed).toBe(false);
  expect(firmwareUpdateAvailability({ ...mains, availability: 'unknown' }, true).allowed).toBe(false);
  expect(firmwareUpdateAvailability({ ...mains, firmware: firmware({ state: 'idle' }) }, true).allowed).toBe(false);
  expect(firmwareUpdateAvailability({ ...mains, firmware: firmware({ state: 'updating' }) }, true).allowed).toBe(false);
  expect(
    firmwareUpdateAvailability({ ...mains, firmware: firmware({ state: 'available', check: { status: 'checking' } }) }, true)
      .allowed
  ).toBe(false);
  expect(
    firmwareUpdateAvailability(
      { ...mains, firmware: firmware({ state: 'available', updateRequest: { state: 'requesting' } }) },
      true
    ).allowed
  ).toBe(false);

  const batteryDevice = (level: number | undefined) => {
    const value = device('0xb', 'Sensor', {
      power_source: 'battery',
      firmware: firmware({ state: 'available' }),
    });
    if (level !== undefined) {
      value.exposes = { battery: { name: 'battery', data: level } as never };
    }
    return value;
  };
  expect(isBatteryPoweredFirmwareDevice(batteryDevice(90))).toBe(true);
  expect(firmwareBatteryPercent(batteryDevice(90))).toBe(90);
  expect(firmwareUpdateAvailability(batteryDevice(70), true)).toEqual({ allowed: true });
  expect(firmwareUpdateAvailability(batteryDevice(69), true).allowed).toBe(false);
  expect(firmwareUpdateAvailability(batteryDevice(69), true).reason).toContain('69%');
  expect(firmwareUpdateAvailability(batteryDevice(undefined), true).allowed).toBe(false);
  expect(firmwareUpdateAvailability(batteryDevice(undefined), true).reason).toContain('unknown');
});

test('abort availability and update request text are truthful', () => {
  const updating = device('0x1', 'Light', { firmware: firmware({ state: 'updating' }) });
  expect(firmwareAbortAvailability(updating, true)).toEqual({ allowed: true });
  expect(firmwareAbortAvailability(updating, false).allowed).toBe(false);
  expect(firmwareAbortAvailability({ ...updating, availability: 'offline' }, true).allowed).toBe(false);
  expect(firmwareAbortAvailability({ ...updating, firmware: firmware({ state: 'available' }) }, true).allowed).toBe(false);
  expect(
    firmwareAbortAvailability(
      { ...updating, firmware: firmware({ state: 'updating', updateRequest: { state: 'aborting' } }) },
      true
    ).allowed
  ).toBe(false);
  expect(firmwareUpdateRequestText(undefined)).toBeNull();
  expect(firmwareUpdateRequestText({ state: 'requesting' })).toContain('Requesting');
  expect(firmwareUpdateRequestText({ state: 'aborting' })).toContain('Aborting');
  expect(firmwareUpdateRequestText({ state: 'failed', action: 'update', error: 'timeout' })).toContain('Update request failed');
  expect(firmwareUpdateRequestText({ state: 'failed', action: 'abort', error: 'device_error' })).toContain('Abort request failed');
});
