package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// fakeQuerier fakes the one-row principal existence check in checkActorQuery.
type fakeQuerier struct{}

type principalRow struct{}

func (principalRow) Scan(dest ...any) error {
	if p, ok := dest[0].(*bool); ok {
		*p = true
	}
	return nil
}

func (fakeQuerier) QueryRow(context.Context, string, ...any) pgx.Row { return principalRow{} }

func TestCheckActorScopeMessages(t *testing.T) {
	ctx := context.Background()
	agent := Actor{UserID: 1, PrincipalID: 2, Kind: PrincipalAgent, Scopes: []Scope{ScopeEntriesRead}}
	if err := checkActorQuery(ctx, fakeQuerier{}, agent, ScopeFeedsWrite); !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "human-only") || !strings.Contains(err.Error(), "feeds:write") {
		t.Fatalf("human-only scope message = %v", err)
	}
	if err := checkActorQuery(ctx, fakeQuerier{}, agent, ScopeNotifySend); !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "token lacks scope notify:send") {
		t.Fatalf("missing scope message = %v", err)
	}
	if err := checkActorQuery(ctx, fakeQuerier{}, agent, ScopeEntriesRead); err != nil {
		t.Fatalf("held scope refused: %v", err)
	}
}

func TestPublicDetail(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"bare sentinel", ErrGone, ""},
		{"transaction wrap of bare sentinel", fmt.Errorf("transaction: %w", ErrGone), ""},
		{"wrapped message keeps text, drops prefix and suffix", fmt.Errorf("transaction: %w", fmt.Errorf("cannot revert: %s: %w", "shelf changed after this action", ErrConflict)), "cannot revert: shelf changed after this action"},
		{"double transaction wrap", fmt.Errorf("transaction: %w", fmt.Errorf("transaction: %w", fmt.Errorf("unknown revert handle: %w", ErrNotFound))), "unknown revert handle"},
		{"budget error", &NotificationBudgetError{Budget: NotificationBudget{UsedToday: 3, LimitToday: 3}}, "notification budget 3/3"},
		{"scope error", fmt.Errorf("token lacks scope %s: %w", ScopeFeedsWrite, ErrForbidden), "token lacks scope feeds:write"},
		{"stale generation", staleGeneration(), "stale database generation: the server's database was restored or its generation rotated, so this request cannot be retried; if it is still wanted, send a new request with a new operation id and the current generation (from GET /v1/bootstrap, or get_briefing over MCP)"},
		{"stale notification generation", staleNotificationGeneration(), "stale database generation: the server's database was restored or its generation rotated, so this request cannot be retried; the earlier notification attempt may already have been delivered. If the notification is still wanted, send a new request with a new operation id and the current generation (from GET /v1/bootstrap, or get_briefing over MCP)"},
		{"stale revert generation", staleRevertGeneration(), "revert handle dates from before a restore or generation rotation and can no longer be used"},
		{"non-domain error passes through", errors.New("database unreachable"), "database unreachable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := PublicDetail(tc.err); got != tc.want {
				t.Fatalf("PublicDetail(%v) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}

func TestStaleGenerationErrorsKeepGone(t *testing.T) {
	for _, err := range []error{staleGeneration(), staleNotificationGeneration(), staleRevertGeneration()} {
		if !errors.Is(err, ErrGone) {
			t.Fatalf("%v lost ErrGone", err)
		}
	}
}

// Every sentinel must stay detectable through PublicDetail's trimming so
// errors.Is checks in surfaces keep working after wrapping.
func TestPublicDetailKeepsSentinels(t *testing.T) {
	for _, sentinel := range domainErrors {
		wrapped := fmt.Errorf("transaction: %w", fmt.Errorf("context: %w", sentinel))
		if !errors.Is(wrapped, sentinel) {
			t.Fatalf("wrap lost %v", sentinel)
		}
		if got := PublicDetail(wrapped); got != "context" {
			t.Fatalf("PublicDetail(%v) = %q, want %q", wrapped, got, "context")
		}
	}
}
