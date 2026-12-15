<script setup lang="ts">
  /* Bounded run history for one automation (spec 071): snapshot, live appends and clear. */
  import { nextTick, ref } from 'vue';
  import { Automation } from '@/types/automation.type';
  import { automationOriginLabel, formatAutomationRunTime } from '@/domain/automation-history';
  import { useAutomationHistory } from '@/composables/useAutomationHistory';
  import UiDialog from '@/components/ui/UiDialog.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiChip from '@/components/ui/UiChip.vue';

  const props = defineProps<{ automation: Automation }>();
  const emit = defineEmits<{ (e: 'close'): void }>();

  const { records, loaded, error, load, clear } = useAutomationHistory(() => props.automation.id);
  const confirming = ref(false);
  const confirmButton = ref<{ $el?: HTMLElement } | null>(null);
  const closeButton = ref<{ $el?: HTMLElement } | null>(null);

  /** Move focus to the destructive confirmation so keyboard users do not lose it. */
  async function startClear() {
    confirming.value = true;
    await nextTick();
    confirmButton.value?.$el?.focus();
  }

  function clearNow() {
    clear();
    confirming.value = false;
  }

  /** Return focus to Close after the confirmation controls disappear. */
  async function cancelClear() {
    confirming.value = false;
    await nextTick();
    closeButton.value?.$el?.focus();
  }

  async function clearNowAndFocus() {
    clearNow();
    await nextTick();
    closeButton.value?.$el?.focus();
  }
</script>

<template>
  <UiDialog :open="true" :title="`Run history — ${automation.friendlyname}`" @close="emit('close')">
    <p class="nh-history-title">{{ automation.friendlyname }}</p>
    <template v-if="!loaded">
      <p v-if="error" class="nh-help is-err" role="alert">{{ error }}</p>
      <p v-else class="nh-help">Loading history…</p>
      <UiButton v-if="error" @click="load">Retry</UiButton>
    </template>
    <template v-else>
      <p v-if="error" class="nh-help is-err" role="alert">{{ error }}</p>
      <p v-if="!records.length" class="nh-help">
        No runs recorded yet. History is saved on the hub and kept across restarts.
      </p>
      <ul v-else class="nh-history">
        <li v-for="run in records" :key="run.id" class="nh-history-row">
          <span class="nh-history-main">
            <b>{{ run.triggerName || 'Trigger' }}</b>
            <small>{{ automationOriginLabel(run.origin) }} · {{ formatAutomationRunTime(run.at) }}</small>
            <small v-if="run.error" class="nh-history-error">{{ run.error }}</small>
          </span>
          <UiChip :tone="run.outcome === 'success' ? 'ok' : 'danger'" :icon="run.outcome === 'success' ? 'check' : 'error'">
            {{ run.outcome === 'success' ? 'Completed' : 'Failed' }}
          </UiChip>
        </li>
      </ul>
      <p v-if="records.length" class="nh-help nh-history-note">Saved on the hub · newest 100 runs per automation.</p>
    </template>
    <template #footer>
      <template v-if="confirming">
        <span class="nh-help" role="alert">Clear all run records? The automation stays enabled.</span>
        <UiButton variant="ghost" @click="cancelClear">Cancel</UiButton>
        <UiButton ref="confirmButton" variant="danger" @click="clearNowAndFocus">Clear history</UiButton>
      </template>
      <template v-else>
        <UiButton variant="ghost" icon="delete" :disabled="!records.length" @click="startClear">Clear history</UiButton>
        <UiButton ref="closeButton" @click="emit('close')">Close</UiButton>
      </template>
    </template>
  </UiDialog>
</template>

<style scoped>
  .nh-history-title {
    margin: 0;
    font-weight: 600;
  }
  .nh-history {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
  }
  .nh-history-row {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 0.75rem;
    padding: 0.55rem 0.65rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
  }
  .nh-history-main {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .nh-history-main small {
    color: var(--nh-text-muted);
  }
  .nh-history-error {
    overflow-wrap: anywhere;
  }
  .nh-history-note {
    margin: 0.6rem 0 0;
  }
</style>
