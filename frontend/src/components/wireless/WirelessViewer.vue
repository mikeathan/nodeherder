<script setup lang="ts">
  import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
  import { store } from '@/store';
  import type {
    ObservationCalibrationView,
    ObservationDecision,
    ObservationSourceDescriptor,
  } from '@/types/observations.type';
  import { ObservationDecisions } from '@/types/observations.type';
  import {
    seenLabel,
    sourceDiagnostic,
    sourceIsSilent,
    sourceStatus,
    snapshotSummary,
  } from '@/domain/observations/presentation';
  import {
    DEFAULT_PATH_LOSS_EXPONENT,
    DEFAULT_RX_OFFSET_DB,
    DEFAULT_TX_POWER_AT_1M,
  } from '@/domain/observations/range';
  import { RANGE_BAND_LABELS } from '@/domain/observations/rangeView';
  import {
    OBSERVATION_SORT_LABELS,
    useObservationViewer,
    type ObservationSortMode,
  } from '@/composables/useObservationViewer';
  import IntegrationPageHeader from '@/components/integrations/shared/IntegrationPageHeader.vue';
  import ObservationFilters from './ObservationFilters.vue';
  import ObservationGroupList from './ObservationGroupList.vue';
  import ObservationFocus from './ObservationFocus.vue';
  import ObservationCalibrationEditor from './ObservationCalibrationEditor.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import { OBSERVATION_PROVIDER_KEY } from '@/domain/integrations/observation';
  import { formatWithUnit } from '@/utils/units';
  import { RouteName } from '@/types/router';

  const snapshot = computed(() => store.getters['observations/snapshot']);
  const loaded = computed(() => store.getters['observations/hasData']);
  const stale = computed(() => store.getters['ws/getConnectionStatus'] !== 'connected');

  const pending = ref<Set<string>>(new Set());
  const openSources = ref<Set<string>>(new Set());
  const sortOptions = Object.keys(OBSERVATION_SORT_LABELS) as ObservationSortMode[];
  const detailPane = ref<HTMLElement | null>(null);
  const listPane = ref<HTMLElement | null>(null);

  const {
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
    activeFilterCount,
    clearFilters,
    selectedKey,
    selected,
    selectionLost,
    selectIdentity,
    clearSelection,
    applyDecisionToFrozen,
  } = useObservationViewer(() => snapshot.value);

  const progress = computed(() => snapshot.value?.classification);
  const waitingForEvidence = computed(
    () => stableIdentities.value.length > 0 && progress.value !== undefined && !progress.value.ready,
  );
  const summary = computed(() => snapshotSummary(snapshot.value));
  const observing = computed(() => snapshot.value?.observing !== false);
  const truncated = computed(() => snapshot.value?.truncated === true);
  const sources = computed<ObservationSourceDescriptor[]>(() => snapshot.value?.sources ?? []);
  const calibrationPending = ref(false);
  const activeCalibration = computed(() => ({
    txPowerAt1m: calibration.value?.txPowerAt1m ?? DEFAULT_TX_POWER_AT_1M,
    pathLossExponent: calibration.value?.pathLossExponent ?? DEFAULT_PATH_LOSS_EXPONENT,
    receiverOffsets: calibration.value?.receiverOffsets ?? {},
  }));
  const selectedRange = computed(() => {
    const identity = selected.value;
    if (!identity) return null;
    return (
      rangeFor(identity) ?? {
        band: 'unknown' as const,
        label: RANGE_BAND_LABELS.unknown,
        interval: null,
        centerMetres: null,
        samples: 0,
        stale: false,
        usable: false,
        explanation: '',
      }
    );
  });

  function sourceOffset(id: string): number {
    return activeCalibration.value.receiverOffsets[id] ?? DEFAULT_RX_OFFSET_DB;
  }

  const txPowerText = computed(() =>
    formatWithUnit(activeCalibration.value.txPowerAt1m, 'dBm', { digits: 1 }),
  );

  function sourceOffsetText(id: string): string {
    return formatWithUnit(sourceOffset(id), 'dB', { digits: 1 });
  }

  function saveCalibration(payload: ObservationCalibrationView): void {
    calibrationPending.value = true;
    void store
      .dispatch('ws/request', { event: 'saveObservationCalibration', message: payload })
      .finally(() => {
        calibrationPending.value = false;
      });
  }

  function resetCalibration(): void {
    calibrationPending.value = true;
    void store
      .dispatch('ws/request', { event: 'resetObservationCalibration', message: {} })
      .finally(() => {
        calibrationPending.value = false;
      });
  }
  const silentSources = computed(() => sources.value.filter(sourceIsSilent));
  const rejectedSources = computed(() =>
    sources.value.filter((source) => sourceDiagnostic(source) === 'subscription_rejected'),
  );


  /** A source that previously delivered data but has gone quiet for 2+ minutes may have lost its
   * single raw-advertisement subscriber to another client (e.g. Home Assistant). */
  const quietSources = computed(() => {
    const at = snapshot.value?.at ? Date.parse(snapshot.value.at) : Date.now();
    if (!Number.isFinite(at)) return [];
    return sources.value.filter((source) => {
      const diagnostics = source.diagnostics;
      if (!diagnostics || diagnostics.advertisements === 0 || !diagnostics.lastAdvertisement) return false;
      const last = Date.parse(diagnostics.lastAdvertisement);
      return Number.isFinite(last) && at - last > 2 * 60 * 1000;
    });
  });

  const settingsRoute = computed(() => {
    const instance = store.getters['integrations/instanceForProviderKey'](OBSERVATION_PROVIDER_KEY);
    return instance
      ? { name: RouteName.Integration, params: { id: instance.id }, hash: '#setup' }
      : { name: RouteName.Integrations };
  });

  const emptyMessage = computed(() => {
    const query = search.value.trim();
    if (query) return `No devices match “${query}”.`;
    if (activeFilterCount.value > 0) return 'No devices match the current filters.';
    if (unidentified.value.count > 0) {
      return 'No stable devices shown. Rotating advertisers are counted below rather than listed as devices.';
    }
    return 'Nothing to show. Advertisements appear here as sources report them.';
  });

  function toggleSource(id: string): void {
    const next = new Set(openSources.value);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    openSources.value = next;
  }

  function isSourceOpen(id: string): boolean {
    return openSources.value.has(id);
  }

  function sendDecision(key: string, decision: ObservationDecision, label?: string): void {
    pending.value = new Set(pending.value).add(key);
    applyDecisionToFrozen(key, decision, label);
    const message: Record<string, unknown> = { key, decision };
    if (label !== undefined) message.label = label;
    void store
      .dispatch('ws/emit', { event: 'saveObservationIdentity', message })
      .finally(() => {
        const next = new Set(pending.value);
        next.delete(key);
        pending.value = next;
      });
  }

  function decide(key: string, decision: ObservationDecision): void {
    sendDecision(key, decision);
    if (decision === ObservationDecisions.Known && selected.value) {
      // Keep selection in place; backend rebroadcast supplies the confirmed snapshot.
    }
  }

  function saveLabel(key: string, label: string): void {
    const identity = selected.value;
    if (!identity) return;
    const decision =
      identity.decision === ObservationDecisions.Unknown ? ObservationDecisions.Known : identity.decision;
    sendDecision(key, decision, label);
  }

  function onKeydown(event: KeyboardEvent): void {
    if (event.key !== 'Escape' || selectedKey.value === null || event.defaultPrevented) return;
    const target = event.target;
    if (target instanceof HTMLElement) {
      if (target.isContentEditable) return;
      if (['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)) return;
    }
    clearSelection();
  }

  // The list and detail views swap in place, so move focus with the view rather than leaving
  // it on a detached row/button. Only the selected key is watched: live snapshot object updates
  // must not keep stealing focus while the operator reads the detail.
  watch(
    () => selected.value?.key ?? null,
    async (key, previous) => {
      await nextTick();
      if (key) {
        detailPane.value?.focus({ preventScroll: true });
        detailPane.value?.scrollIntoView({ block: 'start' });
      } else if (previous) {
        listPane.value?.focus({ preventScroll: true });
        listPane.value?.scrollIntoView({ block: 'start' });
      }
    },
  );

  onMounted(() => {
    window.addEventListener('keydown', onKeydown);
    if (!store.getters['integrations/instanceForProviderKey'](OBSERVATION_PROVIDER_KEY)) {
      void store.dispatch('integrations/readInstances').catch(() => {});
    }
  });
  onUnmounted(() => window.removeEventListener('keydown', onKeydown));
</script>

<template>
  <section class="wireless-viewer" aria-labelledby="wireless-title">
    <IntegrationPageHeader :title="'Wireless observation'" :subtitle="summary">
      <template #actions>
        <p v-if="stale" class="wireless-viewer__stale" role="status">
          Disconnected. Showing the last received data.
        </p>
        <UiButton size="sm" icon="settings" :to="settingsRoute">Integration settings</UiButton>
      </template>
    </IntegrationPageHeader>

    <p v-if="loaded && !observing" class="wireless-viewer__notice" role="status">
      Observation is turned off, so nothing is being recorded.
      <RouterLink :to="settingsRoute">Turn it on in the integration settings</RouterLink>.
    </p>

    <p v-if="!loaded" class="wireless-viewer__empty">
      Waiting for the first observation. Enrol a device with Bluetooth proxy enabled to begin.
    </p>

    <template v-else-if="observing">
      <p v-if="truncated" class="wireless-viewer__notice" role="status">
        Showing the most recently heard devices only; the snapshot reached its size limit.
      </p>

      <section v-if="sources.length > 0" class="wireless-viewer__sources" aria-label="Observing sources">
        <div v-for="source in sources" :key="source.id" class="wireless-viewer__source">
          <div class="wireless-viewer__source-main">
            <span
              class="wireless-viewer__source-dot"
              :class="{
                'is-warn': sourceIsSilent(source) || sourceDiagnostic(source),
                'is-danger': sourceDiagnostic(source) === 'subscription_rejected',
              }"
              aria-hidden="true"
            />
            <strong>{{ source.name }}</strong>
            <span class="wireless-viewer__source-status">{{ sourceStatus(source) }}</span>
            <button
              type="button"
              class="wireless-viewer__source-toggle"
              :aria-expanded="isSourceOpen(source.id)"
              @click="toggleSource(source.id)"
            >
              {{ isSourceOpen(source.id) ? 'Hide details' : 'Details' }}
            </button>
          </div>
          <div v-if="isSourceOpen(source.id)" class="wireless-viewer__source-details">
            <div>
              <span class="wireless-viewer__detail-label">Delivery counters · current run</span>
              <div class="wireless-viewer__counters">
                <div><b>{{ source.diagnostics?.advertisements ?? 0 }}</b><span>Raw advertisements</span></div>
                <div><b>{{ source.diagnostics?.decoded ?? 0 }}</b><span>Decoded identities</span></div>
                <div><b>{{ source.diagnostics?.accepted ?? 0 }}</b><span>Accepted</span></div>
                <div><b>{{ source.diagnostics?.coalesced ?? 0 }}</b><span>Coalesced</span></div>
                <div><b>{{ source.diagnostics?.dropped ?? 0 }}</b><span>Dropped</span></div>
              </div>
              <p class="wireless-viewer__caption">
                Last advertisement:
                {{
                  source.diagnostics?.lastAdvertisement
                    ? `${seenLabel(source.diagnostics.lastAdvertisement, now)} (${source.diagnostics.lastAdvertisement})`
                    : 'none yet'
                }}. Counters are lifetime totals for this hub run and reset on restart. Raw advertisement payloads are never stored.
              </p>
            </div>
            <div>
              <span class="wireless-viewer__detail-label">Signal model · saved calibration</span>
              <dl class="wireless-viewer__calibration">
                <div><dt>TX power @ 1 m</dt><dd>{{ txPowerText }}</dd></div>
                <div><dt>Path-loss exponent</dt><dd>{{ activeCalibration.pathLossExponent }}</dd></div>
                <div><dt>Receiver offset</dt><dd>{{ sourceOffsetText(source.id) }}</dd></div>
                <div><dt>Range mapping</dt><dd>{{ RANGE_BAND_LABELS.near }} · {{ RANGE_BAND_LABELS.mid }} · {{ RANGE_BAND_LABELS.far }}</dd></div>
              </dl>
            </div>
          </div>
        </div>
      </section>

      <details class="wireless-viewer__calibration-editor">
        <summary>Range calibration</summary>
        <ObservationCalibrationEditor
          :calibration="calibration"
          :sources="sources"
          :pending="calibrationPending"
          @save="saveCalibration"
          @reset="resetCalibration"
        />
      </details>

      <p v-if="rejectedSources.length > 0" class="wireless-viewer__notice is-danger" role="status">
        ESPHome rejected the advertisement subscription for
        {{ rejectedSources.length === 1 ? rejectedSources[0]!.name : `${rejectedSources.length} sources` }}.
        Confirm <code>bluetooth_proxy</code> and supported firmware.
      </p>

      <p v-if="silentSources.length > 0" class="wireless-viewer__notice" role="status">
        {{ silentSources.length === 1 ? 'One source is' : `${silentSources.length} sources are` }}
        connected but not sending advertisements. Confirm each device has
        <code>bluetooth_proxy</code> in its ESPHome configuration.
      </p>

      <p v-if="quietSources.length > 0" class="wireless-viewer__notice is-warn" role="status">
        No advertisements received recently from
        {{ quietSources.length === 1 ? quietSources[0]!.name : `${quietSources.length} sources` }}.
        ESPHome proxies stream raw advertisements to one API client at a time; another client
        (for example Home Assistant) may have claimed the subscription. Use a dedicated proxy or
        keep only NodeHerder subscribed.
      </p>

      <p v-if="waitingForEvidence" class="wireless-viewer__waiting" role="status">
        <strong>Still gathering evidence.</strong>
        {{ progress?.note }}
        <span v-if="progress && progress.hoursObserved > 0" class="wireless-viewer__waiting-count">
          Best device so far: {{ progress.hoursObserved }} of 24 hours.
        </span>
      </p>

      <section
        v-if="selected && selectedRange"
        ref="detailPane"
        class="wireless-viewer__detail"
        aria-label="Device detail"
        tabindex="-1"
      >
        <ObservationFocus
          :identity="selected"
          :range="selectedRange"
          :calibration="calibration"
          :pending="pending.has(selected.key)"
          :now="now"
          @decide="decide"
          @label="saveLabel"
          @clear="clearSelection"
        />
      </section>

      <div v-show="!selected" class="wireless-viewer__list-view">
        <div class="wireless-viewer__toolbar">
          <UiButton :variant="paused ? 'primary' : 'default'" :aria-pressed="paused" @click="togglePause">
            {{ paused ? 'Resume updates' : 'Pause updates' }}
          </UiButton>
          <span v-if="paused" class="wireless-viewer__paused" role="status">Frozen</span>
          <span class="wireless-viewer__count">
            {{ visible.length }} of {{ stableIdentities.length }} stable devices shown
          </span>
          <label class="wireless-viewer__sort">
            <span>Sort</span>
            <select v-model="sortMode" aria-label="Sort devices">
              <option v-for="option in sortOptions" :key="option" :value="option">
                {{ OBSERVATION_SORT_LABELS[option] }}
              </option>
            </select>
          </label>
        </div>

        <p v-if="selectionLost" class="wireless-viewer__notice" role="status">
          That identity has not been heard recently, so it left the list.
          <button type="button" class="wireless-viewer__link" @click="clearSelection">Show all</button>
        </p>

        <ObservationFilters
          :identities="stableIdentities"
          :facets="facets"
          :selected="facetSelection"
          :only-new="onlyNew"
          :range-band="rangeBand"
          :class-filter="classFilter"
          :class-options="classOptions"
          :search="search"
          :show-demoted="showDemoted"
          :has-demoted="hasDemoted"
          @update:selected="facetSelection = $event"
          @update:only-new="onlyNew = $event"
          @update:range-band="rangeBand = $event"
          @update:class-filter="classFilter = $event"
          @update:search="search = $event"
          @update:show-demoted="showDemoted = $event"
          @clear="clearFilters"
        />

        <p v-if="demotedCount > 0" class="wireless-viewer__demoted" role="status">
          {{ demotedCount }} of {{ stableIdentities.length }} devices hidden — installed equipment that never moves.
          <button type="button" class="wireless-viewer__link" @click="showDemoted = true">Show installed</button>
        </p>

        <section
          ref="listPane"
          class="wireless-viewer__list-pane"
          aria-label="Devices"
          tabindex="-1"
        >
          <div class="wireless-viewer__list-head">
            <h2>Devices</h2>
            <span>Stable identities only</span>
          </div>
          <ObservationGroupList
            :groups="grouped"
            :ranges="ranges"
            :pending="pending"
            :now="now"
            :empty-message="emptyMessage"
            @decide="decide"
            @select="selectIdentity"
          />
          <div v-if="hasDemoted" class="wireless-viewer__hidden-line">
            <span>{{ demotedCount }} installed {{ demotedCount === 1 ? 'device' : 'devices' }} hidden by class filter</span>
            <button type="button" class="wireless-viewer__link" @click="showDemoted = !showDemoted">
              {{ showDemoted ? 'Hide installed' : 'Show them' }}
            </button>
          </div>
          <details v-if="unidentified.count > 0" class="wireless-viewer__anon">
            <summary>{{ unidentified.count }} unidentified advertisers nearby (rotating addresses)</summary>
            <p class="wireless-viewer__caption">
              Counts by coarse vendor/type hint only. They are not devices, have no history or
              decisions, and are never assigned range or a room target.
            </p>
            <div class="wireless-viewer__anon-groups">
              <span v-for="group in unidentified.groups" :key="group.label">
                {{ group.label }} × {{ group.count }}
              </span>
            </div>
          </details>
        </section>
      </div>
    </template>
  </section>
</template>

<style scoped>
  .wireless-viewer {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    padding: 1.25rem;
    min-width: 0;
  }

  .wireless-viewer__notice,
  .wireless-viewer__empty,
  .wireless-viewer__waiting,
  .wireless-viewer__demoted {
    margin: 0;
    padding: 0.6rem 0.75rem;
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface);
    color: var(--nh-text-muted);
    font-size: 0.78rem;
    line-height: 1.45;
  }

  .wireless-viewer__notice a,
  .wireless-viewer__link {
    color: var(--nh-accent);
    font-weight: 650;
    text-decoration: underline;
  }

  .wireless-viewer__notice.is-warn {
    border-color: color-mix(in srgb, var(--nh-warn) 45%, transparent);
    background: color-mix(in srgb, var(--nh-warn) 12%, var(--nh-surface));
    color: var(--nh-text);
  }

  .wireless-viewer__notice.is-danger {
    border-color: color-mix(in srgb, var(--nh-danger) 45%, transparent);
    background: color-mix(in srgb, var(--nh-danger) 10%, var(--nh-surface));
    color: var(--nh-text);
  }

  .wireless-viewer__link {
    border: 0;
    background: transparent;
    padding: 0;
    font: inherit;
    cursor: pointer;
    margin-left: 0.35rem;
  }

  .wireless-viewer__waiting {
    border-left: 3px solid var(--nh-accent);
  }

  .wireless-viewer__waiting-count {
    display: block;
    margin-top: 0.15rem;
    font-variant-numeric: tabular-nums;
  }

  .wireless-viewer__stale {
    color: var(--nh-warn);
    margin: 0;
    font-size: 0.82rem;
  }

  .wireless-viewer__sources {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }

  .wireless-viewer__calibration-editor {
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
  }

  .wireless-viewer__calibration-editor > summary {
    cursor: pointer;
    padding: 0.55rem 0.7rem;
    font-size: 0.78rem;
    font-weight: 600;
  }

  .wireless-viewer__source {
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    overflow: hidden;
  }

  .wireless-viewer__source-main {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.35rem 0.65rem;
    padding: 0.55rem 0.7rem;
    font-size: 0.78rem;
  }

  .wireless-viewer__source-main strong {
    font-size: 0.82rem;
  }

  .wireless-viewer__source-dot {
    width: 0.55rem;
    height: 0.55rem;
    border-radius: 50%;
    background: var(--nh-ok);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--nh-ok) 18%, transparent);
    flex: none;
  }

  .wireless-viewer__source-dot.is-warn {
    background: var(--nh-warn);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--nh-warn) 18%, transparent);
  }

  .wireless-viewer__source-dot.is-danger {
    background: var(--nh-danger);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--nh-danger) 18%, transparent);
  }

  .wireless-viewer__source-status {
    color: var(--nh-text-muted);
    font-size: 0.74rem;
  }

  .wireless-viewer__source-toggle {
    margin-left: auto;
    border: 1px solid var(--nh-border);
    border-radius: 0.5rem;
    background: transparent;
    color: var(--nh-text-muted);
    padding: 0.2rem 0.55rem;
    font: inherit;
    font-size: 0.7rem;
    cursor: pointer;
  }

  .wireless-viewer__source-details {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(220px, 0.8fr);
    gap: 0.9rem;
    padding: 0.65rem 0.7rem;
    border-top: 1px solid var(--nh-border);
  }

  .wireless-viewer__detail-label {
    display: block;
    margin-bottom: 0.3rem;
    color: var(--nh-text-muted);
    font-size: 0.64rem;
    font-weight: 650;
    letter-spacing: 0.05em;
    text-transform: uppercase;
  }

  .wireless-viewer__counters {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(100px, 1fr));
    gap: 0.35rem;
  }

  .wireless-viewer__counters > div {
    border: 1px solid var(--nh-border);
    border-radius: 0.5rem;
    padding: 0.4rem 0.5rem;
    background: var(--nh-bg);
  }

  .wireless-viewer__counters b {
    display: block;
    font-family: var(--nh-font-mono);
    font-size: 0.9rem;
  }

  .wireless-viewer__counters span {
    color: var(--nh-text-muted);
    font-size: 0.65rem;
  }

  .wireless-viewer__caption {
    margin: 0.4rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    line-height: 1.4;
  }

  .wireless-viewer__calibration {
    margin: 0;
    display: grid;
    gap: 0.3rem;
    font-size: 0.72rem;
  }

  .wireless-viewer__calibration > div {
    display: flex;
    justify-content: space-between;
    gap: 0.5rem;
    border-bottom: 1px dashed var(--nh-border);
    padding-bottom: 0.25rem;
  }

  .wireless-viewer__calibration dt {
    color: var(--nh-text-muted);
  }

  .wireless-viewer__calibration dd {
    margin: 0;
    font-family: var(--nh-font-mono);
    text-align: right;
  }

  .wireless-viewer__toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
  }

  .wireless-viewer__paused {
    color: var(--nh-warn);
    font-size: 0.78rem;
  }

  .wireless-viewer__count {
    color: var(--nh-text-muted);
    font-size: 0.76rem;
  }

  .wireless-viewer__sort {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    margin-left: auto;
    color: var(--nh-text-muted);
    font-size: 0.74rem;
  }

  .wireless-viewer__sort select {
    background: var(--nh-surface);
    color: var(--nh-text);
    border: 1px solid var(--nh-border);
    border-radius: 0.5rem;
    font: inherit;
    font-size: 0.74rem;
    padding: 0.25rem 0.4rem;
  }

  .wireless-viewer__list-view {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    min-width: 0;
  }

  .wireless-viewer__list-pane {
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    overflow: hidden;
    min-width: 0;
    scroll-margin-top: calc(var(--nh-header-h) + 0.75rem);
  }

  .wireless-viewer__detail {
    min-width: 0;
    scroll-margin-top: calc(var(--nh-header-h) + 0.75rem);
  }

  .wireless-viewer__list-pane:focus-visible,
  .wireless-viewer__detail:focus-visible {
    outline: 2px solid var(--nh-accent);
    outline-offset: 2px;
    border-radius: var(--nh-radius-m);
  }

  .wireless-viewer__list-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 0.5rem;
    padding: 0.6rem 0.75rem;
    border-bottom: 1px solid var(--nh-border);
  }

  .wireless-viewer__list-head h2 {
    margin: 0;
    font-size: 0.82rem;
  }

  .wireless-viewer__list-head span {
    color: var(--nh-text-muted);
    font-size: 0.68rem;
  }

  .wireless-viewer__hidden-line {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0.4rem;
    padding: 0.55rem 0.75rem;
    border-top: 1px solid var(--nh-border);
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }

  .wireless-viewer__anon {
    padding: 0.55rem 0.75rem;
    border-top: 1px solid var(--nh-border);
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }

  .wireless-viewer__anon summary {
    color: var(--nh-text);
    font-weight: 600;
    cursor: pointer;
  }

  .wireless-viewer__anon-groups {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
    margin-top: 0.45rem;
  }

  .wireless-viewer__anon-groups span {
    border: 1px dashed var(--nh-border-strong);
    border-radius: 999px;
    padding: 0.12rem 0.45rem;
    font-size: 0.66rem;
  }

  @media (max-width: 1099px) {
    .wireless-viewer__source-details {
      grid-template-columns: minmax(0, 1fr);
    }
  }

  @media (max-width: 899px) {
    .wireless-viewer {
      padding: 0.75rem;
      gap: 0.65rem;
    }

    .wireless-viewer__sort {
      margin-left: 0;
      width: 100%;
    }

    .wireless-viewer__sort select {
      flex: 1;
    }
  }
</style>
