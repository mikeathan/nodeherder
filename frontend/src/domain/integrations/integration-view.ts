/** Integrations board presentation choices. Values are presentation-only, never household data. */
export type IntegrationView = 'list' | 'card';

/** Default board presentation used when no valid choice has been saved. */
export const DEFAULT_INTEGRATION_VIEW: IntegrationView = 'list';

const VIEWS: readonly IntegrationView[] = ['list', 'card'];

/**
 * Whether a stored or requested value is a supported Integrations board presentation.
 * @param value Unknown storage or event value.
 * @returns True when the value names a supported view (`list` or `card`).
 */
export function isIntegrationView(value: unknown): value is IntegrationView {
  return typeof value === 'string' && VIEWS.includes(value as IntegrationView);
}

/**
 * Resolve a stored Integrations view, falling back to List for missing or unsupported values.
 * @param value Value read from browser storage.
 * @returns A supported view; never null.
 */
export function storedIntegrationView(value: unknown): IntegrationView {
  return isIntegrationView(value) ? value : DEFAULT_INTEGRATION_VIEW;
}
