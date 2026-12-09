<script setup lang="ts">
  /*
   * System health (spec 082): one read-only page for the hub's own state. The snapshot
   * arrives from the hub store, requested on socket open and pushed on meaningful change;
   * this component never polls or calls a provider directly.
   */
  import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
  import { store } from '@/store';
  import { formatLocalDateTime } from '@/utils/date.utils';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import { formatQuantity } from '@/utils/units';
  import type { SystemHealth, SystemHealthState } from '@/types/system-health';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';

  const requestTimeoutMs = 5000;
  const health = computed<SystemHealth | null>(() => store.getters['hub/systemHealth']());
  const connection = computed(() => store.getters['ws/getConnectionStatus'] as string);
  const offline = computed(() => connection.value !== 'connected');
  const unavailable = ref(false);
  const loading = computed(() => !health.value && !offline.value);
  /** Rollup state is optional so older hubs and fixtures keep parsing. */
  const rollupState = computed(() => health.value?.storage.metricsRollupState ?? null);
  const rollupFailed = computed(() => rollupState.value === 'failed');
  const rollupLabel = computed(() => {
    switch (rollupState.value) {
      case 'ready': return 'Ready';
      case 'backfilling': return 'Backfilling';
      case 'failed': return 'Failed';
      case 'disabled': return 'Disabled';
      default: return 'Not reported';
    }
  });
  let watchdog: ReturnType<typeof setTimeout> | null = null;

  const statusLabels: Record<SystemHealthState, string> = {
    ok: 'Healthy',
    degraded: 'Degraded',
    unknown: 'Unknown',
  };
  const statusIcons: Record<SystemHealthState, 'check' | 'warn' | 'info'> = {
    ok: 'check',
    degraded: 'warn',
    unknown: 'info',
  };

  function statusLabel(status: SystemHealthState): string {
    return statusLabels[status];
  }

  function formatUptime(seconds: number): string {
    const days = Math.floor(seconds / 86_400);
    const hours = Math.floor((seconds % 86_400) / 3_600);
    const minutes = Math.floor((seconds % 3_600) / 60);
    if (days > 0) return `${days}d ${hours}h`;
    if (hours > 0) return `${hours}h ${minutes}m`;
    return `${minutes}m`;
  }

  const { timezone } = useHubTimezone();
  function moment(value: string | null): string {
    return value ? formatLocalDateTime(value, timezone.value) : 'Not yet';
  }

  /** The connect-time request is untracked, so this page owns its own timeout. */
  function armWatchdog() {
    if (watchdog) clearTimeout(watchdog);
    unavailable.value = false;
    watchdog = setTimeout(() => {
      if (!health.value) unavailable.value = true;
      watchdog = null;
    }, requestTimeoutMs);
  }

  function clearWatchdog() {
    if (watchdog) clearTimeout(watchdog);
    watchdog = null;
  }

  function refresh() {
    if (offline.value) return;
    armWatchdog();
    store.dispatch('ws/emit', { event: 'loadSystemHealth', message: {} });
  }

  watch(health, (value) => {
    if (!value) return;
    unavailable.value = false;
    clearWatchdog();
  });
  watch(offline, (value) => {
    if (!value) return;
    unavailable.value = false;
    clearWatchdog();
  });

  onMounted(refresh);
  onBeforeUnmount(clearWatchdog);
</script>

<template>
  <section class="nh-section" aria-labelledby="system-health-heading">
    <header class="nh-section-head">
      <h2 id="system-health-heading">System health</h2>
      <p class="nh-help">
        Hub-wide operational state. Counters are since hub start and never include device values or household data.
      </p>
    </header>

    <p v-if="offline" class="nh-alert is-warn" role="status">
      <UiIcon name="offline" />
      <span>Connect to the hub to load system health. The last snapshot may be out of date.</span>
    </p>
    <p v-else-if="unavailable" class="nh-alert is-warn" role="status">
      <UiIcon name="warn" />
      <span>System health is unavailable on this hub. The connection is still live.</span>
      <UiButton size="sm" variant="ghost" @click="refresh">Retry</UiButton>
    </p>
    <p v-else-if="loading" class="nh-muted" role="status">Loading system health…</p>

    <template v-if="health">
      <UiCard title="Overview" icon="settingsHealth" :heading-level="3">
        <template #tools>
          <UiButton size="sm" variant="ghost" icon="refresh" :disabled="offline" @click="refresh">Refresh</UiButton>
        </template>
        <div class="health-summary">
          <span class="health-pill" :class="`is-${health.status}`">
            <UiIcon :name="statusIcons[health.status]" />
            <b>{{ statusLabel(health.status) }}</b>
          </span>
          <span class="nh-muted">{{ health.version }} · up {{ formatUptime(health.uptimeSeconds) }}</span>
        </div>
        <dl class="nh-kv">
          <dt>Updated</dt>
          <dd>{{ moment(health.generatedAt) }}</dd>
          <dt>Broker</dt>
          <dd>{{ health.mqtt.status }}{{ health.mqtt.reconnects ? ` · ${health.mqtt.reconnects} reconnect(s)` : '' }}</dd>
          <dt>Zigbee2MQTT</dt>
          <dd>{{ health.zigbee2mqtt.state }}</dd>
        </dl>
      </UiCard>

      <UiCard title="MQTT broker" icon="settingsServer" :heading-level="3">
        <dl class="nh-kv">
          <dt>Status</dt>
          <dd>{{ health.mqtt.status }}</dd>
          <dt>Last connected</dt>
          <dd>{{ moment(health.mqtt.lastConnectedAt) }}</dd>
          <dt>Last message</dt>
          <dd>{{ moment(health.mqtt.lastMessageAt) }}</dd>
          <dt>Reconnects</dt>
          <dd>{{ health.mqtt.reconnects }}</dd>
          <dt v-if="health.mqtt.lastError">Previous error</dt>
          <dd v-if="health.mqtt.lastError">
            {{ health.mqtt.lastError }} <span class="nh-muted">at {{ moment(health.mqtt.lastErrorAt) }}</span>
          </dd>
        </dl>
      </UiCard>

      <UiCard title="Zigbee2MQTT" icon="zigbee" :heading-level="3">
        <dl class="nh-kv">
          <dt>Bridge state</dt>
          <dd>{{ health.zigbee2mqtt.state }}</dd>
          <dt>State changed</dt>
          <dd>{{ moment(health.zigbee2mqtt.stateAt) }}</dd>
          <dt>Device list received</dt>
          <dd>{{ moment(health.zigbee2mqtt.lastDevicesAt) }}</dd>
        </dl>
        <p v-if="health.zigbee2mqtt.state === 'unknown'" class="nh-muted">
          The bridge has not reported a state yet. This is not treated as a failure.
        </p>
      </UiCard>

      <UiCard title="Storage" icon="settingsUsage" :heading-level="3">
        <p v-if="health.storage.lowDisk || health.storage.lastMetricsPruneError || rollupFailed" class="nh-alert is-danger" role="alert">
          <UiIcon name="error" />
          <span>
            <template v-if="health.storage.lowDisk">Disk free space is below 5%. </template>
            <template v-if="health.storage.lastMetricsPruneError">The last metrics prune failed ({{ health.storage.lastMetricsPruneError }}).</template>
            <template v-if="rollupFailed">History rollups failed ({{ health.storage.metricsRollupError ?? 'rollup_failed' }}); long ranges fall back to raw readings.</template>
          </span>
        </p>
        <dl class="nh-kv">
          <template v-for="entry in health.storage.entries" :key="entry.id">
            <dt>{{ entry.label }}</dt>
            <dd>
              {{ formatQuantity(entry.bytes, 'bytes') }}
              <span v-if="entry.retentionDays" class="nh-muted">· {{ entry.retentionDays }} day retention</span>
            </dd>
          </template>
          <dt>Data directory</dt>
          <dd>{{ formatQuantity(health.storage.dataDirBytes, 'bytes') }}</dd>
          <template v-if="health.storage.diskTotalBytes">
            <dt>Disk</dt>
            <dd class="nh-muted">
              {{ formatQuantity(health.storage.diskFreeBytes, 'bytes') }} free of
              {{ formatQuantity(health.storage.diskTotalBytes, 'bytes') }}
            </dd>
          </template>
          <dt>Last metrics prune</dt>
          <dd>{{ moment(health.storage.lastMetricsPruneAt) }}</dd>
          <dt>History rollups</dt>
          <dd>
            {{ rollupLabel }}
            <span v-if="health.storage.metricsRollupThrough" class="nh-muted">
              · through {{ moment(health.storage.metricsRollupThrough) }}
            </span>
            <span v-if="health.storage.metricsRollupFailures" class="nh-muted">
              · {{ health.storage.metricsRollupFailures }} failed
            </span>
          </dd>
        </dl>
      </UiCard>

      <UiCard title="Queues and WebSocket" icon="settingsLogger" :heading-level="3">
        <dl class="nh-kv">
          <dt>Busy lanes</dt>
          <dd>{{ health.lanes.busy }}</dd>
          <dt>Queued tasks</dt>
          <dd>{{ health.lanes.queued }} <span class="nh-muted">of max {{ health.lanes.capacity }} per lane</span></dd>
          <dt>Rejected tasks</dt>
          <dd>{{ health.lanes.rejected }} <span class="nh-muted">since hub start</span></dd>
          <dt>WebSocket client drops</dt>
          <dd>{{ health.websocket.clientDrops }} <span class="nh-muted">since hub start</span></dd>
          <dt>Session errors</dt>
          <dd>{{ health.websocket.sessionErrors }}</dd>
          <dt>Dropped frames</dt>
          <dd>{{ health.websocket.droppedFrames }}</dd>
          <dt>Oversized frames</dt>
          <dd>{{ health.websocket.oversizedFrames }}</dd>
        </dl>
      </UiCard>

      <UiCard title="Integrations" icon="settingsServer" :heading-level="3">
        <p v-if="health.integrations.error" class="nh-alert is-danger" role="alert">
          <UiIcon name="error" /><span>{{ health.integrations.error }}</span>
        </p>
        <dl class="nh-kv">
          <dt>Status</dt>
          <dd>{{ health.integrations.status }}</dd>
          <dt>Queue</dt>
          <dd>{{ health.integrations.queueDepth }} <span class="nh-muted">of {{ health.integrations.capacity }}</span></dd>
          <dt>Running</dt>
          <dd>{{ health.integrations.running }}</dd>
        </dl>
      </UiCard>

      <UiCard v-if="health.notifications" title="Notifications" icon="bell" :heading-level="3">
        <p v-if="health.notifications.lastError" class="nh-alert is-warn" role="status">
          <UiIcon name="warn" /><span>Last notification delivery failed ({{ health.notifications.lastError }}).</span>
        </p>
        <dl class="nh-kv">
          <dt>Channel</dt>
          <dd>{{ health.notifications.configured ? 'Configured' : 'Not configured' }}</dd>
          <dt>Last sent</dt>
          <dd>{{ moment(health.notifications.lastSentAt) }}</dd>
          <dt>Sent / suppressed</dt>
          <dd>{{ health.notifications.sentCount }} / {{ health.notifications.suppressedCount }}</dd>
        </dl>
      </UiCard>
    </template>
  </section>
</template>

<style scoped>
  .health-summary {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    flex-wrap: wrap;
    margin-bottom: 0.75rem;
  }

  .health-pill {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.2rem 0.6rem;
    border-radius: 99px;
    border: var(--nh-border-w) solid var(--nh-border);
  }

  .health-pill.is-ok {
    color: var(--nh-ok, inherit);
  }

  .health-pill.is-degraded {
    color: var(--nh-danger, inherit);
    border-color: var(--nh-danger, var(--nh-border));
  }
</style>
