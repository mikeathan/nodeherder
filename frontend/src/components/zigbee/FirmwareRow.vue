<script setup lang="ts">
  /*
   * One Zigbee device in the Firmware settings overview (spec 156). Device
   * state comes from Zigbee2MQTT reports; the action requests one bounded check.
   */
  import { computed, ref } from 'vue';
  import { RouteName } from '@/types/router';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import RelativeTime from '@/components/ui/RelativeTime.vue';
  import FirmwareCheckResult from '@/components/zigbee/FirmwareCheckResult.vue';
  import { FirmwareCheckError, checkDeviceFirmware } from '@/services/zigbee-firmware.service';
  import {
    firmwareCategory,
    firmwareCategoryLabel,
    firmwareCheckAvailability,
    firmwareProgressLabel,
    firmwareRemainingLabel,
    firmwareStateLabel,
    firmwareVersionsLabel,
  } from '@/domain/zigbee/firmware';
  import type { Device } from '@/types/device';

  const props = defineProps<{ device: Device; connected: boolean }>();

  const pending = ref(false);
  const error = ref('');
  const firmware = computed(() => props.device.firmware);
  const category = computed(() => firmwareCategory(props.device));
  const categoryLabel = computed(() => firmwareCategoryLabel(category.value));
  const versions = computed(() => firmwareVersionsLabel(firmware.value));
  const stateLabel = computed(() => firmwareStateLabel(firmware.value?.state));
  const progress = computed(() => firmwareProgressLabel(firmware.value));
  const remaining = computed(() => firmwareRemainingLabel(firmware.value?.remainingSeconds));
  const progressText = computed(() => [progress.value, remaining.value].filter(Boolean).join(' · ') || 'Update in progress');
  const checking = computed(() => pending.value || firmware.value?.check?.status === 'checking');
  const availability = computed(() => {
    if (pending.value) return { allowed: false, reason: 'Starting firmware check…' };
    return firmwareCheckAvailability(props.device, props.connected);
  });
  const reason = computed(() => availability.value.reason ?? '');
  const badgeIcon = computed(() => {
    if (category.value === 'offline') return 'offline' as const;
    if (category.value === 'unsupported' || category.value === 'unknown') return 'unknown' as const;
    if (category.value === 'available') return 'info' as const;
    if (category.value === 'updating' || category.value === 'checking') return 'refresh' as const;
    return 'check' as const;
  });

  /** Requests one per-device OTA check and surfaces bounded failures inline. */
  async function runCheck() {
    if (!availability.value.allowed || pending.value) return;
    pending.value = true;
    error.value = '';
    try {
      await checkDeviceFirmware(props.device.id);
    } catch (caught) {
      error.value =
        caught instanceof FirmwareCheckError
          ? caught.message
          : 'Could not start the firmware check. Try again.';
    } finally {
      pending.value = false;
    }
  }
</script>

<template>
  <li class="nh-fw-row" :data-device-id="device.id">
    <div class="nh-fw-row-main">
      <div class="nh-fw-head">
        <RouterLink class="nh-fw-name" :to="{ name: RouteName.DevicePage, params: { id: device.id } }">
          {{ device.friendly_name || device.id }}
        </RouterLink>
        <span class="nh-fw-badge" :class="`is-${category}`">
          <UiIcon :name="badgeIcon" />
          {{ categoryLabel }}
        </span>
      </div>
      <p v-if="firmware?.manufacturer || firmware?.model" class="nh-fw-muted">
        {{ [firmware?.manufacturer, firmware?.model].filter(Boolean).join(' · ') }}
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
            <RelativeTime v-if="firmware?.reportReceivedAt" :value="firmware.reportReceivedAt" />
            <span v-else>Not reported yet</span>
          </dd>
        </div>
      </dl>
      <p v-if="!firmware" class="nh-fw-muted">
        No firmware status has been reported by Zigbee2MQTT yet. Check for updates after the device is online.
      </p>
      <p v-else-if="!firmware.otaSupported" class="nh-fw-muted">
        Zigbee2MQTT has not reported OTA support for this device.
      </p>
      <div v-if="firmware?.state === 'updating'" class="nh-fw-progress">
        <progress
          :value="firmware.progress ?? 0"
          max="100"
          :aria-label="`Update progress for ${device.friendly_name || device.id}`" />
        <span>{{ progressText }}</span>
      </div>
      <p v-if="firmware?.state === 'scheduled'" class="nh-fw-muted">
        Update scheduled for the next time the device requests one.
      </p>
      <FirmwareCheckResult :firmware="firmware" />
    </div>
    <div class="nh-fw-actions">
      <UiButton
        size="sm"
        icon="refresh"
        :loading="checking"
        :disabled="!availability.allowed || pending"
        :aria-label="`Check for updates for ${device.friendly_name || device.id}`"
        :title="reason || undefined"
        @click="runCheck">
        {{ checking ? 'Checking…' : 'Check for updates' }}
      </UiButton>
      <p v-if="error" class="nh-fw-error" role="alert">
        <UiIcon name="error" />
        <span>{{ error }}</span>
      </p>
      <p v-else-if="!checking && !availability.allowed && reason" class="nh-fw-reason">{{ reason }}</p>
    </div>
  </li>
</template>

<style scoped>
  .nh-fw-row {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--nh-space);
    padding: 0.9rem 1rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-card-bg, transparent);
  }
  .nh-fw-row-main {
    display: grid;
    gap: 0.35rem;
    min-width: 0;
    flex: 1 1 auto;
  }
  .nh-fw-head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .nh-fw-name {
    font-weight: 600;
    color: var(--nh-text);
    overflow-wrap: anywhere;
  }
  .nh-fw-badge {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    padding: 0.1rem 0.45rem;
    border-radius: 999px;
    font-size: 0.78rem;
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
  .nh-fw-actions {
    display: grid;
    gap: 0.35rem;
    justify-items: end;
    max-width: 16rem;
    flex: 0 0 auto;
  }
  .nh-fw-actions p {
    margin: 0;
    text-align: right;
    font-size: 0.82rem;
  }
  .nh-fw-reason {
    color: var(--nh-text-muted);
  }
  .nh-fw-error {
    display: flex;
    gap: 0.25rem;
    align-items: flex-start;
    color: var(--nh-danger-strong);
  }
  @media (max-width: 640px) {
    .nh-fw-row {
      flex-direction: column;
    }
    .nh-fw-actions {
      justify-items: start;
      max-width: none;
    }
    .nh-fw-actions p {
      text-align: left;
    }
  }
</style>
