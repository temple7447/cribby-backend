package api

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"campus-backend/internal/ai"
	"campus-backend/internal/country"
	"campus-backend/internal/model"
)

// Hours ahead of UTC for the countries Cribby is most likely to serve (most of Africa doesn't use summer time).
var utcOffset = map[string]int{
	"NG": 1, "GH": 0, "KE": 3, "ZA": 2, "UG": 3, "TZ": 3, "RW": 2, "ET": 3, "EG": 2, "MA": 1, "DZ": 1, "TN": 1,
	"CM": 1, "SN": 0, "CI": 0, "BJ": 1, "TG": 0, "ZM": 2, "ZW": 2, "MW": 2, "BW": 2, "NA": 2, "MZ": 2, "AO": 1,
	"CD": 1, "SL": 0, "LR": 0, "GM": 0, "BF": 0, "ML": 0, "NE": 1, "TD": 1, "SD": 2, "SO": 3,
}

// localTime is the time where the person lives.
func localTime(code string, now time.Time) time.Time {
	off, ok := utcOffset[country.Normalize(code)]
	if !ok {
		off = 1
	}
	return now.UTC().Add(time.Duration(off) * time.Hour)
}

func partOfDay(t time.Time) string {
	switch h := t.Hour(); {
	case h < 5:
		return "late night"
	case h < 12:
		return "morning"
	case h < 17:
		return "afternoon"
	case h < 21:
		return "evening"
	}
	return "night"
}

// facts are the bits a rewrite must keep exactly: numbers, money, codes, references and links.
var factRe = regexp.MustCompile(`https?://\S+|[A-Za-z]*\d[\w,.\-/]*`)

func factsKept(orig, rewritten string) bool {
	for _, f := range factRe.FindAllString(orig, -1) {
		f = strings.TrimRight(f, ".,")
		if f != "" && !strings.Contains(rewritten, f) {
			return false
		}
	}
	return true
}

// personalize asks the AI to rewrite a notification for this person. It returns the original text
// when the AI is off, slow, or changes any fact.
func (s *Server) personalize(ctx context.Context, u *model.User, title, body string) (string, string) {
	if !s.cfg.PersonalMessages || !s.assistant.Configured() || u == nil {
		return title, body
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	c := country.Get(u.Country)
	now := localTime(c.Code, time.Now())
	first := "there"
	if f := strings.Fields(u.Name); len(f) > 0 {
		first = f[0]
	}
	who := "a Cribby user (student, landlord or home seeker)"
	if u.IsAdmin {
		who = "a member of the Cribby staff team"
	}
	prompt := fmt.Sprintf(`Rewrite this app notification for one person so it feels personal and human.

Person: first name %s; %s; lives in %s.
Their local time: %s, %s (%s).

Original title: %s
Original body: %s

Rules:
- Keep the meaning. Keep EVERY number, amount of money, code, reference, name and link exactly as written.
- Greet or nod to the time of day only when it fits (e.g. "Good morning, %s"). Never mention the weather.
- Warm, friendly, plain English that people in %s use. No slang overload, at most one emoji, no exclamation spam.
- Never invent facts, promises, discounts or deadlines.
- Title at most 60 characters. Body at most 170 characters.
Reply with JSON only: {"title": "...", "body": "..."}`,
		first, who, c.Name, now.Format("Monday"), now.Format("15:04"), partOfDay(now), title, body, first, c.Name)
	raw, err := s.assistant.Chat(ctx, []ai.Message{{Role: "user", Content: prompt}})
	if err != nil {
		return title, body
	}
	raw = strings.TrimSpace(raw)
	if i, j := strings.Index(raw, "{"), strings.LastIndex(raw, "}"); i >= 0 && j > i {
		raw = raw[i : j+1]
	}
	var out struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if json.Unmarshal([]byte(raw), &out) != nil {
		return title, body
	}
	out.Title, out.Body = strings.TrimSpace(out.Title), strings.TrimSpace(out.Body)
	if out.Title == "" || utf8.RuneCountInString(out.Title) > 80 || utf8.RuneCountInString(out.Body) > 220 ||
		(body != "" && out.Body == "") || !factsKept(title+" "+body, out.Title+" "+out.Body) {
		return title, body
	}
	return out.Title, out.Body
}
