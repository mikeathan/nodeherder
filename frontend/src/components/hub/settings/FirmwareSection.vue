<script setup lang="ts">
  /*
   * Zigbee firmware/OTA overview (spec 156). Device records are the single
   * source of truth; this section filters and summarizes them and offers only
   * per-device update checks (never installation, scheduling or batch checks).
   */
  import { computed, ref } from 'vue';
  import { store } from '@/store';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiEmpty from '@/components/ui/UiEmpty.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';
  import FirmwareRow from '@/components/zigbee/FirmwareRow.vue';
  import {
    FIRMWARE_FILTERS,
    filterFirmwareDevices,
    isZigbeeFirmwareDevice,
    summarizeFirmware,
    type FirmwareFilterId,
  } from '@/domain/zigbee/firmware';
  import type { Device } from '@/types/device';

  const query = ref('');
  const filter = ref<FirmwareFilterId>('all');

  const devices = computed<Device[]>(() => store.getters['hub/devices'] as Device[]);
  const initialized = computed(() => store.getters['hub/isInitialized']() === true);
  const connected = computed(() => store.getters['ws/getConnectionStatus'] === 'connected');
  const zigbeeDevices = computed(() => devices.value.filter(isZigbeeFirmwareDevice));
  const counts = computed(() => summarizeFirmware(devices.value));
  const filterOptions = FIRMWARE_FILTERS.map((option) => ({ value: option.id, label: option.label }));
  const shown = computed(() =>
    filterFirmwareDevices(devices.value, { query: query.value, filter: filter.value })
  );
  const summaryChips = computed(() => [
    { key: 'available', label: 'updates available', value: counts.value.available },
    {
      key: 'updating',
      label: 'updating or checking',
      value: counts.value.updating + counts.value.checking,
    },
    { key: 'scheduled', label: 'scheduled', value: counts.value.scheduled },
    { key: 'up-to-date', label: 'up to date', value: counts.value.upToDate },
    { key: 'unknown', label: 'unknown', value: counts.value.unknown },
    { key: 'unsupported', label: 'not supported', value: counts.value.unsupported },
    { key: 'offline', label: 'offline', value: counts.value.offline },
  ]);

  /** Resets the search and status filter to show every Zigbee device again. */
  function clearFilters() {
    query.value = '';
    filter.value = 'all';
  }

  /** Keeps the status filter typed when UiSelect emits an unknown value. */
  function setFilter(value: unknown) {
    const next = FIRMWARE_FILTERS.find((option) => option.id === value);
    filter.value = next ? next.id : 'all';
  }
</script>

<template>
  <section class="nh-section" aria-labelledby="firmware-heading">
    <header class="nh-section-head">
      <h2 id="firmware-heading">Firmware</h2>
      <p class="nh-help">
        Zigbee2MQTT OTA status for Zigbee devices. NodeHerder shows the last known state and can
        check one device at a time for updates; it does not install firmware.
      </p>
    </header>

    <p v-if="!initialized && !devices.length" class="nh-help" aria-busy="true">Loading Zigbee devices…</p>
    <template v-else>
      <p v-if="!connected" class="nh-alert is-warn" role="status">
        <UiIcon name="offline" />
        <span>
          Not connected to the hub. Firmware status is last known and checks are unavailable until
          the connection returns.
        </span>
      </p>

      <UiEmpty
        v-if="!zigbeeDevices.length"
        icon="devices"
        title="No Zigbee devices"
        text="Devices reported by Zigbee2MQTT will appear here with their firmware status." />

      <template v-else>
        <div class="nh-fw-summary-wrap">
          <p class="nh-fw-total">
            <strong>{{ counts.total }}</strong> Zigbee {{ counts.total === 1 ? 'device' : 'devices' }}
          </p>
          <ul class="nh-fw-summary" aria-label="Firmware summary">
            <li v-for="chip in summaryChips" :key="chip.key" :class="`is-${chip.key}`">
              <strong>{{ chip.value }}</strong>
              {{ chip.label }}
            </li>
          </ul>
        </div>

        <div class="nh-fw-toolbar" role="search">
          <label class="nh-search">
            <UiIcon name="search" />
            <span class="sr-only">Search firmware devices</span>
            <input
              v-model="query"
              class="nh-input"
              type="search"
              placeholder="Search name, model or address"
              autocomplete="off" />
          </label>
          <UiSelect
            id="firmware-status-filter"
            :model-value="filter"
            :options="filterOptions"
            label="Filter by firmware status"
            @update:model-value="setFilter" />
        </div>

        <p class="nh-fw-count nh-help" aria-live="polite">
          Showing {{ shown.length }} of {{ zigbeeDevices.length }}
          {{ zigbeeDevices.length === 1 ? 'device' : 'devices' }}
        </p>

        <UiEmpty
          v-if="!shown.length"
          icon="search"
          title="No devices match"
          text="Try a different search or clear the filters.">
          <UiButton @click="clearFilters">Clear filters</UiButton>
        </UiEmpty>

        <ul v-else class="nh-fw-list">
          <FirmwareRow
            v-for="device in shown"
            :key="device.id"
            :device="device"
            :connected="connected" />
        </ul>
      </template>
    </template>
  </section>
</template>

<style scoped>
  .nh-fw-summary-wrap {
    display: grid;
    gap: 0.4rem;
  }
  .nh-fw-total {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.9rem;
  }
  .nh-fw-summary {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .nh-fw-summary li {
    display: inline-flex;
    align-items: baseline;
    gap: 0.3rem;
    padding: 0.25rem 0.6rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: 999px;
    font-size: 0.82rem;
    color: var(--nh-text-muted);
  }
  .nh-fw-summary li strong {
    color: var(--nh-text);
  }
  .nh-fw-summary li.is-available {
    border-color: var(--nh-info-strong);
  }
  .nh-fw-toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.6rem;
  }
  .nh-fw-toolbar .nh-search {
    flex: 1 1 16rem;
    min-width: 0;
  }
  .nh-fw-count {
    margin: 0;
  }
  .nh-fw-list {
    display: grid;
    gap: 0.6rem;
    list-style: none;
    margin: 0;
    padding: 0;
  }
</style>
