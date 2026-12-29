<script setup lang="ts">
  /*
   * Read-only firmware block on the device page (spec 156). Shows the same
   * last-known summary and check result as the Firmware settings section; the
   * check action itself lives only in Settings.
   */
  import { computed } from 'vue';
  import { RouterLink } from 'vue-router';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import RelativeTime from '@/components/ui/RelativeTime.vue';
  import FirmwareCheckResult from '@/components/zigbee/FirmwareCheckResult.vue';
  import {
    firmwareCategory,
    firmwareCategoryLabel,
    firmwareProgressLabel,
    firmwareRemainingLabel,
    firmwareStateLabel,
    firmwareUpdateRequestText,
    firmwareVersionsLabel,
  } from '@/domain/zigbee/firmware';
  import type { Device } from '@/types/device';

  const props = defineProps<{ device: Device }>();
  const firmware = computed(() => props.device.firmware);
  const category = computed(() => firmwareCategory(props.device));
  const categoryLabel = computed(() => firmwareCategoryLabel(category.value));
  const stateLabel = computed(() => firmwareStateLabel(firmware.value?.state));
  const versions = computed(() => firmwareVersionsLabel(firmware.value));
  const progress = computed(() => firmwareProgressLabel(firmware.value));
  const remaining = computed(() => firmwareRemainingLabel(firmware.value?.remainingSeconds));
  const progressText = computed(() => [progress.value, remaining.value].filter(Boolean).join(' · '));
  const updateRequest = computed(() => firmware.value?.updateRequest);
  const updateRequestText = computed(() => firmwareUpdateRequestText(updateRequest.value));
</script>

<template>
  <UiCard title="Firmware" icon="settingsFirmware" :heading-level="3">
    <div class="nh-dev-firmware">
      <div v-if="firmware" class="nh-fw-head">
        <span class="nh-fw-badge" :class="`is-${category}`">
          <UiIcon :name="category === 'offline' ? 'offline' : 'settingsFirmware'" />
          {{ categoryLabel }}
        </span>
        <span v-if="firmware.manufacturer || firmware.model" class="nh-fw-muted">
          {{ [firmware.manufacturer, firmware.model].filter(Boolean).join(' · ') }}
        </span>
      </div>

      <p v-if="!firmware" class="nh-fw-muted">
        No firmware status has been reported by Zigbee2MQTT yet.
      </p>
      <template v-else>
        <p v-if="!firmware.otaSupported" class="nh-fw-muted">
          Zigbee2MQTT has not reported OTA support for this device.
        </p>
        <dl class="nh-fw-facts">
          <div>
            <dt>Installed / latest</dt>
            <dd>{{ versions }}</dd>
          </div>
          <div>
            <dt>Reported state</dt>
            <dd>{{ stateLabel }}</dd>
          </div>
          <div>
            <dt>Last reported</dt>
            <dd>
              <RelativeTime v-if="firmware.reportReceivedAt" :value="firmware.reportReceivedAt" />
              <span v-else>Not reported yet</span>
            </dd>
          </div>
        </dl>
        <div v-if="firmware.state === 'updating'" class="nh-fw-progress">
          <progress :value="firmware.progress" max="100" aria-label="Firmware update progress" />
          <span>{{ progressText }}</span>
        </div>
        <p v-if="firmware.state === 'scheduled'" class="nh-fw-muted">
          Update scheduled for the next time the device requests one.
        </p>
        <p
          v-if="updateRequestText"
          class="nh-fw-request"
          :class="{ 'is-failed': updateRequest?.state === 'failed' }"
          role="status">
          <UiIcon :name="updateRequest?.state === 'failed' ? 'warn' : 'refresh'" />
          <span>{{ updateRequestText }}</span>
        </p>
        <FirmwareCheckResult :firmware="firmware" />
      </template>

      <p class="nh-fw-link">
        <RouterLink :to="{ path: '/settings', query: { section: 'firmware' } }">
          Open firmware settings
        </RouterLink>
      </p>
    </div>
  </UiCard>
</template>

<style scoped>
  .nh-dev-firmware {
    display: grid;
    gap: 0.5rem;
  }
  .nh-fw-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }
  .nh-fw-badge {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    padding: 0.1rem 0.45rem;
    border-radius: 999px;
    font-size: 0.8rem;
    border: var(--nh-border-w) solid var(--nh-border);
    color: var(--nh-text-muted);
  }
  .nh-fw-badge.is-available {
    color: var(--nh-info-strong);
    border-color: var(--nh-info-strong);
  }
  .nh-fw-badge.is-updating,
  .nh-fw-badge.is-checking {
    color: var(--nh-accent-strong);
    border-color: var(--nh-accent-strong);
  }
  .nh-fw-badge.is-up-to-date {
    color: var(--nh-ok-strong);
    border-color: var(--nh-ok-strong);
  }
  .nh-fw-badge.is-offline,
  .nh-fw-badge.is-unsupported {
    color: var(--nh-warn-strong);
    border-color: var(--nh-warn-strong);
  }
  .nh-fw-muted {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.9rem;
  }
  .nh-fw-facts {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem 1.25rem;
    margin: 0;
  }
  .nh-fw-facts div {
    display: grid;
    gap: 0.1rem;
    min-width: 0;
  }
  .nh-fw-facts dt {
    color: var(--nh-text-muted);
    font-size: 0.75rem;
  }
  .nh-fw-facts dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .nh-fw-progress {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    flex-wrap: wrap;
  }
  .nh-fw-progress progress {
    width: min(16rem, 100%);
  }
  .nh-fw-link {
    margin: 0;
  }
  .nh-fw-link a {
    color: var(--nh-accent-strong);
  }
  .nh-fw-request {
    display: flex;
    align-items: flex-start;
    gap: 0.3rem;
    margin: 0;
    font-size: 0.86rem;
    color: var(--nh-accent-strong);
  }
  .nh-fw-request.is-failed {
    color: var(--nh-danger-strong);
  }
</style>
