package settings_test

import (
	"errors"
	"math"
	"testing"

	"node-herder/mocks"
	"node-herder/models/settings"
)

func validManualTariff() *settings.EnergyTariffConfig {
	return &settings.EnergyTariffConfig{
		Currency:             "gbp",
		UnitRate:             0.3211,
		StandingChargePerDay: 0.6159,
		Bands: []settings.EnergyTariffBand{
			{Days: []int{7, 1, 2, 3, 4, 5, 6}, Start: " 00:30 ", End: "04:30", Rate: 0.075},
		},
		Source: settings.EnergyTariffSource{Kind: settings.EnergyTariffSourceManual},
	}
}

func TestValidateEnergyTariffNormalizesManualAndPreset(t *testing.T) {
	config := validManualTariff()
	if err := settings.ValidateEnergyTariff(config); err != nil {
		t.Fatalf("valid manual tariff rejected: %v", err)
	}
	// Validation is pure: the caller's copy is not mutated; normalization happens on save.
	if config.Currency != "gbp" {
		t.Fatalf("ValidateEnergyTariff mutated caller currency to %q", config.Currency)
	}

	preset := &settings.EnergyTariffConfig{
		Currency:             "GBP",
		UnitRate:             0.3211,
		StandingChargePerDay: 0.6159,
		Source: settings.EnergyTariffSource{
			Kind:          settings.EnergyTariffSourceUKPriceCap,
			Label:         " UK price cap estimate ",
			Region:        "yorkshire",
			PaymentMethod: "direct_debit",
			EffectiveFrom: "2027-01-01",
			EffectiveTo:   "2027-03-31",
		},
	}
	if err := settings.ValidateEnergyTariff(preset); err != nil {
		t.Fatalf("valid preset rejected: %v", err)
	}
}

func TestValidateEnergyTariffRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*settings.EnergyTariffConfig)
	}{
		{"currency length", func(c *settings.EnergyTariffConfig) { c.Currency = "GB" }},
		{"currency digits", func(c *settings.EnergyTariffConfig) { c.Currency = "G1P" }},
		{"negative unit rate", func(c *settings.EnergyTariffConfig) { c.UnitRate = -0.01 }},
		{"nan unit rate", func(c *settings.EnergyTariffConfig) { c.UnitRate = math.NaN() }},
		{"infinite standing charge", func(c *settings.EnergyTariffConfig) { c.StandingChargePerDay = math.Inf(1) }},
		{"huge rate", func(c *settings.EnergyTariffConfig) { c.UnitRate = 100001 }},
		{"too many bands", func(c *settings.EnergyTariffConfig) {
			c.Bands = make([]settings.EnergyTariffBand, 17)
			for i := range c.Bands {
				c.Bands[i] = settings.EnergyTariffBand{Days: []int{1}, Start: "00:00", End: "01:00", Rate: 0.1}
			}
		}},
		{"band no days", func(c *settings.EnergyTariffConfig) { c.Bands[0].Days = nil }},
		{"band day zero", func(c *settings.EnergyTariffConfig) { c.Bands[0].Days = []int{0} }},
		{"band day eight", func(c *settings.EnergyTariffConfig) { c.Bands[0].Days = []int{8} }},
		{"band duplicate day", func(c *settings.EnergyTariffConfig) { c.Bands[0].Days = []int{1, 1} }},
		{"band malformed start", func(c *settings.EnergyTariffConfig) { c.Bands[0].Start = "0:30" }},
		{"band invalid hour", func(c *settings.EnergyTariffConfig) { c.Bands[0].Start = "24:00" }},
		{"band invalid minute", func(c *settings.EnergyTariffConfig) { c.Bands[0].End = "04:60" }},
		{"band equal times", func(c *settings.EnergyTariffConfig) { c.Bands[0].End = c.Bands[0].Start }},
		{"band negative rate", func(c *settings.EnergyTariffConfig) { c.Bands[0].Rate = -1 }},
		{"bands overlap same day", func(c *settings.EnergyTariffConfig) {
			c.Bands = append(c.Bands, settings.EnergyTariffBand{Days: []int{1}, Start: "04:00", End: "05:00", Rate: 0.1})
		}},
		{"bands overlap across midnight", func(c *settings.EnergyTariffConfig) {
			c.Bands = []settings.EnergyTariffBand{
				{Days: []int{1}, Start: "23:00", End: "02:00", Rate: 0.1},
				{Days: []int{2}, Start: "01:00", End: "03:00", Rate: 0.2},
			}
		}},
		{"source kind", func(c *settings.EnergyTariffConfig) { c.Source.Kind = "octopus" }},
		{"uk preset missing region", func(c *settings.EnergyTariffConfig) {
			c.Source = settings.EnergyTariffSource{Kind: settings.EnergyTariffSourceUKPriceCap, Label: "Cap", PaymentMethod: "direct_debit", EffectiveFrom: "2027-01-01", EffectiveTo: "2027-03-31"}
		}},
		{"uk preset missing label", func(c *settings.EnergyTariffConfig) {
			c.Source = settings.EnergyTariffSource{Kind: settings.EnergyTariffSourceUKPriceCap, Region: "london", PaymentMethod: "direct_debit", EffectiveFrom: "2027-01-01", EffectiveTo: "2027-03-31"}
		}},
		{"uk preset invalid from", func(c *settings.EnergyTariffConfig) {
			c.Source = settings.EnergyTariffSource{Kind: settings.EnergyTariffSourceUKPriceCap, Label: "Cap", Region: "london", PaymentMethod: "direct_debit", EffectiveFrom: "2027-02-30", EffectiveTo: "2027-03-31"}
		}},
		{"uk preset reversed dates", func(c *settings.EnergyTariffConfig) {
			c.Source = settings.EnergyTariffSource{Kind: settings.EnergyTariffSourceUKPriceCap, Label: "Cap", Region: "london", PaymentMethod: "direct_debit", EffectiveFrom: "2027-03-31", EffectiveTo: "2027-01-01"}
		}},
		{"source label too long", func(c *settings.EnergyTariffConfig) { c.Source.Label = string(make([]byte, 121)) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := validManualTariff()
			config.Bands = []settings.EnergyTariffBand{{Days: []int{1}, Start: "00:30", End: "04:30", Rate: 0.075}}
			tc.mutate(config)
			if err := settings.ValidateEnergyTariff(config); err == nil {
				t.Fatal("invalid tariff was accepted")
			}
		})
	}
	if err := settings.ValidateEnergyTariff(nil); err == nil {
		t.Fatal("nil tariff was accepted")
	}
}

func TestValidateEnergyTariffAllowsWrapWithoutOverlap(t *testing.T) {
	config := validManualTariff()
	config.Bands = []settings.EnergyTariffBand{
		{Days: []int{1}, Start: "23:00", End: "02:00", Rate: 0.1},
		{Days: []int{2}, Start: "02:00", End: "03:00", Rate: 0.2},
		{Days: []int{1}, Start: "02:00", End: "03:00", Rate: 0.2},
	}
	if err := settings.ValidateEnergyTariff(config); err != nil {
		t.Fatalf("adjacent wrap bands rejected: %v", err)
	}
}

func TestEnergyTariffCloneOwnsBands(t *testing.T) {
	var nilConfig *settings.EnergyTariffConfig
	if nilConfig.Clone() != nil {
		t.Fatal("nil clone should stay nil")
	}
	original := validManualTariff()
	clone := original.Clone()
	clone.Bands[0].Days[0] = 6
	clone.Bands[0].Rate = 99
	if original.Bands[0].Rate != 0.075 || original.Bands[0].Days[0] != 7 {
		t.Fatalf("clone aliased source bands: %+v", original.Bands[0])
	}
}

type energyTariffRepo struct {
	mocks.NopSettingsrepo
	config  *settings.AppConfig
	saveErr error
}

func (r *energyTariffRepo) Load() (*settings.AppConfig, error) {
	return r.config, nil
}

func (r *energyTariffRepo) SaveAppConfig(config *settings.AppConfig) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.config = config
	return nil
}

func TestAppConfigCacheSaveAndLoadEnergyTariff(t *testing.T) {
	repo := &energyTariffRepo{config: settings.NewAppConfig()}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cache.LoadEnergyTariff(); got != nil {
		t.Fatalf("initial tariff = %+v, want nil", got)
	}
	config := validManualTariff()
	if err := cache.SaveEnergyTariff(config); err != nil {
		t.Fatal(err)
	}
	saved := cache.LoadEnergyTariff()
	if saved == nil || saved.Currency != "GBP" || saved.Source.Label != "Manual" || saved.Bands[0].Start != "00:30" {
		t.Fatalf("saved tariff = %+v", saved)
	}
	if saved.Bands[0].Days[0] != 1 || saved.Bands[0].Days[6] != 7 {
		t.Fatalf("band days not sorted: %+v", saved.Bands[0].Days)
	}
	// Loading and mutating the copy cannot alter cache state.
	saved.UnitRate = 99
	if got := cache.LoadEnergyTariff(); got.UnitRate != 0.3211 {
		t.Fatalf("cache tariff aliased after load mutation: %+v", got)
	}
	// Invalid save leaves the previous tariff active.
	invalid := validManualTariff()
	invalid.Currency = "X"
	if err := cache.SaveEnergyTariff(invalid); err == nil {
		t.Fatal("invalid tariff saved")
	}
	if got := cache.LoadEnergyTariff(); got == nil || got.UnitRate != 0.3211 {
		t.Fatalf("previous tariff lost after rejected save: %+v", got)
	}
	if err := cache.SaveEnergyTariff(nil); err != nil {
		t.Fatal(err)
	}
	if got := cache.LoadEnergyTariff(); got != nil {
		t.Fatalf("tariff after clear = %+v, want nil", got)
	}
	// A failed store write restores the previously saved tariff.
	if err := cache.SaveEnergyTariff(config); err != nil {
		t.Fatal(err)
	}
	repo.saveErr = errors.New("disk full")
	if err := cache.SaveEnergyTariff(nil); err == nil {
		t.Fatal("clearing tariff succeeded despite store failure")
	}
	if got := cache.LoadEnergyTariff(); got == nil || got.UnitRate != 0.3211 {
		t.Fatalf("tariff after failed store write = %+v, want previous value", got)
	}
}

func TestAppConfigCacheClearsInvalidStoredEnergyTariff(t *testing.T) {
	config := settings.NewAppConfig()
	config.Hub.EnergyTariff = validManualTariff()
	config.Hub.EnergyTariff.Currency = "G1P"
	repo := &energyTariffRepo{config: config}
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cache.LoadEnergyTariff(); got != nil {
		t.Fatalf("invalid stored tariff survived startup: %+v", got)
	}
}
