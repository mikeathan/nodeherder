import { effectScope, nextTick } from 'vue';
import { store } from '@/store';
import { useAutomationsLoader } from '@/composables/useAutomations';
import { captureWsFrames } from '../helpers/ws-capture';

let capture: ReturnType<typeof captureWsFrames>;

beforeEach(() => {
  store.commit('automations/clear');
  store.commit('ws/setConnectionStatus', 'disconnected');
  capture = captureWsFrames();
});

afterEach(() => {
  store.dispatch('ws/disconnect');
  store.commit('automations/clear');
  capture.restore();
});

test('reloads inventory after a hub reconnect history reset', async () => {
  await store.dispatch('automations/init', []);
  expect(store.getters['automations/initialized']()).toBe(true);

  const scope = effectScope();
  scope.run(() => useAutomationsLoader());
  store.commit('automations/resetHistory');
  capture.frames.length = 0;
  store.commit('ws/setConnectionStatus', 'connected');
  await nextTick();
  expect(capture.frames.some((frame) => frame.type === 'loadAutomations')).toBe(true);
  scope.stop();
});
