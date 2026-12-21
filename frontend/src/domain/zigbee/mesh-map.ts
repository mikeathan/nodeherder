/*
 * Pure presentation logic for the Zigbee mesh map (specs 137, 142 and 143): counts,
 * weak-link diagnostics, readable error text, grouped display connections,
 * deterministic topology layout, label placement and bounded viewport zoom/pan math.
 * No store, transport or DOM dependencies.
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
 * SVG marker radius in layout units for a normalized node type; used by the
 * map renderer and label collision checks.
 */
export function meshNodeRadius(type: ZigbeeNodeType): number {
  if (type === 'coordinator') return 14;
  if (type === 'router') return 11;
  if (type === 'end_device') return 9;
  return 8;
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

/** Stable unordered endpoint key for one physical/display mesh connection. */
export function meshConnectionKey(a: string, b: string): string {
  return a <= b ? `${a}\u0000${b}` : `${b}\u0000${a}`;
}

/** One raw directional LQI record belonging to a grouped display connection. */
export interface MeshConnectionDirection {
  source: ZigbeeMapNode;
  target: ZigbeeMapNode;
  lqi: number;
}

/**
 * One display connection between an unordered node pair, grouping reciprocal
 * or duplicate raw link records. `lqi` is the weakest direction and is used for
 * weak-link diagnostics; `maxLqi` and `directions` preserve the full details.
 */
export interface MeshConnection {
  key: string;
  source: ZigbeeMapNode;
  target: ZigbeeMapNode;
  lqi: number;
  maxLqi: number;
  weak: boolean;
  directions: MeshConnectionDirection[];
}

/**
 * Group raw directed links into deterministic undirected display connections.
 * Endpoints are ordered by id and directions by endpoint/LQI so map input order
 * never changes rendering, summary or diagnostics.
 */
export function meshConnections(map: ZigbeeMap | null | undefined): MeshConnection[] {
  if (!map) return [];
  const nodes = nodeIndex(map);
  const grouped = new Map<
    string,
    { source: ZigbeeMapNode; target: ZigbeeMapNode; directions: MeshConnectionDirection[] }
  >();
  for (const link of map.links) {
    const source = nodes.get(link.source);
    const target = nodes.get(link.target);
    if (!source || !target || source.id === target.id) continue;
    const key = meshConnectionKey(source.id, target.id);
    const [first, second] = source.id <= target.id ? [source, target] : [target, source];
    const group = grouped.get(key) ?? { source: first, target: second, directions: [] };
    group.directions.push({ source, target, lqi: link.lqi });
    grouped.set(key, group);
  }
  return [...grouped.values()]
    .map((group) => {
      const directions = [...group.directions].sort(
        (a, b) =>
          a.source.id.localeCompare(b.source.id) ||
          a.target.id.localeCompare(b.target.id) ||
          a.lqi - b.lqi
      );
      const lqi = Math.min(...directions.map((direction) => direction.lqi));
      const maxLqi = Math.max(...directions.map((direction) => direction.lqi));
      return {
        key: meshConnectionKey(group.source.id, group.target.id),
        source: group.source,
        target: group.target,
        lqi,
        maxLqi,
        weak: lqi < WEAK_LINK_LQI,
        directions,
      };
    })
    .sort((a, b) => a.source.id.localeCompare(b.source.id) || a.target.id.localeCompare(b.target.id));
}

/** One weak display connection resolved to its endpoints and directional LQI records. */
export interface WeakMeshLink {
  key: string;
  source: ZigbeeMapNode;
  target: ZigbeeMapNode;
  lqi: number;
  maxLqi: number;
  directions: MeshConnectionDirection[];
}

/** True when a raw link's LQI is below the documented weak-link threshold. */
export function isWeakMeshLink(link: Pick<ZigbeeMapLink, 'lqi'>): boolean {
  return link.lqi < WEAK_LINK_LQI;
}

function nodeIndex(map: ZigbeeMap): Map<string, ZigbeeMapNode> {
  return new Map(map.nodes.map((node) => [node.id, node]));
}

/** Weak connections resolved to nodes and ordered by weakest LQI first, then label/id. */
export function weakMeshLinks(map: ZigbeeMap | null | undefined): WeakMeshLink[] {
  if (!map) return [];
  const rows: WeakMeshLink[] = meshConnections(map)
    .filter((connection) => connection.weak)
    .map((connection) => ({
      key: connection.key,
      source: connection.source,
      target: connection.target,
      lqi: connection.lqi,
      maxLqi: connection.maxLqi,
      directions: connection.directions,
    }));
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

/**
 * Summarize map nodes and grouped display connections. Link/weak counts treat
 * reciprocal records as one connection; unlinkedCount counts nodes with no link.
 */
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
  let linkCount = 0;
  let weakLinkCount = 0;
  for (const connection of meshConnections(map)) {
    linkCount += 1;
    linked.add(connection.source.id);
    linked.add(connection.target.id);
    if (connection.weak) weakLinkCount += 1;
  }
  return {
    nodeCount: map.nodes.length,
    linkCount,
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

/** One positioned display connection; weak links are marked for non-colour legend/dash treatment. */
export interface MeshLayoutLink {
  key: string;
  source: MeshLayoutNode;
  target: MeshLayoutNode;
  lqi: number;
  maxLqi: number;
  weak: boolean;
  directions: MeshConnectionDirection[];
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
const MAX_ROUTER_RING = 2;
const LEAF_ANGLE_STEP = 0.24;
const MIN_NODE_LABEL_PADDING = 6;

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

function ringRadiusX(ring: number): number {
  return ring === 0 ? 36 : Math.min(390, 95 + ring * 85);
}

function ringRadiusY(ring: number): number {
  return ring === 0 ? 36 : Math.min(270, 65 + ring * 58);
}

function ringAngle(ring: number, index: number, count: number): number {
  const offset = ring % 2 ? Math.PI / Math.max(count, 1) : -Math.PI / 2;
  return -Math.PI / 2 + offset + (index / Math.max(count, 1)) * Math.PI * 2;
}

function compareNodes(a: ZigbeeMapNode, b: ZigbeeMapNode): number {
  return nodeDisplayName(a).localeCompare(nodeDisplayName(b)) || a.id.localeCompare(b.id);
}

interface WeightedAdjacency {
  neighbors: Map<string, Map<string, number>>;
  degreeWeight: (id: string) => number;
}

/** Build a deterministic undirected weighted adjacency map from grouped connections. */
function buildAdjacency(ordered: readonly ZigbeeMapNode[], connections: readonly MeshConnection[]): WeightedAdjacency {
  const neighbors = new Map<string, Map<string, number>>();
  for (const node of ordered) neighbors.set(node.id, new Map());
  for (const connection of connections) {
    const source = neighbors.get(connection.source.id);
    const target = neighbors.get(connection.target.id);
    if (!source || !target || connection.source.id === connection.target.id) continue;
    const weight = connection.maxLqi;
    if ((source.get(connection.target.id) ?? -1) < weight) {
      source.set(connection.target.id, weight);
      target.set(connection.source.id, weight);
    }
  }
  const degreeWeight = (id: string): number => {
    let total = 0;
    for (const weight of neighbors.get(id)?.values() ?? []) total += weight;
    return total;
  };
  return { neighbors, degreeWeight };
}

/** All node ids reachable from a root through the weighted adjacency graph. */
function reachableIds(rootId: string, adjacency: WeightedAdjacency): Set<string> {
  const reachable = new Set<string>([rootId]);
  const queue = [rootId];
  while (queue.length) {
    const id = queue.shift()!;
    for (const neighbor of adjacency.neighbors.get(id)?.keys() ?? []) {
      if (reachable.has(neighbor)) continue;
      reachable.add(neighbor);
      queue.push(neighbor);
    }
  }
  return reachable;
}

/**
 * Order routers around a ring by connectivity: start with the node most strongly
 * linked to already-placed nodes/ring degree, then repeatedly pick the remaining
 * node most strongly linked to the previous one. Label/id break ties.
 */
function orderRingByConnectivity(
  nodes: readonly ZigbeeMapNode[],
  adjacency: WeightedAdjacency,
  placedIds: ReadonlySet<string>
): ZigbeeMapNode[] {
  if (nodes.length <= 1) return [...nodes];
  const candidates = [...nodes].sort(compareNodes);
  const remaining = new Set(candidates.map((node) => node.id));
  const byId = new Map(candidates.map((node) => [node.id, node]));
  const weightToPlaced = (id: string): number => {
    let total = 0;
    const adjacent = adjacency.neighbors.get(id);
    if (!adjacent) return total;
    for (const placed of placedIds) total += adjacent.get(placed) ?? 0;
    return total;
  };
  const pick = (compare: (a: ZigbeeMapNode, b: ZigbeeMapNode) => number): ZigbeeMapNode => {
    const sorted = [...remaining]
      .map((id) => byId.get(id)!)
      .sort(
        (a, b) =>
          compare(b, a) ||
          adjacency.degreeWeight(b.id) - adjacency.degreeWeight(a.id) ||
          a.id.localeCompare(b.id)
      );
    return sorted[0];
  };
  const first = pick((a, b) => weightToPlaced(a.id) - weightToPlaced(b.id));
  const result = [first];
  remaining.delete(first.id);
  while (remaining.size) {
    const previous = result[result.length - 1];
    const next = pick((a, b) => {
      const aWeight = adjacency.neighbors.get(previous.id)?.get(a.id) ?? 0;
      const bWeight = adjacency.neighbors.get(previous.id)?.get(b.id) ?? 0;
      return aWeight - bWeight || weightToPlaced(a.id) - weightToPlaced(b.id);
    });
    result.push(next);
    remaining.delete(next.id);
  }
  return result;
}

function positionOnRing(
  node: ZigbeeMapNode,
  x: number,
  y: number,
  depth: number,
  linked: boolean
): MeshLayoutNode {
  return { id: node.id, node, x, y, depth, linked };
}

interface OccupiedPoint {
  x: number;
  y: number;
  type: ZigbeeNodeType;
}

function isFreePosition(
  x: number,
  y: number,
  type: ZigbeeNodeType,
  occupied: readonly OccupiedPoint[],
  width: number,
  height: number
): boolean {
  const radius = meshNodeRadius(type);
  if (x < radius + MIN_NODE_LABEL_PADDING || x > width - radius - MIN_NODE_LABEL_PADDING) return false;
  if (y < radius + MIN_NODE_LABEL_PADDING || y > height - radius - MIN_NODE_LABEL_PADDING) return false;
  return occupied.every(
    (point) =>
      Math.hypot(point.x - x, point.y - y) >= radius + meshNodeRadius(point.type) + 10
  );
}

/**
 * Layouts nodes in a deterministic coordinator-centred radial topology. With a
 * single coordinator, routers occupy inner rings ordered by link connectivity
 * and end devices/unknown leaves sit near their strongest router/coordinator
 * parent, with unlinked nodes grouped on a separate outer ring. Missing or
 * multiple coordinators fall back to stable BFS-depth rings. Input order never
 * changes the result.
 */
export function layoutMeshMap(map: ZigbeeMap): MeshLayout {
  const width = MESH_LAYOUT_WIDTH;
  const height = MESH_LAYOUT_HEIGHT;
  const cx = width / 2;
  const cy = height / 2;
  const ordered = [...map.nodes].sort(compareNodes);
  const byId = new Map(ordered.map((node) => [node.id, node]));
  const connections = meshConnections(map);
  const adjacency = buildAdjacency(ordered, connections);
  const linked = (id: string): boolean => (adjacency.neighbors.get(id)?.size ?? 0) > 0;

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
      const neighborIds = [...(adjacency.neighbors.get(id)?.keys() ?? [])].sort();
      for (const neighbor of neighborIds) {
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
        (adjacency.neighbors.get(b.id)?.size ?? 0) - (adjacency.neighbors.get(a.id)?.size ?? 0) ||
        compareNodes(a, b)
    )[0];
    traceComponent([root], currentMaxDepth() + 1);
  }

  const position = new Map<string, MeshLayoutNode>();
  const singleCoordinator = coordinators.length === 1 ? coordinators[0] : null;
  if (singleCoordinator) {
    const occupied: OccupiedPoint[] = [];
    const place = (node: ZigbeeMapNode, x: number, y: number) => {
      const roundedX = Math.round(x);
      const roundedY = Math.round(y);
      position.set(
        node.id,
        positionOnRing(node, roundedX, roundedY, depths.get(node.id) ?? 0, linked(node.id))
      );
      occupied.push({ x: roundedX, y: roundedY, type: node.type });
    };
    const placeFallbackNode = (node: ZigbeeMapNode, startRing: number) => {
      const totalSlots = Math.max(ordered.length, 1);
      for (let ring = startRing; ring <= MAX_LAYOUT_RING; ring += 1) {
        for (let slot = 0; slot < totalSlots; slot += 1) {
          const angle = ringAngle(ring, slot, totalSlots);
          const x = cx + Math.cos(angle) * ringRadiusX(ring);
          const y = cy + Math.sin(angle) * ringRadiusY(ring);
          if (isFreePosition(x, y, node.type, occupied, width, height)) {
            place(node, x, y);
            return;
          }
        }
      }
      // If spacing constraints cannot be met at maximum density, still choose
      // an unused deterministic coordinate across all rings.
      for (let ring = 0; ring <= MAX_LAYOUT_RING; ring += 1) {
        const radiusX = ring === 0 ? 0 : ringRadiusX(ring);
        const radiusY = ring === 0 ? 0 : ringRadiusY(ring);
        const slots = ring === 0 ? 1 : totalSlots;
        for (let slot = 0; slot < slots; slot += 1) {
          const angle = ring === 0 ? 0 : ringAngle(ring, slot, slots);
          const x = Math.round(cx + Math.cos(angle) * radiusX);
          const y = Math.round(cy + Math.sin(angle) * radiusY);
          if (!occupied.some((point) => point.x === x && point.y === y)) {
            place(node, x, y);
            return;
          }
        }
      }
      // Defensive grid scan for extreme input beyond the documented 500-node
      // bound; deterministic and still inside the viewBox.
      for (let y = 24; y <= height - 24; y += 12) {
        for (let x = 24; x <= width - 24; x += 12) {
          if (!occupied.some((point) => point.x === x && point.y === y)) {
            place(node, x, y);
            return;
          }
        }
      }
      place(node, 24, 24);
    };

    place(singleCoordinator, cx, cy);
    const reachable = reachableIds(singleCoordinator.id, adjacency);
    const placedIds = new Set<string>([singleCoordinator.id]);
    const routers = ordered.filter((node) => node.type === 'router');
    const linkedRouters = routers.filter((router) => reachable.has(router.id));
    const isolatedNodes: ZigbeeMapNode[] = routers.filter((router) => !reachable.has(router.id));
    const routerGroups = new Map<number, ZigbeeMapNode[]>();
    for (const router of linkedRouters) {
      const ring = Math.min(Math.max(1, depths.get(router.id) ?? 1), MAX_ROUTER_RING);
      const group = routerGroups.get(ring) ?? [];
      group.push(router);
      routerGroups.set(ring, group);
    }
    for (const [ring, group] of [...routerGroups.entries()].sort((a, b) => a[0] - b[0])) {
      const ringNodes = orderRingByConnectivity(group, adjacency, placedIds);
      const radiusX = ringRadiusX(ring);
      const radiusY = ringRadiusY(ring);
      ringNodes.forEach((node, index) => {
        const angle = ringAngle(ring, index, ringNodes.length);
        place(node, cx + Math.cos(angle) * radiusX, cy + Math.sin(angle) * radiusY);
      });
      for (const node of ringNodes) placedIds.add(node.id);
    }

    const maxRouterRing = Math.max(0, ...routerGroups.keys());
    const leafRing = Math.min(MAX_LAYOUT_RING, Math.max(2, maxRouterRing + 1));
    const leaves = ordered.filter((node) => node.type === 'end_device' || node.type === 'unknown');
    const leavesByParent = new Map<string, ZigbeeMapNode[]>();
    for (const leaf of leaves) {
      if (!reachable.has(leaf.id)) {
        isolatedNodes.push(leaf);
        continue;
      }
      let bestParent: { node: ZigbeeMapNode; weight: number } | null = null;
      for (const [neighborId, weight] of adjacency.neighbors.get(leaf.id) ?? []) {
        const neighbor = byId.get(neighborId);
        if (!neighbor) continue;
        if (neighbor.type !== 'coordinator' && neighbor.type !== 'router') continue;
        if (!position.has(neighbor.id)) continue;
        if (
          !bestParent ||
          weight > bestParent.weight ||
          (weight === bestParent.weight && compareNodes(neighbor, bestParent.node) < 0)
        ) {
          bestParent = { node: neighbor, weight };
        }
      }
      if (!bestParent) {
        isolatedNodes.push(leaf);
        continue;
      }
      const group = leavesByParent.get(bestParent.node.id) ?? [];
      group.push(leaf);
      leavesByParent.set(bestParent.node.id, group);
    }

    const tryPlaceLeafNearParent = (leaf: ZigbeeMapNode, parent: ZigbeeMapNode, indexInGroup: number, groupSize: number): boolean => {
      const parentPosition = position.get(parent.id)!;
      const parentIsCenter = parent.type === 'coordinator';
      const baseAngle = Math.atan2(parentPosition.y - cy, parentPosition.x - cx);
      for (let ring = leafRing; ring <= MAX_LAYOUT_RING; ring += 1) {
        const radiusX = ringRadiusX(ring);
        const radiusY = ringRadiusY(ring);
        if (parentIsCenter) {
          const angle = -Math.PI / 2 + (indexInGroup / Math.max(groupSize, 1)) * Math.PI * 2;
          const x = cx + Math.cos(angle) * radiusX;
          const y = cy + Math.sin(angle) * radiusY;
          if (isFreePosition(x, y, leaf.type, occupied, width, height)) {
            place(leaf, x, y);
            return true;
          }
          continue;
        }
        for (let attempt = 0; attempt < 24; attempt += 1) {
          const step = attempt === 0 ? 0 : (attempt % 2 === 1 ? 1 : -1) * Math.ceil(attempt / 2);
          const angle = baseAngle + step * LEAF_ANGLE_STEP;
          const x = cx + Math.cos(angle) * radiusX;
          const y = cy + Math.sin(angle) * radiusY;
          if (isFreePosition(x, y, leaf.type, occupied, width, height)) {
            place(leaf, x, y);
            return true;
          }
        }
      }
      return false;
    };

    for (const parentId of [...leavesByParent.keys()].sort()) {
      const parent = byId.get(parentId);
      if (!parent) continue;
      const group = [...leavesByParent.get(parentId)!].sort(compareNodes);
      group.forEach((leaf, index) => {
        if (!tryPlaceLeafNearParent(leaf, parent, index, group.length)) {
          placeFallbackNode(leaf, Math.min(MAX_LAYOUT_RING, leafRing));
        }
      });
    }

    const isolatedRing = Math.min(MAX_LAYOUT_RING, Math.max(leafRing + 1, 3));
    [...isolatedNodes].sort(compareNodes).forEach((node, index, list) => {
      for (let ring = isolatedRing; ring <= MAX_LAYOUT_RING; ring += 1) {
        for (let shift = 0; shift < list.length; shift += 1) {
          const slot = (index + shift) % list.length;
          const angle = ringAngle(ring, slot, list.length);
          const x = cx + Math.cos(angle) * ringRadiusX(ring);
          const y = cy + Math.sin(angle) * ringRadiusY(ring);
          if (isFreePosition(x, y, node.type, occupied, width, height)) {
            place(node, x, y);
            return;
          }
        }
      }
      placeFallbackNode(node, isolatedRing);
    });
  } else {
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
    for (const [ring, nodes] of [...groups.entries()].sort((a, b) => a[0] - b[0])) {
      if (ring === 0 && nodes.length === 1) {
        const node = nodes[0];
        position.set(
          node.id,
          positionOnRing(node, cx, cy, depths.get(node.id) ?? 0, linked(node.id))
        );
        continue;
      }
      const radiusX = ringRadiusX(ring);
      const radiusY = ringRadiusY(ring);
      nodes.forEach((node, index) => {
        const angle = ringAngle(ring, index, nodes.length);
        position.set(
          node.id,
          positionOnRing(
            node,
            Math.round(cx + Math.cos(angle) * radiusX),
            Math.round(cy + Math.sin(angle) * radiusY),
            depths.get(node.id) ?? 0,
            linked(node.id)
          )
        );
      });
    }
  }

  const nodes = ordered.map((node) => position.get(node.id)!);
  const links: MeshLayoutLink[] = [];
  for (const connection of connections) {
    const source = position.get(connection.source.id);
    const target = position.get(connection.target.id);
    if (!source || !target) continue;
    links.push({
      key: connection.key,
      source,
      target,
      lqi: connection.lqi,
      maxLqi: connection.maxLqi,
      weak: connection.weak,
      directions: connection.directions,
    });
  }
  return { width, height, nodes, links };
}

/** Sorted neighbor node ids connected to a node in a positioned layout. */
export function meshNeighborIds(layout: MeshLayout, nodeId: string): string[] {
  const ids = new Set<string>();
  for (const link of layout.links) {
    if (link.source.id === nodeId) ids.add(link.target.id);
    else if (link.target.id === nodeId) ids.add(link.source.id);
  }
  return [...ids].sort();
}

/** Placement of one node label on the SVG canvas; hidden labels remain in the list but are not painted. */
export interface MeshLabelPlacement {
  id: string;
  text: string;
  x: number;
  y: number;
  anchor: 'start' | 'middle' | 'end';
  visible: boolean;
  focused: boolean;
}

/** Options for priority and focus-aware label placement. */
export interface MeshLabelOptions {
  selectedId?: string | null;
  neighborIds?: readonly string[];
}

interface LabelBox {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

const LABEL_FONT_SIZE = 12;

function estimateTextWidth(text: string): number {
  let width = 0;
  for (const char of Array.from(text)) {
    width += /[\u2E80-\u9FFF]/u.test(char) ? LABEL_FONT_SIZE : LABEL_FONT_SIZE * 0.58;
  }
  return Math.max(12, width) + 6;
}

function makeLabelBox(
  x: number,
  y: number,
  anchor: 'start' | 'middle' | 'end',
  width: number
): LabelBox {
  const left = anchor === 'start' ? x : anchor === 'middle' ? x - width / 2 : x - width;
  return {
    left,
    right: left + width,
    top: y - 11,
    bottom: y + 3,
  };
}

function boxesIntersect(a: LabelBox, b: LabelBox): boolean {
  return a.left < b.right && a.right > b.left && a.top < b.bottom && a.bottom > b.top;
}

function nodeObstacle(item: MeshLayoutNode): LabelBox {
  const radius = meshNodeRadius(item.node.type) + 2;
  return {
    left: item.x - radius,
    top: item.y - radius,
    right: item.x + radius,
    bottom: item.y + radius,
  };
}

function labelCandidates(
  item: MeshLayoutNode,
  width: number
): { x: number; y: number; anchor: 'start' | 'middle' | 'end'; box: LabelBox }[] {
  const radius = meshNodeRadius(item.node.type);
  const gap = 8;
  const candidates: { x: number; y: number; anchor: 'start' | 'middle' | 'end' }[] = [
    { x: item.x, y: item.y - radius - gap, anchor: 'middle' },
    { x: item.x, y: item.y + radius + gap + 12, anchor: 'middle' },
    { x: item.x + radius + gap, y: item.y + 4, anchor: 'start' },
    { x: item.x - radius - gap, y: item.y + 4, anchor: 'end' },
  ];
  return candidates.map((candidate) => ({
    ...candidate,
    box: makeLabelBox(candidate.x, candidate.y, candidate.anchor, width),
  }));
}

/**
 * Place node labels deterministically with priority for the selected node,
 * its neighbours, coordinator/router types and stable label/id order. Avoids
 * node markers, previously placed labels and viewBox edges where possible. In
 * focus mode only selected/neighbour labels are considered and always shown;
 * in the overview, non-essential colliding labels are hidden.
 */
export function placeMeshLabels(layout: MeshLayout, options: MeshLabelOptions = {}): MeshLabelPlacement[] {
  const selectedId = options.selectedId ?? null;
  const neighborSet = new Set(options.neighborIds ?? []);
  const focusMode = selectedId !== null;
  const nodeBoxes = layout.nodes.map(nodeObstacle);
  const placedBoxes: LabelBox[] = [];
  const placements = new Map<string, MeshLabelPlacement>();

  const priority = (item: MeshLayoutNode): number => {
    if (item.id === selectedId) return 0;
    if (neighborSet.has(item.id)) return 1;
    if (item.node.type === 'coordinator') return 2;
    if (item.node.type === 'router') return 3;
    if (item.node.type === 'end_device') return 4;
    return 5;
  };
  const candidates = layout.nodes
    .filter((item) => !focusMode || item.id === selectedId || neighborSet.has(item.id))
    .sort((a, b) => priority(a) - priority(b) || compareNodes(a.node, b.node));

  for (const item of candidates) {
    const focused = focusMode && (item.id === selectedId || neighborSet.has(item.id));
    const text = focused ? nodeDisplayName(item.node) : shortNodeLabel(item.node, 24);
    const width = estimateTextWidth(text);
    const labelOptions = labelCandidates(item, width);
    const chosen = labelOptions.find(
      (candidate) =>
        candidate.box.left >= MIN_NODE_LABEL_PADDING &&
        candidate.box.right <= layout.width - MIN_NODE_LABEL_PADDING &&
        candidate.box.top >= MIN_NODE_LABEL_PADDING &&
        candidate.box.bottom <= layout.height - MIN_NODE_LABEL_PADDING &&
        !nodeBoxes.some((box) => boxesIntersect(candidate.box, box)) &&
        !placedBoxes.some((box) => boxesIntersect(candidate.box, box))
    );
    const forceVisible = focusMode;
    if (chosen || forceVisible) {
      const placement = chosen ?? labelOptions[0];
      placements.set(item.id, {
        id: item.id,
        text,
        x: placement.x,
        y: placement.y,
        anchor: placement.anchor,
        visible: true,
        focused,
      });
      placedBoxes.push(placement.box);
    } else {
      const fallback = labelOptions[0];
      placements.set(item.id, {
        id: item.id,
        text,
        x: fallback.x,
        y: fallback.y,
        anchor: fallback.anchor,
        visible: false,
        focused,
      });
    }
  }
  return layout.nodes.map((item) => {
    const placement = placements.get(item.id);
    if (placement) return placement;
    const radius = meshNodeRadius(item.node.type);
    return {
      id: item.id,
      text: shortNodeLabel(item.node, 24),
      x: item.x,
      y: item.y - radius - 8,
      anchor: 'middle',
      visible: false,
      focused: false,
    };
  });
}
