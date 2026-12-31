// Package fetcher schedules and processes feed retrieval through outbound.
package fetcher

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/L-K-M/Earnest/internal/extract"
	"github.com/L-K-M/Earnest/internal/feed"
	"github.com/L-K-M/Earnest/internal/hostname"
	"github.com/L-K-M/Earnest/internal/metrics"
	"github.com/L-K-M/Earnest/internal/outbound"
	"github.com/L-K-M/Earnest/internal/sanitize"
	"github.com/L-K-M/Earnest/internal/service"
)

// Service is the persistence boundary used by the fetcher.
type Service interface {
	ClaimDueFeeds(context.Context, time.Time, int, time.Duration) ([]service.FeedToFetch, error)
	KnownIdentities(context.Context, int64, []string) (map[string]bool, error)
	RecordFetch(context.Context, service.FetchOutcome) (service.IngestSummary, error)
}

// Config controls claim polling, concurrency and outbound limits.
// The service owns per-feed scheduling after each fetch.
type Config struct {
	PollInterval, Lease time.Duration
	Workers, BatchSize  int
	ExtraPorts          []uint16
	Metrics             *metrics.Registry
}

const (
	// maxExtractsPerFetch bounds full-text extraction within one pass. Each
	// attempt is a bounded outbound GET, but a fresh subscription has one per
	// item; without a cap the item loop can outlive the claim lease and a
	// second worker claims the same feed. Skipped items stay unknown to
	// KnownIdentities and are extracted on later passes.
	maxExtractsPerFetch = 12
	// leaseMargin keeps the item loop clear of the claim lease deadline.
	leaseMargin = 30 * time.Second
)

// Fetcher coordinates retrieval and reporting.
type Fetcher struct {
	service Service
	client  *outbound.Client
	config  Config
	kick    chan struct{}
}

// New constructs a fetcher with sensible defaults.
func New(s Service, c *outbound.Client, cfg Config) (*Fetcher, error) {
	if s == nil || c == nil {
		return nil, errors.New("fetcher: service and client are required")
	}
	if cfg.PollInterval == 0 {
		cfg.PollInterval = time.Minute
	}
	if cfg.Lease == 0 {
		cfg.Lease = 10 * time.Minute
	}
	if cfg.Workers == 0 {
		cfg.Workers = 4
	}
	if cfg.BatchSize == 0 {
		cfg.BatchSize = cfg.Workers
	}
	if cfg.PollInterval < 0 || cfg.Lease < 0 || cfg.Workers < 1 || cfg.BatchSize < 1 {
		return nil, errors.New("fetcher: invalid config")
	}
	cfg.ExtraPorts = append([]uint16(nil), cfg.ExtraPorts...)
	return &Fetcher{service: s, client: c, config: cfg, kick: make(chan struct{}, 1)}, nil
}

// Kick wakes the scheduler after a subscription changes.
func (f *Fetcher) Kick() {
	select {
	case f.kick <- struct{}{}:
	default:
	}
}

// Run processes claimed feeds until cancellation or a claim error.
func (f *Fetcher) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if f.config.Metrics != nil {
		defer f.config.Metrics.SetQueueDepth(0)
	}
	errs := make(chan error, 1)
	workerError := func() error {
		select {
		case err := <-errs:
			return err
		default:
			return nil
		}
	}
	jobs := make(chan service.FeedToFetch)
	var wg sync.WaitGroup
	for i := 0; i < f.config.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range jobs {
				if err := f.Fetch(ctx, item); err != nil && ctx.Err() == nil {
					select {
					case errs <- err:
					default:
					}
					cancel()
					return
				}
			}
		}()
	}
	defer func() { close(jobs); wg.Wait() }()
	for {
		feeds, err := f.service.ClaimDueFeeds(ctx, time.Now().UTC(), f.config.BatchSize, f.config.Lease)
		if err != nil {
			if ctx.Err() != nil {
				return workerError()
			}
			return fmt.Errorf("claim feeds: %w", err)
		}
		for i, item := range feeds {
			if f.config.Metrics != nil {
				f.config.Metrics.SetQueueDepth(len(feeds) - i)
			}
			select {
			case jobs <- item:
			case <-ctx.Done():
				return workerError()
			}
		}
		if f.config.Metrics != nil {
			f.config.Metrics.SetQueueDepth(0)
		}
		if len(feeds) == f.config.BatchSize {
			continue
		}
		timer := time.NewTimer(f.config.PollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return workerError()
		case <-f.kick:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// Fetcher-internal classes for failures outbound never produces.
const (
	classParse   outbound.Class = "parse"
	classHTTP4xx outbound.Class = "http_4xx"
)

// persistedErrorClass translates outbound (and fetcher-internal) failure
// classes into the vocabulary the service validates and persists as feed
// health. Scheduling keeps the outbound class; this mapping only crosses the
// service boundary.
func persistedErrorClass(class outbound.Class) string {
	switch class {
	case outbound.DNS:
		return "dns"
	case outbound.Connect:
		return "network"
	case outbound.TLS:
		return "tls"
	case outbound.Timeout:
		return "timeout"
	case outbound.DeniedAddress:
		return "policy"
	case outbound.TooLarge:
		return "size"
	case outbound.HTTPGone:
		return "gone"
	case outbound.HTTP429:
		return "rate_limit"
	case outbound.HTTP403:
		return "challenge"
	case outbound.HTTP5xx, outbound.RedirectLoop, classHTTP4xx:
		return "http"
	case outbound.Decode, classParse:
		return "parse"
	}
	return "parse"
}

// fetchErrorSentence renders a failed fetch as one sentence a non-programmer
// can act on. The machine-readable error_class is stored separately; this text
// is what the feed health page and the API show as error_message, and what the
// native clients display, so it says what happened and what to do rather than
// quoting a Go error. It never contains credentials or the feed URL's query.
func fetchErrorSentence(class string, httpStatus int) string {
	switch class {
	case "dns":
		return "The feed's address cannot be found (DNS lookup failed). Check the feed URL for typos."
	case "network":
		return "The site cannot be reached. Check the address, or the site is down right now."
	case "tls":
		return "The site's security certificate could not be verified, so Earnest will not connect. The certificate may have expired or be for another site."
	case "timeout":
		return "The site takes too long to answer. Earnest keeps retrying on its own."
	case "policy":
		return "Earnest refused the address for safety: it points at a private network, or it would send a password or token over plain HTTP."
	case "size":
		return "The feed response is too large to process."
	case "gone":
		return fmt.Sprintf("The feed address answers HTTP %d: the feed has moved or been removed for good. Find its new address and update the subscription.", httpStatus)
	case "rate_limit":
		return "The site is limiting how often Earnest may fetch. Earnest waits as asked and retries on its own."
	case "challenge":
		return "The site blocked the request (HTTP 403), usually a bot check. The feed may need credentials, or the site may not allow fetchers."
	case "http":
		if httpStatus == http.StatusUnauthorized {
			return "The feed needs a sign-in (HTTP 401). Add or check the feed's credentials to sign in."
		}
		if httpStatus >= 500 {
			return fmt.Sprintf("The site's server failed (HTTP %d). Earnest keeps retrying.", httpStatus)
		}
		if httpStatus > 0 {
			return fmt.Sprintf("The site answered HTTP %d for the feed address. Check that the URL points at the feed, not a page.", httpStatus)
		}
		return "The feed redirects in a loop, so the fetch was stopped."
	case "parse":
		return "The address answered, but not with a readable feed. It may point at a web page instead of the feed; look for a \"feed\" or \"RSS\" link on the site."
	default:
		return "The feed could not be fetched."
	}
}

var (
	logURLRE       = regexp.MustCompile(`(?i)\b(?:https?|ftp)://[^\s"'<>]+`)
	logDialRE      = regexp.MustCompile(`(?i)\b(dial (?:tcp|udp)[46]?)\s+\S+`)
	logLookupRE    = regexp.MustCompile(`(?i)\blookup\s+\S+`)
	logIPv4RE      = regexp.MustCompile(`\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b`)
	logBracketV6RE = regexp.MustCompile(`\[[0-9a-fA-F:]+\]`)
	logHostRE      = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}\b`)
	logLocalhostRE = regexp.MustCompile(`(?i)\blocalhost(?::[0-9]+)?\b`)
)

func logFeedFetchFailure(item service.FeedToFetch, target string, result *outbound.Result, out service.FetchOutcome, err error) {
	urls := []string{item.URL, target}
	if result != nil && result.FinalURL != nil {
		urls = append(urls, result.FinalURL.String())
	}
	cause := err.Error()
	if fetchLogSensitive(item, urls) {
		cause = redactFetchCause(cause, item, urls)
	}
	slog.Warn("feed fetch failed", "feed_id", out.FeedID, "class", out.ErrorClass, "status", out.HTTPStatus, "error", cause)
}

func fetchLogSensitive(item service.FeedToFetch, urls []string) bool {
	if item.Private || item.Credentials != nil {
		return true
	}
	for _, raw := range urls {
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			return true
		}
		if u.User != nil || outbound.HasQuerySecret(u) {
			return true
		}
	}
	return false
}

func redactFetchCause(cause string, item service.FeedToFetch, urls []string) string {
	secrets := make([]string, 0, 8)
	addSecret := func(s string) {
		if len(s) >= 2 {
			secrets = append(secrets, s)
		}
	}
	if c := item.Credentials; c != nil {
		addSecret(c.Username)
		addSecret(c.Password)
		for _, value := range c.Headers {
			addSecret(value)
			for _, part := range strings.Fields(value) {
				addSecret(part)
			}
		}
	}
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		if u.User != nil {
			addSecret(u.User.Username())
			if password, ok := u.User.Password(); ok {
				addSecret(password)
			}
		}
		for _, pair := range strings.FieldsFunc(u.RawQuery, func(r rune) bool { return r == '&' || r == ';' }) {
			_, value, _ := strings.Cut(pair, "=")
			if value == "" {
				continue
			}
			addSecret(value)
			if decoded, err := url.QueryUnescape(value); err == nil {
				addSecret(decoded)
			}
		}
	}
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	for _, secret := range secrets {
		cause = strings.ReplaceAll(cause, secret, "[secret]")
	}
	cause = logURLRE.ReplaceAllString(cause, "[url]")
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		for _, token := range []string{u.Host, u.Hostname(), u.EscapedPath(), u.Path} {
			if token == "" || token == "/" {
				continue
			}
			re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(token))
			cause = re.ReplaceAllString(cause, "[address]")
		}
	}
	cause = logDialRE.ReplaceAllString(cause, "$1 [address]")
	cause = logLookupRE.ReplaceAllString(cause, "lookup [address]")
	cause = logIPv4RE.ReplaceAllString(cause, "[address]")
	cause = logBracketV6RE.ReplaceAllString(cause, "[address]")
	cause = logHostRE.ReplaceAllString(cause, "[address]")
	cause = logLocalhostRE.ReplaceAllString(cause, "[address]")
	return cause
}

func credentials(c *service.FeedCredentials) outbound.Credentials {
	var result outbound.Credentials
	if c != nil {
		result.Username = c.Username
		result.Password = c.Password
		result.Headers = make(http.Header)
		for k, v := range c.Headers {
			result.Headers.Set(k, v)
		}
	}
	return result
}

// Fetch retrieves one claimed feed and records its outcome.
func (f *Fetcher) Fetch(ctx context.Context, item service.FeedToFetch) error {
	now := time.Now().UTC()
	out := service.FetchOutcome{FeedID: item.FeedID, AttemptedAt: now, Status: service.FetchFailed}
	target := item.FetchURL
	if target == "" {
		target = item.URL
	}
	// Credentials belong to the feed's own origin: a recorded permanent
	// redirect must not send them to another host (mirrors Probe scoping).
	var scoped *service.FeedCredentials
	if sameOrigin(item.URL, target) {
		scoped = item.Credentials
	}
	result, err := f.client.Get(ctx, target, outbound.Policy{Purpose: outbound.Feed, Credentials: credentials(scoped), ETag: item.ETag, LastModified: item.LastModified, ExtraPorts: f.config.ExtraPorts})
	var parsed *feed.Feed
	if result != nil {
		resp := result.Response
		defer resp.Body.Close()
		out.HTTPStatus = resp.StatusCode
		if result.PermanentRedirect {
			// Fragments are not sent in HTTP requests and cannot be stored
			// as feed URLs. Keep both normal and failure outcomes valid.
			redirect := *result.FinalURL
			redirect.Fragment, redirect.RawFragment = "", ""
			out.PermanentRedirectURL = redirect.String()
		}
		out.ETag = resp.Header.Get("ETag")
		out.LastModified = resp.Header.Get("Last-Modified")
		if resp.StatusCode == http.StatusNotModified {
			if out.ETag == "" {
				out.ETag = item.ETag
			}
			if out.LastModified == "" {
				out.LastModified = item.LastModified
			}
		}
		if err == nil && resp.StatusCode == http.StatusNotModified {
			out.Status = service.FetchNotModified
		} else if err == nil && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
			err = fmt.Errorf("HTTP status %d", resp.StatusCode)
		} else if err == nil {
			var data []byte
			data, err = io.ReadAll(resp.Body)
			if err == nil {
				parsed, err = feed.Parse(data, feed.ParseOptions{BaseURL: result.FinalURL.String(), Charset: resp.Header.Get("Content-Type")})
				if err != nil {
					err = fmt.Errorf("parse feed: %w", err)
				}
			}
			if err == nil {
				out.Feed = metadata(parsed)
				out.Items, err = f.items(ctx, item, parsed.Items)
				if err == nil {
					out.Status = service.FetchOK
				}
			}
		}
	}
	var class outbound.Class
	if err != nil {
		class = outbound.ErrorClass(err)
		if class == "" {
			if out.HTTPStatus >= 400 && out.HTTPStatus < 500 {
				class = classHTTP4xx
			} else {
				class = classParse
			}
		}
		out.ErrorClass = persistedErrorClass(class)
		out.ErrorMessage = fetchErrorSentence(out.ErrorClass, out.HTTPStatus)
		out.Items = nil
		var oe *outbound.Error
		if errors.As(err, &oe) && (out.HTTPStatus == 429 || out.HTTPStatus == 503) {
			out.RetryAfter = oe.RetryAfter
		}
		logFeedFetchFailure(item, target, result, out, err)
	}
	if result != nil {
		out.CacheMaxAge, _ = outbound.ParseMaxAge(result.Response.Header.Get("Cache-Control"))
	}
	summary, recordErr := f.service.RecordFetch(ctx, out)
	if recordErr != nil && out.Status != service.FetchFailed && errors.Is(recordErr, service.ErrInvalid) {
		// The service refused what this feed served. That is one feed's
		// problem, not the server's: record it as a parse failure, so feed
		// health shows it and the schedule moves on, and keep fetching the
		// other feeds. The cache validators are dropped so the next fetch
		// reads the whole document again.
		slog.Warn("feed data rejected", "feed_id", out.FeedID, "error", recordErr)
		failed := service.FetchOutcome{
			FeedID: out.FeedID, AttemptedAt: out.AttemptedAt, Status: service.FetchFailed, HTTPStatus: out.HTTPStatus,
			ErrorClass: persistedErrorClass(classParse), ErrorMessage: "the feed's items were rejected: " + recordErr.Error(),
			PermanentRedirectURL: out.PermanentRedirectURL,
		}
		out = failed
		summary, recordErr = f.service.RecordFetch(ctx, failed)
	}
	if f.config.Metrics != nil {
		class := string(out.Status)
		if out.ErrorClass != "" {
			class = out.ErrorClass
		}
		f.config.Metrics.ObserveFetch(class, time.Since(now).Seconds())
		if recordErr == nil {
			f.config.Metrics.AddItems(summary.Created + summary.Updated)
		}
	}
	if recordErr != nil {
		return fmt.Errorf("record fetch: %w", recordErr)
	}
	return nil
}

func metadata(p *feed.Feed) *service.FeedMeta {
	return &service.FeedMeta{Title: p.Title, SiteURL: p.SiteURL, IconURL: p.IconURL, Language: p.Language}
}

// itemBase returns the item link as a base URL for resolving relative content
// URLs. Item links are publisher-controlled and can carry active schemes
// (javascript:, data:), so only absolute http(s) links qualify; everything
// else yields nil and relative content URLs are dropped.
func itemBase(raw string) *url.URL {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}
	return u
}

func (f *Fetcher) items(ctx context.Context, claim service.FeedToFetch, list []feed.Item) ([]service.IngestItem, error) {
	known := map[string]bool{}
	if claim.Extract == service.ExtractAlways && len(list) > 0 {
		hashes := make([]string, len(list))
		for i, it := range list {
			hashes[i] = feed.IdentityHash(it)
		}
		var err error
		known, err = f.service.KnownIdentities(ctx, claim.FeedID, hashes)
		if err != nil {
			return nil, fmt.Errorf("known identities: %w", err)
		}
	}
	result := make([]service.IngestItem, 0, len(list))
	// Extraction work stops at the smaller of a count budget and the claim
	// lease deadline, so one pass can never run past its lease.
	extractDeadline := time.Time{}
	if !claim.LeaseUntil.IsZero() {
		extractDeadline = claim.LeaseUntil.Add(-leaseMargin)
	}
	var jobs []extractJob
	// Publishers repeat items, and distinct items can share an identity. The
	// service accepts each identity once per fetch, so the first wins.
	seen := make(map[string]bool, len(list))
	for _, it := range list {
		identity := feed.IdentityHash(it)
		if seen[identity] {
			continue
		}
		seen[identity] = true
		base := itemBase(it.URL)
		link := ""
		if base != nil {
			// Only absolute http(s) links reach a client that renders them as
			// anchors; a stored active-scheme link is a stored attack.
			link = strings.TrimSpace(it.URL)
		} else if ref, err := url.Parse(strings.TrimSpace(it.URL)); err == nil && ref.Scheme == "" && (ref.Host != "" || ref.Path != "") {
			// Relative item links are valid RSS/Atom. The parser resolves them
			// against the feed base, but a feed with a broken base URI can still
			// hand one over; resolve it against the fetch URL so the item keeps
			// a usable link. Active-scheme values have a scheme and stay dropped;
			// a blank, fragment-only or query-only reference names no resource
			// and would otherwise resolve to the feed URL itself.
			// Resolve against the URL actually fetched: after a permanent
			// redirect that is FetchURL, not the canonical feed URL.
			fetched := claim.FetchURL
			if fetched == "" {
				fetched = claim.URL
			}
			if feedBase := itemBase(fetched); feedBase != nil {
				base = itemBase(feedBase.ResolveReference(ref).String())
				if base != nil {
					link = base.String()
				}
			}
		}
		content := it.ContentHTML
		if content == "" {
			content = it.SummaryHTML
		}
		doc, err := sanitize.Sanitize(base, content)
		if err != nil {
			// One unsalvageable item must not silence the whole feed: keep the
			// item without a body rather than failing the fetch. ErrUnstable
			// callers must store nothing instead of the raw input.
			doc = sanitize.Document{Version: sanitize.Version}
		}
		source := service.ContentFromFeed
		if it.ContentHTML == "" {
			source = service.ContentFromFeedExcerpt
		}
		if claim.Extract == service.ExtractAlways && base != nil && !known[identity] &&
			len(jobs) < maxExtractsPerFetch && (extractDeadline.IsZero() || time.Now().Before(extractDeadline)) {
			// The index is the item's place in result, which skipped
			// repeats, not in list.
			jobs = append(jobs, extractJob{index: len(result), link: link})
		}
		entry := service.IngestItem{IdentityHash: identity, LegacyIdentityHash: feed.LegacyIdentityHash(it), GUID: it.GUID, URL: link, Title: it.Title, Author: it.Author, PublishedAt: it.Published, UpdatedAt: it.Updated, PublicationFromUpdate: it.PublicationFromUpdate, ContentHash: feed.ContentHash(it), Language: it.Language, ContentHTML: doc.HTML, ContentText: sanitize.Text(doc.HTML), SanitizerVersion: int(doc.Version), ContentSource: source, Image: it.Image}
		for _, enc := range it.Enclosures {
			entry.Enclosures = append(entry.Enclosures, service.Enclosure{URL: enc.URL, Type: enc.Type, Length: enc.Length})
		}
		result = append(result, entry)
	}
	// Results land back on items by index, so overlapping fetches cannot
	// reorder the list.
	for i, extracted := range f.extractItems(ctx, jobs, extractDeadline) {
		result[i].ContentHTML = extracted.document.HTML
		result[i].ContentText = sanitize.Text(extracted.document.HTML)
		result[i].SanitizerVersion = int(extracted.document.Version)
		result[i].ContentSource = extracted.source
	}
	orderIngestBatch(result)
	return result, nil
}

// batchOrderTime returns the publisher timestamp that orders one item within
// a fetched batch, and whether the source supplied one. Publication wins over
// update so a corrected article keeps its first-publication place, and Atom
// entries that only carry <updated> still sort by a usable date. The bool is
// false when neither is usable.
func batchOrderTime(published, updated *time.Time) (time.Time, bool) {
	if published != nil {
		return *published, true
	}
	if updated != nil {
		return *updated, true
	}
	return time.Time{}, false
}

// orderIngestBatch sorts a fetched batch oldest to newest so RecordFetch
// reserves seq in that order and a newest-first reader (ORDER BY seq DESC)
// shows the newest article first. Feeds normally list items newest first, so
// preserving document order runs the batch's seq backwards. Equal or missing
// publisher dates fall back to the feed's document order: a stable sort
// breaks ties by position, and an undated item is not a year-one publication,
// so it follows dated items instead of preceding them.
func orderIngestBatch(items []service.IngestItem) {
	sort.SliceStable(items, func(i, j int) bool {
		ti, oki := batchOrderTime(items[i].PublishedAt, items[i].UpdatedAt)
		tj, okj := batchOrderTime(items[j].PublishedAt, items[j].UpdatedAt)
		if !oki || !okj {
			// Undated items sort after dated ones and keep document order.
			return oki && !okj
		}
		return ti.Before(tj)
	})
}

// extractWorkers bounds concurrent full-text extraction. The outbound client
// still spaces requests per host, so this mainly overlaps different hosts and
// hides readability CPU time instead of serialising the whole item list.
const extractWorkers = 4

// extractJob is one full-text extraction selected in items(): the item index
// the result applies to and the resolved http(s) link to fetch.
type extractJob struct {
	index int
	link  string
}

type extractionResult struct {
	document sanitize.Document
	source   service.ContentSource
}

// extractItems runs the selected jobs through a pool of extractWorkers. A
// worker starts no new fetch once ctx is done or the lease deadline has
// passed; an in-flight GET still ends with ctx. Failures leave no result, so
// the item keeps its feed body: an extraction error is not a feed error.
func (f *Fetcher) extractItems(ctx context.Context, jobs []extractJob, deadline time.Time) map[int]extractionResult {
	if len(jobs) == 0 {
		return nil
	}
	results := make(map[int]extractionResult, len(jobs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	// Buffered so the producer never blocks if every worker stops early on a
	// cancelled context or an expired lease.
	jobsCh := make(chan extractJob, len(jobs))
	workers := min(extractWorkers, len(jobs))
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobsCh {
				if ctx.Err() != nil || (!deadline.IsZero() && !time.Now().Before(deadline)) {
					return
				}
				r, e := f.client.Get(ctx, j.link, outbound.Policy{Purpose: outbound.Extract, ExtraPorts: f.config.ExtraPorts})
				if e != nil || r == nil {
					if r != nil {
						r.Response.Body.Close()
					}
					continue
				}
				body, readErr := io.ReadAll(r.Response.Body)
				r.Response.Body.Close()
				if readErr != nil || r.Response.StatusCode < 200 || r.Response.StatusCode >= 300 {
					continue
				}
				extracted, extractErr := extract.Extract(r.FinalURL, body)
				if extractErr != nil || extracted.Status != extract.StatusOK {
					continue
				}
				mu.Lock()
				results[j.index] = extractionResult{document: extracted.Document, source: service.ContentFromExtracted}
				mu.Unlock()
			}
		}()
	}
	for _, j := range jobs {
		jobsCh <- j
	}
	close(jobsCh)
	wg.Wait()
	return results
}

// ProbeError classifies a discovery failure using the fetch error vocabulary.
type ProbeError struct {
	class string
	Err   error
}

func (e *ProbeError) Class() string { return e.class }
func (e *ProbeError) Error() string { return e.class + ": " + e.Err.Error() }
func (e *ProbeError) Unwrap() error { return e.Err }

// parseOrigin returns the scheme://host:port of an absolute URL, folding
// only ASCII case in the host.
// Default ports are made explicit so https://host and https://host:443 are
// one origin; relative or malformed URLs report ok=false and compare unequal
// to anything, so scoping fails closed.
func parseOrigin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	return strings.ToLower(u.Scheme) + "://" + hostname.Lower(u.Hostname()) + ":" + port, true
}

func sameOrigin(a, b string) bool {
	left, ok := parseOrigin(a)
	if !ok {
		return false
	}
	right, ok := parseOrigin(b)
	return ok && left == right
}

// looksLikeHTMLPage reports whether data is an HTML or XHTML page even when
// it is served as text/xml or application/xml: skip a BOM, whitespace, a
// leading XML declaration and a doctype, then look for an <html> root. An
// XHTML page mis-served as text/xml otherwise looks like a broken feed and
// its declared <link> feeds are never discovered.
func looksLikeHTMLPage(data []byte) bool {
	s := bytes.TrimLeft(data, " \t\r\n")
	s = bytes.TrimPrefix(s, []byte{0xEF, 0xBB, 0xBF})
	for {
		s = bytes.TrimLeft(s, " \t\r\n")
		// Inspect only the bounded prefix. Each declaration consumes input once.
		hasPrefix := func(prefix string) bool {
			return len(s) >= len(prefix) && bytes.EqualFold(s[:len(prefix)], []byte(prefix))
		}
		switch {
		case hasPrefix("<?xml"):
			i := bytes.Index(s, []byte("?>"))
			if i < 0 {
				return false
			}
			s = s[i+2:]
		case hasPrefix("<!doctype"):
			i := bytes.IndexByte(s, '>')
			if i < 0 {
				return false
			}
			s = s[i+1:]
		default:
			return hasPrefix("<html")
		}
	}
}

// Probe discovers a feed and returns its parsed, sanitised contents.
func (f *Fetcher) Probe(ctx context.Context, rawURL string, creds *service.FeedCredentials) (string, service.FeedMeta, []service.IngestItem, error) {
	urls := []string{rawURL}
	seen := map[string]bool{}
	var last error
	for len(urls) > 0 && len(seen) < 32 {
		target := urls[0]
		urls = urls[1:]
		if seen[target] {
			continue
		}
		seen[target] = true
		var scoped *service.FeedCredentials
		if sameOrigin(rawURL, target) {
			scoped = creds
		}
		r, err := f.client.Get(ctx, target, outbound.Policy{Purpose: outbound.Discovery, Credentials: credentials(scoped), ExtraPorts: f.config.ExtraPorts})
		if err != nil {
			if r != nil {
				r.Response.Body.Close()
			}
			last = err
			continue
		}
		data, err := io.ReadAll(r.Response.Body)
		r.Response.Body.Close()
		if err != nil {
			last = err
			continue
		}
		if r.Response.StatusCode < 200 || r.Response.StatusCode >= 300 {
			last = fmt.Errorf("HTTP status %d", r.Response.StatusCode)
			continue
		}
		parsed, err := feed.Parse(data, feed.ParseOptions{BaseURL: r.FinalURL.String(), Charset: r.Response.Header.Get("Content-Type")})
		if err == nil {
			items, e := f.items(ctx, service.FeedToFetch{}, parsed.Items)
			if e != nil {
				return "", service.FeedMeta{}, nil, &ProbeError{class: "parse", Err: e}
			}
			return r.FinalURL.String(), *metadata(parsed), items, nil
		}
		last = err
		if strings.Contains(strings.ToLower(r.Response.Header.Get("Content-Type")), "html") || looksLikeHTMLPage(data) {
			candidates, e := feed.Discover(data, r.FinalURL.String())
			if e == nil {
				for _, c := range candidates {
					if !seen[c.URL] {
						urls = append(urls, c.URL)
					}
				}
			}
		}
	}
	if last == nil {
		last = errors.New("no feed found")
	}
	class := persistedErrorClass(outbound.ErrorClass(last))
	return "", service.FeedMeta{}, nil, &ProbeError{class: class, Err: last}
}
