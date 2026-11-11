//go:build sqlite_fts5

package pipeline

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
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
	if claimed, err := claimSessionForMemorizer(ctx, db, "already-maintained"); err != nil || !claimed {
		t.Fatalf("claimSessionForMemorizer() = (%v, %v), want (true, nil)", claimed, err)
	}

	ids, err := sessionsNeedingMemorizer(ctx, db, settle)
	if err != nil {
		t.Fatalf("sessionsNeedingMemorizer() error = %v", err)
	}

	if len(ids) != 1 || ids[0] != "settled-unmaintained" {
		t.Errorf("sessionsNeedingMemorizer() = %v, want [settled-unmaintained]", ids)
	}
}

func TestClaimSessionForMaintenance_OnlyOneClaimWins(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	seedSessionWithTurn(t, db, "race", time.Minute)

	first, err := claimSessionForMemorizer(ctx, db, "race")
	if err != nil || !first {
		t.Fatalf("first claim = (%v, %v), want (true, nil)", first, err)
	}
	second, err := claimSessionForMemorizer(ctx, db, "race")
	if err != nil || second {
		t.Fatalf("second claim = (%v, %v), want (false, nil)", second, err)
	}
}

func TestReleaseSessionClaim_AllowsReclaim(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	seedSessionWithTurn(t, db, "retry", time.Minute)

	if claimed, err := claimSessionForMemorizer(ctx, db, "retry"); err != nil || !claimed {
		t.Fatalf("initial claim = (%v, %v), want (true, nil)", claimed, err)
	}
	releaseSessionClaim(ctx, db, "retry")

	claimed, err := claimSessionForMemorizer(ctx, db, "retry")
	if err != nil || !claimed {
		t.Errorf("claim after release = (%v, %v), want (true, nil)", claimed, err)
	}
}

// With pipeline.skip_eval_memorizer set, a session of an eval presence is
// left alone (no claim, no transcript, no model call); other presences are
// still maintained.
func TestMemorizerIngest_SkipEvalMemorizer(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{Pipeline: config.PipelineConfig{SkipEvalMemorizer: true}}
	ingest := func(db *data.DB, root, sessionID string) error {
		return memorizerIngest(ctx, sessionID, cfg, root,
			data.NewConversationRepo(db), data.NewMemoromePageRepo(db),
			data.NewMemoromeLogRepo(db), data.NewPresenceRepo(db), nil, nil)
	}

	t.Run("eval presence is skipped", func(t *testing.T) {
		db := newTestDB(t)
		seedSessionWithTurn(t, db, "eval-session", time.Minute)
		if _, err := db.Exec(ctx, `UPDATE presences SET kind = 'eval'`); err != nil {
			t.Fatalf("set kind: %v", err)
		}
		root := t.TempDir()
		if err := ingest(db, root, "eval-session"); err != nil {
			t.Fatalf("memorizerIngest() error = %v, want nil", err)
		}
		var maintained *int64
		if err := db.QueryRow(ctx, `SELECT maintained_at FROM sessions WHERE id = 'eval-session'`).Scan(&maintained); err != nil {
			t.Fatalf("read session: %v", err)
		}
		if maintained != nil {
			t.Errorf("eval session was claimed (maintained_at = %d)", *maintained)
		}
		if m, _ := filepath.Glob(filepath.Join(root, "*", "raw", "transcripts", "*")); len(m) != 0 {
			t.Errorf("transcript written for an eval session: %v", m)
		}
	})

	t.Run("real presence is still maintained", func(t *testing.T) {
		db := newTestDB(t)
		seedSessionWithTurn(t, db, "real-session", time.Minute)
		root := t.TempDir()
		// No embedder or model is wired, so the ingest fails after it has
		// claimed the session and written the transcript; reaching that
		// point is what shows it was not skipped.
		_ = ingest(db, root, "real-session")
		if m, _ := filepath.Glob(filepath.Join(root, "*", "raw", "transcripts", "session-real-session.md")); len(m) != 1 {
			t.Errorf("real session was skipped: transcripts = %v", m)
		}
	})
}

func TestMemorizerIngest_MissingSlugReleasesClaim(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	const sessionID = "no-slug"
	const presenceID = "11111111-1111-1111-1111-111111111111"
	const donorID = "00000000-0000-0000-0000-000000000001"

	if _, err := db.Exec(ctx, `INSERT INTO users (id, display_name) VALUES (?, 'system') ON CONFLICT (id) DO NOTHING`, donorID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO donors (id, user_id) VALUES (?, ?) ON CONFLICT (id) DO NOTHING`, donorID, donorID); err != nil {
		t.Fatalf("seed donor: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO presences (id, donor_id, display_name, slug) VALUES (?, ?, 'Test Donor', '')`, presenceID, donorID); err != nil {
		t.Fatalf("seed presence: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO sessions (id, presence_id) VALUES (?, ?)`, sessionID, presenceID); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	createdAt := time.Now().Add(-time.Minute).Unix()
	if _, err := db.Exec(ctx,
		`INSERT INTO conversations (id, session_id, presence_id, mode, role, content_text, created_at) VALUES (?, ?, ?, 'donation', 'donor', 'hello', ?)`,
		sessionID+"-turn", sessionID, presenceID, createdAt,
	); err != nil {
		t.Fatalf("seed turn: %v", err)
	}

	err := memorizerIngest(ctx, sessionID, &config.Config{}, t.TempDir(),
		data.NewConversationRepo(db),
		data.NewMemoromePageRepo(db),
		data.NewMemoromeLogRepo(db),
		data.NewPresenceRepo(db),
		nil,
		nil,
	)
	if err == nil {
		t.Fatal("expected error when presence has no slug")
	}

	ids, err := sessionsNeedingMemorizer(ctx, db, 30*time.Second)
	if err != nil {
		t.Fatalf("sessionsNeedingMemorizer: %v", err)
	}
	found := false
	for _, id := range ids {
		if id == sessionID {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("failed ingest left session un-retryable; sessionsNeedingMemorizer() = %v, want %q present", ids, sessionID)
	}
}
