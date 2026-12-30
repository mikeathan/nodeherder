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

  const safetyTrio = computed(() => !props.focus && quietSafetyCount(props.block, factsFor) >= 3);

  /** Focus cards keep the Home type scale on a roomier two-row panel; no card becomes a billboard. */
  function focusFootprint(role: QuietCardRole): QuietRoleFootprint {
    return role === 'featured'
      ? { columns: 12, rows: 2, chart: true }
      : { columns: 6, rows: 2, chart: false };
  }

  const items = computed<QuietItem[]>(() =>
    props.block.cards.map((card) => {
      if (card.kind !== 'device') {
        return { card, deviceCard: null, role: quietCardRole(card, props.block), footprint: null };
      }
      const resolved = quietCardRole(card, props.block, factsFor(card));
      // Without a safety trio, a lone safety reading uses the standard status presentation.
      const role = !props.focus && resolved === 'safety' && !safetyTrio.value ? 'status' : resolved;
      return {
        card,
        deviceCard: card as DeviceHomeCard,
        role,
        footprint: props.focus ? focusFootprint(role) : quietRoleFootprint(role, safetyTrio.value),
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
        :footprint="item.footprint"
        :focus="focus" />
      <div v-else class="q-other" :class="{ 'is-focus': focus }">
        <HomeCardItem :card="item.card" :sources="sources" :source-error="sourceError" :editing="false" />
      </div>
    </template>
  </div>
</template>

<style scoped>
  .q-grid {
    display: grid;
    grid-template-columns: repeat(12, minmax(0, 1fr));
    grid-auto-rows: 72px;
    gap: 8px;
    min-width: 0;
  }
  .q-grid.is-focus {
    grid-auto-rows: 96px;
    gap: 10px;
  }
  .q-other {
    grid-column: 1 / -1;
    grid-row: span 4;
    min-width: 0;
    align-self: start;
  }
  .q-other.is-focus { grid-row: span 3; }
  @media (max-width: 560px) {
    .q-grid { grid-auto-rows: 66px; }
    .q-grid > :deep(.q-card) {
      grid-column: span 12 !important;
      grid-row: span 1 !important;
    }
    .q-grid > :deep(.q-card.q-role-featured),
    .q-grid > :deep(.q-card.q-role-tall),
    .q-grid > :deep(.q-card.q-role-safety) {
      grid-row: span 2 !important;
    }
  }

  @media (pointer: coarse) {
    .q-grid { grid-auto-rows: 84px; }
    .q-grid.is-focus { grid-auto-rows: 104px; }
  }
</style>