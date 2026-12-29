import { effectScope, nextTick } from 'vue';
import { store } from '@/store';
import { usePermitJoin, usePermitJoinTracking } from '@/composables/usePermitJoin';

function report(permitJoin: boolean) {
  store.commit('hub/setBridgeSettings', { permitJoin, maxTimeAllowed: { value: 120, unit: 'seconds' } });
}

test('shell owns one countdown across consumer disposal and subsequent permit sessions', async () => {
  jest.useFakeTimers();
  report(false);
  const shell = effectScope();
  shell.run(usePermitJoinTracking);
  const firstConsumer = effectScope();
  const first = firstConsumer.run(usePermitJoin)!;
  const second = usePermitJoin();
  report(true); await nextTick();
  expect(first.remaining.value).toBe(120);
  expect(jest.getTimerCount()).toBe(1);
  jest.advanceTimersByTime(60000);
  expect(first.remaining.value).toBe(60);
  firstConsumer.stop();
  expect(second.remaining.value).toBe(60);
  report(false); await nextTick();
  expect(jest.getTimerCount()).toBe(0);
  report(true); await nextTick();
  expect(second.remaining.value).toBe(120);
  shell.stop();
  expect(jest.getTimerCount()).toBe(0);
  report(false);
  const remount = effectScope();
  remount.run(usePermitJoinTracking);
  report(true); await nextTick();
  expect(usePermitJoin().remaining.value).toBe(120);
  remount.stop();
  jest.useRealTimers();
});

test('absolute permitJoinEndsAt drives the countdown across remounts without resetting', async () => {
  jest.useFakeTimers();
  jest.setSystemTime(new Date('2026-12-29T16:00:00Z'));
  const end = new Date('2026-12-29T16:02:00Z').toISOString();
  const reportAt = (permitJoin: boolean, endsAt?: string) => {
    store.commit('hub/setBridgeSettings', {
      permitJoin,
      maxTimeAllowed: { value: 120, unit: 'seconds' },
      ...(endsAt ? { permitJoinEndsAt: endsAt } : {}),
    });
  };
  reportAt(false);
  const shell = effectScope();
  shell.run(usePermitJoinTracking);
  const consumer = effectScope();
  const permit = consumer.run(usePermitJoin)!;
  reportAt(true, end);
  await nextTick();
  expect(permit.active.value).toBe(true);
  expect(permit.remaining.value).toBe(120);
  await jest.advanceTimersByTimeAsync(60_000);
  expect(permit.remaining.value).toBe(60);

  // A consumer remount and even a new tracking scope keep the absolute deadline.
  consumer.stop();
  shell.stop();
  const remount = effectScope();
  remount.run(usePermitJoinTracking);
  const remounted = usePermitJoin();
  await nextTick();
  expect(remounted.remaining.value).toBe(60);
  expect(remounted.active.value).toBe(true);

  await jest.advanceTimersByTimeAsync(60_000);
  expect(remounted.remaining.value).toBe(0);
  expect(remounted.active.value).toBe(false);
  remount.stop();
  jest.useRealTimers();
  store.commit('hub/setBridgeSettings', { permitJoin: false, maxTimeAllowed: { value: 120, unit: 'seconds' } });
});
