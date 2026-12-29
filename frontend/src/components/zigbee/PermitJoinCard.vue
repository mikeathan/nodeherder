<script setup lang="ts">
  /*
   * Permit-join control (spec 158). Lives with the Zigbee network settings rather
   * than the global navigation, while the shell banner keeps the countdown and
   * Stop action visible on every page while a join window is open.
   */
  import { computed, ref } from 'vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import { confirm } from '@/composables/useConfirm';
  import { useHub } from '@/composables/useHub';
  import { usePermitJoin, PERMIT_JOIN_SECONDS } from '@/composables/usePermitJoin';

  const permit = usePermitJoin();
  const { connection, initialized } = useHub();
  const busy = ref(false);
  const connected = computed(() => connection.value === 'connected' && initialized.value);
  const minutes = Math.max(1, Math.round(PERMIT_JOIN_SECONDS / 60));

  /** Starts or stops the join window after confirmation, with truthful busy feedback. */
  async function toggle() {
    if (busy.value) return;
    if (permit.active.value) {
      busy.value = true;
      try {
        await permit.stop();
      } finally {
        busy.value = false;
      }
      return;
    }
    const ok = await confirm({
      title: 'Allow new Zigbee devices?',
      message: `New devices can join the network for ${minutes} minutes. Put the device in pairing mode after you start.`,
      confirmLabel: 'Start permit join',
    });
    if (!ok) return;
    busy.value = true;
    try {
      await permit.start();
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <UiCard title="Permit join" icon="join" :heading-level="3">
    <div class="nh-permit-card">
      <div class="nh-permit-state" role="status" aria-live="polite">
        <span class="nh-permit-badge" :class="{ 'is-on': permit.active.value }">
          <UiIcon :name="permit.active.value ? 'join' : 'offline'" />
          {{ permit.active.value ? `Open · ${permit.label.value} left` : 'Closed' }}
        </span>
        <p class="nh-help">
          <template v-if="permit.active.value">
            Zigbee2MQTT is allowing new devices to join. Put the device in pairing mode now;
            the window closes automatically when the countdown ends.
          </template>
          <template v-else>
            Temporarily open the Zigbee network for {{ minutes }} minutes so new devices can
            join. Zigbee2MQTT closes it automatically at the end.
          </template>
        </p>
      </div>
      <div class="nh-permit-actions">
        <UiButton
          :variant="permit.active.value ? 'danger' : 'primary'"
          icon="join"
          :loading="busy"
          :disabled="!connected || busy"
          @click="toggle">
          {{ permit.active.value ? 'Stop permit join' : 'Start permit join' }}
        </UiButton>
        <p v-if="!connected" class="nh-help">Connect to the hub to control permit join.</p>
      </div>
    </div>
  </UiCard>
</template>

<style scoped>
  .nh-permit-card {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--nh-space);
  }
  .nh-permit-state {
    display: grid;
    gap: 0.35rem;
    flex: 1 1 18rem;
    min-width: 0;
  }
  .nh-permit-state .nh-help {
    margin: 0;
  }
  .nh-permit-badge {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    width: fit-content;
    padding: 0.15rem 0.55rem;
    border-radius: 999px;
    border: var(--nh-border-w) solid var(--nh-border);
    color: var(--nh-text-muted);
    font-size: 0.85rem;
  }
  .nh-permit-badge.is-on {
    color: var(--nh-accent-strong);
    border-color: var(--nh-accent-strong);
  }
  .nh-permit-actions {
    display: grid;
    gap: 0.35rem;
    justify-items: end;
  }
  .nh-permit-actions .nh-help {
    margin: 0;
    max-width: 16rem;
    text-align: right;
  }
  @media (max-width: 640px) {
    .nh-permit-actions {
      justify-items: start;
    }
    .nh-permit-actions .nh-help {
      text-align: left;
    }
  }
</style>
