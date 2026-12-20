import type { Automation, AutomationRunSummary, AutomationTrigger } from '@/types/automation.type';

/** Presentation model shared by the Cards, List and Compact automation views. */
export type AutomationRow = {
  automation: Automation;
  /** Device icon path, falling back to the automation glyph when no device is found. */
  icon: string;
  /** Compact condition text from `describeTriggerParts`. */
  when: string;
  /** Compact action text from `describeTriggerParts`; empty when no action exists. */
  then: string;
  /** Number of extra triggers beyond the first one summarised in the flow. */
  more: number;
  scheduled: boolean;
  /** The single manually runnable trigger, or null when Run is unavailable. */
  runnable: AutomationTrigger | null;
  unready: boolean;
  runSummary?: AutomationRunSummary;
  runLabel: string;
  runAria: string;
  statusLabel: string;
  statusTone: 'danger' | 'warn';
  issue: string;
};
