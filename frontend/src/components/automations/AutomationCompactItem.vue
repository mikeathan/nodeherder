<script setup lang="ts">
  /* Dense scan-row presentation for one automation (spec 132 Compact view). */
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
    class="nh-auto nh-auto--compact"
    :class="{ 'is-off': !row.automation.enabled && !row.unready, 'is-unready': row.unready }"
    :data-automation="row.automation.id">
    <RouterLink :to="{ name: RouteName.Editor, params: { id: row.automation.id } }" class="nh-auto-main">
      <span class="nh-auto-ic"><UiIcon :path="row.icon" /></span>
      <b class="nh-auto-name">{{ row.automation.friendlyname }}</b>
    </RouterLink>

    <div class="nh-auto-compact-controls">
      <AutomationEnable v-if="!row.unready" :enabled="row.automation.enabled" :name="row.automation.friendlyname" @toggle="emit('toggle', $event)" />
      <AutomationActions
        :row="row"
        @run="emit('run', $event)"
        @history="emit('history')"
        @export="emit('export')"
        @copy="emit('copy')"
        @delete="emit('delete')" />
    </div>

    <div class="nh-auto-compact-detail">
      <div class="nh-auto-flow">
        <span class="nh-auto-compact-step is-when">
          <span class="nh-auto-compact-tag is-when">WHEN</span>
          <span class="nh-auto-flow-v">{{ row.when }}</span>
        </span>
        <template v-if="row.then">
          <UiIcon name="chevronRight" class="nh-auto-compact-arrow" />
          <span class="nh-auto-compact-step is-then">
            <span class="nh-auto-compact-tag is-then">THEN</span>
            <span class="nh-auto-flow-v">{{ row.then }}</span>
          </span>
        </template>
      </div>
      <AutomationMeta class="nh-auto-compact-meta" :row="row" @history="emit('history')" />
    </div>

    <p v-if="row.unready && row.issue" class="nh-auto-compact-issue">
      <UiIcon name="warn" />
      <span>{{ row.issue }}</span>
    </p>
  </li>
</template>

<style scoped>
  .nh-auto--compact {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    grid-template-areas:
      'main controls'
      'detail detail'
      'issue issue';
    align-items: center;
    column-gap: 0.75rem;
    row-gap: 0.3rem;
    min-width: 0;
    padding: 0.62rem 0.9rem 0.62rem 1rem;
    border-bottom: var(--nh-border-w) solid var(--nh-border);
    transition: background var(--nh-motion);
  }
  .nh-auto--compact:first-child {
    border-top-left-radius: calc(var(--nh-radius-l) - var(--nh-border-w));
    border-top-right-radius: calc(var(--nh-radius-l) - var(--nh-border-w));
  }
  .nh-auto--compact:last-child {
    border-bottom: 0;
    border-bottom-left-radius: calc(var(--nh-radius-l) - var(--nh-border-w));
    border-bottom-right-radius: calc(var(--nh-radius-l) - var(--nh-border-w));
  }
  .nh-auto--compact::before {
    content: '';
    position: absolute;
    left: 0;
    top: 0.5rem;
    bottom: 0.5rem;
    width: 3px;
    border-radius: 0 99px 99px 0;
    background: var(--nh-accent);
    opacity: 0;
    transition: opacity var(--nh-motion);
  }
  .nh-auto--compact.is-off::before {
    background: var(--nh-border-strong);
  }
  .nh-auto--compact.is-unready::before {
    background: var(--nh-danger);
  }
  .nh-auto--compact:hover,
  .nh-auto--compact:focus-within {
    background: color-mix(in srgb, var(--nh-surface-2) 62%, transparent);
  }
  .nh-auto--compact:hover::before,
  .nh-auto--compact:focus-within::before {
    opacity: 1;
  }
  .nh-auto-main {
    grid-area: main;
    display: flex;
    align-items: center;
    gap: 0.65rem;
    min-width: 0;
    text-decoration: none;
    border-radius: var(--nh-radius-s);
  }
  .nh-auto-main:hover .nh-auto-name {
    color: var(--nh-accent);
  }
  .nh-auto-ic {
    display: grid;
    place-items: center;
    flex: none;
    width: 2.05rem;
    height: 2.05rem;
    border: var(--nh-border-w) solid color-mix(in srgb, var(--nh-accent) 20%, var(--nh-border));
    border-radius: var(--nh-radius-s);
    background: var(--nh-accent-soft);
    color: var(--nh-accent);
  }
  .nh-auto-ic .nh-ic {
    width: 1.1rem;
    height: 1.1rem;
  }
  .nh-auto--compact.is-off .nh-auto-ic {
    border-color: var(--nh-border);
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
  }
  .nh-auto--compact.is-unready .nh-auto-ic {
    border-color: color-mix(in srgb, var(--nh-danger) 28%, var(--nh-border));
    background: var(--nh-danger-soft);
    color: var(--nh-danger-strong);
  }
  .nh-auto-name {
    min-width: 0;
    font-size: 0.9rem;
    font-weight: 600;
    line-height: 1.3;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .nh-auto-compact-controls {
    grid-area: controls;
    display: flex;
    align-items: center;
    gap: 0.55rem 0.65rem;
    flex: none;
  }
  .nh-auto-compact-detail {
    grid-area: detail;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.3rem 1rem;
    min-width: 0;
    padding-left: calc(2.05rem + 0.65rem);
  }
  .nh-auto-flow {
    display: flex;
    flex: 0 1 auto;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25rem 0.45rem;
    min-width: 0;
    max-width: 100%;
  }
  .nh-auto-compact-step {
    display: inline-flex;
    align-items: flex-start;
    gap: 0.35rem;
    min-width: 0;
    max-width: 100%;
  }
  .nh-auto-compact-tag {
    display: inline-flex;
    align-items: center;
    padding: 0.13rem 0.4rem;
    border-radius: 99px;
    font-size: 0.58rem;
    font-weight: 700;
    letter-spacing: 0.085em;
    line-height: 1.3;
    color: var(--nh-text-muted);
    background: var(--nh-surface-2);
    white-space: nowrap;
  }
  .nh-auto-compact-tag.is-when {
    color: var(--nh-accent-strong);
    background: var(--nh-accent-soft);
  }
  .nh-auto-flow-v {
    min-width: 0;
    font-size: 0.78rem;
    line-height: 1.35;
    color: color-mix(in srgb, var(--nh-text) 88%, var(--nh-text-muted));
    overflow-wrap: anywhere;
  }
  .nh-auto-compact-arrow {
    flex: none;
    align-self: center;
    width: 0.85rem;
    height: 0.85rem;
    color: var(--nh-text-muted);
  }
  .nh-auto-compact-detail .nh-auto-meta {
    flex: 0 1 auto;
  }
  .nh-auto-compact-issue {
    grid-area: issue;
    display: flex;
    align-items: flex-start;
    gap: 0.35rem;
    margin: 0;
    padding-left: calc(2.05rem + 0.65rem);
    color: var(--nh-danger-strong);
    font-size: 0.76rem;
    line-height: 1.35;
    overflow-wrap: anywhere;
  }
  .nh-auto-compact-issue .nh-ic {
    flex: none;
    width: 0.95rem;
    height: 0.95rem;
    margin-top: 0.03rem;
  }
  @container nh-automations (max-width: 30rem) {
    .nh-auto--compact {
      grid-template-columns: minmax(0, 1fr);
      grid-template-areas:
        'main'
        'detail'
        'controls'
        'issue';
      row-gap: 0.45rem;
      padding-top: 0.7rem;
      padding-bottom: 0.7rem;
    }
    .nh-auto-compact-detail {
      flex-direction: column;
      align-items: stretch;
      gap: 0.42rem;
      padding-left: 0;
    }
    .nh-auto-flow {
      flex: 1 1 100%;
      flex-direction: column;
      align-items: stretch;
      gap: 0.32rem;
    }
    .nh-auto-compact-arrow {
      align-self: flex-start;
      margin-left: 0.55rem;
      transform: rotate(90deg);
    }
    .nh-auto-compact-controls {
      justify-content: space-between;
      flex-wrap: wrap;
      gap: 0.4rem 0.65rem;
      padding-top: 0.1rem;
    }
    .nh-auto-compact-issue {
      padding-left: 0;
    }
  }
</style>
