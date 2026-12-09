<script setup lang="ts">
  /*
   * Hub-wide settings shared by every browser: the IANA timezone used by schedules and
   * history, and the Zigbee2MQTT base topic. The base topic is saved immediately but
   * applied by a hub restart; the UI states that rather than pretending it is live.
   */
  import { computed, ref, watch } from 'vue';
  import { store } from '@/store';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiField from '@/components/ui/UiField.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';
  import {
    buildHubSettings,
    isValidTimezone,
    mqttBaseTopicError,
    sameHubLocation,
    timezoneOptions,
  } from '@/domain/settings/policy';
  import { DEFAULT_MQTT_BASE_TOPIC } from '@/contracts/settings';
  import type { HubLocationType, HubSettingsType } from '@/types/settings.type';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import HubLocationPicker from './HubLocationPicker.vue';

  const offline = computed(() => store.getters['ws/getConnectionStatus'] !== 'connected');
  const { timezone: savedTimezone } = useHubTimezone();
  const savedBaseTopic = computed(() => store.getters['hub/mqttBaseTopic'] as string);
  const savedLocation = computed(() => store.getters['hub/hubLocation'] as HubLocationType | null);

  const timezone = ref(savedTimezone.value);
  const baseTopic = ref(savedBaseTopic.value);
  /** Tri-state place draft: undefined unchanged, a place picked, null cleared (spec 104). */
  const pickedLocation = ref<HubLocationType | null | undefined>(undefined);
  const error = ref('');
  const saved = ref(false);
  /** True while the user owns the draft, so an external update must not overwrite it. */
  const edited = ref(false);
  /** Payload awaiting the hub's confirmation; only that broadcast proves it was applied. */
  const pending = ref<HubSettingsType | null>(null);

  const zoneOptions = computed(() => {
    const options = timezoneOptions();
    if (!options.some((option) => option.value === timezone.value)) {
      options.unshift({ value: timezone.value, label: timezone.value.replaceAll('_', ' ') });
    }
    return options;
  });

  const baseTopicError = computed(() => (baseTopic.value === savedBaseTopic.value ? null : mqttBaseTopicError(baseTopic.value)));
  const dirty = computed(
    () => timezone.value !== savedTimezone.value || baseTopic.value !== savedBaseTopic.value || pickedLocation.value !== undefined
  );
  const baseTopicChanged = computed(() => baseTopic.value.trim() !== savedBaseTopic.value);

  // Another tab or a reconnect replaces the draft only when the user has not edited it.
  // The confirmation is the hub echoing what was submitted, so the status cannot claim a
  // rejected save was applied.
  watch([savedTimezone, savedBaseTopic, savedLocation], ([zone, topic, location]) => {
    if (error.value || edited.value) return;
    timezone.value = zone;
    baseTopic.value = topic;
    pickedLocation.value = undefined;
    const sent = pending.value;
    // A save that omitted the location leaves the stored place unchanged,
    // so the echo legitimately carries the existing place (review H5).
    const locationMatches = sent !== null && (sent.location === undefined || sameHubLocation(sent.location, location));
    saved.value = sent !== null && sent.timezone === zone && sent.baseTopic === topic && locationMatches;
    if (saved.value) pending.value = null;
  });

  /**
   * The location to send: undefined = leave unchanged, the empty-label value
   * = clear, otherwise the picked place (spec 104).
   */
  function draftLocationPayload(): HubLocationType | undefined {
    if (pickedLocation.value === undefined) return undefined;
    if (pickedLocation.value === null) return { label: '', latitude: 0, longitude: 0 };
    return pickedLocation.value;
  }

  /** Picking the saved place is a no-op; it must not dirty the draft (review N4). */
  function pickLocation(place: HubLocationType) {
    const next = sameHubLocation(place, savedLocation.value) ? undefined : place;
    if (next === pickedLocation.value) return;
    pickedLocation.value = next;
    edited.value = true;
    saved.value = false;
  }

  function clearLocation() {
    if (pickedLocation.value === null) return;
    pickedLocation.value = null;
    edited.value = true;
    saved.value = false;
  }

  function save() {
    if (!isValidTimezone(timezone.value)) {
      error.value = 'Choose a known IANA timezone.';
      return;
    }
    const topicError = mqttBaseTopicError(baseTopic.value);
    if (topicError) {
      error.value = topicError;
      return;
    }
    const locationPayload = draftLocationPayload();
    const next = buildHubSettings(timezone.value, baseTopic.value, locationPayload);
    if (
      next.timezone === savedTimezone.value &&
      next.baseTopic === savedBaseTopic.value &&
      (locationPayload === undefined || sameHubLocation(locationPayload, savedLocation.value))
    )
      return;
    error.value = '';
    // The draft is exactly what was submitted; the next appConfig broadcast may sync it.
    edited.value = false;
    pending.value = next;
    store.dispatch('hub/saveHubSettings', next);
  }
</script>

<template>
  <section class="nh-section" aria-labelledby="hub-settings-heading">
    <header class="nh-section-head">
      <h2 id="hub-settings-heading">Hub &amp; MQTT</h2>
      <p class="nh-help">
        Timezone and broker topic apply to the hub, not only to this browser. MQTT TLS is configured
        with environment variables so credentials never enter the settings file or browser bundle.
      </p>
    </header>

    <p v-if="offline" class="nh-alert is-warn" role="status">
      <UiIcon name="offline" />
      <span>Connect to the hub to change hub settings.</span>
    </p>

    <UiCard title="Time &amp; broker" icon="settingsServer" :heading-level="3">
      <form class="nh-stack" @submit.prevent="save">
        <UiField
          label="Hub timezone"
          for="hub-timezone"
          help="Automation clock times and history labels use this IANA zone. The hub default applies until you save a different one.">
          <UiSelect
            id="hub-timezone"
            :model-value="timezone"
            :options="zoneOptions"
            label="Hub timezone"
            aria-describedby="hub-timezone-help"
            :disabled="offline"
            @update:model-value="timezone = String($event); edited = true; saved = false" />
        </UiField>

        <UiField
          label="Zigbee2MQTT base topic"
          for="mqtt-base-topic"
          :help="`The prefix Zigbee2MQTT publishes under. The default is ${DEFAULT_MQTT_BASE_TOPIC}.`"
          :error="baseTopicError">
          <input
            id="mqtt-base-topic"
            v-model="baseTopic"
            class="nh-input"
            type="text"
            autocomplete="off"
            spellcheck="false"
            :placeholder="DEFAULT_MQTT_BASE_TOPIC"
            :disabled="offline"
            :aria-invalid="!!baseTopicError || undefined"
            :aria-describedby="baseTopicError ? 'mqtt-base-topic-err' : 'mqtt-base-topic-help'"
            @input="edited = true; saved = false" />
        </UiField>

        <UiField
          label="Home location"
          for="hub-location-search"
          help="Pick a town or postcode — sun triggers use it to work out sunrise and sunset. Coordinates are stored by the hub, never typed.">
          <HubLocationPicker
            :saved-place="savedLocation"
            :picked-place="pickedLocation"
            :disabled="offline"
            @pick="pickLocation"
            @clear="clearLocation" />
        </UiField>

        <p v-if="baseTopicChanged" class="nh-alert is-warn" role="status">
          <UiIcon name="info" />
          <span>Changing the base topic takes effect after the hub restarts.</span>
        </p>
        <p v-if="error" class="nh-err" role="alert"><UiIcon name="error" />{{ error }}</p>

        <div class="nh-inline">
          <UiButton type="submit" variant="primary" icon="check" :disabled="offline || !dirty || !!baseTopicError">
            Save hub settings
          </UiButton>
          <span v-if="saved && !error" class="nh-muted" role="status">
            <UiIcon name="check" /> Hub settings saved. Timezone applies now; restart for the base topic.
          </span>
        </div>
      </form>
    </UiCard>

    <p class="nh-help">Display zone: <strong>{{ savedTimezone }}</strong>.</p>
  </section>
</template>
