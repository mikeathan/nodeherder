package automations

import (
	"encoding/json"
	"errors"
	"fmt"
	"node-herder/internal/mqtt"
	"node-herder/internal/services"
	"node-herder/models/devices"
	integrationmodel "node-herder/models/integrations"
	"node-herder/utils"
	"node-herder/utils/storage"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

var ErrAutomationUpdateInProgress = errors.New("automation update already in progress")

type Engine interface { // TODO: might need to move it to Models????
	HandleDevice(device *devices.Device, payload map[string]interface{})
	HandleIntegrationPublication(event IntegrationPublication)
	RevalidateIntegrationReferences(instanceID string, removed bool)
	HandleManual(automationID string, triggerName string) error
	Add(automation Automation) error
	Delete(id string) error
	DeleteTrigger(id string, triggerId int) error
	Initialize()
	Initialized() bool
	Load(id string) (Automation, error)
	IsAutomationEnabled(id string) bool
	GetAllTriggers() []Automation
	GetInventory() []AutomationInventory
	Retarget(fromID string, automation Automation) error
	History(automationID string) []AutomationRun
	HistoryGeneration(automationID string) uint64
	HistorySnapshot(automationID string) ([]AutomationRun, uint64)
	ClearHistorySnapshot(automationID string) ([]AutomationRun, uint64, uint64, error)
	ClearHistory(automationID string) error
	ClearAllHistorySnapshot() (AutomationHistoryClearResult, error)
	HistoryTotals() (runs, automations int)
	WithStorage(storage storage.Storage[Automation])
}

// EngineOption customises engine construction (functional options keep
// the existing positional constructor compatible for current callers).
type EngineOption func(*AutomationEngine)

// WithNotifier injects the outbound-notification sender bound into every
// published NotifyAction (spec 105). Nil leaves notify actions unbound —
// their execution then fails loudly instead of dropping messages silently.
func WithNotifier(sender NotificationSender) EngineOption {
	return func(e *AutomationEngine) { e.notifier = sender }
}

// WithIntegrationSignals injects the runtime reader used by integration triggers, conditions
// and notification placeholders. Without it, recipes containing integration references fail
// publish validation loudly while existing device/sun/notify recipes keep working.
func WithIntegrationSignals(source IntegrationSignalSource) EngineOption {
	return func(e *AutomationEngine) { e.integrationSignals = source }
}

// WithRunHistory replaces the engine's default recorder. The controller uses
// this to install a recorder whose observer broadcasts live run events.
func WithRunHistory(history *RunHistory) EngineOption {
	return func(e *AutomationEngine) {
		if history != nil {
			e.runHistory = history
		}
	}
}

type AutomationEngine struct {
	mqttClient mqtt.MqttClient
	registrar  services.DeviceRegistrar
	storage    storage.Storage[Automation]
	handlers   []AutomationHandler
	notifier   NotificationSender
	// integrationSignals resolves fresh capability signals for integration recipe features.
	integrationSignals IntegrationSignalSource
	// integrationBaselineMu guards the bounded in-memory first-observation baselines keyed by
	// automation, trigger index, instance and signal. They are never persisted.
	integrationBaselineMu sync.Mutex
	integrationBaselines  map[integrationBaselineKey]integrationmodel.SignalValue
	// Storage owns recipes; ready is the single source for published runtime reads.
	// rejected records stored recipes that failed to configure; it is guarded by
	// readyMu so inventory reads see one consistent generation.
	readyMu    sync.RWMutex
	ready      map[string]Automation
	rejected   map[string]automationRejection
	runHistory *RunHistory
	updateMu   sync.Mutex
	// A reload requested while updateMu is owned is deferred, never dropped.
	reloadPending atomic.Bool
	// initialized records that at least one storage reload completed (successfully
	// or with a storage error), so harnesses can wait for bridge-triggered setup.
	initialized atomic.Bool
}

// NewEngine builds the automation engine over the DATA_DIR recipe store
// (spec 106). Options inject publish-time concerns such as the outbound
// notification sender; without WithNotifier, notify actions stay unbound
// and fail loudly when executed rather than dropping messages silently.
func NewEngine(handlerFactory []AutomationHandler, registrar services.DeviceRegistrar, mqtt mqtt.MqttClient, opts ...EngineOption) *AutomationEngine {

	serializer := NewAutomationSerialiser()
	storage := storage.NewJsonDiskStorage(AutomationsDir(), nil, serializer.Unmarshal)

	engine := &AutomationEngine{
		mqttClient:           mqtt,
		registrar:            registrar,
		storage:              storage,
		handlers:             handlerFactory,
		ready:                make(map[string]Automation),
		rejected:             make(map[string]automationRejection),
		runHistory:           NewRunHistory(),
		integrationBaselines: make(map[integrationBaselineKey]integrationmodel.SignalValue),
	}
	for _, opt := range opts {
		opt(engine)
	}
	return engine

}

func (a *AutomationEngine) WithStorage(storage storage.Storage[Automation]) {
	// Wiring only, before concurrent use.
	a.storage = storage
}

func (a *AutomationEngine) IsAutomationEnabled(id string) bool {
	automation, err := a.Load(id)
	if err == nil {
		return automation.IsEnabled()
	}

	return false
}

// ShouldEvaluateDevice uses the currently published generation's derived index.
// Replacement publishes recipe and index together under the existing ready lock.
func (a *AutomationEngine) ShouldEvaluateDevice(id string, changes map[string]interface{}) bool {
	automation, err := a.Load(id)
	if err != nil || !automation.IsEnabled() {
		return false
	}
	return acceptsDeviceUpdate(automation, changes)
}

// HandleDevice validates selection at the execution boundary too. Seed/direct
// callers bypass the service prefilter, and a recipe may change after that check.
func (a *AutomationEngine) HandleDevice(device *devices.Device, payload map[string]interface{}) {
	automation, err := a.Load(device.Id)
	if err == nil && automation.IsEnabled() && acceptsDeviceUpdate(automation, payload) {
		automation.Evaluate(NewDeviceEvent(device, payload))
	}
}

func (a *AutomationEngine) HandleManual(automationID string, triggerName string) error {
	automation, err := a.Load(automationID)
	if err != nil {
		return err
	}

	if !automation.IsEnabled() {
		return errors.New("automation is disabled")
	}

	device, err := a.registrar.LookupById(automationID)
	if err != nil {
		utils.LogErrorf("Failed to lookup device with id %s. Error=%s", automationID, err.Error())
		return err
	}

	return automation.EvaluateTrigger(NewManualEvent(device), triggerName)
}

func (a *AutomationEngine) GetAllTriggers() []Automation {
	a.readyMu.RLock()
	defer a.readyMu.RUnlock()
	ids := make([]string, 0, len(a.ready))
	for id := range a.ready {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	all := make([]Automation, 0, len(ids))
	for _, id := range ids {
		all = append(all, a.ready[id])
	}
	return all
}

// GetInventory returns every stored recipe that is not intentionally retired,
// including recipes that failed to configure. Ready generations win over any
// stale rejection for the same id. The result is sorted by automation id and is
// safe to marshal directly to the browser.
func (a *AutomationEngine) GetInventory() []AutomationInventory {
	a.readyMu.RLock()
	ready := make(map[string]Automation, len(a.ready))
	for id, automation := range a.ready {
		ready[id] = automation
	}
	rejected := make(map[string]automationRejection, len(a.rejected))
	for id, rejection := range a.rejected {
		rejected[id] = rejection
	}
	a.readyMu.RUnlock()

	ids := make([]string, 0, len(ready)+len(rejected))
	for id := range ready {
		ids = append(ids, id)
	}
	for id := range rejected {
		if _, ok := ready[id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	inventory := make([]AutomationInventory, 0, len(ids))
	for _, id := range ids {
		var run *AutomationRunSummary
		if summary := a.runHistory.Summary(id); summary.Total > 0 {
			run = &summary
		}
		if automation, ok := ready[id]; ok {
			inventory = append(inventory, AutomationInventory{
				Automation: automation,
				Status:     AutomationReady,
				Run:        run,
			})
			continue
		}
		rejection := rejected[id]
		if rejection.status == automationDisabled {
			continue
		}
		inventory = append(inventory, AutomationInventory{
			Automation: rejection.automation,
			Status:     rejection.status,
			Issue:      rejection.issue,
			Run:        run,
		})
	}
	return inventory
}

// History returns a copy of one automation's bounded run records.
func (a *AutomationEngine) History(automationID string) []AutomationRun {
	return a.runHistory.List(automationID)
}

// HistoryGeneration returns the current generation for one automation's history.
func (a *AutomationEngine) HistoryGeneration(automationID string) uint64 {
	return a.runHistory.Generation(automationID)
}

// HistorySnapshot returns bounded records and their generation atomically.
func (a *AutomationEngine) HistorySnapshot(automationID string) ([]AutomationRun, uint64) {
	return a.runHistory.Snapshot(automationID)
}

// ClearHistorySnapshot clears one automation's history and returns the empty
// snapshot with its new generation atomically. A persistence failure restores
// the prior state and is returned to the caller.
func (a *AutomationEngine) ClearHistorySnapshot(automationID string) ([]AutomationRun, uint64, uint64, error) {
	return a.runHistory.ClearSnapshot(automationID)
}

// ClearHistory removes one automation's run records and returns any persistence
// error after restoring the prior state.
func (a *AutomationEngine) ClearHistory(automationID string) error {
	return a.runHistory.Clear(automationID)
}

// ClearAllHistorySnapshot clears every automation's history and returns removed
// counts plus new generations for connected views.
func (a *AutomationEngine) ClearAllHistorySnapshot() (AutomationHistoryClearResult, error) {
	return a.runHistory.ClearAllSnapshot()
}

// HistoryTotals returns the retained run count and automations with records,
// independent of which recipes are currently published in the inventory.
func (a *AutomationEngine) HistoryTotals() (runs, automations int) {
	return a.runHistory.Totals()
}

func (a *AutomationEngine) Load(id string) (Automation, error) {
	a.readyMu.RLock()
	defer a.readyMu.RUnlock()
	if automation, ok := a.ready[id]; ok {
		return automation, nil
	}
	return nil, fmt.Errorf("automation %s is not ready", id)
}

func (a *AutomationEngine) withUpdate(update func() error) error {
	if !a.updateMu.TryLock() {
		return ErrAutomationUpdateInProgress
	}
	defer a.runPendingReload()
	defer a.updateMu.Unlock()
	return update()
}

// runPendingReload runs requested reloads unless another owner holds the gate;
// that owner observes the request after releasing it.
func (a *AutomationEngine) runPendingReload() {
	for a.reloadPending.Load() && a.updateMu.TryLock() {
		if a.reloadPending.Swap(false) {
			if err := a.reload(); err != nil {
				utils.LogErrorf("Load automations failed: %v", err)
			}
		}
		a.updateMu.Unlock()
	}
}

func (a *AutomationEngine) Add(automation Automation) error {
	return a.withUpdate(func() error { return a.publishAutomation(automation, true) })
}

func (a *AutomationEngine) DeleteTrigger(id string, triggerId int) error {
	return a.withUpdate(func() error {
		automation, err := a.Load(id)
		if err != nil {
			return err
		}

		if triggerId < 0 || triggerId >= len(automation.GetTriggers()) {
			return errors.New("trigger index out of bounds")
		}

		// Edit an unpublished recipe, never the currently executing generation.
		automation, err = cloneAutomation(automation)
		if err != nil {
			return err
		}
		if err := automation.RemoveTrigger(triggerId); err != nil {
			return err
		}

		return a.publishAutomation(automation, true)
	})
}

func (a *AutomationEngine) Delete(id string) error {
	return a.withUpdate(func() error {
		if err := a.removeAutomation(id, true); err != nil {
			return err
		}
		a.runHistory.Remove(id)
		return nil
	})
}

// Initialize never blocks: while another update owns the gate, the reload is
// deferred until that owner releases it.
func (a *AutomationEngine) Initialize() {
	a.reloadPending.Store(true)
	a.runPendingReload()
}

// Initialized reports whether a storage reload has completed at least once.
// Reloads triggered by bridge registration run on the asynchronous bridge lane;
// callers such as the hub harness can wait for that setup before acting.
func (a *AutomationEngine) Initialized() bool {
	return a.initialized.Load()
}

func (a *AutomationEngine) reload() error {
	defer a.initialized.Store(true)
	utils.LogInfof("Initialize automations")
	automations, err := a.storage.Initialize()
	if err != nil {
		return err
	}

	seen := make(map[string]bool, len(automations))
	for _, automation := range automations {
		id := automation.GetId()
		seen[id] = true
		err := a.publishAutomation(automation, false)
		if err != nil {
			a.recordRejection(automation, err)
			utils.LogErrorf("configure automation id %s failed. Error=%s", id, err.Error())
			continue
		}
		a.clearRejection(id)
	}
	// A recipe removed outside the engine (file deletion, restore) must not leave a
	// stale inventory entry behind.
	a.readyMu.Lock()
	var removedRejected []string
	for id := range a.rejected {
		if !seen[id] {
			delete(a.rejected, id)
			removedRejected = append(removedRejected, id)
		}
	}
	a.readyMu.Unlock()
	for _, id := range removedRejected {
		a.runHistory.Remove(id)
	}
	for _, old := range a.GetAllTriggers() {
		id := old.GetId()
		if !seen[id] {
			if err := a.removeAutomation(id, false); err != nil {
				utils.LogErrorf("remove automation %s failed: %v", id, err)
			}
			a.runHistory.Remove(id)
		}
	}
	return nil
}

func cloneAutomation(automation Automation) (Automation, error) {
	data, err := json.Marshal(automation)
	if err != nil {
		return nil, err
	}
	serializer := NewAutomationSerialiser()
	return serializer.Unmarshal(data)
}

func (a *AutomationEngine) publishAutomation(automation Automation, persist bool) error {
	if automation == nil {
		return errors.New("automation is required")
	}
	// Test/in-memory storage may reload the very same instance. Disk creates fresh
	// instances; only clone here when the caller supplied the published object.
	if old, err := a.Load(automation.GetId()); err == nil && old == automation {
		var err error
		automation, err = cloneAutomation(automation)
		if err != nil {
			return err
		}
	}
	if err := automation.Configure(a.registrar, a.mqttClient); err != nil {
		if errors.Is(err, ErrAutomationSourceDisabled) {
			id := automation.GetId()
			// Disable is authoritative: cleanup rollback must not restore execution.
			// Keep the recipe so a later successful reload can re-enable this ID.
			a.readyMu.Lock()
			delete(a.ready, id)
			a.readyMu.Unlock()
			if cleanupErr := a.removeAutomation(id, false); cleanupErr != nil {
				return errors.Join(err, fmt.Errorf("retire disabled automation: %w", cleanupErr))
			}
		}
		return err
	}
	// Integration references and notify placeholders are validated against capability-owned
	// descriptors before publication; recipes without them are unaffected when no source exists.
	if err := validateAutomationIntegrations(automation, a.integrationSignals); err != nil {
		return err
	}
	// Bind outbound notifications onto this exact generation (post-clone,
	// post-Configure): notify actions carry no sender through JSON.
	bindNotifier(automation, a.notifier)
	bindIntegrationSignals(automation, a.integrationSignals)
	// Bind the run recorder onto the published generation. Recording is
	// observational and happens after execution returns.
	bindRunObserver(automation, a.runHistory)
	id := automation.GetId()
	if err := a.changeHandlers(automation, func() error {
		if persist {
			if err := a.storage.Store(id, automation); err != nil {
				return fmt.Errorf("save automation: %w", err)
			}
		}
		a.readyMu.Lock()
		a.ready[id] = automation
		delete(a.rejected, id)
		a.readyMu.Unlock()
		return nil
	}); err != nil {
		return err
	}
	a.resetIntegrationBaselines(id)
	return nil
}

func (a *AutomationEngine) removeAutomation(id string, persist bool) error {
	// An empty recipe prepares removal of this ID's handler resources.
	if err := a.changeHandlers(NewDevice(id), func() error {
		if persist {
			if err := a.storage.Delete(id); err != nil {
				return fmt.Errorf("delete automation: %w", err)
			}
		}
		a.readyMu.Lock()
		delete(a.ready, id)
		delete(a.rejected, id)
		a.readyMu.Unlock()
		return nil
	}); err != nil {
		return err
	}
	a.resetIntegrationBaselines(id)
	return nil
}

// bindRunObserver attaches the engine recorder to the published generation.
func bindRunObserver(automation Automation, observer RunObserver) {
	if observer == nil {
		return
	}
	if bindable, ok := automation.(interface {
		BindRunObserver(RunObserver)
	}); ok {
		bindable.BindRunObserver(observer)
	}
}

// recordRejection keeps an inactive stored recipe visible in the inventory.
// An active generation is never replaced by a failed reload attempt.
func (a *AutomationEngine) recordRejection(automation Automation, err error) {
	if automation == nil || err == nil {
		return
	}
	id := automation.GetId()
	a.readyMu.Lock()
	defer a.readyMu.Unlock()
	if _, ok := a.ready[id]; ok {
		return
	}
	a.rejected[id] = newAutomationRejection(automation, err)
}

func (a *AutomationEngine) clearRejection(id string) {
	a.readyMu.Lock()
	delete(a.rejected, id)
	a.readyMu.Unlock()
}

// rejectionStatus reports the current inventory status for an inactive recipe.
func (a *AutomationEngine) rejectionStatus(id string) (AutomationStatus, bool) {
	a.readyMu.RLock()
	defer a.readyMu.RUnlock()
	rejection, ok := a.rejected[id]
	return rejection.status, ok
}

// Retarget moves an inactive stored recipe to a replacement host device. It
// validates the target and every host-property reference, forces the moved
// recipe disabled, writes the new file before deleting the old one, and rolls
// back the new generation if the old file cannot be removed. The operation is
// serialised with saves by the engine update gate.
func (a *AutomationEngine) Retarget(fromID string, automation Automation) error {
	return a.withUpdate(func() error {
		if fromID == "" {
			return errors.New("re-target requires a source automation id")
		}
		if automation == nil {
			return errors.New("re-target requires an automation")
		}
		newID := automation.GetId()
		if newID == "" {
			return errors.New("re-target requires a replacement device id")
		}
		if newID == fromID {
			return errors.New("re-target requires a different replacement device")
		}
		// Validate and publish a private copy so a failed move cannot mutate the
		// caller's draft or published object.
		automation, err := cloneAutomation(automation)
		if err != nil {
			return fmt.Errorf("clone replacement recipe: %w", err)
		}
		if _, err := a.Load(fromID); err == nil {
			return errors.New("automation is active; edit it in place instead")
		}
		status, rejected := a.rejectionStatus(fromID)
		if rejected && status == automationDisabled {
			return errors.New("source automation is retired because its device is disabled")
		}
		if !rejected || status != AutomationMissingDevice {
			return errors.New("re-target requires an automation whose source device is missing")
		}
		if _, err := a.storage.Load(fromID); err != nil {
			return fmt.Errorf("source automation %s not found", fromID)
		}
		if _, err := a.storage.Load(newID); err == nil {
			return fmt.Errorf("device %s already has an automation", newID)
		}
		if _, err := a.Load(newID); err == nil {
			return fmt.Errorf("device %s already has an automation", newID)
		}
		bridgeInfo, err := a.registrar.FindBridgeInfo(newID)
		if err != nil {
			return fmt.Errorf("replacement device %s not found", newID)
		}
		if bridgeInfo != nil && bridgeInfo.Disabled {
			return fmt.Errorf("replacement device %s is disabled", newID)
		}
		device, err := a.registrar.LookupById(newID)
		if err != nil {
			return fmt.Errorf("replacement device %s not found", newID)
		}
		if err := validateRecipeHost(device, automation); err != nil {
			return err
		}

		// A different model may interpret the same property names differently;
		// the user must review and enable the moved recipe explicitly.
		automation.SetEnabled(false)
		if err := a.publishAutomation(automation, true); err != nil {
			return err
		}
		if err := a.removeAutomation(fromID, true); err != nil {
			// Keep the new generation from running while the old file is still
			// present. A failed rollback is visible on the next reload.
			if rollbackErr := a.removeAutomation(newID, true); rollbackErr != nil {
				utils.LogErrorf("re-target rollback failed for %s -> %s: %v; new recipe: %v", fromID, newID, err, rollbackErr)
				return errors.Join(err, fmt.Errorf("rollback re-target: %w", rollbackErr))
			}
			return err
		}
		a.clearRejection(fromID)
		a.clearRejection(newID)
		a.runHistory.Remove(fromID)
		a.runHistory.Remove(newID)
		return nil
	})
}

// validateRecipeHost verifies that every device-trigger and expose-condition
// reference exists on the replacement host. Existence is necessary; semantic
// equivalence between models remains a user review (spec 107 Q-04).
func validateRecipeHost(device *devices.Device, automation Automation) error {
	if device == nil {
		return errors.New("replacement device is required")
	}
	seen := make(map[string]bool)
	missing := make([]string, 0)
	add := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		missing = append(missing, name)
	}
	for i, trigger := range automation.GetTriggers() {
		if trigger == nil {
			return fmt.Errorf("trigger %d is empty", i+1)
		}
		// Sun and integration triggers have no device-property primary input; only their
		// expose conditions map to host exposes (integration conditions own their references).
		if _, sun := trigger.(*SunTrigger); !sun {
			if _, integration := trigger.(*IntegrationTrigger); !integration {
				if _, ok := device.GetExpose(trigger.GetName()); !ok {
					add(trigger.GetName())
					if trigger.GetName() == "" {
						add(fmt.Sprintf("trigger %d property", i+1))
					}
				}
			}
		}
		// Sun triggers have no device-property primary input, but their
		// conditions still read host exposes and must map to the new device.
		for _, condition := range trigger.GetConditions() {
			expose, ok := condition.(*ExposeCondition)
			if !ok || expose == nil {
				continue
			}
			if _, ok := device.GetExpose(expose.Name); !ok {
				add(expose.Name)
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if len(missing) > 5 {
		missing = missing[:5]
	}
	return fmt.Errorf("properties not available on %s: %s", device.FriendlyName, strings.Join(missing, ", "))
}

func (a *AutomationEngine) changeHandlers(automation Automation, publish func() error) error {
	changes := make([]AutomationHandlerChange, 0, len(a.handlers))
	complete := false
	defer func() {
		if !complete {
			for i := len(changes) - 1; i >= 0; i-- {
				changes[i].Rollback()
			}
		}
	}()
	for _, handler := range a.handlers {
		change, err := handler.Prepare(automation)
		if err != nil {
			return fmt.Errorf("prepare %s: %w", handler.Type(), err)
		}
		changes = append(changes, change)
	}
	for _, change := range changes {
		if err := change.Activate(); err != nil {
			return err
		}
	}
	if err := publish(); err != nil {
		return err
	}
	complete = true
	for _, change := range changes {
		change.Complete()
	}
	return nil
}

func acceptsDeviceUpdate(automation Automation, changes map[string]interface{}) bool {
	if selector, ok := automation.(interface {
		AcceptsDeviceUpdate(map[string]interface{}) bool
	}); ok {
		return selector.AcceptsDeviceUpdate(changes)
	}
	return true
}
