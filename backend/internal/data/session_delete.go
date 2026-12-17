package data

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// SessionDeleteFilter picks the listener sessions of one presence whose
// content an operator deletes (`kdctl sessions delete`). Donor sessions are
// never picked: the donor's memorome is made from their turns.
type SessionDeleteFilter struct {
	PresenceID string
	ListenerID string    // empty: every listener
	From       time.Time // zero: no lower bound; else created_at >= From
	Until      time.Time // zero: no upper bound; else created_at < Until
}

// DeletedSession is one session a delete picks. Its row stays, with its
// counts; ContentDeletedAt is set when an earlier run already deleted it.
type DeletedSession struct {
	ID               string     `json:"id"`
	ListenerID       string     `json:"listener_id"`
	CreatedAt        time.Time  `json:"created_at"`
	UserTurns        int        `json:"user_turns"`
	ActiveSeconds    int        `json:"active_seconds"`
	ContentDeletedAt *time.Time `json:"content_deleted_at,omitempty"`
}

// ListenerMemory is what a delete does with one listener's compiled folder.
// The folder goes only when none of that listener's sessions on the presence
// is left; otherwise it stays, and may still hold what the memorizer kept of
// the deleted sessions.
type ListenerMemory struct {
	ListenerID        string `json:"listener_id"`
	Folder            string `json:"folder"`
	RemainingSessions int    `json:"remaining_sessions"`
	Deleted           bool   `json:"deleted"`
}

// SessionDeletePlan is what a delete removes (a dry run) or removed.
type SessionDeletePlan struct {
	Sessions  []DeletedSession `json:"sessions"`
	Live      []DeletedSession `json:"live"` // picked but still live; left alone
	Listeners []ListenerMemory `json:"listeners"`

	Turns         int64 `json:"turns"`
	Traces        int64 `json:"traces"`
	Conversations int64 `json:"conversations"` // transcript rows recall_listener searches
	Pages         int64 `json:"pages"`         // memorome page rows in the deleted folders
	LogEntries    int64 `json:"log_entries"`
	Files         int64 `json:"files"` // files on disk; set by the caller that removes them
}

// SessionIDs is the id of every session the plan deletes.
func (p SessionDeletePlan) SessionIDs() []string {
	ids := make([]string, len(p.Sessions))
	for i, s := range p.Sessions {
		ids[i] = s.ID
	}
	return ids
}

// DeletedFolders is every listener folder the plan deletes.
func (p SessionDeletePlan) DeletedFolders() []string {
	var out []string
	for _, l := range p.Listeners {
		if l.Deleted {
			out = append(out, l.Folder)
		}
	}
	return out
}

// RawTranscriptPath is where the memorizer writes a session's transcript,
// relative to the presence's memorome folder.
func RawTranscriptPath(sessionID string) string {
	return "raw/transcripts/session-" + sessionID + ".md"
}

// PlanContentDelete lists the sessions f picks and counts what deleting
// their content removes. It changes nothing.
func (r *SessionRepo) PlanContentDelete(ctx context.Context, f SessionDeleteFilter) (SessionDeletePlan, error) {
	plan := SessionDeletePlan{Sessions: []DeletedSession{}, Live: []DeletedSession{}, Listeners: []ListenerMemory{}}
	if f.PresenceID == "" {
		return plan, fmt.Errorf("plan session delete: empty presence_id")
	}
	var from, until int64
	if !f.From.IsZero() {
		from = f.From.Unix()
	}
	if !f.Until.IsZero() {
		until = f.Until.Unix()
	}
	rows, err := r.d.Query(ctx, `
		SELECT id, listener_id, created_at, COALESCE(user_turns,0), COALESCE(active_seconds,0),
		       content_deleted_at, ended_at, COALESCE(heartbeat_at, ready_at, created_at)
		FROM sessions
		WHERE presence_id = ? AND role = 'listener'
		  AND (? = '' OR listener_id = ?)
		  AND (? = 0 OR created_at >= ?)
		  AND (? = 0 OR created_at < ?)
		ORDER BY created_at, id`,
		f.PresenceID, f.ListenerID, f.ListenerID, from, from, until, until)
	if err != nil {
		return plan, fmt.Errorf("plan session delete: %w", err)
	}
	liveSince := time.Now().Add(-LiveWindow).Unix()
	for rows.Next() {
		var s DeletedSession
		var created, seen int64
		var deleted, ended sql.NullInt64
		if err := rows.Scan(&s.ID, &s.ListenerID, &created, &s.UserTurns, &s.ActiveSeconds, &deleted, &ended, &seen); err != nil {
			rows.Close()
			return plan, fmt.Errorf("plan session delete: %w", err)
		}
		s.CreatedAt = unixToTime(created)
		if deleted.Valid {
			t := unixToTime(deleted.Int64)
			s.ContentDeletedAt = &t
		}
		if !ended.Valid && seen >= liveSince {
			plan.Live = append(plan.Live, s)
			continue
		}
		plan.Sessions = append(plan.Sessions, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return plan, fmt.Errorf("plan session delete: %w", err)
	}

	ids := plan.SessionIDs()
	listed := map[string]bool{}
	for _, s := range plan.Sessions {
		if listed[s.ListenerID] {
			continue
		}
		listed[s.ListenerID] = true
		mem := ListenerMemory{ListenerID: s.ListenerID, Folder: ListenerCompiledPrefix(s.ListenerID)}
		q := `SELECT COUNT(*) FROM sessions
			WHERE presence_id = ? AND role = 'listener' AND listener_id = ? AND content_deleted_at IS NULL
			  AND id NOT IN (` + placeholders(len(ids)) + `)`
		args := append([]any{f.PresenceID, s.ListenerID}, stringArgs(ids)...)
		if err := r.d.QueryRow(ctx, q, args...).Scan(&mem.RemainingSessions); err != nil {
			return plan, fmt.Errorf("plan session delete: remaining sessions of %s: %w", s.ListenerID, err)
		}
		mem.Deleted = mem.RemainingSessions == 0
		plan.Listeners = append(plan.Listeners, mem)
	}

	if len(ids) == 0 {
		return plan, nil
	}
	in := placeholders(len(ids))
	pageWhere, pageArgs := pageScope(f.PresenceID, plan)
	logWhere, logArgs := logScope(f.PresenceID, plan)
	counts := []sqlStep{
		{&plan.Turns, `SELECT COUNT(*) FROM session_turns WHERE session_id IN (` + in + `)`, stringArgs(ids)},
		{&plan.Traces, `SELECT COUNT(*) FROM session_traces WHERE session_id IN (` + in + `)`, stringArgs(ids)},
		{&plan.Conversations, `SELECT COUNT(*) FROM conversations WHERE session_id IN (` + in + `)`, stringArgs(ids)},
		{&plan.Pages, `SELECT COUNT(*) FROM memorome_pages WHERE ` + pageWhere, pageArgs},
		{&plan.LogEntries, `SELECT COUNT(*) FROM memorome_log WHERE ` + logWhere, logArgs},
	}
	for _, c := range counts {
		if err := r.d.QueryRow(ctx, c.query, c.args...).Scan(c.dst); err != nil {
			return plan, fmt.Errorf("plan session delete: %w", err)
		}
	}
	return plan, nil
}

// DeleteContent deletes what plan lists, in one transaction: the sessions'
// turns, traces and transcript rows, their memorome log entries, and the
// page rows of the deleted listener folders and of the sessions' raw
// transcripts. Each session row stays with its counts (turns, seconds,
// tokens, guard hits), marked content_deleted_at and maintained so the
// memorizer never picks it up again. Files on disk are the caller's. The
// returned plan carries the counts this call removed; a second run removes
// nothing more.
func (r *SessionRepo) DeleteContent(ctx context.Context, presenceID string, plan SessionDeletePlan) (SessionDeletePlan, error) {
	done := plan
	done.Turns, done.Traces, done.Conversations, done.Pages, done.LogEntries = 0, 0, 0, 0, 0
	ids := plan.SessionIDs()
	if len(ids) == 0 {
		return done, nil
	}
	in := placeholders(len(ids))
	pageWhere, pageArgs := pageScope(presenceID, plan)
	logWhere, logArgs := logScope(presenceID, plan)
	steps := []sqlStep{
		{&done.Turns, `DELETE FROM session_turns WHERE session_id IN (` + in + `)`, stringArgs(ids)},
		{&done.Traces, `DELETE FROM session_traces WHERE session_id IN (` + in + `)`, stringArgs(ids)},
		{&done.Conversations, `DELETE FROM conversations WHERE session_id IN (` + in + `)`, stringArgs(ids)},
		{&done.LogEntries, `DELETE FROM memorome_log WHERE ` + logWhere, logArgs},
		{&done.Pages, `DELETE FROM memorome_pages WHERE ` + pageWhere, pageArgs},
		{nil, `UPDATE sessions SET
			content_deleted_at = COALESCE(content_deleted_at, unixepoch('now')),
			maintained_at = COALESCE(maintained_at, unixepoch('now'))
			WHERE presence_id = ? AND id IN (` + in + `)`, append([]any{presenceID}, stringArgs(ids)...)},
	}
	tx, err := r.d.db.BeginTx(ctx, nil)
	if err != nil {
		return done, fmt.Errorf("delete session content: %w", err)
	}
	defer tx.Rollback()
	for _, s := range steps {
		res, err := tx.ExecContext(ctx, s.query, s.args...)
		if err != nil {
			return done, fmt.Errorf("delete session content: %w", err)
		}
		if s.dst == nil {
			continue
		}
		n, err := res.RowsAffected()
		if err != nil {
			return done, fmt.Errorf("delete session content: %w", err)
		}
		*s.dst = n
	}
	if err := tx.Commit(); err != nil {
		return done, fmt.Errorf("delete session content: %w", err)
	}
	return done, nil
}

// pageScope selects the page rows of plan's deleted listener folders and of
// its sessions' raw transcripts. substr, not LIKE: "_" is a LIKE wildcard
// and a valid listener id character.
func pageScope(presenceID string, plan SessionDeletePlan) (string, []any) {
	ids := plan.SessionIDs()
	var or []string
	args := []any{presenceID}
	for _, folder := range plan.DeletedFolders() {
		or = append(or, `substr(path, 1, ?) = ?`)
		args = append(args, len(folder), folder)
	}
	paths := make([]any, len(ids))
	for i, id := range ids {
		paths[i] = RawTranscriptPath(id)
	}
	or = append(or, `path IN (`+placeholders(len(paths))+`)`)
	args = append(args, paths...)
	return `presence_id = ? AND (` + strings.Join(or, " OR ") + `)`, args
}

// logScope selects the memorome log entries of plan's sessions and of the
// pages in its deleted listener folders.
func logScope(presenceID string, plan SessionDeletePlan) (string, []any) {
	ids := plan.SessionIDs()
	or := []string{`session_id IN (` + placeholders(len(ids)) + `)`}
	args := append([]any{presenceID}, stringArgs(ids)...)
	for _, folder := range plan.DeletedFolders() {
		or = append(or, `substr(path, 1, ?) = ?`)
		args = append(args, len(folder), folder)
	}
	return `presence_id = ? AND (` + strings.Join(or, " OR ") + `)`, args
}

// sqlStep is one statement of a plan or a delete; dst, when set, takes its
// count.
type sqlStep struct {
	dst   *int64
	query string
	args  []any
}

func stringArgs(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// placeholders returns n comma-separated SQL parameters ("?,?,?").
func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
