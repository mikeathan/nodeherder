<script setup lang="ts">
  /*
   * Portable automation import (spec 154): parse a versioned export, map old device
   * references to local devices, show validation/conflicts, and save included valid
   * recipes turned off through the existing saveAutomation path.
   */
  import { computed, ref } from 'vue';
  import type { Automation } from '@/types/automation.type';
  import type { Device } from '@/types/device';
  import type { SelectOption } from '@/types/select.type';
  import {
    automationDeviceReferences,
    collectAutomationDeviceReferences,
    prepareImportedAutomation,
    suggestImportedDeviceMappings,
    validateImportedAutomation,
    type AutomationDeviceReference,
  } from '@/domain/automation-portability';
  import { describeTrigger } from '@/domain/automation';
  import { useHub } from '@/composables/useHub';
  import { useAutomations } from '@/composables/useAutomations';
  import { useIntegrationSignalsCatalog } from '@/composables/useIntegrationSignals';
  import { store } from '@/store';
  import {
    MAX_AUTOMATION_IMPORT_BYTES,
    parseAutomationExport,
    type AutomationImportBundle,
  } from '@/services/automation-export';
  import UiDialog from '@/components/ui/UiDialog.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiChip from '@/components/ui/UiChip.vue';
  import UiField from '@/components/ui/UiField.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';

  type ImportItem = {
    key: number;
    automation: Automation;
    include: boolean;
    /** Host id the user explicitly allowed replacing for this item. */
    replaceHost: string | null;
  };

  type ImportItemView = {
    item: ImportItem;
    mapped: Automation;
    hostDevice?: Device;
    hostConflict: boolean;
    replacing: boolean;
    problems: string[];
    valid: boolean;
    previewLines: string[];
  };

  const emit = defineEmits<{ (e: 'close'): void }>();
  const { devices } = useHub();
  const { automations, save } = useAutomations();
  const integrationSignals = useIntegrationSignalsCatalog();

  const fileInput = ref<HTMLInputElement | null>(null);
  const fileName = ref('');
  const fileError = ref('');
  const saveError = ref('');
  const busy = ref(false);
  const bundle = ref<AutomationImportBundle | null>(null);
  const mappings = ref<Record<string, string>>({});
  const items = ref<ImportItem[]>([]);

  const deviceMap = computed(() => new Map(devices.value.map((device) => [device.id, device])));
  const lookup = (id: string): Device | undefined => deviceMap.value.get(id);
  const existingIds = computed(() => new Set(automations.value.map((automation) => automation.id)));
  const references = computed<AutomationDeviceReference[]>(() =>
    bundle.value ? collectAutomationDeviceReferences(bundle.value.automations) : []
  );
  const hintById = computed(() => new Map((bundle.value?.devices ?? []).map((hint) => [hint.id, hint.friendly_name])));
  const mappingOptions = computed<SelectOption[]>(() =>
    devices.value.map((device) => ({ value: device.id, label: device.friendly_name }))
  );

  const itemViews = computed<ImportItemView[]>(() => {
    const hostByIndex = items.value.map((item) => mappings.value[item.automation.id] ?? null);
    const includedHostCounts = new Map<string, number>();
    items.value.forEach((item, index) => {
      if (!item.include) return;
      const hostId = hostByIndex[index];
      if (hostId) includedHostCounts.set(hostId, (includedHostCounts.get(hostId) ?? 0) + 1);
    });
    return items.value.map((item, index) => {
      const problems: string[] = [];
      const missing = automationDeviceReferences(item.automation).filter((ref) => !mappings.value[ref.id]);
      for (const ref of missing) {
        const name = referenceName(ref.id);
        problems.push(name === ref.id ? `Map device ${ref.id} to a local device.` : `Map “${name}” to a local device.`);
      }
      const hostId = hostByIndex[index];
      const hostDevice = hostId ? deviceMap.value.get(hostId) : undefined;
      const mapped = prepareImportedAutomation(item.automation, mappings.value, hostDevice);
      const hostConflict = Boolean(hostDevice && existingIds.value.has(hostDevice.id));
      const replacing = Boolean(hostConflict && hostDevice && item.replaceHost === hostDevice.id);
      if (hostDevice && (includedHostCounts.get(hostDevice.id) ?? 0) > 1) {
        problems.push('Another automation in this file is also mapped to this device.');
      }
      if (hostConflict && hostDevice && !replacing) {
        problems.push('This device already has an automation. Tick “Replace the existing automation” or choose another device.');
      }
      if (!missing.length) {
        const occupied = [...existingIds.value].filter((id) => id !== hostDevice?.id);
        const validation = validateImportedAutomation(mapped, lookup, {
          occupiedIds: occupied,
          integrationCatalog: integrationSignals.catalog.value,
        });
        for (const issue of validation.errors) {
          if (!problems.includes(issue.message)) problems.push(issue.message);
        }
      }
      const previewLines = mapped.triggers.map((trigger) =>
        describeTrigger(mapped, trigger, lookup, integrationSignals.catalog.value)
      );
      return {
        item,
        mapped,
        hostDevice,
        hostConflict,
        replacing,
        problems,
        valid: problems.length === 0,
        previewLines,
      };
    });
  });

  const includedViews = computed(() => itemViews.value.filter((view) => view.item.include));
  const blockedCount = computed(() => includedViews.value.filter((view) => !view.valid).length);
  const importCount = computed(() => includedViews.value.filter((view) => view.valid).length);
  const selectedCount = computed(() => includedViews.value.length);
  const canImport = computed(() => !busy.value && importCount.value > 0 && blockedCount.value === 0);

  function referenceName(id: string): string {
    return hintById.value.get(id)?.trim() || id;
  }

  function referenceRoles(ref: AutomationDeviceReference): string {
    const parts: string[] = [];
    if (ref.roles.includes('source')) parts.push('starts an automation');
    if (ref.roles.includes('target')) parts.push('controlled by an action');
    return parts.join(' · ');
  }

  function resetImport() {
    bundle.value = null;
    mappings.value = {};
    items.value = [];
  }

  function openFilePicker() {
    fileInput.value?.click();
  }

  async function onFileChange(event: Event) {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    fileError.value = '';
    saveError.value = '';
    if (!file) return;
    fileName.value = file.name;
    if (file.size > MAX_AUTOMATION_IMPORT_BYTES) {
      resetImport();
      fileError.value = 'That export is too large (maximum 2 MB).';
      return;
    }
    let text: string;
    try {
      text = await file.text();
    } catch {
      resetImport();
      fileError.value = 'That file could not be read.';
      return;
    }
    loadText(text);
  }

  /** Parses chosen file text and initializes mapping and selection state. */
  function loadText(text: string) {
    const result = parseAutomationExport(text);
    if (!result.ok) {
      resetImport();
      fileError.value = result.error;
      return;
    }
    bundle.value = result.bundle;
    mappings.value = suggestImportedDeviceMappings(
      collectAutomationDeviceReferences(result.bundle.automations),
      result.bundle.devices,
      devices.value
    );
    items.value = result.bundle.automations.map((automation, index) => ({
      key: index,
      automation,
      include: true,
      replaceHost: null,
    }));
  }

  function setMapping(id: string, value: unknown) {
    const next = { ...mappings.value };
    if (typeof value === 'string' && value) next[id] = value;
    else delete next[id];
    mappings.value = next;
    saveError.value = '';
  }

  function onIncludeChange(item: ImportItem, event: Event) {
    item.include = (event.target as HTMLInputElement).checked;
    saveError.value = '';
  }

  function onReplaceChange(view: ImportItemView, event: Event) {
    const checked = (event.target as HTMLInputElement).checked;
    view.item.replaceHost = checked && view.hostDevice ? view.hostDevice.id : null;
    saveError.value = '';
  }

  async function importSelected() {
    if (!canImport.value) return;
    busy.value = true;
    saveError.value = '';
    let imported = 0;
    let failed = false;
    for (const view of includedViews.value) {
      const sent = await save({ ...view.mapped, enabled: false });
      if (!sent) {
        failed = true;
        break;
      }
      imported += 1;
      view.item.include = false;
    }
    busy.value = false;
    if (failed) {
      saveError.value =
        imported > 0
          ? `Imported ${imported} automation${imported === 1 ? '' : 's'}, but the hub connection dropped. Reconnect and import the rest.`
          : 'Not connected to the hub. Reconnect and try again.';
      return;
    }
    store.dispatch(
      'alerts/showSuccess',
      `Imported ${imported} automation${imported === 1 ? '' : 's'} turned off. Review and enable when ready.`
    );
    emit('close');
  }
</script>

<template>
  <UiDialog :open="true" title="Import automations" wide fullscreen-mobile :dismissible="!busy" @close="emit('close')">
    <p class="nh-help nh-import-intro">
      Choose a NodeHerder automation export (.json). Exports from version 1 and 2 are supported.
      Imported automations start turned off so you can review them before enabling.
    </p>
    <div class="nh-import-file">
      <UiButton icon="import" @click="openFilePicker">{{ bundle ? 'Choose a different file' : 'Choose JSON file' }}</UiButton>
      <span v-if="fileName" class="nh-import-file-name">{{ fileName }}</span>
      <input
        ref="fileInput"
        class="sr-only"
        type="file"
        accept=".json,application/json"
        aria-label="Automation export file"
        @change="onFileChange" />
    </div>
    <p v-if="fileError" class="nh-help is-err" role="alert">{{ fileError }}</p>
    <p v-if="integrationSignals.error.value" class="nh-help is-warn" role="status">
      Integration checks are unavailable right now; integration references will still be checked when saved.
      <UiButton size="sm" variant="ghost" icon="refresh" @click="integrationSignals.reload()">Retry integrations</UiButton>
    </p>

    <template v-if="bundle">
      <section class="nh-import-section" aria-labelledby="nh-import-devices-heading">
        <h3 id="nh-import-devices-heading" class="nh-import-h">Devices in this export</h3>
        <p class="nh-help">
          Match each old device to a local device. Matching ids and unique friendly names were filled in automatically.
        </p>
        <ul class="nh-import-refs">
          <li v-for="(ref, index) in references" :key="ref.id" class="nh-import-ref">
            <div class="nh-import-ref-info">
              <b>{{ referenceName(ref.id) }}</b>
              <small v-if="referenceName(ref.id) !== ref.id" class="nh-import-ref-id">{{ ref.id }}</small>
              <small class="nh-import-ref-roles">{{ referenceRoles(ref) }}</small>
            </div>
            <UiField :for="`import-map-${index}`" :label="`Local device for ${referenceName(ref.id)}`">
              <UiSelect
                :id="`import-map-${index}`"
                :model-value="mappings[ref.id] ?? ''"
                :options="mappingOptions"
                :label="`Local device for ${referenceName(ref.id)}`"
                placeholder="Choose a local device"
                @update:model-value="setMapping(ref.id, $event)" />
            </UiField>
          </li>
        </ul>
      </section>

      <section class="nh-import-section" aria-labelledby="nh-import-items-heading">
        <h3 id="nh-import-items-heading" class="nh-import-h">
          {{ bundle.automations.length }} automation{{ bundle.automations.length === 1 ? '' : 's' }} in this file
        </h3>
        <ul class="nh-import-items">
          <li
            v-for="view in itemViews"
            :key="view.item.key"
            class="nh-import-item"
            :class="{ 'is-skipped': !view.item.include, 'has-problem': view.problems.length }">
            <header class="nh-import-item-head">
              <label class="nh-import-include">
                <input
                  type="checkbox"
                  :checked="view.item.include"
                  :aria-label="`Import ${view.item.automation.friendlyname}`"
                  @change="onIncludeChange(view.item, $event)" />
                <span class="nh-import-item-title">
                  <b>{{ view.item.automation.friendlyname }}</b>
                  <small class="nh-muted">
                    {{ view.item.automation.triggers.length }} trigger{{ view.item.automation.triggers.length === 1 ? '' : 's' }}
                  </small>
                </span>
              </label>
              <UiChip :tone="view.valid ? 'ok' : 'warn'" :icon="view.valid ? 'check' : 'warn'">
                {{ view.valid ? 'Ready' : 'Needs attention' }}
              </UiChip>
            </header>
            <ul v-if="view.previewLines.length" class="nh-import-preview">
              <li v-for="(line, index) in view.previewLines" :key="index">{{ line }}</li>
            </ul>
            <label v-if="view.hostConflict && view.hostDevice" class="nh-import-replace">
              <input type="checkbox" :checked="view.replacing" @change="onReplaceChange(view, $event)" />
              Replace the existing automation on {{ view.hostDevice.friendly_name }}
            </label>
            <ul v-if="view.problems.length" class="nh-import-problems" role="status">
              <li v-for="problem in view.problems" :key="problem">{{ problem }}</li>
            </ul>
          </li>
        </ul>
      </section>
    </template>

    <template #footer>
      <span v-if="saveError" class="nh-help is-err nh-import-footer-note" role="alert">{{ saveError }}</span>
      <span v-else-if="includedViews.length && blockedCount" class="nh-help is-err nh-import-footer-note" role="status">
        Resolve the issues or untick automations to skip them.
      </span>
      <UiButton variant="ghost" :disabled="busy" @click="emit('close')">Cancel</UiButton>
      <UiButton variant="primary" icon="import" :disabled="!canImport" :loading="busy" @click="importSelected">
        {{ selectedCount ? `Import ${selectedCount} automation${selectedCount === 1 ? '' : 's'}` : 'Import' }}
      </UiButton>
    </template>
  </UiDialog>
</template>

<style scoped>
  .nh-import-intro {
    margin-top: 0;
  }
  .nh-import-file {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
    margin: 0.6rem 0;
  }
  .nh-import-file-name {
    color: var(--nh-text-muted);
    font-size: 0.82rem;
    overflow-wrap: anywhere;
  }
  .nh-import-section {
    margin-top: 1rem;
  }
  .nh-import-h {
    margin: 0 0 0.25rem;
    font-size: 0.95rem;
    font-weight: 700;
  }
  .nh-import-refs,
  .nh-import-items,
  .nh-import-preview,
  .nh-import-problems {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .nh-import-refs {
    display: flex;
    flex-direction: column;
    gap: 0.55rem;
    margin-top: 0.55rem;
  }
  .nh-import-ref {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.5rem 0.85rem;
    padding: 0.6rem 0.7rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
  }
  .nh-import-ref-info {
    flex: 1 1 12rem;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
  }
  .nh-import-ref-info b {
    overflow-wrap: anywhere;
  }
  .nh-import-ref-id,
  .nh-import-ref-roles {
    color: var(--nh-text-muted);
    font-size: 0.75rem;
    overflow-wrap: anywhere;
  }
  .nh-import-ref :deep(.nh-field) {
    flex: 1 1 13rem;
    min-width: 0;
  }
  .nh-import-items {
    display: flex;
    flex-direction: column;
    gap: 0.65rem;
    margin-top: 0.55rem;
  }
  .nh-import-item {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
    padding: 0.75rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    min-width: 0;
  }
  .nh-import-item.has-problem {
    border-color: color-mix(in srgb, var(--nh-warn) 45%, var(--nh-border));
  }
  .nh-import-item.is-skipped {
    opacity: 0.72;
  }
  .nh-import-item-head {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    justify-content: space-between;
    gap: 0.5rem;
  }
  .nh-import-include,
  .nh-import-replace {
    display: flex;
    align-items: flex-start;
    gap: 0.5rem;
    min-width: 0;
    font-size: 0.86rem;
    line-height: 1.4;
  }
  .nh-import-include input,
  .nh-import-replace input {
    margin-top: 0.15rem;
    flex: none;
  }
  .nh-import-item-title {
    display: flex;
    flex-direction: column;
    gap: 0.05rem;
    min-width: 0;
  }
  .nh-import-item-title b {
    overflow-wrap: anywhere;
  }
  .nh-import-preview {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    padding-left: 1.5rem;
    color: var(--nh-text-muted);
    font-size: 0.8rem;
    line-height: 1.45;
  }
  .nh-import-replace {
    color: var(--nh-text);
  }
  .nh-import-problems {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    padding: 0.45rem 0.6rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-warn-soft, var(--nh-surface-2));
    color: var(--nh-warn-strong, var(--nh-text));
    font-size: 0.8rem;
    line-height: 1.45;
  }
  .nh-import-problems li::before {
    content: '! ';
    font-weight: 700;
  }
  .nh-import-footer-note {
    margin-right: auto;
  }
</style>
