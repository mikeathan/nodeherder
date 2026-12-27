<script setup lang="ts">
  // Flat inventory shared by list and card presentations; layout actions stay in the page.
  import { computed } from 'vue';
  import type {
    ConnectionBoardEntry,
    ConnectionCatalog,
    ConnectionInstance,
  } from '@/types/integrations';
  import type { IntegrationView } from '@/domain/integrations/integration-view';
  import { connectionProviderName, groupBoardInstances } from '@/domain/integrations/connection-board';
  import IntegrationEntry from '../entries/IntegrationEntry.vue';
  import IntegrationCard from '../entries/IntegrationCard.vue';

  const props = defineProps<{
    entries: ConnectionBoardEntry[];
    instances: Map<string, ConnectionInstance>;
    catalog: ConnectionCatalog | null;
    editing: boolean;
    busy: boolean;
    showTypeLabel: boolean;
    view: IntegrationView;
  }>();
  const emit = defineEmits<{
    move: [id: string, offset: number];
    hide: [id: string];
    refresh: [item: ConnectionInstance];
    open: [id: string, event: MouseEvent];
  }>();

  const rendered = computed(() =>
    groupBoardInstances(props.entries, props.instances, props.catalog).flatMap((group) =>
      group.items.map((item, index) => ({
        item,
        typeTitle: group.title,
        providerName: connectionProviderName(item, props.catalog),
        first: index === 0,
        last: index === group.items.length - 1,
      }))
    )
  );
</script>

<template>
  <div v-if="view === 'list'" class="inv-table">
    <div class="inv-head" aria-hidden="true">
      <span>Integration</span>
      <span>Current result</span>
      <span>Status</span>
      <span>Actions</span>
    </div>
    <IntegrationEntry
      v-for="entry in rendered"
      :key="entry.item.id"
      :item="entry.item"
      :type-title="entry.typeTitle"
      :provider-name="entry.providerName"
      :show-type-label="showTypeLabel"
      :editing="editing"
      :busy="busy"
      :first="entry.first"
      :last="entry.last"
      @open="emit('open', entry.item.id, $event)"
      @refresh="emit('refresh', entry.item)"
      @hide="emit('hide', entry.item.id)"
      @move="emit('move', entry.item.id, $event)" />
  </div>

  <div v-else class="inv-cards">
    <IntegrationCard
      v-for="entry in rendered"
      :key="entry.item.id"
      :item="entry.item"
      :type-title="entry.typeTitle"
      :provider-name="entry.providerName"
      :show-type-label="showTypeLabel"
      :editing="editing"
      :busy="busy"
      :first="entry.first"
      :last="entry.last"
      @open="emit('open', entry.item.id, $event)"
      @refresh="emit('refresh', entry.item)"
      @hide="emit('hide', entry.item.id)"
      @move="emit('move', entry.item.id, $event)" />
  </div>
</template>

<style scoped>
  .inv-table {
    min-width: 0;
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    overflow: hidden;
    background: var(--nh-surface);
  }
  .inv-head {
    display: grid;
    grid-template-columns: minmax(0, 1.15fr) minmax(0, 1.35fr) minmax(7.75rem, 0.85fr) auto;
    gap: 0.75rem;
    padding: 0.5rem 0.8rem;
    background: var(--nh-surface-2);
    border-bottom: 1px solid var(--nh-border);
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.08em;
  }
  .inv-cards {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 21rem), 1fr));
    gap: 0.9rem;
    align-items: stretch;
    min-width: 0;
  }

  @container integrations-page (max-width: 900px) {
    .inv-table {
      display: grid;
      gap: 0.625rem;
      border: 0;
      border-radius: 0;
      background: transparent;
      overflow: visible;
    }
    .inv-head {
      display: none;
    }
  }
</style>
