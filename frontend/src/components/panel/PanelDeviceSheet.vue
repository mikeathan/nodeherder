<script setup lang="ts">
  /*
   * Panel-native device details (spec 073, direction B). The wall card opens this sheet; the sheet
   * exposes one large confirmed control and a route to the full device page. It never duplicates
   * device truth: all reads come from the hub store and all writes use useDeviceCommand.
   */
  import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
  import { RouteName } from '@/types/router';
  import {
    binaryOffValue,
    binaryOnValue,
    exposeDisplayLabel,
    exposeRange,
    formatExposeValue,
    isBinaryOn,
    stateExposeOf,
  } from '@/domain/exposes';
  import { findDevice, presentationStatusOf, useHub } from '@/composables/useHub';
  import { useNow } from '@/composables/useClock';
  import { useDeviceCommand } from '@/composables/useDeviceCommand';
  import { panelStatusLabel } from '@/domain/panel';
  import { PRESENTATION_DETAIL, PRESENTATION_LABEL } from '@/domain/devices/presentation';
  import { isKnownTime } from '@/domain/time';
  import { deviceIcon, exposeIcon } from '@/components/ui/icons';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import RelativeTime from '@/components/ui/RelativeTime.vue';

  const props = defineProps<{
    open: boolean;
    deviceId: string | null;
    expose: string | null;
    roomName: string;
  }>();
  const emit = defineEmits<{ (e: 'close'): void }>();

  const { send, isPending, canControl } = useDeviceCommand();
  const { isConnected } = useHub();
  const sheet = ref<HTMLElement | null>(null);
  const closeButton = ref<HTMLButtonElement | null>(null);
  const draftLevel = ref<number | null>(null);

  const device = computed(() => (props.deviceId ? findDevice(props.deviceId) : undefined));
  const entity = computed(() => (device.value && props.expose ? device.value.exposes[props.expose] : undefined));
  const now = useNow();
  const presentation = computed(() => (device.value ? presentationStatusOf(device.value, now.value) : 'missing'));
  const sw = computed(() => {
    const current = entity.value;
    if (!device.value || !current) return undefined;
    return current.type === 'binary' && current.access_mode !== 'read' ? current : stateExposeOf(device.value);
  });
  const on = computed(() => presentation.value === 'online' && !!sw.value && isBinaryOn(sw.value));
  const pending = computed(() => !!sw.value && isPending(props.deviceId ?? '', sw.value.name));
  const paused = computed(() => presentation.value === 'online' && !isConnected.value);
  const offline = computed(() => presentation.value !== 'online' || !isConnected.value);
  const stateWarn = computed(() =>
    !isConnected.value || ['offline', 'not-reporting', 'missing'].includes(presentation.value)
  );
  const title = computed(() => device.value?.friendly_name ?? props.expose ?? 'Device');
  const entityLabel = computed(() => (entity.value ? exposeDisplayLabel(entity.value) : props.expose ?? ''));
  /** Last-known values stay readable; a device with no reading says so. */
  const hasReading = computed(() => {
    const data = entity.value?.data;
    return data !== null && data !== undefined && data !== '';
  });
  const showValue = computed(() => hasReading.value && presentation.value !== 'unknown');
  const value = computed(() =>
    entity.value && showValue.value ? formatExposeValue(entity.value) : 'No reading yet'
  );
  const kicker = computed(() => {
    if (!sw.value) return 'Reading';
    if (presentation.value !== 'online') return showValue.value ? PRESENTATION_DETAIL['not-reporting'] : 'Reading';
    return on.value ? 'On' : 'Off';
  });
  const lastSeen = computed(() => (device.value && isKnownTime(device.value.last_seen) ? device.value.last_seen : null));
  const statusLabel = computed(() => panelStatusLabel(presentation.value, paused.value));
  const presentationLabel = computed(() =>
    presentation.value === 'missing' ? 'Removed' : PRESENTATION_LABEL[presentation.value]
  );
  const noteIcon = computed(() =>
    !isConnected.value
      ? 'offline'
      : presentation.value === 'not-reporting'
        ? 'warn'
        : presentation.value === 'starting'
          ? 'clock'
          : presentation.value === 'unknown'
            ? 'unknown'
            : 'offline'
  );
  const noteText = computed(() =>
    !isConnected.value ? 'Hub offline.' : `${presentationLabel.value}.`
  );
  const icon = computed(() => (device.value ? deviceIcon(device.value) : exposeIcon(props.expose ?? '', on.value)));
  const brightness = computed(() => device.value?.exposes['brightness']);
  const level = computed(() => {
    if (draftLevel.value !== null) return draftLevel.value;
    return typeof brightness.value?.data === 'number' ? brightness.value.data : 0;
  });
  const maxLevel = computed(() => (brightness.value ? exposeRange(brightness.value)?.max ?? 100 : 100));
  const levelPercent = computed(() => Math.round((level.value / Math.max(1, maxLevel.value)) * 100));
  const hasBrightness = computed(() => !!brightness.value && presentation.value === 'online');

  const focusable = 'button:not([disabled]), a[href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

  function close() {
    emit('close');
  }

  function toggle() {
    const target = sw.value;
    if (!target || !canControl(device.value)) return;
    send(device.value, target.name, isBinaryOn(target) ? binaryOffValue(target) : binaryOnValue(target));
  }

  function previewLevel(event: Event) {
    draftLevel.value = Number((event.target as HTMLInputElement).value);
  }

  function commitLevel() {
    const target = brightness.value;
    if (!target || !device.value || !canControl(device.value) || draftLevel.value === null) return;
    send(device.value, target.name, draftLevel.value);
    draftLevel.value = null;
  }

  function onKeydown(event: KeyboardEvent) {
    if (!props.open) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      close();
      return;
    }
    if (event.key !== 'Tab' || !sheet.value) return;
    const items = Array.from(sheet.value.querySelectorAll<HTMLElement>(focusable));
    if (!items.length) return;
    const first = items[0];
    const last = items[items.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  }

  watch(
    () => [props.open, props.deviceId, props.expose] as const,
    async ([open]) => {
      draftLevel.value = null;
      if (!open) {
        document.body.style.overflow = '';
        return;
      }
      await nextTick();
      closeButton.value?.focus();
      document.body.style.overflow = 'hidden';
    }
  );

  onMounted(() => window.addEventListener('keydown', onKeydown));
  onBeforeUnmount(() => {
    window.removeEventListener('keydown', onKeydown);
    document.body.style.overflow = '';
  });
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="nh-panel-sheet-scrim" @click.self="close">
      <section
        ref="sheet"
        class="nh-panel-sheet"
        role="dialog"
        aria-modal="true"
        :aria-label="`${title} details`">
        <header class="nh-ps-head">
          <span class="nh-ps-ic"><UiIcon :path="icon" /></span>
          <div>
            <h2>{{ title }}</h2>
            <p>{{ roomName }}<template v-if="entityLabel"> · {{ entityLabel }}</template></p>
          </div>
          <button ref="closeButton" type="button" class="nh-ps-close" aria-label="Close details" @click="close">
            <UiIcon name="close" />
          </button>
        </header>

        <div class="nh-ps-body">
          <p class="nh-ps-state" :class="{ 'is-warn': stateWarn }">
            <span class="nh-ps-dot" aria-hidden="true" />
            {{ statusLabel }}<template v-if="lastSeen"> · last seen <RelativeTime :value="lastSeen" /></template>
          </p>

          <div class="nh-ps-hero">
            <div>
              <span class="nh-ps-kicker">{{ kicker }}</span>
              <strong>{{ value }}</strong>
            </div>
            <button
              v-if="sw"
              type="button"
              class="nh-ps-toggle"
              :aria-pressed="on"
              :aria-busy="pending || undefined"
              :disabled="!canControl(device) || paused"
              :aria-label="`Turn ${title} ${on ? 'off' : 'on'}`"
              @click="toggle">
              <UiIcon name="power" />
            </button>
          </div>

          <div v-if="hasBrightness" class="nh-ps-block">
            <label for="nh-ps-level">Brightness <b>{{ levelPercent }} %</b></label>
            <input
              id="nh-ps-level"
              type="range"
              min="1"
              :max="maxLevel"
              :value="level"
              :disabled="!canControl(device) || paused"
              @input="previewLevel"
              @change="commitLevel" />
          </div>

          <p v-if="offline" class="nh-ps-note" role="status">
            <UiIcon :name="noteIcon" />
            {{ noteText }} {{ hasReading ? 'Last-known state.' : 'No reading yet.' }} Controls resume when the device and hub report again.
          </p>

          <div class="nh-ps-actions">
            <RouterLink
              :to="{ name: RouteName.DevicePage, params: { id: deviceId } }"
              class="nh-ps-link is-primary"
              @click="close">
              Open full device
              <UiIcon name="chevronRight" />
            </RouterLink>
            <button type="button" class="nh-ps-link" @click="close">Close</button>
          </div>
          <p class="nh-ps-help">History, settings and diagnostics live on the full device page.</p>
        </div>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
  .nh-panel-sheet-scrim {
    position: fixed;
    inset: 0;
    z-index: 70;
    display: flex;
    justify-content: flex-end;
    background: rgb(5 20 29 / 48%);
  }
  .nh-panel-sheet {
    width: min(27rem, 100vw);
    height: 100dvh;
    max-height: 100dvh;
    display: flex;
    flex-direction: column;
    background: var(--nh-surface);
    color: var(--nh-text);
    box-shadow: -24px 0 70px -30px rgb(0 0 0 / 55%);
    font-family: var(--nh-font-panel);
    font-weight: 300;
    overflow: auto;
  }
  .nh-ps-head {
    display: flex;
    align-items: center;
    gap: 0.8rem;
    padding: 1.1rem 1.1rem 0.9rem;
    border-bottom: var(--nh-border-w) solid var(--nh-border);
    flex: none;
  }
  .nh-ps-ic {
    display: grid;
    place-items: center;
    width: 3rem;
    height: 3rem;
    flex: none;
    border-radius: 50%;
    background: var(--nh-surface-2);
    color: var(--nh-accent);
  }
  .nh-ps-ic .nh-ic {
    width: 1.45rem;
    height: 1.45rem;
  }
  .nh-ps-head h2 {
    font-size: 1.15rem;
    font-weight: 500;
    line-height: 1.2;
    overflow-wrap: anywhere;
  }
  .nh-ps-head p {
    color: var(--nh-text-muted);
    font-size: 0.75rem;
    margin-top: 0.15rem;
  }
  .nh-ps-close {
    display: grid;
    place-items: center;
    width: 2.75rem;
    height: 2.75rem;
    margin-left: auto;
    flex: none;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: 50%;
    background: var(--nh-surface);
    color: var(--nh-text-muted);
    cursor: pointer;
  }
  .nh-ps-close:hover {
    color: var(--nh-text);
  }
  .nh-ps-body {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    padding: 1.1rem;
  }
  .nh-ps-state {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    padding: 0.55rem 0.7rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    font-size: 0.78rem;
  }
  .nh-ps-state.is-warn {
    color: var(--nh-warn);
    background: var(--nh-warn-soft);
  }
  .nh-ps-dot {
    width: 0.45rem;
    height: 0.45rem;
    border-radius: 50%;
    background: var(--nh-ok);
  }
  .nh-ps-state.is-warn .nh-ps-dot {
    background: currentColor;
  }
  .nh-ps-hero {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
  }
  .nh-ps-kicker {
    display: block;
    font-family: var(--nh-font-mono);
    font-size: 0.65rem;
    letter-spacing: 0.12em;
    text-transform: uppercase;
    color: var(--nh-text-muted);
  }
  .nh-ps-hero strong {
    display: block;
    margin-top: 0.2rem;
    font-family: var(--nh-font-panel);
    font-size: 2.2rem;
    line-height: 1;
    font-weight: 400;
    font-variant-numeric: tabular-nums;
  }
  .nh-ps-toggle {
    display: grid;
    place-items: center;
    width: 4.25rem;
    height: 3rem;
    flex: none;
    border: var(--nh-border-w) solid var(--nh-border-strong);
    border-radius: 99px;
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    cursor: pointer;
  }
  .nh-ps-toggle .nh-ic {
    width: 1.35rem;
    height: 1.35rem;
  }
  .nh-ps-toggle[aria-pressed='true'] {
    background: var(--dk-lamp);
    border-color: var(--dk-lamp);
    color: #2b1a00;
  }
  .nh-ps-toggle:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
  .nh-ps-block {
    padding: 0.9rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
  }
  .nh-ps-block label {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
    margin-bottom: 0.65rem;
    font-family: var(--nh-font-mono);
    font-size: 0.65rem;
    letter-spacing: 0.1em;
    text-transform: uppercase;
    color: var(--nh-text-muted);
  }
  .nh-ps-block label b {
    font-family: var(--nh-font-panel);
    font-size: 0.95rem;
    letter-spacing: 0;
    color: var(--nh-text);
  }
  .nh-ps-block input[type='range'] {
    width: 100%;
    min-height: var(--nh-touch-h);
    accent-color: var(--nh-accent);
  }
  .nh-ps-note {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    color: var(--nh-warn);
    font-size: 0.78rem;
  }
  .nh-ps-note .nh-ic {
    width: 1rem;
    height: 1rem;
  }
  .nh-ps-actions {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
  }
  .nh-ps-link {
    flex: 1 1 9rem;
    min-height: var(--nh-touch-h);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.35rem;
    padding: 0 0.8rem;
    border: var(--nh-border-w) solid var(--nh-border-strong);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    color: var(--nh-text);
    font: 500 0.85rem var(--nh-font-ui);
    text-decoration: none;
    cursor: pointer;
  }
  .nh-ps-link.is-primary {
    background: var(--nh-accent);
    border-color: var(--nh-accent);
    color: var(--nh-accent-contrast);
  }
  .nh-ps-help {
    color: var(--nh-text-muted);
    font-size: 0.7rem;
  }
  @media (max-width: 760px) {
    .nh-ps-link {
      flex: none;
      width: 100%;
    }
    .nh-panel-sheet {
      width: 100vw;
      height: 100dvh;
      border-radius: 0;
    }
    .nh-ps-head {
      padding: max(0.9rem, env(safe-area-inset-top)) 1rem 0.8rem;
    }
    .nh-ps-body {
      padding: 0.9rem 1rem max(1rem, env(safe-area-inset-bottom));
    }
    .nh-ps-hero strong {
      font-size: 2rem;
    }
  }
  @media (max-width: 390px) {
    .nh-ps-actions {
      flex-direction: column;
    }
  }
</style>
