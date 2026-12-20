<script setup lang="ts">
  /*
   * Zigbee mesh network map (spec 137). Reads the hub's in-memory map state,
   * requests a fresh map only on explicit action, and renders the validated
   * topology with diagnostics, details and a keyboard-operable node list.
   */
  import { computed, onMounted, ref, watch } from 'vue';
  import { store } from '@/store';
  import { useHub } from '@/composables/useHub';
  import type { DeviceMap } from '@/types/device';
  import type { ZigbeeMapNode, ZigbeeNetworkMapState, ZigbeeNodeType } from '@/types/zigbee-network-map';
  import {
    WEAK_LINK_LQI,
    layoutMeshMap,
    meshMapErrorText,
    nodeDisplayName,
    nodeTypeLabel,
    shortNodeLabel,
    summarizeMeshMap,
    weakMeshLinks,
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
  const summary = computed(() => summarizeMeshMap(currentMap.value));
  const weakLinks = computed(() => weakMeshLinks(currentMap.value));
  const nodes = computed(() => layout.value?.nodes.map((item) => item.node) ?? []);
  const unmatchedNodes = computed(() => nodes.value.filter((node) => !deviceMap.value[node.id]));

  const selectedId = ref<string | null>(null);
  const selectedNode = computed(() => nodes.value.find((node) => node.id === selectedId.value) ?? null);
  const selectedDevice = computed(() => (selectedNode.value ? deviceMap.value[selectedNode.value.id] : undefined));
  const selectedLinks = computed(() => {
    const map = currentMap.value;
    const selected = selectedNode.value;
    if (!map || !selected) return [];
    const byId = new Map(map.nodes.map((node) => [node.id, node]));
    return map.links
      .filter((link) => link.source === selected.id || link.target === selected.id)
      .map((link, index) => {
        const other = byId.get(link.source === selected.id ? link.target : link.source);
        return other
          ? {
              other,
              lqi: link.lqi,
              weak: link.lqi < WEAK_LINK_LQI,
              key: `${link.source}-${link.target}-${index}`,
            }
          : null;
      })
      .filter((row): row is NonNullable<typeof row> => row !== null);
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
      if (selectedId.value && !list.some((node) => node.id === selectedId.value)) selectedId.value = null;
    },
    { immediate: true }
  );

  async function runPrimary(): Promise<void> {
    if (loadError.value) {
      await store.dispatch('zigbee-map/load');
      return;
    }
    await store.dispatch('zigbee-map/refresh');
  }

  /** Select a node by id so details and linked neighbour lists update together. */
  function selectNode(id: string): void {
    selectedId.value = id;
  }

  /** Keyboard activation matches click on SVG nodes. */
  function onNodeKeydown(event: KeyboardEvent, id: string): void {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      selectNode(id);
    }
  }

  function nodeRadius(type: ZigbeeNodeType): number {
    if (type === 'coordinator') return 14;
    if (type === 'router') return 11;
    if (type === 'end_device') return 9;
    return 8;
  }

  function showNodeLabel(node: ZigbeeMapNode): boolean {
    return (layout.value?.nodes.length ?? 0) <= 60 || node.type === 'coordinator';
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

  function linkKey(source: string, target: string, index: number): string {
    return `${source}-${target}-${index}`;
  }
</script>

<template>
  <section class="nh-zigbee-map" aria-label="Zigbee mesh map">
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
          <svg
            class="nh-mesh-svg"
            :viewBox="`0 0 ${layout.width} ${layout.height}`"
            role="group"
            :aria-label="`Zigbee mesh topology with ${summary.nodeCount} nodes and ${summary.linkCount} links`"
            preserveAspectRatio="xMidYMid meet">
            <g class="nh-mesh-svg-links" aria-hidden="true">
              <line
                v-for="(link, index) in layout.links"
                :key="linkKey(link.source.id, link.target.id, index)"
                :x1="link.source.x"
                :y1="link.source.y"
                :x2="link.target.x"
                :y2="link.target.y"
                :class="{ 'is-weak': link.weak, 'is-selected': selectedId === link.source.id || selectedId === link.target.id }" />
            </g>
            <g class="nh-mesh-svg-nodes">
              <g
                v-for="item in layout.nodes"
                :key="item.id"
                class="nh-mesh-node"
                :class="[`is-${item.node.type}`, { 'is-selected': selectedId === item.id }]"
                :transform="`translate(${item.x}, ${item.y})`"
                role="button"
                tabindex="0"
                :aria-label="nodeAria(item.node)"
                :aria-pressed="selectedId === item.id"
                :data-node-id="item.id"
                @click="selectNode(item.id)"
                @keydown="onNodeKeydown($event, item.id)">
                <circle :r="nodeRadius(item.node.type)" />
                <text v-if="showNodeLabel(item.node)" y="-18" text-anchor="middle" aria-hidden="true">{{ shortNodeLabel(item.node) }}</text>
              </g>
            </g>
          </svg>
          <ul class="nh-mesh-legend" aria-label="Map legend">
            <li><span class="nh-mesh-swatch is-coordinator" aria-hidden="true" />Coordinator</li>
            <li><span class="nh-mesh-swatch is-router" aria-hidden="true" />Router</li>
            <li><span class="nh-mesh-swatch is-end_device" aria-hidden="true" />End device</li>
            <li><span class="nh-mesh-swatch is-unknown" aria-hidden="true" />Unknown type</li>
            <li><span class="nh-mesh-line-swatch" aria-hidden="true" />Link</li>
            <li><span class="nh-mesh-line-swatch is-weak" aria-hidden="true" />Weak link (LQI below {{ WEAK_LINK_LQI }})</li>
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
                  <span class="nh-mesh-link-name">{{ nodeDisplayName(row.other) }}</span>
                  <span class="nh-mesh-lqi">{{ lqiText(row.lqi) }}</span>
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
              <li v-for="(row, index) in weakLinks" :key="`${row.source.id}-${row.target.id}-${row.lqi}-${index}`">
                <button
                  type="button"
                  class="nh-mesh-link-row"
                  @click="selectNode(row.source.id)">
                  <span class="nh-mesh-link-name">{{ nodeDisplayName(row.source) }} → {{ nodeDisplayName(row.target) }}</span>
                  <span class="nh-mesh-lqi">{{ lqiText(row.lqi) }}</span>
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
  }
  .nh-mesh-svg-links line {
    stroke: var(--nh-border-strong);
    stroke-width: 2;
    stroke-linecap: round;
  }
  .nh-mesh-svg-links line.is-weak {
    stroke: var(--nh-warn);
    stroke-dasharray: 6 5;
    stroke-width: 3;
  }
  .nh-mesh-svg-links line.is-selected {
    stroke: var(--nh-accent);
    stroke-width: 3;
  }
  .nh-mesh-node {
    cursor: pointer;
    outline: none;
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
    border-top: 3px dashed var(--nh-warn);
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
