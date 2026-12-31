package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/L-K-M/Earnest/internal/store"
	"github.com/jackc/pgx/v5"
)

// Rule is a human-authored deterministic rule.
type Rule struct {
	ID            int64         `json:"id"`
	Name          string        `json:"name"`
	Predicate     RulePredicate `json:"predicate"`
	Actions       []RuleAction  `json:"actions"`
	Enabled       bool          `json:"enabled"`
	LastMatchAt   *time.Time    `json:"last_match_at,omitempty"`
	MatchCount    int64         `json:"match_count"`
	DisableReason string        `json:"disable_reason,omitempty"`
}

// NotificationSender delivers a rule notification within its configured budget.
type NotificationSender interface {
	SendRuleNotification(context.Context, int64, int64, int64, string, int) error
}

// WebhookEmitter emits an entry.matched event to a registered webhook.
type WebhookEmitter interface {
	EmitEntryMatched(context.Context, int64, int64, int64, int64) error
}

func (s *Service) ruleHuman(ctx context.Context, a Actor) error {
	if a.Kind != PrincipalHuman {
		return ErrForbidden
	}
	return s.checkActor(ctx, a, ScopeFeedsWrite)
}

// CreateRule validates and saves a human-authored rule.
func (s *Service) CreateRule(ctx context.Context, a Actor, rule Rule, opID string) (Rule, error) {
	if err := s.ruleHuman(ctx, a); err != nil {
		return Rule{}, err
	}
	if !validOpID(opID) {
		return Rule{}, ErrInvalid
	}
	var out Rule
	err := s.store.WithTx(ctx, func(tx pgx.Tx) error {
		if err := store.LockCore(ctx, tx); err != nil {
			return err
		}
		replay, err := replayOp(ctx, tx, a.PrincipalID, "CreateRule", opID)
		if err != nil {
			return err
		}
		if replay != nil {
			return json.Unmarshal(replay, &out)
		}
		if !validName(rule.Name) {
			return fmt.Errorf("rule name: %w", ErrInvalid)
		}
		if err := ValidateRule(rule.Predicate, rule.Actions); err != nil {
			return err
		}
		if err := checkRuleReferences(ctx, tx, a.UserID, rule.Predicate, rule.Actions); err != nil {
			return err
		}
		predicate, err := json.Marshal(rule.Predicate)
		if err != nil {
			return fmt.Errorf("encode predicate: %w", err)
		}
		actions, err := json.Marshal(struct {
			Actions []RuleAction `json:"actions"`
		}{rule.Actions})
		if err != nil {
			return fmt.Errorf("encode actions: %w", err)
		}
		out = rule
		if err := tx.QueryRow(ctx, `INSERT INTO rules(user_id,source,ast,action,enabled,created_by) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, a.UserID, rule.Name, predicate, actions, rule.Enabled, a.PrincipalID).Scan(&out.ID); err != nil {
			return fmt.Errorf("create rule: %w", domainError(err))
		}
		out.LastMatchAt = nil
		out.MatchCount = 0
		return store.FinishOp(ctx, tx, a.PrincipalID, opID, out)
	})
	if err != nil {
		return Rule{}, err
	}
	return out, nil
}

func (s *Service) checkRuleReferences(ctx context.Context, user int64, p RulePredicate, actions []RuleAction) error {
	return checkRuleReferences(ctx, s.store.Pool(), user, p, actions)
}

func checkRuleReferences(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, user int64, p RulePredicate, actions []RuleAction) error {
	var walk func(RulePredicate) error
	walk = func(p RulePredicate) error {
		for _, id := range p.IDs {
			var ok bool
			var q string
			switch p.Type {
			case RuleFeedIn:
				q = `SELECT EXISTS(SELECT 1 FROM subscriptions WHERE user_id=$1 AND feed_id=$2 AND deleted_at IS NULL)`
			case RuleFolderIn:
				q = `SELECT EXISTS(SELECT 1 FROM folders WHERE user_id=$1 AND id=$2 AND deleted_at IS NULL)`
			default:
				continue
			}
			if err := db.QueryRow(ctx, q, user, id).Scan(&ok); err != nil {
				return fmt.Errorf("check rule reference: %w", err)
			}
			if !ok {
				return fmt.Errorf("rule reference: %w", ErrInvalid)
			}
		}
		for _, child := range p.Children {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(p); err != nil {
		return err
	}
	for _, action := range actions {
		var q string
		var id int64
		switch action.Type {
		case RuleAddLabel:
			q = `SELECT EXISTS(SELECT 1 FROM labels WHERE user_id=$1 AND id=$2 AND deleted_at IS NULL)`
			id = action.LabelID
		case RuleWebhook:
			q = `SELECT EXISTS(SELECT 1 FROM webhooks WHERE user_id=$1 AND id=$2)`
			id = action.WebhookID
		default:
			continue
		}
		var ok bool
		if err := db.QueryRow(ctx, q, user, id).Scan(&ok); err != nil {
			return fmt.Errorf("check rule action: %w", err)
		}
		if !ok {
			return fmt.Errorf("rule action reference: %w", ErrInvalid)
		}
	}
	return nil
}

type ruleEntry struct {
	ID, FeedID, FolderID int64
	Title, Body, Author  string
	FirstSeen            time.Time
	ClassifierLabels     []string
	SemanticMatches      map[string]bool
	ContentHash          []byte
}

func matchesRule(p RulePredicate, e ruleEntry) bool {
	switch p.Type {
	case RuleFeedIn:
		return slices.Contains(p.IDs, e.FeedID)
	case RuleFolderIn:
		return slices.Contains(p.IDs, e.FolderID)
	case RuleKeyword:
		for _, term := range p.Terms {
			if strings.Contains(strings.ToLower(e.Title), strings.ToLower(term)) || strings.Contains(strings.ToLower(e.Body), strings.ToLower(term)) {
				return true
			}
		}
		return false
	case RuleAuthor:
		return strings.EqualFold(e.Author, p.Value)
	case RuleClassifierIn:
		return classifierMatches(p.Terms, e.ClassifierLabels)
	case RuleSemantic:
		return e.SemanticMatches[p.Value]
	case RuleAnd:
		for _, c := range p.Children {
			if !matchesRule(c, e) {
				return false
			}
		}
		return true
	case RuleOr:
		for _, c := range p.Children {
			if matchesRule(c, e) {
				return true
			}
		}
		return false
	case RuleNot:
		return !matchesRule(p.Children[0], e)
	}
	return false
}

// Release each page's connection before invoking callbacks. Applying a rule
// can take another connection, and model calls may wait on external services.
func (s *Service) eachRuleEntry(ctx context.Context, user int64, since time.Time, ids []int64, fn func(ruleEntry) error) error {
	const pageSize = 32
	var before *int64
	for {
		rows, err := s.store.Pool().Query(ctx, `SELECT e.seq,e.id,e.feed_id,coalesce(s.folder_id,0),e.title,e.author,e.first_seen_at,coalesce(c.text,''),e.content_hash
 FROM entries e JOIN subscriptions s ON s.feed_id=e.feed_id AND s.user_id=$1 AND s.deleted_at IS NULL
 LEFT JOIN LATERAL (SELECT text FROM contents WHERE entry_id=e.id AND content_hash=e.content_hash ORDER BY (source='extracted') DESC,sanitizer_version DESC LIMIT 1) c ON true
 WHERE e.deleted_at IS NULL AND e.first_seen_at >= $2 AND ($3::bigint[] IS NULL OR e.id=ANY($3))
 AND ($4::bigint IS NULL OR e.seq < $4) ORDER BY e.seq DESC LIMIT $5`, user, since, ids, before, pageSize)
		if err != nil {
			return fmt.Errorf("load rule entries: %w", err)
		}
		var last int64
		page, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ruleEntry, error) {
			var e ruleEntry
			err := row.Scan(&last, &e.ID, &e.FeedID, &e.FolderID, &e.Title, &e.Author, &e.FirstSeen, &e.Body, &e.ContentHash)
			return e, err
		})
		if err != nil {
			return fmt.Errorf("read rule entries: %w", err)
		}
		for _, e := range page {
			if err := fn(e); err != nil {
				return err
			}
		}
		if len(page) < pageSize {
			return nil
		}
		before = &last
	}
}

func (s *Service) ruleEntries(ctx context.Context, user int64, since time.Time, ids []int64) ([]ruleEntry, error) {
	result := []ruleEntry{}
	err := s.eachRuleEntry(ctx, user, since, ids, func(e ruleEntry) error {
		result = append(result, e)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// DryRunRule returns a bounded sample of matching entry IDs and the total
// number of matches in the past seven days. The sample is capped so a broad
// rule cannot produce a multi-megabyte response or a frozen renderer; the total
// lets the caller say how much was omitted. An exact total scans the whole
// window, so cost scales with window size rather than with maxDryRunMatches.
func (s *Service) DryRunRule(ctx context.Context, a Actor, p RulePredicate, actions []RuleAction) ([]int64, int, error) {
	if err := s.ruleHuman(ctx, a); err != nil {
		return nil, 0, err
	}
	if err := ValidateRule(p, actions); err != nil {
		return nil, 0, err
	}
	if err := s.checkRuleReferences(ctx, a.UserID, p, actions); err != nil {
		return nil, 0, err
	}
	ids := []int64{}
	total := 0
	err := s.eachRuleEntry(ctx, a.UserID, s.now().UTC().Add(-7*24*time.Hour), nil, func(e ruleEntry) error {
		var ready bool
		var err error
		e, ready, err = s.prepareModelPredicates(ctx, a.UserID, p, e)
		if err != nil {
			if pipelineWaiting(err) {
				return nil
			}
			return err
		}
		if !ready {
			return nil
		}
		if matchesRule(p, e) {
			total++
			if len(ids) < maxDryRunMatches {
				ids = append(ids, e.ID)
			}
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return ids, total, nil
}

// Rules lists the user's rules in creation order.
func (s *Service) Rules(ctx context.Context, a Actor) ([]Rule, error) {
	if err := s.ruleHuman(ctx, a); err != nil {
		return nil, err
	}
	rows, err := s.store.Pool().Query(ctx, `SELECT id,source,ast,action,enabled,last_match_at,match_count FROM rules WHERE user_id=$1 ORDER BY id`, a.UserID)
	if err != nil {
		return nil, fmt.Errorf("list rules: %w", err)
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		var rule Rule
		var predicate, actions []byte
		if err := rows.Scan(&rule.ID, &rule.Name, &predicate, &actions, &rule.Enabled, &rule.LastMatchAt, &rule.MatchCount); err != nil {
			return nil, fmt.Errorf("scan rule: %w", err)
		}
		if err := json.Unmarshal(predicate, &rule.Predicate); err != nil {
			return nil, fmt.Errorf("decode predicate: %w", err)
		}
		var wrapper struct {
			Actions       []RuleAction `json:"actions"`
			DisableReason string       `json:"disable_reason"`
		}
		if err := json.Unmarshal(actions, &wrapper); err != nil {
			return nil, fmt.Errorf("decode actions: %w", err)
		}
		rule.Actions = wrapper.Actions
		rule.DisableReason = wrapper.DisableReason
		out = append(out, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list rules: %w", err)
	}
	return out, nil
}

// UpdateRule replaces a rule's name, predicate, actions and enabled flag.
func (s *Service) UpdateRule(ctx context.Context, a Actor, rule Rule) error {
	if err := s.ruleHuman(ctx, a); err != nil {
		return err
	}
	if rule.ID <= 0 || !validName(rule.Name) {
		return ErrInvalid
	}
	if err := ValidateRule(rule.Predicate, rule.Actions); err != nil {
		return err
	}
	if err := s.checkRuleReferences(ctx, a.UserID, rule.Predicate, rule.Actions); err != nil {
		return err
	}
	var watch bool
	if err := s.store.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM watch_rules w JOIN rules r ON r.id=w.rule_id WHERE r.user_id=$1 AND r.id=$2)`, a.UserID, rule.ID).Scan(&watch); err != nil {
		return err
	}
	if watch {
		if err := validateWatch(rule); err != nil {
			return err
		}
	}
	predicate, err := json.Marshal(rule.Predicate)
	if err != nil {
		return fmt.Errorf("encode predicate: %w", err)
	}
	actions, err := json.Marshal(struct {
		Actions []RuleAction `json:"actions"`
	}{rule.Actions})
	if err != nil {
		return fmt.Errorf("encode actions: %w", err)
	}
	tag, err := s.store.Pool().Exec(ctx, `UPDATE rules SET source=$3,ast=$4,action=$5,enabled=$6 WHERE user_id=$1 AND id=$2`, a.UserID, rule.ID, rule.Name, predicate, actions, rule.Enabled)
	if err != nil {
		return fmt.Errorf("update rule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetRuleEnabled enables or disables a rule.
func (s *Service) SetRuleEnabled(ctx context.Context, a Actor, id int64, enabled bool) error {
	if err := s.ruleHuman(ctx, a); err != nil {
		return err
	}
	if id <= 0 {
		return ErrInvalid
	}
	tag, err := s.store.Pool().Exec(ctx, `UPDATE rules SET enabled=$3, action=CASE WHEN $3 THEN action - 'disable_reason' ELSE action END WHERE user_id=$1 AND id=$2`, a.UserID, id, enabled)
	if err != nil {
		return fmt.Errorf("set rule enabled: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteRule removes a rule.
func (s *Service) DeleteRule(ctx context.Context, a Actor, id int64) error {
	if err := s.ruleHuman(ctx, a); err != nil {
		return err
	}
	if id <= 0 {
		return ErrInvalid
	}
	tag, err := s.store.Pool().Exec(ctx, `DELETE FROM rules WHERE user_id=$1 AND id=$2`, a.UserID, id)
	if err != nil {
		return fmt.Errorf("delete rule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
