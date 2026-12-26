package api

import (
	"strings"
	"testing"
	"time"
)

func TestSeasonNoteFollowsTheCalendar(t *testing.T) {
	at := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.UTC) }
	cases := []struct {
		when time.Time
		want string
	}{
		{at(2026, time.December, 25), "Merry Christmas"},
		{at(2026, time.December, 29), "New Year"},
		{at(2027, time.January, 2), "Happy New Year"},
		{at(2027, time.February, 14), "Valentine"},
		{at(2027, time.March, 8), "Women's Day"},
		{at(2027, time.March, 26), "Easter"}, // Good Friday 2027
		{at(2027, time.March, 29), "Easter"}, // Easter Monday 2027
		{at(2027, time.February, 20), "Ramadan"},
		{at(2027, time.March, 10), "Eid Mubarak"},
		{at(2027, time.May, 17), "Eid Mubarak"},
		{at(2027, time.May, 9), "Mother's Day"},   // 2nd Sunday of May 2027
		{at(2027, time.June, 20), "Father's Day"}, // 3rd Sunday of June 2027
		{at(2027, time.October, 1), "Independence"},
		{at(2027, time.September, 20), "new school session"},
		{at(2026, time.November, 27), "Black Friday"},
	}
	for _, c := range cases {
		if got := seasonNote(c.when); !strings.Contains(got, c.want) {
			t.Errorf("%s: want %q in %q", c.when.Format("2006-01-02"), c.want, got)
		}
	}
	if got := seasonNote(at(2027, time.April, 10)); got != "" {
		t.Errorf("a quiet day should add nothing: %q", got)
	}
	// 31 Dec 23:30 UTC is already 1 Jan in West Africa.
	if got := seasonNote(time.Date(2026, time.December, 31, 23, 30, 0, 0, time.UTC)); !strings.Contains(got, "Happy New Year") {
		t.Errorf("WAT midnight: %q", got)
	}
}

func TestEasterDates(t *testing.T) {
	for y, want := range map[int]time.Time{2026: day(2026, 4, 5), 2027: day(2027, 3, 28), 2028: day(2028, 4, 16), 2030: day(2030, 4, 21)} {
		if got := easterSunday(y); !got.Equal(want) {
			t.Errorf("Easter %d = %v, want %v", y, got, want)
		}
	}
}
