package observations

// This file decodes Bluetooth Low Energy advertising data into an Identity. It is medium
// logic, not transport logic: any BLE source (ESPHome proxy, USB dongle) reuses it by
// supplying the raw address, address type and AD structures.
import (
	"bytes"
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
	adTxPowerLevel      uint8 = 0x0A
	adServiceData16     uint8 = 0x16
	adServiceData32     uint8 = 0x20
	adServiceData128    uint8 = 0x21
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
	0x0006: "Microsoft",
	0x004C: "Apple",
	0x0059: "Nordic Semiconductor",
	0x0075: "Samsung Electronics",
	0x0087: "Garmin",
	0x00E0: "Google",
	0x012D: "Sony",
	0x0157: "Xiaomi",
	0x02E5: "Espressif",
	0x05A7: "Sonos",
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
	ibeaconType                  uint8 = 0x02
	ibeaconLength                uint8 = 0x15
	ibeaconMinBytes                    = 2 + 16 + 2 + 2
	ibeaconMeasuredPowerMinBytes       = ibeaconMinBytes + 1
)

// eddystoneUIDMinBytes is the UID frame length after the 16-bit service UUID:
// frame type, calibrated TX power, 10-byte namespace and 6-byte instance.
const eddystoneUIDMinBytes = 18

// EddystoneTxPowerAtZeroMeterOffsetDB converts Eddystone's calibrated TX power (reported
// at 0 m) to an approximate 1 m reference: P1m = P0 + this offset. This is the documented
// ESPresense convention (-41 dB), not a universal physical constant.
const EddystoneTxPowerAtZeroMeterOffsetDB = -41.0

// EddystoneTxPowerAtOneMetre converts a calibrated Eddystone TX power at 0 m to a 1 m
// reference in dBm.
func EddystoneTxPowerAtOneMetre(powerAtZeroMetres int) float64 {
	return float64(powerAtZeroMetres) + EddystoneTxPowerAtZeroMeterOffsetDB
}

// manufacturerRecord is one manufacturer-specific AD structure's extracted metadata.
// It retains no raw payload bytes; only the primary company/type hint needed by the
// legacy family signature is copied into adMetadata.companyPrefix.
type manufacturerRecord struct {
	companyID              uint16
	appleType              uint8
	hasAppleType           bool
	hasBeaconPower         bool
	beaconMeasuredPowerDBm int
}

// adMetadata is the non-identifying, presentation-relevant summary of one advertisement's
// AD structures. It deliberately holds no raw address or dynamic payload stream; the
// two-byte primary company prefix is a coarse legacy family hint, never a full payload.
type adMetadata struct {
	flags             uint8
	hasFlags          bool
	appearance        uint16
	hasAppearance     bool
	companyID         uint16
	hasCompany        bool
	companyPrefix     []byte
	appleType         uint8
	hasAppleType      bool
	serviceUUIDs      []string
	manufacturers     []manufacturerRecord
	txPowerDBm        int
	hasTxPower        bool
	ibeaconPowerDBm   int
	hasIBeaconPower   bool
	eddystonePowerDBm int
	hasEddystonePower bool
	localName         string
	nameComplete      bool
	signature         string
}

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
// The returned name is the sanitized advertised local name (bounded display text), empty
// when absent. AD structures are walked once; raw payload bytes are never returned.
func ResolveIdentity(adv Advertisement) (model.Identity, string, bool) {
	if len(adv.Address) != 6 || isZeroAddress(adv.Address) {
		return model.Identity{}, "", false
	}
	meta := parseMetadata(adv.Data)
	if identity, ok := beaconIdentity(adv.Data); ok {
		identity.LabelComplete = meta.nameComplete
		applyMetadata(&identity, meta)
		return identity, meta.localName, true
	}
	stable := addressStable(adv.AddressType, adv.Address)
	key := "addr:" + adv.Address.String()
	if !stable {
		key = "fp:" + fingerprint(adv.Address)
	}
	identity := model.Identity{
		Key: key, Kind: model.KindAdvertisement, Stable: stable, LabelComplete: meta.nameComplete,
	}
	applyMetadata(&identity, meta)
	return identity, meta.localName, true
}

// parseMetadata walks AD structures once and extracts vendor, service, appearance and the
// normalised signature used for family grouping. Malformed structures are ignored, matching
// walkAD's tolerant parsing so a stranger's packet cannot break identity resolution.
func parseMetadata(data []byte) adMetadata {
	name, complete := localNameQuality(data)
	meta := adMetadata{serviceUUIDs: make([]string, 0, 4), localName: name, nameComplete: complete}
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
		case adTxPowerLevel:
			if len(payload) >= 1 {
				meta.txPowerDBm = signedByte(payload[0])
				meta.hasTxPower = true
			}
		case adManufacturerData:
			if len(payload) >= 2 {
				companyID := uint16(payload[0]) | uint16(payload[1])<<8
				body := payload[2:]
				record := manufacturerRecord{companyID: companyID}
				if companyID == companyApple && len(payload) > 2 {
					record.appleType = payload[2]
					record.hasAppleType = true
				}
				if companyID == companyApple && len(body) >= int(ibeaconMeasuredPowerMinBytes) &&
					body[0] == ibeaconType && body[1] == ibeaconLength {
					record.hasBeaconPower = true
					record.beaconMeasuredPowerDBm = signedByte(body[22])
					meta.ibeaconPowerDBm = record.beaconMeasuredPowerDBm
					meta.hasIBeaconPower = true
				}
				meta.manufacturers = append(meta.manufacturers, record)
				// Keep the first Apple Continuity type even when another company's
				// manufacturer record precedes it in the packet.
				if record.hasAppleType && !meta.hasAppleType {
					meta.appleType = record.appleType
					meta.hasAppleType = true
				}
				// Preserve the first manufacturer as the display/family hint while keeping
				// every record above for extraction correctness. The two-byte prefix feeds
				// the legacy family signature only; no full payload is retained.
				if !meta.hasCompany {
					prefix := body
					if len(prefix) > 2 {
						prefix = prefix[:2]
					}
					meta.companyID = companyID
					meta.hasCompany = true
					meta.companyPrefix = append([]byte(nil), prefix...)
				}
			}
		case adIncompleteUUID16, adCompleteUUID16:
			for offset := 0; offset+1 < len(payload); offset += 2 {
				meta.serviceUUIDs = append(meta.serviceUUIDs, formatUUID16(payload[offset:]))
			}
		case adServiceData16:
			// Service Data - 16-bit UUID (e.g. Fast Pair 0xFE2C or Eddystone 0xFEAA)
			// carries the UUID before its payload; it is a service hint like a UUID list.
			if len(payload) >= 2 {
				uuid := formatUUID16(payload[:2])
				meta.serviceUUIDs = append(meta.serviceUUIDs, uuid)
				if uuid == "FEAA" {
					parseEddystoneTxPower(&meta, payload[2:])
				}
			}
		case adServiceData32:
			if len(payload) >= 4 {
				meta.serviceUUIDs = append(meta.serviceUUIDs, formatUUID32(payload[:4]))
			}
		case adServiceData128:
			if len(payload) >= 16 {
				meta.serviceUUIDs = append(meta.serviceUUIDs, formatUUID128LE(payload[:16]))
			}
		case adIncompleteUUID32, adCompleteUUID32:
			for offset := 0; offset+3 < len(payload); offset += 4 {
				meta.serviceUUIDs = append(meta.serviceUUIDs, formatUUID32(payload[offset:]))
			}
		case adIncompleteUUID128, adCompleteUUID128:
			for offset := 0; offset+15 < len(payload); offset += 16 {
				meta.serviceUUIDs = append(meta.serviceUUIDs, formatUUID128LE(payload[offset:]))
			}
		}
	})
	sort.Strings(meta.serviceUUIDs)
	meta.serviceUUIDs = dedupeStrings(meta.serviceUUIDs)
	meta.signature = metadataSignature(meta, adTypes, name)
	return meta
}

// formatUUID16 formats a little-endian 16-bit service UUID.
func formatUUID16(value []byte) string {
	return fmt.Sprintf("%04X", uint16(value[0])|uint16(value[1])<<8)
}

// formatUUID32 formats a little-endian 32-bit service UUID.
func formatUUID32(value []byte) string {
	assembled := uint32(value[0]) | uint32(value[1])<<8 |
		uint32(value[2])<<16 | uint32(value[3])<<24
	return fmt.Sprintf("%08X", assembled)
}

// formatUUID128LE formats a little-endian 128-bit service UUID in canonical text order.
func formatUUID128LE(value []byte) string {
	if len(value) != 16 {
		return ""
	}
	reversed := make([]byte, 16)
	for index := range value {
		reversed[15-index] = value[index]
	}
	return formatUUID(reversed)
}

// parseEddystoneTxPower extracts the UID frame's calibrated TX power (dBm at 0 m).
// Other Eddystone frames are left as non-identifying service hints.
func parseEddystoneTxPower(meta *adMetadata, body []byte) {
	if len(body) < eddystoneUIDMinBytes || body[0] != 0x00 {
		return
	}
	meta.eddystonePowerDBm = signedByte(body[1])
	meta.hasEddystonePower = true
}

// signedByte decodes a one-byte two's-complement field (BLE TX power) as an int.
func signedByte(value byte) int {
	if value&0x80 != 0 {
		return int(value) - 256
	}
	return int(value)
}

// dedupeStrings removes adjacent duplicates from a sorted slice in place.
func dedupeStrings(values []string) []string {
	if len(values) < 2 {
		return values
	}
	write := 1
	for read := 1; read < len(values); read++ {
		if values[read] != values[write-1] {
			values[write] = values[read]
			write++
		}
	}
	return values[:write]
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
	if len(identity.ServiceUUIDs) == 0 && len(meta.serviceUUIDs) > 0 {
		serviceUUIDs := meta.serviceUUIDs
		if len(serviceUUIDs) > maxServiceUUIDs {
			serviceUUIDs = serviceUUIDs[:maxServiceUUIDs]
		}
		identity.ServiceUUIDs = append([]string(nil), serviceUUIDs...)
	}
	if identity.Appearance == 0 && meta.hasAppearance {
		identity.Appearance = meta.appearance
	}
	if identity.AppleType == 0 && meta.hasAppleType {
		identity.AppleType = meta.appleType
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
	name, _ := localNameQuality(data)
	return name
}

// localNameQuality returns the preferred advertised name and whether it came from a
// complete-name AD; callers use completeness to upgrade short names on later split frames.
func localNameQuality(data []byte) (string, bool) {
	var complete, short string
	walkAD(data, func(adType uint8, payload []byte) {
		if len(payload) == 0 {
			return
		}
		switch adType {
		case adCompleteLocalName:
			if complete == "" {
				complete = cleanLocalName(payload)
			}
		case adShortLocalName:
			if short == "" {
				short = cleanLocalName(payload)
			}
		}
	})
	if complete != "" {
		return complete, true
	}
	return short, false
}

// cleanLocalName converts a raw advertised-name field into bounded display text:
// it stops at an embedded NUL, drops invalid/control runes and trims surrounding space.
func cleanLocalName(payload []byte) string {
	if nul := bytes.IndexByte(payload, 0); nul >= 0 {
		payload = payload[:nul]
	}
	valid := strings.ToValidUTF8(string(payload), "")
	cleaned := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, valid)
	return strings.TrimSpace(cleaned)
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
