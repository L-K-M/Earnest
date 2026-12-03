package service

import (
	"context"
	"strings"
	"testing"

	"github.com/L-K-M/Earnest/internal/store/storetest"
)

// Full-text search can use the entries_search GIN index. Matching each entry
// against a query in its own language, through a materialized list of every
// visible entry, scanned the whole account on every search: about a second
// for 210,000 entries, where the index answers a selective query in 3 ms.
func TestSearchUsesSearchIndex(t *testing.T) {
	f := entriesTestNew(t, storetest.NewTemplate(t))
	feed := entriesTestFeed(t, f.db, "https://busy.example/feed", 0)
	entriesTestSub(t, f.db, f.a.UserID, feed, "now")
	seedSearchEntries(t, f, feed, 100000)
	plan := explainSearch(t, f, "zygomorphic")
	if !strings.Contains(plan, "entries_search") {
		t.Fatalf("search does not use entries_search:\n%s", plan)
	}
}

// seedSearchEntries adds count entries to feed, one of them titled with a
// rare word, and refreshes the planner's statistics.
func seedSearchEntries(t *testing.T, f *entriesTestFixture, feed int64, count int) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.db.Pool().Exec(ctx, `INSERT INTO entries(feed_id,seq,identity_hash,title,first_seen_at)
 SELECT $1,1000000+g,sha256(('seed'||g)::bytea),CASE WHEN g=1 THEN 'A zygomorphic flower' ELSE 'Ordinary article '||g END,now()
 FROM generate_series(1,$2) g`, feed, count); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Pool().Exec(ctx, "ANALYZE entries"); err != nil {
		t.Fatal(err)
	}
}

// explainSearch returns the plan Postgres chooses for query.
func explainSearch(t *testing.T, f *entriesTestFixture, query string) string {
	t.Helper()
	conn := f.db.Pool()
	ctx := context.Background()
	rows, err := conn.Query(ctx, "EXPLAIN "+searchEntriesQuery, f.a.UserID, query, int64(0), int64(0), nil, nil, nil, 20)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return plan.String()
}

// The index prefilter only narrows candidates: each entry still matches in
// its own language, so stemming and stop words behave as before.
func TestSearchPrefilterKeepsLanguageSemantics(t *testing.T) {
	f := entriesTestNew(t, storetest.NewTemplate(t))
	ctx := context.Background()
	english := entriesTestFeed(t, f.db, "https://english.example/feed", 0)
	german := entriesTestFeed(t, f.db, "https://german.example/feed", 0)
	plain := entriesTestFeed(t, f.db, "https://plain.example/feed", 0)
	for _, feed := range []struct {
		id       int64
		language string
	}{{english, "en"}, {german, "de"}, {plain, "simple"}} {
		if _, err := f.db.Pool().Exec(ctx, "UPDATE feeds SET language=$2 WHERE id=$1", feed.id, feed.language); err != nil {
			t.Fatal(err)
		}
		entriesTestSub(t, f.db, f.a.UserID, feed.id, "now")
	}
	ingest := func(feed int64, key, title string) {
		item := entriesTestItem(key)
		item.Title = title
		if _, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: feed, Status: FetchOK, Items: []IngestItem{item}}); err != nil {
			t.Fatal(err)
		}
	}
	ingest(english, "en", "Running quickly through the park")
	ingest(german, "de", "Die Häuser am Fluss")
	ingest(plain, "plain", "running notes")
	cases := []struct {
		query string
		want  []string
	}{
		// English stems "run" match the English article only; the plain feed
		// stores the literal word.
		{"run", []string{"Running quickly through the park"}},
		{"running", []string{"Running quickly through the park", "running notes"}},
		// German stemming finds the plural from the singular.
		{"Haus", []string{"Die Häuser am Fluss"}},
		{"park -quickly", nil},
		{"the", nil},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			got, err := f.s.Search(ctx, f.a, tc.query, SearchFilter{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			titles := map[string]bool{}
			for _, r := range got {
				titles[r.Title] = true
			}
			if len(titles) != len(tc.want) {
				t.Fatalf("%q found %v, want %v", tc.query, titles, tc.want)
			}
			for _, title := range tc.want {
				if !titles[title] {
					t.Fatalf("%q found %v, want %v", tc.query, titles, tc.want)
				}
			}
		})
	}
}
