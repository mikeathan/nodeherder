<script setup lang="ts">
  /*
   * Filters for the wireless viewer. Every control is labelled and keyboard reachable; friendly
   * vendor names replace raw company hex in the visible UI, with the hex retained in detail.
   */
  import { computed, ref } from 'vue';
  import type { ObservationIdentityView } from '@/types/observations.type';
  import { ObservationFacets } from '@/types/observations.type';
  import {
    ANY_RANGE_BAND,
    RANGE_BAND_LABELS,
    type ObservationRangeBandFilter,
  } from '@/domain/observations/rangeView';
  import {
    isUsefulFacet,
    kindLabel,
    vendorHex,
    vendorLabel,
  } from '@/domain/observations/presentation';
  import type { ClassGroup, ObservationClassFilter } from '@/domain/observations/classes';
  import { ANY_CLASS_GROUP } from '@/domain/observations/classes';

  const props = defineProps<{
    identities: readonly ObservationIdentityView[];
    facets: readonly string[];
    selected: Readonly<Record<string, readonly string[]>>;
    onlyNew: boolean;
    rangeBand: ObservationRangeBandFilter;
    classFilter: ObservationClassFilter;
    classOptions: readonly (ClassGroup & { count: number })[];
    search: string;
    showDemoted: boolean;
    hasDemoted: boolean;
  }>();

  const emit = defineEmits<{
    (event: 'update:selected', value: Record<string, string[]>): void;
    (event: 'update:onlyNew', value: boolean): void;
    (event: 'update:rangeBand', value: ObservationRangeBandFilter): void;
    (event: 'update:classFilter', value: ObservationClassFilter): void;
    (event: 'update:search', value: string): void;
    (event: 'update:showDemoted', value: boolean): void;
    (event: 'clear'): void;
  }>();

  const filtersOpen = ref(false);

  const activeCount = computed(() => {
    let count = 0;
    if (props.classFilter !== ANY_CLASS_GROUP) count += 1;
    if (props.onlyNew) count += 1;
    if (props.rangeBand !== ANY_RANGE_BAND) count += 1;
    if (props.search.trim()) count += 1;
    for (const values of Object.values(props.selected)) {
      if (values.length > 0) count += 1;
    }
    return count;
  });

  const rangeOptions = computed<{ id: ObservationRangeBandFilter; label: string }[]>(() => [
    { id: ANY_RANGE_BAND, label: 'Any' },
    { id: 'near', label: RANGE_BAND_LABELS.near },
    { id: 'mid', label: RANGE_BAND_LABELS.mid },
    { id: 'far', label: RANGE_BAND_LABELS.far },
    { id: 'unknown', label: RANGE_BAND_LABELS.unknown },
  ]);

  /** Distinct values for a facet, with human labels for vendor/kind values. */
  function facetOptions(facet: string): { value: string; label: string; count: number }[] {
    const entries = new Map<string, { value: string; label: string; count: number }>();
    for (const identity of props.identities) {
      const value = facetValue(identity, facet);
      if (!value) continue;
      const existing = entries.get(value);
      if (existing) {
        existing.count += 1;
      } else {
        entries.set(value, {
          value,
          label: facet === ObservationFacets.Kind ? kindLabel(value) : vendorLabel(identity),
          count: 1,
        });
      }
    }
    return [...entries.values()].sort((a, b) => a.label.localeCompare(b.label));
  }

  function facetValue(identity: ObservationIdentityView, facet: string): string {
    if (facet === ObservationFacets.Kind) return identity.kind;
    if (facet === ObservationFacets.Vendor) return vendorHex(identity.vendor);
    return '';
  }

  const supported = computed(() =>
    props.facets.filter(
      (facet) =>
        (facet === ObservationFacets.Kind || facet === ObservationFacets.Vendor) &&
        isUsefulFacet(facetOptions(facet).map((option) => option.value)),
    ),
  );

  const optionsByFacet = computed(() => {
    const map = new Map<string, ReturnType<typeof facetOptions>>();
    for (const facet of supported.value) map.set(facet, facetOptions(facet));
    return map;
  });

  function facetLabel(facet: string): string {
    if (facet === ObservationFacets.Kind) return 'Kind';
    if (facet === ObservationFacets.Vendor) return 'Vendor';
    return facet;
  }

  function isSelected(facet: string, value: string): boolean {
    return (props.selected[facet] ?? []).includes(value);
  }

  function toggle(facet: string, value: string): void {
    const next: Record<string, string[]> = {};
    for (const [name, values] of Object.entries(props.selected)) next[name] = [...values];
    const current = next[facet] ?? [];
    next[facet] = current.includes(value) ? current.filter((entry) => entry !== value) : [...current, value];
    emit('update:selected', next);
  }

  function onSearch(event: Event): void {
    emit('update:search', (event.target as HTMLInputElement).value);
  }

  function clearSearch(): void {
    emit('update:search', '');
  }
</script>

<template>
  <div class="observation-filters">
    <div class="observation-filters__search">
      <label class="observation-filters__label" for="wireless-observation-search">Search</label>
      <div class="observation-filters__search-box">
        <input
          id="wireless-observation-search"
          type="search"
          class="observation-filters__search-input"
          :value="props.search"
          placeholder="Name, address or vendor"
          @input="onSearch"
        />
        <button
          v-if="props.search"
          type="button"
          class="observation-filters__clear"
          aria-label="Clear search"
          @click="clearSearch"
        >
          Clear
        </button>
      </div>
    </div>

    <button
      type="button"
      class="observation-filters__disclosure"
      :class="{ 'is-active': filtersOpen }"
      :aria-expanded="filtersOpen"
      aria-controls="wireless-filter-fields"
      @click="filtersOpen = !filtersOpen"
    >
      Filters
      <span v-if="activeCount > 0" class="observation-filters__badge">{{ activeCount }}</span>
    </button>

    <div id="wireless-filter-fields" class="observation-filters__fields" :class="{ 'is-open': filtersOpen }">
      <div class="observation-filters__heading-row">
        <span class="observation-filters__label">Filter devices</span>
        <button v-if="activeCount > 0" type="button" class="observation-filters__clear-all" @click="emit('clear')">
          Clear all filters
        </button>
      </div>

      <fieldset class="observation-filters__field">
        <legend>Class</legend>
        <div class="observation-filters__chips">
          <button
            type="button"
            class="observation-filters__chip"
            :class="{ 'is-active': props.classFilter === ANY_CLASS_GROUP }"
            :aria-pressed="props.classFilter === ANY_CLASS_GROUP"
            data-group="any"
            aria-label="Any class"
            @click="emit('update:classFilter', ANY_CLASS_GROUP)"
          >
            Any
          </button>
          <button
            v-for="option in props.classOptions"
            :key="option.id"
            type="button"
            class="observation-filters__chip"
            :class="{ 'is-active': props.classFilter === option.id }"
            :disabled="option.count === 0 && props.classFilter !== option.id"
            :aria-pressed="props.classFilter === option.id"
            :data-group="option.id"
            :aria-label="`${option.label}, ${option.count} ${option.count === 1 ? 'device' : 'devices'}`"
            @click="emit('update:classFilter', option.id)"
          >
            {{ option.label }}
            <span class="observation-filters__count">{{ option.count }}</span>
          </button>
        </div>
      </fieldset>

      <fieldset class="observation-filters__field">
        <legend>Range band · single receiver</legend>
        <div class="observation-filters__presets">
          <button
            v-for="option in rangeOptions"
            :key="option.id"
            type="button"
            class="observation-filters__preset"
            :class="{ 'is-active': props.rangeBand === option.id }"
            :aria-pressed="props.rangeBand === option.id"
            :data-range="option.id"
            @click="emit('update:rangeBand', option.id)"
          >
            {{ option.label }}
          </button>
        </div>
      </fieldset>

      <fieldset class="observation-filters__field">
        <legend>Status</legend>
        <div class="observation-filters__chips">
          <button
            type="button"
            class="observation-filters__chip"
            :class="{ 'is-active': props.onlyNew }"
            :aria-pressed="props.onlyNew"
            @click="emit('update:onlyNew', !props.onlyNew)"
          >
            Needs triage
          </button>
          <button
            v-if="props.hasDemoted"
            type="button"
            class="observation-filters__chip"
            :class="{ 'is-active': props.showDemoted }"
            :aria-pressed="props.showDemoted"
            @click="emit('update:showDemoted', !props.showDemoted)"
          >
            {{ props.showDemoted ? 'Hide installed' : 'Show installed' }}
          </button>
        </div>
      </fieldset>

      <fieldset v-for="facet in supported" :key="facet" class="observation-filters__field">
        <legend>{{ facetLabel(facet) }}</legend>
        <div class="observation-filters__chips">
          <label
            v-for="option in optionsByFacet.get(facet) ?? []"
            :key="option.value"
            class="observation-filters__option"
          >
            <input
              type="checkbox"
              :checked="isSelected(facet, option.value)"
              @change="toggle(facet, option.value)"
            />
            <span>{{ option.label }}</span>
            <span class="observation-filters__option-count">{{ option.count }}</span>
          </label>
        </div>
      </fieldset>
    </div>
  </div>
</template>

<style scoped>
  .observation-filters {
    display: flex;
    flex-direction: column;
    gap: 0.65rem;
    min-width: 0;
  }

  .observation-filters__label,
  .observation-filters__field legend {
    margin: 0;
    padding: 0;
    color: var(--nh-text-muted);
    font-size: 0.66rem;
    line-height: 1.2;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    font-weight: 650;
  }

  .observation-filters__search {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    width: 100%;
  }

  .observation-filters__search-box {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    min-height: 2.25rem;
    padding: 0 0.7rem;
    border: 1px solid var(--nh-border);
    border-radius: 999px;
    background: var(--nh-surface);
  }

  .observation-filters__search-box:focus-within {
    outline: 2px solid var(--nh-accent);
    outline-offset: 1px;
  }

  .observation-filters__search-input {
    flex: 1;
    min-width: 0;
    background: transparent;
    border: 0;
    color: inherit;
    font: inherit;
    font-size: 0.8125rem;
    padding: 0.25rem 0;
  }

  .observation-filters__search-input:focus-visible {
    outline: none;
  }

  .observation-filters__clear,
  .observation-filters__clear-all {
    background: none;
    border: 0;
    color: var(--nh-accent);
    font: inherit;
    font-size: 0.74rem;
    font-weight: 650;
    padding: 0.15rem;
    cursor: pointer;
    text-decoration: underline;
  }

  .observation-filters__disclosure {
    display: none;
    align-items: center;
    align-self: flex-start;
    gap: 0.4rem;
    min-height: 2.25rem;
    padding: 0 0.9rem;
    border: 1px solid var(--nh-border);
    border-radius: 999px;
    background: var(--nh-surface);
    color: inherit;
    font: inherit;
    font-size: 0.8125rem;
    cursor: pointer;
  }

  .observation-filters__disclosure.is-active {
    border-color: var(--nh-accent);
    color: var(--nh-accent);
  }

  .observation-filters__badge {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 1.2rem;
    min-height: 1.2rem;
    padding: 0 0.3rem;
    border-radius: 999px;
    background: var(--nh-accent);
    color: var(--nh-accent-contrast);
    font-size: 0.64rem;
    font-weight: 700;
  }

  .observation-filters__fields {
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
  }

  .observation-filters__heading-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }

  .observation-filters__field {
    display: flex;
    flex-direction: column;
    border: 0;
    margin: 0;
    padding: 0;
    min-width: 0;
  }

  .observation-filters__field legend {
    margin-bottom: 0.3rem;
  }

  .observation-filters__chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
    align-items: center;
  }

  .observation-filters__chip {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    min-height: 2.1rem;
    padding: 0 0.7rem;
    border: 1px solid var(--nh-border);
    border-radius: 999px;
    background: transparent;
    color: inherit;
    font: inherit;
    font-size: 0.78rem;
    white-space: nowrap;
    cursor: pointer;
  }

  .observation-filters__chip.is-active {
    background: var(--nh-accent);
    border-color: var(--nh-accent);
    color: var(--nh-accent-contrast);
  }

  .observation-filters__chip:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }

  .observation-filters__count,
  .observation-filters__option-count {
    display: inline-block;
    min-width: 2.2ch;
    text-align: right;
    font-variant-numeric: tabular-nums;
    opacity: 0.75;
  }

  .observation-filters__option {
    display: inline-flex;
    gap: 0.3rem;
    align-items: center;
    min-height: 2rem;
    padding: 0 0.45rem;
    border: 1px solid var(--nh-border);
    border-radius: 999px;
    font-size: 0.78rem;
    cursor: pointer;
  }

  .observation-filters__presets {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
  }

  .observation-filters__preset {
    background: transparent;
    border: 1px solid var(--nh-border);
    border-radius: 999px;
    color: inherit;
    font: inherit;
    font-size: 0.78rem;
    padding: 0.3rem 0.7rem;
    cursor: pointer;
    white-space: nowrap;
  }

  .observation-filters__preset.is-active {
    background: var(--nh-accent);
    border-color: var(--nh-accent);
    color: var(--nh-accent-contrast);
  }

  button:focus-visible,
  input:focus-visible {
    outline: 2px solid var(--nh-accent);
    outline-offset: 2px;
  }

  @media (max-width: 900px) {
    .observation-filters__disclosure {
      display: inline-flex;
    }

    .observation-filters__fields {
      display: none;
      padding: 0.7rem;
      border: 1px solid var(--nh-border);
      border-radius: var(--nh-radius-m);
      background: var(--nh-surface);
    }

    .observation-filters__fields.is-open {
      display: flex;
    }

    .observation-filters__heading-row {
      display: flex;
    }
  }
</style>
