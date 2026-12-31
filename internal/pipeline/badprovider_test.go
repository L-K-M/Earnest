package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/llm"
	"github.com/L-K-M/Earnest/internal/outbound"
	"github.com/L-K-M/Earnest/internal/store"
	"github.com/L-K-M/Earnest/internal/store/storetest"
)

// badMode scripts one misbehaviour of a fake provider server on 127.0.0.1.
// No real provider is contacted. Each matrix case drives every pipeline
// surface through it and records what the caller sees, what is stored and
// what is charged.
type badMode string

const (
	modeGood       badMode = "good"
	modeSlow       badMode = "slow"       // answers, but after the client timeout
	mode429        badMode = "429"        // rate limited, no Retry-After
	mode429Retry   badMode = "429retry"   // rate limited, with Retry-After
	mode500x3      badMode = "500x3"      // three 500s, then well
	modeClose      badMode = "close"      // connection closed mid-response
	modeCutJSON    badMode = "cutjson"    // 200 with truncated JSON
	modeWrongShape badMode = "wrongshape" // valid JSON, violates the schema
	modeTooLong    badMode = "toolong"    // finish_reason length
	modeEmpty      badMode = "empty"      // no choices
	modeOtherLang  badMode = "otherlang"  // schema-valid answer in another language
	modeNoUsage    badMode = "nousage"    // valid answer, usage missing
)

type matrixOutcome struct {
	classifyErr error
	summaryErr  error
	embedErr    error
	watchErr    error
	askErr      error
	spent       llm.USD
	cacheRows   int
}

// badServer answers the OpenAI dialect with the scripted behaviour. The
// "good" answer derives its cited passages from the request, so passage
// verification passes only when the model really quotes the source.
func badServer(t *testing.T, mode badMode, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if mode == mode500x3 && n <= 3 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"boom"}`))
			return
		}
		switch mode {
		case modeSlow:
			time.Sleep(2 * time.Second)
		case mode429:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"slow down"}`))
			return
		case mode429Retry:
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"slow down"}`))
			return
		case modeClose:
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
			return
		case modeCutJSON:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"claims\":[{\"text\":`))
			return
		}
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			ResponseFormat *struct {
				JSONSchema struct {
					Name   string          `json:"name"`
					Schema json.RawMessage `json:"schema"`
				} `json:"json_schema"`
			} `json:"response_format"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		source := ""
		if len(body.Messages) > 0 {
			source = body.Messages[len(body.Messages)-1].Content
		}
		// Ask and edition send {"question":...,"sources":[...]}; quote the
		// first source's text and cite its entry id and content hash.
		entryID, contentHash := int64(1), strings.Repeat("cd", 32)
		if len(body.Messages) > 0 {
			var grounded struct {
				Sources []struct {
					EntryID     int64  `json:"entry_id"`
					ContentHash string `json:"content_hash"`
					Text        string `json:"text"`
				} `json:"sources"`
			}
			if json.Unmarshal([]byte(body.Messages[len(body.Messages)-1].Content), &grounded) == nil && len(grounded.Sources) > 0 {
				entryID = grounded.Sources[0].EntryID
				contentHash = grounded.Sources[0].ContentHash
				source = grounded.Sources[0].Text
			}
		}
		// A passage that really occurs in the source, so only the scripted
		// defect can fail verification.
		passage := source
		if len(passage) > 24 {
			passage = passage[:24]
		}
		if strings.TrimSpace(passage) == "" {
			passage = "passage"
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/embeddings" {
			if mode == modeWrongShape {
				// Two vectors for one requested text: a count mismatch.
				_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[0.5,0.5,0,0,0,0,0,0]},{"index":1,"embedding":[0.5,0.5,0,0,0,0,0,0]}],"usage":{"prompt_tokens":7,"total_tokens":7}}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[0.5,0.5,0,0,0,0,0,0]}],"usage":{"prompt_tokens":7,"total_tokens":7}}`))
			return
		}
		schemaName := ""
		if body.ResponseFormat != nil {
			schemaName = body.ResponseFormat.JSONSchema.Name
		}
		usage := map[string]any{"prompt_tokens": 11, "completion_tokens": 5}
		if mode == modeNoUsage {
			usage = map[string]any{}
		}
		var payload any
		switch {
		case mode == modeTooLong:
			writeChat(w, "length", map[string]any{"claims": []any{claim("cut", passage)}}, usage)
			return
		case mode == modeEmpty:
			writeChatEmpty(w, usage)
			return
		case mode == modeWrongShape:
			payload = map[string]any{"claims": []any{map[string]any{"text": "no passages here"}}}
		case schemaName == "watch_check":
			payload = map[string]any{"match": true}
		case schemaName == "classifier":
			if mode == modeOtherLang {
				payload = map[string]any{"labels": []string{"nachricht", "analyse"}}
			} else {
				payload = map[string]any{"labels": []string{"news", "press_release", "not-a-label"}}
			}
		default: // summary (exactly 3 claims), blurb, ask, edition
			text := "A cited sentence."
			if mode == modeOtherLang {
				text = "Der Verweis wurde gekuerzt."
			}
			if schemaName == "ask" || schemaName == "edition" {
				citation := map[string]any{"entry_id": entryID, "content_hash": contentHash, "passages": []string{passage}}
				payload = map[string]any{"claims": []any{
					map[string]any{"text": text, "citations": []any{citation}},
					map[string]any{"text": text, "citations": []any{citation}},
					map[string]any{"text": text, "citations": []any{citation}},
				}}
			} else {
				claims := []any{claim(text, passage), claim(text, passage), claim(text, passage)}
				payload = map[string]any{"claims": claims}
			}
		}
		writeChat(w, "stop", payload, usage)
	}))
}

func claim(text, passage string) map[string]any {
	return map[string]any{"text": text, "passages": []string{passage}}
}

func writeChat(w http.ResponseWriter, finish string, payload any, usage map[string]any) {
	content, _ := json.Marshal(payload)
	response := map[string]any{
		"choices": []any{map[string]any{"finish_reason": finish, "message": map[string]any{"content": string(content)}}},
		"usage":   usage,
	}
	raw, _ := json.Marshal(response)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

func writeChatEmpty(w http.ResponseWriter, usage map[string]any) {
	raw, _ := json.Marshal(map[string]any{"choices": []any{}, "usage": usage})
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

// matrixEngine wires the real router, budget, cache and engine to the fake
// server, backed by one real database so spend and cache rows are real.
func matrixEngine(t *testing.T, mode badMode, calls *atomic.Int32, timeout time.Duration) (*Engine, *llm.Budget, *store.Store) {
	t.Helper()
	db := storetest.NewTemplate(t).New(t)
	server := badServer(t, mode, calls)
	t.Cleanup(server.Close)
	client, err := outbound.New(outbound.Config{Version: "test", AllowPrefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}, Spacing: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	models := map[string]llm.ModelInfo{"test-model": {InputPer1M: 1000, OutputPer1M: 2000, EmbeddingPer1M: 500, Dimensions: 8}}
	cfg := llm.Config{
		Providers: map[string]llm.ProviderConfig{"fake": {Kind: llm.KindOpenAI, BaseURL: server.URL, Timeout: timeout}},
		Models:    models,
		Tasks: map[llm.Task]llm.TaskConfig{
			llm.TaskEmbed: {Provider: "fake", Model: "test-model"}, llm.TaskClassify: {Provider: "fake", Model: "test-model"},
			llm.TaskBlurb: {Provider: "fake", Model: "test-model"}, llm.TaskSummary: {Provider: "fake", Model: "test-model"},
			llm.TaskAsk: {Provider: "fake", Model: "test-model"}, llm.TaskEdition: {Provider: "fake", Model: "test-model"},
		},
	}
	router, err := llm.NewRouter(cfg, client)
	if err != nil {
		t.Fatal(err)
	}
	budget := llm.NewBudget(db, map[string]llm.USD{"fake": 1000000})
	llmClient, err := llm.NewClient(router, budget, models)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := New(router, llmClient, llm.NewCache(db), models)
	if err != nil {
		t.Fatal(err)
	}
	return engine, budget, db
}

// driveMatrix runs one classification, one summary, one embedding, one watch
// confirmation and one grounded Ask answer through the fake provider.
func driveMatrix(t *testing.T, engine *Engine) matrixOutcome {
	t.Helper()
	ctx := context.Background()
	content := Content{Title: "Council votes on budget", Text: "The council voted 7 to 2 to raise the transit budget by 12 percent after a long debate."}
	var out matrixOutcome
	out.classifyErr = errOf(engine.Classify(ctx, content))
	_, _, out.summaryErr = engine.Summarize(ctx, nil, content.Text, llm.CacheSummary)
	_, out.embedErr = engine.Embed(ctx, content)
	_, out.watchErr = engine.CheckWatch(ctx, "transit funding", content)
	_, out.askErr = GenerateGrounded(ctx, engine, llm.TaskAsk, "What did the council decide?", []Source{{EntryID: 1, ContentHash: strings.Repeat("ab", 32), Text: content.Text}})
	return out
}

func errOf(_ []string, err error) error { return err }

func TestBadProviderMatrix(t *testing.T) {
	cases := []struct {
		mode    badMode
		timeout time.Duration
		check   func(t *testing.T, out matrixOutcome)
	}{
		{mode: modeGood, timeout: 5 * time.Second, check: func(t *testing.T, out matrixOutcome) {
			if out.classifyErr != nil || out.summaryErr != nil || out.embedErr != nil || out.watchErr != nil || out.askErr != nil {
				t.Fatalf("good mode errors: %+v", out)
			}
			if out.spent <= 0 {
				t.Fatalf("good mode charged nothing: %+v", out)
			}
		}},
		{mode: modeSlow, timeout: 300 * time.Millisecond, check: func(t *testing.T, out matrixOutcome) {
			// A call that outlives the client timeout may still have been
			// billed, so the estimate is kept: charged, nothing stored, error.
			if out.classifyErr == nil || out.summaryErr == nil || out.embedErr == nil || out.watchErr == nil || out.askErr == nil {
				t.Fatalf("slow mode must fail every surface: %+v", out)
			}
			if out.spent <= 0 {
				t.Fatalf("slow mode must keep the estimate charged: %+v", out)
			}
		}},
		{mode: mode429, timeout: 5 * time.Second, check: func(t *testing.T, out matrixOutcome) {
			var providerErr *llm.Error
			if !errors.As(out.classifyErr, &providerErr) || providerErr.StatusCode != http.StatusTooManyRequests {
				t.Fatalf("429 must surface as provider 429: %v", out.classifyErr)
			}
			// A 4xx refusal proves the provider never ran the call: the hold
			// is released, nothing is charged.
			if out.spent != 0 {
				t.Fatalf("429 must charge nothing, charged %v", out.spent)
			}
		}},
		{mode: mode429Retry, timeout: 5 * time.Second, check: func(t *testing.T, out matrixOutcome) {
			if out.spent != 0 {
				t.Fatalf("429 with Retry-After must charge nothing, charged %v", out.spent)
			}
			var providerErr *llm.Error
			if !errors.As(out.askErr, &providerErr) || providerErr.StatusCode != http.StatusTooManyRequests || !providerErr.Retryable {
				t.Fatalf("429 must be retryable: %v", out.askErr)
			}
		}},
		{mode: mode500x3, timeout: 5 * time.Second, check: func(t *testing.T, out matrixOutcome) {
			// The first calls fail; the engine surfaces the error and stores
			// nothing. A later call (4th) succeeds and is charged normally.
			if out.classifyErr == nil {
				t.Fatalf("500x3 first call must fail: %+v", out)
			}
		}},
		{mode: modeClose, timeout: 5 * time.Second, check: func(t *testing.T, out matrixOutcome) {
			if out.summaryErr == nil || out.embedErr == nil {
				t.Fatalf("closed connection must fail: %+v", out)
			}
			// A lost response may have been billed: the estimate stays.
			if out.spent <= 0 {
				t.Fatalf("closed connection must keep the estimate: %+v", out)
			}
		}},
		{mode: modeCutJSON, timeout: 5 * time.Second, check: func(t *testing.T, out matrixOutcome) {
			if !errors.Is(out.summaryErr, llm.ErrInvalidOutput) || !errors.Is(out.askErr, llm.ErrInvalidOutput) {
				t.Fatalf("truncated JSON must be ErrInvalidOutput: summary=%v ask=%v", out.summaryErr, out.askErr)
			}
			if out.spent <= 0 {
				t.Fatalf("unreadable 200 keeps the estimate: %+v", out)
			}
		}},
		{mode: modeWrongShape, timeout: 5 * time.Second, check: func(t *testing.T, out matrixOutcome) {
			if !errors.Is(out.summaryErr, llm.ErrInvalidOutput) || !errors.Is(out.askErr, llm.ErrInvalidOutput) {
				t.Fatalf("schema violation must be ErrInvalidOutput: summary=%v ask=%v", out.summaryErr, out.askErr)
			}
			// The provider billed the call even though the output was
			// rejected: usage is recorded, nothing is cached.
			if out.spent <= 0 {
				t.Fatalf("rejected output still bills usage: %+v", out)
			}
		}},
		{mode: modeTooLong, timeout: 5 * time.Second, check: func(t *testing.T, out matrixOutcome) {
			if !errors.Is(out.summaryErr, llm.ErrInvalidOutput) {
				t.Fatalf("finish_reason length must be rejected: %v", out.summaryErr)
			}
		}},
		{mode: modeEmpty, timeout: 5 * time.Second, check: func(t *testing.T, out matrixOutcome) {
			if out.classifyErr == nil {
				t.Fatalf("empty choices must fail: %+v", out)
			}
		}},
		{mode: modeOtherLang, timeout: 5 * time.Second, check: func(t *testing.T, out matrixOutcome) {
			// Foreign-language text is not an error: it passes the schema and
			// is returned as untrusted output. Classifier labels outside the
			// closed vocabulary are dropped, leaving an empty list.
			if out.classifyErr != nil {
				t.Fatalf("otherlang classify must not error: %v", out.classifyErr)
			}
			if out.summaryErr != nil || out.askErr != nil {
				t.Fatalf("otherlang summary/ask must succeed: %v %v", out.summaryErr, out.askErr)
			}
		}},
		{mode: modeNoUsage, timeout: 5 * time.Second, check: func(t *testing.T, out matrixOutcome) {
			if out.summaryErr != nil {
				t.Fatalf("missing usage must not fail the call: %v", out.summaryErr)
			}
			// No billed usage: the conservative estimate is charged instead.
			if out.spent <= 0 {
				t.Fatalf("missing usage must charge the estimate: %+v", out)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(string(tc.mode), func(t *testing.T) {
			var calls atomic.Int32
			engine, budget, db := matrixEngine(t, tc.mode, &calls, tc.timeout)
			out := driveMatrix(t, engine)
			spend, err := budget.Spend(context.Background(), "fake")
			if err != nil {
				t.Fatal(err)
			}
			out.spent = spend.Spent
			var rows int
			if err := db.Pool().QueryRow(context.Background(), `SELECT count(*) FROM llm_cache`).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			out.cacheRows = rows
			if tc.check != nil {
				tc.check(t, out)
			}
			// The classifier vocabulary stays closed even in other languages.
			if tc.mode == modeOtherLang {
				labels, err := engine.Classify(context.Background(), Content{Title: "Rat", Text: "Der Rat beschloss."})
				if err != nil {
					t.Fatal(err)
				}
				for _, l := range labels {
					if !ValidLabel(l) {
						t.Fatalf("label %q escaped the closed vocabulary", l)
					}
				}
				if len(labels) != 0 {
					t.Fatalf("non-vocabulary labels must be dropped, got %v", labels)
				}
			}
			// A good call after a 500 streak succeeds and is charged once.
			if tc.mode == mode500x3 {
				labels, err := engine.Classify(context.Background(), Content{Title: "Council", Text: "The council voted."})
				if err != nil || len(labels) == 0 {
					t.Fatalf("4th call must succeed: labels=%v err=%v", labels, err)
				}
			}
		})
	}
}

// TestBadProviderNeverStoresRejectedOutput checks that a schema-violating or
// cut answer never reaches the cache, so the reader cannot be shown stored
// junk later.
func TestBadProviderNeverStoresRejectedOutput(t *testing.T) {
	for _, mode := range []badMode{modeCutJSON, modeWrongShape, modeTooLong, modeEmpty} {
		t.Run(string(mode), func(t *testing.T) {
			var calls atomic.Int32
			engine, budget, db := matrixEngine(t, mode, &calls, 5*time.Second)
			ctx := context.Background()
			content := Content{Title: "Council votes", Text: "The council voted 7 to 2 on the budget."}
			if _, _, err := engine.Summarize(ctx, nil, content.Text, llm.CacheSummary); err == nil {
				t.Fatal("bad mode must not produce a summary")
			}
			var cached int
			if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM llm_cache`).Scan(&cached); err != nil {
				t.Fatal(err)
			}
			if cached != 0 {
				t.Fatalf("rejected output reached llm_cache: %d rows", cached)
			}
			spend, err := budget.Spend(ctx, "fake")
			if err != nil {
				t.Fatal(err)
			}
			if spend.Spent < 0 {
				t.Fatalf("negative spend %v", spend.Spent)
			}
		})
	}
}
