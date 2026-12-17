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

func TestResolveIdentityParsesMetadataAndFamily(t *testing.T) {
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
	if first.Family == "" {
		t.Fatal("Family is empty for named Apple continuity advertisement")
	}

	// A rotated address with the same advertisement shape must share the family even when a
	// scan response includes a name and a later packet omits it.
	named, _, _ := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "40:11:22:33:44:02"), AddressType: AddressTypeRandom, Data: appleNearby("Maya's iPhone"),
	})
	if named.Family != first.Family {
		t.Fatalf("family changed across rotation/name presence: %q != %q", named.Family, first.Family)
	}

	watchPayload := []byte{byte(companyApple), byte(companyApple >> 8), appleContinuityWatch, 0x02, 0x33, 0x44}
	watch, _, _ := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "40:11:22:33:44:03"), AddressType: AddressTypeRandom,
		Data: buildAD([2][]byte{{adManufacturerData}, watchPayload}),
	})
	if watch.DeviceType != model.DeviceTypeWatch {
		t.Fatalf("watch deviceType = %q, want watch", watch.DeviceType)
	}
	if watch.Family == first.Family {
		t.Fatal("different Apple continuity type shared a family")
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
	if identity.Family == "" {
		t.Fatal("Family is empty")
	}
}

func TestResolveIdentityDistinguishesNamedGenericAdvertisers(t *testing.T) {
	generic := func(name string) []byte {
		return buildAD(
			[2][]byte{{adFlags}, []byte{0x06}},
			[2][]byte{{adCompleteLocalName}, []byte(name)},
		)
	}
	first, _, _ := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "40:11:22:33:55:01"), AddressType: AddressTypeRandom, Data: generic("Sensor A"),
	})
	second, _, _ := ResolveIdentity(Advertisement{
		Address: mustAddress(t, "40:11:22:33:55:02"), AddressType: AddressTypeRandom, Data: generic("Sensor B"),
	})
	if first.Family == "" || second.Family == "" {
		t.Fatal("generic named advertisement has no family")
	}
	if first.Family == second.Family {
		t.Fatalf("generic named advertisers shared family %q", first.Family)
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
}
