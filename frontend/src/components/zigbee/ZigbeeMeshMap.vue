<script setup lang="ts">
  /*
   * Zigbee mesh network map (specs 137, 142 and 143). Reads the hub's in-memory map state,
   * requests a fresh map only on explicit action, and renders the validated
   * topology with diagnostics, details, a keyboard-operable node list, transient
   * zoom/pan/centre view controls and focus/trace presentation.
   */
  import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
  import { store } from '@/store';
  import { useHub } from '@/composables/useHub';
  import type { DeviceMap } from '@/types/device';
  import type { ZigbeeMapNode, ZigbeeNetworkMapState } from '@/types/zigbee-network-map';
  import {
    DEFAULT_MESH_VIEWPORT,
    MESH_MAX_ZOOM,
    MESH_MIN_ZOOM,
    WEAK_LINK_LQI,
    layoutMeshMap,
    meshConnections,
    meshMapErrorText,
    meshNeighborIds,
    meshNodeRadius,
    nodeDisplayName,
    nodeTypeLabel,
    panMeshViewport,
    placeMeshLabels,
    shortNodeLabel,
    summarizeMeshMap,
    weakMeshLinks,
    zoomMeshViewport,
  } from '@/domain/zigbee/mesh-map';
  import type {
    MeshConnectionDirection,
    MeshLabelPlacement,
    MeshLayoutLink,
    MeshViewport,
    WeakMeshLink,
  } from '@/domain/zigbee/mesh-map';
  import { formatWithUnit } from '@/utils/units';
  import { RouteName } from '@/types/router';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiChip from '@/components/ui/UiChip.vue';
  import UiEmpty from '@/components/ui/UiEmpty.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import RelativeTime from '@/components/ui/RelativeTime.vue';

  const MISSING = '—';
  const ZOOM_STEP = 1.25;
  const KEY_PAN_STEP = 60;
  const DRAG_THRESHOLD_PX = 4;
  const KEY_PAN: Readonly<Record<string, readonly [number, number]>> = {
    ArrowLeft: [-1, 0],
    ArrowRight: [1, 0],
    ArrowUp: [0, -1],
    ArrowDown: [0, 1],
  };

  interface PanDrag {
    pointerId: number;
    startClientX: number;
    startClientY: number;
    startViewBoxX: number;
    startViewBoxY: number;
    viewX: number;
    viewY: number;
    moved: boolean;
  }

  interface SelectedLinkRow {
    key: string;
    other: ZigbeeMapNode;
    lqi: number;
    maxLqi: number;
    weak: boolean;
    directions: MeshConnectionDirection[];
  }

  const data = computed(() => store.getters['zigbee-map/state'] as ZigbeeNetworkMapState | null);
  const loaded = computed(() => store.getters['zigbee-map/loaded'] as boolean);
  const loading = computed(() => store.getters['zigbee-map/loading'] as boolean);
  const loadError = computed(() => store.getters['zigbee-map/loadError'] as string | null);
  const refreshPending = computed(() => store.getters['zigbee-map/refreshPending'] as boolean);
  const refreshError = computed(() => store.getters['zigbee-map/refreshError'] as string | null);
  const deviceMap = computed(() => store.getters['hub/deviceMap'] as DeviceMap);
  const { isConnected } = useHub();

  const currentMap = computed(() => data.value?.map ?? null);
  const hasMap = computed(() => !!currentMap.value);
  const status = computed(() => data.value?.status ?? 'idle');
  const isRequesting = computed(() => status.value === 'requesting');
  const updatedAt = computed(() => data.value?.updatedAt ?? null);
  const layout = computed(() => (currentMap.value ? layoutMeshMap(currentMap.value) : null));
  const connections = computed(() => (currentMap.value ? meshConnections(currentMap.value) : []));
  const summary = computed(() => summarizeMeshMap(currentMap.value));
  const weakLinks = computed(() => weakMeshLinks(currentMap.value));
  const nodes = computed(() => layout.value?.nodes.map((item) => item.node) ?? []);
  const unmatchedNodes = computed(() => nodes.value.filter((node) => !deviceMap.value[node.id]));

  const selectedId = ref<string | null>(null);
  const tracedConnectionKey = ref<string | null>(null);
  const svgRef = ref<SVGSVGElement | null>(null);
  const view = ref<MeshViewport>({ ...DEFAULT_MESH_VIEWPORT });
  const panning = ref(false);
  let panDrag: PanDrag | null = null;
  let suppressNodeClick = false;
  let suppressCanvasClick = false;
  let suppressResetTimer: number | null = null;
  const viewTransform = computed(() => {
    const state = view.value;
    return `translate(${state.x} ${state.y}) scale(${state.zoom})`;
  });
  const zoomPercent = computed(() => Math.round(view.value.zoom * 100));
  const canZoomIn = computed(() => view.value.zoom < MESH_MAX_ZOOM - 1e-6);
  const canZoomOut = computed(() => view.value.zoom > MESH_MIN_ZOOM + 1e-6);
  const selectedNode = computed(() => nodes.value.find((node) => node.id === selectedId.value) ?? null);
  const selectedDevice = computed(() => (selectedNode.value ? deviceMap.value[selectedNode.value.id] : undefined));
  const neighborIds = computed(() => {
    const currentLayout = layout.value;
    const selected = selectedId.value;
    if (!currentLayout || !selected) return [];
    return meshNeighborIds(currentLayout, selected);
  });
  const neighborSet = computed(() => new Set(neighborIds.value));
  const labels = computed<MeshLabelPlacement[]>(() => {
    const currentLayout = layout.value;
    if (!currentLayout) return [];
    return placeMeshLabels(currentLayout, { selectedId: selectedId.value, neighborIds: neighborIds.value });
  });
  const visibleLabels = computed(() => labels.value.filter((label) => label.visible));
  const baseLinks = computed<MeshLayoutLink[]>(() => {
    const links = layout.value?.links ?? [];
    const selected = selectedId.value;
    if (!selected) return links;
    return links.filter((link) => !isLinkIncident(link, selected));
  });
  const focusedLinks = computed<MeshLayoutLink[]>(() => {
    const links = layout.value?.links ?? [];
    const selected = selectedId.value;
    if (!selected) return [];
    return links.filter((link) => isLinkIncident(link, selected));
  });
  const selectedLinks = computed<SelectedLinkRow[]>(() => {
    const selected = selectedNode.value;
    if (!selected) return [];
    return connections.value
      .filter((connection) => connection.source.id === selected.id || connection.target.id === selected.id)
      .map((connection) => ({
        key: connection.key,
        other: connection.source.id === selected.id ? connection.target : connection.source,
        lqi: connection.lqi,
        maxLqi: connection.maxLqi,
        weak: connection.weak,
        directions: connection.directions,
      }))
      .sort(
        (a, b) =>
          Number(b.weak) - Number(a.weak) ||
          a.lqi - b.lqi ||
          nodeDisplayName(a.other).localeCompare(nodeDisplayName(b.other)) ||
          a.other.id.localeCompare(b.other.id)
      );
  });

  const primaryDisabled = computed(
    () => loading.value || refreshPending.value || !isConnected.value || (isRequesting.value && !loadError.value)
  );
  const primaryLabel = computed(() => {
    if (loadError.value) return 'Retry loading map state';
    if (hasMap.value) return 'Refresh map';
    if (status.value === 'failed') return 'Retry map request';
    return 'Load map';
  });

  onMounted(() => {
    // A GET reads the hub's in-memory state only (no radio request); refresh on
    // mount and whenever the socket reconnects so a missed WS broadcast cannot
    // leave the view stuck on stale requesting/map state.
    if (isConnected.value) void store.dispatch('zigbee-map/load');
  });

  watch(isConnected, (connected) => {
    if (connected) void store.dispatch('zigbee-map/load');
  });

  watch(
    nodes,
    (list) => {
      if (selectedId.value && !list.some((node) => node.id === selectedId.value)) clearFocus();
    },
    { immediate: true }
  );

  watch(
    connections,
    (list) => {
      if (tracedConnectionKey.value && !list.some((connection) => connection.key === tracedConnectionKey.value)) {
        tracedConnectionKey.value = null;
      }
    },
    { immediate: true }
  );

  // A fresh topology snapshot should start centred rather than hidden offscreen.
  watch(currentMap, () => {
    view.value = { ...DEFAULT_MESH_VIEWPORT };
  });

  async function runPrimary(): Promise<void> {
    if (loadError.value) {
      await store.dispatch('zigbee-map/load');
      return;
    }
    await store.dispatch('zigbee-map/refresh');
  }

  /** True when the link touches the given node in either direction. */
  function isLinkIncident(link: Pick<MeshLayoutLink, 'source' | 'target'>, nodeId: string): boolean {
    return link.source.id === nodeId || link.target.id === nodeId;
  }

  /** Focus a node and optionally trace one connection; passing no key clears the trace. */
  function selectNode(id: string, traceKey: string | null = null): void {
    selectedId.value = id;
    tracedConnectionKey.value = traceKey;
  }

  /** Clear node/connection focus and restore the full overview. */
  function clearFocus(): void {
    selectedId.value = null;
    tracedConnectionKey.value = null;
  }

  /** Focus a weak-link source node and trace that exact connection on the map. */
  function traceWeakLink(row: WeakMeshLink): void {
    selectNode(row.source.id, row.key);
  }

  /** Convert client coordinates to the SVG viewBox; null when the SVG or screen transform is unavailable. */
  function clientToViewBox(clientX: number, clientY: number): { x: number; y: number } | null {
    const svg = svgRef.value;
    const ctm = svg?.getScreenCTM();
    if (!svg || !ctm) return null;
    const point = svg.createSVGPoint();
    point.x = clientX;
    point.y = clientY;
    const mapped = point.matrixTransform(ctm.inverse());
    return { x: mapped.x, y: mapped.y };
  }

  /** Zoom one step around the canvas centre, keeping node selection unchanged. */
  function zoomBy(factor: number): void {
    const current = layout.value;
    if (!current) return;
    view.value = zoomMeshViewport(
      view.value,
      view.value.zoom * factor,
      { x: current.width / 2, y: current.height / 2 },
      current.width,
      current.height
    );
  }

  /** Return the map to the centred 100% overview. */
  function resetView(): void {
    view.value = { ...DEFAULT_MESH_VIEWPORT };
  }

  /** Pan the viewport by a delta in viewBox units. */
  function panBy(dx: number, dy: number): void {
    const current = layout.value;
    if (!current) return;
    view.value = panMeshViewport(view.value, dx, dy, current.width, current.height);
  }

  /** Wheel zoom anchors on the pointer position so the inspected node stays under the cursor. */
  function onWheel(event: WheelEvent): void {
    const current = layout.value;
    if (!current || event.deltaY === 0) return;
    event.preventDefault();
    const focus = clientToViewBox(event.clientX, event.clientY) ?? {
      x: current.width / 2,
      y: current.height / 2,
    };
    const factor = event.deltaY < 0 ? ZOOM_STEP : 1 / ZOOM_STEP;
    view.value = zoomMeshViewport(
      view.value,
      view.value.zoom * factor,
      focus,
      current.width,
      current.height
    );
  }

  function removePanListeners(): void {
    window.removeEventListener('pointermove', onPointerMove);
    window.removeEventListener('pointerup', onPointerEnd);
    window.removeEventListener('pointercancel', onPointerEnd);
  }

  function finishPan(pointerId: number, moved: boolean): void {
    if (!panDrag || panDrag.pointerId !== pointerId) return;
    panDrag = null;
    panning.value = false;
    // A completed drag must not also select/clear the node under the pointer release.
    if (moved) {
      suppressNodeClick = true;
      suppressCanvasClick = true;
      if (suppressResetTimer !== null) window.clearTimeout(suppressResetTimer);
      suppressResetTimer = window.setTimeout(() => {
        suppressResetTimer = null;
        suppressNodeClick = false;
        suppressCanvasClick = false;
      }, 0);
    }
    removePanListeners();
  }

  function onPointerDown(event: PointerEvent): void {
    if (!layout.value || panDrag || (event.pointerType === 'mouse' && event.button !== 0)) return;
    const start = clientToViewBox(event.clientX, event.clientY);
    if (!start) return;
    suppressNodeClick = false;
    suppressCanvasClick = false;
    panDrag = {
      pointerId: event.pointerId,
      startClientX: event.clientX,
      startClientY: event.clientY,
      startViewBoxX: start.x,
      startViewBoxY: start.y,
      viewX: view.value.x,
      viewY: view.value.y,
      moved: false,
    };
    // Window listeners catch releases outside the SVG and avoid stale drag state.
    window.addEventListener('pointermove', onPointerMove);
    window.addEventListener('pointerup', onPointerEnd);
    window.addEventListener('pointercancel', onPointerEnd);
  }

  function onPointerMove(event: PointerEvent): void {
    if (!panDrag || event.pointerId !== panDrag.pointerId || !layout.value) return;
    if (event.pointerType === 'mouse' && (event.buttons & 1) === 0) {
      finishPan(event.pointerId, panDrag.moved);
      return;
    }
    const clientDx = event.clientX - panDrag.startClientX;
    const clientDy = event.clientY - panDrag.startClientY;
    if (!panDrag.moved && Math.hypot(clientDx, clientDy) < DRAG_THRESHOLD_PX) return;
    if (!panDrag.moved) {
      panDrag.moved = true;
      panning.value = true;
    }
    const point = clientToViewBox(event.clientX, event.clientY);
    const dx = point ? point.x - panDrag.startViewBoxX : clientDx;
    const dy = point ? point.y - panDrag.startViewBoxY : clientDy;
    view.value = panMeshViewport(
      { zoom: view.value.zoom, x: panDrag.viewX, y: panDrag.viewY },
      dx,
      dy,
      layout.value.width,
      layout.value.height
    );
    event.preventDefault();
  }

  function onPointerEnd(event: PointerEvent): void {
    if (!panDrag || event.pointerId !== panDrag.pointerId) return;
    finishPan(event.pointerId, panDrag.moved);
  }

  onBeforeUnmount(() => {
    removePanListeners();
    if (suppressResetTimer !== null) {
      window.clearTimeout(suppressResetTimer);
      suppressResetTimer = null;
    }
  });

  /** Suppress the click that follows a pan drag, otherwise select the clicked node. */
  function onNodeClick(id: string): void {
    if (suppressNodeClick) {
      suppressNodeClick = false;
      suppressCanvasClick = false;
      return;
    }
    selectNode(id);
  }

  /** Clicking empty canvas clears focus; drag-generated clicks are ignored. */
  function onCanvasClick(event: MouseEvent): void {
    const target = event.target as Element | null;
    if (target?.closest?.('.nh-mesh-node')) return;
    if (suppressCanvasClick) {
      suppressCanvasClick = false;
      suppressNodeClick = false;
      return;
    }
    if (selectedId.value !== null) clearFocus();
  }

  /** Clear focus with Escape from anywhere inside the map section, including its lists and toolbar. */
  function onSectionKeydown(event: KeyboardEvent): void {
    if (event.key !== 'Escape' || event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return;
    const target = event.target as HTMLElement | null;
    if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT' || target.isContentEditable)) {
      return;
    }
    if (selectedId.value === null) return;
    event.preventDefault();
    clearFocus();
  }

  function onCanvasKeydown(event: KeyboardEvent): void {
    if (!layout.value || event.altKey || event.ctrlKey || event.metaKey) return;
    if (event.key === '+' || event.key === '=') {
      event.preventDefault();
      zoomBy(ZOOM_STEP);
      return;
    }
    if (event.key === '-' || event.key === '_') {
      event.preventDefault();
      zoomBy(1 / ZOOM_STEP);
      return;
    }
    if (event.key === '0') {
      event.preventDefault();
      resetView();
      return;
    }
    const direction = KEY_PAN[event.key];
    if (direction) {
      event.preventDefault();
      panBy(direction[0] * KEY_PAN_STEP, direction[1] * KEY_PAN_STEP);
    }
  }

  /** Keyboard activation matches click on SVG nodes. */
  function onNodeKeydown(event: KeyboardEvent, id: string): void {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      selectNode(id);
    }
  }

  /** Focus/neighbour/dim classes for node markers while a node is selected. */
  function nodeFocusClass(id: string): Record<string, boolean> {
    const selected = selectedId.value;
    if (!selected) return {};
    return {
      'is-neighbor': id !== selected && neighborSet.value.has(id),
      'is-dimmed': id !== selected && !neighborSet.value.has(id),
    };
  }

  /** Link presentation classes shared by the base and focused SVG layers. */
  function linkClass(link: MeshLayoutLink): Record<string, boolean> {
    const selected = selectedId.value;
    const incident = selected !== null && isLinkIncident(link, selected);
    return {
      'is-weak': link.weak,
      'is-focused': incident,
      'is-traced': tracedConnectionKey.value === link.key,
      'is-dimmed': selected !== null && !incident,
    };
  }

  /** Arrow between grouped weak-link endpoints; reciprocal pairs show both directions. */
  function connectionArrow(row: WeakMeshLink): string {
    const forward = row.directions.some(
      (direction) => direction.source.id === row.source.id && direction.target.id === row.target.id
    );
    const reverse = row.directions.some(
      (direction) => direction.source.id === row.target.id && direction.target.id === row.source.id
    );
    if (forward && reverse) return '↔';
    return forward ? '→' : '←';
  }

  /** Direction arrow relative to the currently selected node in details. */
  function detailDirectionArrow(sourceId: string): string {
    return sourceId === selectedId.value ? '→' : '←';
  }

  /** Direction arrow relative to a weak-link row's displayed source endpoint. */
  function weakDirectionArrow(row: WeakMeshLink, sourceId: string): string {
    return sourceId === row.source.id ? '→' : '←';
  }

  function nodeAria(node: ZigbeeMapNode): string {
    const full = nodeDisplayName(node);
    const short = shortNodeLabel(node);
    const name = short === full ? full : `${short} (${full})`;
    const known = deviceMap.value[node.id] ? 'in device list' : 'not in device list';
    return `${name}, ${nodeTypeLabel(node.type)}, ${known}`;
  }

  function valueOrMissing(value: string): string {
    return value.trim() || MISSING;
  }

  function lqiText(lqi: number): string {
    return formatWithUnit(lqi, 'LQI', { digits: 0 });
  }
</script>

<template>
  <section class="nh-zigbee-map" aria-label="Zigbee mesh map" @keydown="onSectionKeydown">
    <div class="nh-mesh-head">
      <div class="nh-mesh-title">
        <h2>Mesh map</h2>
        <p class="nh-mesh-sub">
          On-demand topology from Zigbee2MQTT. Maps are kept in memory until the hub restarts.
        </p>
      </div>
      <div class="nh-mesh-actions">
        <span v-if="updatedAt" class="nh-mesh-updated">
          Map received <RelativeTime :value="updatedAt" />
        </span>
        <UiButton
          icon="refresh"
          :loading="loading || refreshPending"
          :disabled="primaryDisabled"
          @click="runPrimary">
          {{ primaryLabel }}
        </UiButton>
      </div>
    </div>

    <p v-if="!isConnected" class="nh-alert is-warn" role="status">
      <UiIcon name="offline" />
      <span>Not connected to the hub. The displayed map may be stale and a refresh may fail.</span>
    </p>
    <p v-if="loadError" class="nh-alert is-danger" role="alert">
      <UiIcon name="error" />
      <span>{{ loadError }}</span>
    </p>
    <p v-if="refreshError" class="nh-alert is-danger" role="alert">
      <UiIcon name="error" />
      <span>{{ refreshError }}</span>
    </p>
    <p v-if="status === 'failed' && data?.error" class="nh-alert is-danger" role="alert">
      <UiIcon name="warn" />
      <span>{{ meshMapErrorText(data.error) }}</span>
    </p>
    <p v-if="isRequesting" class="nh-alert is-info" role="status">
      <UiIcon name="clock" />
      <span>
        Requesting a fresh map from Zigbee2MQTT. This can take a moment.
        <template v-if="hasMap"> The previous map stays visible until a new one arrives.</template>
      </span>
    </p>

    <div v-if="loading && !loaded" class="nh-mesh-loading" role="status" aria-busy="true">
      <span class="nh-spin" aria-hidden="true" />
      Loading network map state…
    </div>

    <UiEmpty
      v-else-if="!hasMap"
      icon="network"
      title="No mesh map yet"
      :text="isRequesting ? 'Waiting for Zigbee2MQTT to return the mesh topology.' : 'Load a map to see Zigbee2MQTT’s coordinator, routers, end devices and links. Nothing is recorded until you ask for it.'" />

    <template v-else-if="layout">
      <div class="nh-mesh-chips" aria-label="Mesh summary">
        <UiChip icon="network">{{ summary.nodeCount }} node{{ summary.nodeCount === 1 ? '' : 's' }}</UiChip>
        <UiChip icon="link">{{ summary.linkCount }} link{{ summary.linkCount === 1 ? '' : 's' }}</UiChip>
        <UiChip>{{ summary.coordinatorCount }} coordinator{{ summary.coordinatorCount === 1 ? '' : 's' }}</UiChip>
        <UiChip>{{ summary.routerCount }} router{{ summary.routerCount === 1 ? '' : 's' }}</UiChip>
        <UiChip>{{ summary.endDeviceCount }} end device{{ summary.endDeviceCount === 1 ? '' : 's' }}</UiChip>
        <UiChip v-if="summary.unknownCount">{{ summary.unknownCount }} unknown type{{ summary.unknownCount === 1 ? '' : 's' }}</UiChip>
        <UiChip v-if="summary.weakLinkCount" tone="warn" icon="warn">{{ summary.weakLinkCount }} weak link{{ summary.weakLinkCount === 1 ? '' : 's' }}</UiChip>
        <UiChip v-if="unmatchedNodes.length" tone="muted" icon="unknown">{{ unmatchedNodes.length }} not in device list</UiChip>
      </div>

      <UiCard title="Topology" icon="network">
        <div class="nh-mesh-canvas-wrap">
          <div class="nh-mesh-view-bar">
            <p id="nh-mesh-view-hint" class="nh-mesh-view-hint">
              Select a node to focus its links · drag to pan · scroll to zoom · focus the map for arrow keys, +/−, 0 and Escape
            </p>
            <div class="nh-mesh-view-controls" role="group" aria-label="Map view controls">
              <UiButton
                size="sm"
                variant="ghost"
                icon="zoomOut"
                label="Zoom out"
                :disabled="!canZoomOut"
                @click="zoomBy(1 / ZOOM_STEP)" />
              <span class="nh-mesh-zoom" aria-live="polite">{{ zoomPercent }}%</span>
              <UiButton
                size="sm"
                variant="ghost"
                icon="zoomIn"
                label="Zoom in"
                :disabled="!canZoomIn"
                @click="zoomBy(ZOOM_STEP)" />
              <UiButton size="sm" variant="ghost" icon="centre" label="Centre map" @click="resetView" />
              <UiButton
                v-if="selectedNode"
                size="sm"
                variant="ghost"
                icon="close"
                label="Clear focus"
                @click="clearFocus" />
            </div>
          </div>
          <svg
            ref="svgRef"
            class="nh-mesh-svg"
            :class="{ 'is-panning': panning }"
            :viewBox="`0 0 ${layout.width} ${layout.height}`"
            role="group"
            tabindex="0"
            aria-describedby="nh-mesh-view-hint"
            :aria-label="`Zigbee mesh topology with ${summary.nodeCount} nodes and ${summary.linkCount} links`"
            preserveAspectRatio="xMidYMid meet"
            @click="onCanvasClick"
            @pointerdown="onPointerDown"
            @wheel="onWheel"
            @keydown="onCanvasKeydown">
            <g class="nh-mesh-viewport" :transform="viewTransform">
              <g class="nh-mesh-svg-links nh-mesh-svg-links-base" aria-hidden="true">
                <line
                  v-for="link in baseLinks"
                  :key="link.key"
                  :x1="link.source.x"
                  :y1="link.source.y"
                  :x2="link.target.x"
                  :y2="link.target.y"
                  :class="linkClass(link)" />
              </g>
              <g v-if="focusedLinks.length" class="nh-mesh-svg-links nh-mesh-svg-links-focus" aria-hidden="true">
                <line
                  v-for="link in focusedLinks"
                  :key="link.key"
                  :x1="link.source.x"
                  :y1="link.source.y"
                  :x2="link.target.x"
                  :y2="link.target.y"
                  :class="linkClass(link)" />
              </g>
              <g class="nh-mesh-svg-nodes">
                <g
                  v-for="item in layout.nodes"
                  :key="item.id"
                  class="nh-mesh-node"
                  :class="[`is-${item.node.type}`, { 'is-selected': selectedId === item.id }, nodeFocusClass(item.id)]"
                  :transform="`translate(${item.x}, ${item.y})`"
                  role="button"
                  tabindex="0"
                  :aria-label="nodeAria(item.node)"
                  :aria-pressed="selectedId === item.id"
                  :data-node-id="item.id"
                  @click.stop="onNodeClick(item.id)"
                  @keydown="onNodeKeydown($event, item.id)">
                  <circle :r="meshNodeRadius(item.node.type)" />
                </g>
              </g>
              <g class="nh-mesh-svg-labels" aria-hidden="true">
                <text
                  v-for="label in visibleLabels"
                  :key="label.id"
                  :x="label.x"
                  :y="label.y"
                  :text-anchor="label.anchor"
                  :class="{ 'is-focused': label.focused, 'is-selected': label.id === selectedId }">
                  {{ label.text }}
                </text>
              </g>
            </g>
          </svg>
          <ul class="nh-mesh-legend" aria-label="Map legend">
            <li><span class="nh-mesh-swatch is-coordinator" aria-hidden="true" />Coordinator</li>
            <li><span class="nh-mesh-swatch is-router" aria-hidden="true" />Router</li>
            <li><span class="nh-mesh-swatch is-end_device" aria-hidden="true" />End device</li>
            <li><span class="nh-mesh-swatch is-unknown" aria-hidden="true" />Unknown type</li>
            <li><span class="nh-mesh-line-swatch" aria-hidden="true" />Link (one per connected pair)</li>
            <li><span class="nh-mesh-line-swatch is-weak" aria-hidden="true" />Weak link (LQI below {{ WEAK_LINK_LQI }})</li>
            <li><span class="nh-mesh-line-swatch is-focus" aria-hidden="true" />Focused link</li>
            <li><span class="nh-mesh-line-swatch is-traced" aria-hidden="true" />Traced link</li>
          </ul>
        </div>
      </UiCard>

      <div class="nh-mesh-panels">
        <UiCard title="Node details" icon="devices" class="nh-mesh-details">
          <p v-if="!selectedNode" class="nh-muted">
            Select a node on the map or in the node list to inspect its metadata and links.
          </p>
          <template v-else>
            <div class="nh-mesh-detail-head">
              <span class="nh-mesh-dot" :class="`is-${selectedNode.type}`" aria-hidden="true" />
              <div>
                <h3>{{ nodeDisplayName(selectedNode) }}</h3>
                <p class="nh-muted">{{ nodeTypeLabel(selectedNode.type) }} · {{ selectedNode.id }}</p>
              </div>
            </div>
            <dl class="nh-mesh-facts">
              <div>
                <dt>Network address</dt>
                <dd>{{ selectedNode.networkAddress }}</dd>
              </div>
              <div>
                <dt>Model</dt>
                <dd>{{ valueOrMissing(selectedNode.model) }}</dd>
              </div>
              <div>
                <dt>Manufacturer</dt>
                <dd>{{ valueOrMissing(selectedNode.manufacturer) }}</dd>
              </div>
              <div>
                <dt>Device list</dt>
                <dd>{{ selectedDevice ? selectedDevice.friendly_name : 'Not in device list' }}</dd>
              </div>
            </dl>
            <UiButton
              v-if="selectedDevice"
              variant="primary"
              icon="arrowRight"
              :to="{ name: RouteName.DevicePage, params: { id: selectedNode.id } }">
              Open device page
            </UiButton>
            <p v-else class="nh-mesh-note">
              This node has no matching current NodeHerder device. It may be removed, from another bridge, or not yet registered.
            </p>

            <h4>Links from this node</h4>
            <p v-if="!selectedLinks.length" class="nh-muted">This node has no links in the map.</p>
            <ul v-else class="nh-mesh-link-list">
              <li v-for="row in selectedLinks" :key="row.key">
                <button type="button" class="nh-mesh-link-row" @click="selectNode(row.other.id)">
                  <span class="nh-mesh-link-name">
                    {{ nodeDisplayName(row.other) }}
                    <small v-if="row.directions.length > 1" class="nh-mesh-link-directions">
                      <template v-for="(direction, index) in row.directions" :key="`${direction.source.id}-${direction.target.id}-${index}`">
                        <span v-if="index"> · </span>
                        <span>{{ detailDirectionArrow(direction.source.id) }} {{ lqiText(direction.lqi) }}</span>
                      </template>
                    </small>
                  </span>
                  <span v-if="row.directions.length === 1" class="nh-mesh-lqi">{{ lqiText(row.lqi) }}</span>
                  <UiChip v-if="row.weak" tone="warn">Weak</UiChip>
                </button>
              </li>
            </ul>
          </template>
        </UiCard>

        <UiCard title="Nodes" icon="list">
          <p class="nh-muted nh-mesh-list-hint">
            {{ nodes.length }} node{{ nodes.length === 1 ? '' : 's' }} · keyboard-operable list
          </p>
          <ul class="nh-mesh-nodes">
            <li v-for="node in nodes" :key="node.id">
              <button
                type="button"
                class="nh-mesh-node-row"
                :class="{ 'is-selected': selectedId === node.id }"
                :aria-pressed="selectedId === node.id"
                :data-node-id="node.id"
                @click="selectNode(node.id)">
                <span class="nh-mesh-dot" :class="`is-${node.type}`" aria-hidden="true" />
                <span class="nh-mesh-node-copy">
                  <strong>{{ nodeDisplayName(node) }}</strong>
                  <small>{{ nodeTypeLabel(node.type) }} · {{ node.id }}</small>
                </span>
                <UiChip v-if="deviceMap[node.id]" tone="ok">Device</UiChip>
                <UiChip v-else tone="muted">No device</UiChip>
              </button>
            </li>
          </ul>
        </UiCard>
      </div>

      <div class="nh-mesh-panels">
        <UiCard title="Weak links" icon="warn">
          <p v-if="!weakLinks.length" class="nh-muted">
            No links are below {{ WEAK_LINK_LQI }} LQI. LQI is a link-quality hint, not a guarantee of reliability.
          </p>
          <template v-else>
            <p class="nh-muted nh-mesh-list-hint">
              {{ weakLinks.length }} link{{ weakLinks.length === 1 ? '' : 's' }} below {{ WEAK_LINK_LQI }} LQI, lowest first.
            </p>
            <ul class="nh-mesh-link-list">
              <li v-for="row in weakLinks" :key="row.key">
                <button
                  type="button"
                  class="nh-mesh-link-row"
                  :class="{ 'is-traced': tracedConnectionKey === row.key }"
                  :aria-pressed="tracedConnectionKey === row.key"
                  @click="traceWeakLink(row)">
                  <span class="nh-mesh-link-name">
                    {{ nodeDisplayName(row.source) }} {{ connectionArrow(row) }} {{ nodeDisplayName(row.target) }}
                    <small v-if="row.directions.length > 1" class="nh-mesh-link-directions">
                      <template v-for="(direction, index) in row.directions" :key="`${direction.source.id}-${direction.target.id}-${index}`">
                        <span v-if="index"> · </span>
                        <span>{{ weakDirectionArrow(row, direction.source.id) }} {{ lqiText(direction.lqi) }}</span>
                      </template>
                    </small>
                  </span>
                  <span v-if="row.directions.length === 1" class="nh-mesh-lqi">{{ lqiText(row.lqi) }}</span>
                  <UiChip tone="warn">Weak</UiChip>
                </button>
              </li>
            </ul>
          </template>
        </UiCard>

        <UiCard v-if="unmatchedNodes.length" title="Not in device list" icon="unknown">
          <p class="nh-muted nh-mesh-list-hint">
            These map nodes have no matching device in NodeHerder.
          </p>
          <ul class="nh-mesh-nodes">
            <li v-for="node in unmatchedNodes" :key="node.id">
              <button type="button" class="nh-mesh-node-row" @click="selectNode(node.id)">
                <span class="nh-mesh-dot" :class="`is-${node.type}`" aria-hidden="true" />
                <span class="nh-mesh-node-copy">
                  <strong>{{ nodeDisplayName(node) }}</strong>
                  <small>{{ node.id }}</small>
                </span>
              </button>
            </li>
          </ul>
        </UiCard>
      </div>
    </template>
  </section>
</template>

<style scoped>
  .nh-zigbee-map {
    display: flex;
    flex-direction: column;
    gap: var(--nh-space);
    min-width: 0;
  }
  .nh-mesh-head {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    justify-content: space-between;
    gap: 0.75rem;
  }
  .nh-mesh-title h2 {
    margin: 0;
    font-size: 1.15rem;
  }
  .nh-mesh-sub {
    margin: 0.25rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.85rem;
  }
  .nh-mesh-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.6rem;
  }
  .nh-mesh-updated {
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
  .nh-mesh-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
  }
  .nh-mesh-loading {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    color: var(--nh-text-muted);
    padding: 1rem;
  }
  .nh-mesh-canvas-wrap {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    min-width: 0;
  }
  .nh-mesh-view-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.4rem 0.75rem;
  }
  .nh-mesh-view-hint {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.75rem;
  }
  .nh-mesh-view-controls {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
  }
  .nh-mesh-zoom {
    min-width: 2.8rem;
    text-align: center;
    color: var(--nh-text-muted);
    font: 600 0.75rem var(--nh-font-mono);
    font-variant-numeric: tabular-nums;
  }
  .nh-mesh-svg {
    display: block;
    width: 100%;
    height: auto;
    min-height: 220px;
    max-height: 620px;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
    overflow: hidden;
    cursor: grab;
    touch-action: none;
    user-select: none;
  }
  .nh-mesh-svg.is-panning {
    cursor: grabbing;
  }
  .nh-mesh-svg.is-panning .nh-mesh-node {
    cursor: grabbing;
  }
  .nh-mesh-svg:focus-visible {
    outline: 2px solid var(--nh-focus);
    outline-offset: 2px;
  }
  .nh-mesh-svg-links line {
    stroke: var(--nh-border-strong);
    stroke-width: 1.5;
    stroke-linecap: round;
    opacity: 0.5;
  }
  .nh-mesh-svg-links line.is-weak {
    stroke: var(--nh-warn);
    stroke-dasharray: 5 4;
    stroke-width: 1.8;
    opacity: 0.85;
  }
  .nh-mesh-svg-links-base line.is-dimmed {
    opacity: 0.12;
  }
  .nh-mesh-svg-links-focus line {
    stroke: var(--nh-accent);
    stroke-width: 2.5;
    opacity: 1;
  }
  .nh-mesh-svg-links-focus line.is-weak {
    stroke: var(--nh-warn);
    stroke-dasharray: 5 4;
    stroke-width: 2.5;
    opacity: 1;
  }
  .nh-mesh-svg-links-focus line.is-traced {
    stroke: var(--nh-focus);
    stroke-width: 4;
    opacity: 1;
  }
  .nh-mesh-node {
    cursor: pointer;
    outline: none;
  }
  .nh-mesh-node.is-dimmed:not(:focus-visible) {
    opacity: 0.22;
  }
  .nh-mesh-node circle {
    stroke: var(--nh-surface);
    stroke-width: 2;
  }
  .nh-mesh-node.is-coordinator circle {
    fill: var(--nh-accent);
  }
  .nh-mesh-node.is-router circle {
    fill: var(--nh-info);
  }
  .nh-mesh-node.is-end_device circle {
    fill: var(--nh-kind-zigbee);
  }
  .nh-mesh-node.is-unknown circle {
    fill: var(--nh-text-muted);
  }
  .nh-mesh-node.is-neighbor circle {
    stroke: var(--nh-accent);
    stroke-width: 3;
  }
  .nh-mesh-node.is-selected circle {
    stroke: var(--nh-focus);
    stroke-width: 3;
  }
  .nh-mesh-node:focus-visible circle {
    stroke: var(--nh-focus);
    stroke-width: 4;
  }
  .nh-mesh-svg text {
    fill: var(--nh-text);
    font: 600 12px var(--nh-font-ui);
    paint-order: stroke;
    stroke: var(--nh-surface-2);
    stroke-width: 3px;
    pointer-events: none;
  }
  .nh-mesh-svg text.is-focused {
    font-weight: 700;
  }
  .nh-mesh-svg text.is-selected {
    fill: var(--nh-accent);
  }
  .nh-mesh-legend {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem 0.9rem;
    margin: 0;
    padding: 0;
    list-style: none;
    color: var(--nh-text-muted);
    font-size: 0.78rem;
  }
  .nh-mesh-legend li {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
  }
  .nh-mesh-swatch,
  .nh-mesh-dot {
    display: inline-block;
    width: 0.65rem;
    height: 0.65rem;
    border-radius: 50%;
    background: var(--nh-text-muted);
    flex: none;
  }
  .nh-mesh-swatch.is-coordinator,
  .nh-mesh-dot.is-coordinator {
    background: var(--nh-accent);
  }
  .nh-mesh-swatch.is-router,
  .nh-mesh-dot.is-router {
    background: var(--nh-info);
  }
  .nh-mesh-swatch.is-end_device,
  .nh-mesh-dot.is-end_device {
    background: var(--nh-kind-zigbee);
  }
  .nh-mesh-swatch.is-unknown,
  .nh-mesh-dot.is-unknown {
    background: var(--nh-text-muted);
  }
  .nh-mesh-line-swatch {
    display: inline-block;
    width: 1.4rem;
    border-top: 2px solid var(--nh-border-strong);
  }
  .nh-mesh-line-swatch.is-weak {
    border-top: 2px dashed var(--nh-warn);
  }
  .nh-mesh-line-swatch.is-focus {
    border-top: 3px solid var(--nh-accent);
  }
  .nh-mesh-line-swatch.is-traced {
    border-top: 4px solid var(--nh-focus);
  }
  .nh-mesh-panels {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--nh-space);
    align-items: start;
  }
  .nh-mesh-detail-head {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    margin-bottom: 0.75rem;
  }
  .nh-mesh-detail-head h3 {
    margin: 0;
    font-size: 1rem;
    overflow-wrap: anywhere;
  }
  .nh-mesh-detail-head p {
    margin: 0.15rem 0 0;
    font-size: 0.78rem;
    overflow-wrap: anywhere;
  }
  .nh-mesh-facts {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 0.6rem 1rem;
    margin: 0 0 0.85rem;
  }
  .nh-mesh-facts div {
    min-width: 0;
  }
  .nh-mesh-facts dt {
    color: var(--nh-text-muted);
    font-size: 0.72rem;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .nh-mesh-facts dd {
    margin: 0.1rem 0 0;
    overflow-wrap: anywhere;
  }
  .nh-mesh-note {
    margin: 0.6rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
  }
  .nh-mesh-details h4 {
    margin: 1rem 0 0.35rem;
    font-size: 0.85rem;
  }
  .nh-mesh-list-hint {
    margin: 0 0 0.5rem;
    font-size: 0.78rem;
  }
  .nh-mesh-nodes,
  .nh-mesh-link-list {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    margin: 0;
    padding: 0;
    list-style: none;
    max-height: 24rem;
    overflow: auto;
  }
  .nh-mesh-node-row,
  .nh-mesh-link-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    width: 100%;
    min-height: 2.5rem;
    padding: 0.35rem 0.45rem;
    border: var(--nh-border-w) solid transparent;
    border-radius: var(--nh-radius-s);
    background: transparent;
    color: var(--nh-text);
    text-align: left;
    font: inherit;
    cursor: pointer;
  }
  .nh-mesh-node-row:hover,
  .nh-mesh-link-row:hover {
    background: var(--nh-surface-2);
  }
  .nh-mesh-node-row:focus-visible,
  .nh-mesh-link-row:focus-visible {
    outline: 2px solid var(--nh-focus);
    outline-offset: 1px;
  }
  .nh-mesh-link-row.is-traced {
    border-color: var(--nh-focus);
    background: var(--nh-surface-2);
  }
  .nh-mesh-node-row.is-selected {
    border-color: var(--nh-accent);
    background: var(--nh-accent-soft);
  }
  .nh-mesh-node-copy {
    display: flex;
    flex-direction: column;
    min-width: 0;
    flex: 1;
  }
  .nh-mesh-node-copy strong {
    font-size: 0.85rem;
    overflow-wrap: anywhere;
  }
  .nh-mesh-node-copy small {
    color: var(--nh-text-muted);
    font-size: 0.72rem;
    overflow-wrap: anywhere;
  }
  .nh-mesh-link-name {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
    font-size: 0.82rem;
  }
  .nh-mesh-link-directions {
    display: block;
    margin-top: 0.1rem;
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }
  .nh-mesh-lqi {
    color: var(--nh-text-muted);
    font-size: 0.78rem;
    white-space: nowrap;
  }
  .nh-muted {
    color: var(--nh-text-muted);
  }
  @media (max-width: 760px) {
    .nh-mesh-panels {
      grid-template-columns: minmax(0, 1fr);
    }
    .nh-mesh-facts {
      grid-template-columns: minmax(0, 1fr);
    }
    .nh-mesh-nodes,
    .nh-mesh-link-list {
      max-height: none;
    }
    .nh-mesh-svg {
      min-height: 180px;
    }
  }
</style>
