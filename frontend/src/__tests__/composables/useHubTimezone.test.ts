import { beforeEach, describe, expect, test } from '@jest/globals';
import { store } from '@/store/index';
import { createAppconfig } from '@/contracts/settings';
import { useHubTimezone } from '@/composables/useHubTimezone';
import { setDisplayTimeZone } from '@/utils/display-time';

describe('useHubTimezone', () => {
  beforeEach(() => {
    store.commit('hub/clear');
    setDisplayTimeZone(undefined);
  });

  test('reports the configured hub zone', () => {
    const config = createAppconfig();
    config.hub.timezone = 'Europe/Berlin';
    store.commit('hub/setAppConfig', config);

    const { timezone, label } = useHubTimezone();
    expect(timezone.value).toBe('Europe/Berlin');
    expect(label.value).toBe('Europe/Berlin');
  });

  test('falls back to the browser zone when the payload has no zone', () => {
    const { timezone, label } = useHubTimezone();
    expect(timezone.value).toMatch(/\S/);
    expect(label.value).toBe(timezone.value);
  });
});
