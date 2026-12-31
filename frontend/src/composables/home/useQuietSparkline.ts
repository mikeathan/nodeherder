import { onScopeDispose, ref, watch, type Ref } from 'vue';
import { acquireHistory } from '@/services/history.service';
import { useNow } from '@/composables/useClock';
import { quietSparklinePoints } from '@/domain/home/quietChart';
import type { HistoryRequest } from '@/domain/history/types';

/** One device expose whose 24-hour numeric trend should be loaded for a quiet card. */
export interface QuietSparklineTarget {
  deviceId: string;
  expose: string;
}

/**
 * Load one bounded 24-hour hourly numeric history series for a Quiet card through the existing
 * shared history queue. Releases its subscription on target change/unmount; any failure or missing
 * data leaves `ready` false so the card renders value-only.
 *
 * @param target Getter returning the device/expose to trend, or null when the card should not chart.
 * @returns Reactive polyline points and whether a drawable trend is available.
 */
export function useQuietSparkline(target: () => QuietSparklineTarget | null): {
  points: Ref<string>;
  ready: Ref<boolean>;
} {
  const points = ref('');
  const ready = ref(false);
  let release: (() => void) | null = null;
  let generation = 0;
  let lastTarget = '';
  const visible = ref(typeof document === 'undefined' ? true : !document.hidden);
  const canListen =
    typeof document !== 'undefined' &&
    typeof document.addEventListener === 'function' &&
    typeof document.removeEventListener === 'function';
  let listening = false;
  const onVisibility = () => {
    visible.value = typeof document === 'undefined' ? true : !document.hidden;
  };
  const listenVisibility = () => {
    if (listening || !canListen) return;
    document.addEventListener('visibilitychange', onVisibility);
    listening = true;
  };
  const unlistenVisibility = () => {
    if (!listening || !canListen) return;
    document.removeEventListener('visibilitychange', onVisibility);
    listening = false;
  };
  // One shared clock per interval app-wide; a new bucket refreshes the 24h window while the
  // card is visible (long-lived kiosk sessions would otherwise keep an hours-old sparkline).
  const intervalMs = 15 * 60 * 1000;
  const bucket = useNow(intervalMs);

  watch(
    () => {
      const current = target();
      return current
        ? `${current.deviceId}\u0000${current.expose}\u0000${Math.floor(bucket.value / intervalMs)}\u0000${visible.value ? 1 : 0}`
        : null;
    },
    async () => {
      const currentGeneration = ++generation;
      release?.();
      release = null;
      const current = target();
      const targetKey = current ? `${current.deviceId}\u0000${current.expose}` : '';
      if (targetKey !== lastTarget) {
        points.value = '';
        ready.value = false;
        lastTarget = targetKey;
      }
      if (!current) {
        unlistenVisibility();
        return;
      }
      listenVisibility();
      if (!visible.value) return;
      const to = Date.now();
      const request: HistoryRequest = {
        deviceId: current.deviceId,
        exposes: [current.expose],
        from: to - 24 * 60 * 60 * 1000,
        to,
        // Hourly rollups keep a compact sparkline at 24 points / 24 h instead of 1-minute buckets.
        resolution: '1h',
      };
      let lease: ReturnType<typeof acquireHistory>;
      try {
        lease = acquireHistory(request);
      } catch {
        return;
      }
      release = lease.release;
      try {
        const series = await lease.promise;
        if (currentGeneration !== generation) return;
        const match = series.find((item) => item.name === current.expose) ?? series[0];
        points.value = quietSparklinePoints(match);
        ready.value = points.value.length > 0;
      } catch {
        // Queue limit/cancel/network error: stay value-only without adding a second error surface.
      }
    },
    { immediate: true }
  );

  onScopeDispose(() => {
    generation++;
    release?.();
    release = null;
    unlistenVisibility();
  });

  return { points, ready };
}
