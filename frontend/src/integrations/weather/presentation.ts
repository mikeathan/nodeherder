import { markRaw, defineAsyncComponent } from 'vue';
const WeatherResults = defineAsyncComponent(() => import('./Results.vue'));
const SourceIcon = defineAsyncComponent(() => import('./SourceIcon.vue'));
import type {
  IntegrationPresenter,
  IntegrationResource,
  IntegrationSourcePresentation,
  IntegrationTilePresentation,
  SourceIcon,
  SourceRow,
} from '../types';
import type { IconName } from '@/components/ui/icons';
import type { WeatherForecast } from '@/types/integrations/weather';
import type { ConnectionInstance, ProviderDefinition } from '@/types/integrations';
import { weatherHelp } from './help';
import { formatQuantity } from '@/utils/units';
import { serviceHomeURL } from '@/domain/integrations/service-links';
import { weatherLabel } from '@/domain/integrations/weather';
import { weatherHeadline, weatherHeadlineValue } from './headline';
import { calendarDateInZone, formatLocalDateTime } from '@/utils/date.utils';

const MetricIcon = markRaw(defineAsyncComponent(() => import('@/components/ui/UiIcon.vue')));

/** Build a capability-owned metric icon for the compact Home card. */
function metricIcon(name: IconName): SourceIcon {
  return { component: MetricIcon, props: { name } };
}

/** The local-day summary and next-hour point used by both Panel rows and compact Home tiles. */
function forecastReadings(forecast: WeatherForecast) {
  const today = calendarDateInZone(forecast.evaluated_at, forecast.timezone);
  const day = forecast.daily.find((value) => value.date === today);
  const now = Date.parse(forecast.evaluated_at);
  const upcoming = forecast.hourly.find(
    (point) => Date.parse(point.time) > now && Date.parse(point.time) <= now + 3600000
  );
  const rain = forecast.freshness === 'fresh' ? upcoming?.precipitation_probability ?? null : null;
  return { day, rain };
}

/** Compact tile for the current forecast headline; missing data never becomes a zero value. */
function weatherTile(headline: ReturnType<typeof weatherHeadline>): IntegrationTilePresentation {
  if (!headline) {
    return {
      label: 'Weather',
      value: '—',
      tag: { label: 'No forecast', tone: 'warn' },
      accent: 'info',
      tone: 'warn',
    };
  }
  const temperature =
    headline.temperature != null ? formatQuantity(headline.temperature, 'temperature', { short: true }) : '';
  const condition = headline.condition ? weatherLabel(headline.condition) : '';
  return {
    label: 'Weather',
    value: temperature || condition || '—',
    ...(temperature && condition ? { note: condition } : {}),
    accent: 'info',
  };
}

/** Format one temperature bound with the shared short-unit formatter. */
function shortTemperature(value: number | null): string {
  return formatQuantity(value, 'temperature', { short: true });
}

/** Legacy/Panel text for the temperature range; missing bounds stay explicit. */
function highLowValue(high: number | null, low: number | null): string {
  const parts: string[] = [];
  if (high != null) parts.push(`H ${shortTemperature(high)}`);
  if (low != null) parts.push(`L ${shortTemperature(low)}`);
  return parts.join(' · ') || '—';
}

/** Compact high/low tile: pair it when both bounds exist, otherwise name the available bound. */
function highLowTile(high: number | null, low: number | null): IntegrationTilePresentation {
  if (high != null && low != null)
    return { label: 'High / Low', value: shortTemperature(high), unit: `/ ${shortTemperature(low)}`, accent: 'temp' };
  if (high != null) return { label: 'High / Low', value: shortTemperature(high), note: 'High', accent: 'temp' };
  if (low != null) return { label: 'High / Low', value: shortTemperature(low), note: 'Low', accent: 'temp' };
  return { label: 'High / Low', value: '—', accent: 'temp' };
}

/** Build one individual Home reading source with a shared forecast context. */
function readingSource(
  instance: ConnectionInstance,
  resource: IntegrationResource,
  context: Pick<IntegrationSourcePresentation, 'origin' | 'status' | 'checked' | 'warning' | 'error'>,
  kind: 'weather_high_low' | 'weather_rain' | 'weather_uv',
  title: string,
  iconName: IconName,
  value: string,
  tile: IntegrationTilePresentation
): IntegrationSourcePresentation {
  return {
    ...context,
    reference: { kind, instance_id: instance.id, resource_id: resource.resource_id },
    title,
    icon: metricIcon(iconName),
    value,
    colour: null,
    rows: [],
    tile,
  };
}

/** Compact card metrics for Panel rows: today's range, next-hour rain chance and daily maximum UV. */
function metricRows(forecast: WeatherForecast): SourceRow[] {
  const { day, rain } = forecastReadings(forecast);
  const rows: SourceRow[] = [];
  if (day?.high != null || day?.low != null) {
    rows.push({
      id: 'range',
      title: 'High / Low',
      value: highLowValue(day.high, day.low),
      colour: null,
      icon: metricIcon('weatherTemperature'),
    });
  }
  if (rain != null)
    rows.push({
      id: 'rain',
      title: 'Rain chance',
      value: formatQuantity(rain, 'percent'),
      colour: null,
      icon: metricIcon('weatherRain'),
    });
  if (day?.uv_max != null)
    rows.push({
      id: 'uv',
      title: 'UV max',
      value: formatQuantity(day.uv_max, 'uv'),
      colour: null,
      icon: metricIcon('weatherSun'),
    });
  return rows;
}

function sources(instance: ConnectionInstance, resource: IntegrationResource): IntegrationSourcePresentation[] {
  if (resource.contract_version !== 'weather_forecast/v1') return [];
  const headline = weatherHeadline(resource);
  let status = 'Forecast';
  if (!headline) status = 'No saved forecast';
  else if (resource.freshness === 'stale') status = 'Needs refreshing';
  if (!instance.enabled) status = 'Disabled';
  if (instance.last_error) status = instance.last_error.message;
  const origin = resource.location || instance.name;
  const warning = !instance.enabled || !!instance.last_error || resource.freshness === 'stale' || !headline;
  const context = {
    origin,
    status,
    checked: formatLocalDateTime(resource.captured_at),
    warning,
    error: !!instance.last_error,
  };
  const { day, rain } = forecastReadings(resource);
  const high = day?.high ?? null;
  const low = day?.low ?? null;
  const rainValue = formatQuantity(rain, 'percent');
  const uvValue = formatQuantity(day?.uv_max, 'uv');
  return [
    {
      ...context,
      reference: { kind: 'weather', instance_id: instance.id, resource_id: resource.resource_id },
      title: 'Weather',
      icon: { component: markRaw(SourceIcon), props: { condition: headline?.condition } },
      value: weatherHeadlineValue(headline),
      colour: null,
      rows: metricRows(resource),
      tile: weatherTile(headline),
    },
    readingSource(
      instance,
      resource,
      context,
      'weather_high_low',
      'High / Low',
      'weatherTemperature',
      highLowValue(high, low),
      highLowTile(high, low)
    ),
    readingSource(
      instance,
      resource,
      context,
      'weather_rain',
      'Rain chance',
      'weatherRain',
      rainValue,
      { label: 'Rain chance', value: rainValue, accent: 'humidity' }
    ),
    readingSource(
      instance,
      resource,
      context,
      'weather_uv',
      'UV max',
      'weatherSun',
      uvValue,
      { label: 'UV max', value: uvValue, accent: 'light' }
    ),
  ];
}
/** Weather owns its reference type, summaries, icon and forecast results component. */
export const weatherPresenter: IntegrationPresenter = {
  setup: weatherSetup,
  contractVersion: 'weather_forecast/v1',
  integrationType: 'weather',
  help: weatherHelp,
  widget: weatherWidget,
  sourceKinds: {
    weather: { title: 'Weather', requiresService: false },
    weather_high_low: { title: 'High / Low', requiresService: false },
    weather_rain: { title: 'Rain chance', requiresService: false },
    weather_uv: { title: 'UV max', requiresService: false },
  },
  sources,
  icon: () => ({ component: markRaw(SourceIcon), props: {} }),
  results: markRaw(WeatherResults),
};

function weatherWidget(instance: ConnectionInstance) {
  const source = instance.resources.flatMap((resource) => sources(instance, resource))[0];
  return {
    remaining: 0,
    remainingLabel: 'more results',
    status: source?.status ?? 'Waiting for weather',
    checked: source?.checked ?? null,
    icon: source?.icon ?? { component: markRaw(SourceIcon), props: {} },
    rows: source
      ? [
          {
            id: source.reference.resource_id,
            name: source.title,
            colour: null,
            nextDateISO: null,
            date: source.value,
          },
        ]
      : [],
  };
}

function weatherSetup(provider: ProviderDefinition) {
  const keys: Record<string, string> = {
    met_office: 'https://datahub.metoffice.gov.uk/docs/getting-started',
    weatherapi: 'https://www.weatherapi.com/signup.aspx',
  };
  const notices = [
    'Choose a location to send to the selected weather provider. Refreshes run manually or on the saved schedule.',
  ];
  const services = [];
  if (provider.setup.search.base_url)
    services.push({ label: 'Location search', url: serviceHomeURL(provider.setup.search.base_url) });
  if (provider.setup.search.postcode)
    services.push({ label: 'UK postcode search', url: serviceHomeURL(provider.setup.search.postcode.base_url) });
  if (provider.id === 'met_office') notices.push('UK locations only. Save the DataHub API key before searching.');
  if (provider.id === 'open_meteo') notices.push('Free hosted access is for non-commercial use.');
  return {
    title: 'Set up weather',
    sectionTitle: 'Your location',
    defaultName: 'Weather',
    searchLabel: provider.id === 'met_office' ? 'UK town or postcode' : 'Town or postcode',
    searchPlaceholder: provider.id === 'met_office' ? 'For example Sheffield or S8 9ED' : 'For example Sheffield',
    noResults:
      provider.id === 'met_office'
        ? 'No UK location was found. Met Office weather covers the United Kingdom; try a UK town or postcode.'
        : 'No location was found. Try a different town or postcode.',
    searchButton: 'Find location',
    choiceLabel: 'Choose your location',
    choicePlaceholder: 'Select a location',
    searchMaxLength: 120,
    autocomplete: 'off',
    notice: notices.join(' '),
    keyURL: keys[provider.id],
    providerURL: serviceHomeURL(provider.base_url),
    services,
  };
}
