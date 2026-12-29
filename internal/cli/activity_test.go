package cli

import (
	"net/http"
	"testing"
)

func TestActivityNewestFlag(t *testing.T) {
	code, _, errOut, log := runStub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/activity" {
			writeJSON(w, activityPage{})
			return
		}
		http.NotFound(w, r)
	}, testToken, "activity", "--newest", "--before-id", "42", "--limit", "10")
	requireCode(t, code, exitOK, errOut)
	requests := log.snapshot()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	q := requests[0].query
	if q.Get("order") != "desc" || q.Get("before_id") != "42" || q.Get("limit") != "10" {
		t.Fatalf("query = %v, want order=desc before_id=42 limit=10", q)
	}

	code, _, errOut, log = runStub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/activity" {
			writeJSON(w, activityPage{})
			return
		}
		http.NotFound(w, r)
	}, testToken, "activity")
	requireCode(t, code, exitOK, errOut)
	if q := log.snapshot()[0].query; q.Get("order") != "" {
		t.Fatalf("default query = %v, want no order param", q)
	}
}
