package devices

import (
	"encoding/json"
	"errors"
	"fmt"
	"node-herder/models/bridge"
	"node-herder/utils"
	"strings"
	"sync"
	"time"
)

var mainsKey = "mains"
var batterKey = "battery"
var lastSeenKey = "last_seen"

type AvailabilityType string

const (
	UnknownAvailability AvailabilityType = "unknown"
	OnlineAvailability  AvailabilityType = "online"
	OfflineAvailability AvailabilityType = "offline"
)

var units = map[string]string{
	"temperature":     "°C",
	"pressure":        "hPa",
	"humidity":        "%",
	"voltage":         "mV",
	"linkquality":     "LQI",
	"illuminance_lux": "lux",
	"illuminance":     "lux",
	"battpercentage":  "%",
	"co":              "ppm",
}
var nonBridgeExposesWhitelist = map[string]int{
	"temperature":         1,
	"humidity":            2,
	"pressure":            3,
	"presence":            4,
	"illuminance_lux":     5,
	"occupancy":           6,
	"brightness":          7,
	"state":               8,
	"color_temp":          9,
	"air_quality_score":   10,
	"pm1":                 11,
	"pm25":                12,
	"pm10":                13,
	"action":              14,
	"action_direction":    15,
	"action_type":         16,
	"action_time":         17,
	"tamper":              18,
	"voc":                 19,
	"smoke":               20,
	"smoke_concentration": 21,
	"test":                22,
	"device_fault":        23,
	"power":               24,
	"voltage":             25,
	"current":             26,
	"energy":              27,
	"alarm":               28,
	"volume":              29,
	"contact":             30,
	"co":                  31,
	"carbon_monoxide":     32,
	"self_test_result":    33,
	"illuminance":         34,
}

var measurementWhitelist = map[string]int{
	"target_distance":  14,
	"state":            1,
	"brightness":       2,
	"color_temp":       3,
	"mode":             4,
	"sound":            5,
	"occupancy":        6,
	"tamper":           7,
	"alarm":            8,
	"action":           9,
	"action_direction": 10,
	"action_type":      11,
	"action_time":      12,
	"contact":          13,
}

var configWhitelist = map[string]int{
	"color_temp_startup": 1,
	"color_temp_max":     2,
	"color_temp_min":     3,
	"color_options":      4,
	"options":            5,
}

var eventWhitelist = map[string]int{
	"action":           1,
	"click":            2,
	"step":             3,
	"recall":           4,
	"command":          5,
	"action_direction": 6,
	"action_type":      7,
	"action_time":      8,
}

var diagnosticWhitelist = map[string]int{
	"linkquality":   1,
	"battery":       2,
	"voltage":       3,
	"battery_low":   4,
	"battery_state": 5,
	"strength":      6,
}

// read access mode is set as measurement category
// unless is in blacklist

// write access mode is set as config category
// unless is in the whitelist

// if diagnostics is set in expose check if is in blacklist so it can be moved to measurmeent eg switch action

// categories
// measurement
// exposes that can be shown in a card as a sensor value

// diagnostics
// exposes	that have diagnostics information (battery, link, voltage, batterypercentage tc...))

// config
// exposes that are used to configure the device

func getExposeCategory(entity BridgeExpose) string {

	if _, ok := configWhitelist[entity.Property]; ok {
		return bridge.ConfigCategory
	}
	if _, ok := diagnosticWhitelist[entity.Property]; ok {
		return bridge.DiagnosticCategory
	}
	if _, ok := measurementWhitelist[entity.Property]; ok {
		return bridge.MeasurementCategory
	}
	if entity.Access&WriteBridgeAccessMode != 0 {
		return bridge.ConfigCategory
	}

	if entity.Category == "" {

		if entity.Access&ReadBridgeAccessMode != 0 || entity.Access&StateBridgeAccessMode != 0 {
			return bridge.MeasurementCategory
		}
	}
	return entity.Category
}

// Device holds shared confirmed inventory/state and optional public descriptive metadata.
// Provider metadata is immutable after registration; state uses the existing device lane.
type Device struct {
	// Properties contains optional public descriptive metadata, never credentials.
	Properties     map[string]interface{} `json:"properties,omitempty"`
	Id             string                 `json:"id"`
	FriendlyName   string                 `json:"friendly_name"`
	Description    string                 `json:"description,omitempty"`
	ConnectionType string                 `json:"connection_type"`
	Provider       string                 `json:"provider,omitempty"`
	PowerSource    string                 `json:"power_source"`
	Exposes        map[string]*Entity     `json:"exposes"`
	LastSeen       string                 `json:"last_seen"`
	Availability   AvailabilityType       `json:"availability"`
	// Firmware is optional last-known Zigbee OTA state and check metadata
	// (spec 156). It is display-only and never authorizes commands.
	Firmware *FirmwareSummary `json:"firmware,omitempty"`
	// Capabilities lists abstract features this device provides, e.g. "wireless.observe". It is
	// declared by the provider at registration and never inferred from a provider name, so
	// consumers stay provider-agnostic. Omitted when empty.
	Capabilities []string `json:"capabilities,omitempty"`
	mutex        sync.RWMutex
}

// NewDevice creates an unknown device with owned empty inventory and public metadata.
func NewDevice(id string) *Device {

	return &Device{
		Properties:     make(map[string]interface{}),
		Id:             id,
		FriendlyName:   "",
		Description:    "",
		ConnectionType: "",
		PowerSource:    "",
		Availability:   UnknownAvailability,
		LastSeen:       "",
		Exposes:        map[string]*Entity{},
		mutex:          sync.RWMutex{},
	}
}

type PackageData map[string]any
type UpdatePackage struct {
	Id           string           `json:"id"`
	LastSeen     string           `json:"last_seen"`
	Availability AvailabilityType `json:"availability,omitempty"`
	Data         PackageData      `json:"data"`
	// Firmware carries an accepted firmware change (spec 156); nil means none.
	Firmware *FirmwareSummary `json:"firmware,omitempty"`
}

func NewUpdatePackage(id string) *UpdatePackage {
	return &UpdatePackage{Id: id, LastSeen: getCurrentTime(), Data: make(map[string]any)}
}

func (u *UpdatePackage) HasData() bool {
	return len(u.Data) != 0
}

func NewEntityData(value any, name string) *EntityData {
	return &EntityData{value: value, name: name}
}

type EntityData struct {
	// Protects value replacement, not mutation of referenced maps/slices.
	// EntityData is pointer-owned and must not be copied after first use.
	mutex               sync.RWMutex
	value               any
	name                string
	expectedReportUntil time.Time
}

func (d *EntityData) Value() any {
	d.mutex.RLock()
	defer d.mutex.RUnlock()
	return d.value
}

func (d *EntityData) SetValue(v any) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	d.value = v
}

// ExpectReportUntil records a bounded confirmation interest without changing state.
// Only the next actual device report consumes it; requests never confirm themselves.
func (d *EntityData) ExpectReportUntil(deadline time.Time) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	d.expectedReportUntil = deadline
}

func (d *EntityData) ConsumeExpectedReport(now time.Time) bool {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	expected := !d.expectedReportUntil.IsZero() && now.Before(d.expectedReportUntil)
	d.expectedReportUntil = time.Time{}
	return expected
}

func (d *EntityData) ValuesMatch(pending any) bool {
	value := d.Value()
	if value == pending {
		return true
	}

	// Handle binary state equivalents
	if isBoolLike(value) || isBoolLike(pending) || d.name == "state" {
		currBool := d.toBool(value)
		pendingBool := d.toBool(pending)
		return currBool == pendingBool
	}

	return false
}

func isBoolLike(v any) bool {
	switch x := v.(type) {
	case bool:
		return true
	case string:
		s := strings.ToLower(x)
		switch s {
		case "on", "off", "toggle", "true", "false":
			return true
		}
	}
	return false
}

// toBool converts various representations to boolean
func (d *EntityData) toBool(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		return v == "ON" || v == "true"
	case int:
		return v != 0
	case float64:
		return v != 0
	default:
		return false
	}
}

func (d *EntityData) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.Value())
}

func (d *EntityData) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	d.SetValue(v)
	return nil
}

type Entity struct {
	Name        string                  `json:"name"`
	Description string                  `json:"description,omitempty"`
	Unit        string                  `json:"unit,omitempty"`
	Data        *EntityData             `json:"data"`
	Type        bridge.ExposeDataType   `json:"type"`
	Category    bridge.ExposeCategory   `json:"category,omitempty"`
	Attributes  map[string]any          `json:"attributes,omitempty"`
	AccessMode  bridge.ExposeAccessMode `json:"access_mode"`
	Values      map[string]any          `json:"values,omitempty"`
}

// UnmarshalJSON upgrades legacy diagnostic measurements using the same taxonomy
// as bridge discovery. This happens when snapshots load, before reporting/history
// policies are resolved; readings and explicit reporting settings are preserved.
func (e *Entity) UnmarshalJSON(data []byte) error {
	type entityJSON Entity
	if err := json.Unmarshal(data, (*entityJSON)(e)); err != nil {
		return err
	}
	// A never-reported expose marshals its value as JSON null, which decodes
	// back to a nil Data pointer. Consumers dereference Data unconditionally
	// (Seed, reconcile carry), so always restore an allocated holder.
	if e.Data == nil {
		e.Data = NewEntityData(nil, e.Name)
	}
	if e.Category == bridge.DiagnosticCategory {
		if _, measurement := measurementWhitelist[e.Name]; measurement {
			e.Category = bridge.MeasurementCategory
		}
	}
	return nil
}

func NewEntity(name string) *Entity {
	return &Entity{
		Attributes: make(map[string]any),
		AccessMode: bridge.UnknownAccessMode,
		Values:     make(map[string]any),
		Data:       NewEntityData(nil, name),
		Name:       name,
	}
}

func (e *Entity) GetData() any {
	return e.Data.Value()
}

// Setter
func (e *Entity) SetData(v any) {
	e.Data.SetValue(v)
}

func (e *Entity) IsEventValue(newValue any) bool {
	// 1. Whitelisted Events: If the property itself is a whitelisted event (like 'action' or 'click')
	if _, isEvent := eventWhitelist[e.Name]; isEvent {
		return true
	}

	// 2. Agnostic Toggle Check: Look up the dynamically populated toggle value from the schema.
	// This uses the explicit 'value_toggle' defined by the device instead of hardcoding.
	if toggleVal, ok := e.Values["toggle"]; ok {
		if utils.CompareValuesCaseInsensitive(toggleVal, newValue) {
			return true
		}
	}

	// 3. Write-Only Fallback: If it's a known non-measurement, or fallback for older
	// devices sending "TOGGLE" without proper schema definition.
	if strVal, ok := newValue.(string); ok {
		if strings.EqualFold(strVal, "TOGGLE") {
			return true
		}
	}

	return false
}

func CreateEntityFromExpose(expose BridgeExpose, data any) (*Entity, error) {

	if expose.Property == "" {
		return nil, fmt.Errorf("no expose data")
	}

	// if _, ok := exposesWhitelist[expose.Property]; !ok {
	// 	return nil, fmt.Errorf("expose property %v is blacklisted", expose.Property)
	// }

	accessMode := expose.AccessMode()
	if accessMode == bridge.UnknownAccessMode {
		return nil, fmt.Errorf("invalid device feature access mode %v", expose.Access)
	}

	newEntity := NewEntity(expose.Property)
	newEntity.Category = getExposeCategory(expose)
	newEntity.AccessMode = accessMode
	newEntity.Description = expose.Description
	newEntity.Unit = expose.Unit
	newEntity.Data.SetValue(data)
	newEntity.Type = expose.Type

	switch expose.Type {
	case bridge.NumericDataType:
		if expose.ValueMax != nil {
			newEntity.Attributes["max"] = expose.ValueMax
		}
		if expose.ValueMin != nil {
			newEntity.Attributes["min"] = expose.ValueMin
		}

		if len(expose.Presets) != 0 {
			for _, preset := range expose.Presets {
				newEntity.Values[preset.Name] = preset.Value
			}
		}

	case bridge.BinaryDataType:

		newEntity.Values["on"] = expose.ValueOn
		newEntity.Values["off"] = expose.ValueOff

		if expose.ValueToggle != "" {
			newEntity.Values["toggle"] = expose.ValueToggle
		}

	case bridge.EnumDataType:
		for id, item := range expose.Values {
			newEntity.Values[fmt.Sprintf("%d", id)] = item
		}
	default:
		return nil, fmt.Errorf("unsupported expose type %s", expose.Type)
	}

	return newEntity, nil
}

func (e *Entity) Sanitize(raw any) any {

	if raw == nil {
		return nil
	}

	switch e.Type {
	case bridge.BinaryDataType:
		if b, ok := raw.(bool); ok {
			return b
		}

		// check if matches ON/OFF from Values
		if s, ok := raw.(string); ok {
			if valOn, ok := e.Values["on"]; ok && s == valOn {
				return true
			}
			if valOff, ok := e.Values["off"]; ok && s == valOff {
				return false
			}
		}
	}
	return raw
}

// func (e Entity) MarshalJSON() ([]byte, error) {
// 	type Alias Entity
// 	return json.Marshal(&struct {
// 		Data any `json:"data"`
// 		*Alias
// 	}{
// 		Data:  e.data,
// 		Alias: (*Alias)(&e),
// 	})
// }

// Not used yet, is for handling non bridge devices which we havent tested yet
func createExpose(data map[string]interface{}) map[string]*Entity {
	var entities = make(map[string]*Entity)
	for key, value := range data {
		if _, ok := nonBridgeExposesWhitelist[key]; !ok {
			continue
		}

		newEntity := NewEntity(key)
		newEntity.Category = bridge.MeasurementCategory
		newEntity.AccessMode = bridge.ReadAccessMode
		newEntity.Data.SetValue(value)
		newEntity.Unit = units[key]
		newEntity.Type = bridge.NumericDataType // TODO: make this dynamic
		entities[key] = newEntity
	}
	return entities
}

func createExposeFromBridge(data map[string]interface{}, bridgeInfo *BridgeInfo) map[string]*Entity {

	var entities = map[string]*Entity{}
	for _, expose := range bridgeInfo.Definition.Exposes {
		// load exposes
		if expose.Property != "" {
			if value, ok := data[expose.Property]; ok {
				entity, err := CreateEntityFromExpose(expose, value)
				if err != nil {
					continue
				}
				entities[expose.Property] = entity
			}
		}

		// load features
		for _, feature := range expose.Features {
			if value, ok := data[feature.Property]; ok {

				entity, err := CreateEntityFromExpose(feature, value)
				if err != nil {
					continue
				}
				entities[feature.Property] = entity
			}
		}
	}

	return entities
}

func CreateNewDevice(id string, friendlyName string, connType string, bridgeInfo *BridgeInfo, data map[string]interface{}) (*Device, error) {

	var newDevice = NewDevice(id)
	newDevice.FriendlyName = friendlyName
	newDevice.ConnectionType = connType

	if _, ok := data[batterKey]; !ok {
		newDevice.PowerSource = mainsKey
	} else {
		newDevice.PowerSource = batterKey
	}

	if bridgeInfo != nil {
		newDevice.Exposes = createExposeFromBridge(data, bridgeInfo)
	} else { // device not in hub bridge
		newDevice.Exposes = createExpose(data)
	}

	if len(newDevice.Exposes) == 0 {
		return nil, errors.New("invalid payload - no exposed entries found")
	}

	newDevice.LastSeen = LastSeenFrom(data)
	newDevice.Availability = OnlineAvailability
	return newDevice, nil
}

// LastSeenFrom reads the report's timestamp, falling back to the moment of
// acceptance when the payload omits it or supplies a non-string value.
//
// The returned value is the payload string verbatim when present, so it keeps
// the payload's own precision and timezone; otherwise it is RFC3339 in local
// time with second precision. Callers that need to compare stamps should parse
// with LastSeenTime rather than matching the string, because the fallback is
// truncated to whole seconds.
func LastSeenFrom(data map[string]interface{}) string {
	if val, ok := data[lastSeenKey]; ok {
		if strVal, ok := val.(string); ok {
			return strVal
		}
	}
	utils.LogTrace("lastSeen not in payload, using current time.")
	return getCurrentTime()
}

func getCurrentTime() string {
	return time.Now().Format(time.RFC3339)
}

func (d *Device) GetFriendlyName() string {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	return d.FriendlyName
}

// GetDescription returns the public description under the device lock.
func (d *Device) GetDescription() string {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	return d.Description
}

// GetPowerSource returns the power-source label under the device lock.
func (d *Device) GetPowerSource() string {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	return d.PowerSource
}

// BatteryPercent returns the device's valid battery percentage (0..100) and true,
// reading the "battery" expose first and falling back to "battpercentage" to match
// the frontend low-battery policy (spec 134). Missing, non-numeric, non-finite or
// out-of-range values report 0, false without panicking on a nil device.
func (d *Device) BatteryPercent() (float64, bool) {
	if d == nil {
		return 0, false
	}
	for _, name := range []string{"battery", "battpercentage"} {
		expose, ok := d.GetExpose(name)
		if !ok || expose == nil || expose.Data == nil {
			continue
		}
		value, ok := reportNumber(expose.Data.Value())
		if ok && value >= 0 && value <= 100 {
			return value, true
		}
	}
	return 0, false
}

// MarshalJSON snapshots the mutable fields under the device lock so a hub-state read
// cannot race a last-seen/availability update. The wire shape is unchanged.
func (d *Device) MarshalJSON() ([]byte, error) {
	if d == nil {
		return []byte("null"), nil
	}
	d.mutex.RLock()
	defer d.mutex.RUnlock()
	type deviceJSON Device
	return json.Marshal((*deviceJSON)(d))
}

// SetFriendlyName updates the display name under the device lock.
func (d *Device) SetFriendlyName(name string) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	d.FriendlyName = name
}

// SetDescription updates the public description under the device lock.
func (d *Device) SetDescription(description string) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	d.Description = description
}

// SetPowerSource updates the power-source label under the device lock.
func (d *Device) SetPowerSource(powerSource string) {
	d.mutex.Lock()
	defer d.mutex.Unlock()
	d.PowerSource = powerSource
}

// GetExpose returns the named expose under the device lock. The returned
// entity is shared; its Data is internally synchronized.
func (d *Device) GetExpose(name string) (*Entity, bool) {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	expose, ok := d.Exposes[name]
	return expose, ok
}

// ExposeCount returns the number of exposes under the device lock.
func (d *Device) ExposeCount() int {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	return len(d.Exposes)
}

// ExposesSnapshot returns a copy of the expose map under the device lock.
// Entities are shared pointers (their Data is synchronized); the map itself is
// safe to iterate while a schema reconciliation swaps the live map (spec 102).
func (d *Device) ExposesSnapshot() map[string]*Entity {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	snapshot := make(map[string]*Entity, len(d.Exposes))
	for name, entity := range d.Exposes {
		snapshot[name] = entity
	}
	return snapshot
}

// ExposeNames returns the current expose names under the device lock, so
// callers never iterate the map directly while a schema reconciliation may
// swap it (spec 102). Order is unspecified.
func (d *Device) ExposeNames() []string {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	names := make([]string, 0, len(d.Exposes))
	for name := range d.Exposes {
		names = append(names, name)
	}
	return names
}

// ReconcileExposes replaces the expose schema with fresh entities (for example
// from a new bridge definition after restart, spec 102) while preserving each
// retained expose's live EntityData — value and expected-report state — by
// name. New exposes start empty; removed exposes are dropped. A nil or empty
// fresh set, or a nil device, leaves the current schema untouched so a bad
// definition cannot wipe a working device. Safe for concurrent use.
func (d *Device) ReconcileExposes(fresh map[string]*Entity) {
	if d == nil || len(fresh) == 0 {
		return
	}
	d.mutex.Lock()
	defer d.mutex.Unlock()

	reconciled := make(map[string]*Entity, len(fresh))
	for name, entity := range fresh {
		if entity == nil {
			continue
		}
		// Carry the live value only when the expose kind is unchanged; a
		// type-changed expose starts empty rather than inheriting an
		// incompatible value (cf. preserveProviderBinaryValues).
		if old, ok := d.Exposes[name]; ok && old != nil && old.Data != nil && old.Type == entity.Type {
			entity.Data = old.Data
		}
		reconciled[name] = entity
	}
	if len(reconciled) == 0 {
		return
	}
	d.Exposes = reconciled
}

func (d *Device) GetAvailability() AvailabilityType {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	return d.Availability
}

func (d *Device) SetAvailability(availability AvailabilityType) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	d.Availability = availability
}

func (d *Device) SetLastSeen(lastSeen string) {
	d.mutex.Lock()
	defer d.mutex.Unlock()

	d.LastSeen = lastSeen
}

// GetLastSeen returns the device's current last_seen timestamp string under the device
// lock, or an empty string when no timestamp has been recorded. It does not parse or
// validate the value.
func (d *Device) GetLastSeen() string {
	d.mutex.RLock()
	defer d.mutex.RUnlock()

	return d.LastSeen
}

func (device *Device) LastSeenTime() (time.Time, error) {

	device.mutex.RLock()
	defer device.mutex.RUnlock()

	lastSeen, err := time.Parse(time.RFC3339, device.LastSeen)
	if err != nil {
		return time.Time{}, err
	}

	return lastSeen, nil
}

func (device *Device) IsAvailable() bool {

	device.mutex.RLock()
	defer device.mutex.RUnlock()

	return device.Availability == OnlineAvailability
}

func (device *Device) SetAvailable(value bool) {

	device.mutex.Lock()
	defer device.mutex.Unlock()
	if value {
		device.Availability = OnlineAvailability
	} else {
		device.Availability = OfflineAvailability
	}
}
