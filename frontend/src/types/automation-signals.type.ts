/** Capability-owned signal kinds exposed to the automation editor (spec 131). */
export type AutomationSignalKind = 'number' | 'enum';

/** One allowed value for an enum signal, with a safe label and optional ordering rank. */
export type AutomationSignalOption = {
  value: string;
  label: string;
  rank?: number;
};

/** Descriptor for one stable scalar signal declared by a capability version. */
export type AutomationSignalDescriptor = {
  id: string;
  label: string;
  kind: AutomationSignalKind;
  unit?: string;
  ordered?: boolean;
  options: AutomationSignalOption[];
};

/** Typed scalar value from a validated projected resource. */
export type AutomationSignalValue = {
  kind: AutomationSignalKind;
  number?: number;
  text?: string;
};

/** One descriptor with its current projected value availability. */
export type AutomationSignal = AutomationSignalDescriptor & {
  available: boolean;
  value?: AutomationSignalValue;
};

/** One configured integration instance contributing automation signals. */
export type AutomationSignalInstance = {
  id: string;
  name: string;
  providerKey: string;
  capability: string;
  enabled: boolean;
  status: string;
  freshness?: string;
  updatedAt: string;
  signals: AutomationSignal[];
};

/** Sanitized authenticated catalog returned to the automation editor. */
export type AutomationSignalCatalog = {
  instances: AutomationSignalInstance[];
};
