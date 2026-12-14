package automations

import (
	"encoding/json"
	"errors"
	"fmt"
)

// AutomationStatus is the inventory publication state of a stored recipe.
type AutomationStatus string

const (
	// AutomationReady means the recipe configured and is the active generation.
	AutomationReady AutomationStatus = "ready"
	// AutomationMissingDevice means the recipe's host device is absent.
	AutomationMissingDevice AutomationStatus = "missing-device"
	// AutomationUnavailable means the recipe failed to configure for another reason.
	AutomationUnavailable AutomationStatus = "unavailable"
	// automationDisabled is internal: a disabled host stays retired (spec 075)
	// and is deliberately omitted from the inventory.
	automationDisabled AutomationStatus = "disabled"
)

// maxInventoryIssueRunes bounds the diagnostic text sent to the browser.
const maxInventoryIssueRunes = 300

// AutomationInventory is one stored recipe plus its publication status. It
// flattens the automation payload on the wire and adds status/issue. Unready
// recipes are informational only and are never executable.
type AutomationInventory struct {
	Automation Automation
	Status     AutomationStatus
	Issue      string
	// Run is the optional bounded run summary, present only when records exist.
	Run *AutomationRunSummary
}

// MarshalJSON flattens the automation fields and adds status/issue so existing
// clients can keep reading the automation object while new clients see status.
func (i AutomationInventory) MarshalJSON() ([]byte, error) {
	if i.Automation == nil {
		return nil, errors.New("automation inventory entry has no automation")
	}
	payload, err := json.Marshal(i.Automation)
	if err != nil {
		return nil, err
	}
	item := make(map[string]json.RawMessage)
	if err := json.Unmarshal(payload, &item); err != nil {
		return nil, err
	}
	if item == nil {
		return nil, errors.New("automation inventory entry did not marshal to an object")
	}
	status, err := json.Marshal(i.Status)
	if err != nil {
		return nil, err
	}
	item["status"] = status
	if i.Issue != "" {
		issue, err := json.Marshal(i.Issue)
		if err != nil {
			return nil, err
		}
		item["issue"] = issue
	}
	if i.Run != nil && i.Run.Total > 0 {
		summary, err := json.Marshal(i.Run)
		if err != nil {
			return nil, err
		}
		item["run"] = summary
	}
	return json.Marshal(item)
}

// automationRejection is the engine's snapshot of a stored recipe that could
// not be published. It is guarded by readyMu together with the ready map.
type automationRejection struct {
	automation Automation
	status     AutomationStatus
	issue      string
}

// newAutomationRejection classifies a Configure failure for the inventory.
func newAutomationRejection(automation Automation, err error) automationRejection {
	rejection := automationRejection{
		automation: automation,
		status:     AutomationUnavailable,
		issue:      boundedIssue(err),
	}
	switch {
	case errors.Is(err, ErrAutomationSourceMissing):
		rejection.status = AutomationMissingDevice
		rejection.issue = fmt.Sprintf("Source device %s is not in the bridge inventory.", automation.GetId())
	case errors.Is(err, ErrAutomationSourceDisabled):
		rejection.status = automationDisabled
		rejection.issue = "Source device is disabled; the automation is retired."
	}
	return rejection
}

// boundedIssue removes control characters and caps diagnostic text.
func boundedIssue(err error) string {
	if err == nil {
		return ""
	}
	text := sanitizeRunError(err.Error())
	runes := []rune(text)
	if len(runes) > maxInventoryIssueRunes {
		return string(runes[:maxInventoryIssueRunes])
	}
	return text
}
