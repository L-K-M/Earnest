package service

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/L-K-M/Earnest/internal/llm"
	"github.com/L-K-M/Earnest/internal/pipeline"
	"github.com/L-K-M/Earnest/internal/store"
	"github.com/jackc/pgx/v5"
)

const (
	AskDailyBudget  = 20
	askSourceLimit  = 8
	askPassageBytes = 4096
)

// AskResult is an inert answer with passages, provenance and explicit trust labels.
type AskResult struct {
	DailyLimit     int                      `json:"daily_limit"`
	RemainingToday int                      `json:"remaining_today"`
	Claims         []pipeline.GroundedClaim `json:"claims"`
	Sources        []pipeline.Source        `json:"sources"`
	Model          string                   `json:"model"`
	PromptVersion  string                   `json:"prompt_version"`
	Retrieval      string                   `json:"retrieval"`
	ExcerptNotice  string                   `json:"excerpt_notice,omitempty"`
	Untrusted      bool                     `json:"untrusted"`
}

// Ask uses hybrid publisher-only retrieval, falling back to full text when embeddings are off.
func (s *Service) Ask(ctx context.Context, a Actor, question string) (AskResult, error) {
	if err := s.checkActor(ctx, a, ScopeEntriesRead); err != nil {
		return AskResult{}, err
	}
	// Use the same egress gate as hybrid search for caller-controlled text.
	if a.Kind != PrincipalHuman {
		return AskResult{}, ErrForbidden
	}
	if !utf8.ValidString(question) || strings.TrimSpace(question) == "" || len(question) > 4096 {
		return AskResult{}, ErrInvalid
	}
	engine := pipelineEngine(ctx)
	model, err := engine.Model(llm.TaskAsk)
	if err != nil {
		return AskResult{}, pipelineError(err)
	}
	var attempts int
	err = s.store.Pool().QueryRow(ctx, `INSERT INTO ask_daily_usage(user_id,day,attempts) VALUES($1,$2,1) ON CONFLICT(user_id,day) DO UPDATE SET attempts=ask_daily_usage.attempts+1 WHERE ask_daily_usage.attempts<$3 RETURNING attempts`, a.UserID, s.now().UTC().Format("2006-01-02"), AskDailyBudget).Scan(&attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return AskResult{}, fmt.Errorf("daily ask budget (%d) exhausted: %w", AskDailyBudget, ErrPipelinePaused)
	}
	if err != nil {
		return AskResult{}, fmt.Errorf("reserve ask budget: %w", err)
	}
	lexical, err := s.store.AskLexical(ctx, a.UserID, question, hybridCandidates)
	if err != nil {
		return AskResult{}, err
	}
	candidates := askResults(lexical)
	retrieval := "fulltext"
	if engine.Enabled(llm.TaskEmbed) {
		vector, embedModel, err := s.semanticVector(ctx, a.UserID, question)
		if err != nil {
			return AskResult{}, pipelineError(err)
		}
		semantic, err := s.store.SemanticSearch(ctx, a.UserID, 0, 0, 0, embedModel, vector, hybridCandidates)
		if err != nil {
			return AskResult{}, err
		}
		candidates = fuseResults(candidates, askResults(semantic))
		retrieval = "hybrid"
	}
	sources := []pipeline.Source{}
	excerpt := false
	// Load in batches of the source limit so a full answer reads eight candidates
	// in one query while skipped entries do not preload the whole candidate set.
	for start := 0; start < len(candidates) && len(sources) < askSourceLimit; start += askSourceLimit {
		batch := candidates[start:min(start+askSourceLimit, len(candidates))]
		ids := make([]int64, 0, len(batch))
		for _, hit := range batch {
			ids = append(ids, hit.EntryID)
		}
		loaded, err := s.store.SummaryContentMap(ctx, a.UserID, ids)
		if err != nil {
			return AskResult{}, err
		}
		for _, hit := range batch {
			source, ok := loaded[hit.EntryID]
			if !ok || !source.Allowed {
				continue
			}
			sources = append(sources, pipeline.Source{EntryID: source.EntryID, ContentHash: hex.EncodeToString(source.ContentHash), Text: askPassage(source.Text, question), ExcerptOnly: source.ExcerptOnly})
			excerpt = excerpt || source.ExcerptOnly
			if len(sources) == askSourceLimit {
				break
			}
		}
	}
	out := AskResult{DailyLimit: AskDailyBudget, RemainingToday: AskDailyBudget - attempts, Claims: []pipeline.GroundedClaim{}, Sources: sources, Model: model, PromptVersion: pipeline.AskPromptVersion, Retrieval: retrieval, Untrusted: true}
	if excerpt {
		out.ExcerptNotice = pipeline.ExcerptNotice
	}
	if len(sources) == 0 {
		return out, nil
	}
	claims, err := pipeline.GenerateGrounded(ctx, engine, llm.TaskAsk, question, sources)
	if err != nil {
		return AskResult{}, pipelineError(err)
	}
	out.Claims = claims
	return out, nil
}

func askResults(hits []store.SemanticHit) []SearchResult {
	out := make([]SearchResult, 0, len(hits))
	for _, h := range hits {
		out = append(out, SearchResult{EntryID: h.ID, Seq: h.Seq, Rank: h.Score})
	}
	return out
}

func askPassage(text, question string) string {
	if len(text) <= askPassageBytes {
		return text
	}
	start := 0
	lower := strings.ToLower(text)
	for _, word := range strings.Fields(strings.ToLower(question)) {
		if len(word) < 3 {
			continue
		}
		if at := strings.Index(lower, word); at >= 0 {
			// Lowercasing may change byte widths; map the match back to publisher text.
			foldedOffset := 0
			for offset, r := range text {
				if foldedOffset >= at {
					start = max(0, offset-askPassageBytes/4)
					break
				}
				foldedOffset += utf8.RuneLen(unicode.ToLower(r))
			}
			break
		}
	}
	for start > 0 && !utf8.RuneStart(text[start]) {
		start--
	}
	end := min(len(text), start+askPassageBytes)
	for end > start && !utf8.ValidString(text[start:end]) {
		end--
	}
	return text[start:end]
}
