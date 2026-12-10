import { formatTimestamp } from '@/utils/date.utils';
import { AutomationOrigin } from '@/types/automation.type';

const originLabels: Record<AutomationOrigin, string> = {
  device: 'Device',
  manual: 'Manual',
  sun: 'Sun',
};

/** Human label for one run origin; unknown values stay visible instead of blank. */
export function automationOriginLabel(origin: string): string {
  return originLabels[origin as AutomationOrigin] ?? 'Unknown';
}

/** Run timestamp at second precision; milliseconds are noise in a history list. */
export function formatAutomationRunTime(at: string): string {
  return formatTimestamp(Date.parse(at)).replace(/\.\d{3}$/, '');
}
