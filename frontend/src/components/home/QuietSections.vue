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
              <button
                type="button"
                class="q-section-trigger"
                :aria-label="`Focus ${block.name || homeCardTitle(block.cards[0], sources)}`"
                :title="`Focus ${block.name || homeCardTitle(block.cards[0], sources)}`"
                @click="$emit('focus', block.id)"></button>
              <span class="q-section-mark" aria-hidden="true"><UiIcon :path="sectionIconPath(block.icon)" /></span>
              <h2 v-if="block.name" :id="`quiet-${block.id}`">{{ block.name }}</h2>
              <span v-else class="q-standalone-title">{{ homeCardTitle(block.cards[0], sources) }}</span>
              <span class="q-count">{{ block.cards.length }} {{ block.cards.length === 1 ? 'reading' : 'readings' }}</span>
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
    position: relative;
    display: flex;
    align-items: center;
    gap: 0.45rem;
    min-height: 1.55rem;
    margin-bottom: 0.6rem;
  }
  .q-section-head > :not(.q-section-trigger) {
    position: relative;
    z-index: 1;
    pointer-events: none;
  }
  .q-section-trigger {
    position: absolute;
    inset: -0.2rem -0.35rem;
    z-index: 0;
    padding: 0;
    border: 0;
    border-radius: var(--nh-radius-s);
    background: transparent;
    cursor: pointer;
  }
  .q-section-trigger:hover { background: var(--nh-accent-soft); }
  .q-section-trigger:focus-visible {
    outline: 2px solid var(--nh-accent);
    outline-offset: 2px;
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

  @media (pointer: coarse) {
    /* Keep the full touch target, but absorb its extra vertical centring so the visual gap
       between the header text and the first card row matches the compact pointer layout. */
    .q-section-head {
      min-height: var(--nh-touch-h);
      margin-bottom: calc(0.6rem - (var(--nh-touch-h) - 1.4rem) / 2);
    }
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
