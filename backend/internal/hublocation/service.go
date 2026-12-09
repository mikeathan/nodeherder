// Package hublocation resolves a user-typed town or UK postcode into a
// labelled place with coordinates (spec 104). It is the only outbound
// caller for hub-location setup: bounded timeouts come from the caller's
// context, upstream bodies are size-capped, and invalid individual results
// are dropped rather than failing the whole search.
package hublocation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"node-herder/models/settings"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Place is one resolved search result: the area label the UI shows and the
// coordinates the hub stores for solar calculations.
type Place struct {
	Label     string  `json:"label"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// ErrInvalidQuery marks a query the endpoint must reject before any
// outbound call (too short/long). Handlers map it to a bounded 400.
var ErrInvalidQuery = errors.New("invalid location query")

const (
	// DefaultGeocodingBaseURL is the Open-Meteo geocoding endpoint already
	// used by integration location setup.
	DefaultGeocodingBaseURL = "https://geocoding-api.open-meteo.com"
	// DefaultPostcodesBaseURL is the UK postcode lookup already used by
	// integration location setup.
	DefaultPostcodesBaseURL = "https://api.postcodes.io"
	// MaxSearchResults bounds one response to a pick-list.
	MaxSearchResults = 8
	// maxUpstreamBytes caps a JSON body read from either provider.
	maxUpstreamBytes = 64 << 10
)

// QueryTimeout bounds one upstream search at the service layer so a slow
// provider can never hold a settings request open indefinitely.
const QueryTimeout = 8 * time.Second

var ukPostcodePattern = regexp.MustCompile(`^[A-Za-z]{1,2}\d[A-Za-z\d]?\s*\d[A-Za-z]{2}$`)

// Service performs place searches against the two configured providers.
type Service struct {
	GeocodingBaseURL string
	PostcodesBaseURL string
	Client           *http.Client
}

// NewService returns a Service talking to the default public providers
// through the supplied client (nil means a timeout-bounded default client).
func NewService(client *http.Client) *Service {
	if client == nil {
		client = &http.Client{Timeout: QueryTimeout}
	}
	return &Service{
		GeocodingBaseURL: DefaultGeocodingBaseURL,
		PostcodesBaseURL: DefaultPostcodesBaseURL,
		Client:           client,
	}
}

// Search resolves one user query. UK-postcode-shaped queries use the
// postcode lookup (one authoritative result); everything else uses town
// geocoding. A well-formed query with no matches returns an empty slice
// and a nil error; transport/upstream failures return a wrapped error.
func (s *Service) Search(ctx context.Context, query string) ([]Place, error) {
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) < 2 || utf8.RuneCountInString(query) > 80 {
		return nil, ErrInvalidQuery
	}
	ctx, cancel := context.WithTimeout(ctx, QueryTimeout)
	defer cancel()

	if ukPostcodePattern.MatchString(query) {
		return s.searchPostcode(ctx, query)
	}
	return s.searchGeocoding(ctx, query)
}

func (s *Service) searchPostcode(ctx context.Context, query string) ([]Place, error) {
	compact := strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, query))
	endpoint := strings.TrimSuffix(s.PostcodesBaseURL, "/") + "/postcodes/" + url.PathEscape(compact)
	status, body, err := s.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return []Place{}, nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("postcode lookup returned status %d", status)
	}
	var decoded struct {
		Result struct {
			Postcode      string  `json:"postcode"`
			Latitude      float64 `json:"latitude"`
			Longitude     float64 `json:"longitude"`
			AdminDistrict string  `json:"admin_district"`
			Country       string  `json:"country"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("decode postcode lookup: %w", err)
	}
	result := decoded.Result
	place := Place{
		Label:     joinLabel(result.Postcode, result.AdminDistrict, result.Country),
		Latitude:  result.Latitude,
		Longitude: result.Longitude,
	}
	if !validPlace(place) {
		return []Place{}, nil
	}
	return []Place{place}, nil
}

func (s *Service) searchGeocoding(ctx context.Context, query string) ([]Place, error) {
	values := url.Values{
		"name":     {query},
		"count":    {fmt.Sprintf("%d", MaxSearchResults)},
		"language": {"en"},
		"format":   {"json"},
	}
	endpoint := strings.TrimSuffix(s.GeocodingBaseURL, "/") + "/v1/search?" + values.Encode()
	status, body, err := s.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("geocoding search returned status %d", status)
	}
	var decoded struct {
		Results []struct {
			Name      string  `json:"name"`
			Admin1    string  `json:"admin1"`
			Country   string  `json:"country"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("decode geocoding search: %w", err)
	}
	places := make([]Place, 0, len(decoded.Results))
	for _, result := range decoded.Results {
		place := Place{
			Label:     joinLabel(result.Name, result.Admin1, result.Country),
			Latitude:  result.Latitude,
			Longitude: result.Longitude,
		}
		if validPlace(place) {
			places = append(places, place)
		}
		if len(places) >= MaxSearchResults {
			break
		}
	}
	if places == nil {
		places = []Place{}
	}
	return places, nil
}

// get performs one bounded GET and returns status + capped body. Error
// text never includes the upstream body (the handler maps every failure to
// one bounded category).
func (s *Service) get(ctx context.Context, endpoint string) (int, []byte, error) {
	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		// Same unwrapped-category rule as the Do path: construction
		// errors can embed the endpoint URL (query/postcode) (N5).
		return 0, nil, errors.New("location search request failed")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		// Deliberately unwrapped: *url.Error embeds the full request URL
		// (town name query / postcode path), which handlers log. The
		// category is all callers are allowed to see (spec 104 NH-03).
		return 0, nil, errors.New("location search request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamBytes))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read search response: %w", err)
	}
	return resp.StatusCode, body, nil
}

// validPlace applies the same label/coordinate invariants as settings
// validation (settings.MaxHubLocationLabelRunes), so a search result can
// be saved without a second check failing in surprising ways.
func validPlace(place Place) bool {
	label := strings.TrimSpace(place.Label)
	if label == "" || utf8.RuneCountInString(label) > settings.MaxHubLocationLabelRunes {
		return false
	}
	if math.IsNaN(place.Latitude) || math.IsInf(place.Latitude, 0) || place.Latitude < -90 || place.Latitude > 90 {
		return false
	}
	if math.IsNaN(place.Longitude) || math.IsInf(place.Longitude, 0) || place.Longitude < -180 || place.Longitude > 180 {
		return false
	}
	return true
}

// joinLabel builds the display label from provider parts, skipping blanks
// and exact repeats (admin1 often equals the place name).
func joinLabel(parts ...string) string {
	seen := make(map[string]bool, len(parts))
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		kept = append(kept, part)
	}
	return strings.Join(kept, ", ")
}
