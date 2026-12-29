package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/L-K-M/Earnest/internal/llm"
	"github.com/L-K-M/Earnest/internal/pipeline"
	"github.com/L-K-M/Earnest/internal/store"
	"github.com/jackc/pgx/v5"
)

const (
	// pipelineMaxAttempts ends the retries for an article the provider answers
	// but cannot turn into usable output.
	pipelineMaxAttempts = 3
	pipelineRetryDelay  = time.Minute
	// pipelineRetryMax caps the growing delay while the provider is in trouble.
	pipelineRetryMax = 6 * time.Hour
	// pipelineOutageStop ends a pass after this many provider failures in a
	// row: the provider is down, and the other articles keep their first attempt.
	pipelineOutageStop = 3
	// pipelineRefusalStop ends a pass in which the provider turned down this
	// many articles and processed none: a wrong setting is likelier than that
	// many bad articles.
	pipelineRefusalStop = 10
)

func classifierRetryKey(entry int64) string { return fmt.Sprintf("classify/%d", entry) }
func embeddingRetryKey(entry int64) string  { return fmt.Sprintf("embed/%d", entry) }

// articleFault reports a failure that repeating the same call will not cure:
// unusable output, or a request the provider refuses because of its content.
// Everything else (network, sign-in, rate limit, server error) is the provider's
// trouble and says nothing about the article. A wrong setting can make every
// article look at fault, so pipelinePass asks for proof that the provider works.
func articleFault(err error) bool {
	if errors.Is(err, llm.ErrInvalidOutput) || errors.Is(err, llm.ErrDimensions) {
		return true
	}
	var refused *llm.Error
	if !errors.As(err, &refused) {
		return false
	}
	switch refused.StatusCode {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

// pipelineBackoff doubles the delay with every attempt up to pipelineRetryMax.
func pipelineBackoff(attempts int) time.Duration {
	delay := pipelineRetryDelay
	for i := 1; i < attempts && delay < pipelineRetryMax; i++ {
		delay *= 2
	}
	return min(delay, pipelineRetryMax)
}

// pipelinePass follows one task through its batch and tells articles that
// fail on their own from a provider in trouble.
type pipelinePass struct {
	worked    bool // the provider gave usable output for some article
	outages   int  // provider failures in a row
	refusals  int
	exhausted []string // jobs of articles at fault that have had all their attempts
}

func (p *pipelinePass) succeeded() { p.worked, p.outages = true, 0 }

// failed counts a failure and reports whether the pass should end.
func (p *pipelinePass) failed(cause error) bool {
	if articleFault(cause) {
		p.outages = 0
		p.refusals++
		return !p.worked && p.refusals >= pipelineRefusalStop
	}
	p.outages++
	return p.outages >= pipelineOutageStop
}

// endPipelinePass ends the retries of articles that failed on their own often
// enough. They stay deferred until their content, title, model or prompt
// changes. After a pass in which nothing worked they all keep their next
// attempt: the provider turned them down for reasons of its own.
func (s *Service) endPipelinePass(ctx context.Context, pass pipelinePass) error {
	if !pass.worked || len(pass.exhausted) == 0 {
		return nil
	}
	if _, err := s.store.Pool().Exec(ctx, `UPDATE jobs SET run_at='infinity' WHERE unique_key=ANY($1)`, pass.exhausted); err != nil {
		return fmt.Errorf("end pipeline retries: %w", err)
	}
	return nil
}

// Failure records share the durable jobs table. Every failure sets the next
// attempt at a growing delay; endPipelinePass decides which one was the last.
func (s *Service) deferPipelineEntry(ctx context.Context, pass *pipelinePass, kind, key, failure string, payload map[string]string, entryID int64, cause error) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode %s retry: %w", kind, err)
	}
	var attempts int
	err = s.store.WithTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO jobs(kind,unique_key,payload,attempts,last_error)
 VALUES($1,$2,$3,1,$4)
 ON CONFLICT(unique_key) DO UPDATE SET payload=EXCLUDED.payload,
 attempts=CASE WHEN jobs.payload=EXCLUDED.payload THEN jobs.attempts+1 ELSE 1 END,
 last_error=EXCLUDED.last_error RETURNING attempts`, kind, key, encoded, failure).Scan(&attempts); err != nil {
			return fmt.Errorf("record %s failure: %w", kind, err)
		}
		_, err := tx.Exec(ctx, `UPDATE jobs SET run_at=now()+$2*interval '1 second' WHERE unique_key=$1`, key, pipelineBackoff(attempts).Seconds())
		return err
	})
	if err != nil {
		return fmt.Errorf("defer %s: %w", kind, err)
	}
	if attempts >= pipelineMaxAttempts && articleFault(cause) {
		pass.exhausted = append(pass.exhausted, key)
	}
	slog.WarnContext(ctx, kind+" input deferred", "entry_id", entryID, "attempts", attempts)
	return nil
}

func (s *Service) deferClassifier(ctx context.Context, pass *pipelinePass, entry store.EmbedEntry, model string, cause error) error {
	return s.deferPipelineEntry(ctx, pass, "classify", classifierRetryKey(entry.ID), "Classifier call or output failed", map[string]string{
		"model": model, "prompt_version": pipeline.ClassifierPromptVersion,
		"content_hash": fmt.Sprintf("%x", entry.ContentHash), "input_title": entry.Title,
	}, entry.ID, cause)
}

func (s *Service) deferEmbedding(ctx context.Context, pass *pipelinePass, entry store.EmbedEntry, model string, cause error) error {
	return s.deferPipelineEntry(ctx, pass, "embed", embeddingRetryKey(entry.ID), "Embedding call or output failed", map[string]string{
		"model": model, "content_hash": fmt.Sprintf("%x", entry.ContentHash), "input_title": entry.Title,
	}, entry.ID, cause)
}
