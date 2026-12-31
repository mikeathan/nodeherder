<script setup lang="ts">
  /*
   * Renders one Home section's cards on the shared 12-column Quiet Grid.
   * Device readings use QuietReadingCard (role resolved by domain/home/quiet); integration
   * readings use compact 6×1 QuietIntegrationCard tiles (12×1 standalone, 1×1 Focus); presence
   * and overview cards keep their existing full-width HomeCardItem surfaces.
   */
  import { computed } from 'vue';
  import type { HomeBlock, HomeCard } from '@/types/home';
  import type { HomeSourcePresentation } from '@/domain/home/cards';
  import { isHomeIntegrationCard } from '@/domain/home/cards';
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
  import { useMediaQuery } from '@/composables/useMediaQuery';
  import QuietReadingCard from './QuietReadingCard.vue';
  import HomeCardItem from './HomeCardItem.vue';

  type DeviceHomeCard = HomeCard & { kind: 'device' };
  interface QuietItem {
    card: HomeCard;
    deviceCard: DeviceHomeCard | null;
    integration: boolean;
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
  const phone = useMediaQuery('(max-width: 560px)');

  /** Focus keeps the same roles on a bounded 4-column grid: featured 2×2, tall 1×2, wide 2×1. */
  function focusFootprint(role: QuietCardRole): QuietRoleFootprint {
    switch (role) {
      case 'featured': return { columns: 2, rows: 2, chart: true };
      case 'tall': return { columns: 1, rows: 2, chart: true };
      case 'compact': return { columns: 1, rows: 1, chart: true };
      case 'wide': return { columns: 2, rows: 1, chart: false };
      case 'integration': return { columns: 1, rows: 1, chart: false };
      default: return { columns: 1, rows: 1, chart: false };
    }
  }

  const items = computed<QuietItem[]>(() =>
    props.block.cards.map((card) => {
      if (card.kind !== 'device') {
        const integration = isHomeIntegrationCard(card);
        if (!integration) {
          return { card, deviceCard: null, integration: false, role: quietCardRole(card, props.block), footprint: null };
        }
        const footprint = props.focus ? focusFootprint('integration') : quietRoleFootprint('integration');
        return {
          card,
          deviceCard: null,
          integration: true,
          role: 'integration',
          // A standalone integration card fills its single-track Home block, like a device card.
          footprint: !props.focus && props.block.kind !== 'group' ? { ...footprint, columns: 12 } : footprint,
        };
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
        integration: false,
        role,
        footprint: !props.focus && props.block.kind !== 'group' ? { ...footprint, columns: 12 } : footprint,
      };
    })
  );
</script>

<template>
  <div class="q-grid" :class="{ 'is-focus': focus, 'is-standalone': block.kind !== 'group' }">
    <template v-for="item in items" :key="item.card.id">
      <QuietReadingCard
        v-if="item.deviceCard && item.footprint"
        :card="item.deviceCard"
        :role="item.role"
        :footprint="item.footprint"
        :chart-enabled="focus || !phone" />
      <HomeCardItem
        v-else-if="item.integration && item.footprint"
        :card="item.card"
        :sources="sources"
        :source-error="sourceError"
        :editing="false"
        :style="{ gridColumn: `span ${item.footprint.columns}`, gridRow: `span ${item.footprint.rows}` }" />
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
    grid-auto-rows: minmax(86px, auto);
    gap: 8px;
    min-width: 0;
  }
  .q-grid.is-focus {
    grid-template-columns: repeat(4, minmax(0, 1fr));
    grid-auto-rows: minmax(86px, auto);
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
    /* Phones keep two compact tiles per row. Every section card uses the compact 1×1 form
       (featured/tall/wide roles are normalised here; Focus still shows their full form), and
       standalone cards keep their single-block full width. */
    .q-grid:not(.is-focus) { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .q-grid:not(.is-focus) > :deep(.q-card),
    .q-grid:not(.is-focus) > :deep(.nh-home-card.is-integration) {
      grid-column: span 1 !important;
      grid-row: span 1 !important;
    }
    .q-grid:not(.is-focus) > :deep(.q-card) {
      flex-direction: column;
      align-items: stretch;
      gap: 0;
      padding: 13px 14px 14px;
      text-align: left;
    }
    .q-grid:not(.is-focus) > :deep(.q-card .q-chart) { display: none; }
    .q-grid:not(.is-focus) > :deep(.q-card .q-head) {
      flex: none;
      margin-bottom: 11px;
    }
    .q-grid:not(.is-focus) > :deep(.q-card .q-row) {
      flex-direction: row;
      align-items: flex-end;
      justify-content: flex-start;
      gap: 0.35rem;
      margin-top: auto;
    }
    .q-grid:not(.is-focus) > :deep(.q-card .q-main) {
      align-items: flex-end;
      text-align: left;
    }
    .q-grid:not(.is-focus) > :deep(.q-card .q-value) {
      margin-top: 0;
      font-size: 1.4rem;
      letter-spacing: -0.025em;
      line-height: 1.05;
    }
    .q-grid:not(.is-focus) > :deep(.q-card.is-tone-muted .q-value) {
      font-family: var(--nh-font-ui);
      font-size: 1.05rem;
      letter-spacing: 0;
    }
    .q-grid:not(.is-focus) > :deep(.q-card.is-binary .q-value) {
      font-family: var(--nh-font-ui);
      font-size: 1.05rem;
      letter-spacing: -0.012em;
    }
    .q-grid:not(.is-focus) > :deep(.q-card .q-icon-btn),
    .q-grid:not(.is-focus) > :deep(.q-card .q-icon-plain),
    .q-grid:not(.is-focus) > :deep(.q-card .q-ring) {
      width: 1.75rem;
      height: 1.75rem;
    }
    .q-grid:not(.is-focus) > :deep(.q-card.q-role-wide.has-footer) { flex-wrap: nowrap; }
    .q-grid:not(.is-focus) > :deep(.q-card.q-role-wide .q-foot) { flex-basis: auto; }
    .q-grid:not(.is-focus).is-standalone > :deep(.q-card),
    .q-grid:not(.is-focus).is-standalone > :deep(.nh-home-card.is-integration) {
      grid-column: 1 / -1 !important;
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
    .q-grid,
    .q-grid.is-focus { grid-auto-rows: minmax(92px, auto); }
  }
</style>