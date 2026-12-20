import type { LocationQuery } from 'vue-router';

/** Presentation styles available for the Automations screen. */
export const AUTOMATION_VIEWS = ['cards', 'list', 'compact'] as const;

/** One Automations presentation style; stored as the optional `view` URL query key. */
export type AutomationView = (typeof AUTOMATION_VIEWS)[number];

/** Default Automations presentation; omitted from the URL so a plain visit stays clean. */
export const DEFAULT_AUTOMATION_VIEW: AutomationView = 'cards';

/** Whether an unknown stored or routed value is a supported Automations view. */
export function isAutomationView(value: unknown): value is AutomationView {
  return typeof value === 'string' && (AUTOMATION_VIEWS as readonly string[]).includes(value);
}

/**
 * Resolves the Automations view from a route query. Missing, repeated or unsupported
 * values fall back to Cards without throwing.
 */
export function automationViewFromQuery(query: LocationQuery): AutomationView {
  return isAutomationView(query.view) ? query.view : DEFAULT_AUTOMATION_VIEW;
}

/**
 * Builds the next route query for a view. Unrelated query keys are preserved, and the
 * default Cards value is removed instead of being written as `?view=cards`.
 */
export function automationViewQuery(query: LocationQuery, view: AutomationView): LocationQuery {
  const next: LocationQuery = { ...query };
  if (view === DEFAULT_AUTOMATION_VIEW) delete next.view;
  else next.view = view;
  return next;
}
