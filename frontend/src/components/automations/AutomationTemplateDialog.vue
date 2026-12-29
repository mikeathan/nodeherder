<script setup lang="ts">
  /*
   * Template setup dialog (spec 154): choose compatible local devices and template
   * fields, preview the generated rule, then save it disabled and open the editor.
   */
  import { computed, reactive, ref } from 'vue';
  import { useRouter } from 'vue-router';
  import { RouteName } from '@/types/router';
  import type { Device } from '@/types/device';
  import type { SelectOption } from '@/types/select.type';
  import type { AutomationTemplate, TemplateField, TemplateSlotKey, TemplateSlots } from '@/domain/automation-templates';
  import {
    TEMPLATE_SLOTS,
    instantiateAutomationTemplate,
    resolveTemplateFieldValue,
    templateSlotDeviceOptions,
  } from '@/domain/automation-templates';
  import { describeTrigger, validateAutomation } from '@/domain/automation';
  import type { Automation } from '@/types/automation.type';
  import { useHub } from '@/composables/useHub';
  import { useAutomations } from '@/composables/useAutomations';
  import { store } from '@/store';
  import UiDialog from '@/components/ui/UiDialog.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiField from '@/components/ui/UiField.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';

  const props = defineProps<{ template: AutomationTemplate }>();
  const emit = defineEmits<{ (e: 'close'): void }>();

  const router = useRouter();
  const { devices, isDeviceDisabled } = useHub();
  const { automations, save } = useAutomations();

  const selections = reactive<Partial<Record<TemplateSlotKey, string>>>({});
  const rawValues = reactive<Record<string, unknown>>({});
  const saving = ref(false);
  const saveError = ref('');

  const deviceMap = computed(() => new Map(devices.value.map((device) => [device.id, device])));
  const lookup = (id: string): Device | undefined => deviceMap.value.get(id);
  const occupiedIds = computed(() => automations.value.map((automation) => automation.id));

  const slotDevices = computed<Partial<Record<TemplateSlotKey, Device[]>>>(() => {
    const result: Partial<Record<TemplateSlotKey, Device[]>> = {};
    for (const slotKey of props.template.slots) {
      result[slotKey] = templateSlotDeviceOptions(devices.value, props.template, slotKey, {
        occupiedIds: occupiedIds.value,
        isDisabled: isDeviceDisabled,
      });
    }
    return result;
  });

  const selectedDevices = computed<TemplateSlots>(() => {
    const result: TemplateSlots = {};
    for (const slotKey of props.template.slots) {
      const device = deviceMap.value.get(selections[slotKey] ?? '');
      if (device) result[slotKey] = device;
    }
    return result;
  });

  const built = computed<Automation | null>(() =>
    instantiateAutomationTemplate(props.template, selectedDevices.value, rawValues)
  );

  const validation = computed(() =>
    built.value
      ? validateAutomation(built.value, lookup, {
          requireSource: true,
          checkSourceProperties: true,
          checkActionProperties: true,
          occupiedIds: occupiedIds.value,
        })
      : { errors: [], warnings: [] }
  );

  const problems = computed<string[]>(() => {
    const list: string[] = [];
    for (const slotKey of props.template.slots) {
      if (selections[slotKey]) continue;
      const label = TEMPLATE_SLOTS[slotKey].label.toLowerCase();
      const available = slotDevices.value[slotKey] ?? [];
      list.push(available.length ? `Choose a ${label}.` : `No compatible ${label} is available.`);
    }
    for (const field of props.template.fields ?? []) {
      if (field.kind !== 'number') continue;
      const raw = rawValues[field.key];
      if (raw === undefined) continue;
      const value = typeof raw === 'number' ? raw : Number(raw);
      if (raw === '' || !Number.isFinite(value)) list.push(`Enter a number for ${field.label.toLowerCase()}.`);
    }
    for (const issue of validation.value.errors) {
      if (!list.includes(issue.message)) list.push(issue.message);
    }
    return list;
  });

  const previews = computed(() => {
    const automation = built.value;
    if (!automation) return [];
    return automation.triggers.map((trigger) => describeTrigger(automation, trigger, lookup));
  });

  const canCreate = computed(() => Boolean(built.value) && !problems.value.length && !saving.value);

  function slotOptions(slotKey: TemplateSlotKey): SelectOption[] {
    return (slotDevices.value[slotKey] ?? []).map((device) => ({ value: device.id, label: device.friendly_name }));
  }

  function slotHelp(slotKey: TemplateSlotKey): string {
    const base = TEMPLATE_SLOTS[slotKey].help;
    return props.template.host === slotKey
      ? `${base} The automation is attached to this device; devices that already have one are not listed.`
      : base;
  }

  function setSlot(slotKey: TemplateSlotKey, value: unknown) {
    selections[slotKey] = typeof value === 'string' && value ? value : undefined;
    saveError.value = '';
  }

  function fieldOptions(field: TemplateField): SelectOption[] {
    return field.options?.(selectedDevices.value) ?? [];
  }

  function fieldValue(field: TemplateField): unknown {
    return resolveTemplateFieldValue(field, selectedDevices.value, rawValues);
  }

  function setNumber(field: TemplateField, event: Event) {
    rawValues[field.key] = (event.target as HTMLInputElement).value;
    saveError.value = '';
  }

  async function create() {
    const automation = built.value;
    if (!automation || !canCreate.value) return;
    saving.value = true;
    saveError.value = '';
    const sent = await save({ ...automation, enabled: false });
    saving.value = false;
    if (!sent) {
      saveError.value = 'Not connected to the hub. Reconnect and try again.';
      return;
    }
    store.dispatch('alerts/showSuccess', `Created “${automation.friendlyname}” from a template. It starts turned off.`);
    emit('close');
    void router.push({ name: RouteName.Editor, params: { id: automation.id } });
  }
</script>

<template>
  <UiDialog :open="true" :title="template.name" wide fullscreen-mobile :dismissible="!saving" @close="emit('close')">
    <p class="nh-tpl-dialog-sum">{{ template.summary }}</p>

    <div class="nh-tpl-form">
      <UiField
        v-for="slotKey in template.slots"
        :key="slotKey"
        :for="`template-slot-${slotKey}`"
        :label="TEMPLATE_SLOTS[slotKey].label"
        :help="slotHelp(slotKey)">
        <UiSelect
          :id="`template-slot-${slotKey}`"
          :model-value="selections[slotKey] ?? ''"
          :options="slotOptions(slotKey)"
          :label="TEMPLATE_SLOTS[slotKey].label"
          placeholder="Choose a compatible device"
          @update:model-value="setSlot(slotKey, $event)" />
      </UiField>

      <template v-for="field in template.fields ?? []" :key="field.key">
        <UiField v-if="field.kind === 'number'" :for="`template-field-${field.key}`" :label="field.label" :help="field.help">
          <input
            :id="`template-field-${field.key}`"
            class="nh-input is-num"
            type="number"
            :min="field.min"
            :max="field.max"
            :step="field.step"
            :value="rawValues[field.key] ?? field.defaultValue ?? ''"
            @input="setNumber(field, $event)" />
        </UiField>
        <UiField v-else :for="`template-field-${field.key}`" :label="field.label" :help="field.help">
          <UiSelect
            :id="`template-field-${field.key}`"
            :model-value="fieldValue(field)"
            :options="fieldOptions(field)"
            :label="field.label"
            placeholder="Choose an option"
            @update:model-value="rawValues[field.key] = $event" />
        </UiField>
      </template>
    </div>

    <section class="nh-tpl-preview" aria-labelledby="template-preview-heading">
      <h3 id="template-preview-heading" class="nh-label">Preview</h3>
      <ul v-if="previews.length" class="nh-tpl-preview-list">
        <li v-for="(sentence, index) in previews" :key="index">{{ sentence }}</li>
      </ul>
      <p v-else class="nh-help">Choose the devices above to see the rule summary.</p>
    </section>

    <ul v-if="problems.length" class="nh-tpl-problems" role="status" aria-label="Template setup notes">
      <li v-for="problem in problems" :key="problem">{{ problem }}</li>
    </ul>
    <p class="nh-help">Created automations start turned off so you can review them before enabling.</p>

    <template #footer>
      <span v-if="saveError" class="nh-help is-err nh-tpl-save-err" role="alert">{{ saveError }}</span>
      <UiButton variant="ghost" :disabled="saving" @click="emit('close')">Cancel</UiButton>
      <UiButton variant="primary" icon="check" :disabled="!canCreate" :loading="saving" @click="create">Create automation</UiButton>
    </template>
  </UiDialog>
</template>

<style scoped>
  .nh-tpl-dialog-sum {
    margin: 0 0 0.75rem;
    color: var(--nh-text-muted);
    font-size: 0.9rem;
    line-height: 1.45;
  }
  .nh-tpl-form {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }
  .nh-tpl-preview {
    margin-top: 0.9rem;
    padding: 0.75rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
  }
  .nh-tpl-preview-list {
    margin: 0.35rem 0 0;
    padding-left: 1.15rem;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    font-size: 0.88rem;
    line-height: 1.45;
  }
  .nh-tpl-problems {
    margin: 0.75rem 0 0;
    padding-left: 1.15rem;
    color: var(--nh-warn-strong, var(--nh-text));
    font-size: 0.82rem;
    line-height: 1.45;
  }
  .nh-tpl-save-err {
    margin-right: auto;
    color: var(--nh-danger-strong);
  }
</style>
