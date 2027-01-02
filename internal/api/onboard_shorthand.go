package api

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"campus-backend/internal/model"
)

// Rental messages use the same shorthand again and again. The free AI models often miss it, so what
// can be read for certain is read here and wins over the AI's answer.

const moneyWords = `(?:₦|#|n)?\s*(\d{1,3}(?:,\d{3})+|\d+(?:\.\d+)?)\s*([km])?`

var (
	// "295k to renew 120k", "850k to pay 650k yearly", "first year 300k, renewal is 200k", "850k subsequent 650k"
	firstThenRenewal = regexp.MustCompile(`(?i)` + moneyWords + `(?:\s+(?:for\s+)?(?:the\s+)?(?:first|1st)\s+(?:year|payment))?[\s,;.\-/|]*(?:and\s+|then\s+)?(?:to\s+renew|renewal|renews?|subsequent(?:ly)?|to\s+pay|next\s+years?)(?:\s+(?:payment|fee|rent|years?))?(?:\s+(?:is|at|with|of))?[\s:=\-]*` + moneyWords + `\b`)
	steadyLight      = regexp.MustCompile(`(?i)\b(?:steady|constant|stable|regular|uninterrupted|24\s*(?:/\s*7|hrs?|hours?))\s+(?:water\s*(?:and|&|\+|,)\s*)?(?:light|power|electricity)\b`)
	steadyWater      = regexp.MustCompile(`(?i)\b(?:running|steady|constant|stable|regular|24\s*(?:/\s*7|hrs?|hours?))\s+(?:(?:light|power)\s*(?:and|&|\+|,)\s*)?water\b`)
	hasWater         = regexp.MustCompile(`(?i)\bwater\b`)
	noWater          = regexp.MustCompile(`(?i)\bno\s+water\b`)
	borehole         = regexp.MustCompile(`(?i)\bbore\s?hole\b`)
)

func money(digits, suffix string) int {
	n, err := strconv.ParseFloat(strings.ReplaceAll(digits, ",", ""), 64)
	if err != nil {
		return 0
	}
	switch strings.ToLower(suffix) {
	case "k":
		n *= 1_000
	case "m":
		n *= 1_000_000
	}
	if n < 10_000 || n > 1_000_000_000 { // "2 to pay" is not rent
		return 0
	}
	return int(n)
}

// applyShorthand runs before clean, which keeps only the amenities a listing allows.
func (x *listingExtract) applyShorthand(text string) {
	if m := firstThenRenewal.FindStringSubmatch(text); m != nil {
		if first, renewal := money(m[1], m[2]), money(m[3], m[4]); renewal > 0 && first > renewal {
			x.FirstYear, x.Rent, x.RentPeriod, x.Deposit = first, renewal, model.RentYear, 0
		}
	}
	add := func(amenity string) {
		if !slices.ContainsFunc(x.Amenities, func(a string) bool { return strings.EqualFold(a, amenity) }) {
			x.Amenities = append(x.Amenities, amenity)
		}
	}
	// "steady water and light" says both are steady, whichever comes first.
	if steadyLight.MatchString(text) {
		x.Power = "always"
		add("24h light")
	}
	if hasWater.MatchString(text) && !noWater.MatchString(text) {
		add("Water")
		if borehole.MatchString(text) {
			x.Water = "borehole"
		} else if steadyWater.MatchString(text) {
			x.Water = "tap"
		}
	}
}
