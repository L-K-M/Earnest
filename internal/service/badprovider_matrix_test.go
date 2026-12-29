package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/llm"
	"github.com/L-K-M/Earnest/internal/outbound"
	"github.com/L-K-M/Earnest/internal/pipeline"
	"github.com/L-K-M/Earnest/internal/store/storetest"
)

// matrixMode scripts one misbehaviour of a fake OpenAI-dialect server on
// 127.0.0.1. No real provider is contacted.
type matrixMode string

const (
	matrixGood      matrixMode = "good"
	matrixSlow40    matrixMode = "slow40"
	matrix429       matrixMode = "429"
	matrix429Retry  matrixMode = "429retry"
	matrix500x3     matrixMode = "500x3"
	matrixClose     matrixMode = "close"
	matrixCutJSON   matrixMode = "cutjson"
	matrixWrong     matrixMode = "wrongshape"
	matrixTooLong   matrixMode = "toolong"
	matrixEmpty     matrixMode = "empty"
	matrixOtherLang matrixMode = "otherlang"
	matrixPrice     matrixMode = "pricechanging"
	matrixNoUsage   matrixMode = "nousage"
)

var matrixModes = []matrixMode{matrixGood, matrixSlow40, matrix429, matrix429Retry, matrix500x3, matrixClose, matrixCutJSON, matrixWrong, matrixTooLong, matrixEmpty, matrixOtherLang, matrixPrice, matrixNoUsage}

var matrixSurfaces = []string{"summary", "classification", "embeddings", "compiled_rule", "watch", "edition", "ask"}

type matrixServer struct {
	mode  matrixMode
	calls atomic.Int32
	stop  chan struct{}
}

func (s *matrixServer) serve(w http.ResponseWriter, r *http.Request) {
	call := s.calls.Add(1)
	mode := s.mode
	if mode == matrixSlow40 {
		// The provider takes 40 seconds. Hijack so httptest.Server.Close does
		// not wait on a connection whose client has already timed out; the
		// test cleanup closes stop.
		conn, buffered, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		timer := time.NewTimer(40 * time.Second)
		defer timer.Stop()
		select {
		case <-s.stop:
			return
		case <-timer.C:
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 2\r\n\r\n{}"))
			_ = buffered.Flush()
		}
		return
	}
	if mode == matrix429 || mode == matrix429Retry {
		if mode == matrix429Retry {
			w.Header().Set("Retry-After", "30")
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
		return
	}
	if mode == matrix500x3 && call <= 3 {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
		return
	}
	if mode == matrixClose {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			http.Error(w, "hijack", 500)
			return
		}
		_ = conn.Close()
		return
	}
	if mode == matrixCutJSON {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"claims\":[`))
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read", 500)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/embeddings") {
		writeMatrixEmbedding(w, mode, call, body)
		return
	}
	var request struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
		Format struct {
			Schema struct {
				Name string `json:"name"`
			} `json:"json_schema"`
		} `json:"response_format"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		http.Error(w, "decode", 400)
		return
	}
	schemaName := request.Format.Schema.Name
	last := ""
	if len(request.Messages) > 0 {
		last = request.Messages[len(request.Messages)-1].Content
	}
	writeMatrixChat(w, mode, call, schemaName, last)
}

func matrixUsage(mode matrixMode) map[string]any {
	if mode == matrixNoUsage {
		return nil
	}
	return map[string]any{"prompt_tokens": 11, "completion_tokens": 5}
}

func matrixPriceFields(mode matrixMode, call int32, usage map[string]any) (map[string]any, bool) {
	if mode != matrixPrice {
		return nil, false
	}
	if usage != nil {
		usage["cost"] = fmt.Sprint(int64(call) * 999_000)
	}
	return map[string]any{
		"price": map[string]any{"input_per_1m": fmt.Sprint(call * 17), "output_per_1m": fmt.Sprint(call * 31)},
	}, true
}

func writeMatrixEmbedding(w http.ResponseWriter, mode matrixMode, call int32, body []byte) {
	var request struct {
		Input []string `json:"input"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		http.Error(w, "decode", 400)
		return
	}
	usage := map[string]any{"prompt_tokens": 7, "total_tokens": 7}
	if mode == matrixNoUsage {
		usage = nil
	}
	response := map[string]any{}
	price, priced := matrixPriceFields(mode, call, usage)
	if priced {
		response["price"] = price["price"]
	}
	if usage != nil {
		response["usage"] = usage
	}
	switch mode {
	case matrixWrong:
		response["data"] = []any{
			map[string]any{"index": 0, "embedding": []float32{0.5, 0.5, 0, 0, 0, 0, 0, 0}},
			map[string]any{"index": 1, "embedding": []float32{0.5, 0.5, 0, 0, 0, 0, 0, 0}},
		}
	case matrixEmpty:
		response["data"] = []any{map[string]any{"index": 0, "embedding": []float32{}}}
	case matrixTooLong:
		huge := make([]float32, 10240)
		for i := range huge {
			huge[i] = 0.25
		}
		response["data"] = []any{map[string]any{"index": 0, "embedding": huge}}
	default:
		response["data"] = []any{map[string]any{"index": 0, "embedding": []float32{0.5, 0.5, 0, 0, 0, 0, 0, 0}}}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func matrixSource(last string) (entryID int64, contentHash, text string) {
	var grounded struct {
		Sources []struct {
			EntryID     int64  `json:"entry_id"`
			ContentHash string `json:"content_hash"`
			Text        string `json:"text"`
		} `json:"sources"`
	}
	if json.Unmarshal([]byte(last), &grounded) == nil && len(grounded.Sources) > 0 {
		return grounded.Sources[0].EntryID, grounded.Sources[0].ContentHash, grounded.Sources[0].Text
	}
	return 0, "", last
}

func matrixPassage(text string) string {
	passage := strings.TrimSpace(text)
	if len(passage) > 64 {
		passage = passage[:64]
	}
	if passage == "" {
		passage = "passage"
	}
	return passage
}

func writeMatrixChat(w http.ResponseWriter, mode matrixMode, call int32, schemaName, last string) {
	entryID, contentHash, source := matrixSource(last)
	passage := matrixPassage(source)
	text := "The council voted."
	labels := []string{"news", "press_release", "not-a-label"}
	compilePayload := map[string]any{
		"predicate": map[string]any{"type": "keyword", "terms": []string{"funding"}},
		"actions":   []any{map[string]any{"type": "notify", "budget": 3}},
	}
	if mode == matrixOtherLang {
		text = "Der Rat hat beschlossen."
		labels = []string{"nachricht", "analyse"}
		compilePayload = map[string]any{
			"predicate": map[string]any{"type": "keyword", "terms": []string{"förderung"}},
			"actions":   []any{map[string]any{"type": "notify", "budget": 3}},
		}
	}
	var payload any
	switch mode {
	case matrixWrong:
		payload = map[string]any{"unexpected": true}
	case matrixTooLong:
		switch schemaName {
		case "summary", "blurb":
			claims := []any{}
			for range 3 {
				claims = append(claims, map[string]any{"text": strings.Repeat("x", 3000), "passages": []string{passage}})
			}
			payload = map[string]any{"claims": claims}
		case "classifier":
			payload = map[string]any{"labels": []string{"news", strings.Repeat("x", 800)}}
		case "compiled_rule":
			compilePayload["predicate"] = map[string]any{"type": "keyword", "terms": []string{strings.Repeat("x", 40960)}}
			payload = compilePayload
		case "ask", "edition":
			payload = map[string]any{"claims": []any{matrixGroundedClaim(strings.Repeat("x", 40960), entryID, contentHash, passage)}}
		default:
			payload = map[string]any{"match": true, "padding": strings.Repeat("x", 40960)}
		}
	case matrixEmpty:
		usage := matrixUsage(mode)
		response := map[string]any{"choices": []any{}}
		if usage != nil {
			response["usage"] = usage
		}
		writeMatrixResponse(w, response)
		return
	case matrixOtherLang:
		payload = matrixPayload(schemaName, text, labels, compilePayload, entryID, contentHash, passage)
	case matrixPrice:
		payload = matrixPayload(schemaName, text, labels, compilePayload, entryID, contentHash, passage)
	default:
		payload = matrixPayload(schemaName, text, labels, compilePayload, entryID, contentHash, passage)
	}
	encoded, _ := json.Marshal(payload)
	usage := matrixUsage(mode)
	response := map[string]any{
		"choices": []any{map[string]any{
			"finish_reason": "stop",
			"message":       map[string]any{"content": string(encoded)},
		}},
	}
	if usage != nil {
		response["usage"] = usage
	}
	if price, ok := matrixPriceFields(mode, call, usage); ok {
		response["price"] = price["price"]
	}
	writeMatrixResponse(w, response)
}

func matrixPayload(schemaName, text string, labels []string, compilePayload map[string]any, entryID int64, contentHash, passage string) any {
	switch schemaName {
	case "watch_check":
		return map[string]any{"match": true}
	case "classifier":
		return map[string]any{"labels": labels}
	case "compiled_rule":
		return compilePayload
	case "ask", "edition":
		claims := []any{}
		for range 3 {
			claims = append(claims, matrixGroundedClaim(text, entryID, contentHash, passage))
		}
		return map[string]any{"claims": claims}
	default:
		claims := []any{}
		for range 3 {
			claims = append(claims, map[string]any{"text": text, "passages": []string{passage}})
		}
		return map[string]any{"claims": claims}
	}
}

func matrixGroundedClaim(text string, entryID int64, contentHash, passage string) map[string]any {
	return map[string]any{
		"text": text,
		"citations": []any{map[string]any{
			"entry_id": entryID, "content_hash": contentHash, "passages": []string{passage},
		}},
	}
}

func writeMatrixResponse(w http.ResponseWriter, response any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func matrixContext(t *testing.T, f *coreFixture, server *httptest.Server, tasks []llm.Task, timeout time.Duration) context.Context {
	t.Helper()
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	egress, err := outbound.New(outbound.Config{AllowHosts: []string{u.Host}, Spacing: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	cfg := llm.Config{
		Providers: map[string]llm.ProviderConfig{"fake": {Kind: llm.KindOpenAI, BaseURL: server.URL, Timeout: timeout}},
		Models: map[string]llm.ModelInfo{"test-model": {
			InputPer1M: 1000, OutputPer1M: 2000, EmbeddingPer1M: 500, Dimensions: 8,
		}},
		Tasks: map[llm.Task]llm.TaskConfig{},
	}
	for _, task := range tasks {
		cfg.Tasks[task] = llm.TaskConfig{Provider: "fake", Model: "test-model"}
	}
	router, err := llm.NewRouter(cfg, egress)
	if err != nil {
		t.Fatal(err)
	}
	client, err := llm.NewClient(router, llm.NewBudget(f.db, cfg.Limits()), cfg.Models)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := pipeline.New(router, client, llm.NewCache(f.db), cfg.Models)
	if err != nil {
		t.Fatal(err)
	}
	return WithPipeline(context.Background(), engine)
}

func matrixSpend(t *testing.T, f *coreFixture) int64 {
	t.Helper()
	var micros int64
	if err := f.db.Pool().QueryRow(context.Background(), `SELECT coalesce(sum((spent_usd*1000000)::bigint),0) FROM llm_spend`).Scan(&micros); err != nil {
		t.Fatal(err)
	}
	return micros
}

func matrixLog(t *testing.T, mode matrixMode, surface, reader, stored, charged, retry string) {
	t.Helper()
	clean := func(s string) string { return strings.Join(strings.Fields(strings.ReplaceAll(s, "|", "/")), " ") }
	t.Logf("MATRIX|%s|%s|reader=%s|stored=%s|charged=%s|retry=%s", mode, surface, clean(reader), clean(stored), clean(charged), clean(retry))
}

func matrixTimeout(mode matrixMode) time.Duration {
	if mode == matrixSlow40 {
		return 250 * time.Millisecond
	}
	return 5 * time.Second
}

func matrixPair(t *testing.T, template *storetest.Template, mode matrixMode, surface string) {
	t.Helper()
	f := newCoreFixture(t, template)
	server := &matrixServer{mode: mode, stop: make(chan struct{})}
	httpServer := httptest.NewServer(http.HandlerFunc(server.serve))
	t.Cleanup(func() {
		close(server.stop)
		httpServer.CloseClientConnections()
		httpServer.Close()
	})
	ctx := matrixContext(t, f, httpServer, matrixTasksFor(surface), matrixTimeout(mode))
	before := matrixSpend(t, f)
	callsBefore := server.calls.Load()
	runMatrixSurface(t, f, ctx, server, mode, surface, before, callsBefore)
}

func matrixTasksFor(surface string) []llm.Task {
	switch surface {
	case "summary":
		return []llm.Task{llm.TaskSummary}
	case "classification":
		return []llm.Task{llm.TaskClassify}
	case "watch":
		return []llm.Task{llm.TaskEmbed, llm.TaskClassify}
	case "embeddings":
		return []llm.Task{llm.TaskEmbed}
	case "compiled_rule":
		return []llm.Task{llm.TaskCompileRule}
	case "edition":
		return []llm.Task{llm.TaskEdition}
	case "ask":
		return []llm.Task{llm.TaskAsk}
	}
	return nil
}

func runMatrixSurface(t *testing.T, f *coreFixture, ctx context.Context, server *matrixServer, mode matrixMode, surface string, before int64, callsBefore int32) {
	t.Helper()
	charged := func() string {
		return fmt.Sprintf("%d uUSD in %d calls", matrixSpend(t, f)-before, server.calls.Load()-callsBefore)
	}
	switch surface {
	case "summary":
		id := f.ingest(t, "Council voted on the budget.")
		var res SummaryResult
		var err error
		attempts := 1
		if mode == matrix500x3 {
			attempts = 4
		}
		for range attempts {
			res, err = f.s.SummarizeEntry(ctx, f.a, id, AnnotationSummary)
			if err == nil {
				break
			}
		}
		var annotations, cache int
		_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM annotations WHERE kind='summary' AND entry_ids @> ARRAY[$1::bigint]`, id).Scan(&annotations)
		_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM llm_cache`).Scan(&cache)
		reader := fmt.Sprintf("ok: %d claims", len(res.Claims))
		if err != nil {
			reader = "error: " + err.Error()
		}
		stored := fmt.Sprintf("annotations=%d cache=%d", annotations, cache)
		retry := "none; each request is a new call"
		if mode == matrix500x3 {
			retry = "manual retry: 3 calls failed, 4th succeeded"
		}
		matrixLog(t, mode, surface, reader, stored, charged(), retry)
		if mode == matrix429 || mode == matrix429Retry {
			if matrixSpend(t, f)-before != 0 {
				t.Fatalf("4xx refusal was charged")
			}
		}
		if mode == matrixPrice && err == nil {
			if got := matrixSpend(t, f) - before; got != 2 {
				t.Fatalf("price mode charged %d, configured price says 2", got)
			}
		}
		if err != nil && mode != matrix500x3 && annotations != 0 {
			t.Fatalf("failed summary stored an annotation")
		}

	case "classification":
		id := f.ingest(t, "Council voted on the budget.")
		run := func() (int, error) { return f.s.RunPipeline(ctx, 10) }
		processed, err := run()
		if mode == matrix500x3 {
			for range 2 {
				_, _ = f.db.Pool().Exec(ctx, `UPDATE jobs SET run_at=now()-interval '1 second' WHERE kind='classify'`)
				_, _ = run()
			}
			_, _ = run()
		}
		var results, cache, jobs int
		var labels string
		_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM classifier_results WHERE entry_id=$1`, id).Scan(&results)
		_ = f.db.Pool().QueryRow(ctx, `SELECT coalesce(array_to_string(labels,','),'') FROM classifier_results WHERE entry_id=$1`, id).Scan(&labels)
		_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM llm_cache`).Scan(&cache)
		_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='classify' AND attempts>=1`).Scan(&jobs)
		reader := fmt.Sprintf("worker processed=%d err=%v", processed, err)
		stored := fmt.Sprintf("classifier_rows=%d labels=[%s] cache=%d jobs=%d", results, labels, cache, jobs)
		retry := "none"
		if jobs > 0 {
			retry = "deferred job attempt=1, next in 1m (then 2m, then indefinitely deferred)"
		}
		if mode == matrix500x3 {
			var infinity int
			_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='classify' AND run_at='infinity'`).Scan(&infinity)
			retry = fmt.Sprintf("3 automatic attempts at 1m, 2m, then run_at=infinity (%d); 4th good call never made", infinity)
		}
		matrixLog(t, mode, surface, reader, stored, charged(), retry)
		if mode == matrix429 || mode == matrix429Retry {
			if matrixSpend(t, f)-before != 0 {
				t.Fatalf("4xx refusal was charged")
			}
		}
		if mode == matrixPrice && results == 1 {
			if got := matrixSpend(t, f) - before; got != 2 {
				t.Fatalf("price mode charged %d, configured price says 2", got)
			}
		}
		if (mode == matrixWrong || mode == matrixTooLong || mode == matrixCutJSON || mode == matrixEmpty || mode == matrixClose || mode == matrixSlow40) && results != 0 {
			t.Fatalf("rejected output stored classifier row")
		}

	case "embeddings":
		id := f.ingest(t, "Council funding report.")
		run := func() (int, error) { return f.s.RunPipeline(ctx, 10) }
		processed, err := run()
		if mode == matrix500x3 {
			for range 2 {
				_, _ = f.db.Pool().Exec(ctx, `UPDATE jobs SET run_at=now()-interval '1 second' WHERE kind='embed'`)
				_, _ = run()
			}
			_, _ = run()
		}
		var vectors, jobs, cache int
		_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM embeddings WHERE entry_id=$1`, id).Scan(&vectors)
		_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='embed' AND attempts>=1`).Scan(&jobs)
		_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM llm_cache`).Scan(&cache)
		reader := fmt.Sprintf("worker processed=%d err=%v", processed, err)
		stored := fmt.Sprintf("embedding_rows=%d cache=%d jobs=%d", vectors, cache, jobs)
		retry := "none"
		if jobs > 0 {
			retry = "deferred job attempt=1, next in 1m (then 2m, then indefinitely deferred)"
		}
		if mode == matrix500x3 {
			var infinity int
			_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='embed' AND run_at='infinity'`).Scan(&infinity)
			retry = fmt.Sprintf("3 automatic attempts at 1m, 2m, then run_at=infinity (%d); 4th good call never made", infinity)
		}
		matrixLog(t, mode, surface, reader, stored, charged(), retry)
		if mode == matrix429 || mode == matrix429Retry {
			if matrixSpend(t, f)-before != 0 {
				t.Fatalf("4xx refusal was charged")
			}
		}
		if mode == matrixPrice && vectors == 1 {
			if got := matrixSpend(t, f) - before; got != 1 {
				t.Fatalf("price mode charged %d, configured embedding price says 1", got)
			}
		}
		if (mode == matrixWrong || mode == matrixTooLong || mode == matrixCutJSON || mode == matrixEmpty || mode == matrixClose || mode == matrixSlow40) && vectors != 0 {
			t.Fatalf("rejected output stored embedding")
		}

	case "compiled_rule":
		_, _ = f.db.Pool().Exec(ctx, `UPDATE feeds SET title='Example feed' WHERE id=$1`, f.feed)
		f.ingest(t, "Council funding report.")
		var compiled CompiledRule
		var err error
		attempts := 1
		if mode == matrix500x3 {
			attempts = 4
		}
		for range attempts {
			compiled, err = f.s.CompileRule(ctx, f.a, "Notify me about funding from Example feed")
			if err == nil {
				break
			}
		}
		var rules int
		_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM rules`).Scan(&rules)
		reader := fmt.Sprintf("ok: matched=%d actions=%d", compiled.Matched, len(compiled.Actions))
		if err != nil {
			reader = "error: " + err.Error()
		}
		stored := fmt.Sprintf("rules=%d (proposal unsaved)", rules)
		retry := "none; each request is a new call"
		if mode == matrix500x3 {
			retry = "manual retry: 3 calls failed, 4th succeeded"
		}
		matrixLog(t, mode, surface, reader, stored, charged(), retry)
		if rules != 0 {
			t.Fatalf("compile stored a rule")
		}
		if mode == matrix429 || mode == matrix429Retry {
			if matrixSpend(t, f)-before != 0 {
				t.Fatalf("4xx refusal was charged")
			}
		}
		if mode == matrixPrice && err == nil {
			if got := matrixSpend(t, f) - before; got != 2 {
				t.Fatalf("price mode charged %d, configured price says 2", got)
			}
		}

	case "watch":
		body := "Council funding report."
		id := f.ingest(t, body)
		watch, err := f.s.CreateWatch(ctx, f.a, WatchRule{
			Rule:     Rule{Name: "Funding watch", Predicate: RulePredicate{Type: RuleSemantic, Value: "funding"}, Actions: []RuleAction{{Type: RuleNotify, Budget: 3}}, Enabled: true},
			CheckLLM: true,
		}, "watch-op")
		if err != nil {
			t.Fatal(err)
		}
		var hash []byte
		if err := f.db.Pool().QueryRow(ctx, `SELECT content_hash FROM entries WHERE id=$1`, id).Scan(&hash); err != nil {
			t.Fatal(err)
		}
		entry := ruleEntry{ID: id, FeedID: f.feed, Title: body, Body: body, ContentHash: hash}
		confirmed, err := f.s.confirmWatch(ctx, f.a.UserID, watch.Rule, entry)
		repeat := ""
		if err != nil {
			second, secondErr := f.s.confirmWatch(ctx, f.a.UserID, watch.Rule, entry)
			repeat = fmt.Sprintf(" repeat=[confirmed=%v err=%v]", second, secondErr)
		}
		var checks, matched int
		_ = f.db.Pool().QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE matched) FROM watch_checks`).Scan(&checks, &matched)
		reader := fmt.Sprintf("confirmed=%v", confirmed)
		if err != nil {
			reader = "error: " + err.Error() + repeat
		}
		stored := fmt.Sprintf("watch_checks=%d matched_true=%d", checks, matched)
		retry := "none"
		if err != nil || (checks > 0 && matched == 0) {
			retry = "not retried automatically; uncertain row is treated as no match until content changes"
		}
		if mode == matrix429 || mode == matrix429Retry {
			if matrixSpend(t, f)-before != 0 {
				t.Fatalf("4xx refusal was charged")
			}
		}
		if mode == matrixPrice && err == nil {
			if got := matrixSpend(t, f) - before; got != 2 {
				t.Fatalf("price mode charged %d, configured price says 2", got)
			}
		}
		matrixLog(t, mode, surface, reader, stored, charged(), retry)

	case "edition":
		body := "Council funding report."
		f.ingest(t, body)
		_, _ = f.db.Pool().Exec(ctx, `UPDATE subscriptions SET cadence='week' WHERE id=$1`, f.subscription)
		if _, err := f.s.TriggerEdition(ctx, f.a, EditionDaily, time.Time{}, "edition-op"); err != nil {
			t.Fatal(err)
		}
		_, runErr := f.s.RunEditionJobs(ctx, 1)
		if mode == matrix500x3 {
			for range 2 {
				f.clock.Add(int64(time.Minute))
				_, runErr = f.s.RunEditionJobs(ctx, 1)
			}
		}
		latest, err := f.s.LatestEdition(ctx, f.a)
		var jobs int
		_ = f.db.Pool().QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='edition'`).Scan(&jobs)
		claims := 0
		items := 0
		for _, section := range latest.Sections {
			claims += len(section.Claims)
			items += len(section.Items)
		}
		reader := fmt.Sprintf("status=%s claims=%d items=%d error=%q", latest.Status, claims, items, latest.Error)
		if runErr != nil || err != nil {
			reader += fmt.Sprintf(" run_err=%v latest_err=%v", runErr, err)
		}
		stored := fmt.Sprintf("edition rows=1 jobs=%d list_items=%d", jobs, items)
		retry := "automatic after 1m; 3 attempts then failed, original list retained"
		if jobs == 0 && claims > 0 {
			retry = "none"
		}
		if mode == matrix500x3 {
			retry = fmt.Sprintf("3 attempts reached status=%s; 4th good call never made", latest.Status)
		}
		matrixLog(t, mode, surface, reader, stored, charged(), retry)
		if items == 0 {
			t.Fatalf("edition lost its deterministic list")
		}
		if mode == matrix429 || mode == matrix429Retry {
			if matrixSpend(t, f)-before != 0 {
				t.Fatalf("4xx refusal was charged")
			}
		}
		if mode == matrixPrice && latest.Status == "ready" {
			if got := matrixSpend(t, f) - before; got != 2 {
				t.Fatalf("price mode charged %d, configured price says 2", got)
			}
		}
		if (mode == matrixWrong || mode == matrixTooLong || mode == matrixCutJSON || mode == matrixEmpty || mode == matrixClose || mode == matrixSlow40) && claims != 0 {
			t.Fatalf("rejected output stored edition claims")
		}

	case "ask":
		body := "Council funding report."
		f.ingest(t, body)
		var answer AskResult
		var err error
		attempts := 1
		if mode == matrix500x3 {
			attempts = 4
		}
		for range attempts {
			answer, err = f.s.Ask(ctx, f.a, "funding")
			if err == nil {
				break
			}
		}
		var usage int
		_ = f.db.Pool().QueryRow(ctx, `SELECT coalesce(max(attempts),0) FROM ask_daily_usage`).Scan(&usage)
		reader := fmt.Sprintf("ok: claims=%d sources=%d", len(answer.Claims), len(answer.Sources))
		if err != nil {
			reader = "error: " + err.Error()
		}
		stored := fmt.Sprintf("ask_usage=%d", usage)
		retry := "none; each request consumes a daily attempt"
		if mode == matrix500x3 {
			retry = "manual retry: 3 calls failed, 4th succeeded"
		}
		matrixLog(t, mode, surface, reader, stored, charged(), retry)
		if mode == matrix429 || mode == matrix429Retry {
			if matrixSpend(t, f)-before != 0 {
				t.Fatalf("4xx refusal was charged")
			}
		}
		if mode == matrixPrice && err == nil {
			if got := matrixSpend(t, f) - before; got != 2 {
				t.Fatalf("price mode charged %d, configured price says 2", got)
			}
		}
		if mode != matrix500x3 && err != nil && len(answer.Claims) != 0 {
			t.Fatalf("failed ask returned claims")
		}
	}
}

func TestBadProviderServiceMatrix(t *testing.T) {
	template := storetest.NewTemplate(t)
	for _, mode := range matrixModes {
		t.Run(string(mode), func(t *testing.T) {
			for _, surface := range matrixSurfaces {
				t.Run(surface, func(t *testing.T) {
					matrixPair(t, template, mode, surface)
				})
			}
		})
	}
}
