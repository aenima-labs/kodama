package pipeline

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

// newTestDB opens a throwaway SQLite DB with the real schema applied, so
// these tests exercise the actual SQL (including the sessions.maintained_at
// migration) rather than a mock.
func newTestDB(t *testing.T) *data.DB {
	t.Helper()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama-test.db"))
	if err != nil {
		t.Fatalf("OpenSQLite() error = %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

// seedSessionWithTurn inserts a minimal presence + session + one conversation
// turn, backdating created_at by ageAgo so settle-window logic can be tested.
func seedSessionWithTurn(t *testing.T, db *data.DB, sessionID string, ageAgo time.Duration) {
	t.Helper()
	ctx := context.Background()
	const presenceID = "11111111-1111-1111-1111-111111111111"
	const donorID = "00000000-0000-0000-0000-000000000001"

	if _, err := db.Exec(ctx, `INSERT INTO users (id, display_name) VALUES (?, 'system') ON CONFLICT (id) DO NOTHING`, donorID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO donors (id, user_id) VALUES (?, ?) ON CONFLICT (id) DO NOTHING`, donorID, donorID); err != nil {
		t.Fatalf("seed donor: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO presences (id, donor_id, display_name, slug) VALUES (?, ?, 'Test Donor', ?) ON CONFLICT (id) DO NOTHING`, presenceID, donorID, "test-"+sessionID); err != nil {
		t.Fatalf("seed presence: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO sessions (id, presence_id) VALUES (?, ?)`, sessionID, presenceID); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	createdAt := time.Now().Add(-ageAgo).Unix()
	if _, err := db.Exec(ctx,
		`INSERT INTO conversations (id, session_id, presence_id, mode, role, content_text, created_at) VALUES (?, ?, ?, 'donation', 'donor', 'hello', ?)`,
		sessionID+"-turn", sessionID, presenceID, createdAt,
	); err != nil {
		t.Fatalf("seed turn: %v", err)
	}
}

func TestSessionsNeedingMaintenance_ExcludesRecentAndAlreadyMaintained(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	settle := 30 * time.Second

	seedSessionWithTurn(t, db, "settled-unmaintained", time.Minute)
	seedSessionWithTurn(t, db, "too-recent", 5*time.Second)
	seedSessionWithTurn(t, db, "already-maintained", time.Minute)
	if claimed, err := claimSessionForMaintenance(ctx, db, "already-maintained"); err != nil || !claimed {
		t.Fatalf("claimSessionForMaintenance() = (%v, %v), want (true, nil)", claimed, err)
	}

	ids, err := sessionsNeedingMaintenance(ctx, db, settle)
	if err != nil {
		t.Fatalf("sessionsNeedingMaintenance() error = %v", err)
	}

	if len(ids) != 1 || ids[0] != "settled-unmaintained" {
		t.Errorf("sessionsNeedingMaintenance() = %v, want [settled-unmaintained]", ids)
	}
}

func TestClaimSessionForMaintenance_OnlyOneClaimWins(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	seedSessionWithTurn(t, db, "race", time.Minute)

	first, err := claimSessionForMaintenance(ctx, db, "race")
	if err != nil || !first {
		t.Fatalf("first claim = (%v, %v), want (true, nil)", first, err)
	}
	second, err := claimSessionForMaintenance(ctx, db, "race")
	if err != nil || second {
		t.Fatalf("second claim = (%v, %v), want (false, nil)", second, err)
	}
}

func TestReleaseSessionClaim_AllowsReclaim(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	seedSessionWithTurn(t, db, "retry", time.Minute)

	if claimed, err := claimSessionForMaintenance(ctx, db, "retry"); err != nil || !claimed {
		t.Fatalf("initial claim = (%v, %v), want (true, nil)", claimed, err)
	}
	releaseSessionClaim(ctx, db, "retry")

	claimed, err := claimSessionForMaintenance(ctx, db, "retry")
	if err != nil || !claimed {
		t.Errorf("claim after release = (%v, %v), want (true, nil)", claimed, err)
	}
}
