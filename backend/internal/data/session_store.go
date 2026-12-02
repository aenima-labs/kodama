package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// SessionRepo implements SessionStore over SQLite.
type SessionRepo struct{ d *DB }

// NewSessionRepo creates a SessionRepo backed by db.
func NewSessionRepo(d *DB) *SessionRepo { return &SessionRepo{d: d} }

func (r *SessionRepo) Create(ctx context.Context, s SessionCreate) error {
	if s.ID == "" {
		return fmt.Errorf("create session: empty id")
	}
	if s.PresenceID == "" {
		return fmt.Errorf("create session %s: empty presence_id", s.ID)
	}
	textMode := 0
	if s.TextMode {
		textMode = 1
	}
	_, err := r.d.Exec(ctx, `
		INSERT INTO sessions (id, presence_id, livekit_room, listener_id, role, text_mode, model_settings, settings_id, backend_version, client_version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.PresenceID, s.LivekitRoom, s.ListenerID, s.Role, textMode, s.ModelSettings, s.SettingsID,
		s.BackendVersion, s.ClientVersion,
	)
	if err != nil {
		return fmt.Errorf("create session %s: %w", s.ID, err)
	}
	return nil
}

func (r *SessionRepo) Get(ctx context.Context, sessionID string) (Session, error) {
	s, err := r.scanHeader(ctx, `
		SELECT s.id, s.presence_id, COALESCE(p.slug,''), COALESCE(p.kind,'real'),
		       s.livekit_room, s.listener_id, COALESCE(s.role,''), s.text_mode,
		       COALESCE(s.model_settings,''), COALESCE(s.settings_id,''), COALESCE(s.guardrails,'{}'), s.created_at, s.ready_at, s.ended_at
		FROM sessions s
		JOIN presences p ON p.id = s.presence_id
		WHERE s.id = ?`, sessionID)
	if err != nil {
		return Session{}, err
	}
	turns, err := r.listTurns(ctx, sessionID)
	if err != nil {
		return Session{}, err
	}
	s.Turns = turns
	return s, nil
}

func (r *SessionRepo) PutTrace(ctx context.Context, rec SessionTraceRecord) error {
	if rec.SessionID == "" {
		return fmt.Errorf("put trace: empty session_id")
	}
	if rec.TurnID == "" {
		return fmt.Errorf("put trace: empty turn_id")
	}
	if rec.Spans == "" {
		return fmt.Errorf("put trace %s/%s: empty spans JSON", rec.SessionID, rec.TurnID)
	}
	_, err := r.d.Exec(ctx, `
		INSERT INTO session_traces (session_id, turn_id, trace_id, spans)
		VALUES (?, ?, ?, ?)`,
		rec.SessionID, rec.TurnID, rec.TraceID, rec.Spans,
	)
	if err != nil {
		return fmt.Errorf("put trace %s/%s: %w", rec.SessionID, rec.TurnID, err)
	}
	return nil
}

func (r *SessionRepo) ListTracesBySession(ctx context.Context, sessionID string) ([]SessionTraceRecord, error) {
	if sessionID == "" {
		return nil, fmt.Errorf("list traces: empty session_id")
	}
	rows, err := r.d.Query(ctx, `
		SELECT session_id, turn_id, trace_id, spans, created_at
		FROM session_traces
		WHERE session_id = ?
		ORDER BY created_at ASC`,
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("list traces for session %s: %w", sessionID, err)
	}
	defer rows.Close()
	var out []SessionTraceRecord
	for rows.Next() {
		var rec SessionTraceRecord
		var createdAt int64
		if err := rows.Scan(&rec.SessionID, &rec.TurnID, &rec.TraceID, &rec.Spans, &createdAt); err != nil {
			return nil, fmt.Errorf("scan session trace: %w", err)
		}
		rec.CreatedAt = unixToTime(createdAt)
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []SessionTraceRecord{}
	}
	return out, nil
}

func (r *SessionRepo) AppendTurn(ctx context.Context, sessionID, turnID, userText, outcomeJSON string) error {
	if turnID == "" {
		return fmt.Errorf("append turn: empty turn_id")
	}
	if sessionID == "" {
		return fmt.Errorf("append turn %s: empty session_id", turnID)
	}
	if outcomeJSON == "" {
		return fmt.Errorf("append turn %s: empty outcome JSON", turnID)
	}
	_, err := r.d.Exec(ctx, `
		INSERT INTO session_turns (turn_id, session_id, user_text, outcome)
		VALUES (?, ?, ?, ?)`,
		turnID, sessionID, userText, outcomeJSON,
	)
	if err != nil {
		return fmt.Errorf("append turn %s: %w", turnID, err)
	}
	return nil
}

func (r *SessionRepo) SetGuardrails(ctx context.Context, sessionID, stateJSON string) error {
	if sessionID == "" {
		return fmt.Errorf("set guardrails: empty session_id")
	}
	if stateJSON == "" {
		stateJSON = "{}"
	}
	res, err := r.d.Exec(ctx, `UPDATE sessions SET guardrails = ? WHERE id = ?`, stateJSON, sessionID)
	if err != nil {
		return fmt.Errorf("set guardrails %s: %w", sessionID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("set guardrails %s: %w", sessionID, err)
	}
	if n == 0 {
		return fmt.Errorf("set guardrails %s: %w", sessionID, sql.ErrNoRows)
	}
	return nil
}

func (r *SessionRepo) MarkReady(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return fmt.Errorf("mark ready: empty id")
	}
	res, err := r.d.Exec(ctx,
		`UPDATE sessions SET ready_at = COALESCE(ready_at, unixepoch('now')) WHERE id = ?`,
		sessionID,
	)
	if err != nil {
		return fmt.Errorf("mark ready %s: %w", sessionID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("mark ready %s: %w", sessionID, err)
	}
	if n == 0 {
		return fmt.Errorf("mark ready %s: %w", sessionID, sql.ErrNoRows)
	}
	return nil
}

func (r *SessionRepo) Close(ctx context.Context, sessionID string) error {
	res, err := r.d.Exec(ctx,
		`UPDATE sessions SET ended_at = unixepoch('now') WHERE id = ?`,
		sessionID,
	)
	if err != nil {
		return fmt.Errorf("close session %s: %w", sessionID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("close session %s: %w", sessionID, err)
	}
	if n == 0 {
		return fmt.Errorf("close session %s: %w", sessionID, sql.ErrNoRows)
	}
	return nil
}

func (r *SessionRepo) ListByPresence(ctx context.Context, presenceID string) ([]Session, error) {
	rows, err := r.d.Query(ctx, `
		SELECT s.id, s.presence_id, COALESCE(p.slug,''), COALESCE(p.kind,'real'),
		       s.livekit_room, s.listener_id, COALESCE(s.role,''), s.text_mode,
		       COALESCE(s.model_settings,''), COALESCE(s.settings_id,''), COALESCE(s.guardrails,'{}'), s.created_at, s.ready_at, s.ended_at
		FROM sessions s
		JOIN presences p ON p.id = s.presence_id
		WHERE s.presence_id = ?
		ORDER BY s.created_at ASC`,
		presenceID,
	)
	if err != nil {
		return nil, fmt.Errorf("list sessions for presence %s: %w", presenceID, err)
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		s, err := scanSessionRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []Session{}
	}
	return out, nil
}

func listRecentLimit(n int) int {
	if n <= 0 {
		return 50
	}
	if n > 200 {
		return 200
	}
	return n
}

// CountRecent is how many sessions match filter, ignoring its limit, so a
// caller can tell that ListRecent returned only part of them.
func (r *SessionRepo) CountRecent(ctx context.Context, filter ListRecentFilter) (int, error) {
	var n int
	err := r.d.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM sessions s
		JOIN presences p ON p.id = s.presence_id
		WHERE (? = '' OR s.presence_id = ?)
		  AND (? = '' OR p.kind = ?)`,
		filter.PresenceID, filter.PresenceID,
		filter.Kind, filter.Kind,
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count recent sessions: %w", err)
	}
	return n, nil
}

func (r *SessionRepo) ListRecent(ctx context.Context, filter ListRecentFilter) ([]SessionSummary, error) {
	rows, err := r.d.Query(ctx, `
		SELECT s.id, s.presence_id, COALESCE(p.slug,''), COALESCE(p.kind,'real'),
		       COALESCE(s.role,''), s.text_mode, s.created_at, s.ready_at, s.ended_at, s.heartbeat_at,
		       COALESCE(s.active_seconds,0), COALESCE(s.speech_seconds,0), COALESCE(s.user_turns,0),
		       COALESCE(s.input_tokens,0), COALESCE(s.output_tokens,0), COALESCE(s.cached_tokens,0),
		       COALESCE(s.settings_id,''), COALESCE(s.backend_version,''), COALESCE(s.client_version,''),
		       (SELECT COUNT(*) FROM session_turns t WHERE t.session_id = s.id),
		       s.listener_id, s.content_deleted_at
		FROM sessions s
		JOIN presences p ON p.id = s.presence_id
		WHERE (? = '' OR s.presence_id = ?)
		  AND (? = '' OR p.kind = ?)
		ORDER BY s.created_at DESC, s.id DESC
		LIMIT ?`,
		filter.PresenceID, filter.PresenceID,
		filter.Kind, filter.Kind,
		listRecentLimit(filter.Limit),
	)
	if err != nil {
		return nil, fmt.Errorf("list recent sessions: %w", err)
	}
	defer rows.Close()
	var out []SessionSummary
	for rows.Next() {
		var s SessionSummary
		var textMode int
		var createdAt int64
		var readyAt, endedAt, heartbeatAt, contentDeletedAt sql.NullInt64
		if err := rows.Scan(
			&s.ID, &s.PresenceID, &s.PresenceSlug, &s.Kind,
			&s.Role, &textMode, &createdAt, &readyAt, &endedAt, &heartbeatAt,
			&s.ActiveSeconds, &s.SpeechSeconds, &s.UserTurns,
			&s.InputTokens, &s.OutputTokens, &s.CachedTokens,
			&s.SettingsID, &s.BackendVersion, &s.ClientVersion, &s.TurnCount,
			&s.ListenerID, &contentDeletedAt,
		); err != nil {
			return nil, fmt.Errorf("scan session summary: %w", err)
		}
		s.TextMode = textMode != 0
		if contentDeletedAt.Valid {
			t := unixToTime(contentDeletedAt.Int64)
			s.ContentDeletedAt = &t
		}
		s.CreatedAt = unixToTime(createdAt)
		if readyAt.Valid {
			t := unixToTime(readyAt.Int64)
			s.ReadyAt = &t
		}
		if heartbeatAt.Valid {
			t := unixToTime(heartbeatAt.Int64)
			s.HeartbeatAt = &t
		}
		if endedAt.Valid {
			t := unixToTime(endedAt.Int64)
			s.EndedAt = &t
			s.Status = "ended"
		} else if readyAt.Valid {
			s.Status = "ready"
		} else {
			s.Status = "starting"
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []SessionSummary{}
	}
	return out, nil
}

func (r *SessionRepo) listTurns(ctx context.Context, sessionID string) ([]SessionTurnRecord, error) {
	rows, err := r.d.Query(ctx, `
		SELECT turn_id, user_text, outcome, created_at
		FROM session_turns
		WHERE session_id = ?
		ORDER BY created_at ASC`,
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("list turns for session %s: %w", sessionID, err)
	}
	defer rows.Close()
	var out []SessionTurnRecord
	for rows.Next() {
		var rec SessionTurnRecord
		var createdAt int64
		if err := rows.Scan(&rec.TurnID, &rec.UserText, &rec.Outcome, &createdAt); err != nil {
			return nil, fmt.Errorf("scan session turn: %w", err)
		}
		rec.CreatedAt = unixToTime(createdAt)
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []SessionTurnRecord{}
	}
	return out, nil
}

func (r *SessionRepo) scanHeader(ctx context.Context, query string, arg string) (Session, error) {
	row := r.d.QueryRow(ctx, query, arg)
	s, err := scanSessionRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, fmt.Errorf("session %s: %w", arg, sql.ErrNoRows)
	}
	if err != nil {
		return Session{}, fmt.Errorf("get session %s: %w", arg, err)
	}
	return s, nil
}

type sessionRowScanner interface {
	Scan(dest ...any) error
}

func scanSessionRow(row sessionRowScanner) (Session, error) {
	var s Session
	var textMode int
	var createdAt int64
	var readyAt, endedAt sql.NullInt64
	if err := row.Scan(
		&s.ID, &s.PresenceID, &s.PresenceSlug, &s.Kind,
		&s.LivekitRoom, &s.ListenerID, &s.Role, &textMode,
		&s.ModelSettings, &s.SettingsID, &s.Guardrails, &createdAt, &readyAt, &endedAt,
	); err != nil {
		return Session{}, err
	}
	if s.Guardrails == "" {
		s.Guardrails = "{}"
	}
	s.TextMode = textMode != 0
	s.CreatedAt = unixToTime(createdAt)
	if readyAt.Valid {
		t := unixToTime(readyAt.Int64)
		s.ReadyAt = &t
	}
	if endedAt.Valid {
		t := unixToTime(endedAt.Int64)
		s.EndedAt = &t
	}
	return s, nil
}

var _ SessionStore = (*SessionRepo)(nil)
