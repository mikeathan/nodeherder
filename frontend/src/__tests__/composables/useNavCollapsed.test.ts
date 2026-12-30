const mockStore = new Map<string, string>();

jest.mock('@/utils/storage', () => ({
  safeStorage: {
    getItem: (key: string) => mockStore.get(key) ?? null,
    setItem: (key: string, value: string) => void mockStore.set(key, value),
    removeItem: (key: string) => void mockStore.delete(key),
  },
}));

import { NAV_COLLAPSED_STORAGE_KEY, useNavCollapsed } from '@/composables/useNavCollapsed';

test('desktop nav collapse preference round-trips through presentation storage only', () => {
  mockStore.clear();
  const nav = useNavCollapsed();
  nav.expand();
  expect(nav.collapsed.value).toBe(false);
  expect(mockStore.get(NAV_COLLAPSED_STORAGE_KEY)).toBe('0');
  nav.collapse();
  expect(nav.collapsed.value).toBe(true);
  expect(mockStore.get(NAV_COLLAPSED_STORAGE_KEY)).toBe('1');
  nav.toggle();
  expect(nav.collapsed.value).toBe(false);
  expect([...mockStore.keys()]).toEqual([NAV_COLLAPSED_STORAGE_KEY]);
});
