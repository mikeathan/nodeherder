// Package observations defines the transport-agnostic record of a radio transmission that
// an enrolled device observed. It carries no transport details beyond the medium, so a
// Bluetooth proxy, a WiFi monitor and a USB dongle all produce comparable values.
package observations

import "time"

// Medium names the physical channel an observation arrived over. It is a closed set so
// consumers can switch exhaustively; unknown media are rejected at the trust boundary.
type Medium string

const (
	// MediumBLEAdvertisement is a Bluetooth Low Energy advertising packet.
	MediumBLEAdvertisement Medium = "ble.adv"
	// MediumWiFiProbe is reserved for a future source. Declaring it keeps the extension
	// path additive; no implementation exists yet.
	MediumWiFiProbe Medium = "wifi.probe"
)

// CapabilityWirelessObserve is declared on a device that can observe a radio medium. It is an
// abstract capability, never a provider name, so consumers stay source-agnostic.
const CapabilityWirelessObserve = "wireless.observe"

// Identity kinds reported in Identity.Kind. Consumers render labels from these values, so
// adding a kind is a presentation concern, not a new code path.
const (
	KindIBeacon       = "ibeacon"
	KindEddystone     = "eddystone"
	KindAdvertisement = "adv"
)

// Coarse device types inferred from advertisement metadata. They are advisory hints for
// presentation; the raw key and class remain authoritative.
const (
	// DeviceTypeDevice is the fallback when metadata identifies no more specific type.
	DeviceTypeDevice = "device"
	// DeviceTypeBeacon is an iBeacon or Eddystone payload.
	DeviceTypeBeacon = "beacon"
	// DeviceTypePhone covers phones, tablets and similar mobile devices.
	DeviceTypePhone = "phone"
	// DeviceTypeComputer covers laptops and desktop computers.
	DeviceTypeComputer = "computer"
	// DeviceTypeWatch is a smartwatch hint (e.g. Apple Watch connection).
	DeviceTypeWatch = "watch"
	// DeviceTypeAudio covers earbuds, headphones and speakers.
	DeviceTypeAudio = "audio"
	// DeviceTypeWearable covers heart-rate and health wearables.
	DeviceTypeWearable = "wearable"
	// DeviceTypeTracker covers tags and finder devices.
	DeviceTypeTracker = "tracker"
	// DeviceTypeSensor covers environmental and health sensor hints.
	DeviceTypeSensor = "sensor"
	// DeviceTypeAccessory covers remotes, input devices and Fast Pair accessories.
	DeviceTypeAccessory = "accessory"
)

// Identity is the stable handle a viewer groups sightings by. Key is opaque to consumers.
// Stable is false for identities derived from an address that rotates, so consumers never
// present them as arrivals.
type Identity struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`
	Vendor uint16 `json:"vendor,omitempty"`
	// VendorName is a display name resolved from the Bluetooth company identifier.
	VendorName string `json:"vendorName,omitempty"`
	// DeviceType is a coarse advisory type inferred from advertisement hints.
	DeviceType string `json:"deviceType,omitempty"`
	// ServiceUUIDs lists canonical GATT service UUIDs advertised by the device. Advisory
	// metadata for presentation only; bounded by the decoder and never raw payload bytes.
	ServiceUUIDs []string `json:"serviceUUIDs,omitempty"`
	// Appearance is the GATT appearance value advertised by the device, or zero when unknown.
	Appearance uint16 `json:"appearance,omitempty"`
	// AppleType is the first Apple Continuity message type byte, or zero when unknown.
	AppleType uint8 `json:"appleType,omitempty"`
	// Family is retired legacy metadata from spec 126 (family-scoped grouping). It is kept
	// optional in the wire model for compatibility and is always empty for new observations:
	// rotating advertisers are anonymous summaries, never grouped devices (spec 127 ADR-001).
	Family string `json:"family,omitempty"`
	Stable bool   `json:"stable"`
	Label  string `json:"label,omitempty"`
	// LabelComplete is true when Label came from a complete local-name AD rather than a
	// shortened name. It is internal merge metadata and is never serialized.
	LabelComplete bool `json:"-"`
}

// SignalSample is one coalesced signal reading with its hub receipt time. It is internal
// transport-to-recorder data and is never serialized to the browser or persisted.
type SignalSample struct {
	RSSI int
	At   time.Time
}

// Observation is one sensed transmission, normalised away from its transport.
type Observation struct {
	Source     string    `json:"source"`
	Medium     Medium    `json:"medium"`
	Identity   Identity  `json:"identity"`
	RSSI       int       `json:"rssi"`
	ObservedAt time.Time `json:"observedAt"`

	// Count is the number of coalesced packets represented by this internal record; zero or
	// one means a single observation. FirstObservedAt and Samples are only set for coalesced
	// records so evidence recording keeps exact packet counts and retained signal readings.
	Count           uint64         `json:"-"`
	FirstObservedAt time.Time      `json:"-"`
	Samples         []SignalSample `json:"-"`
}
