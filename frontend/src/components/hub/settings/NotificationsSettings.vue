<script setup lang="ts">
  /*
   * Outbound notifications (spec 105, extended by spec 134): configure the
   * hub's ntfy channel and what it alerts about, save through the protected
   * HTTP route, send a real test, and see bounded delivery status. Success
   * text only follows the hub's answer — never optimism (FE-03). Offline
   * disables every control (AC-11).
   */
  import { computed, onMounted, ref, watch } from 'vue';
  import { store } from '@/store';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiField from '@/components/ui/UiField.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiSettingRow from '@/components/ui/UiSettingRow.vue';
  import UiToggle from '@/components/ui/UiToggle.vue';
  import { getNotifyStatus, saveNotifyConfig, sendNotifyTest, type NotifyStatus } from '@/services/notify.service';
  import type { NotifyConfigType } from '@/types/settings.type';
  import { isValidHttpUrl } from '@/utils/http.utils';
  import { useHubTimezone } from '@/composables/useHubTimezone';

  const offline = computed(() => store.getters['ws/getConnectionStatus'] !== 'connected');
  /**
   * The saved channel is unknown until the hub snapshot lands; saving from
   * the placeholder would persist disabled/no-topic over a real channel.
   * Same gate as Storage settings (spec 105 review H3).
   */
  const ready = computed(() => store.getters['hub/isInitialized']() === true);
  const locked = computed(() => offline.value || !ready.value);
  const savedConfig = computed(() => store.getters['hub/notifyConfig'] as NotifyConfigType);
  const { timezone } = useHubTimezone();

  const enabled = ref(savedConfig.value.enabled);
  const healthAlerts = ref(savedConfig.value.healthAlerts);
  const deviceOfflineAlerts = ref(savedConfig.value.deviceOfflineAlerts === true);
  const deviceBatteryAlerts = ref(savedConfig.value.deviceBatteryAlerts === true);
  const serverUrl = ref(savedConfig.value.serverUrl);
  const topic = ref(savedConfig.value.topic);
  const error = ref('');
  const saved = ref(false);
  const edited = ref(false);
  const testBusy = ref(false);
  const testResult = ref('');
  const testError = ref('');
  const status = ref<NotifyStatus | null>(null);

  const TOPIC_PATTERN = /^[A-Za-z0-9_-]{1,64}$/;

  const serverUrlError = computed(() => {
    const value = serverUrl.value.trim();
    if (value === '') return null;
    if (!isValidHttpUrl(value)) return 'Enter an absolute http:// or https:// URL.';
    // Mirror the hub's stricter gate inline so the field error is specific.
    try {
      const parsed = new URL(value);
      if (parsed.username || parsed.password || parsed.search || parsed.hash) {
        return 'The server URL must not contain credentials, query or fragment.';
      }
    } catch {
      return 'Enter an absolute http:// or https:// URL.';
    }
    return null;
  });
  const topicError = computed(() => {
    const value = topic.value.trim();
    if (value === '') return enabled.value ? 'A topic is required when notifications are on.' : null;
    return TOPIC_PATTERN.test(value) ? null : 'Use 1–64 letters, digits, dashes or underscores.';
  });
  const formValid = computed(() => !serverUrlError.value && !topicError.value);

  /** Newest health-snapshot counters (spec 105 AC-10), when the hub reports them. */
  const healthNotifications = computed(() => store.getters['hub/systemHealth']()?.notifications ?? null);

  /** Marks the draft dirty and clears stale test feedback. */
  function onEdit() {
    edited.value = true;
    saved.value = false;
    testResult.value = '';
    testError.value = '';
  }

  const lastSentLabel = computed(() => {
    if (!status.value?.lastSentAt) return '—';
    const date = new Date(status.value.lastSentAt);
    if (Number.isNaN(date.getTime())) return '—';
    return new Intl.DateTimeFormat(undefined, {
      timeZone: timezone.value || undefined,
      day: '2-digit',
      month: 'short',
      hour: '2-digit',
      minute: '2-digit',
    }).format(date);
  });

  // A hub update (another tab, reconnect) replaces the draft unless mid-edit.
  watch(
    () => savedConfig.value,
    (config) => {
      if (error.value || edited.value) return;
      enabled.value = config.enabled;
      healthAlerts.value = config.healthAlerts;
      deviceOfflineAlerts.value = config.deviceOfflineAlerts === true;
      deviceBatteryAlerts.value = config.deviceBatteryAlerts === true;
      serverUrl.value = config.serverUrl;
      topic.value = config.topic;
    }
  );

  async function refreshStatus() {
    try {
      status.value = await getNotifyStatus();
    } catch {
      status.value = null;
    }
  }

  const saving = ref(false);

  /** True when the draft differs from the saved channel (drives Save/test gating). */
  const dirty = computed(
    () =>
      enabled.value !== savedConfig.value.enabled ||
      healthAlerts.value !== savedConfig.value.healthAlerts ||
      deviceOfflineAlerts.value !== (savedConfig.value.deviceOfflineAlerts === true) ||
      deviceBatteryAlerts.value !== (savedConfig.value.deviceBatteryAlerts === true) ||
      serverUrl.value.trim() !== savedConfig.value.serverUrl ||
      topic.value.trim() !== savedConfig.value.topic
  );

  async function save() {
    if (!formValid.value || saving.value || !dirty.value || !ready.value) return;
    saving.value = true;
    error.value = '';
    saved.value = false;
    try {
      const savedProjection = await saveNotifyConfig({
        enabled: enabled.value,
        serverUrl: serverUrl.value.trim(),
        topic: topic.value.trim(),
        healthAlerts: healthAlerts.value,
        deviceOfflineAlerts: deviceOfflineAlerts.value,
        deviceBatteryAlerts: deviceBatteryAlerts.value,
      });
      // Apply the hub's saved projection (defaults filled) as the new draft,
      // and publish it into the hub store so a remount is not stale (H3).
      enabled.value = savedProjection.enabled;
      healthAlerts.value = savedProjection.healthAlerts;
      deviceOfflineAlerts.value = savedProjection.deviceOfflineAlerts;
      deviceBatteryAlerts.value = savedProjection.deviceBatteryAlerts;
      serverUrl.value = savedProjection.serverUrl;
      topic.value = savedProjection.topic;
      store.commit('hub/setNotifyConfig', savedProjection);
      saved.value = true;
      edited.value = false;
      await refreshStatus();
    } catch (err) {
      error.value = err instanceof Error ? err.message : 'Notification settings could not be saved.';
    } finally {
      saving.value = false;
    }
  }

  async function sendTest() {
    if (testBusy.value || dirty.value || !formValid.value || !ready.value) return;
    testBusy.value = true;
    testResult.value = '';
    testError.value = '';
    try {
      const outcome = await sendNotifyTest();
      testResult.value = outcome.sent
        ? 'Test notification sent by the hub.'
        : 'Already sent within the last minute — this duplicate was suppressed, nothing new was transmitted.';
      await refreshStatus();
    } catch (err) {
      testError.value = err instanceof Error ? err.message : 'The test notification could not be sent.';
    } finally {
      testBusy.value = false;
    }
  }

  onMounted(refreshStatus);
</script>

<template>
  <section class="nh-section" aria-labelledby="notifications-heading">
    <header class="nh-section-head">
      <h2 id="notifications-heading">Notifications</h2>
      <p class="nh-help">
        The hub sends alerts through ntfy — automation “Send notification” actions, system-health
        problems and optional device alerts. Nothing is sent until you enable this and save.
      </p>
    </header>

    <p v-if="offline" class="nh-alert is-warn" role="status">
      <UiIcon name="offline" />
      <span>Connect to the hub to change notification settings.</span>
    </p>
    <p v-else-if="!ready" class="nh-alert is-warn" role="status">
      <UiIcon name="warn" />
      <span>Waiting for the hub's saved notification settings before editing.</span>
    </p>

    <form class="nh-stack" @submit.prevent="save">
      <UiCard title="Notification channel" icon="bell" :heading-level="3">
        <div class="nh-stack">
          <UiSettingRow
            label="Send notifications"
            help="Turn the hub's ntfy channel on or off. Automation notifications and the selected alert types use this channel.">
            <UiToggle
              v-model="enabled"
              label="Send notifications"
              :disabled="locked || saving"
              @update:model-value="onEdit" />
          </UiSettingRow>

          <UiField
            label="ntfy server URL"
            for="notify-server-url"
            help="Leave as https://ntfy.sh for the public server, or point at your own ntfy server."
            :error="serverUrlError">
            <input
              id="notify-server-url"
              v-model="serverUrl"
              class="nh-input"
              type="url"
              inputmode="url"
              autocomplete="off"
              spellcheck="false"
              placeholder="https://ntfy.sh"
              :disabled="locked || saving"
              :aria-invalid="serverUrlError ? true : undefined"
              :aria-describedby="serverUrlError ? 'notify-server-url-err' : 'notify-server-url-help'"
              @input="onEdit" />
          </UiField>

          <UiField
            label="Topic"
            for="notify-topic"
            help="Subscribe to this exact topic in the ntfy app. On the public server anyone who guesses the topic can read it — use a long random topic, or self-host."
            :error="topicError">
            <input
              id="notify-topic"
              v-model="topic"
              class="nh-input"
              type="text"
              autocomplete="off"
              spellcheck="false"
              placeholder="e.g. home-alerts-7f3ka9"
              :disabled="locked || saving"
              :aria-invalid="topicError ? true : undefined"
              :aria-describedby="topicError ? 'notify-topic-err' : 'notify-topic-help'"
              @input="onEdit" />
          </UiField>

          <dl v-if="status" class="nh-kv nh-notify-status">
            <dt>Channel</dt>
            <dd>{{ status.configured ? 'Configured' : 'Not configured' }}</dd>
            <dt>Last sent</dt>
            <dd>{{ lastSentLabel }}</dd>
            <dt>Last error</dt>
            <dd>{{ status.lastError === 'send_failed' ? 'Delivery failed (send_failed)' : status.lastError || '—' }}</dd>
            <dt>Sent / suppressed duplicates</dt>
            <dd>{{ status.sentCount }} / {{ status.suppressedCount }}</dd>
          </dl>
          <p v-else class="nh-help">Delivery status unavailable right now.</p>
          <p v-if="healthNotifications" class="nh-help">
            Hub counters since start: {{ healthNotifications.sentCount }} sent,
            {{ healthNotifications.suppressedCount }} duplicate(s) suppressed.
          </p>
        </div>
      </UiCard>

      <UiCard title="Alert types" icon="warn" :heading-level="3">
        <UiSettingRow
          label="System health problems"
          help="Alert when MQTT, storage, integrations or Zigbee2MQTT degrade, and when they recover.">
          <UiToggle
            v-model="healthAlerts"
            label="System health problems"
            :disabled="locked || saving"
            @update:model-value="onEdit" />
        </UiSettingRow>
        <UiSettingRow
          label="Device goes offline"
          help="Alert once when a device goes offline and once when it comes back. Devices already offline when the hub starts are not alerted.">
          <UiToggle
            v-model="deviceOfflineAlerts"
            label="Device goes offline"
            :disabled="locked || saving"
            @update:model-value="onEdit" />
        </UiSettingRow>
        <UiSettingRow
          label="Low battery"
          help="Alert once when a battery drops below 20% and once when it is back at 20% or more. Uses the same threshold as the Home attention list.">
          <UiToggle
            v-model="deviceBatteryAlerts"
            label="Low battery"
            :disabled="locked || saving"
            @update:model-value="onEdit" />
        </UiSettingRow>
      </UiCard>

      <p v-if="error" class="nh-err" role="alert">{{ error }}</p>

      <div class="nh-inline">
        <UiButton type="submit" variant="primary" icon="check" :loading="saving" :disabled="locked || !formValid || saving || !dirty">Save notifications</UiButton>
        <UiButton type="button" icon="bell" :loading="testBusy" :disabled="locked || testBusy || dirty || !formValid" @click="sendTest">Send test</UiButton>
        <span v-if="saved && !error" class="nh-muted" role="status"><UiIcon name="check" /> Saved. Send a test to confirm delivery.</span>
      </div>
      <p v-if="testResult" class="nh-muted" role="status"><UiIcon name="check" /> {{ testResult }}</p>
      <p v-else-if="testError" class="nh-err" role="alert">{{ testError }}</p>
    </form>
  </section>
</template>

<style scoped>
  .nh-notify-status {
    padding: 0.85rem 0 0;
    border-top: var(--nh-border-w) solid var(--nh-border);
  }
</style>
