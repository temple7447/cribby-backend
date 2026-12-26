package api

import (
	"strings"
	"time"
)

// A celebration the marketing writer should know about. Windows are whole days in
// West Africa Time, inclusive.
type celebration struct {
	name string
	from time.Time
	to   time.Time
	mood string
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// easterSunday uses the standard computus (Gregorian).
func easterSunday(y int) time.Time {
	a, b, c := y%19, y/100, y%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	dd := (h+l-7*m+114)%31 + 1
	return day(y, time.Month(month), dd)
}

// nthWeekday returns the nth given weekday (n>=1) of a month.
func nthWeekday(y int, m time.Month, wd time.Weekday, n int) time.Time {
	t := day(y, m, 1)
	for t.Weekday() != wd {
		t = t.AddDate(0, 0, 1)
	}
	return t.AddDate(0, 0, 7*(n-1))
}

// Islamic dates move about 11 days earlier each year and depend on the moon, so these are
// the expected dates and can be a day out. Years not listed simply add nothing.
var islamic = map[int]struct{ ramadan, fitr, adha time.Time }{
	2026: {day(2026, 2, 18), day(2026, 3, 20), day(2026, 5, 27)},
	2027: {day(2027, 2, 8), day(2027, 3, 10), day(2027, 5, 17)},
	2028: {day(2028, 1, 28), day(2028, 2, 27), day(2028, 5, 5)},
	2029: {day(2029, 1, 16), day(2029, 2, 15), day(2029, 4, 24)},
	2030: {day(2030, 1, 6), day(2030, 2, 4), day(2030, 4, 13)},
}

func celebrationsFor(y int) []celebration {
	var cs []celebration
	add := func(name string, from, to time.Time, mood string) {
		cs = append(cs, celebration{name, from, to, mood})
	}
	add("Christmas", day(y, 12, 15), day(y, 12, 24), "Christmas is coming. Students are packing to travel home for the holidays.")
	add("Christmas Day", day(y, 12, 25), day(y, 12, 26), "People are celebrating Christmas right now (and Boxing Day on the 26th). Open with a warm Merry Christmas.")
	add("between Christmas and New Year", day(y, 12, 27), day(y, 12, 31), "The week between Christmas and New Year. People are travelling, resting and planning the new year.")
	add("New Year", day(y, 1, 1), day(y, 1, 5), "It is the new year. Open with a warm Happy New Year; people are making new-year plans and students are getting ready to resume.")
	add("Valentine's Day", day(y, 2, 12), day(y, 2, 14), "Valentine's Day. Keep it friendly and wholesome (love your space, love your roommates, a home you love). Nothing romantic or suggestive.")
	add("International Women's Day", day(y, 3, 6), day(y, 3, 8), "International Women's Day on 8 March. Celebrate women students and women landlords; a respectful, safe-housing angle.")
	add("Ghana Independence Day", day(y, 3, 6), day(y, 3, 6), "Ghana's Independence Day (6 March). A warm congratulations to Ghanaian students; keep it light and respectful.")
	add("Workers' Day", day(y, 5, 1), day(y, 5, 1), "Workers' Day (1 May). Thank hard-working people, including landlords and agents who keep homes safe and honest.")
	add("Africa Day", day(y, 5, 25), day(y, 5, 25), "Africa Day (25 May). Celebrate students across Africa and pride in the continent.")
	add("Children's Day", day(y, 5, 27), day(y, 5, 27), "Children's Day in Nigeria (27 May). Light and warm; no pressure to sell.")
	add("Mother's Day", nthWeekday(y, 5, time.Sunday, 2).AddDate(0, 0, -2), nthWeekday(y, 5, time.Sunday, 2), "Mother's Day. Thank mothers and tell students to call home; a warm, family tone.")
	add("Father's Day", nthWeekday(y, 6, time.Sunday, 3).AddDate(0, 0, -2), nthWeekday(y, 6, time.Sunday, 3), "Father's Day. Thank fathers and the families who help students find safe homes.")
	add("South Africa Freedom Day", day(y, 4, 25), day(y, 4, 27), "South Africa's Freedom Day (27 April). A respectful note to South African students.")
	add("Heritage Day (South Africa)", day(y, 9, 22), day(y, 9, 24), "Heritage Day in South Africa (24 September). Celebrate culture, food and community.")
	add("new academic session", day(y, 9, 10), day(y, 10, 31), "A new school session is starting. Fresh students need homes and roommates; good rooms go fast, so look early and avoid scams.")
	add("Nigeria Independence Day", day(y, 9, 28), day(y, 10, 1), "Nigeria's Independence Day (1 October). Proud, warm and positive; nothing political.")
	add("International Students' Day", day(y, 11, 15), day(y, 11, 17), "International Students' Day (17 November). Celebrate students.")
	add("Black Friday", nthWeekday(y, 11, time.Friday, 4).AddDate(0, 0, -3), nthWeekday(y, 11, time.Friday, 4).AddDate(0, 0, 3), "Black Friday week. Students hunt for deals; point them to the free marketplace and free room listings. Do not invent discounts.")
	add("Kenya Jamhuri Day", day(y, 12, 10), day(y, 12, 12), "Kenya's Jamhuri Day (12 December). A warm note to Kenyan students.")

	e := easterSunday(y)
	add("Easter", e.AddDate(0, 0, -3), e.AddDate(0, 0, 1), "Easter weekend (Good Friday to Easter Monday). A respectful, warm Happy Easter; students are travelling and resting.")
	if d, ok := islamic[y]; ok {
		add("Ramadan", d.ramadan, d.fitr.AddDate(0, 0, -1), "It is Ramadan. Be respectful and gentle: Ramadan Kareem, patience, community. Do not use party or food-heavy imagery.")
		add("Eid al-Fitr", d.fitr, d.fitr.AddDate(0, 0, 1), "Eid al-Fitr. Open with a warm Eid Mubarak.")
		add("Eid al-Adha", d.adha.AddDate(0, 0, -1), d.adha.AddDate(0, 0, 1), "Eid al-Adha. Open with a warm Eid Mubarak.")
	}
	return cs
}

// seasonNote tells the marketing writer what people are celebrating right now, so posts
// feel timely. It is empty when nothing is on. West Africa Time (UTC+1).
func seasonNote(now time.Time) string {
	w := now.In(time.FixedZone("WAT", 3600))
	today := day(w.Year(), w.Month(), w.Day())
	var moods []string
	for _, c := range celebrationsFor(w.Year()) {
		if !today.Before(c.from) && !today.After(c.to) {
			moods = append(moods, c.mood)
		}
	}
	if len(moods) == 0 {
		return ""
	}
	return "\nSEASON RIGHT NOW: " + strings.Join(moods, " ") +
		" Let the post feel timely: a warm greeting that fits the occasion, an emoji or two, and an angle that connects to finding a safe home, a roommate or a good deal. Respect the occasion's tone. " +
		"Never invent a discount, giveaway, prize or deadline that was not given to you. The image prompt should match the occasion (warm Nigerian setting, a cosy room), still with no text in the image."
}
