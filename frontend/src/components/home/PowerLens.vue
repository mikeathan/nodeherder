<script setup lang="ts">
  /*
   * Home → Power lens. Read-only household overview of every supported electricity
   * sensor in the hub snapshot: adaptive live gauges, observed period consumption,
   * bucket and contribution charts, optional per-sensor history and inclusion controls.
   * No device commands are issued; history reads reuse the shared per-device contract.
   */
  import { computed, ref, watch } from 'vue';
  import { store } from '@/store';
  import { RouteName } from '@/types/router';
  import type { EnergyTariffType } from '@/types/settings.type';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import { usePowerOverview } from '@/composables/usePowerOverview';
  import { useHistoryQuery } from '@/composables/useHistoryQuery';
  import { HISTORY_PRESETS, historyRange, validHistoryRange } from '@/domain/history/range';
  import { fromDateTimeLocalValue } from '@/domain/datetime/zone-calendar';
  import { formatHistoryRange } from '@/domain/history/format';
  import { counterConsumption, overviewChartBuckets } from '@/domain/power/overview';
  import {
    readPowerPeriodPreference,
    writePowerPeriodPreference,
    type PowerPeriodPreference,
  } from '@/domain/power/preferences';
  import { powerQuantityLabel, sensorStateLabel, type PowerSensor, type SensorReading } from '@/domain/power/sensors';
  import {
    formatEnergyCost,
    summarizeTariffCost,
    tariffRatesSummary,
    tariffSourceLabel,
  } from '@/domain/power/tariff';
  import { formatQuantity } from '@/utils/units';
  import { safeStorage } from '@/utils/storage';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiChip from '@/components/ui/UiChip.vue';
  import UiEmpty from '@/components/ui/UiEmpty.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';
  import NumericHistory from '@/components/chart/history/NumericHistory.vue';
  import PowerBarChart from '@/components/power/PowerBarChart.vue';
  import PowerContributionRing from '@/components/power/PowerContributionRing.vue';
  import PowerGauge from '@/components/power/PowerGauge.vue';

  const periodOptions = HISTORY_PRESETS.map((preset) => ({ value: preset.value, label: preset.label }));
  const { timezone, label: zoneLabel } = useHubTimezone();
  const storedPeriod = readPowerPeriodPreference(safeStorage, timezone.value);
  const preset = ref(storedPeriod.preset);
  const customFrom = ref(storedPeriod.customFrom);
  const customTo = ref(storedPeriod.customTo);
  const rangeEnd = ref(Date.now());
  const range = computed(() => {
    const candidate = historyRange(preset.value, rangeEnd.value, timezone.value, customFrom.value, customTo.value);
    return validHistoryRange(candidate) ? candidate : null;
  });
  const customInvalid = computed(
    () =>
      preset.value === 'custom' &&
      (customFrom.value !== '' || customTo.value !== '') &&
      (fromDateTimeLocalValue(customFrom.value, timezone.value) === undefined ||
        fromDateTimeLocalValue(customTo.value, timezone.value) === undefined)
  );
  const rangeMessage = computed(() => {
    if (range.value) return '';
    return customInvalid.value
      ? 'That hub-local time does not exist or the range is invalid.'
      : 'Choose a valid period of at most 31 days.';
  });
  const rangeLabel = computed(() => (range.value ? formatHistoryRange(range.value.from, range.value.to, timezone.value) : ''));

  const overview = usePowerOverview(range);
  const isConnected = computed(() => overview.connected.value);
  const tariff = computed<EnergyTariffType | null>(() => store.getters['hub/energyTariff']);
  const energySettingsRoute = { name: RouteName.Settings, query: { section: 'energy' } };

  function setPreset(value: unknown) {
    if (typeof value !== 'string' || !HISTORY_PRESETS.some((option) => option.value === value)) return;
    preset.value = value;
    rangeEnd.value = Date.now();
  }

  function periodPreference(): PowerPeriodPreference {
    return { preset: preset.value, customFrom: customFrom.value, customTo: customTo.value };
  }
  watch([preset, customFrom, customTo], () => {
    writePowerPeriodPreference(safeStorage, periodPreference(), timezone.value);
  });

  const selectedKey = ref('');
  function setSelectedSensor(value: unknown) {
    selectedKey.value = typeof value === 'string' ? value : '';
  }
  watch(
    () => overview.sensors.value,
    (list) => {
      if (selectedKey.value && !list.some((sensor) => sensor.key === selectedKey.value)) selectedKey.value = '';
    },
    { immediate: true }
  );
  const selectedSensor = computed<PowerSensor | null>(
    () => overview.sensors.value.find((sensor) => sensor.key === selectedKey.value) ?? null
  );
  const sensorOptions = computed(() =>
    overview.sensors.value.map((sensor) => ({ value: sensor.key, label: `${sensor.deviceName} · ${sensor.label}` }))
  );
  const sensorRequest = computed(() => {
    const sensor = selectedSensor.value;
    const selectedRange = range.value;
    if (!sensor || !selectedRange || !isConnected.value) return null;
    return { deviceId: sensor.deviceId, exposes: [sensor.exposeName], from: selectedRange.from, to: selectedRange.to };
  });
  const sensorHistory = useHistoryQuery(sensorRequest);
  const sensorSeries = computed(() => {
    const sensor = selectedSensor.value;
    const entry = sensorHistory.entry.value;
    if (!sensor || !entry) return undefined;
    return entry.series.find((item) => item.name === sensor.exposeName) ?? entry.series[0];
  });
  const sensorCounterBuckets = computed(() => {
    const sensor = selectedSensor.value;
    const series = sensorSeries.value;
    const selectedRange = range.value;
    if (!sensor || sensor.role !== 'counter' || !series || !selectedRange) return [];
    return overviewChartBuckets([{ sensor, series }], selectedRange.from, selectedRange.to);
  });

  type SensorRow = {
    sensor: PowerSensor;
    reading: SensorReading;
    included: boolean;
    periodKwh: number | null;
    periodCost: number | null;
    costPartial: boolean;
    costMixed: boolean;
    partial: boolean;
    loading: boolean;
    error: string;
  };
  const cost = computed(() => {
    const currentTariff = tariff.value;
    const selectedRange = range.value;
    if (!currentTariff || !selectedRange) return null;
    return summarizeTariffCost(overview.energyInputs.value, currentTariff, selectedRange, timezone.value);
  });
  const costPending = computed(() => cost.value !== null && overview.energy.value.pendingCount > 0);
  const costCurrency = computed(() => tariff.value?.currency ?? 'GBP');
  const costValue = computed(() =>
    costPending.value ? '—' : formatEnergyCost(cost.value?.totalCost, costCurrency.value)
  );
  const energyCostValue = computed(() =>
    costPending.value ? '—' : formatEnergyCost(cost.value?.energyCost, costCurrency.value)
  );
  const standingCostValue = computed(() =>
    cost.value ? formatEnergyCost(cost.value.standingCharge, costCurrency.value) : '—'
  );

  const rows = computed<SensorRow[]>(() =>
    overview.sensors.value.map((sensor) => {
      const reading = overview.readings.value.get(sensor.key) ?? {
        sensor,
        value: null,
        live: false,
        state: 'unknown' as const,
      };
      const included = !overview.excludedKeys.value.has(sensor.key);
      let periodKwh: number | null = null;
      let periodCost: number | null = null;
      let costPartial = false;
      let costMixed = false;
      let partial = false;
      let loading = false;
      let error = '';
      if (sensor.role === 'counter' && included && range.value) {
        const entry = overview.entries.value[sensor.key];
        if (entry?.rangeKey === overview.rangeKey.value) {
          if (entry.status === 'loading') loading = true;
          else if (entry.status === 'error') error = entry.error || 'History could not be loaded.';
          else if (entry.series) {
            const consumption = counterConsumption(entry.series);
            periodKwh = consumption.observedKwh;
            partial = consumption.partial;
          }
        } else if (!isConnected.value) {
          error = 'Connect to load history.';
        } else {
          loading = true;
        }
        const priced = cost.value?.results.get(sensor.key);
        periodCost = priced?.cost ?? null;
        costPartial = priced?.partial ?? false;
        costMixed = priced?.mixed ?? false;
      }
      return { sensor, reading, included, periodKwh, periodCost, costPartial, costMixed, partial, loading, error };
    })
  );
  const includedCount = computed(() => overview.includedSensors.value.length);
  const excludedCount = computed(
    () => overview.sensors.value.filter((sensor) => overview.excludedKeys.value.has(sensor.key)).length
  );
  const allExcluded = computed(() => overview.sensors.value.length > 0 && includedCount.value === 0);
  const includedCounterSensors = computed(() =>
    overview.includedSensors.value.filter((sensor) => sensor.role === 'counter')
  );
  const includedCounterCount = computed(() => includedCounterSensors.value.length);
  const energy = computed(() => overview.energy.value);
  const energyValue = computed(() =>
    energy.value.pendingCount > 0 ? '—' : formatQuantity(energy.value.totalKwh, 'energy')
  );
  const energyStatus = computed(() => {
    const current = energy.value;
    if (current.totalCount === 0) return 'Include cumulative energy counters below to calculate period consumption.';
    if (current.pendingCount) {
      return `Loading history for ${current.pendingCount} of ${current.totalCount} counter${current.totalCount === 1 ? '' : 's'}…`;
    }
    if (!isConnected.value && current.readyCount === 0) {
      return 'Connect to the hub to load recorded consumption.';
    }
    if (current.readyCount === 0) {
      return `${current.errorCount} counter${current.errorCount === 1 ? '' : 's'} could not be loaded; no observed total is available.`;
    }
    const base = `Observed across ${current.readyCount} included counter${current.readyCount === 1 ? '' : 's'}`;
    if (current.errorCount) {
      return `${current.errorCount} counter${current.errorCount === 1 ? '' : 's'} unavailable; ${base.toLowerCase()}, so the total is incomplete.`;
    }
    if (current.partial) return `${base} · partial coverage; missing periods are not counted as zero.`;
    return `${base} · complete coverage.`;
  });

  function refresh() {
    if (!isConnected.value) return;
    rangeEnd.value = Date.now();
    overview.refresh();
    sensorHistory.refresh();
  }

  function readingClass(state: SensorReading['state']) {
    return `is-${state}`;
  }
  function sensorHistoryRoute(sensor: PowerSensor) {
    return {
      name: RouteName.DevicePage,
      params: { id: sensor.deviceId },
      query: { tab: 'history', expose: sensor.exposeName },
    };
  }
  function sensorHistoryAriaLabel(sensor: PowerSensor) {
    return `View ${sensor.label} history for ${sensor.deviceName}`;
  }
  function describePeriod(row: SensorRow) {
    if (!row.included) return 'Excluded from totals and charts';
    if (row.error) return row.error;
    if (row.loading) return 'Loading period history…';
    if (row.periodKwh === null) return 'No complete counter delta for this period';
    const parts = [formatQuantity(row.periodKwh, 'energy')];
    if (row.periodCost !== null && tariff.value) parts.push(formatEnergyCost(row.periodCost, tariff.value.currency));
    if (row.partial || row.costPartial) parts.push('partial coverage');
    if (row.costMixed) parts.push('mixed-price estimate');
    return parts.join(' · ');
  }
</script>

<template>
  <section class="nh-power" aria-label="Power overview">
    <p v-if="!isConnected" class="nh-alert is-warn" role="status">
      <UiIcon name="offline" />
      <span>Offline — showing the last hub snapshot. Live readings may be last known and history refresh resumes when connected.</span>
    </p>

    <UiEmpty
      v-if="!overview.sensors.value.length"
      icon="power"
      title="No power sensors detected"
      text="No enabled device exposes a numeric power, energy, current, voltage, frequency, power factor, apparent power or reactive power measurement with a recognised unit."
      :heading-level="2">
      <UiButton :to="{ name: RouteName.GroupDashboard, query: { lens: 'devices' } }" icon="devices">Browse devices</UiButton>
    </UiEmpty>

    <template v-else>
      <div v-if="allExcluded" class="nh-alert is-info nh-power-all-excluded" role="status">
        <UiIcon name="info" />
        <span>All power sensors are excluded from totals and charts.</span>
        <UiButton size="sm" @click="overview.includeAll">Include all</UiButton>
      </div>

      <section v-if="overview.gauges.value.length" class="nh-power-section" aria-labelledby="power-live-heading">
        <header class="nh-power-section-head">
          <h2 id="power-live-heading">Live electricity</h2>
          <p>Totals sum fresh online readings; voltage, frequency and power factor show averages. Stale, offline or missing sensors are excluded from the live value. These readings are current and are not filtered by the recorded period below.</p>
        </header>
        <div class="nh-power-gauges">
          <PowerGauge v-for="summary in overview.gauges.value" :key="summary.quantity" :summary="summary" />
        </div>
      </section>

      <section class="nh-power-section nh-power-recorded" aria-labelledby="power-recorded-heading">
        <header class="nh-power-section-head">
          <h2 id="power-recorded-heading">Recorded consumption</h2>
          <p>Choose a period for cumulative energy totals, charts and sensor history.</p>
        </header>
        <div class="nh-power-toolbar">
          <label class="nh-power-field" for="power-period">
            <span>Period</span>
            <UiSelect
              id="power-period"
              :model-value="preset"
              :options="periodOptions"
              label="Period"
              @update:model-value="setPreset" />
          </label>
          <UiButton icon="refresh" :disabled="!isConnected" @click="refresh">Refresh</UiButton>
        </div>
        <p class="nh-power-zone">{{ zoneLabel }}<template v-if="rangeLabel"> · {{ rangeLabel }}</template></p>
        <div v-if="preset === 'custom'" class="nh-power-custom-range">
          <label for="power-from">From<input id="power-from" v-model="customFrom" class="nh-input" type="datetime-local" step="0.001" /></label>
          <label for="power-to">To<input id="power-to" v-model="customTo" class="nh-input" type="datetime-local" step="0.001" /></label>
        </div>
        <p v-if="rangeMessage" class="nh-alert is-warn" role="status">{{ rangeMessage }}</p>

        <template v-if="range">
          <UiCard title="Energy consumption" icon="power" :heading-level="2">
            <template #tools>
              <UiChip v-if="energy.partial && energy.pendingCount === 0" tone="warn" icon="warn">Partial coverage</UiChip>
            </template>
            <div class="nh-power-total">
              <span class="nh-power-total-label">Observed consumption</span>
              <strong class="nh-power-total-value">{{ energyValue }}</strong>
              <p class="nh-power-total-note" role="status">{{ energyStatus }}</p>
            </div>
            <div class="nh-power-cost" :data-tariff-state="tariff ? 'configured' : 'unset'">
              <template v-if="!tariff">
                <p class="nh-power-cost-note">Add a tariff to estimate the cost of this period.</p>
                <UiButton size="sm" icon="settingsEnergy" :to="energySettingsRoute">Set up tariff</UiButton>
              </template>
              <template v-else>
                <div class="nh-power-cost-head">
                  <span class="nh-power-total-label">Estimated cost</span>
                  <UiChip tone="muted">Estimate</UiChip>
                </div>
                <strong class="nh-power-cost-value">{{ costValue }}</strong>
                <p class="nh-power-cost-note">
                  Energy {{ energyCostValue }} + standing charge {{ standingCostValue }} ·
                  {{ tariffSourceLabel(tariff.source) }}
                </p>
                <p class="nh-power-cost-note">Tariff: {{ tariffRatesSummary(tariff) }}</p>
                <p v-if="costPending" role="status">Loading history to estimate cost…</p>
                <p v-else-if="includedCounterCount && cost?.partial" class="nh-power-cost-note">
                  Partial coverage — cost includes observed consumption only; missing periods are not counted as zero.
                </p>
                <p v-if="cost?.mixed" class="nh-power-cost-note">
                  Some readings span a price change; those parts use a time-weighted estimate.
                </p>
                <UiButton size="sm" variant="ghost" icon="settingsEnergy" :to="energySettingsRoute">Edit tariff</UiButton>
              </template>
            </div>
            <div v-if="includedCounterCount" class="nh-power-included-sources">
              <span class="nh-power-sources-label">Included counters</span>
              <ul aria-label="Included energy counters">
                <li v-for="sensor in includedCounterSensors" :key="sensor.key">
                  <RouterLink :to="sensorHistoryRoute(sensor)" class="nh-power-device-link">
                    {{ sensor.deviceName }} · {{ sensor.label }}
                  </RouterLink>
                </li>
              </ul>
            </div>
            <p v-if="!includedCounterCount" class="nh-muted nh-power-note">
              Cumulative counters (for example energy or total_energy in kWh/Wh) are summed here. Period readings such as
              energy_today or energy_month are listed below but never added to totals.
            </p>
          </UiCard>

          <div class="nh-power-charts">
            <UiCard title="Consumption over period" icon="chart" :heading-level="2">
              <p v-if="!includedCounterCount" class="nh-muted">
                Include cumulative energy counters to chart consumption over this period.
              </p>
              <p v-else-if="!isConnected && energy.readyCount === 0" class="nh-muted" role="status">
                Connect to load recorded consumption.
              </p>
              <p v-else-if="energy.totalCount > 0 && energy.readyCount === 0 && energy.pendingCount > 0" role="status">
                Loading recorded consumption…
              </p>
              <p v-else-if="energy.totalCount > 0 && energy.readyCount === 0" class="nh-alert is-warn" role="alert">
                Recorded consumption could not be loaded. Use Retry on the affected sensor below.
              </p>
              <PowerBarChart v-else :buckets="overview.chartBuckets.value" :zone="timezone" label="Household energy consumption" />
            </UiCard>
            <UiCard title="Consumption by sensor" icon="chart" :heading-level="2">
              <p v-if="!includedCounterCount" class="nh-muted">
                Include cumulative energy counters to see each sensor's share.
              </p>
              <p v-else-if="!isConnected && energy.readyCount === 0" class="nh-muted" role="status">
                Connect to load consumption shares.
              </p>
              <p v-else-if="energy.totalCount > 0 && energy.readyCount === 0 && energy.pendingCount > 0" role="status">
                Loading consumption shares…
              </p>
              <p v-else-if="energy.totalCount > 0 && energy.readyCount === 0" class="nh-alert is-warn" role="alert">
                Consumption shares are unavailable until an included counter loads.
              </p>
              <PowerContributionRing v-else :slices="overview.contributions.value" />
            </UiCard>
          </div>

          <UiCard title="Sensor history" icon="chart" :heading-level="2">
            <div class="nh-power-history-controls">
              <label class="nh-power-field" for="power-sensor-history">
                <span>Sensor</span>
                <UiSelect
                  id="power-sensor-history"
                  :model-value="selectedKey"
                  :options="sensorOptions"
                  label="Sensor to chart"
                  placeholder="Choose a sensor"
                  @update:model-value="setSelectedSensor" />
              </label>
              <UiButton v-if="selectedSensor" icon="refresh" :disabled="!isConnected" @click="sensorHistory.refresh()">Refresh history</UiButton>
            </div>
            <p v-if="!selectedSensor" class="nh-muted">
              Choose a sensor to chart its recorded history for the selected period. Instantaneous readings use a line chart;
              cumulative energy counters use consumption bars.
            </p>
            <p v-else-if="!isConnected" class="nh-alert is-warn" role="status">History is unavailable while offline.</p>
            <p v-else-if="sensorHistory.entry.value?.status === 'loading'" role="status">Loading sensor history…</p>
            <p v-else-if="sensorHistory.entry.value?.status === 'error'" class="nh-alert is-danger" role="alert">
              {{ sensorHistory.entry.value.error }}
            </p>
            <p v-else-if="!sensorSeries" role="status">No recorded history for this sensor in the selected period.</p>
            <template v-else>
              <PowerBarChart
                v-if="selectedSensor.role === 'counter'"
                :buckets="sensorCounterBuckets"
                :zone="timezone"
                :label="`${selectedSensor.deviceName} · ${selectedSensor.label}`" />
              <NumericHistory v-else :series="sensorSeries" :expose="selectedSensor.expose" />
            </template>
          </UiCard>
        </template>
        <p v-else class="nh-muted">Choose a valid period to load energy consumption and sensor history.</p>
      </section>

      <UiCard title="Sensors" icon="devices" :heading-level="2">
        <template #tools>
          <span class="nh-muted nh-power-sensor-count" role="status">{{ includedCount }} of {{ overview.sensors.value.length }} included</span>
          <UiButton v-if="excludedCount" size="sm" variant="ghost" @click="overview.includeAll">Include all</UiButton>
        </template>
        <p v-if="!excludedCount" class="nh-muted nh-power-note">
          Exclude overlapping or upstream meters so the totals do not count the same load twice.
        </p>
        <ul class="nh-power-sensor-list">
          <li
            v-for="row in rows"
            :key="row.sensor.key"
            class="nh-power-sensor-row"
            :data-power-sensor="row.sensor.key"
            :data-device-id="row.sensor.deviceId"
            :data-expose="row.sensor.exposeName">
            <div class="nh-power-sensor-main">
              <span class="nh-power-sensor-names">
                <RouterLink
                  :to="sensorHistoryRoute(row.sensor)"
                  class="nh-power-device-link"
                  :aria-label="sensorHistoryAriaLabel(row.sensor)">
                  {{ row.sensor.deviceName }}
                </RouterLink>
                <span class="nh-power-sensor-label">
                  {{ row.sensor.label }} · {{ powerQuantityLabel(row.sensor.quantity) }}
                  <UiChip v-if="row.sensor.role === 'period'" tone="muted">Period reading · not summed</UiChip>
                </span>
              </span>
              <span class="nh-power-sensor-value">
                <b>{{ formatQuantity(row.reading.value, row.sensor.quantity) }}</b>
                <small :class="readingClass(row.reading.state)">{{ sensorStateLabel(row.reading.state) }}</small>
              </span>
            </div>
            <div class="nh-power-sensor-detail">
              <template v-if="row.sensor.role === 'counter'">
                <span v-if="row.error" class="nh-power-error" role="alert">
                  {{ row.error }}
                  <UiButton
                    v-if="isConnected"
                    size="sm"
                    variant="ghost"
                    :aria-label="`Retry history for ${row.sensor.deviceName} ${row.sensor.label}`"
                    @click="overview.retrySensor(row.sensor.key)">Retry</UiButton>
                </span>
                <span v-else>{{ describePeriod(row) }}</span>
              </template>
              <span v-else-if="row.sensor.role === 'period'">Current period reading · never added to consumption totals</span>
              <span v-else>{{ powerQuantityLabel(row.sensor.quantity) }} sensor · {{ row.sensor.originalUnit || 'unitless' }} reading normalised for totals</span>
            </div>
            <label class="nh-power-include">
              <input
                type="checkbox"
                :checked="row.included"
                :aria-label="`Include ${row.sensor.deviceName} ${row.sensor.label} in totals`"
                @change="overview.toggleSensor(row.sensor.key)" />
              <span>{{ row.included ? 'Included' : 'Excluded' }}</span>
            </label>
          </li>
        </ul>
      </UiCard>
    </template>
  </section>
</template>

<style scoped>
  .nh-power {
    display: flex;
    flex-direction: column;
    gap: var(--nh-space);
    min-width: 0;
  }
  .nh-power :deep(.nh-card) {
    margin: 0;
  }
  .nh-power-toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.6rem;
  }
  .nh-power-field {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    min-width: 0;
    flex: 1 1 10rem;
    max-width: 18rem;
    font-size: 0.75rem;
    color: var(--nh-text-muted);
  }
  .nh-power-field :deep(.nh-select),
  .nh-power-field .nh-select {
    width: 100%;
  }
  .nh-power-zone {
    margin: -0.4rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.75rem;
  }
  .nh-power-custom-range {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
  }
  .nh-power-custom-range label {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    font-size: 0.75rem;
    color: var(--nh-text-muted);
    flex: 1 1 11rem;
    min-width: 0;
  }
  .nh-power-custom-range .nh-input {
    width: 100%;
    min-height: 44px;
  }
  .nh-power-all-excluded {
    margin: 0;
  }
  .nh-power-section {
    min-width: 0;
  }
  .nh-power-recorded {
    display: flex;
    flex-direction: column;
    gap: var(--nh-space);
  }
  .nh-power-section-head {
    margin-bottom: 0.65rem;
  }
  .nh-power-section-head h2 {
    margin: 0;
    font-size: 1rem;
    font-weight: 700;
  }
  .nh-power-section-head p {
    margin: 0.25rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.78rem;
    max-width: 54rem;
  }
  .nh-power-gauges {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 10.5rem), 1fr));
    gap: 0.7rem;
  }
  .nh-power-total {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }
  .nh-power-total-label {
    color: var(--nh-text-muted);
    font-size: 0.75rem;
  }
  .nh-power-total-value {
    font-size: clamp(1.8rem, 4vw, 2.5rem);
    line-height: 1.1;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .nh-power-cost {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.35rem;
    margin-top: 0.85rem;
    padding-top: 0.85rem;
    border-top: var(--nh-border-w) solid var(--nh-border);
    min-width: 0;
  }
  .nh-power-cost-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
  }
  .nh-power-cost-value {
    font-size: clamp(1.35rem, 3vw, 1.8rem);
    line-height: 1.15;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .nh-power-cost-note {
    margin: 0;
    font-size: 0.78rem;
    line-height: 1.4;
  }
  .nh-power-total-note,
  .nh-power-note {
    margin: 0.45rem 0 0;
    font-size: 0.78rem;
    line-height: 1.4;
  }
  .nh-power-included-sources {
    margin-top: 0.55rem;
    color: var(--nh-text-muted);
    font-size: 0.75rem;
  }
  .nh-power-sources-label {
    font-weight: 600;
  }
  .nh-power-included-sources ul {
    display: flex;
    flex-wrap: wrap;
    gap: 0.2rem 0.75rem;
    margin: 0.25rem 0 0;
    padding: 0;
    list-style: none;
  }
  .nh-power-included-sources .nh-power-device-link {
    font-size: 0.75rem;
    font-weight: 600;
  }
  .nh-power-charts {
    display: grid;
    grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr);
    gap: var(--nh-space);
    align-items: start;
  }
  .nh-power-history-controls {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.6rem;
    margin-bottom: 0.75rem;
  }
  .nh-power-sensor-count {
    font-size: 0.75rem;
  }
  .nh-power-sensor-list {
    list-style: none;
    margin: 0.7rem 0 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
  }
  .nh-power-sensor-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 0.25rem 0.75rem;
    align-items: center;
    padding: 0.65rem 0.7rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    min-width: 0;
  }
  .nh-power-sensor-main {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 0.75rem;
    min-width: 0;
    grid-column: 1;
  }
  .nh-power-sensor-names {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    min-width: 0;
  }
  .nh-power-device-link {
    color: var(--nh-accent-strong);
    font-size: 0.85rem;
    font-weight: 650;
    text-decoration: none;
    overflow-wrap: anywhere;
  }
  .nh-power-device-link:hover {
    text-decoration: underline;
  }
  .nh-power-sensor-label {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.3rem;
    color: var(--nh-text-muted);
    font-size: 0.74rem;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  .nh-power-sensor-value {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 0.1rem;
    text-align: right;
    flex: none;
    max-width: 9rem;
  }
  .nh-power-sensor-value b {
    font-size: 0.86rem;
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .nh-power-sensor-value small {
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    line-height: 1.25;
  }
  .nh-power-sensor-value small.is-live {
    color: var(--nh-ok-strong);
  }
  .nh-power-sensor-value small.is-stale,
  .nh-power-sensor-value small.is-offline,
  .nh-power-sensor-value small.is-quiet {
    color: var(--nh-warn-strong);
  }
  .nh-power-sensor-detail {
    grid-column: 1;
    color: var(--nh-text-muted);
    font-size: 0.74rem;
    line-height: 1.35;
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .nh-power-error {
    color: var(--nh-danger-strong);
  }
  .nh-power-include {
    grid-column: 2;
    grid-row: 1 / span 2;
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    min-height: 44px;
    color: var(--nh-text-muted);
    font-size: 0.74rem;
    white-space: nowrap;
    cursor: pointer;
  }
  .nh-power-include input {
    width: 1.15rem;
    height: 1.15rem;
    accent-color: var(--nh-accent);
  }
  @media (max-width: 900px) {
    .nh-power-charts {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  @media (max-width: 560px) {
    .nh-power-field {
      max-width: none;
    }
    .nh-power-sensor-row {
      grid-template-columns: minmax(0, 1fr);
    }
    .nh-power-sensor-main,
    .nh-power-sensor-detail,
    .nh-power-include {
      grid-column: 1;
    }
    .nh-power-sensor-main {
      flex-wrap: wrap;
    }
    .nh-power-sensor-value {
      align-items: flex-start;
      text-align: left;
      max-width: none;
    }
    .nh-power-include {
      grid-row: auto;
      justify-content: flex-start;
    }
  }
</style>
