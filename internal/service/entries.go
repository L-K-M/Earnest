package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/L-K-M/Earnest/internal/sanitize"
	"github.com/L-K-M/Earnest/internal/store"
	"github.com/L-K-M/Earnest/internal/syncmodel"
	"github.com/jackc/pgx/v5"
)

// EntryView selects which slice of the user's entries a list returns.
type EntryView string

const (
	// ViewRiver is the undecided, unread flow. Subscription and content mutes,
	// per-cadence decay and subscription initial_since apply only here.
	ViewRiver EntryView = "river"
	ViewLater EntryView = "later"
	ViewDone  EntryView = "done"
	ViewKept  EntryView = "kept"
	ViewAll   EntryView = "all"
)

// PageDirection orders a page by seq: forward moves through the stream in
// chronological order, backward returns the newest entries first.
type PageDirection string

const (
	PageForward  PageDirection = "forward"
	PageBackward PageDirection = "backward"
)

// EntryTagKind names one tag predicate a stream filter can require or reject.
type EntryTagKind string

const (
	// TagAll matches every entry, the reading-list stream.
	TagAll EntryTagKind = "all"
	// TagRead matches read entries: seen, or shelved Done.
	TagRead EntryTagKind = "read"
	// TagKept matches kept entries, the starred stream.
	TagKept EntryTagKind = "kept"
	// TagUnread matches unseen entries not shelved Done.
	TagUnread EntryTagKind = "unread"
	// TagFeed matches entries of the feed whose canonical URL is Name.
	TagFeed EntryTagKind = "feed"
	// TagLabel matches the union of the folder stream and explicit label
	// memberships sharing Name, the Google Reader label semantics.
	TagLabel EntryTagKind = "label"
)

// EntryTag is one resolved tag predicate. Name carries the feed URL or the
// shared label and folder name for the kinds that need one; an unknown feed
// URL or label name simply matches nothing.
type EntryTag struct {
	Kind EntryTagKind
	Name string
}

const (
	defaultEntryLimit = 50
	maxEntryLimit     = 200
	maxEntryIDs       = 200
	maxOpIDLength     = 1024

	// today_decay_days in users.settings controls when a today-cadence entry
	// leaves the river; invalid or absent values fall back to the default.
	defaultTodayDecayDays = 2
	maxTodayDecayDays     = 365
	weekDecay             = 7 * 24 * time.Hour
)

// Entry is one item seen through a user's subscription plus the resolved
// principal's state. Lists never carry bodies; Content serves them on demand.
type Entry struct {
	ID             int64
	SubscriptionID int64
	FeedID         int64
	Seq            uint64
	FirstSeenAt    time.Time
	PublishedAt    *time.Time
	UpdatedAt      *time.Time
	Title          string
	Blurb          *string
	URL            string
	Author         string
	Enclosures     []Enclosure
	Rev            uint64
	Deleted        bool
	State          syncmodel.State
	Content        *EntryContent `json:"content,omitempty"`
	// ThumbnailURL is the API path of the stored thumbnail, or "".
	ThumbnailURL string
}

// EntryFilter selects and bounds an entry page. The zero value lists the
// first page of the river in chronological order.
type EntryFilter struct {
	View           EntryView
	Cadence        Cadence
	SubscriptionID int64
	FolderID       int64
	LabelID        int64
	// PrincipalID selects whose state supplies shelf/kept/unread filtering and
	// the returned State. Zero resolves to the user's human principal, so an
	// agent reads the user's river unless it asks for its own state.
	PrincipalID int64
	UnreadOnly  bool
	// RequireTags and ExcludeTags conjunctively tag-filter the page: an
	// entry must satisfy every RequireTags predicate and no ExcludeTags
	// predicate, alongside the other selectors.
	RequireTags []EntryTag
	ExcludeTags []EntryTag
	// AfterSeq and BeforeSeq bound seq exclusively on either side; both may
	// combine into a window. Direction picks the ordering, not the bound.
	AfterSeq  uint64
	BeforeSeq uint64
	// AfterTime and BeforeTime bound the entry's effective timestamp —
	// published_at when set, else first_seen_at — at whole-second
	// resolution: only floor(unix) values strictly above AfterTime and
	// strictly below BeforeTime pass. Zero disables either bound.
	AfterTime  int64
	BeforeTime int64
	Limit      int
	Direction  PageDirection
	// SuppressClusters excludes river rows hidden by read-time cluster
	// suppression, so one page query returns visible rows directly instead of
	// rescanning suppressed chunks. Only meaningful for the river view.
	SuppressClusters bool
}

// UnreadCounts summarises the resolved principal's unread entries per
// subscription, plus the Later and Kept totals, in one aggregate query.
type UnreadCounts struct {
	// BySubscription is keyed by subscription ID, not feed ID: the sidebar
	// counts per subscription row.
	BySubscription map[int64]int64 `json:"by_subscription"`
	Later          int64           `json:"later"`
	Kept           int64           `json:"kept"`
	Total          int64           `json:"total"`
}

// EntryContent is the sanitised body at the entry's current content hash.
type EntryContent struct {
	EntryID          int64
	HTML             string
	Text             string
	SanitizerVersion int
	Source           ContentSource
}

// Entries lists entries visible through the actor's active subscriptions.
func (s *Service) Entries(ctx context.Context, a Actor, f EntryFilter) ([]Entry, error) {
	if err := s.checkActor(ctx, a, ScopeEntriesRead); err != nil {
		return nil, err
	}
	principal, err := s.statePrincipal(ctx, a, f.PrincipalID)
	if err != nil {
		return nil, err
	}
	sql, args, err := s.entryPageQuery(ctx, a, f, principal)
	if err != nil {
		return nil, err
	}
	if sql == "" {
		return []Entry{}, nil
	}
	rows, err := s.store.Pool().Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("list entries: %w", err)
	}
	defer rows.Close()
	page := []Entry{}
	for rows.Next() {
		var e Entry
		var seq int64
		var rev int64
		var enclosures []byte
		if err := rows.Scan(&e.ID, &e.SubscriptionID, &e.FeedID, &seq, &e.FirstSeenAt,
			&e.PublishedAt, &e.UpdatedAt, &e.Title, &e.URL, &e.Author, &enclosures, &rev, &e.Deleted); err != nil {
			return nil, fmt.Errorf("scan entry: %w", err)
		}
		var err error
		e.Enclosures, err = decodeEnclosures(enclosures)
		if err != nil {
			return nil, fmt.Errorf("decode entry %d enclosures: %w", e.ID, err)
		}
		e.Seq = uint64(seq)
		e.Rev = uint64(rev)
		page = append(page, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list entries: %w", err)
	}
	if err := s.attachBlurbs(ctx, a.UserID, page); err != nil {
		return nil, err
	}
	if err := s.attachThumbnails(ctx, page); err != nil {
		return nil, err
	}
	if err := s.attachStates(ctx, principal, page); err != nil {
		return nil, err
	}
	return page, nil
}

// Entry returns one entry visible to the actor, tombstones included.
func (s *Service) Entry(ctx context.Context, a Actor, id int64) (Entry, error) {
	if err := s.checkActor(ctx, a, ScopeEntriesRead); err != nil {
		return Entry{}, err
	}
	if id <= 0 {
		return Entry{}, fmt.Errorf("entry id: %w", ErrInvalid)
	}
	principal, err := s.statePrincipal(ctx, a, 0)
	if err != nil {
		return Entry{}, err
	}
	rows, err := store.LoadEntryRows(ctx, s.store.Pool(), a.UserID, []int64{id})
	if err != nil {
		return Entry{}, domainError(err)
	}
	if len(rows) == 0 {
		return Entry{}, ErrNotFound
	}
	e, err := entryFromRow(rows[0])
	if err != nil {
		return Entry{}, err
	}
	states, err := store.LoadStates(ctx, s.store.Pool(), principal, []int64{id})
	if err != nil {
		return Entry{}, err
	}
	e.State = states[id]
	one := []Entry{e}
	if err := s.attachBlurbs(ctx, a.UserID, one); err != nil {
		return Entry{}, err
	}
	if err := s.attachThumbnails(ctx, one); err != nil {
		return Entry{}, err
	}
	return one[0], nil
}

// GetByIDs returns the visible entries among ids in request order, silently
// omitting entries the user cannot see. Tombstones come back flagged. It does
// not load bodies: list callers never render them, and loading them would cost
// one query per entry.
func (s *Service) GetByIDs(ctx context.Context, a Actor, ids []int64) ([]Entry, error) {
	return s.getByIDs(ctx, a, ids, false)
}

// GetByIDsWithContent is GetByIDs plus the current sanitised body, loaded in
// one query. Only callers that render bodies, such as Google Reader
// compatibility, should ask for it.
func (s *Service) GetByIDsWithContent(ctx context.Context, a Actor, ids []int64) ([]Entry, error) {
	return s.getByIDs(ctx, a, ids, true)
}

func (s *Service) getByIDs(ctx context.Context, a Actor, ids []int64, withContent bool) ([]Entry, error) {
	if err := s.checkActor(ctx, a, ScopeEntriesRead); err != nil {
		return nil, err
	}
	if len(ids) > maxEntryIDs {
		return nil, fmt.Errorf("more than %d entry ids: %w", maxEntryIDs, ErrInvalid)
	}
	principal, err := s.statePrincipal(ctx, a, 0)
	if err != nil {
		return nil, err
	}
	want := make([]int64, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 {
			return nil, fmt.Errorf("entry id %d: %w", id, ErrInvalid)
		}
		if !seen[id] {
			seen[id] = true
			want = append(want, id)
		}
	}
	rows, err := store.LoadEntryRows(ctx, s.store.Pool(), a.UserID, want)
	if err != nil {
		return nil, domainError(err)
	}
	states, err := store.LoadStates(ctx, s.store.Pool(), principal, want)
	if err != nil {
		return nil, err
	}
	var content map[int64]store.ContentRow
	if withContent {
		content, err = store.LoadContentMap(ctx, s.store.Pool(), want)
		if err != nil {
			return nil, err
		}
	}
	byID := make(map[int64]store.EntryRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	out := []Entry{}
	for _, id := range want {
		r, ok := byID[id]
		if !ok {
			continue
		}
		e, err := entryFromRow(r)
		if err != nil {
			return nil, err
		}
		e.State = states[id]
		if withContent && !e.Deleted {
			if c, ok := content[id]; ok {
				e.Content = &EntryContent{EntryID: id, HTML: sanitize.DropUnusableSrcsets(c.HTML), Text: c.Text, SanitizerVersion: c.Version, Source: ContentSource(c.Source)}
			}
		}
		out = append(out, e)
	}
	if err := s.attachBlurbs(ctx, a.UserID, out); err != nil {
		return nil, err
	}
	if err := s.attachThumbnails(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// UnreadCounts returns counts for the same visibility rules as an
// all/unread_only entry page (active subscription, not deleted, unseen, not
// Done) without transferring one row per entry. A large backlog costs one
// aggregate scan instead of a page per 200 entries.
func (s *Service) UnreadCounts(ctx context.Context, a Actor) (UnreadCounts, error) {
	if err := s.checkActor(ctx, a, ScopeEntriesRead); err != nil {
		return UnreadCounts{}, err
	}
	principal, err := s.statePrincipal(ctx, a, 0)
	if err != nil {
		return UnreadCounts{}, err
	}
	rows, err := s.store.Pool().Query(ctx, `SELECT s.id, count(*), count(*) FILTER (WHERE st.shelf='later'), count(*) FILTER (WHERE st.kept)
		FROM entries e
		JOIN subscriptions s ON s.feed_id=e.feed_id AND s.user_id=$1 AND s.deleted_at IS NULL
		LEFT JOIN entry_state st ON st.principal_id=$2 AND st.entry_id=e.id
		WHERE e.deleted_at IS NULL AND COALESCE(st.seen,'unseen')='unseen' AND COALESCE(st.shelf,'none')<>'done'
		GROUP BY s.id`, a.UserID, principal)
	if err != nil {
		return UnreadCounts{}, fmt.Errorf("count unread: %w", err)
	}
	defer rows.Close()
	out := UnreadCounts{BySubscription: map[int64]int64{}}
	for rows.Next() {
		var id, total, later, kept int64
		if err := rows.Scan(&id, &total, &later, &kept); err != nil {
			return UnreadCounts{}, fmt.Errorf("scan unread count: %w", err)
		}
		out.BySubscription[id] = total
		out.Later += later
		out.Kept += kept
		out.Total += total
	}
	if err := rows.Err(); err != nil {
		return UnreadCounts{}, fmt.Errorf("count unread: %w", err)
	}
	return out, nil
}

// Content returns the sanitised body at the entry's current content hash.
// A deleted or never-ingested body is not found; clients treat 404 as a tombstone.
func (s *Service) Content(ctx context.Context, a Actor, id int64) (EntryContent, error) {
	if err := s.checkActor(ctx, a, ScopeEntriesRead); err != nil {
		return EntryContent{}, err
	}
	if id <= 0 {
		return EntryContent{}, fmt.Errorf("entry id: %w", ErrInvalid)
	}
	visible, err := store.EntryVisible(ctx, s.store.Pool(), a.UserID, id)
	if err != nil {
		return EntryContent{}, err
	}
	if !visible {
		return EntryContent{}, ErrNotFound
	}
	html, text, version, source, err := store.LoadContent(ctx, s.store.Pool(), id)
	if err != nil {
		return EntryContent{}, domainError(err)
	}
	return EntryContent{
		EntryID:          id,
		HTML:             sanitize.DropUnusableSrcsets(html),
		Text:             text,
		SanitizerVersion: version,
		Source:           ContentSource(source),
	}, nil
}

// ContentBodies is the batch form of Content: the stored body for every
// visible, not-deleted id in one query, for surfaces that render many bodies
// at once. Callers that stream a large id list should page through it in
// batches rather than load every body at once.
func (s *Service) ContentBodies(ctx context.Context, a Actor, ids []int64) (map[int64]EntryContent, error) {
	if err := s.checkActor(ctx, a, ScopeEntriesRead); err != nil {
		return nil, err
	}
	out := map[int64]EntryContent{}
	if len(ids) == 0 {
		return out, nil
	}
	if len(ids) > maxEntryIDs {
		return nil, fmt.Errorf("more than %d entry ids: %w", maxEntryIDs, ErrInvalid)
	}
	rows, err := store.LoadEntryRows(ctx, s.store.Pool(), a.UserID, ids)
	if err != nil {
		return nil, domainError(err)
	}
	visible := make([]int64, 0, len(rows))
	for _, r := range rows {
		if !r.Deleted {
			visible = append(visible, r.ID)
		}
	}
	content, err := store.LoadContentMap(ctx, s.store.Pool(), visible)
	if err != nil {
		return nil, err
	}
	for _, id := range visible {
		if c, ok := content[id]; ok {
			out[id] = EntryContent{EntryID: id, HTML: sanitize.DropUnusableSrcsets(c.HTML), Text: c.Text, SanitizerVersion: c.Version, Source: ContentSource(c.Source)}
		}
	}
	return out, nil
}

func decodeEnclosures(raw []byte) ([]Enclosure, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var enclosures []Enclosure
	if err := json.Unmarshal(raw, &enclosures); err != nil {
		return nil, err
	}
	if len(enclosures) == 0 {
		return nil, nil
	}
	return enclosures, nil
}

func entryFromRow(r store.EntryRow) (Entry, error) {
	enclosures, err := decodeEnclosures(r.Enclosures)
	if err != nil {
		return Entry{}, fmt.Errorf("decode entry %d enclosures: %w", r.ID, err)
	}
	return Entry{
		ID:             r.ID,
		SubscriptionID: r.SubscriptionID,
		FeedID:         r.FeedID,
		Seq:            uint64(r.Seq),
		FirstSeenAt:    r.FirstSeenAt,
		PublishedAt:    r.PublishedAt,
		UpdatedAt:      r.UpdatedAt,
		Title:          r.Title,
		URL:            r.URL,
		Author:         r.Author,
		Enclosures:     enclosures,
		Rev:            uint64(r.Rev),
		Deleted:        r.Deleted,
	}, nil
}

// statePrincipal resolves whose entry_state a read resolves against: the
// requested principal of the same user, else the user's human principal.
func (s *Service) statePrincipal(ctx context.Context, a Actor, requested int64) (int64, error) {
	pool := s.store.Pool()
	if requested == 0 {
		var id int64
		err := pool.QueryRow(ctx, "SELECT id FROM principals WHERE user_id = $1 AND kind = 'human'", a.UserID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrUnauthorized
		}
		if err != nil {
			return 0, fmt.Errorf("resolve human principal: %w", err)
		}
		return id, nil
	}
	if requested < 0 {
		return 0, fmt.Errorf("principal_id: %w", ErrInvalid)
	}
	var ok bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM principals WHERE id = $1 AND user_id = $2)", requested, a.UserID).Scan(&ok); err != nil {
		return 0, fmt.Errorf("resolve principal: %w", err)
	}
	if !ok {
		return 0, ErrForbidden
	}
	return requested, nil
}

func (s *Service) attachStates(ctx context.Context, principal int64, page []Entry) error {
	ids := make([]int64, len(page))
	for i, e := range page {
		ids[i] = e.ID
	}
	states, err := store.LoadStates(ctx, s.store.Pool(), principal, ids)
	if err != nil {
		return err
	}
	for i := range page {
		page[i].State = states[page[i].ID]
	}
	return nil
}

// attachBlurbs reads only current publisher content annotations for this user.
func (s *Service) attachBlurbs(ctx context.Context, user int64, entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	ids := make([]int64, len(entries))
	for i := range entries {
		ids[i] = entries[i].ID
	}
	rows, err := s.store.Pool().Query(ctx, `SELECT DISTINCT ON (e.id) e.id, a.value FROM entries e JOIN annotations a ON a.user_id=$1 AND a.kind='blurb' AND a.entry_ids=ARRAY[e.id] AND a.content_hash=e.content_hash AND a.deleted_at IS NULL JOIN principals p ON p.id=a.principal_id AND p.kind='pipeline' AND p.name='Summaries' WHERE e.id=ANY($2) ORDER BY e.id,a.id DESC`, user, ids)
	if err != nil {
		return fmt.Errorf("list blurbs: %w", err)
	}
	defer rows.Close()
	values := map[int64]string{}
	for rows.Next() {
		var id int64
		var value string
		if err := rows.Scan(&id, &value); err != nil {
			return fmt.Errorf("scan blurb: %w", err)
		}
		values[id] = value
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list blurbs: %w", err)
	}
	for i := range entries {
		if value, ok := values[entries[i].ID]; ok {
			entries[i].Blurb = &value
		}
	}
	return nil
}

// todayDecay reads the user's today-cadence decay window; a missing or
// invalid setting falls back to the default rather than breaking the river.
func (s *Service) todayDecay(ctx context.Context, user int64) (time.Duration, error) {
	var raw *string
	if err := s.store.Pool().QueryRow(ctx, "SELECT settings->>'today_decay_days' FROM users WHERE id = $1", user).Scan(&raw); err != nil {
		return 0, fmt.Errorf("read today_decay_days: %w", err)
	}
	days := defaultTodayDecayDays
	if raw != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(*raw)); err == nil && n >= 1 && n <= maxTodayDecayDays {
			days = n
		}
	}
	return time.Duration(days) * 24 * time.Hour, nil
}

// entryPageQuery builds the filtered page. State-based views express the
// resolved principal's registers as EXISTS/NOT EXISTS probes on entry_state
// instead of a LEFT JOIN: a COALESCE-default join hides the unread fraction
// from the planner's row estimate, so on large accounts it hash-joined every
// entry against every subscription instead of walking the seq index to LIMIT.
// The probes use the entry_state primary key and partial indexes, and the
// estimate now matches, so ORDER BY e.seq LIMIT stays an index scan.
func (s *Service) entryPageQuery(ctx context.Context, a Actor, f EntryFilter, principal int64) (string, []any, error) {
	for _, v := range []int64{f.SubscriptionID, f.FolderID, f.LabelID} {
		if v < 0 {
			return "", nil, fmt.Errorf("negative filter id: %w", ErrInvalid)
		}
	}
	if f.Limit < 0 || f.Limit > maxEntryLimit {
		return "", nil, fmt.Errorf("limit outside 0..%d: %w", maxEntryLimit, ErrInvalid)
	}
	if f.Direction != "" && f.Direction != PageForward && f.Direction != PageBackward {
		return "", nil, fmt.Errorf("direction %q: %w", f.Direction, ErrInvalid)
	}
	if f.Cadence != "" {
		switch string(f.Cadence) {
		case "now", "today", "week":
		default:
			return "", nil, fmt.Errorf("cadence %q: %w", string(f.Cadence), ErrInvalid)
		}
	}
	// An after-bound above bigint cannot match any seq.
	if f.AfterSeq > math.MaxInt64 {
		return "", nil, nil
	}
	args := []any{a.UserID, principal}
	// Named refs for the two fixed params, so clauses deep in the query cannot
	// drift if the args initialization above ever changes order.
	userArg, principalArg := "$1", "$2::bigint"
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	// The two unread forms mirror the old COALESCE-default conditions exactly:
	// a missing state row reads as unseen/none/false. The river also requires
	// shelf 'none' (a Later item is not river), while UnreadOnly and the unread
	// tag only exclude seen or Done.
	riverUnread := `NOT EXISTS (SELECT 1 FROM entry_state st WHERE st.principal_id = ` + principalArg +
		` AND st.entry_id = e.id AND (st.seen = 'seen' OR st.shelf <> 'none'))`
	unreadNotDone := `NOT EXISTS (SELECT 1 FROM entry_state st WHERE st.principal_id = ` + principalArg +
		` AND st.entry_id = e.id AND (st.seen = 'seen' OR st.shelf = 'done'))`
	// Every page resolves a principal, so $2 is always referenced with a type
	// even when the view never probes entry_state; an unreferenced parameter
	// cannot be typed by the driver.
	conds := []string{"e.deleted_at IS NULL", "$2::bigint > 0"}
	switch f.View {
	case "", ViewRiver:
		conds = append(conds,
			riverUnread,
			"NOT s.muted",
			"e.first_seen_at >= s.initial_since",
			// An exported copy no fetch has seen is history, whatever its dates.
			"NOT e.imported",
			"(e.seq > s.initial_through_seq OR e.published_at IS NULL OR e.published_at >= s.initial_since)",
			`NOT EXISTS (SELECT 1 FROM mutes m WHERE m.user_id = $1 AND m.deleted_at IS NULL AND
				((m.kind = 'author' AND lower(m.value) = lower(e.author)) OR
				 (m.kind = 'keyword' AND position(lower(m.value) in lower(e.title)) > 0)))`)
		decay, err := s.todayDecay(ctx, a.UserID)
		if err != nil {
			return "", nil, err
		}
		// Now-cadence items stay until acted on; today and week decay by age
		// from first_seen. A future first_seen sorts before either cutoff.
		// The OR form keeps both cutoffs constant parameters so the planner
		// can use the first_seen_at statistics on each branch.
		conds = append(conds, "(s.cadence = 'now' OR (s.cadence = 'week' AND e.first_seen_at >= "+arg(s.now().UTC().Add(-weekDecay))+"::timestamptz)"+
			" OR (s.cadence = 'today' AND e.first_seen_at >= "+arg(s.now().UTC().Add(-decay))+"::timestamptz))")
		if f.SuppressClusters {
			// Same predicate as store.SuppressedClusterEntries, expressed against
			// the row so a page query returns only visible rows in one pass. The
			// principal is the resolved one ($2), the same principal the
			// cluster_dones join keys on, so actor and principal can differ. The
			// state registers appear as nested probes: a row with seen_rev above
			// the done mark, or read/done at all, lifts the suppression.
			conds = append(conds, `NOT EXISTS (SELECT 1 FROM entry_clusters ec
				JOIN cluster_dones d ON d.user_id = ec.user_id AND d.cluster_id = ec.cluster_id AND d.principal_id = `+principalArg+`
				JOIN clusters c ON c.user_id = ec.user_id AND c.id = ec.cluster_id AND c.deleted_at IS NULL
				WHERE ec.user_id = `+userArg+` AND ec.entry_id = e.id AND ec.deleted_at IS NULL
				AND ec.rev > d.rev
				AND NOT EXISTS (SELECT 1 FROM entry_state st WHERE st.principal_id = `+principalArg+` AND st.entry_id = e.id AND st.seen_rev > d.rev)
				AND NOT EXISTS (SELECT 1 FROM entry_state st WHERE st.principal_id = `+principalArg+` AND st.entry_id = e.id AND (st.seen = 'seen' OR st.shelf = 'done')))`)
		}
	case ViewLater:
		conds = append(conds, `EXISTS (SELECT 1 FROM entry_state st WHERE st.principal_id = `+principalArg+` AND st.entry_id = e.id AND st.shelf = 'later')`)
	case ViewDone:
		conds = append(conds, `EXISTS (SELECT 1 FROM entry_state st WHERE st.principal_id = `+principalArg+` AND st.entry_id = e.id AND st.shelf = 'done')`)
	case ViewKept:
		conds = append(conds, `EXISTS (SELECT 1 FROM entry_state st WHERE st.principal_id = `+principalArg+` AND st.entry_id = e.id AND st.kept)`)
	case ViewAll:
	default:
		return "", nil, fmt.Errorf("view %q: %w", f.View, ErrInvalid)
	}
	if f.UnreadOnly {
		conds = append(conds, unreadNotDone)
	}
	if f.SubscriptionID != 0 {
		conds = append(conds, "s.id = "+arg(f.SubscriptionID))
	}
	if f.FolderID != 0 {
		conds = append(conds, "s.folder_id = "+arg(f.FolderID))
	}
	if f.LabelID != 0 {
		conds = append(conds, "EXISTS (SELECT 1 FROM entry_labels el WHERE el.user_id = $1 "+
			"AND el.entry_id = e.id AND el.label_id = "+arg(f.LabelID)+" AND el.deleted_at IS NULL)")
	}
	if f.Cadence != "" {
		conds = append(conds, "s.cadence = "+arg(string(f.Cadence)))
	}
	for _, t := range f.RequireTags {
		cond, err := entryTagCondition(t, a.UserID, arg)
		if err != nil {
			return "", nil, err
		}
		conds = append(conds, cond)
	}
	for _, t := range f.ExcludeTags {
		cond, err := entryTagCondition(t, a.UserID, arg)
		if err != nil {
			return "", nil, err
		}
		conds = append(conds, "NOT ("+cond+")")
	}
	if f.AfterTime != 0 {
		conds = append(conds, "floor(extract(epoch from coalesce(e.published_at, e.first_seen_at))) > "+arg(f.AfterTime))
	}
	if f.BeforeTime != 0 {
		conds = append(conds, "floor(extract(epoch from coalesce(e.published_at, e.first_seen_at))) < "+arg(f.BeforeTime))
	}
	if f.AfterSeq != 0 {
		conds = append(conds, "e.seq > "+arg(int64(f.AfterSeq)))
	}
	if f.BeforeSeq != 0 && f.BeforeSeq <= math.MaxInt64 {
		conds = append(conds, "e.seq < "+arg(int64(f.BeforeSeq)))
	}
	limit := f.Limit
	if limit == 0 {
		limit = defaultEntryLimit
	}
	order := "ASC"
	if f.Direction == PageBackward {
		order = "DESC"
	}
	sql := `SELECT e.id, s.id, e.feed_id, e.seq, e.first_seen_at, e.published_at, e.updated_at,
		e.title, COALESCE(e.url, ''), e.author, e.enclosures, COALESCE(er.rev, 0), e.deleted_at IS NOT NULL
		FROM entries e
		JOIN subscriptions s ON s.feed_id = e.feed_id AND s.user_id = $1 AND s.deleted_at IS NULL
		LEFT JOIN entry_revisions er ON er.user_id = $1 AND er.entry_id = e.id
		WHERE ` + strings.Join(conds, " AND ") +
		" ORDER BY e.seq " + order + " LIMIT " + arg(int64(limit))
	return sql, args, nil
}

// entryTagCondition renders one tag predicate. State tags are EXISTS probes on
// entry_state for the resolved principal ($2 of the page query): a missing row
// reads as the model's unseen/none/false defaults, so ExcludeTags can negate
// the probes directly. Compound forms are parenthesised: the filter list
// joins conditions with AND, so an unparenthesised OR would bind to only part
// of the conjunction.
func entryTagCondition(t EntryTag, user int64, arg func(any) string) (string, error) {
	const principalArg = "$2::bigint"
	switch t.Kind {
	case TagAll:
		return "true", nil
	case TagRead:
		return "(EXISTS (SELECT 1 FROM entry_state st WHERE st.principal_id = " + principalArg + " AND st.entry_id = e.id AND (st.seen = 'seen' OR st.shelf = 'done')))", nil
	case TagUnread:
		return "(NOT EXISTS (SELECT 1 FROM entry_state st WHERE st.principal_id = " + principalArg + " AND st.entry_id = e.id AND (st.seen = 'seen' OR st.shelf = 'done')))", nil

	case TagKept:
		return "EXISTS (SELECT 1 FROM entry_state st WHERE st.principal_id = " + principalArg + " AND st.entry_id = e.id AND st.kept)", nil
	case TagFeed:
		return "s.feed_id IN (SELECT f2.id FROM feeds f2 WHERE f2.url = " + arg(t.Name) + ")", nil
	case TagLabel:
		name, owner := arg(t.Name), arg(user)
		return "(EXISTS (SELECT 1 FROM folders fo WHERE fo.user_id = " + owner + " AND fo.id = s.folder_id AND fo.deleted_at IS NULL AND fo.name = " + name + ")" +
			" OR EXISTS (SELECT 1 FROM entry_labels el JOIN labels l ON l.id = el.label_id AND l.user_id = el.user_id" +
			" WHERE el.user_id = " + owner + " AND el.entry_id = e.id AND el.deleted_at IS NULL AND l.deleted_at IS NULL AND l.name = " + name + "))", nil
	}
	return "", fmt.Errorf("entry tag kind %q: %w", t.Kind, ErrInvalid)
}

// changeRev allocates one revision for the user's change log ahead of the
// mutation so the resource row and its event carry the same rev.
func changeRev(ctx context.Context, tx pgx.Tx, user int64) (int64, error) {
	alloc, err := store.AllocateCounters(ctx, tx, 0, map[int64]int64{user: 1})
	if err != nil {
		return 0, err
	}
	return alloc.Revs[user].First, nil
}

// emitChange writes one change event at an already allocated revision. The
// payload is a syncmodel.Change field fragment, e.g. {"object": {...}}.
func (s *Service) emitChange(ctx context.Context, tx pgx.Tx, user, rev int64, kind syncmodel.ChangeType, field string, value any) error {
	payload := map[string]any{field: value}
	// Protocol objects accompany richer native projections so model clients
	// merge lifecycle events with the same identities used during bootstrap.
	switch object := value.(type) {
	case Subscription:
		payload["object"] = syncmodel.Object{Kind: syncmodel.SubscriptionObject, ID: syncmodel.ID(object.ID), FolderID: syncmodel.ID(object.FolderID), Name: object.Title, Rev: object.Rev, Deleted: object.Deleted}
	case Folder:
		payload["object"] = syncmodel.Object{Kind: syncmodel.FolderObject, ID: syncmodel.ID(object.ID), ParentID: syncmodel.ID(object.ParentID), Name: object.Name, Rev: object.Rev, Deleted: object.Deleted}
	}
	return insertEvent(ctx, tx, user, rev, string(kind), payload, s.now().UTC())
}

// replayOp registers (principal, opID) inside the locked mutation. A fresh
// registration returns nil; a repeat returns the stored result when the
// method matches, and rejects the op_id when another method claimed it.
func replayOp(ctx context.Context, tx pgx.Tx, principal int64, method, opID string) (json.RawMessage, error) {
	fresh, err := store.InsertOpEnvelope(ctx, tx, principal, opID, method)
	if err != nil {
		return nil, domainError(err)
	}
	if fresh {
		return nil, nil
	}
	env, err := store.LoadOpEnvelope(ctx, tx, principal, opID)
	if err != nil {
		return nil, domainError(err)
	}
	if env.Method != method {
		return nil, fmt.Errorf("op_id already used by %s: %w", env.Method, ErrInvalid)
	}
	return env.Result, nil
}

func validOpID(opID string) bool {
	return opID != "" && len(opID) <= maxOpIDLength
}
