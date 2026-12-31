package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/L-K-M/Earnest/internal/service"
)

type budgetError struct{}

func (budgetError) Error() string      { return "daily notification limit" }
func (budgetError) Unwrap() error      { return service.ErrRateLimited }
func (budgetError) BudgetDetails() any { return map[string]int{"used_today": 3, "limit_today": 3} }

func TestProblems(t *testing.T) {
	s := &server{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, tc := range []struct {
		err    error
		status int
		name   string
	}{
		{service.ErrUnauthorized, 401, "unauthorized"},
		{service.ErrForbidden, 403, "forbidden"},
		{service.ErrNotFound, 404, "not-found"},
		{service.ErrInvalid, 400, "invalid-input"},
		{service.ErrConflict, 409, "conflict"},
		{service.ErrGone, 410, "gone"},
		{service.ErrRateLimited, 429, "rate-limited"},
		{service.ErrUnavailable, 503, "unavailable"},
		{errors.New("database secret"), 500, "internal-error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := s.problem(fmt.Errorf("operation: %w", tc.err))
			if p.Status != tc.status || p.Type != "/problems/"+tc.name {
				t.Fatalf("problem = %+v", p)
			}
			if tc.status == 500 && p.Detail != "" {
				t.Fatal("internal error leaked")
			}
			if tc.status != 500 && p.Detail != "operation" {
				t.Fatalf("detail = %q, want the wrapped message without the sentinel suffix", p.Detail)
			}
			rec := httptest.NewRecorder()
			writeProblem(rec, p)
			if rec.Header().Get("Content-Type") != "application/problem+json" {
				t.Fatal("problem media type missing")
			}
		})
	}
	p := s.problem(budgetError{})
	if p.Budget.(map[string]int)["limit_today"] != 3 {
		t.Fatal("budget details lost")
	}
}

func TestSecurityHeaders(t *testing.T) {
	handler := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/missing", nil))
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("response policy missing")
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("CSP missing")
	}
}

func TestOrigins(t *testing.T) {
	for _, tc := range []struct {
		provided, base string
		want           bool
	}{
		{"https://reader.example", "https://reader.example:443", true},
		{"http://reader.example:80", "http://reader.example", true},
		{"https://READER.example", "https://reader.example", true},
		{"https://other.example", "https://reader.example", false},
		{"http://reader.example", "https://reader.example", false},
		{"https://reader.example:444", "https://reader.example", false},
		{"null", "https://reader.example", false},
		{"https://user@reader.example", "https://reader.example", false},
		{"https://reader.example/other", "https://reader.example", false},
		{"https:reader.example", "https://reader.example", false},
		{"about:blank", "https://reader.example", false},
		{"data:text/plain,hello", "https://reader.example", false},
		{"about:blank", "about:blank", false},
		{"data:text/plain,hello", "data:text/plain,hello", false},
	} {
		if got := sameOrigin(tc.provided, tc.base); got != tc.want {
			t.Errorf("sameOrigin(%q,%q)=%v", tc.provided, tc.base, got)
		}
	}
}

// A client that closes its connection cancels the request context, and the
// failing operation reports context.Canceled. That is the client leaving,
// not a server fault: it must not log as an error, which onboarding alone
// produced three times. A deadline or any other failure still does.
func TestCanceledRequestsAreNotLoggedAsErrors(t *testing.T) {
	var logs bytes.Buffer
	s := &server{logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo}))}
	s.problem(fmt.Errorf("transaction: %w", context.Canceled))
	if logs.Len() != 0 {
		t.Fatalf("a canceled request logged at info or above: %s", logs.String())
	}
	for _, err := range []error{
		context.DeadlineExceeded,
		errors.New("database unreachable"),
		errors.Join(context.Canceled, errors.New("budget reconciliation failed")),
	} {
		logs.Reset()
		s.problem(fmt.Errorf("transaction: %w", err))
		if !strings.Contains(logs.String(), "level=ERROR") {
			t.Fatalf("%v was not logged as an error: %q", err, logs.String())
		}
	}
}
