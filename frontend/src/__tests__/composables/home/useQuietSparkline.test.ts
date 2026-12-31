import { effectScope, nextTick } from 'vue';
import { useQuietSparkline } from '@/composables/home/useQuietSparkline';
import { acquireHistory } from '@/services/history.service';
import type { HistorySeries } from '@/domain/history/types';

jest.mock('@/services/history.service', () => ({ acquireHistory: jest.fn() }));

const acquire = acquireHistory as jest.MockedFunction<typeof acquireHistory>;
type VisibilityDocument = {
  hidden?: boolean;
  addEventListener?: (type: string, listener: () => void) => void;
  removeEventListener?: (type: string, listener: () => void) => void;
};
const doc = document as unknown as VisibilityDocument;
const originalDocument = { hidden: doc.hidden, add: doc.addEventListener, remove: doc.removeEventListener };
let hidden = false;
const listeners = new Map<string, Set<() => void>>();

function setHidden(next: boolean) {
  hidden = next;
  for (const listener of [...(listeners.get('visibilitychange') ?? [])]) listener();
}

beforeEach(() => {
  acquire.mockReset();
  hidden = false;
  listeners.clear();
  Object.defineProperty(doc, 'hidden', { configurable: true, get: () => hidden });
  doc.addEventListener = jest.fn((type, listener) => {
    const set = listeners.get(type) ?? new Set();
    set.add(listener);
    listeners.set(type, set);
  });
  doc.removeEventListener = jest.fn((type, listener) => {
    listeners.get(type)?.delete(listener);
  });
});

afterAll(() => {
  if (originalDocument.hidden === undefined) delete doc.hidden;
  else Object.defineProperty(doc, 'hidden', { configurable: true, writable: true, value: originalDocument.hidden });
  if (originalDocument.add === undefined) delete doc.addEventListener;
  else doc.addEventListener = originalDocument.add;
  if (originalDocument.remove === undefined) delete doc.removeEventListener;
  else doc.removeEventListener = originalDocument.remove;
});

const series = (values: number[]): HistorySeries => ({
  name: 'power',
  type: 'numeric',
  unit: 'W',
  from: 0,
  to: 24 * 60 * 60 * 1000,
  data: values.map((value, index) => ({ timestamp: index * 60 * 60 * 1000, value })),
  partial: false,
  resolution: '1h',
});

test('a visible sparkline requests one 24-hour hourly series and releases on scope dispose', async () => {
  const release = jest.fn();
  acquire.mockReturnValue({ promise: Promise.resolve([series([10, 20, 15])]), release });
  const scope = effectScope();
  const result = scope.run(() =>
    useQuietSparkline(() => ({ deviceId: 'socket', expose: 'power' }))
  )!;
  expect(acquire).toHaveBeenCalledTimes(1);
  const request = acquire.mock.calls[0][0];
  expect(request).toMatchObject({ deviceId: 'socket', exposes: ['power'], resolution: '1h' });
  expect(request.to - request.from).toBe(24 * 60 * 60 * 1000);
  expect(doc.addEventListener).toHaveBeenCalledTimes(1);
  await Promise.resolve();
  await Promise.resolve();
  expect(result.ready.value).toBe(true);
  expect(result.points.value).not.toBe('');
  scope.stop();
  expect(release).toHaveBeenCalledTimes(1);
  expect(doc.removeEventListener).toHaveBeenCalledTimes(1);
});

test('hidden tabs do not request history and skip refresh until visible again', async () => {
  hidden = true;
  const release = jest.fn();
  acquire.mockReturnValue({ promise: Promise.resolve([series([10, 20, 15])]), release });
  const scope = effectScope();
  const result = scope.run(() =>
    useQuietSparkline(() => ({ deviceId: 'socket', expose: 'power' }))
  )!;
  expect(acquire).not.toHaveBeenCalled();
  expect(doc.addEventListener).toHaveBeenCalledTimes(1);
  expect(result.ready.value).toBe(false);

  try {
    setHidden(false);
    await nextTick();
    await Promise.resolve();
    await Promise.resolve();
    expect(acquire).toHaveBeenCalledTimes(1);
    expect(result.ready.value).toBe(true);

    setHidden(true);
    await nextTick();
    expect(release).toHaveBeenCalledTimes(1);
    expect(acquire).toHaveBeenCalledTimes(1);

    setHidden(false);
    await nextTick();
    expect(acquire).toHaveBeenCalledTimes(2);
  } finally {
    scope.stop();
  }
  expect(doc.removeEventListener).toHaveBeenCalledTimes(1);
});

test('non-chart targets attach no visibility listener and no request', () => {
  const scope = effectScope();
  scope.run(() => useQuietSparkline(() => null));
  expect(acquire).not.toHaveBeenCalled();
  expect(doc.addEventListener).not.toHaveBeenCalled();
  scope.stop();
});

test('an undrawable or rejected series leaves the card value-only', async () => {
  const release = jest.fn();
  acquire.mockReturnValue({ promise: Promise.resolve([series([10])]), release });
  const scope = effectScope();
  const single = scope.run(() =>
    useQuietSparkline(() => ({ deviceId: 'temperature-1', expose: 'temperature' }))
  )!;
  await Promise.resolve();
  await Promise.resolve();
  expect(single.ready.value).toBe(false);
  expect(single.points.value).toBe('');
  scope.stop();
  expect(release).toHaveBeenCalledTimes(1);

  acquire.mockReturnValue({ promise: Promise.reject(new Error('offline')), release });
  const failingScope = effectScope();
  const failed = failingScope.run(() =>
    useQuietSparkline(() => ({ deviceId: 'temperature-2', expose: 'temperature' }))
  )!;
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  expect(failed.ready.value).toBe(false);
  expect(failed.points.value).toBe('');
  failingScope.stop();
});
