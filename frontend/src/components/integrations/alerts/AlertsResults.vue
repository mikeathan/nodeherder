<script setup lang="ts">
  import { computed } from 'vue';
  import UiChip from '@/components/ui/UiChip.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import {
    activeAlertCountLabel,
    alertLevelLabel,
    alertSeverityLabel,
    alertSeverityTone,
  } from '@/domain/integrations/weather-alerts';
  import type { WeatherAlerts } from '@/types/integrations/weather-alerts';
  import { formatLocalDateTime } from '@/utils/date.utils';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import IntegrationSummary from '@/components/integrations/shared/IntegrationSummary.vue';

  const props = defineProps<{ alerts: WeatherAlerts }>();
  const { timezone } = useHubTimezone();
  const warnings = computed(() => props.alerts.warnings);
  const status = computed(() => activeAlertCountLabel(warnings.value.length));
  const stale = computed(() => props.alerts.freshness === 'stale');
  const summaryTone = computed<'ok' | 'warn' | 'danger'>(() => {
    if (!warnings.value.length) return 'ok';
    return warnings.value.some((warning) => alertSeverityTone(warning.severity) === 'severe')
      ? 'danger'
      : 'warn';
  });
  const summaryIcon = computed(() => (warnings.value.length ? 'warn' : 'secure'));
  const summarySubtitle = computed(() =>
    props.alerts.status === 'active' ? 'Warnings in force' : 'Confirmed clear'
  );
  function severityChipTone(severity: string): 'info' | 'warn' | 'danger' | 'muted' {
    switch (alertSeverityTone(severity)) {
      case 'minor':
        return 'info';
      case 'moderate':
        return 'warn';
      case 'severe':
        return 'danger';
      default:
        return 'muted';
    }
  }
</script>

<template>
  <div class="alert-results">
    <IntegrationSummary
      class="alert-summary"
      aria-label="Weather-alert summary"
      eyebrow="Weather alerts"
      :title="status"
      :subtitle="summarySubtitle"
      :icon="summaryIcon"
      :tone="summaryTone">
      <template #aside>
        <UiChip :tone="summaryTone === 'ok' ? 'ok' : summaryTone" :icon="summaryTone === 'ok' ? 'check' : 'warn'">
          {{ summarySubtitle }}
        </UiChip>
      </template>
      <p v-if="!warnings.length" class="alert-clear">No active warnings were returned.</p>
      <p v-if="stale" class="alert-stale" role="status">This alert data is out of date.</p>
      <template #meta>
        <span>Captured {{ formatLocalDateTime(alerts.captured_at, timezone) }}</span>
        <span>Last checked {{ formatLocalDateTime(alerts.last_checked_at, timezone) }}</span>
      </template>
    </IntegrationSummary>

    <article
      v-for="warning in warnings"
      :key="warning.warning_id"
      class="alert-card"
      :data-tone="alertSeverityTone(warning.severity)">
      <header class="alert-card-head">
        <UiChip :tone="severityChipTone(warning.severity)" icon="warn">
          {{ alertSeverityLabel(warning.severity) }} severity
        </UiChip>
        <UiChip :tone="severityChipTone(warning.severity)">{{ alertLevelLabel(warning.level) }} level</UiChip>
        <UiChip v-if="warning.type">{{ warning.type }}</UiChip>
      </header>
      <h2>{{ warning.headline }}</h2>
      <dl class="alert-window">
        <div>
          <dt><UiIcon name="clock" /> From</dt>
          <dd>{{ formatLocalDateTime(warning.valid_from, timezone) }}</dd>
        </div>
        <div>
          <dt><UiIcon name="clock" /> Until</dt>
          <dd>{{ formatLocalDateTime(warning.valid_to, timezone) }}</dd>
        </div>
      </dl>
      <ul v-if="warning.areas.length" class="alert-areas" aria-label="Affected areas">
        <li v-for="area in warning.areas" :key="area">
          <UiChip icon="pin">{{ area }}</UiChip>
        </li>
      </ul>
      <p v-if="warning.description" class="alert-description">{{ warning.description }}</p>
      <section v-if="warning.instruction" class="alert-instruction">
        <h3>What to do</h3>
        <p>{{ warning.instruction }}</p>
      </section>
    </article>

    <p class="alert-attribution">{{ alerts.attribution }}</p>
  </div>
</template>

<style scoped>
  .alert-results {
    display: grid;
    gap: var(--nh-space);
    min-width: 0;
  }
  .alert-clear {
    margin: 0;
    padding: 0.85rem 1rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    font-size: 0.85rem;
  }
  .alert-stale {
    margin: 0.75rem 0 0;
    color: var(--nh-warn-strong);
    font-size: 0.85rem;
  }
  .alert-card {
    display: grid;
    gap: 0.75rem;
    min-width: 0;
    padding: var(--nh-space);
    border: var(--nh-border-w) solid var(--nh-border);
    border-left: 4px solid var(--nh-border);
    border-radius: var(--nh-radius-l);
    background: var(--nh-surface);
    box-shadow: var(--nh-shadow-1);
  }
  .alert-card[data-tone='minor'] {
    border-left-color: var(--nh-info);
  }
  .alert-card[data-tone='moderate'] {
    border-left-color: var(--nh-warn);
  }
  .alert-card[data-tone='severe'] {
    border-left-color: var(--nh-danger);
  }
  .alert-card-head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.45rem;
  }
  .alert-card h2 {
    margin: 0;
    font-size: 1.1rem;
    line-height: 1.35;
  }
  .alert-window {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 11rem), 1fr));
    gap: 0.5rem 1rem;
    margin: 0;
  }
  .alert-window div {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.35rem;
    color: var(--nh-text-muted);
    font-size: 0.85rem;
  }
  .alert-window dt {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
  }
  .alert-window dt :deep(.nh-ic) {
    width: 0.95rem;
    height: 0.95rem;
  }
  .alert-window dd {
    margin: 0;
    color: var(--nh-text);
    font-weight: 600;
  }
  .alert-areas {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .alert-description {
    margin: 0;
    color: var(--nh-text);
    line-height: 1.55;
    font-size: 0.9rem;
  }
  .alert-instruction {
    padding: 0.8rem 0.9rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
  }
  .alert-instruction h3 {
    margin: 0 0 0.35rem;
    font-size: 0.72rem;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--nh-text-muted);
  }
  .alert-instruction p {
    margin: 0;
    line-height: 1.5;
    font-size: 0.9rem;
  }
  .alert-attribution {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
</style>
