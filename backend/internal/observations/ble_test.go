package observations

import (
	"encoding/hex"
	"net"
	"testing"

	model "node-herder/models/observations"
)

// buildAD assembles BLE AD structures for a test packet.
func buildAD(structures ...[2][]byte) []byte {
	var out []byte
	for _, s := range structures {
		payload := s[1]
		out = append(out, byte(len(payload)+1), s[0][0])
		out = append(out, payload...)
	}
	return out
}

func mustAddress(t *testing.T, value string) net.HardwareAddr {
	t.Helper()
	address, err := net.ParseMAC(value)
	if err != nil {
		t.Fatalf("parse address %q: %v", value, err)
	}
	return address
}

// ibeaconData builds an Apple iBeacon payload with the given UUID, major and minor.
func ibeaconData(t *testing.T, uuid string, major, minor uint16) []byte {
	t.Helper()
	raw, err := hex.DecodeString(removeUUIDDashes(uuid))
	if err != nil || len(raw) != 16 {
		t.Fatalf("bad uuid %q", uuid)
	}
	body := append([]byte{ibeaconType, ibeaconLength}, raw...)
	body = append(body, byte(major>>8), byte(major), byte(minor>>8), byte(minor))
	// Company identifier is little-endian.
	payload := append([]byte{byte(companyApple), byte(companyApple >> 8)}, body...)
	return buildAD([2][]byte{{adManufacturerData}, payload})
}

func removeUUIDDashes(value string) string {
	out := make([]byte, 0, len(value))
	for i := 0; i < len(value); i++ {
		if value[i] != '-' {
			out = append(out, value[i])
		}
	}
	return string(out)
}

func TestResolveIdentityPrefersBeaconPayload(t *testing.T) {
	const uuid = "2f234454-cf6d-4a0f-adf2-f4911ba9ffa6"
	identity, _, ok := ResolveIdentity(Advertisement{
		// A rotating address must not override a payload identity.
		Address:     mustAddress(t, "4d:aa:bb:cc:dd:ee"),
		AddressType: AddressTypeRandom,
		Data:        ibeaconData(t, uuid, 1, 2),
	})
	if !ok {
		t.Fatal("ibeacon packet produced no identity")
	}
	want := model.KindIBeacon + ":" + uuid + ":1:2"
	if identity.Key != want {
		t.Fatalf("key = %q, want %q", identity.Key, want)
	}
	if identity.Kind != model.KindIBeacon || identity.Vendor != companyApple {
		t.Fatalf("kind/vendor = %q/%#x", identity.Kind, identity.Vendor)
	}
	if !identity.Stable {
		t.Fatal("ibeacon identity must be stable")
	}
}

func TestResolveIdentityClassifiesAddressType(t *testing.T) {
	for _, test := range []struct {
		name        string
		address     string
		addressType uint8
		wantStable  bool
	}{
		{"public", "aa:bb:cc:dd:ee:01", AddressTypePublic, true},
		{"public identity", "aa:bb:cc:dd:ee:02", AddressTypePublicID, true},
		{"static random", "c0:bb:cc:dd:ee:03", AddressTypeRandom, true},
		{"resolvable private", "40:bb:cc:dd:ee:04", AddressTypeRandom, false},
		{"non-resolvable private", "00:bb:cc:dd:ee:05", AddressTypeRandom, false},
		{"unknown type", "aa:bb:cc:dd:ee:06", 9, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			identity, _, ok := ResolveIdentity(Advertisement{
				Address:     mustAddress(t, test.address),
				AddressType: test.addressType,
			})
			if !ok {
				t.Fatal("packet produced no identity")
			}
			if identity.Stable != test.wantStable {
				t.Fatalf("stable = %v, want %v", identity.Stable, test.wantStable)
			}
			wantPrefix := "fp:"
			if test.wantStable {
				wantPrefix = "addr:"
			}
			if len(identity.Key) < len(wantPrefix) || identity.Key[:len(wantPrefix)] != wantPrefix {
				t.Fatalf("key = %q, want prefix %q", identity.Key, wantPrefix)
			}
		})
	}
}

func TestResolveIdentityRejectsUnusableAddress(t *testing.T) {
	short := mustAddress(t, "aa:bb:cc:dd:ee:ff")[:5]
	for _, address := range []net.HardwareAddr{nil, {}, short} {
		if _, _, ok := ResolveIdentity(Advertisement{Address: address, AddressType: AddressTypePublic}); ok {
			t.Fatalf("address %v produced an identity", address)
		}
	}
}

func TestResolveIdentityFingerprintIsStablePerAddress(t *testing.T) {
	first, _, _ := ResolveIdentity(Advertisement{Address: mustAddress(t, "40:11:22:33:44:55"), AddressType: AddressTypeRandom})
	repeat, _, _ := ResolveIdentity(Advertisement{Address: mustAddress(t, "40:11:22:33:44:55"), AddressType: AddressTypeRandom})
	rotated, _, _ := ResolveIdentity(Advertisement{Address: mustAddress(t, "40:11:22:33:44:56"), AddressType: AddressTypeRandom})
	if first.Key != repeat.Key {
		t.Fatalf("same address produced %q and %q", first.Key, repeat.Key)
	}
	if first.Key == rotated.Key {
		t.Fatal("rotated address reused the previous key")
	}
	if len(first.Key) != len("fp:")+fingerprintHexLength {
		t.Fatalf("fingerprint key %q is not short and fixed width", first.Key)
	}
}

func TestResolveIdentityReadsLocalNames(t *testing.T) {
	for _, test := range []struct {
		name string
		data []byte
		want string
	}{
		{
			name: "complete name",
			data: buildAD([2][]byte{{adCompleteLocalName}, []byte("Test Area 2 tag")}),
			want: "Test Area 2 tag",
		},
		{
			name: "short name when complete absent",
			data: buildAD([2][]byte{{adShortLocalName}, []byte("Kit")}),
			want: "Kit",
		},
		{
			name: "complete preferred over short",
			data: buildAD(
				[2][]byte{{adShortLocalName}, []byte("Kit")},
				[2][]byte{{adCompleteLocalName}, []byte("Test Area 2 tag")},
			),
			want: "Test Area 2 tag",
		},
		{name: "absent", data: buildAD([2][]byte{{adFlags}, []byte{0x06}}), want: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, name, ok := ResolveIdentity(Advertisement{
				Address:     mustAddress(t, "aa:bb:cc:dd:ee:07"),
				AddressType: AddressTypePublic,
				Data:        test.data,
			})
			if !ok || name != test.want {
				t.Fatalf("name = %q (ok=%v), want %q", name, ok, test.want)
			}
		})
	}
}

func TestResolveIdentityIgnoresMalformedData(t *testing.T) {
	for _, data := range [][]byte{
		{0x00},
		{0x05, adManufacturerData},
		{0x03, adManufacturerData, 0x4C},
		{0xFF, adManufacturerData},
		{0x02, adManufacturerData, 0x4C},
	} {
		identity, _, ok := ResolveIdentity(Advertisement{
			Address:     mustAddress(t, "aa:bb:cc:dd:ee:08"),
			AddressType: AddressTypePublic,
			Data:        data,
		})
		if !ok {
			t.Fatalf("data %v produced no identity", data)
		}
		if identity.Kind != model.KindAdvertisement || !identity.Stable {
			t.Fatalf("data %v produced %q stable=%v", data, identity.Kind, identity.Stable)
		}
	}
}

func TestResolveIdentityNamesKnownCompanyIdentifiers(t *testing.T) {
	// Screenshot-observed company identifiers should resolve to familiar vendor labels rather than
	// raw hex in the filter/detail UI. Unknown identifiers keep the explicit hex fallback.
	for _, test := range []struct {
		company uint16
		want    string
	}{
		{0x0006, "Microsoft"},
		{0x004C, "Apple"},
		{0x0075, "Samsung Electronics"},
		{0x00E0, "Google"},
		{0x012D, "Sony"},
		{0x05A7, "Sonos"},
		{0x8803, "Vendor 0x8803"},
	} {
		payload := []byte{byte(test.company), byte(test.company >> 8), 0x01, 0x02}
		identity, _, ok := ResolveIdentity(Advertisement{
			Address:     mustAddress(t, "aa:bb:cc:dd:ee:40"),
			AddressType: AddressTypePublic,
			Data:        buildAD([2][]byte{{adManufacturerData}, payload}),
		})
		if !ok || identity.VendorName != test.want {
			t.Fatalf("company %#04x vendorName = %q (ok=%v), want %q", test.company, identity.VendorName, ok, test.want)
		}
	}
}

func TestResolveIdentityParsesMetadataWithoutFamilies(t *testing.T) {
	appleNearby := func(name string) []byte {
		// Apple company ID + Continuity type 0x10 (Nearby Info), length 2, minimal payload.
		payload := []byte{byte(companyApple), byte(companyApple >> 8), appleContinuityNearby, 0x02, 0x11, 0x22}
		manufacturer := [2][]byte{{adManufacturerData}, payload}
		if name != "" {
			return buildAD(manufacturer, [2][]byte{{adCompleteLocalName}, []byte(name)})
		}
		return buildAD(manufacturer)
	}

	first, _, ok := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "40:11:22:33:44:01"), AddressType: AddressTypeRandom, Data: appleNearby(""),
	})
	if !ok {
		t.Fatal("apple advertisement produced no identity")
	}
	if first.Vendor != companyApple || first.VendorName != "Apple" {
		t.Fatalf("vendor = %#x/%q, want Apple", first.Vendor, first.VendorName)
	}
	if first.DeviceType != model.DeviceTypePhone {
		t.Fatalf("deviceType = %q, want phone hint", first.DeviceType)
	}
	if first.AppleType != appleContinuityNearby {
		t.Fatalf("appleType = %#x, want %#x", first.AppleType, appleContinuityNearby)
	}
	if first.Stable || first.Key[:3] != "fp:" {
		t.Fatalf("rotating identity key/stable = %q/%v, want fp: key and stable=false", first.Key, first.Stable)
	}
	if first.Family != "" {
		t.Fatalf("Family = %q, want empty: rotating advertisers are never grouped", first.Family)
	}

	// A later packet for the same address never turns into a family grouping for another rotation.
	named, namedLabel, _ := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "40:11:22:33:44:02"), AddressType: AddressTypeRandom, Data: appleNearby("Maya's iPhone"),
	})
	if namedLabel != "Maya's iPhone" {
		t.Fatalf("label = %q, want advertised local name", namedLabel)
	}
	if named.Family != "" {
		t.Fatalf("Family = %q, want empty", named.Family)
	}

	watchPayload := []byte{byte(companyApple), byte(companyApple >> 8), appleContinuityWatch, 0x02, 0x33, 0x44}
	watch, _, _ := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "40:11:22:33:44:03"), AddressType: AddressTypeRandom,
		Data: buildAD([2][]byte{{adManufacturerData}, watchPayload}),
	})
	if watch.DeviceType != model.DeviceTypeWatch {
		t.Fatalf("watch deviceType = %q, want watch", watch.DeviceType)
	}
	if watch.Family != first.Family {
		t.Fatalf("Family = %q, want both empty", watch.Family)
	}
}

func TestResolveIdentityParsesServiceUUIDAndAppearanceHints(t *testing.T) {
	// Fast Pair service data carries the service UUID (0xFE2C) little-endian before its
	// payload, as real Fast Pair advertisements do.
	data := buildAD(
		[2][]byte{{adServiceData16}, []byte{0x2C, 0xFE, 0x01, 0x02, 0x03}},
		[2][]byte{{adAppearance}, []byte{0xC0, 0x00}},
	)
	identity, _, ok := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "aa:bb:cc:dd:ee:10"), AddressType: AddressTypePublic, Data: data,
	})
	if !ok {
		t.Fatal("advertisement produced no identity")
	}
	if identity.DeviceType != model.DeviceTypeAccessory {
		t.Fatalf("deviceType = %q, want accessory from Fast Pair service data hint", identity.DeviceType)
	}
	if len(identity.ServiceUUIDs) != 1 || identity.ServiceUUIDs[0] != "FE2C" {
		t.Fatalf("serviceUUIDs = %v, want [FE2C]", identity.ServiceUUIDs)
	}
	if identity.Appearance != 0x00C0 {
		t.Fatalf("appearance = %#x, want 0x00C0", identity.Appearance)
	}
	if identity.Family != "" {
		t.Fatalf("Family = %q, want empty", identity.Family)
	}
}

func TestResolveIdentityDistinguishesNamedGenericAdvertisers(t *testing.T) {
	generic := func(name string) []byte {
		return buildAD(
			[2][]byte{{adFlags}, []byte{0x06}},
			[2][]byte{{adCompleteLocalName}, []byte(name)},
		)
	}
	first, firstLabel, _ := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "40:11:22:33:55:01"), AddressType: AddressTypeRandom, Data: generic("Sensor A"),
	})
	second, secondLabel, _ := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "40:11:22:33:55:02"), AddressType: AddressTypeRandom, Data: generic("Sensor B"),
	})
	if firstLabel != "Sensor A" || secondLabel != "Sensor B" {
		t.Fatalf("labels = %q/%q, want advertised names", firstLabel, secondLabel)
	}
	if first.Key == second.Key {
		t.Fatalf("distinct rotating addresses shared key %q", first.Key)
	}
	if first.Family != "" || second.Family != "" {
		t.Fatalf("families = %q/%q, want empty because rotating advertisers are not grouped", first.Family, second.Family)
	}
}

func TestResolveIdentityParsesEddystoneUID(t *testing.T) {
	// Service data: 16-bit UUID (little-endian) then frame type, tx power, namespace and
	// instance.
	namespace, _ := hex.DecodeString("00112233445566778899")
	instance, _ := hex.DecodeString("aabbccddeeff")
	body := append([]byte{0x00, 0xEC}, namespace...)
	body = append(body, instance...)
	payload := append([]byte{byte(serviceEddystone & 0xFF), byte(serviceEddystone >> 8)}, body...)
	data := buildAD([2][]byte{{adServiceData16}, payload})

	identity, _, ok := ResolveIdentity(Advertisement{
		Address:     mustAddress(t, "40:aa:bb:cc:dd:ef"),
		AddressType: AddressTypeRandom,
		Data:        data,
	})
	if !ok {
		t.Fatal("eddystone packet produced no identity")
	}
	want := model.KindEddystone + ":00112233445566778899:aabbccddeeff"
	if identity.Key != want || identity.Kind != model.KindEddystone || !identity.Stable {
		t.Fatalf("identity = %+v, want key %q", identity, want)
	}
	meta := parseMetadata(data)
	if !meta.hasEddystonePower || meta.eddystonePowerDBm != -20 {
		t.Fatalf("eddystone tx power = %v/%v, want true/-20", meta.hasEddystonePower, meta.eddystonePowerDBm)
	}
}

func TestParseMetadataDecodesTxPowerLevelAsSigned(t *testing.T) {
	for _, test := range []struct {
		byte    byte
		wantDBm int
	}{
		{0x00, 0}, {0x04, 4}, {0xF4, -12}, {0x80, -128},
	} {
		meta := parseMetadata(buildAD([2][]byte{{adTxPowerLevel}, []byte{test.byte}}))
		if !meta.hasTxPower || meta.txPowerDBm != test.wantDBm {
			t.Fatalf("tx power byte %#x = %v/%d, want true/%d",
				test.byte, meta.hasTxPower, meta.txPowerDBm, test.wantDBm)
		}
	}
}

func TestParseMetadataDecodes128BitServiceUUIDsInCanonicalOrder(t *testing.T) {
	// 0000180f-0000-1000-8000-00805f9b34fb transmitted little-endian.
	wire, err := hex.DecodeString("fb349b5f80000080001000000f180000")
	if err != nil {
		t.Fatalf("decode uuid fixture: %v", err)
	}
	const canonical = "0000180f-0000-1000-8000-00805f9b34fb"
	listMeta := parseMetadata(buildAD([2][]byte{{adCompleteUUID128}, wire}))
	if len(listMeta.serviceUUIDs) != 1 || listMeta.serviceUUIDs[0] != canonical {
		t.Fatalf("128-bit list UUID = %v, want [%s]", listMeta.serviceUUIDs, canonical)
	}
	serviceData := append(append([]byte(nil), wire...), 0x01, 0x02)
	dataMeta := parseMetadata(buildAD([2][]byte{{adServiceData128}, serviceData}))
	if len(dataMeta.serviceUUIDs) != 1 || dataMeta.serviceUUIDs[0] != canonical {
		t.Fatalf("128-bit service data UUID = %v, want [%s]", dataMeta.serviceUUIDs, canonical)
	}
}

func TestResolveIdentityBoundsAdvertisedServiceUUIDs(t *testing.T) {
	payload := make([]byte, 0, 48)
	for i := 0; i < 20; i++ {
		payload = append(payload, byte(i), 0x18)
	}
	identity, _, ok := ResolveIdentity(Advertisement{
		Address:     mustAddress(t, "aa:bb:cc:dd:ee:30"),
		AddressType: AddressTypePublic,
		Data:        buildAD([2][]byte{{adCompleteUUID16}, payload}),
	})
	if !ok {
		t.Fatal("advertisement with service UUIDs produced no identity")
	}
	if len(identity.ServiceUUIDs) != maxServiceUUIDs {
		t.Fatalf("serviceUUIDs count = %d, want bounded %d", len(identity.ServiceUUIDs), maxServiceUUIDs)
	}
}

func TestParseMetadataDecodes32BitServiceDataAndDedupesUUIDs(t *testing.T) {
	data := buildAD(
		[2][]byte{{adServiceData32}, []byte{0x0F, 0x18, 0x00, 0x00, 0xAA}},
		[2][]byte{{adCompleteUUID32}, []byte{0x0F, 0x18, 0x00, 0x00}},
		[2][]byte{{adCompleteUUID16}, []byte{0x0D, 0x18, 0x0D, 0x18}},
	)
	meta := parseMetadata(data)
	want := []string{"0000180F", "180D"}
	if len(meta.serviceUUIDs) != len(want) {
		t.Fatalf("service UUIDs = %v, want %v", meta.serviceUUIDs, want)
	}
	for i := range want {
		if meta.serviceUUIDs[i] != want[i] {
			t.Fatalf("service UUIDs = %v, want %v", meta.serviceUUIDs, want)
		}
	}
}

func TestParseMetadataExtractsIBeaconMeasuredPower(t *testing.T) {
	raw, err := hex.DecodeString(removeUUIDDashes("2f234454-cf6d-4a0f-adf2-f4911ba9ffa6"))
	if err != nil {
		t.Fatalf("decode uuid: %v", err)
	}
	body := append([]byte{ibeaconType, ibeaconLength}, raw...)
	body = append(body, 0x00, 0x01, 0x00, 0x02, 0xC4) // major 1, minor 2, measured power -60
	payload := append([]byte{byte(companyApple), byte(companyApple >> 8)}, body...)
	meta := parseMetadata(buildAD([2][]byte{{adManufacturerData}, payload}))
	if !meta.hasIBeaconPower || meta.ibeaconPowerDBm != -60 {
		t.Fatalf("ibeacon measured power = %v/%d, want true/-60", meta.hasIBeaconPower, meta.ibeaconPowerDBm)
	}
	if len(meta.manufacturers) != 1 || !meta.manufacturers[0].hasBeaconPower ||
		meta.manufacturers[0].beaconMeasuredPowerDBm != -60 {
		t.Fatalf("manufacturer record = %+v", meta.manufacturers)
	}
}

func TestParseMetadataFindsAppleTypeAfterOtherManufacturer(t *testing.T) {
	microsoft := buildAD([2][]byte{{adManufacturerData}, []byte{0x06, 0x00, 0xAA, 0xBB}})
	apple := buildAD([2][]byte{{adManufacturerData}, []byte{0x4C, 0x00, appleContinuityNearby, 0x02, 0x11}})
	meta := parseMetadata(append(microsoft, apple...))
	if !meta.hasAppleType || meta.appleType != appleContinuityNearby {
		t.Fatalf("appleType = %v/%#x, want true/%#x", meta.hasAppleType, meta.appleType, appleContinuityNearby)
	}
	if !meta.hasCompany || meta.companyID != 0x0006 {
		t.Fatalf("primary company = %v/%#x, want true/0x0006", meta.hasCompany, meta.companyID)
	}
}

func TestParseMetadataKeepsEveryManufacturerEntry(t *testing.T) {
	apple := buildAD([2][]byte{{adManufacturerData}, []byte{0x4C, 0x00, appleContinuityNearby, 0x02, 0x11}})
	microsoft := buildAD([2][]byte{{adManufacturerData}, []byte{0x06, 0x00, 0xAA, 0xBB}})
	meta := parseMetadata(append(apple, microsoft...))
	if len(meta.manufacturers) != 2 {
		t.Fatalf("manufacturers = %d, want 2", len(meta.manufacturers))
	}
	if meta.manufacturers[0].companyID != companyApple || meta.manufacturers[1].companyID != 0x0006 {
		t.Fatalf("manufacturer companies = %#x/%#x", meta.manufacturers[0].companyID, meta.manufacturers[1].companyID)
	}
	if meta.companyID != companyApple || !meta.hasCompany {
		t.Fatalf("primary company = %#x/%v, want Apple", meta.companyID, meta.hasCompany)
	}
}

func TestResolveIdentityMergesMergedAdvertisementAndScanResponse(t *testing.T) {
	applePayload := []byte{byte(companyApple), byte(companyApple >> 8), appleContinuityNearby, 0x02, 0x11}
	adv := buildAD([2][]byte{{adFlags}, []byte{0x06}}, [2][]byte{{adManufacturerData}, applePayload})
	scanResponse := buildAD(
		[2][]byte{{adCompleteLocalName}, []byte("Merged Name")},
		[2][]byte{{adCompleteUUID16}, []byte{0x0D, 0x18}},
	)
	merged := append(append([]byte(nil), adv...), scanResponse...)
	identity, name, ok := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "aa:bb:cc:dd:ee:20"), AddressType: AddressTypePublic, Data: merged,
	})
	if !ok || name != "Merged Name" || identity.Key != "addr:aa:bb:cc:dd:ee:20" {
		t.Fatalf("merged identity/name = %+v/%q (ok=%v)", identity, name, ok)
	}
	meta := parseMetadata(merged)
	if !meta.hasCompany || meta.companyID != companyApple {
		t.Fatalf("merged metadata lost manufacturer: %+v", meta)
	}
	if len(meta.serviceUUIDs) != 1 || meta.serviceUUIDs[0] != "180D" {
		t.Fatalf("merged service UUIDs = %v, want [180D]", meta.serviceUUIDs)
	}
	scanOnly, scanName, scanOK := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "aa:bb:cc:dd:ee:20"), AddressType: AddressTypePublic, Data: scanResponse,
	})
	if !scanOK || scanName != "Merged Name" || scanOnly.Key != identity.Key {
		t.Fatalf("scan-response identity/name = %+v/%q (ok=%v)", scanOnly, scanName, scanOK)
	}
	scanMeta := parseMetadata(scanResponse)
	if scanMeta.hasCompany || len(scanMeta.serviceUUIDs) != 1 || scanMeta.serviceUUIDs[0] != "180D" {
		t.Fatalf("scan-response metadata = %+v", scanMeta)
	}
}

func TestResolveIdentitySanitizesAdvertisedName(t *testing.T) {
	data := buildAD([2][]byte{{adCompleteLocalName}, []byte("  Kit\x00\x01\xff  ")})
	_, name, ok := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "aa:bb:cc:dd:ee:21"), AddressType: AddressTypePublic, Data: data,
	})
	if !ok || name != "Kit" {
		t.Fatalf("sanitized name = %q (ok=%v), want Kit", name, ok)
	}
}

func TestParseMetadataDecodesAppearanceAndDeviceTypeHints(t *testing.T) {
	for _, test := range []struct {
		payload  []byte
		want     uint16
		wantType string
	}{
		{[]byte{0x40, 0x00}, 0x0040, model.DeviceTypePhone},
		{[]byte{0xC0, 0x00}, 0x00C0, model.DeviceTypeWatch},
		{[]byte{0x34, 0x12}, 0x1234, model.DeviceTypeDevice},
	} {
		data := buildAD([2][]byte{{adAppearance}, test.payload})
		meta := parseMetadata(data)
		if !meta.hasAppearance || meta.appearance != test.want {
			t.Fatalf("appearance %v = %v/%#x, want true/%#x", test.payload, meta.hasAppearance, meta.appearance, test.want)
		}
		identity, _, ok := ResolveIdentity(Advertisement{
			Address:     mustAddress(t, "aa:bb:cc:dd:ee:30"),
			AddressType: AddressTypePublic,
			Data:        data,
		})
		if !ok || identity.DeviceType != test.wantType {
			t.Fatalf("appearance %#x device type = %q (ok=%v), want %q", test.want, identity.DeviceType, ok, test.wantType)
		}
	}
}

func TestParseMetadataIgnoresTruncatedBeaconBodies(t *testing.T) {
	ibeaconTruncated := buildAD([2][]byte{{adManufacturerData}, []byte{
		byte(companyApple), byte(companyApple >> 8), ibeaconType, ibeaconLength,
		// UUID truncated before the 16-byte boundary.
		0xAA, 0xBB, 0xCC,
	}})
	meta := parseMetadata(ibeaconTruncated)
	if meta.hasIBeaconPower || len(meta.manufacturers) != 1 || meta.manufacturers[0].hasBeaconPower {
		t.Fatalf("truncated iBeacon leaked power: %+v", meta)
	}
	eddystoneTruncated := buildAD([2][]byte{{adServiceData16}, []byte{
		byte(serviceEddystone & 0xFF), byte(serviceEddystone >> 8), 0x00, 0xEC, 0x01, 0x02,
	}})
	meta = parseMetadata(eddystoneTruncated)
	if meta.hasEddystonePower {
		t.Fatalf("truncated Eddystone leaked power: %+v", meta)
	}
}

func TestResolveIdentityIgnoresEddystoneNonUIDFrames(t *testing.T) {
	// Eddystone URL frame type 0x10: a service hint, not a stable identity or UID power.
	payload := []byte{byte(serviceEddystone & 0xFF), byte(serviceEddystone >> 8), 0x10, 0xEC, 0x00}
	identity, _, ok := ResolveIdentity(Advertisement{
		Address:     mustAddress(t, "40:aa:bb:cc:dd:f0"),
		AddressType: AddressTypeRandom,
		Data:        buildAD([2][]byte{{adServiceData16}, payload}),
	})
	if !ok {
		t.Fatal("eddystone URL advertisement produced no identity")
	}
	if identity.Kind != model.KindAdvertisement || identity.Key == "" || identity.Stable {
		t.Fatalf("eddystone URL identity = %+v, want unidentified rotating advertisement", identity)
	}
	if meta := parseMetadata(buildAD([2][]byte{{adServiceData16}, payload})); meta.hasEddystonePower {
		t.Fatalf("non-UID Eddystone frame set UID power: %+v", meta)
	}
}

func TestResolveIdentityStopsAtZeroPaddingAfterValidFrame(t *testing.T) {
	frame := buildAD([2][]byte{{adCompleteLocalName}, []byte("Padded")})
	padded := append(append([]byte(nil), frame...), 0x00, 0x00, 0xAA, 0xBB)
	identity, name, ok := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "aa:bb:cc:dd:ee:23"), AddressType: AddressTypePublic, Data: padded,
	})
	if !ok || identity.Key != "addr:aa:bb:cc:dd:ee:23" || name != "Padded" {
		t.Fatalf("padded frame identity/name = %+v/%q (ok=%v)", identity, name, ok)
	}
}

func TestEddystoneTxPowerAtOneMetreConvention(t *testing.T) {
	if got := EddystoneTxPowerAtOneMetre(-20); got != -61 {
		t.Fatalf("Eddystone 1 m power = %v, want -61", got)
	}
}

func TestResolveIdentityHandlesEveryTruncationSafely(t *testing.T) {
	raw, _ := hex.DecodeString("fb349b5f80000080001000000f180000")
	frame := buildAD(
		[2][]byte{{adFlags}, []byte{0x06}},
		[2][]byte{{adCompleteLocalName}, []byte("Truncation")},
		[2][]byte{{adTxPowerLevel}, []byte{0xF4}},
		[2][]byte{{adCompleteUUID128}, raw},
		[2][]byte{{adManufacturerData}, []byte{0x4C, 0x00, 0x10, 0x02, 0x11}},
	)
	for length := 0; length <= len(frame); length++ {
		truncated := frame[:length]
		_, _, _ = ResolveIdentity(Advertisement{
			Address: mustAddress(t, "aa:bb:cc:dd:ee:22"), AddressType: AddressTypePublic, Data: truncated,
		})
		_ = parseMetadata(truncated)
		_ = localName(truncated)
	}
}

func FuzzResolveIdentity(f *testing.F) {
	f.Add([]byte{})
	f.Add(buildAD([2][]byte{{adFlags}, []byte{0x06}}))
	f.Add(buildAD([2][]byte{{adCompleteLocalName}, []byte("Fuzz")}))
	f.Add(buildAD([2][]byte{{adManufacturerData}, []byte{0x4C, 0x00, 0x10, 0x02, 0x11}}))
	f.Fuzz(func(t *testing.T, data []byte) {
		identity, name, ok := ResolveIdentity(Advertisement{
			Address:     net.HardwareAddr{0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF},
			AddressType: AddressTypePublic,
			Data:        data,
		})
		_ = name
		if ok && identity.Key == "" {
			t.Fatal("accepted identity has empty key")
		}
		_ = parseMetadata(data)
		_ = localName(data)
	})
}
