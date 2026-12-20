package runtime

import (
	"net/http"
	"testing"
)

func TestPublicationObserverOnlyReceivesCommittedSnapshots(t *testing.T) {
	conditional := false
	fail := false
	s, clock := serviceFixture(t, providerFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/schedules/synthetic" && conditional && !fail {
			if r.Header.Get("If-None-Match") == `"version"` {
				return reply(304, ``), nil
			}
			response := reply(200, fixtureSchedule())
			response.Header.Set("ETag", `"version"`)
			return response, nil
		}
		if r.URL.Path == "/v1/schedules/synthetic" && fail {
			return reply(503, `{}`), nil
		}
		return standardProvider(r)
	}))
	events := []PublicationEvent{}
	s.SetPublicationObserver(func(event PublicationEvent) { events = append(events, event) })
	i := configuredFixture(t, s)
	if len(events) != 1 || events[0].InstanceID != i.ID || events[0].ContractVersion != "waste_schedule/v1" ||
		events[0].Revision != i.Resources[0].Revision || events[0].At != clock.Now() {
		t.Fatalf("setup publication events = %+v", events)
	}

	conditional = true
	if _, err := s.Refresh(i.ID, i.ETag); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatal("observer ran before the publication committed")
	}
	runQueued(t, s)
	i, err := s.Instance(i.ID)
	if err != nil || len(events) != 2 || events[1].Revision != i.Resources[0].Revision {
		t.Fatalf("refresh publication = %+v, %v", events, err)
	}

	// An unchanged conditional check (304) refreshes check time but publishes no new snapshot.
	if _, err = s.Refresh(i.ID, i.ETag); err != nil {
		t.Fatal(err)
	}
	runQueued(t, s)
	i, err = s.Instance(i.ID)
	if err != nil || len(events) != 2 {
		t.Fatalf("304 observation emitted a publication: %+v, %v", events, err)
	}

	fail = true
	if _, err = s.Refresh(i.ID, i.ETag); err != nil {
		t.Fatal(err)
	}
	runQueued(t, s)
	if len(events) != 2 {
		t.Fatalf("failed refresh emitted a publication: %+v", events)
	}
	fail = false

	// Preview/test publications never emit automation events.
	definition, err := s.Definition(i.ProviderKey)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := s.TestDefinition(i.ProviderKey, definition.YAML, i.ID, "live", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Setup(preview.ID); err != nil {
		t.Fatal(err)
	}
	runQueued(t, s)
	if len(events) != 2 {
		t.Fatalf("preview emitted a publication: %+v", events)
	}

	// A disabled instance cannot refresh and emits nothing.
	i, err = s.Instance(i.ID)
	if err != nil {
		t.Fatal(err)
	}
	if i, err = s.UpdateInstance(i.ID, i.Name, false, i.ETag); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Refresh(i.ID, i.ETag); err == nil {
		t.Fatal("disabled refresh admitted")
	}
	if len(events) != 2 {
		t.Fatal("disabled update emitted a publication")
	}

	// Clearing the observer is safe and leaves further publication handling inert.
	s.SetPublicationObserver(nil)
	s.emitPublication(PublicationEvent{InstanceID: "cleared"})
	if len(events) != 2 {
		t.Fatal("cleared observer still received a publication")
	}
}

func TestPublicationObserverRecoversFromFaultyObserver(t *testing.T) {
	s, _ := serviceFixture(t, providerFunc(standardProvider))
	i := configuredFixture(t, s)
	calls := 0
	s.SetPublicationObserver(func(PublicationEvent) {
		calls++
		panic("synthetic observer failure")
	})
	if _, err := s.Refresh(i.ID, i.ETag); err != nil {
		t.Fatal(err)
	}
	runQueued(t, s)
	if calls != 1 {
		t.Fatal("observer was not invoked")
	}
}
