package automations

import (
	"encoding/json"
	"errors"
	"fmt"
	"node-herder/internal/mqtt"
	"node-herder/internal/services"
	"node-herder/models/devices"
	"node-herder/utils"
)

// examples
// sensor name = condition 1 & condiiton 1  && condtion n.... = action
// presence = (true) && (lux <= 30) = turn on
// presence = (false) && timer condition = turn off
// presence = true = turn on
// presence = false = turn off

type DeviceEvent struct {
	TriggerEvent
	device  *devices.Device
	payload map[string]interface{}
	manual  bool
}

// NewDeviceEvent is the event for a device message with its changed payload.
func NewDeviceEvent(device *devices.Device, payload map[string]interface{}) *DeviceEvent {
	return &DeviceEvent{device: device, payload: payload}
}

// NewManualEvent is the event for a manual trigger of device's automation.
func NewManualEvent(device *devices.Device) *DeviceEvent {
	return &DeviceEvent{device: device, manual: true}
}

func (de *DeviceEvent) Device() *devices.Device {
	return de.device
}

func (de *DeviceEvent) Payload() map[string]interface{} {
	return de.payload
}

func (de *DeviceEvent) Type() string {
	return "device"
}

// IsManual reports whether the event is a manual trigger rather than a device message.
func (de *DeviceEvent) IsManual() bool {
	return de.manual
}

// runContext isolates one run's exposes, integration reader and origin over the persistent state.
func (de *DeviceEvent) runContext(state *DeviceContext, signals IntegrationSignalSource) AutomationContext {
	var exposes map[string]*devices.Entity
	if de.device != nil {
		exposes = de.device.ExposesSnapshot()
	}
	return newRunContext(state, exposes, de.manual, signals, nil)
}

// Device Automation

// ErrAutomationSourceMissing distinguishes a recipe whose host device is no
// longer in the bridge inventory from a transient configuration failure. The
// inventory exposes the former as recoverable; neither is executable.
var ErrAutomationSourceMissing = errors.New("automation source device not found")

// ErrAutomationSourceDisabled distinguishes an explicit source disable from a
// transient configuration failure, which may retain the last working generation.
var ErrAutomationSourceDisabled = errors.New("automation source is disabled")

type Device struct {
	BaseAutomation
	state  *DeviceContext
	inputs *triggerDependencies
	// runObserver is bound after Configure for the published generation. It is
	// never marshalled; clones unmarshal unbound and are rebound on publish.
	runObserver RunObserver
	// integrationSignals is bound after Configure for the published generation and is
	// never marshalled; clones unmarshal unbound and are rebound on publish.
	integrationSignals IntegrationSignalSource
}

func newDevice() *Device {
	return NewDevice("")
}

func NewDevice(id string, opts ...func(*DeviceContext)) *Device {

	d := &Device{
		BaseAutomation: BaseAutomation{
			Id:           id,
			Type:         DeviceAutomationType,
			FriendlyName: "",
			Description:  "",
			Enabled:      false,
			Triggers:     TriggerList{},
			Schedules:    []*TimeSchedule{},
		},
		state: NewDeviceContext(opts...),
	}

	return d
}

func CreateFromPayload(payload []byte) (*Device, error) {

	device := newDevice()
	err := json.Unmarshal(payload, device)
	if err != nil {
		return nil, err
	}

	return device, nil
}

func (d *Device) UnmarshalJSON(data []byte) error {
	type Alias Device
	aux := &Alias{}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}

	d.Id = aux.Id
	d.Type = aux.Type
	d.FriendlyName = aux.FriendlyName
	d.Description = aux.Description
	d.SetEnabled(aux.Enabled)
	d.Schedules = aux.Schedules
	d.Triggers = aux.Triggers

	if d.state == nil {
		d.state = NewDeviceContext()
	}
	return nil
}

// Device's only serialized fields are its base; ctx remains private.
func (d *Device) MarshalJSON() ([]byte, error) {
	return d.BaseAutomation.MarshalJSON()
}

// Evaluate selects triggers for one device event and starts actions only for a
// primary-property change. A condition-dependency-only change evaluates conditions
// and cancels pending actions, but never commands a device. It returns false for
// non-device events and when an action fails. Manual runs bypass selection through
// EvaluateTrigger.
func (d *Device) Evaluate(event TriggerEvent) bool {
	deviceEvent, ok := event.(*DeviceEvent)
	if !ok {
		return false
	}

	ctx := deviceEvent.runContext(d.state, d.integrationSignals)
	payload := deviceEvent.Payload()
	success := true
	for _, trigger := range d.Triggers {
		if !trigger.AffectedBy(ctx, payload) {
			continue
		}
		// Starting actions on a dependency-only change re-creates the device-control
		// loop documented in specs/068-automation-feedback-loop-guard.
		if _, primary := payload[trigger.GetName()]; primary {
			if err := trigger.Process(ctx); err != nil {
				utils.LogErrorf("automation %s: %v", d.Id, err)
				d.recordRun(trigger.GetName(), AutomationOriginDevice, AutomationOutcomeFailure, err)
				success = false
			} else {
				d.recordRun(trigger.GetName(), AutomationOriginDevice, AutomationOutcomeSuccess, nil)
			}
			continue
		}
		if dependent, ok := trigger.(dependencyOnlyTrigger); ok {
			dependent.processDependencyChange(ctx)
		}
	}
	return success
}

// EvaluateScheduledTrigger runs exactly one trigger by index for a sun
// timer fire (spec 104, ADR-001). Index-based (not name-based) so two sun
// triggers sharing an event but differing in offset never cross-fire.
// The event must be a SunScheduledEvent; failures join like manual runs.
func (d *Device) EvaluateScheduledTrigger(event TriggerEvent, index int) error {
	sunEvent, ok := event.(*SunScheduledEvent)
	if !ok {
		return fmt.Errorf("scheduled trigger requires a sun event")
	}
	if index < 0 || index >= len(d.Triggers) {
		return fmt.Errorf("scheduled trigger index %d out of range", index)
	}
	// Defence in depth: scheduled execution is reserved for sun triggers;
	// a device trigger must never become timer-executable by index accident.
	if _, isSun := d.Triggers[index].(*SunTrigger); !isSun {
		return fmt.Errorf("scheduled trigger index %d is not a sun trigger", index)
	}
	ctx := sunEvent.runContext(d.state, d.integrationSignals)
	err := d.Triggers[index].Process(ctx)
	d.recordRun(d.Triggers[index].GetName(), AutomationOriginSun, runOutcome(err), err)
	return err
}

// runContext builds the sun run's view over persistent state: host-device
// exposes as of fire time, never manual.
func (e *SunScheduledEvent) runContext(state *DeviceContext, signals IntegrationSignalSource) AutomationContext {
	var exposes map[string]*devices.Entity
	if e.device != nil {
		exposes = e.device.ExposesSnapshot()
	}
	return newRunContext(state, exposes, false, signals, nil)
}

// EvaluateTrigger runs every trigger with the given name directly for a manual
// event, bypassing device selection. It joins action failures and reports an error
// when the event is not a device event or no trigger matches.
func (d *Device) EvaluateTrigger(event TriggerEvent, triggerName string) error {

	deviceEvent, ok := event.(*DeviceEvent)
	if !ok {
		return fmt.Errorf("manual trigger requires a device event")
	}

	ctx := deviceEvent.runContext(d.state, d.integrationSignals)

	matched := false
	var failures error
	for _, trigger := range d.Triggers {
		if trigger.GetName() == triggerName {
			matched = true
			err := trigger.Process(ctx)
			d.recordRun(trigger.GetName(), AutomationOriginManual, runOutcome(err), err)
			failures = errors.Join(failures, err)
		}
	}

	if !matched {
		return fmt.Errorf("trigger %s not found", triggerName)
	}
	return failures
}

func (d *Device) Configure(registrar services.DeviceRegistrar, client mqtt.MqttClient) error {

	//  check if device with automation id exists. friendyname can change
	bridgeInfo, err := registrar.FindBridgeInfo(d.Id)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAutomationSourceMissing, err)
	}

	if bridgeInfo.Disabled {
		return fmt.Errorf("device %s: %w", bridgeInfo.FriendlyName, ErrAutomationSourceDisabled)
	}

	d.FriendlyName = bridgeInfo.FriendlyName

	if err := d.BaseAutomation.Configure(registrar, client); err != nil {
		return err
	}
	d.inputs = newTriggerDependencies(d.Triggers)
	return nil
}

// AcceptsDeviceUpdate avoids constructing a run context for unrelated telemetry.
// Unconfigured instances intentionally keep the conservative full-selection path.
func (d *Device) AcceptsDeviceUpdate(changes map[string]interface{}) bool {
	return d.inputs.accepts(changes)
}

// BindRunObserver attaches the engine's run recorder to this published
// generation. It is observational only and must be called before publication.
func (d *Device) BindRunObserver(observer RunObserver) {
	d.runObserver = observer
}

// BindIntegrationSignals attaches the integration signal reader used by integration triggers,
// conditions and notification placeholders in every run context of this published generation.
// It is wiring only and must be called before publication; clones are rebound on publish.
func (d *Device) BindIntegrationSignals(source IntegrationSignalSource) {
	d.integrationSignals = source
}

// recordRun reports one executed trigger. A nil observer is a no-op so unit
// tests and unpublished recipes never require a recorder.
func (d *Device) recordRun(triggerName string, origin AutomationOrigin, outcome AutomationOutcome, err error) {
	if d.runObserver == nil {
		return
	}
	d.runObserver.Record(AutomationRun{
		AutomationID: d.Id,
		TriggerName:  triggerName,
		Origin:       origin,
		Outcome:      outcome,
		Error:        runErrorText(err),
	})
}

// runOutcome maps an execution error to the recorded outcome.
func runOutcome(err error) AutomationOutcome {
	if err != nil {
		return AutomationOutcomeFailure
	}
	return AutomationOutcomeSuccess
}
