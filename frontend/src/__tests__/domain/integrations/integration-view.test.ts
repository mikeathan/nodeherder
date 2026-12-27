import { DEFAULT_INTEGRATION_VIEW, isIntegrationView, storedIntegrationView } from '@/domain/integrations/integration-view';

test.each(['list', 'card'] as const)('accepts the supported view %p', (value) => {
  expect(isIntegrationView(value)).toBe(true);
  expect(storedIntegrationView(value)).toBe(value);
});

test.each([null, undefined, '', 'cards', 'table', 1, {}])('falls back to List for unsupported stored value %p', (value) => {
  expect(isIntegrationView(value)).toBe(false);
  expect(storedIntegrationView(value)).toBe(DEFAULT_INTEGRATION_VIEW);
});
