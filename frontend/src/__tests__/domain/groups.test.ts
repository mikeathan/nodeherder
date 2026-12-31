import {
  addGroup,
  assignDevice,
  cloneGroups,
  deleteGroup,
  groupCounts,
  groupIconName,
  groupNameError,
  homeBlockGroupId,
  homeBlockTitle,
  moveGroup,
  renameGroup,
  setGroupIcon,
} from '@/domain/groups';
import type { DeviceGroupsLayout } from '@/types/groups';
import type { HomeBlock } from '@/types/home';

const layout = (): DeviceGroupsLayout => ({
  version: 1,
  revision: 1,
  etag: '"groups"',
  groups: [
    { id: 'attic', name: 'Attic' },
    { id: 'living', name: 'Living room' },
  ],
  assignments: { lamp: 'living', sensor: 'attic' },
});

test('group proposals are immutable and enforce one group per device', () => {
  const current = layout();
  const before = structuredClone(current);
  expect(assignDevice(current, 'lamp', 'attic').assignments.lamp).toBe('attic');
  expect(assignDevice(current, 'lamp', '').assignments).not.toHaveProperty('lamp');
  expect(assignDevice(current, 'lamp', 'missing')).toEqual(current);
  expect(deleteGroup(current, 'living')).toMatchObject({
    groups: [{ id: 'attic', name: 'Attic' }],
    assignments: { sensor: 'attic' },
  });
  expect(moveGroup(current, 0, 1).groups.map((group) => group.id)).toEqual(['living', 'attic']);
  expect(moveGroup(current, 0, 9)).toEqual(current);
  expect(renameGroup(current, 'attic', 'Loft').groups[0].name).toBe('Loft');
  expect(addGroup(current, 'Kitchen', 'kitchen').groups).toHaveLength(3);
  expect(addGroup(current, 'Ignored', 'attic').groups).toHaveLength(2);
  expect(current).toEqual(before);
  expect(cloneGroups(current).assignments).not.toBe(current.assignments);
  expect(groupCounts(current)).toEqual(new Map([['living', 1], ['attic', 1]]));
});

test('group icons validate, round-trip immutably and fall back to Home', () => {
  const current = layout();
  const before = structuredClone(current);
  expect(setGroupIcon(current, 'attic', 'garden').groups[0]).toEqual({ id: 'attic', name: 'Attic', icon: 'garden' });
  expect(setGroupIcon(current, 'missing', 'garden')).toEqual(current);
  const withIcon = setGroupIcon(current, 'attic', 'garden');
  expect(setGroupIcon(withIcon, 'attic', 'home').groups[0]).toEqual({ id: 'attic', name: 'Attic' });
  expect(groupIconName('garden')).toBe('garden');
  expect(groupIconName('unknown')).toBe('home');
  expect(groupIconName(undefined)).toBe('home');
  expect(current).toEqual(before);
});

test('group names validate case-insensitively and exclude the renamed identity', () => {
  const current = layout();
  expect(groupNameError(current, '')).toBe('Enter a name for the group.');
  expect(groupNameError(current, 'attic')).toBe('A group already has this name.');
  expect(groupNameError(current, 'attic', 'attic')).toBeNull();
  expect(groupNameError(current, 'x'.repeat(61))).toBe('Use 60 characters or fewer.');
  expect(groupNameError(current, 'Bad\u0007')).toBe('Group names cannot contain control characters.');
});

test('Home blocks resolve explicit and migrated canonical bindings without changing cards', () => {
  const current = layout();
  const explicit: HomeBlock = { id: 'home-block', kind: 'group', name: 'Local', group_id: 'attic', cards: [] };
  expect(homeBlockGroupId(explicit, current)).toBe('attic');
  expect(homeBlockTitle(explicit, current)).toBe('Attic');
  const migrated: HomeBlock = { id: 'living', kind: 'group', name: 'Old name', cards: [] };
  expect(homeBlockGroupId(migrated, current)).toBe('living');
  expect(homeBlockTitle(migrated, current)).toBe('Living room');
  const unbound: HomeBlock = { id: 'local', kind: 'group', name: 'Local only', cards: [] };
  expect(homeBlockGroupId(unbound, current)).toBeUndefined();
  expect(homeBlockTitle(unbound, current)).toBe('Local only');
  const deleted: HomeBlock = { id: 'other', kind: 'group', name: 'Kept', group_id: 'removed', cards: [] };
  expect(homeBlockGroupId(deleted, current)).toBeUndefined();
  expect(homeBlockTitle(deleted, current)).toBe('Kept');
});
