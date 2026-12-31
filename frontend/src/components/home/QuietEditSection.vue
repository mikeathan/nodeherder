<script setup lang="ts">
  /*
   * Quiet Grid edit surface for one Home block (named section or standalone card).
   * Keeps the existing placement transaction: block drag/move comes from the parent draggable;
   * cards use HomeCardItem's existing remove/move/drag tools; cross-group drops and reorders emit
   * the same intents as the replaced HomeCardList/AreaCard editor.
   */
  import { computed, ref, watch } from 'vue';
  import draggable from 'vuedraggable';
  import type { HomeBlock, HomeCard } from '@/types/home';
  import type { HomeSourcePresentation } from '@/domain/home/cards';
  import { homeCardTitle, isHomeIntegrationCard } from '@/domain/home/cards';
  import { quietCardRole, quietRoleFootprint, quietSafetyCount, type QuietReadingFacts } from '@/domain/home/quiet';
  import { quietReadingFacts } from '@/domain/home/quietReading';
  import { findDevice } from '@/composables/useHub';
  import HomeCardItem from './HomeCardItem.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import { sectionIconPath } from '@/components/ui/icons';

  const props = defineProps<{
    block: HomeBlock;
    sources: ReadonlyMap<string, HomeSourcePresentation>;
    editing: boolean;
    busy: boolean;
    index: number;
    count: number;
    sourceError?: string | null;
  }>();
  const emit = defineEmits<{
    move: [to: number];
    rename: [];
    removeArea: [];
    addTiles: [];
    removeCard: [id: string];
    moveCard: [card: HomeCard];
    transferCard: [placement: { id: string; index: number }];
    reorderCards: [cards: HomeCard[]];
    deleteBlock: [title: string];
  }>();

  const isArea = computed(() => props.block.kind === 'group');
  const title = computed(() => (isArea.value ? props.block.name : homeCardTitle(props.block.cards[0], props.sources)));
  const headingId = computed(() => `area-${props.block.id}`);
  const list = ref<HomeCard[]>([]);

  // vuedraggable owns only an interaction copy; accepted cards stay untouched. Resync after
  // failed saves too because accepted props may keep the same identity on failure.
  watch(
    [() => props.block.cards, () => props.busy],
    () => {
      list.value = [...props.block.cards];
    },
    { immediate: true }
  );

  function changed(event: { added?: { element: HomeCard; newIndex: number }; moved?: { element: HomeCard } }) {
    if (event.added) emit('transferCard', { id: event.added.element.id, index: event.added.newIndex });
    else if (event.moved) emit('reorderCards', [...list.value]);
    // The destination owns a cross-group transaction; never save the source's transient removal.
  }

  function factsFor(card: HomeCard): QuietReadingFacts | undefined {
    if (card.kind !== 'device') return undefined;
    const entity = findDevice(card.device_id)?.exposes[card.expose];
    return entity ? quietReadingFacts(entity) : undefined;
  }
  const safetyTrio = computed(() => quietSafetyCount(props.block, factsFor) >= 3);

  /** Column span follows the same persisted/reading role rule as the read-only grid. */
  function columnsFor(card: HomeCard): number {
    if (!isArea.value) return 12;
    if (isHomeIntegrationCard(card)) return quietRoleFootprint('integration').columns;
    if (card.kind !== 'device') return 12;
    const resolved = quietCardRole(card, props.block, factsFor(card));
    const role = resolved === 'safety' && !safetyTrio.value ? 'status' : resolved;
    return quietRoleFootprint(role, safetyTrio.value).columns;
  }
</script>

<template>
  <section
    class="nh-home-edit-surface q-edit-section is-editing"
    :data-area="isArea ? block.name : undefined"
    :aria-labelledby="headingId">
    <header class="q-edit-head" :class="{ 'nh-area-head': isArea }">
      <UiButton
        size="sm"
        variant="ghost"
        icon="drag"
        :label="`Drag ${title} ${isArea ? 'section' : 'card'}`"
        class="nh-area-handle"
        :disabled="busy" />
      <span v-if="isArea" class="q-edit-mark" aria-hidden="true"><UiIcon :path="sectionIconPath(block.icon)" /></span>
      <h2 :id="headingId">{{ title }}</h2>
      <div class="q-edit-tools">
        <UiButton
          size="sm"
          variant="ghost"
          icon="moveUp"
          :label="`Move ${title} earlier`"
          :disabled="busy || index === 0"
          @click="emit('move', index - 1)" />
        <UiButton
          size="sm"
          variant="ghost"
          icon="moveDown"
          :label="`Move ${title} later`"
          :disabled="busy || index === count - 1"
          @click="emit('move', index + 1)" />
        <template v-if="isArea">
          <UiButton
            size="sm"
            variant="ghost"
            icon="edit"
            :label="`Edit section ${title}`"
            :disabled="busy"
            @click="emit('rename')" />
          <UiButton
            size="sm"
            variant="ghost"
            icon="delete"
            :label="`Delete ${title}`"
            :disabled="busy"
            class="is-danger"
            @click="emit('removeArea')" />
        </template>
        <UiButton
          v-else
          size="sm"
          variant="ghost"
          icon="delete"
          :label="`Delete ${title}`"
          :disabled="busy"
          class="is-danger"
          @click="emit('deleteBlock', title)" />
      </div>
    </header>

    <!-- Fallback dragging keeps the overlaid card handles active while crossing sections. -->
    <draggable
      v-model="list"
      item-key="id"
      class="q-edit-grid"
      :group="{ name: 'home-cards', pull: true, put: isArea }"
      handle=".nh-card-move-handle"
      :force-fallback="true"
      :disabled="!editing || busy"
      :animation="160"
      ghost-class="is-ghost"
      @change="changed">
      <template #item="{ element }">
        <HomeCardItem
          :card="element"
          :sources="sources"
          :editing="editing"
          :busy="busy"
          :source-error="sourceError"
          :style="{ gridColumn: `span ${columnsFor(element)}` }"
          @remove="emit('removeCard', element.id)"
          @move="emit('moveCard', element)" />
      </template>
      <template #footer>
        <button v-if="isArea" type="button" class="q-edit-add" :disabled="busy" @click="emit('addTiles')">
          <UiIcon name="add" />Add tiles
        </button>
      </template>
    </draggable>
  </section>
</template>

<style scoped>
  .q-edit-section {
    min-width: 0;
    padding: 0.35rem 0.45rem 0.5rem;
  }
  .q-edit-head {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    min-height: 2rem;
    margin-bottom: 0.55rem;
  }
  .q-edit-mark {
    display: inline-grid;
    place-items: center;
    width: 1.4rem;
    height: 1.4rem;
    flex: none;
    border-radius: var(--nh-radius-s);
    background: var(--nh-accent-soft);
    color: var(--nh-accent-strong);
  }
  .q-edit-mark :deep(.nh-ic) { width: 0.85rem; height: 0.85rem; }
  .q-edit-head h2 {
    margin: 0;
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
  .q-edit-tools {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 0.05rem;
    flex: none;
  }
  .nh-area-handle:not(:disabled) {
    color: var(--nh-text-muted);
    cursor: grab;
    touch-action: none;
    flex: none;
  }
  .nh-area-handle:not(:disabled):active { cursor: grabbing; }

  .q-edit-grid {
    display: grid;
    grid-template-columns: repeat(12, minmax(0, 1fr));
    gap: 8px;
    min-width: 0;
    min-height: 0.5rem;
  }
  .q-edit-grid > :deep(.nh-home-card) {
    min-width: 0;
  }
  .q-edit-grid :deep(.nh-home-card.is-ghost) {
    opacity: 0.4;
  }
  .q-edit-add {
    grid-column: 1 / -1;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.35rem;
    min-height: var(--nh-ctl-h);
    border-radius: var(--nh-radius-l);
    border: 2px dashed var(--nh-border);
    background: transparent;
    color: var(--nh-text-muted);
    font: 500 0.8rem/1 var(--nh-font-ui);
    cursor: pointer;
  }
  .q-edit-add:hover:not(:disabled) {
    color: var(--nh-accent-strong);
    border-color: var(--nh-accent);
  }
  .q-edit-add :deep(.nh-ic) { width: 0.9rem; height: 0.9rem; }
  @media (max-width: 640px) {
    .q-edit-grid > :deep(.nh-home-card) { grid-column: span 12 !important; }
  }
</style>
