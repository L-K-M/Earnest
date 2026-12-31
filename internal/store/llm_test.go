package store_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/llm"
	"github.com/L-K-M/Earnest/internal/store"
	"github.com/L-K-M/Earnest/internal/store/storetest"
)

// The store is the persistence boundary the LLM layer programs against.
var (
	_ llm.CacheStore = (*store.Store)(nil)
	_ llm.SpendStore = (*store.Store)(nil)
)

func TestLLMCache(t *testing.T) {
	db := storetest.NewTemplate(t).New(t)
	ctx := context.Background()
	owner := createUser(t, db, "cache-owner")
	other := createUser(t, db, "cache-other")
	hash := bytes.Repeat([]byte{0xab}, 32)

	if _, _, found, err := db.LLMCacheGet(ctx, &owner, hash, "blurb", "v1", "m"); err != nil || found {
		t.Fatalf("miss = found %v, err %v", found, err)
	}
	citations := []byte(`[{"entry_id":1,"start":0,"end":4,"quote":"body"}]`)
	if err := db.LLMCachePut(ctx, &owner, hash, "blurb", "v1", "m", "a blurb", citations); err != nil {
		t.Fatal(err)
	}
	output, storedCitations, found, err := db.LLMCacheGet(ctx, &owner, hash, "blurb", "v1", "m")
	if err != nil || !found {
		t.Fatalf("get = found %v, err %v", found, err)
	}
	if output != "a blurb" {
		t.Errorf("output = %q", output)
	}
	var wantCitations, gotCitations []map[string]any
	if err := json.Unmarshal(citations, &wantCitations); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(storedCitations, &gotCitations); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotCitations, wantCitations) {
		t.Errorf("citations = %s, want %s", storedCitations, citations)
	}

	// The same content under another owner, or with no owner, is a
	// different cache entry: private output never leaks across users.
	for _, key := range []*int64{&other, nil} {
		if _, _, found, err := db.LLMCacheGet(ctx, key, hash, "blurb", "v1", "m"); err != nil || found {
			t.Errorf("owner %v: found %v, err %v", key, found, err)
		}
	}

	// A different kind, prompt version or model is a different entry.
	for _, mutation := range []struct{ kind, version, model string }{
		{"summary", "v1", "m"}, {"blurb", "v2", "m"}, {"blurb", "v1", "other"},
	} {
		if _, _, found, err := db.LLMCacheGet(ctx, &owner, hash, mutation.kind, mutation.version, mutation.model); err != nil || found {
			t.Errorf("%+v: found %v, err %v", mutation, found, err)
		}
	}

	// Putting again replaces the output.
	if err := db.LLMCachePut(ctx, &owner, hash, "blurb", "v1", "m", "replaced", []byte(`[]`)); err != nil {
		t.Fatal(err)
	}
	output, _, found, err = db.LLMCacheGet(ctx, &owner, hash, "blurb", "v1", "m")
	if err != nil || !found || output != "replaced" {
		t.Errorf("replace = %q, found %v, err %v", output, found, err)
	}

	// The public partition replaces the same way, without touching the
	// private row.
	if err := db.LLMCachePut(ctx, nil, hash, "blurb", "v1", "m", "public", []byte(`[]`)); err != nil {
		t.Fatal(err)
	}
	if output, _, found, err = db.LLMCacheGet(ctx, nil, hash, "blurb", "v1", "m"); err != nil || !found || output != "public" {
		t.Errorf("public = %q, found %v, err %v", output, found, err)
	}
	if err := db.LLMCachePut(ctx, nil, hash, "blurb", "v1", "m", "public replaced", []byte(`[]`)); err != nil {
		t.Fatal(err)
	}
	if output, _, found, err = db.LLMCacheGet(ctx, nil, hash, "blurb", "v1", "m"); err != nil || !found || output != "public replaced" {
		t.Errorf("public replace = %q, found %v, err %v", output, found, err)
	}
	if output, _, found, err = db.LLMCacheGet(ctx, &owner, hash, "blurb", "v1", "m"); err != nil || !found || output != "replaced" {
		t.Errorf("private after public replace = %q, found %v, err %v", output, found, err)
	}
}

func TestLLMSpend(t *testing.T) {
	db := storetest.NewTemplate(t).New(t)
	ctx := context.Background()
	november := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	spent, limit, err := db.LLMEnsureMonth(ctx, "openai", november, 10000000)
	if err != nil {
		t.Fatal(err)
	}
	if spent != 0 || limit != 10000000 {
		t.Errorf("ensure = spent %d, limit %d", spent, limit)
	}
	if err := db.LLMAddSpend(ctx, "openai", november, 2500000); err != nil {
		t.Fatal(err)
	}
	spent, _, err = db.LLMEnsureMonth(ctx, "openai", november, 10000000)
	if err != nil {
		t.Fatal(err)
	}
	if spent != 2500000 {
		t.Errorf("spent = %d, want 2500000", spent)
	}

	// Configuration is the source of truth for the limit.
	if _, limit, err = db.LLMEnsureMonth(ctx, "openai", november, 5000000); err != nil {
		t.Fatal(err)
	}
	if limit != 5000000 {
		t.Errorf("limit = %d, want 5000000", limit)
	}

	// A new month starts from zero.
	december := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if spent, _, err = db.LLMEnsureMonth(ctx, "openai", december, 5000000); err != nil || spent != 0 {
		t.Errorf("december = spent %d, err %v", spent, err)
	}
}

func TestEmbedding(t *testing.T) {
	db := storetest.NewTemplate(t).New(t)
	ctx := context.Background()
	var feed, entry int64
	if err := db.Pool().QueryRow(ctx, "INSERT INTO feeds(url) VALUES('https://example.com/rss') RETURNING id").Scan(&feed); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool().QueryRow(ctx, "INSERT INTO entries(feed_id,seq,identity_hash) VALUES($1,1,decode(repeat('ab',32),'hex')) RETURNING id", feed).Scan(&entry); err != nil {
		t.Fatal(err)
	}

	if _, _, found, err := db.EmbeddingGet(ctx, entry, "model"); err != nil || found {
		t.Fatalf("miss = found %v, err %v", found, err)
	}

	// A short vector is zero-padded to the storage width, and dims keeps the
	// model's own width.
	vector := make([]float32, llm.StorageDimensions)
	vector[0] = 0.5
	vector[1] = -0.25
	if err := db.EmbeddingPut(ctx, entry, "model", 2, vector); err != nil {
		t.Fatal(err)
	}
	dims, stored, found, err := db.EmbeddingGet(ctx, entry, "model")
	if err != nil || !found {
		t.Fatalf("get = found %v, err %v", found, err)
	}
	if dims != 2 || len(stored) != llm.StorageDimensions {
		t.Fatalf("dims = %d, components = %d", dims, len(stored))
	}
	if stored[0] != 0.5 || stored[1] != -0.25 {
		t.Errorf("head = %v", stored[:2])
	}
	for i, value := range stored[2:] {
		if value != 0 {
			t.Fatalf("component %d = %v, want zero padding", i+2, value)
		}
	}

	// A full-width vector round-trips exactly.
	full := make([]float32, llm.StorageDimensions)
	for i := range full {
		full[i] = float32(i+1) / 7
	}
	if err := db.EmbeddingPut(ctx, entry, "model", llm.StorageDimensions, full); err != nil {
		t.Fatal(err)
	}
	dims, stored, _, err = db.EmbeddingGet(ctx, entry, "model")
	if err != nil {
		t.Fatal(err)
	}
	if dims != llm.StorageDimensions || len(stored) != llm.StorageDimensions {
		t.Fatalf("dims = %d, components = %d", dims, len(stored))
	}
	// halfvec stores 16-bit components, so a full-width vector round-trips
	// to within float16 precision rather than exactly.
	for i := range full {
		if math.Abs(float64(stored[i])-float64(full[i])) > 1e-3*math.Max(1, math.Abs(float64(full[i]))) {
			t.Fatalf("component %d = %v, want approximately %v", i, stored[i], full[i])
		}
	}

	// Dimensions outside 1..len(vector) are rejected.
	if err := db.EmbeddingPut(ctx, entry, "model", llm.StorageDimensions+1, full); err == nil {
		t.Error("expected an error for out-of-range dims")
	}
	// A non-finite component is rejected rather than stored.
	bad := append([]float32(nil), full...)
	bad[0] = float32(math.NaN())
	if err := db.EmbeddingPut(ctx, entry, "model", 1, bad); err == nil {
		t.Error("expected an error for a NaN component")
	}

	// Exponent notation and values at the float16 limits round-trip.
	extreme := make([]float32, llm.StorageDimensions)
	extreme[0] = 1e-7
	extreme[1] = 65504
	if err := db.EmbeddingPut(ctx, entry, "extreme", 2, extreme); err != nil {
		t.Fatal(err)
	}
	if _, stored, _, err := db.EmbeddingGet(ctx, entry, "extreme"); err != nil {
		t.Fatal(err)
	} else if stored[0] <= 0 || stored[0] > 2e-7 || stored[1] != 65504 {
		t.Errorf("extreme = %v, %v", stored[0], stored[1])
	}
}

func TestEmbedCachedLookupIndex(t *testing.T) {
	db := storetest.NewTemplate(t).New(t)
	ctx := context.Background()
	var feed, entry int64
	if err := db.Pool().QueryRow(ctx, "INSERT INTO feeds(url) VALUES('https://cache-index.test/rss') RETURNING id").Scan(&feed); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool().QueryRow(ctx, "INSERT INTO entries(feed_id,seq,identity_hash) VALUES($1,1,decode(repeat('ab',32),'hex')) RETURNING id", feed).Scan(&entry); err != nil {
		t.Fatal(err)
	}
	inputHash := bytes.Repeat([]byte{0x11}, 32)
	contentHash := bytes.Repeat([]byte{0x22}, 32)
	vector := make([]float32, llm.StorageDimensions)
	vector[0] = 0.6
	vector[1] = 0.8
	literal := make([]string, len(vector))
	for i, v := range vector {
		literal[i] = strconv.FormatFloat(float64(v), 'g', -1, 32)
	}
	if _, err := db.Pool().Exec(ctx, `INSERT INTO embeddings(entry_id,model,dims,embedding,content_hash,input_hash,input_title)
		VALUES($1,'model',2,$2::halfvec,$3,$4,'title')`, entry, "["+strings.Join(literal, ",")+"]", contentHash, inputHash); err != nil {
		t.Fatal(err)
	}

	// The cache lookup finds the stored vector by model and input hash.
	dims, cached, found, err := db.EmbedCached(ctx, nil, inputHash, "model")
	if err != nil || !found {
		t.Fatalf("hit = found %v, err %v", found, err)
	}
	if dims != 2 || len(cached) != llm.StorageDimensions || math.Abs(float64(cached[0])-0.6) > 1e-3 {
		t.Fatalf("cached vector = dims %d comp0 %v", dims, cached[0])
	}
	if _, _, found, err := db.EmbedCached(ctx, nil, bytes.Repeat([]byte{0x99}, 32), "model"); err != nil || found {
		t.Fatalf("miss = found %v, err %v", found, err)
	}

	// The lookup is served by the (model, input_hash) index, not a scan.
	var indexed bool
	if err := db.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_indexes WHERE schemaname='public' AND indexname='embeddings_model_input')`).Scan(&indexed); err != nil || !indexed {
		t.Fatalf("index exists = %v, err %v", indexed, err)
	}
	conn, err := db.Pool().Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SET enable_seqscan=off"); err != nil {
		t.Fatal(err)
	}
	var plan []byte
	if err := conn.QueryRow(ctx, `EXPLAIN (FORMAT JSON) SELECT x.dims,x.embedding::text FROM embeddings x
		JOIN entries e ON e.id=x.entry_id JOIN feeds f ON f.id=e.feed_id
		WHERE x.model=$1::text AND x.input_hash=$2::bytea AND f.owner_user_id IS NOT DISTINCT FROM $3::bigint
		AND (f.owner_user_id IS NULL OR f.llm_allowed) ORDER BY x.entry_id LIMIT 1`,
		"model", inputHash, nil).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plan), "embeddings_model_input") {
		t.Fatalf("plan does not use the cache index: %s", plan)
	}
}

func TestSemanticQueryPutCapsRecency(t *testing.T) {
	db := storetest.NewTemplate(t).New(t)
	ctx := context.Background()
	user := createUser(t, db, "semantic-cap")
	vector := make([]float32, llm.StorageDimensions)
	vector[0] = 1

	// Seed more than the cap with deterministic, increasing recency.
	seed := store.SemanticQueryCap + 10
	for i := 0; i < seed; i++ {
		description := fmt.Sprintf("q-%03d", i)
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Minute)
		if _, err := db.Pool().Exec(ctx, `INSERT INTO semantic_queries(user_id,description,model,embedding,created_at) VALUES($1,$2,'model',$3::halfvec,$4)`,
			user, description, "["+strings.TrimSuffix(strings.Repeat("0,", len(vector)-1)+"1", ",")+"]", at); err != nil {
			t.Fatal(err)
		}
	}
	var before int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM semantic_queries WHERE user_id=$1 AND model='model'`, user).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if before != seed {
		t.Fatalf("seeded %d rows, want %d", before, seed)
	}

	// One more put refreshes recency and evicts the least recent rows.
	if err := db.SemanticQueryPut(ctx, user, "q-latest", "model", vector); err != nil {
		t.Fatal(err)
	}
	var after int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM semantic_queries WHERE user_id=$1 AND model='model'`, user).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != store.SemanticQueryCap {
		t.Fatalf("after eviction: %d rows, want %d", after, store.SemanticQueryCap)
	}
	for _, keep := range []string{"q-latest", fmt.Sprintf("q-%03d", seed-1)} {
		if _, found, err := db.SemanticQueryGet(ctx, user, keep, "model"); err != nil || !found {
			t.Fatalf("recent description %q missing: found=%v err=%v", keep, found, err)
		}
	}
	if _, found, err := db.SemanticQueryGet(ctx, user, "q-000", "model"); err != nil || found {
		t.Fatalf("oldest description survived: found=%v err=%v", found, err)
	}
	// Another user and another model are not touched.
	other := createUser(t, db, "semantic-cap-other")
	if err := db.SemanticQueryPut(ctx, other, "q-000", "model", vector); err != nil {
		t.Fatal(err)
	}
	if _, found, err := db.SemanticQueryGet(ctx, other, "q-000", "model"); err != nil || !found {
		t.Fatalf("other user's row evicted: found=%v err=%v", found, err)
	}
	if err := db.SemanticQueryPut(ctx, user, "q-000", "other-model", vector); err != nil {
		t.Fatal(err)
	}
	var otherModel int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM semantic_queries WHERE user_id=$1 AND model='other-model'`, user).Scan(&otherModel); err != nil {
		t.Fatal(err)
	}
	if otherModel != 1 {
		t.Fatalf("other model rows = %d, want 1", otherModel)
	}
	// Re-putting an existing description refreshes it instead of duplicating.
	if err := db.SemanticQueryPut(ctx, user, "q-latest", "model", vector); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM semantic_queries WHERE user_id=$1 AND model='model' AND description='q-latest'`, user).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != 1 {
		t.Fatalf("re-put duplicated q-latest: %d rows", after)
	}
}
