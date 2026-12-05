package api_test

import (
	"bytes"
	"image"
	"image/color"
	stdjpeg "image/jpeg"
	"image/png"
	"testing"
	"time"
)

// picture draws a blocky test photo; the same seed gives the same scene at any size.
func picture(seed, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			cx, cy := x*9/w, y*8/h
			v := uint8((cx*cx*37 + cy*91 + (cx+1)*(cy+3)*seed*53) % 251)
			img.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	return img
}

func asJPEG(img image.Image, quality int) []byte {
	var b bytes.Buffer
	_ = stdjpeg.Encode(&b, img, &stdjpeg.Options{Quality: quality})
	return b.Bytes()
}

func TestCopiedPhotoIsHeldForReview(t *testing.T) {
	l := newLease(t)
	e := l.e
	status := func(listing int) string {
		for _, row := range e.expect(200, "GET", "/admin/listings", l.admin, nil).([]any) {
			if m := row.(obj); id(m) == listing {
				return m["status"].(string)
			}
		}
		t.Fatalf("listing %d missing", listing)
		return ""
	}
	mine := func(owner int) int {
		n := e.createListing()
		e.exec(`UPDATE listings SET owner_id = ? WHERE id = ?`, owner, n)
		return n
	}
	// Photos are added as the owner would, then the home is put live, so a later upload is judged on its own.
	add := func(listing int, token string, data []byte, ct string) obj {
		code, out := e.upload(path("/listings/%d/photos", listing), token, "p", ct, data, nil)
		if code != 200 {
			t.Fatalf("upload: %d %v", code, out)
		}
		return out.(obj)
	}
	flags := func(listing int) int {
		return e.count(`SELECT COUNT(*) FROM listing_flags WHERE listing_id = ?`, listing)
	}

	first := add(l.listingID, l.landlord, asJPEG(picture(3, 900, 640), 92), "image/jpeg")
	e.exec(`UPDATE listings SET status = 'approved' WHERE id = ?`, l.listingID)

	own := mine(l.landlordID)
	add(own, l.landlord, asJPEG(picture(3, 900, 640), 92), "image/jpeg")
	other := mine(l.tenantID)
	add(other, l.tenant, asJPEG(picture(5, 900, 640), 92), "image/jpeg")
	if flags(own) != 0 || flags(other) != 0 {
		t.Fatal("your own photo, or a different one, is not a copy")
	}

	thief := mine(l.tenantID)
	e.exec(`UPDATE listings SET status = 'approved' WHERE id = ?`, thief)
	add(thief, l.tenant, asJPEG(picture(3, 450, 320), 45), "image/jpeg") // smaller and squashed, as WhatsApp does
	if flags(thief) != 1 || status(thief) != "pending" {
		t.Fatalf("copy not held: %d flags, %s", flags(thief), status(thief))
	}
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 100, 100)))
	add(other, l.tenant, b.Bytes(), "image/png") // a blank picture says nothing about who took it
	if n := e.count(`SELECT COUNT(*) FROM listing_photo_hashes WHERE listing_id = ?`, other); n != 1 {
		t.Fatalf("blank photo fingerprinted: %d", n)
	}

	// A deleted photo stops counting, and homes with fingerprints can still be erased.
	photo := list(first["photos"])[0].(obj)["id"]
	e.expect(200, "DELETE", path("/listings/%d/photos/%s", l.listingID, photo), l.landlord, nil)
	if n := e.count(`SELECT COUNT(*) FROM listing_photo_hashes WHERE listing_id = ?`, l.listingID); n != 0 {
		t.Fatalf("fingerprint kept: %d", n)
	}
	e.expect(204, "DELETE", path("/admin/listings/%d", thief), l.admin, nil)
}

func TestAmbassadorFreeBoosts(t *testing.T) {
	l := newLease(t)
	e := l.e
	use := func(status, listing int) any {
		return e.expect(status, "POST", path("/verifier/boosts/%d", listing), l.landlord, nil)
	}
	use(403, l.listingID) // not a verifier
	e.exec(`INSERT INTO verifiers (user_id, kind, campus, verified_count, created_at) VALUES (?, 'student', 'UNIBEN', 4, ?)`, l.landlordID, time.Now().UTC())
	use(403, l.listingID) // no tier yet
	e.exec(`UPDATE verifiers SET verified_count = 15 WHERE user_id = ?`, l.landlordID)
	second, third, theirs := e.createListing(), e.createListing(), e.createListing()
	e.exec(`UPDATE listings SET owner_id = ? WHERE id IN (?,?)`, l.landlordID, second, third)

	use(404, theirs) // only your own homes
	if me := use(200, l.listingID).(obj); me["boosts_per_month"] != 2.0 || me["boosts_left"] != 1.0 {
		t.Fatalf("got %v", me)
	}
	if !e.expect(200, "GET", path("/listings/%d", l.listingID), "", nil).(obj)["boosted"].(bool) {
		t.Fatal("home not featured")
	}
	use(409, l.listingID) // already featured: nothing is wasted
	e.exec(`UPDATE listings SET status = 'pending' WHERE id = ?`, second)
	use(409, second) // not live
	e.exec(`UPDATE listings SET status = 'approved' WHERE id = ?`, second)
	use(200, second)
	use(409, third) // none left this month
	e.exec(`UPDATE perk_boosts SET created_at = ?`, time.Now().UTC().AddDate(0, -2, 0))
	use(200, third) // a new month
	e.expect(204, "DELETE", path("/admin/users/%d", l.landlordID), l.admin, nil)
}

func TestSuccessStories(t *testing.T) {
	l := newLease(t)
	e := l.e
	story := obj{"kind": "home", "campus": "UNIBEN", "body": "I found my room in four days and saw it first."}
	e.expect(401, "POST", "/stories", "", story)
	e.expect(422, "POST", "/stories", l.tenant, obj{"kind": "home", "body": "too short"})
	e.expect(422, "POST", "/stories", l.tenant, obj{"kind": "car", "body": story["body"]})
	n := id(e.expect(201, "POST", "/stories", l.tenant, story).(obj))
	public := func() []any { return e.expect(200, "GET", "/stories", "", nil).([]any) }
	if len(public()) != 0 {
		t.Fatal("nothing is public before review")
	}
	e.expect(403, "GET", "/admin/stories", l.tenant, nil)
	e.expect(403, "PATCH", path("/admin/stories/%d", n), l.tenant, obj{"decision": "approve"})
	if rows := e.expect(200, "GET", "/admin/stories", l.admin, nil).([]any); len(rows) != 1 || rows[0].(obj)["email"] != "tenant@gmail.com" {
		t.Fatalf("queue: %v", rows)
	}
	e.expect(204, "PATCH", path("/admin/stories/%d", n), l.admin, obj{"decision": "approve"})
	if rows := public(); len(rows) != 1 || rows[0].(obj)["email"] != nil || rows[0].(obj)["user_id"] != nil {
		t.Fatalf("public: %v", rows)
	}
	e.expect(201, "POST", "/stories", l.tenant, story)
	e.expect(409, "POST", "/stories", l.tenant, story) // two is enough
	e.expect(204, "DELETE", path("/admin/stories/%d", n), l.admin, nil)
	e.expect(404, "DELETE", path("/admin/stories/%d", n), l.admin, nil)
	e.expect(204, "DELETE", path("/admin/users/%d", l.tenantID), l.admin, nil) // goes with the account
}

// twoRoommates signs up two verified students; only the second has a roommate post.
func twoRoommates(t *testing.T) (e *env, ada, ben string, adaID, benID, benPost int) {
	e = newEnv(t)
	ada, au := e.signup("ada@gmail.com")
	ben, bu := e.signup("ben@gmail.com")
	e.verifyUser(id(au))
	e.verifyUser(id(bu))
	return e, ada, ben, id(au), id(bu), e.createRoommateProfile(ben)
}

func TestRoommateChatReachesBothPeople(t *testing.T) {
	e, ada, ben, adaID, benID, post := twoRoommates(t)
	chats := func(token string) []any { return e.expect(200, "GET", "/conversations", token, nil).([]any) }
	c := id(e.expect(201, "POST", "/conversations", ada, obj{"kind": "roommate", "roommate_profile_id": post}).(obj))
	if len(chats(ben)) != 0 {
		t.Fatal("a chat nobody has written in shouldn't appear")
	}
	e.expect(201, "POST", path("/conversations/%d/messages", c), ada, obj{"text": "Hi Ben"})
	got := chats(ben)
	if len(got) != 1 {
		t.Fatalf("Ben never sees it: %v", got)
	}
	in := got[0].(obj)
	if id(in) != c || num(in, "counterpart_user_id") != adaID || list(in["messages"])[0].(obj)["sender"] != "them" {
		t.Fatalf("wrong side: %v", in)
	}
	if n := len(e.mail.messages); n != 1 || e.mail.messages[0].To != "ben@gmail.com" {
		t.Fatalf("emails: %v", e.mail.messages)
	}
	if m := e.expect(201, "POST", path("/conversations/%d/messages", c), ben, obj{"text": "Hi Ada"}).(obj); m["sender"] != "me" {
		t.Fatalf("reply: %v", m)
	}
	msgs := list(e.expect(200, "GET", path("/conversations/%d", c), ada, nil).(obj)["messages"])
	if len(msgs) != 2 || msgs[0].(obj)["sender"] != "me" || msgs[1].(obj)["sender"] != "them" {
		t.Fatalf("Ada's view: %v", msgs)
	}
	// Ben answering from Ada's post carries on in the same chat.
	adaPost := e.createRoommateProfile(ada)
	if again := id(e.expect(201, "POST", "/conversations", ben, obj{"kind": "roommate", "roommate_profile_id": adaPost}).(obj)); again != c {
		t.Fatalf("second chat opened: %d", again)
	}
	stranger, su := e.signup("stranger@gmail.com")
	e.verifyUser(id(su))
	e.expect(404, "GET", path("/conversations/%d", c), stranger, nil)
	e.expect(200, "POST", "/blocks", ada, obj{"blocked_user_id": benID})
	e.expect(403, "POST", path("/conversations/%d/messages", c), ben, obj{"text": "hello?"})
}

func TestRentingTeam(t *testing.T) {
	e, ada, ben, adaID, benID, post := twoRoommates(t)
	team := func(status int, method, p, token string, body any) (obj, []any) {
		out := e.expect(status, method, p, token, body)
		if status != 200 {
			return nil, nil
		}
		tm, _ := out.(obj)["team"].(obj)
		return tm, list(out.(obj)["invites"])
	}
	home := e.createListing()
	team(403, "POST", "/team/invites", ada, obj{"user_id": benID}) // never spoken
	c := id(e.expect(201, "POST", "/conversations", ada, obj{"kind": "roommate", "roommate_profile_id": post}).(obj))
	e.expect(201, "POST", path("/conversations/%d/messages", c), ada, obj{"text": "Hi"})
	team(400, "POST", "/team/invites", ada, obj{"user_id": adaID})
	tm, _ := team(200, "POST", "/team/invites", ada, obj{"user_id": benID})
	team(200, "POST", "/team/invites", ada, obj{"user_id": benID}) // asking twice is harmless
	if len(list(tm["members"])) != 2 {
		t.Fatalf("team: %v", tm)
	}
	mine, invites := team(200, "GET", "/team", ben, nil)
	if mine != nil || len(invites) != 1 {
		t.Fatalf("Ben should only have an invite: %v %v", mine, invites)
	}
	team(409, "PUT", path("/team/homes/%d", home), ben, nil) // not in yet
	tid := num(invites[0].(obj), "team_id")
	stranger, _ := e.signup("stranger@gmail.com")
	team(404, "POST", path("/team/invites/%d/accept", tid), stranger, nil)
	tm, invites = team(200, "POST", path("/team/invites/%d/accept", tid), ben, nil)
	if tm == nil || len(invites) != 0 || num(tm, "max_price") == 0 {
		t.Fatalf("joined: %v %v", tm, invites)
	}

	team(200, "PUT", path("/team/homes/%d", home), ada, nil)
	tm, _ = team(200, "PUT", path("/team/homes/%d", home), ben, nil)
	homes := list(tm["homes"])
	if len(homes) != 1 || len(list(homes[0].(obj)["liked_by"])) != 2 || homes[0].(obj)["mine"] != true {
		t.Fatalf("shortlist: %v", homes)
	}
	team(404, "PUT", "/team/homes/99999", ada, nil)
	// Someone who joined can't be thrown out, only leave.
	if tm, _ = team(200, "DELETE", path("/team/members/%d", benID), ada, nil); len(list(tm["members"])) != 2 {
		t.Fatal("Ben was removed")
	}
	if tm, _ = team(200, "DELETE", "/team", ben, nil); tm != nil {
		t.Fatal("Ben is still in")
	}
	if tm, _ = team(200, "GET", "/team", ada, nil); len(list(tm["members"])) != 1 || len(list(list(tm["homes"])[0].(obj)["liked_by"])) != 1 {
		t.Fatalf("after Ben left: %v", tm)
	}
	team(200, "POST", "/team/invites", ada, obj{"user_id": benID})
	admin, au := e.signup("boss@gmail.com")
	e.makeAdmin(id(au))
	e.expect(204, "DELETE", path("/admin/users/%d", adaID), admin, nil)
	if n := e.count(`SELECT COUNT(*) FROM rent_teams`) + e.count(`SELECT COUNT(*) FROM rent_team_members`) + e.count(`SELECT COUNT(*) FROM rent_team_homes`); n != 0 {
		t.Fatalf("an empty team was left behind: %d rows", n)
	}
}

func TestBuyingForSomeoneElse(t *testing.T) {
	s := newShop(t)
	e := s.e
	buy := func(status int, email string) any {
		return e.expect(status, "POST", path("/market/%d/orders", s.item), s.buyer, obj{"buyer_phone": "0809 111 2222", "recipient_email": email})
	}
	e.signup("unconfirmed@gmail.com")
	buy(422, "nobody@gmail.com")
	buy(422, "unconfirmed@gmail.com")
	buy(409, "seller@gmail.com")
	oid := id(buy(201, " Other@gmail.com ").(obj))
	e.expect(404, "GET", path("/orders/%d", oid), s.other, nil) // nothing to see until it is paid
	if code := s.webhook(s.ref(oid), 1_500_000, "valid-signature"); code != 200 {
		t.Fatalf("webhook: %d", code)
	}
	got := s.get(s.other, oid)
	if got["role"] != "recipient" || got["paid_by"] == "" || got["seller_phone"] == "" || got["status"] != "paid" {
		t.Fatalf("recipient sees: %v", got)
	}
	if o := s.get(s.seller, oid); o["role"] != "seller" || o["for"] == nil {
		t.Fatalf("seller sees: %v", o)
	}
	if rows := e.expect(200, "GET", "/orders", s.other, nil).([]any); len(rows) != 1 {
		t.Fatalf("recipient's orders: %v", rows)
	}
	e.expect(403, "POST", path("/orders/%d/confirm", oid), s.buyer, nil) // only the person who has it can say so
	e.expect(403, "POST", path("/orders/%d/handed-over", oid), s.other, nil)
	e.expect(409, "POST", path("/orders/%d/cancel", oid), s.other, nil)
	e.expect(200, "POST", path("/orders/%d/handed-over", oid), s.seller, nil)
	if o := e.expect(200, "POST", path("/orders/%d/confirm", oid), s.other, nil).(obj); o["status"] != "completed" {
		t.Fatalf("confirm: %v", o)
	}
}
