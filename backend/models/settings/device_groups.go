package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// DeviceGroupsVersion is the only accepted persisted group layout schema.
	DeviceGroupsVersion = 1
	maxDeviceGroups     = 50
	maxGroupAssignments = 2000
)

// DeviceGroupsError is the sanitized group-layout failure shape shared with the HTTP boundary.
type DeviceGroupsError = HomeError

// DeviceGroupEntry is one named, ordered Device group. ID is stable across renames; Name is the
// display label used by Devices and Device group filters. Icon stays within the original room/group
// token set; Home sections own their own independent presentation icon.
type DeviceGroupEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
}

// deviceGroupIconTokens are the original room/group presentation tokens supported by the Device
// groups picker. Home-only section tokens must not leak into Device groups during bootstrap.
var deviceGroupIconTokens = map[string]bool{
	"home": true, "living": true, "kitchen": true, "bedroom": true, "bathroom": true, "garden": true,
	"office": true, "garage": true, "attic": true, "utility": true, "security": true, "energy": true,
}

func deviceGroupBootstrapIcon(icon string) string {
	if deviceGroupIconTokens[icon] {
		return icon
	}
	return ""
}

// DeviceGroupsLayout is the private, revisioned allocation aggregate. Assignments maps each
// device ID to at most one group ID; ungrouped devices are omitted. Values and device state stay
// in their existing stores.
type DeviceGroupsLayout struct {
	Version     int                `json:"version"`
	Revision    uint64             `json:"revision"`
	ETag        string             `json:"etag"`
	Groups      []DeviceGroupEntry `json:"groups"`
	Assignments map[string]string  `json:"assignments"`
}

func invalidDeviceGroups() error {
	return &HomeError{Code: "invalid_input", Message: "The device groups layout is invalid or exceeds its limits."}
}

// Validate bounds structure, names and membership without reading devices or providers. The API
// separately admits newly assigned device IDs. Group names follow the Home area rules.
func (layout DeviceGroupsLayout) Validate() error {
	if layout.Version != DeviceGroupsVersion || layout.Groups == nil || layout.Assignments == nil ||
		len(layout.Groups) > maxDeviceGroups || len(layout.Assignments) > maxGroupAssignments {
		return invalidDeviceGroups()
	}
	ids := make(map[string]bool, len(layout.Groups))
	names := make(map[string]bool, len(layout.Groups))
	for _, group := range layout.Groups {
		if !homeIdentifier(group.ID) || ids[group.ID] {
			return invalidDeviceGroups()
		}
		ids[group.ID] = true
		name := strings.TrimSpace(group.Name)
		key := strings.ToLower(name)
		if name == "" || name != group.Name || !utf8.ValidString(name) ||
			utf8.RuneCountInString(name) > 60 || strings.ContainsFunc(name, unicode.IsControl) || names[key] || !validGroupIcon(group.Icon) {
			return invalidDeviceGroups()
		}
		names[key] = true
	}
	for deviceID, groupID := range layout.Assignments {
		if !homeIdentifier(deviceID) || !ids[groupID] {
			return invalidDeviceGroups()
		}
	}
	return nil
}

// Clone returns an owned snapshot; accepted cache state never aliases caller maps or slices.
// Nil remains nil and empty non-nil collections stay non-nil so validation retains wire meaning.
func (layout DeviceGroupsLayout) Clone() DeviceGroupsLayout {
	if layout.Groups != nil {
		groups := make([]DeviceGroupEntry, len(layout.Groups))
		copy(groups, layout.Groups)
		layout.Groups = groups
	}
	if layout.Assignments != nil {
		assignments := make(map[string]string, len(layout.Assignments))
		for deviceID, groupID := range layout.Assignments {
			assignments[deviceID] = groupID
		}
		layout.Assignments = assignments
	}
	return layout
}

// DeviceGroupsETag is the strong revision/content fence for group saves.
func DeviceGroupsETag(layout DeviceGroupsLayout) string {
	layout.ETag = ""
	encoded, _ := json.Marshal(layout)
	hash := sha256.Sum256(encoded)
	return `"` + hex.EncodeToString(hash[:]) + `"`
}

// DeviceGroupsFromHome derives the initial deterministic device-group allocation from existing
// Home sections. Only sections containing device references (device or presence cards) seed a
// group, so integration-only or empty sections stay presentation-only. A device is assigned to
// the seeded group only when it appears in exactly one section. Home cards remain untouched, and
// the result is a one-time bootstrap: later Home edits never rewrite a saved DeviceGroups layout.
func DeviceGroupsFromHome(layout HomeLayout) DeviceGroupsLayout {
	groups := make([]DeviceGroupEntry, 0)
	deviceAreas := map[string]map[string]bool{}
	for _, block := range layout.Blocks {
		if block.Kind != "group" {
			continue
		}
		seenDevices := map[string]bool{}
		for _, card := range block.Cards {
			if card.DeviceID == "" || seenDevices[card.DeviceID] {
				continue
			}
			seenDevices[card.DeviceID] = true
			seen := deviceAreas[card.DeviceID]
			if seen == nil {
				seen = map[string]bool{}
				deviceAreas[card.DeviceID] = seen
			}
			seen[block.ID] = true
		}
		if len(seenDevices) == 0 {
			continue
		}
		groups = append(groups, DeviceGroupEntry{ID: block.ID, Name: block.Name, Icon: deviceGroupBootstrapIcon(block.Icon)})
	}
	assignments := make(map[string]string)
	for deviceID, seen := range deviceAreas {
		if len(seen) != 1 {
			continue
		}
		for groupID := range seen {
			assignments[deviceID] = groupID
		}
	}
	return DeviceGroupsLayout{
		Version:     DeviceGroupsVersion,
		Groups:      groups,
		Assignments: assignments,
	}
}

func groupSchemaError(version int) error {
	return &HomeError{Code: "unsupported_version", Message: fmt.Sprintf("Device groups layout version %d is unsupported. Restore a compatible backup or update NodeHerder.", version)}
}
