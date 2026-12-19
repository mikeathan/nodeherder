<script setup lang="ts">
  /*
   * Automation editor (spec 007 US-04, spec 123): the whole device automation on one page
   * in a sentence-builder layout. Edits stay local until Save; leaving with unsaved changes
   * asks first. Saving sends the existing saveAutomation command with the edited payload.
   */
  import { computed, ref } from 'vue';
  import { onBeforeRouteLeave, useRouter } from 'vue-router';
  import { RouteName } from '@/types/router';
  import { Automation } from '@/types/automation.type';
  import { automationPayload, canTriggerManually } from '@/contracts/automations';
  import { describeTrigger, newTrigger } from '@/domain/automation';
  import { formatAutomationRunTime } from '@/domain/automation-history';
  import { moveItem } from '@/domain/dashboard';
  import { useAutomationDraft } from '@/composables/useAutomationDraft';
  import { useAutomations } from '@/composables/useAutomations';
  import { provideIntegrationSignals } from '@/composables/useIntegrationSignals';
  import { findDevice, useHub } from '@/composables/useHub';
  import { confirm } from '@/composables/useConfirm';
  import { deviceIcon, ICONS } from '@/components/ui/icons';
  import UiPageHeader from '@/components/ui/UiPageHeader.vue';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiEmpty from '@/components/ui/UiEmpty.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiField from '@/components/ui/UiField.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';
  import UiChip from '@/components/ui/UiChip.vue';
  import TriggerCard from './TriggerCard.vue';
  import RuleSettingsCard from './RuleSettingsCard.vue';
  import AutomationHistoryDialog from '../AutomationHistoryDialog.vue';
  import { sourceDeviceOptions } from './options';

  const props = defineProps<{ id: string }>();
  const router = useRouter();
  const { initialized, devices, isDeviceDisabled } = useHub();
  const { loaded, run, runSummary } = useAutomations();
  const integrationSignals = provideIntegrationSignals();
  const { draft, stored, sourceChanged, status, originalId, occupiedIds, isNew, dirty, validation, discard, save, remove } = useAutomationDraft(
    () => props.id,
    () => integrationSignals.catalog.value
  );

  const device = computed(() => findDevice(draft.value?.id ?? props.id));
  const errors = computed(() => validation.value.errors);
  const warnings = computed(() => validation.value.warnings);
  const needsSource = computed(() => status.value === 'missing-device');
  const sourceIssue = computed(() => {
    if (status.value === 'missing-device') {
      return sourceChanged.value
        ? 'Review the replacement device, then save. The recipe starts disabled.'
        : 'The device that started this automation is no longer in the bridge inventory.';
    }
    return stored.value?.issue ?? '';
  });
  const sourceError = computed(() => errors.value.find((e) => e.path === 'id')?.message);
  const sourceOptions = computed(() => sourceDeviceOptions(devices.value, occupiedIds.value, isDeviceDisabled));
  const runnableStatus = computed(() => !status.value || status.value === 'ready');
  const ruleSummaries = computed(() =>
    draft.value
      ? draft.value.triggers.map((trigger) => describeTrigger(draft.value!, trigger, findDevice, integrationSignals.catalog.value))
      : []
  );
  const runSummaryView = computed(() => {
    const summary = stored.value ? runSummary(stored.value.id) : undefined;
    if (!summary || (summary.total ?? 0) <= 0) return null;
    const when = summary.lastAt ? formatAutomationRunTime(summary.lastAt) : '';
    if ((summary.failures ?? 0) > 0) {
      const last = summary.lastOutcome === 'failure' ? 'Last run failed' : 'Last run completed';
      return {
        tone: 'danger' as const,
        label: `${summary.failures} failed`,
        detail: `${last} · ${summary.total} recorded${when ? ` · ${when}` : ''}`,
      };
    }
    return {
      tone: 'ok' as const,
      label: 'Completed',
      detail: `Last run succeeded${when ? ` · ${when}` : ''}`,
    };
  });
  const historyFor = ref<Automation | null>(null);
  const triedToSave = ref(false);
  let leaving = false;

  /** Open the bounded run-history dialog for the stored automation. */
  function openHistory() {
    if (stored.value) historyFor.value = stored.value;
  }

  /** Changing the source marks the recipe disabled; the hub enforces the same rule. */
  function setSource(value: unknown) {
    if (!draft.value || typeof value !== 'string') return;
    draft.value.id = value;
    draft.value.enabled = false;
  }

  async function onSave() {
    triedToSave.value = true;
    if (errors.value.length) return;
    if (sourceChanged.value) {
      const target = device.value?.friendly_name ?? draft.value?.id ?? 'the replacement device';
      const ok = await confirm({
        title: `Move “${draft.value?.friendlyname || originalId.value}” to ${target}?`,
        message: 'The recipe keeps its triggers, conditions and actions. It is saved disabled so you can review the new device before enabling it.',
        confirmLabel: 'Move automation',
      });
      if (!ok) return;
    }
    if (!(await save())) return;
    leaving = true;
    router.push({ name: RouteName.Viewer });
  }

  async function onDelete() {
    if (!draft.value) return;
    const ok = await confirm({ title: `Delete “${draft.value.friendlyname}”?`, message: 'The automation and all its triggers are removed from the hub.', confirmLabel: 'Delete', danger: true });
    if (!ok) return;
    remove();
    leaving = true;
    router.push({ name: RouteName.Viewer });
  }

  async function removeTrigger(index: number) {
    const ok = await confirm({ title: `Delete trigger ${index + 1}?`, message: 'Its conditions and actions are removed when you save.', confirmLabel: 'Delete trigger', danger: true });
    if (ok && draft.value) draft.value.triggers.splice(index, 1);
  }

  function addTrigger() {
    draft.value?.triggers.push(newTrigger());
  }

  function moveTrigger(from: number, to: number) {
    if (draft.value) draft.value.triggers = moveItem(draft.value.triggers, from, to);
  }

  onBeforeRouteLeave(async () => {
    if (leaving || !dirty.value) return true;
    return confirm({ title: 'Leave without saving?', message: 'Your changes to this automation will be lost.', confirmLabel: 'Leave', danger: true });
  });

  const json = computed(() => (draft.value ? JSON.stringify(automationPayload(draft.value), null, 2) : ''));
</script>

<template>
  <div v-if="draft" class="nh-editor-page">
    <UiPageHeader :title="draft.friendlyname || draft.id" :back="{ name: RouteName.Viewer }" back-label="Automations">
      <template #before>
        <span class="nh-editor-hero"><UiIcon :path="device ? deviceIcon(device) : ICONS.automation" /></span>
      </template>
      <template #subtitle>
        <span class="nh-editor-sub">
          <span>{{ isNew ? 'New device automation for' : 'Device automation for' }}</span>
          <RouterLink v-if="device" :to="{ name: RouteName.DevicePage, params: { id: draft.id } }">{{ device.friendly_name }}</RouterLink>
          <span v-else>{{ draft.id }} (source missing)</span>
        </span>
      </template>
      <template #actions>
        <UiChip v-if="status === 'missing-device'" tone="danger" icon="warn">Device missing</UiChip>
        <UiChip v-else-if="status === 'unavailable'" tone="warn" icon="warn">Needs attention</UiChip>
        <UiChip v-else-if="isNew" tone="muted">Not saved yet</UiChip>
        <UiChip v-else-if="errors.length" tone="warn" icon="warn">Needs fixing</UiChip>
        <UiChip v-else tone="ok" icon="check">Ready</UiChip>
        <UiButton v-if="stored" variant="ghost" icon="history" @click="openHistory">History</UiButton>
      </template>
    </UiPageHeader>

    <UiCard v-if="status && status !== 'ready'" title="Cannot run yet" icon="warn" class="nh-source-card">
      <p class="nh-sum is-warn"><UiIcon name="warn" />{{ sourceIssue }}</p>
      <UiField
        v-if="needsSource"
        label="Replacement device"
        for="auto-source"
        help="The recipe moves to this device and is saved disabled for review before it can run."
        :error="sourceError">
        <UiSelect
          id="auto-source"
          :model-value="draft.id"
          :options="sourceOptions"
          label="Replacement device"
          placeholder="Choose a replacement device"
          :invalid="!!sourceError"
          :describedby="sourceError ? 'auto-source-err' : 'auto-source-help'"
          @update:model-value="setSource" />
      </UiField>
      <p v-if="sourceChanged" class="nh-help">Saving moves this recipe and leaves it disabled.</p>
    </UiCard>

    <div class="nh-editor">
      <div class="nh-editor-main">
        <UiCard title="Rule summary" icon="automation" class="nh-rule-summary">
          <ul v-if="ruleSummaries.length" class="nh-rule-summary-list">
            <li v-for="(sentence, i) in ruleSummaries" :key="i">
              <span class="nh-summary-n" aria-hidden="true">{{ i + 1 }}</span>
              <p class="nh-sentence">{{ sentence }}</p>
            </li>
          </ul>
          <p v-else class="nh-help">No triggers yet. Add one below to choose what starts this automation.</p>
        </UiCard>

        <p v-if="integrationSignals.error.value" class="nh-sum is-warn nh-integration-error" role="status">
          <UiIcon name="warn" />{{ integrationSignals.error.value }}
          <UiButton size="sm" variant="ghost" icon="refresh" @click="integrationSignals.reload()">Retry integrations</UiButton>
        </p>

        <TriggerCard
          v-for="(t, i) in draft.triggers"
          :key="i"
          v-model="draft.triggers[i]"
          :automation-device="device"
          :path="`triggers.${i}`"
          :errors="errors"
          :warnings="warnings"
          :index="i"
          :count="draft.triggers.length"
          :can-run="!isNew && !dirty && runnableStatus && canTriggerManually(t)"
          @move="moveTrigger(i, $event)"
          @remove="removeTrigger(i)"
          @run="run(draft, t.name)" />

        <button type="button" class="nh-add-trig" @click="addTrigger"><UiIcon name="add" />Add trigger</button>
      </div>

      <aside class="nh-editor-side">
        <RuleSettingsCard v-model="draft" />

        <UiCard title="Health" icon="check" class="nh-health-card">
          <p v-if="status && status !== 'ready'" class="nh-sum is-warn" role="status"><UiIcon name="warn" />{{ status === 'missing-device' ? 'Device missing — this rule cannot run.' : 'Needs attention — this rule cannot run.' }}</p>
          <p v-else-if="errors.length" class="nh-sum is-err" role="status"><UiIcon name="error" />{{ errors.length }} thing{{ errors.length === 1 ? '' : 's' }} to fix before saving</p>
          <p v-else-if="warnings.length" class="nh-sum is-warn" role="status"><UiIcon name="warn" />{{ warnings.length }} warning{{ warnings.length === 1 ? '' : 's' }} — see the notes in the triggers.</p>
          <p v-else-if="isNew" class="nh-sum" role="status"><UiIcon name="info" />Not saved yet.</p>
          <p v-else class="nh-sum is-ok" role="status"><UiIcon name="check" />Ready</p>
          <ul v-if="triedToSave && errors.length" class="nh-sum-list">
            <li v-for="e in errors" :key="e.path">{{ e.message }}</li>
          </ul>
          <div class="nh-health-run">
            <template v-if="stored">
              <template v-if="runSummaryView">
                <UiChip :tone="runSummaryView.tone" :icon="runSummaryView.tone === 'ok' ? 'check' : 'warn'">{{ runSummaryView.label }}</UiChip>
                <small class="nh-muted">{{ runSummaryView.detail }}</small>
              </template>
              <p v-else class="nh-muted nh-health-empty">No runs recorded yet. History is kept on the hub across restarts.</p>
            </template>
            <p v-else class="nh-muted nh-health-empty">Save this automation to start recording runs on the hub.</p>
          </div>
          <p class="nh-help">Triggers that can be run by hand show <b>Run now</b>; it executes the real actions immediately.</p>
        </UiCard>

        <details class="nh-card nh-advanced">
          <summary><UiIcon name="settings" />Advanced &amp; payload</summary>
          <div class="nh-advanced-body">
            <p class="nh-help">The exact recipe JSON sent to the hub when you save. Deleting removes the automation and all its triggers.</p>
            <pre>{{ json }}</pre>
            <UiButton v-if="!isNew" size="sm" variant="ghost" icon="delete" class="is-danger" @click="onDelete">Delete automation</UiButton>
          </div>
        </details>
      </aside>
    </div>

    <div class="nh-savebar" role="region" aria-label="Save changes">
      <span class="nh-dirty" aria-live="polite">
        <template v-if="isNew">New automation · not saved yet</template>
        <template v-else-if="dirty"><span class="nh-dot" aria-hidden="true" />Unsaved changes</template>
        <template v-else><UiIcon name="check" />All changes saved</template>
      </span>
      <UiButton variant="ghost" icon="refresh" :disabled="!dirty || isNew" @click="discard">Discard</UiButton>
      <UiButton variant="primary" icon="check" :disabled="!!errors.length && triedToSave" @click="onSave">Save</UiButton>
    </div>

    <AutomationHistoryDialog v-if="historyFor" :key="historyFor.id" :automation="historyFor" @close="historyFor = null" />
  </div>
  <div v-else-if="!initialized || !loaded" class="nh-card nh-editor-skel" aria-busy="true"><span class="nh-skel" /><span class="nh-skel" /></div>
  <UiEmpty v-else icon="automation" title="Automation not found" text="There is no automation or device with this id.">
    <UiButton :to="{ name: RouteName.Viewer }" icon="back">Back to automations</UiButton>
  </UiEmpty>
</template>

<style scoped>
  .nh-editor-page {
    max-width: 82rem;
  }
  .nh-editor-hero {
    display: grid;
    place-items: center;
    width: 2.6rem;
    height: 2.6rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-accent-soft);
    color: var(--nh-accent);
    flex: none;
  }
  .nh-editor-hero .nh-ic {
    width: 1.5rem;
    height: 1.5rem;
  }
  .nh-editor-sub {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0.3rem;
  }
  .nh-editor-sub a {
    color: var(--nh-accent-strong);
    font-weight: 600;
    text-decoration: none;
  }
  .nh-editor-sub a:hover {
    text-decoration: underline;
  }
  .nh-editor {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(16rem, 19rem);
    gap: calc(var(--nh-space) * 1.15);
    align-items: start;
  }
  .nh-editor-main {
    display: flex;
    flex-direction: column;
    gap: var(--nh-space);
    min-width: 0;
  }
  .nh-editor-main :deep(.nh-card + .nh-card),
  .nh-editor-side :deep(.nh-card + .nh-card),
  .nh-editor-side .nh-card + .nh-card {
    margin-top: 0;
  }
  .nh-editor-side {
    position: sticky;
    top: calc(var(--nh-header-h) + 0.5rem);
    display: flex;
    flex-direction: column;
    gap: var(--nh-space);
    min-width: 0;
  }
  .nh-rule-summary {
    background: linear-gradient(135deg, var(--nh-accent-soft), transparent 65%), var(--nh-surface);
    border-color: color-mix(in srgb, var(--nh-accent) 22%, var(--nh-border));
  }
  .nh-rule-summary-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .nh-rule-summary-list li {
    display: flex;
    align-items: flex-start;
    gap: 0.5rem;
    min-width: 0;
  }
  .nh-summary-n {
    display: grid;
    place-items: center;
    width: 1.35rem;
    height: 1.35rem;
    border-radius: 50%;
    background: var(--nh-accent-soft);
    color: var(--nh-accent-strong);
    font: 700 0.68rem/1 var(--nh-font-mono);
    flex: none;
    margin-top: 0.1rem;
  }
  .nh-sum {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    margin: 0 0 0.45rem;
    font-size: 0.85rem;
    line-height: 1.4;
  }
  .nh-sum .nh-ic {
    width: 1rem;
    height: 1rem;
  }
  .nh-sum.is-err {
    color: var(--nh-danger-strong);
  }
  .nh-sum.is-ok {
    color: var(--nh-ok-strong);
  }
  .nh-sum.is-warn {
    color: var(--nh-warn-strong);
  }
  .nh-sum-list {
    margin: 0.35rem 0 0.6rem;
    padding-left: 1.1rem;
    font-size: 0.8rem;
    color: var(--nh-danger);
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }
  .nh-health-run {
    padding: 0.55rem 0;
    border-top: var(--nh-border-w) solid var(--nh-border);
    border-bottom: var(--nh-border-w) solid var(--nh-border);
    margin: 0.55rem 0;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.35rem 0.5rem;
    min-width: 0;
  }
  .nh-health-run small {
    font-size: 0.78rem;
    line-height: 1.4;
  }
  .nh-health-empty {
    margin: 0;
    font-size: 0.8rem;
    line-height: 1.45;
  }
  .nh-source-card {
    margin-bottom: var(--nh-space);
  }
  .nh-source-card .nh-sum {
    margin: 0 0 0.5rem;
  }
  .nh-savebar {
    position: sticky;
    bottom: 0.75rem;
    z-index: 5;
    margin-top: var(--nh-space);
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 0.5rem;
    padding: 0.65rem var(--nh-space);
    background: var(--nh-surface);
    border: var(--nh-border-w) solid var(--nh-border-strong);
    border-radius: var(--nh-radius-l);
    box-shadow: var(--nh-shadow-2);
  }
  .nh-dirty {
    margin-right: auto;
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    color: var(--nh-text-muted);
    font-size: 0.83rem;
  }
  .nh-dirty .nh-ic {
    width: 0.9rem;
    height: 0.9rem;
    color: var(--nh-ok);
  }
  .nh-dot {
    width: 0.55rem;
    height: 0.55rem;
    border-radius: 50%;
    background: var(--nh-warn);
  }
  .nh-advanced summary {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.7rem var(--nh-space);
    cursor: pointer;
    font-weight: 600;
    font-size: 0.88rem;
  }
  .nh-advanced summary .nh-ic {
    width: 1rem;
    height: 1rem;
    color: var(--nh-accent);
  }
  .nh-advanced-body {
    padding: var(--nh-space);
    border-top: var(--nh-border-w) solid var(--nh-border);
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }
  .nh-advanced pre {
    margin: 0;
    padding: 0.6rem;
    max-height: 22rem;
    overflow: auto;
    font: 0.72rem/1.5 var(--nh-font-mono);
    background: var(--nh-surface-2);
    border-radius: var(--nh-radius-s);
    color: var(--nh-text-muted);
  }
  .nh-add-trig {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.45rem;
    width: 100%;
    padding: 0.85rem;
    border: 2px dashed var(--nh-border-strong);
    border-radius: var(--nh-radius-l);
    background: transparent;
    color: var(--nh-text-muted);
    font-weight: 600;
    cursor: pointer;
  }
  .nh-add-trig:hover {
    color: var(--nh-accent);
    border-color: var(--nh-accent);
  }
  .nh-add-trig .nh-ic {
    width: 1rem;
    height: 1rem;
  }
  .nh-editor-skel {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 1rem;
  }
  @media (max-width: 1024px) {
    .nh-editor {
      grid-template-columns: minmax(0, 1fr);
    }
    .nh-editor-side {
      position: static;
    }
  }
  @media (max-width: 640px) {
    .nh-savebar {
      padding: 0.5rem 0.6rem;
      border-radius: var(--nh-radius-m);
      bottom: 0.5rem;
    }
    .nh-savebar .nh-dirty {
      flex: 1 1 100%;
    }
    .nh-savebar :deep(.nh-btn) {
      flex: 1 1 auto;
    }
  }
</style>

<style>
  /* Shared by the editor's child components (trigger, condition and action editors). */
  .nh-trig {
    background: var(--nh-surface);
    border: var(--nh-border-w) solid transparent;
    border-radius: var(--nh-radius-l);
    box-shadow: var(--nh-shadow-1);
    min-width: 0;
  }
  [data-mode='dark'] .nh-trig {
    border-color: var(--nh-border);
  }
  .nh-trig.has-err {
    border-left: 3px solid var(--nh-danger);
  }
  .nh-trig-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem 0.75rem;
    padding: 0.55rem var(--nh-space);
    border-bottom: var(--nh-border-w) solid var(--nh-border);
  }
  .nh-trig.is-collapsed .nh-trig-head {
    border-bottom: 0;
  }
  .nh-trig-toggle {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    border: 0;
    background: none;
    color: inherit;
    cursor: pointer;
    padding: 0.2rem;
    min-height: 2rem;
    font-weight: 650;
  }
  .nh-trig-tools {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.2rem;
    margin-left: auto;
  }
  .nh-sentence {
    margin: 0;
    font-size: 0.9rem;
    color: var(--nh-text);
    line-height: 1.5;
    min-width: 0;
  }
  .nh-flow {
    padding: var(--nh-space);
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
  }
  .nh-block {
    display: flex;
    flex-direction: column;
    gap: 0.55rem;
    min-width: 0;
  }
  .nh-block + .nh-block {
    padding-top: 0.9rem;
    border-top: var(--nh-border-w) solid var(--nh-border);
  }
  .nh-step-head {
    display: flex;
    align-items: center;
    gap: 0.55rem;
    flex-wrap: wrap;
  }
  .nh-step-tag {
    display: inline-flex;
    align-items: center;
    height: 1.4rem;
    padding: 0 0.55rem;
    border-radius: 999px;
    font: 750 0.68rem/1 var(--nh-font-mono);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    background: var(--nh-bc);
    color: var(--nh-bc-text);
    flex: none;
  }
  .nh-block.is-when {
    --nh-bc: var(--nh-accent-soft);
    --nh-bc-text: var(--nh-accent-strong);
  }
  .nh-block.is-if {
    --nh-bc: var(--nh-info-soft);
    --nh-bc-text: var(--nh-info-strong);
  }
  .nh-block.is-then {
    --nh-bc: var(--nh-ok-soft);
    --nh-bc-text: var(--nh-ok-strong);
  }
  .nh-step-hint {
    color: var(--nh-text-muted);
    font-size: 0.78rem;
  }
  .nh-block-body {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    min-width: 0;
  }
  .nh-block-note {
    margin: 0;
    font-size: 0.83rem;
    line-height: 1.45;
  }
  .nh-sentence-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.45rem;
    min-width: 0;
  }
  .nh-sentence-row > .nh-select {
    flex: 1 1 10rem;
    max-width: 18rem;
  }
  .nh-sentence-row > .nh-op-select {
    flex: 0 1 9.5rem;
  }
  .nh-src {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    font-weight: 600;
    padding: 0 0.6rem;
    min-height: var(--nh-ctl-h);
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface-2);
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 0 1 auto;
  }
  .nh-src .nh-ic {
    width: 0.95rem;
    height: 0.95rem;
    color: var(--nh-accent);
    flex: none;
  }
  .nh-src.is-integration {
    background: var(--nh-accent-soft);
    color: var(--nh-accent-strong);
  }
  .nh-src.is-integration .nh-ic {
    color: currentColor;
  }
  .nh-integration-error {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
    margin: 0;
    padding: 0.55rem 0.7rem;
    border-radius: var(--nh-radius-m);
  }
  .nh-integration-error .nh-btn {
    margin-left: auto;
  }
  .nh-offset {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    font-size: 0.82rem;
    min-width: 0;
  }
  .nh-offset .nh-input {
    width: 5.5rem;
  }
  .nh-trig-kind {
    align-self: flex-start;
    max-width: 100%;
  }
  .nh-act {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding: 0.6rem 0.65rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
    border: var(--nh-border-w) solid var(--nh-border);
    min-width: 0;
  }
  .nh-act-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }
  .nh-act-head > .nh-select {
    flex: 0 1 15rem;
  }
  .nh-act-n {
    display: grid;
    place-items: center;
    width: 1.6rem;
    height: 1.6rem;
    border-radius: 50%;
    background: var(--nh-ok);
    color: #fff;
    font-size: 0.75rem;
    font-weight: 700;
    flex: none;
  }
  .nh-act-title {
    font-size: 0.82rem;
    font-weight: 650;
    color: var(--nh-text-muted);
    white-space: nowrap;
  }
  .nh-act-target {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    min-width: 0;
  }
  .nh-act-field-label {
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--nh-text-muted);
    min-width: 2.9rem;
  }
  .nh-act-target > .nh-select {
    flex: 1 1 12rem;
    max-width: 24rem;
  }
  .nh-act-body {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
    padding-left: 2.1rem;
    min-width: 0;
  }
  .nh-set-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
    min-width: 0;
  }
  .nh-set-row > .nh-select:first-child {
    flex: 1 1 12rem;
  }
  .nh-act > .nh-set-row > .nh-select {
    flex: 1 1 14rem;
    max-width: 24rem;
  }
  .nh-act-opts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.45rem;
    padding-top: 0.25rem;
  }
  .nh-action-details {
    border-top: var(--nh-border-w) solid var(--nh-border);
    padding-top: 0.35rem;
  }
  .nh-action-details summary {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    cursor: pointer;
    font-size: 0.78rem;
    font-weight: 600;
    color: var(--nh-text-muted);
  }
  .nh-action-details summary .nh-ic {
    width: 0.85rem;
    height: 0.85rem;
  }
  .nh-arrow {
    color: var(--nh-text-muted);
  }
  .nh-reorder {
    display: inline-flex;
    margin-left: auto;
  }
  .nh-add-row {
    margin-top: 0.1rem;
  }
  .nh-warn-list {
    list-style: none;
    margin: 0;
    padding: 0.6rem var(--nh-space);
    border-top: var(--nh-border-w) solid var(--nh-border);
    background: var(--nh-warn-soft);
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    font-size: 0.82rem;
    border-radius: 0 0 var(--nh-radius-l) var(--nh-radius-l);
  }
  .nh-warn-list li {
    display: flex;
    gap: 0.4rem;
    align-items: flex-start;
    line-height: 1.4;
  }
  .nh-warn-list .nh-ic {
    color: var(--nh-warn);
    margin-top: 0.1rem;
    width: 0.95rem;
    height: 0.95rem;
  }
  @media (max-width: 700px) {
    .nh-flow {
      padding: 0.75rem;
    }
    .nh-sentence-row > .nh-select,
    .nh-sentence-row > .nh-op-select,
    .nh-src,
    .nh-offset,
    .nh-act-target > .nh-select,
    .nh-act-head > .nh-select,
    .nh-set-row > .nh-select:first-child {
      flex: 1 1 100%;
      max-width: none;
      width: 100%;
    }
    .nh-offset {
      flex-wrap: wrap;
    }
    .nh-offset .nh-input {
      flex: 1 1 auto;
      width: auto;
    }
    .nh-act-body {
      padding-left: 0;
    }
    .nh-trig-head {
      padding: 0.55rem 0.75rem;
    }
    .nh-trig-tools {
      justify-content: flex-end;
    }
    .nh-act-field-label {
      flex: 1 1 100%;
    }
  }
</style>
