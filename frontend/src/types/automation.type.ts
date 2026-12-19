import { KeyValuePair, Nullable, TimeInterval, ValueOf } from './types.type';
export type Automations = Array<Automation>;
export type AutomationMap = KeyValuePair<Automation>;

export type AutomationTriggers = Array<AutomationTrigger>;
export type AutomationTriggerConditions = Array<AutomationCondition>;
export type AutomationActions = Array<AutomationAction>;

export type NumericOperator = '+' | '-' | '*';

// Triggers
export type TriggerType = ValueOf<typeof TriggerTypes>;
export const TriggerTypes = {
  DeviceTrigger: 'deviceTrigger',
  SunTrigger: 'sun',
  IntegrationTrigger: 'integration',
  ManualTrigger: 'manualTrigger',
} as const;

/** Daily solar instants a sun trigger can start from (spec 104); dawn/dusk are civil twilight. */
export type SunEventType = 'sunrise' | 'sunset' | 'dawn' | 'dusk';
export const SunEventTypes: readonly SunEventType[] = ['sunrise', 'sunset', 'dawn', 'dusk'] as const;

// Actions
export type TriggerAction = 'trigger';
export type StepAction = 'step';
export type PresetCyclingAction = 'preset';
export type NotifyActionType = 'notify';
export type ActionType = TriggerAction | StepAction | PresetCyclingAction | NotifyActionType;

export const PublishModes = {
  Batch: 'batch',
  Single: 'single',
} as const;
export type PublishMode = ValueOf<typeof PublishModes>;
export const AutomationActionTypes = {
  Trigger: 'trigger',
  Step: 'step',
  PresetCycling: 'preset',
  Notify: 'notify',
} as const;

// Operations
export type TriggerActionOperation = ValueOf<typeof TriggerActionOperations>;
export const TriggerActionOperations = {
  Delay: 'delay',
} as const;

export type ExposeConditionType = 'expose';
export type TimeConditionType = 'time';
export type IntegrationConditionType = 'integration';
export type ConditionType = ExposeConditionType | TimeConditionType | IntegrationConditionType;

export const AutomationConditionTypes = {
  Expose: 'expose',
  Time: 'time',
  Integration: 'integration',
} as const;

// Automations
export type AutomationStatus = 'ready' | 'missing-device' | 'unavailable';

export type Automation = {
  id: string;
  friendlyname: string;
  type: string;
  description: string;
  enabled: boolean;
  schedules: TimeSchedule[];
  triggers: AutomationTriggers;
  /** Inventory publication state (spec 107); absent means ready. */
  status?: AutomationStatus;
  /** Bounded diagnostic for an unready inventory entry (spec 107). */
  issue?: string;
  /** Optional bounded run summary from the hub inventory (spec 117). */
  run?: AutomationRunSummary;
};

/** What started one recorded automation run (specs 071, 104, 131). */
export type AutomationOrigin = 'device' | 'manual' | 'sun' | 'integration';
/** Whether the trigger completed without an execution error (spec 071). */
export type AutomationOutcome = 'success' | 'failure';

/** One bounded automation run record (spec 071); persisted by the hub since spec 115. */
export type AutomationRun = {
  id: number;
  automationId: string;
  triggerName: string;
  /** RFC3339 timestamp from the hub. */
  at: string;
  origin: AutomationOrigin;
  outcome: AutomationOutcome;
  error?: string;
  /** History generation; older records are dropped after a clear. */
  generation?: number;
};

type AutomationHistorySnapshotBase = {
  automationId: string;
  records: AutomationRun[];
  /** Monotonic generation for ordering against live run frames. */
  generation?: number;
};

/** A cleared snapshot always carries the numeric run-id watermark. */
export type AutomationHistorySnapshot = AutomationHistorySnapshotBase & (
  | { cleared?: false; clearedThrough?: number }
  | { cleared: true; clearedThrough: number }
);

/** One compact retained-run identity inside an inventory summary. */
export type AutomationRunSummaryEntry = {
  id: number;
  outcome: AutomationOutcome;
  /** RFC3339 timestamp from the hub. */
  at: string;
};

/** Bounded per-automation health summary sent additively with inventory rows (spec 117). */
export type AutomationRunSummary = {
  total: number;
  failures: number;
  /** RFC3339 timestamp of the newest retained run. */
  lastAt?: string;
  lastOutcome?: AutomationOutcome;
  /** History generation the retained records belong to. */
  generation?: number;
  /** Bounded retained IDs/outcomes/timestamps for exact cap/clear reconciliation. */
  recent?: AutomationRunSummaryEntry[];
};

/** Payload broadcast after a clear-all action so open views converge (spec 117). */
export type AutomationHistoryCleared = {
  runs: number;
  automations: number;
  /** New per-automation generations; keys are automation ids. */
  generations?: Record<string, number>;
  /** Highest run id removed by the clear-all; always numeric, including zero. */
  clearedThrough: number;
};

export type TimeRange = {
  startAt: string;
  endAt: string;
};

export type TimeScheduleType = 'enable' | 'disable';

export type TimeSchedule = {
  startAt: string;
  type: TimeScheduleType;
};

export type AutomationActionStep = {
  id: string;
  property: string;
  operator: NumericOperator;
};

export type AutomationTrigger = {
  name: string;
  type: TriggerType;
  conditions: AutomationTriggerConditions;
  actions: AutomationActions;
  /** Sun triggers only (spec 104): which solar instant starts the trigger. */
  event?: SunEventType;
  /** Sun triggers only: signed minutes from the event instant, ±720. */
  offsetMinutes?: number;
  /** Integration triggers only (spec 131): configured integration instance and signal id. */
  instanceId?: string;
  signal?: string;
};

/** Sun triggers select by timer, never by device payload (spec 104 ADR-001). */
export const isSunTrigger = (trigger: AutomationTrigger): boolean => trigger.type === TriggerTypes.SunTrigger;

/** Integration triggers select from a committed fresh integration publication (spec 131). */
export const isIntegrationTrigger = (trigger: AutomationTrigger): boolean =>
  trigger.type === TriggerTypes.IntegrationTrigger;

export type ExposeCondition = {
  type: ConditionType;
  name: string;
  value: Nullable<any>;
  equality: string;
};

export type TimeCondition = {
  type: ConditionType;
  timeRange: TimeRange;
};

/** Compares one fresh projected integration signal with a typed target (spec 131). */
export type IntegrationCondition = {
  type: 'integration';
  instanceId: string;
  signal: string;
  equality: string;
  value: string | number | null;
};

export const isExposeCondition = (condition: AutomationCondition): condition is ExposeCondition => {
  return condition.type === 'expose';
};

export const isTimeCondition = (condition: AutomationCondition): condition is TimeCondition => {
  return condition.type === 'time';
};

export const isIntegrationCondition = (condition: AutomationCondition): condition is IntegrationCondition => {
  return condition.type === 'integration';
};

export type AutomationCondition = ExposeCondition | TimeCondition | IntegrationCondition;

type AutomationBaseAction = {
  id: string;
  type: ActionType;
};

export type AutomationTriggerActionExpose = {
  name: string;
  data: any;
};

export type AutomationTriggerAction = AutomationBaseAction & {
  exposes: Array<AutomationTriggerActionExpose>;
  delay?: TimeInterval | undefined;
  publishMode: PublishMode;
};

export type AutomationStepAction = AutomationBaseAction & {
  property: string;
  steps: Array<AutomationActionStep>;
  data: any;
};

export type AutomationPresetCyclingAction = AutomationBaseAction & {
  property: string;
};

/** Outbound notification (spec 105): hub-configured channel, no target device; id stays empty. */
export type AutomationNotifyAction = AutomationBaseAction & {
  title: string;
  message: string;
  /** ntfy priority 1 (min) … 5 (max); 3 is default. */
  priority: number;
};

export type AutomationAction = AutomationTriggerAction | AutomationStepAction | AutomationPresetCyclingAction | AutomationNotifyAction;
