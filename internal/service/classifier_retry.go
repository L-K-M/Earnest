package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/L-K-M/Earnest/internal/pipeline"
	"github.com/L-K-M/Earnest/internal/store"
	"github.com/jackc/pgx/v5"
)

const pipelineMaxAttempts = 3
const pipelineRetryDelay = time.Minute

func classifierRetryKey(entry int64) string { return fmt.Sprintf("classify/%d", entry) }
func embeddingRetryKey(entry int64) string  { return fmt.Sprintf("embed/%d", entry) }

// Failure records share the durable jobs table. Exhausted inputs stay deferred
// until their content, title, model or prompt changes; other entries keep moving.
func (s *Service) deferPipelineEntry(ctx context.Context, kind, key, failure string, payload map[string]string, entryID int64) error {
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
		if attempts >= pipelineMaxAttempts {
			_, err := tx.Exec(ctx, `UPDATE jobs SET run_at='infinity' WHERE unique_key=$1`, key)
			return err
		}
		delay := pipelineRetryDelay * time.Duration(1<<(attempts-1))
		_, err := tx.Exec(ctx, `UPDATE jobs SET run_at=now()+$2*interval '1 second' WHERE unique_key=$1`, key, delay.Seconds())
		return err
	})
	if err != nil {
		return fmt.Errorf("defer %s: %w", kind, err)
	}
	slog.WarnContext(ctx, kind+" input deferred", "entry_id", entryID, "attempts", attempts)
	return nil
}

func (s *Service) deferClassifier(ctx context.Context, entry store.EmbedEntry, model string) error {
	return s.deferPipelineEntry(ctx, "classify", classifierRetryKey(entry.ID), "Classifier call or output failed", map[string]string{
		"model": model, "prompt_version": pipeline.ClassifierPromptVersion,
		"content_hash": fmt.Sprintf("%x", entry.ContentHash), "input_title": entry.Title,
	}, entry.ID)
}

func (s *Service) deferEmbedding(ctx context.Context, entry store.EmbedEntry, model string) error {
	return s.deferPipelineEntry(ctx, "embed", embeddingRetryKey(entry.ID), "Embedding call or output failed", map[string]string{
		"model": model, "content_hash": fmt.Sprintf("%x", entry.ContentHash), "input_title": entry.Title,
	}, entry.ID)
}
