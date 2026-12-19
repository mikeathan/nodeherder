/**
 * Viewer state for the wireless pane: filtering, isolation and freezing.
 *
 * Stable identities are the only devices shown in the list/detail; rotating addresses are summed
 * into an anonymous nearby summary so identical vendor titles cannot masquerade as separate
 * devices. Everything else is operator intent held in component memory.
 */
import { computed, getCurrentInstance, onUnmounted, ref, shallowRef, watch } from 'vue';
import type {
  ObservationCalibrationView,
  ObservationIdentityView,
  ObservationSnapshot,
  ObservationUnidentifiedSummary,
} from '@/types/observations.type';
import { ObservationDecisions } from '@/types/observations.type';
import {
  identityDecisionKey,
  identityTitle,
  matchesIdentityQuery,
  shownByDefault,
  vendorHex,
  deviceTypeLabel,
} from '@/domain/observations/presentation';
import {
  ANY_RANGE_BAND,
  applyRangeBandHysteresis,
  matchesRangeBand,
  rangeForIdentity,
  type ObservationRangeBand,
  type ObservationRangeBandFilter,
  type ObservationRangeSummary,
} from '@/domain/observations/rangeView';
import {
  ANY_CLASS_GROUP,
  CLASS_GROUPS,
  classGroupOf,
  groupIdentitiesByClass,
  matchesClassGroup,
  orderIdentities,
  type ClassGroup,
  type ObservationClassFilter,
  type ObservationClassGroup,
} from '@/domain/observations/classes';

/** Sort modes offered in the list toolbar. */
export type ObservationSortMode = 'class' | 'recent' | 'nearest' | 'name';

/** Operator-facing labels for the sort control. */
export const OBSERVATION_SORT_LABELS: Readonly<Record<ObservationSortMode, string>> = {
  class: 'By class',
  recent: 'Most recent',
  nearest: 'Nearest',
  name: 'Name A–Z',
};

/** Summary of rotating/unidentified advertisers that will not be listed as devices. */
export type UnidentifiedSummary = {
  count: number;
  groups: { label: string; count: number }[];
};

/**
 * Build the viewer state.
 *
 * `snapshot` is live hub state; operator intent is deliberately component-local and never
 * persisted, so reloading returns to the default view.
 */
export function useObservationViewer(snapshot: () => ObservationSnapshot | null) {
  const facetSelection = ref<Record<string, string[]>>({});
  const onlyNew = ref(false);
  const showDemoted = ref(false);
  const rangeBand = ref<ObservationRangeBandFilter>(ANY_RANGE_BAND);
  const classFilter = ref<ObservationClassFilter>(ANY_CLASS_GROUP);
  const search = ref('');
  const sortMode = ref<ObservationSortMode>('class');

  const liveIdentities = computed<ObservationIdentityView[]>(() => snapshot()?.identities ?? []);
  const frozen = ref<ObservationIdentityView[] | null>(null);
  const paused = computed(() => frozen.value !== null);
  const identities = computed(() => frozen.value ?? liveIdentities.value);

  /** Only stable identities are real devices for list, detail and triage. */
  const stableIdentities = computed(() => identities.value.filter((identity) => identity.stable));

  const calibration = computed<ObservationCalibrationView | undefined>(() => snapshot()?.calibration);

  function groupLabel(vendor: number | undefined, vendorName: string | undefined, deviceType: string | undefined): string {
    const vendorText = vendorName?.trim() || vendorHex(vendor) || 'Unknown';
    const type = deviceTypeLabel(deviceType);
    return type ? `${vendorText} · ${type}` : vendorText;
  }

  /** Rotating advertisers are counted/bucketed, never merged into household devices. */
  const unidentified = computed<UnidentifiedSummary>(() => {
    const fromBackend: ObservationUnidentifiedSummary | undefined = snapshot()?.unidentified;
    if (fromBackend) {
      return {
        count: fromBackend.count,
        groups: fromBackend.groups
          .map((group) => ({
            label: groupLabel(group.vendor, group.vendorName, group.deviceType),
            count: group.count,
          }))
          .sort((a, b) => b.count - a.count || a.label.localeCompare(b.label)),
      };
    }
    // Fallback for an older backend/mock that still lists rotating identities instead of a
    // bounded anonymous summary.
    const groups = new Map<string, number>();
    let count = 0;
    for (const identity of identities.value) {
      if (identity.stable) continue;
      count += 1;
      const label = groupLabel(identity.vendor, identity.vendorName, identity.deviceType);
      groups.set(label, (groups.get(label) ?? 0) + 1);
    }
    return {
      count,
      groups: [...groups.entries()]
        .map(([label, countValue]) => ({ label, count: countValue }))
        .sort((a, b) => b.count - a.count || a.label.localeCompare(b.label)),
    };
  });

  const now = ref(Date.now());
  const clock = setInterval(() => (now.value = Date.now()), 1000);
  // Range band memory is session-only, keyed by stable identity; losing signal clears it so
  // unknown/stale transitions are immediate while jitter cannot flip a band label.
  const bandMemory = new Map<string, ObservationRangeBand>();
  const rawRanges = computed(() => {
    const next = new Map<string, ObservationRangeSummary>();
    for (const identity of identities.value) {
      if (!identity.stable) continue;
      next.set(identity.key, rangeForIdentity(identity, now.value, calibration.value));
    }
    return next;
  });
  const ranges = shallowRef<Map<string, ObservationRangeSummary>>(new Map());
  let lastCalibrationKey = '';
  watch(
    rawRanges,
    (next) => {
      // Hysteresis smooths signal jitter, not configuration changes: a saved/reset calibration
      // takes effect immediately instead of waiting for the incumbent band to be cleared again.
      const calibrationKey = calibration.value ? JSON.stringify(calibration.value) : '';
      if (calibrationKey !== lastCalibrationKey) {
        bandMemory.clear();
        lastCalibrationKey = calibrationKey;
      }
      const applied = new Map<string, ObservationRangeSummary>();
      for (const [key, summary] of next) {
        if (!summary.usable) {
          bandMemory.delete(key);
          applied.set(key, summary);
          continue;
        }
        const adjusted = applyRangeBandHysteresis(summary, bandMemory.get(key));
        bandMemory.set(key, adjusted.band);
        applied.set(key, adjusted);
      }
      for (const key of [...bandMemory.keys()]) {
        if (!next.has(key)) bandMemory.delete(key);
      }
      ranges.value = applied;
    },
    { immediate: true, flush: 'sync' },
  );

  /** Range summary for one identity, including hysteresis and persisted calibration. */
  function rangeFor(identity: Pick<
    ObservationIdentityView,
    'key' | 'rssi' | 'rssiSmoothed' | 'signal' | 'lastSeen' | 'lastSignalAt' | 'primarySource' | 'sources'
  >): ObservationRangeSummary | undefined {
    return ranges.value.get(identity.key);
  }

  function stop(): void {
    clearInterval(clock);
  }
  if (getCurrentInstance()) onUnmounted(stop);

  function togglePause(): void {
    frozen.value = paused.value ? null : liveIdentities.value.map((identity) => ({ ...identity }));
  }

  const facets = computed(() => {
    const declared = new Set<string>();
    for (const source of snapshot()?.sources ?? []) {
      for (const facet of source.facets) declared.add(facet);
    }
    return [...declared];
  });

  const defaultHidingActive = computed(
    () => !showDemoted.value && classFilter.value === ANY_CLASS_GROUP,
  );

  function matchesOtherFilters(identity: ObservationIdentityView, query: string, range: ObservationRangeBandFilter): boolean {
    if (onlyNew.value && identity.decision !== ObservationDecisions.Unknown) return false;
    if (range !== ANY_RANGE_BAND) {
      const summary = rangeFor(identity);
      if (!summary || !matchesRangeBand(summary, range)) return false;
    }
    if (!matchesIdentityQuery(identity, query)) return false;
    return Object.entries(facetSelection.value).every(([facet, values]) => {
      if (values.length === 0) return true;
      if (facet === 'kind') return values.includes(identity.kind);
      if (facet === 'vendor') return values.includes(vendorHex(identity.vendor));
      return true;
    });
  }

  /** Filtered stable identities, in the selected sort order. */
  const visible = computed(() => {
    const query = search.value;
    const range = rangeBand.value;
    const activeClass = classFilter.value;
    const hideByDefault = defaultHidingActive.value;
    const filtered = stableIdentities.value.filter((identity) => {
      if (hideByDefault && !shownByDefault(identity)) return false;
      if (!matchesClassGroup(identity, activeClass)) return false;
      return matchesOtherFilters(identity, query, range);
    });
    if (sortMode.value === 'class') return orderIdentities(filtered);
    return [...filtered].sort((left, right) => {
      if (sortMode.value === 'recent') {
        const delta = Date.parse(right.lastSeen) - Date.parse(left.lastSeen);
        if (Number.isFinite(delta) && delta !== 0) return delta;
      } else if (sortMode.value === 'nearest') {
        const leftRange = rangeFor(left)?.centerMetres ?? Infinity;
        const rightRange = rangeFor(right)?.centerMetres ?? Infinity;
        if (leftRange !== rightRange) return leftRange - rightRange;
      } else if (sortMode.value === 'name') {
        const byName = identityTitle(left).localeCompare(identityTitle(right), undefined, {
          sensitivity: 'base',
        });
        if (byName !== 0) return byName;
      }
      return left.key.localeCompare(right.key);
    });
  });

  const classOptions = computed<(ClassGroup & { count: number })[]>(() => {
    const query = search.value;
    const range = rangeBand.value;
    const counts = new Map<ObservationClassGroup, number>();
    for (const identity of stableIdentities.value) {
      if (!matchesOtherFilters(identity, query, range)) continue;
      const group = classGroupOf(identity).id;
      counts.set(group, (counts.get(group) ?? 0) + 1);
    }
    return CLASS_GROUPS.map((group) => ({ ...group, count: counts.get(group.id) ?? 0 }));
  });

  const grouped = computed(() => groupIdentitiesByClass(visible.value));

  const newCount = computed(
    () => visible.value.filter((identity) => identity.decision === ObservationDecisions.Unknown).length,
  );

  const demotedCount = computed(() => {
    if (!defaultHidingActive.value) return 0;
    return stableIdentities.value.filter((identity) => !shownByDefault(identity)).length;
  });

  const hasDemoted = computed(
    () =>
      classFilter.value === ANY_CLASS_GROUP &&
      stableIdentities.value.some((identity) => !shownByDefault(identity)),
  );

  const activeFilterCount = computed(() => {
    let count = 0;
    if (classFilter.value !== ANY_CLASS_GROUP) count += 1;
    if (onlyNew.value) count += 1;
    if (rangeBand.value !== ANY_RANGE_BAND) count += 1;
    if (search.value.trim()) count += 1;
    for (const values of Object.values(facetSelection.value)) {
      if (values.length > 0) count += 1;
    }
    return count;
  });

  function clearFilters(): void {
    facetSelection.value = {};
    onlyNew.value = false;
    showDemoted.value = false;
    rangeBand.value = ANY_RANGE_BAND;
    classFilter.value = ANY_CLASS_GROUP;
    search.value = '';
  }

  const selectedKey = ref<string | null>(null);
  const selected = computed(
    () => stableIdentities.value.find((identity) => identity.key === selectedKey.value) ?? null,
  );
  const selectionLost = computed(() => selectedKey.value !== null && selected.value === null);

  function selectIdentity(key: string): void {
    selectedKey.value = key;
  }

  function clearSelection(): void {
    selectedKey.value = null;
  }

  function applyDecisionToFrozen(
    key: string,
    decision: ObservationIdentityView['decision'],
    label?: string,
  ): void {
    if (!frozen.value) return;
    frozen.value = frozen.value.map((identity) =>
      identity.key === key || identityDecisionKey(identity) === key
        ? { ...identity, decision, ...(label === undefined ? {} : { label: label || undefined }) }
        : identity,
    );
  }

  return {
    facetSelection,
    onlyNew,
    showDemoted,
    demotedCount,
    hasDemoted,
    rangeBand,
    classFilter,
    classOptions,
    search,
    sortMode,
    identities,
    stableIdentities,
    unidentified,
    calibration,
    ranges,
    rangeFor,
    now,
    paused,
    togglePause,
    facets,
    grouped,
    visible,
    newCount,
    activeFilterCount,
    clearFilters,
    selectedKey,
    selected,
    selectionLost,
    selectIdentity,
    clearSelection,
    applyDecisionToFrozen,
    stop,
  };
}
