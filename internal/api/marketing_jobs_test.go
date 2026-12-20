package api_test

import (
	"testing"
	"time"
)

func pollAdvice(t *testing.T, e *env, token, id string) obj {
	t.Helper()
	for i := 0; i < 100; i++ {
		out := e.expect(200, "GET", "/admin/ai/marketing/jobs/"+id, token, nil).(obj)
		if out["status"] != "working" {
			return out
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the advice job never finished")
	return nil
}

func TestAdviceRunsAsABackgroundJob(t *testing.T) {
	e := newEnv(t)
	owner, me := e.signup("owner@gmail.com")
	e.makeAdmin(int(me["id"].(float64)))
	other, ome := e.signup("other@gmail.com")
	e.makeAdmin(int(ome["id"].(float64)))
	e.ai.reply = `{"headline":"Get homes first","diagnosis":["few homes"],"priorities":[{"title":"Homes","why":"supply","steps":["a","b","c"],"metric":"10 homes","cost":"free","effort":"low"}],"experiments":[],"this_week":["Call 5 landlords"],"avoid":["spam"]}`

	start := e.expect(202, "POST", "/admin/ai/marketing/jobs", owner, obj{"focus": "overall"}).(obj)
	id, _ := start["job_id"].(string)
	if id == "" {
		t.Fatalf("no job id: %v", start)
	}
	// Someone else cannot read the owner's job.
	e.expect(404, "GET", "/admin/ai/marketing/jobs/"+id, other, nil)
	done := pollAdvice(t, e, owner, id)
	adv, _ := done["advice"].(obj)
	if done["status"] != "done" || adv["headline"] != "Get homes first" {
		t.Fatalf("got %v", done)
	}
	e.expect(401, "GET", "/admin/ai/marketing/jobs/"+id, "", nil)
	e.expect(404, "GET", "/admin/ai/marketing/jobs/nope", owner, nil)
	e.expect(422, "POST", "/admin/ai/marketing/jobs", owner, obj{"focus": "nonsense"})
}

func TestAdviceJobReportsAFailureInPlainWords(t *testing.T) {
	e := newEnv(t)
	owner, me := e.signup("owner@gmail.com")
	e.makeAdmin(int(me["id"].(float64)))
	e.ai.status = 429
	start := e.expect(202, "POST", "/admin/ai/marketing/jobs", owner, obj{}).(obj)
	done := pollAdvice(t, e, owner, start["job_id"].(string))
	if done["status"] != "failed" || done["detail"] == "" {
		t.Fatalf("got %v", done)
	}
}
