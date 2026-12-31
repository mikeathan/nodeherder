import { parseGroupsLayout } from '@/contracts/groups';

const valid = () => ({
  version: 1,
  revision: 2,
  etag: '"groups"',
  groups: [{ id: 'attic', name: 'Attic' }],
  assignments: { lamp: 'attic' },
});

test('group icon tokens round-trip and reject invalid wire values', () => {
  const withIcon = {
    ...valid(),
    groups: [{ id: 'attic', name: 'Attic', icon: 'garden' }],
  };
  expect(parseGroupsLayout(withIcon).groups[0]).toEqual({ id: 'attic', name: 'Attic', icon: 'garden' });
  expect(parseGroupsLayout({ ...valid(), groups: [{ id: 'attic', name: 'Attic', icon: '' }] }).groups[0]).toEqual({
    id: 'attic',
    name: 'Attic',
  });
  expect(parseGroupsLayout({ ...valid(), groups: [{ id: 'attic', name: 'Attic', icon: null }] }).groups[0]).toEqual({
    id: 'attic',
    name: 'Attic',
  });
  for (const icon of ['Attic', 'has space', 'a'.repeat(33), '1st', 'bad_icon']) {
    expect(() =>
      parseGroupsLayout({ ...valid(), groups: [{ id: 'attic', name: 'Attic', icon }] })
    ).toThrow();
  }
});

test('groups parser owns assignments and rejects invalid group state', () => {
  const raw = valid();
  const parsed = parseGroupsLayout(raw);
  raw.assignments.lamp = 'other';
  expect(parsed.assignments.lamp).toBe('attic');
  expect(parseGroupsLayout({ version: 1, revision: 0, etag: '""', groups: [], assignments: {} })).toEqual({
    version: 1,
    revision: 0,
    etag: '""',
    groups: [],
    assignments: {},
  });
  for (const value of [
    null,
    {},
    { ...valid(), version: 2 },
    { ...valid(), revision: 1.5 },
    { ...valid(), groups: null },
    { ...valid(), assignments: null },
    { ...valid(), groups: [{ id: 'attic', name: 'Attic' }, { id: 'other', name: 'attic' }] },
    { ...valid(), groups: [{ id: '', name: 'Attic' }] },
    { ...valid(), groups: [{ id: 'attic', name: ' Attic ' }] },
    { ...valid(), groups: [{ id: 'attic', name: 'a'.repeat(61) }] },
    { ...valid(), assignments: { lamp: 'missing' } },
    { ...valid(), assignments: { '': 'attic' } },
    { ...valid(), extra: true },
  ]) {
    expect(() => parseGroupsLayout(value)).toThrow();
  }
});
