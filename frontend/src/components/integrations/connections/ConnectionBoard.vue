<script setup lang="ts">
  // Inventory rows grouped by type; layout actions stay in the page and each entry remains presentation-only.
  import { computed } from 'vue';
  import type {
    ConnectionBoardEntry,
    ConnectionCatalog,
    ConnectionInstance,
  } from '@/types/integrations';
  import { integrationTypeIcon, integrationTypeRank, integrationTypeTitle } from '@/domain/integrations/catalog';
  import IntegrationEntry from '../entries/IntegrationEntry.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';

  const props = defineProps<{
    entries: ConnectionBoardEntry[];
    instances: Map<string, ConnectionInstance>;
    catalog: ConnectionCatalog | null;
    editing: boolean;
    busy: boolean;
    showTypeLabel: boolean;
  }>();
  const emit = defineEmits<{
    move: [id: string, offset: number];
    hide: [id: string];
    refresh: [item: ConnectionInstance];
    open: [id: string, event: MouseEvent];
  }>();

  interface EntryGroup {
    id: string;
    title: string;
    icon: ReturnType<typeof integrationTypeIcon>;
    items: ConnectionInstance[];
  }

  const groups = computed<EntryGroup[]>(() => {
    const grouped = new Map<string, EntryGroup>();
    for (const entry of props.entries) {
      const item = props.instances.get(entry.instance_id);
      if (!item) continue;
      const typeId = item.provider_key.split('/')[0];
      const group = grouped.get(typeId) ?? {
        id: typeId,
        title: integrationTypeTitle(typeId, props.catalog),
        icon: integrationTypeIcon(typeId),
        items: [],
      };
      group.items.push(item);
      grouped.set(typeId, group);
    }
    return Array.from(grouped.values()).sort(
      (left, right) =>
        integrationTypeRank(left.id) - integrationTypeRank(right.id) || left.title.localeCompare(right.title)
    );
  });
  function providerName(item: ConnectionInstance): string {
    return props.catalog?.providers.find((provider) => provider.key === item.provider_key)?.name ?? '';
  }
</script>

<template>
  <div class="inv-table">
    <div class="inv-head" aria-hidden="true">
      <span>Integration</span>
      <span>Current result</span>
      <span>Status</span>
      <span>Actions</span>
    </div>
    <section v-for="group in groups" :key="group.id" class="inv-group" :aria-label="group.title">
      <h2 class="inv-group-row">
        <UiIcon :name="group.icon" />
        <span>{{ group.title }}</span>
        <span class="group-count">{{ group.items.length }}</span>
      </h2>
      <IntegrationEntry
        v-for="(item, index) in group.items"
        :key="item.id"
        :item="item"
        :type-title="group.title"
        :provider-name="providerName(item)"
        :show-type-label="showTypeLabel"
        :editing="editing"
        :busy="busy"
        :first="index === 0"
        :last="index === group.items.length - 1"
        @open="emit('open', item.id, $event)"
        @refresh="emit('refresh', item)"
        @hide="emit('hide', item.id)"
        @move="emit('move', item.id, $event)" />
    </section>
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
  .inv-group {
    display: block;
  }
  .inv-group-row {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    margin: 0;
    padding: 0.5rem 0.8rem;
    background: color-mix(in srgb, var(--nh-surface-2) 60%, var(--nh-surface));
    border-bottom: 1px solid var(--nh-border);
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    font-weight: 750;
    text-transform: uppercase;
    letter-spacing: 0.075em;
  }
  .inv-group-row .nh-ic {
    width: 0.85rem;
    height: 0.85rem;
    color: var(--nh-accent);
  }
  .group-count {
    display: grid;
    place-items: center;
    min-width: 1.4rem;
    height: 1.4rem;
    margin-left: auto;
    padding: 0 0.35rem;
    border-radius: 999px;
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    font-size: 0.68rem;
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
    .inv-group {
      display: grid;
      gap: 0.625rem;
    }
    .inv-group-row {
      display: none;
    }
  }
</style>
