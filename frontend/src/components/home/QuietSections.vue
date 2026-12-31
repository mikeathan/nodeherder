<script setup lang="ts">
  /*
   * Read-only Rooms view: one open section per Home section on the shared measured block grid.
   * Same DOM order, column rule and row spans as Edit layout so switching modes never moves a
   * block. No enclosing room panel; the heading and card grid are the section.
   */
  import { computed } from 'vue';
  import { homeCardTitle } from '@/domain/home/cards';
  import { quietBlockClasses } from '@/domain/home/quiet';
  import type { HomeBlock } from '@/types/home';
  import type { HomeSourcePresentation } from '@/domain/home/cards';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import { sectionIconPath } from '@/components/ui/icons';
  import QuietSectionCards from './QuietSectionCards.vue';
  import { useHomeGrid } from '@/composables/home/useHomeGrid';

  const props = defineProps<{
    blocks: readonly HomeBlock[];
    sources: ReadonlyMap<string, HomeSourcePresentation>;
    sourceError?: string | null;
  }>();
  defineEmits<{ focus: [blockId: string] }>();
  const gridChanges = computed(() =>
    props.blocks.map((block) => `${block.id}:${block.cards.map((card) => card.id).join(',')}`).join('|')
  );
  const gridRoot = useHomeGrid(gridChanges);
</script>

<template>
  <div ref="gridRoot" class="q-board-root">
    <div class="nh-areas q-board">
      <div
        v-for="block in blocks"
        :key="block.id"
        class="nh-home-block"
        :class="quietBlockClasses(block)"
        :data-home-block="block.id">
        <div class="nh-home-block-content">
          <section
            class="q-section nh-area"
            :data-area="block.name"
            :data-home-block="block.id"
            :aria-labelledby="block.name ? `quiet-${block.id}` : undefined"
            :aria-label="block.name ? undefined : homeCardTitle(block.cards[0], sources)">
            <header class="q-section-head nh-area-head">
              <span class="q-section-mark" aria-hidden="true"><UiIcon :path="sectionIconPath(block.icon)" /></span>
              <h2 v-if="block.name" :id="`quiet-${block.id}`">{{ block.name }}</h2>
              <span v-else class="q-standalone-title">{{ homeCardTitle(block.cards[0], sources) }}</span>
              <span class="q-count">{{ block.cards.length }} {{ block.cards.length === 1 ? 'reading' : 'readings' }}</span>
              <span class="q-section-right">
                <button
                  type="button"
                  class="q-focus-btn"
                  :aria-label="`Focus ${block.name || homeCardTitle(block.cards[0], sources)}`"
                  :title="`Focus ${block.name || homeCardTitle(block.cards[0], sources)}`"
                  @click="$emit('focus', block.id)">
                  <UiIcon name="centre" />
                </button>
              </span>
            </header>
            <p v-if="!block.cards.length" class="q-empty">No readings yet. Use Edit layout to add some.</p>
            <QuietSectionCards v-else :block="block" :sources="sources" :source-error="sourceError" />
          </section>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
  .q-board {
    min-width: 0;
  }
  .q-section {
    min-width: 0;
  }
  .q-section-head {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    min-height: 1.55rem;
    margin-bottom: 0.6rem;
  }
  .q-section-mark {
    display: inline-grid;
    place-items: center;
    width: 1.4rem;
    height: 1.4rem;
    flex: none;
    border-radius: var(--nh-radius-s);
    background: var(--nh-accent-soft);
    color: var(--nh-accent-strong);
  }
  .q-section-mark :deep(.nh-ic) { width: 0.85rem; height: 0.85rem; }
  .q-section-head h2 {
    margin: 0;
    min-width: 0;
    color: var(--nh-text);
    font-family: var(--nh-font-display);
    font-size: 1rem;
    font-weight: 650;
    letter-spacing: -0.012em;
    line-height: 1.1;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .q-standalone-title {
    min-width: 0;
    color: var(--nh-text);
    font-family: var(--nh-font-display);
    font-size: 1rem;
    font-weight: 650;
    letter-spacing: -0.012em;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .q-count {
    color: var(--nh-text-muted);
    font-size: 0.7rem;
    font-weight: 500;
    white-space: nowrap;
  }

  .q-section-right { margin-left: auto; display: flex; align-items: center; gap: 0.35rem; flex: none; }
  .q-focus-btn {
    margin-left: 0;
    display: inline-grid;
    place-items: center;
    width: 1.5rem;
    height: 1.5rem;
    flex: none;
    padding: 0;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface);
    color: var(--nh-text-muted);
    cursor: pointer;
  }
  .q-focus-btn:hover { color: var(--nh-accent-strong); border-color: var(--nh-border-strong); }
  .q-focus-btn :deep(.nh-ic) { width: 0.8rem; height: 0.8rem; }
  @media (pointer: coarse) {
    .q-focus-btn { width: var(--nh-touch-h); height: var(--nh-touch-h); }
    .q-section-head { min-height: var(--nh-touch-h); }
  }
  .q-empty {
    margin: 0;
    padding: 0.85rem;
    border: var(--nh-border-w) dashed var(--nh-border);
    border-radius: var(--nh-radius-l);
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
</style>
