<script setup lang="ts">
  /* Visible On/Off label and switch for one available automation. */
  import UiToggle from '@/components/ui/UiToggle.vue';

  defineProps<{ enabled: boolean; name: string }>();
  const emit = defineEmits<{ (e: 'toggle', enabled: boolean): void }>();
</script>

<template>
  <div class="nh-auto-enable">
    <span class="nh-auto-state" :class="{ 'is-on': enabled }" aria-hidden="true">{{ enabled ? 'On' : 'Off' }}</span>
    <UiToggle :model-value="enabled" :label="`${name} on`" @update:model-value="emit('toggle', $event)" />
  </div>
</template>

<style scoped>
  .nh-auto-enable {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
    flex: none;
  }
  .nh-auto-state {
    min-width: 1.8rem;
    text-align: right;
    font-size: 0.8rem;
    font-weight: 600;
    color: var(--nh-text-muted);
  }
  .nh-auto-state.is-on {
    color: var(--nh-accent-strong);
  }
  @media (pointer: coarse) {
    .nh-auto-enable {
      min-height: var(--nh-touch-h);
    }
  }
</style>
