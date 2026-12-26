import { defaultView, defaultViewTarget, isDefaultView, postLoginTarget, storedDefaultView, viewForRoute } from '@/domain/default-view';
import { RouteName } from '@/types/router';

describe('browser default view policy', () => {
  it.each(['home', 'devices', 'devices-table', 'attention', 'power', 'panel'] as const)('accepts current view %s', (view) => {
    expect(isDefaultView(view)).toBe(true);
    expect(defaultView(view)).toBe(view);
  });

  it.each([
    [RouteName.Overview, 'attention'],
    [RouteName.GroupDashboard, 'home'],
    [RouteName.DeviceList, 'devices-table'],
    [RouteName.Viewer, 'home'],
    [RouteName.Settings, 'home'],
  ])('migrates legacy route %s to %s', (stored, view) => {
    expect(isDefaultView(stored)).toBe(false);
    expect(storedDefaultView(stored)).toBe(view);
    expect(defaultView(stored)).toBe(view);
  });

  it.each([null, undefined, '', 'removed-route', '/panel', RouteName.Login, RouteName.Creator, RouteName.Editor, RouteName.DevicePage, RouteName.DeviceView, {}, ['panel'], 'toString', 'constructor', '__proto__', 'hasOwnProperty'])('falls back for unsupported value %p', (value) => {
    expect(isDefaultView(value)).toBe(false);
    expect(storedDefaultView(value)).toBeNull();
    expect(defaultView(value)).toBe('home');
  });

  it('maps each start view to a route and lens', () => {
    expect(defaultViewTarget('home')).toEqual({ name: RouteName.GroupDashboard });
    expect(defaultViewTarget('devices')).toEqual({ name: RouteName.GroupDashboard, query: { lens: 'devices' } });
    expect(defaultViewTarget('devices-table')).toEqual({ name: RouteName.GroupDashboard, query: { lens: 'devices', layout: 'table' } });
    expect(defaultViewTarget('attention')).toEqual({ name: RouteName.GroupDashboard, query: { lens: 'attention' } });
    expect(defaultViewTarget('power')).toEqual({ name: RouteName.GroupDashboard, query: { lens: 'power' } });
    expect(defaultViewTarget('panel')).toEqual({ name: RouteName.Panel });
  });

  it('reads the view from the current route and lens', () => {
    expect(viewForRoute(RouteName.Panel, {})).toBe('panel');
    expect(viewForRoute(RouteName.GroupDashboard, {})).toBe('home');
    expect(viewForRoute(RouteName.GroupDashboard, { lens: 'devices' })).toBe('devices');
    expect(viewForRoute(RouteName.GroupDashboard, { lens: 'devices', layout: 'table' })).toBe('devices-table');
    expect(viewForRoute(RouteName.GroupDashboard, { lens: 'attention' })).toBe('attention');
    expect(viewForRoute(RouteName.GroupDashboard, { lens: 'power' })).toBe('power');
    expect(viewForRoute(RouteName.DevicePage, {})).toBeNull();
    expect(viewForRoute(RouteName.Settings, {})).toBeNull();
  });

  it('uses a pinned view only when there is no explicit destination', () => {
    expect(postLoginTarget(undefined, 'panel')).toEqual({ name: RouteName.Panel });
    expect(postLoginTarget(undefined, RouteName.Panel)).toEqual({ name: RouteName.Panel });
    expect(postLoginTarget(undefined, 'devices')).toEqual({ name: RouteName.GroupDashboard, query: { lens: 'devices' } });
    expect(postLoginTarget(undefined, RouteName.DeviceList)).toEqual({ name: RouteName.GroupDashboard, query: { lens: 'devices', layout: 'table' } });
    expect(postLoginTarget('/settings', 'panel')).toBe('/settings');
    expect(postLoginTarget('/devicepage/123?tab=metrics', 'panel')).toBe('/devicepage/123?tab=metrics');
  });

  it.each(['/', 'login', '', undefined, ['/panel'], '//example.com', 'https://example.com'])('ignores unsuitable login redirect %p', (redirect) => {
    expect(postLoginTarget(redirect, null)).toEqual({ name: RouteName.GroupDashboard });
  });
});
