//go:build sqlite_fts5

package data_test

import (
	"context"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

func TestThoughtStore_ClaimIsHandedOutOncePerTurn(t *testing.T) {
	db := openTestDB(t)
	store := data.NewThoughtRepo(db)
	ctx := context.Background()

	first, ok, err := store.Claim(ctx, "conv-1", "recall.semantic", 2)
	if err != nil || !ok {
		t.Fatalf("first claim: ok=%v err=%v", ok, err)
	}
	if first.Generation != 1 || first.TurnSeq != 2 {
		t.Fatalf("first claim = %+v, want generation 1 for turn 2", first)
	}
	if _, ok, err := store.Claim(ctx, "conv-1", "recall.semantic", 2); err != nil || ok {
		t.Fatalf("second claim for the same turn: ok=%v err=%v, want refused", ok, err)
	}
	if _, ok, err := store.Claim(ctx, "conv-1", "recall.semantic", 1); err != nil || ok {
		t.Fatalf("claim for an older turn: ok=%v err=%v, want refused", ok, err)
	}
	next, ok, err := store.Claim(ctx, "conv-1", "recall.semantic", 3)
	if err != nil || !ok || next.Generation != 2 {
		t.Fatalf("claim for a later turn = %+v ok=%v err=%v, want generation 2", next, ok, err)
	}
	// Keys are independent: another kind and another conversation start at 1.
	other, ok, err := store.Claim(ctx, "conv-1", "topics", 2)
	if err != nil || !ok || other.Generation != 1 {
		t.Fatalf("claim on another kind = %+v ok=%v err=%v", other, ok, err)
	}
	other, ok, err = store.Claim(ctx, "conv-2", "recall.semantic", 2)
	if err != nil || !ok || other.Generation != 1 {
		t.Fatalf("claim on another conversation = %+v ok=%v err=%v", other, ok, err)
	}
}

func TestThoughtStore_RunningJobDoesNotHideTheReadySnapshot(t *testing.T) {
	db := openTestDB(t)
	store := data.NewThoughtRepo(db)
	ctx := context.Background()

	if _, ok, err := store.Latest(ctx, "conv-1", "recall.semantic"); err != nil || ok {
		t.Fatalf("latest on an empty board: ok=%v err=%v", ok, err)
	}
	claim, _, err := store.Claim(ctx, "conv-1", "recall.semantic", 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Latest(ctx, "conv-1", "recall.semantic"); err != nil || ok {
		t.Fatalf("a claimed but unwritten thought must not read as ready: ok=%v err=%v", ok, err)
	}
	expires := time.Now().Add(time.Minute).Truncate(time.Second)
	if ok, err := store.Complete(ctx, claim, 80, "hits: []\n", expires); err != nil || !ok {
		t.Fatalf("complete: ok=%v err=%v", ok, err)
	}
	// A newer job is claimed and still running. The reader keeps seeing the
	// snapshot for turn 2.
	if _, ok, err := store.Claim(ctx, "conv-1", "recall.semantic", 3); err != nil || !ok {
		t.Fatalf("claim turn 3: ok=%v err=%v", ok, err)
	}
	got, ok, err := store.Latest(ctx, "conv-1", "recall.semantic")
	if err != nil || !ok {
		t.Fatalf("latest: ok=%v err=%v", ok, err)
	}
	if got.Generation != 1 || got.BasedOnTurnSeq != 2 || got.Status != data.ThoughtReady ||
		got.Priority != 80 || got.Body != "hits: []\n" || !got.ExpiresAt.Equal(expires) {
		t.Fatalf("latest = %+v", got)
	}
}

func TestThoughtStore_OlderJobCannotOverwriteANewerSnapshot(t *testing.T) {
	db := openTestDB(t)
	store := data.NewThoughtRepo(db)
	ctx := context.Background()

	slow, _, err := store.Claim(ctx, "conv-1", "recall.semantic", 2)
	if err != nil {
		t.Fatal(err)
	}
	fast, _, err := store.Claim(ctx, "conv-1", "recall.semantic", 3)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := store.Complete(ctx, fast, 0, "turn: 3\n", time.Time{}); err != nil || !ok {
		t.Fatalf("complete newer: ok=%v err=%v", ok, err)
	}
	if ok, err := store.Complete(ctx, slow, 0, "turn: 2\n", time.Time{}); err != nil || ok {
		t.Fatalf("complete older after newer: ok=%v err=%v, want refused", ok, err)
	}
	if ok, err := store.Complete(ctx, fast, 0, "turn: 3 again\n", time.Time{}); err != nil || ok {
		t.Fatalf("completing a claim twice: ok=%v err=%v, want refused", ok, err)
	}
	got, _, err := store.Latest(ctx, "conv-1", "recall.semantic")
	if err != nil {
		t.Fatal(err)
	}
	if got.BasedOnTurnSeq != 3 || got.Body != "turn: 3\n" || !got.ExpiresAt.IsZero() {
		t.Fatalf("latest = %+v, want the turn-3 snapshot with no expiry", got)
	}
}
