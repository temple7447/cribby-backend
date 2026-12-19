package api_test

import "testing"

func TestPayrollIsOwnerOnly(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	admin, _ := e.staffAs("admin@gmail.com", "admin")
	fin, _ := e.staffAs("fin@gmail.com", "finance")

	e.expect(200, "GET", "/admin/payroll/staff", owner, nil)
	for _, tok := range []string{admin, fin} {
		e.expect(403, "GET", "/admin/payroll/staff", tok, nil)
		e.expect(403, "GET", "/admin/payroll/runs", tok, nil)
		e.expect(403, "POST", "/admin/payroll/runs", tok, obj{"period": "2027-01"})
		e.expect(403, "GET", "/admin/payroll/partners", tok, nil)
	}
	// The owner's own permission list says so, so the dashboard shows the page only to them.
	me := e.expect(200, "GET", "/admin/me", admin, nil).(obj)
	for _, p := range list(me["permissions"]) {
		if p == "payroll" {
			t.Fatal("admin must not get payroll")
		}
	}
}

func TestPayrollRunFromSalariesToPaid(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	_, modID := e.staffAs("mod@gmail.com", "moderator")
	_, supID := e.staffAs("support@gmail.com", "support")
	student, studentObj := e.signup("student@gmail.com")
	_ = student

	// Everyone on staff is listed, with no salary yet.
	staff := list(e.expect(200, "GET", "/admin/payroll/staff", owner, nil))
	if len(staff) != 3 || staff[0].(obj)["monthly_amount"].(float64) != 0 {
		t.Fatalf("staff: %v", staff)
	}

	// Only staff can be given a salary, and the numbers are checked.
	e.expect(404, "PUT", path("/admin/payroll/staff/%d", id(studentObj)), owner, obj{"monthly_amount": 100000})
	e.expect(422, "PUT", path("/admin/payroll/staff/%d", modID), owner, obj{"monthly_amount": -5})
	e.expect(422, "PUT", path("/admin/payroll/staff/%d", modID), owner, obj{"monthly_amount": 5, "account_number": "12ab"})
	e.expect(200, "PUT", path("/admin/payroll/staff/%d", modID), owner, obj{
		"monthly_amount": 150000, "bank_name": "GTBank", "account_number": "0123456789", "account_name": "Mo Derator", "active": true})
	e.expect(200, "PUT", path("/admin/payroll/staff/%d", supID), owner, obj{"monthly_amount": 90000, "active": false})

	// A run covers active people with a salary only, and one month can only be run once.
	e.expect(422, "POST", "/admin/payroll/runs", owner, obj{"period": "January"})
	run := e.expect(201, "POST", "/admin/payroll/runs", owner, obj{"period": "2027-01"}).(obj)
	slips := list(run["payslips"])
	if len(slips) != 1 {
		t.Fatalf("payslips: %v", slips)
	}
	slip := slips[0].(obj)
	runID := id(run["run"].(obj))
	if slip["base"].(float64) != 150000 || slip["net"].(float64) != 150000 || slip["bank_name"] != "GTBank" || slip["status"] != "owed" {
		t.Fatalf("slip: %v", slip)
	}
	e.expect(409, "POST", "/admin/payroll/runs", owner, obj{"period": "2027-01"})

	// A later salary change doesn't rewrite the payslip.
	e.expect(200, "PUT", path("/admin/payroll/staff/%d", modID), owner, obj{"monthly_amount": 999, "active": true})
	again := e.expect(200, "GET", path("/admin/payroll/runs/%d", runID), owner, nil).(obj)
	if list(again["payslips"])[0].(obj)["base"].(float64) != 150000 {
		t.Fatalf("history rewritten: %v", again)
	}

	// Bonus and deduction change the net pay; the deduction can't exceed it.
	sid := id(slip)
	adj := e.expect(200, "PATCH", path("/admin/payroll/payslips/%d", sid), owner, obj{"bonus": 20000, "deduction": 5000, "note": "Overtime"}).(obj)
	if adj["net"].(float64) != 165000 || adj["note"] != "Overtime" {
		t.Fatalf("adjusted: %v", adj)
	}
	e.expect(422, "PATCH", path("/admin/payroll/payslips/%d", sid), owner, obj{"deduction": 999999})

	// Paying needs a reference, works once, and locks the payslip.
	e.expect(422, "POST", path("/admin/payroll/payslips/%d/paid", sid), owner, obj{"reference": " "})
	paid := e.expect(200, "POST", path("/admin/payroll/payslips/%d/paid", sid), owner, obj{"reference": "GTB-123"}).(obj)
	if paid["status"] != "paid" || paid["reference"] != "GTB-123" {
		t.Fatalf("paid: %v", paid)
	}
	e.expect(409, "POST", path("/admin/payroll/payslips/%d/paid", sid), owner, obj{"reference": "again"})
	e.expect(409, "PATCH", path("/admin/payroll/payslips/%d", sid), owner, obj{"bonus": 1})

	runs := list(e.expect(200, "GET", "/admin/payroll/runs", owner, nil))
	if len(runs) != 1 || runs[0].(obj)["paid"].(float64) != 1 || runs[0].(obj)["net"].(float64) != 165000 {
		t.Fatalf("runs: %v", runs)
	}
}

func TestPayrollPartnersShowsWhatIsOwed(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	_, agent := e.signup("agent@gmail.com")
	aid := id(agent)
	e.exec(`INSERT INTO agent_earnings (agent_id, kind, ref_id, amount, note, status, created_at, currency) VALUES (?,?,?,?,?,?,?,?)`,
		aid, "booking", 1, 4000, "", "owed", "2027-01-10 10:00:00", "NGN")
	e.exec(`INSERT INTO agent_earnings (agent_id, kind, ref_id, amount, note, status, created_at, currency) VALUES (?,?,?,?,?,?,?,?)`,
		aid, "booking", 2, 4000, "", "owed", "2027-03-10 10:00:00", "NGN")

	// January's view holds only what was earned by the end of January.
	out := e.expect(200, "GET", "/admin/payroll/partners?period=2027-01", owner, nil).(obj)
	owed := list(out["owed"])
	if len(owed) != 1 || owed[0].(obj)["amount"].(float64) != 4000 || owed[0].(obj)["kind"] != "agent" {
		t.Fatalf("jan: %v", out)
	}
	out = e.expect(200, "GET", "/admin/payroll/partners?period=2027-03", owner, nil).(obj)
	if list(out["owed"])[0].(obj)["amount"].(float64) != 8000 {
		t.Fatalf("mar: %v", out)
	}
	e.expect(422, "GET", "/admin/payroll/partners?period=nope", owner, nil)
}
