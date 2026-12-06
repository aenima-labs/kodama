//go:build sqlite_fts5

package data_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
)

func openSessionTestDB(t *testing.T) *data.DB {
	t.Helper()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSessionStore_CreateGetAppendClose(t *testing.T) {
	t.Parallel()
	db := openSessionTestDB(t)
	ctx := context.Background()
	presences := data.NewPresenceRepo(db)
	sessions := data.NewSessionRepo(db)

	presenceID, err := presences.Create(ctx, "Elias", "donor-elias-session")
	if err != nil {
		t.Fatalf("Create presence: %v", err)
	}

	if err := sessions.Create(ctx, data.SessionCreate{
		ID:            "sess-1",
		PresenceID:    presenceID,
		LivekitRoom:   "session-sess-1",
		ListenerID:    "listener-1",
		Role:          "listener",
		TextMode:      true,
		ModelSettings: `{"realtime":{"provider":"ollama"}}`,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := sessions.Get(ctx, "sess-1")
	if err != nil {
		t.Fatalf("Get (empty turns): %v", err)
	}
	if got.ID != "sess-1" || got.PresenceID != presenceID {
		t.Fatalf("header ids = %+v", got)
	}
	if got.PresenceSlug != "donor-elias-session" || got.Kind != data.PresenceKindReal {
		t.Fatalf("presence join = slug=%q kind=%q", got.PresenceSlug, got.Kind)
	}
	if got.LivekitRoom != "session-sess-1" || got.ListenerID != "listener-1" {
		t.Fatalf("room/listener = %+v", got)
	}
	if got.Role != "listener" || !got.TextMode {
		t.Fatalf("role/text_mode = %+v", got)
	}
	if got.ModelSettings != `{"realtime":{"provider":"ollama"}}` {
		t.Fatalf("model_settings = %q", got.ModelSettings)
	}
	if got.EndedAt != nil {
		t.Fatalf("ended_at = %v, want nil", got.EndedAt)
	}
	if got.ReadyAt != nil {
		t.Fatalf("ready_at = %v, want nil", got.ReadyAt)
	}
	if len(got.Turns) != 0 {
		t.Fatalf("turns = %d, want 0", len(got.Turns))
	}

	emptyOutcome := `{"reply":"","cite_paths":[],"abstained":false,"searched":false,"search_queries":[],"read_paths":[],"tool_calls":[],"error":""}`
	if err := sessions.AppendTurn(ctx, "sess-1", "turn-empty", "hello?", emptyOutcome); err != nil {
		t.Fatalf("AppendTurn empty reply: %v", err)
	}
	failedOutcome := `{"reply":"","cite_paths":[],"abstained":false,"searched":false,"search_queries":[],"read_paths":[],"tool_calls":[],"error":"runner boom"}`
	if err := sessions.AppendTurn(ctx, "sess-1", "turn-fail", "again?", failedOutcome); err != nil {
		t.Fatalf("AppendTurn failed: %v", err)
	}

	got, err = sessions.Get(ctx, "sess-1")
	if err != nil {
		t.Fatalf("Get (with turns): %v", err)
	}
	if len(got.Turns) != 2 {
		t.Fatalf("turns = %d, want 2", len(got.Turns))
	}
	if got.Turns[0].TurnID != "turn-empty" || got.Turns[0].UserText != "hello?" {
		t.Fatalf("turn 0 = %+v", got.Turns[0])
	}
	if got.Turns[0].Outcome != emptyOutcome {
		t.Fatalf("turn 0 outcome = %s", got.Turns[0].Outcome)
	}
	if got.Turns[1].TurnID != "turn-fail" {
		t.Fatalf("turn 1 id = %q", got.Turns[1].TurnID)
	}
	if got.Turns[1].Outcome != failedOutcome {
		t.Fatalf("turn 1 outcome = %s", got.Turns[1].Outcome)
	}

	if err := sessions.SetGuardrails(ctx, "sess-1", `{"persona_yielded":true}`); err != nil {
		t.Fatalf("SetGuardrails: %v", err)
	}
	got, err = sessions.Get(ctx, "sess-1")
	if err != nil {
		t.Fatalf("Get after SetGuardrails: %v", err)
	}
	if got.Guardrails != `{"persona_yielded":true}` {
		t.Fatalf("guardrails = %q", got.Guardrails)
	}

	if err := sessions.Close(ctx, "sess-1"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got, err = sessions.Get(ctx, "sess-1")
	if err != nil {
		t.Fatalf("Get after Close: %v", err)
	}
	if got.EndedAt == nil {
		t.Fatal("ended_at still nil after Close")
	}

	listed, err := sessions.ListByPresence(ctx, presenceID)
	if err != nil {
		t.Fatalf("ListByPresence: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != "sess-1" {
		t.Fatalf("ListByPresence = %+v", listed)
	}
	if len(listed[0].Turns) != 0 {
		t.Fatalf("list should omit turn bodies, got %d", len(listed[0].Turns))
	}
}

func TestSessionStore_UnknownAndInvalid(t *testing.T) {
	t.Parallel()
	db := openSessionTestDB(t)
	ctx := context.Background()
	sessions := data.NewSessionRepo(db)

	tests := map[string]struct {
		fn      func() error
		wantErr error
	}{
		"get_unknown": {
			fn: func() error {
				_, err := sessions.Get(ctx, "missing")
				return err
			},
			wantErr: sql.ErrNoRows,
		},
		"close_unknown": {
			fn:      func() error { return sessions.Close(ctx, "missing") },
			wantErr: sql.ErrNoRows,
		},
		"mark_ready_unknown": {
			fn:      func() error { return sessions.MarkReady(ctx, "missing") },
			wantErr: sql.ErrNoRows,
		},
		"append_empty_turn_id": {
			fn: func() error {
				return sessions.AppendTurn(ctx, "sess-x", "", "hi", `{"reply":""}`)
			},
		},
		"append_missing_session": {
			fn: func() error {
				return sessions.AppendTurn(ctx, "sess-x", "t1", "hi", `{"reply":""}`)
			},
		},
		"create_empty_id": {
			fn: func() error {
				return sessions.Create(ctx, data.SessionCreate{ID: "", PresenceID: "p"})
			},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := tc.fn()
			if err == nil {
				t.Fatal("expected error")
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestSessionStore_MarkReady(t *testing.T) {
	t.Parallel()
	db := openSessionTestDB(t)
	ctx := context.Background()
	presences := data.NewPresenceRepo(db)
	sessions := data.NewSessionRepo(db)

	presenceID, err := presences.Create(ctx, "Elias", "donor-elias-ready")
	if err != nil {
		t.Fatalf("Create presence: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID: "sess-ready", PresenceID: presenceID, LivekitRoom: "r",
		ListenerID: "l1", Role: "listener",
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := sessions.MarkReady(ctx, "sess-ready"); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}
	got, err := sessions.Get(ctx, "sess-ready")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ReadyAt == nil {
		t.Fatal("ready_at still nil after MarkReady")
	}
	first := *got.ReadyAt

	if err := sessions.MarkReady(ctx, "sess-ready"); err != nil {
		t.Fatalf("MarkReady second: %v", err)
	}
	got, err = sessions.Get(ctx, "sess-ready")
	if err != nil {
		t.Fatalf("Get after second MarkReady: %v", err)
	}
	if got.ReadyAt == nil || !got.ReadyAt.Equal(first) {
		t.Fatalf("ready_at = %v, want %v", got.ReadyAt, first)
	}

	if err := sessions.Close(ctx, "sess-ready"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got, err = sessions.Get(ctx, "sess-ready")
	if err != nil {
		t.Fatalf("Get after Close: %v", err)
	}
	if got.EndedAt == nil {
		t.Fatal("ended_at still nil after Close")
	}
	if got.ReadyAt == nil || !got.ReadyAt.Equal(first) {
		t.Fatalf("ready_at after Close = %v, want %v", got.ReadyAt, first)
	}
}

func TestSessionStore_PurgeEvalDeletesTurns(t *testing.T) {
	t.Parallel()
	db := openSessionTestDB(t)
	ctx := context.Background()
	presences := data.NewPresenceRepo(db)
	sessions := data.NewSessionRepo(db)

	evalID, err := presences.CreateEval(ctx, "Eval", "eval-sess-purge")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID:          "sess-eval",
		PresenceID:  evalID,
		LivekitRoom: "session-sess-eval",
		ListenerID:  "eval-1",
		Role:        "listener",
		TextMode:    true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := sessions.AppendTurn(ctx, "sess-eval", "t1", "q", `{"reply":"a","error":""}`); err != nil {
		t.Fatalf("AppendTurn: %v", err)
	}
	if err := sessions.PutTrace(ctx, data.SessionTraceRecord{
		SessionID: "sess-eval",
		TurnID:    "t1",
		TraceID:   "abc",
		Spans:     `[{"name":"kodama.turn"}]`,
	}); err != nil {
		t.Fatalf("PutTrace: %v", err)
	}

	if err := presences.PurgeEval(ctx, "eval-sess-purge"); err != nil {
		t.Fatalf("PurgeEval: %v", err)
	}
	_, err = sessions.Get(ctx, "sess-eval")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("Get after purge: %v, want ErrNoRows", err)
	}
	got, err := sessions.ListTracesBySession(ctx, "sess-eval")
	if err != nil {
		t.Fatalf("ListTracesBySession after purge: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("traces after purge = %#v, want empty", got)
	}
}

func TestSessionStore_PutTraceAndList(t *testing.T) {
	t.Parallel()
	db := openSessionTestDB(t)
	ctx := context.Background()
	presences := data.NewPresenceRepo(db)
	sessions := data.NewSessionRepo(db)

	presenceID, err := presences.Create(ctx, "Elias", "donor-elias-traces")
	if err != nil {
		t.Fatalf("Create presence: %v", err)
	}
	if err := sessions.Create(ctx, data.SessionCreate{
		ID:          "sess-tr",
		PresenceID:  presenceID,
		LivekitRoom: "session-sess-tr",
		ListenerID:  "l1",
		Role:        "listener",
		TextMode:    true,
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	empty, err := sessions.ListTracesBySession(ctx, "sess-tr")
	if err != nil {
		t.Fatalf("ListTracesBySession empty: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty list = %#v", empty)
	}

	if err := sessions.PutTrace(ctx, data.SessionTraceRecord{
		SessionID: "sess-tr",
		TurnID:    "t1",
		TraceID:   "trace-1",
		Spans:     `[{"name":"kodama.turn","span_id":"a1"}]`,
	}); err != nil {
		t.Fatalf("PutTrace: %v", err)
	}
	got, err := sessions.ListTracesBySession(ctx, "sess-tr")
	if err != nil {
		t.Fatalf("ListTracesBySession: %v", err)
	}
	if len(got) != 1 || got[0].TurnID != "t1" || got[0].TraceID != "trace-1" {
		t.Fatalf("traces = %#v", got)
	}
	if got[0].Spans != `[{"name":"kodama.turn","span_id":"a1"}]` {
		t.Fatalf("spans = %q", got[0].Spans)
	}

	if err := sessions.PutTrace(ctx, data.SessionTraceRecord{TurnID: "t1", Spans: `[]`}); err == nil {
		t.Fatal("PutTrace empty session_id: want error")
	}
	if err := sessions.PutTrace(ctx, data.SessionTraceRecord{SessionID: "sess-tr", Spans: `[]`}); err == nil {
		t.Fatal("PutTrace empty turn_id: want error")
	}
}

func TestSessionStore_ListRecent(t *testing.T) {
	t.Parallel()
	db := openSessionTestDB(t)
	ctx := context.Background()
	presences := data.NewPresenceRepo(db)
	sessions := data.NewSessionRepo(db)

	empty, err := sessions.ListRecent(ctx, data.ListRecentFilter{})
	if err != nil {
		t.Fatalf("ListRecent empty: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty = %#v, want []", empty)
	}

	realA, err := presences.Create(ctx, "Real A", "donor-list-a")
	if err != nil {
		t.Fatalf("Create real A: %v", err)
	}
	realB, err := presences.Create(ctx, "Real B", "donor-list-b")
	if err != nil {
		t.Fatalf("Create real B: %v", err)
	}
	evalID, err := presences.CreateEval(ctx, "Eval", "eval-list")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}

	create := func(id, presenceID string) {
		t.Helper()
		if err := sessions.Create(ctx, data.SessionCreate{
			ID: id, PresenceID: presenceID, LivekitRoom: "r-" + id,
			ListenerID: "l1", Role: "listener", TextMode: true,
		}); err != nil {
			t.Fatalf("Create %s: %v", id, err)
		}
	}
	create("sess-old", realA)
	create("sess-mid", realB)
	create("sess-new", realA)
	create("sess-eval", evalID)

	if _, err := db.Exec(ctx, `UPDATE sessions SET created_at = 1000 WHERE id = ?`, "sess-old"); err != nil {
		t.Fatalf("stamp sess-old: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE sessions SET created_at = 2000 WHERE id = ?`, "sess-mid"); err != nil {
		t.Fatalf("stamp sess-mid: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE sessions SET created_at = 3000 WHERE id = ?`, "sess-new"); err != nil {
		t.Fatalf("stamp sess-new: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE sessions SET created_at = 4000 WHERE id = ?`, "sess-eval"); err != nil {
		t.Fatalf("stamp sess-eval: %v", err)
	}

	if err := sessions.AppendTurn(ctx, "sess-new", "t1", "q1", `{"reply":"a","error":""}`); err != nil {
		t.Fatalf("AppendTurn t1: %v", err)
	}
	if err := sessions.AppendTurn(ctx, "sess-new", "t2", "q2", `{"reply":"b","error":""}`); err != nil {
		t.Fatalf("AppendTurn t2: %v", err)
	}
	if err := sessions.MarkReady(ctx, "sess-mid"); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}
	if err := sessions.Close(ctx, "sess-old"); err != nil {
		t.Fatalf("Close: %v", err)
	}

	all, err := sessions.ListRecent(ctx, data.ListRecentFilter{})
	if err != nil {
		t.Fatalf("ListRecent all: %v", err)
	}
	if len(all) != 4 {
		t.Fatalf("len(all) = %d, want 4", len(all))
	}
	wantIDs := []string{"sess-eval", "sess-new", "sess-mid", "sess-old"}
	for i, id := range wantIDs {
		if all[i].ID != id {
			t.Fatalf("all[%d].ID = %q, want %q", i, all[i].ID, id)
		}
	}
	byID := map[string]data.SessionSummary{}
	for _, s := range all {
		byID[s.ID] = s
	}
	if byID["sess-new"].TurnCount != 2 {
		t.Fatalf("sess-new turn_count = %d, want 2", byID["sess-new"].TurnCount)
	}
	if byID["sess-old"].TurnCount != 0 {
		t.Fatalf("sess-old turn_count = %d, want 0", byID["sess-old"].TurnCount)
	}
	if byID["sess-old"].Status != "ended" {
		t.Fatalf("sess-old status = %q, want ended", byID["sess-old"].Status)
	}
	if byID["sess-mid"].Status != "ready" {
		t.Fatalf("sess-mid status = %q, want ready", byID["sess-mid"].Status)
	}
	if byID["sess-new"].Status != "starting" {
		t.Fatalf("sess-new status = %q, want starting", byID["sess-new"].Status)
	}
	if byID["sess-eval"].Kind != data.PresenceKindEval {
		t.Fatalf("sess-eval kind = %q", byID["sess-eval"].Kind)
	}
	if byID["sess-new"].PresenceSlug != "donor-list-a" {
		t.Fatalf("sess-new slug = %q", byID["sess-new"].PresenceSlug)
	}

	if n, err := sessions.CountRecent(ctx, data.ListRecentFilter{Limit: 2}); err != nil || n != len(all) {
		t.Fatalf("count %d (%v), want %d", n, err, len(all))
	}
	limited, err := sessions.ListRecent(ctx, data.ListRecentFilter{Limit: 2})
	if err != nil {
		t.Fatalf("ListRecent limit: %v", err)
	}
	if len(limited) != 2 || limited[0].ID != "sess-eval" || limited[1].ID != "sess-new" {
		t.Fatalf("limited = %#v", limited)
	}

	byPresence, err := sessions.ListRecent(ctx, data.ListRecentFilter{PresenceID: realA})
	if err != nil {
		t.Fatalf("ListRecent presence: %v", err)
	}
	if len(byPresence) != 2 || byPresence[0].ID != "sess-new" || byPresence[1].ID != "sess-old" {
		t.Fatalf("byPresence = %#v", byPresence)
	}

	evals, err := sessions.ListRecent(ctx, data.ListRecentFilter{Kind: data.PresenceKindEval})
	if err != nil {
		t.Fatalf("ListRecent kind: %v", err)
	}
	if len(evals) != 1 || evals[0].ID != "sess-eval" {
		t.Fatalf("evals = %#v", evals)
	}

	reals, err := sessions.ListRecent(ctx, data.ListRecentFilter{Kind: data.PresenceKindReal})
	if err != nil {
		t.Fatalf("ListRecent real: %v", err)
	}
	if len(reals) != 3 {
		t.Fatalf("reals = %#v", reals)
	}
}

// Purging an eval trial used to delete its usage with its sessions, so the
// source presence's summary showed 0 eval tokens however many evals ran.
func TestSessionStore_PurgeEvalKeepsUsageOnTheSource(t *testing.T) {
	t.Parallel()
	db := openSessionTestDB(t)
	ctx := context.Background()
	presences := data.NewPresenceRepo(db)
	sessions := data.NewSessionRepo(db)

	sourceID, err := presences.Create(ctx, "Aina", "donor-keep-usage")
	if err != nil {
		t.Fatal(err)
	}
	for i, slug := range []string{"eval-keep-a", "eval-keep-b"} {
		evalID, err := presences.CreateEval(ctx, "Eval", slug)
		if err != nil {
			t.Fatal(err)
		}
		if err := presences.SetSourcePresence(ctx, evalID, sourceID); err != nil {
			t.Fatal(err)
		}
		sid := "sess-" + slug
		if err := sessions.Create(ctx, data.SessionCreate{ID: sid, PresenceID: evalID, LivekitRoom: "r-" + sid, ListenerID: "eval", Role: "listener", TextMode: true}); err != nil {
			t.Fatal(err)
		}
		if err := sessions.MergeUsage(ctx, sid, data.UsageDelta{
			InputTokens: 1000, OutputTokens: 50, CachedTokens: 600,
			Buckets: []data.UsageBucket{{Component: "realtime", Provider: "anthropic", Model: "claude-sonnet-5", InputTokens: 1000, OutputTokens: 50, CachedTokens: 600}},
		}); err != nil {
			t.Fatal(err)
		}
		if err := presences.PurgeEval(ctx, slug); err != nil {
			t.Fatalf("PurgeEval %d: %v", i, err)
		}
	}
	rt, err := sessions.PresenceRuntime(ctx, sourceID)
	if err != nil {
		t.Fatal(err)
	}
	if rt.EvalInputTokens != 2000 || rt.EvalOutputTokens != 100 || rt.EvalCachedTokens != 1200 {
		t.Fatalf("eval totals = %d/%d/%d", rt.EvalInputTokens, rt.EvalOutputTokens, rt.EvalCachedTokens)
	}
	if len(rt.Breakdown) != 1 || rt.Breakdown[0].InputTokens != 2000 || rt.Breakdown[0].Provider != "anthropic" {
		t.Fatalf("breakdown = %+v", rt.Breakdown)
	}
	if rt.SessionCount != 0 {
		t.Fatalf("purged trials counted as the source's sessions: %d", rt.SessionCount)
	}
}
