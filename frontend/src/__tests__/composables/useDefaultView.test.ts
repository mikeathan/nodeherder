const getItem = jest.fn();
const setItem = jest.fn();
const removeItem = jest.fn();
jest.mock('@/utils/storage', () => ({ safeStorage: { getItem, setItem, removeItem } }));

async function preference(stored: string | null = null) {
  getItem.mockReturnValue(stored);
  return import('@/composables/useDefaultView');
}

beforeEach(() => {
  jest.resetModules();
  jest.clearAllMocks();
});

test('loads a valid saved view and shares changes', async () => {
  const { useDefaultView, DEFAULT_VIEW_KEY } = await preference('panel');
  expect(setItem).not.toHaveBeenCalled();
  const first = useDefaultView();
  const second = useDefaultView();
  expect(first.preferred.value).toBe('panel');
  first.toggle('home');
  expect(second.preferred.value).toBe('home');
  expect(setItem).toHaveBeenCalledWith(DEFAULT_VIEW_KEY, 'home');
  second.toggle('home');
  expect(first.preferred.value).toBeNull();
  expect(removeItem).toHaveBeenCalledWith(DEFAULT_VIEW_KEY);
});

test('migrates and persists a legacy route-name preference once', async () => {
  const { useDefaultView, DEFAULT_VIEW_KEY } = await preference('overview');
  expect(useDefaultView().preferred.value).toBe('attention');
  expect(setItem).toHaveBeenCalledTimes(1);
  expect(setItem).toHaveBeenCalledWith(DEFAULT_VIEW_KEY, 'attention');
});

test('keeps the table layout for a legacy Device list preference', async () => {
  const { useDefaultView, DEFAULT_VIEW_KEY } = await preference('devicelist');
  expect(useDefaultView().preferred.value).toBe('devices-table');
  expect(setItem).toHaveBeenCalledWith(DEFAULT_VIEW_KEY, 'devices-table');
});

test('migrates the interim Present preference to Panel', async () => {
  const { useDefaultView, DEFAULT_VIEW_KEY } = await preference('present');
  expect(useDefaultView().preferred.value).toBe('panel');
  expect(setItem).toHaveBeenCalledWith(DEFAULT_VIEW_KEY, 'panel');
});

test.each([null, 'unknown', '/panel', 'editor'])('ignores invalid stored view %p', async (stored) => {
  const { useDefaultView } = await preference(stored);
  expect(useDefaultView().preferred.value).toBeNull();
});

test('does not persist unsupported routes', async () => {
  const { useDefaultView } = await preference();
  const view = useDefaultView();
  // Runtime callers can still pass a stale route name after a deploy; ignore it without writing.
  view.toggle('editor' as never);
  expect(view.preferred.value).toBeNull();
  expect(setItem).not.toHaveBeenCalled();
  expect(removeItem).not.toHaveBeenCalled();
});
