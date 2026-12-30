package catalog

import (
	"context"
	"os"
	"testing"
	"time"
)

// A service that starts must not wait for, or deadlock with, one that is
// writing: opening a catalog whose schema is current takes no table lock.
func TestOpen_CurrentSchemaTakesNoTableLock(t *testing.T) {
	url := os.Getenv("KODAMA_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("KODAMA_TEST_POSTGRES_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	first, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()

	tx, err := first.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `LOCK TABLE eval_runs IN ROW EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}

	openCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	second, err := Open(openCtx, url)
	if err != nil {
		t.Fatalf("open while another writes: %v", err)
	}
	second.Close()
}
