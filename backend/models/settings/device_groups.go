package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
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

// DeviceGroupEntry is one named, ordered device group. ID is stable across renames; Name is the
// single display label used by Devices, Home and later views.
type DeviceGroupEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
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

// DeviceGroupsFromHome derives the initial deterministic group allocation from existing Home
// areas: one group per Home group block using its explicit binding or block ID, with devices
// assigned only when they appear in exactly one area. Home cards remain untouched.
func DeviceGroupsFromHome(layout HomeLayout) DeviceGroupsLayout {
	groups := make([]DeviceGroupEntry, 0)
	deviceAreas := map[string]map[string]bool{}
	for _, block := range layout.Blocks {
		if block.Kind != "group" {
			continue
		}
		groupID := block.GroupID
		if groupID == "" {
			groupID = block.ID
		}
		groups = append(groups, DeviceGroupEntry{ID: groupID, Name: block.Name, Icon: block.Icon})
		for _, card := range block.Cards {
			if card.DeviceID == "" {
				continue
			}
			seen := deviceAreas[card.DeviceID]
			if seen == nil {
				seen = map[string]bool{}
				deviceAreas[card.DeviceID] = seen
			}
			seen[groupID] = true
		}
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

// homeBlockGroupBinding resolves a Home group block's canonical group ID: an explicit binding
// wins when that group exists; otherwise a legacy block ID matching a migrated group binds it.
func homeBlockGroupBinding(block HomeBlock, groups DeviceGroupsLayout) string {
	if block.Kind != "group" {
		return ""
	}
	if block.GroupID != "" {
		if slices.ContainsFunc(groups.Groups, func(group DeviceGroupEntry) bool { return group.ID == block.GroupID }) {
			return block.GroupID
		}
		return ""
	}
	for _, group := range groups.Groups {
		if group.ID == block.ID {
			return block.ID
		}
	}
	return ""
}

// syncHomeGroups updates Home blocks bound to groups (explicit group_id, or a legacy block ID
// matching a migrated group): renames propagate, new bindings are recorded, and deleted groups
// unbind without removing cards or the stored area name.
func syncHomeGroups(home HomeLayout, groups DeviceGroupsLayout) (HomeLayout, bool) {
	byID := make(map[string]DeviceGroupEntry, len(groups.Groups))
	for _, group := range groups.Groups {
		byID[group.ID] = group
	}
	changed := false
	for index := range home.Blocks {
		block := &home.Blocks[index]
		if block.Kind != "group" {
			continue
		}
		binding := block.GroupID
		if binding == "" {
			if _, ok := byID[block.ID]; ok {
				binding = block.ID
			}
		}
		if binding == "" {
			continue
		}
		if group, ok := byID[binding]; ok {
			if block.GroupID != binding {
				block.GroupID = binding
				changed = true
			}
			if block.Name != group.Name {
				block.Name = group.Name
				changed = true
			}
			if block.Icon != group.Icon {
				block.Icon = group.Icon
				changed = true
			}
		} else if block.GroupID != "" {
			block.GroupID = ""
			block.Icon = ""
			changed = true
		}
	}
	return home, changed
}

func groupSchemaError(version int) error {
	return &HomeError{Code: "unsupported_version", Message: fmt.Sprintf("Device groups layout version %d is unsupported. Restore a compatible backup or update NodeHerder.", version)}
}
