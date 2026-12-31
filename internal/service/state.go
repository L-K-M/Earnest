package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/L-K-M/Earnest/internal/store"
	"github.com/L-K-M/Earnest/internal/syncmodel"
	"github.com/jackc/pgx/v5"
)

const maxStateBatch = 10000

type stateKey struct{ principal, entry syncmodel.ID }
type stateOperation struct {
	Kind    string                 `json:"kind"`
	Result  *syncmodel.Result      `json:"result,omitempty"`
	Range   *syncmodel.RangeResult `json:"range,omitempty"`
	Results []syncmodel.Result     `json:"results,omitempty"`
}

// ThroughRequest fixes the inclusive boundary explicitly, by receipt time, or by ts.
// Omit ThroughSeq and At to use the highest committed seq at receipt.
type ThroughRequest struct {
	Write      syncmodel.Write `json:"write"`
	Scope      syncmodel.Scope `json:"scope"`
	ThroughSeq *uint64         `json:"through_seq,omitempty"`
	At         *time.Time      `json:"at,omitempty"`
}

func syncError(err error) error {
	if errors.Is(err, syncmodel.ErrGeneration) {
		return fmt.Errorf("%w: %w", ErrGone, err)
	}
	if errors.Is(err, syncmodel.ErrInvalid) {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return err
}

func (s *Service) stateActor(ctx context.Context, a Actor) error {
	scope := ScopeStateWrite
	if a.Kind == PrincipalAgent {
		scope = ScopeStateWriteHuman
	}
	return s.checkActor(ctx, a, scope)
}

func stateRevision(ctx context.Context, tx pgx.Tx, user int64) (syncmodel.Revision, error) {
	var r syncmodel.Revision
	err := tx.QueryRow(ctx, `SELECT generation::text,coalesce((SELECT value FROM rev_counters WHERE user_id=$1),0) FROM system WHERE singleton`, user).Scan(&r.Generation, &r.Rev)
	if err != nil {
		return r, fmt.Errorf("read state revision: %w", err)
	}
	return r, nil
}

func (s *Service) stateTarget(ctx context.Context, tx pgx.Tx, a Actor, principal syncmodel.ID) error {
	var kind PrincipalKind
	err := tx.QueryRow(ctx, "SELECT kind FROM principals WHERE id=$1 AND user_id=$2", int64(principal), a.UserID).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("state target: %w", err)
	}
	if int64(principal) == a.PrincipalID {
		return nil
	}
	if a.Kind == PrincipalAgent && kind == PrincipalHuman && a.Has(ScopeStateWriteHuman) {
		return nil
	}
	if a.Kind == PrincipalPipeline && a.Via == CredentialInternal && kind == PrincipalHuman && a.Has(ScopeStateWrite) {
		return nil
	}
	return ErrForbidden
}

// stateEntry checks visibility through an active subscription, including private
// feeds. Missing/unsubscribed bodies are represented as Gone by the model.
func stateEntry(ctx context.Context, tx pgx.Tx, user int64, id syncmodel.ID) (syncmodel.Entry, error) {
	var e syncmodel.Entry
	var deleted bool
	err := tx.QueryRow(ctx, `SELECT e.id,s.id,e.seq,e.first_seen_at,e.deleted_at IS NOT NULL
 FROM entries e JOIN subscriptions s ON s.feed_id=e.feed_id AND s.user_id=$1 AND s.deleted_at IS NULL
 WHERE e.id=$2`, user, int64(id)).Scan(&e.ID, &e.SubscriptionID, &e.Seq, &e.FirstSeenAt, &deleted)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, nil
	}
	if err != nil {
		return e, fmt.Errorf("state entry visibility: %w", err)
	}
	e.Deleted = deleted
	return e, nil
}

// stateEntries is the bulk form of stateEntry. Entries without a visible
// subscription row stay absent, which ResolveWrite resolves as Gone exactly
// like stateEntry's zero value. An active (user, feed) subscription is unique,
// so at most one row matches each entry.
func stateEntries(ctx context.Context, tx pgx.Tx, user int64, ids []int64) (map[syncmodel.ID]syncmodel.Entry, error) {
	entries := make(map[syncmodel.ID]syncmodel.Entry, len(ids))
	if len(ids) == 0 {
		return entries, nil
	}
	rows, err := tx.Query(ctx, `SELECT e.id,s.id,e.seq,e.first_seen_at,e.deleted_at IS NOT NULL
 FROM entries e JOIN subscriptions s ON s.feed_id=e.feed_id AND s.user_id=$1 AND s.deleted_at IS NULL
 WHERE e.id=ANY($2) ORDER BY e.id`, user, ids)
	if err != nil {
		return nil, fmt.Errorf("state entry visibility: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e syncmodel.Entry
		var deleted bool
		if err := rows.Scan(&e.ID, &e.SubscriptionID, &e.Seq, &e.FirstSeenAt, &deleted); err != nil {
			return nil, fmt.Errorf("state entry visibility: %w", err)
		}
		e.Deleted = deleted
		if _, ok := entries[e.ID]; !ok {
			entries[e.ID] = e
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("state entry visibility: %w", err)
	}
	return entries, nil
}

func loadStateOperation(ctx context.Context, tx pgx.Tx, actor int64, id string) (*stateOperation, error) {
	ops, err := loadStateOperations(ctx, tx, actor, []string{id})
	if err != nil {
		return nil, err
	}
	return ops[id], nil
}

// loadStateOperations reads a whole set of deduplication records in one
// statement; absent IDs are simply missing from the map.
func loadStateOperations(ctx context.Context, tx pgx.Tx, actor int64, ids []string) (map[string]*stateOperation, error) {
	out := make(map[string]*stateOperation, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, "SELECT op_id, result FROM op_ids WHERE principal_id=$1 AND op_id=ANY($2)", actor, ids)
	if err != nil {
		return nil, fmt.Errorf("state deduplication: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var body []byte
		if err := rows.Scan(&id, &body); err != nil {
			return nil, fmt.Errorf("state deduplication: %w", err)
		}
		var op stateOperation
		if err := json.Unmarshal(body, &op); err != nil {
			return nil, fmt.Errorf("decode state operation: %w", err)
		}
		opCopy := op
		out[id] = &opCopy
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("state deduplication: %w", err)
	}
	return out, nil
}

func saveStateOperation(ctx context.Context, tx pgx.Tx, actor int64, id string, op stateOperation, at time.Time) error {
	return saveStateOperations(ctx, tx, actor, []namedStateOperation{{opID: id, op: op}}, at)
}

type namedStateOperation struct {
	opID string
	op   stateOperation
}

// saveStateOperations records a whole set of deduplication results in one
// statement. IDs must be distinct and not already present for the actor.
func saveStateOperations(ctx context.Context, tx pgx.Tx, actor int64, ops []namedStateOperation, at time.Time) error {
	if len(ops) == 0 {
		return nil
	}
	ids := make([]string, len(ops))
	bodies := make([]string, len(ops))
	for i, named := range ops {
		body, err := json.Marshal(named.op)
		if err != nil {
			return fmt.Errorf("encode state operation: %w", err)
		}
		ids[i] = named.opID
		bodies[i] = string(body)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO op_ids(principal_id,op_id,result,created_at)
SELECT $1, r.op_id, r.result::jsonb, $3 FROM unnest($2::text[], $4::text[]) AS r(op_id, result)`,
		actor, ids, at, bodies); err != nil {
		return fmt.Errorf("remember state operation: %w", err)
	}
	return nil
}

// loadPrincipalKinds reads the user's principals named by a batch in one
// statement, so target-scope checks need no per-write round trip.
func loadPrincipalKinds(ctx context.Context, tx pgx.Tx, user int64, ids []int64) (map[int64]PrincipalKind, error) {
	out := make(map[int64]PrincipalKind, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, "SELECT id, kind FROM principals WHERE user_id=$1 AND id=ANY($2)", user, ids)
	if err != nil {
		return nil, fmt.Errorf("state target: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var kind PrincipalKind
		if err := rows.Scan(&id, &kind); err != nil {
			return nil, fmt.Errorf("state target: %w", err)
		}
		out[id] = kind
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("state target: %w", err)
	}
	return out, nil
}

// checkStateTarget is stateTarget against a preloaded principal set: same
// rules, same errors, no per-write query.
func checkStateTarget(a Actor, known map[int64]PrincipalKind, principal syncmodel.ID) error {
	kind, ok := known[int64(principal)]
	if !ok {
		return ErrForbidden
	}
	if int64(principal) == a.PrincipalID {
		return nil
	}
	if a.Kind == PrincipalAgent && kind == PrincipalHuman && a.Has(ScopeStateWriteHuman) {
		return nil
	}
	if a.Kind == PrincipalPipeline && a.Via == CredentialInternal && kind == PrincipalHuman && a.Has(ScopeStateWrite) {
		return nil
	}
	return ErrForbidden
}

// replayState returns a remembered operation's original outcome with the
// current effective state, against state and entry maps preloaded for the
// whole batch. A deleted or unsubscribed target reports gone.
func replayState(original syncmodel.Result, states map[stateKey]syncmodel.State, entries map[syncmodel.ID]syncmodel.Entry) syncmodel.Result {
	original.Replay = true
	key := stateKey{original.State.Principal, original.State.EntryID}
	original.State = states[key]
	if e := entries[original.State.EntryID]; e.ID == 0 || e.Deleted {
		original.Status = syncmodel.Gone
	}
	return original
}

// replayStateDB is the single-operation form used by Through and Cluster
// replays, which resolve one remembered operation at a time.
func replayStateDB(ctx context.Context, tx pgx.Tx, user int64, original syncmodel.Result) (syncmodel.Result, error) {
	original.Replay = true
	state, err := store.LoadState(ctx, tx, int64(original.State.Principal), int64(original.State.EntryID))
	if err != nil {
		return original, err
	}
	original.State = state
	entry, err := stateEntry(ctx, tx, user, state.EntryID)
	if err != nil {
		return original, err
	}
	if entry.ID == 0 || entry.Deleted {
		original.Status = syncmodel.Gone
	}
	return original, nil
}

// Batch validates all writes before committing any, and emits one compact event.
// Principal is the state owner, not necessarily the authenticated actor.
func (s *Service) Batch(ctx context.Context, a Actor, writes []syncmodel.Write) ([]syncmodel.Result, error) {
	if err := s.stateActor(ctx, a); err != nil {
		return nil, err
	}
	if len(writes) > maxStateBatch {
		return nil, fmt.Errorf("batch exceeds %d: %w", maxStateBatch, ErrInvalid)
	}
	receipt := s.now().UTC()
	results := []syncmodel.Result{}
	err := s.withEvents(ctx, func(tx pgx.Tx) error {
		if err := store.LockCore(ctx, tx); err != nil {
			return err
		}
		current, err := stateRevision(ctx, tx, a.UserID)
		if err != nil {
			return err
		}
		results, err = s.batchTx(ctx, tx, a, writes, current, receipt)
		return err
	})
	if err != nil {
		return nil, syncError(err)
	}
	return results, nil
}

func (s *Service) batchTx(ctx context.Context, tx pgx.Tx, a Actor, writes []syncmodel.Write, current syncmodel.Revision, receipt time.Time) ([]syncmodel.Result, error) {
	next := syncmodel.Revision{Generation: current.Generation, Rev: current.Rev + 1}
	trusted := syncmodel.Context{Actor: syncmodel.ID(a.PrincipalID), Token: a.SyncTokenKind(), Receipt: receipt}
	type target struct {
		stateKey
		register syncmodel.RegisterName
	}
	// Preload every per-write resource in one statement each: a 10,000-write
	// batch otherwise pays 6+ round trips per write while holding LockCore.
	// Validation and resolution below keep their per-item order.
	principalIDs := make([]int64, 0, len(writes))
	entryIDs := make([]int64, 0, len(writes))
	opIDs := make([]string, 0, len(writes))
	seenPrincipal := map[int64]bool{}
	seenEntry := map[int64]bool{}
	seenOp := map[string]bool{}
	for _, w := range writes {
		if !seenPrincipal[int64(w.Principal)] {
			seenPrincipal[int64(w.Principal)] = true
			principalIDs = append(principalIDs, int64(w.Principal))
		}
		if !seenEntry[int64(w.EntryID)] {
			seenEntry[int64(w.EntryID)] = true
			entryIDs = append(entryIDs, int64(w.EntryID))
		}
		if !seenOp[w.OpID] {
			seenOp[w.OpID] = true
			opIDs = append(opIDs, w.OpID)
		}
	}
	principals, err := loadPrincipalKinds(ctx, tx, a.UserID, principalIDs)
	if err != nil {
		return nil, err
	}
	entries, err := stateEntries(ctx, tx, a.UserID, entryIDs)
	if err != nil {
		return nil, err
	}
	ops, err := loadStateOperations(ctx, tx, a.PrincipalID, opIDs)
	if err != nil {
		return nil, err
	}
	targets := map[target]bool{}
	ids := map[string]bool{}
	old := make([]*stateOperation, len(writes))
	// Resolve against a missing entry to invoke the model's full input validation
	// without making a decision about a live state or changing any database row.
	for i, w := range writes {
		if !validOpID(w.OpID) {
			return nil, fmt.Errorf("batch operation ID: %w", ErrInvalid)
		}
		if err := checkStateTarget(a, principals, w.Principal); err != nil {
			return nil, err
		}
		if _, err := syncmodel.ResolveWrite(trusted, w, syncmodel.Entry{}, syncmodel.InitialState(w.Principal, w.EntryID), next); err != nil {
			return nil, fmt.Errorf("batch item %d: %w", i, err)
		}
		t := target{stateKey{w.Principal, w.EntryID}, w.Register}
		if targets[t] || ids[w.OpID] {
			return nil, fmt.Errorf("duplicate target or operation: %w", ErrInvalid)
		}
		targets[t] = true
		ids[w.OpID] = true
		if op, ok := ops[w.OpID]; ok {
			if op.Kind != "state" || op.Result == nil {
				return nil, fmt.Errorf("operation belongs to another mutation: %w", ErrInvalid)
			}
			old[i] = op
			// A replay reports its original target, which may differ from this
			// write's; preload its entry visibility too.
			if e := int64(op.Result.State.EntryID); !seenEntry[e] {
				seenEntry[e] = true
				entryIDs = append(entryIDs, e)
			}
		}
	}
	if len(entryIDs) > 0 {
		// The visibility map only grows; re-querying replaces it wholesale.
		if entries, err = stateEntries(ctx, tx, a.UserID, entryIDs); err != nil {
			return nil, err
		}
	}
	// Preload the current state of every write target and replay target,
	// grouped by principal, in one statement per principal.
	byPrincipal := map[syncmodel.ID][]int64{}
	keys := map[stateKey]bool{}
	for i, w := range writes {
		key := stateKey{w.Principal, w.EntryID}
		if !keys[key] {
			keys[key] = true
			byPrincipal[w.Principal] = append(byPrincipal[w.Principal], int64(w.EntryID))
		}
		if old[i] != nil {
			key := stateKey{old[i].Result.State.Principal, old[i].Result.State.EntryID}
			if !keys[key] {
				keys[key] = true
				byPrincipal[key.principal] = append(byPrincipal[key.principal], int64(key.entry))
			}
		}
	}
	states := make(map[stateKey]syncmodel.State, len(keys))
	for principal, entryList := range byPrincipal {
		loaded, err := store.LoadStates(ctx, tx, int64(principal), entryList)
		if err != nil {
			return nil, err
		}
		for _, entry := range entryList {
			states[stateKey{principal, syncmodel.ID(entry)}] = loaded[entry]
		}
	}
	results := make([]syncmodel.Result, 0, len(writes))
	applied := false
	touched := map[stateKey]bool{}
	var activity []stateActivityItem
	for i, w := range writes {
		if old[i] != nil {
			results = append(results, replayState(*old[i].Result, states, entries))
			continue
		}
		key := stateKey{w.Principal, w.EntryID}
		state := states[key]
		r, err := syncmodel.ResolveWrite(trusted, w, entries[w.EntryID], state, next)
		if err != nil {
			return nil, err
		}
		if r.Status == syncmodel.Applied {
			touched[key] = true
			applied = true
			if a.Kind == PrincipalAgent && int64(w.Principal) != a.PrincipalID {
				activity = append(activity, stateActivityItem{write: w, before: state, after: r.State})
			}
		}
		states[key] = r.State
		results = append(results, r)
	}
	// Persist the final state of every touched target once: within this
	// transaction a batch may write one (principal, entry) through several
	// registers, and the last resolved state is the committed one.
	if applied {
		saved := make([]syncmodel.State, 0, len(touched))
		for key := range touched {
			saved = append(saved, states[key])
		}
		slices.SortFunc(saved, func(a, b syncmodel.State) int {
			if a.Principal != b.Principal {
				return cmp.Compare(a.Principal, b.Principal)
			}
			return cmp.Compare(a.EntryID, b.EntryID)
		})
		if err := store.SaveStates(ctx, tx, saved); err != nil {
			return nil, err
		}
		if err := s.stateActivities(ctx, tx, a, activity, receipt); err != nil {
			return nil, err
		}
	}
	// Return each target's final state, including Done clearing, later register
	// writes and replayed operations whose target this batch also mutated.
	remembered := make([]namedStateOperation, 0, len(writes))
	for i := range results {
		r := &results[i]
		r.State = states[stateKey{r.State.Principal, r.State.EntryID}]
		if old[i] == nil {
			remembered = append(remembered, namedStateOperation{opID: writes[i].OpID, op: stateOperation{Kind: "state", Result: r}})
		}
	}
	if err := saveStateOperations(ctx, tx, a.PrincipalID, remembered, receipt); err != nil {
		return nil, err
	}
	if applied {
		rev, err := s.change(ctx, tx, a.UserID, syncmodel.StateUpdated, map[string]any{"results": results})
		if err != nil {
			return nil, err
		}
		if uint64(rev) != next.Rev {
			return nil, fmt.Errorf("state revision changed within locked transaction: %w", ErrConflict)
		}
	}
	return results, nil
}

// stateActivityItem is one pending agent-activity row for a state write.
type stateActivityItem struct {
	write  syncmodel.Write
	before syncmodel.State
	after  syncmodel.State
}

// stateActivities records agent writes on another principal's entries: one
// INSERT preserving item order. Callers collect rows only when the actor is
// an agent writing another principal's state.
func (s *Service) stateActivities(ctx context.Context, tx pgx.Tx, a Actor, items []stateActivityItem, at time.Time) error {
	if len(items) == 0 {
		return nil
	}
	targets := make([]string, len(items))
	befores := make([]string, len(items))
	afters := make([]string, len(items))
	for i, item := range items {
		w := item.write
		target, err := json.Marshal(map[string]any{"principal": w.Principal, "entry_id": w.EntryID, "register": w.Register, "op_id": w.OpID})
		if err != nil {
			return err
		}
		b, err := json.Marshal(item.before)
		if err != nil {
			return err
		}
		n, err := json.Marshal(item.after)
		if err != nil {
			return err
		}
		targets[i] = string(target)
		befores[i] = string(b)
		afters[i] = string(n)
	}
	_, err := tx.Exec(ctx, `INSERT INTO activity(user_id,principal_id,action,target,before,after,revert_state,created_at)
SELECT $1,$2,'state.updated',r.target::jsonb,r.before::jsonb,r.after::jsonb,r.after::jsonb,$6
FROM unnest($3::text[],$4::text[],$5::text[]) AS r(target,before,after)`, a.UserID, a.PrincipalID, targets, befores, afters, at)
	if err != nil {
		return fmt.Errorf("record agent activity: %w", err)
	}
	return nil
}

// Through commits a resolved, inclusive range and its exception list atomically.
func (s *Service) Through(ctx context.Context, a Actor, request ThroughRequest) (syncmodel.RangeResult, error) {
	return s.through(ctx, a, request, "")
}

// GoogleLabelThrough marks the union of a compatibility label and folder stream.
func (s *Service) GoogleLabelThrough(ctx context.Context, a Actor, request ThroughRequest, name string) (syncmodel.RangeResult, error) {
	if a.Via != CredentialCompat || name == "" {
		return syncmodel.RangeResult{}, ErrForbidden
	}
	return s.through(ctx, a, request, name)
}

func (s *Service) through(ctx context.Context, a Actor, request ThroughRequest, labelName string) (syncmodel.RangeResult, error) {
	if err := s.stateActor(ctx, a); err != nil {
		return syncmodel.RangeResult{}, err
	}
	if request.ThroughSeq != nil && request.At != nil {
		return syncmodel.RangeResult{}, ErrInvalid
	}
	if request.ThroughSeq != nil && *request.ThroughSeq > math.MaxInt64 {
		return syncmodel.RangeResult{}, ErrInvalid
	}
	receipt := s.now().UTC()
	// A plain MVCC read excludes ingest still holding the mutation lock.
	var receiptSeq uint64
	if request.ThroughSeq == nil && request.At == nil {
		if err := s.store.Pool().QueryRow(ctx, "SELECT value FROM seq_counter WHERE singleton").Scan(&receiptSeq); err != nil {
			return syncmodel.RangeResult{}, fmt.Errorf("receipt range boundary: %w", err)
		}
	}
	var result syncmodel.RangeResult
	err := s.withEvents(ctx, func(tx pgx.Tx) error {
		if err := store.LockCore(ctx, tx); err != nil {
			return err
		}
		current, err := stateRevision(ctx, tx, a.UserID)
		if err != nil {
			return err
		}
		next := syncmodel.Revision{Generation: current.Generation, Rev: current.Rev + 1}
		trusted := syncmodel.Context{Actor: syncmodel.ID(a.PrincipalID), Token: a.SyncTokenKind(), Receipt: receipt}
		w := request.Write
		w.EntryID = 1
		if err := s.stateTarget(ctx, tx, a, w.Principal); err != nil {
			return err
		}
		if _, err := syncmodel.ResolveWrite(trusted, w, syncmodel.Entry{}, syncmodel.InitialState(w.Principal, 1), next); err != nil {
			return err
		}
		if w.Register != syncmodel.Seen || w.Value != syncmodel.SeenValue {
			return ErrInvalid
		}
		if !validOpID(w.OpID) {
			return ErrInvalid
		}
		if err := validateStateScope(request.Scope); err != nil {
			return err
		}
		old, err := loadStateOperation(ctx, tx, a.PrincipalID, w.OpID)
		if err != nil {
			return err
		}
		if old != nil {
			if old.Kind != "range" || old.Range == nil {
				return ErrInvalid
			}
			result = *old.Range
			result.Replay = true
			for i, r := range result.Results {
				result.Results[i], err = replayStateDB(ctx, tx, a.UserID, r)
				if err != nil {
					return err
				}
			}
			return nil
		}
		var subs []syncmodel.ID
		if labelName == "" {
			subs, err = resolveStateScope(ctx, tx, a.UserID, request.Scope)
			if err != nil {
				return err
			}
		} else {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM folders WHERE user_id=$1 AND name=$2 AND deleted_at IS NULL) OR EXISTS(SELECT 1 FROM labels WHERE user_id=$1 AND name=$2 AND deleted_at IS NULL)`, a.UserID, labelName).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrNotFound
			}
			rows, err := tx.Query(ctx, `SELECT s.id FROM subscriptions s JOIN folders f ON f.id=s.folder_id AND f.user_id=s.user_id WHERE s.user_id=$1 AND s.deleted_at IS NULL AND f.deleted_at IS NULL AND f.name=$2 ORDER BY s.id`, a.UserID, labelName)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id syncmodel.ID
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return err
				}
				subs = append(subs, id)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		var through uint64
		switch {
		case request.ThroughSeq != nil:
			through = *request.ThroughSeq
		case request.At != nil:
			err = tx.QueryRow(ctx, `SELECT coalesce(max(e.seq),0) FROM entries e JOIN subscriptions s ON e.feed_id=s.feed_id WHERE s.user_id=$1 AND s.deleted_at IS NULL AND e.first_seen_at<=$2`, a.UserID, *request.At).Scan(&through)
		default:
			through = receiptSeq
		}
		if err != nil {
			return fmt.Errorf("range boundary: %w", err)
		}
		result = syncmodel.RangeResult{Status: syncmodel.Applied, ThroughSeq: through, Subscriptions: subs, Except: []syncmodel.ID{}, Results: []syncmodel.Result{}}
		if receipt.Sub(syncmodel.OccurredAt(w.OccurredAt, receipt)) > syncmodel.MaxQueueAge {
			result.Status = syncmodel.Expired
			return saveStateOperation(ctx, tx, a.PrincipalID, w.OpID, stateOperation{Kind: "range", Range: &result}, receipt)
		}
		subIDs := make([]int64, len(subs))
		for i, id := range subs {
			subIDs[i] = int64(id)
		}
		rows, err := tx.Query(ctx, `SELECT e.id FROM entries e JOIN subscriptions s ON s.feed_id=e.feed_id WHERE s.user_id=$1 AND s.deleted_at IS NULL AND e.deleted_at IS NULL AND e.seq<=$3 AND (s.id=ANY($2) OR ($4<>'' AND EXISTS(SELECT 1 FROM entry_labels el JOIN labels l ON l.id=el.label_id AND l.user_id=el.user_id WHERE el.user_id=$1 AND el.entry_id=e.id AND el.deleted_at IS NULL AND l.deleted_at IS NULL AND l.name=$4))) ORDER BY e.id`, a.UserID, subIDs, int64(through), labelName)
		if err != nil {
			return fmt.Errorf("range members: %w", err)
		}
		members := []syncmodel.ID{}
		for rows.Next() {
			var id syncmodel.ID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			members = append(members, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		memberIDs := make([]int64, len(members))
		for i, id := range members {
			memberIDs[i] = int64(id)
		}
		states, err := store.LoadStates(ctx, tx, int64(w.Principal), memberIDs)
		if err != nil {
			return err
		}
		entries, err := stateEntries(ctx, tx, a.UserID, memberIDs)
		if err != nil {
			return err
		}
		record := a.Kind == PrincipalAgent && int64(w.Principal) != a.PrincipalID
		applied := []syncmodel.State{}
		var activity []stateActivityItem
		for _, id := range members {
			item := w
			item.EntryID = id
			state := states[int64(id)]
			entry := entries[id]
			r, err := syncmodel.ResolveWrite(trusted, item, entry, state, next)
			if err != nil {
				return err
			}
			if r.Status == syncmodel.Applied {
				applied = append(applied, r.State)
				states[int64(id)] = r.State
				if record {
					activity = append(activity, stateActivityItem{write: item, before: state, after: r.State})
				}
			} else {
				result.Except = append(result.Except, id)
			}
			result.Results = append(result.Results, r)
		}
		if err := store.SaveStates(ctx, tx, applied); err != nil {
			return err
		}
		if err := s.stateActivities(ctx, tx, a, activity, receipt); err != nil {
			return err
		}
		if _, err := s.change(ctx, tx, a.UserID, syncmodel.StateRange, map[string]any{"range": result}); err != nil {
			return err
		}
		return saveStateOperation(ctx, tx, a.PrincipalID, w.OpID, stateOperation{Kind: "range", Range: &result}, receipt)
	})
	if err != nil {
		return syncmodel.RangeResult{}, syncError(err)
	}
	return result, nil
}

func resolveStateScope(ctx context.Context, tx pgx.Tx, user int64, scope syncmodel.Scope) ([]syncmodel.ID, error) {
	ids := make([]int64, len(scope.IDs))
	for i, id := range scope.IDs {
		if id <= 0 {
			return nil, ErrInvalid
		}
		ids[i] = int64(id)
	}
	query := `SELECT id FROM subscriptions WHERE user_id=$1 AND deleted_at IS NULL`
	args := []any{user}
	switch scope.Kind {
	case syncmodel.ScopeAll:
		if len(ids) != 0 {
			return nil, ErrInvalid
		}
	case syncmodel.ScopeSubscriptions:
		if len(ids) == 0 {
			return nil, ErrInvalid
		}
		query += " AND id=ANY($2)"
		args = append(args, ids)
	case syncmodel.ScopeFolder:
		if len(ids) != 1 {
			return nil, ErrInvalid
		}
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM folders WHERE id=$1 AND user_id=$2 AND deleted_at IS NULL)", ids[0], user).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			return nil, ErrNotFound
		}
		query += " AND folder_id=$2"
		args = append(args, ids[0])
	default:
		return nil, ErrInvalid
	}
	query += " ORDER BY id"
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("resolve scope: %w", err)
	}
	defer rows.Close()
	out := []syncmodel.ID{}
	for rows.Next() {
		var id syncmodel.ID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// An explicit scope cannot smuggle a different user's subscription ID.
	if scope.Kind == syncmodel.ScopeSubscriptions {
		found := map[syncmodel.ID]bool{}
		for _, id := range out {
			found[id] = true
		}
		for _, id := range scope.IDs {
			if !found[id] {
				return nil, ErrNotFound
			}
		}
	}
	return out, nil
}

func validateStateScope(scope syncmodel.Scope) error {
	for _, id := range scope.IDs {
		if id <= 0 {
			return ErrInvalid
		}
	}
	switch scope.Kind {
	case syncmodel.ScopeAll:
		if len(scope.IDs) != 0 {
			return ErrInvalid
		}
	case syncmodel.ScopeSubscriptions:
		if len(scope.IDs) == 0 {
			return ErrInvalid
		}
	case syncmodel.ScopeFolder:
		if len(scope.IDs) != 1 {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

// Cluster resolves current membership once, then applies ordinary per-entry writes.
func (s *Service) Cluster(ctx context.Context, a Actor, clusterID int64, template syncmodel.Write) ([]syncmodel.Result, error) {
	if err := s.stateActor(ctx, a); err != nil {
		return nil, err
	}
	if clusterID <= 0 || template.OpID == "" {
		return nil, ErrInvalid
	}
	var results []syncmodel.Result
	err := s.withEvents(ctx, func(tx pgx.Tx) error {
		if err := store.LockCore(ctx, tx); err != nil {
			return err
		}
		current, err := stateRevision(ctx, tx, a.UserID)
		if err != nil {
			return err
		}
		if err := s.stateTarget(ctx, tx, a, template.Principal); err != nil {
			return err
		}
		validation := template
		validation.EntryID = 1
		trusted := syncmodel.Context{Actor: syncmodel.ID(a.PrincipalID), Token: a.SyncTokenKind(), Receipt: s.now().UTC()}
		if _, err := syncmodel.ResolveWrite(trusted, validation, syncmodel.Entry{}, syncmodel.InitialState(template.Principal, 1), syncmodel.Revision{Generation: current.Generation, Rev: current.Rev + 1}); err != nil {
			return err
		}
		old, err := loadStateOperation(ctx, tx, a.PrincipalID, template.OpID)
		if err != nil {
			return err
		}
		if old != nil {
			if old.Kind != "cluster" {
				return ErrInvalid
			}
			results = make([]syncmodel.Result, len(old.Results))
			for i, result := range old.Results {
				results[i], err = replayStateDB(ctx, tx, a.UserID, result)
				if err != nil {
					return err
				}
			}
			return nil
		}
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM clusters WHERE user_id=$1 AND id=$2 AND deleted_at IS NULL)", a.UserID, clusterID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		rows, err := tx.Query(ctx, `SELECT ec.entry_id FROM entry_clusters ec JOIN entries e ON e.id=ec.entry_id JOIN subscriptions s ON s.feed_id=e.feed_id AND s.user_id=ec.user_id WHERE ec.user_id=$1 AND ec.cluster_id=$2 AND ec.deleted_at IS NULL AND e.deleted_at IS NULL AND s.deleted_at IS NULL ORDER BY ec.entry_id`, a.UserID, clusterID)
		if err != nil {
			return err
		}
		writes := []syncmodel.Write{}
		for rows.Next() {
			var id syncmodel.ID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			w := template
			w.EntryID = id
			w.OpID = template.OpID + "/" + strconv.FormatInt(int64(id), 10)
			writes = append(writes, w)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(writes) > maxStateBatch {
			return ErrInvalid
		}
		results, err = s.batchTx(ctx, tx, a, writes, current, s.now().UTC())
		if err != nil {
			return err
		}
		return saveStateOperation(ctx, tx, a.PrincipalID, template.OpID, stateOperation{Kind: "cluster", Results: results}, s.now().UTC())
	})
	return results, syncError(err)
}

// GoogleWrite translates compatibility intent with receipt-time clocks and zero bases.
func (s *Service) GoogleWrite(ctx context.Context, a Actor, action syncmodel.GoogleAction, entryIDs []int64, opID string) ([]syncmodel.Result, error) {
	if err := s.stateActor(ctx, a); err != nil {
		return nil, err
	}
	if len(entryIDs) > maxStateBatch || len(entryIDs) == 0 || opID == "" {
		return nil, ErrInvalid
	}
	if a.Kind != PrincipalHuman || a.Via != CredentialCompat {
		return nil, ErrForbidden
	}
	generation, err := s.store.Generation(ctx)
	if err != nil {
		return nil, err
	}
	receipt := s.now().UTC()
	trusted := syncmodel.Context{Actor: syncmodel.ID(a.PrincipalID), Token: a.SyncTokenKind(), Receipt: receipt}
	writes := make([]syncmodel.Write, len(entryIDs))
	for i, id := range entryIDs {
		idOp := opID
		if len(entryIDs) > 1 {
			idOp += "-" + strconv.Itoa(i)
		}
		writes[i], err = syncmodel.GoogleWrite(generation, idOp, syncmodel.ID(a.PrincipalID), syncmodel.ID(id), action, trusted)
		if err != nil {
			return nil, syncError(err)
		}
	}
	return s.Batch(ctx, a, writes)
}
