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

/**
 * Keeps a screen wake lock while `enabled` is true and the document is visible.
 * Re-acquires after tab visibility changes or a browser-initiated release, and releases
 * on disable/unmount. Returns the support/active/error state plus manual request/release.
 */
export function useWakeLock(enabled: Ref<boolean>) {
  const supported = typeof navigator !== 'undefined' && Boolean((navigator as WakeLockNavigator).wakeLock);
  const active = ref(false);
  const error = ref<string | null>(null);
  let sentinel: WakeLockSentinelLike | null = null;
  let disposed = false;
  let requestSeq = 0;
  let releasing = false;

  /** Requests a lock if none is held and the panel is visible and enabled. */
  async function request() {
    if (disposed || !enabled.value || !supported) return;
    if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return;
    if (sentinel && !sentinel.released) return;
    const seq = ++requestSeq;
    try {
      const lock = await (navigator as WakeLockNavigator).wakeLock?.request('screen');
      if (!lock) return;
      // A later request/release or unmount supersedes this one.
      if (seq !== requestSeq || disposed || !enabled.value) {
        await lock.release();
        return;
      }
      if (sentinel && sentinel !== lock) await sentinel.release().catch(() => undefined);
      sentinel = lock;
      active.value = true;
      error.value = null;
      lock.addEventListener?.('release', () => {
        if (sentinel !== lock) return;
        sentinel = null;
        active.value = false;
        // The browser released a visible panel's lock (for example after an OS event);
        // try to hold it again unless this release came from our own release().
        if (!releasing && !disposed && enabled.value && document.visibilityState === 'visible') void request();
      });
    } catch {
      active.value = false;
      error.value = 'The browser did not grant a screen wake lock.';
    }
  }

  /** Releases any held lock and invalidates an in-flight request. */
  async function release() {
    requestSeq += 1;
    const lock = sentinel;
    sentinel = null;
    active.value = false;
    error.value = null;
    if (!lock) return;
    releasing = true;
    try {
      await lock.release();
    } catch {
      /* already released by the browser */
    } finally {
      releasing = false;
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
