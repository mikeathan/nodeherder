/*
 * Zigbee permit join (bridgePermitJoin command). The bridge reports its state and
 * absolute end instant in bridge/info-driven bridgeConfig messages; the countdown is
 * derived from that instant so navigation, remounts and other tabs stay correct. For
 * older hubs/fixtures without permitJoinEndsAt it falls back to a local duration timer.
 */
import { computed, onScopeDispose, ref, watch } from 'vue';
import { store } from '@/store';
import { BridgeSettingsType } from '@/types/settings.type';

export const PERMIT_JOIN_SECONDS = 120;

const startedAt = ref<number | null>(null);
const now = ref(Date.now());

const bridge = () => store.getters['hub/bridge']() as BridgeSettingsType | undefined;

/** Parses the optional absolute end instant into epoch milliseconds, or null when absent/invalid. */
function bridgeEndsAt(): number | null {
  const value = bridge()?.permitJoinEndsAt;
  if (typeof value !== 'string' || !value.trim()) return null;
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? parsed : null;
}

/** The application shell owns tracking, including while panel mode hides its consumers. */
export function usePermitJoinTracking() {
  watch(
    () => `${bridge()?.permitJoin === true}:${bridge()?.permitJoinEndsAt ?? ''}`,
    (_state, _previous, onCleanup) => {
      const active = bridge()?.permitJoin === true;
      startedAt.value = active ? Date.now() : null;
      now.value = Date.now();
      if (active) {
        const ticker = setInterval(() => (now.value = Date.now()), 1000);
        onCleanup(() => clearInterval(ticker));
      }
    },
    { immediate: true }
  );
  onScopeDispose(() => {
    startedAt.value = null;
  });
}

export function usePermitJoin() {
  const reportedActive = computed(() => bridge()?.permitJoin === true);
  const endsAt = computed(() => bridgeEndsAt());
  const duration = computed(() => bridge()?.maxTimeAllowed?.value || PERMIT_JOIN_SECONDS);
  const remaining = computed(() => {
    if (!reportedActive.value) return 0;
    const end = endsAt.value;
    if (end !== null) return Math.max(0, Math.ceil((end - now.value) / 1000));
    if (startedAt.value === null) return 0;
    return Math.max(0, duration.value - Math.floor((now.value - startedAt.value) / 1000));
  });
  const active = computed(() => reportedActive.value && remaining.value > 0);
  const label = computed(() => {
    const s = remaining.value;
    return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
  });
  return {
    active,
    remaining,
    label,
    start: () => store.dispatch('hub/enablePermitJoin', PERMIT_JOIN_SECONDS),
    stop: () => store.dispatch('hub/disablePermitJoin'),
  };
}
