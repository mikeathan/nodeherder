package settings

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

// Energy tariff source kinds stored in hub settings. Manual tariffs are user-entered;
// uk-price-cap tariffs started from a bundled Ofgem default-tariff estimate and carry its
// version/region/payment provenance. Future providers use another kind without changing
// the rate model.
const (
	EnergyTariffSourceManual     = "manual"
	EnergyTariffSourceUKPriceCap = "uk-price-cap"

	maxEnergyTariffBands       = 16
	maxEnergyTariffRate        = 100000
	maxEnergyTariffLabelLength = 120
	maxEnergyTariffFieldLength = 64
	minutesPerDay              = 24 * 60
)

// EnergyTariffBand is one recurring time-of-use override in the hub timezone.
//
// Days are ISO weekday numbers (1 = Monday … 7 = Sunday). Start and End are HH:MM wall
// times; End equal to or earlier than Start wraps into the next local day. Rate is in
// major currency units per kWh, >= 0. Bands must not overlap on any local day.
type EnergyTariffBand struct {
	Days  []int   `json:"days"`
	Start string  `json:"start"`
	End   string  `json:"end"`
	Rate  float64 `json:"rate"`
}

// EnergyTariffSource records where a saved tariff came from so cost estimates can show
// their provenance. Kind is manual or uk-price-cap; Label is the bounded display text.
// Region, PaymentMethod, EffectiveFrom and EffectiveTo identify a bundled preset and
// are required for uk-price-cap sources.
type EnergyTariffSource struct {
	Kind          string `json:"kind"`
	Label         string `json:"label"`
	Region        string `json:"region,omitempty"`
	PaymentMethod string `json:"paymentMethod,omitempty"`
	EffectiveFrom string `json:"effectiveFrom,omitempty"`
	EffectiveTo   string `json:"effectiveTo,omitempty"`
}

// EnergyTariffConfig is the optional hub-wide electricity tariff. Currency is an
// uppercase ISO-4217 code; UnitRate and StandingChargePerDay are major currency units per
// kWh and per day. UnitRate applies outside Bands; Bands are optional and must not
// overlap. A nil EnergyTariffConfig means no tariff is configured.
type EnergyTariffConfig struct {
	Currency             string             `json:"currency"`
	UnitRate             float64            `json:"unitRate"`
	StandingChargePerDay float64            `json:"standingChargePerDay"`
	Bands                []EnergyTariffBand `json:"bands,omitempty"`
	Source               EnergyTariffSource `json:"source"`
}

// Clone returns an owned deep copy, preserving nil when the receiver is nil. Bands and
// their day slices are copied so cache snapshots never share mutable tariff state.
func (c *EnergyTariffConfig) Clone() *EnergyTariffConfig {
	if c == nil {
		return nil
	}
	copy := *c
	if c.Bands != nil {
		copy.Bands = make([]EnergyTariffBand, len(c.Bands))
		for i, band := range c.Bands {
			band.Days = append([]int(nil), band.Days...)
			copy.Bands[i] = band
		}
	}
	return &copy
}

// ValidateEnergyTariff reports whether a tariff can be persisted and priced safely.
// It checks the normalized copy (trimmed strings, uppercased currency, sorted band days),
// so callers should save through AppConfigCache.SaveEnergyTariff to keep normalization.
func ValidateEnergyTariff(config *EnergyTariffConfig) error {
	_, err := normalizeEnergyTariff(config)
	return err
}

// normalizeEnergyTariff validates config and returns an owned normalized copy. It
// trims strings, uppercases the currency code, sorts each band's days and checks band
// overlaps across weekdays (including bands wrapping past midnight).
func normalizeEnergyTariff(config *EnergyTariffConfig) (*EnergyTariffConfig, error) {
	if config == nil {
		return nil, fmt.Errorf("energy tariff is required")
	}
	normalized := config.Clone()
	normalized.Currency = strings.ToUpper(strings.TrimSpace(normalized.Currency))
	if !validCurrencyCode(normalized.Currency) {
		return nil, fmt.Errorf("currency must be a three-letter ISO code")
	}
	if err := validateTariffRate(normalized.UnitRate, "unit rate"); err != nil {
		return nil, err
	}
	if err := validateTariffRate(normalized.StandingChargePerDay, "standing charge"); err != nil {
		return nil, err
	}
	if len(normalized.Bands) > maxEnergyTariffBands {
		return nil, fmt.Errorf("at most %d bands are supported", maxEnergyTariffBands)
	}

	segmentsByDay := make([][][2]int, 8)
	for i := range normalized.Bands {
		band := &normalized.Bands[i]
		if len(band.Days) == 0 {
			return nil, fmt.Errorf("band %d must include at least one day", i+1)
		}
		seen := make(map[int]bool, len(band.Days))
		for _, day := range band.Days {
			if day < 1 || day > 7 {
				return nil, fmt.Errorf("band %d has an invalid weekday", i+1)
			}
			if seen[day] {
				return nil, fmt.Errorf("band %d repeats a weekday", i+1)
			}
			seen[day] = true
		}
		sort.Ints(band.Days)
		band.Start = strings.TrimSpace(band.Start)
		band.End = strings.TrimSpace(band.End)
		start, err := parseClockMinutes(band.Start)
		if err != nil {
			return nil, fmt.Errorf("band %d start must be HH:MM", i+1)
		}
		end, err := parseClockMinutes(band.End)
		if err != nil {
			return nil, fmt.Errorf("band %d end must be HH:MM", i+1)
		}
		if start == end {
			return nil, fmt.Errorf("band %d start and end must differ", i+1)
		}
		if err := validateTariffRate(band.Rate, fmt.Sprintf("band %d rate", i+1)); err != nil {
			return nil, err
		}
		for _, day := range band.Days {
			if end > start {
				segmentsByDay[day] = append(segmentsByDay[day], [2]int{start, end})
			} else {
				segmentsByDay[day] = append(segmentsByDay[day], [2]int{start, minutesPerDay})
				if end > 0 {
					next := day%7 + 1
					segmentsByDay[next] = append(segmentsByDay[next], [2]int{0, end})
				}
			}
		}
	}
	for day := 1; day <= 7; day++ {
		segments := segmentsByDay[day]
		sort.Slice(segments, func(i, j int) bool { return segments[i][0] < segments[j][0] })
		for i := 1; i < len(segments); i++ {
			if segments[i][0] < segments[i-1][1] {
				return nil, fmt.Errorf("bands must not overlap on weekday %d", day)
			}
		}
	}

	if err := normalizeTariffSource(&normalized.Source); err != nil {
		return nil, err
	}
	return normalized, nil
}

// normalizeTariffSource validates and trims provenance fields. Manual sources default
// an empty label to "Manual"; UK price-cap sources require region, payment method and a
// valid effective date range so an estimate cannot lose its provenance.
func normalizeTariffSource(source *EnergyTariffSource) error {
	source.Kind = strings.TrimSpace(source.Kind)
	source.Label = strings.TrimSpace(source.Label)
	source.Region = strings.TrimSpace(source.Region)
	source.PaymentMethod = strings.TrimSpace(source.PaymentMethod)
	source.EffectiveFrom = strings.TrimSpace(source.EffectiveFrom)
	source.EffectiveTo = strings.TrimSpace(source.EffectiveTo)
	for _, field := range []struct{ name, value string }{
		{"source region", source.Region},
		{"source payment method", source.PaymentMethod},
	} {
		if utf8.RuneCountInString(field.value) > maxEnergyTariffFieldLength {
			return fmt.Errorf("%s is too long", field.name)
		}
	}
	if source.Kind != EnergyTariffSourceManual && source.Kind != EnergyTariffSourceUKPriceCap {
		return fmt.Errorf("source kind must be manual or uk-price-cap")
	}
	if source.Label == "" {
		if source.Kind == EnergyTariffSourceManual {
			source.Label = "Manual"
		} else {
			return fmt.Errorf("tariff source label is required")
		}
	}
	if utf8.RuneCountInString(source.Label) > maxEnergyTariffLabelLength {
		return fmt.Errorf("tariff source label is too long")
	}
	if source.Kind == EnergyTariffSourceUKPriceCap {
		if source.Region == "" || source.PaymentMethod == "" || source.EffectiveFrom == "" || source.EffectiveTo == "" {
			return fmt.Errorf("UK price cap source requires region, payment method and effective dates")
		}
	}
	if source.EffectiveFrom != "" {
		if _, err := parseISODate(source.EffectiveFrom); err != nil {
			return fmt.Errorf("source effectiveFrom must be YYYY-MM-DD")
		}
	}
	if source.EffectiveTo != "" {
		if _, err := parseISODate(source.EffectiveTo); err != nil {
			return fmt.Errorf("source effectiveTo must be YYYY-MM-DD")
		}
	}
	if source.EffectiveFrom != "" && source.EffectiveTo != "" && source.EffectiveTo < source.EffectiveFrom {
		return fmt.Errorf("source effectiveTo must not precede effectiveFrom")
	}
	return nil
}

func validCurrencyCode(code string) bool {
	if len(code) != 3 {
		return false
	}
	for _, r := range code {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func validateTariffRate(value float64, name string) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > maxEnergyTariffRate {
		return fmt.Errorf("%s must be a non-negative finite number", name)
	}
	return nil
}

// parseClockMinutes parses a strict 24-hour HH:MM wall time into minutes after midnight.
// It rejects seconds, single-digit fields and 24:00 so band semantics stay unambiguous.
func parseClockMinutes(value string) (int, error) {
	if len(value) != 5 || value[2] != ':' {
		return 0, fmt.Errorf("invalid clock time")
	}
	hour := (int(value[0]-'0'))*10 + int(value[1]-'0')
	minute := (int(value[3]-'0'))*10 + int(value[4]-'0')
	if value[0] < '0' || value[0] > '9' || value[1] < '0' || value[1] > '9' ||
		value[3] < '0' || value[3] > '9' || value[4] < '0' || value[4] > '9' ||
		hour > 23 || minute > 59 {
		return 0, fmt.Errorf("invalid clock time")
	}
	return hour*60 + minute, nil
}

// parseISODate checks a strict YYYY-MM-DD calendar date and returns the normalized
// string for ordering checks in callers.
func parseISODate(value string) (string, error) {
	if len(value) != 10 || value[4] != '-' || value[7] != '-' {
		return "", fmt.Errorf("invalid date")
	}
	for _, index := range []int{0, 1, 2, 3, 5, 6, 8, 9} {
		if value[index] < '0' || value[index] > '9' {
			return "", fmt.Errorf("invalid date")
		}
	}
	// time.Date normalizes invalid dates, so reject dates that change when parsed.
	year := int(value[0]-'0')*1000 + int(value[1]-'0')*100 + int(value[2]-'0')*10 + int(value[3]-'0')
	month := int(value[5]-'0')*10 + int(value[6]-'0')
	day := int(value[8]-'0')*10 + int(value[9]-'0')
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return "", fmt.Errorf("invalid date")
	}
	// Leap-year aware day bounds.
	daysInMonth := [...]int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	maxDay := daysInMonth[month-1]
	if month == 2 && (year%4 == 0 && (year%100 != 0 || year%400 == 0)) {
		maxDay = 29
	}
	if day > maxDay {
		return "", fmt.Errorf("invalid date")
	}
	return value, nil
}
