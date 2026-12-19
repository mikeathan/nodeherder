<script setup lang="ts">
  /*
   * Persisted single-receiver range calibration editor (spec 127 T011a).
   *
   * Values are validated against the shared Go/TS bounds before any save. Derivation helpers
   * compute a preview from measurements but never apply it until the operator explicitly does so.
   */
  import { computed, reactive, ref, watch } from 'vue';
  import type {
    ObservationCalibrationView,
    ObservationSourceDescriptor,
  } from '@/types/observations.type';
  import { formatWithUnit } from '@/utils/units';
  import {
    DEFAULT_PATH_LOSS_EXPONENT,
    DEFAULT_TX_POWER_AT_1M,
    MAX_PATH_LOSS_EXPONENT,
    MAX_RX_OFFSET_DB,
    MAX_TX_POWER_AT_1M,
    MIN_PATH_LOSS_EXPONENT,
    MIN_RX_OFFSET_DB,
    MIN_TX_POWER_AT_1M,
    derivePathLossExponent,
    deriveReceiverOffsetDb,
    isValidRangeCalibration,
  } from '@/domain/observations/range';
  import UiButton from '@/components/ui/UiButton.vue';

  const props = defineProps<{
    calibration?: ObservationCalibrationView;
    sources: ObservationSourceDescriptor[];
    pending?: boolean;
  }>();

  const emit = defineEmits<{
    (event: 'save', payload: ObservationCalibrationView): void;
    (event: 'reset'): void;
  }>();

  type NumericInput = string | number;
  const draft = reactive<{
    txPowerAt1m: NumericInput;
    pathLossExponent: NumericInput;
    receiverOffsets: Record<string, NumericInput>;
  }>({
    txPowerAt1m: '',
    pathLossExponent: '',
    receiverOffsets: {},
  });
  const validationError = ref('');

  const calibrationSignature = computed(() =>
    JSON.stringify({
      tx: props.calibration?.txPowerAt1m ?? DEFAULT_TX_POWER_AT_1M,
      n: props.calibration?.pathLossExponent ?? DEFAULT_PATH_LOSS_EXPONENT,
      offsets: props.calibration?.receiverOffsets ?? {},
    }),
  );

  const sourceIds = computed(() => {
    const ids = new Set<string>();
    for (const source of props.sources) ids.add(source.id);
    for (const id of Object.keys(props.calibration?.receiverOffsets ?? {})) ids.add(id);
    for (const id of Object.keys(draft.receiverOffsets)) ids.add(id);
    return [...ids].sort();
  });

  function syncDraft(): void {
    draft.txPowerAt1m = String(props.calibration?.txPowerAt1m ?? DEFAULT_TX_POWER_AT_1M);
    draft.pathLossExponent = String(props.calibration?.pathLossExponent ?? DEFAULT_PATH_LOSS_EXPONENT);
    const offsets: Record<string, string> = {};
    for (const [id, value] of Object.entries(props.calibration?.receiverOffsets ?? {})) {
      offsets[id] = String(value);
    }
    for (const id of Object.keys(draft.receiverOffsets)) {
      if (!(id in offsets)) offsets[id] = '';
    }
    draft.receiverOffsets = offsets;
  }

  watch(calibrationSignature, syncDraft, { immediate: true });
  watch(
    sourceIds,
    (ids) => {
      for (const id of ids) {
        if (!(id in draft.receiverOffsets)) draft.receiverOffsets[id] = '';
      }
    },
    { immediate: true },
  );

  function parseNumber(value: NumericInput | null | undefined): number | null {
    if (value === null || value === undefined) return null;
    if (typeof value === 'number') return Number.isFinite(value) ? value : null;
    const trimmed = value.trim();
    if (!trimmed) return null;
    const parsed = Number(trimmed);
    return Number.isFinite(parsed) ? parsed : null;
  }

  function editableOffsetIds(): string[] {
    return sourceIds.value.filter((id) => id in draft.receiverOffsets);
  }

  function saveCalibration(): void {
    validationError.value = '';
    const txPowerAt1m = parseNumber(draft.txPowerAt1m);
    const pathLossExponent = parseNumber(draft.pathLossExponent);
    if (txPowerAt1m === null || pathLossExponent === null) {
      validationError.value = 'TX power and path-loss exponent must be numbers.';
      return;
    }
    if (!isValidRangeCalibration(txPowerAt1m, pathLossExponent, 0)) {
      validationError.value =
        `TX power must be ${MIN_TX_POWER_AT_1M} to ${MAX_TX_POWER_AT_1M} dBm and exponent ` +
        `${MIN_PATH_LOSS_EXPONENT} to ${MAX_PATH_LOSS_EXPONENT}.`;
      return;
    }
    const receiverOffsets: Record<string, number> = {};
    for (const [id, raw] of Object.entries(draft.receiverOffsets)) {
      if (typeof raw === 'string' && !raw.trim()) continue;
      const offset = parseNumber(raw);
      if (offset === null || offset < MIN_RX_OFFSET_DB || offset > MAX_RX_OFFSET_DB) {
        validationError.value = `Receiver offset for ${id} must be ${MIN_RX_OFFSET_DB} to ${MAX_RX_OFFSET_DB} dB.`;
        return;
      }
      receiverOffsets[id] = offset;
    }
    emit('save', {
      txPowerAt1m,
      pathLossExponent,
      ...(Object.keys(receiverOffsets).length > 0 ? { receiverOffsets } : {}),
    });
  }

  function resetCalibration(): void {
    validationError.value = '';
    derivationError.value = '';
    previewExponent.value = null;
    previewOffset.value = null;
    emit('reset');
  }

  // Path-loss derivation preview.
  const deriveRssiAt1m = ref<NumericInput>('');
  const deriveRssiAtSecond = ref<NumericInput>('');
  const deriveDistanceMetres = ref<NumericInput>('');
  const previewExponent = ref<number | null>(null);
  const derivationError = ref('');

  function previewPathLoss(): void {
    derivationError.value = '';
    previewExponent.value = null;
    const at1m = parseNumber(deriveRssiAt1m.value);
    const atSecond = parseNumber(deriveRssiAtSecond.value);
    const distance = parseNumber(deriveDistanceMetres.value);
    if (at1m === null || atSecond === null || distance === null) {
      derivationError.value = 'Enter RSSI at 1 m, RSSI at the second distance and that distance in metres.';
      return;
    }
    const derived = derivePathLossExponent(at1m, atSecond, distance);
    if (derived === null) {
      derivationError.value = 'Those measurements cannot produce a valid exponent; check the values and stronger-at-closer-distance rule.';
      return;
    }
    previewExponent.value = derived;
  }

  function applyPathLossPreview(): void {
    if (previewExponent.value === null) return;
    draft.pathLossExponent = String(Number(previewExponent.value.toFixed(2)));
    previewExponent.value = null;
  }

  // Per-receiver offset derivation preview.
  const deriveReferenceRssi = ref<NumericInput>('');
  const deriveReceiverRssi = ref<NumericInput>('');
  const deriveSourceId = ref('');
  const previewOffset = ref<number | null>(null);

  watch(
    sourceIds,
    (ids) => {
      if (!deriveSourceId.value && ids.length > 0) deriveSourceId.value = ids[0] ?? '';
    },
    { immediate: true },
  );

  function previewReceiverOffset(): void {
    derivationError.value = '';
    previewOffset.value = null;
    const reference = parseNumber(deriveReferenceRssi.value);
    const receiver = parseNumber(deriveReceiverRssi.value);
    if (!deriveSourceId.value || reference === null || receiver === null) {
      derivationError.value = 'Choose a source and enter both receivers\' RSSI readings.';
      return;
    }
    const derived = deriveReceiverOffsetDb(reference, receiver);
    if (derived === null) {
      derivationError.value = 'Those readings cannot produce an offset within the supported bounds.';
      return;
    }
    previewOffset.value = derived;
  }

  function applyOffsetPreview(): void {
    if (previewOffset.value === null || !deriveSourceId.value) return;
    draft.receiverOffsets[deriveSourceId.value] = String(Number(previewOffset.value.toFixed(1)));
    previewOffset.value = null;
  }

  const calibrationSummary = computed(() => {
    const exponent = parseNumber(draft.pathLossExponent) ?? DEFAULT_PATH_LOSS_EXPONENT;
    return `${formatWithUnit(parseNumber(draft.txPowerAt1m) ?? DEFAULT_TX_POWER_AT_1M, 'dBm', { digits: 1 })} · n ${exponent}`;
  });
</script>

<template>
  <section class="calibration-editor" aria-label="Range calibration settings">
    <p class="calibration-editor__note">
      Single-receiver range is an estimate from signal strength and declared transmitter power,
      never a bearing or 2D position. Saved values apply to subsequent range bands.
    </p>
    <div class="calibration-editor__grid">
      <label class="calibration-editor__field">
        <span>TX power at 1 m (dBm)</span>
        <input v-model="draft.txPowerAt1m" type="number" step="0.5" inputmode="decimal" />
      </label>
      <label class="calibration-editor__field">
        <span>Path-loss exponent</span>
        <input v-model="draft.pathLossExponent" type="number" step="0.1" inputmode="decimal" />
      </label>
    </div>
    <p class="calibration-editor__summary" aria-live="polite">{{ calibrationSummary }}</p>

    <fieldset v-if="editableOffsetIds().length > 0" class="calibration-editor__offsets">
      <legend>Per-source receiver offset (dB, positive corrects a weak reader)</legend>
      <div v-for="id in editableOffsetIds()" :key="id" class="calibration-editor__offset-row">
        <label :for="`calibration-offset-${id}`">{{ id }}</label>
        <input
          :id="`calibration-offset-${id}`"
          v-model="draft.receiverOffsets[id]"
          type="number"
          step="0.5"
          inputmode="decimal"
          placeholder="0"
        />
      </div>
    </fieldset>

    <details class="calibration-editor__derive">
      <summary>Derive from measurements (preview before applying)</summary>
      <div class="calibration-editor__derive-block">
        <h4>Path-loss exponent</h4>
        <div class="calibration-editor__grid calibration-editor__grid--three">
          <label class="calibration-editor__field">
            <span>RSSI at 1 m (dBm)</span>
            <input v-model="deriveRssiAt1m" type="number" step="1" inputmode="decimal" />
          </label>
          <label class="calibration-editor__field">
            <span>RSSI at second distance (dBm)</span>
            <input v-model="deriveRssiAtSecond" type="number" step="1" inputmode="decimal" />
          </label>
          <label class="calibration-editor__field">
            <span>Second distance (m)</span>
            <input v-model="deriveDistanceMetres" type="number" step="0.1" minimum="1.1" inputmode="decimal" />
          </label>
        </div>
        <div class="calibration-editor__derive-actions">
          <UiButton size="sm" type="button" @click="previewPathLoss">Preview exponent</UiButton>
          <span v-if="previewExponent !== null" class="calibration-editor__preview" role="status">
            Preview: n {{ Number(previewExponent.toFixed(2)) }}
            <UiButton size="sm" type="button" @click="applyPathLossPreview">Apply exponent</UiButton>
          </span>
        </div>
      </div>
      <div class="calibration-editor__derive-block">
        <h4>Receiver offset</h4>
        <div class="calibration-editor__grid calibration-editor__grid--three">
          <label class="calibration-editor__field">
            <span>Reference receiver RSSI (dBm)</span>
            <input v-model="deriveReferenceRssi" type="number" step="1" inputmode="decimal" />
          </label>
          <label class="calibration-editor__field">
            <span>This receiver RSSI (dBm)</span>
            <input v-model="deriveReceiverRssi" type="number" step="1" inputmode="decimal" />
          </label>
          <label class="calibration-editor__field">
            <span>Source</span>
            <select v-model="deriveSourceId">
              <option v-for="id in sourceIds" :key="id" :value="id">{{ id }}</option>
            </select>
          </label>
        </div>
        <div class="calibration-editor__derive-actions">
          <UiButton size="sm" type="button" @click="previewReceiverOffset">Preview offset</UiButton>
          <span v-if="previewOffset !== null" class="calibration-editor__preview" role="status">
            Preview: {{ formatWithUnit(previewOffset, 'dB', { digits: 1 }) }}
            <UiButton size="sm" type="button" @click="applyOffsetPreview">Apply offset</UiButton>
          </span>
        </div>
      </div>
      <p v-if="derivationError" class="calibration-editor__error" role="alert">{{ derivationError }}</p>
    </details>

    <p v-if="validationError" class="calibration-editor__error" role="alert">{{ validationError }}</p>
    <div class="calibration-editor__actions">
      <UiButton size="sm" variant="primary" type="button" :disabled="props.pending" @click="saveCalibration">
        Save calibration
      </UiButton>
      <UiButton size="sm" type="button" :disabled="props.pending" @click="resetCalibration">
        Reset to defaults
      </UiButton>
      <span v-if="props.pending" class="calibration-editor__pending" role="status">Saving…</span>
    </div>
  </section>
</template>

<style scoped>
  .calibration-editor {
    display: flex;
    flex-direction: column;
    gap: 0.65rem;
    padding: 0.75rem;
    min-width: 0;
  }

  .calibration-editor__note,
  .calibration-editor__summary,
  .calibration-editor__pending {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.72rem;
    line-height: 1.4;
  }

  .calibration-editor__grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
    gap: 0.55rem;
  }

  .calibration-editor__field {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    font-size: 0.7rem;
    color: var(--nh-text-muted);
  }

  .calibration-editor__field input,
  .calibration-editor__field select,
  .calibration-editor__offset-row input {
    background: var(--nh-surface);
    color: var(--nh-text);
    border: 1px solid var(--nh-border);
    border-radius: 0.4rem;
    font: inherit;
    font-size: 0.78rem;
    padding: 0.3rem 0.45rem;
    min-width: 0;
  }

  .calibration-editor__offsets {
    border: 1px solid var(--nh-border);
    border-radius: 0.5rem;
    padding: 0.5rem 0.65rem;
    margin: 0;
  }

  .calibration-editor__offsets legend {
    padding: 0 0.25rem;
    color: var(--nh-text-muted);
    font-size: 0.68rem;
  }

  .calibration-editor__offset-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(80px, 120px);
    align-items: center;
    gap: 0.5rem;
    padding: 0.2rem 0;
    font-size: 0.74rem;
  }

  .calibration-editor__derive {
    border: 1px dashed var(--nh-border);
    border-radius: 0.5rem;
    padding: 0.45rem 0.6rem;
    font-size: 0.72rem;
  }

  .calibration-editor__derive summary {
    cursor: pointer;
    color: var(--nh-text);
    font-weight: 600;
  }

  .calibration-editor__derive-block {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    margin-top: 0.55rem;
  }

  .calibration-editor__derive-block h4 {
    margin: 0;
    font-size: 0.74rem;
  }

  .calibration-editor__derive-actions,
  .calibration-editor__actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem 0.6rem;
  }

  .calibration-editor__preview {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    color: var(--nh-text);
  }

  .calibration-editor__error {
    margin: 0;
    color: var(--nh-danger-strong, var(--nh-danger));
    font-size: 0.72rem;
  }
</style>
