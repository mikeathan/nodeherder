import { KeyValuePair, Nullable } from './types.type';
import { ExposeAccessModes, ExposeCategories, ExposeTypes, DeviceAvailabilityTypes } from './device.type';

export type DeviceMap = KeyValuePair<Device>;
export type Devices = Array<Device>;
export type ExposeAttributes = Nullable<KeyValuePair<any>>;
export type DeviceProperties = KeyValuePair<any>;
export type ExposeValues = Nullable<KeyValuePair<any>>;

export type DeviceFilter = (device: Device, expose: Expose) => boolean;

export type Device = {
  id: string;
  provider?: string;
  friendly_name: string;
  description: string;
  connection_type: string;
  power_source: string;
  last_seen: string;

  availability: DeviceAvailabilityTypes;
  exposes: KeyValuePair<Expose>;
  properties: KeyValuePair<any>;
  /**
   * Abstract capabilities this device declares, e.g. "wireless.observe". Consumers gate
   * features on this field rather than on `provider`, so a new source kind needs no UI change.
   * Absent means "capability not declared", never "definitely cannot".
   */
  capabilities?: string[];
  /** Last-known Zigbee firmware/OTA state (spec 156); absent means unknown. */
  firmware?: FirmwareSummary;
};

export type FirmwareState = 'idle' | 'available' | 'scheduled' | 'updating' | 'unknown';
export type FirmwareCheckStatus = 'idle' | 'checking' | 'failed';
export type FirmwareCheckError = 'timeout' | 'device_error' | 'invalid_response';

/** Last completed check outcome or transient checking marker (spec 156). */
export type FirmwareCheck = {
  status: FirmwareCheckStatus;
  checkedAt?: string;
  updateAvailable?: boolean;
  downgrade?: boolean;
  source?: string;
  releaseNotes?: string;
  error?: FirmwareCheckError;
};

export type FirmwareUpdateRequestState = 'requesting' | 'aborting' | 'failed';
export type FirmwareUpdateAction = 'update' | 'abort';

/** Transient install/abort request overlay broadcast with device updates (spec 157). */
export type FirmwareUpdateRequest = {
  state: FirmwareUpdateRequestState;
  action?: FirmwareUpdateAction;
  error?: FirmwareCheckError;
};

/** Persisted display-only firmware summary; absent optional fields mean unknown. */
export type FirmwareSummary = {
  version: number;
  otaSupported: boolean;
  manufacturer?: string;
  model?: string;
  state: FirmwareState;
  installedVersion?: string;
  latestVersion?: string;
  progress?: number;
  remainingSeconds?: number;
  reportReceivedAt?: string;
  check?: FirmwareCheck;
  /** Transient broadcast-only overlay; never persisted. */
  updateRequest?: FirmwareUpdateRequest;
};

export type ExposeType = keyof ExposeTypes;
export type ExposeCategory = keyof ExposeCategories;

export type Expose = {
  name: string;
  description: string;
  unit: string;
  data: any | null;
  type: ExposeType;
  category: ExposeCategory;
  access_mode: ExposeAccessModes;
  attributes: ExposeAttributes;
  values: ExposeValues;
};

export type DeviceUpdate = {
  id: string;
  last_seen: string;
  availability: ?DeviceAvailabilityTypes;
  data: KeyValuePair<any>;
  /** Optional firmware summary change (spec 156); absent means unchanged. */
  firmware?: FirmwareSummary;
};


