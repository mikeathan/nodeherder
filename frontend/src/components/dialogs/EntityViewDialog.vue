<script setup lang="ts">
  import { computed, ref } from 'vue';
  import { onBeforeRouteLeave } from 'vue-router';
  import { RouteName } from '@/types/router';
  import { useEntityDialog } from '@/composables/useEntityDialog';
  import { useHistoryQuery } from '@/composables/useHistoryQuery';
  import { useMediaQuery } from '@/composables/useMediaQuery';
  import { isLastKnownStatus, PRESENTATION_DETAIL, PRESENTATION_LABEL } from '@/domain/devices/presentation';
  import {
    binaryStateOf,
    controlOf,
    exposeKind,
    exposeDisplayLabel,
    exposeLabel,
    formatExposeValue,
    isWritable,
    measurementExposes,
  } from '@/domain/exposes';
  import type { Expose } from '@/types/device';
  import UiDialog from '@/components/ui/UiDialog.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import EntityAdjustment from '@/components/entity/EntityAdjustment.vue';
  import EntityMeter from '@/components/entity/EntityMeter.vue';
  import EntityReadout from '@/components/entity/EntityReadout.vue';
  import EntityPowerButton from '@/components/entity/EntityPowerButton.vue';
  import ExposeControl from '@/components/entity/ExposeControl.vue';
  import HistoryView from '@/components/chart/history/HistoryView.vue';
  import RelativeTime from '@/components/ui/RelativeTime.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import { exposeIcon } from '@/components/ui/icons';
  const props = defineProps<{ show: boolean; title?: string; id: string; name: string }>();
  const emit = defineEmits<{ close: [value: boolean] }>();
  const model = useEntityDialog(props.id, props.name);
  const { device, expose, adjustment, adjustable, selected, related, presentation } = model;
  const narrow = useMediaQuery('(max-width: 899px)');
  const now = ref(Date.now());
  const exists = computed(() => !!device.value?.exposes[selected.value]);
  const request = computed(() => {
    if (!exists.value || !props.show) return null;
    return { deviceId: props.id, exposes: [selected.value], from: now.value - 4 * 3600000, to: now.value };
  });
  const { entry, refresh } = useHistoryQuery(request);
  const series = computed(() => entry.value?.series.find((s) => s.name === selected.value));
  // The heading follows the selected expose; the legacy `title` prop stays declared for
  // caller compatibility but must not shadow this binding (vue/no-dupe-keys).
  const heading = computed(() => (expose.value ? exposeDisplayLabel(expose.value) : exposeLabel(selected.value)));
  const writable = computed(() => !!adjustment.value && controlOf(adjustment.value) !== 'none');
  const kind = computed(() => exposeKind(selected.value));
  const unknownCurrent = computed(
    () =>
      !adjustment.value ||
      adjustment.value.data === null ||
      adjustment.value.data === undefined ||
      adjustment.value.data === ''
  );
  const displayUnknown = computed(() => unknownCurrent.value || presentation.value === 'unknown');
  const current = computed(() =>
    adjustment.value && !displayUnknown.value ? formatExposeValue(adjustment.value) : 'Unknown'
  );
  const lastKnown = computed(() => !displayUnknown.value && isLastKnownStatus(presentation.value));
  const warningText = computed(() => PRESENTATION_LABEL[presentation.value] ?? '');
  const latest = computed(() => {
    const data = series.value?.data ?? [];
    for (let i = data.length - 1; i >= 0; i--) if (data[i].value !== null) return data[i];
    return null;
  });
  const modeControls = computed(() => related.value.filter((control) => isMode(control)));
  const extraControls = computed(() =>
    related.value.filter((control) => !isMode(control) && control.name !== selected.value)
  );
  const alertControl = computed(() =>
    extraControls.value.filter((control) => ['silence', 'test'].includes(control.name))
  );
  const powerControl = computed(() => extraControls.value.find((control) => control.name === 'state'));
  const powerState = computed(() => {
    if (!powerControl.value) return '';
    const state = binaryStateOf(powerControl.value);
    return state === null ? 'Unknown' : state ? 'On' : 'Off';
  });
  const otherExtraControls = computed(() =>
    extraControls.value.filter((control) => control.name !== 'state' && !['silence', 'test'].includes(control.name))
  );
  const hasControls = computed(
    () => modeControls.value.length > 0 || otherExtraControls.value.length > 0 || !!powerControl.value
  );
  const otherReadings = computed(() => {
    if (!device.value || writable.value) return [];
    const candidates = ['battery', 'signal'].includes(kind.value)
      ? Object.values(device.value.exposes).filter((reading) =>
          ['battery', 'battpercentage', 'battery_low', 'linkquality', 'rssi'].includes(reading.name))
      : measurementExposes(device.value);
    return candidates
      .filter((reading) => reading.name !== selected.value && !isWritable(reading) && hasReading(reading))
      .slice(0, 4);
  });
  const compactHistory = computed(
    () => narrow.value && (writable.value || adjustment.value?.name === 'energy')
  );
  // Geometry is a property of the view, never of an asynchronous history result.
  // Every entity uses the same full-screen phone shell, including offline/empty states.
  const wideDialog = computed(() => adjustable.value);
  function hasReading(reading: Expose) {
    return reading.data !== null && reading.data !== undefined && reading.data !== '';
  }
  function isMode(control: Expose) {
    return ['brightness', 'color_temp'].includes(control.name);
  }
  function controlLabel(entity: Expose) {
    if (entity.name === 'state') return 'Power';
    if (entity.name === 'color_temp') return 'Colour temp';
    return exposeDisplayLabel(entity);
  }
  function select(name: string) {
    selected.value = name;
  }
  function close() {
    emit('close', false);
  }
  function refreshHistory() {
    now.value = Date.now();
    refresh();
  }
  onBeforeRouteLeave(close);
</script>
<template>
  <UiDialog
    drag-dismiss
    :open="show"
    :title="heading"
    :wide="wideDialog"
    fullscreen-mobile
    @close="close">
    <div
      v-if="device && expose && adjustment"
      class="entity-detail"
      :class="[{ 'has-adjustment': adjustable }, `kind-${kind}`]">
      <RouterLink
        class="entity-device"
        :to="{ name: RouteName.DevicePage, params: { id: device.id } }"
        :aria-label="`Open ${device.friendly_name} device page`"
        title="Open device page"
        @click.left.exact="close">
        <span>{{ device.friendly_name }}</span>
        <UiIcon name="chevronRight" />
      </RouterLink>
      <p v-if="presentation !== 'online'" class="entity-warning" :class="`is-${presentation}`" role="status">
        {{ warningText }} · controls unavailable
      </p>
      <div class="entity-primary">
        <EntityAdjustment
          v-if="adjustable"
          :key="selected"
          :device="device"
          :expose="adjustment"
          :last-known="lastKnown"
          :force-unknown="displayUnknown" />
        <template v-else>
          <template v-if="adjustment.name === 'energy'">
            <EntityMeter :reading="current" />
            <p class="entity-seen">Device seen <RelativeTime :value="device.last_seen" /></p>
            <p v-if="lastKnown" class="entity-last-known"><span>{{ PRESENTATION_DETAIL['not-reporting'] }}</span> value</p>
          </template>
          <EntityReadout v-else :expose="adjustment" :reading="current" :unknown="displayUnknown" :seen="device.last_seen" :last-known="lastKnown" />
          <p v-if="displayUnknown && latest" class="entity-readout-note">
            Latest recorded {{ formatExposeValue(adjustment, latest.value) }} ·
            <RelativeTime :value="latest.timestamp" />
          </p>
          <p v-else-if="displayUnknown" class="entity-readout-note">No reading reported.</p>
          <div v-if="writable" class="entity-writable">
            <span class="entity-control-label">{{ controlLabel(adjustment) }}</span>
            <ExposeControl :device="device" :expose="adjustment" expanded />
          </div>
        </template>
        <div v-for="action in alertControl" :key="action.name" class="entity-writable">
          <span class="entity-control-label">{{ controlLabel(action) }}</span>
          <ExposeControl :device="device" :expose="action" :label="controlLabel(action)" />
        </div>
        <div v-if="hasControls" class="entity-controls">
          <button
            v-for="control in modeControls"
            :key="control.name"
            type="button"
            class="entity-mode"
            :aria-label="exposeDisplayLabel(control)"
            :aria-pressed="selected === control.name"
            @click="select(control.name)">
            <span class="entity-mode-icon"><UiIcon :path="exposeIcon(control.name)" /></span>
            <span class="entity-mode-label">{{ controlLabel(control) }}</span>
          </button>
          <EntityPowerButton v-if="powerControl && adjustable" :device="device" :expose="powerControl" />
          <div v-else-if="powerControl" class="entity-extra-control">
            <ExposeControl :device="device" :expose="powerControl" label="Power" />
            <span class="entity-control-label">Power</span>
            <span class="entity-control-state">{{ powerState }}</span>
          </div>
          <div v-for="control in otherExtraControls" :key="control.name" class="entity-extra-control">
            <ExposeControl :device="device" :expose="control" :label="controlLabel(control)" />
            <span class="entity-control-label">{{ controlLabel(control) }}</span>
          </div>
        </div>
      </div>
      <section class="entity-history" aria-label="Recent history">
        <header>
          <h3>Last 4 hours</h3>
          <UiButton
            variant="ghost"
            icon="refresh"
            label="Refresh history"
            :disabled="entry?.status === 'loading'"
            @click="refreshHistory" />
        </header>
        <p v-if="entry?.status === 'loading'" role="status">Loading history…</p>
        <p v-else-if="entry?.status === 'error'" role="alert">{{ entry.error }}</p>
        <HistoryView
          v-else-if="series"
          :series="series"
          :expose="adjustment"
          :compact="compactHistory" />
        <div v-else class="entity-history-empty">
          <UiIcon name="chart" />
          <p>No recorded history for this entity in the last 4 hours.</p>
          <small>History appears here when the device reports and metrics are recorded.</small>
        </div>
        <UiButton :to="{ name: RouteName.DevicePage, params: { id }, query: { tab: 'history', expose: selected } }" @click="close">View full history</UiButton>
      </section>
      <section v-if="otherReadings.length" class="entity-other" aria-label="Other readings">
        <h3>Other readings</h3>
        <dl>
          <div v-for="reading in otherReadings" :key="reading.name">
            <dt>{{ exposeDisplayLabel(reading) }}</dt>
            <dd>{{ formatExposeValue(reading) }}</dd>
          </div>
        </dl>
      </section>
    </div>
    <p v-else role="status">This entity is no longer available.</p>
  </UiDialog>
</template>
<style scoped>
  .entity-detail {
    display: grid;
    gap: 1rem;
    min-width: 0;
  }
  .entity-device {
    display: inline-flex;
    align-items: center;
    justify-self: start;
    gap: 0.3rem;
    min-width: 0;
    max-width: 100%;
    min-height: 1.5rem;
    color: var(--nh-text-muted);
    margin: 0;
    overflow-wrap: anywhere;
    text-decoration: underline;
    text-decoration-color: var(--nh-border-strong);
    text-underline-offset: 0.2em;
  }
  .entity-device .nh-ic {
    width: 1rem;
    height: 1rem;
    flex: none;
  }
  .entity-device:hover {
    color: var(--nh-accent);
    text-decoration-color: currentColor;
  }
  .entity-device:focus-visible {
    outline: 2px solid var(--nh-focus);
    outline-offset: 3px;
    border-radius: var(--nh-radius-s);
  }
  .entity-primary {
    min-width: 0;
  }
  .entity-seen {
    font-size: 0.8rem;
    color: var(--nh-text-muted);
  }
  .entity-readout-note {
    font-size: 0.8rem;
    color: var(--nh-text-muted);
  }
  .entity-warning {
    color: var(--nh-warn);
  }
  .entity-warning.is-offline {
    color: var(--nh-danger);
  }
  .entity-warning.is-starting {
    color: var(--nh-info);
  }
  .entity-last-known {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    margin-top: 0.25rem;
    color: var(--nh-warn);
    font-size: 0.75rem;
  }
  .entity-last-known > span {
    border: 1px solid color-mix(in srgb, var(--nh-warn) 35%, transparent);
    background: var(--nh-warn-soft);
    border-radius: 999px;
    padding: 0.05rem 0.35rem;
    font-size: 0.6rem;
    font-weight: 700;
    letter-spacing: 0.04em;
    text-transform: uppercase;
  }
  .entity-writable {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.75rem;
    padding: 0.5rem 0;
  }
  .entity-controls {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    align-items: flex-start;
    justify-content: flex-start;
    padding: 0.75rem 0 0.25rem;
  }
  .entity-controls > * {
    flex: 1 1 0;
    max-width: 6.5rem;
    min-width: 0;
  }
  .entity-control-label {
    font-size: 0.75rem;
    color: var(--nh-text);
    text-align: center;
    overflow-wrap: anywhere;
  }
  .entity-control-state {
    min-height: 1rem;
    font-size: 0.7rem;
    color: var(--nh-text-muted);
  }
  .entity-mode,
  .entity-extra-control {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: flex-start;
    gap: 0.4rem;
    min-width: 0;
    min-height: 44px;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--nh-text);
    font-size: 0.75rem;
  }
  .entity-mode {
    cursor: pointer;
  }
  .entity-mode-icon {
    display: grid;
    place-items: center;
    width: 3rem;
    height: 3rem;
    border-radius: 50%;
    border: 1px solid var(--nh-border-strong);
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    transition:
      background var(--nh-motion),
      border-color var(--nh-motion),
      color var(--nh-motion);
  }
  .entity-mode[aria-pressed='true'] .entity-mode-icon {
    background: var(--nh-accent-soft);
    border-color: var(--nh-accent);
    color: var(--nh-accent);
  }
  .entity-mode[aria-pressed='true'] .entity-mode-label {
    color: var(--nh-accent);
  }
  .entity-mode:focus-visible {
    outline: 3px solid var(--nh-focus);
    outline-offset: 3px;
    border-radius: var(--nh-radius-s);
  }
  .entity-mode-label {
    color: var(--nh-text-muted);
    overflow-wrap: anywhere;
  }
  .entity-extra-control :deep(.nh-xc) {
    min-height: 3rem;
    align-items: center;
  }
  .entity-history {
    min-width: 0;
  }
  .entity-history-empty {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    padding: 0.75rem 0 0.25rem;
    color: var(--nh-text-muted);
  }
  .entity-history-empty :deep(.nh-ic) {
    width: 1.5rem;
    height: 1.5rem;
  }
  .entity-history-empty p,
  .entity-history-empty small {
    margin: 0;
  }
  .entity-history-empty p {
    font-size: 0.85rem;
  }
  .entity-history-empty small {
    font-size: 0.75rem;
  }
  .entity-history > header {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  h3 {
    font-size: 0.9rem;
    margin: 0;
    font-weight: 500;
  }
  .entity-other {
    min-width: 0;
    margin-top: 0.25rem;
  }
  .entity-other dl {
    margin: 0.5rem 0 0;
  }
  .entity-other dl > div {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
    padding: 0.6rem 0;
    border-top: 1px solid var(--nh-border);
    font-size: 0.85rem;
  }
  .entity-other dt {
    color: var(--nh-text-muted);
  }
  .entity-other dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  @media (min-width: 900px) {
    .has-adjustment {
      grid-template-columns: minmax(0, 0.95fr) minmax(0, 1.05fr);
      gap: 1.5rem;
    }
    .has-adjustment .entity-device,
    .has-adjustment .entity-warning {
      grid-column: 1 / -1;
    }
    .has-adjustment .entity-history {
      align-self: start;
    }
    .has-adjustment .entity-other {
      grid-column: 1 / -1;
    }
  }
</style>
