package api_test

import (
	"testing"
	"time"
)

func TestMarketerTargetsTasksAndLoggedWork(t *testing.T) {
	e := newEnv(t)
	admin, adminUser := e.signup("boss@gmail.com")
	e.makeAdmin(id(adminUser))
	token, user := e.signup("marketer@gmail.com")
	other, _ := e.signup("other@gmail.com")

	today := time.Now().In(time.FixedZone("WAT", 3600)).Format("2006-01-02")
	body := obj{"email": "marketer@gmail.com", "code": "Shed-01", "start_date": today}
	e.expect(403, "PUT", "/admin/marketers", token, body)
	e.expect(404, "PUT", "/admin/marketers", admin, obj{"email": "nobody@gmail.com", "code": "shed-01", "start_date": today})
	e.expect(422, "PUT", "/admin/marketers", admin, obj{"email": "marketer@gmail.com", "code": "shed-01", "start_date": "soon"})
	e.expect(200, "PUT", "/admin/marketers", admin, body)

	if got := e.expect(200, "GET", "/marketer/me", other, nil).(obj); got["dashboard"] != nil {
		t.Fatalf("not a marketer: %v", got)
	}
	e.expect(403, "POST", "/marketer/entries", other, obj{"kind": "group", "title": "x"})
	e.expect(403, "GET", "/admin/marketers", token, nil)

	signupWithRef(e, "joined@gmail.com", "shed-01")

	e.expect(422, "POST", "/marketer/entries", token, obj{"kind": "story", "title": "Ada", "detail": "Found a room"})
	e.expect(200, "POST", "/marketer/entries", token, obj{"kind": "story", "title": "Ada", "detail": "Found a room", "consent": true})
	e.expect(200, "POST", "/marketer/entries", token, obj{"kind": "group", "title": "300L group", "people": 200})
	e.expect(409, "POST", "/marketer/entries", token, obj{"kind": "group", "title": "300l GROUP"})

	base := path("/admin/marketers/%d", id(user))
	d := e.expect(200, "POST", base+"/tasks", admin, obj{"title": "Visit 3 landlords", "due_date": today}).(obj)
	task := id(list(d["tasks"])[0].(obj))
	e.expect(404, "PATCH", path("/marketer/tasks/%d", task+999), token, obj{"done": true})
	d = e.expect(200, "PATCH", path("/marketer/tasks/%d", task), token, obj{"done": true, "note": "done two"}).(obj)
	if list(d["tasks"])[0].(obj)["done"] != true {
		t.Fatalf("task not ticked: %v", d["tasks"])
	}

	month := list(d["months"])[0].(obj)
	done, target := month["done"].(obj), month["target"].(obj)
	if num(d, "current") != 1 || num(done, "signups") != 1 || num(done, "groups") != 1 || num(done, "stories") != 1 || num(done, "homes") != 0 {
		t.Fatalf("progress: %v", month)
	}
	if num(target, "homes") != 10 || num(target, "signups") != 50 || month["met"] != false {
		t.Fatalf("contract targets: %v", month)
	}

	// changed targets survive saving the marketer again
	e.expect(200, "PUT", base+"/targets/1", admin, obj{"homes": 0, "signups": 1, "groups": 1, "stories": 1})
	all := list(e.expect(200, "PUT", "/admin/marketers", admin, body))
	month = list(all[0].(obj)["months"])[0].(obj)
	if month["met"] != true || num(month["target"].(obj), "signups") != 1 {
		t.Fatalf("edited targets: %v", month)
	}

	// removing the role removes the work but keeps the referral code
	e.expect(204, "DELETE", base, admin, nil)
	if n := e.count(`SELECT COUNT(*) FROM marketer_entries`); n != 0 {
		t.Fatalf("entries left: %d", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM referrals WHERE code = 'shed-01'`); n != 1 {
		t.Fatalf("referrals: %d", n)
	}

	// an account with marketer data can still be deleted
	e.expect(200, "PUT", "/admin/marketers", admin, body)
	e.expect(200, "POST", "/marketer/entries", token, obj{"kind": "report", "title": "Week 1", "detail": "Started"})
	e.expect(204, "DELETE", path("/admin/users/%d", id(user)), admin, nil)
}
