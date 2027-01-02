package api_test

import (
	"strings"
	"testing"
)

func TestAIListingExtractFillsTheFormAndKeepsThePhonePrivate(t *testing.T) {
	e, admin, _, _ := adminAIFixture(t)
	student, _ := e.signup("nosy-onboard@gmail.com")
	e.expect(403, "POST", "/admin/ai/listing-extract", student, obj{"text": "room"})
	mod, mu := e.signup("mod-onboard@gmail.com")
	e.verifyUser(id(mu))
	e.expect(200, "PUT", "/admin/staff/"+itoa(id(mu)), admin, obj{"role": "moderator"})
	e.expect(403, "POST", "/admin/ai/listing-extract", mod, obj{"text": "room"})
	e.expect(403, "POST", "/admin/listings/onboard", mod, obj{"title": "Sneaky home"})
	e.expect(422, "POST", "/admin/ai/listing-extract", admin, obj{"text": "   "})

	e.ai.reply = `{"title":"New 1 bedroom flat at Golden Empire","type":"self-contained","rent":650000,"first_year":850000,"rent_period":"yearly","people":-2,"inspection_fee":5000,"bedrooms":1,"amenities":["balcony","Helipad"],"water":"lots","power":"most_of_day","address":"Golden Empire, Umuchima","description":"A new one bedroom flat upstairs. Call 08031234567.","check":["850k or 650k?"]}`
	out := e.expect(200, "POST", "/admin/ai/listing-extract", admin, obj{
		"text":  "Virgin 1 bedroom flat\n850k to pay 650k yearly\nCall 0803 123 4567",
		"types": []string{"Self-contained", "Flat"}, "amenities": []string{"Balcony", "Water"},
	}).(obj)
	brief := e.ai.messages()[1]["content"].(string)
	if strings.Contains(brief, "0803") || !strings.Contains(brief, "650k yearly") {
		t.Fatalf("the phone number must not reach the AI:\n%s", brief)
	}
	if out["landlord_phone"] != "08031234567" || out["type"] != "Self-contained" || out["rent_period"] != "year" ||
		out["people"].(float64) != 0 || out["water"] != "" || len(list(out["amenities"])) != 1 {
		t.Fatalf("extract: %v", out)
	}
	if !strings.HasPrefix(out["description"].(string), "First year: ₦850,000. From the second year: ₦650,000 a year.") {
		t.Fatalf("the first year's price must lead the description: %v", out["description"])
	}
	if strings.Contains(out["description"].(string), "0803") || len(list(out["check"])) != 3 || out["rent"].(float64) != 650000 {
		t.Fatalf("no phone in the description, and the inspection fee is flagged: %v", out)
	}
}

func TestStaffCanOnboardManyHomesUnderTheLandlordsName(t *testing.T) {
	e, admin, _, _ := adminAIFixture(t)
	post := func(i int) obj {
		return e.expect(201, "POST", "/admin/listings/onboard", admin, obj{
			"title": "Onboarded home " + itoa(i), "type": "Self-contained", "price_per": 100000 + i, "rent_period": "year",
			"latitude": 5.4 + float64(i)/100, "longitude": 7.0, "address": "Street " + itoa(i), "landlord_name": "Umuchima Families",
		}).(obj)
	}
	var last obj
	for i := 0; i < 7; i++ {
		last = post(i)
	}
	if last["landlord_name"] != "Umuchima Families" || last["status"] != "approved" {
		t.Fatalf("listing: %v", last)
	}
}
