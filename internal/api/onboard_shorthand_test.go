package api

import (
	"slices"
	"testing"
)

func TestShorthandInRentalMessages(t *testing.T) {
	for text, want := range map[string][2]int{ // first year, then the yearly rent
		"295k to renew 120k \n\nAll fees inclusive":     {295000, 120000},
		"850k to pay 650k yearly":                       {850000, 650000},
		"₦300,000 first year, renewal is ₦200,000":      {300000, 200000},
		"1.2m subsequent 900k":                          {1200000, 900000},
		"Rent 250k\nRenewal: 180k":                      {250000, 180000},
		"650k yearly, inspection 5k":                    {0, 0},
		"2 bedroom to pay 150k":                         {0, 0},
		"Pay 100k to renew 200k (typo, nothing to say)": {0, 0},
	} {
		var x listingExtract
		x.applyShorthand(text)
		if x.FirstYear != want[0] || x.Rent != want[1] {
			t.Errorf("%q: got first year %d, rent %d", text, x.FirstYear, x.Rent)
		}
	}
	for _, text := range []string{"steady water and light 💦💡", "constant light and water", "24/7 water and power"} {
		var x listingExtract
		x.applyShorthand(text)
		if x.Power != "always" && text != "24/7 water and power" {
			t.Errorf("%q: power %q", text, x.Power)
		}
		if !slices.Contains(x.Amenities, "Water") || !slices.Contains(x.Amenities, "24h light") {
			t.Errorf("%q: amenities %v", text, x.Amenities)
		}
	}
	var x listingExtract
	x.applyShorthand("No water. Light available")
	if len(x.Amenities) != 0 || x.Water != "" || x.Power != "" {
		t.Errorf("nothing to assume: %+v", x)
	}
}
