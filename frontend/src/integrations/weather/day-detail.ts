import { hoursForDate, weatherHourlyHorizonHours, weatherLabel } from '@/domain/integrations/weather';
import { createZonedTimeFormatter, formatInstant, formatShortCalendarDate } from '@/utils/date.utils';
import { formatQuantity } from '@/utils/units';
import type { WeatherDay, WeatherForecast, WeatherPoint } from '@/types/integrations/weather';
import { dailyWeatherStats, hourlyWeatherStats, type WeatherStat } from './stats';

/** One hourly row in the daily detail, already formatted for display. */
export interface WeatherDayHour {
  id: string;
  time: string;
  /** Raw normalized condition for the shared weather icon. */
  condition: string;
  temperature: string | null;
  precipitation: string | null;
  uv: string | null;
}

/** Presentation model for one daily entry, bounded by the domain hour limit. */
export interface WeatherDayDetail {
  title: string;
  /** Raw condition code for the shared weather icon. */
  condition: string;
  conditionLabel: string;
  /** High / low pair shown as the panel's primary value. */
  primary: string;
  stats: WeatherStat[];
  hours: WeatherDayHour[];
  /** Future hourly coverage in hours; null when the provider supplied none. */
  hourlyHorizonHours: number | null;
}

/** Derived controls for moving between available daily detail views. */
export interface WeatherDayNavigation {
  /** Index into the upcoming daily list, or -1 when the default 24-hour view is shown. */
  selectedIndex: number;
  /** Whether the selected day is today's provider-local calendar date. */
  showingToday: boolean;
  /** Whether a preceding available day exists for the Previous day action. */
  canPreviousDay: boolean;
  /** Whether a following available day exists for the Next day action. */
  canNextDay: boolean;
  /** Whether a Today action can select today's available daily entry. */
  canSelectToday: boolean;
}

/**
 * Derive day navigation state from the upcoming daily list and selected calendar date.
 * Selected dates refer to provider-local dates; absence means the default 24-hour view.
 */
export function weatherDayNavigation(
  daily: readonly WeatherDay[],
  selectedDate: string | null,
  today: string
): WeatherDayNavigation {
  const selectedIndex = selectedDate ? daily.findIndex((day) => day.date === selectedDate) : -1;
  return {
    selectedIndex,
    showingToday: selectedDate === today,
    canPreviousDay: selectedIndex > 0,
    canNextDay: selectedIndex >= 0 && selectedIndex < daily.length - 1,
    canSelectToday: daily.some((day) => day.date === today) && selectedDate !== today,
  };
}

/** Inline detail for one hourly card. */
export interface WeatherHourDetail {
  id: string;
  title: string;
  /** Raw condition code for the shared weather icon. */
  condition: string;
  conditionLabel: string;
  temperature: string | null;
  stats: WeatherStat[];
}

/**
 * Build the bounded presentation for one daily entry. Optional values are omitted rather than
 * rendered as zero; the hourly list comes from `hoursForDate`, which retains provider order.
 */
export function weatherDayDetail(forecast: WeatherForecast, day: WeatherDay): WeatherDayDetail {
  const stats = dailyWeatherStats(day);
  const primaryParts: string[] = [];
  if (day.high != null) primaryParts.push(formatQuantity(day.high, 'temperature', { short: true }));
  if (day.low != null) primaryParts.push(formatQuantity(day.low, 'temperature', { short: true }));

  const hours = weatherHourCards(forecast, hoursForDate(forecast, day.date));

  return {
    title: formatShortCalendarDate(day.date),
    condition: day.condition,
    conditionLabel: weatherLabel(day.condition),
    primary: primaryParts.join(' / '),
    stats,
    hours,
    hourlyHorizonHours: weatherHourlyHorizonHours(forecast),
  };
}

/** Format the hourly cards shared by the next-24-hours and selected-day strips. */
export function weatherHourCards(forecast: WeatherForecast, points: WeatherPoint[]): WeatherDayHour[] {
  const formatter = createZonedTimeFormatter(forecast.timezone);
  return points.map((point) => ({
    id: point.time,
    time: formatInstant(point.time, formatter),
    condition: point.condition,
    temperature: point.temperature == null ? null : formatQuantity(point.temperature, 'temperature', { short: true }),
    precipitation:
      point.precipitation_probability == null ? null : formatQuantity(point.precipitation_probability, 'percent'),
    uv: point.uv == null ? null : `UV ${formatQuantity(point.uv, 'uv')}`,
  }));
}

/** Build the inline detail for one hourly card. */
export function weatherHourDetail(forecast: WeatherForecast, point: WeatherPoint): WeatherHourDetail {
  const formatter = createZonedTimeFormatter(forecast.timezone);
  return {
    id: point.time,
    title: formatInstant(point.time, formatter),
    condition: point.condition,
    conditionLabel: weatherLabel(point.condition),
    temperature: point.temperature == null ? null : formatQuantity(point.temperature, 'temperature'),
    stats: hourlyWeatherStats(point),
  };
}
