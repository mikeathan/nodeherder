/*
 * Screen Wake Lock for panel mode (FEAT-11 / FEUI-06). The lock is requested only while
 * the panel requests it and the document is visible; browsers release it on tab hide,
 * so visibility changes re-acquire it. Unsupported/rejected requests are non-fatal:
 * the panel stays usable and the setting dialog explains the limitation.
 */
import { onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue';

type WakeLockSentinelLike = {
  released: boolean;
  release: () => Promise<void>;
  addEventListener?: (type: 'release', listener: () => void) => void;
};

type WakeLockNavigator = Navigator & {
  wakeLock?: { request: (type: 'screen') => Promise<WakeLockSentinelLike> };
};

export function useWakeLock(enabled: Ref<boolean>) {
  const supported = typeof navigator !== 'undefined' && Boolean((navigator as WakeLockNavigator).wakeLock);
  const active = ref(false);
  const error = ref<string | null>(null);
  let sentinel: WakeLockSentinelLike | null = null;
  let disposed = false;

  async function request() {
    if (disposed || !enabled.value || !supported) return;
    if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return;
    try {
      const lock = await (navigator as WakeLockNavigator).wakeLock?.request('screen');
      if (!lock) return;
      if (disposed || !enabled.value) {
        await lock.release();
        return;
      }
      sentinel = lock;
      active.value = true;
      error.value = null;
      lock.addEventListener?.('release', () => {
        if (sentinel === lock) {
          sentinel = null;
          active.value = false;
        }
      });
    } catch {
      active.value = false;
      error.value = 'The browser did not grant a screen wake lock.';
    }
  }

  async function release() {
    const lock = sentinel;
    sentinel = null;
    active.value = false;
    if (!lock) return;
    try {
      await lock.release();
    } catch {
      /* already released by the browser */
    }
  }

  function onVisibilityChange() {
    if (document.visibilityState === 'visible') void request();
  }

  onMounted(() => {
    void request();
    document.addEventListener('visibilitychange', onVisibilityChange);
  });
  watch(enabled, (on) => {
    if (on) void request();
    else void release();
  });
  onBeforeUnmount(() => {
    disposed = true;
    document.removeEventListener('visibilitychange', onVisibilityChange);
    void release();
  });

  return { supported, active, error, request, release };
}
