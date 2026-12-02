//go:build sqlite_fts5

package data_test

import (
	"context"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

// sessionDeleteFixture is two presences with listener and donor sessions,
// their turns, traces, transcript rows, log entries and memorome pages.
type sessionDeleteFixture struct {
	db       *data.DB
	sessions *data.SessionRepo
	booth    string // presence id
	other    string
	day1     time.Time
	day2     time.Time
}

func newSessionDeleteFixture(t *testing.T) sessionDeleteFixture {
	t.Helper()
	ctx := context.Background()
	db := openSessionTestDB(t)
	presences := data.NewPresenceRepo(db)
	booth, err := presences.Create(ctx, "Aina Kaarnisto", "slush-aina")
	if err != nil {
		t.Fatal(err)
	}
	other, err := presences.Create(ctx, "Aina Kaarnisto", "donor-aina")
	if err != nil {
		t.Fatal(err)
	}
	f := sessionDeleteFixture{
		db: db, sessions: data.NewSessionRepo(db), booth: booth, other: other,
		day1: time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC),
		day2: time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC),
	}
	type seed struct {
		id, presence, listener, role string
		created                      time.Time
		live                         bool
	}
	for _, s := range []seed{
		{"s1", booth, "kaisa", "listener", f.day1, false},
		{"s2", booth, "kaisa", "listener", f.day2, false},
		{"s3", booth, "anton_x", "listener", f.day1, false},
		{"s4", booth, "kaisa", "listener", f.day2.Add(time.Hour), true},
		{"d1", booth, "", "donor", f.day1, false},
		{"q1", other, "kaisa", "listener", f.day1, false},
	} {
		if err := f.sessions.Create(ctx, data.SessionCreate{ID: s.id, PresenceID: s.presence, ListenerID: s.listener, Role: s.role}); err != nil {
			t.Fatal(err)
		}
		if err := f.sessions.AppendTurn(ctx, s.id, "t1", "Should I leave him?", `{}`); err != nil {
			t.Fatal(err)
		}
		if err := f.sessions.AppendTurn(ctx, s.id, "t2", "Do you remember me?", `{}`); err != nil {
			t.Fatal(err)
		}
		if err := f.sessions.PutTrace(ctx, data.SessionTraceRecord{SessionID: s.id, TurnID: "t1", Spans: `[]`}); err != nil {
			t.Fatal(err)
		}
		if err := f.sessions.AddUserTurns(ctx, s.id, 2); err != nil {
			t.Fatal(err)
		}
		mustExec(t, db, `UPDATE sessions SET created_at = ? WHERE id = ?`, s.created.Unix(), s.id)
		if s.live {
			if err := f.sessions.Heartbeat(ctx, s.id); err != nil {
				t.Fatal(err)
			}
		} else if err := f.sessions.Close(ctx, s.id); err != nil {
			t.Fatal(err)
		}
		mustExec(t, db, `INSERT INTO conversations (id, session_id, presence_id, listener_id, role, content_text) VALUES (?, ?, ?, ?, 'user', 'Should I leave him?')`,
			s.id+"-c1", s.id, s.presence, s.listener)
		mustExec(t, db, `INSERT INTO memorome_log (presence_id, session_id, op, path, summary) VALUES (?, ?, 'write', '', 'asked about leaving')`,
			s.presence, s.id)
	}
	for i, p := range []struct{ presence, path string }{
		{booth, "compiled/kodama/listeners/kaisa/synthesis/current.md"},
		{booth, "compiled/kodama/listeners/anton_x/topics/leaving.md"},
		{booth, "compiled/kodama/listeners/antonXx/topics/mill.md"}, // "_" must not match X
		{booth, "compiled/people/aina.md"},
		{booth, "raw/transcripts/session-s3.md"},
		{other, "compiled/kodama/listeners/anton_x/topics/leaving.md"},
	} {
		mustExec(t, db, `INSERT INTO memorome_pages (id, presence_id, path, content) VALUES (?, ?, ?, 'text')`,
			"page-"+string(rune('a'+i)), p.presence, p.path)
		mustExec(t, db, `INSERT INTO memorome_log (presence_id, op, path, summary) VALUES (?, 'write', ?, 'wrote a page')`, p.presence, p.path)
	}
	return f
}

func mustExec(t *testing.T, db *data.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func count(t *testing.T, db *data.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func ids(p data.SessionDeletePlan) []string { return p.SessionIDs() }

func sameIDs(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// A listener's sessions are picked on its presence only, a live one is left
// alone, and while it is live the listener's memory folder stays.
func TestPlanContentDelete_ByListenerSkipsLiveAndKeepsFolder(t *testing.T) {
	t.Parallel()
	f := newSessionDeleteFixture(t)
	ctx := context.Background()

	plan, err := f.sessions.PlanContentDelete(ctx, data.SessionDeleteFilter{PresenceID: f.booth, ListenerID: "kaisa"})
	if err != nil {
		t.Fatal(err)
	}
	if !sameIDs(ids(plan), "s1", "s2") || len(plan.Live) != 1 || plan.Live[0].ID != "s4" {
		t.Fatalf("sessions %v, live %+v", ids(plan), plan.Live)
	}
	if len(plan.Listeners) != 1 || plan.Listeners[0].Deleted || plan.Listeners[0].RemainingSessions != 1 {
		t.Fatalf("listeners %+v", plan.Listeners)
	}
	if plan.Turns != 4 || plan.Traces != 2 || plan.Conversations != 2 || plan.Pages != 0 || plan.LogEntries != 2 {
		t.Fatalf("counts %+v", plan)
	}

	// Once the live session ends, it is picked too and the folder goes.
	if err := f.sessions.Close(ctx, "s4"); err != nil {
		t.Fatal(err)
	}
	plan, err = f.sessions.PlanContentDelete(ctx, data.SessionDeleteFilter{PresenceID: f.booth, ListenerID: "kaisa"})
	if err != nil {
		t.Fatal(err)
	}
	if !sameIDs(ids(plan), "s1", "s2", "s4") || len(plan.Live) != 0 {
		t.Fatalf("sessions %v, live %+v", ids(plan), plan.Live)
	}
	if !plan.Listeners[0].Deleted || plan.Listeners[0].Folder != "compiled/kodama/listeners/kaisa/" {
		t.Fatalf("listeners %+v", plan.Listeners)
	}
	if plan.Pages != 1 || plan.LogEntries != 4 {
		t.Fatalf("pages %d, log entries %d", plan.Pages, plan.LogEntries)
	}
}

// A range picks every listener's sessions in it, never a donor session;
// deleting removes their content and keeps their rows and counts.
func TestDeleteContent_RangeKeepsCountsAndOtherData(t *testing.T) {
	t.Parallel()
	f := newSessionDeleteFixture(t)
	ctx := context.Background()

	plan, err := f.sessions.PlanContentDelete(ctx, data.SessionDeleteFilter{PresenceID: f.booth, From: f.day1.Add(-time.Hour), Until: f.day2.Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if !sameIDs(ids(plan), "s1", "s3") {
		t.Fatalf("sessions %v", ids(plan))
	}
	byListener := map[string]data.ListenerMemory{}
	for _, l := range plan.Listeners {
		byListener[l.ListenerID] = l
	}
	if byListener["kaisa"].Deleted || byListener["kaisa"].RemainingSessions != 2 || !byListener["anton_x"].Deleted {
		t.Fatalf("listeners %+v", plan.Listeners)
	}

	done, err := f.sessions.DeleteContent(ctx, f.booth, plan)
	if err != nil {
		t.Fatal(err)
	}
	// anton_x's page and s3's raw transcript page; not antonXx's page.
	if done.Turns != 4 || done.Traces != 2 || done.Conversations != 2 || done.Pages != 2 || done.LogEntries != 3 {
		t.Fatalf("deleted %+v", done)
	}

	for _, id := range []string{"s1", "s3"} {
		if n := count(t, f.db, `SELECT COUNT(*) FROM session_turns WHERE session_id = ?`, id); n != 0 {
			t.Fatalf("%s keeps %d turns", id, n)
		}
		var turns int
		var deleted, maintained *int64
		if err := f.db.QueryRow(ctx, `SELECT user_turns, content_deleted_at, maintained_at FROM sessions WHERE id = ?`, id).Scan(&turns, &deleted, &maintained); err != nil {
			t.Fatalf("%s row: %v", id, err)
		}
		if turns != 2 || deleted == nil || maintained == nil {
			t.Fatalf("%s row: user_turns %d, content_deleted_at %v, maintained_at %v", id, turns, deleted, maintained)
		}
	}
	for _, id := range []string{"s2", "s4", "d1", "q1"} {
		if n := count(t, f.db, `SELECT COUNT(*) FROM session_turns WHERE session_id = ?`, id); n != 2 {
			t.Fatalf("%s has %d turns, want 2", id, n)
		}
		if n := count(t, f.db, `SELECT COUNT(*) FROM conversations WHERE session_id = ?`, id); n != 1 {
			t.Fatalf("%s has %d transcript rows, want 1", id, n)
		}
	}
	for _, p := range []struct {
		presence, path string
		want           int
	}{
		{f.booth, "compiled/kodama/listeners/anton_x/topics/leaving.md", 0},
		{f.booth, "raw/transcripts/session-s3.md", 0},
		{f.booth, "compiled/kodama/listeners/antonXx/topics/mill.md", 1},
		{f.booth, "compiled/kodama/listeners/kaisa/synthesis/current.md", 1},
		{f.booth, "compiled/people/aina.md", 1},
		{f.other, "compiled/kodama/listeners/anton_x/topics/leaving.md", 1},
	} {
		if n := count(t, f.db, `SELECT COUNT(*) FROM memorome_pages WHERE presence_id = ? AND path = ?`, p.presence, p.path); n != p.want {
			t.Fatalf("%s: %d pages, want %d", p.path, n, p.want)
		}
	}

	list, err := f.sessions.ListRecent(ctx, data.ListRecentFilter{PresenceID: f.booth})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if gone := s.ContentDeletedAt != nil; gone != (s.ID == "s1" || s.ID == "s3") {
			t.Fatalf("%s content_deleted_at %v", s.ID, s.ContentDeletedAt)
		}
		if s.ID == "s3" && (s.ListenerID != "anton_x" || s.TurnCount != 0 || s.UserTurns != 2) {
			t.Fatalf("s3 summary %+v", s)
		}
	}

	// Running again finds the same sessions, already deleted, and removes
	// nothing more.
	again, err := f.sessions.PlanContentDelete(ctx, data.SessionDeleteFilter{PresenceID: f.booth, From: f.day1.Add(-time.Hour), Until: f.day2.Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if !sameIDs(ids(again), "s1", "s3") || again.Sessions[0].ContentDeletedAt == nil {
		t.Fatalf("again %+v", again.Sessions)
	}
	done, err = f.sessions.DeleteContent(ctx, f.booth, again)
	if err != nil {
		t.Fatal(err)
	}
	if done.Turns+done.Traces+done.Conversations+done.Pages+done.LogEntries != 0 {
		t.Fatalf("second run deleted %+v", done)
	}
}
