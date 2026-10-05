package data_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

func TestHandoffAndDeviceToken(t *testing.T) {
	ctx := context.Background()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	expires := time.Now().Add(5 * time.Minute)
	if err := data.CreateHandoff(ctx, db, "hid", "ABC123XY", "donor", expires); err != nil {
		t.Fatal(err)
	}
	h, err := data.GetHandoffByCode(ctx, db, "ABC123XY")
	if err != nil {
		t.Fatal(err)
	}
	if h.Status != data.HandoffPending {
		t.Fatalf("status = %q", h.Status)
	}

	raw := "tokensecret"
	if err := data.InsertDeviceToken(ctx, db, "tid", raw, "donor"); err != nil {
		t.Fatal(err)
	}
	if err := data.CompleteHandoff(ctx, db, "hid", raw); err != nil {
		t.Fatal(err)
	}
	h, err = data.GetHandoff(ctx, db, "hid")
	if err != nil {
		t.Fatal(err)
	}
	if h.Status != data.HandoffCompleted || h.IssuedToken != raw {
		t.Fatalf("completed handoff = %+v", h)
	}
	if err := data.ConsumeHandoff(ctx, db, "hid"); err != nil {
		t.Fatal(err)
	}
	h, _ = data.GetHandoff(ctx, db, "hid")
	if h.Status != data.HandoffConsumed || h.IssuedToken != "" {
		t.Fatalf("consumed handoff = %+v", h)
	}

	role, err := data.LookupDeviceTokenRole(ctx, db, raw)
	if err != nil || role != "donor" {
		t.Fatalf("lookup role = %q err=%v", role, err)
	}
	if _, err := data.LookupDeviceTokenRole(ctx, db, "nope"); err != data.ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
