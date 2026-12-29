package syncmodel

import (
	"errors"
	"testing"
)

func TestApplyPageRejectsDuplicateRevisionAtomically(t *testing.T) {
	c := NewClient(Revision{Generation: "g1"})
	changes := []Change{
		{Rev: 1, Entry: &Entry{ID: 1, SubscriptionID: 1, Seq: 1, Rev: 1}},
		{Rev: 1, Entry: &Entry{ID: 2, SubscriptionID: 1, Seq: 2, Rev: 1}},
	}
	err := c.ApplyPage(changes, Revision{Generation: "g1", Rev: 1})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("ApplyPage error = %v, want ErrInvalid", err)
	}
	if c.Cursor().Rev != 0 {
		t.Fatalf("cursor advanced to %+v after rejected page", c.Cursor())
	}
	if _, ok := c.Entry(1); ok {
		t.Fatal("first duplicate was applied")
	}
	if _, ok := c.Entry(2); ok {
		t.Fatal("second duplicate was applied")
	}
}
