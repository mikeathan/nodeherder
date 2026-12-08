<script setup lang="ts">
  /*
   * Header indicator for aggregate hub health (spec 082). It renders only when the hub
   * reports degraded; the connection pill separately owns browser transport state.
   */
  import { computed } from 'vue';
  import { RouteName } from '@/types/router';
  import { store } from '@/store';
  import type { SystemHealth } from '@/types/system-health';
  import UiIcon from '@/components/ui/UiIcon.vue';

  const health = computed<SystemHealth | null>(() => store.getters['hub/systemHealth']());
  const degraded = computed(() => health.value?.status === 'degraded');
  const failed = computed(() => {
    const snapshot = health.value;
    if (!snapshot) return [];
    const checks: string[] = [];
    if (snapshot.mqtt.status === 'disconnected') checks.push('MQTT broker');
    if (snapshot.zigbee2mqtt.state === 'offline') checks.push('Zigbee2MQTT bridge');
    if (snapshot.storage.lowDisk) checks.push('low disk space');
    if (snapshot.storage.lastMetricsPruneError) checks.push('metrics prune');
    if (snapshot.storage.metricsRollupState === 'failed') checks.push('history rollups');
    if (!snapshot.integrations.available) checks.push('integrations');
    return checks;
  });
  const label = computed(() =>
    failed.value.length ? `Hub health degraded: ${failed.value.join(', ')}. Open system health.` : 'Hub health degraded. Open system health.'
  );
  const liveLabel = computed(() => (degraded.value ? label.value : ''));
</script>

<template>
  <RouterLink v-if="degraded" class="nh-health" :to="{ name: RouteName.Settings, query: { section: 'system' } }" :aria-label="label" :title="label">
    <UiIcon name="warn" />
    <span class="hide-sm">Degraded</span>
  </RouterLink>
  <span class="sr-only" role="status" aria-live="polite">{{ liveLabel }}</span>
</template>

<style scoped>
  .nh-health {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    height: 2rem;
    padding: 0 0.65rem;
    border-radius: 99px;
    border: var(--nh-border-w) solid var(--nh-danger, var(--nh-border));
    color: var(--nh-danger, inherit);
    font-size: 0.8rem;
    text-decoration: none;
    white-space: nowrap;
  }

  .nh-health:focus-visible {
    outline: 2px solid var(--nh-focus, currentColor);
    outline-offset: 2px;
  }
</style>
