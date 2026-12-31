package service

import (
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/store/storetest"
)

func TestRetainSessionsDeletesOnlyExpired(t *testing.T) {
	f := newCoreFixture(t, storetest.NewTemplate(t))
	ctx := t.Context()
	now := time.Now().UTC()
	oldHash := make([]byte, 32)
	oldHash[0] = 1
	newHash := make([]byte, 32)
	newHash[0] = 2
	csrf := make([]byte, 32)
	for _, row := range []struct {
		hash             []byte
		created, expires time.Time
	}{
		{oldHash, now.Add(-2 * time.Hour), now.Add(-time.Hour)},
		{newHash, now.Add(-2 * time.Hour), now.Add(time.Hour)},
	} {
		if _, err := f.db.Pool().Exec(ctx, `INSERT INTO sessions(id_hash,principal_id,csrf_secret,created_at,expires_at) VALUES($1,$2,$3,$4,$5)`, row.hash, f.a.PrincipalID, csrf, row.created, row.expires); err != nil {
			t.Fatal(err)
		}
	}
	n, err := f.s.RetainSessions(ctx, now)
	if err != nil || n != 1 {
		t.Fatalf("RetainSessions = %d, %v; want 1", n, err)
	}
	var oldCount, newCount int
	if err := f.db.Pool().QueryRow(ctx, "SELECT count(*) FILTER (WHERE id_hash=$1), count(*) FILTER (WHERE id_hash=$2) FROM sessions", oldHash, newHash).Scan(&oldCount, &newCount); err != nil {
		t.Fatal(err)
	}
	if oldCount != 0 || newCount != 1 {
		t.Fatalf("sessions left: expired %d, live %d", oldCount, newCount)
	}
}
