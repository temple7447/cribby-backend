package api

import "time"

// seasonNote tells the marketing writer what people are celebrating right now, so posts
// feel timely. It is empty outside the festive weeks. West Africa Time (UTC+1).
func seasonNote(now time.Time) string {
	now = now.In(time.FixedZone("WAT", 3600))
	m, d := now.Month(), now.Day()
	var mood string
	switch {
	case m == time.December && d >= 15 && d <= 24:
		mood = "Christmas is coming. Students are packing to travel home for the holidays."
	case m == time.December && d >= 25 && d <= 26:
		mood = "People are celebrating Christmas right now (and Boxing Day on the 26th). Open with a warm Merry Christmas."
	case m == time.December && d >= 27:
		mood = "The week between Christmas and New Year. People are travelling, resting and planning the new year."
	case m == time.January && d <= 5:
		mood = "It is the new year. Open with a warm Happy New Year; people are making new-year plans and students are getting ready to resume."
	default:
		return ""
	}
	return "\nSEASON RIGHT NOW: " + mood +
		" Let the post feel festive: a warm greeting, a Christmas or New Year emoji or two, and a fitting angle such as 'new year, new home', finding a room before school resumes, or staying safe from housing scams while travelling. " +
		"Never invent a discount, giveaway, prize or deadline that was not given to you. The image prompt should also be festive (lights, decorations, snow-free warm Nigerian celebration, a cosy room), still with no text in the image."
}
