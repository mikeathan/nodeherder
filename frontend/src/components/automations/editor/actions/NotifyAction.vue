<script setup lang="ts">
  /*
   * "Send notification" action (spec 105): user-authored title/message sent to
   * the hub's configured channel. There is no target device; the hub rejects
   * runs loudly when notifications are not configured.
   */
  import { AutomationNotifyAction } from '@/types/automation.type';
  import { Device } from '@/types/device';
  import { Issue } from '@/domain/automation';
  import UiField from '@/components/ui/UiField.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';
  import IssueText from '../IssueText.vue';

  // target/automationDevice are part of the shared action-editor contract
  // (ActionCard passes them to every strategy) but unused here: notify
  // actions deliberately have no device.
  defineProps<{ target: Device | undefined; automationDevice: Device | undefined; path: string; issues: Issue[] }>();
  const action = defineModel<AutomationNotifyAction>({ required: true });

  const priorityOptions = [
    { value: '0', label: 'Default (unset)' },
    { value: '1', label: 'Low-key (min)' },
    { value: '2', label: 'Quiet (low)' },
    { value: '3', label: 'Normal' },
    { value: '4', label: 'Attention (high)' },
    { value: '5', label: 'Urgent (max)' },
  ];
</script>

<template>
  <div class="nh-act-body">
    <UiField label="Notification title (optional)" :for="`${path}-title`" :error="issues.some((i) => i.path === `${path}.title`) ? 'Keep the title to 120 characters or fewer.' : null">
      <input
        :id="`${path}-title`"
        v-model="action.title"
        class="nh-input"
        type="text"
        autocomplete="off"
        spellcheck="false"
        placeholder="NodeHerder automation"
        :aria-invalid="issues.some((i) => i.path === `${path}.title`) || undefined" />
    </UiField>
    <IssueText :issues="issues" :path="`${path}.title`" />
    <UiField label="Message" :for="`${path}-message`" help="Sent to the hub's notification channel (Settings → Notifications)." :error="issues.some((i) => i.path === `${path}.message`) ? 'Write a message of up to 1000 characters.' : null">
      <textarea
        :id="`${path}-message`"
        v-model="action.message"
        class="nh-input"
        rows="2"
        spellcheck="false"
        :aria-invalid="issues.some((i) => i.path === `${path}.message`) || undefined"></textarea>
    </UiField>
    <IssueText :issues="issues" :path="`${path}.message`" />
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
