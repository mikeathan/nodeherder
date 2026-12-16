<script setup lang="ts">
  import UiIcon from '@/components/ui/UiIcon.vue';
  import type { IconName } from '@/components/ui/icons';

  /** Shared status/current-conditions summary card for integration result pages. */
  withDefaults(
    defineProps<{
      eyebrow?: string;
      title: string;
      subtitle?: string;
      icon?: IconName;
      tone?: 'default' | 'ok' | 'warn' | 'danger' | 'info';
      prominent?: boolean;
    }>(),
    { tone: 'default', prominent: false }
  );
</script>

<template>
  <section
    class="nh-card integration-summary"
    :class="[tone !== 'default' ? `is-${tone}` : undefined, { 'is-prominent': prominent }]">
    <div class="integration-summary-inner">
      <div class="integration-summary-head">
        <span v-if="icon || $slots.icon" class="integration-summary-icon">
          <slot name="icon"><UiIcon :name="icon" /></slot>
        </span>
        <div class="integration-summary-copy">
          <p v-if="eyebrow" class="integration-summary-eyebrow">{{ eyebrow }}</p>
          <h2 class="integration-summary-title">{{ title }}</h2>
          <p v-if="subtitle" class="integration-summary-subtitle">{{ subtitle }}</p>
        </div>
        <div v-if="$slots.aside" class="integration-summary-aside"><slot name="aside" /></div>
      </div>
      <div v-if="$slots.default" class="integration-summary-body"><slot /></div>
      <div v-if="$slots.meta" class="integration-summary-meta"><slot name="meta" /></div>
    </div>
  </section>
</template>

<style scoped>
  .integration-summary.nh-card {
    margin-top: 0;
    min-width: 0;
    --summary-colour: var(--nh-accent);
    --summary-strong: var(--nh-accent-strong);
    --summary-soft: var(--nh-accent-soft);
    background:
      radial-gradient(
        130% 130% at 100% 0%,
        color-mix(in srgb, var(--summary-colour) 13%, transparent),
        transparent 58%
      ),
      var(--nh-surface);
    overflow: visible;
  }
  .integration-summary.is-ok {
    --summary-colour: var(--nh-ok);
    --summary-strong: var(--nh-ok-strong);
    --summary-soft: var(--nh-ok-soft);
  }
  .integration-summary.is-warn {
    --summary-colour: var(--nh-warn);
    --summary-strong: var(--nh-warn-strong);
    --summary-soft: var(--nh-warn-soft);
  }
  .integration-summary.is-danger {
    --summary-colour: var(--nh-danger);
    --summary-strong: var(--nh-danger-strong);
    --summary-soft: var(--nh-danger-soft);
  }
  .integration-summary.is-info {
    --summary-colour: var(--nh-info);
    --summary-strong: var(--nh-info-strong);
    --summary-soft: var(--nh-info-soft);
  }
  .integration-summary-inner {
    display: grid;
    gap: var(--nh-gap);
    padding: var(--nh-space);
    min-width: 0;
  }
  .integration-summary-head {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: 0.75rem;
    min-width: 0;
  }
  .integration-summary-icon {
    display: grid;
    place-items: center;
    flex: none;
    width: 2.75rem;
    height: 2.75rem;
    border-radius: var(--nh-radius-m);
    background: var(--summary-soft);
    color: var(--summary-strong);
    border: var(--nh-border-w) solid color-mix(in srgb, var(--summary-colour) 26%, transparent);
  }
  .integration-summary-icon :deep(.nh-ic) {
    width: 1.35rem;
    height: 1.35rem;
  }
  .integration-summary-copy {
    flex: 1 1 12rem;
    min-width: 0;
  }
  .integration-summary-eyebrow {
    margin: 0 0 0.15rem;
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }
  .integration-summary-title {
    margin: 0;
    font-size: 1.25rem;
    font-weight: 700;
    letter-spacing: -0.01em;
    line-height: 1.25;
    overflow-wrap: anywhere;
  }
  .integration-summary.is-prominent .integration-summary-title {
    font-size: 1.85rem;
    letter-spacing: -0.03em;
  }
  .integration-summary-subtitle {
    margin: 0.2rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.85rem;
    line-height: 1.45;
    overflow-wrap: anywhere;
  }
  .integration-summary-aside {
    flex: 0 1 auto;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 0.35rem;
    margin-left: auto;
    min-width: 0;
    max-width: 100%;
  }
  .integration-summary-aside :deep(.nh-chip) {
    max-width: 100%;
    height: auto;
    padding: 0.2rem 0.55rem;
    white-space: normal;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  .integration-summary-body {
    min-width: 0;
  }
  .integration-summary-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem 0.75rem;
    color: var(--nh-text-muted);
    font-size: 0.78rem;
    line-height: 1.45;
  }
  @media (max-width: 640px) {
    .integration-summary-icon {
      width: 2.4rem;
      height: 2.4rem;
    }
    .integration-summary.is-prominent .integration-summary-title {
      font-size: 1.6rem;
    }
  }
</style>
