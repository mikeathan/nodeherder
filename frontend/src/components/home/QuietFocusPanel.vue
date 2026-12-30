<script setup lang="ts">
  /*
   * Group Focus: one group's readings only, on a panel-like page using the same Quiet card
   * typography and tokens as Home. Navigation state stays in the route query owned by Home.
   */
  import { computed } from 'vue';
  import { useRoute } from 'vue-router';
  import { RouteName } from '@/types/router';
  import { homeCardTitle } from '@/domain/home/cards';
  import type { HomeBlock } from '@/types/home';
  import type { HomeSourcePresentation } from '@/domain/home/cards';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import QuietSectionCards from './QuietSectionCards.vue';
  import { useQuietSectionStatus } from '@/composables/home/useQuietSectionStatus';
  import { useDeviceGroups } from '@/composables/useDeviceGroups';
  import { useHub } from '@/composables/useHub';
  import { quietFocusBlock } from '@/domain/home/focus';

  const props = defineProps<{
    block: HomeBlock;
    blocks: readonly HomeBlock[];
    sources: ReadonlyMap<string, HomeSourcePresentation>;
    sourceError?: string | null;
  }>();
  defineEmits<{ close: []; switch: [blockId: string]; edit: [block: HomeBlock] }>();

  const route = useRoute();
  const pageTitle = computed(() => props.block.name || homeCardTitle(props.block.cards[0], props.sources) || 'Home');
  const panelLink = computed(() => ({
    name: RouteName.Panel,
    query: { returnTo: route.fullPath, focus: props.block.id },
  }));
  const { layout: groupsLayout } = useDeviceGroups();
  const { devices } = useHub();
  /** Curated placements plus every measurement sensor of devices assigned to the group. */
  const focusedBlock = computed(() => quietFocusBlock(props.block, groupsLayout.value, devices.value));
  const countLabel = computed(() => `${focusedBlock.value.cards.length} ${focusedBlock.value.cards.length === 1 ? 'reading' : 'readings'}`);
  const status = useQuietSectionStatus(computed(() => [focusedBlock.value]));
  const badge = computed(() => status.value[0]?.badge ?? null);
</script>

<template>
  <div class="q-focus">
    <header class="q-focus-top">
      <div class="q-focus-left">
        <button type="button" class="nh-btn is-sm" @click="$emit('close')">
          <UiIcon name="chevronLeft" />All rooms
        </button>
        <span class="q-focus-tag"><UiIcon name="centre" />Group focus</span>
      </div>
      <nav class="q-switch" aria-label="Focus a group">
        <button
          v-for="option in blocks"
          :key="option.id"
          type="button"
          class="q-switch-tab"
          :class="{ 'is-active': option.id === block.id }"
          :aria-current="option.id === block.id ? 'page' : undefined"
          @click="option.id !== block.id && $emit('switch', option.id)">
          <UiIcon name="home" />{{ option.name || homeCardTitle(option.cards[0], sources) || 'Home' }}
        </button>
      </nav>
      <div class="q-focus-right">
        <RouterLink class="nh-btn is-sm" :to="panelLink">
          <UiIcon name="panel" />Panel mode
        </RouterLink>
      </div>
    </header>

    <div class="q-focus-head">
      <span class="q-focus-mark" aria-hidden="true"><UiIcon name="home" /></span>
      <div class="q-focus-title">
        <div class="q-focus-title-row">
          <h1>{{ pageTitle }}</h1>
          <span v-if="badge" class="q-badge" :class="`is-${badge.tone}`">
            <span class="q-badge-dot" aria-hidden="true"></span>{{ badge.label }}
          </span>
        </div>
        <p>{{ countLabel }} · only this group is shown</p>
      </div>
      <div class="q-focus-actions">
        <UiButton size="sm" icon="edit" @click="$emit('edit', block)">Edit group</UiButton>
      </div>
    </div>

    <p v-if="!focusedBlock.cards.length" class="q-focus-empty">
      No readings are placed in this group yet. Choose <b>Edit group</b> to add some.
    </p>
    <QuietSectionCards v-else :block="focusedBlock" :sources="sources" :source-error="sourceError" focus />
  </div>
</template>

<style scoped>
  .q-focus {
    display: flex;
    flex-direction: column;
    gap: 0.85rem;
    min-width: 0;
  }
  .q-focus-top {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
    align-items: center;
    gap: 0.75rem;
  }
  .q-focus-left { display: flex; align-items: center; gap: 0.65rem; min-width: 0; }
  .q-focus-tag {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    color: var(--nh-text-muted);
    font-size: 0.62rem;
    font-weight: 700;
    letter-spacing: 0.11em;
    text-transform: uppercase;
    white-space: nowrap;
  }
  .q-focus-tag :deep(.nh-ic) { width: 0.8rem; height: 0.8rem; }
  .q-switch {
    display: flex;
    align-items: center;
    gap: 0.15rem;
    padding: 0.18rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    box-shadow: var(--nh-shadow-1);
    overflow-x: auto;
    max-width: 100%;
  }
  .q-switch-tab {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    min-height: 1.9rem;
    padding: 0 0.6rem;
    border: 0;
    border-radius: var(--nh-radius-s);
    background: transparent;
    color: var(--nh-text-muted);
    font: 500 0.76rem/1 var(--nh-font-ui);
    white-space: nowrap;
    cursor: pointer;
  }
  .q-switch-tab :deep(.nh-ic) { width: 0.8rem; height: 0.8rem; }
  .q-switch-tab:hover { color: var(--nh-text); }
  .q-switch-tab.is-active {
    background: var(--nh-accent-soft);
    color: var(--nh-text);
    font-weight: 600;
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--nh-accent) 36%, transparent);
  }
  .q-switch-tab.is-active :deep(.nh-ic) { color: var(--nh-accent-strong); }
  .q-focus-right { display: flex; justify-content: flex-end; min-width: 0; }

  .q-focus-head { display: flex; align-items: center; gap: 0.65rem; min-width: 0; }
  .q-focus-mark {
    display: inline-grid;
    place-items: center;
    width: 2.3rem;
    height: 2.3rem;
    flex: none;
    border-radius: var(--nh-radius-m);
    background: var(--nh-accent-soft);
    color: var(--nh-accent-strong);
  }
  .q-focus-mark :deep(.nh-ic) { width: 1.2rem; height: 1.2rem; }
  .q-focus-title { min-width: 0; }

  .q-focus-title-row { display: flex; align-items: center; gap: 0.5rem; min-width: 0; }
  .q-badge {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    height: 1.3rem;
    padding: 0 0.5rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: 99px;
    background: var(--nh-surface);
    color: var(--nh-text-muted);
    font-size: 0.64rem;
    font-weight: 600;
    letter-spacing: 0.01em;
    white-space: nowrap;
  }
  .q-badge-dot { width: 0.3rem; height: 0.3rem; border-radius: 50%; background: currentColor; flex: none; }
  .q-badge.is-ok .q-badge-dot { background: var(--nh-ok); }
  .q-badge.is-warn {
    border-color: color-mix(in srgb, var(--nh-warn) 32%, var(--nh-border));
    background: var(--nh-warn-soft);
    color: color-mix(in srgb, var(--nh-warn-strong) 65%, var(--nh-text));
  }
  .q-badge.is-danger {
    border-color: color-mix(in srgb, var(--nh-danger) 38%, var(--nh-border));
    background: var(--nh-danger-soft);
    color: var(--nh-danger-strong);
  }

  .q-focus-title h1 {
    margin: 0;
    color: var(--nh-text);
    font-family: var(--nh-font-display);
    font-size: 1.45rem;
    font-weight: 700;
    letter-spacing: -0.025em;
    line-height: 1.1;
  }
  .q-focus-title p { margin: 0.2rem 0 0; color: var(--nh-text-muted); font-size: 0.76rem; }
  .q-focus-actions { margin-left: auto; flex: none; }
  .q-focus-empty {
    margin: 0;
    padding: 1rem;
    border: var(--nh-border-w) dashed var(--nh-border);
    border-radius: var(--nh-radius-l);
    color: var(--nh-text-muted);
    font-size: 0.85rem;
  }
  @media (pointer: coarse) {
    .q-focus :deep(.nh-btn) { min-height: var(--nh-touch-h); }
    .q-switch-tab { min-height: var(--nh-touch-h); padding: 0 0.75rem; }
  }
  @media (max-width: 860px) {
    .q-focus-top { grid-template-columns: minmax(0, 1fr); }
    .q-focus-right { justify-content: flex-start; }
    .q-focus-tag { display: none; }
  }
</style>
