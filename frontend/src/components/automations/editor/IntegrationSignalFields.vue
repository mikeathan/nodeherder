<script setup lang="ts">
  /*
   * Shared integration signal controls for trigger WHEN and IF condition sentences (spec 131).
   * One component owns catalog-driven instance/signal/operator/value selection and emits a full
   * patch; parents apply it to the trigger or condition without duplicating descriptor rules.
   */
  import { computed } from 'vue';
  import UiSelect from '@/components/ui/UiSelect.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import type { SelectOption } from '@/types/select.type';
  import type { IntegrationSignalPatch } from '@/domain/automation';
  import {
    findIntegrationInstance,
    findIntegrationSignal,
    integrationInstanceNotice,
    integrationSignalOperators,
  } from '@/domain/integration-signals';
  import { useIntegrationSignalsContext } from '@/composables/useIntegrationSignals';

  const props = defineProps<{
    mode: 'trigger' | 'condition';
    instanceId?: string;
    signal?: string;
    equality?: string;
    value?: string | number | null;
  }>();
  const emit = defineEmits<{ (e: 'change', patch: IntegrationSignalPatch): void }>();

  const { catalog, loaded, loading, error } = useIntegrationSignalsContext();

  const instanceOptions = computed<SelectOption[]>(() => {
    const options = (catalog.value?.instances ?? []).map((instance) => {
      const notice = integrationInstanceNotice(instance);
      return { value: instance.id, label: notice ? `${instance.name} · ${notice}` : instance.name };
    });
    const keep = props.instanceId ?? '';
    if (keep && !options.some((option) => option.value === keep)) {
      options.unshift({ value: keep, label: loaded.value ? `${keep} (unavailable)` : keep });
    }
    return options;
  });

  const instance = computed(() => findIntegrationInstance(catalog.value, props.instanceId ?? ''));
  const signalDescriptor = computed(() => findIntegrationSignal(instance.value, props.signal ?? ''));
  // A missing descriptor cannot supply its kind; an existing string value is still an enum
  // selection and must stay visible as that choice rather than becoming a blank number field.
  const valueIsEnum = computed(
    () => signalDescriptor.value?.kind === 'enum' || (!signalDescriptor.value && typeof props.value === 'string'),
  );
  const signalOptions = computed<SelectOption[]>(() => {
    const options = (instance.value?.signals ?? []).map((entry) => ({ value: entry.id, label: entry.label }));
    const keep = props.signal ?? '';
    if (keep && !options.some((option) => option.value === keep)) {
      options.unshift({ value: keep, label: loaded.value ? `${keep} (unavailable)` : keep });
    }
    return options;
  });

  const operatorOptions = computed<SelectOption[]>(() => {
    const options = integrationSignalOperators(signalDescriptor.value);
    const current = props.equality ?? '=';
    if (!options.some((option) => option.value === current)) {
      options.unshift({ value: current, label: `${current} (unavailable)` });
    }
    return options;
  });

  const valueOptions = computed<SelectOption[]>(() => {
    const options = (signalDescriptor.value?.options ?? []).map((option) => ({ value: option.value, label: option.label }));
    const current = props.value;
    if (typeof current === 'string' && current && !options.some((option) => option.value === current)) {
      options.unshift({ value: current, label: `${current} (unavailable)` });
    }
    return options;
  });

  const instanceNotice = computed(() => integrationInstanceNotice(instance.value));
  const noIntegrations = computed(
    () => loaded.value && !error.value && (catalog.value?.instances.length ?? 0) === 0 && !props.instanceId
  );
  const valueLabel = computed(() => (props.mode === 'trigger' ? 'Trigger value' : 'Compare with'));
  const operatorLabel = computed(() =>
    props.mode === 'trigger' ? 'How the integration value is checked' : 'Comparison'
  );
  const sourcesUnavailable = computed(() => !loaded.value && (loading.value || Boolean(error.value)));

  function patch(next: IntegrationSignalPatch): void {
    emit('change', {
      instanceId: props.instanceId ?? '',
      signal: props.signal ?? '',
      equality: props.equality ?? '=',
      value: props.value ?? null,
      ...next,
    });
  }

  function setInstance(value: unknown): void {
    const next = String(value ?? '');
    if (next === (props.instanceId ?? '')) return;
    patch({ instanceId: next, signal: '', equality: '=', value: null });
  }

  function setSignal(value: unknown): void {
    const next = String(value ?? '');
    if (next === (props.signal ?? '')) return;
    patch({ signal: next, equality: '=', value: null });
  }

  function setEquality(value: unknown): void {
    patch({ equality: String(value ?? '=') });
  }

  function setValue(value: unknown): void {
    patch({ value: typeof value === 'number' ? value : (value as string | null) ?? null });
  }

  function setNumber(event: Event): void {
    const raw = (event.target as HTMLInputElement).value;
    patch({ value: raw === '' ? null : Number(raw) });
  }
</script>

<template>
  <span class="nh-int-fields" :class="`is-${mode}`">
    <UiSelect
      :model-value="instanceId ?? ''"
      :options="instanceOptions"
      label="Integration"
      placeholder="Choose an integration"
      :disabled="sourcesUnavailable"
      @update:model-value="setInstance" />
    <UiSelect
      :model-value="props.signal ?? ''"
      :options="signalOptions"
      label="Integration signal"
      placeholder="Choose a signal"
      :disabled="!instanceId || sourcesUnavailable"
      @update:model-value="setSignal" />
    <UiSelect
      :model-value="props.equality ?? '='"
      class="is-op"
      :options="operatorOptions"
      :label="operatorLabel"
      :disabled="!signalDescriptor"
      @update:model-value="setEquality" />
    <UiSelect
      v-if="valueIsEnum"
      :model-value="props.value ?? ''"
      :options="valueOptions"
      :label="valueLabel"
      placeholder="Choose a value"
      :disabled="!signalDescriptor"
      @update:model-value="setValue" />
    <span v-else class="nh-unit-input">
      <input
        type="number"
        step="any"
        inputmode="decimal"
        class="nh-input is-num"
        :value="typeof value === 'number' ? value : ''"
        :aria-label="valueLabel"
        :disabled="!signalDescriptor"
        @input="setNumber" />
      <em v-if="signalDescriptor?.unit">{{ signalDescriptor.unit }}</em>
    </span>
    <span v-if="instanceNotice" class="nh-int-note" role="status">
      <UiIcon name="warn" />{{ instance?.name ?? instanceId }}: {{ instanceNotice }}. You can keep this rule, but it will not run until fresh data arrives.
    </span>
    <span v-else-if="noIntegrations" class="nh-int-note nh-muted">
      No integrations are configured yet. <RouterLink to="/integrations">Add one in Integrations</RouterLink> first.
    </span>
    <span v-else-if="error" class="nh-int-note is-err" role="status">{{ error }}</span>
    <span v-else-if="!signalDescriptor && instance" class="nh-int-note nh-muted">
      Signals come from the integration's latest fresh data; missing values never match.
    </span>
  </span>
</template>

<style scoped>
  .nh-int-fields {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.45rem;
    min-width: 0;
    flex: 1 1 100%;
  }
  .nh-int-fields > .nh-select {
    flex: 1 1 10rem;
    max-width: 18rem;
    min-width: 0;
  }
  .nh-int-fields > .is-op {
    flex: 0 1 9.5rem;
  }
  .nh-int-fields .nh-unit-input {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    flex: 1 1 8rem;
    max-width: 12rem;
    min-width: 0;
  }
  .nh-int-fields .nh-unit-input .nh-input {
    width: 100%;
    min-width: 0;
  }
  .nh-int-fields em {
    font-style: normal;
    color: var(--nh-text-muted);
    font-size: 0.8rem;
    white-space: nowrap;
  }
  .nh-int-note {
    display: inline-flex;
    align-items: flex-start;
    gap: 0.3rem;
    flex: 1 1 100%;
    margin: 0;
    font-size: 0.78rem;
    line-height: 1.4;
    color: var(--nh-text-muted);
  }
  .nh-int-note.is-err {
    color: var(--nh-danger-strong);
  }
  .nh-int-note .nh-ic {
    width: 0.95rem;
    height: 0.95rem;
    flex: none;
    color: var(--nh-warn);
    margin-top: 0.1rem;
  }
  .nh-int-note a {
    color: var(--nh-accent-strong);
    font-weight: 600;
  }
  @media (max-width: 700px) {
    .nh-int-fields > .nh-select,
    .nh-int-fields > .is-op,
    .nh-int-fields .nh-unit-input {
      flex: 1 1 100%;
      max-width: none;
      width: 100%;
    }
  }
</style>
