<script setup lang="ts">
  /*
   * Panel kiosk settings (FEAT-11): screen wake lock and an optional exit PIN. The PIN is
   * a local deterrent, not authentication; it is hashed when saved and never sent to the hub.
   */
  import { computed, ref, watch } from 'vue';
  import {
    EXIT_PIN_MAX_LENGTH,
    EXIT_PIN_MIN_LENGTH,
    isValidExitPin,
    type PanelKioskSettings,
  } from '@/domain/panel-kiosk';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiDialog from '@/components/ui/UiDialog.vue';

  const props = defineProps<{
    open: boolean;
    settings: PanelKioskSettings;
    wakeLockSupported: boolean;
    wakeLockActive: boolean;
    wakeLockError: string | null;
    /** Parent-side save/verification error; reset when the dialog opens. */
    error: string;
  }>();
  const emit = defineEmits<{
    (e: 'close'): void;
    (e: 'save', value: { wakeLock: boolean; exitPin?: string | null; currentPin?: string }): void;
  }>();

  const wakeLock = ref(true);
  const pin = ref('');
  const currentPin = ref('');
  const removePin = ref(false);
  const validationError = ref('');
  const displayError = computed(() => validationError.value || props.error);

  watch(
    () => props.open,
    (open) => {
      if (!open) return;
      wakeLock.value = props.settings.wakeLock;
      pin.value = '';
      currentPin.value = '';
      removePin.value = false;
      validationError.value = '';
    },
    { immediate: true }
  );

  function save() {
    validationError.value = '';
    const changingPin = Boolean(pin.value) || removePin.value;
    if (changingPin && props.settings.exitPinHash && !currentPin.value) {
      validationError.value = 'Enter the current PIN before changing the exit lock.';
      return;
    }
    if (removePin.value) {
      emit('save', { wakeLock: wakeLock.value, exitPin: null, currentPin: currentPin.value });
      return;
    }
    if (pin.value && !isValidExitPin(pin.value)) {
      validationError.value = `Use ${EXIT_PIN_MIN_LENGTH}–${EXIT_PIN_MAX_LENGTH} digits.`;
      return;
    }
    emit(
      'save',
      pin.value
        ? { wakeLock: wakeLock.value, exitPin: pin.value, currentPin: currentPin.value }
        : { wakeLock: wakeLock.value }
    );
  }
</script>

<template>
  <UiDialog :open="open" title="Panel kiosk" @close="$emit('close')">
    <p class="nh-muted">
      These settings live in this browser only. They keep the wall panel awake and make it
      harder to leave the panel by accident.
    </p>

    <fieldset class="nh-kiosk-group">
      <legend>Screen</legend>
      <label class="nh-kiosk-row">
        <input v-model="wakeLock" type="checkbox" :disabled="!wakeLockSupported" />
        <span>
          <b>Keep the screen awake</b>
          <small v-if="wakeLockSupported">Requested while the panel is visible; browsers may still release it.</small>
          <small v-else>This browser does not offer the Screen Wake Lock API. Use HTTPS or a current browser.</small>
        </span>
      </label>
      <p v-if="wakeLockSupported && wakeLockError" class="nh-alert is-warn" role="status">{{ wakeLockError }}</p>
      <p v-else-if="wakeLockSupported && wakeLockActive" class="nh-kiosk-status">Screen wake lock is active.</p>
    </fieldset>

    <fieldset class="nh-kiosk-group">
      <legend>Exit lock</legend>
      <p class="nh-muted">
        Require a PIN before the panel returns to the rest of the app. This is a local
        deterrent, not account security; clearing site data removes it.
      </p>
      <label class="nh-kiosk-field">
        <span>{{ settings.exitPinHash ? 'Replace PIN' : 'Set PIN' }}</span>
        <input
          v-model="pin"
          type="password"
          inputmode="numeric"
          autocomplete="new-password"
          :maxlength="EXIT_PIN_MAX_LENGTH"
          :disabled="removePin"
          :placeholder="`${EXIT_PIN_MIN_LENGTH}–${EXIT_PIN_MAX_LENGTH} digits`" />
      </label>
      <p v-if="settings.exitPinHash" class="nh-kiosk-status">
        Exit lock is on.
        <button type="button" class="nh-link" @click="removePin = !removePin; pin = ''">
          {{ removePin ? 'Keep the current PIN' : 'Remove exit PIN' }}
        </button>
      </p>
      <label v-if="settings.exitPinHash" class="nh-kiosk-field">
        <span>Current PIN</span>
        <input
          v-model="currentPin"
          type="password"
          inputmode="numeric"
          autocomplete="current-password"
          :maxlength="EXIT_PIN_MAX_LENGTH" />
      </label>
      <p v-if="removePin" class="nh-alert is-warn">The exit PIN will be removed when you save.</p>
      <p v-if="displayError" class="nh-alert is-danger" role="alert">{{ displayError }}</p>
    </fieldset>

    <template #footer>
      <UiButton @click="$emit('close')">Cancel</UiButton>
      <UiButton variant="primary" @click="save">Save kiosk settings</UiButton>
    </template>
  </UiDialog>
</template>

<style scoped>
  .nh-kiosk-group {
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    padding: 0.65rem 0.75rem 0.75rem;
    margin: 0;
  }
  .nh-kiosk-group legend {
    font-size: 0.78rem;
    font-weight: 650;
    padding: 0 0.25rem;
  }
  .nh-kiosk-row {
    display: flex;
    align-items: flex-start;
    gap: 0.55rem;
    font-size: 0.85rem;
  }
  .nh-kiosk-row span {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }
  .nh-kiosk-row small {
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }
  .nh-kiosk-field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.75rem;
    color: var(--nh-text-muted);
  }
  .nh-kiosk-field input {
    min-height: var(--nh-ctl-h);
    border: var(--nh-border-w) solid var(--nh-border-strong);
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface);
    color: var(--nh-text);
    padding: 0 0.55rem;
  }
  .nh-kiosk-status {
    font-size: 0.75rem;
    color: var(--nh-text-muted);
  }
  .nh-link {
    background: none;
    border: 0;
    padding: 0;
    color: var(--nh-accent);
    text-decoration: underline;
    cursor: pointer;
    font: inherit;
  }
</style>
