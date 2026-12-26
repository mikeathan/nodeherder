import type { Device, Expose } from '@/types/device';
import { expose, device } from '../../helpers/devices';
import {
  classifyPowerExpose,
  discoverPowerSensors,
  evaluateSensorReading,
  evaluateSensorReadings,
  gaugeCeiling,
  isPeriodEnergyName,
  niceGaugeCeiling,
  parseExcludedSensorKeys,
  sensorKey,
  sensorStateLabel,
  serializeExcludedSensorKeys,
  summarizeLiveQuantities,
  type PowerSensor,
} from '@/domain/power/sensors';

const NOW = Date.UTC(2026, 11, 26, 12, 0, 0);
const at = (hoursAgo: number) => new Date(NOW - hoursAgo * 3_600_000).toISOString();

function numeric(name: string, unit: string, data: unknown = 1, extra: Partial<Expose> = {}): Expose {
  return expose(name, { unit, data, type: 'numeric' as never, category: 'measurement' as never, ...extra });
}

function socket(overrides: Partial<Device> = {}, exposes: Expose[] = []): Device {
  return device('socket', { friendly_name: 'Kitchen socket', last_seen: at(0), ...overrides }, exposes);
}

describe('power sensor classification', () => {
  test.each([
    ['power', 'W', 'power', 1],
    ['power', 'kW', 'power', 1000],
    ['sensor_power', 'mW', 'power', 0.001],
    ['energy', 'kWh', 'energy', 1],
    ['total_energy', 'Wh', 'energy', 0.001],
    ['metering_energy', 'MWh', 'energy', 1000],
    ['current', 'A', 'current', 1],
    ['current', 'mA', 'current', 0.001],
    ['voltage', 'V', 'voltage', 1],
    ['voltage', 'kV', 'voltage', 1000],
    ['frequency', 'Hz', 'frequency', 1],
    ['frequency', 'kHz', 'frequency', 1000],
    ['apparent_power', 'VA', 'apparent_power', 1],
    ['apparent_power', 'kVA', 'apparent_power', 1000],
    ['reactive_power', 'var', 'reactive_power', 1],
    ['reactive_power', 'kvar', 'reactive_power', 1000],
    ['power_factor', '%', 'power_factor', 1],
    ['power_factor', '', 'power_factor', 100],
    ['pf', 'ratio', 'power_factor', 100],
    ['energy', 'kwh', 'energy', 1],
    ['power', 'kw', 'power', 1000],
  ])('classifies %s in %s as %s', (name, unit, quantity, factor) => {
    expect(classifyPowerExpose(numeric(name, unit))).toEqual({ quantity, unit, factor });
  });

  test('rejects ambiguous, config, diagnostic and unsupported values', () => {
    expect(classifyPowerExpose(numeric('humidity', '%'))).toBeNull();
    expect(classifyPowerExpose(numeric('power', 'W', 1, { category: 'config' as never }))).toBeNull();
    expect(classifyPowerExpose(numeric('power', 'W', 1, { type: 'binary' as never }))).toBeNull();
    expect(classifyPowerExpose(numeric('power', 'furlongs'))).toBeNull();
    expect(classifyPowerExpose(numeric('power_calibration', 'W', 1, { category: 'config' as never }))).toBeNull();
  });

  test('distinguishes cumulative counters from resetting period energy names', () => {
    expect(isPeriodEnergyName('energy_today')).toBe(true);
    expect(isPeriodEnergyName('energy_yesterday')).toBe(true);
    expect(isPeriodEnergyName('energy_month')).toBe(true);
    expect(isPeriodEnergyName('daily_energy')).toBe(true);
    expect(isPeriodEnergyName('energyToday')).toBe(true);
    expect(isPeriodEnergyName('energy')).toBe(false);
    expect(isPeriodEnergyName('total_energy')).toBe(false);
    expect(isPeriodEnergyName('lifetime_energy')).toBe(false);
  });

  test('discovers enabled sensors deterministically and assigns roles', () => {
    const devices = [
      socket({ id: 'b', friendly_name: 'Bedroom plug', last_seen: at(0) }, [
        numeric('energy', 'kWh'),
        numeric('power', 'kW'),
        numeric('energy_today', 'kWh'),
        numeric('temperature', '°C'),
      ]),
      socket({ id: 'a', friendly_name: 'Attic plug', last_seen: at(0) }, [numeric('current', 'mA')]),
      socket({ id: 'disabled', friendly_name: 'Disabled plug', last_seen: at(0) }, [numeric('power', 'W')]),
    ];
    const sensors = discoverPowerSensors(devices, (id) => id === 'disabled');
    expect(sensors.map((sensor) => [sensor.deviceName, sensor.quantity, sensor.role])).toEqual([
      ['Attic plug', 'current', 'instant'],
      ['Bedroom plug', 'power', 'instant'],
      ['Bedroom plug', 'energy', 'counter'],
      ['Bedroom plug', 'energy', 'period'],
    ]);
    expect(sensors[2].key).toBe(sensorKey('b', 'energy'));
    expect(sensors[2].label).toBeTruthy();
  });
});

describe('power sensor readings and gauges', () => {
  test('only fresh online finite readings are live', () => {
    const sensors = discoverPowerSensors(
      [socket({ last_seen: at(0) }, [numeric('power', 'W', 800)])],
      () => false
    );
    expect(sensors).toHaveLength(1);
    const power = sensors[0];
    const fresh = evaluateSensorReading(power, socket({ last_seen: at(0) }, [numeric('power', 'W', '800')]), false, NOW);
    expect(fresh).toMatchObject({ value: 800, live: true, state: 'live' });

    const quiet = evaluateSensorReading(power, socket({ last_seen: at(3) }, [numeric('power', 'W', 800)]), false, NOW);
    expect(quiet).toMatchObject({ value: 800, live: false, state: 'quiet' });

    const stale = evaluateSensorReading(power, socket({ last_seen: at(7) }, [numeric('power', 'W', 800)]), false, NOW);
    expect(stale).toMatchObject({ value: 800, live: false, state: 'stale' });

    const offline = evaluateSensorReading(
      power,
      socket({ availability: 'offline' as never, last_seen: at(1) }, [numeric('power', 'W', 800)]),
      false,
      NOW
    );
    expect(offline).toMatchObject({ value: 800, live: false, state: 'offline' });

    const missing = evaluateSensorReading(power, socket({ last_seen: at(0) }, [numeric('power', 'W', null)]), false, NOW);
    expect(missing).toMatchObject({ value: null, live: false, state: 'missing' });

    const invalid = evaluateSensorReading(power, socket({ last_seen: at(0) }, [numeric('power', 'W', 'not-a-number')]), false, NOW);
    expect(invalid).toMatchObject({ value: null, live: false, state: 'invalid' });
  });

  test('normalises units before aggregation and averages non-additive quantities', () => {
    const devices = [
      socket({ id: 'one', friendly_name: 'One', last_seen: at(0) }, [
        numeric('power', 'kW', 1.2),
        numeric('voltage', 'V', 230),
        numeric('frequency', 'Hz', 50),
        numeric('power_factor', '%', 95),
      ]),
      socket({ id: 'two', friendly_name: 'Two', last_seen: at(0) }, [
        numeric('power', 'W', 300),
        numeric('voltage', 'V', 240),
        numeric('frequency', 'Hz', 60),
        numeric('power_factor', '%', 85),
      ]),
    ];
    const sensors = discoverPowerSensors(devices, () => false);
    const readings = evaluateSensorReadings(
      sensors,
      new Map(devices.map((item) => [item.id, item])),
      () => false,
      NOW
    );
    const gauges = summarizeLiveQuantities(sensors, readings);
    const byQuantity = new Map(gauges.map((gauge) => [gauge.quantity, gauge]));
    expect(byQuantity.get('power')).toMatchObject({ aggregate: 'sum', aggregateLabel: 'Total', value: 1500, reporting: 2, total: 2 });
    expect(byQuantity.get('voltage')).toMatchObject({ aggregate: 'average', aggregateLabel: 'Average', value: 235, reporting: 2, total: 2 });
    expect(byQuantity.get('frequency')).toMatchObject({ value: 55 });
    expect(byQuantity.get('power_factor')).toMatchObject({ value: 90, max: 100 });
  });

  test('reports coverage without treating stale readings as current', () => {
    const devices = [
      socket({ id: 'fresh', friendly_name: 'Fresh', last_seen: at(0) }, [numeric('power', 'W', 300)]),
      socket({ id: 'quiet', friendly_name: 'Quiet', last_seen: at(3) }, [numeric('power', 'W', 900)]),
      socket({ id: 'offline', friendly_name: 'Offline', availability: 'offline' as never, last_seen: at(1) }, [
        numeric('power', 'W', 100),
      ]),
    ];
    const sensors = discoverPowerSensors(devices, () => false);
    const readings = evaluateSensorReadings(
      sensors,
      new Map(devices.map((item) => [item.id, item])),
      () => false,
      NOW
    );
    const [power] = summarizeLiveQuantities(sensors, readings);
    expect(power).toMatchObject({ quantity: 'power', value: 300, reporting: 1, total: 3 });
    expect(power.sources.map((source) => [source.label, source.live])).toEqual([
      ['Fresh · Power', true],
      ['Offline · Power', false],
      ['Quiet · Power', false],
    ]);

    const noLive = summarizeLiveQuantities(
      sensors,
      new Map(sensors.map((sensor) => [sensor.key, { sensor, value: 0, live: false, state: 'offline' as const }]))
    );
    expect(noLive[0]).toMatchObject({ value: null, reporting: 0, total: 3, min: 0, max: 1000 });
    expect(noLive[0].sources.every((source) => !source.live)).toBe(true);
  });

  test('negative generation or export readings use a symmetric signed gauge scale', () => {
    const devices = [socket({ last_seen: at(0) }, [numeric('power', 'W', -500), numeric('reactive_power', 'var', -200)])];
    const sensors = discoverPowerSensors(devices, () => false);
    const readings = evaluateSensorReadings(
      sensors,
      new Map(devices.map((item) => [item.id, item])),
      () => false,
      NOW
    );
    const gauges = summarizeLiveQuantities(sensors, readings);
    expect(gauges.find((gauge) => gauge.quantity === 'power')).toMatchObject({
      value: -500,
      min: -1000,
      max: 1000,
    });
    expect(gauges.find((gauge) => gauge.quantity === 'reactive_power')).toMatchObject({
      value: -200,
      min: -500,
      max: 500,
    });
  });

  test('gauge ceilings are nice and bounded; defaults exist for no value', () => {
    expect(niceGaugeCeiling(0)).toBe(1);
    expect(niceGaugeCeiling(0.8)).toBe(1);
    expect(niceGaugeCeiling(8)).toBe(10);
    expect(niceGaugeCeiling(1234)).toBe(2000);
    expect(gaugeCeiling('power', null)).toBe(1000);
    expect(gaugeCeiling('power_factor', 0)).toBe(100);
    expect(sensorStateLabel('stale')).toContain('Last known');
  });
});

describe('power exclusion preference', () => {
  const sensors = discoverPowerSensors(
    [socket({ last_seen: at(0) }, [numeric('power', 'W', 1), numeric('energy', 'kWh', 2)])],
    () => false
  );

  test('round-trips known keys and guards malformed storage', () => {
    const excluded = new Set([sensors[0].key]);
    expect(parseExcludedSensorKeys(JSON.stringify(serializeExcludedSensorKeys(sensors, excluded)), sensors)).toEqual(excluded);
    expect(parseExcludedSensorKeys(serializeExcludedSensorKeys(sensors, excluded))).toEqual(excluded);
    expect(parseExcludedSensorKeys('{broken', sensors).size).toBe(0);
    expect(parseExcludedSensorKeys({ v: 2, excluded: [{ deviceId: 'socket', expose: 'power' }] }, sensors).size).toBe(0);
    expect(
      parseExcludedSensorKeys(
        { v: 1, excluded: [{ deviceId: 'socket', expose: 'power' }, { deviceId: 'gone', expose: 'power' }, { deviceId: 1 }] },
        sensors
      )
    ).toEqual(new Set([sensors.find((sensor) => sensor.exposeName === 'power')!.key]));
  });

  test('serializes only bounded known sensor references', () => {
    const all = new Set(sensors.map((sensor: PowerSensor) => sensor.key));
    const payload = serializeExcludedSensorKeys(sensors, all);
    expect(payload.v).toBe(1);
    expect(payload.excluded).toEqual(
      expect.arrayContaining([
        { deviceId: 'socket', expose: 'power' },
        { deviceId: 'socket', expose: 'energy' },
      ])
    );
  });
});
