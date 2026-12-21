/*
 * Pure presentation logic for the Zigbee mesh map (specs 137 and 142): counts,
 * weak-link diagnostics, readable error text, deterministic topology layout and
 * bounded viewport zoom/pan math. No store, transport or DOM dependencies.
 */
import { LOW_LINK_QUALITY } from '@/domain/devices';
import type { ZigbeeMap, ZigbeeMapLink, ZigbeeMapNode, ZigbeeNodeType } from '@/types/zigbee-network-map';

/** Presentation weak-link threshold, matching the existing per-device LQI hint. */
export const WEAK_LINK_LQI = LOW_LINK_QUALITY;

/** Display labels for normalized Zigbee node types. */
export const NODE_TYPE_LABELS: Readonly<Record<ZigbeeNodeType, string>> = {
  coordinator: 'Coordinator',
  router: 'Router',
  end_device: 'End device',
  unknown: 'Unknown node',
};

const ERROR_MESSAGES: Readonly<Record<string, string>> = {
  timeout: 'Zigbee2MQTT did not answer the network map request in time. Check that it is running, then try again.',
  mqtt_unavailable: 'The MQTT broker is not connected, so the network map could not be requested.',
  invalid_response: 'Zigbee2MQTT returned a network map that could not be read. Any previous map is still shown.',
  response_too_large: 'The network map was too large to accept. Any previous map is still shown.',
  zigbee2mqtt_rejected: 'Zigbee2MQTT rejected the network map request. Check its logs, then try again.',
};

/** Human-readable text for a bounded backend error category. */
export function meshMapErrorText(error: string | undefined): string {
  return (error && ERROR_MESSAGES[error]) || 'The network map request failed. Try again.';
}

/** Display label for a node, falling back to its IEEE address. */
export function nodeDisplayName(node: Pick<ZigbeeMapNode, 'friendlyName' | 'id'>): string {
  return node.friendlyName.trim() || node.id;
}

/** Label for a normalized node type. */
export function nodeTypeLabel(type: ZigbeeNodeType): string {
  return NODE_TYPE_LABELS[type];
}

/**
 * Truncate a node label by Unicode code points, not UTF-16 code units, so
 * astral characters (for example emoji) are never split into lone surrogates.
 */
export function shortNodeLabel(node: Pick<ZigbeeMapNode, 'friendlyName' | 'id'>, max = 18): string {
  const chars = Array.from(nodeDisplayName(node));
  if (chars.length <= max) return chars.join('');
  return `${chars.slice(0, Math.max(0, max - 1)).join('')}…`;
}

/** One weak link resolved to its endpoint nodes. */
export interface WeakMeshLink {
  source: ZigbeeMapNode;
  target: ZigbeeMapNode;
  lqi: number;
}

/** True when the link's LQI is below the documented weak-link threshold. */
export function isWeakMeshLink(link: Pick<ZigbeeMapLink, 'lqi'>): boolean {
  return link.lqi < WEAK_LINK_LQI;
}

function nodeIndex(map: ZigbeeMap): Map<string, ZigbeeMapNode> {
  return new Map(map.nodes.map((node) => [node.id, node]));
}

/** Weak links resolved to nodes and ordered lowest LQI first, then by label/id. */
export function weakMeshLinks(map: ZigbeeMap | null | undefined): WeakMeshLink[] {
  if (!map) return [];
  const nodes = nodeIndex(map);
  const rows: WeakMeshLink[] = [];
  for (const link of map.links) {
    if (!isWeakMeshLink(link)) continue;
    const source = nodes.get(link.source);
    const target = nodes.get(link.target);
    if (!source || !target) continue;
    rows.push({ source, target, lqi: link.lqi });
  }
  return rows.sort(
    (a, b) =>
      a.lqi - b.lqi ||
      nodeDisplayName(a.source).localeCompare(nodeDisplayName(b.source)) ||
      nodeDisplayName(a.target).localeCompare(nodeDisplayName(b.target)) ||
      a.source.id.localeCompare(b.source.id) ||
      a.target.id.localeCompare(b.target.id)
  );
}

/** Counts used by the summary chips and legend. */
export interface MeshMapSummary {
  nodeCount: number;
  linkCount: number;
  coordinatorCount: number;
  routerCount: number;
  endDeviceCount: number;
  unknownCount: number;
  weakLinkCount: number;
  unlinkedCount: number;
}

/** Summarize map nodes, links, weak links and nodes with no link. */
export function summarizeMeshMap(map: ZigbeeMap | null | undefined): MeshMapSummary {
  if (!map) {
    return {
      nodeCount: 0,
      linkCount: 0,
      coordinatorCount: 0,
      routerCount: 0,
      endDeviceCount: 0,
      unknownCount: 0,
      weakLinkCount: 0,
      unlinkedCount: 0,
    };
  }
  const counts = { coordinator: 0, router: 0, end_device: 0, unknown: 0 };
  for (const node of map.nodes) counts[node.type] += 1;
  const linked = new Set<string>();
  let weakLinkCount = 0;
  for (const link of map.links) {
    linked.add(link.source);
    linked.add(link.target);
    if (isWeakMeshLink(link)) weakLinkCount += 1;
  }
  return {
    nodeCount: map.nodes.length,
    linkCount: map.links.length,
    coordinatorCount: counts.coordinator,
    routerCount: counts.router,
    endDeviceCount: counts.end_device,
    unknownCount: counts.unknown,
    weakLinkCount,
    unlinkedCount: map.nodes.filter((node) => !linked.has(node.id)).length,
  };
}

/** One node positioned for the SVG topology canvas. */
export interface MeshLayoutNode {
  id: string;
  node: ZigbeeMapNode;
  x: number;
  y: number;
  depth: number;
  linked: boolean;
}

/** One positioned link; weak links are marked for non-colour-only legend/dash treatment. */
export interface MeshLayoutLink {
  source: MeshLayoutNode;
  target: MeshLayoutNode;
  lqi: number;
  weak: boolean;
}

/** Deterministic SVG coordinates in a 1000x700 viewBox. */
export interface MeshLayout {
  width: number;
  height: number;
  nodes: MeshLayoutNode[];
  links: MeshLayoutLink[];
}

/** Fixed SVG viewBox width for the deterministic topology layout. */
export const MESH_LAYOUT_WIDTH = 1000;
/** Fixed SVG viewBox height for the deterministic topology layout. */
export const MESH_LAYOUT_HEIGHT = 700;
const MAX_LAYOUT_RING = 4;

/** Minimum and maximum zoom multipliers for the mesh map viewport. */
export const MESH_MIN_ZOOM = 0.5;
export const MESH_MAX_ZOOM = 4;

/** Transient map viewport transform: viewBox point = (x + zoom * layoutX, y + zoom * layoutY). */
export interface MeshViewport {
  zoom: number;
  x: number;
  y: number;
}

/** Default centred map viewport at 100% zoom. */
export const DEFAULT_MESH_VIEWPORT: Readonly<MeshViewport> = { zoom: 1, x: 0, y: 0 };

/** Clamp a requested zoom multiplier to finite supported bounds. */
export function clampMeshZoom(zoom: number): number {
  if (!Number.isFinite(zoom)) return DEFAULT_MESH_VIEWPORT.zoom;
  return Math.min(MESH_MAX_ZOOM, Math.max(MESH_MIN_ZOOM, zoom));
}

function clampViewportAxis(value: number, viewport: number, content: number): number {
  if (!(viewport > 0) || !(content > 0)) return 0;
  const safe = Number.isFinite(value) ? value : 0;
  if (content <= viewport) return (viewport - content) / 2;
  return Math.min(0, Math.max(viewport - content, safe));
}

/** Clamp translation so the layout stays covered or centred within the viewBox. */
export function clampMeshViewport(view: MeshViewport, width: number, height: number): MeshViewport {
  const zoom = clampMeshZoom(view.zoom);
  return {
    zoom,
    x: clampViewportAxis(view.x, width, width * zoom),
    y: clampViewportAxis(view.y, height, height * zoom),
  };
}

/** Zoom around a viewBox-space focus point, preserving the layout point under that focus. */
export function zoomMeshViewport(
  view: MeshViewport,
  nextZoom: number,
  focus: { x: number; y: number },
  width: number,
  height: number
): MeshViewport {
  const base = clampMeshViewport(view, width, height);
  const zoom = clampMeshZoom(nextZoom);
  const ratio = zoom / base.zoom;
  return clampMeshViewport(
    {
      zoom,
      x: focus.x - (focus.x - base.x) * ratio,
      y: focus.y - (focus.y - base.y) * ratio,
    },
    width,
    height
  );
}

/** Translate the viewport by a viewBox-space delta, clamped to the layout bounds. */
export function panMeshViewport(
  view: MeshViewport,
  dx: number,
  dy: number,
  width: number,
  height: number
): MeshViewport {
  const base = clampMeshViewport(view, width, height);
  return clampMeshViewport({ zoom: base.zoom, x: base.x + dx, y: base.y + dy }, width, height);
}

/**
 * Layouts nodes in concentric rings by BFS depth from the coordinator (or the
 * highest-degree root when no coordinator exists), with disconnected nodes on
 * outer rings. Ordering is stable by label/id so refreshes do not reshuffle.
 */
export function layoutMeshMap(map: ZigbeeMap): MeshLayout {
  const width = MESH_LAYOUT_WIDTH;
  const height = MESH_LAYOUT_HEIGHT;
  const cx = width / 2;
  const cy = height / 2;
  const ordered = [...map.nodes].sort(
    (a, b) => nodeDisplayName(a).localeCompare(nodeDisplayName(b)) || a.id.localeCompare(b.id)
  );
  const byId = new Map(ordered.map((node) => [node.id, node]));
  const adjacency = new Map<string, Set<string>>();
  for (const node of ordered) adjacency.set(node.id, new Set());
  for (const link of map.links) {
    if (!byId.has(link.source) || !byId.has(link.target) || link.source === link.target) continue;
    adjacency.get(link.source)!.add(link.target);
    adjacency.get(link.target)!.add(link.source);
  }

  const depths = new Map<string, number>();
  const traceComponent = (roots: readonly ZigbeeMapNode[], startDepth: number) => {
    const queue: string[] = [];
    for (const root of roots) {
      if (depths.has(root.id)) continue;
      depths.set(root.id, startDepth);
      queue.push(root.id);
    }
    while (queue.length) {
      const id = queue.shift()!;
      const depth = depths.get(id)!;
      const neighbors = [...(adjacency.get(id) ?? [])].sort();
      for (const neighbor of neighbors) {
        if (depths.has(neighbor)) continue;
        depths.set(neighbor, depth + 1);
        queue.push(neighbor);
      }
    }
  };
  const currentMaxDepth = () => (depths.size ? Math.max(...depths.values()) : -1);
  const coordinators = ordered.filter((node) => node.type === 'coordinator');
  if (coordinators.length) traceComponent(coordinators, 0);
  // Each remaining component or unlinked node gets its own root on the first
  // outer ring after the already-depth-mapped nodes.
  for (;;) {
    const remaining = ordered.filter((node) => !depths.has(node.id));
    if (!remaining.length) break;
    const root = [...remaining].sort(
      (a, b) =>
        (adjacency.get(b.id)?.size ?? 0) - (adjacency.get(a.id)?.size ?? 0) ||
        nodeDisplayName(a).localeCompare(nodeDisplayName(b)) ||
        a.id.localeCompare(b.id)
    )[0];
    traceComponent([root], currentMaxDepth() + 1);
  }

  const groups = new Map<number, ZigbeeMapNode[]>();
  for (const node of ordered) {
    const depth = depths.get(node.id) ?? 0;
    // Outer rings are bounded by the viewBox; fold deeper nodes into the last
    // ring so every node still gets a unique angular slot (no clamped overlap).
    const ring = Math.min(depth, MAX_LAYOUT_RING);
    if (!groups.has(ring)) groups.set(ring, []);
    groups.get(ring)!.push(node);
  }
  // Multiple coordinators are all depth 0, but the tiny center ellipse cannot
  // hold many distinct points; move a multi-node center group to the outer ring.
  const origin = groups.get(0);
  if (origin && origin.length > 1) {
    const outer = groups.get(MAX_LAYOUT_RING) ?? [];
    groups.set(MAX_LAYOUT_RING, [...outer, ...origin]);
    groups.delete(0);
  }
  const position = new Map<string, MeshLayoutNode>();
  for (const [ring, nodes] of [...groups.entries()].sort((a, b) => a[0] - b[0])) {
    if (ring === 0 && nodes.length === 1) {
      const node = nodes[0];
      position.set(node.id, { id: node.id, node, x: cx, y: cy, depth: depths.get(node.id) ?? 0, linked: (adjacency.get(node.id)?.size ?? 0) > 0 });
      continue;
    }
    const radiusX = ring === 0 ? 36 : Math.min(390, 95 + ring * 85);
    const radiusY = ring === 0 ? 36 : Math.min(270, 65 + ring * 58);
    const offset = ring % 2 ? Math.PI / Math.max(nodes.length, 1) : -Math.PI / 2;
    nodes.forEach((node, index) => {
      const angle = -Math.PI / 2 + offset + (index / nodes.length) * Math.PI * 2;
      const x = Math.round(cx + Math.cos(angle) * radiusX);
      const y = Math.round(cy + Math.sin(angle) * radiusY);
      position.set(node.id, {
        id: node.id,
        node,
        x,
        y,
        depth: depths.get(node.id) ?? 0,
        linked: (adjacency.get(node.id)?.size ?? 0) > 0,
      });
    });
  }
  const nodes = ordered.map((node) => position.get(node.id)!);
  const links: MeshLayoutLink[] = [];
  for (const link of map.links) {
    const source = position.get(link.source);
    const target = position.get(link.target);
    if (!source || !target) continue;
    links.push({ source, target, lqi: link.lqi, weak: isWeakMeshLink(link) });
  }
  return { width, height, nodes, links };
}
