/**
 * Display-time formatting shared by history, console and presence surfaces.
 *
 * The hub's `hub.timezone` is a household preference, not browser state: every
 * viewer should see the same clock time for the same instant. Formatters are cached
 * per locale/zone/options because constructing `Intl.DateTimeFormat` is expensive
 * and history charts build many labels.
 */

let displayTimeZone: string | undefined;
const formatterCache = new Map<string, Intl.DateTimeFormat>();

/** Normalise an untrusted saved value; blank or non-string means "browser zone". */
function normalizeZone(zone: string | null | undefined): string | undefined {
  const value = typeof zone === 'string' ? zone.trim() : '';
  return value === '' ? undefined : value;
}

/** Drop an invalid IANA name so a corrupt record cannot make every formatter throw. */
function validZone(zone: string | null | undefined): string | undefined {
  const value = normalizeZone(zone);
  if (!value) return undefined;
  try {
    new Intl.DateTimeFormat(undefined, { timeZone: value });
    return value;
  } catch {
    return undefined;
  }
}

/**
 * Set the zone used by the formatter helpers. Called when the app config loads or
 * changes; an empty value restores the viewer's browser zone.
 *
 * @param zone IANA zone name from `hub.timezone`, or null/undefined to reset.
 */
export function setDisplayTimeZone(zone?: string | null): void {
  const next = validZone(zone);
  if (next === displayTimeZone) return;
  displayTimeZone = next;
  formatterCache.clear();
}

/** The active IANA zone, or undefined when formatting follows the browser. */
export function getDisplayTimeZone(): string | undefined {
  return displayTimeZone;
}

/**
 * Label for a "times shown in …" caption. Falls back to the browser zone so the
 * caption never renders empty for a legacy config.
 */
export function displayTimeZoneLabel(): string {
  return displayTimeZone ?? Intl.DateTimeFormat().resolvedOptions().timeZone;
}

/**
 * Keep clock fields on a 24-hour cycle unless the caller chose one.
 *
 * The app prints a 24-hour clock in every surface; without an explicit cycle Intl follows
 * the viewer's locale, so an en-US browser would render "10:00 AM" beside 24-hour labels
 * from the other surfaces. Callers that genuinely want 12-hour output pass `hour12` or
 * `hourCycle` and keep it.
 */
function fixedClockOptions(options: Intl.DateTimeFormatOptions): Intl.DateTimeFormatOptions {
  const hasClock =
    options.hour !== undefined ||
    options.minute !== undefined ||
    options.second !== undefined ||
    options.timeStyle !== undefined;
  if (!hasClock || options.hour12 !== undefined || options.hourCycle !== undefined) return options;
  return { ...options, hourCycle: 'h23' };
}

function cachedFormatter(
  zone: string | undefined,
  options: Intl.DateTimeFormatOptions,
  locale?: string
): Intl.DateTimeFormat {
  const resolved = fixedClockOptions(options);
  const key = `${locale ?? ''}|${zone ?? ''}|${JSON.stringify(resolved)}`;
  const cached = formatterCache.get(key);
  if (cached) return cached;

  const formatter = new Intl.DateTimeFormat(locale, zone ? { ...resolved, timeZone: zone } : resolved);
  formatterCache.set(key, formatter);
  return formatter;
}

/**
 * Return a cached formatter explicitly bound to `zone`.
 *
 * Components that need reactivity derive the zone from `useHubTimezone` and include
 * it in their computed; this avoids relying on the module-global display zone.
 */
export function zonedFormatter(
  zone: string,
  options: Intl.DateTimeFormatOptions,
  locale?: string
): Intl.DateTimeFormat {
  return cachedFormatter(zone, options, locale);
}

/**
 * Return a cached formatter in the display zone.
 *
 * @param options `Intl.DateTimeFormatOptions` for the surface being rendered.
 * @param locale Optional locale; omitted keeps the viewer's locale.
 */
export function displayFormatter(
  options: Intl.DateTimeFormatOptions,
  locale?: string
): Intl.DateTimeFormat {
  return cachedFormatter(displayTimeZone, options, locale);
}
