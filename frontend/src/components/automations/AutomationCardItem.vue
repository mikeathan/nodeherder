<script setup lang="ts">
  /* Compact card presentation for one automation (spec 122 / spec 132 Cards view). */
  import type { AutomationRow } from './automation-row';
  import { RouteName } from '@/types/router';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import AutomationEnable from './AutomationEnable.vue';
  import AutomationMeta from './AutomationMeta.vue';
  import AutomationActions from './AutomationActions.vue';

  defineProps<{ row: AutomationRow }>();
  const emit = defineEmits<{
    (e: 'toggle', enabled: boolean): void;
    (e: 'run', triggerName: string): void;
    (e: 'history'): void;
    (e: 'export'): void;
    (e: 'copy'): void;
    (e: 'delete'): void;
  }>();
</script>

<template>
  <li class="nh-auto nh-auto--cards" :data-automation="row.automation.id">
    <div class="nh-auto-body">
      <div class="nh-auto-head">
        <RouterLink :to="{ name: RouteName.Editor, params: { id: row.automation.id } }" class="nh-auto-main">
          <span class="nh-auto-ic"><UiIcon :path="row.icon" /></span>
          <b class="nh-auto-name">{{ row.automation.friendlyname }}</b>
        </RouterLink>
        <AutomationEnable v-if="!row.unready" :enabled="row.automation.enabled" :name="row.automation.friendlyname" @toggle="emit('toggle', $event)" />
      </div>
      <div class="nh-auto-flow">
        <div class="nh-auto-flow-row">
          <span class="nh-auto-flow-k">WHEN</span>
          <span class="nh-auto-flow-v">{{ row.when }}</span>
        </div>
        <div v-if="row.then" class="nh-auto-flow-row">
          <span class="nh-auto-flow-k">THEN</span>
          <span class="nh-auto-flow-v">{{ row.then }}</span>
        </div>
      </div>
      <p v-if="row.unready && row.issue" class="nh-auto-issue">{{ row.issue }}</p>
    </div>
    <div class="nh-auto-side">
      <AutomationMeta :row="row" @history="emit('history')" />
      <AutomationActions
        :row="row"
        @run="emit('run', $event)"
        @history="emit('history')"
        @export="emit('export')"
        @copy="emit('copy')"
        @delete="emit('delete')" />
    </div>
  </li>
</template>

<style scoped>
  .nh-auto {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    min-width: 0;
    padding: 0.9rem 0.95rem 0.7rem;
    background: var(--nh-surface);
    border: var(--nh-border-w) solid transparent;
    border-radius: var(--nh-radius-l);
    box-shadow: var(--nh-shadow-1);
    transition:
      border-color var(--nh-motion),
      box-shadow var(--nh-motion);
  }
  [data-mode='dark'] .nh-auto {
    border-color: var(--nh-border);
  }
  .nh-auto:hover {
    border-color: var(--nh-border-strong);
  }
  .nh-auto-body {
    display: flex;
    flex-direction: column;
    gap: 0.65rem;
    min-width: 0;
  }
  .nh-auto-head {
    display: flex;
    align-items: center;
    gap: 0.7rem;
    min-width: 0;
  }
  .nh-auto-main {
    display: flex;
    flex: 1;
    align-items: center;
    gap: 0.7rem;
    min-width: 0;
    text-decoration: none;
  }
  .nh-auto-main:hover .nh-auto-name {
    color: var(--nh-accent);
  }
  .nh-auto-ic {
    display: grid;
    place-items: center;
    width: 2.35rem;
    height: 2.35rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-accent-soft);
    color: var(--nh-accent);
    flex: none;
  }
  .nh-auto-name {
    font-size: 0.96rem;
    font-weight: 600;
    line-height: 1.3;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .nh-auto-flow {
    display: flex;
    flex-direction: column;
    gap: 0.38rem;
    padding: 0.65rem 0.75rem;
    border: var(--nh-border-w) solid color-mix(in srgb, var(--nh-border) 70%, transparent);
    border-radius: var(--nh-radius-m);
    background: color-mix(in srgb, var(--nh-surface-2) 60%, transparent);
  }
  .nh-auto-flow-row {
    display: grid;
    grid-template-columns: 2.6rem minmax(0, 1fr);
    gap: 0.5rem;
    align-items: baseline;
    font-size: 0.8rem;
    line-height: 1.35;
  }
  .nh-auto-flow-k {
    font-size: 0.62rem;
    font-weight: 700;
    letter-spacing: 0.085em;
    color: var(--nh-text-muted);
  }
  .nh-auto-flow-v {
    min-width: 0;
    color: color-mix(in srgb, var(--nh-text) 85%, var(--nh-text-muted));
    overflow-wrap: anywhere;
  }
  .nh-auto-issue {
    margin: 0;
    color: var(--nh-danger-strong);
    font-size: 0.8rem;
    line-height: 1.35;
    overflow-wrap: anywhere;
  }
  .nh-auto-side {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
    margin-top: auto;
    min-height: 2rem;
  }
</style>
