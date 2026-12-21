<script setup lang="ts">
  /*
   * Devices lens on Home. One inventory with three layouts (cards/table/mesh map); the layout and filters
   * live in the URL so Overview links, bookmarks and reloads land on the same reading. Device
   * truth stays in the hub store; this component only filters/sorts and presents it.
   */
  import { computed, ref, watch } from 'vue';
  import { useRoute, useRouter } from 'vue-router';
  import type { LocationQuery } from 'vue-router';
  import { RouteName } from '@/types/router';
  import { presentationStatusOf, useHub } from '@/composables/useHub';
  import { useNow } from '@/composables/useClock';
  import { useDeviceGroups } from '@/composables/useDeviceGroups';
  import { DEFAULT_FILTERS, DeviceFilters, DeviceSortKey, filterDevices, sortDevices } from '@/domain/network';
  import { freshnessMode } from '@/domain/devices/freshness';
  import { deviceIcon } from '@/components/ui/icons';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiEmpty from '@/components/ui/UiEmpty.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import FreshnessLabel from '@/components/entity/FreshnessLabel.vue';
  import DeviceFilterBar from '@/components/entity/DeviceFilterBar.vue';
  import DeviceChips from '@/components/entity/DeviceChips.vue';
  import DeviceStatusChip from '@/components/entity/DeviceStatusChip.vue';
  import DeviceCard from '@/components/entity/DeviceCard.vue';
  import DeviceActions from '@/components/device/DeviceActions.vue';
  import ESPHomeDeviceActions from '@/components/device-list/esphome/ESPHomeDeviceActions.vue';
  import ZigbeeMeshMap from '@/components/zigbee/ZigbeeMeshMap.vue';

  type DeviceLayout = 'cards' | 'table' | 'map';

  const STATUS_VALUES: readonly DeviceFilters['status'][] = ['all', 'online', 'quiet', 'stale', 'not-reporting', 'starting', 'unknown', 'offline', 'disabled', 'attention'];
  const POWER_VALUES: readonly DeviceFilters['power'][] = ['all', 'battery', 'mains'];
  const emit = defineEmits<{ (e: 'manage-groups'): void }>();

  const { devices, initialized, isDeviceDisabled } = useHub();
  const { layout: groupsLayout, groups, assignments } = useDeviceGroups();
  const now = useNow();
  const route = useRoute();
  const router = useRouter();

  function queryString(value: unknown): string {
    return typeof value === 'string' ? value : '';
  }

  /** Reads the supported devices-lens query into filters; unknown values fall back silently. */
  function filtersFromQuery(query: LocationQuery): DeviceFilters {
    const status = queryString(query.status);
    const power = queryString(query.power);
    const group = queryString(query.group);
    return {
      query: queryString(query.q),
      protocol: queryString(query.protocol) || 'all',
      power: POWER_VALUES.includes(power as DeviceFilters['power']) ? (power as DeviceFilters['power']) : 'all',
      group: group || 'all',
      status: STATUS_VALUES.includes(status as DeviceFilters['status']) ? (status as DeviceFilters['status']) : 'all',
    };
  }

  function layoutFromQuery(query: LocationQuery): DeviceLayout {
    const value = queryString(query.layout);
    return value === 'table' || value === 'map' ? value : 'cards';
  }

  const filters = ref<DeviceFilters>(filtersFromQuery(route.query));
  const layout = ref<DeviceLayout>(layoutFromQuery(route.query));
  const sort = ref<{ key: DeviceSortKey; ascending: boolean }>({ key: 'name', ascending: true });

  const shown = computed(() =>
    filterDevices(
      devices.value,
      filters.value,
      (d) => isDeviceDisabled(d.id),
      now.value,
      (id) => assignments.value[id] ?? ''
    )
  );
  const rows = computed(() => sortDevices(shown.value, sort.value.key, sort.value.ascending));
  const activeFilterCount = computed(() => [
    filters.value.status !== 'all',
    filters.value.protocol !== 'all',
    filters.value.power !== 'all',
    filters.value.group !== 'all',
    filters.value.query.trim() !== '',
  ].filter(Boolean).length);
  const filterSummary = computed(() => {
    if (!activeFilterCount.value) return `${devices.value.length} devices`;
    const query = filters.value.query.trim();
    return `${shown.value.length} of ${devices.value.length}${query ? ` · “${query}”` : ' · filtered'}`;
  });
  // Deep links that already filter open the panel so the active values are visible; a plain
  // All devices visit starts collapsed to keep the phone list above the fold.
  const filtersOpen = ref(activeFilterCount.value > 0);

  /** Writes only supported filter/layout keys; empty defaults are omitted. */
  function queryFor(f: DeviceFilters, nextLayout: DeviceLayout): LocationQuery {
    const query: LocationQuery = { ...route.query, lens: 'devices' };
    if (f.query.trim()) query.q = f.query;
    else delete query.q;
    if (f.status !== 'all') query.status = f.status;
    else delete query.status;
    if (f.protocol !== 'all') query.protocol = f.protocol;
    else delete query.protocol;
    if (f.power !== 'all') query.power = f.power;
    else delete query.power;
    if (f.group !== 'all') query.group = f.group;
    else delete query.group;
    if (nextLayout === 'cards') delete query.layout;
    else query.layout = nextLayout;
    return query;
  }

  function sameQuery(a: LocationQuery, b: LocationQuery): boolean {
    return Object.keys({ ...a, ...b }).every((key) => queryString(a[key]) === queryString(b[key]));
  }

  // Filter changes replace the current history entry, matching the previous Device list so Back
  // still returns to the page the user came from.
  watch(
    [filters, layout],
    () => {
      const next = queryFor(filters.value, layout.value);
      if (sameQuery(next, route.query)) return;
      void router.replace({ query: next });
    },
    { deep: true }
  );

  // External links (health line, notifications) can change the query while this lens is mounted.
  watch(
    () => route.query,
    (query) => {
      if (queryString(query.lens) !== 'devices') return;
      const nextFilters = filtersFromQuery(query);
      const nextLayout = layoutFromQuery(query);
      if (JSON.stringify(nextFilters) !== JSON.stringify(filters.value)) filters.value = nextFilters;
      normalizeGroupFilter();
      if (nextLayout !== layout.value) layout.value = nextLayout;
    }
  );

  function normalizeGroupFilter(list = groups.value): void {
    if (filters.value.group === 'all' || filters.value.group === 'ungrouped') return;
    // Until the accepted layout arrives, keep a deep-linked group ID so reload can resolve it.
    if (!groupsLayout.value) return;
    if (!list.some((group) => group.id === filters.value.group)) {
      filters.value = { ...filters.value, group: 'all' };
    }
  }

  // A deleted or preloaded stale group cannot remain an active filter.
  watch(groups, (list) => normalizeGroupFilter(list), { immediate: true });

  const columns: { key: DeviceSortKey; label: string; class?: string }[] = [
    { key: 'name', label: 'Device' },
    { key: 'signal', label: 'Signal', class: 'hide-sm' },
    { key: 'battery', label: 'Power', class: 'hide-sm' },
    { key: 'lastSeen', label: 'Last seen', class: 'hide-sm' },
  ];

  function sortBy(key: DeviceSortKey) {
    sort.value = { key, ascending: sort.value.key === key ? !sort.value.ascending : true };
  }
  const ariaSort = (key: DeviceSortKey) => (sort.value.key !== key ? 'none' : sort.value.ascending ? 'ascending' : 'descending');

  function clearFilters() {
    filters.value = { ...DEFAULT_FILTERS };
  }
</script>

<template>
  <section class="nh-devices-lens" aria-label="All devices">
    <div class="nh-lens-toolbar">
      <div class="nh-compact-filters">
        <button
          v-if="layout !== 'map'"
          type="button"
          class="nh-filter-toggle"
          aria-controls="nh-device-filters"
          :aria-expanded="filtersOpen"
          @click="filtersOpen = !filtersOpen">
          <UiIcon name="tune" />
          <span>Filters</span>
          <span v-if="activeFilterCount" class="nh-filter-count-badge">{{ activeFilterCount }}</span>
          <span class="nh-filter-summary">{{ filterSummary }}</span>
          <UiIcon :name="filtersOpen ? 'chevronUp' : 'chevronDown'" />
        </button>
        <div class="nh-compact-view" role="group" aria-label="Device layout">
          <UiButton size="sm" icon="devices" label="Cards" :variant="layout === 'cards' ? 'primary' : 'ghost'" :pressed="layout === 'cards'" @click="layout = 'cards'" />
          <UiButton size="sm" icon="list" label="Table" :variant="layout === 'table' ? 'primary' : 'ghost'" :pressed="layout === 'table'" @click="layout = 'table'" />
          <UiButton size="sm" icon="network" label="Mesh map" :variant="layout === 'map' ? 'primary' : 'ghost'" :pressed="layout === 'map'" @click="layout = 'map'" />
        </div>
      </div>
      <div v-if="layout !== 'map'" id="nh-device-filters" class="nh-filter-body" :class="{ 'is-open': filtersOpen }">
        <DeviceFilterBar v-model="filters" :devices="devices" :shown="shown.length" :groups="groups" />
      </div>
      <div class="nh-lens-tools">
        <UiButton size="sm" icon="groups" label="Groups" @click="emit('manage-groups')">Groups</UiButton>
        <ESPHomeDeviceActions v-if="layout !== 'map'" />
        <div class="nh-view-toggle" role="group" aria-label="Device layout">
          <UiButton
            size="sm"
            :variant="layout === 'cards' ? 'primary' : 'ghost'"
            :pressed="layout === 'cards'"
            icon="devices"
            @click="layout = 'cards'">Cards</UiButton>
          <UiButton
            size="sm"
            :variant="layout === 'table' ? 'primary' : 'ghost'"
            :pressed="layout === 'table'"
            icon="list"
            @click="layout = 'table'">Table</UiButton>
          <UiButton
            size="sm"
            :variant="layout === 'map' ? 'primary' : 'ghost'"
            :pressed="layout === 'map'"
            icon="network"
            @click="layout = 'map'">Mesh map</UiButton>
        </div>
      </div>
    </div>

    <div v-if="layout !== 'map' && !initialized && !devices.length" class="nh-dcards" aria-busy="true">
      <div v-for="n in 6" :key="n" class="nh-card nh-skel-card"><span class="nh-skel" /><span class="nh-skel" /><span class="nh-skel" /></div>
    </div>
    <UiEmpty v-else-if="layout !== 'map' && !devices.length" icon="devices" title="No devices yet" text="Pair a Zigbee device with Permit join, or send data from a Wi-Fi device to the hub." />
    <UiEmpty v-else-if="layout !== 'map' && !shown.length" icon="search" title="No devices match" text="Try a different search or clear the filters.">
      <UiButton @click="clearFilters">Clear filters</UiButton>
    </UiEmpty>

    <ZigbeeMeshMap v-else-if="layout === 'map'" />
    <div v-else-if="layout === 'cards'" class="nh-dcards">
      <DeviceCard v-for="device in shown" :key="device.id" :device="device" />
    </div>

    <div v-else class="nh-table-wrap">
      <table class="nh-table">
        <caption class="sr-only">Devices, sorted by {{ sort.key }}</caption>
        <thead>
          <tr>
            <th v-for="c in columns" :key="c.key" :class="c.class" :aria-sort="ariaSort(c.key)" scope="col">
              <button type="button" @click="sortBy(c.key)">
                {{ c.label }}
                <UiIcon v-if="sort.key === c.key" :name="sort.ascending ? 'chevronUp' : 'chevronDown'" />
              </button>
            </th>
            <th scope="col">Status</th>
            <th scope="col"><span class="sr-only">Actions</span></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="d in rows" :key="d.id" :data-device="d.id">
            <td>
              <RouterLink :to="{ name: RouteName.DevicePage, params: { id: d.id } }" class="nh-dev-link">
                <span class="nh-dev-ic"><UiIcon :path="deviceIcon(d)" /></span>
                <span class="nh-dev-names">
                  <b>{{ d.friendly_name }}</b>
                  <small><code>{{ d.id }}</code></small>
                </span>
              </RouterLink>
            </td>
            <td class="hide-sm nh-chips-cell" colspan="2"><DeviceChips :device="d" /></td>
            <td class="hide-sm"><FreshnessLabel :device="d" :mode="freshnessMode(presentationStatusOf(d, now))" /></td>
            <td><DeviceStatusChip :device="d" /></td>
            <td class="nh-row-actions"><DeviceActions :device="d" compact /></td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<style scoped>
  .nh-lens-toolbar {
    display: flex;
    align-items: flex-start;
    gap: 0.35rem;
    flex-wrap: wrap;
    margin-bottom: var(--nh-space);
  }
  .nh-lens-toolbar :deep(.nh-filterbar) {
    flex: 1 1 100%;
    margin-bottom: 0;
  }
  .nh-compact-filters {
    display: none;
  }
  .nh-filter-body {
    display: contents;
  }
  .nh-lens-tools {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    flex-wrap: wrap;
    margin-left: auto;
  }
  .nh-view-toggle {
    display: inline-flex;
    align-items: center;
    gap: 0.2rem;
  }
  .nh-dcards {
    columns: 19rem;
    column-gap: var(--nh-space);
  }
  .nh-dcards > :deep(.nh-dcard),
  .nh-dcards > .nh-skel-card {
    break-inside: avoid;
    margin: 0 0 var(--nh-space);
  }
  .nh-skel-card {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 1rem;
  }
  .nh-table-wrap {
    overflow-x: auto;
    border-radius: var(--nh-radius-l);
    background: var(--nh-surface);
    box-shadow: var(--nh-shadow-1);
    border: var(--nh-border-w) solid var(--nh-border);
  }
  .nh-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.875rem;
  }
  .nh-table th {
    text-align: left;
    font-weight: 600;
    font-size: 0.78rem;
    color: var(--nh-text-muted);
    padding: 0.6rem 0.75rem;
    border-bottom: var(--nh-border-w) solid var(--nh-border-strong);
    white-space: nowrap;
  }
  .nh-table th button {
    display: inline-flex;
    align-items: center;
    gap: 0.2rem;
    background: none;
    border: 0;
    color: inherit;
    font-weight: inherit;
    cursor: pointer;
    padding: 0.2rem 0;
  }
  .nh-table td {
    padding: 0.5rem 0.75rem;
    border-bottom: var(--nh-border-w) solid var(--nh-border);
    vertical-align: middle;
  }
  .nh-table tbody tr:last-child td {
    border-bottom: 0;
  }
  .nh-table tbody tr:hover {
    background: var(--nh-surface-2);
  }
  .nh-chips-cell {
    white-space: nowrap;
  }
  .nh-chips-cell :deep(.nh-chip) {
    margin-right: 0.3rem;
  }
  .nh-dev-link {
    display: flex;
    align-items: center;
    gap: 0.65rem;
    text-decoration: none;
    min-width: 0;
  }
  .nh-dev-names {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .nh-dev-names small {
    color: var(--nh-text-muted);
  }
  .nh-dev-link:hover b {
    color: var(--nh-accent);
    text-decoration: underline;
  }
  .nh-dev-ic {
    display: grid;
    place-items: center;
    width: 2rem;
    height: 2rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-accent-soft);
    color: var(--nh-accent);
    flex: none;
  }
  .nh-row-actions {
    text-align: right;
    white-space: nowrap;
  }
  @media (max-width: 760px) {
    .nh-compact-filters {
      display: flex;
      align-items: center;
      gap: 0.35rem;
      width: 100%;
    }
    .nh-filter-toggle {
      display: flex;
      align-items: center;
      gap: 0.4rem;
      flex: 1;
      min-width: 0;
      min-height: var(--nh-touch-h);
      padding: 0 0.7rem;
      border: var(--nh-border-w) solid var(--nh-border);
      border-radius: var(--nh-radius-m);
      background: var(--nh-surface);
      color: var(--nh-text);
      font: 500 0.85rem var(--nh-font-ui);
      text-align: left;
      cursor: pointer;
    }
    .nh-filter-toggle .nh-ic {
      flex: none;
      color: var(--nh-text-muted);
    }
    .nh-filter-summary {
      margin-left: auto;
      min-width: 0;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      color: var(--nh-text-muted);
      font: 400 0.72rem var(--nh-font-mono);
    }
    .nh-filter-count-badge {
      display: inline-grid;
      place-items: center;
      min-width: 1.15rem;
      height: 1.15rem;
      padding: 0 0.25rem;
      border-radius: 99px;
      background: var(--nh-accent);
      color: var(--nh-accent-contrast);
      font: 600 0.65rem/1 var(--nh-font-mono);
    }
    .nh-compact-view {
      display: inline-flex;
      gap: 0.2rem;
      flex: none;
    }
    .nh-filter-body {
      display: none;
    }
    .nh-filter-body.is-open {
      display: flex;
      flex-direction: column;
      gap: 0.45rem;
      width: 100%;
    }
    .nh-filter-body :deep(.nh-filter-count) {
      display: none;
    }
    .nh-lens-tools {
      width: 100%;
    }
    .nh-lens-tools .nh-view-toggle {
      display: none;
    }
    .nh-lens-tools :deep(.nh-btn) {
      min-height: 2.1rem;
      padding: 0 0.55rem;
      font-size: 0.75rem;
    }
    .nh-table td,
    .nh-table th {
      padding: 0.5rem;
    }
    .nh-dev-names code {
      font-size: 0.72rem;
    }
  }
</style>
