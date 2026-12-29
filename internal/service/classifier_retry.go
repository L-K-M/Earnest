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
)

func classifierRetryKey(entry int64) string { return fmt.Sprintf("classify/%d", entry) }
func embeddingRetryKey(entry int64) string  { return fmt.Sprintf("embed/%d", entry) }

// articleFault reports a failure that repeating the same call will not cure:
// unusable output, or a request the provider refuses because of its content.
// Everything else (network, sign-in, rate limit, server error) is the provider's
// trouble and says nothing about the article.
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

// Failure records share the durable jobs table. An article that itself fails
// stays deferred after the last attempt until its content, title, model or
// prompt changes; one that met a provider outage is always tried again.
func (s *Service) deferPipelineEntry(ctx context.Context, kind, key, failure string, payload map[string]string, entryID int64, cause error) error {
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
		if attempts >= pipelineMaxAttempts && articleFault(cause) {
			_, err := tx.Exec(ctx, `UPDATE jobs SET run_at='infinity' WHERE unique_key=$1`, key)
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE jobs SET run_at=now()+$2*interval '1 second' WHERE unique_key=$1`, key, pipelineBackoff(attempts).Seconds())
		return err
	})
	if err != nil {
		return fmt.Errorf("defer %s: %w", kind, err)
	}
	slog.WarnContext(ctx, kind+" input deferred", "entry_id", entryID, "attempts", attempts)
	return nil
}

func (s *Service) deferClassifier(ctx context.Context, entry store.EmbedEntry, model string, cause error) error {
	return s.deferPipelineEntry(ctx, "classify", classifierRetryKey(entry.ID), "Classifier call or output failed", map[string]string{
		"model": model, "prompt_version": pipeline.ClassifierPromptVersion,
		"content_hash": fmt.Sprintf("%x", entry.ContentHash), "input_title": entry.Title,
	}, entry.ID, cause)
}

func (s *Service) deferEmbedding(ctx context.Context, entry store.EmbedEntry, model string, cause error) error {
	return s.deferPipelineEntry(ctx, "embed", embeddingRetryKey(entry.ID), "Embedding call or output failed", map[string]string{
		"model": model, "content_hash": fmt.Sprintf("%x", entry.ContentHash), "input_title": entry.Title,
	}, entry.ID, cause)
}
