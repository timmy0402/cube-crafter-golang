package postgres

import (
	"errors"
	"testing"
)

func TestWithTx(t *testing.T) {
	c := newTestClient(t)
	errFail := errors.New("fail")

	// Rolled back: fn returns an error.
	err := c.WithTx(t.Context(), func(tx *Client) error {
		if _, err := tx.EnsureUser(t.Context(), 1, "rolled back"); err != nil {
			return err
		}
		return errFail
	})
	if !errors.Is(err, errFail) {
		t.Fatalf("WithTx = %v, want fn's error", err)
	}
	if _, ok, _ := c.GetUser(t.Context(), 1); ok {
		t.Fatal("user written in a rolled-back transaction exists")
	}

	// Committed: fn returns nil. A nested WithTx that fails rolls back only
	// its own writes.
	err = c.WithTx(t.Context(), func(tx *Client) error {
		if _, err := tx.EnsureUser(t.Context(), 2, "committed"); err != nil {
			return err
		}
		nestedErr := tx.WithTx(t.Context(), func(inner *Client) error {
			if _, err := inner.EnsureUser(t.Context(), 3, "savepoint"); err != nil {
				return err
			}
			return errFail
		})
		if !errors.Is(nestedErr, errFail) {
			t.Errorf("nested WithTx = %v, want fn's error", nestedErr)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithTx = %v, want nil", err)
	}
	if _, ok, _ := c.GetUser(t.Context(), 2); !ok {
		t.Fatal("user written in a committed transaction is missing")
	}
	if _, ok, _ := c.GetUser(t.Context(), 3); ok {
		t.Fatal("user written in a rolled-back savepoint exists")
	}
}
