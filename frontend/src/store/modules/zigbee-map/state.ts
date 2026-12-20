import type { ZigbeeNetworkMapState } from '@/types/zigbee-network-map';

/** Mesh-map request state returned by HTTP and pushed over WebSocket (spec 137). */
export interface ZigbeeMapModuleState {
  /** Latest validated server state; null before the first successful read. */
  data: ZigbeeNetworkMapState | null;
  /** True once a state payload has ever been accepted in this session. */
  loaded: boolean;
  /** Initial GET state read is in flight. */
  loading: boolean;
  /** Bounded failure from the initial GET read. */
  loadError: string | null;
  /** A refresh POST is awaiting its HTTP acknowledgement. */
  refreshPending: boolean;
  /** Bounded failure from requesting a map (HTTP rejection or network error). */
  refreshError: string | null;
  /** Invalidates replies from an older session/request. */
  generation: number;
  /** Monotonic token for the latest initial state read; stale replies are ignored. */
  loadToken: number;
  /** Monotonic token for the latest refresh mutation; stale replies are ignored. */
  refreshToken: number;
}
