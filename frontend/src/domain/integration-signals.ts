/*
 * Framework-free rules for automation integration signals (spec 131).
 * Mirrors the hub's identifier, operator, template and comparison rules so the editor can
 * explain errors inline while the backend remains the enforcement boundary.
 */
import type {
  AutomationSignal,
  AutomationSignalCatalog,
  AutomationSignalDescriptor,
  AutomationSignalInstance,
} from '@/types/automation-signals.type';
import type { SelectOption } from '@/types/select.type';
import { formatWithUnit } from '@/utils/units';

const MAX_INTEGRATION_TOKEN_LENGTH = 128;
const PLACEHOLDER_PREFIX = '{{integration:';
const PLACEHOLDER_SUFFIX = '}}';

/** One parsed notification placeholder occupying [start, end) in the template string. */
export type IntegrationPlaceholder = {
  start: number;
  end: number;
  instanceId: string;
  signal: string;
};

/** Result of scanning a notification template against the strict placeholder grammar. */
export type IntegrationTemplateScan = {
  placeholders: IntegrationPlaceholder[];
  error: string | null;
};

/** Lookup of one instance and one signal across the editor's catalog. */
export type IntegrationSignalMatch = {
  instance: AutomationSignalInstance;
  signal: AutomationSignal;
};

const COMPARATOR_LABELS: Readonly<Record<string, string>> = {
  '=': 'is',
  '<': 'is below',
  '<=': 'is at most',
  '>': 'is above',
  '>=': 'is at least',
};

const OPERATOR_ORDER = ['=', '<=', '>=', '>', '<'] as const;

/**
 * Reports whether one instance or signal token is valid for the recipe/template wire format.
 * Mirrors the backend's forbidden separators and control/whitespace rules.
 */
export function validIntegrationToken(value: string): boolean {
  if (!value || Array.from(value).length > MAX_INTEGRATION_TOKEN_LENGTH) return false;
  if (/[\s/{}:]/.test(value)) return false;
  return !Array.from(value).some((character) => {
    const code = character.codePointAt(0) ?? 0;
    return code < 0x20 || code === 0x7f;
  });
}

/**
 * Stable trigger name and run-history key for one integration signal reference.
 * The backend expects `<instanceId>/<signal>` verbatim.
 */
export function integrationTriggerName(instanceId: string, signal: string): string {
  return instanceId && signal ? `${instanceId}/${signal}` : '';
}

/** Builds the notification placeholder token for one integration signal. */
export function integrationPlaceholder(instanceId: string, signal: string): string {
  return `${PLACEHOLDER_PREFIX}${instanceId}:${signal}${PLACEHOLDER_SUFFIX}`;
}

/** Finds one configured integration instance by stable id. */
export function findIntegrationInstance(
  catalog: AutomationSignalCatalog | null | undefined,
  instanceId: string
): AutomationSignalInstance | undefined {
  return catalog?.instances.find((instance) => instance.id === instanceId);
}

/** Finds one capability-declared signal inside a configured instance. */
export function findIntegrationSignal(
  instance: AutomationSignalInstance | undefined,
  signal: string
): AutomationSignal | undefined {
  return instance?.signals.find((entry) => entry.id === signal);
}

/** Looks up both the instance and signal in one catalog, or undefined when either is absent. */
export function findIntegrationSignalMatch(
  catalog: AutomationSignalCatalog | null | undefined,
  instanceId: string,
  signal: string
): IntegrationSignalMatch | undefined {
  const instance = findIntegrationInstance(catalog, instanceId);
  const entry = findIntegrationSignal(instance, signal);
  return instance && entry ? { instance, signal: entry } : undefined;
}

/** Plain-language comparator word shared by condition summaries. */
export function integrationComparatorLabel(operator: string): string {
  return COMPARATOR_LABELS[operator] ?? operator;
}

/** Whether one comparison operator is allowed by a signal descriptor. */
export function integrationOperatorAllowed(
  descriptor: AutomationSignalDescriptor | undefined,
  operator: string
): boolean {
  if (!(OPERATOR_ORDER as readonly string[]).includes(operator)) return false;
  if (!descriptor) return operator === '=';
  if (descriptor.kind === 'enum' && !descriptor.ordered) return operator === '=';
  return true;
}

/** Operator options for a signal descriptor, or equality-only when the descriptor is missing. */
export function integrationSignalOperators(descriptor: AutomationSignalDescriptor | undefined): SelectOption[] {
  const allowed = descriptor ? OPERATOR_ORDER.filter((operator) => integrationOperatorAllowed(descriptor, operator)) : ['='];
  return allowed.map((operator) => ({ value: operator, label: integrationComparatorLabel(operator) }));
}

/** Reads the displayed label of an enum option; unknown values stay visible for correction. */
export function integrationEnumLabel(descriptor: AutomationSignalDescriptor | undefined, value: string): string {
  return descriptor?.options.find((option) => option.value === value)?.label ?? (value || '…');
}

/**
 * Formats a typed signal target for sentences and selects. Numeric values carrying a unit go
 * through the shared unit formatter; enum targets display their descriptor label.
 */
export function formatIntegrationTarget(descriptor: AutomationSignalDescriptor | undefined, value: unknown): string {
  if (value === null || value === undefined || value === '') return '…';
  if (!descriptor) return String(value);
  if (descriptor.kind === 'number') {
    if (typeof value !== 'number' || !Number.isFinite(value)) return '…';
    const decimals = Number.isInteger(value) ? 0 : Math.min(6, (String(value).split('.')[1] ?? '').length);
    return formatWithUnit(value, descriptor.unit ?? '', { digits: decimals });
  }
  return typeof value === 'string' ? integrationEnumLabel(descriptor, value) : '…';
}

/** Returns a plain-language reason when the instance is not currently producing fresh signals. */
export function integrationInstanceNotice(instance: AutomationSignalInstance | undefined): string {
  if (!instance) return '';
  if (!instance.enabled) return 'Disabled in Integrations';
  if (instance.status !== 'ready') return `Integration status: ${instance.status.replaceAll('_', ' ')}`;
  if (instance.freshness !== 'fresh') return `Data is ${instance.freshness || 'not fresh'}`;
  return '';
}

/**
 * Validates one typed comparison target against its signal descriptor. Returns a user-facing
 * message or null; missing descriptors defer reference errors to the caller.
 */
export function validateIntegrationTarget(
  descriptor: AutomationSignalDescriptor | undefined,
  equality: string,
  value: unknown
): string | null {
  if (!descriptor) {
    return value === null || value === undefined || value === '' ? 'Choose a value to compare with.' : null;
  }
  if (!integrationOperatorAllowed(descriptor, equality)) {
    return descriptor.kind === 'enum' && !descriptor.ordered
      ? 'Only “is” is available for this signal.'
      : 'Choose a comparison for this signal.';
  }
  if (value === null || value === undefined || value === '') return 'Choose a value to compare with.';
  if (descriptor.kind === 'number') {
    return typeof value === 'number' && Number.isFinite(value)
      ? null
      : 'Enter a number for this signal.';
  }
  return typeof value === 'string' && descriptor.options.some((option) => option.value === value)
    ? null
    : 'Choose one of this signal’s values.';
}

/**
 * Scans notification text against the reserved placeholder grammar. Every `{{integration:`
 * must form a complete `{{integration:<instanceId>:<signal>}}` token; other double-brace text
 * stays literal plain text so previously stored messages reopen unchanged. The first grammar
 * problem in a reserved token is reported as a user-facing message.
 */
export function scanIntegrationTemplate(template: string): IntegrationTemplateScan {
  const placeholders: IntegrationPlaceholder[] = [];
  let offset = 0;
  while (offset < template.length) {
    const start = template.indexOf('{{', offset);
    if (start < 0) break;
    if (!template.startsWith(PLACEHOLDER_PREFIX, start)) {
      offset = start + 2;
      continue;
    }
    const closeIndex = template.indexOf(PLACEHOLDER_SUFFIX, start + PLACEHOLDER_PREFIX.length);
    if (closeIndex < 0) {
      return { placeholders, error: 'Close the integration placeholder with }}.' };
    }
    const rest = template.slice(start + PLACEHOLDER_PREFIX.length, closeIndex);
    const separator = rest.indexOf(':');
    const instanceId = separator < 0 ? '' : rest.slice(0, separator);
    const signal = separator < 0 ? '' : rest.slice(separator + 1);
    if (!separator || !instanceId || !signal || signal.includes(':') || !validIntegrationToken(instanceId) || !validIntegrationToken(signal)) {
      return { placeholders, error: 'Use {{integration:<instance>:<signal>}} or insert a value below.' };
    }
    placeholders.push({ start, end: closeIndex + PLACEHOLDER_SUFFIX.length, instanceId, signal });
    offset = closeIndex + PLACEHOLDER_SUFFIX.length;
  }
  return { placeholders, error: null };
}

/**
 * Validates a notify title/message template, including catalog references when the catalog has
 * loaded. Grammar errors and removed references fail closed so a typo cannot be sent literally.
 */
export function validateIntegrationTemplate(
  template: string,
  catalog?: AutomationSignalCatalog | null
): string | null {
  const scan = scanIntegrationTemplate(template);
  if (scan.error) return scan.error;
  if (!catalog) return null;
  for (const placeholder of scan.placeholders) {
    const match = findIntegrationSignalMatch(catalog, placeholder.instanceId, placeholder.signal);
    if (!match) {
      const instance = findIntegrationInstance(catalog, placeholder.instanceId);
      return instance ? 'This integration signal is no longer available.' : 'This integration is no longer available.';
    }
  }
  return null;
}

