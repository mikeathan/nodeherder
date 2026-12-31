/** One canonical named device group; ID survives renames and Home bindings. */
export interface DeviceGroupEntry {
  id: string;
  name: string;
  /** Optional bounded presentation icon token; omitted means the Home default. */
  icon?: string;
}

/** Sanitized server failure shown by the Groups dialog. */
export interface DeviceGroupsFailure {
  code: string;
  message: string;
}

/**
 * Private revisioned allocation aggregate. `assignments` maps a device ID to at most one
 * group ID; ungrouped devices are omitted. Device state and values stay in their own stores.
 */
export interface DeviceGroupsLayout {
  version: 1;
  revision: number;
  etag: string;
  groups: DeviceGroupEntry[];
  assignments: Record<string, string>;
}
