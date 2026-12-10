<script setup lang="ts">
  /*
   * Exit-lock prompt for panel mode (FEAT-11). Local UI only: the PIN gates leaving the
   * wall panel, not signing in or any hub operation.
   */
  import { ref, watch } from 'vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiDialog from '@/components/ui/UiDialog.vue';

  const props = defineProps<{ open: boolean; error: string }>();
  const emit = defineEmits<{ (e: 'close'): void; (e: 'confirm', pin: string): void }>();

  const pin = ref('');
  watch(
    () => props.open,
    (open) => {
      if (open) pin.value = '';
    },
    { immediate: true }
  );

  function submit() {
    if (pin.value) emit('confirm', pin.value);
  }
</script>

<template>
  <UiDialog :open="open" title="Exit panel?" @close="$emit('close')">
    <p class="nh-muted">Enter the panel PIN to leave the kiosk view.</p>
    <label class="nh-exit-field">
      <span>PIN</span>
      <input
        v-model="pin"
        type="password"
        inputmode="numeric"
        autocomplete="off"
        maxlength="8"
        autofocus
        @keydown.enter.prevent="submit" />
    </label>
    <p v-if="error" class="nh-alert is-danger" role="alert">{{ error }}</p>

    <template #footer>
      <UiButton @click="$emit('close')">Stay on panel</UiButton>
      <UiButton variant="primary" :disabled="!pin" @click="submit">Exit panel</UiButton>
    </template>
  </UiDialog>
</template>

<style scoped>
  .nh-exit-field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.75rem;
    color: var(--nh-text-muted);
  }
  .nh-exit-field input {
    min-height: var(--nh-ctl-h);
    border: var(--nh-border-w) solid var(--nh-border-strong);
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface);
    color: var(--nh-text);
    padding: 0 0.55rem;
    letter-spacing: 0.25em;
  }
</style>
