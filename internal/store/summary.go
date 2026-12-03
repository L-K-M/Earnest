package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// SummarySource contains only the selected stored publisher version and consent.
type SummarySource struct {
	EntryID          int64
	ContentHash      []byte
	Text             string
	Source           string
	SanitizerVersion int
	ExcerptOnly      bool
	OwnerUserID      *int64
	Allowed          bool
}

// SummaryContent loads a live entry only through the user's active subscription.
func (s *Store) SummaryContent(ctx context.Context, user, entry int64) (SummarySource, error) {
	sources, err := s.SummaryContentMap(ctx, user, []int64{entry})
	if err != nil {
		return SummarySource{}, err
	}
	out, ok := sources[entry]
	if !ok {
		return SummarySource{}, fmt.Errorf("summary source: %w", pgx.ErrNoRows)
	}
	return out, nil
}

// SummaryContentMap loads the same live version as SummaryContent for every id
// in one query. The front page reads a representative per story; one query per
// story dominated its refresh cost.
func (s *Store) SummaryContentMap(ctx context.Context, user int64, ids []int64) (map[int64]SummarySource, error) {
	out := map[int64]SummarySource{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT e.id,e.content_hash,c.text,c.source,c.sanitizer_version,c.excerpt_only,f.owner_user_id,(f.owner_user_id IS NULL OR (f.owner_user_id=$1 AND f.llm_allowed))
 FROM entries e JOIN feeds f ON f.id=e.feed_id
 JOIN subscriptions sub ON sub.feed_id=e.feed_id AND sub.user_id=$1 AND sub.deleted_at IS NULL
 JOIN LATERAL(SELECT * FROM contents WHERE entry_id=e.id AND content_hash=e.content_hash ORDER BY (source='extracted') DESC,sanitizer_version DESC LIMIT 1)c ON true
 WHERE e.id = ANY($2) AND e.deleted_at IS NULL`, user, ids)
	if err != nil {
		return nil, fmt.Errorf("summary sources: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item SummarySource
		if err := rows.Scan(&item.EntryID, &item.ContentHash, &item.Text, &item.Source, &item.SanitizerVersion, &item.ExcerptOnly, &item.OwnerUserID, &item.Allowed); err != nil {
			return nil, err
		}
		out[item.EntryID] = item
	}
	return out, rows.Err()
}
