<script setup lang="ts">
  import { computed, nextTick, ref, watch } from 'vue';
  import { DAYS_PER_PAGE, useForecastView } from '@/integrations/weather/useForecastView';
  import { weatherHeadline } from '@/integrations/weather/headline';
  import type { WeatherForecast } from '@/types/integrations/weather';
  import { hoursForDate, weatherLabel } from '@/domain/integrations/weather';
  import {
    weatherDayDetail,
    weatherDayNavigation,
    weatherHourCards,
    weatherHourDetail,
  } from '@/integrations/weather/day-detail';
  import { currentWeatherStats } from '@/integrations/weather/stats';
  import { formatQuantity } from '@/utils/units';
  import { calendarDateInZone, formatLocalDateTime } from '@/utils/date.utils';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiPager from '@/components/ui/UiPager.vue';
  import IntegrationPanel from '@/components/integrations/shared/IntegrationPanel.vue';
  import IntegrationSummary from '@/components/integrations/shared/IntegrationSummary.vue';
  import WeatherDayCard from './WeatherDayCard.vue';
  import WeatherIcon from './WeatherIcon.vue';

  const props = defineProps<{ forecast: WeatherForecast }>();
  const { timezone } = useHubTimezone();
  const hourlyPanel = ref<HTMLElement>();
  const hourDetailPanel = ref<HTMLElement>();
  const selectedDate = ref<string | null>(null);
  const selectedHour = ref<string | null>(null);
  const headline = computed(() => weatherHeadline(props.forecast));
  const { page, daily, visibleDays, hourly, pages, firstDay, lastDay } = useForecastView(
    () => props.forecast
  );
  /** Resolve the selected day from the current forecast so a refresh cannot show a stale copy. */
  const selectedDay = computed(() =>
    selectedDate.value ? (daily.value.find((item) => item.date === selectedDate.value) ?? null) : null
  );
  /** Selected-day summary and hourly cards, or null when the default 24-hour view applies. */
  const selectedDetail = computed(() =>
    selectedDay.value ? weatherDayDetail(props.forecast, selectedDay.value) : null
  );
  const currentStats = computed(() => currentWeatherStats(props.forecast));
  const visibleHourPoints = computed(() =>
    selectedDay.value ? hoursForDate(props.forecast, selectedDay.value.date) : hourly.value
  );
  const activeHourCards = computed(() => weatherHourCards(props.forecast, visibleHourPoints.value));
  const selectedHourPoint = computed(() =>
    selectedHour.value ? (visibleHourPoints.value.find((point) => point.time === selectedHour.value) ?? null) : null
  );
  const selectedHourDetail = computed(() =>
    selectedHourPoint.value ? weatherHourDetail(props.forecast, selectedHourPoint.value) : null
  );
  const today = computed(() => calendarDateInZone(props.forecast.evaluated_at, props.forecast.timezone));
  const navigation = computed(() =>
    weatherDayNavigation(daily.value, selectedDate.value, today.value)
  );
  const showingToday = computed(() => navigation.value.showingToday);
  const selectedIndex = computed(() => navigation.value.selectedIndex);
  const canPreviousDay = computed(() => navigation.value.canPreviousDay);
  const canNextDay = computed(() => navigation.value.canNextDay);
  const canSelectToday = computed(() => navigation.value.canSelectToday);
  const selectedDayTitle = computed(() =>
    showingToday.value ? 'Today' : selectedDetail.value?.title ?? ''
  );
  const panelTitle = computed(() =>
    selectedDetail.value ? `Selected day · ${selectedDayTitle.value}` : 'Next 24 hours'
  );
  const currentSubtitle = computed(() => {
    const day = daily.value.find((item) => item.date === today.value);
    const range: string[] = [];
    if (day?.high != null) range.push(`H ${formatQuantity(day.high, 'temperature', { short: true })}`);
    if (day?.low != null) range.push(`L ${formatQuantity(day.low, 'temperature', { short: true })}`);
    const condition = headline.value ? weatherLabel(headline.value.condition) : 'No saved forecast';
    return [condition, ...range].join(' · ');
  });
  const headlineTemperature = computed(() =>
    formatQuantity(headline.value?.temperature, 'temperature')
  );
  // A replaced resource or a day that no longer exists returns to the default hourly view.
  watch(
    () => props.forecast.resource_id,
    () => {
      selectedDate.value = null;
    }
  );
  watch(daily, (days) => {
    if (selectedDate.value && !days.some((day) => day.date === selectedDate.value)) selectedDate.value = null;
  });
  watch(selectedDate, () => {
    selectedHour.value = null;
  });
  watch(visibleHourPoints, (points) => {
    if (selectedHour.value && !points.some((point) => point.time === selectedHour.value)) selectedHour.value = null;
  });
  function scrollBehavior(): ScrollBehavior {
    return typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches
      ? 'auto'
      : 'smooth';
  }
  function scrollToHourlyPanel() {
    void nextTick(() => hourlyPanel.value?.scrollIntoView({ behavior: scrollBehavior(), block: 'start' }));
  }
  function selectDay(date: string) {
    selectedDate.value = selectedDate.value === date ? null : date;
    if (selectedDate.value) scrollToHourlyPanel();
  }
  function moveSelectedDay(offset: number) {
    const index = selectedIndex.value + offset;
    const day = daily.value[index];
    if (!day) return;
    selectedDate.value = day.date;
    page.value = Math.floor(index / DAYS_PER_PAGE);
  }
  function selectToday() {
    const index = daily.value.findIndex((day) => day.date === today.value);
    if (index < 0 || showingToday.value) return;
    selectedDate.value = today.value;
    page.value = Math.floor(index / DAYS_PER_PAGE);
    scrollToHourlyPanel();
  }
  function showNext24Hours() {
    selectedDate.value = null;
    selectedHour.value = null;
    scrollToHourlyPanel();
  }
  function selectHour(time: string) {
    selectedHour.value = selectedHour.value === time ? null : time;
    if (selectedHour.value)
      void nextTick(() => hourDetailPanel.value?.scrollIntoView({ behavior: scrollBehavior(), block: 'nearest' }));
  }
</script>
<template>
  <div class="weather-results">
    <div class="weather-layout">
      <aside class="weather-side">
        <IntegrationSummary
          class="weather-now"
          aria-label="Weather summary"
          :eyebrow="forecast.location"
          :title="headlineTemperature"
          :subtitle="currentSubtitle"
          :tone="forecast.freshness === 'stale' ? 'warn' : 'info'"
          prominent>
          <template #icon>
            <WeatherIcon :condition="headline?.condition" size="xl" />
          </template>
          <WeatherStatGrid :stats="currentStats" compact />
          <p v-if="!forecast.current && headline" class="weather-message" role="status">
            No current observation. Showing {{ headline.label.toLowerCase() }}.
          </p>
          <p v-if="!headline" class="weather-message" role="status">
            No saved forecast. Refresh to retrieve one.
          </p>
          <p v-if="forecast.freshness === 'stale'" class="weather-message is-warn" role="status">
            This forecast is out of date.
          </p>
          <template #meta>
            <span v-if="headline">{{ headline.label }}</span>
            <span>Last refreshed {{ formatLocalDateTime(forecast.captured_at, timezone) }}</span>
            <span>{{ forecast.timezone }}</span>
          </template>
        </IntegrationSummary>
      </aside>

      <div class="weather-main">
        <div ref="hourlyPanel" class="weather-hourly-panel">
          <IntegrationPanel
            class="weather-hourly-card"
            icon="clock"
            :title="panelTitle"
            :meta="selectedDetail ? 'Tap an hour for details' : 'Hourly forecast'">
            <template v-if="selectedDetail" #tools>
              <div class="weather-day-nav" role="group" aria-label="Day navigation">
                <UiButton
                  variant="ghost"
                  size="sm"
                  :disabled="!canSelectToday"
                  @click="selectToday"
                  >Today</UiButton
                >
                <UiButton
                  variant="ghost"
                  size="sm"
                  icon="chevronLeft"
                  label="Previous day"
                  :disabled="!canPreviousDay"
                  @click="moveSelectedDay(-1)" />
                <UiButton
                  variant="ghost"
                  size="sm"
                  icon="chevronRight"
                  label="Next day"
                  :disabled="!canNextDay"
                  @click="moveSelectedDay(1)" />
                <UiButton variant="ghost" size="sm" icon="clock" @click="showNext24Hours"
                  >Next 24 hours</UiButton
                >
              </div>
            </template>

            <template v-if="selectedDetail">
              <div class="weather-day-summary">
                <WeatherIcon :condition="selectedDetail.condition" size="md" />
                <div>
                  <h3 class="weather-day-title">
                    {{ selectedDayTitle }} · {{ selectedDetail.conditionLabel }}
                  </h3>
                  <p v-if="selectedDetail.primary" class="weather-day-primary">{{ selectedDetail.primary }}</p>
                </div>
              </div>
              <WeatherStatGrid :stats="selectedDetail.stats" />
            </template>

            <div
              class="weather-hours"
              role="region"
              :aria-label="selectedDetail ? `Hourly forecast for ${selectedDayTitle}` : 'Hourly forecast'"
              tabindex="0">
              <button
                v-for="item in activeHourCards"
                :key="item.id"
                type="button"
                class="weather-hour"
                :class="{ 'is-selected': selectedHour === item.id }"
                :aria-pressed="selectedHour === item.id"
                @click="selectHour(item.id)">
                <span class="weather-hour-time">{{ item.time }}</span>
                <WeatherIcon :condition="item.condition" size="sm" />
                <strong v-if="item.temperature">{{ item.temperature }}</strong>
                <small v-if="item.precipitation">{{ item.precipitation }} rain</small>
                <small v-if="item.uv">{{ item.uv }}</small>
              </button>
            </div>
            <div v-if="selectedHourDetail" ref="hourDetailPanel" class="weather-hour-detail">
              <div class="weather-hour-detail-main">
                <WeatherIcon :condition="selectedHourDetail.condition" size="md" />
                <div>
                  <h3>
                    {{ selectedHourDetail.title }} · {{ selectedHourDetail.conditionLabel }}
                  </h3>
                  <p v-if="selectedHourDetail.temperature" class="weather-muted">
                    {{ selectedHourDetail.temperature }}
                  </p>
                </div>
              </div>
              <WeatherStatGrid :stats="selectedHourDetail.stats" compact />
              <UiButton variant="ghost" size="sm" @click="selectedHour = null">Hide</UiButton>
            </div>
            <p v-if="selectedDetail && !selectedDetail.hours.length" class="weather-muted" role="status">
              No hourly detail is available for this day.
              <template v-if="selectedDetail.hourlyHorizonHours">
                Hourly data covers the next {{ selectedDetail.hourlyHorizonHours }} hours.
              </template>
            </p>
            <p v-if="!selectedDetail && !hourly.length" class="weather-muted">
              No upcoming hourly forecast is available. Refresh for newer information.
            </p>
          </IntegrationPanel>
        </div>

        <IntegrationPanel
          class="weather-daily"
          icon="schedule"
          :title="`${daily.length}-day forecast`"
          :meta="selectedDetail ? `Selected: ${selectedDayTitle}` : 'Select a day for details'">
          <div class="weather-days" role="region" aria-label="Daily forecast">
            <WeatherDayCard
              v-for="day in visibleDays"
              :key="day.date"
              :day="day"
              :selected="selectedDate === day.date"
              @select="selectDay(day.date)" />
          </div>
          <UiPager
            v-if="pages > 1"
            :page="page + 1"
            :page-count="pages"
            :status="`Days ${firstDay}–${lastDay} of ${daily.length}`"
            label="Daily forecast pages"
            announce-status
            @update:page="page = $event - 1" />
          <p v-if="!daily.length" class="weather-muted">No upcoming daily forecast is available.</p>
        </IntegrationPanel>
      </div>
    </div>
    <p class="weather-attribution">{{ forecast.attribution }}</p>
  </div>
</template>
<style scoped>
  .weather-results {
    display: grid;
    gap: var(--nh-space);
    min-width: 0;
  }
  .weather-layout {
    display: grid;
    grid-template-columns: minmax(16rem, 19rem) minmax(0, 1fr);
    gap: var(--nh-space);
    align-items: start;
    min-width: 0;
  }
  .weather-side {
    position: sticky;
    top: calc(var(--nh-header-h) + var(--nh-space));
    min-width: 0;
  }
  .weather-main {
    display: grid;
    gap: var(--nh-space);
    min-width: 0;
  }
  .weather-now :deep(.integration-summary-title) {
    font-size: 2.5rem;
  }
  .weather-now :deep(.integration-summary-icon) {
    width: 3.5rem;
    height: 3.5rem;
    border-radius: var(--nh-radius-l);
  }
  .weather-now :deep(.integration-summary-icon .weather-icon) {
    width: 2.9rem;
    height: 2.9rem;
  }
  .weather-now :deep(.integration-stat) {
    padding: 0.6rem 0.65rem;
  }
  .weather-message {
    margin: 0.75rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
    line-height: 1.45;
  }
  .weather-message.is-warn {
    color: var(--nh-warn-strong);
  }
  .weather-day-nav {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 0.35rem;
  }
  .weather-day-summary {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.75rem;
    margin-bottom: 0.75rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
  }
  .weather-day-title {
    margin: 0;
    font-size: 0.95rem;
    font-weight: 650;
  }
  .weather-day-primary {
    margin: 0.15rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.85rem;
  }
  .weather-hours {
    display: flex;
    gap: 0.6rem;
    overflow-x: auto;
    scroll-snap-type: x mandatory;
    padding: 0.75rem 0 0.4rem;
    scroll-margin-top: 5rem;
  }
  .weather-hour {
    flex: 0 0 6.75rem;
    display: grid;
    gap: 0.45rem;
    justify-items: center;
    text-align: center;
    padding: 0.75rem 0.6rem;
    border: var(--nh-border-w) solid transparent;
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
    color: inherit;
    font: inherit;
    cursor: pointer;
    scroll-snap-align: start;
  }
  .weather-hour:hover {
    border-color: var(--nh-border-strong);
  }
  .weather-hour:focus-visible {
    outline: 3px solid var(--nh-focus);
    outline-offset: 2px;
  }
  .weather-hour.is-selected {
    border-color: var(--nh-accent);
    box-shadow: 0 0 0 1px var(--nh-accent);
  }
  .weather-hour-time {
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
  .weather-hour strong {
    font-size: 0.95rem;
  }
  .weather-hour small {
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }
  .weather-hour-detail {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.75rem;
    margin-top: 0.65rem;
    padding: 0.75rem;
    border: var(--nh-border-w) solid color-mix(in srgb, var(--nh-accent) 30%, var(--nh-border));
    border-radius: var(--nh-radius-m);
    background: var(--nh-accent-soft);
  }
  .weather-hour-detail-main {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    min-width: 9rem;
  }
  .weather-hour-detail h3 {
    margin: 0;
    font-size: 0.9rem;
  }
  .weather-hour-detail :deep(.integration-stats) {
    flex: 1 1 18rem;
  }
  .weather-muted {
    margin: 0.6rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
  }
  .weather-days {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 8rem), 1fr));
    gap: 0.65rem;
    margin-bottom: 0.25rem;
  }
  .weather-daily :deep(.ui-pager) {
    margin-top: 0.85rem;
  }
  .weather-attribution {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
  .weather-hourly-panel {
    scroll-margin-top: calc(var(--nh-header-h) + var(--nh-space));
    min-width: 0;
  }
  @media (max-width: 900px) {
    .weather-layout {
      grid-template-columns: minmax(0, 1fr);
    }
    .weather-side {
      position: static;
    }
  }
  @media (max-width: 700px) {
    .weather-hour {
      flex: 0 0 calc((100% - 1.2rem) / 3);
      padding: 0.65rem 0.45rem;
    }
    .weather-days {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .weather-day-nav {
      justify-content: flex-start;
    }
  }
</style>
