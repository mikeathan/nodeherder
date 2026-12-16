<script setup lang="ts">
  import { computed } from 'vue';
  import { useRoute } from 'vue-router';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiPageHeader from '@/components/ui/UiPageHeader.vue';
  import type { IconName } from '@/components/ui/icons';
  import { integrationReturnTarget } from '@/domain/integrations/navigation';

  defineProps<{ title: string; subtitle?: string; icon?: IconName }>();
  const route = useRoute();
  const back = computed(() => integrationReturnTarget(route.query));
</script>

<template>
  <UiPageHeader class="integration-page-heading" :title="title" :back="back.to" :back-label="back.label">
    <template v-if="icon || $slots.icon" #before>
      <span class="integration-hero-icon" aria-hidden="true">
        <slot name="icon"><UiIcon :name="icon" /></slot>
      </span>
    </template>
    <!-- Reserve one subtitle line before metadata arrives; it must not move the section links. -->
    <template #subtitle>
      <span v-if="subtitle">{{ subtitle }}</span>
      <span v-else aria-hidden="true">&nbsp;</span>
    </template>
    <template v-if="$slots.actions" #actions><slot name="actions" /></template>
  </UiPageHeader>
</template>

<style scoped>
  .integration-page-heading :deep(.nh-page-titles) {
    /* Allow the compact Refresh action beside the title on mobile instead of a temporary extra row. */
    flex-basis: 0;
  }
  .integration-hero-icon {
    display: grid;
    place-items: center;
    flex: none;
    width: 3.25rem;
    height: 3.25rem;
    border-radius: var(--nh-radius-l);
    background: var(--nh-accent-soft);
    color: var(--nh-accent);
  }
  .integration-hero-icon :deep(.nh-ic) {
    width: 1.7rem;
    height: 1.7rem;
  }
  .integration-hero-icon :deep(.weather-icon) {
    width: 1.9rem;
    height: 1.9rem;
  }
  @media (max-width: 640px) {
    .integration-hero-icon {
      width: 2.75rem;
      height: 2.75rem;
    }
    .integration-hero-icon :deep(.nh-ic) {
      width: 1.45rem;
      height: 1.45rem;
    }
    .integration-hero-icon :deep(.weather-icon) {
      width: 1.65rem;
      height: 1.65rem;
    }
  }
</style>
