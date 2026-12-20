<script setup lang="ts">
  /* Segmented presentation picker for Cards, List and Compact automation views. */
  import type { AutomationView } from '@/domain/automation-view';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import type { IconName } from '@/components/ui/icons';

  defineProps<{ modelValue: AutomationView }>();
  const emit = defineEmits<{ (e: 'update:modelValue', value: AutomationView): void }>();

  const options: readonly { value: AutomationView; label: string; icon: IconName; title: string }[] = [
    { value: 'cards', label: 'Cards', icon: 'cards', title: 'Cards: rich grid of automation cards' },
    { value: 'list', label: 'List', icon: 'flow', title: 'List: roomy rows with WHEN → THEN flow' },
    { value: 'compact', label: 'Compact', icon: 'compact', title: 'Compact: dense rows for scanning many automations' },
  ];
</script>

<template>
  <div class="nh-view-switch" role="group" aria-label="Automation view">
    <button
      v-for="opt in options"
      :key="opt.value"
      type="button"
      class="nh-view-switch-btn"
      :class="{ 'is-active': modelValue === opt.value }"
      :aria-pressed="modelValue === opt.value"
      :title="opt.title"
      @click="emit('update:modelValue', opt.value)">
      <UiIcon :name="opt.icon" />
      <span>{{ opt.label }}</span>
    </button>
  </div>
</template>

<style scoped>
  .nh-view-switch {
    display: inline-flex;
    align-items: center;
    gap: 0.15rem;
    padding: 0.2rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: calc(var(--nh-radius-m) + 0.2rem);
    background: color-mix(in srgb, var(--nh-surface-2) 82%, var(--nh-surface));
    box-shadow: inset 0 1px 0 color-mix(in srgb, var(--nh-text) 5%, transparent);
  }
  .nh-view-switch-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.36rem;
    min-height: calc(var(--nh-ctl-h) - 0.35rem);
    padding: 0 0.68rem;
    border: 0;
    border-radius: max(calc(var(--nh-radius-m) - 0.15rem), 0.35rem);
    background: transparent;
    color: var(--nh-text-muted);
    font: 600 0.78rem/1 var(--nh-font-ui);
    white-space: nowrap;
    cursor: pointer;
    transition:
      background var(--nh-motion),
      color var(--nh-motion),
      box-shadow var(--nh-motion),
      transform 80ms;
  }
  .nh-view-switch-btn .nh-ic {
    width: 1.02rem;
    height: 1.02rem;
    flex: none;
  }
  .nh-view-switch-btn:hover:not(.is-active) {
    color: var(--nh-text);
    background: color-mix(in srgb, var(--nh-surface) 60%, transparent);
  }
  .nh-view-switch-btn:active {
    transform: translateY(1px);
  }
  .nh-view-switch-btn.is-active {
    color: var(--nh-accent-contrast);
    background: var(--nh-accent-strong);
    box-shadow:
      0 1px 2px color-mix(in srgb, var(--nh-text) 18%, transparent),
      inset 0 1px 0 color-mix(in srgb, var(--nh-accent-contrast) 24%, transparent);
  }
  .nh-view-switch-btn:focus-visible {
    outline: 2px solid var(--nh-focus);
    outline-offset: 2px;
  }
  @media (pointer: coarse) {
    .nh-view-switch-btn {
      min-height: var(--nh-touch-h);
      min-width: var(--nh-touch-h);
    }
  }
</style>
