const getItem = jest.fn();
const setItem = jest.fn();
const removeItem = jest.fn();
jest.mock('@/utils/storage', () => ({ safeStorage: { getItem, setItem, removeItem } }));

async function preference(stored: string | null = null) {
  getItem.mockReturnValue(stored);
  return import('@/composables/integrations/useIntegrationView');
}

beforeEach(() => {
  jest.resetModules();
  jest.clearAllMocks();
});

test('defaults to List when nothing valid is stored', async () => {
  const { useIntegrationView } = await preference('unsupported');
  const { view } = useIntegrationView();
  expect(view.value).toBe('list');
  expect(setItem).not.toHaveBeenCalled();
});

test('shares the chosen view and persists Card while List clears storage', async () => {
  const { useIntegrationView, INTEGRATIONS_VIEW_KEY } = await preference('card');
  const first = useIntegrationView();
  const second = useIntegrationView();
  expect(first.view.value).toBe('card');
  first.setView('list');
  expect(second.view.value).toBe('list');
  expect(removeItem).toHaveBeenCalledWith(INTEGRATIONS_VIEW_KEY);
  second.setView('card');
  expect(first.view.value).toBe('card');
  expect(setItem).toHaveBeenCalledWith(INTEGRATIONS_VIEW_KEY, 'card');
});

test('ignores unsupported runtime values without touching storage', async () => {
  const { useIntegrationView } = await preference(null);
  const { view, setView } = useIntegrationView();
  setView('table' as never);
  expect(view.value).toBe('list');
  expect(setItem).not.toHaveBeenCalled();
  expect(removeItem).not.toHaveBeenCalled();
});

// Keep this test file a module so its mock fn bindings do not share the global script scope.
export {};
