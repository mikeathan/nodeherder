<script setup lang="ts">
  import { computed } from 'vue';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiChip from '@/components/ui/UiChip.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import { wasteBinColours } from '@/domain/integrations/waste-bin';
  import { presentWasteSchedule } from '@/domain/integrations/waste-schedule';
  import type { WasteSchedule } from '@/types/integrations';
  import IntegrationSummary from '@/components/integrations/shared/IntegrationSummary.vue';
  import WasteBinIcon from './WasteBinIcon.vue';

  const props = defineProps<{ resources: WasteSchedule[] }>();
  const resources = computed(() => props.resources.map(presentWasteSchedule));
  function freshnessTone(freshness: WasteSchedule['freshness']): 'ok' | 'warn' | 'default' {
    if (freshness === 'fresh') return 'ok';
    if (freshness === 'stale') return 'warn';
    return 'default';
  }
  function binAccent(colour: string | null): string {
    return wasteBinColours(colour).body;
  }
</script>
<template>
  <p v-if="!resources.length" class="connection-muted">
    No collection dates have been saved yet. Check the pending lookup or use Refresh.
  </p>
  <section v-for="resource in resources" :key="resource.resource_id" class="connection-stack waste-schedule">
    <IntegrationSummary
      class="waste-summary"
      aria-label="Bin collection summary"
      eyebrow="Bin collections"
      :title="resource.statusLabel"
      :subtitle="`Checked ${resource.checkedLabel}`"
      icon="leaf"
      :tone="freshnessTone(resource.freshness)">
      <template #aside>
        <UiChip
          :tone="resource.freshness === 'fresh' ? 'ok' : resource.freshness === 'stale' ? 'warn' : 'muted'"
          :icon="resource.freshness === 'fresh' ? 'check' : resource.freshness === 'stale' ? 'refresh' : 'info'">
          {{ resource.statusLabel }}
        </UiChip>
      </template>
    </IntegrationSummary>

    <details class="waste-schedule-status">
      <summary>
        <span class="waste-status-label" :class="`is-${resource.freshness}`">{{ resource.statusLabel }}</span>
        <time :datetime="resource.last_checked_at" class="waste-checked">{{ resource.checkedLabel }}</time>
        <span class="waste-details-label">Details <UiIcon name="chevronDown" /></span>
      </summary>
      <div class="waste-status-content">
        <dl>
          <div>
            <dt>Last checked</dt>
            <dd>{{ resource.checkedDetail }}</dd>
          </div>
          <div>
            <dt>Provider verification</dt>
            <dd>{{ resource.sourceDetail }}</dd>
          </div>
        </dl>
        <p>
          Refresh is manual. Dates use the UK calendar; limited coverage does not mean later collections are cancelled.
        </p>
        <p v-for="notice in resource.notices" :key="notice">{{ notice }}</p>
        <dl aria-label="Provider collection descriptions">
          <div v-for="service in resource.cards" :key="service.service_id">
            <dt>{{ service.binLabel ?? service.title }}</dt>
            <dd>
              <span>{{ service.name }}</span
              ><small>{{ service.coverageLabel }}</small>
            </dd>
          </div>
        </dl>
      </div>
    </details>

    <div class="connection-grid waste-collection-grid">
      <UiCard
        v-for="service in resource.cards"
        :key="service.service_id"
        :title="service.title"
        class="waste-collection-card"
        :style="{ '--bin-colour': binAccent(service.bin_colour) }">
        <template #tools><WasteBinIcon :colour="service.bin_colour" /></template>
        <span class="waste-date-label">Next collection</span>
        <p class="connection-date">
          {{
            service.nextDate ??
            (service.date_state === 'unavailable' ? 'Dates unavailable' : 'No upcoming date supplied')
          }}
        </p>
        <p v-if="service.subscription === 'required'" class="connection-muted waste-subscription">
          This service requires a subscription. Check that your address is subscribed.
        </p>
        <ul v-if="service.laterDates.length" class="connection-list waste-later-dates">
          <li v-for="date in service.laterDates" :key="date">
            <UiIcon name="schedule" aria-hidden="true" />{{ date }}
          </li>
        </ul>
      </UiCard>
    </div>
  </section>
</template>

<style scoped>
  .waste-schedule {
    min-width: 0;
  }
  /* Shared card stacking margins do not belong in this grid. Each desktop row shares its
     header track, keeping wrapped names and the date content aligned without truncation. */
  .waste-collection-grid > .waste-collection-card {
    margin: 0;
    min-width: 0;
    display: grid;
    grid-template-rows: minmax(4.5rem, auto) 1fr;
    border-top: 3px solid var(--bin-colour, var(--nh-border-strong));
    background: var(--nh-surface);
  }
  .waste-collection-card :deep(.nh-card-head) {
    min-width: 0;
    display: grid;
    grid-template-columns: minmax(0, 1fr) 3rem;
    align-items: center;
    gap: 0.75rem;
    padding: 0.6rem var(--nh-space);
  }
  .waste-collection-card :deep(.nh-card-title) {
    flex: 1;
    font-size: 1rem;
    min-width: 0;
    margin: 0;
    overflow-wrap: anywhere;
  }
  .waste-collection-card :deep(.nh-card-tools) {
    margin: 0;
    justify-self: end;
  }
  .waste-date-label {
    display: block;
    margin-bottom: 0.2rem;
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }
  .waste-collection-card .connection-date {
    margin: 0;
    font-size: 1.15rem;
    line-height: 1.35;
    font-weight: 700;
  }
  .waste-subscription {
    margin: 0.45rem 0 0;
    font-size: 0.82rem;
  }
  .waste-later-dates {
    margin: 0.55rem 0 0;
    padding-left: 0;
    list-style: none;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
    display: grid;
    gap: 0.15rem;
  }
  .waste-later-dates li {
    display: flex;
    align-items: center;
    gap: 0.35rem;
  }
  .waste-later-dates :deep(.nh-ic) {
    width: 0.9rem;
    height: 0.9rem;
  }
  .waste-schedule-status {
    padding: 0;
    border-radius: var(--nh-radius-m);
    font-size: 0.85rem;
  }
  .waste-schedule-status > summary {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    min-height: 44px;
    margin: 0;
    padding: 0.5rem 0.75rem;
    list-style: none;
    font-weight: 500;
  }
  .waste-schedule-status > summary::-webkit-details-marker {
    display: none;
  }
  .waste-status-label::before {
    content: '';
    display: inline-block;
    width: 0.4rem;
    height: 0.4rem;
    margin-right: 0.45rem;
    border-radius: 50%;
    background: var(--nh-text-muted);
  }
  .waste-status-label.is-fresh::before {
    background: var(--nh-ok);
  }
  .waste-status-label.is-stale::before {
    background: var(--nh-warn);
  }
  .waste-checked {
    color: var(--nh-text-muted);
  }
  .waste-details-label {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    margin-left: auto;
    color: var(--nh-accent-strong);
    font-weight: 600;
  }
  .waste-details-label :deep(.nh-ic) {
    width: 1rem;
    height: 1rem;
    transition: transform var(--nh-motion);
  }
  .waste-schedule-status[open] .waste-details-label :deep(.nh-ic) {
    transform: rotate(180deg);
  }
  .waste-status-content {
    padding: 0 0.75rem 0.75rem;
    color: var(--nh-text-muted);
  }
  .waste-status-content dl {
    display: grid;
    gap: 0.5rem;
    margin: 0.5rem 0;
  }
  .waste-status-content dl > div {
    display: grid;
    grid-template-columns: minmax(7rem, 1fr) 2fr;
    gap: 0.5rem;
  }
  .waste-status-content dt {
    font-weight: 600;
  }
  .waste-status-content dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .waste-status-content dd small {
    display: block;
    margin-top: 0.2rem;
  }
  @media (max-width: 480px) {
    .waste-schedule-status > summary {
      gap: 0.5rem;
      font-size: 0.78rem;
    }
    .waste-status-content dl > div {
      grid-template-columns: 1fr;
      gap: 0.1rem;
    }
  }
  @supports (grid-template-rows: subgrid) {
    .waste-collection-grid > .waste-collection-card {
      grid-row: span 2;
      grid-template-rows: subgrid;
      row-gap: 0;
    }
  }
</style>
