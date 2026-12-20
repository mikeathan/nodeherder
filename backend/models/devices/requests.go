package devices

import "time"

type DashboardGroupRenameRequest struct {
	OldName string `json:"oldName"`
	NewName string `json:"newName"`
}

type DeviceRemoveRequest struct {
	ID    string `json:"id"`
	Force bool   `json:"force,omitempty"`
}

func NewDeviceRemoveRequest(id string, force bool) *DeviceRemoveRequest {
	return &DeviceRemoveRequest{
		ID:    id,
		Force: force,
	}
}

type DeviceRequestEvents struct {
	AvailabilityTimeout         time.Duration
	OnNewDevice                 func(device *Device)
	OnDeviceUpdated             func(device *Device, data *UpdatePackage)
	OnSpatialTargets            func(frame *SpatialFrame)
	OnDeviceMeasurementsUpdated func(device *Device, dataMap map[string]interface{})
	OnDeviceAutomationTriggered func(device *Device, payload map[string]interface{})
	OnDeviceAvailabilityChanged func(p *UpdatePackage)
	// OnDeviceStateAccepted observes accepted device state changes after the
	// device holds the new values (delta is non-empty). It is observational and
	// must not block or mutate device state (spec 134).
	OnDeviceStateAccepted func(device *Device, delta map[string]interface{})
}

func NewDeviceRequestEvents() *DeviceRequestEvents {
	return &DeviceRequestEvents{
		AvailabilityTimeout:         time.Duration(24) * time.Hour,
		OnNewDevice:                 nil,
		OnDeviceUpdated:             nil,
		OnDeviceAvailabilityChanged: nil,
	}
}

func (d *DeviceRequestEvents) WithAvailabilityTimeout(timeout time.Duration) *DeviceRequestEvents {
	d.AvailabilityTimeout = timeout
	return d
}

func (d *DeviceRequestEvents) WithOnDeviceAvailabilityChanged(f func(p *UpdatePackage)) *DeviceRequestEvents {
	d.OnDeviceAvailabilityChanged = f
	return d
}

func (d *DeviceRequestEvents) WithOnNewDevice(f func(device *Device)) *DeviceRequestEvents {
	d.OnNewDevice = f
	return d
}

func (d *DeviceRequestEvents) WithOnDeviceUpdated(f func(device *Device, data *UpdatePackage)) *DeviceRequestEvents {
	d.OnDeviceUpdated = f
	return d
}

func (d *DeviceRequestEvents) WithOnDeviceMeasurementsUpdated(f func(device *Device, dataMap map[string]interface{})) *DeviceRequestEvents {
	d.OnDeviceMeasurementsUpdated = f
	return d
}

func (d *DeviceRequestEvents) WithOnDeviceAutomationTriggered(f func(device *Device, payload map[string]interface{})) *DeviceRequestEvents {
	d.OnDeviceAutomationTriggered = f
	return d
}

// WithOnDeviceStateAccepted sets the observational callback invoked after
// accepted device state changes (delta is non-empty), without changing device
// semantics. Nil clears the callback.
func (d *DeviceRequestEvents) WithOnDeviceStateAccepted(f func(device *Device, delta map[string]interface{})) *DeviceRequestEvents {
	d.OnDeviceStateAccepted = f
	return d
}
