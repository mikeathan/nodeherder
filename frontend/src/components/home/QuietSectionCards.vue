<script setup lang="ts">
  /*
   * Renders one Home group's cards on the shared 12-column Quiet Grid.
   * Device readings use QuietReadingCard (role resolved by domain/home/quiet); other placements
   * keep their existing HomeCardItem surfaces and span the full width.
   */
  import { computed } from 'vue';
  import type { HomeBlock, HomeCard } from '@/types/home';
  import type { HomeSourcePresentation } from '@/domain/home/cards';
  import {
    quietCardRole,
    quietRoleFootprint,
    quietSafetyCount,
    type QuietCardRole,
    type QuietReadingFacts,
    type QuietRoleFootprint,
  } from '@/domain/home/quiet';
  import { quietReadingFacts } from '@/domain/home/quietReading';
  import { findDevice } from '@/composables/useHub';
  import QuietReadingCard from './QuietReadingCard.vue';
  import HomeCardItem from './HomeCardItem.vue';

  type DeviceHomeCard = HomeCard & { kind: 'device' };
  interface QuietItem {
    card: HomeCard;
    deviceCard: DeviceHomeCard | null;
    role: QuietCardRole;
    footprint: QuietRoleFootprint | null;
  }

  const props = defineProps<{
    block: HomeBlock;
    sources: ReadonlyMap<string, HomeSourcePresentation>;
    sourceError?: string | null;
    focus?: boolean;
  }>();

  /** Reading facts from the accepted device store; absent sources stay unresolved (compact). */
  function factsFor(card: HomeCard): QuietReadingFacts | undefined {
    if (card.kind !== 'device') return undefined;
    const entity = findDevice(card.device_id)?.exposes[card.expose];
    return entity ? quietReadingFacts(entity) : undefined;
  }

  const safetyTrio = computed(() => quietSafetyCount(props.block, factsFor) >= 3);

  /** Focus keeps the same roles on a bounded 4-column grid: featured 2×2, tall 1×2, wide 2×1. */
  function focusFootprint(role: QuietCardRole): QuietRoleFootprint {
    switch (role) {
      case 'featured': return { columns: 2, rows: 2, chart: true };
      case 'tall': return { columns: 1, rows: 2, chart: false };
      case 'wide': return { columns: 2, rows: 1, chart: false };
      default: return { columns: 1, rows: 1, chart: false };
    }
  }

  const items = computed<QuietItem[]>(() =>
    props.block.cards.map((card) => {
      if (card.kind !== 'device') {
        return { card, deviceCard: null, role: quietCardRole(card, props.block), footprint: null };
      }
      const resolved = quietCardRole(card, props.block, factsFor(card));
      // Without a safety trio, a lone safety reading uses the standard status presentation.
      const role = resolved === 'safety' && !safetyTrio.value ? 'status' : resolved;
      const footprint = props.focus
        ? focusFootprint(role)
        : quietRoleFootprint(role, safetyTrio.value);
      // A standalone device card fills its single-track Home block, matching the edit surface.
      return {
        card,
        deviceCard: card as DeviceHomeCard,
        role,
        footprint: !props.focus && props.block.kind !== 'group' ? { ...footprint, columns: 12 } : footprint,
      };
    })
  );
</script>

<template>
  <div class="q-grid" :class="{ 'is-focus': focus }">
    <template v-for="item in items" :key="item.card.id">
      <QuietReadingCard
        v-if="item.deviceCard && item.footprint"
        :card="item.deviceCard"
        :role="item.role"
        :footprint="item.footprint" />
      <div v-else class="q-other">
        <HomeCardItem :card="item.card" :sources="sources" :source-error="sourceError" :editing="false" />
      </div>
    </template>
  </div>
</template>

<style scoped>
  .q-grid {
    display: grid;
    grid-template-columns: repeat(12, minmax(0, 1fr));
    grid-auto-rows: minmax(72px, auto);
    gap: 8px;
    min-width: 0;
  }
  .q-grid.is-focus {
    grid-template-columns: repeat(4, minmax(0, 1fr));
    grid-auto-rows: minmax(72px, auto);
  }
  .q-other {
    grid-column: 1 / -1;
    grid-row: auto;
    min-width: 0;
    align-self: stretch;
  }
  .q-grid.is-focus .q-other {
    grid-column: span 2;
  }
  @media (max-width: 560px) {
    .q-grid { grid-auto-rows: minmax(66px, auto); }
    .q-grid:not(.is-focus) > :deep(.q-card) {
      grid-column: span 12 !important;
      grid-row: span 1 !important;
    }
    .q-grid:not(.is-focus) > :deep(.q-card.q-role-featured),
    .q-grid:not(.is-focus) > :deep(.q-card.q-role-tall) {
      grid-row: span 2 !important;
    }
    .q-grid.is-focus { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .q-grid.is-focus > :deep(.q-card) { grid-column: span 1 !important; }
    .q-grid.is-focus > :deep(.q-card.q-role-featured),
    .q-grid.is-focus > :deep(.q-card.q-role-wide) { grid-column: span 2 !important; }
    .q-grid.is-focus > :deep(.q-card.q-role-featured),
    .q-grid.is-focus > :deep(.q-card.q-role-tall) { grid-row: span 2 !important; }
    .q-grid.is-focus > .q-other { grid-column: span 2; }
  }

  @media (pointer: coarse) {
    .q-grid { grid-auto-rows: minmax(84px, auto); }
  }
</style>