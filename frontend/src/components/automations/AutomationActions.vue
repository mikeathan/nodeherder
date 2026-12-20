<script setup lang="ts">
  /* Manual Run and overflow menu for one automation, shared by every list view. */
  import type { AutomationRow } from './automation-row';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';

  defineProps<{ row: AutomationRow }>();
  const emit = defineEmits<{
    (e: 'run', triggerName: string): void;
    (e: 'history'): void;
    (e: 'export'): void;
    (e: 'copy'): void;
    (e: 'delete'): void;
  }>();

  type MenuAction = 'history' | 'export' | 'copy' | 'delete';

  /** Close the disclosure before dispatching so the menu never floats over its result. */
  function choose(event: Event, action: MenuAction) {
    (event.currentTarget as HTMLElement).closest('details')?.removeAttribute('open');
    switch (action) {
      case 'history': emit('history'); break;
      case 'export': emit('export'); break;
      case 'copy': emit('copy'); break;
      case 'delete': emit('delete'); break;
    }
  }
</script>

<template>
  <div class="nh-auto-actions">
    <UiButton v-if="row.runnable" size="sm" icon="run" @click="emit('run', row.runnable.name)">Run</UiButton>
    <!-- Keep the Run column reserved so switches and menu buttons line up across rows. -->
    <span v-else class="nh-auto-run-slot" aria-hidden="true" />
    <details class="nh-auto-more">
      <summary class="nh-btn is-sm is-icon" :aria-label="`More actions for ${row.automation.friendlyname}`" title="More actions">
        <UiIcon name="more" />
      </summary>
      <div class="nh-auto-more-menu">
        <UiButton size="sm" variant="ghost" icon="history" :label="`History for ${row.automation.friendlyname}`" @click="choose($event, 'history')" />
        <UiButton size="sm" variant="ghost" icon="export" :label="`Export ${row.automation.friendlyname}`" @click="choose($event, 'export')" />
        <UiButton size="sm" variant="ghost" icon="copy" :label="`Copy ${row.automation.friendlyname} ID`" @click="choose($event, 'copy')" />
        <UiButton size="sm" variant="ghost" icon="delete" class="is-danger" :label="`Delete ${row.automation.friendlyname}`" @click="choose($event, 'delete')" />
      </div>
    </details>
  </div>
</template>

<style scoped>
  .nh-auto-actions {
    display: grid;
    grid-template-columns: 4.7rem auto;
    align-items: center;
    gap: 0.4rem;
    margin-left: auto;
    flex: none;
  }
  .nh-auto-run-slot {
    display: block;
  }
  .nh-auto-more {
    position: relative;
  }
  .nh-auto-more > summary {
    list-style: none;
  }
  .nh-auto-more > summary::-webkit-details-marker {
    display: none;
  }
  .nh-auto-more-menu {
    position: absolute;
    right: 0;
    top: calc(100% + 0.35rem);
    z-index: 40;
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    min-width: 10rem;
    padding: 0.4rem;
    background: var(--nh-surface);
    border: var(--nh-border-w) solid var(--nh-border-strong);
    border-radius: var(--nh-radius-m);
    box-shadow: var(--nh-shadow-2);
  }
  @media (pointer: coarse) {
    .nh-auto-actions :deep(.nh-btn.is-sm) {
      min-width: var(--nh-touch-h);
      min-height: var(--nh-touch-h);
    }
  }
</style>
