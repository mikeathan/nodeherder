package api

import (
	"encoding/json"
	"strings"
	"testing"

	"node-herder/internal/auth"
	"node-herder/models/settings"
	"node-herder/repository"
)

func groupsAPIFixture(t *testing.T) (*Router, *settings.AppConfigCache, string) {
	t.Helper()
	t.Setenv("JWT_SECRET_KEY", "groups-isolated-test")
	t.Setenv("FRONTEND_ALLOWED_ORIGINS", "https://ui.example.test,")
	repo, err := repository.NewFileSettingsRepoFromFile(t.TempDir() + "/settings.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	jwt := auth.NewJWTService(auth.WithDefaultJWTConfig())
	token, err := jwt.GenerateJWT("groups-test", "groups@example.test")
	if err != nil {
		t.Fatal(err)
	}
	handler := NewDeviceGroupsHandler(cache, homeDeviceFixture{})
	homeHandler := NewHomeLayoutHandler(cache, homeDeviceFixture{}, nil)
	router := NewRouter()
	router.UseGlobal(CORS)
	router.UseProtected(auth.Auth(jwt, nil))
	router.GET("/api/groups", handler)
	router.PUT("/api/groups", handler)
	router.GET("/api/home/layout", homeHandler)
	router.PUT("/api/home/layout", homeHandler)
	return router, cache, token
}

func TestGroupsAPIAuthCSRFAdmissionAndConflicts(t *testing.T) {
	router, cache, token := groupsAPIFixture(t)
	const path = "/api/groups"
	if got := integrationRequest(router, "GET", path, "", false, "", nil); got.Code != 401 {
		t.Fatal("unauthenticated read", got.Code)
	}
	read := integrationRequest(router, "GET", path, token, false, "", nil)
	if read.Code != 200 || read.Header().Get("Cache-Control") != "private, no-store" || read.Header().Get("ETag") == "" {
		t.Fatal("GET must remain private/read-only", read.Code, read.Body.String())
	}
	initial, err := cache.LoadDeviceGroups()
	if err != nil {
		t.Fatal(err)
	}
	proposal := initial.Clone()
	proposal.Groups = []settings.DeviceGroupEntry{{ID: "attic", Name: "Attic"}}
	proposal.Assignments = map[string]string{"lamp": "attic"}
	body, _ := json.Marshal(proposal)
	for _, origin := range []string{"", "null", "https://evil.test"} {
		got := integrationRequest(router, "PUT", path, token, true, string(body), map[string]string{"If-Match": initial.ETag, "Origin": origin, "X-NodeHerder-Request": "1"})
		if got.Code != 403 {
			t.Fatal("cookie CSRF accepted", origin, got.Code, got.Body.String())
		}
	}
	if got := integrationRequest(router, "PUT", path, token, false, string(body), nil); got.Code != 428 {
		t.Fatal("missing fence", got.Code)
	}
	saved := integrationRequest(router, "PUT", path, token, true, string(body), map[string]string{"If-Match": initial.ETag, "Origin": "https://ui.example.test", "X-NodeHerder-Request": "1"})
	if saved.Code != 200 {
		t.Fatal("valid save", saved.Code, saved.Body.String())
	}
	if got := integrationRequest(router, "PUT", path, token, false, string(body), map[string]string{"If-Match": initial.ETag}); got.Code != 409 {
		t.Fatal("lost concurrent write", got.Code)
	}
	current, _ := cache.LoadDeviceGroups()
	proposal = current.Clone()
	proposal.Assignments["missing-device"] = "attic"
	body, _ = json.Marshal(proposal)
	got := integrationRequest(router, "PUT", path, token, false, string(body), map[string]string{"If-Match": current.ETag})
	if got.Code != 400 {
		t.Fatal("unknown device admitted", got.Code, got.Body.String())
	}
	after, _ := cache.LoadDeviceGroups()
	if after.ETag != current.ETag {
		t.Fatal("invalid proposal partially published")
	}
	got = integrationRequest(router, "OPTIONS", path, "", false, "", map[string]string{"Origin": "https://ui.example.test", "Access-Control-Request-Method": "PUT"})
	if !strings.Contains(got.Header().Get("Access-Control-Allow-Headers"), "If-Match") {
		t.Fatal("missing groups preflight headers", got.Header())
	}
}

func TestGroupsAPIIconRoundTripValidationAndHomeIndependence(t *testing.T) {
	router, cache, token := groupsAPIFixture(t)
	home, err := cache.LoadHomeLayout()
	if err != nil {
		t.Fatal(err)
	}
	homeProposal := home.Clone()
	homeProposal.Blocks = []settings.HomeBlock{{ID: "home-services", Kind: "group", Name: "Services", Icon: "services", Cards: []settings.HomeCard{}}}
	homeSaved, err := cache.SaveHomeLayout(homeProposal, home.ETag)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := cache.LoadDeviceGroups()
	if err != nil {
		t.Fatal(err)
	}
	proposal := initial.Clone()
	proposal.Groups = []settings.DeviceGroupEntry{{ID: "attic", Name: "Attic", Icon: "garden"}}
	body, _ := json.Marshal(proposal)
	saved := integrationRequest(router, "PUT", "/api/groups", token, false, string(body), map[string]string{"If-Match": initial.ETag})
	if saved.Code != 200 {
		t.Fatalf("valid icon save = %d %s", saved.Code, saved.Body.String())
	}
	current, err := cache.LoadDeviceGroups()
	if err != nil || len(current.Groups) != 1 || current.Groups[0].Icon != "garden" || current.ETag == initial.ETag {
		t.Fatalf("saved group icon = %+v, %v", current, err)
	}
	afterGroupSave, err := cache.LoadHomeLayout()
	if err != nil || afterGroupSave.ETag != homeSaved.ETag || afterGroupSave.Blocks[0].Name != "Services" ||
		afterGroupSave.Blocks[0].Icon != "services" || afterGroupSave.Blocks[0].GroupID != "" {
		t.Fatalf("group save changed Home section: %+v, %v", afterGroupSave, err)
	}

	invalid := current.Clone()
	invalid.Groups[0].Icon = "Bad Icon!"
	body, _ = json.Marshal(invalid)
	if got := integrationRequest(router, "PUT", "/api/groups", token, false, string(body), map[string]string{"If-Match": current.ETag}); got.Code != 400 {
		t.Fatalf("invalid group icon accepted: %d %s", got.Code, got.Body.String())
	}
	cleared := current.Clone()
	cleared.Groups[0].Icon = ""
	body, _ = json.Marshal(cleared)
	if got := integrationRequest(router, "PUT", "/api/groups", token, false, string(body), map[string]string{"If-Match": current.ETag}); got.Code != 200 {
		t.Fatalf("clear group icon = %d %s", got.Code, got.Body.String())
	}
	home, err = cache.LoadHomeLayout()
	if err != nil || home.ETag != homeSaved.ETag || home.Blocks[0].Icon != "services" {
		t.Fatalf("clearing group icon changed Home section: %+v, %v", home, err)
	}

	groupsBefore, err := cache.LoadDeviceGroups()
	if err != nil {
		t.Fatal(err)
	}
	homeProposal = home.Clone()
	homeProposal.Blocks[0].Name = "Home services"
	homeProposal.Blocks[0].Icon = "climate"
	body, _ = json.Marshal(homeProposal)
	homeSave := integrationRequest(router, "PUT", "/api/home/layout", token, false, string(body), map[string]string{
		"If-Match": home.ETag, "Origin": "https://ui.example.test", "X-NodeHerder-Request": "1",
	})
	if homeSave.Code != 200 || !strings.Contains(homeSave.Body.String(), `"icon":"climate"`) {
		t.Fatalf("home section icon save = %d %s", homeSave.Code, homeSave.Body.String())
	}
	groupsAfter, err := cache.LoadDeviceGroups()
	if err != nil || groupsAfter.ETag != groupsBefore.ETag || len(groupsAfter.Groups) != 1 || groupsAfter.Groups[0].Name != "Attic" {
		t.Fatalf("Home save changed Device groups: before=%+v after=%+v err=%v", groupsBefore, groupsAfter, err)
	}
}

func TestGroupsAPIMalformedBodiesAndAcceptedStaleAssignments(t *testing.T) {
	router, cache, token := groupsAPIFixture(t)
	initial, _ := cache.LoadDeviceGroups()
	for _, body := range []string{`null`, `{}`, `{"version":1,"groups":null,"assignments":{}}`, `{"version":1,"groups":[],"assignments":{},"unexpected":"private"}`, `{} {}`} {
		got := integrationRequest(router, "PUT", "/api/groups", token, false, body, map[string]string{"If-Match": initial.ETag})
		if got.Code != 400 {
			t.Fatal("malformed body accepted", body, got.Code)
		}
	}
	layout := initial.Clone()
	layout.Groups = []settings.DeviceGroupEntry{{ID: "attic", Name: "Attic"}}
	layout.Assignments = map[string]string{"gone": "attic"}
	current, err := cache.SaveDeviceGroups(layout, initial.ETag)
	if err != nil {
		t.Fatal(err)
	}
	// Existing stale assignments may be retained while editing another group property.
	current.Groups[0].Name = "Loft"
	body, _ := json.Marshal(current)
	got := integrationRequest(router, "PUT", "/api/groups", token, false, string(body), map[string]string{"If-Match": current.ETag})
	if got.Code != 200 {
		t.Fatal("accepted stale assignment blocked editing", got.Code, got.Body.String())
	}
}
