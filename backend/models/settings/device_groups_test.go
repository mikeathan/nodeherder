package settings_test

import (
	"reflect"
	"strings"
	"testing"

	"node-herder/models/settings"
)

func TestDeviceGroupsValidationRejectsAmbiguityAndOversize(t *testing.T) {
	valid := settings.DeviceGroupsLayout{
		Version:     1,
		Groups:      []settings.DeviceGroupEntry{{ID: "attic", Name: "Attic"}},
		Assignments: map[string]string{"device": "attic"},
	}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*settings.DeviceGroupsLayout){
		"version":          func(l *settings.DeviceGroupsLayout) { l.Version = 2 },
		"null groups":      func(l *settings.DeviceGroupsLayout) { l.Groups = nil },
		"null assignments": func(l *settings.DeviceGroupsLayout) { l.Assignments = nil },
		"duplicate id": func(l *settings.DeviceGroupsLayout) {
			l.Groups = append(l.Groups, settings.DeviceGroupEntry{ID: "attic", Name: "Other"})
		},
		"duplicate name case-insensitive": func(l *settings.DeviceGroupsLayout) {
			l.Groups = append(l.Groups, settings.DeviceGroupEntry{ID: "other", Name: "ATTIC"})
		},
		"empty name":    func(l *settings.DeviceGroupsLayout) { l.Groups[0].Name = " " },
		"long name":     func(l *settings.DeviceGroupsLayout) { l.Groups[0].Name = strings.Repeat("a", 61) },
		"control name":  func(l *settings.DeviceGroupsLayout) { l.Groups[0].Name = "Attic\x00" },
		"invalid icon":  func(l *settings.DeviceGroupsLayout) { l.Groups[0].Icon = "Attic Icon" },
		"long icon":     func(l *settings.DeviceGroupsLayout) { l.Groups[0].Icon = strings.Repeat("a", 33) },
		"unknown group": func(l *settings.DeviceGroupsLayout) { l.Assignments["device"] = "missing" },
		"empty device":  func(l *settings.DeviceGroupsLayout) { l.Assignments[""] = "attic" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			proposal := valid.Clone()
			mutate(&proposal)
			if proposal.Validate() == nil {
				t.Fatal("invalid group layout accepted")
			}
		})
	}
	nullGroups := valid.Clone()
	nullGroups.Groups = nil
	if nullGroups.Clone().Validate() == nil {
		t.Fatal("Clone normalized nil groups into a valid empty slice")
	}
	nullAssignments := valid.Clone()
	nullAssignments.Assignments = nil
	if nullAssignments.Clone().Validate() == nil {
		t.Fatal("Clone normalized nil assignments into a valid empty map")
	}
	tooMany := valid.Clone()
	for index := 0; index < 51; index++ {
		tooMany.Groups = append(tooMany.Groups, settings.DeviceGroupEntry{ID: string(rune('a' + index)), Name: "Group " + string(rune('a'+index))})
	}
	if tooMany.Validate() == nil {
		t.Fatal("oversized group list accepted")
	}
}

func TestGroupIconChangesDeviceGroupsETag(t *testing.T) {
	layout := settings.DeviceGroupsLayout{
		Version:     1,
		Groups:      []settings.DeviceGroupEntry{{ID: "attic", Name: "Attic"}},
		Assignments: map[string]string{},
	}
	before := settings.DeviceGroupsETag(layout)
	layout.Groups[0].Icon = "attic"
	if settings.DeviceGroupsETag(layout) == before {
		t.Fatal("group icon did not participate in the groups ETag")
	}
}

func TestDeviceGroupsFromHomeMigrationIsDeterministicAndPreservesCards(t *testing.T) {
	layout := settings.HomeLayout{Version: 1, Blocks: []settings.HomeBlock{
		{ID: "attic", Kind: "group", Name: "Attic", Cards: []settings.HomeCard{
			{ID: "a1", Kind: "device", DeviceID: "one", Expose: "state", Panel: true},
			{ID: "a2", Kind: "device", DeviceID: "shared", Expose: "state", Panel: true},
		}},
		{ID: "living", Kind: "group", Name: "Living room", Icon: "living", Cards: []settings.HomeCard{
			{ID: "l1", Kind: "device", DeviceID: "two", Expose: "brightness", Panel: true},
			{ID: "l2", Kind: "presence", DeviceID: "shared", Panel: true},
		}},
		{ID: "services", Kind: "group", Name: "Services", Icon: "services", Cards: []settings.HomeCard{
			{ID: "bin", Kind: "waste_service", InstanceID: "bins", ResourceID: "calendar", ServiceID: "black", Panel: true},
		}},
		{ID: "outside", Kind: "group", Name: "Outside", Icon: "weather", Cards: []settings.HomeCard{
			{ID: "o1", Kind: "device", DeviceID: "three", Expose: "temperature", Panel: true},
		}},
		{ID: "empty", Kind: "group", Name: "Empty", Icon: "garden", Cards: []settings.HomeCard{}},
		{ID: "standalone", Kind: "card", Name: "", Cards: []settings.HomeCard{
			{ID: "s1", Kind: "device", DeviceID: "unplaced", Expose: "state", Panel: true},
		}},
	}}
	if err := layout.Validate(); err != nil {
		t.Fatal(err)
	}
	groups := settings.DeviceGroupsFromHome(layout)
	if err := groups.Validate(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(groups.Groups, []settings.DeviceGroupEntry{
		{ID: "attic", Name: "Attic"},
		{ID: "living", Name: "Living room", Icon: "living"},
		{ID: "outside", Name: "Outside"},
	}) {
		t.Fatalf("groups = %+v", groups.Groups)
	}
	if !reflect.DeepEqual(groups.Assignments, map[string]string{"one": "attic", "two": "living", "three": "outside"}) {
		t.Fatalf("assignments = %+v", groups.Assignments)
	}
	if !reflect.DeepEqual(groups, settings.DeviceGroupsFromHome(layout)) {
		t.Fatal("migration must be deterministic")
	}
	if len(layout.Blocks[0].Cards) != 2 || len(layout.Blocks[1].Cards) != 2 || len(layout.Blocks[2].Cards) != 1 || len(layout.Blocks[3].Cards) != 1 || len(layout.Blocks[4].Cards) != 0 || len(layout.Blocks[5].Cards) != 1 {
		t.Fatal("migration mutated Home cards")
	}
}
