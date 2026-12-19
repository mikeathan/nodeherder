import { afterEach, describe, expect, jest, test } from '@jest/globals';
import { effectScope } from 'vue';
import { getAutomationSignals } from '@/services/automation-signals.service';
import { useIntegrationSignalsCatalog } from '@/composables/useIntegrationSignals';
import type { AutomationSignalCatalog } from '@/types/automation-signals.type';

jest.mock('@/services/automation-signals.service', () => ({ getAutomationSignals: jest.fn() }));

const mockedGet = getAutomationSignals as jest.MockedFunction<typeof getAutomationSignals>;

const catalog: AutomationSignalCatalog = {
  instances: [
    {
      id: 'inst-air',
      name: 'Home air',
      providerKey: 'air_quality/open_meteo',
      capability: 'air_quality/v1',
      enabled: true,
      status: 'ready',
      freshness: 'fresh',
      updatedAt: '2026-12-19T12:00:00Z',
      signals: [
        {
          id: 'category',
          label: 'Air quality category',
          kind: 'enum',
          ordered: false,
          options: [{ value: 'poor', label: 'Poor' }],
          available: true,
          value: { kind: 'enum', text: 'poor' },
        },
      ],
    },
  ],
};

afterEach(() => {
  jest.clearAllMocks();
});

describe('useIntegrationSignals', () => {
  test('loads once, exposes the validated catalog and ignores a concurrent reload', async () => {
    let release!: (value: AutomationSignalCatalog) => void;
    const pending = new Promise<AutomationSignalCatalog>((resolve) => {
      release = resolve;
    });
    mockedGet.mockReturnValue(pending);
    const scope = effectScope();
    const context = scope.run(() => useIntegrationSignalsCatalog())!;
    expect(context.loading.value).toBe(true);
    expect(context.loaded.value).toBe(false);
    await expect(context.reload()).resolves.toBe(false);
    expect(mockedGet).toHaveBeenCalledTimes(1);

    release(catalog);
    // Promise resolution and the loader's finally block flush in microtasks.
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
    expect(context.catalog.value).toEqual(catalog);
    expect(context.loaded.value).toBe(true);
    expect(context.loading.value).toBe(false);
    expect(context.error.value).toBe('');
    scope.stop();
  });

  test('bounds load failures and retries after the error', async () => {
    mockedGet.mockRejectedValueOnce(new Error('Integration values are unavailable.'));
    const scope = effectScope();
    const context = scope.run(() => useIntegrationSignalsCatalog())!;
    await Promise.resolve();
    await Promise.resolve();
    expect(context.error.value).toContain('unavailable');
    expect(context.loaded.value).toBe(false);
    expect(context.loading.value).toBe(false);

    mockedGet.mockResolvedValueOnce(catalog);
    await expect(context.reload()).resolves.toBe(true);
    expect(context.catalog.value).toEqual(catalog);
    expect(context.loaded.value).toBe(true);
    expect(context.error.value).toBe('');
    scope.stop();
  });

  test('aborts an in-flight request on scope disposal and ignores its rejection', async () => {
    let signal: AbortSignal | undefined;
    let reject!: (error: Error) => void;
    mockedGet.mockImplementation((abortSignal) => {
      signal = abortSignal;
      return new Promise<AutomationSignalCatalog>((_, fail) => {
        reject = fail;
      });
    });
    const scope = effectScope();
    const context = scope.run(() => useIntegrationSignalsCatalog())!;
    expect(signal?.aborted).toBe(false);
    scope.stop();
    expect(signal?.aborted).toBe(true);
    const abort = new DOMException('aborted', 'AbortError');
    reject(abort);
    await Promise.resolve();
    await Promise.resolve();
    expect(context.catalog.value).toBeNull();
    expect(context.error.value).toBe('');
    expect(context.loading.value).toBe(false);
  });
});
