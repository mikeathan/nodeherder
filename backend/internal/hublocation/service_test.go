package hublocation

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeService(t *testing.T, handler http.HandlerFunc) *Service {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &Service{
		GeocodingBaseURL: server.URL,
		PostcodesBaseURL: server.URL,
		Client:           server.Client(),
	}
}

func TestSearchGeocodingTown(t *testing.T) {
	service := fakeService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/search" {
			t.Errorf("path = %s, want /v1/search", r.URL.Path)
		}
		if got := r.URL.Query().Get("name"); got != "Sheffield" {
			t.Errorf("name query = %q, want Sheffield", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"results":[
			{"name":"Sheffield","admin1":"England","country":"United Kingdom","latitude":53.3811,"longitude":-1.4701},
			{"name":"Sheffield","admin1":"England","country":"United Kingdom","latitude":999,"longitude":0},
			{"name":"Sheffield Lake","admin1":"Ohio","country":"United States","latitude":41.4,"longitude":-82.1}
		]}`)
	}))

	places, err := service.Search(context.Background(), "Sheffield")
	if err != nil {
		t.Fatal(err)
	}
	if len(places) != 2 {
		t.Fatalf("places = %+v, want 2 (invalid coordinates dropped)", places)
	}
	if places[0].Label != "Sheffield, England, United Kingdom" || places[0].Latitude != 53.3811 {
		t.Fatalf("first place = %+v", places[0])
	}
}

func TestSearchPostcode(t *testing.T) {
	service := fakeService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/postcodes/S81AA" {
			t.Errorf("path = %s, want compact postcode lookup", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"status":200,"result":{"postcode":"S8 1AA","latitude":53.35,"longitude":-1.47,"admin_district":"Sheffield","country":"England"}}`)
	}))

	places, err := service.Search(context.Background(), "s8 1aa")
	if err != nil {
		t.Fatal(err)
	}
	if len(places) != 1 || places[0].Label != "S8 1AA, Sheffield, England" {
		t.Fatalf("places = %+v", places)
	}
}

func TestSearchPostcodeNotFoundIsEmptyNotError(t *testing.T) {
	service := fakeService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	places, err := service.Search(context.Background(), "ZZ9 9ZZ")
	if err != nil {
		t.Fatal(err)
	}
	if len(places) != 0 {
		t.Fatalf("places = %+v, want empty", places)
	}
}

func TestSearchRejectsShortAndLongQueries(t *testing.T) {
	service := fakeService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called for invalid queries")
	}))
	for _, query := range []string{"a", "   ", strings.Repeat("x", 81)} {
		if _, err := service.Search(context.Background(), query); !errors.Is(err, ErrInvalidQuery) {
			t.Fatalf("query %q err = %v, want ErrInvalidQuery", query, err)
		}
	}
}

func TestSearchUpstreamFailureIsError(t *testing.T) {
	service := fakeService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprint(w, `{"error":"provider secret detail"}`)
	}))
	_, err := service.Search(context.Background(), "Sheffield")
	if err == nil {
		t.Fatal("expected upstream failure error")
	}
	if strings.Contains(err.Error(), "provider secret detail") {
		t.Fatalf("error leaked upstream body: %v", err)
	}
}

func TestSearchDropsOverlongLabelsAndCapsResults(t *testing.T) {
	longName := strings.Repeat("Verylongtownname", 12) // composed label exceeds the 120-rune settings bound
	results := ""
	for i := 0; i < 10; i++ {
		if i > 0 {
			results += ","
		}
		results += fmt.Sprintf(`{"name":"Town%d","admin1":"Region","country":"Land","latitude":50,"longitude":0}`, i)
	}
	service := fakeService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"results":[{"name":%q,"admin1":"Region","country":"Land","latitude":50,"longitude":0},%s]}`, longName, results)
	}))

	places, err := service.Search(context.Background(), "Town")
	if err != nil {
		t.Fatal(err)
	}
	for _, place := range places {
		if strings.Contains(place.Label, "Verylongtownname") {
			t.Fatalf("overlong label was offered to the picker: %q", place.Label)
		}
	}
	if len(places) != MaxSearchResults {
		t.Fatalf("places = %d, want capped at %d", len(places), MaxSearchResults)
	}
}

func TestSearchMalformedJSONIsError(t *testing.T) {
	service := fakeService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `not json`)
	}))
	if _, err := service.Search(context.Background(), "Sheffield"); err == nil {
		t.Fatal("expected decode error")
	}
}
