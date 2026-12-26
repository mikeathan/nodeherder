import type { LocationQuery, RouteLocationRaw } from 'vue-router';
import { RouteName } from '@/types/router';

/**
 * Presentation-only start views. Home lenses are stored as their own value so pinning "All
 * devices" does not silently pin the Rooms lens, and the table layout keeps its own value so a
 * legacy Device list default stays a table. Legacy route-name values migrate once.
 */
export type DefaultView = 'home' | 'devices' | 'devices-table' | 'attention' | 'power' | 'panel';

const VIEWS: readonly DefaultView[] = ['home', 'devices', 'devices-table', 'attention', 'power', 'panel'];

/** Route names stored by earlier versions. Unknown values are not treated as a preference. */
const LEGACY_VIEWS: Readonly<Record<string, DefaultView>> = {
  [RouteName.Panel]: 'panel',
  present: 'panel',
  [RouteName.Overview]: 'attention',
  [RouteName.GroupDashboard]: 'home',
  [RouteName.Devices]: 'devices',
  [RouteName.DeviceList]: 'devices-table',
  [RouteName.Viewer]: 'home',
  [RouteName.Assistant]: 'home',
  [RouteName.ConsoleViewer]: 'home',
  [RouteName.Settings]: 'home',
};

/** Whether a stored value is one of the current start views. */
export function isDefaultView(value: unknown): value is DefaultView {
  return VIEWS.includes(value as DefaultView);
}

/** Reads a stored preference, accepting legacy route names; invalid values return null. */
export function storedDefaultView(value: unknown): DefaultView | null {
  if (isDefaultView(value)) return value;
  if (typeof value === 'string' && Object.hasOwn(LEGACY_VIEWS, value)) return LEGACY_VIEWS[value];
  return null;
}

/** Current start view, falling back to Rooms for missing or invalid storage. */
export function defaultView(value: unknown): DefaultView {
  return storedDefaultView(value) ?? 'home';
}

/** Route target for a start view; query keeps the Home lens reloadable. */
export function defaultViewTarget(value: unknown): RouteLocationRaw {
  switch (defaultView(value)) {
    case 'panel':
      return { name: RouteName.Panel };
    case 'devices':
      return { name: RouteName.GroupDashboard, query: { lens: 'devices' } };
    case 'devices-table':
      return { name: RouteName.GroupDashboard, query: { lens: 'devices', layout: 'table' } };
    case 'attention':
      return { name: RouteName.GroupDashboard, query: { lens: 'attention' } };
    case 'power':
      return { name: RouteName.GroupDashboard, query: { lens: 'power' } };
    default:
      return { name: RouteName.GroupDashboard };
  }
}

/** The view represented by the current route/query, or null when it cannot be pinned. */
export function viewForRoute(name: unknown, query: LocationQuery): DefaultView | null {
  if (name === RouteName.Panel) return 'panel';
  if (name !== RouteName.GroupDashboard) return null;
  const lens = query.lens;
  if (lens === 'devices') return query.layout === 'table' ? 'devices-table' : 'devices';
  if (lens === 'attention') return 'attention';
  if (lens === 'power') return 'power';
  return 'home';
}

/** Explicit internal destinations take priority over the browser's startup preference. */
export function postLoginTarget(redirect: unknown, preferred: unknown): string | RouteLocationRaw {
  if (typeof redirect === 'string' && redirect.startsWith('/') && !redirect.startsWith('//') && redirect !== '/') return redirect;
  return defaultViewTarget(preferred);
}
