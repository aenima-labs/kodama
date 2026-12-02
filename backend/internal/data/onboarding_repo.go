package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aenimalabs/kodama/internal/onboarding"
)

// OnboardingStateRepo implements onboarding.StateStore over SQLite.
type OnboardingStateRepo struct{ d *DB }

func NewOnboardingStateRepo(d *DB) *OnboardingStateRepo { return &OnboardingStateRepo{d: d} }

func (r *OnboardingStateRepo) GetState(ctx context.Context, presenceID string) (onboarding.State, bool, error) {
	var st onboarding.State
	var updatedAt int64
	err := r.d.QueryRow(ctx,
		`SELECT presence_id, graph_version, section, updated_at FROM onboarding_state WHERE presence_id = ?`,
		presenceID,
	).Scan(&st.PresenceID, &st.GraphVersion, &st.Section, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return onboarding.State{}, false, nil
	}
	if err != nil {
		return onboarding.State{}, false, fmt.Errorf("get onboarding state: %w", err)
	}
	st.UpdatedAt = unixToTime(updatedAt)
	return st, true, nil
}

func (r *OnboardingStateRepo) SetState(ctx context.Context, st onboarding.State) error {
	_, err := r.d.Exec(ctx, `
		INSERT INTO onboarding_state (presence_id, graph_version, section, updated_at)
		VALUES (?, ?, ?, unixepoch('now'))
		ON CONFLICT (presence_id) DO UPDATE SET
			graph_version = excluded.graph_version,
			section       = excluded.section,
			updated_at    = excluded.updated_at`,
		st.PresenceID, st.GraphVersion, st.Section,
	)
	if err != nil {
		return fmt.Errorf("set onboarding state: %w", err)
	}
	return nil
}

// OnboardingStackRepo implements onboarding.StackStore over SQLite.
type OnboardingStackRepo struct{ d *DB }

func NewOnboardingStackRepo(d *DB) *OnboardingStackRepo { return &OnboardingStackRepo{d: d} }

func (r *OnboardingStackRepo) GetStack(ctx context.Context, presenceID string) ([]string, error) {
	rows, err := r.d.Query(ctx,
		`SELECT node_id FROM onboarding_stack WHERE presence_id = ? ORDER BY depth ASC`,
		presenceID,
	)
	if err != nil {
		return nil, fmt.Errorf("get onboarding stack: %w", err)
	}
	defer rows.Close()

	var stack []string
	for rows.Next() {
		var nodeID string
		if err := rows.Scan(&nodeID); err != nil {
			return nil, fmt.Errorf("scan onboarding stack row: %w", err)
		}
		stack = append(stack, nodeID)
	}
	return stack, rows.Err()
}

// SetStack replaces the whole stack for presenceID inside one transaction —
// see the StackStore interface doc for why a whole-stack replace, rather
// than incremental push/pop statements, is the deliberate contract.
func (r *OnboardingStackRepo) SetStack(ctx context.Context, presenceID string, nodeIDs []string) error {
	tx, err := r.d.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin stack tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	if _, err := tx.ExecContext(ctx, `DELETE FROM onboarding_stack WHERE presence_id = ?`, presenceID); err != nil {
		return fmt.Errorf("clear onboarding stack: %w", err)
	}
	for depth, nodeID := range nodeIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO onboarding_stack (presence_id, depth, node_id) VALUES (?, ?, ?)`,
			presenceID, depth, nodeID,
		); err != nil {
			return fmt.Errorf("insert onboarding stack frame %d: %w", depth, err)
		}
	}
	return tx.Commit()
}

// OnboardingFactRepo implements onboarding.FactStore over SQLite.
type OnboardingFactRepo struct{ d *DB }

func NewOnboardingFactRepo(d *DB) *OnboardingFactRepo { return &OnboardingFactRepo{d: d} }

func (r *OnboardingFactRepo) RecordFact(ctx context.Context, presenceID, sessionID, key, value, source string) error {
	_, err := r.d.Exec(ctx, `
		INSERT INTO onboarding_facts (presence_id, session_id, key, value, source)
		VALUES (?, ?, ?, ?, ?)`,
		presenceID, sessionID, key, value, source,
	)
	if err != nil {
		return fmt.Errorf("record onboarding fact: %w", err)
	}
	return nil
}

// GetFacts resolves the latest value per key via a self-join against the
// per-key max(recorded_at) — idx_onboarding_facts_latest keeps this an
// indexed lookup rather than a full scan.
func (r *OnboardingFactRepo) GetFacts(ctx context.Context, presenceID string) (onboarding.Facts, error) {
	rows, err := r.d.Query(ctx, `
		SELECT f.key, f.value
		FROM onboarding_facts f
		JOIN (
			SELECT key, MAX(recorded_at) AS max_recorded_at, MAX(id) AS max_id
			FROM onboarding_facts
			WHERE presence_id = ?
			GROUP BY key
		) latest ON latest.key = f.key AND latest.max_id = f.id
		WHERE f.presence_id = ?`,
		presenceID, presenceID,
	)
	if err != nil {
		return nil, fmt.Errorf("get onboarding facts: %w", err)
	}
	defer rows.Close()

	facts := onboarding.Facts{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("scan onboarding fact row: %w", err)
		}
		facts[key] = value
	}
	return facts, rows.Err()
}

// OnboardingVisitRepo implements onboarding.VisitStore over SQLite.
type OnboardingVisitRepo struct{ d *DB }

func NewOnboardingVisitRepo(d *DB) *OnboardingVisitRepo { return &OnboardingVisitRepo{d: d} }

func (r *OnboardingVisitRepo) EnterNode(ctx context.Context, presenceID, sessionID, nodeID, section string) error {
	_, err := r.d.Exec(ctx, `
		INSERT INTO onboarding_node_visits (presence_id, session_id, section, node_id)
		VALUES (?, ?, ?, ?)`,
		presenceID, sessionID, section, nodeID,
	)
	if err != nil {
		return fmt.Errorf("enter onboarding node: %w", err)
	}
	return nil
}

// ExitNode closes the most recently opened (exited_at IS NULL) visit row for
// (presenceID, nodeID) — see the VisitStore interface doc for why this
// avoids needing a visit-id handle threaded through the engine.
func (r *OnboardingVisitRepo) ExitNode(ctx context.Context, presenceID, nodeID string, outcome onboarding.VisitOutcome) error {
	_, err := r.d.Exec(ctx, `
		UPDATE onboarding_node_visits
		SET exited_at = unixepoch('now'), outcome = ?
		WHERE id = (
			SELECT id FROM onboarding_node_visits
			WHERE presence_id = ? AND node_id = ? AND exited_at IS NULL
			ORDER BY entered_at DESC LIMIT 1
		)`,
		string(outcome), presenceID, nodeID,
	)
	if err != nil {
		return fmt.Errorf("exit onboarding node: %w", err)
	}
	return nil
}

// SectionDuration is one section's aggregated time-on-task for a presence,
// derived entirely from onboarding_node_visits — no separate counter table,
// per the design goal in docs/03-architecture.md "Onboarding graph" (traversal
// and timing are first-class rows, not something reconstructed by an ETL job
// from opaque history, as social-pro's onboarding funnel analytics were).
type SectionDuration struct {
	Section    string
	Seconds    int64
	VisitCount int
}

// SectionDurations sums closed (exited_at IS NOT NULL) visit durations per
// section for presenceID — "how much time was spent on stage X" answered
// directly from the persisted visit log. Open (in-progress) visits are
// excluded since their duration isn't final yet; call this for a completed
// or paused journey, not to time a currently-active node (use Frontier for
// that).
func (r *OnboardingVisitRepo) SectionDurations(ctx context.Context, presenceID string) ([]SectionDuration, error) {
	rows, err := r.d.Query(ctx, `
		SELECT section, SUM(exited_at - entered_at) AS seconds, COUNT(*) AS visits
		FROM onboarding_node_visits
		WHERE presence_id = ? AND exited_at IS NOT NULL
		GROUP BY section
		ORDER BY MIN(entered_at) ASC`,
		presenceID,
	)
	if err != nil {
		return nil, fmt.Errorf("onboarding section durations: %w", err)
	}
	defer rows.Close()

	var out []SectionDuration
	for rows.Next() {
		var sd SectionDuration
		if err := rows.Scan(&sd.Section, &sd.Seconds, &sd.VisitCount); err != nil {
			return nil, fmt.Errorf("scan onboarding section duration: %w", err)
		}
		out = append(out, sd)
	}
	return out, rows.Err()
}

// OnboardingResponseRepo implements onboarding.ResponseStore over SQLite.
type OnboardingResponseRepo struct{ d *DB }

func NewOnboardingResponseRepo(d *DB) *OnboardingResponseRepo { return &OnboardingResponseRepo{d: d} }

func (r *OnboardingResponseRepo) RecordResponse(ctx context.Context, presenceID, instrumentID, itemID, response, source, sessionID string) error {
	_, err := r.d.Exec(ctx, `
		INSERT INTO questionnaire_responses (presence_id, instrument_id, item_id, response, source, session_id)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (presence_id, instrument_id, item_id) DO UPDATE SET
			response   = excluded.response,
			source     = excluded.source,
			session_id = excluded.session_id,
			recorded_at = unixepoch('now')`,
		presenceID, instrumentID, itemID, response, source, sessionID,
	)
	if err != nil {
		return fmt.Errorf("record questionnaire response: %w", err)
	}
	return nil
}

func (r *OnboardingResponseRepo) CountResponses(ctx context.Context, presenceID, instrumentID string) (int, error) {
	var count int
	err := r.d.QueryRow(ctx,
		`SELECT COUNT(*) FROM questionnaire_responses WHERE presence_id = ? AND instrument_id = ?`,
		presenceID, instrumentID,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count questionnaire responses: %w", err)
	}
	return count, nil
}

func (r *OnboardingResponseRepo) GetResponses(ctx context.Context, presenceID, instrumentID string) (map[string]string, error) {
	rows, err := r.d.Query(ctx,
		`SELECT item_id, response FROM questionnaire_responses WHERE presence_id = ? AND instrument_id = ?`,
		presenceID, instrumentID,
	)
	if err != nil {
		return nil, fmt.Errorf("get questionnaire responses: %w", err)
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var itemID, response string
		if err := rows.Scan(&itemID, &response); err != nil {
			return nil, fmt.Errorf("scan questionnaire response: %w", err)
		}
		out[itemID] = response
	}
	return out, rows.Err()
}
