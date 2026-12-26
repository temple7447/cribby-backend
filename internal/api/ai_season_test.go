package api

import (
	"strings"
	"testing"
	"time"
)

func TestSeasonNoteFollowsTheCalendar(t *testing.T) {
	at := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.UTC) }
	if got := seasonNote(at(2026, time.December, 25)); !strings.Contains(got, "Merry Christmas") {
		t.Fatalf("christmas day: %q", got)
	}
	if got := seasonNote(at(2026, time.December, 29)); !strings.Contains(got, "New Year") {
		t.Fatalf("between: %q", got)
	}
	if got := seasonNote(at(2027, time.January, 2)); !strings.Contains(got, "Happy New Year") {
		t.Fatalf("new year: %q", got)
	}
	if got := seasonNote(at(2027, time.March, 10)); got != "" {
		t.Fatalf("march should add nothing: %q", got)
	}
	// 31 Dec 23:30 UTC is already 1 Jan in West Africa.
	if got := seasonNote(time.Date(2026, time.December, 31, 23, 30, 0, 0, time.UTC)); !strings.Contains(got, "Happy New Year") {
		t.Fatalf("WAT midnight: %q", got)
	}
}
