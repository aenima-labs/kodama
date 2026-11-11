package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// UsageBucket is one component/provider/model slice of a session's usage.
type UsageBucket struct {
	Component    string  `json:"component"`
	Provider     string  `json:"provider"`
	Model        string  `json:"model"`
	Placement    string  `json:"placement"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CachedTokens int64   `json:"cached_tokens"`
	AudioSeconds float64 `json:"audio_seconds"`
	Characters   int     `json:"characters"`
}

// UsageDelta is added onto a session row. Buckets with the same
// component, provider, model and placement are summed.
type UsageDelta struct {
	InputTokens   int64
	OutputTokens  int64
	CachedTokens  int64
	SpeechSeconds float64
	UserTurns     int
	Buckets       []UsageBucket
}

// Heartbeat stamps heartbeat_at while the session is still open.
func (r *SessionRepo) Heartbeat(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return fmt.Errorf("heartbeat: empty id")
	}
	_, err := r.d.Exec(ctx, `
		UPDATE sessions SET heartbeat_at = unixepoch('now')
		WHERE id = ? AND ended_at IS NULL`, sessionID)
	if err != nil {
		return fmt.Errorf("heartbeat %s: %w", sessionID, err)
	}
	return nil
}

// AddActiveSeconds adds connected time that was not paused and not in the
// disconnect grace window. The caller decides what counts.
func (r *SessionRepo) AddActiveSeconds(ctx context.Context, sessionID string, seconds int) error {
	if sessionID == "" || seconds <= 0 {
		return nil
	}
	_, err := r.d.Exec(ctx, `
		UPDATE sessions SET active_seconds = COALESCE(active_seconds, 0) + ?
		WHERE id = ?`, seconds, sessionID)
	if err != nil {
		return fmt.Errorf("add active seconds %s: %w", sessionID, err)
	}
	return nil
}

// AddUserTurns increments the user-turn counter.
func (r *SessionRepo) AddUserTurns(ctx context.Context, sessionID string, n int) error {
	if sessionID == "" || n <= 0 {
		return nil
	}
	_, err := r.d.Exec(ctx, `
		UPDATE sessions SET user_turns = COALESCE(user_turns, 0) + ? WHERE id = ?`, n, sessionID)
	if err != nil {
		return fmt.Errorf("add user turns %s: %w", sessionID, err)
	}
	return nil
}

// MergeUsage adds token and speech totals and merges the breakdown JSON.
func (r *SessionRepo) MergeUsage(ctx context.Context, sessionID string, delta UsageDelta) error {
	if sessionID == "" {
		return nil
	}
	tx, err := r.d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var raw string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(usage_breakdown,'[]') FROM sessions WHERE id = ?`, sessionID).Scan(&raw)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return fmt.Errorf("merge usage %s: %w", sessionID, err)
	}
	var buckets []UsageBucket
	if raw != "" && raw != "[]" {
		if err := json.Unmarshal([]byte(raw), &buckets); err != nil {
			buckets = nil
		}
	}
	buckets = mergeBuckets(buckets, delta.Buckets)
	encoded, err := json.Marshal(buckets)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE sessions SET
			input_tokens = COALESCE(input_tokens, 0) + ?,
			output_tokens = COALESCE(output_tokens, 0) + ?,
			cached_tokens = COALESCE(cached_tokens, 0) + ?,
			speech_seconds = COALESCE(speech_seconds, 0) + ?,
			user_turns = COALESCE(user_turns, 0) + ?,
			usage_breakdown = ?
		WHERE id = ?`,
		delta.InputTokens, delta.OutputTokens, delta.CachedTokens, delta.SpeechSeconds, delta.UserTurns,
		string(encoded), sessionID); err != nil {
		return fmt.Errorf("merge usage %s: %w", sessionID, err)
	}
	return tx.Commit()
}

// keepEvalUsage writes a purged eval trial's session usage to eval_usage,
// against the presence it was copied from. One row per trial, so trials
// purged in parallel do not overwrite each other.
func keepEvalUsage(ctx context.Context, d *DB, trialID string) error {
	var source string
	if err := d.QueryRow(ctx, `SELECT COALESCE(source_presence_id,'') FROM presences WHERE id = ?`, trialID).Scan(&source); err != nil {
		return fmt.Errorf("keep eval usage: %w", err)
	}
	if source == "" {
		return nil
	}
	rows, err := d.Query(ctx, `
		SELECT input_tokens, output_tokens, cached_tokens, COALESCE(usage_breakdown,'[]')
		FROM sessions WHERE presence_id = ?`, trialID)
	if err != nil {
		return fmt.Errorf("keep eval usage: %w", err)
	}
	var in, out, cached int64
	breakdown := []UsageBucket{}
	for rows.Next() {
		var i, o, c int64
		var raw string
		if err := rows.Scan(&i, &o, &c, &raw); err != nil {
			rows.Close()
			return fmt.Errorf("keep eval usage: %w", err)
		}
		in, out, cached = in+i, out+o, cached+c
		var buckets []UsageBucket
		if raw != "" && raw != "[]" {
			_ = json.Unmarshal([]byte(raw), &buckets)
		}
		breakdown = mergeBuckets(breakdown, buckets)
	}
	rows.Close()
	if in == 0 && out == 0 && len(breakdown) == 0 {
		return nil
	}
	raw, _ := json.Marshal(breakdown)
	_, err = d.Exec(ctx, `
		INSERT INTO eval_usage (trial_presence_id, source_presence_id, input_tokens, output_tokens, cached_tokens, usage_breakdown)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(trial_presence_id) DO UPDATE SET
			input_tokens = excluded.input_tokens, output_tokens = excluded.output_tokens,
			cached_tokens = excluded.cached_tokens, usage_breakdown = excluded.usage_breakdown`,
		trialID, source, in, out, cached, string(raw))
	if err != nil {
		return fmt.Errorf("keep eval usage: %w", err)
	}
	return nil
}

func mergeBuckets(have, add []UsageBucket) []UsageBucket {
	for _, b := range add {
		found := false
		for i := range have {
			if have[i].Component == b.Component && have[i].Provider == b.Provider &&
				have[i].Model == b.Model && have[i].Placement == b.Placement {
				have[i].InputTokens += b.InputTokens
				have[i].OutputTokens += b.OutputTokens
				have[i].CachedTokens += b.CachedTokens
				have[i].AudioSeconds += b.AudioSeconds
				have[i].Characters += b.Characters
				found = true
				break
			}
		}
		if !found {
			have = append(have, b)
		}
	}
	if have == nil {
		have = []UsageBucket{}
	}
	return have
}

// PresenceMetric is the kind and, for an eval clone, the real presence it
// was copied from. source is empty for real presences.
func (r *SessionRepo) PresenceMetric(ctx context.Context, presenceID string) (kind, source string, err error) {
	err = r.d.QueryRow(ctx, `
		SELECT COALESCE(kind,'real'), COALESCE(source_presence_id,'')
		FROM presences WHERE id = ?`, presenceID).Scan(&kind, &source)
	if err == sql.ErrNoRows {
		return "real", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("presence metric %s: %w", presenceID, err)
	}
	return kind, source, nil
}

// SessionUsageTotals is the sum of usage columns for the given session ids.
type SessionUsageTotals struct {
	InputTokens  int64         `json:"input_tokens"`
	OutputTokens int64         `json:"output_tokens"`
	CachedTokens int64         `json:"cached_tokens"`
	Breakdown    []UsageBucket `json:"breakdown"`
}

// SumSessionUsage adds usage columns across the given session ids.
func (r *SessionRepo) SumSessionUsage(ctx context.Context, ids []string) (SessionUsageTotals, error) {
	var out SessionUsageTotals
	out.Breakdown = []UsageBucket{}
	if len(ids) == 0 {
		return out, nil
	}
	for _, id := range ids {
		var in, outTok, cached int64
		var raw string
		err := r.d.QueryRow(ctx, `
			SELECT COALESCE(input_tokens,0), COALESCE(output_tokens,0), COALESCE(cached_tokens,0),
			       COALESCE(usage_breakdown,'[]')
			FROM sessions WHERE id = ?`, id).Scan(&in, &outTok, &cached, &raw)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return out, err
		}
		out.InputTokens += in
		out.OutputTokens += outTok
		out.CachedTokens += cached
		var buckets []UsageBucket
		if raw != "" && raw != "[]" {
			_ = json.Unmarshal([]byte(raw), &buckets)
		}
		out.Breakdown = mergeBuckets(out.Breakdown, buckets)
	}
	return out, nil
}

// LiveWindow is how recently a heartbeat must have landed for a session to
// count as online.
const LiveWindow = 90 * time.Second

// DayPoint is one day of real-session activity.
type DayPoint struct {
	Day      string `json:"day"`
	Sessions int    `json:"sessions"`
	Seconds  int    `json:"seconds"`
}

// RuntimeSummary is the kodama-api half of the presence overview.
type RuntimeSummary struct {
	Live                bool          `json:"live"`
	OnlineSince         *time.Time    `json:"online_since,omitempty"`
	LiveRole            string        `json:"live_role,omitempty"`
	LiveSessionID       string        `json:"live_session_id,omitempty"`
	LastTalkedAt        *time.Time    `json:"last_talked_at,omitempty"`
	StaleSessions       int           `json:"stale_sessions"`
	SessionCount        int           `json:"session_count"`
	ConversationSeconds int           `json:"conversation_seconds"`
	UserTurns           int           `json:"user_turns"`
	DonorSessions       int           `json:"donor_sessions"`
	ListenerSessions    int           `json:"listener_sessions"`
	InputTokens         int64         `json:"input_tokens"`
	OutputTokens        int64         `json:"output_tokens"`
	CachedTokens        int64         `json:"cached_tokens"`
	EvalInputTokens     int64         `json:"eval_input_tokens"`
	EvalOutputTokens    int64         `json:"eval_output_tokens"`
	EvalCachedTokens    int64         `json:"eval_cached_tokens"`
	Breakdown           []UsageBucket `json:"breakdown"`
	Sparkline           []DayPoint    `json:"sparkline"`
	BackendVersion      string        `json:"backend_version"`
	Data                DataStats     `json:"data"`
}

// DataStats is raw versus compiled memorome size plus the compile backlog.
type DataStats struct {
	RawFiles       int        `json:"raw_files"`
	RawBytes       int64      `json:"raw_bytes"`
	CompiledFiles  int        `json:"compiled_files"`
	CompiledBytes  int64      `json:"compiled_bytes"`
	Transcripts    int        `json:"transcripts"`
	MediaCount     int        `json:"media_count"`
	LastCompiledAt *time.Time `json:"last_compiled_at,omitempty"`
	Backlog        int        `json:"backlog"`
}

// PresenceRuntime aggregates real sessions for one presence. Eval clone
// tokens are summed separately via source_presence_id.
func (r *SessionRepo) PresenceRuntime(ctx context.Context, presenceID string) (RuntimeSummary, error) {
	var out RuntimeSummary
	out.Breakdown = []UsageBucket{}
	out.Sparkline = []DayPoint{}
	err := r.d.QueryRow(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN role = 'donor' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN role = 'listener' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE
		         WHEN active_seconds > 0 THEN active_seconds
		         WHEN ended_at IS NOT NULL AND ready_at IS NOT NULL THEN ended_at - ready_at
		         ELSE 0 END), 0),
		       COALESCE(SUM(user_turns), 0),
		       COALESCE(SUM(input_tokens), 0),
		       COALESCE(SUM(output_tokens), 0),
		       COALESCE(SUM(cached_tokens), 0)
		FROM sessions WHERE presence_id = ?`, presenceID).Scan(
		&out.SessionCount, &out.DonorSessions, &out.ListenerSessions, &out.ConversationSeconds,
		&out.UserTurns, &out.InputTokens, &out.OutputTokens, &out.CachedTokens)
	if err != nil {
		return out, fmt.Errorf("runtime totals: %w", err)
	}

	err = r.d.QueryRow(ctx, `
		SELECT COALESCE(SUM(s.input_tokens),0), COALESCE(SUM(s.output_tokens),0), COALESCE(SUM(s.cached_tokens),0)
		FROM sessions s
		JOIN presences p ON p.id = s.presence_id
		WHERE p.kind = 'eval' AND p.source_presence_id = ?`, presenceID).Scan(
		&out.EvalInputTokens, &out.EvalOutputTokens, &out.EvalCachedTokens)
	if err != nil {
		return out, fmt.Errorf("runtime eval totals: %w", err)
	}
	var keptIn, keptOut, keptCached int64
	err = r.d.QueryRow(ctx, `
		SELECT COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0), COALESCE(SUM(cached_tokens),0)
		FROM eval_usage WHERE source_presence_id = ?`, presenceID).Scan(&keptIn, &keptOut, &keptCached)
	if err != nil {
		return out, fmt.Errorf("runtime purged eval totals: %w", err)
	}
	out.EvalInputTokens += keptIn
	out.EvalOutputTokens += keptOut
	out.EvalCachedTokens += keptCached

	rows, err := r.d.Query(ctx, `
		SELECT COALESCE(usage_breakdown,'[]') FROM sessions WHERE presence_id = ?
		UNION ALL
		SELECT COALESCE(s.usage_breakdown,'[]') FROM sessions s
		JOIN presences p ON p.id = s.presence_id
		WHERE p.kind = 'eval' AND p.source_presence_id = ?
		UNION ALL
		SELECT usage_breakdown FROM eval_usage WHERE source_presence_id = ?`, presenceID, presenceID, presenceID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return out, err
		}
		var buckets []UsageBucket
		if raw != "" && raw != "[]" {
			_ = json.Unmarshal([]byte(raw), &buckets)
		}
		out.Breakdown = mergeBuckets(out.Breakdown, buckets)
	}
	rows.Close()

	open, err := r.d.Query(ctx, `
		SELECT id, COALESCE(role,''), ready_at, heartbeat_at, created_at
		FROM sessions WHERE presence_id = ? AND ended_at IS NULL`, presenceID)
	if err != nil {
		return out, err
	}
	now := time.Now().Unix()
	for open.Next() {
		var id, role string
		var ready, beat, created sql.NullInt64
		if err := open.Scan(&id, &role, &ready, &beat, &created); err != nil {
			open.Close()
			return out, err
		}
		fresh := beat.Valid && now-beat.Int64 <= int64(LiveWindow.Seconds())
		if fresh && !out.Live {
			out.Live = true
			out.LiveRole = role
			out.LiveSessionID = id
			if ready.Valid {
				t := unixToTime(ready.Int64)
				out.OnlineSince = &t
			}
		} else if !fresh {
			out.StaleSessions++
		}
	}
	open.Close()

	var last sql.NullInt64
	_ = r.d.QueryRow(ctx, `
		SELECT MAX(COALESCE(ended_at, heartbeat_at, created_at))
		FROM sessions WHERE presence_id = ?`, presenceID).Scan(&last)
	if last.Valid {
		t := unixToTime(last.Int64)
		out.LastTalkedAt = &t
	}

	var backend string
	_ = r.d.QueryRow(ctx, `
		SELECT COALESCE(backend_version,'') FROM sessions
		WHERE presence_id = ? AND backend_version <> ''
		ORDER BY created_at DESC LIMIT 1`, presenceID).Scan(&backend)
	out.BackendVersion = backend

	dayRows, err := r.d.Query(ctx, `
		SELECT date(created_at, 'unixepoch') AS day, COUNT(*),
		       COALESCE(SUM(active_seconds), 0)
		FROM sessions
		WHERE presence_id = ? AND created_at >= unixepoch('now', '-30 days')
		GROUP BY day ORDER BY day`, presenceID)
	if err != nil {
		return out, err
	}
	defer dayRows.Close()
	for dayRows.Next() {
		var p DayPoint
		if err := dayRows.Scan(&p.Day, &p.Sessions, &p.Seconds); err != nil {
			return out, err
		}
		out.Sparkline = append(out.Sparkline, p)
	}

	var compiled sql.NullInt64
	_ = r.d.QueryRow(ctx, `SELECT MAX(maintained_at) FROM sessions WHERE presence_id = ?`, presenceID).Scan(&compiled)
	if compiled.Valid {
		t := unixToTime(compiled.Int64)
		out.Data.LastCompiledAt = &t
	}
	_ = r.d.QueryRow(ctx, `
		SELECT COUNT(*) FROM sessions
		WHERE presence_id = ? AND ended_at IS NOT NULL AND maintained_at IS NULL`, presenceID).Scan(&out.Data.Backlog)
	_ = r.d.QueryRow(ctx, `SELECT COUNT(*) FROM media WHERE presence_id = ?`, presenceID).Scan(&out.Data.MediaCount)
	_ = r.d.QueryRow(ctx, `
		SELECT COUNT(*) FROM conversations
		WHERE presence_id = ? AND role = 'user'`, presenceID).Scan(&out.Data.Transcripts)
	return out, dayRows.Err()
}
