/** Validated Zigbee mesh network map state shared by HTTP and WebSocket (spec 137). */
export type ZigbeeMapStatus = 'idle' | 'requesting' | 'ready' | 'failed';

/** Zigbee2MQTT node types normalized by the backend; unknown stays explicit. */
export type ZigbeeNodeType = 'coordinator' | 'router' | 'end_device' | 'unknown';

/** One validated node from the mesh map. */
export interface ZigbeeMapNode {
  /** Lowercase IEEE address; matches the existing device identifier when known. */
  id: string;
  networkAddress: number;
  type: ZigbeeNodeType;
  friendlyName: string;
  model: string;
  manufacturer: string;
}

/** One validated mesh adjacency; lqi is 0-255. */
export interface ZigbeeMapLink {
  source: string;
  target: string;
  lqi: number;
}

/** Validated network map payload. */
export interface ZigbeeMap {
  nodes: ZigbeeMapNode[];
  links: ZigbeeMapLink[];
}

/** Latest in-memory map request state; map is omitted until a valid response arrives. */
export interface ZigbeeNetworkMapState {
  status: ZigbeeMapStatus;
  map?: ZigbeeMap;
  requestedAt?: string;
  updatedAt?: string;
  error?: string;
}
