package cli

import (
	"net/http"
	"strings"
	"testing"
)

func TestPositionShowAndAdvance(t *testing.T) {
	var putBody map[string]any
	code, out, errOut, log := runStub(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/positions/river":
			writeJSON(w, position{Principal: 9, View: "river", Seq: 40, Rev: 7})
		case r.Method == http.MethodPut && r.URL.Path == "/v1/positions/briefing":
			decodeBody(t, r, &putBody)
			writeJSON(w, position{Principal: 9, View: "briefing", Seq: uint64(putBody["seq"].(float64)), Rev: 8})
		default:
			http.NotFound(w, r)
		}
	}, testToken, "position")
	requireCode(t, code, exitOK, errOut)
	if !strings.Contains(out, "river: seq 40 (rev 7)") {
		t.Fatalf("show output = %q", out)
	}

	code, out, errOut, log = runStub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/v1/positions/briefing" {
			decodeBody(t, r, &putBody)
			writeJSON(w, position{Principal: 9, View: "briefing", Seq: uint64(putBody["seq"].(float64)), Rev: 8})
			return
		}
		http.NotFound(w, r)
	}, testToken, "position", "--view", "briefing", "55")
	requireCode(t, code, exitOK, errOut)
	if !strings.Contains(out, "briefing: seq 55 (rev 8)") {
		t.Fatalf("advance output = %q", out)
	}
	if putBody["op_id"] == "" || putBody["op_id"] == nil {
		t.Fatalf("PUT body = %v, want an op_id", putBody)
	}
	if putBody["seq"] != float64(55) {
		t.Fatalf("seq = %v, want 55", putBody["seq"])
	}
	requests := log.snapshot()
	if len(requests) != 1 || requests[0].method != http.MethodPut {
		t.Fatalf("requests = %+v, want one PUT", requests)
	}
}

func TestPositionRejectsBadInput(t *testing.T) {
	code, _, errOut, _ := runStub(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}, testToken, "position", "--view", "nonsense")
	requireCode(t, code, exitUsage, errOut)
	if !strings.Contains(errOut, "invalid --view") {
		t.Fatalf("stderr = %q", errOut)
	}
	code, _, errOut, _ = runStub(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}, testToken, "position", "abc")
	requireCode(t, code, exitUsage, errOut)
	if !strings.Contains(errOut, "invalid seq") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestActivityEmptySaysSo(t *testing.T) {
	code, out, errOut, _ := runStub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/activity" {
			writeJSON(w, activityPage{})
			return
		}
		http.NotFound(w, r)
	}, testToken, "activity")
	requireCode(t, code, exitOK, errOut)
	if strings.TrimSpace(out) != "no activity" {
		t.Fatalf("output = %q, want %q", out, "no activity")
	}
}
