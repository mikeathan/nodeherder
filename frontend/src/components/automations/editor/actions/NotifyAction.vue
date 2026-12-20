<script setup lang="ts">
  /*
   * "Send notification" action (spec 105, spec 131): user-authored title/message sent to
   * the hub's configured channel. Integration placeholders resolve fresh values at send time;
   * no target device exists and helper failures stay inline.
   */
  import { computed, nextTick, ref } from 'vue';
  import { AutomationNotifyAction } from '@/types/automation.type';
  import { Device } from '@/types/device';
  import { Issue } from '@/domain/automation';
  import {
    findIntegrationInstance,
    findIntegrationSignal,
    integrationPlaceholder,
  } from '@/domain/integration-signals';
  import { useIntegrationSignalsContext } from '@/composables/useIntegrationSignals';
  import UiField from '@/components/ui/UiField.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import type { SelectOption } from '@/types/select.type';
  import IssueText from '../IssueText.vue';

  // target/automationDevice are part of the shared action-editor contract
  // (ActionCard passes them to every strategy) but unused here: notify
  // actions deliberately have no device.
  const props = defineProps<{ target: Device | undefined; automationDevice: Device | undefined; path: string; issues: Issue[] }>();
  const action = defineModel<AutomationNotifyAction>({ required: true });

  const { catalog, loaded, loading, error: catalogError } = useIntegrationSignalsContext();
  const titleInput = ref<HTMLInputElement | null>(null);
  const messageInput = ref<HTMLTextAreaElement | null>(null);
  const tokenInstance = ref('');
  const tokenSignal = ref('');

  const instanceOptions = computed<SelectOption[]>(() =>
    (catalog.value?.instances ?? []).map((instance) => ({ value: instance.id, label: instance.name }))
  );
  const selectedInstance = computed(() => findIntegrationInstance(catalog.value, tokenInstance.value));
  const signalOptions = computed<SelectOption[]>(() =>
    (selectedInstance.value?.signals ?? []).map((signal) => ({ value: signal.id, label: signal.label }))
  );
  const selectedSignal = computed(() => findIntegrationSignal(selectedInstance.value, tokenSignal.value));
  const canInsert = computed(() => Boolean(tokenInstance.value && selectedSignal.value));

  const priorityOptions = [
    { value: '0', label: 'Default (unset)' },
    { value: '1', label: 'Low-key (min)' },
    { value: '2', label: 'Quiet (low)' },
    { value: '3', label: 'Normal' },
    { value: '4', label: 'Attention (high)' },
    { value: '5', label: 'Urgent (max)' },
  ];

  function fieldError(field: 'title' | 'message'): string | null {
    return props.issues.find((issue) => issue.path === `${props.path}.${field}`)?.message ?? null;
  }

  function setTokenInstance(value: unknown): void {
    tokenInstance.value = String(value ?? '');
    tokenSignal.value = '';
  }

  /** Inserts the selected placeholder at the cursor (or appends) with clean word spacing. */
  async function insertToken(field: 'title' | 'message'): Promise<void> {
    if (!canInsert.value) return;
    const token = integrationPlaceholder(tokenInstance.value, tokenSignal.value);
    const element = field === 'title' ? titleInput.value : messageInput.value;
    const current = field === 'title' ? action.value.title : action.value.message;
    const cursor = element?.selectionStart ?? null;
    const position = cursor === null ? current.length : Math.max(0, Math.min(cursor, current.length));
    const before = current.slice(0, position);
    const after = current.slice(position);
    const spacerBefore = before && !/\s$/.test(before) ? ' ' : '';
    const spacerAfter = after && !/^\s/.test(after) ? ' ' : '';
    const inserted = `${spacerBefore}${token}${spacerAfter}`;
    const next = `${before}${inserted}${after}`;
    if (field === 'title') action.value.title = next;
    else action.value.message = next;
    const caret = before.length + spacerBefore.length + token.length;
    await nextTick();
    const updated = field === 'title' ? titleInput.value : messageInput.value;
    updated?.focus();
    updated?.setSelectionRange(caret, caret);
  }
</script>

<template>
  <div class="nh-act-body">
    <UiField label="Notification title (optional)" :for="`${path}-title`" :error="fieldError('title')">
      <input
        :id="`${path}-title`"
        ref="titleInput"
        v-model="action.title"
        class="nh-input"
        type="text"
        autocomplete="off"
        spellcheck="false"
        placeholder="NodeHerder automation"
        :aria-invalid="issues.some((i) => i.path === `${path}.title`) || undefined" />
    </UiField>
    <IssueText :issues="issues" :path="`${path}.title`" />
    <UiField label="Message" :for="`${path}-message`" help="Sent to the hub's notification channel (Settings → Notifications)." :error="fieldError('message')">
      <textarea
        :id="`${path}-message`"
        ref="messageInput"
        v-model="action.message"
        class="nh-input"
        rows="2"
        spellcheck="false"
        :aria-invalid="issues.some((i) => i.path === `${path}.message`) || undefined"></textarea>
    </UiField>
    <IssueText :issues="issues" :path="`${path}.message`" />
    <div class="nh-notify-integration">
      <span class="nh-notify-integration-title"><UiIcon name="integration" />Insert integration value</span>
      <div class="nh-set-row">
        <UiSelect
          :model-value="tokenInstance"
          :options="instanceOptions"
          label="Notification integration"
          placeholder="Choose an integration"
          :disabled="!loaded || !instanceOptions.length"
          @update:model-value="setTokenInstance" />
        <UiSelect
          :model-value="tokenSignal"
          :options="signalOptions"
          label="Notification signal"
          placeholder="Choose a signal"
          :disabled="!tokenInstance"
          @update:model-value="tokenSignal = String($event ?? '')" />
        <UiButton size="sm" icon="add" :disabled="!canInsert || !loaded" @click="insertToken('title')">Insert in title</UiButton>
        <UiButton size="sm" icon="add" :disabled="!canInsert || !loaded" @click="insertToken('message')">Insert in message</UiButton>
      </div>
      <p v-if="catalogError" class="nh-help is-err" role="status">{{ catalogError }}</p>
      <p v-else-if="loading && !loaded" class="nh-help">Loading integration values…</p>
      <p v-else-if="loaded && !instanceOptions.length" class="nh-help">
        No integrations are configured yet. <RouterLink to="/integrations">Add one in Integrations</RouterLink> to include live values.
      </p>
      <p v-else class="nh-help">
        The hub fills this in at send time with the fresh value and unit. Missing or stale values fail the notification instead of sending a placeholder.
      </p>
    </div>
    <div class="nh-set-row">
      <UiSelect
        :model-value="String(action.priority ?? 3)"
        :options="priorityOptions"
        label="Priority"
        :invalid="issues.some((i) => i.path === `${path}.priority`)"
        @update:model-value="action.priority = Number($event)" />
    </div>
    <IssueText :issues="issues" :path="`${path}.priority`" />
  </div>
</template>

<style scoped>
  .nh-notify-integration {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    padding: 0.55rem 0.65rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: color-mix(in srgb, var(--nh-accent-soft) 45%, var(--nh-surface));
    min-width: 0;
  }
  .nh-notify-integration-title {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    font-size: 0.78rem;
    font-weight: 650;
    color: var(--nh-accent-strong);
  }
  .nh-notify-integration-title .nh-ic {
    width: 0.95rem;
    height: 0.95rem;
  }
  .nh-notify-integration .nh-help {
    margin: 0;
    font-size: 0.78rem;
    line-height: 1.4;
  }
  .nh-notify-integration .nh-help.is-err {
    color: var(--nh-danger-strong);
  }
  .nh-notify-integration .nh-set-row > .nh-select {
    flex: 1 1 9rem;
    min-width: 0;
  }
  @media (max-width: 640px) {
    .nh-notify-integration .nh-set-row > .nh-select,
    .nh-notify-integration .nh-set-row :deep(.nh-btn) {
      flex: 1 1 100%;
    }
  }
</style>
