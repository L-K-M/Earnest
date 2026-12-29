package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/store"
	"github.com/L-K-M/Earnest/internal/store/storetest"
	"github.com/L-K-M/Earnest/internal/syncmodel"
)

// parityEnv drives the real service (Postgres) and the pure syncmodel.Model
// in lockstep with identical receipt clocks, ingests and writes, so every
// step's results, stored state rows and change log can be compared.
type parityEnv struct {
	t       *testing.T
	f       *syncTestFixture
	clock   time.Time
	model   *syncmodel.Model
	user    int64
	human   int64
	agent   int64
	feeds   []int64
	subs    []int64
	entries []int64
	maxSeq  uint64
	actors  map[string]Actor
}

func newParityEnv(t *testing.T, template *storetest.Template, seed int64) *parityEnv {
	t.Helper()
	env := &parityEnv{t: t, clock: time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)}
	f := &syncTestFixture{db: template.New(t)}
	svc, err := New(f.db, Deps{SecretKey: []byte(strings.Repeat("y", 32)), Clock: func() time.Time { return env.clock }})
	if err != nil {
		t.Fatal(err)
	}
	f.s = svc
	env.f = f
	env.user = f.user(t, fmt.Sprintf("parity-%d", seed))
	env.human = f.principal(t, env.user, PrincipalHuman, "human")
	env.agent = f.principal(t, env.user, PrincipalAgent, "agent")
	env.actors = map[string]Actor{
		"human":  {UserID: env.user, PrincipalID: env.human, Kind: PrincipalHuman, Via: CredentialSession, Scopes: HumanScopes},
		"compat": {UserID: env.user, PrincipalID: env.human, Kind: PrincipalHuman, Via: CredentialCompat, Scopes: CompatScopes},
		"agent":  {UserID: env.user, PrincipalID: env.agent, Kind: PrincipalAgent, Via: CredentialAgentToken, Scopes: AgentScopes},
		"rule": {UserID: env.user, PrincipalID: f.principal(t, env.user, PrincipalPipeline, "pipe"),
			Kind: PrincipalPipeline, Via: CredentialInternal, Scopes: []Scope{ScopeEntriesRead, ScopeStateWrite}},
	}
	m, err := syncmodel.New(f.generation(t))
	if err != nil {
		t.Fatal(err)
	}
	env.model = m
	for i := range 2 {
		feed := f.feed(t, fmt.Sprintf("parity-%d-%d", seed, i), 0)
		env.feeds = append(env.feeds, feed)
		env.subs = append(env.subs, f.subscribe(t, env.user, feed))
	}
	return env
}

// ingest commits one entry to the store and the model with the same seq and
// revision, so later state revisions stay comparable.
func (e *parityEnv) ingest(feedIdx int, firstSeen time.Time) int64 {
	e.t.Helper()
	e.maxSeq++
	h := sha256.Sum256([]byte(fmt.Sprintf("parity-entry-%d", e.maxSeq)))
	var id int64
	if err := e.f.db.Pool().QueryRow(context.Background(),
		"INSERT INTO entries(feed_id,seq,identity_hash,first_seen_at) VALUES($1,$2,$3,$4) RETURNING id",
		e.feeds[feedIdx], e.maxSeq, h[:], firstSeen).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	got, err := e.model.Ingest(syncmodel.Entry{ID: syncmodel.ID(id), SubscriptionID: syncmodel.ID(e.subs[feedIdx]), Seq: e.maxSeq}, firstSeen)
	if err != nil {
		e.t.Fatal(err)
	}
	rev := e.f.emit(e.t, e.user, syncmodel.EntryCreated, map[string]any{"entry": map[string]any{"id": id, "seq": e.maxSeq}}, firstSeen)
	if uint64(rev) != got.Rev {
		e.t.Fatalf("rev mismatch after ingest: db=%d model=%d", rev, got.Rev)
	}
	e.entries = append(e.entries, id)
	return id
}

func (e *parityEnv) tombstone(id int64) {
	e.t.Helper()
	if entry, ok := e.model.Entry(syncmodel.ID(id)); !ok || entry.Deleted {
		return
	}
	if _, err := e.f.db.Pool().Exec(context.Background(), "UPDATE entries SET deleted_at=$2 WHERE id=$1 AND deleted_at IS NULL", id, e.clock); err != nil {
		e.t.Fatal(err)
	}
	if err := e.model.DeleteEntry(syncmodel.ID(id)); err != nil {
		e.t.Fatal(err)
	}
	rev := e.f.emit(e.t, e.user, syncmodel.EntryDeleted, map[string]any{"entry": map[string]any{"id": id, "deleted": true}}, e.clock)
	if uint64(rev) != e.model.Cursor().Rev {
		e.t.Fatalf("rev mismatch after delete: db=%d model=%d", rev, e.model.Cursor().Rev)
	}
}

func (e *parityEnv) actorCtx(name string) (Actor, syncmodel.Context) {
	a := e.actors[name]
	return a, syncmodel.Context{Actor: syncmodel.ID(a.PrincipalID), Token: a.SyncTokenKind(), Receipt: e.clock}
}

var parityRegisters = []syncmodel.RegisterName{syncmodel.Seen, syncmodel.Shelf, syncmodel.Kept}

func parityValue(r *rand.Rand, reg syncmodel.RegisterName) syncmodel.Value {
	switch reg {
	case syncmodel.Seen:
		if r.Intn(2) == 0 {
			return syncmodel.SeenValue
		}
		return syncmodel.Unseen
	case syncmodel.Shelf:
		return []syncmodel.Value{syncmodel.None, syncmodel.Later, syncmodel.Done}[r.Intn(3)]
	default:
		if r.Intn(2) == 0 {
			return syncmodel.True
		}
		return syncmodel.False
	}
}

func (e *parityEnv) randomWrite(r *rand.Rand, opID, actorName string) syncmodel.Write {
	principal := syncmodel.ID(e.human)
	if actorName == "agent" && r.Intn(2) == 0 {
		principal = syncmodel.ID(e.agent)
	}
	entryID := syncmodel.ID(e.entries[r.Intn(len(e.entries))])
	if r.Intn(20) == 0 {
		entryID = syncmodel.ID(900000 + r.Intn(10)) // never ingested: gone
	}
	reg := parityRegisters[r.Intn(3)]
	w := syncmodel.Write{
		OpID:       opID,
		Principal:  principal,
		EntryID:    entryID,
		Register:   reg,
		Value:      parityValue(r, reg),
		Base:       syncmodel.Revision{Generation: e.model.Cursor().Generation},
		OccurredAt: e.clock,
		Kind:       syncmodel.Explicit,
	}
	if r.Intn(3) == 0 {
		w.Kind = syncmodel.Passive
	}
	switch r.Intn(6) {
	case 0:
		w.OccurredAt = e.clock.Add(-time.Duration(r.Intn(45*24)) * time.Hour)
	case 1:
		w.OccurredAt = e.clock.Add(time.Duration(1+r.Intn(72)) * time.Hour)
	case 2:
		w.OccurredAt = e.clock.Add(-30 * 24 * time.Hour) // exactly the queue-age bound
	case 3:
		w.OccurredAt = e.clock.Add(-30*24*time.Hour - time.Second) // just past it
	}
	if r.Intn(2) == 0 {
		st := e.model.State(principal, entryID)
		cur, _ := st.Register(reg)
		w.Base.Rev = cur.Rev // a matching base forces a win
	} else if r.Intn(2) == 0 {
		w.Base.Rev = uint64(r.Intn(int(e.model.Cursor().Rev) + 2))
	}
	return w
}

// compareAll checks every stored state row and the whole change log against
// the model after a step.
func (e *parityEnv) compareAll(step string) {
	e.t.Helper()
	ctx := context.Background()
	rows, err := e.f.db.Pool().Query(ctx, "SELECT principal_id, entry_id FROM entry_state")
	if err != nil {
		e.t.Fatal(err)
	}
	type key struct{ p, en int64 }
	present := map[key]bool{}
	for rows.Next() {
		var p, en int64
		if err := rows.Scan(&p, &en); err != nil {
			e.t.Fatal(err)
		}
		present[key{p, en}] = true
		server, err := store.LoadState(ctx, e.f.db.Pool(), p, en)
		if err != nil {
			e.t.Fatal(err)
		}
		if model := e.model.State(syncmodel.ID(p), syncmodel.ID(en)); server != model {
			e.t.Fatalf("step %s: state mismatch for principal=%d entry=%d:\nserver %+v\nmodel  %+v", step, p, en, server, model)
		}
	}
	rows.Close()
	for _, st := range e.model.Resources().States {
		if !present[key{int64(st.Principal), int64(st.EntryID)}] {
			e.t.Fatalf("step %s: model has state for principal=%d entry=%d but the store has no row", step, st.Principal, st.EntryID)
		}
	}
	page, err := e.f.s.Changes(ctx, e.actors["human"], syncmodel.Revision{Generation: e.model.Cursor().Generation}, 100000)
	if err != nil {
		e.t.Fatal(err)
	}
	modelChanges, next, err := e.model.Changes(syncmodel.Revision{Generation: e.model.Cursor().Generation}, 100000)
	if err != nil {
		e.t.Fatal(err)
	}
	if len(page.Changes) != len(modelChanges) {
		e.t.Fatalf("step %s: change count db=%d model=%d", step, len(page.Changes), len(modelChanges))
	}
	for i := range modelChanges {
		if page.Changes[i].Rev != modelChanges[i].Rev || page.Changes[i].Type != modelChanges[i].Type {
			e.t.Fatalf("step %s: change %d db=(%d,%s) model=(%d,%s)", step, i, page.Changes[i].Rev, page.Changes[i].Type, modelChanges[i].Rev, modelChanges[i].Type)
		}
	}
	if page.Next != next {
		e.t.Fatalf("step %s: next cursor db=%+v model=%+v", step, page.Next, next)
	}
}

func (e *parityEnv) runBatch(step, actorName string, writes []syncmodel.Write) {
	e.t.Helper()
	a, mctx := e.actorCtx(actorName)
	serverResults, serverErr := e.f.s.Batch(context.Background(), a, writes)
	modelResults, modelErr := e.model.Batch(mctx, writes)
	if (serverErr != nil) != (modelErr != nil) {
		e.t.Fatalf("step %s batch: error mismatch server=%v model=%v writes=%+v", step, serverErr, modelErr, writes)
	}
	if serverErr != nil {
		if errors.Is(serverErr, ErrForbidden) {
			return // target/scope checks are service-level only
		}
		if errors.Is(serverErr, ErrInvalid) != errors.Is(modelErr, syncmodel.ErrInvalid) {
			e.t.Fatalf("step %s batch: error class mismatch server=%v model=%v", step, serverErr, modelErr)
		}
		return
	}
	if len(serverResults) != len(modelResults) {
		e.t.Fatalf("step %s batch: %d results vs model %d", step, len(serverResults), len(modelResults))
	}
	for i := range serverResults {
		if s, m := serverResults[i], modelResults[i]; s != m {
			e.t.Fatalf("step %s batch result %d mismatch:\nserver %+v\nmodel  %+v\nwrite  %+v", step, i, s, m, writes[i])
		}
	}
	e.compareAll(step)
}

func (e *parityEnv) runThrough(step, actorName string, req syncmodel.RangeWrite) {
	e.t.Helper()
	a, mctx := e.actorCtx(actorName)
	through := req.ThroughSeq
	serverResult, serverErr := e.f.s.Through(context.Background(), a, ThroughRequest{Write: req.Write, Scope: req.Scope, ThroughSeq: &through})
	modelResult, modelErr := e.model.Through(mctx, req)
	if (serverErr != nil) != (modelErr != nil) {
		e.t.Fatalf("step %s through: error mismatch server=%v model=%v req=%+v", step, serverErr, modelErr, req)
	}
	if serverErr != nil {
		return
	}
	if serverResult.Status != modelResult.Status || serverResult.Replay != modelResult.Replay ||
		serverResult.ThroughSeq != modelResult.ThroughSeq || len(serverResult.Results) != len(modelResult.Results) ||
		len(serverResult.Except) != len(modelResult.Except) || len(serverResult.Subscriptions) != len(modelResult.Subscriptions) {
		e.t.Fatalf("step %s through header mismatch:\nserver %+v\nmodel  %+v", step, serverResult, modelResult)
	}
	for i := range serverResult.Results {
		if s, m := serverResult.Results[i], modelResult.Results[i]; s.Status != m.Status || s.Replay != m.Replay || s.State != m.State {
			e.t.Fatalf("step %s through result %d mismatch:\nserver %+v\nmodel  %+v", step, i, s, m)
		}
	}
	for i := range serverResult.Except {
		if serverResult.Except[i] != modelResult.Except[i] {
			e.t.Fatalf("step %s through except %d: %d vs %d", step, i, serverResult.Except[i], modelResult.Except[i])
		}
	}
	for i := range serverResult.Subscriptions {
		if serverResult.Subscriptions[i] != modelResult.Subscriptions[i] {
			e.t.Fatalf("step %s through subscriptions %d: %d vs %d", step, i, serverResult.Subscriptions[i], modelResult.Subscriptions[i])
		}
	}
	e.compareAll(step)
}

// TestSyncModelParity replays seeded random operation sequences against both
// the real store and the reference model and requires identical outcomes,
// stored state and change logs after every step: two clients offline for
// weeks, wrong clocks, repeated requests, tombstoned entries, ranges and
// Google Reader mappings.
func TestSyncModelParity(t *testing.T) {
	template := storetest.NewTemplate(t)
	for _, seed := range []int64{1, 2, 3, 4, 5, 6} {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			env := newParityEnv(t, template, seed)
			r := rand.New(rand.NewSource(seed))
			ctx := context.Background()
			for i := range 10 {
				env.ingest(i%2, env.clock.Add(-time.Duration(r.Intn(40*24))*time.Hour))
			}
			opCounter := 0
			usedOpIDs := []string{}
			for step := 0; step < 150; step++ {
				env.clock = env.clock.Add(time.Duration(r.Intn(36)) * time.Hour)
				stepName := fmt.Sprintf("seed%d-step%d", seed, step)
				switch r.Intn(10) {
				case 0, 1, 2, 3, 4:
					actorName := []string{"human", "compat", "agent", "rule"}[r.Intn(4)]
					n := 1 + r.Intn(4)
					writes := make([]syncmodel.Write, 0, n)
					for i := 0; i < n; i++ {
						opCounter++
						opID := fmt.Sprintf("op-%d", opCounter)
						if len(usedOpIDs) > 0 && r.Intn(8) == 0 {
							opID = usedOpIDs[r.Intn(len(usedOpIDs))] // a repeated request
						} else {
							usedOpIDs = append(usedOpIDs, opID)
						}
						writes = append(writes, env.randomWrite(r, opID, actorName))
					}
					env.runBatch(stepName, actorName, writes)
				case 5, 6:
					actorName := []string{"human", "compat", "agent", "rule"}[r.Intn(4)]
					opCounter++
					opID := fmt.Sprintf("range-%d", opCounter)
					if len(usedOpIDs) > 0 && r.Intn(8) == 0 {
						opID = usedOpIDs[r.Intn(len(usedOpIDs))]
					} else {
						usedOpIDs = append(usedOpIDs, opID)
					}
					w := syncmodel.Write{
						OpID:       opID,
						Principal:  syncmodel.ID(env.human),
						EntryID:    1,
						Register:   syncmodel.Seen,
						Value:      syncmodel.SeenValue,
						Base:       syncmodel.Revision{Generation: env.model.Cursor().Generation},
						OccurredAt: env.clock,
						Kind:       syncmodel.Passive,
					}
					if actorName == "human" {
						w.Kind = syncmodel.Explicit
					}
					if r.Intn(6) == 0 {
						w.OccurredAt = env.clock.Add(-time.Duration(31+r.Intn(10)) * 24 * time.Hour) // expired range
					}
					scope := syncmodel.Scope{Kind: syncmodel.ScopeAll}
					if r.Intn(3) == 1 {
						scope = syncmodel.Scope{Kind: syncmodel.ScopeSubscriptions, IDs: []syncmodel.ID{syncmodel.ID(env.subs[r.Intn(len(env.subs))])}}
					}
					env.runThrough(stepName, actorName, syncmodel.RangeWrite{Write: w, Scope: scope, ThroughSeq: uint64(r.Intn(int(env.maxSeq) + 2))})
				case 7:
					env.tombstone(env.entries[r.Intn(len(env.entries))])
					env.compareAll(stepName)
				case 8:
					a, mctx := env.actorCtx("compat")
					opCounter++
					opID := fmt.Sprintf("g-%d", opCounter)
					actions := []syncmodel.GoogleAction{syncmodel.GoogleRead, syncmodel.GoogleUnread, syncmodel.GoogleKeptUnread, syncmodel.GoogleStar, syncmodel.GoogleUnstar}
					action := actions[r.Intn(len(actions))]
					ids := []int64{env.entries[r.Intn(len(env.entries))]}
					serverResults, serverErr := env.f.s.GoogleWrite(ctx, a, action, ids, opID)
					modelWrites := make([]syncmodel.Write, 0, len(ids))
					mw, err := syncmodel.GoogleWrite(env.model.Cursor().Generation, opID, syncmodel.ID(env.human), syncmodel.ID(ids[0]), action, mctx)
					if err != nil {
						t.Fatal(err)
					}
					modelWrites = append(modelWrites, mw)
					modelResults, modelErr := env.model.Batch(mctx, modelWrites)
					if (serverErr != nil) != (modelErr != nil) {
						env.t.Fatalf("step %s google: error mismatch server=%v model=%v", stepName, serverErr, modelErr)
					}
					if serverErr == nil && len(serverResults) == len(modelResults) {
						for i := range serverResults {
							if serverResults[i] != modelResults[i] {
								env.t.Fatalf("step %s google result %d mismatch:\nserver %+v\nmodel  %+v", stepName, i, serverResults[i], modelResults[i])
							}
						}
					}
					env.compareAll(stepName)
				case 9:
					env.ingest(r.Intn(2), env.clock)
					env.compareAll(stepName)
				}
			}
		})
	}
}
