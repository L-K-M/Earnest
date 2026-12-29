package syncmodel

import "testing"

func deletedStateClient() *Client {
	c := NewClient(Revision{Generation: "g1"})
	c.MergeEntry(Entry{ID: 1, SubscriptionID: 1, Seq: 1, Rev: 1})
	for _, principal := range []ID{1, 9} {
		state := InitialState(principal, 1)
		state.Seen = Register{Value: SeenValue, Rev: 1}
		state.StateRev = 1
		c.MergeState(state)
	}
	return c
}

func requireDeletedStatesRemoved(t *testing.T, c *Client) {
	t.Helper()
	for key := range c.states {
		if key.entry == 1 {
			t.Fatalf("deleted entry retained state for principal %d", key.principal)
		}
	}
}

func TestMergeEntryDeletionDiscardsStates(t *testing.T) {
	c := deletedStateClient()
	c.MergeEntry(Entry{ID: 1, SubscriptionID: 1, Seq: 1, Rev: 2, Deleted: true})
	requireDeletedStatesRemoved(t, c)
	if entry, ok := c.Entry(1); !ok || !entry.Deleted {
		t.Fatalf("entry was not tombstoned: %+v", entry)
	}
}

func TestAcknowledgeGoneDiscardsStates(t *testing.T) {
	c := deletedStateClient()
	err := c.Acknowledge("g1", []Result{{OpID: "gone", Status: Gone, State: InitialState(1, 1)}})
	if err != nil {
		t.Fatal(err)
	}
	requireDeletedStatesRemoved(t, c)
	if entry, ok := c.Entry(1); !ok || !entry.Deleted {
		t.Fatalf("entry was not tombstoned: %+v", entry)
	}
}

func TestStaleEntryDeletionPreservesLiveState(t *testing.T) {
	c := deletedStateClient()
	c.MergeEntry(Entry{ID: 1, SubscriptionID: 1, Seq: 1, Rev: 2})
	c.MergeEntry(Entry{ID: 1, SubscriptionID: 1, Seq: 1, Rev: 1, Deleted: true})
	if entry, ok := c.Entry(1); !ok || entry.Deleted {
		t.Fatalf("stale deletion replaced live entry: %+v", entry)
	}
	if len(c.states) != 2 {
		t.Fatalf("stale deletion discarded live states: %+v", c.states)
	}
}

func TestAcknowledgeDoesNotRestoreDeletedEntryState(t *testing.T) {
	c := deletedStateClient()
	c.MergeEntry(Entry{ID: 1, SubscriptionID: 1, Seq: 1, Rev: 2, Deleted: true})
	late := InitialState(1, 1)
	late.Seen = Register{Value: SeenValue, Rev: 3}
	late.StateRev = 3
	if err := c.Acknowledge("g1", []Result{{OpID: "late", Status: Applied, State: late}}); err != nil {
		t.Fatal(err)
	}
	requireDeletedStatesRemoved(t, c)
}

func TestAcknowledgeDoesNotCreateUnknownEntryState(t *testing.T) {
	c := NewClient(Revision{Generation: "g1"})
	state := InitialState(1, 99)
	state.Seen = Register{Value: SeenValue, Rev: 3}
	state.StateRev = 3
	if err := c.Acknowledge("g1", []Result{{OpID: "late", Status: Applied, State: state}}); err != nil {
		t.Fatal(err)
	}
	if len(c.states) != 0 {
		t.Fatalf("unknown entry acquired state: %+v", c.states)
	}
}
