package repository

import (
	"node-herder/models/devices"
	"node-herder/utils"
	"sync"
)

type DeviceIdMapper struct {
	mutex          sync.RWMutex
	deviceRepo     devices.Repository
	deviceIdMapper map[string]string
}

func NewDeviceIdMapper(deviceRepo devices.Repository) *DeviceIdMapper {
	return &DeviceIdMapper{
		deviceRepo:     deviceRepo,
		deviceIdMapper: map[string]string{},
	}
}

// Configure rebuilds the in-memory friendly-name map from current repository state.
// Bridge metadata is authoritative: only devices in the bridge list (plus provider
// identities) are mapped, so a device removed from the bridge cannot be re-accepted from
// a stale stored snapshot. Provider identities survive bridge refresh and process restart,
// while Zigbee/bridge mappings take precedence if an invalid historical name collision
// exists. Errors are logged and leave the current map unchanged; a nil repository is a no-op.
func (s *DeviceIdMapper) Configure() {
	s.rebuild(false)
}

// SeedPersistedDevices seeds the in-memory mapper from persisted MQTT devices before the first
// retained bridge/devices frame arrives after a restart. StoreBridgeInfoList subsequently calls
// Configure so bridge metadata owns removal/rename decisions for the rest of the session.
func (s *DeviceIdMapper) SeedPersistedDevices() {
	s.rebuild(true)
}

func (s *DeviceIdMapper) rebuild(includePersistedMQTT bool) {
	if s == nil || s.deviceRepo == nil {
		return
	}
	bridgeInfoList, err := s.deviceRepo.AllBridgeInfo()
	if err != nil {
		utils.LogErrorf("Error loading bridgeInfoList %s", err.Error())
		return
	}
	registered, err := s.deviceRepo.AllDevices()
	if err != nil {
		utils.LogErrorf("Error loading devices for IdMapper: %s", err.Error())
		return
	}

	next := make(map[string]string, len(bridgeInfoList)+len(registered))
	bridgedIDs := make(map[string]struct{}, len(bridgeInfoList))
	for _, device := range bridgeInfoList {
		if device == nil || device.FriendlyName == "" {
			continue
		}
		next[device.FriendlyName] = device.IeeeAddress
		bridgedIDs[device.IeeeAddress] = struct{}{}
	}
	if includePersistedMQTT {
		for _, device := range registered {
			if device == nil || device.Provider != "" || device.ConnectionType != "mqtt" {
				continue
			}
			name := device.GetFriendlyName()
			if name == "" {
				continue
			}
			if _, bridged := bridgedIDs[device.Id]; bridged {
				continue
			}
			if _, exists := next[name]; !exists {
				next[name] = device.Id
			}
		}
	}
	for _, device := range registered {
		if device == nil || device.Provider == "" {
			continue
		}
		name := device.GetFriendlyName()
		if name == "" {
			continue
		}
		if _, exists := next[name]; !exists {
			next[name] = device.Id
		}
	}

	s.mutex.Lock()
	s.deviceIdMapper = next
	s.mutex.Unlock()
}

// LookupFriendlyName returns the mapped identity for a registered friendly name without
// falling back to a hash or logging. The boolean is false for an unknown name.
func (a *DeviceIdMapper) LookupFriendlyName(friendlyName string) (string, bool) {
	a.mutex.RLock()
	defer a.mutex.RUnlock()
	id, ok := a.deviceIdMapper[friendlyName]
	return id, ok
}

func (a *DeviceIdMapper) ResolveFriendlyName(friendlyName string) string {

	// check if id already exists
	a.mutex.RLock()
	id, ok := a.deviceIdMapper[friendlyName]
	a.mutex.RUnlock()
	if ok {
		return id
	}

	hashed := utils.HashName(friendlyName)
	utils.LogDebugf("DeviceIdMapper.ResolveFriendlyName: no IEEE mapping for %q, using hash=%s", friendlyName, hashed)
	return hashed
}

func (s *DeviceIdMapper) UpdateId(friendlyName string, id string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.deviceIdMapper[friendlyName] = id
}

// UpdateProviderId replaces stale names for a provider's stable ID after rename.
func (s *DeviceIdMapper) UpdateProviderId(friendlyName string, id string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	for name, existing := range s.deviceIdMapper {
		if existing == id && name != friendlyName {
			delete(s.deviceIdMapper, name)
		}
	}
	s.deviceIdMapper[friendlyName] = id
}
