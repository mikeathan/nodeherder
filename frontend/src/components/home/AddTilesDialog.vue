<script setup lang="ts">
  import { computed, ref, watch } from 'vue';
  import type { HomeCard } from '@/types/home';
  import type { HomeSourcePresentation } from '@/domain/home/cards';
  import { useHub } from '@/composables/useHub';
  import {
    filterHomeChoices,
    homePickerChoices,
    HOME_FILTER_MAIN,
    homePickerEmptyMessage,
    reconcileHomePickerSelection,
    selectedHomeCards,
    stableHomePickerFilters,
    stableHomePickerOptions,
    type HomePickerOption,
  } from '@/domain/home/picker';
  import UiDialog from '@/components/ui/UiDialog.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';
  import UiSearchSelect from '@/components/ui/UiSearchSelect.vue';
  import { ICONS, deviceIcon } from '@/components/ui/icons';
  import type { SearchSelectOption } from '@/types/select.type';

  const props = defineProps<{
    open: boolean;
    sectionName: string;
    existing: readonly HomeCard[];
    sources: ReadonlyMap<string, HomeSourcePresentation>;
    busy: boolean;
    sourceError?: string | null;
    /** Global presence overview is a standalone card, not a section tile. */
    allowOverview?: boolean;
  }>();
  const emit = defineEmits<{ close: []; add: [cards: HomeCard[]] }>();
  const { devices } = useHub();
  const source = ref<string | null>(null);
  const picked = ref<string[]>([]);
  const options = computed<HomePickerOption[]>((previous) =>
    stableHomePickerOptions(previous, devices.value).filter(
      (option) => props.allowOverview !== false || option.value !== 'presence'
    )
  );
  const sourceOptions = computed<SearchSelectOption[]>(() =>
    options.value.map((option) => ({ ...option, icon: sourceIcon(option.value) }))
  );
  const filter = ref<string>(HOME_FILTER_MAIN);
  const allChoices = computed(() => homePickerChoices(source.value, devices.value, props.sources, props.existing));
  const filters = computed<HomePickerOption[]>((previous) => stableHomePickerFilters(previous, allChoices.value));
  const showFilter = computed(() => source.value !== 'integrations' && allChoices.value.length > 0);
  const choices = computed(() => filterHomeChoices(allChoices.value, filter.value));
  const eligibleChoices = computed(() => choices.value.filter((choice) => !choice.alreadyShown));
  const pickedChoices = computed(() => {
    const keys = new Set(picked.value);
    return eligibleChoices.value.filter((choice) => keys.has(choice.key));
  });
  const emptyMessage = computed(() => homePickerEmptyMessage(source.value));
  const addLabel = computed(() => {
    const count = pickedChoices.value.length;
    if (count === 0) return 'Add tiles';
    if (count === 1) return 'Add 1 tile';
    return `Add ${count} tiles`;
  });

  /** Pick a leading glyph for each source; devices get their semantic device icon. */
  function sourceIcon(value: string): string {
    if (value === 'integrations') return ICONS.integration;
    if (value === 'presence') return ICONS.presence;
    if (value === 'observation') return ICONS.observation;
    if (value.startsWith('device:')) {
      const device = devices.value.find((item) => item.id === value.slice('device:'.length));
      return device ? deviceIcon(device) : ICONS.devices;
    }
    return ICONS.devices;
  }

  function resetSelection() {
    source.value = null;
    filter.value = HOME_FILTER_MAIN;
    picked.value = [];
  }
  function clearPickedValues() {
    picked.value = [];
  }
  function add() {
    emit('add', selectedHomeCards(choices.value, picked.value));
  }

  watch(
    () => props.open,
    (open) => {
      if (open) resetSelection();
    }
  );
  watch([source, filter], clearPickedValues);
  watch(source, () => (filter.value = HOME_FILTER_MAIN));

  /**
   * Pre-select a source whose only eligible choice is one value, only when the available choice
   * identity changes. Live device reports re-emit the same choices and must not re-check a box the
   * operator cleared or overwrite a multi-selection.
   *
   * Whole-hub sources — the presence overview, wireless observation — offer exactly one placement,
   * so the checkbox is not a decision. Leaving it unticked disabled the Add button and the dialog
   * appeared to do nothing when the operator pressed it, which is how a correct control reads as a
   * broken one.
   */
  watch(
    choices,
    (next, previous) => {
      const nextPicked = reconcileHomePickerSelection(picked.value, next, previous);
      if (nextPicked.length !== picked.value.length || nextPicked.some((key, index) => key !== picked.value[index])) {
        picked.value = nextPicked;
      }
    },
    { immediate: true }
  );
</script>

<template>
  <UiDialog :open="open" :title="`Add tiles to ${sectionName || 'Home'}`" wide @close="emit('close')">
    <label class="nh-label" for="home-tile-source">Device or integration</label>
    <UiSearchSelect
      id="home-tile-source"
      v-model="source"
      :options="sourceOptions"
      label="Device or integration"
      placeholder="Choose a source"
      search-placeholder="Search devices and integrations"
      :disabled="busy" />
    <p v-if="source === 'integrations' && sourceError" class="nh-alert is-warning" role="status">{{ sourceError }}</p>
    <p v-if="source === 'integrations' && choices.length" class="nh-muted">Select one or more integration cards to add.</p>
    <template v-if="showFilter">
      <label class="nh-label nh-filter-label" for="home-tile-filter">Show</label>
      <UiSelect id="home-tile-filter" v-model="filter" :options="filters" :disabled="busy" />
    </template>
    <fieldset v-if="choices.length" class="nh-checks-wrap">
      <legend class="nh-label">Values to show</legend>
      <div class="nh-checks" :class="{ 'is-integration': source === 'integrations' }">
        <label
          v-for="choice in choices"
          :key="choice.key"
          class="nh-check"
          :class="{ 'is-selected': picked.includes(choice.key), 'is-disabled': busy || choice.alreadyShown }">
          <input v-model="picked" type="checkbox" :value="choice.key" :disabled="busy || choice.alreadyShown" />
          <span>
            {{ choice.label }}
            <small>{{ choice.alreadyShown ? 'Already shown here' : choice.detail }}</small>
          </span>
        </label>
      </div>
    </fieldset>
    <p v-else-if="source && allChoices.length" class="nh-muted">Nothing in this group. Choose another from Show.</p>
    <p v-else-if="source" class="nh-muted">{{ emptyMessage }}</p>
    <template #footer>
      <UiButton :disabled="busy" @click="emit('close')">Cancel</UiButton>
      <UiButton variant="primary" :disabled="busy || !pickedChoices.length" @click="add">{{ addLabel }}</UiButton>
    </template>
  </UiDialog>
</template>

<style scoped>
  .nh-filter-label {
    display: block;
    margin-top: 1rem;
  }
  .nh-checks-wrap {
    border: 0;
    padding: 0;
    margin: 1rem 0 0;
    min-width: 0;
  }
  .nh-checks {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(12rem, 100%), 1fr));
    gap: 0.15rem 1rem;
    margin-top: 0.5rem;
  }
  .nh-check {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    min-height: 2.75rem;
    cursor: pointer;
  }
  .nh-check input {
    accent-color: var(--nh-accent);
    width: 1.1rem;
    height: 1.1rem;
  }
  .nh-checks.is-integration {
    gap: 0.65rem;
  }
  .is-integration .nh-check {
    min-height: 4.5rem;
    padding: 0.75rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-l);
    background: var(--nh-surface-2);
    transition: border-color var(--nh-motion), background var(--nh-motion);
  }
  .is-integration .nh-check:hover:not(.is-disabled) {
    border-color: var(--nh-border-strong);
  }
  .is-integration .nh-check.is-selected {
    border-color: var(--nh-accent);
    background: var(--nh-accent-soft);
  }
  .is-integration .nh-check:focus-within {
    outline: 2px solid var(--nh-accent);
    outline-offset: 2px;
  }
  .is-integration .nh-check.is-disabled {
    cursor: not-allowed;
    opacity: 0.6;
  }
  .is-integration .nh-check input {
    appearance: none;
    display: grid;
    place-items: center;
    flex: none;
    width: 1.15rem;
    height: 1.15rem;
    margin: 0;
    border: 2px solid var(--nh-border-strong);
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface);
  }
  .is-integration .nh-check input:checked {
    border-color: var(--nh-accent);
    background: var(--nh-accent);
  }
  .is-integration .nh-check input:checked::before {
    content: '';
    width: 0.5rem;
    height: 0.28rem;
    border-left: 2px solid var(--nh-accent-contrast);
    border-bottom: 2px solid var(--nh-accent-contrast);
    transform: translateY(-0.04rem) rotate(-45deg);
  }
  @media (forced-colors: active) {
    .is-integration .nh-check input {
      appearance: auto;
    }
    .is-integration .nh-check input::before {
      display: none;
    }
  }
  .nh-check small {
    display: block;
    font-size: 0.75rem;
    color: var(--nh-text-muted);
  }
</style>
