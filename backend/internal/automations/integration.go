package automations

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"node-herder/models/devices"
	model "node-herder/models/integrations"
	"node-herder/utils"
)

// IntegrationTriggerType starts actions when a fresh projected integration signal changes.
// Like the sun trigger it is a primary input that never accepts device telemetry; the runtime's
// post-commit publication dispatcher or a manual run is its only execution path (spec 068/131).
const IntegrationTriggerType TriggerType = "integration"

// IntegrationConditionType compares one fresh projected integration signal with a typed target.
const IntegrationConditionType ConditionType = "integration"

const (
	// maxIntegrationTokenLength bounds instance and signal identifier tokens.
	maxIntegrationTokenLength = 128
	// maxFormattedIntegrationRunes bounds one rendered placeholder value in notifications.
	maxFormattedIntegrationRunes = 120
	// notifyPlaceholderPrefix and suffix frame the strict notification placeholder grammar.
	notifyPlaceholderPrefix = "{{integration:"
	notifyPlaceholderSuffix = "}}"
)

// IntegrationSignalSource is the narrow read boundary automations use for capability-owned
// integration signals. Runtime implements it; tests inject fakes. SignalDescriptors describes
// one instance's capability, ReadSignal reads its current fresh projection, and
// ReadResourceSignal reads a specific published snapshot used as the triggering overlay.
type IntegrationSignalSource interface {
	SignalDescriptors(instanceID string) ([]model.SignalDescriptor, error)
	ReadSignal(instanceID, signal string) (model.SignalValue, bool, error)
	ReadResourceSignal(instanceID string, resource model.Resource, signal string) (model.SignalValue, bool, error)
}

// IntegrationPublication is the engine-facing view of one committed snapshot publication.
type IntegrationPublication struct {
	InstanceID      string
	ContractVersion string
	Revision        uint64
	Resource        model.Resource
	At              time.Time
}

// IntegrationTrigger starts from a capability-owned scalar signal on a configured integration
// instance. Name is the stable composite "<instanceID>/<signal>" used for run history and
// manual trigger matching. It carries no device payload semantics.
type IntegrationTrigger struct {
	BaseTrigger
	InstanceID string `json:"instanceId"`
	Signal     string `json:"signal"`
}

// NewIntegrationTrigger builds an integration trigger for the editor/wire default shape.
func NewIntegrationTrigger(instanceID, signal string) *IntegrationTrigger {
	return &IntegrationTrigger{
		BaseTrigger: BaseTrigger{
			Type:       IntegrationTriggerType,
			Name:       integrationTriggerName(instanceID, signal),
			Conditions: []Condition{},
			Actions:    []MqttAction{},
		},
		InstanceID: instanceID,
		Signal:     signal,
	}
}

// UnmarshalJSON decodes base trigger fields through the registry-aware decoder, then reads the
// integration fields BaseTrigger does not know about (mirroring SunTrigger).
func (t *IntegrationTrigger) UnmarshalJSON(data []byte) error {
	if err := t.BaseTrigger.UnmarshalJSON(data); err != nil {
		return err
	}
	var extra struct {
		InstanceID string `json:"instanceId"`
		Signal     string `json:"signal"`
	}
	if err := json.Unmarshal(data, &extra); err != nil {
		return fmt.Errorf("unmarshal integration trigger fields: %w", err)
	}
	t.InstanceID = extra.InstanceID
	t.Signal = extra.Signal
	return nil
}

// AffectedBy always returns false: device telemetry never selects an integration trigger. Only
// a committed integration publication or a manual run can execute it (spec 068/131).
func (t *IntegrationTrigger) AffectedBy(AutomationContext, map[string]interface{}) bool {
	return false
}

// Process validates the trigger's identifier fields and fresh signal availability, applies the
// shared condition gate without a device value-change guard, and executes actions in order.
// Publication events and manual runs both require the referenced signal to resolve freshly.
func (t *IntegrationTrigger) Process(ctx AutomationContext) error {
	if err := validateIntegrationTriggerFields(t); err != nil {
		return err
	}
	resolver, ok := ctx.(integrationSignalResolver)
	if !ok {
		return errors.New("integration signals are unavailable")
	}
	_, _, available := resolver.integrationSignal(t.InstanceID, t.Signal)
	if !available {
		return errors.New("integration signal is unavailable")
	}
	if !conditionsPermitExecution(t.Conditions, t.Actions, t.GetName(), ctx, conditionPolicy{
		allowWithoutConditions: true,
		requireValueChange:     false,
	}) {
		return nil
	}
	return t.executeActions(ctx)
}

// IntegrationCondition compares one integration signal value with a typed target. It is false
// for any missing, stale, unavailable, wrong-kind or mismatched value; unknown never passes.
type IntegrationCondition struct {
	BaseCondition
	InstanceID string `json:"instanceId"`
	Signal     string `json:"signal"`
	Value      any    `json:"value"`
}

// DependsOn reports false: integration conditions have no device-payload dependency.
func (c *IntegrationCondition) DependsOn(string) bool { return false }

// HasValueChanged is always true; integration conditions do not use the device-trigger
// automation-written state guard.
func (c *IntegrationCondition) HasValueChanged(string, AutomationContext) bool { return true }

// Evaluate resolves the signal through the run context and compares it with the typed target.
func (c *IntegrationCondition) Evaluate(ctx AutomationContext) bool {
	resolver, ok := ctx.(integrationSignalResolver)
	if !ok {
		return false
	}
	descriptor, value, available := resolver.integrationSignal(c.InstanceID, c.Signal)
	if !available {
		return false
	}
	matched, err := compareIntegrationSignal(descriptor, value, c.EqualityOperator, c.Value)
	return err == nil && matched
}

// GetType identifies the integration condition in the condition registry.
func (c *IntegrationCondition) GetType() ConditionType { return IntegrationConditionType }

// integrationSignalResolver is implemented by runContext; it overlays the triggering snapshot
// for one instance over the live fresh runtime read used for other references.
type integrationSignalResolver interface {
	integrationSignal(instanceID, signal string) (model.SignalDescriptor, model.SignalValue, bool)
}

func integrationTriggerName(instanceID, signal string) string {
	return instanceID + "/" + signal
}

func validIntegrationToken(value string) bool {
	if value == "" || len(value) > maxIntegrationTokenLength || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
		switch r {
		case '/', ':', '{', '}':
			return false
		}
	}
	return true
}

func validateIntegrationTriggerFields(trigger *IntegrationTrigger) error {
	if trigger == nil {
		return errors.New("integration trigger is required")
	}
	if !validIntegrationToken(trigger.InstanceID) || !validIntegrationToken(trigger.Signal) {
		return errors.New("integration trigger has an invalid instance or signal")
	}
	if trigger.Name != integrationTriggerName(trigger.InstanceID, trigger.Signal) {
		return errors.New("integration trigger name does not match its instance and signal")
	}
	return nil
}

func validateIntegrationConditionFields(condition *IntegrationCondition) error {
	if condition == nil {
		return errors.New("integration condition is required")
	}
	if !validIntegrationToken(condition.InstanceID) || !validIntegrationToken(condition.Signal) {
		return errors.New("integration condition has an invalid instance or signal")
	}
	return nil
}

func findSignalDescriptor(descriptors []model.SignalDescriptor, signal string) (model.SignalDescriptor, bool) {
	for _, descriptor := range descriptors {
		if descriptor.ID == signal {
			return descriptor, true
		}
	}
	return model.SignalDescriptor{}, false
}

// validateIntegrationConditionDefinition validates a condition target against its descriptor.
func validateIntegrationConditionDefinition(descriptor model.SignalDescriptor, equality utils.EqualityOperator, target any) error {
	switch descriptor.Kind {
	case model.SignalKindNumber:
		if !knownComparisonOperator(equality) {
			return fmt.Errorf("unsupported comparison operator %q", equality)
		}
		if _, err := numericTarget(target); err != nil {
			return err
		}
	case model.SignalKindEnum:
		_, ok := descriptorOption(descriptor, target)
		if !ok {
			return errors.New("value is not an allowed option for this signal")
		}
		if equality != utils.Equals && !descriptor.Ordered {
			return errors.New("ordered comparison is not available for this signal")
		}
		if !knownComparisonOperator(equality) {
			return fmt.Errorf("unsupported comparison operator %q", equality)
		}
	default:
		return errors.New("unsupported signal kind")
	}
	return nil
}

func knownComparisonOperator(operator utils.EqualityOperator) bool {
	switch operator {
	case utils.Equals, utils.LessThan, utils.LessThanEqual, utils.GreaterThan, utils.GreaterThanEqual:
		return true
	default:
		return false
	}
}

func numericTarget(value any) (float64, error) {
	var number float64
	switch typed := value.(type) {
	case float64:
		number = typed
	case float32:
		number = float64(typed)
	case int:
		number = float64(typed)
	case int64:
		number = float64(typed)
	case uint:
		number = float64(typed)
	case uint64:
		number = float64(typed)
	default:
		return 0, errors.New("value must be a number for this signal")
	}
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, errors.New("value must be finite")
	}
	return number, nil
}

func descriptorOption(descriptor model.SignalDescriptor, target any) (model.SignalOption, bool) {
	text, ok := target.(string)
	if !ok || text == "" {
		return model.SignalOption{}, false
	}
	for _, option := range descriptor.Options {
		if option.Value == text {
			return option, true
		}
	}
	return model.SignalOption{}, false
}

// compareIntegrationSignal evaluates a typed signal value against a condition target. It is
// shared by publish-time validation tests and runtime condition evaluation. Missing/wrong-kind
// values and unranked ordered comparisons fail rather than guessing.
func compareIntegrationSignal(descriptor model.SignalDescriptor, value model.SignalValue, equality utils.EqualityOperator, target any) (bool, error) {
	if value.Kind != descriptor.Kind || !knownComparisonOperator(equality) {
		return false, errors.New("signal value does not match its descriptor")
	}
	switch descriptor.Kind {
	case model.SignalKindNumber:
		if value.Number == nil || math.IsNaN(*value.Number) || math.IsInf(*value.Number, 0) {
			return false, errors.New("signal number is missing or invalid")
		}
		targetNumber, err := numericTarget(target)
		if err != nil {
			return false, err
		}
		actual := *value.Number
		switch equality {
		case utils.Equals:
			return actual == targetNumber, nil
		case utils.LessThan:
			return actual < targetNumber, nil
		case utils.LessThanEqual:
			return actual <= targetNumber, nil
		case utils.GreaterThan:
			return actual > targetNumber, nil
		case utils.GreaterThanEqual:
			return actual >= targetNumber, nil
		}
	case model.SignalKindEnum:
		actualOption, ok := descriptorOption(descriptor, value.Text)
		if !ok || value.Text == "" {
			return false, errors.New("signal value is not a declared option")
		}
		targetOption, ok := descriptorOption(descriptor, target)
		if !ok {
			return false, errors.New("target is not a declared option")
		}
		if equality == utils.Equals {
			return actualOption.Value == targetOption.Value, nil
		}
		if !descriptor.Ordered || actualOption.Rank == nil || targetOption.Rank == nil {
			return false, errors.New("ordered comparison is unavailable")
		}
		switch equality {
		case utils.LessThan:
			return *actualOption.Rank < *targetOption.Rank, nil
		case utils.LessThanEqual:
			return *actualOption.Rank <= *targetOption.Rank, nil
		case utils.GreaterThan:
			return *actualOption.Rank > *targetOption.Rank, nil
		case utils.GreaterThanEqual:
			return *actualOption.Rank >= *targetOption.Rank, nil
		}
	}
	return false, errors.New("unsupported signal comparison")
}

func formatIntegrationSignal(descriptor model.SignalDescriptor, value model.SignalValue) (string, error) {
	if value.Kind != descriptor.Kind {
		return "", errors.New("signal value does not match its descriptor")
	}
	var rendered string
	switch descriptor.Kind {
	case model.SignalKindNumber:
		if value.Number == nil || math.IsNaN(*value.Number) || math.IsInf(*value.Number, 0) {
			return "", errors.New("signal number is missing or invalid")
		}
		rendered = strconv.FormatFloat(*value.Number, 'f', -1, 64)
		if descriptor.Unit != "" {
			// Match the browser unit formatter: percent and degree symbols hug the number,
			// other units such as AQI, km/h, µg/m³ and p/L are spaced.
			if strings.HasPrefix(descriptor.Unit, "%") || strings.HasPrefix(descriptor.Unit, "°") {
				rendered += descriptor.Unit
			} else {
				rendered += " " + descriptor.Unit
			}
		}
	case model.SignalKindEnum:
		option, ok := descriptorOption(descriptor, value.Text)
		if !ok || option.Label == "" {
			return "", errors.New("signal value is not a declared option")
		}
		rendered = option.Label
	default:
		return "", errors.New("unsupported signal kind")
	}
	if utf8.RuneCountInString(rendered) > maxFormattedIntegrationRunes {
		return "", errors.New("integration value is too long to display")
	}
	return rendered, nil
}

// notifyPlaceholder is one parsed location in a notification title/message template.
type notifyPlaceholder struct {
	start, end int
	instanceID string
	signal     string
}

// parseNotifyTemplate scans the reserved placeholder grammar. Every "{{integration:" must
// form a complete {{integration:<instanceID>:<signal>}} token; malformed or open tokens are
// errors so typos cannot be sent as raw braces. Other double-brace text remains literal plain
// text, preserving previously stored notification messages unchanged (spec 131 AC-18).
func parseNotifyTemplate(template string) ([]notifyPlaceholder, error) {
	placeholders := []notifyPlaceholder{}
	for offset := 0; offset < len(template); {
		relative := strings.Index(template[offset:], "{{")
		if relative < 0 {
			break
		}
		start := offset + relative
		if !strings.HasPrefix(template[start:], notifyPlaceholderPrefix) {
			offset = start + 2
			continue
		}
		closeRelative := strings.Index(template[start+2:], notifyPlaceholderSuffix)
		if closeRelative < 0 {
			return nil, errors.New("unclosed notification placeholder")
		}
		closeIndex := start + 2 + closeRelative
		rest := strings.TrimPrefix(template[start+2:closeIndex], "integration:")
		instanceID, signal, found := strings.Cut(rest, ":")
		if !found || strings.Contains(signal, ":") || !validIntegrationToken(instanceID) || !validIntegrationToken(signal) {
			return nil, errors.New("invalid notification placeholder")
		}
		placeholders = append(placeholders, notifyPlaceholder{
			start: start, end: closeIndex + len(notifyPlaceholderSuffix), instanceID: instanceID, signal: signal,
		})
		offset = closeIndex + len(notifyPlaceholderSuffix)
	}
	return placeholders, nil
}

// renderNotifyTemplate replaces every placeholder with a formatted fresh signal value. Any
// unavailable or malformed value fails the whole render so a notification is never sent with
// partial or fabricated values.
func renderNotifyTemplate(template string, ctx AutomationContext) (string, error) {
	placeholders, err := parseNotifyTemplate(template)
	if err != nil {
		return "", err
	}
	if len(placeholders) == 0 {
		return template, nil
	}
	resolver, ok := ctx.(integrationSignalResolver)
	if !ok {
		return "", errors.New("notification integration values are unavailable")
	}
	var builder strings.Builder
	cursor := 0
	for _, placeholder := range placeholders {
		builder.WriteString(template[cursor:placeholder.start])
		descriptor, value, available := resolver.integrationSignal(placeholder.instanceID, placeholder.signal)
		if !available {
			return "", errors.New("notification integration value is unavailable")
		}
		rendered, err := formatIntegrationSignal(descriptor, value)
		if err != nil {
			return "", fmt.Errorf("notification integration value is unavailable: %w", err)
		}
		builder.WriteString(rendered)
		cursor = placeholder.end
	}
	builder.WriteString(template[cursor:])
	return builder.String(), nil
}

// validateAutomationIntegrations checks every integration trigger, condition and notification
// placeholder against the installed catalog at publish time. Recipes without integration
// references stay valid even when no integration service is wired.
func validateAutomationIntegrations(automation Automation, source IntegrationSignalSource) error {
	if automation == nil {
		return nil
	}
	descriptorCache := map[string][]model.SignalDescriptor{}
	descriptorsFor := func(instanceID string) ([]model.SignalDescriptor, error) {
		if cached, ok := descriptorCache[instanceID]; ok {
			return cached, nil
		}
		if source == nil {
			return nil, errors.New("integration signals are unavailable")
		}
		descriptors, err := source.SignalDescriptors(instanceID)
		if err != nil {
			return nil, fmt.Errorf("integration %s is unavailable", instanceID)
		}
		descriptorCache[instanceID] = descriptors
		return descriptors, nil
	}
	checkReference := func(instanceID, signal string) error {
		descriptors, err := descriptorsFor(instanceID)
		if err != nil {
			return err
		}
		if _, ok := findSignalDescriptor(descriptors, signal); !ok {
			return fmt.Errorf("integration signal %q is not available", signal)
		}
		return nil
	}
	for _, trigger := range automation.GetTriggers() {
		if trigger == nil {
			continue
		}
		if integrationTrigger, ok := trigger.(*IntegrationTrigger); ok {
			if err := validateIntegrationTriggerFields(integrationTrigger); err != nil {
				return err
			}
			if err := checkReference(integrationTrigger.InstanceID, integrationTrigger.Signal); err != nil {
				return err
			}
		}
		for _, condition := range trigger.GetConditions() {
			integrationCondition, ok := condition.(*IntegrationCondition)
			if !ok || integrationCondition == nil {
				continue
			}
			if err := validateIntegrationConditionFields(integrationCondition); err != nil {
				return err
			}
			descriptors, err := descriptorsFor(integrationCondition.InstanceID)
			if err != nil {
				return err
			}
			descriptor, ok := findSignalDescriptor(descriptors, integrationCondition.Signal)
			if !ok {
				return fmt.Errorf("integration signal %q is not available", integrationCondition.Signal)
			}
			if err := validateIntegrationConditionDefinition(descriptor, integrationCondition.EqualityOperator, integrationCondition.Value); err != nil {
				return fmt.Errorf("integration condition %q: %w", integrationCondition.Signal, err)
			}
		}
		for _, action := range trigger.GetActions() {
			notify, ok := action.(*NotifyAction)
			if !ok || notify == nil {
				continue
			}
			for _, field := range []string{notify.Title, notify.Message} {
				placeholders, err := parseNotifyTemplate(field)
				if err != nil {
					return fmt.Errorf("notify action template: %w", err)
				}
				for _, placeholder := range placeholders {
					if err := checkReference(placeholder.instanceID, placeholder.signal); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func bindIntegrationSignals(automation Automation, source IntegrationSignalSource) {
	if binder, ok := automation.(interface {
		BindIntegrationSignals(IntegrationSignalSource)
	}); ok {
		binder.BindIntegrationSignals(source)
	}
}

func cloneSignalValue(value model.SignalValue) model.SignalValue {
	if value.Number != nil {
		number := *value.Number
		value.Number = &number
	}
	return value
}

// integrationBaselineKey identifies one configured integration trigger's last observed fresh
// signal. Index is part of the key so two triggers sharing a signal keep independent edges.
type integrationBaselineKey struct {
	automationID string
	triggerIndex int
	instanceID   string
	signal       string
}

// HandleIntegrationPublication evaluates enabled automations whose integration triggers
// reference this instance. Selection is strictly publication-driven (spec 068/131): device
// payloads never reach this path. A trigger seeds its baseline on first fresh observation and
// starts actions once when the typed signal changes; unavailable/stale values are ignored.
func (a *AutomationEngine) HandleIntegrationPublication(event IntegrationPublication) {
	if a == nil || a.integrationSignals == nil || event.InstanceID == "" {
		return
	}
	a.readyMu.RLock()
	candidates := make([]*Device, 0)
	for _, automation := range a.ready {
		device, ok := automation.(*Device)
		if !ok || !device.IsEnabled() {
			continue
		}
		for _, trigger := range device.GetTriggers() {
			integrationTrigger, ok := trigger.(*IntegrationTrigger)
			if ok && integrationTrigger.InstanceID == event.InstanceID {
				candidates = append(candidates, device)
				break
			}
		}
	}
	a.readyMu.RUnlock()
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].GetId() < candidates[j].GetId() })

	for _, device := range candidates {
		if !device.IsEnabled() {
			continue
		}
		var exposes map[string]*devices.Entity
		if a.registrar != nil {
			if host, err := a.registrar.LookupById(device.GetId()); err == nil && host != nil {
				exposes = host.ExposesSnapshot()
			}
		}
		for index, trigger := range device.GetTriggers() {
			integrationTrigger, ok := trigger.(*IntegrationTrigger)
			if !ok || integrationTrigger.InstanceID != event.InstanceID {
				continue
			}
			if err := validateIntegrationTriggerFields(integrationTrigger); err != nil {
				continue
			}
			value, present, err := a.integrationSignals.ReadResourceSignal(event.InstanceID, event.Resource, integrationTrigger.Signal)
			if err != nil || !present {
				continue
			}
			if !a.advanceIntegrationBaseline(device.GetId(), index, integrationTrigger, value) {
				continue
			}
			ctx := newRunContext(device.state, exposes, false, a.integrationSignals, map[string]model.Resource{
				event.InstanceID: event.Resource,
			})
			runErr := integrationTrigger.Process(ctx)
			device.recordRun(integrationTrigger.GetName(), AutomationOriginIntegration, runOutcome(runErr), runErr)
			if runErr != nil {
				utils.LogErrorf("automation %s: %v", device.GetId(), runErr)
			}
		}
	}
}

// advanceIntegrationBaseline records the first fresh observation without firing and reports
// whether a later typed change should start the trigger. Values are cloned so callers cannot
// share mutable numeric pointers with the baseline map.
func (a *AutomationEngine) advanceIntegrationBaseline(automationID string, triggerIndex int, trigger *IntegrationTrigger, value model.SignalValue) bool {
	key := integrationBaselineKey{
		automationID: automationID, triggerIndex: triggerIndex,
		instanceID: trigger.InstanceID, signal: trigger.Signal,
	}
	a.integrationBaselineMu.Lock()
	defer a.integrationBaselineMu.Unlock()
	if a.integrationBaselines == nil {
		a.integrationBaselines = make(map[integrationBaselineKey]model.SignalValue)
	}
	previous, seen := a.integrationBaselines[key]
	if !seen {
		a.integrationBaselines[key] = cloneSignalValue(value)
		return false
	}
	if model.EqualSignalValues(previous, value) {
		return false
	}
	a.integrationBaselines[key] = cloneSignalValue(value)
	return true
}

// resetIntegrationBaselines clears baselines for one automation id, or every automation when
// id is empty (engine reload). Called after a generation publishes or is removed.
func (a *AutomationEngine) resetIntegrationBaselines(automationID string) {
	a.integrationBaselineMu.Lock()
	defer a.integrationBaselineMu.Unlock()
	if automationID == "" {
		a.integrationBaselines = make(map[integrationBaselineKey]model.SignalValue)
		return
	}
	for key := range a.integrationBaselines {
		if key.automationID == automationID {
			delete(a.integrationBaselines, key)
		}
	}
}

// resetIntegrationBaselinesForInstance clears the first-observation memory for one removed
// integration instance across every automation (spec 131 FR-06).
func (a *AutomationEngine) resetIntegrationBaselinesForInstance(instanceID string) {
	a.integrationBaselineMu.Lock()
	defer a.integrationBaselineMu.Unlock()
	for key := range a.integrationBaselines {
		if key.instanceID == instanceID {
			delete(a.integrationBaselines, key)
		}
	}
}

// RevalidateIntegrationReferences reconciles published and rejected recipes after a committed
// integration instance or definition change. A recipe whose reference disappeared becomes
// unready without changing stored JSON; a previously rejected recipe is retried so restoring
// its instance or signal restores readiness. Removed instances also clear trigger baselines.
func (a *AutomationEngine) RevalidateIntegrationReferences(instanceID string, removed bool) {
	if a == nil {
		return
	}
	if removed && instanceID != "" {
		a.resetIntegrationBaselinesForInstance(instanceID)
	}
	// The service observer runs after the integration lock is released; serialize with recipe
	// saves through the existing update gate rather than dropping the reconciliation.
	a.updateMu.Lock()
	defer a.runPendingReload()
	defer a.updateMu.Unlock()

	a.readyMu.RLock()
	ready := make([]Automation, 0, len(a.ready))
	for _, automation := range a.ready {
		if automationReferencesIntegration(automation, instanceID) {
			ready = append(ready, automation)
		}
	}
	rejected := make([]automationRejection, 0, len(a.rejected))
	for _, rejection := range a.rejected {
		if rejection.status != automationDisabled && automationReferencesIntegration(rejection.automation, instanceID) {
			rejected = append(rejected, rejection)
		}
	}
	a.readyMu.RUnlock()

	for _, automation := range ready {
		if err := validateAutomationIntegrations(automation, a.integrationSignals); err == nil {
			continue
		} else {
			id := automation.GetId()
			if removeErr := a.removeAutomation(id, false); removeErr != nil {
				utils.LogErrorf("demote automation %s after integration change failed: %v", id, removeErr)
				continue
			}
			a.recordRejection(automation, err)
		}
	}
	for _, rejection := range rejected {
		automation, err := cloneAutomation(rejection.automation)
		if err != nil {
			utils.LogErrorf("clone rejected automation %s failed: %v", rejection.automation.GetId(), err)
			continue
		}
		if err := a.publishAutomation(automation, false); err != nil {
			a.recordRejection(automation, err)
		}
	}
}

// automationReferencesIntegration reports whether a recipe uses the given integration instance,
// or any integration reference when instanceID is empty.
func automationReferencesIntegration(automation Automation, instanceID string) bool {
	if automation == nil {
		return false
	}
	matches := func(id string) bool {
		return id != "" && (instanceID == "" || id == instanceID)
	}
	for _, trigger := range automation.GetTriggers() {
		if trigger == nil {
			continue
		}
		if integrationTrigger, ok := trigger.(*IntegrationTrigger); ok && matches(integrationTrigger.InstanceID) {
			return true
		}
		for _, condition := range trigger.GetConditions() {
			if integrationCondition, ok := condition.(*IntegrationCondition); ok && matches(integrationCondition.InstanceID) {
				return true
			}
		}
		for _, action := range trigger.GetActions() {
			notify, ok := action.(*NotifyAction)
			if !ok || notify == nil {
				continue
			}
			for _, field := range []string{notify.Title, notify.Message} {
				placeholders, err := parseNotifyTemplate(field)
				if err != nil {
					return true
				}
				for _, placeholder := range placeholders {
					if matches(placeholder.instanceID) {
						return true
					}
				}
			}
		}
	}
	return false
}
