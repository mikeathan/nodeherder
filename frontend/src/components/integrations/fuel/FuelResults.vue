<script setup lang="ts">
  import { computed, nextTick, ref, watch } from 'vue';
  import UiChip from '@/components/ui/UiChip.vue';
  import UiPager from '@/components/ui/UiPager.vue';
  import { cheapestFuelPrice, fuelPriceValue } from '@/domain/integrations/fuel';
  import type { FuelStation, FuelPrices } from '@/types/integrations/fuel';
  import { formatLocalDateTime } from '@/utils/date.utils';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import { formatQuantity } from '@/utils/units';
  import IntegrationPanel from '@/components/integrations/shared/IntegrationPanel.vue';
  import IntegrationSummary from '@/components/integrations/shared/IntegrationSummary.vue';

  const PAGE_SIZE = 10;
  const props = defineProps<{ fuel: FuelPrices }>();
  const { timezone } = useHubTimezone();
  const stations = computed(() => props.fuel.stations);
  const page = ref(1);
  const pageCount = computed(() => Math.max(1, Math.ceil(stations.value.length / PAGE_SIZE)));
  const visibleStations = computed(() =>
    stations.value.slice((page.value - 1) * PAGE_SIZE, page.value * PAGE_SIZE)
  );
  const resultsStart = ref<HTMLElement>();
  const radius = computed(() => formatQuantity(props.fuel.radius_metres, 'distance'));
  const stale = computed(() => props.fuel.freshness === 'stale');
  const summaryTitle = computed(
    () => `${stations.value.length} ${stations.value.length === 1 ? 'station' : 'stations'}`
  );
  const pageStatus = computed(() => {
    const total = stations.value.length;
    return `Page ${page.value} of ${pageCount.value} · ${total} ${total === 1 ? 'station' : 'stations'}`;
  });
  function isCheapest(station: FuelStation, grade: string): boolean {
    return cheapestFuelPrice(station)?.grade === grade;
  }
  function changePage(next: number, scroll = false) {
    const clamped = Math.min(Math.max(1, next), pageCount.value);
    if (clamped === page.value) return;
    page.value = clamped;
    if (scroll) void nextTick(() => resultsStart.value?.scrollIntoView({ block: 'start' }));
  }
  watch(
    [() => props.fuel.resource_id, () => props.fuel.revision],
    () => {
      page.value = 1;
    }
  );
  watch(pageCount, (count) => {
    if (page.value > count) page.value = count;
  });
</script>

<template>
  <div class="fuel-results">
    <IntegrationSummary
      class="fuel-summary"
      aria-label="Fuel-price summary"
      eyebrow="Fuel prices"
      :title="summaryTitle"
      :subtitle="`${fuel.origin.label} · within ${radius}`"
      icon="fuel"
      tone="info">
      <p v-if="stale" class="fuel-stale" role="status">This fuel-price data is out of date.</p>
      <p class="fuel-note">Prices are rounded to the nearest penny per litre.</p>
      <template #meta>
        <span>Captured {{ formatLocalDateTime(fuel.captured_at, timezone) }}</span>
        <span>Last checked {{ formatLocalDateTime(fuel.last_checked_at, timezone) }}</span>
      </template>
    </IntegrationSummary>

    <UiPager
      :page="page"
      :page-count="pageCount"
      :status="pageStatus"
      label="Fuel station pages"
      announce-status
      @update:page="changePage($event)" />

    <div ref="resultsStart" class="fuel-page-start" />

    <IntegrationPanel
      icon="list"
      title="Nearby stations"
      :meta="stations.length ? `${stations.length} ${stations.length === 1 ? 'station' : 'stations'}` : undefined">
      <p v-if="!stations.length" class="fuel-empty">
        No nearby stations were returned for this radius.
      </p>
      <div v-else class="fuel-stations">
        <article v-for="station in visibleStations" :key="station.station_id" class="fuel-station">
          <header class="fuel-station-head">
            <div>
              <h3>{{ station.name }}</h3>
              <p>{{ [station.brand, station.address, station.postcode].filter(Boolean).join(' · ') }}</p>
            </div>
            <UiChip v-if="station.distance_metres != null" icon="pin">
              {{ formatQuantity(station.distance_metres, 'distance') }}
            </UiChip>
          </header>
          <div v-if="station.prices.length" class="fuel-prices">
            <div
              v-for="price in station.prices"
              :key="price.grade"
              class="fuel-price"
              :class="{ 'is-cheapest': isCheapest(station, price.grade) }">
              <span class="fuel-price-grade">
                <span>{{ price.label }}</span>
                <UiChip v-if="isCheapest(station, price.grade)" tone="ok">Lowest</UiChip>
              </span>
              <strong>{{ fuelPriceValue(price) }}</strong>
              <small v-if="price.updated_at">
                Updated {{ formatLocalDateTime(price.updated_at, timezone) }}
              </small>
            </div>
          </div>
          <p v-else class="fuel-muted">No price was returned for this station.</p>
        </article>
      </div>
    </IntegrationPanel>

    <UiPager
      :page="page"
      :page-count="pageCount"
      :status="pageStatus"
      label="Fuel station pages, bottom"
      @update:page="changePage($event, true)" />

    <p class="fuel-attribution">{{ fuel.attribution }}</p>
  </div>
</template>

<style scoped>
  .fuel-results {
    display: grid;
    gap: var(--nh-space);
    min-width: 0;
  }
  .fuel-stale {
    margin: 0;
    color: var(--nh-warn-strong);
    font-size: 0.85rem;
  }
  .fuel-note,
  .fuel-muted,
  .fuel-attribution {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
  .fuel-empty {
    margin: 0;
    padding: 1.25rem;
    border: var(--nh-border-w) dashed var(--nh-border-strong);
    border-radius: var(--nh-radius-m);
    color: var(--nh-text-muted);
    text-align: center;
  }
  .fuel-page-start {
    scroll-margin-top: 6rem;
  }
  .fuel-stations {
    display: grid;
    gap: 0.75rem;
  }
  .fuel-station {
    display: grid;
    gap: 0.75rem;
    min-width: 0;
    padding: var(--nh-space);
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-l);
    background: var(--nh-surface);
  }
  .fuel-station-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 0.75rem;
  }
  .fuel-station h3 {
    margin: 0;
    font-size: 1rem;
    font-weight: 650;
  }
  .fuel-station-head p {
    margin: 0.25rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
    overflow-wrap: anywhere;
  }
  .fuel-prices {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 8.5rem), 1fr));
    gap: 0.6rem;
  }
  .fuel-price {
    display: grid;
    gap: 0.2rem;
    padding: 0.7rem 0.75rem;
    border: var(--nh-border-w) solid transparent;
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
  }
  .fuel-price.is-cheapest {
    border-color: color-mix(in srgb, var(--nh-ok) 34%, transparent);
    background: color-mix(in srgb, var(--nh-ok) 7%, var(--nh-surface-2));
  }
  .fuel-price-grade {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.35rem;
    color: var(--nh-text-muted);
    font-size: 0.78rem;
  }
  .fuel-price strong {
    font-size: 1.15rem;
    font-weight: 700;
    letter-spacing: -0.01em;
  }
  .fuel-price small {
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }
  @media (max-width: 700px) {
    .fuel-prices {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
