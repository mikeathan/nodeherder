import {
  GLOBAL_SEARCH_CATEGORY_LABELS,
  groupSearchResults,
  searchCandidates,
  type GlobalSearchCandidate,
  type GlobalSearchCategory,
} from '@/domain/global-search';

function candidate(
  id: string,
  title: string,
  category: GlobalSearchCategory = 'device',
  extra: Partial<GlobalSearchCandidate> = {}
): GlobalSearchCandidate {
  return {
    id,
    category,
    title,
    to: { path: `/${id}` },
    ...extra,
  };
}

test('blank or whitespace queries return no candidates', () => {
  const entries = [candidate('d1', 'Hall light')];
  expect(searchCandidates('', entries)).toEqual([]);
  expect(searchCandidates('   \t ', entries)).toEqual([]);
});

test('matching folds case and diacritics and requires every token to match', () => {
  const entries = [
    candidate('cafe', 'Café Light', 'device', {
      description: 'Hall dimmer',
      keywords: ['dimmer'],
    }),
    candidate('other', 'Kitchen Light', 'device', { description: 'Hall' }),
  ];
  expect(searchCandidates('CAFE', entries).map((item) => item.id)).toEqual(['cafe']);
  expect(searchCandidates('cafe hall', entries).map((item) => item.id)).toEqual(['cafe']);
  expect(searchCandidates('cafe kitchen', entries)).toEqual([]);
  expect(searchCandidates('dimmer hall', entries).map((item) => item.id)).toEqual(['cafe']);
});

test('tolerates absent fields in runtime candidate metadata', () => {
  const entries = [
    {
      ...candidate('sparse', 'Sparse'),
      description: undefined,
      keywords: [undefined as unknown as string, 'light'],
    },
  ];
  expect(searchCandidates('light', entries).map((item) => item.id)).toEqual(['sparse']);
});

test('any title match outranks description and keyword matches', () => {
  const entries = [
    candidate('description', 'Lamp', 'device', { description: 'light' }),
    candidate('keyword', 'Torch', 'device', { keywords: ['light'] }),
    candidate('title-substring', 'Flashlight', 'device'),
    candidate('title-exact', 'Light', 'device'),
  ];
  expect(searchCandidates('light', entries).map((item) => item.id)).toEqual([
    'title-exact',
    'title-substring',
    'description',
    'keyword',
  ]);
});

test('title matches rank above description and keyword matches', () => {
  const entries = [
    candidate('keyword', 'Alpha', 'device', { keywords: ['light'] }),
    candidate('description', 'Beta', 'device', { description: 'light' }),
    candidate('prefix', 'Lightstrip', 'device'),
    candidate('exact', 'Light', 'device'),
  ];
  expect(searchCandidates('light', entries).map((item) => item.id)).toEqual([
    'exact',
    'prefix',
    'description',
    'keyword',
  ]);
});

test('ties sort predictably by title, category and id', () => {
  const entries = [
    candidate('b2', 'beta', 'setting'),
    candidate('a2', 'Alpha', 'automation'),
    candidate('a1', 'Alpha', 'device'),
    candidate('a1b', 'Alpha', 'device'),
  ];
  expect(searchCandidates('alp', entries).map((item) => item.id)).toEqual(['a2', 'a1', 'a1b']);
  expect(searchCandidates('beta', entries).map((item) => item.id)).toEqual(['b2']);
  // Re-running always yields the same order.
  expect(searchCandidates('a', entries).map((item) => item.id)).toEqual(
    searchCandidates('a', entries).map((item) => item.id)
  );
});

test('enforces per-category and total bounds deterministically', () => {
  const devices = Array.from({ length: 10 }, (_, index) =>
    candidate(`d${String(index).padStart(2, '0')}`, `Lamp ${String(index).padStart(2, '0')}`)
  );
  const automations = [
    candidate('a1', 'Lamp night mode', 'automation'),
    candidate('a2', 'Lamp timer', 'automation'),
  ];
  const entries = [...devices, ...automations];
  expect(searchCandidates('lamp', entries).map((item) => item.id)).toEqual([
    'd00', 'd01', 'd02', 'd03', 'd04', 'd05', 'd06', 'd07', 'a1', 'a2',
  ]);
  expect(searchCandidates('lamp', entries, { limit: 5, perCategory: 3 }).map((item) => item.id)).toEqual([
    'd00', 'd01', 'd02', 'a1', 'a2',
  ]);
});

test('groups results in fixed category order and drops empty categories', () => {
  const results = [
    candidate('s1', 'Storage', 'setting'),
    candidate('d1', 'Hall light', 'device'),
    candidate('d2', 'Kitchen light', 'device'),
    candidate('i1', 'Weather', 'integration'),
    candidate('a1', 'Light timer', 'automation'),
    candidate('p1', 'Power', 'page'),
  ];
  expect(groupSearchResults(results).map((group) => ({
    category: group.category,
    label: group.label,
    ids: group.items.map((item) => item.id),
  }))).toEqual([
    { category: 'device', label: GLOBAL_SEARCH_CATEGORY_LABELS.device, ids: ['d1', 'd2'] },
    { category: 'automation', label: GLOBAL_SEARCH_CATEGORY_LABELS.automation, ids: ['a1'] },
    { category: 'integration', label: GLOBAL_SEARCH_CATEGORY_LABELS.integration, ids: ['i1'] },
    { category: 'page', label: GLOBAL_SEARCH_CATEGORY_LABELS.page, ids: ['p1'] },
    { category: 'setting', label: GLOBAL_SEARCH_CATEGORY_LABELS.setting, ids: ['s1'] },
  ]);
  expect(groupSearchResults([candidate('a1', 'Only automation', 'automation')]).map((group) => group.category)).toEqual([
    'automation',
  ]);
});
