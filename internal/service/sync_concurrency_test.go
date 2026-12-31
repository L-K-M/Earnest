package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/store"
	"github.com/L-K-M/Earnest/internal/store/storetest"
	"github.com/L-K-M/Earnest/internal/syncmodel"
)

// TestSyncConcurrentMutations runs 8 concurrent writers (batches, ranges,
// positions, feed arrivals) across two accounts that share a feed, while a
// retention sweep and change-stream readers run in parallel. Afterwards the
// change log must be gapless, the global sequence gapless, and the final state
// must equal what a syncmodel.Client reaches by replaying the retained log in
// order. Every operation's latency is recorded so the worst wait is stated,
// not guessed. Run with -race.
func TestSyncConcurrentMutations(t *testing.T) {
	template := storetest.NewTemplate(t)
	f := &syncTestFixture{db: template.New(t)}
	svc, err := New(f.db, Deps{SecretKey: []byte(strings.Repeat("y", 32))})
	if err != nil {
		t.Fatal(err)
	}
	f.s = svc
	ctx := context.Background()

	// Two accounts sharing one feed: ingest fan-out allocates both users'
	// revisions inside one transaction.
	userA := f.user(t, "conc-a")
	userB := f.user(t, "conc-b")
	pA := f.principal(t, userA, PrincipalHuman, "human-a")
	pB := f.principal(t, userB, PrincipalHuman, "human-b")
	actorA := f.actor(userA, pA, PrincipalHuman)
	actorB := f.actor(userB, pB, PrincipalHuman)
	sharedFeed := f.feed(t, "conc-shared", 0)
	feedA := f.feed(t, "conc-a-only", 0)
	feedB := f.feed(t, "conc-b-only", 0)
	subSharedA := f.subscribe(t, userA, sharedFeed)
	subSharedB := f.subscribe(t, userB, sharedFeed)
	f.subscribe(t, userA, feedA)
	f.subscribe(t, userB, feedB)

	concItem := func(key string) IngestItem {
		h := sha256.Sum256([]byte("conc-" + key))
		ch := sha256.Sum256([]byte("body-" + key))
		return IngestItem{IdentityHash: hex.EncodeToString(h[:]), ContentHash: hex.EncodeToString(ch[:]), Title: key, ContentHTML: "<p>" + key + "</p>", ContentText: key, SanitizerVersion: 1, ContentSource: ContentFromFeed}
	}
	for i := 0; i < 15; i++ {
		if _, err := svc.RecordFetch(ctx, FetchOutcome{FeedID: sharedFeed, Status: FetchOK, Items: []IngestItem{concItem(fmt.Sprintf("shared-%d", i))}}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 10; i++ {
		if _, err := svc.RecordFetch(ctx, FetchOutcome{FeedID: feedA, Status: FetchOK, Items: []IngestItem{concItem(fmt.Sprintf("a-%d", i))}}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RecordFetch(ctx, FetchOutcome{FeedID: feedB, Status: FetchOK, Items: []IngestItem{concItem(fmt.Sprintf("b-%d", i))}}); err != nil {
			t.Fatal(err)
		}
	}
	// Old entries on the shared feed qualify for the entry sweep.
	if _, err := f.db.Pool().Exec(ctx, "UPDATE entries SET first_seen_at=$2 WHERE feed_id=$1 AND id IN (SELECT id FROM entries WHERE feed_id=$1 ORDER BY id LIMIT 8)", sharedFeed, time.Now().Add(-100*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	entryIDs := func(user int64) []int64 {
		rows, err := f.db.Pool().Query(ctx, `SELECT e.id FROM entries e JOIN subscriptions s ON s.feed_id=e.feed_id AND s.user_id=$1 AND s.deleted_at IS NULL ORDER BY e.id`, user)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		ids := []int64{}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		return ids
	}
	idsA, idsB := entryIDs(userA), entryIDs(userB)
	if len(idsA) == 0 || len(idsB) == 0 {
		t.Fatal("no entries")
	}
	gen := f.generation(t)

	type account struct {
		user, principal int64
		actor           Actor
		ids             []int64
		feeds           []int64
		subShared       int64
	}
	accounts := []account{
		{userA, pA, actorA, idsA, []int64{sharedFeed, feedA}, subSharedA},
		{userB, pB, actorB, idsB, []int64{sharedFeed, feedB}, subSharedB},
	}

	var latMu sync.Mutex
	var latencies []time.Duration
	record := func(d time.Duration) {
		latMu.Lock()
		latencies = append(latencies, d)
		latMu.Unlock()
	}
	var errMu sync.Mutex
	var opErrs []error
	recordErr := func(err error) {
		errMu.Lock()
		opErrs = append(opErrs, err)
		errMu.Unlock()
	}

	done := make(chan struct{})
	var writers sync.WaitGroup
	var background sync.WaitGroup

	// 8 concurrent writers over both accounts.
	for g := 0; g < 8; g++ {
		writers.Add(1)
		go func(g int) {
			defer writers.Done()
			r := rand.New(rand.NewSource(int64(9000 + g)))
			acct := accounts[g%2]
			other := accounts[1-g%2]
			regs := []syncmodel.RegisterName{syncmodel.Seen, syncmodel.Shelf, syncmodel.Kept}
			vals := map[syncmodel.RegisterName][]syncmodel.Value{
				syncmodel.Seen:  {syncmodel.SeenValue, syncmodel.Unseen},
				syncmodel.Shelf: {syncmodel.None, syncmodel.Later, syncmodel.Done},
				syncmodel.Kept:  {syncmodel.True, syncmodel.False},
			}
			for i := 0; i < 40; i++ {
				target := acct
				if r.Intn(4) == 0 {
					target = other // cross-account traffic on the shared feed
				}
				start := time.Now()
				var err error
				switch r.Intn(4) {
				case 0: // batch of 1-4 writes, distinct register targets
					n := 1 + r.Intn(4)
					writes := make([]syncmodel.Write, 0, n)
					used := map[[2]int64]bool{}
					for j := 0; j < n && len(writes) < n; j++ {
						reg := regs[r.Intn(3)]
						id := target.ids[r.Intn(len(target.ids))]
						if used[[2]int64{id, int64(j)}] || slices.ContainsFunc(writes, func(w syncmodel.Write) bool {
							return int64(w.EntryID) == id && w.Register == reg
						}) {
							continue
						}
						vs := vals[reg]
						w := syncmodel.Write{
							OpID:       fmt.Sprintf("g%d-i%d-j%d", g, i, j),
							Principal:  syncmodel.ID(acct.principal),
							EntryID:    syncmodel.ID(id),
							Register:   reg,
							Value:      vs[r.Intn(len(vs))],
							Base:       syncmodel.Revision{Generation: gen},
							OccurredAt: time.Now().Add(time.Duration(r.Intn(3)-1) * time.Hour),
							Kind:       syncmodel.Passive,
						}
						if r.Intn(2) == 0 {
							w.Kind = syncmodel.Explicit
						}
						writes = append(writes, w)
						_ = used
					}
					if len(writes) > 0 {
						_, err = svc.Batch(ctx, acct.actor, writes)
					}
				case 1: // range mark over the shared subscription
					w := syncmodel.Write{
						OpID:       fmt.Sprintf("g%d-i%d-range", g, i),
						Principal:  syncmodel.ID(acct.principal),
						EntryID:    1,
						Register:   syncmodel.Seen,
						Value:      syncmodel.SeenValue,
						Base:       syncmodel.Revision{Generation: gen},
						OccurredAt: time.Now(),
						Kind:       syncmodel.Passive,
					}
					scope := syncmodel.Scope{Kind: syncmodel.ScopeSubscriptions, IDs: []syncmodel.ID{syncmodel.ID(acct.subShared)}}
					_, err = svc.Through(ctx, acct.actor, ThroughRequest{Write: w, Scope: scope})
				case 2: // position
					_, err = svc.PutPosition(ctx, acct.actor, "river", uint64(r.Intn(1000)), fmt.Sprintf("g%d-i%d-pos", g, i))
				case 3: // feed arrival
					feed := target.feeds[r.Intn(len(target.feeds))]
					items := make([]IngestItem, 1+r.Intn(3))
					for j := range items {
						items[j] = concItem(fmt.Sprintf("g%d-i%d-%d", g, i, j))
					}
					_, err = svc.RecordFetch(ctx, FetchOutcome{FeedID: feed, Status: FetchOK, Items: items})
				}
				record(time.Since(start))
				if err != nil {
					recordErr(fmt.Errorf("writer %d op %d: %w", g, i, err))
				}
			}
		}(g)
	}

	// Retention sweep running while writers work.
	background.Add(1)
	go func() {
		defer background.Done()
		for i := 0; i < 4; i++ {
			select {
			case <-done:
				return
			default:
			}
			now := time.Now()
			if _, err := f.db.Pool().Exec(ctx, "UPDATE changes SET created_at=$1 WHERE rev<=3", now.Add(-100*24*time.Hour)); err != nil {
				recordErr(err)
			}
			if _, err := svc.RetainChanges(ctx, now, 90*24*time.Hour); err != nil {
				recordErr(err)
			}
			if _, err := svc.RetainEntries(ctx, now, 24*time.Hour); err != nil {
				recordErr(err)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()

	// Change-stream readers per account: page the log, re-bootstrap on 410.
	for _, acct := range accounts {
		background.Add(1)
		go func(acct account) {
			defer background.Done()
			cursor, err := svc.BootstrapCursor(ctx, acct.actor)
			if err != nil {
				recordErr(err)
				return
			}
			for {
				select {
				case <-done:
					return
				default:
				}
				page, err := svc.Changes(ctx, acct.actor, cursor, 100)
				if err != nil {
					if errors.Is(err, ErrGone) {
						if cursor, err = svc.BootstrapCursor(ctx, acct.actor); err != nil {
							recordErr(err)
							return
						}
						continue
					}
					recordErr(err)
					return
				}
				cursor = page.Next
				if len(page.Changes) == 0 {
					time.Sleep(10 * time.Millisecond)
				}
			}
		}(acct)
	}

	writers.Wait()
	close(done)
	background.Wait()

	errMu.Lock()
	for _, e := range opErrs {
		t.Errorf("concurrent op error: %v", e)
	}
	errMu.Unlock()

	latMu.Lock()
	slices.Sort(latencies)
	max := latencies[len(latencies)-1]
	p99 := latencies[len(latencies)*99/100]
	total := time.Duration(0)
	for _, d := range latencies {
		total += d
	}
	t.Logf("%d concurrent operations: max wait %s, p99 %s, mean %s", len(latencies), max, p99, total/time.Duration(len(latencies)))
	latMu.Unlock()

	// Global ingest sequence is gapless.
	var seqs []int64
	rows, err := f.db.Pool().Query(ctx, "SELECT seq FROM entries ORDER BY seq")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s int64
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		seqs = append(seqs, s)
	}
	rows.Close()
	for i, s := range seqs {
		if s != int64(i+1) {
			t.Fatalf("seq gap or duplicate at %d: %d", i, s)
		}
	}

	// Replay the retained log of each user through a syncmodel.Client (the
	// pure model's merge rules) and require it to equal the stored state.
	for _, acct := range accounts {
		var floor int64
		if err := f.db.Pool().QueryRow(ctx, "SELECT COALESCE(retention_floor,0) FROM rev_counters WHERE user_id=$1", acct.user).Scan(&floor); err != nil {
			t.Fatal(err)
		}
		// The change log is gapless from the floor: floor + retained == counter.
		logRows, err := f.db.Pool().Query(ctx, "SELECT rev FROM changes WHERE user_id=$1 ORDER BY rev", acct.user)
		if err != nil {
			t.Fatal(err)
		}
		revs := []int64{}
		for logRows.Next() {
			var rev int64
			if err := logRows.Scan(&rev); err != nil {
				t.Fatal(err)
			}
			revs = append(revs, rev)
		}
		logRows.Close()
		for i, rev := range revs {
			if rev != floor+int64(i+1) {
				t.Fatalf("user %d: change rev gap/duplicate: position %d has rev %d, want %d", acct.user, i, rev, floor+int64(i+1))
			}
		}
		var counter int64
		if err := f.db.Pool().QueryRow(ctx, "SELECT value FROM rev_counters WHERE user_id=$1", acct.user).Scan(&counter); err != nil {
			t.Fatal(err)
		}
		if floor+int64(len(revs)) != counter {
			t.Fatalf("user %d: floor %d + retained %d != counter %d: allocation not gapless", acct.user, floor, len(revs), counter)
		}

		client := syncmodel.NewClient(syncmodel.Revision{Generation: gen, Rev: uint64(floor)})
		cursor := syncmodel.Revision{Generation: gen, Rev: uint64(floor)}
		for {
			page, err := svc.Changes(ctx, acct.actor, cursor, 1000)
			if err != nil {
				t.Fatal(err)
			}
			changes := make([]syncmodel.Change, 0, len(page.Changes))
			for _, rec := range page.Changes {
				ch := syncmodel.Change{Rev: rec.Rev, Type: rec.Type}
				if err := json.Unmarshal(rec.Payload, &ch); err != nil {
					t.Fatalf("decode change payload rev %d: %v", rec.Rev, err)
				}
				changes = append(changes, ch)
			}
			if len(changes) > 0 {
				if err := client.ApplyPage(changes, page.Next); err != nil {
					t.Fatalf("user %d: replay page at %+v: %v", acct.user, cursor, err)
				}
			}
			cursor = page.Next
			if len(page.Changes) < 1000 {
				break
			}
		}

		stateRows, err := f.db.Pool().Query(ctx, `SELECT st.principal_id, st.entry_id FROM entry_state st JOIN entries e ON e.id=st.entry_id WHERE e.deleted_at IS NULL AND st.principal_id=$1`, acct.principal)
		if err != nil {
			t.Fatal(err)
		}
		type pair struct{ p, e int64 }
		pairs := []pair{}
		for stateRows.Next() {
			var p, e int64
			if err := stateRows.Scan(&p, &e); err != nil {
				t.Fatal(err)
			}
			pairs = append(pairs, pair{p, e})
		}
		stateRows.Close()
		compared := 0
		for _, k := range pairs {
			entry, known := client.Entry(syncmodel.ID(k.e))
			if !known || entry.Deleted {
				continue // created before the retained floor or tombstoned
			}
			server, err := store.LoadState(ctx, f.db.Pool(), k.p, k.e)
			if err != nil {
				t.Fatal(err)
			}
			replayed := client.State(syncmodel.ID(k.p), syncmodel.ID(k.e))
			if server != replayed {
				t.Fatalf("user %d principal %d entry %d: stored %+v != replayed %+v", acct.user, k.p, k.e, server, replayed)
			}
			compared++
		}
		t.Logf("user %d: %d seqs, %d retained events (floor %d, counter %d), %d live state rows, %d compared, replay matches stored state", acct.user, len(seqs), len(revs), floor, counter, len(pairs), compared)
	}
}
