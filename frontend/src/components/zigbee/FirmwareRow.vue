<script setup lang="ts">
  /*
   * One Zigbee device in the Firmware settings overview (specs 156/157). Device
   * state comes from Zigbee2MQTT reports; actions request one bounded check,
   * install or abort and confirmations explain scope, risks and battery rules.
   */
  import { computed, ref } from 'vue';
  import { RouteName } from '@/types/router';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import RelativeTime from '@/components/ui/RelativeTime.vue';
  import FirmwareCheckResult from '@/components/zigbee/FirmwareCheckResult.vue';
  import { confirm } from '@/composables/useConfirm';
  import {
    FirmwareCheckError,
    abortDeviceFirmwareUpdate,
    checkDeviceFirmware,
    requestDeviceFirmwareUpdate,
  } from '@/services/zigbee-firmware.service';
  import {
    firmwareAbortAvailability,
    firmwareCategory,
    firmwareCategoryLabel,
    firmwareCheckAvailability,
    firmwareProgressLabel,
    firmwareRemainingLabel,
    firmwareStateLabel,
    firmwareUpdateAvailability,
    firmwareUpdateRequestText,
    firmwareVersionsLabel,
    isBatteryPoweredFirmwareDevice,
  } from '@/domain/zigbee/firmware';
  import type { Device } from '@/types/device';

  const props = defineProps<{ device: Device; connected: boolean }>();

  const checkingPending = ref(false);
  const updatePending = ref(false);
  const abortPending = ref(false);
  const error = ref('');
  const firmware = computed(() => props.device.firmware);
  const category = computed(() => firmwareCategory(props.device));
  const categoryLabel = computed(() => firmwareCategoryLabel(category.value));
  const versions = computed(() => firmwareVersionsLabel(firmware.value));
  const stateLabel = computed(() => firmwareStateLabel(firmware.value?.state));
  const progress = computed(() => firmwareProgressLabel(firmware.value));
  const remaining = computed(() => firmwareRemainingLabel(firmware.value?.remainingSeconds));
  const progressText = computed(() => [progress.value, remaining.value].filter(Boolean).join(' · ') || 'Update in progress');
  const updateRequest = computed(() => firmware.value?.updateRequest);
  const updateRequestText = computed(() => firmwareUpdateRequestText(updateRequest.value));
  const checking = computed(() => checkingPending.value || firmware.value?.check?.status === 'checking');
  const availability = computed(() => {
    if (checkingPending.value) return { allowed: false, reason: 'Starting firmware check…' };
    return firmwareCheckAvailability(props.device, props.connected);
  });
  const updateAvailability = computed(() => {
    if (updatePending.value) return { allowed: false, reason: 'Starting firmware update…' };
    if (abortPending.value) return { allowed: false, reason: 'Sending abort request…' };
    return firmwareUpdateAvailability(props.device, props.connected);
  });
  const abortAvailability = computed(() => {
    if (abortPending.value) return { allowed: false, reason: 'Sending abort request…' };
    return firmwareAbortAvailability(props.device, props.connected);
  });
  const showInstall = computed(() => firmware.value?.state === 'available');
  const showAbort = computed(() => firmware.value?.state === 'updating');
  const reason = computed(() => availability.value.reason ?? '');
  const installReason = computed(() => updateAvailability.value.reason ?? '');
  const abortReason = computed(() => abortAvailability.value.reason ?? '');
  const primaryReason = computed(() => {
    if (showInstall.value && !updatePending.value && !updateAvailability.value.allowed) return installReason.value;
    if (showAbort.value && !abortPending.value && !abortAvailability.value.allowed) return abortReason.value;
    return '';
  });
  const badgeIcon = computed(() => {
    if (category.value === 'offline') return 'offline' as const;
    if (category.value === 'unsupported' || category.value === 'unknown') return 'unknown' as const;
    if (category.value === 'available') return 'info' as const;
    if (category.value === 'updating' || category.value === 'checking') return 'refresh' as const;
    return 'check' as const;
  });
  const identity = computed(() => props.device.friendly_name || props.device.id);

  /** Requests one per-device OTA check and surfaces bounded failures inline. */
  async function runCheck() {
    if (!availability.value.allowed || checkingPending.value) return;
    checkingPending.value = true;
    error.value = '';
    try {
      await checkDeviceFirmware(props.device.id);
    } catch (caught) {
      error.value =
        caught instanceof FirmwareCheckError
          ? caught.message
          : 'Could not start the firmware check. Try again.';
    } finally {
      checkingPending.value = false;
    }
  }

  /** Confirms and requests installation of the available firmware update. */
  async function runUpdate() {
    if (!updateAvailability.value.allowed || updatePending.value) return;
    const installed = firmware.value?.installedVersion || 'Unknown';
    const target = firmware.value?.latestVersion || 'latest firmware';
    let message =
      `Install firmware ${target} on ${identity.value}? Installed version: ${installed}. ` +
      'This can take 10–100 minutes, adds Zigbee traffic, and the device will reboot and may ' +
      'briefly switch on or off. Do not power it off during the update. Only one firmware update ' +
      'can run at a time.';
    if (isBatteryPoweredFirmwareDevice(props.device)) {
      message += ' Battery-powered device: keep it awake and above 70% battery while the update runs.';
    }
    const ok = await confirm({
      title: 'Install firmware update?',
      message,
      confirmLabel: 'Install update',
    });
    if (!ok) return;
    updatePending.value = true;
    error.value = '';
    try {
      await requestDeviceFirmwareUpdate(props.device.id);
    } catch (caught) {
      error.value =
        caught instanceof FirmwareCheckError
          ? caught.message
          : 'Could not start the firmware update. Try again.';
    } finally {
      updatePending.value = false;
    }
  }

  /** Confirms and requests an abort of the in-progress firmware update. */
  async function runAbort() {
    if (!abortAvailability.value.allowed || abortPending.value) return;
    const ok = await confirm({
      title: 'Abort firmware update?',
      message:
        `Stop the firmware update for ${identity.value}? The device may remain on its current ` +
        'firmware; you can try the update again later.',
      confirmLabel: 'Abort update',
    });
    if (!ok) return;
    abortPending.value = true;
    error.value = '';
    try {
      await abortDeviceFirmwareUpdate(props.device.id);
    } catch (caught) {
      error.value =
        caught instanceof FirmwareCheckError
          ? caught.message
          : 'Could not abort the firmware update. Try again.';
    } finally {
      abortPending.value = false;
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
          :value="firmware.progress"
          max="100"
          :aria-label="`Update progress for ${device.friendly_name || device.id}`" />
        <span>{{ progressText }}</span>
      </div>
      <p v-if="firmware?.state === 'scheduled'" class="nh-fw-muted">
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
    </div>
    <div class="nh-fw-actions">
      <div class="nh-fw-buttons">
        <UiButton
          v-if="showInstall"
          size="sm"
          variant="primary"
          icon="download"
          :loading="updatePending || updateRequest?.state === 'requesting'"
          :disabled="!updateAvailability.allowed || updatePending"
          :aria-label="`Install update for ${identity}`"
          :title="installReason || undefined"
          @click="runUpdate">
          {{ updatePending || updateRequest?.state === 'requesting' ? 'Requesting…' : 'Install update' }}
        </UiButton>
        <UiButton
          v-if="showAbort"
          size="sm"
          variant="danger"
          icon="close"
          :loading="abortPending || updateRequest?.state === 'aborting'"
          :disabled="!abortAvailability.allowed || abortPending"
          :aria-label="`Abort update for ${identity}`"
          :title="abortReason || undefined"
          @click="runAbort">
          {{ abortPending || updateRequest?.state === 'aborting' ? 'Aborting…' : 'Abort update' }}
        </UiButton>
        <UiButton
          size="sm"
          icon="refresh"
          :loading="checking"
          :disabled="!availability.allowed || checkingPending"
          :aria-label="`Check for updates for ${identity}`"
          :title="reason || undefined"
          @click="runCheck">
          {{ checking ? 'Checking…' : 'Check for updates' }}
        </UiButton>
      </div>
      <p v-if="error" class="nh-fw-error" role="alert">
        <UiIcon name="error" />
        <span>{{ error }}</span>
      </p>
      <p v-else-if="primaryReason" class="nh-fw-reason">{{ primaryReason }}</p>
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
  .nh-fw-buttons {
    display: grid;
    gap: 0.35rem;
    justify-items: end;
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
    .nh-fw-buttons {
      justify-items: start;
    }
    .nh-fw-actions p {
      text-align: left;
    }
  }
</style>
