package service

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/clientip"
	"github.com/L-K-M/Earnest/internal/store/storetest"
)

// The login/device counters are keyed by the client address. With IPv6 an
// outsider rotating interface identifiers has unlimited addresses; grouped to
// the /64 by clientip, 50,000 addresses in one /64 must leave two counter
// entries (one per username, one per bucket), not 50,000.
func TestLoginAttemptsGroupedPerIPv6Slash64(t *testing.T) {
	db := storetest.NewTemplate(t).New(t)
	a := NewAuth(db, time.Now, []byte(strings.Repeat("k", 32)))
	const n = 50000
	for i := 1; i <= n; i++ {
		r := httptest.NewRequest("POST", "/v1/session/login", nil)
		r.RemoteAddr = fmt.Sprintf("[2001:db8:abcd:12:%x::1]:51234", i)
		key, ok := clientip.Key(r)
		if !ok {
			t.Fatal("no client key for IPv6 peer")
		}
		if a.startLogin("victim", key) {
			a.finishLogin("victim", key, loginFailed)
		}
	}
	a.mu.Lock()
	entries := len(a.attempts)
	a.mu.Unlock()
	t.Logf("attempts map after %d addresses in one /64: %d entries", n, entries)
	if entries > 3 {
		t.Fatalf("attempts map = %d entries, want <= 3 (username + /64 bucket + in-flight); IPv6 addresses must be grouped", entries)
	}
}
