package observations

// This file decodes Bluetooth Low Energy advertising data into an Identity. It is medium
// logic, not transport logic: any BLE source (ESPHome proxy, USB dongle) reuses it by
// supplying the raw address, address type and AD structures.
import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"sort"
	"strings"

	model "node-herder/models/observations"
)

// BLE address type values, as reported by every mainstream BLE stack (including the ESPHome
// Bluetooth proxy). A random address is further classified by the two most significant bits
// of its most significant byte; see randomAddressStable.
const (
	AddressTypePublic   uint8 = 0
	AddressTypeRandom   uint8 = 1
	AddressTypePublicID uint8 = 2
	AddressTypeRandomID uint8 = 3
)

// Bluetooth company identifiers used to recognise beacon payloads.
const (
	companyApple     uint16 = 0x004C
	serviceEddystone uint16 = 0xFEAA
)

// AD structure types (Assigned Numbers, "Common Data Types").
const (
	adFlags             uint8 = 0x01
	adCompleteLocalName uint8 = 0x09
	adShortLocalName    uint8 = 0x08
	adServiceData16     uint8 = 0x16
	adManufacturerData  uint8 = 0xFF
	adIncompleteUUID16  uint8 = 0x02
	adCompleteUUID16    uint8 = 0x03
	adIncompleteUUID32  uint8 = 0x04
	adCompleteUUID32    uint8 = 0x05
	adIncompleteUUID128 uint8 = 0x06
	adCompleteUUID128   uint8 = 0x07
	adAppearance        uint8 = 0x19
)

// companyNames maps common Bluetooth SIG company identifiers to operator-facing vendor
// names. Unknown identifiers still carry the numeric vendor field in the snapshot.
var companyNames = map[uint16]string{
	0x004C: "Apple",
	0x0006: "Microsoft",
	0x00E0: "Google",
	0x0075: "Samsung",
	0x0087: "Garmin",
	0x0059: "Nordic Semiconductor",
	0x0157: "Xiaomi",
	0x02E5: "Espressif",
}

// Apple Continuity message types used as coarse category hints. These are best-effort
// presentation labels; newer OS versions can change or add types. No identifiers or
// dynamic content from the payload are retained or exposed.
const (
	appleContinuityAirPods  uint8 = 0x07
	appleContinuityWatch    uint8 = 0x0B
	appleContinuityNearby   uint8 = 0x10
	appleContinuityHandoff  uint8 = 0x0C
	appleContinuityHotspot  uint8 = 0x0E
	appleContinuityWiFiJoin uint8 = 0x0F
)

// iBeacon frame layout: company id, then 0x02 0x15, then the proximity payload.
const (
	ibeaconType     uint8 = 0x02
	ibeaconLength   uint8 = 0x15
	ibeaconMinBytes       = 2 + 16 + 2 + 2
)

// maxFingerprintBytes bounds how much of a rotating address feeds the fingerprint, so the
// key stays short and the hash input is unambiguous.
const fingerprintHexLength = 12

// Advertisement is a decoded BLE advertising packet: the medium-level facts an identity
// resolver needs, independent of which transport delivered them.
type Advertisement struct {
	// Address is the sender address in display order, six bytes for a public or random
	// address. A nil or non-six-byte address yields no identity.
	Address net.HardwareAddr
	// AddressType follows the BLE stack enumeration above.
	AddressType uint8
	RSSI        int
	// Data holds the raw AD structures exactly as received.
	Data []byte
}

// ResolveIdentity derives an identity from an advertisement. Payload identities take
// precedence over the address because they survive address rotation; a rotating random
// address yields a Stable false fingerprint so consumers cannot mistake it for an arrival.
// The returned name is the advertised local name, empty when absent.
func ResolveIdentity(adv Advertisement) (model.Identity, string, bool) {
	if len(adv.Address) != 6 || isZeroAddress(adv.Address) {
		return model.Identity{}, "", false
	}
	name := localName(adv.Data)
	meta := parseMetadata(adv.Data)
	if identity, ok := beaconIdentity(adv.Data); ok {
		applyMetadata(&identity, meta)
		return identity, name, true
	}
	stable := addressStable(adv.AddressType, adv.Address)
	key := "addr:" + adv.Address.String()
	if !stable {
		key = "fp:" + fingerprint(adv.Address)
	}
	identity := model.Identity{Key: key, Kind: model.KindAdvertisement, Stable: stable}
	applyMetadata(&identity, meta)
	return identity, name, true
}

// adMetadata is the non-identifying, presentation-relevant summary of one advertisement's
// AD structures. It deliberately holds no raw address or dynamic payload stream.
type adMetadata struct {
	flags         uint8
	hasFlags      bool
	appearance    uint16
	hasAppearance bool
	companyID     uint16
	hasCompany    bool
	companyPrefix []byte
	appleType     uint8
	hasAppleType  bool
	serviceUUIDs  []string
	signature     string
}

// parseMetadata walks AD structures once and extracts vendor, service, appearance and the
// normalised signature used for family grouping. Malformed structures are ignored, matching
// walkAD's tolerant parsing so a stranger's packet cannot break identity resolution.
func parseMetadata(data []byte) adMetadata {
	name := localName(data)
	meta := adMetadata{serviceUUIDs: make([]string, 0, 4)}
	adTypes := make([]string, 0, 8)
	walkAD(data, func(adType uint8, payload []byte) {
		// Local names are excluded from the family signature: a device can include its
		// name in a scan response but omit it from ordinary advertisements, and that must
		// not split one device into two families.
		if adType != adCompleteLocalName && adType != adShortLocalName {
			adTypes = append(adTypes, fmt.Sprintf("%02x", adType))
		}
		switch adType {
		case adFlags:
			if len(payload) > 0 {
				meta.flags = payload[0]
				meta.hasFlags = true
			}
		case adAppearance:
			if len(payload) >= 2 {
				meta.appearance = uint16(payload[0]) | uint16(payload[1])<<8
				meta.hasAppearance = true
			}
		case adManufacturerData:
			if len(payload) >= 2 {
				meta.companyID = uint16(payload[0]) | uint16(payload[1])<<8
				meta.hasCompany = true
				body := payload[2:]
				// Keep only a two-byte prefix for coarse family/time hints. Dynamic
				// continuity payloads (sequence numbers, counters) are never stored.
				if len(body) > 2 {
					body = body[:2]
				}
				meta.companyPrefix = append([]byte(nil), body...)
				if meta.companyID == companyApple && len(payload) > 2 {
					meta.appleType = payload[2]
					meta.hasAppleType = true
				}
			}
		case adIncompleteUUID16, adCompleteUUID16:
			for offset := 0; offset+1 < len(payload); offset += 2 {
				meta.serviceUUIDs = append(meta.serviceUUIDs,
					fmt.Sprintf("%04X", uint16(payload[offset])|uint16(payload[offset+1])<<8))
			}
		case adServiceData16:
			// Service Data - 16-bit UUID (e.g. Fast Pair 0xFE2C) carries the UUID
			// before its payload; it is a service hint just like a UUID list entry.
			if len(payload) >= 2 {
				meta.serviceUUIDs = append(meta.serviceUUIDs,
					fmt.Sprintf("%04X", uint16(payload[0])|uint16(payload[1])<<8))
			}
		case adIncompleteUUID32, adCompleteUUID32:
			for offset := 0; offset+3 < len(payload); offset += 4 {
				value := uint32(payload[offset]) | uint32(payload[offset+1])<<8 |
					uint32(payload[offset+2])<<16 | uint32(payload[offset+3])<<24
				meta.serviceUUIDs = append(meta.serviceUUIDs, fmt.Sprintf("%08X", value))
			}
		case adIncompleteUUID128, adCompleteUUID128:
			for offset := 0; offset+15 < len(payload); offset += 16 {
				meta.serviceUUIDs = append(meta.serviceUUIDs,
					fmt.Sprintf("%x-%x-%x-%x-%x",
						payload[offset:offset+4], payload[offset+4:offset+6],
						payload[offset+6:offset+8], payload[offset+8:offset+10],
						payload[offset+10:offset+16]))
			}
		}
	})
	sort.Strings(meta.serviceUUIDs)
	meta.signature = metadataSignature(meta, adTypes, name)
	return meta
}

// metadataSignature builds a stable, privacy-preserving family input from the coarse
// advertisement shape: AD type order, flags, company/type prefix, service UUIDs and
// appearance. Local names are excluded so scan-response timing cannot split one device.
func metadataSignature(meta adMetadata, adTypes []string, name string) string {
	var builder strings.Builder
	builder.WriteString("types=")
	builder.WriteString(strings.Join(adTypes, ","))
	builder.WriteString("|flags=")
	if meta.hasFlags {
		fmt.Fprintf(&builder, "%02x", meta.flags)
	}
	builder.WriteString("|mfr=")
	if meta.hasCompany {
		fmt.Fprintf(&builder, "%04x:", meta.companyID)
		if meta.hasAppleType {
			// Apple Continuity payloads start with type+length; the length varies with
			// optional content, so only the message type is part of the family shape.
			fmt.Fprintf(&builder, "%02x", meta.appleType)
		} else {
			builder.WriteString(hex.EncodeToString(meta.companyPrefix))
		}
	}
	builder.WriteString("|uuid=")
	builder.WriteString(strings.Join(meta.serviceUUIDs, ","))
	builder.WriteString("|appearance=")
	if meta.hasAppearance {
		fmt.Fprintf(&builder, "%04x", meta.appearance)
	}
	// Without vendor/service/appearance metadata, a stable advertised name is the only
	// useful discriminator; otherwise unrelated generic advertisers would all share one
	// family and be classified together.
	if !meta.hasCompany && len(meta.serviceUUIDs) == 0 && !meta.hasAppearance {
		builder.WriteString("|name=")
		builder.WriteString(strings.ToLower(strings.TrimSpace(name)))
	}
	return builder.String()
}

// applyMetadata fills identity vendor/type/family fields from parsed advertisement metadata.
func applyMetadata(identity *model.Identity, meta adMetadata) {
	if identity.Vendor == 0 && meta.hasCompany {
		identity.Vendor = meta.companyID
	}
	if name, ok := companyNames[identity.Vendor]; ok {
		identity.VendorName = name
	} else if identity.Vendor != 0 {
		identity.VendorName = fmt.Sprintf("Vendor 0x%04X", identity.Vendor)
	}
	if identity.DeviceType == "" {
		identity.DeviceType = inferDeviceType(identity.Kind, meta)
	}
	if identity.Family == "" {
		if identity.Kind == model.KindIBeacon || identity.Kind == model.KindEddystone {
			identity.Family = familyToken(identity.Kind + ":" + identity.Key)
		} else {
			identity.Family = familyToken(meta.signature)
		}
	}
}

// inferDeviceType maps advertisement hints to a coarse category. Unknown values stay
// "device"; the UI renders them as an unclassified Bluetooth device rather than guessing.
func inferDeviceType(kind string, meta adMetadata) string {
	if kind == model.KindIBeacon || kind == model.KindEddystone {
		return model.DeviceTypeBeacon
	}
	if meta.hasCompany && meta.companyID == companyApple && meta.hasAppleType {
		switch meta.appleType {
		case appleContinuityAirPods:
			return model.DeviceTypeAudio
		case appleContinuityWatch:
			return model.DeviceTypeWatch
		case appleContinuityNearby, appleContinuityHandoff, appleContinuityHotspot, appleContinuityWiFiJoin:
			return model.DeviceTypePhone
		}
	}
	for _, uuid := range meta.serviceUUIDs {
		switch uuid {
		case "180D", "1809":
			return model.DeviceTypeWearable
		case "1812":
			return model.DeviceTypeAccessory
		case "181A", "181B", "181C", "181D", "1826", "1828":
			return model.DeviceTypeSensor
		case "FE2C":
			return model.DeviceTypeAccessory
		}
	}
	if meta.hasAppearance {
		switch meta.appearance {
		case 0x0040:
			return model.DeviceTypePhone
		case 0x0080:
			return model.DeviceTypeComputer
		case 0x00C0:
			return model.DeviceTypeWatch
		case 0x0280, 0x02C0:
			return model.DeviceTypeTracker
		}
	}
	return model.DeviceTypeDevice
}

// familyToken turns a signature into a short opaque token. It is not a password or
// reversible identifier; it exists only to group rotating advertisements locally.
func familyToken(signature string) string {
	if signature == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(signature))
	return hex.EncodeToString(sum[:])[:fingerprintHexLength]
}

// isZeroAddress reports whether an address is unset. Some sources report an all-zero address
// when they cannot resolve one, and treating it as an identity would merge unrelated devices.
func isZeroAddress(address net.HardwareAddr) bool {
	for _, b := range address {
		if b != 0 {
			return false
		}
	}
	return true
}

// addressStable reports whether repeated sightings of this address can be treated as the
// same device. Public addresses are globally unique; random addresses are only stable when
// they use the static subtype (top two bits 0b11).
func addressStable(addressType uint8, address net.HardwareAddr) bool {
	switch addressType {
	case AddressTypePublic, AddressTypePublicID:
		return true
	case AddressTypeRandom, AddressTypeRandomID:
		return randomAddressStable(address)
	default:
		// An unknown address type cannot be trusted as stable; treat it as rotating so
		// consumers never count it as an arrival.
		return false
	}
}

// randomAddressStable classifies a random address by its most significant bits: 0b11 is a
// static address that persists across power cycles, 0b01 is a resolvable private address
// and 0b00 a non-resolvable private address, both of which rotate.
func randomAddressStable(address net.HardwareAddr) bool {
	return address[0]&0xC0 == 0xC0
}

// fingerprint is the short stable key for one rotating address. It changes when the address
// rotates, which is intended: the new address is a new ephemeral identity.
func fingerprint(address net.HardwareAddr) string {
	sum := sha256.Sum256(address[:min(len(address), 6)])
	return hex.EncodeToString(sum[:])[:fingerprintHexLength]
}

// fingerprintFamily groups rotating addresses that belong to the same device family.
//
// A phone advertising a rotating address becomes a new identity every few minutes, so classifying
// each one separately would produce dozens of rows that each look transient. The family is the
// vendor plus the advertised label, which survives rotation for devices that keep a stable name —
// the common case for a phone advertising as its owner's name. A device that rotates both address
// and label falls back to the vendor alone: coarser, but still better than calling every rotation a
// new arrival.
//
// Deliberately not the address: grouping by address would reproduce the identity, not group it.
// Deliberately not derived from a stored field either, because a family is a property of what was
// observed rather than something the store should recompute.
func fingerprintFamily(identity model.Identity) string {
	if identity.Family != "" {
		return identity.Family
	}
	if identity.Label == "" {
		return fmt.Sprintf("%04x", identity.Vendor)
	}
	return fmt.Sprintf("%04x:%s", identity.Vendor, identity.Label)
}

// summaryKeyFor is the stable key used for evidence storage and family-level decisions.
// Rotating addresses share one family key so their evidence and triage survive rotation;
// stable identities keep their own key so existing history and decisions remain valid.
func summaryKeyFor(identity model.Identity) string {
	if !identity.Stable && identity.Family != "" {
		return "fam:" + identity.Family
	}
	return identity.Key
}

// beaconIdentity recognises beacon payloads that carry their own identity, which survives
// address rotation.
func beaconIdentity(data []byte) (model.Identity, bool) {
	var found model.Identity
	ok := false
	walkAD(data, func(adType uint8, payload []byte) {
		if ok {
			return
		}
		switch adType {
		case adManufacturerData:
			if identity, matched := ibeaconIdentity(payload); matched {
				found, ok = identity, true
			}
		case adServiceData16:
			if identity, matched := eddystoneIdentity(payload); matched {
				found, ok = identity, true
			}
		}
	})
	return found, ok
}

// ibeaconIdentity parses Apple iBeacon manufacturer data, whose first two bytes are the
// little-endian company identifier. The UUID, major and minor survive address rotation.
func ibeaconIdentity(payload []byte) (model.Identity, bool) {
	if len(payload) < 2 || uint16(payload[0])|uint16(payload[1])<<8 != companyApple {
		return model.Identity{}, false
	}
	body := payload[2:]
	if len(body) < ibeaconMinBytes || body[0] != ibeaconType || body[1] != ibeaconLength {
		return model.Identity{}, false
	}
	uuid := formatUUID(body[2:18])
	major := uint16(body[18])<<8 | uint16(body[19])
	minor := uint16(body[20])<<8 | uint16(body[21])
	return model.Identity{
		Key:    fmt.Sprintf("%s:%s:%d:%d", model.KindIBeacon, uuid, major, minor),
		Kind:   model.KindIBeacon,
		Vendor: companyApple,
		Stable: true,
	}, true
}

// eddystoneIdentity parses Eddystone service data. Only the UID frame carries a stable
// namespace and instance; URL, TLM and EID frames are ignored so they fall back to the
// address.
func eddystoneIdentity(payload []byte) (model.Identity, bool) {
	// A UID frame is the frame type, calibrated power, 10-byte namespace and 6-byte
	// instance.
	const uidFrame, uidLength = 0x00, 18
	if len(payload) < 2 || uint16(payload[0])|uint16(payload[1])<<8 != serviceEddystone {
		return model.Identity{}, false
	}
	body := payload[2:]
	if len(body) < uidLength || body[0] != uidFrame {
		return model.Identity{}, false
	}
	// Byte 1 is the calibrated transmit power; namespace and instance follow it.
	namespace := hex.EncodeToString(body[2:12])
	instance := hex.EncodeToString(body[12:18])
	return model.Identity{
		Key:    fmt.Sprintf("%s:%s:%s", model.KindEddystone, namespace, instance),
		Kind:   model.KindEddystone,
		Stable: true,
	}, true
}

// formatUUID renders a 16-byte value in canonical 8-4-4-4-12 lowercase form.
func formatUUID(value []byte) string {
	if len(value) != 16 {
		return ""
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x", value[0:4], value[4:6], value[6:8], value[8:10], value[10:16])
}

// localName returns the advertised local name, preferring the complete name over a
// shortened one. An empty result means the packet carried no name.
func localName(data []byte) string {
	var complete, short string
	walkAD(data, func(adType uint8, payload []byte) {
		if len(payload) == 0 {
			return
		}
		switch adType {
		case adCompleteLocalName:
			if complete == "" {
				complete = string(payload)
			}
		case adShortLocalName:
			if short == "" {
				short = string(payload)
			}
		}
	})
	if complete != "" {
		return complete
	}
	return short
}

// walkAD iterates BLE AD structures. It stops at the first malformed length so a truncated
// or hostile packet can never panic a caller or be read past its end.
func walkAD(data []byte, visit func(adType uint8, payload []byte)) {
	for offset := 0; offset < len(data); {
		length := int(data[offset])
		if length == 0 || offset+1+length > len(data) {
			return
		}
		if length > 1 {
			visit(data[offset+1], data[offset+2:offset+1+length])
		}
		offset += 1 + length
	}
}
