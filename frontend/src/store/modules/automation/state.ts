import { AutomationMap, AutomationOutcome, AutomationRun, AutomationRunSummary } from '../../../types/automation.type';

/** Bounded retained outcome metadata used to recompute closed-view summaries. */
export type AutomationRunSummaryEntry = {
  id: number;
  outcome: AutomationOutcome;
  at: string;
};

export interface AutomationModuleState {
  automationsMap: AutomationMap;
  initialized: boolean;
  /** Bounded row summaries derived from inventory or live run frames (spec 117). */
  runSummaries: Record<string, AutomationRunSummary>;
  /** Bounded retained entries backing each summary, including closed views. */
  runSummaryRecent: Record<string, AutomationRunSummaryEntry[]>;
  /** Highest live run id reflected in each summary to dedupe repeated frames. */
  runSummaryLastId: Record<string, number>;
  /** Bounded run history per automation id (spec 071); persisted by the hub. */
  history: Record<string, AutomationRun[]>;
  /** Automation ids whose history has been requested by this tab. */
  historyLoaded: Record<string, boolean>;
  /** Bounded read failure per automation id; cleared by a snapshot/retry. */
  historyError: Record<string, string>;
  /** Number of mounted history dialogs per id; live appends are gated on this. */
  historyOpen: Record<string, number>;
  /** Last applied history generation per id. */
  historyGeneration: Record<string, number>;
  /** Live records received after open but before the snapshot was applied. */
  historyPending: Record<string, AutomationRun[]>;
}
