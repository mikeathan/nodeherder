<script setup lang="ts">
  import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
  import { copyWorkspace, screenPoint } from '@/domain/spatial/workspace';
  import {
    SPATIAL_DEFAULT_ORIENTATION,
    SPATIAL_DEFAULT_SCALE_MM,
    SPATIAL_ILLUSTRATIVE_FOV,
  } from '@/domain/spatial';
  import { sensorProjectedPoint } from '@/domain/spatial/canvas';
  import { fittedPointsBounds, positionViewMetrics, zoomAnchorPoint } from '@/domain/spatial/positions';
  import { SpatialViewIds } from '@/domain/spatial/view';
  import type { ZoneOccupancy } from '@/domain/spatial/occupancy';
  import { type HeatCell } from '@/domain/spatial/analytics';
  import { useDeviceSettings } from '@/composables/useDeviceSettings';
  import {
    usePositionsHistory,
    POSITIONS_PRESETS,
    type PositionsPreset,
  } from '@/composables/positions/usePositionsHistory';
  import { usePositionsPlayback } from '@/composables/positions/usePositionsPlayback';
  import { useElementSize } from '@/composables/positions/useElementSize';
  import {
    emptyRecordingLabel,
    heatLegendLabel,
    positionReadoutLabel,
  } from '@/domain/spatial/positions-labels';
  import {
    POSITIONS_HOP_MM,
    POSITIONS_IDLE_GAP_MS,
    POSITIONS_LAST_KNOWN_MS,
    idleSpans,
    playedDistanceMm,
    sessionSegments,
    trailGroups,
  } from '@/domain/spatial/playback';
  import {
    latestSampleAt,
    playbackHopLinks,
    playbackTrail,
    playbackTracks,
    recordedEnvelope,
    sessionPreviewTrails,
  } from '@/domain/spatial/positions-playback';
  import SpatialCanvas from './SpatialCanvas.vue';
  import SpatialViewer from './SpatialViewer.vue';
  import PositionsCoverageBar from './PositionsCoverageBar.vue';
  import PositionsSessionRail from './PositionsSessionRail.vue';
  import PositionsTransport from './PositionsTransport.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiDialog from '@/components/ui/UiDialog.vue';
  import UiSegmented from '@/components/ui/UiSegmented.vue';

  type PositionsView = 'player' | 'heatmap';

  const props = defineProps<{ deviceId: string }>();
  const { settings } = useDeviceSettings(() => props.deviceId);
  const workspace = computed(() => copyWorkspace(settings.value.spatial?.workspace));
  const noOccupancy: ReadonlyMap<string, ZoneOccupancy> = new Map();

  const history = usePositionsHistory(() => props.deviceId);
  // Destructured to top-level bindings: Vue unwraps refs in the template only for setup-level
  // bindings, not for properties reached through an object returned by a composable.
  const {
    preset,
    from,
    to,
    sessions,
    points,
    cells,
    selected,
    confirmed,
    supersededAt,
    sessionsLoading,
    pointsLoading,
    heatmapLoading,
    sessionsError,
    pointsError,
    heatmapError,
    loadPoints,
    ensureHeatmap,
    refresh,
    choosePreset,
  } = history;

  const playbackState = usePositionsPlayback({
    sessions,
    confirmed,
    load: (sessionId) => loadPoints(sessionId),
    supersededAt,
  });
  const {
    time,
    playing,
    speed,
    reachedEnd,
    awaitingCrossing,
    pendingGap,
    skippedGap,
    neighbours,
    recordings,
    playback,
  } = playbackState;

  const VIEW_OPTIONS: readonly { value: PositionsView; label: string }[] = [
    { value: 'player', label: 'Player' },
    { value: 'heatmap', label: 'Heatmap' },
  ];
  const RANGE_OPTIONS: readonly { value: PositionsPreset; label: string }[] = POSITIONS_PRESETS.map(
    (value) => ({ value, label: value })
  );

  const view = ref<PositionsView>('player');
  const showPath = ref(true);
  const showGrid = ref(true);
  const sheetOpen = ref(false);
  const railOpen = ref(true);
  const zoom = ref(1);
  const zoomAnchor = ref<{ x: number; y: number } | null>(null);
  const showFov = ref(false);
  const showDistances = ref(false);
  const viewer = ref<HTMLElement | null>(null);
  const { width: viewerWidth, height: viewerHeight, measure: measureViewer } = useElementSize(viewer);

  const configuredFov = computed(() => workspace.value.sensor.fov);
  const displayFov = computed(() =>
    configuredFov.value > 0 ? configuredFov.value : SPATIAL_ILLUSTRATIVE_FOV
  );
  const activeSession = computed(() =>
    sessions.value.find((session) => session.id === confirmed.value)
  );
  const sessionsNewestFirst = computed(() => [...sessions.value].sort((a, b) => b.from - a.from));
  const overview = computed(() => recordedEnvelope(sessions.value, from.value, to.value));
  const segments = computed(() =>
    sessionSegments(sessions.value, overview.value.from, overview.value.to)
  );
  const cellCount = computed(() => cells.value.length);
  const heatMax = computed(() =>
    cells.value.reduce((max, cell) => Math.max(max, cell.count), 0)
  );
  const legendLabel = computed(() => heatLegendLabel(heatMax.value));

  /** Heat cells with their intensity normalised for the canvas. */
  const heat = computed<HeatCell[]>(() => {
    const max = Math.max(1, heatMax.value);
    return cells.value.map((cell) => ({ ...cell, intensity: cell.count / max }));
  });

  /** Confirmed points projected into screen millimetres, with their timestamps. */
  const projectedPoints = computed(() =>
    points.value.map((point) => ({
      at: point.at,
      ...sensorProjectedPoint(point, workspace.value.sensor, SPATIAL_DEFAULT_ORIENTATION),
    }))
  );
  const shownHeatCells = computed(() => (view.value === 'heatmap' ? cells.value : []));

  /**
   * Fitted view box for the canvas; zoom shrinks it around the anchor. The player contains the
   * confirmed recording's points; the heatmap contains the range's heat cells (not a single
   * recording's points), so confirming a session in the background cannot move the heatmap.
   */
  const fittedBounds = computed(() =>
    fittedPointsBounds({
      workspace: workspace.value,
      points: view.value === 'player' ? projectedPoints.value : [],
      heatCells: shownHeatCells.value,
      orientation: SPATIAL_DEFAULT_ORIENTATION,
    })
  );
  const viewMetrics = computed(() =>
    positionViewMetrics({
      bounds: fittedBounds.value,
      center: screenPoint(workspace.value.sensor, SPATIAL_DEFAULT_ORIENTATION),
      viewerWidth: viewerWidth.value,
      viewerHeight: viewerHeight.value,
      zoom: zoom.value,
    })
  );
  const baseViewBox = computed(() => viewMetrics.value.viewBox);
  const symbolScale = computed(() => viewMetrics.value.symbolScale);
  const labelStroke = computed(() => viewMetrics.value.labelStroke);
  /** Session/preset/view switches clear the viewer's pan. */
  const resetKey = computed(() => `${confirmed.value}:${preset.value}:${view.value}`);

  /**
   * Re-anchors the zoom on what is currently on screen. Called when the level changes or the
   * operator moves the playhead, never on a playback tick.
   */
  function captureZoomAnchor(): void {
    zoomAnchor.value =
      zoom.value > 1
        ? zoomAnchorPoint({
            heatCells: cells.value,
            projectedPoints: projectedPoints.value,
            at: time.value,
            sensor: workspace.value.sensor,
            orientation: SPATIAL_DEFAULT_ORIENTATION,
            heatmap: view.value === 'heatmap',
          })
        : null;
  }

  /** Explicit seeks re-anchor the zoom; playback ticks leave the view fixed. */
  function seekTo(value: number): void {
    playback.seek(value);
    captureZoomAnchor();
  }

  const groupedTrails = computed(() => trailGroups(points.value, time.value));
  const trails = computed(() =>
    groupedTrails.value
      .filter((group) => group.points.length)
      .map((group) => playbackTrail(group.slot, group.points))
  );
  const recentTrails = computed(() =>
    groupedTrails.value
      .filter((group) => group.recent.length > 1)
      .map((group) => playbackTrail(group.slot, group.recent))
  );
  /** Full-recording path preview, shown behind the played trail so the canvas never looks empty. */
  const previewTrails = computed(() => sessionPreviewTrails(points.value));
  const currentSampleAt = computed(() => latestSampleAt(points.value, time.value));

  /**
   * Spans with no recorded sample, including the head and tail of the recording. The transport
   * draws the same spans, so the idle notice and the stripes cannot disagree.
   */
  const idleGaps = computed(() =>
    activeSession.value
      ? idleSpans(points.value, activeSession.value.from, activeSession.value.to)
      : []
  );
  const activeIdleGap = computed(
    () => idleGaps.value.find((gap) => time.value >= gap.from && time.value < gap.to) ?? null
  );
  const tracks = computed(() =>
    playbackTracks(points.value, time.value, activeIdleGap.value !== null, POSITIONS_LAST_KNOWN_MS)
  );
  /** Current recorded coordinates per slot, in the same units the canvas draws. */
  const readoutLines = computed(() => tracks.value.map((track) => positionReadoutLabel(track)));
  const hopLinks = computed(() =>
    playbackHopLinks(points.value, time.value, POSITIONS_IDLE_GAP_MS, POSITIONS_HOP_MM)
  );
  const idleForMs = computed(() => {
    const gap = activeIdleGap.value;
    return gap && currentSampleAt.value ? Math.max(0, time.value - gap.from) : 0;
  });
  const distanceMm = computed(() => playedDistanceMm(points.value, time.value));
  const totalDistanceMm = computed(() => playedDistanceMm(points.value, Number.POSITIVE_INFINITY));

  const hasRecordings = computed(() => recordings.value.length > 1);
  /** What an empty-looking recording means, given what its own summary claimed. */
  const emptyRecordingText = computed(() =>
    emptyRecordingLabel(activeSession.value?.points ?? 0)
  );
  /** Requested but not yet confirmed; shown as pending, never as current. */
  const pendingId = computed(() => (selected.value !== confirmed.value ? selected.value : ''));

  /** Selects a recording without starting playback. */
  function selectSession(id: string): void {
    if (!id) return;
    selected.value = id;
    sheetOpen.value = false;
    void playbackState.select(id);
  }

  /** Plays one recording from a recorded moment inside it. */
  function playFrom(payload: { id: string; at: number }): void {
    if (!payload.id) return;
    selected.value = payload.id;
    sheetOpen.value = false;
    void playbackState.play(payload.id, payload.at);
  }

  /** Starts the whole filtered history at its earliest recording. */
  function playAll(): void {
    const first = recordings.value[0];
    if (!first) return;
    selected.value = first.id;
    sheetOpen.value = false;
    void playbackState.play(first.id, first.from);
  }

  /** Moves to the adjacent recording, keeping the play/pause state. */
  function goToRecording(id: string | null): void {
    if (!id) return;
    selected.value = id;
    sheetOpen.value = false;
    void playbackState.goTo(id);
  }

  /**
   * Chapter-style shortcuts, matching the players this view is modelled on. They require Shift so
   * they never fight the scrubber's own arrow keys, and they do nothing in the heatmap view.
   */
  function onKeydown(event: KeyboardEvent): void {
    if (view.value !== 'player' || !event.shiftKey) return;
    // A window-level shortcut must not steal a chord from an input, a modifier chord, or a
    // dialog sitting on top of the player.
    if (event.altKey || event.ctrlKey || event.metaKey) return;
    if (sheetOpen.value) return;
    const target = event.target as HTMLElement | null;
    if (target && (target.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName))) return;
    if (event.key === 'ArrowRight') {
      event.preventDefault();
      goToRecording(neighbours.value.next);
    } else if (event.key === 'ArrowLeft') {
      event.preventDefault();
      goToRecording(neighbours.value.previous);
    }
  }
  onMounted(() => window.addEventListener('keydown', onKeydown));
  onBeforeUnmount(() => window.removeEventListener('keydown', onKeydown));

  watch(zoom, captureZoomAnchor);
  // A recording change while zoomed must re-anchor: the baseline did this after every load, and
  // without it the zoom keeps the previous recording's target. Post-flush so the new playhead is
  // already placed when the anchor is read.
  watch(confirmed, () => captureZoomAnchor(), { flush: 'post' });
  // Heat cells arrive after the view switch on a fresh range; anchor on their centre only when
  // the operator is already zoomed, and only once the current range's data is on screen.
  watch(
    cells,
    () => {
      if (view.value === 'heatmap' && zoom.value > 1) captureZoomAnchor();
    },
    { flush: 'post' }
  );

  /**
   * Switching views is an explicit change of surface: the clock pauses leaving Player, zoom and
   * its anchor reset so a deep zoom on one surface cannot open the other on an empty corner, and
   * the Heatmap view asks for its cells lazily.
   */
  function chooseView(value: PositionsView): void {
    if (value === view.value) return;
    if (value === 'heatmap') playback.pause();
    zoom.value = 1;
    zoomAnchor.value = null;
    view.value = value;
  }

  // The heatmap loads on demand for the current range; toggling Player↔Heatmap for the same
  // range reuses confirmed cells, while a range or device change makes them stale.
  watch(
    [from, to, view],
    () => {
      if (view.value === 'heatmap') void ensureHeatmap();
    },
    { flush: 'post' }
  );

  // The filter or device changed: stop the clock and drop a now-meaningless zoom anchor. The
  // history composable owns re-reading the data, so this only resets playback.
  watch([preset, () => props.deviceId], () => {
    playback.pause();
    zoomAnchor.value = null;
  });

  // Layout changes can precede the observer callback; measure after the DOM update.
  watch([railOpen, view], () => measureViewer(), { flush: 'post' });
</script>

<template>
  <section
    class="spatial-positions"
    aria-label="Recorded positions"
    :aria-busy="
      sessionsLoading ||
      pointsLoading ||
      (view === 'heatmap' && heatmapLoading)
    ">
    <div class="nh-positions-toolbar">
      <UiSegmented
        :model-value="view"
        :options="VIEW_OPTIONS"
        label="Positions view"
        @update:model-value="chooseView" />
      <div class="nh-positions-actions">
        <UiSegmented
          :model-value="preset"
          :options="RANGE_OPTIONS"
          label="History range"
          @update:model-value="choosePreset" />
        <div class="nh-positions-actions-buttons">
          <UiButton
            v-if="view === 'player' && hasRecordings"
            class="nh-play-all"
            size="sm"
            icon="run"
            @click="playAll">
            Play all recordings
          </UiButton>
          <UiButton
            v-if="view === 'player'"
            class="nh-recordings-open"
            size="sm"
            variant="ghost"
            @click="sheetOpen = true">
            Recordings ({{ sessions.length }})
          </UiButton>
          <UiButton
            v-if="view === 'player' && !railOpen"
            class="nh-recordings-show"
            size="sm"
            variant="ghost"
            @click="railOpen = true">
            Show recordings ({{ sessions.length }})
          </UiButton>
          <UiButton
            size="sm"
            variant="ghost"
            icon="refresh"
            label="Refresh"
            :loading="sessionsLoading"
            @click="refresh" />
        </div>
      </div>
    </div>

    <p v-if="sessionsError" class="nh-alert is-danger" role="alert">
      {{ sessionsError }}
    </p>
    <p v-else-if="pointsError" class="nh-alert is-danger" role="alert">
      {{ pointsError }}
    </p>
    <p v-if="sessionsLoading && !sessions.length" class="nh-muted" role="status">
      Loading recorded positions…
    </p>

    <div
      v-if="view === 'player'"
      class="nh-positions-layout"
      :class="{ 'is-rail-collapsed': !railOpen }">
      <div class="nh-positions-main">
        <SpatialViewer
          class="nh-positions-viewer"
          v-model:zoom="zoom"
          v-model:show-grid="showGrid"
          v-model:show-fov="showFov"
          v-model:show-distances="showDistances"
          :default-open="false"
          distance-option
          :base-view-box="baseViewBox"
          :focus="zoom > 1 ? zoomAnchor : null"
          :fov-angle="displayFov"
          :reset-key="resetKey">
          <template #default="{ viewBox: canvasViewBox, panMode }">
            <div ref="viewer" class="nh-viewer">
              <SpatialCanvas
                :workspace="workspace"
                :tracks="tracks"
                :occupancy="noOccupancy"
                :scale="SPATIAL_DEFAULT_SCALE_MM"
                :orientation="SPATIAL_DEFAULT_ORIENTATION"
                :online="true"
                :mode="SpatialViewIds.Live"
                selected-id=""
                :trails="showPath ? trails : []"
                :preview-trails="showPath ? previewTrails : []"
                :recent-trails="showPath ? recentTrails : []"
                :hop-links="hopLinks"
                :pulse-at="currentSampleAt"
                :view-box="canvasViewBox"
                :pan-mode="panMode"
                :ui-scale="symbolScale"
                :label-stroke="labelStroke"
                :target-scale="1 + (zoom - 1) * 0.25"
                :show-fov="showFov"
                :show-distances="showDistances"
                :fov-angle="displayFov"
                label="Recorded positions canvas"
                :cells="[]"
                :show-grid="showGrid"
                :show-room-context="true" />
              <p v-if="sessionsLoading || pointsLoading" class="nh-viewer-flag" role="status">
                Loading…
              </p>
              <ul
                v-if="readoutLines.length"
                class="nh-viewer-readout"
                aria-label="Current recorded position">
                <li v-for="line in readoutLines" :key="line">{{ line }}</li>
              </ul>
            </div>
          </template>
        </SpatialViewer>

        <PositionsCoverageBar
          class="nh-positions-coverage"
          :segments="segments"
          :selected-id="confirmed"
          :pending-id="pendingId"
          :from="overview.from"
          :to="overview.to"
          :loading="sessionsLoading"
          @play-from="playFrom" />

        <!--
          A recording can be listed from its summary while its detail is empty (the summary counts
          points inside the filter, the detail returns them). Saying only "no positions" leaves the
          operator thinking the recording is broken, so state both numbers when they disagree.
        -->
        <p v-if="confirmed && !pointsLoading && !points.length" class="nh-muted nh-positions-empty">
          {{ emptyRecordingText }}
        </p>

        <PositionsTransport
          v-if="activeSession"
          class="nh-positions-transport"
          :session="activeSession"
          :neighbours="neighbours"
          :time="time"
          :playing="playing"
          :speed="speed"
          :show-path="showPath"
          :points="points"
          :distance-mm="distanceMm"
          :total-distance-mm="totalDistanceMm"
          :idle-for-ms="idleForMs"
          :last-sample-at="currentSampleAt"
          :has-points="points.length > 0"
          :reached-end="reachedEnd"
          :awaiting-crossing="awaitingCrossing"
          :pending-gap="pendingGap"
          :skipped-gap="skippedGap"
          @seek="seekTo"
          @toggle="playback.toggle"
          @next="seekTo"
          @previous-recording="goToRecording(neighbours.previous)"
          @next-recording="goToRecording(neighbours.next)"
          @update:speed="speed = $event"
          @update:show-path="showPath = $event" />
      </div>

      <aside v-if="railOpen" class="nh-positions-rail" aria-label="Recordings">
        <div class="nh-rail-head">
          <span class="nh-rail-title">Recordings</span>
          <UiButton
            size="sm"
            variant="ghost"
            icon="chevronRight"
            label="Hide recordings"
            @click="railOpen = false" />
        </div>
        <PositionsSessionRail
          :sessions="sessionsNewestFirst"
          :selected-id="confirmed"
          :pending-id="pendingId"
          :span-ms="to - from"
          :loading="sessionsLoading || pointsLoading"
          @select="selectSession" />
      </aside>
    </div>

    <div v-else class="nh-positions-main nh-positions-heatmap">
      <SpatialViewer
        class="nh-positions-viewer"
        v-model:zoom="zoom"
        v-model:show-grid="showGrid"
        v-model:show-fov="showFov"
        :default-open="false"
        :base-view-box="baseViewBox"
        :focus="zoom > 1 ? zoomAnchor : null"
        :fov-angle="displayFov"
        :reset-key="resetKey">
        <template #default="{ viewBox: canvasViewBox, panMode }">
          <div ref="viewer" class="nh-viewer" :class="{ 'is-loading': heatmapLoading }">
            <SpatialCanvas
              :workspace="workspace"
              :tracks="[]"
              :occupancy="noOccupancy"
              :scale="SPATIAL_DEFAULT_SCALE_MM"
              :orientation="SPATIAL_DEFAULT_ORIENTATION"
              :online="true"
              :mode="SpatialViewIds.Heatmap"
              selected-id=""
              :trails="[]"
              :view-box="canvasViewBox"
              :pan-mode="panMode"
              :ui-scale="symbolScale"
              :label-stroke="labelStroke"
              :show-fov="showFov"
              :fov-angle="displayFov"
              label="Recorded heatmap canvas"
              :cells="heat"
              :show-grid="showGrid"
              :show-room-context="true" />
            <p v-if="heatmapLoading" class="nh-viewer-overlay" role="status">
              Loading heatmap…
            </p>
          </div>
        </template>
      </SpatialViewer>
      <div v-if="cellCount && !heatmapError" class="nh-heat-legend">
        <span>Fewer</span>
        <span class="nh-heat-swatch" aria-hidden="true" />
        <span>More</span>
        <span class="nh-heat-legend-count">{{ legendLabel }}</span>
      </div>
      <p v-if="heatmapError" class="nh-alert is-danger" role="alert">
        {{ heatmapError }}
      </p>
      <p v-else-if="!cellCount && !heatmapLoading" class="nh-muted">
        No recorded positions in this range.
      </p>
    </div>

    <UiDialog :open="sheetOpen" title="Recordings" drag-dismiss @close="sheetOpen = false">
      <PositionsSessionRail
        :sessions="sessionsNewestFirst"
        :selected-id="confirmed"
        :pending-id="pendingId"
        :span-ms="to - from"
        :loading="sessionsLoading || pointsLoading"
        @select="selectSession" />
    </UiDialog>
  </section>
</template>

<style scoped>
  .nh-positions-toolbar {
    display: flex;
    flex-wrap: wrap;
    gap: 0.45rem 0.6rem;
    align-items: center;
    justify-content: space-between;
    margin-block: 0.5rem;
  }
  .nh-positions-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem 0.5rem;
    align-items: center;
    min-width: 0;
  }
  .nh-positions-actions-buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
    align-items: center;
  }
  .nh-positions-layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 0.75rem;
    align-items: start;
  }
  .nh-positions-main {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    min-width: 0;
  }
  .nh-viewer {
    position: relative;
    width: 100%;
  }
  /* Wide viewer with a fixed height so the timeline and transport stay reachable. */
  .nh-viewer :deep(.nh-spatial-canvas) {
    aspect-ratio: auto;
    height: clamp(16rem, 40vh, 24rem);
    max-height: none;
    transition: opacity var(--nh-motion);
  }
  .nh-viewer.is-loading :deep(.nh-spatial-canvas) {
    opacity: 0.4;
  }
  .nh-viewer-flag {
    position: absolute;
    top: 0.5rem;
    inset-inline-end: 0.5rem;
    margin: 0;
    padding: 0.15rem 0.5rem;
    border: 1px solid var(--nh-border);
    border-radius: 99px;
    background: var(--nh-surface);
    color: var(--nh-text-muted);
    font-size: 0.72rem;
    pointer-events: none;
  }
  .nh-viewer-readout {
    position: absolute;
    left: 0.5rem;
    bottom: 0.5rem;
    z-index: 1;
    display: flex;
    flex-direction: column;
    gap: 0.05rem;
    max-width: calc(100% - 1rem);
    margin: 0;
    padding: 0.25rem 0.5rem;
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-s);
    background: color-mix(in srgb, var(--nh-surface) 88%, transparent);
    color: var(--nh-text);
    font-size: 0.74rem;
    font-variant-numeric: tabular-nums;
    line-height: 1.3;
    list-style: none;
    pointer-events: none;
  }
  .nh-viewer-overlay {
    position: absolute;
    inset: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    margin: 0;
    border-radius: var(--nh-radius-m);
    color: var(--nh-text);
    font-size: 0.85rem;
    font-weight: 500;
    pointer-events: none;
  }
  .nh-heat-legend {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.3rem 0.5rem;
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.75rem;
    font-variant-numeric: tabular-nums;
  }
  .nh-heat-swatch {
    width: 6.5rem;
    height: 0.55rem;
    border: 1px solid var(--nh-border);
    border-radius: 99px;
    background: linear-gradient(90deg, hsl(240 80% 50%), hsl(0 80% 50%));
  }
  .nh-heat-legend-count {
    color: var(--nh-text);
  }
  .nh-positions-rail {
    display: none;
  }
  .nh-rail-head {
    display: flex;
    flex: none;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    min-height: 2.5rem;
    padding: 0.35rem 0.65rem;
    border-bottom: 1px solid var(--nh-border);
  }
  .nh-rail-title {
    font-size: 0.72rem;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--nh-text-muted);
  }
  .nh-recordings-show {
    display: none;
  }
  .nh-positions-layout.is-rail-collapsed {
    grid-template-columns: minmax(0, 1fr);
  }
  @media (max-width: 899px) {
    .nh-positions-toolbar {
      align-items: stretch;
      gap: 0.35rem;
    }
    .nh-positions-toolbar > :deep(.nh-seg) {
      flex: 1 1 100%;
      display: flex;
    }
    .nh-positions-toolbar > :deep(.nh-seg) button {
      flex: 1;
    }
    .nh-positions-actions {
      flex: 1 1 100%;
      gap: 0.35rem;
    }
    .nh-positions-actions > :deep(.nh-seg) {
      flex: 1 1 auto;
      display: flex;
    }
    .nh-positions-actions > :deep(.nh-seg) button {
      flex: 1;
    }
    .nh-positions-actions-buttons {
      flex: 1 1 100%;
    }
    /* Keep the map and its transport together on a phone; the range timeline follows them. */
    .nh-positions-main {
      gap: 0.45rem;
    }
    .nh-positions-viewer {
      gap: 0.35rem;
    }
    .nh-positions-layout .nh-positions-viewer {
      order: 1;
    }
    .nh-positions-layout .nh-positions-empty {
      order: 2;
    }
    .nh-positions-layout .nh-positions-transport {
      order: 3;
    }
    .nh-positions-layout .nh-positions-coverage {
      order: 4;
    }
    .nh-viewer :deep(.nh-spatial-canvas) {
      height: clamp(11.5rem, 32vh, 17rem);
    }
    .nh-viewer-readout {
      left: 0.35rem;
      bottom: 0.35rem;
      max-width: calc(100% - 0.7rem);
      padding: 0.2rem 0.4rem;
      font-size: 0.7rem;
    }
  }
  @media (min-width: 900px) {
    .nh-positions-layout {
      grid-template-columns: minmax(0, 1fr) minmax(15rem, 18rem);
    }
    .nh-positions-rail {
      display: flex;
      flex-direction: column;
      position: sticky;
      top: 0.5rem;
      max-height: calc(100dvh - 2rem);
      overflow: hidden;
      border: 1px solid var(--nh-border);
      border-radius: var(--nh-radius-m);
      background: var(--nh-surface);
    }
    .nh-positions-rail > .nh-session-rail {
      min-height: 0;
      padding: 0.45rem 0.55rem 0.6rem;
      overflow: auto;
    }
    .nh-recordings-open {
      display: none;
    }
    .nh-recordings-show {
      display: inline-flex;
    }
  }
</style>
