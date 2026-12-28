<script setup lang="ts">
  /*
   * Energy tariff settings (spec 153). One hub-wide electricity tariff powers the
   * estimated cost on Home → Power. Manual entry supports flat and time-of-use rates;
   * the UK price cap selector fills editable dated Ofgem estimates. Saves go through
   * the protected HTTP route, and the backend broadcast plus local commit keep every
   * tab and the Power lens in step without optimistic pricing.
   */
  import { computed, ref, watch } from 'vue';
  import { store } from '@/store';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiField from '@/components/ui/UiField.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';
  import { confirm } from '@/composables/useConfirm';
  import {
    energyTariffError,
    formatRateInput,
    parseRateInput,
    rateInputLabel,
    tariffRatesSummary,
    type EnergyTariffBandDraft,
  } from '@/domain/power/tariff';
  import {
    UK_PRICE_CAP_PAYMENT_METHODS,
    UK_PRICE_CAP_PERIODS,
    UK_PRICE_CAP_REGIONS,
    buildUkPriceCapTariff,
    defaultUkPriceCapPeriod,
    ukPriceCapPeriod,
    type UkPriceCapPaymentMethodId,
  } from '@/domain/power/uk-price-cap';
  import { removeEnergyTariff, saveEnergyTariff } from '@/services/energy-tariff.service';
  import type { EnergyTariffType } from '@/types/settings.type';

  type SourceMode = 'manual' | 'uk-price-cap';
  const WEEKDAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'] as const;

  const savedTariff = computed<EnergyTariffType | null>(() => store.getters['hub/energyTariff']);
  const offline = computed(() => store.getters['ws/getConnectionStatus'] !== 'connected');
  const ready = computed(() => store.getters['hub/isInitialized']() === true);
  const locked = computed(() => offline.value || !ready.value);

  const sourceKind = ref<SourceMode>('manual');
  const periodId = ref(defaultUkPriceCapPeriod());
  const regionId = ref('great_britain');
  const paymentMethodId = ref<UkPriceCapPaymentMethodId>('direct_debit');
  const currency = ref('GBP');
  const unitRateText = ref('');
  const standingText = ref('');
  const bands = ref<EnergyTariffBandDraft[]>([]);

  const saving = ref(false);
  const removing = ref(false);
  const error = ref('');
  const notice = ref('');
  const edited = ref(false);

  const sourceOptions = [
    { value: 'manual', label: 'Manual entry' },
    { value: 'uk-price-cap', label: 'UK price cap estimate' },
  ];
  const periodOptions = UK_PRICE_CAP_PERIODS.map((period) => ({ value: period.id, label: period.label }));
  const regionOptions = UK_PRICE_CAP_REGIONS.map((region) => ({ value: region.id, label: region.label }));
  const paymentOptions = UK_PRICE_CAP_PAYMENT_METHODS.map((method) => ({ value: method.id, label: method.label }));

  /** Resets the editable draft from a saved tariff (or empty defaults when null). */
  function applySaved(tariff: EnergyTariffType | null) {
    if (!tariff) {
      sourceKind.value = 'manual';
      periodId.value = defaultUkPriceCapPeriod();
      regionId.value = 'great_britain';
      paymentMethodId.value = 'direct_debit';
      currency.value = 'GBP';
      unitRateText.value = '';
      standingText.value = '';
      bands.value = [];
      return;
    }
    sourceKind.value = tariff.source.kind;
    currency.value = tariff.currency;
    unitRateText.value = formatRateInput(tariff.unitRate, tariff.currency);
    standingText.value = formatRateInput(tariff.standingChargePerDay, tariff.currency);
    bands.value = (tariff.bands ?? []).map((band) => ({
      days: [...band.days],
      start: band.start,
      end: band.end,
      rate: formatRateInput(band.rate, tariff.currency),
    }));
    if (tariff.source.kind === 'uk-price-cap') {
      periodId.value =
        UK_PRICE_CAP_PERIODS.find((period) => period.effectiveFrom === tariff.source.effectiveFrom)?.id ??
        defaultUkPriceCapPeriod();
      regionId.value = UK_PRICE_CAP_REGIONS.some((region) => region.id === tariff.source.region)
        ? (tariff.source.region as string)
        : 'great_britain';
      paymentMethodId.value = UK_PRICE_CAP_PAYMENT_METHODS.some((method) => method.id === tariff.source.paymentMethod)
        ? (tariff.source.paymentMethod as UkPriceCapPaymentMethodId)
        : 'direct_debit';
    }
  }

  applySaved(savedTariff.value);

  /** Marks the draft as user-edited and clears stale save/error feedback. */
  function markEdited() {
    edited.value = true;
    notice.value = '';
    error.value = '';
  }

  /** Fills the editable rate fields from the selected UK cap period/region/method. */
  function applyUkPresetValues() {
    const preset = buildUkPriceCapTariff(periodId.value, regionId.value, paymentMethodId.value);
    if (!preset) return;
    currency.value = preset.currency;
    unitRateText.value = formatRateInput(preset.unitRate, preset.currency);
    standingText.value = formatRateInput(preset.standingChargePerDay, preset.currency);
    bands.value = [];
  }

  /** Selecting the UK source fills the bundled estimate; editing any value becomes Manual. */
  function setSource(value: unknown) {
    const mode: SourceMode = value === 'uk-price-cap' ? 'uk-price-cap' : 'manual';
    if (mode === sourceKind.value) return;
    sourceKind.value = mode;
    if (mode === 'uk-price-cap') applyUkPresetValues();
    markEdited();
  }

  function setPeriod(value: unknown) {
    periodId.value = String(value);
    applyUkPresetValues();
    markEdited();
  }
  function setRegion(value: unknown) {
    regionId.value = String(value);
    applyUkPresetValues();
    markEdited();
  }
  function setPaymentMethod(value: unknown) {
    paymentMethodId.value = String(value) as UkPriceCapPaymentMethodId;
    applyUkPresetValues();
    markEdited();
  }

  /** Editing a rate/band after applying a preset stops claiming the preset as the source. */
  function onManualEdit() {
    if (sourceKind.value === 'uk-price-cap') sourceKind.value = 'manual';
    markEdited();
  }

  function addBand() {
    if (bands.value.length >= 16) return;
    sourceKind.value = 'manual';
    bands.value = [...bands.value, { days: [1, 2, 3, 4, 5, 6, 7], start: '00:30', end: '04:30', rate: '' }];
    markEdited();
  }

  function removeBand(index: number) {
    sourceKind.value = 'manual';
    bands.value = bands.value.filter((_, candidate) => candidate !== index);
    markEdited();
  }

  function toggleBandDay(index: number, day: number, checked: boolean) {
    const band = bands.value[index];
    if (!band) return;
    const next = checked ? [...band.days, day] : band.days.filter((candidate) => candidate !== day);
    bands.value[index] = { ...band, days: [...new Set(next)].sort((left, right) => left - right) };
    onManualEdit();
  }

  const selectedPeriod = computed(() => ukPriceCapPeriod(periodId.value));
  const rateLabel = computed(() => rateInputLabel(currency.value, 'kWh'));
  const chargeLabel = computed(() => rateInputLabel(currency.value, 'day'));

  /** Draft payload for validation; invalid fields become NaN so the shared validator names them. */
  const draftTariff = computed<EnergyTariffType>(() => {
    const code = currency.value.trim().toUpperCase();
    const presetSource =
      sourceKind.value === 'uk-price-cap'
        ? buildUkPriceCapTariff(periodId.value, regionId.value, paymentMethodId.value)?.source
        : undefined;
    const parsedBands = bands.value.map((band) => ({
      days: [...band.days],
      start: band.start.trim(),
      end: band.end.trim(),
      rate: parseRateInput(band.rate, code) ?? Number.NaN,
    }));
    const draft: EnergyTariffType = {
      currency: code,
      unitRate: parseRateInput(unitRateText.value, code) ?? Number.NaN,
      standingChargePerDay: parseRateInput(standingText.value, code) ?? Number.NaN,
      source: presetSource ?? { kind: 'manual', label: 'Manual' },
    };
    if (parsedBands.length) draft.bands = parsedBands;
    return draft;
  });

  const validationError = computed(() => energyTariffError(draftTariff.value));
  const savedSummary = computed(() => {
    const tariff = savedTariff.value;
    return tariff ? `${tariff.source.label} · ${tariffRatesSummary(tariff)}` : '';
  });

  // Another tab/reconnect replaces the draft only while the operator has not edited it.
  watch(savedTariff, (tariff) => {
    if (edited.value || saving.value || removing.value) return;
    applySaved(tariff);
  });

  async function save() {
    if (locked.value || saving.value || removing.value || validationError.value || !edited.value) return;
    saving.value = true;
    error.value = '';
    notice.value = '';
    try {
      const savedProjection = await saveEnergyTariff(draftTariff.value);
      applySaved(savedProjection);
      store.commit('hub/setEnergyTariff', savedProjection);
      edited.value = false;
      notice.value = 'Tariff saved — Power cost estimates now use it.';
    } catch (cause) {
      error.value = cause instanceof Error ? cause.message : 'The tariff could not be saved.';
    } finally {
      saving.value = false;
    }
  }

  async function remove() {
    if (locked.value || saving.value || removing.value) return;
    const confirmed = await confirm({
      title: 'Remove energy tariff?',
      message:
        'Power estimates will hide cost until another tariff is saved. This removes the tariff for every browser using this hub.',
      confirmLabel: 'Remove tariff',
      danger: true,
    });
    if (!confirmed) return;
    removing.value = true;
    error.value = '';
    notice.value = '';
    try {
      await removeEnergyTariff();
      store.commit('hub/setEnergyTariff', null);
      applySaved(null);
      edited.value = false;
      notice.value = 'Tariff removed — cost estimates are hidden.';
    } catch (cause) {
      error.value = cause instanceof Error ? cause.message : 'The tariff could not be removed.';
    } finally {
      removing.value = false;
    }
  }
</script>

<template>
  <section class="nh-section" aria-labelledby="energy-tariff-heading">
    <header class="nh-section-head">
      <h2 id="energy-tariff-heading">Energy tariff</h2>
      <p class="nh-help">
        Estimate electricity cost on Home → Power. The tariff is stored on the hub for every browser
        and included in backups. Gas, export payments and supplier-specific tariffs are not included.
      </p>
    </header>

    <p v-if="offline" class="nh-alert is-warn" role="status">
      <UiIcon name="offline" />
      <span>Connect to the hub to change the energy tariff.</span>
    </p>
    <p v-else-if="!ready" class="nh-alert is-warn" role="status">
      <UiIcon name="warn" />
      <span>Waiting for the hub's saved settings before editing the tariff.</span>
    </p>

    <form class="nh-stack" @submit.prevent="save">
      <UiCard title="Electricity prices" icon="settingsEnergy" :heading-level="3">
        <div class="nh-stack">
          <UiField
            label="Price source"
            for="tariff-source"
            help="Manual entry accepts any tariff. UK price cap estimates are editable starting points from Ofgem's default-tariff rates, not a supplier quote.">
            <UiSelect
              id="tariff-source"
              :model-value="sourceKind"
              :options="sourceOptions"
              label="Price source"
              :disabled="locked || saving || removing"
              @update:model-value="setSource" />
          </UiField>

          <template v-if="sourceKind === 'uk-price-cap'">
            <div class="nh-tariff-grid">
              <UiField label="Cap period" for="tariff-period">
                <UiSelect
                  id="tariff-period"
                  :model-value="periodId"
                  :options="periodOptions"
                  label="Cap period"
                  :disabled="locked || saving || removing"
                  @update:model-value="setPeriod" />
              </UiField>
              <UiField label="Region" for="tariff-region">
                <UiSelect
                  id="tariff-region"
                  :model-value="regionId"
                  :options="regionOptions"
                  label="Region"
                  :disabled="locked || saving || removing"
                  @update:model-value="setRegion" />
              </UiField>
              <UiField label="Payment method" for="tariff-payment">
                <UiSelect
                  id="tariff-payment"
                  :model-value="paymentMethodId"
                  :options="paymentOptions"
                  label="Payment method"
                  :disabled="locked || saving || removing"
                  @update:model-value="setPaymentMethod" />
              </UiField>
            </div>
            <p class="nh-help">
              Ofgem default-tariff cap for single-rate electricity, {{ selectedPeriod.label }}. These figures
              fill the fields below; editing them switches the source to Manual entry.
            </p>
          </template>

          <div class="nh-tariff-grid">
            <UiField label="Currency" for="tariff-currency" help="Three-letter code, for example GBP.">
              <input
                id="tariff-currency"
                v-model="currency"
                class="nh-input nh-tariff-currency"
                type="text"
                maxlength="3"
                autocomplete="off"
                spellcheck="false"
                :disabled="locked || saving || removing"
                @input="onManualEdit" />
            </UiField>
            <UiField
              label="Standard unit rate"
              for="tariff-unit-rate"
              :help="`Rate in ${rateLabel} for any time not covered by an off-peak band.`">
              <input
                id="tariff-unit-rate"
                v-model="unitRateText"
                class="nh-input"
                type="number"
                min="0"
                step="0.01"
                inputmode="decimal"
                :disabled="locked || saving || removing"
                @input="onManualEdit" />
            </UiField>
            <UiField label="Standing charge" for="tariff-standing-charge" :help="`Daily fixed charge in ${chargeLabel}.`">
              <input
                id="tariff-standing-charge"
                v-model="standingText"
                class="nh-input"
                type="number"
                min="0"
                step="0.01"
                inputmode="decimal"
                :disabled="locked || saving || removing"
                @input="onManualEdit" />
            </UiField>
          </div>

          <fieldset class="nh-tariff-bands">
            <legend>Off-peak bands (optional)</legend>
            <p class="nh-help">
              Leave empty for a flat rate. Times use the hub timezone. An end at or before the start
              continues into the next day; bands must not overlap.
            </p>
            <p v-if="!bands.length" class="nh-muted">No off-peak bands — the standard rate applies all day.</p>
            <div v-for="(band, index) in bands" :key="index" class="nh-tariff-band">
              <div class="nh-tariff-band-head">
                <strong>Band {{ index + 1 }}</strong>
                <UiButton
                  size="sm"
                  variant="ghost"
                  icon="delete"
                  :label="`Remove off-peak band ${index + 1}`"
                  :disabled="locked || saving || removing"
                  @click="removeBand(index)" />
              </div>
              <fieldset class="nh-tariff-days">
                <legend>Days for band {{ index + 1 }}</legend>
                <label v-for="(label, dayIndex) in WEEKDAYS" :key="label" class="nh-tariff-day">
                  <input
                    type="checkbox"
                    :checked="band.days.includes(dayIndex + 1)"
                    :aria-label="`Band ${index + 1} ${label}`"
                    :disabled="locked || saving || removing"
                    @change="toggleBandDay(index, dayIndex + 1, ($event.target as HTMLInputElement).checked)" />
                  <span>{{ label }}</span>
                </label>
              </fieldset>
              <div class="nh-tariff-band-times">
                <UiField label="Start" :for="`band-start-${index}`">
                  <input
                    :id="`band-start-${index}`"
                    v-model="band.start"
                    class="nh-input"
                    type="time"
                    :aria-label="`Band ${index + 1} start`"
                    :disabled="locked || saving || removing"
                    @input="onManualEdit" />
                </UiField>
                <UiField label="End" :for="`band-end-${index}`">
                  <input
                    :id="`band-end-${index}`"
                    v-model="band.end"
                    class="nh-input"
                    type="time"
                    :aria-label="`Band ${index + 1} end`"
                    :disabled="locked || saving || removing"
                    @input="onManualEdit" />
                </UiField>
                <UiField :label="`Rate (${rateLabel})`" :for="`band-rate-${index}`">
                  <input
                    :id="`band-rate-${index}`"
                    v-model="band.rate"
                    class="nh-input"
                    type="number"
                    min="0"
                    step="0.01"
                    inputmode="decimal"
                    :aria-label="`Band ${index + 1} rate`"
                    :disabled="locked || saving || removing"
                    @input="onManualEdit" />
                </UiField>
              </div>
            </div>
            <UiButton
              size="sm"
              icon="add"
              :disabled="locked || saving || removing || bands.length >= 16"
              @click="addBand">
              Add off-peak band
            </UiButton>
          </fieldset>

          <p v-if="savedTariff" class="nh-help nh-tariff-saved">
            <strong>Saved:</strong> {{ savedSummary }}
          </p>
          <p v-if="validationError && edited" class="nh-err" role="alert">
            <UiIcon name="error" />{{ validationError }}
          </p>
          <p v-if="error" class="nh-err" role="alert"><UiIcon name="error" />{{ error }}</p>

          <div class="nh-inline">
            <UiButton
              type="submit"
              variant="primary"
              icon="check"
              :loading="saving"
              :disabled="locked || saving || removing || !!validationError || !edited">
              Save tariff
            </UiButton>
            <UiButton
              v-if="savedTariff"
              type="button"
              variant="ghost"
              icon="delete"
              :loading="removing"
              :disabled="locked || saving || removing"
              @click="remove">
              Remove tariff
            </UiButton>
          </div>
          <p v-if="notice" class="nh-muted" role="status"><UiIcon name="check" /> {{ notice }}</p>
        </div>
      </UiCard>
    </form>
  </section>
</template>

<style scoped>
  .nh-tariff-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 11rem), 1fr));
    gap: 0.75rem;
    align-items: start;
  }
  .nh-tariff-currency {
    max-width: 7rem;
    text-transform: uppercase;
  }
  .nh-tariff-bands {
    border: 0;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    min-width: 0;
  }
  .nh-tariff-bands legend {
    font-weight: 600;
    padding: 0;
  }
  .nh-tariff-band {
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    padding: 0.7rem;
    display: flex;
    flex-direction: column;
    gap: 0.55rem;
    background: var(--nh-surface-2);
    min-width: 0;
  }
  .nh-tariff-band-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }
  .nh-tariff-days {
    border: 0;
    margin: 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem 0.55rem;
  }
  .nh-tariff-days legend {
    font-size: 0.72rem;
    color: var(--nh-text-muted);
    margin-bottom: 0.15rem;
    padding: 0;
  }
  .nh-tariff-day {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    min-height: 2rem;
    font-size: 0.78rem;
    cursor: pointer;
  }
  .nh-tariff-day input {
    width: 1.1rem;
    height: 1.1rem;
    accent-color: var(--nh-accent);
  }
  .nh-tariff-band-times {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 7.5rem), 1fr));
    gap: 0.6rem;
    align-items: start;
  }
  .nh-tariff-band .nh-input:disabled {
    opacity: 0.6;
  }
  .nh-tariff-saved {
    margin: 0;
  }
  @media (max-width: 560px) {
    .nh-tariff-day {
      min-height: 44px;
    }
  }
</style>
