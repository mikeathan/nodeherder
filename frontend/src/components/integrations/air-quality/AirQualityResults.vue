<script setup lang="ts">
  import { computed } from 'vue';
  import UiChip from '@/components/ui/UiChip.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import type { IconName } from '@/components/ui/icons';
  import {
    airQualityCategoryLabel,
    airQualityCategoryTone,
    airQualityIndexFamilyLabel,
    currentAirQualityPoint,
    pollenReadings,
    upcomingAirQualityHours,
  } from '@/domain/integrations/air-quality';
  import type { AirQualityForecast } from '@/types/integrations/air-quality';
  import { createZonedTimeFormatter, formatInstant, formatLocalDateTime } from '@/utils/date.utils';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import { formatQuantity } from '@/utils/units';
  import IntegrationPanel from '@/components/integrations/shared/IntegrationPanel.vue';
  import IntegrationStatGrid from '@/components/integrations/shared/IntegrationStatGrid.vue';
  import IntegrationSummary from '@/components/integrations/shared/IntegrationSummary.vue';

  const props = defineProps<{ forecast: AirQualityForecast }>();
  const { timezone } = useHubTimezone();
  const current = computed(() => currentAirQualityPoint(props.forecast));
  const categoryLabel = computed(() => airQualityCategoryLabel(props.forecast.category));
  const tone = computed(() => airQualityCategoryTone(props.forecast.category));
  const familyLabel = computed(() => airQualityIndexFamilyLabel(props.forecast.index_family));
  const summaryTone = computed<'default' | 'ok' | 'info' | 'warn' | 'danger'>(() => {
    switch (tone.value) {
      case 'good':
        return 'ok';
      case 'fair':
        return 'info';
      case 'moderate':
        return 'warn';
      case 'poor':
        return 'danger';
      default:
        return 'default';
    }
  });
  const chipTone = computed<'ok' | 'info' | 'warn' | 'danger' | 'muted'>(() => {
    switch (tone.value) {
      case 'good':
        return 'ok';
      case 'fair':
        return 'info';
      case 'moderate':
        return 'warn';
      case 'poor':
        return 'danger';
      default:
        return 'muted';
    }
  });
  const indexValue = computed(() => formatQuantity(props.forecast.index, 'aqi'));

  const pollutants = computed(() => {
    const point = current.value;
    if (!point) return [];
    const values: { id: string; label: string; value: number | null; icon: IconName }[] = [
      { id: 'pm2_5', label: 'PM2.5', value: point.pm2_5, icon: 'weatherParticle' },
      { id: 'pm10', label: 'PM10', value: point.pm10, icon: 'weatherParticle' },
      { id: 'ozone', label: 'Ozone', value: point.ozone, icon: 'weatherAir' },
      { id: 'nitrogen_dioxide', label: 'NO₂', value: point.nitrogen_dioxide, icon: 'weatherAir' },
      { id: 'sulphur_dioxide', label: 'SO₂', value: point.sulphur_dioxide, icon: 'weatherAir' },
      { id: 'carbon_monoxide', label: 'CO', value: point.carbon_monoxide, icon: 'weatherAir' },
    ];
    return values.flatMap((item) =>
      item.value == null ? [] : [{ ...item, value: formatQuantity(item.value, 'pollutant') }]
    );
  });

  const pollens = computed(() =>
    pollenReadings(props.forecast.pollen).map((item) => ({
      id: item.key,
      label: item.label,
      value: formatQuantity(item.value, 'pollen'),
      icon: 'weatherPollen' as IconName,
    }))
  );

  const hourly = computed(() => {
    const formatter = createZonedTimeFormatter(props.forecast.timezone);
    return upcomingAirQualityHours(props.forecast).map((point) => ({
      id: point.time,
      time: formatInstant(point.time, formatter),
      pm25: point.pm2_5 == null ? null : formatQuantity(point.pm2_5, 'pollutant'),
      pm10: point.pm10 == null ? null : formatQuantity(point.pm10, 'pollutant'),
    }));
  });
</script>

<template>
  <div class="aq-results">
    <IntegrationSummary
      class="aq-summary"
      aria-label="Air quality summary"
      eyebrow="Air quality"
      :title="indexValue"
      :subtitle="`${familyLabel} · ${categoryLabel}`"
      icon="weatherAir"
      :tone="summaryTone"
      prominent>
      <template #aside><UiChip :tone="chipTone" icon="weatherAir">{{ categoryLabel }}</UiChip></template>
      <p v-if="forecast.freshness === 'stale'" class="aq-stale" role="status">
        This air-quality data is out of date.
      </p>
      <template #meta>
        <span>{{ forecast.location }} · {{ forecast.timezone }}</span>
        <span>Captured {{ formatLocalDateTime(forecast.captured_at, timezone) }}</span>
        <span>Last checked {{ formatLocalDateTime(forecast.last_checked_at, timezone) }}</span>
      </template>
    </IntegrationSummary>

    <IntegrationPanel
      v-if="pollutants.length"
      icon="weatherAir"
      title="Pollutants"
      meta="Current snapshot">
      <IntegrationStatGrid :stats="pollutants" />
    </IntegrationPanel>
    <p v-else class="aq-muted">No pollutant values were returned.</p>

    <IntegrationPanel v-if="pollens.length" icon="leaf" title="Pollen">
      <IntegrationStatGrid :stats="pollens" />
    </IntegrationPanel>

    <IntegrationPanel icon="clock" title="Next 24 hours" meta="PM2.5 and PM10">
      <div class="aq-hours" role="region" aria-label="Hourly air quality" tabindex="0">
        <article v-for="item in hourly" :key="item.id" class="aq-hour">
          <span class="aq-hour-time">{{ item.time }}</span>
          <UiIcon name="weatherAir" class="aq-hour-icon" />
          <small v-if="item.pm25">PM2.5 {{ item.pm25 }}</small>
          <small v-if="item.pm10">PM10 {{ item.pm10 }}</small>
        </article>
      </div>
      <p v-if="!hourly.length" class="aq-muted">No upcoming hourly air quality is available.</p>
    </IntegrationPanel>

    <p class="aq-attribution">{{ forecast.attribution }}</p>
  </div>
</template>

<style scoped>
  .aq-results {
    display: grid;
    gap: var(--nh-space);
    min-width: 0;
  }
  .aq-stale {
    margin: 0.75rem 0 0;
    color: var(--nh-warn-strong);
    font-size: 0.85rem;
  }
  .aq-muted {
    margin: 0.5rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
  }
  .aq-attribution {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
  .aq-hours {
    display: flex;
    gap: 0.6rem;
    overflow-x: auto;
    scroll-snap-type: x mandatory;
    padding-bottom: 0.35rem;
  }
  .aq-hour {
    flex: 0 0 7.25rem;
    display: grid;
    gap: 0.4rem;
    padding: 0.75rem 0.6rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
    text-align: center;
    scroll-snap-align: start;
  }
  .aq-hour > small {
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }
  .aq-hour-time {
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
  .aq-hour-icon {
    width: 1.3rem;
    height: 1.3rem;
    margin: 0 auto;
    color: var(--nh-text-muted);
  }
  @media (max-width: 700px) {
    .aq-hour {
      flex: 0 0 calc((100% - 1.2rem) / 3);
      padding: 0.65rem 0.45rem;
    }
  }
</style>
