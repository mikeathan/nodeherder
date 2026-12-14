package automations_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"node-herder/internal/automations"
	"node-herder/mocks"
	"node-herder/models/devices"
)

// inventoryRegistrar hides selected device ids to model a re-paired or removed
// host. All other ids resolve through the shared reloadRegistrar fixtures.
type inventoryRegistrar struct {
	reloadRegistrar
	missing  map[string]bool
	disabled map[string]bool
}

func (r *inventoryRegistrar) FindBridgeInfo(id string) (*devices.BridgeInfo, error) {
	if r.missing[id] {
		return nil, fmt.Errorf("bridge id %s not found", id)
	}
	info, err := r.reloadRegistrar.FindBridgeInfo(id)
	if info != nil && r.disabled[id] {
		info.Disabled = true
	}
	return info, err
}

func (r *inventoryRegistrar) LookupById(id string) (*devices.Device, error) {
	if r.missing[id] {
		return nil, fmt.Errorf("device %s not found", id)
	}
	return r.reloadRegistrar.LookupById(id)
}

func TestEngineInventoryMissingSource(t *testing.T) {
	r := &inventoryRegistrar{missing: map[string]bool{"old": true}}
	disk := reloadDisk(t)
	recipe := reloadRecipe(false)
	recipe.Id = "old"
	if err := disk.Store("old", recipe); err != nil {
		t.Fatal(err)
	}
	engine := automations.NewEngine(nil, r, &mocks.MockMqttClient{})
	engine.WithStorage(disk)
	engine.Initialize()

	if got := engine.GetAllTriggers(); len(got) != 0 {
		t.Fatalf("missing source published: %d", len(got))
	}
	inventory := engine.GetInventory()
	if len(inventory) != 1 {
		t.Fatalf("inventory entries = %d, want 1", len(inventory))
	}
	if inventory[0].Status != automations.AutomationMissingDevice {
		t.Fatalf("status = %q, want missing-device", inventory[0].Status)
	}
	if !strings.Contains(inventory[0].Issue, "not in the bridge inventory") {
		t.Fatalf("issue = %q", inventory[0].Issue)
	}
	payload, err := json.Marshal(inventory[0])
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["id"] != "old" || raw["status"] != string(automations.AutomationMissingDevice) {
		t.Fatalf("wire inventory = %s", payload)
	}
	if _, nested := raw["Automation"]; nested {
		t.Fatalf("automation was not flattened: %s", payload)
	}
	if _, ok := raw["issue"]; !ok {
		t.Fatalf("issue missing from wire inventory: %s", payload)
	}
}

func TestEngineInventoryIncludesBoundedRunSummary(t *testing.T) {
	r := &inventoryRegistrar{}
	disk := reloadDisk(t)
	recipe := reloadRecipe(false)
	recipe.Id = "source"
	if err := disk.Store("source", recipe); err != nil {
		t.Fatal(err)
	}
	history := automations.NewRunHistory()
	history.Record(automations.AutomationRun{
		AutomationID: "source", TriggerName: "action",
		Origin: automations.AutomationOriginManual, Outcome: automations.AutomationOutcomeFailure, Error: "private error detail",
	})
	engine := automations.NewEngine(nil, r, &mocks.MockMqttClient{}, automations.WithRunHistory(history))
	engine.WithStorage(disk)
	engine.Initialize()

	inventory := engine.GetInventory()
	if len(inventory) != 1 || inventory[0].Run == nil {
		t.Fatalf("inventory = %+v", inventory)
	}
	if inventory[0].Run.Total != 1 || inventory[0].Run.Failures != 1 || inventory[0].Run.LastOutcome != automations.AutomationOutcomeFailure {
		t.Fatalf("run summary = %+v", inventory[0].Run)
	}
	payload, err := json.Marshal(inventory[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "private error detail") {
		t.Fatalf("inventory leaked full run error: %s", payload)
	}
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatal(err)
	}
	run, ok := raw["run"].(map[string]any)
	if !ok || run["total"] != float64(1) || run["failures"] != float64(1) || run["lastOutcome"] != "failure" {
		t.Fatalf("wire run summary = %s", payload)
	}
	if _, hasRecords := run["records"]; hasRecords {
		t.Fatalf("inventory sent full records: %s", payload)
	}
}

func TestEngineRejectedRecipeDoesNotExecute(t *testing.T) {
	r := &inventoryRegistrar{missing: map[string]bool{"old": true}}
	disk := reloadDisk(t)
	recipe := reloadRecipe(false)
	recipe.Id = "old"
	if err := disk.Store("old", recipe); err != nil {
		t.Fatal(err)
	}
	commands := 0
	engine := automations.NewEngine(nil, r, &delayedLifecycleClient{publish: func(string, interface{}) { commands++ }})
	engine.WithStorage(disk)
	engine.Initialize()

	engine.HandleDevice(&devices.Device{Id: "old"}, map[string]interface{}{"action": "pressed"})
	if err := engine.HandleManual("old", "action"); err == nil {
		t.Fatal("manual run of a rejected recipe succeeded")
	}
	if commands != 0 {
		t.Fatalf("rejected recipe published %d commands", commands)
	}
	if got := engine.History("old"); len(got) != 0 {
		t.Fatalf("rejected recipe recorded runs: %+v", got)
	}
}

func TestEngineInventoryDisabledSourceOmitted(t *testing.T) {
	r := &sourceStateRegistrar{disabled: true}
	disk := reloadDisk(t)
	if err := disk.Store("source", reloadRecipe(false)); err != nil {
		t.Fatal(err)
	}
	engine := automations.NewEngine(nil, r, &mocks.MockMqttClient{})
	engine.WithStorage(disk)
	engine.Initialize()

	if got := engine.GetInventory(); len(got) != 0 {
		t.Fatalf("disabled host listed: %+v", got)
	}
}

func TestEngineInventoryUnavailableRecipe(t *testing.T) {
	r := &inventoryRegistrar{missing: map[string]bool{"missing-target": true}}
	disk := reloadDisk(t)
	recipe := reloadRecipe(false)
	recipe.Id = "source"
	action, ok := recipe.Triggers[0].GetActions()[0].(*automations.MqttTriggerAction)
	if !ok {
		t.Fatal("fixture action type changed")
	}
	action.Id = "missing-target"
	if err := disk.Store("source", recipe); err != nil {
		t.Fatal(err)
	}
	engine := automations.NewEngine(nil, r, &mocks.MockMqttClient{})
	engine.WithStorage(disk)
	engine.Initialize()

	inventory := engine.GetInventory()
	if len(inventory) != 1 || inventory[0].Status != automations.AutomationUnavailable {
		t.Fatalf("inventory = %+v", inventory)
	}
	if strings.Contains(inventory[0].Issue, "not in the bridge inventory") {
		t.Fatalf("configuration error misclassified: %q", inventory[0].Issue)
	}
	if len([]rune(inventory[0].Issue)) > 300 {
		t.Fatalf("issue not bounded: %d runes", len([]rune(inventory[0].Issue)))
	}
	if got := engine.GetAllTriggers(); len(got) != 0 {
		t.Fatalf("unavailable recipe published: %d", len(got))
	}
}

func TestEngineInventoryClearsRemovedRecipe(t *testing.T) {
	r := &inventoryRegistrar{missing: map[string]bool{"old": true}}
	disk := reloadDisk(t)
	recipe := reloadRecipe(false)
	recipe.Id = "old"
	if err := disk.Store("old", recipe); err != nil {
		t.Fatal(err)
	}
	engine := automations.NewEngine(nil, r, &mocks.MockMqttClient{})
	engine.WithStorage(disk)
	engine.Initialize()
	if got := engine.GetInventory(); len(got) != 1 {
		t.Fatalf("initial inventory = %+v", got)
	}
	if err := disk.Delete("old"); err != nil {
		t.Fatal(err)
	}
	engine.Initialize()
	if got := engine.GetInventory(); len(got) != 0 {
		t.Fatalf("removed recipe still listed: %+v", got)
	}
}

func TestEngineInventoryRecoversWhenSourceReturns(t *testing.T) {
	r := &inventoryRegistrar{missing: map[string]bool{"old": true}}
	disk := reloadDisk(t)
	recipe := reloadRecipe(false)
	recipe.Id = "old"
	if err := disk.Store("old", recipe); err != nil {
		t.Fatal(err)
	}
	engine := automations.NewEngine(nil, r, &mocks.MockMqttClient{})
	engine.WithStorage(disk)
	engine.Initialize()
	if got := engine.GetInventory(); len(got) != 1 || got[0].Status != automations.AutomationMissingDevice {
		t.Fatalf("initial inventory = %+v", got)
	}

	r.missing["old"] = false
	engine.Initialize()
	inventory := engine.GetInventory()
	if len(inventory) != 1 || inventory[0].Status != automations.AutomationReady {
		t.Fatalf("recovered inventory = %+v", inventory)
	}
	if got := engine.GetAllTriggers(); len(got) != 1 {
		t.Fatalf("recovered source not published: %d", len(got))
	}
}
