package settings

import "slices"

func (s *AppConfigCache) commitLegacyGroupsLocked(groups map[string]*DashboardGroup) error {
	if groups == nil || len(groups) > 50 {
		return invalidHome()
	}
	for name, group := range groups {
		if group == nil || group.Name != name {
			return invalidHome()
		}
	}
	candidate := *s.appConfig
	candidate.Hub = cloneHubConfig(s.appConfig.Hub)
	candidate.Hub.DashboardGroups = cloneHubConfig(&HubConfig{DashboardGroups: groups}).DashboardGroups
	if err := s.store.SaveAppConfig(&candidate); err != nil {
		return err
	}
	s.appConfig.Hub = candidate.Hub
	return nil
}

// LoadHomeLayout reads an owned private layout. Legacy migration is deterministic and read-only
// until the first accepted save; device operation never depends on integration storage readiness.
func (s *AppConfigCache) LoadHomeLayout() (HomeLayout, error) {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	return s.homeLayoutLocked()
}

func (s *AppConfigCache) homeLayoutLocked() (HomeLayout, error) {
	var layout HomeLayout
	if s.appConfig.HomeLayout != nil {
		layout = s.appConfig.HomeLayout.Clone()
	} else {
		layout = HomeFromGroups(s.appConfig.Hub.DashboardGroups)
	}
	if layout.Version != 1 {
		return HomeLayout{}, homeSchemaError(layout.Version)
	}
	if err := layout.Validate(); err != nil {
		return HomeLayout{}, err
	}
	layout.ETag = HomeETag(layout)
	return layout, nil
}

// SaveHomeLayout atomically persists the private placement and device-only projection under the
// existing cache lock/Bolt record transaction. Conflicts/failures do not publish proposed state.
func (s *AppConfigCache) SaveHomeLayout(layout HomeLayout, expected string) (HomeLayout, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	current, err := s.homeLayoutLocked()
	if err != nil {
		return HomeLayout{}, err
	}
	if expected == "" {
		return HomeLayout{}, homeFailure("precondition_required", "Reload Home before saving its layout.")
	}
	if expected != current.ETag {
		return HomeLayout{}, homeFailure("revision_conflict", "Home changed in another session. Reload the layout and try again.")
	}
	return s.commitHomeLocked(layout, current.Revision)
}

func (s *AppConfigCache) commitHomeLocked(layout HomeLayout, revision uint64) (HomeLayout, error) {
	if err := layout.Validate(); err != nil {
		return HomeLayout{}, err
	}
	layout = layout.Clone()
	groups, err := s.deviceGroupsLocked()
	if err != nil {
		return HomeLayout{}, err
	}
	materializeGroups := s.appConfig.DeviceGroups == nil
	byID := make(map[string]DeviceGroupEntry, len(groups.Groups))
	for _, group := range groups.Groups {
		byID[group.ID] = group
	}
	for index := range layout.Blocks {
		block := &layout.Blocks[index]
		if block.Kind != "group" || block.GroupID == "" {
			continue
		}
		group, ok := byID[block.GroupID]
		if !ok {
			return HomeLayout{}, homeFailure("invalid_input", "That device group no longer exists. Reload Home and try again.")
		}
		block.Name = group.Name
		block.Icon = group.Icon
	}
	layout.Revision = revision + 1
	layout.ETag = HomeETag(layout)
	candidate := *s.appConfig
	candidate.Hub = cloneHubConfig(s.appConfig.Hub)
	candidate.Hub.DashboardGroups = layout.DeviceGroups()
	candidate.HomeLayout = &layout
	if materializeGroups {
		// Freeze the derived migration in the same transaction as the first Home edit so later
		// card/area curation cannot rewrite canonical group membership.
		candidate.DeviceGroups = &groups
	}
	if err := s.store.SaveAppConfig(&candidate); err != nil {
		return HomeLayout{}, homeFailure("storage_error", "Home could not be saved. The previous layout is still active.")
	}
	// Keep the AppConfig pointer shared with DeviceConfigCache, publishing only owned fields.
	s.appConfig.Hub = candidate.Hub
	s.appConfig.HomeLayout = &layout
	if materializeGroups {
		s.appConfig.DeviceGroups = &groups
	}
	return layout.Clone(), nil
}

// LoadDeviceGroups reads the private revisioned group allocation, deriving a read-only
// migration from the Home areas when no groups have been saved yet.
func (s *AppConfigCache) LoadDeviceGroups() (DeviceGroupsLayout, error) {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	return s.deviceGroupsLocked()
}

func (s *AppConfigCache) deviceGroupsLocked() (DeviceGroupsLayout, error) {
	var groups DeviceGroupsLayout
	if s.appConfig.DeviceGroups != nil {
		groups = s.appConfig.DeviceGroups.Clone()
	} else {
		home, err := s.homeLayoutLocked()
		if err != nil {
			return DeviceGroupsLayout{}, err
		}
		groups = DeviceGroupsFromHome(home)
	}
	if groups.Version != DeviceGroupsVersion {
		return DeviceGroupsLayout{}, groupSchemaError(groups.Version)
	}
	if err := groups.Validate(); err != nil {
		return DeviceGroupsLayout{}, err
	}
	groups.ETag = DeviceGroupsETag(groups)
	return groups, nil
}

// SaveDeviceGroups atomically persists the group list and one-group-per-device assignments under
// the settings cache lock. Bound Home blocks keep their cards but synchronise renames/bindings
// (deleted groups unbind), so both private aggregates commit in one repository transaction.
func (s *AppConfigCache) SaveDeviceGroups(layout DeviceGroupsLayout, expected string) (DeviceGroupsLayout, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	current, err := s.deviceGroupsLocked()
	if err != nil {
		return DeviceGroupsLayout{}, err
	}
	if expected == "" {
		return DeviceGroupsLayout{}, homeFailure("precondition_required", "Reload groups before saving them.")
	}
	if expected != current.ETag {
		return DeviceGroupsLayout{}, homeFailure("revision_conflict", "Groups changed in another session. Reload and try again.")
	}
	return s.commitDeviceGroupsLocked(layout, current.Revision)
}

func (s *AppConfigCache) commitDeviceGroupsLocked(layout DeviceGroupsLayout, revision uint64) (DeviceGroupsLayout, error) {
	if err := layout.Validate(); err != nil {
		return DeviceGroupsLayout{}, err
	}
	home, err := s.homeLayoutLocked()
	if err != nil {
		return DeviceGroupsLayout{}, err
	}
	updatedHome, homeChanged := syncHomeGroups(home, layout)
	if homeChanged {
		updatedHome.Revision = home.Revision + 1
		updatedHome.ETag = HomeETag(updatedHome)
		if err := updatedHome.Validate(); err != nil {
			return DeviceGroupsLayout{}, err
		}
	}
	layout = layout.Clone()
	layout.Revision = revision + 1
	layout.ETag = DeviceGroupsETag(layout)
	candidate := *s.appConfig
	candidate.Hub = cloneHubConfig(s.appConfig.Hub)
	candidate.DeviceGroups = &layout
	if homeChanged {
		candidate.HomeLayout = &updatedHome
		candidate.Hub.DashboardGroups = updatedHome.DeviceGroups()
	}
	if err := s.store.SaveAppConfig(&candidate); err != nil {
		return DeviceGroupsLayout{}, homeFailure("storage_error", "Groups could not be saved. The previous groups are still active.")
	}
	s.appConfig.Hub = candidate.Hub
	s.appConfig.DeviceGroups = &layout
	if homeChanged {
		s.appConfig.HomeLayout = &updatedHome
	}
	return layout.Clone(), nil
}

// publicSnapshotLocked is the only AppConfig response boundary. The persisted private layout
// and observation identity decisions must be omitted even from settings-save replies, not
// merely the initial hub snapshot.
func (s *AppConfigCache) publicSnapshotLocked() *AppConfig {
	config := *s.appConfig
	config.HomeLayout = nil
	config.DeviceGroups = nil
	config.ObservationIdentities = nil
	config.Hub = cloneHubConfig(config.Hub)
	config.Bridge = cloneBridgeConfig(config.Bridge)
	config.MQTT = cloneMQTTConfig(config.MQTT)
	return &config
}

func replaceLegacyCards(block HomeBlock, devices map[string]*DeviceGroup) HomeBlock {
	wanted := legacyDeviceCards(block.ID, devices)
	bySource := make(map[string]HomeCard, len(wanted))
	for _, card := range wanted {
		bySource[card.SourceKey()] = card
	}
	block.Cards = slices.Clone(block.Cards)
	next := make([]HomeCard, 0, len(block.Cards)+len(wanted))
	for _, card := range block.Cards {
		if card.Kind != "device" {
			next = append(next, card)
			continue
		}
		if _, exists := bySource[card.SourceKey()]; exists {
			next = append(next, card)
			delete(bySource, card.SourceKey())
		}
	}
	for _, card := range wanted {
		if _, exists := bySource[card.SourceKey()]; exists {
			next = append(next, card)
			delete(bySource, card.SourceKey())
		}
	}
	block.Cards = next
	return block
}

func (s *AppConfigCache) saveLegacyHomeGroupLocked(group *DashboardGroup) error {
	layout, err := s.homeLayoutLocked()
	if err != nil {
		return err
	}
	index := slices.IndexFunc(layout.Blocks, func(block HomeBlock) bool { return block.Kind == "group" && block.Name == group.Name })
	if index < 0 {
		block := HomeBlock{ID: legacyHomeID("group", group.Name), Kind: "group", Name: group.Name, Cards: []HomeCard{}}
		layout.Blocks = append(layout.Blocks, replaceLegacyCards(block, group.DeviceGroup))
		index = len(layout.Blocks) - 1
	} else {
		layout.Blocks[index] = replaceLegacyCards(layout.Blocks[index], group.DeviceGroup)
	}
	if group.Order != nil {
		// Legacy order refers to group slots only. Standalone integration blocks keep their slots.
		positions, groups := []int{}, []HomeBlock{}
		for i, block := range layout.Blocks {
			if block.Kind == "group" {
				positions = append(positions, i)
				groups = append(groups, block)
			}
		}
		from := slices.IndexFunc(groups, func(block HomeBlock) bool { return block.ID == layout.Blocks[index].ID })
		to := max(0, min(*group.Order, len(groups)-1))
		moved := groups[from]
		groups = slices.Delete(groups, from, from+1)
		groups = slices.Insert(groups, to, moved)
		for i, position := range positions {
			layout.Blocks[position] = groups[i]
		}
	}
	_, err = s.commitHomeLocked(layout, layout.Revision)
	return err
}

func (s *AppConfigCache) importLegacyHomeLocked(groups map[string]*DashboardGroup) error {
	layout, err := s.homeLayoutLocked()
	if err != nil {
		return err
	}
	imported := HomeFromGroups(groups)
	remaining := []HomeBlock{}
	for _, existing := range layout.Blocks {
		if existing.Kind == "card" {
			if existing.Cards[0].Kind != "device" {
				remaining = append(remaining, existing)
			}
			continue
		}
		index := slices.IndexFunc(imported.Blocks, func(block HomeBlock) bool { return block.Name == existing.Name })
		if index >= 0 {
			wanted := groups[existing.Name]
			imported.Blocks[index] = replaceLegacyCards(existing, wanted.DeviceGroup)
			continue
		}
		// Device-only import cannot erase private integration placements from displaced groups.
		for _, card := range existing.Cards {
			if card.Kind != "device" {
				remaining = append(remaining, HomeBlock{ID: legacyHomeID("standalone", card.ID), Kind: "card", Cards: []HomeCard{card}})
			}
		}
	}
	imported.Blocks = append(imported.Blocks, remaining...)
	_, err = s.commitHomeLocked(imported, layout.Revision)
	return err
}
