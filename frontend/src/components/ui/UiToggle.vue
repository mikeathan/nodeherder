<script setup lang="ts">
  /* On/off switch; pending is exposed through aria-busy without changing its appearance. */
  defineProps<{ modelValue: boolean; label: string; disabled?: boolean; pending?: boolean }>();
  defineEmits<{ (e: 'update:modelValue', value: boolean): void }>();
</script>

<template>
  <button
    type="button"
    role="switch"
    class="nh-toggle"
    :aria-checked="modelValue"
    :aria-label="label"
    :aria-busy="pending || undefined"
    :disabled="disabled"
    @click="$emit('update:modelValue', !modelValue)">
    <span class="nh-toggle-knob" />
  </button>
</template>

<style scoped>
  .nh-toggle {
    position: relative;
    display: inline-flex;
    align-items: center;
    width: 2.9rem;
    height: 1.6rem;
    border-radius: 99px;
    border: var(--nh-border-w) solid var(--nh-border-strong);
    background: var(--nh-surface-2);
    cursor: pointer;
    padding: 0;
    flex: none;
    touch-action: manipulation;
    transition: background var(--nh-motion);
  }
  .nh-toggle-knob {
    position: absolute;
    top: 50%;
    left: 0.15rem;
    width: 1.2rem;
    height: 1.2rem;
    border-radius: 50%;
    background: #fff;
    box-shadow: 0 1px 3px rgb(0 0 0 / 0.3);
    transform: translateY(-50%);
    transition: transform var(--nh-motion);
  }
  .nh-toggle[aria-checked='true'] {
    background: var(--nh-accent);
    border-color: var(--nh-accent);
  }
  .nh-toggle[aria-checked='true'] .nh-toggle-knob {
    transform: translate(1.3rem, -50%);
  }
  .nh-toggle:disabled {
    cursor: not-allowed;
  }
  .nh-toggle:disabled:not([aria-busy='true']) {
    opacity: 0.45;
  }
  @media (pointer: coarse) {
    /* Keep the visual pill compact while expanding the hit area toward 44px. */
    .nh-toggle::after {
      content: '';
      position: absolute;
      inset: -0.6rem -0.35rem;
    }
  }
</style>
