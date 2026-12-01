package pipeline

import (
	"context"
	"fmt"
	"testing"
)

// A job this process gave up on stays out of the backfill, and does not
// crowd out the jobs behind it.
func TestBackfillSkipsGivenUpJobs(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE backfill_ids (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	for i := range embedBackfillBatch + 2 {
		if _, err := db.Exec(ctx, `INSERT INTO backfill_ids (id) VALUES (?)`, fmt.Sprintf("id-%03d", i)); err != nil {
			t.Fatal(err)
		}
	}
	const q = `SELECT id FROM backfill_ids ORDER BY id LIMIT ?`

	embedGaveUp.Store("id-000", struct{}{})
	embedGaveUp.Store("id-001", struct{}{})
	t.Cleanup(func() {
		embedGaveUp.Delete("id-000")
		embedGaveUp.Delete("id-001")
	})

	ids, err := listNullEmbeddingIDs(ctx, db, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != embedBackfillBatch {
		t.Fatalf("got %d ids, want a full batch of %d", len(ids), embedBackfillBatch)
	}
	for _, id := range ids {
		if id == "id-000" || id == "id-001" {
			t.Fatalf("backfill republished %s, which was given up on", id)
		}
	}
	if last := ids[len(ids)-1]; last != fmt.Sprintf("id-%03d", embedBackfillBatch+1) {
		t.Fatalf("last id %s; the batch should reach past the skipped ones", last)
	}
}
