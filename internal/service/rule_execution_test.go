package service

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/store/storetest"
	"github.com/jackc/pgx/v5"
)

// A rule job prepares model data for one stored content version and applies
// under a later lock. When the publisher updates the entry in between, the
// prepared verdict belongs to the old version and must not act on the new
// one: the apply loop has to reload the entry and re-match before writing.
func TestRuleApplyDoesNotActOnStaleEntryVersion(t *testing.T) {
	f := newCoreFixture(t, storetest.NewTemplate(t))
	ctx := context.Background()
	first := coreItem("Some headline")
	first.ContentHash = coreHash("body-v1")
	first.ContentText = "stale keyword article body"
	first.ContentHTML = "<p>stale keyword article body</p>"
	if _, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: []IngestItem{first}}); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := f.db.Pool().QueryRow(ctx, "SELECT id FROM entries WHERE feed_id=$1 AND identity_hash=$2", f.feed, mustCoreHash(t, coreHash("Some headline"))).Scan(&id); err != nil {
		t.Fatal(err)
	}
	rule, err := f.s.CreateRule(ctx, f.a, Rule{Name: "Shelf", Enabled: true,
		Predicate: RulePredicate{Type: RuleAnd, Children: []RulePredicate{
			{Type: RuleFeedIn, IDs: []int64{f.feed}},
			{Type: RuleKeyword, Terms: []string{"stale"}},
		}},
		Actions: []RuleAction{{Type: RuleSetShelf, Shelf: "done"}}}, "create-rule")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := f.s.ruleEntries(ctx, f.a.UserID, time.Time{}, []int64{id})
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries: %v %v", entries, err)
	}
	stale := entries[0]
	if !bytes.Contains([]byte(stale.Body), []byte("stale")) {
		t.Fatalf("fixture body %q does not contain the keyword", stale.Body)
	}

	// The publisher edits the article: same identity, new content version
	// whose body no longer contains the keyword. The title is unchanged, so
	// only the body can match.
	edited := coreItem("Some headline")
	edited.ContentHash = coreHash("body-v2")
	edited.ContentText = "edited body"
	edited.ContentHTML = "<p>edited body</p>"
	if _, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: []IngestItem{edited}}); err != nil {
		t.Fatal(err)
	}
	var currentHash []byte
	if err := f.db.Pool().QueryRow(ctx, `SELECT content_hash FROM entries WHERE id=$1`, id).Scan(&currentHash); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(currentHash, stale.ContentHash) {
		t.Fatal("fixture did not update the stored content version")
	}

	// The job still holds the pre-edit entry. Applying it must not write a
	// shelf based on the old version's keyword match.
	if err := f.s.applyRule(ctx, f.a, rule, stale); err != nil {
		t.Fatalf("applyRule: %v", err)
	}
	shelf := f.shelfOf(t, id)
	if shelf != "none" {
		t.Fatalf("stale-version verdict wrote shelf=%q; want no write", shelf)
	}

	// The current version does not match the keyword either, so a fresh run
	// of the same rule writes nothing.
	fresh, err := f.s.ruleEntries(ctx, f.a.UserID, time.Time{}, []int64{id})
	if err != nil || len(fresh) != 1 {
		t.Fatalf("fresh entries: %v %v", fresh, err)
	}
	if err := f.s.applyRule(ctx, f.a, rule, fresh[0]); err != nil {
		t.Fatalf("applyRule fresh: %v", err)
	}
	if shelf := f.shelfOf(t, id); shelf != "none" {
		t.Fatalf("edited body still matched: shelf=%q", shelf)
	}
}

func (f *coreFixture) shelfOf(t *testing.T, id int64) string {
	t.Helper()
	var shelf string
	err := f.db.Pool().QueryRow(context.Background(), `SELECT coalesce(shelf,'none') FROM entry_state WHERE principal_id=$1 AND entry_id=$2`, f.a.PrincipalID, id).Scan(&shelf)
	if errors.Is(err, pgx.ErrNoRows) {
		return "none"
	}
	if err != nil {
		t.Fatal(err)
	}
	return shelf
}
