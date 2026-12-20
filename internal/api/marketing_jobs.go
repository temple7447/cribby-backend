package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"sync"
	"time"
)

// The growth advisor can take minutes on slow free models, longer than a web request should wait. So the
// dashboard starts a job, then asks every few seconds whether it has finished. Jobs live in memory (one
// server process): a restart simply means the person presses the button again.

const (
	adviceJobBudget = 4 * time.Minute // how long the AI may take in the background
	adviceJobKeep   = 30 * time.Minute
)

type adviceJob struct {
	admin   int
	started time.Time
	done    bool
	result  map[string]any
	status  int
	detail  string
}

type adviceJobs struct {
	mu sync.Mutex
	m  map[string]*adviceJob
}

// start registers a job for the admin, or returns the one they already have running.
func (j *adviceJobs) start(admin int, now time.Time) (id string, job *adviceJob, fresh bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.m == nil {
		j.m = map[string]*adviceJob{}
	}
	for k, v := range j.m {
		if now.Sub(v.started) > adviceJobKeep {
			delete(j.m, k)
		}
	}
	for k, v := range j.m {
		if v.admin == admin && !v.done {
			return k, v, false
		}
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	id = hex.EncodeToString(b)
	job = &adviceJob{admin: admin, started: now}
	j.m[id] = job
	return id, job, true
}

func (j *adviceJobs) finish(job *adviceJob, result map[string]any, status int, detail string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	job.done, job.result, job.status, job.detail = true, result, status, detail
}

// startMarketingAdvice: POST /admin/ai/marketing/jobs — begins the advice and answers straight away.
func (s *Server) startMarketingAdvice(w http.ResponseWriter, r *http.Request) error {
	admin, msgs, nums, err := s.prepareAdvice(r)
	if err != nil {
		return err
	}
	id, job, fresh := s.adviceJobs.start(admin.ID, time.Now())
	if fresh {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), adviceJobBudget+10*time.Second)
			defer cancel()
			raw, err := s.assistant.ChatWithin(ctx, msgs, adviceJobBudget)
			if err != nil {
				e := s.assistantError(err)
				var ae *APIError
				if errors.As(e, &ae) {
					detail, _ := ae.Detail.(string)
					s.adviceJobs.finish(job, nil, ae.Status, detail)
					return
				}
				s.adviceJobs.finish(job, nil, http.StatusBadGateway, "The assistant is busy right now — please try again in a moment")
				return
			}
			s.adviceJobs.finish(job, map[string]any{"advice": s.adviceFrom(raw), "numbers": nums}, 0, "")
		}()
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": id})
	return nil
}

// marketingAdviceJob: GET /admin/ai/marketing/jobs/{id} — still working, done (with the plan) or failed.
func (s *Server) marketingAdviceJob(w http.ResponseWriter, r *http.Request) error {
	admin, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	s.adviceJobs.mu.Lock()
	job := s.adviceJobs.m[id]
	var snap adviceJob
	if job != nil {
		snap = *job
	}
	s.adviceJobs.mu.Unlock()
	if job == nil || snap.admin != admin.ID {
		return httpErr(http.StatusNotFound, "That request has expired. Ask for the advice again")
	}
	switch {
	case !snap.done:
		writeJSON(w, http.StatusOK, map[string]any{"status": "working", "seconds": int(time.Since(snap.started).Seconds())})
	case snap.result != nil:
		writeJSON(w, http.StatusOK, map[string]any{"status": "done", "advice": snap.result["advice"], "numbers": snap.result["numbers"]})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"status": "failed", "detail": snap.detail})
	}
	return nil
}
