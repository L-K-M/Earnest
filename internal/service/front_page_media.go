package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/L-K-M/Earnest/internal/store"
	"github.com/jackc/pgx/v5"
)

// frontPageImageURLs reads the stored feature image for every entry in one
// query. The front page shows one representative per story; asking a story at
// a time cost a query per story on every refresh.
func (s *Service) frontPageImageURLs(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.store.Pool().Query(ctx, `SELECT entry_id,feature_etag FROM entry_images WHERE entry_id = ANY($1) AND feature_body IS NOT NULL`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var etag string
		if err := rows.Scan(&id, &etag); err != nil {
			return nil, err
		}
		out[id] = fmt.Sprintf("/v1/entries/%d/image?v=%s", id, url.QueryEscape(etag))
	}
	return out, rows.Err()
}

// EntryImage authorizes exactly as the existing thumbnail endpoint does.
func (s *Service) EntryImage(ctx context.Context, a Actor, id int64) (MediaFile, error) {
	if err := s.checkActor(ctx, a, ScopeEntriesRead); err != nil {
		return MediaFile{}, err
	}
	if id <= 0 {
		return MediaFile{}, ErrInvalid
	}
	visible, err := store.LoadEntryRows(ctx, s.store.Pool(), a.UserID, []int64{id})
	if err != nil {
		return MediaFile{}, err
	}
	if len(visible) == 0 || visible[0].Deleted {
		return MediaFile{}, ErrNotFound
	}
	var out MediaFile
	err = s.store.Pool().QueryRow(ctx, `SELECT feature_content_type,feature_body,feature_etag FROM entry_images WHERE entry_id=$1 AND feature_body IS NOT NULL`, id).Scan(&out.ContentType, &out.Body, &out.ETag)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrNotFound
	}
	return out, err
}
