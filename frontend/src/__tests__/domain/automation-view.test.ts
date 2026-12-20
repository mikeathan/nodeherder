import {
  AUTOMATION_VIEWS,
  DEFAULT_AUTOMATION_VIEW,
  automationViewFromQuery,
  automationViewQuery,
  isAutomationView,
} from '@/domain/automation-view';

test('lists the supported views with cards as the default', () => {
  expect(AUTOMATION_VIEWS).toEqual(['cards', 'list', 'compact']);
  expect(DEFAULT_AUTOMATION_VIEW).toBe('cards');
});

test('resolves missing, invalid and repeated query values to cards', () => {
  expect(automationViewFromQuery({})).toBe('cards');
  expect(automationViewFromQuery({ view: 'cards' })).toBe('cards');
  expect(automationViewFromQuery({ view: 'list' })).toBe('list');
  expect(automationViewFromQuery({ view: 'compact' })).toBe('compact');
  expect(automationViewFromQuery({ view: 'board' })).toBe('cards');
  expect(automationViewFromQuery({ view: ['list', 'compact'] })).toBe('cards');
  expect(automationViewFromQuery({ view: null })).toBe('cards');
});

test('validates only exact supported view names', () => {
  for (const view of AUTOMATION_VIEWS) expect(isAutomationView(view)).toBe(true);
  expect(isAutomationView('Cards')).toBe(false);
  expect(isAutomationView(undefined)).toBe(false);
  expect(isAutomationView(1)).toBe(false);
});

test('writes the view while preserving unrelated query keys', () => {
  const query = { lens: 'devices', q: 'door', page: ['1', '2'] };
  expect(automationViewQuery(query, 'list')).toEqual({ ...query, view: 'list' });
  expect(automationViewQuery(query, 'compact')).toEqual({ ...query, view: 'compact' });
  expect(query).not.toHaveProperty('view');
});

test('omits the default view and replaces an invalid value', () => {
  expect(automationViewQuery({ lens: 'devices', view: 'list' }, 'cards')).toEqual({ lens: 'devices' });
  expect(automationViewQuery({ view: 'board', q: 'x' }, 'list')).toEqual({ q: 'x', view: 'list' });
  expect(automationViewQuery({}, 'cards')).toEqual({});
});
