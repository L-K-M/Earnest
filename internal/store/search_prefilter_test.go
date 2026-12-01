package store

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// Every configuration entry_search_config can choose must be in
// searchConfigs, or the prefilter would hide that language's entries. The
// function maps codes to configuration literals, so every literal in its
// source is checked. Probing it with every installed configuration name and
// every two- and three-letter code also covers a result it would compute.
func TestSearchPrefilterCoversEveryLanguage(t *testing.T) {
	db := migrationDatabase(t)
	ctx := context.Background()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := db.pool.Query(ctx, `WITH letters AS (SELECT chr(c) AS l FROM generate_series(97,122) c),
 probes AS (SELECT cfgname::text AS probe FROM pg_ts_config UNION SELECT a.l||b.l FROM letters a,letters b
  UNION SELECT a.l||b.l||c.l FROM letters a,letters b,letters c)
 SELECT 'literal',m[1] FROM pg_proc,regexp_matches(prosrc,'''([a-z_.]+)''::regconfig','g') AS m WHERE proname='entry_search_config'
 UNION SELECT 'probe',entry_search_config(probe)::text FROM probes`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	literals := 0
	for rows.Next() {
		var source, config string
		if err := rows.Scan(&source, &config); err != nil {
			t.Fatal(err)
		}
		if source == "literal" {
			literals++
		}
		if !slices.Contains(searchConfigs[:], strings.TrimPrefix(config, "pg_catalog.")) {
			t.Errorf("entry_search_config can return %q (%s), which SearchPrefilter does not cover", config, source)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if literals == 0 {
		t.Fatal("found no configuration literal in entry_search_config")
	}
}

// Lexical Ask retrieval can use the entries_search index instead of
// evaluating every entry's own-language query in turn.
func TestAskLexicalUsesSearchIndex(t *testing.T) {
	db := migrationDatabase(t)
	ctx := context.Background()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var user, feed int64
	if err := db.pool.QueryRow(ctx, "INSERT INTO users(username,password_hash) VALUES('reader','$argon2id$test') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := db.pool.QueryRow(ctx, "INSERT INTO feeds(url) VALUES('https://busy.example/feed') RETURNING id").Scan(&feed); err != nil {
		t.Fatal(err)
	}
	if _, err := db.pool.Exec(ctx, "INSERT INTO subscriptions(user_id,feed_id) VALUES($1,$2)", user, feed); err != nil {
		t.Fatal(err)
	}
	if _, err := db.pool.Exec(ctx, `INSERT INTO entries(feed_id,seq,identity_hash,title,content_hash,first_seen_at)
 SELECT $1,g,sha256(('seed'||g)::bytea),CASE WHEN g=1 THEN 'A zygomorphic flower' ELSE 'Ordinary article '||g END,sha256(('body'||g)::bytea),now()
 FROM generate_series(1,20000) g`, feed); err != nil {
		t.Fatal(err)
	}
	if _, err := db.pool.Exec(ctx, "ANALYZE entries"); err != nil {
		t.Fatal(err)
	}
	// Sequential scans are priced out to show whether an index path to the
	// matches exists; a small test table may otherwise be cheaper to scan.
	conn, err := db.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SET enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.Exec(ctx, "RESET enable_seqscan") }()
	rows, err := conn.Query(ctx, "EXPLAIN "+askLexicalQuery, user, "zygomorphic", 20)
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
	if !strings.Contains(plan.String(), "entries_search") {
		t.Fatalf("ask retrieval does not use entries_search:\n%s", plan.String())
	}
}
