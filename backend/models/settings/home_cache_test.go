package settings_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"

	"node-herder/mocks"
	"node-herder/models/settings"
	"node-herder/repository"
)

type homeCacheRepo struct {
	mocks.NopSettingsrepo
	config *settings.AppConfig
	fail   bool
	writes int
}

func (r *homeCacheRepo) Load() (*settings.AppConfig, error) {
	encoded, _ := json.Marshal(r.config)
	var config settings.AppConfig
	err := json.Unmarshal(encoded, &config)
	return &config, err
}

func (r *homeCacheRepo) SaveAppConfig(config *settings.AppConfig) error {
	if r.fail {
		return errors.New("private raw storage reason")
	}
	encoded, _ := json.Marshal(config)
	r.writes++
	var stored settings.AppConfig
	if err := json.Unmarshal(encoded, &stored); err != nil {
		return err
	}
	r.config = &stored
	return nil
}

func homeCache(t *testing.T) (*settings.AppConfigCache, *homeCacheRepo) {
	t.Helper()
	config := settings.NewAppConfig()
	config.Bridge = settings.DefaultBridgeConfig()
	config.Hub.DashboardGroups = map[string]*settings.DashboardGroup{"Test Area 2": homeGroup("Test Area 2")}
	repo := &homeCacheRepo{config: config}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	return cache, repo
}

func addHomeWaste(layout *settings.HomeLayout) {
	layout.Blocks[0].Cards = append(layout.Blocks[0].Cards, settings.HomeCard{ID: "private-bin", Kind: "waste_service", InstanceID: "private-connection", ResourceID: "calendar", ServiceID: "black", Panel: true})
}

func TestHomeCacheWriteFenceFailureAndPublicBoundary(t *testing.T) {
	cache, repo := homeCache(t)
	initial, err := cache.LoadHomeLayout()
	if err != nil || repo.writes != 0 {
		t.Fatal("GET must not persist migration", err, repo.writes)
	}
	proposal := initial.Clone()
	addHomeWaste(&proposal)
	repo.fail = true
	if _, err := cache.SaveHomeLayout(proposal, initial.ETag); err == nil {
		t.Fatal("failed write accepted")
	}
	unchanged, _ := cache.LoadHomeLayout()
	if unchanged.ETag != initial.ETag {
		t.Fatal("failure published a partial layout")
	}
	repo.fail = false
	saved, err := cache.SaveHomeLayout(proposal, initial.ETag)
	if err != nil || saved.Revision != 1 || repo.config.HomeLayout == nil {
		t.Fatal(saved, err)
	}
	proposal.Blocks[0].Cards[0].Expose = "caller mutation"
	saved.Blocks[0].Cards[0].Expose = "response mutation"
	accepted, _ := cache.LoadHomeLayout()
	if accepted.Blocks[0].Cards[0].Expose != "temperature" {
		t.Fatal("accepted layout aliases input/output")
	}
	if _, err = cache.SaveHomeLayout(initial, initial.ETag); err == nil {
		t.Fatal("stale layout overwrote accepted state")
	}
	if _, err = cache.SaveHomeLayout(initial, ""); err == nil {
		t.Fatal("missing revision was accepted")
	}
	checkPublic := func(config *settings.AppConfig, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(config)
		if bytes.Contains(encoded, []byte("private-connection")) || bytes.Contains(encoded, []byte("homeLayout")) {
			t.Fatal("private layout leaked through public configuration", string(encoded))
		}
	}
	checkPublic(cache.LoadAppConfig())
	checkPublic(cache.SaveLoggerConfig(settings.DefaultLoggingConfig()))
	checkPublic(cache.SaveAssistantConfig(settings.DefaultAssistantConfig()))
	checkPublic(cache.SaveHistoryConfig(settings.DefaultHistoryConfig()))
	checkPublic(cache.SaveMCPConfig(settings.DefaultMCPConfig()))
}

func TestHomeCacheLegacyEditsHaveOnePlacementAuthority(t *testing.T) {
	cache, _ := homeCache(t)
	layout, _ := cache.LoadHomeLayout()
	addHomeWaste(&layout)
	saved, err := cache.SaveHomeLayout(layout, layout.ETag)
	if err != nil {
		t.Fatal(err)
	}
	groupID, cardID := saved.Blocks[0].ID, saved.Blocks[0].Cards[0].ID
	if _, err := cache.RenameDashboardGroup("Test Area 2", "Lounge"); err != nil {
		t.Fatal(err)
	}
	after, _ := cache.LoadHomeLayout()
	if after.Blocks[0].ID != groupID || after.Blocks[0].Cards[0].ID != cardID {
		t.Fatal("rename changed placement identity")
	}
	group := homeGroup("Lounge")
	group.DeviceGroup["device"].Exposes = []string{"humidity"}
	if err := cache.SaveDashboardGroup(group); err != nil {
		t.Fatal(err)
	}
	after, _ = cache.LoadHomeLayout()
	if len(after.Blocks[0].Cards) != 2 || after.Blocks[0].Cards[1].Kind != "waste_service" {
		t.Fatal("device edit erased an integration placement", after)
	}
	if err := cache.ImportDashboardGroups(map[string]*settings.DashboardGroup{"Garden": homeGroup("Garden")}); err != nil {
		t.Fatal(err)
	}
	after, _ = cache.LoadHomeLayout()
	if len(after.Blocks) != 2 || after.Blocks[1].Kind != "card" || after.Blocks[1].Cards[0].ID != "private-bin" {
		t.Fatal("legacy import must preserve displaced integration placements", after)
	}
	if err := cache.DeleteDashboardGroup("Garden"); err != nil {
		t.Fatal(err)
	}
	after, _ = cache.LoadHomeLayout()
	if len(after.Blocks) != 1 || after.Blocks[0].Cards[0].ID != "private-bin" {
		t.Fatal("legacy delete changed unrelated integration placement", after)
	}
}

func TestDeviceGroupsMigrationFreezesOnFirstHomeSave(t *testing.T) {
	cache, _ := homeCache(t)
	initialGroups, err := cache.LoadDeviceGroups()
	if err != nil || len(initialGroups.Groups) != 1 || initialGroups.Assignments["device"] != initialGroups.Groups[0].ID {
		t.Fatalf("initial migration = %+v, %v", initialGroups, err)
	}
	home, err := cache.LoadHomeLayout()
	if err != nil {
		t.Fatal(err)
	}
	pruned := home.Clone()
	pruned.Blocks[0].Cards = pruned.Blocks[0].Cards[:1]
	saved, err := cache.SaveHomeLayout(pruned, home.ETag)
	if err != nil {
		t.Fatal(err)
	}
	afterPrune, err := cache.LoadDeviceGroups()
	if err != nil || afterPrune.Assignments["device"] != initialGroups.Groups[0].ID || len(afterPrune.Groups) != 1 {
		t.Fatalf("Home card edit rewrote migrated group allocation: %+v, %v", afterPrune, err)
	}
	cleared := saved.Clone()
	cleared.Blocks = []settings.HomeBlock{}
	if _, err := cache.SaveHomeLayout(cleared, saved.ETag); err != nil {
		t.Fatal(err)
	}
	afterAreaDelete, err := cache.LoadDeviceGroups()
	if err != nil || len(afterAreaDelete.Groups) != 1 || afterAreaDelete.Groups[0].ID != initialGroups.Groups[0].ID ||
		afterAreaDelete.Assignments["device"] != initialGroups.Groups[0].ID {
		t.Fatalf("deleting Home area erased canonical group: %+v, %v", afterAreaDelete, err)
	}
}

func TestLegacyHomeGroupBindingIsAcceptedThenCleared(t *testing.T) {
	config := settings.NewAppConfig()
	config.Bridge = settings.DefaultBridgeConfig()
	config.Hub.DashboardGroups = map[string]*settings.DashboardGroup{"Living room": homeGroup("Living room")}
	config.HomeLayout = &settings.HomeLayout{Version: 1, Revision: 3, Blocks: []settings.HomeBlock{{
		ID: "living", Kind: "group", Name: "Living room", GroupID: "canonical-living", Icon: "living", Cards: []settings.HomeCard{},
	}}}
	repo := &homeCacheRepo{config: config}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := cache.LoadHomeLayout()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Blocks[0].GroupID != "" || loaded.Blocks[0].Name != "Living room" || loaded.Blocks[0].Icon != "living" {
		t.Fatalf("legacy binding not migrated cleanly: %+v", loaded.Blocks[0])
	}
	saved, err := cache.SaveHomeLayout(loaded, loaded.ETag)
	if err != nil {
		t.Fatal(err)
	}
	if repo.config.HomeLayout == nil || repo.config.HomeLayout.Blocks[0].GroupID != "" ||
		repo.config.HomeLayout.Blocks[0].Name != "Living room" || repo.config.HomeLayout.Blocks[0].Icon != "living" {
		t.Fatalf("saved layout retained legacy binding: %+v (response %+v)", repo.config.HomeLayout, saved)
	}
}

func TestHomeSaveIgnoresUnsupportedStoredDeviceGroups(t *testing.T) {
	config := settings.NewAppConfig()
	config.Bridge = settings.DefaultBridgeConfig()
	config.Hub.DashboardGroups = map[string]*settings.DashboardGroup{"Living room": homeGroup("Living room")}
	config.HomeLayout = &settings.HomeLayout{Version: 1, Revision: 1, Blocks: []settings.HomeBlock{{
		ID: "living", Kind: "group", Name: "Living room", Icon: "services", Cards: []settings.HomeCard{},
	}}}
	config.DeviceGroups = &settings.DeviceGroupsLayout{Version: 2, Groups: []settings.DeviceGroupEntry{}, Assignments: map[string]string{}}
	repo := &homeCacheRepo{config: config}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cache.LoadDeviceGroups(); err == nil {
		t.Fatal("unsupported Device groups layout loaded")
	}
	loaded, err := cache.LoadHomeLayout()
	if err != nil {
		t.Fatalf("Home load depended on invalid Device groups: %v", err)
	}
	proposal := loaded.Clone()
	proposal.Blocks[0].Name = "Services"
	if _, err := cache.SaveHomeLayout(proposal, loaded.ETag); err != nil {
		t.Fatalf("Home save depended on invalid Device groups: %v", err)
	}
}

func TestHomeLoadRejectsStoredCardGroupID(t *testing.T) {
	config := settings.NewAppConfig()
	config.Bridge = settings.DefaultBridgeConfig()
	config.Hub.DashboardGroups = map[string]*settings.DashboardGroup{"Living room": homeGroup("Living room")}
	var layout settings.HomeLayout
	raw := []byte(`{"version":1,"revision":1,"etag":"","blocks":[{"id":"card","kind":"card","name":"","group_id":"legacy","cards":[{"id":"one","kind":"device","panel":true,"device_id":"lamp","expose":"state"}]}]}`)
	if err := json.Unmarshal(raw, &layout); err != nil {
		t.Fatal(err)
	}
	config.HomeLayout = &layout
	repo := &homeCacheRepo{config: config}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cache.LoadHomeLayout(); err == nil {
		t.Fatal("stored card block group_id was accepted on load")
	}
}

func TestDeviceGroupsBootstrapSkipsNonDeviceSectionsAndKeepsIconSet(t *testing.T) {
	config := settings.NewAppConfig()
	config.Bridge = settings.DefaultBridgeConfig()
	config.Hub.DashboardGroups = map[string]*settings.DashboardGroup{"Living room": homeGroup("Living room")}
	config.HomeLayout = &settings.HomeLayout{Version: 1, Revision: 1, Blocks: []settings.HomeBlock{
		{ID: "outside", Kind: "group", Name: "Outside", Icon: "weather", Cards: []settings.HomeCard{
			{ID: "o1", Kind: "device", DeviceID: "lamp", Expose: "state", Panel: true},
		}},
		{ID: "services", Kind: "group", Name: "Services", Icon: "services", Cards: []settings.HomeCard{
			{ID: "bin", Kind: "waste_service", InstanceID: "bins", ResourceID: "calendar", ServiceID: "black", Panel: true},
		}},
		{ID: "empty", Kind: "group", Name: "Empty", Icon: "garden", Cards: []settings.HomeCard{}},
	}}
	repo := &homeCacheRepo{config: config}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := cache.LoadDeviceGroups()
	if err != nil {
		t.Fatal(err)
	}
	if len(groups.Groups) != 1 || groups.Groups[0].ID != "outside" || groups.Groups[0].Name != "Outside" || groups.Groups[0].Icon != "" {
		t.Fatalf("bootstrap groups = %+v", groups.Groups)
	}
	if groups.Assignments["lamp"] != "outside" {
		t.Fatalf("bootstrap assignments = %+v", groups.Assignments)
	}
}

func TestDashboardGroupRenameLeavesIndependentDeviceGroupsUntouched(t *testing.T) {
	cache, _ := homeCache(t)
	home, err := cache.LoadHomeLayout()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cache.SaveHomeLayout(home, home.ETag); err != nil {
		t.Fatal(err)
	}
	groupsBefore, err := cache.LoadDeviceGroups()
	if err != nil {
		t.Fatal(err)
	}
	group, err := cache.RenameDashboardGroup("Test Area 2", "Lounge")
	if err != nil || group == nil || group.Name != "Lounge" {
		t.Fatalf("legacy Home rename = %+v, %v", group, err)
	}
	renamed, err := cache.LoadHomeLayout()
	if err != nil || len(renamed.Blocks) != 1 || renamed.Blocks[0].Name != "Lounge" {
		t.Fatalf("Home section not renamed: %+v, %v", renamed, err)
	}
	groupsAfter, err := cache.LoadDeviceGroups()
	if err != nil || !reflect.DeepEqual(groupsAfter.Groups, groupsBefore.Groups) || groupsAfter.ETag != groupsBefore.ETag {
		t.Fatalf("renaming a Home section mutated Device groups: before=%+v after=%+v err=%v", groupsBefore, groupsAfter, err)
	}
}

func TestDeviceGroupsCacheSaveIsIndependentFromHomeAndFailureFenced(t *testing.T) {
	cache, repo := homeCache(t)
	initial, err := cache.LoadDeviceGroups()
	if err != nil || repo.writes != 0 {
		t.Fatal("groups GET must not persist migration", err, repo.writes)
	}
	if len(initial.Groups) != 1 || initial.Groups[0].Name != "Test Area 2" || initial.Assignments["device"] != initial.Groups[0].ID {
		t.Fatalf("migration = %+v", initial)
	}
	homeBefore, err := cache.LoadHomeLayout()
	if err != nil {
		t.Fatal(err)
	}

	renamed := initial.Clone()
	renamed.Groups[0].Name = "Attic"
	renamed.Groups[0].Icon = "attic"
	repo.fail = true
	if _, err := cache.SaveDeviceGroups(renamed, initial.ETag); err == nil {
		t.Fatal("failed group save accepted")
	}
	unchanged, _ := cache.LoadDeviceGroups()
	if unchanged.ETag != initial.ETag {
		t.Fatal("failed group save published partial state")
	}
	repo.fail = false
	saved, err := cache.SaveDeviceGroups(renamed, initial.ETag)
	if err != nil || saved.Revision != 1 || repo.config.DeviceGroups == nil {
		t.Fatal(saved, err)
	}
	homeAfterGroupSave, err := cache.LoadHomeLayout()
	if err != nil {
		t.Fatal(err)
	}
	if homeAfterGroupSave.ETag != homeBefore.ETag || homeAfterGroupSave.Blocks[0].Name != "Test Area 2" ||
		homeAfterGroupSave.Blocks[0].Icon != "" || len(homeAfterGroupSave.Blocks[0].Cards) != 2 {
		t.Fatalf("group save mutated Home sections: %+v", homeAfterGroupSave)
	}
	if _, err := cache.SaveDeviceGroups(initial, initial.ETag); err == nil {
		t.Fatal("stale groups overwrote accepted state")
	}
	if _, err := cache.SaveDeviceGroups(initial, ""); err == nil {
		t.Fatal("missing groups revision accepted")
	}

	homeProposal := homeAfterGroupSave.Clone()
	homeProposal.Blocks[0].Name = "Services"
	homeProposal.Blocks[0].Icon = "services"
	homeSaved, err := cache.SaveHomeLayout(homeProposal, homeAfterGroupSave.ETag)
	if err != nil {
		t.Fatal(err)
	}
	groupsAfterHomeSave, err := cache.LoadDeviceGroups()
	if err != nil || groupsAfterHomeSave.ETag != saved.ETag ||
		groupsAfterHomeSave.Groups[0].Name != "Attic" || groupsAfterHomeSave.Groups[0].Icon != "attic" {
		t.Fatalf("Home save mutated Device groups: %+v, %v", groupsAfterHomeSave, err)
	}

	deleted := settings.DeviceGroupsLayout{
		Version:     saved.Version,
		Revision:    saved.Revision,
		Groups:      []settings.DeviceGroupEntry{},
		Assignments: map[string]string{},
	}
	if _, err := cache.SaveDeviceGroups(deleted, saved.ETag); err != nil {
		t.Fatal(err)
	}
	afterDelete, err := cache.LoadHomeLayout()
	if err != nil || afterDelete.ETag != homeSaved.ETag || afterDelete.Blocks[0].Name != "Services" ||
		afterDelete.Blocks[0].Icon != "services" || len(afterDelete.Blocks[0].Cards) != 2 {
		t.Fatalf("deleting group changed Home section: %+v, %v", afterDelete, err)
	}
	public, err := cache.LoadAppConfig()
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(public)
	if bytes.Contains(encoded, []byte("deviceGroups")) || bytes.Contains(encoded, []byte("assignments")) {
		t.Fatal("private groups leaked through public configuration", string(encoded))
	}
}

func TestHomeCacheConcurrentSavesConflictAndRestartPersists(t *testing.T) {
	cache, _ := homeCache(t)
	layout, _ := cache.LoadHomeLayout()
	results := make(chan error, 2)
	var group sync.WaitGroup
	for range 2 {
		group.Add(1)
		go func() {
			defer group.Done()
			_, err := cache.SaveHomeLayout(layout, layout.ETag)
			results <- err
		}()
	}
	group.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
		}
	}
	if winners != 1 {
		t.Fatal("concurrent saves did not fence", winners)
	}
	path := t.TempDir() + "/settings.db"
	repo, err := repository.NewFileSettingsRepoFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	persistent, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	empty, _ := persistent.LoadHomeLayout()
	if _, err = persistent.SaveHomeLayout(layout, empty.ETag); err != nil {
		t.Fatal(err)
	}
	if err = repo.Close(); err != nil {
		t.Fatal(err)
	}
	repo, err = repository.NewFileSettingsRepoFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	restarted, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := restarted.LoadHomeLayout()
	if err != nil || got.Blocks[0].Cards[0].ID != layout.Blocks[0].Cards[0].ID {
		t.Fatal("layout identity was not persisted", got, err)
	}
}
