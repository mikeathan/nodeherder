import type { HomeBlock, HomeCard } from '@/types/home';
import {
  quietBlockClasses,
  quietCardRole,
  quietRoleFootprint,
  quietSafetyCount,
  quietSectionBadge,
  type QuietReadingFacts,
} from '@/domain/home/quiet';

const group = (cards: HomeCard[]): HomeBlock => ({ id: 'kitchen', kind: 'group', name: 'Kitchen', cards });
const device = (id: string, expose: string, size?: HomeCard['size']): HomeCard => ({
  id,
  kind: 'device',
  device_id: 'probe',
  expose,
  panel: true,
  ...(size ? { size } : {}),
});
const facts = (overrides: Partial<QuietReadingFacts> = {}): QuietReadingFacts => ({
  binary: false,
  safety: false,
  shortValue: false,
  ...overrides,
});

test('role resolution uses persisted size and reading facts, not array position', () => {
  const cards = [
    device('temp', 'temperature', 'featured'),
    device('power', 'power'),
    device('bright', 'brightness', 'tall'),
    device('door', 'contact'),
  ];
  const block = group(cards);
  const lookup = (card: HomeCard) =>
    card.kind === 'device'
      ? facts({
          binary: card.expose === 'contact',
          shortValue: card.expose === 'brightness',
        })
      : undefined;
  const roles = block.cards.map((card) => quietCardRole(card, block, lookup(card)));
  expect(roles).toEqual(['featured', 'compact', 'tall', 'status']);
  const reversed = [...block.cards].reverse().map((card) => quietCardRole(card, block, lookup(card)));
  expect(reversed).toEqual(['status', 'tall', 'compact', 'featured']);
});

test('binary and safety readings never become charts or tall value tiles', () => {
  const block = group([
    device('smoke', 'smoke', 'featured'),
    device('leak', 'water_leak', 'tall'),
    device('alarm', 'alarm'),
    device('presence', 'presence', 'wide'),
  ]);
  const factsFor = (card: HomeCard) => {
    if (card.kind !== 'device') return undefined;
    const safety = ['smoke', 'water_leak', 'alarm'].includes(card.expose);
    return facts({ binary: true, safety, shortValue: true });
  };
  const roles = block.cards.map((card) => quietCardRole(card, block, factsFor(card)));
  expect(roles).toEqual(['safety', 'safety', 'safety', 'wide']);
  expect(quietSafetyCount(block, factsFor)).toBe(3);
  for (const role of roles.slice(0, 3)) expect(quietRoleFootprint(role, true)).toEqual({ columns: 4, rows: 1, chart: false });
  expect(quietRoleFootprint('safety', false)).toEqual({ columns: 6, rows: 1, chart: false });
});

test('explicit tall requires a short numeric value and standalone cards ignore size', () => {
  const tall = device('bright', 'brightness', 'tall');
  const block = group([tall]);
  expect(quietCardRole(tall, block, facts({ shortValue: true }))).toBe('tall');
  expect(quietCardRole(tall, block, facts({ shortValue: false }))).toBe('compact');
  expect(quietCardRole({ ...tall, size: 'featured' }, { kind: 'card' }, facts())).toBe('compact');
  expect(quietCardRole(tall, block)).toBe('compact');
});

test('non-device placements resolve to their dedicated card roles and footprints', () => {
  const block = group([
    { id: 'bins', kind: 'waste_summary', instance_id: 'i', resource_id: 'r', panel: true },
    { id: 'p', kind: 'presence', device_id: 'radar', panel: true },
    { id: 'overview', kind: 'presence_overview', panel: true },
    { id: 'radar', kind: 'observation', panel: true },
  ]);
  expect(block.cards.map((card) => quietCardRole(card, block))).toEqual([
    'integration',
    'presence',
    'presence_overview',
    'observation',
  ]);
  expect(quietRoleFootprint('integration')).toEqual({ columns: 12, rows: 2, chart: false });
  expect(quietRoleFootprint('featured')).toEqual({ columns: 6, rows: 2, chart: true });
  expect(quietRoleFootprint('tall')).toEqual({ columns: 3, rows: 2, chart: false });
});

test('shared block classes keep spans identical between view and edit', () => {
  const light = device('light', 'state');
  const overview: HomeCard = { id: 'overview', kind: 'presence_overview', panel: true };
  const bins: HomeCard = { id: 'bins', kind: 'waste_summary', instance_id: 'i', resource_id: 'r', panel: true };
  expect(quietBlockClasses({ kind: 'group', cards: [light] })).toEqual({
    'is-area': true,
    'is-overview': false,
    'is-integration': false,
  });
  expect(quietBlockClasses({ kind: 'card', cards: [overview] })).toEqual({
    'is-area': false,
    'is-overview': true,
    'is-integration': false,
  });
  expect(quietBlockClasses({ kind: 'card', cards: [bins] })).toEqual({
    'is-area': false,
    'is-overview': false,
    'is-integration': true,
  });
  expect(quietBlockClasses({ kind: 'card', cards: [light] })).toEqual({
    'is-area': false,
    'is-overview': false,
    'is-integration': false,
  });
});

test('section badge prioritises safety alerts, device state, open and stale readings', () => {
  const none = { total: 0, alerts: 0, offline: 0, unavailable: 0, open: 0, stale: 0 };
  expect(quietSectionBadge(none)).toBeNull();
  expect(quietSectionBadge({ ...none, total: 4 })).toEqual({ tone: 'ok', label: 'All good' });
  expect(quietSectionBadge({ total: 4, alerts: 1, offline: 1, unavailable: 1, open: 1, stale: 1 })).toEqual({
    tone: 'danger',
    label: 'Safety alert',
  });
  expect(quietSectionBadge({ total: 4, alerts: 2, offline: 1, unavailable: 0, open: 0, stale: 0 })).toEqual({
    tone: 'danger',
    label: '2 safety alerts',
  });
  expect(quietSectionBadge({ total: 4, alerts: 0, offline: 1, unavailable: 1, open: 1, stale: 1 })).toEqual({
    tone: 'danger',
    label: '1 offline',
  });
  expect(quietSectionBadge({ total: 4, alerts: 0, offline: 0, unavailable: 1, open: 1, stale: 1 })).toEqual({
    tone: 'warn',
    label: '1 unavailable',
  });
  expect(quietSectionBadge({ total: 4, alerts: 0, offline: 0, unavailable: 0, open: 1, stale: 1 })).toEqual({
    tone: 'warn',
    label: '1 open',
  });
  expect(quietSectionBadge({ total: 4, alerts: 0, offline: 0, unavailable: 0, open: 0, stale: 1 })).toEqual({
    tone: 'warn',
    label: '1 stale',
  });
});
