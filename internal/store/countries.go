package store

import (
	"context"
	"sort"

	"campus-backend/internal/country"
	"campus-backend/internal/db"
)

// LiveCountries are the countries Cribby is open in, chosen by the owner in the dashboard.
// Nigeria is used when none are set.
func LiveCountries(ctx context.Context, ex db.Executor) ([]string, error) {
	rows, err := ex.Query(ctx, `SELECT code FROM live_countries ORDER BY code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		if country.Valid(c) {
			out = append(out, country.Normalize(c))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		out = []string{country.Default}
	}
	return out, nil
}

// SetLiveCountries replaces the list of open countries. Unknown codes are dropped.
func SetLiveCountries(ctx context.Context, ex db.Executor, codes []string) ([]string, error) {
	seen := map[string]bool{}
	var clean []string
	for _, c := range codes {
		if country.Valid(c) && !seen[country.Normalize(c)] {
			seen[country.Normalize(c)] = true
			clean = append(clean, country.Normalize(c))
		}
	}
	sort.Strings(clean)
	if _, err := ex.Exec(ctx, `DELETE FROM live_countries`); err != nil {
		return nil, err
	}
	for _, c := range clean {
		if _, err := ex.Exec(ctx, `INSERT INTO live_countries (code) VALUES (?)`, c); err != nil {
			return nil, err
		}
	}
	return clean, nil
}
