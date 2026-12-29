package api

import (
	"time"

	"github.com/L-K-M/Earnest/internal/service"
	"github.com/L-K-M/Earnest/internal/syncmodel"
)

// Transport DTOs keep JSON names stable without adding transport tags to service.
type enclosure struct {
	URL    string `json:"url" doc:"Absolute http(s) address of the attached media or document."`
	Type   string `json:"type,omitempty" doc:"Declared MIME type, when the publisher supplied one."`
	Length int64  `json:"length,omitempty" doc:"Declared byte length, zero when the publisher omitted it."`
}

type entry struct {
	ID             int64           `json:"id"`
	SubscriptionID int64           `json:"subscription_id"`
	FeedID         int64           `json:"feed_id"`
	Seq            uint64          `json:"seq"`
	FirstSeenAt    time.Time       `json:"first_seen_at"`
	PublishedAt    *time.Time      `json:"published_at,omitempty"`
	UpdatedAt      *time.Time      `json:"updated_at,omitempty"`
	Title          string          `json:"title"`
	Blurb          *string         `json:"blurb,omitempty"`
	URL            string          `json:"url"`
	Author         string          `json:"author"`
	Enclosures     []enclosure     `json:"enclosures,omitempty" doc:"Media and document attachments the publisher declared for the article."`
	Rev            uint64          `json:"rev"`
	Deleted        bool            `json:"deleted"`
	State          syncmodel.State `json:"state"`
	ThumbnailURL   string          `json:"thumbnail_url,omitempty" doc:"Path of a small square thumbnail stored when the article arrived; absent until one is stored."`
}
type content struct {
	EntryID          int64                 `json:"entry_id"`
	HTML             string                `json:"html"`
	Text             string                `json:"text"`
	SanitizerVersion int                   `json:"sanitizer_version"`
	Source           service.ContentSource `json:"source"`
}
type token struct {
	ID          int64             `json:"id"`
	PrincipalID int64             `json:"principal_id"`
	Name        string            `json:"name"`
	Kind        service.TokenKind `json:"kind"`
	Audience    service.Audience  `json:"audience"`
	Scopes      []service.Scope   `json:"scopes"`
	DailyBudget int               `json:"daily_budget"`
	ExpiresAt   *time.Time        `json:"expires_at,omitempty"`
	LastUsedAt  *time.Time        `json:"last_used_at,omitempty"`
	RevokedAt   *time.Time        `json:"revoked_at,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
}
type tokenSecret struct {
	Token  token  `json:"token"`
	Secret string `json:"secret"`
}

func toEntry(e service.Entry) entry {
	enclosures := make([]enclosure, 0, len(e.Enclosures))
	for _, item := range e.Enclosures {
		enclosures = append(enclosures, enclosure{URL: item.URL, Type: item.Type, Length: item.Length})
	}
	return entry{ID: e.ID, SubscriptionID: e.SubscriptionID, FeedID: e.FeedID, Seq: e.Seq, FirstSeenAt: e.FirstSeenAt, PublishedAt: e.PublishedAt, UpdatedAt: e.UpdatedAt, Title: e.Title, Blurb: e.Blurb, URL: e.URL, Author: e.Author, Enclosures: enclosures, Rev: e.Rev, Deleted: e.Deleted, State: e.State, ThumbnailURL: e.ThumbnailURL}
}
func toEntries(items []service.Entry) []entry {
	result := make([]entry, 0, len(items))
	for _, item := range items {
		result = append(result, toEntry(item))
	}
	return result
}
