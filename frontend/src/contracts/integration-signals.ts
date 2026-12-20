/*
 * Ingress validation for the automation editor's integration signal catalog (spec 131).
 * The route is authenticated and sanitized, but every field is still checked before it can
 * drive selects, operator choices or displayed values (FE-02). Invalid payloads reject whole.
 */
import type {
  AutomationSignal,
  AutomationSignalCatalog,
  AutomationSignalDescriptor,
  AutomationSignalInstance,
  AutomationSignalKind,
  AutomationSignalOption,
  AutomationSignalValue,
} from '@/types/automation-signals.type';

const MAX_INSTANCES = 200;
const MAX_SIGNALS = 100;
const MAX_OPTIONS = 100;

function record(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    throw new Error('Invalid integration signal catalog.');
  }
  return value as Record<string, unknown>;
}

function text(value: unknown): string {
  if (typeof value !== 'string' || !value || value.length > 256) {
    throw new Error('Invalid integration signal text.');
  }
  return value;
}

function optionalText(value: unknown): string | undefined {
  if (value === undefined) return undefined;
  if (typeof value !== 'string' || value.length > 256) {
    throw new Error('Invalid integration signal text.');
  }
  return value;
}

function token(value: unknown): string {
  const result = text(value);
  if (result.length > 128 || /[\s/{}:]/.test(result) || Array.from(result).some((character) => character.charCodeAt(0) < 0x20 || character.charCodeAt(0) === 0x7f)) {
    throw new Error('Invalid integration signal identifier.');
  }
  return result;
}

function flag(value: unknown): boolean {
  if (typeof value !== 'boolean') throw new Error('Invalid integration signal flag.');
  return value;
}

function kind(value: unknown): AutomationSignalKind {
  if (value !== 'number' && value !== 'enum') throw new Error('Invalid integration signal kind.');
  return value;
}

function finiteNumber(value: unknown): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) {
    throw new Error('Invalid integration signal number.');
  }
  return value;
}

function parseOption(value: unknown): AutomationSignalOption {
  const item = record(value);
  const option: AutomationSignalOption = { value: text(item.value), label: text(item.label) };
  if (item.rank !== undefined) {
    if (typeof item.rank !== 'number' || !Number.isInteger(item.rank) || item.rank < 0) {
      throw new Error('Invalid integration signal option rank.');
    }
    option.rank = item.rank;
  }
  return option;
}

function parseDescriptor(value: unknown): AutomationSignalDescriptor {
  const item = record(value);
  const signalKind = kind(item.kind);
  const descriptor: AutomationSignalDescriptor = {
    id: token(item.id),
    label: text(item.label),
    kind: signalKind,
    options: [],
  };
  if (item.unit !== undefined) descriptor.unit = optionalText(item.unit);
  if (item.ordered !== undefined) {
    if (signalKind !== 'enum') throw new Error('Only enum integration signals may be ordered.');
    descriptor.ordered = flag(item.ordered);
  }
  if (item.options !== undefined) {
    if (!Array.isArray(item.options) || item.options.length > MAX_OPTIONS) {
      throw new Error('Invalid integration signal options.');
    }
    const seen = new Set<string>();
    descriptor.options = item.options.map((option) => {
      const parsed = parseOption(option);
      if (seen.has(parsed.value)) throw new Error('Duplicate integration signal option.');
      seen.add(parsed.value);
      return parsed;
    });
  }
  if (signalKind === 'enum' && descriptor.options.length === 0) {
    throw new Error('Enum integration signals need options.');
  }
  if (signalKind === 'number' && descriptor.options.length > 0) {
    throw new Error('Numeric integration signals cannot declare enum options.');
  }
  return descriptor;
}

function parseValue(value: unknown, descriptor: AutomationSignalDescriptor): AutomationSignalValue {
  const item = record(value);
  const valueKind = kind(item.kind);
  if (valueKind !== descriptor.kind) throw new Error('Integration signal value kind mismatch.');
  if (valueKind === 'number') {
    return { kind: valueKind, number: finiteNumber(item.number) };
  }
  const signalText = text(item.text);
  if (!descriptor.options.some((option) => option.value === signalText)) {
    throw new Error('Integration signal value is not a declared option.');
  }
  return { kind: valueKind, text: signalText };
}

function parseSignal(value: unknown): AutomationSignal {
  const descriptor = parseDescriptor(value);
  const item = record(value);
  const available = flag(item.available);
  const signal: AutomationSignal = { ...descriptor, available };
  if (available) {
    if (item.value === undefined) throw new Error('Available integration signal is missing its value.');
    signal.value = parseValue(item.value, descriptor);
  } else if (item.value !== undefined) {
    throw new Error('Unavailable integration signal cannot carry a value.');
  }
  return signal;
}

function parseInstance(value: unknown): AutomationSignalInstance {
  const item = record(value);
  const id = token(item.id);
  const providerKey = text(item.provider_key);
  const capability = text(item.capability);
  const updatedAt = text(item.updated_at);
  if (!Number.isFinite(Date.parse(updatedAt))) throw new Error('Invalid integration signal timestamp.');
  if (item.signals === undefined || !Array.isArray(item.signals) || item.signals.length > MAX_SIGNALS) {
    throw new Error('Invalid integration signal list.');
  }
  const seen = new Set<string>();
  const signals = item.signals.map((signal) => {
    const parsed = parseSignal(signal);
    if (seen.has(parsed.id)) throw new Error('Duplicate integration signal.');
    seen.add(parsed.id);
    return parsed;
  });
  const instance: AutomationSignalInstance = {
    id,
    name: text(item.name),
    providerKey,
    capability,
    enabled: flag(item.enabled),
    status: text(item.status),
    updatedAt,
    signals,
  };
  if (item.freshness !== undefined) instance.freshness = text(item.freshness);
  return instance;
}

/**
 * Validate and return the sanitized integration signal catalog. Rejects malformed kinds,
 * duplicate options/signals, missing or mismatched values, and unavailable signals with values.
 */
export function parseAutomationSignalCatalog(value: unknown): AutomationSignalCatalog {
  const root = record(value);
  if (!Array.isArray(root.instances) || root.instances.length > MAX_INSTANCES) {
    throw new Error('Invalid integration signal catalog.');
  }
  const seen = new Set<string>();
  const instances = root.instances.map((entry) => {
    const instance = parseInstance(entry);
    if (seen.has(instance.id)) throw new Error('Duplicate integration signal instance.');
    seen.add(instance.id);
    return instance;
  });
  return { instances };
}
