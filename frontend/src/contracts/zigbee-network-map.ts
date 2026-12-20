import type {
  ZigbeeMap,
  ZigbeeMapLink,
  ZigbeeMapNode,
  ZigbeeMapStatus,
  ZigbeeNetworkMapState,
  ZigbeeNodeType,
} from '@/types/zigbee-network-map';

const STATUSES: readonly ZigbeeMapStatus[] = ['idle', 'requesting', 'ready', 'failed'];
const NODE_TYPES: readonly ZigbeeNodeType[] = ['coordinator', 'router', 'end_device', 'unknown'];
const MAX_NODES = 500;
const MAX_LINKS = 5_000;
const MAX_TEXT = 128;
const MAX_ERROR = 64;
const ADDRESS_PATTERN = /^0x[0-9a-f]{1,16}$/;
const ERROR_PATTERN = /^[a-z0-9_]{1,64}$/;
const CONTROL_PATTERN = /[\u0000-\u001f\u007f]/;

function record(value: unknown): Record<string, unknown> | null {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

function oneOf<T extends string>(value: unknown, allowed: readonly T[]): T | null {
  return typeof value === 'string' && (allowed as readonly string[]).includes(value) ? (value as T) : null;
}

function boundedText(value: unknown): string | null {
  return (
    typeof value === 'string' &&
    Array.from(value).length <= MAX_TEXT &&
    !CONTROL_PATTERN.test(value)
      ? value
      : null
  );
}

function timestamp(value: unknown): string | null {
  return typeof value === 'string' && value.length > 0 && Number.isFinite(Date.parse(value)) ? value : null;
}

function normalizeAddress(value: unknown): string | null {
  if (typeof value !== 'string') return null;
  const lower = value.trim().toLowerCase();
  return ADDRESS_PATTERN.test(lower) ? lower : null;
}

function integerInRange(value: unknown, min: number, max: number): number | null {
  return typeof value === 'number' && Number.isInteger(value) && value >= min && value <= max ? value : null;
}

function parseNode(value: unknown): ZigbeeMapNode | null {
  const source = record(value);
  if (!source) return null;
  const id = normalizeAddress(source.id);
  const networkAddress = integerInRange(source.networkAddress, 0, 65535);
  const type = oneOf(source.type, NODE_TYPES);
  const friendlyName = boundedText(source.friendlyName);
  const model = boundedText(source.model);
  const manufacturer = boundedText(source.manufacturer);
  if (!id || networkAddress === null || !type || friendlyName === null || model === null || manufacturer === null) {
    return null;
  }
  return { id, networkAddress, type, friendlyName, model, manufacturer };
}

function parseLink(value: unknown, nodes: ReadonlySet<string>): ZigbeeMapLink | null {
  const source = record(value);
  if (!source) return null;
  const from = normalizeAddress(source.source);
  const to = normalizeAddress(source.target);
  const lqi = integerInRange(source.lqi, 0, 255);
  if (!from || !to || from === to || lqi === null || !nodes.has(from) || !nodes.has(to)) return null;
  return { source: from, target: to, lqi };
}

function parseMap(value: unknown): ZigbeeMap | null {
  const source = record(value);
  if (!source || !Array.isArray(source.nodes) || !Array.isArray(source.links)) return null;
  if (!source.nodes.length || source.nodes.length > MAX_NODES || source.links.length > MAX_LINKS) return null;
  const nodes: ZigbeeMapNode[] = [];
  const ids = new Set<string>();
  for (const raw of source.nodes) {
    const node = parseNode(raw);
    if (!node || ids.has(node.id)) return null;
    ids.add(node.id);
    nodes.push(node);
  }
  const links: ZigbeeMapLink[] = [];
  for (const raw of source.links) {
    const link = parseLink(raw, ids);
    if (!link) return null;
    links.push(link);
  }
  return { nodes, links };
}

/**
 * Validates an untrusted map state payload from HTTP or WebSocket ingress.
 * Returns null rather than a partial state; unknown extra fields are ignored.
 */
export function parseZigbeeNetworkMapState(value: unknown): ZigbeeNetworkMapState | null {
  const source = record(value);
  if (!source) return null;
  const status = oneOf(source.status, STATUSES);
  if (!status) return null;
  const parsed: ZigbeeNetworkMapState = { status };
  if (source.map !== undefined) {
    const map = parseMap(source.map);
    if (!map) return null;
    parsed.map = map;
  }
  if (source.requestedAt !== undefined) {
    const requestedAt = timestamp(source.requestedAt);
    if (!requestedAt) return null;
    parsed.requestedAt = requestedAt;
  }
  if (source.updatedAt !== undefined) {
    const updatedAt = timestamp(source.updatedAt);
    if (!updatedAt) return null;
    parsed.updatedAt = updatedAt;
  }
  if (source.error !== undefined) {
    if (typeof source.error !== 'string' || !ERROR_PATTERN.test(source.error) || source.error.length > MAX_ERROR) {
      return null;
    }
    parsed.error = source.error;
  }
  // A ready state always carries the accepted map; anything else would be a
  // misleading success with no topology.
  if (parsed.status === 'ready' && !parsed.map) return null;
  return parsed;
}
