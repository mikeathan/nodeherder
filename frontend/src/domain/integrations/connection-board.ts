import { moveItem } from '../dashboard';
import type {
  ConnectionBoardEntry,
  ConnectionCatalog,
  ConnectionInstance,
  IntegrationResource,
} from '@/types/integrations';
import { connectionPresentation } from '@/integrations/registry';
import { integrationTypeTitle, matchesCatalogQuery } from './catalog';
export type {
  IntegrationWidget as ConnectionWidgetSummary,
  IntegrationWidgetRow as ConnectionWidgetRow,
} from '@/integrations/types';
/**
 * Reconcile layout membership without losing saved order or hiding new connections.
 * @param entries Accepted placements, possibly read just before an instance was added/deleted.
 * @param ids Current live instance IDs.
 * @returns Owned placements; neither input is changed and duplicate references are removed.
 */
export function reconcileBoard(
  entries: readonly ConnectionBoardEntry[],
  ids: readonly string[]
): ConnectionBoardEntry[] {
  const live = new Set(ids);
  const seen = new Set<string>();
  const result = entries
    .filter((entry) => {
      if (!live.has(entry.instance_id) || seen.has(entry.instance_id)) return false;
      seen.add(entry.instance_id);
      return true;
    })
    .map((entry) => ({ ...entry }));
  for (const id of ids) if (!seen.has(id)) result.push({ instance_id: id, hidden: false });
  return result;
}

/**
 * Move a visible widget while preserving hidden placements in the full membership.
 * @param offset Relative movement in visible reading order; an out-of-range move is ignored.
 * @returns A new array of owned entries suitable for an unsaved layout draft.
 */
export function moveBoardEntry(
  entries: readonly ConnectionBoardEntry[],
  id: string,
  offset: number,
  typeOf?: (instanceId: string) => string
): ConnectionBoardEntry[] {
  const visible = entries.filter((entry) => !entry.hidden);
  const current = visible.findIndex((entry) => entry.instance_id === id);
  if (current < 0) return entries.map((entry) => ({ ...entry }));
  let target = current + offset;
  if (typeOf) {
    const type = typeOf(id);
    target = current;
    for (let index = current + offset; index >= 0 && index < visible.length; index += offset) {
      if (typeOf(visible[index].instance_id) === type) {
        target = index;
        break;
      }
    }
  }
  if (target < 0 || target >= visible.length || target === current)
    return entries.map((entry) => ({ ...entry }));
  const reordered = moveItem(visible, current, target);
  let index = 0;
  return entries.map((entry) => ({ ...(entry.hidden ? entry : reordered[index++]) }));
}

/** Project a widget through its registered capability without inspecting resource payloads. */
export function connectionWidget(instance: ConnectionInstance) {
  return connectionPresentation(instance);
}

export type ConnectionEntryStatus = 'ready' | 'attention' | 'disabled';

/** Fine-grained display lifecycle for one configured integration entry. */
export type ConnectionEntryState = 'ready' | 'stale' | 'error' | 'disabled' | 'pending';

/**
 * Whether a resource reports its freshness.
 *
 * Only capabilities with an age budget do — a schedule or a forecast goes stale, while a census is a
 * snapshot that is simply replaced. Reading `freshness` off the union without narrowing would either
 * be a type error or, worse, silently rely on every future capability having that field.
 */
function hasFreshness(resource: IntegrationResource): resource is IntegrationResource & { freshness: string } {
  return 'freshness' in resource;
}

/**
 * Resolve the display state used by the board rows and status pills.
 *
 * Precedence follows the capability presenters: disabled entries never look live, an explicit
 * failure wins over an admitted operation, and stale data is distinct from both. This is
 * display-only and does not change scheduler, command or automation semantics.
 */
export function connectionEntryState(instance: ConnectionInstance): ConnectionEntryState {
  if (!instance.enabled) return 'disabled';
  if (instance.last_error) return 'error';
  if (instance.operation_id) return 'pending';
  if (instance.resources.some((resource) => hasFreshness(resource) && resource.freshness === 'stale')) return 'stale';
  return 'ready';
}

/** Coarse status used only by board filters and header counts. */
export function connectionEntryStatus(instance: ConnectionInstance): ConnectionEntryStatus {
  const state = connectionEntryState(instance);
  if (state === 'disabled') return 'disabled';
  if (state === 'stale' || state === 'error') return 'attention';
  return 'ready';
}

/**
 * Human-readable detail for the page attention section.
 *
 * Names at most two affected entries so the strip stays scannable; the rows retain their individual
 * status and reason. Returns an empty string when nothing needs attention.
 */
export function connectionAttentionSummary(items: readonly ConnectionInstance[]): string {
  const attention = items.filter((item) => connectionEntryStatus(item) === 'attention');
  if (!attention.length) return '';
  const details = attention.slice(0, 2).map((item) => {
    if (item.last_error) return `${item.name}: ${item.last_error.message}`;
    const checked = connectionWidget(item).checked;
    return checked ? `${item.name} needs refreshing (checked ${checked})` : `${item.name} needs refreshing`;
  });
  if (attention.length > 2) details.push(`${attention.length - 2} more`);
  return details.join(' · ');
}

/** Match a saved integration against the board search without decoding provider payloads. */
export function connectionMatchesQuery(
  instance: ConnectionInstance,
  query: string,
  catalog: ConnectionCatalog | null
): boolean {
  const typeId = instance.provider_key.split('/')[0];
  const providerName = catalog?.providers.find((provider) => provider.key === instance.provider_key)?.name ?? '';
  const summary = connectionWidget(instance);
  return matchesCatalogQuery(
    query,
    instance.name,
    instance.postcode,
    instance.provider_key,
    providerName,
    integrationTypeTitle(typeId, catalog),
    ...summary.rows.flatMap((row) => [row.name, row.date])
  );
}
