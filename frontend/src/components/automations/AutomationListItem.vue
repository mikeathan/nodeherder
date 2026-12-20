<script setup lang="ts">
  /* Roomy flow-lane presentation for one automation (spec 132 List view). */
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
  <li
    class="nh-auto nh-auto--list"
    :class="{ 'is-off': !row.automation.enabled && !row.unready, 'is-unready': row.unready }"
    :data-automation="row.automation.id">
    <div class="nh-auto-list-id">
      <RouterLink :to="{ name: RouteName.Editor, params: { id: row.automation.id } }" class="nh-auto-main">
        <span class="nh-auto-ic"><UiIcon :path="row.icon" /></span>
        <b class="nh-auto-name">{{ row.automation.friendlyname }}</b>
      </RouterLink>
      <AutomationMeta class="nh-auto-list-meta" :row="row" @history="emit('history')" />
    </div>

    <div class="nh-auto-flow">
      <div class="nh-auto-flow-step is-when">
        <span class="nh-auto-flow-k">WHEN</span>
        <span class="nh-auto-flow-v">{{ row.when }}</span>
      </div>
      <template v-if="row.then">
        <span class="nh-auto-flow-arrow" aria-hidden="true"><UiIcon name="arrowRight" /></span>
        <div class="nh-auto-flow-step is-then">
          <span class="nh-auto-flow-k">THEN</span>
          <span class="nh-auto-flow-v">{{ row.then }}</span>
        </div>
      </template>
    </div>

    <p v-if="row.unready && row.issue" class="nh-auto-issue">
      <UiIcon name="warn" />
      <span>{{ row.issue }}</span>
    </p>

    <div class="nh-auto-list-controls">
      <AutomationEnable v-if="!row.unready" :enabled="row.automation.enabled" :name="row.automation.friendlyname" @toggle="emit('toggle', $event)" />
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
  .nh-auto--list {
    position: relative;
    display: grid;
    grid-template-columns: minmax(11rem, 0.85fr) minmax(0, 1.75fr) auto;
    grid-template-areas:
      'id flow controls'
      'issue issue issue';
    align-items: center;
    column-gap: 1.1rem;
    row-gap: 0.65rem;
    min-width: 0;
    padding: 0.85rem 1rem 0.85rem 1.2rem;
    background: var(--nh-surface);
    border: var(--nh-border-w) solid transparent;
    border-radius: var(--nh-radius-l);
    box-shadow: var(--nh-shadow-1);
    transition:
      border-color var(--nh-motion),
      box-shadow var(--nh-motion),
      background var(--nh-motion);
  }
  [data-mode='dark'] .nh-auto--list {
    border-color: var(--nh-border);
  }
  .nh-auto--list::before {
    content: '';
    position: absolute;
    left: 0;
    top: 0.9rem;
    bottom: 0.9rem;
    width: 3px;
    border-radius: 0 99px 99px 0;
    background: var(--nh-accent);
    transition:
      top var(--nh-motion),
      bottom var(--nh-motion),
      background var(--nh-motion);
  }
  .nh-auto--list.is-off::before {
    background: var(--nh-border-strong);
  }
  .nh-auto--list.is-unready::before {
    background: var(--nh-danger);
  }
  .nh-auto--list:hover {
    border-color: var(--nh-border-strong);
    box-shadow:
      var(--nh-shadow-1),
      0 8px 22px color-mix(in srgb, var(--nh-text) 8%, transparent);
  }
  .nh-auto--list:hover::before {
    top: 0.55rem;
    bottom: 0.55rem;
  }
  .nh-auto-list-id {
    grid-area: id;
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    min-width: 0;
  }
  .nh-auto-main {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    min-width: 0;
    text-decoration: none;
    border-radius: var(--nh-radius-m);
  }
  .nh-auto-main:hover .nh-auto-name {
    color: var(--nh-accent);
  }
  .nh-auto-ic {
    display: grid;
    place-items: center;
    width: 2.55rem;
    height: 2.55rem;
    flex: none;
    border: var(--nh-border-w) solid color-mix(in srgb, var(--nh-accent) 22%, var(--nh-border));
    border-radius: var(--nh-radius-m);
    background: linear-gradient(
      145deg,
      color-mix(in srgb, var(--nh-accent) 22%, var(--nh-surface-2)),
      color-mix(in srgb, var(--nh-accent) 7%, var(--nh-surface))
    );
    color: var(--nh-accent);
    box-shadow: inset 0 1px 0 color-mix(in srgb, var(--nh-accent-contrast) 18%, transparent);
  }
  .nh-auto-ic .nh-ic {
    width: 1.25rem;
    height: 1.25rem;
  }
  .nh-auto--list.is-off .nh-auto-ic {
    border-color: var(--nh-border);
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    box-shadow: none;
  }
  .nh-auto--list.is-unready .nh-auto-ic {
    border-color: color-mix(in srgb, var(--nh-danger) 28%, var(--nh-border));
    background: var(--nh-danger-soft);
    color: var(--nh-danger-strong);
  }
  .nh-auto-name {
    min-width: 0;
    font-size: 0.98rem;
    font-weight: 650;
    line-height: 1.3;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .nh-auto-list-meta {
    flex: none;
    padding-left: calc(2.55rem + 0.75rem);
  }
  .nh-auto-flow {
    grid-area: flow;
    display: flex;
    align-items: stretch;
    gap: 0.45rem;
    min-width: 0;
  }
  .nh-auto-flow-step {
    display: flex;
    flex: 1 1 0;
    flex-direction: column;
    gap: 0.2rem;
    min-width: 0;
    padding: 0.48rem 0.65rem 0.52rem;
    border: var(--nh-border-w) solid color-mix(in srgb, var(--nh-border) 78%, transparent);
    border-radius: var(--nh-radius-m);
    background: color-mix(in srgb, var(--nh-surface-2) 72%, transparent);
  }
  .nh-auto-flow-step.is-when {
    border-color: color-mix(in srgb, var(--nh-accent) 24%, var(--nh-border));
    background: color-mix(in srgb, var(--nh-accent-soft) 48%, var(--nh-surface-2));
  }
  .nh-auto-flow-k {
    font-size: 0.6rem;
    font-weight: 700;
    letter-spacing: 0.1em;
    line-height: 1.1;
    color: var(--nh-text-muted);
  }
  .nh-auto-flow-step.is-when .nh-auto-flow-k {
    color: var(--nh-accent-strong);
  }
  .nh-auto-flow-v {
    font-size: 0.82rem;
    line-height: 1.4;
    color: color-mix(in srgb, var(--nh-text) 90%, var(--nh-text-muted));
    overflow-wrap: anywhere;
  }
  .nh-auto-flow-arrow {
    align-self: center;
    display: grid;
    place-items: center;
    flex: none;
    width: 1.55rem;
    height: 1.55rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: 99px;
    background: var(--nh-surface);
    color: var(--nh-text-muted);
    box-shadow: 0 1px 2px color-mix(in srgb, var(--nh-text) 8%, transparent);
  }
  .nh-auto-flow-arrow .nh-ic {
    width: 0.95rem;
    height: 0.95rem;
  }
  .nh-auto-issue {
    grid-area: issue;
    display: flex;
    align-items: flex-start;
    gap: 0.4rem;
    margin: 0;
    padding: 0.45rem 0.6rem;
    border-radius: var(--nh-radius-s);
    background: var(--nh-danger-soft);
    color: var(--nh-danger-strong);
    font-size: 0.78rem;
    line-height: 1.35;
    overflow-wrap: anywhere;
  }
  .nh-auto-issue .nh-ic {
    flex: none;
    width: 1rem;
    height: 1rem;
    margin-top: 0.04rem;
  }
  .nh-auto-list-controls {
    grid-area: controls;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 0.55rem 0.75rem;
    min-width: 0;
  }
  @container nh-automations (max-width: 58rem) {
    .nh-auto--list {
      grid-template-columns: minmax(0, 1fr) auto;
      grid-template-areas:
        'id controls'
        'flow flow'
        'issue issue';
    }
  }
  @container nh-automations (max-width: 34rem) {
    .nh-auto--list {
      grid-template-columns: minmax(0, 1fr);
      grid-template-areas:
        'id'
        'flow'
        'controls'
        'issue';
      padding: 0.85rem 0.85rem 0.85rem 1.05rem;
    }
    .nh-auto-list-meta {
      padding-left: 0;
    }
    .nh-auto-list-controls {
      justify-content: flex-start;
    }
  }
  @container nh-automations (max-width: 24rem) {
    .nh-auto-flow {
      flex-direction: column;
      gap: 0.3rem;
    }
    .nh-auto-flow-arrow {
      transform: rotate(90deg);
    }
  }
</style>
