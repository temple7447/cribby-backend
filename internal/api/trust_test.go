package api_test

import (
	"fmt"
	"testing"
	"time"
)

func TestLandlordTrustBadge(t *testing.T) {
	l := newLease(t)
	e := l.e
	trusted := func() bool {
		one := e.expect(200, "GET", path("/listings/%d", l.listingID), "", nil).(obj)["landlord_trusted"].(bool)
		for _, row := range e.expect(200, "GET", "/listings", "", nil).([]any) {
			if m := row.(obj); id(m) == l.listingID && m["landlord_trusted"].(bool) != one {
				t.Fatal("search and the listing page disagree")
			}
		}
		return one
	}
	now := time.Now().UTC()
	review := func(n, rating int) {
		_, u := e.signup(fmt.Sprintf("reviewer%d@gmail.com", n))
		e.exec(`INSERT INTO reviews (listing_id, user_id, rating, body, created_at, updated_at) VALUES (?,?,?,'ok',?,?)`, l.listingID, id(u), rating, now, now)
	}
	e.exec(`UPDATE listings SET verified = ?, landlord_verified = ? WHERE id = ?`, true, true, l.listingID)
	review(1, 5)
	review(2, 4)
	if trusted() {
		t.Fatal("two reviews are not enough")
	}
	review(3, 4)
	if !trusted() {
		t.Fatal("ID checked, a verified home and three good reviews should earn the badge")
	}
	e.exec(`UPDATE listings SET verified = ? WHERE id = ?`, false, l.listingID)
	if trusted() {
		t.Fatal("no verified home, no badge")
	}
	e.exec(`UPDATE listings SET verified = ?, landlord_verified = ? WHERE id = ?`, true, false, l.listingID)
	if trusted() {
		t.Fatal("no ID check, no badge")
	}
	e.exec(`UPDATE listings SET landlord_verified = ? WHERE id = ?`, true, l.listingID)
	review(4, 1)
	review(5, 1)
	if trusted() {
		t.Fatal("a poor average loses the badge")
	}
}
