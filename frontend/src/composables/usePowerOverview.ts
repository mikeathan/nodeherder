/*
 * Power overview state and history orchestration.
 *
 * Discovery, live aggregates and counter summaries are derived from the committed hub
 * store; only per-counter history responses are fetched, through the existing shared
 * history queue. No new transport, persistence or device-state pathway is introduced.
 */
import { computed, onScopeDispose, readonly, ref, toValue, watch, type WatchSource } from 'vue';
import { store } from '@/store';
import type { HistoryRange } from '@/domain/history/range';
import type { HistoryRequest, HistorySeries } from '@/domain/history/types';
import { useHub } from '@/composables/useHub';
import { useNow } from '@/composables/useClock';
import { acquireHistory } from '@/services/history.service';
import { safeStorage } from '@/utils/storage';
import {
  discoverPowerSensors,
  evaluateSensorReadings,
  parseExcludedSensorKeys,
  POWER_EXCLUDED_STORAGE_KEY,
  serializeExcludedSensorKeys,
  summarizeLiveQuantities,
  type LiveQuantitySummary,
  type PowerSensor,
  type SensorReading,
} from '@/domain/power/sensors';
import {
  contributionSlices,
  overviewChartBuckets,
  summarizeEnergyCounters,
  type ContributionSlice,
  type EnergySeriesInput,
  type PowerChartBucket,
  type PowerEnergySummary,
} from '@/domain/power/overview';

/** One cumulative counter's history lifecycle for the currently selected range. */
export type SensorHistoryEntry = {
  status: 'loading' | 'ready' | 'error';
  /** Matching series for this sensor's expose; `null` until ready. */
  series: HistorySeries | null;
  error: string;
  /** Identifies the range the entry belongs to so stale-range data is never shown. */
  rangeKey: string;
};

const HISTORY_BATCH_SIZE = 16;

function validRange(range: HistoryRange | null | undefined): range is HistoryRange {
  return Boolean(range && Number.isFinite(range.from) && Number.isFinite(range.to) && range.to > range.from);
}

function historyRequest(sensor: PowerSensor, range: HistoryRange): HistoryRequest {
  return {
    deviceId: sensor.deviceId,
    exposes: [sensor.exposeName],
    from: range.from,
    to: range.to,
  };
}

/**
 * Reactive household power overview.
 *
 * @param range Current valid history range, or `null` while the selected custom range
 *   is invalid; callers remain responsible for range validation and the hub timezone.
 * @returns Discovered sensors, exclusion controls, live readings/gauges and energy
 *   summaries plus their chart inputs. History requests are cancelled/released on
 *   range, inclusion, connection, retry and scope changes.
 */
export function usePowerOverview(range: WatchSource<HistoryRange | null>) {
  const { devices, isDeviceDisabled } = useHub();
  const now = useNow(30_000);
  const connected = computed(() => store.getters['ws/getConnectionStatus'] === 'connected');

  const sensors = computed(() => discoverPowerSensors(devices.value, isDeviceDisabled));
  // Read valid stored pairs before the device snapshot may have arrived; known sensors
  // resolve them later via `includedSensors`/`excludedCount`, so a reload keeps choices.
  const excluded = ref<Set<string>>(parseExcludedSensorKeys(safeStorage.getItem(POWER_EXCLUDED_STORAGE_KEY)));

  function persistExcluded(next: Set<string>) {
    const payload = serializeExcludedSensorKeys(sensors.value, next);
    if (!payload.excluded.length) {
      safeStorage.removeItem(POWER_EXCLUDED_STORAGE_KEY);
      return;
    }
    safeStorage.setItem(POWER_EXCLUDED_STORAGE_KEY, JSON.stringify(payload));
  }

  /** Toggles one sensor's inclusion in totals, charts and gauges; persists the change. */
  function toggleSensor(key: string) {
    if (!sensors.value.some((sensor) => sensor.key === key)) return;
    const next = new Set(excluded.value);
    if (next.has(key)) next.delete(key);
    else next.add(key);
    excluded.value = next;
    persistExcluded(next);
  }

  /** Includes every discovered sensor again and clears the stored exclusions. */
  function includeAll() {
    excluded.value = new Set();
    safeStorage.removeItem(POWER_EXCLUDED_STORAGE_KEY);
  }

  const includedSensors = computed(() => sensors.value.filter((sensor) => !excluded.value.has(sensor.key)));
  const devicesById = computed(() => new Map(devices.value.map((device) => [device.id, device])));
  const readings = computed<Map<string, SensorReading>>(() =>
    evaluateSensorReadings(sensors.value, devicesById.value, isDeviceDisabled, now.value)
  );
  const gauges = computed<LiveQuantitySummary[]>(() =>
    summarizeLiveQuantities(includedSensors.value, readings.value)
  );
  const counterSensors = computed(() => includedSensors.value.filter((sensor) => sensor.role === 'counter'));
  const rangeValue = computed<HistoryRange | null>(() => {
    const value = toValue(range);
    return validRange(value) ? value : null;
  });
  const rangeKey = computed(() => {
    const value = rangeValue.value;
    return value ? `${value.from}:${value.to}` : '';
  });

  const entries = ref<Record<string, SensorHistoryEntry>>({});
  const revision = ref(0);
  let generation = 0;
  const activeHandles = new Set<{ release: () => void }>();

  function releaseHandles() {
    for (const handle of activeHandles) handle.release();
    activeHandles.clear();
  }

  function setEntry(key: string, entry: SensorHistoryEntry, expectedGeneration = generation) {
    if (expectedGeneration !== generation) return;
    entries.value = { ...entries.value, [key]: entry };
  }

  async function load() {
    generation += 1;
    const currentGeneration = generation;
    releaseHandles();
    const list = counterSensors.value;
    const selectedRange = rangeValue.value;
    const key = rangeKey.value;
    if (!selectedRange || !key || !list.length) {
      entries.value = {};
      return;
    }
    if (!connected.value) {
      // Keep already-loaded data only for this exact range; a new range while offline
      // must not present old-range readings as the new selection.
      const next: Record<string, SensorHistoryEntry> = {};
      for (const sensor of list) {
        const prior = entries.value[sensor.key];
        if (prior?.rangeKey === key && prior.status === 'ready') next[sensor.key] = prior;
      }
      entries.value = next;
      return;
    }
    const loadingEntries: Record<string, SensorHistoryEntry> = {};
    for (const sensor of list) {
      loadingEntries[sensor.key] = { status: 'loading', series: null, error: '', rangeKey: key };
    }
    entries.value = loadingEntries;

    for (let offset = 0; offset < list.length; offset += HISTORY_BATCH_SIZE) {
      if (currentGeneration !== generation) return;
      const batch = list.slice(offset, offset + HISTORY_BATCH_SIZE);
      await Promise.all(
        batch.map(async (sensor) => {
          let handle: { promise: Promise<HistorySeries[]>; release: () => void };
          try {
            handle = acquireHistory(historyRequest(sensor, selectedRange));
            if (!handle) throw new Error('History request could not be queued.');
            activeHandles.add(handle);
          } catch (cause) {
            setEntry(
              sensor.key,
              {
                status: 'error',
                series: null,
                error: cause instanceof Error ? cause.message : 'History could not be loaded.',
                rangeKey: key,
              },
              currentGeneration
            );
            return;
          }
          try {
            const series = await handle.promise;
            if (currentGeneration !== generation) return;
            const matching = series.find((item) => item.name === sensor.exposeName) ?? series[0] ?? null;
            setEntry(
              sensor.key,
              { status: 'ready', series: matching, error: '', rangeKey: key },
              currentGeneration
            );
          } catch (cause) {
            if (currentGeneration !== generation) return;
            setEntry(
              sensor.key,
              {
                status: 'error',
                series: null,
                error: cause instanceof Error ? cause.message : 'History could not be loaded.',
                rangeKey: key,
              },
              currentGeneration
            );
          } finally {
            handle?.release();
            if (handle) activeHandles.delete(handle);
          }
        })
      );
    }
  }

  /** Retries one failed counter without discarding the other rendered meters. */
  async function retrySensor(key: string) {
    const sensor = counterSensors.value.find((candidate) => candidate.key === key);
    const selectedRange = rangeValue.value;
    const currentRangeKey = rangeKey.value;
    if (!sensor || !selectedRange || !currentRangeKey || !connected.value) return;
    const currentGeneration = generation;
    setEntry(sensor.key, { status: 'loading', series: null, error: '', rangeKey: currentRangeKey });
    try {
      const handle = acquireHistory(historyRequest(sensor, selectedRange));
      if (!handle) throw new Error('History request could not be queued.');
      activeHandles.add(handle);
      try {
        const series = await handle.promise;
        if (currentGeneration !== generation) return;
        const matching = series.find((item) => item.name === sensor.exposeName) ?? series[0] ?? null;
        setEntry(
          sensor.key,
          { status: 'ready', series: matching, error: '', rangeKey: currentRangeKey },
          currentGeneration
        );
      } finally {
        handle.release();
        activeHandles.delete(handle);
      }
    } catch (cause) {
      if (currentGeneration !== generation) return;
      setEntry(
        sensor.key,
        {
          status: 'error',
          series: null,
          error: cause instanceof Error ? cause.message : 'History could not be loaded.',
          rangeKey: currentRangeKey,
        },
        currentGeneration
      );
    }
  }

  const counterKeys = computed(() => counterSensors.value.map((sensor) => sensor.key).join('\u0000'));
  watch(
    [rangeKey, counterKeys, connected, revision],
    () => {
      void load();
    },
    { immediate: true }
  );

  const energyInputs = computed<EnergySeriesInput[]>(() => {
    if (!rangeKey.value) return [];
    return counterSensors.value.map((sensor) => {
      const entry = entries.value[sensor.key];
      if (!entry || entry.rangeKey !== rangeKey.value) {
        return { sensor, series: null, loading: false, failed: true };
      }
      return {
        sensor,
        series: entry.status === 'ready' ? entry.series : null,
        loading: entry.status === 'loading',
        failed: entry.status === 'error',
      };
    });
  });
  const energy = computed<PowerEnergySummary>(() => summarizeEnergyCounters(energyInputs.value));
  const chartBuckets = computed<PowerChartBucket[]>(() => {
    const selectedRange = rangeValue.value;
    return selectedRange ? overviewChartBuckets(energyInputs.value, selectedRange.from, selectedRange.to) : [];
  });
  const contributions = computed<ContributionSlice[]>(() => contributionSlices(energyInputs.value));

  /** Re-issues all included counter queries and refreshes freshness for the current range end. */
  function refresh() {
    if (!connected.value) return;
    revision.value += 1;
  }

  onScopeDispose(() => {
    generation += 1;
    releaseHandles();
  });

  return {
    sensors,
    excludedKeys: computed(() => excluded.value),
    includedSensors,
    readings,
    gauges,
    energyInputs,
    energy,
    chartBuckets,
    contributions,
    entries: readonly(entries),
    rangeKey,
    connected,
    loading: computed(() => energy.value.pendingCount > 0),
    toggleSensor,
    includeAll,
    retrySensor,
    refresh,
  };
}
