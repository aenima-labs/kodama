//go:build sqlite_fts5

package memorome

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
)

func TestListenerMissPath(t *testing.T) {
	for _, tc := range []struct{ listener, turn, want string }{
		{"L_anna", "Where did Aina go to school?", "compiled/kodama/listeners/L_anna/voids/asked-where-aina-go-school.md"},
		{"L_anna", "So, um, where did Aina go to school", "compiled/kodama/listeners/L_anna/voids/asked-where-aina-go-school.md"},
		{"L_anna", "I was thinking about her mill. Where did Aina go to school? I never asked.", "compiled/kodama/listeners/L_anna/voids/asked-where-aina-go-school.md"},
		{"L_anna", "Tell me about Pispala, the sewing room, the yellow light, the looms and the lake", "compiled/kodama/listeners/L_anna/voids/asked-pispala-sewing-room-yellow-light-looms-lake.md"},
		{"L_anna", "Um, so?", ""},
		{"", "Where did Aina go to school?", ""},
	} {
		if got := ListenerMissPath(tc.listener, tc.turn); got != tc.want {
			t.Errorf("ListenerMissPath(%q, %q) = %q, want %q", tc.listener, tc.turn, got, tc.want)
		}
	}
}

func TestRecordListenerMiss(t *testing.T) {
	ctx := context.Background()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "miss.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	presenceID, err := data.NewPresenceRepo(db).Create(ctx, "Aina", "aina-miss")
	if err != nil {
		t.Fatal(err)
	}
	pages := data.NewMemoromePageRepo(db)
	root := t.TempDir()
	first := time.Date(2026, 11, 20, 18, 0, 0, 0, time.UTC)

	miss := ListenerMiss{ListenerID: "L_anna", ListenerName: "Anna", SessionID: "s1", Question: "Where did Aina go to school?", Reason: "no page on her schooling", When: first}
	path, err := RecordListenerMiss(ctx, pages, root, presenceID, miss)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(path, "compiled/kodama/listeners/L_anna/voids/") {
		t.Fatalf("path = %s, want it in the listener's own voids/", path)
	}
	// The same turn again (a retry) adds nothing; the same question in a later
	// session, worded a little differently, adds to the same page.
	if _, err := RecordListenerMiss(ctx, pages, root, presenceID, miss); err != nil {
		t.Fatal(err)
	}
	again := miss
	again.SessionID, again.Question, again.Reason, again.When = "s2", "So where did Aina go to school", "", first.Add(48*time.Hour)
	if p, err := RecordListenerMiss(ctx, pages, root, presenceID, again); err != nil || p != path {
		t.Fatalf("second miss = %q, %v; want the same page %s", p, err, path)
	}

	all, err := pages.List(ctx, presenceID, "compiled/")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("pages = %v, want one void page", all)
	}
	page, err := pages.Get(ctx, presenceID, path)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := data.ParsePageMetadata(page.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	if meta["origin"] != "listener_miss" || meta["lifecycle"] != "open" {
		t.Errorf("origin, lifecycle = %v, %v", meta["origin"], meta["lifecycle"])
	}
	asked, _ := meta["asked"].([]any)
	if len(asked) != 2 {
		t.Fatalf("asked = %v, want two entries", asked)
	}
	one, _ := asked[0].(map[string]any)
	if one["date"] != "2026-11-20" || one["session"] != "raw/transcripts/session-s1.md" || one["question"] != "Where did Aina go to school?" || one["reason"] != "no page on her schooling" {
		t.Errorf("first asked entry = %v", one)
	}
	if sources, _ := meta["sources"].([]any); len(sources) != 2 {
		t.Errorf("sources = %v, want both sessions", sources)
	}
	if !strings.Contains(page.Content, "Anna asked this") || !strings.Contains(page.Content, "Asked 2 times, first on 2026-11-20.") {
		t.Errorf("body = %q", page.Content)
	}

	voids, err := pages.Voids(ctx, presenceID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(voids) != 1 || voids[0].Path != path || voids[0].Origin != "listener_miss" || voids[0].Lifecycle != "open" {
		t.Errorf("memorome_voids = %+v", voids)
	}

	onDisk, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	if fileMeta, _, err := ImportPage(string(onDisk)); err != nil || fileMeta["origin"] != "listener_miss" {
		t.Errorf("file on disk: %v, %v", fileMeta, err)
	}
	logMD, err := os.ReadFile(filepath.Join(root, "compiled/kodama/listeners/L_anna/log.md"))
	if err != nil || strings.Count(string(logMD), path) != 3 {
		t.Errorf("listener log.md = %q, %v; want one line per miss", logMD, err)
	}
	if _, err := os.Stat(filepath.Join(root, "compiled/log.md")); err == nil {
		t.Error("the miss was logged in the donor's log.md")
	}

	// Kodama abstaining again reopens a void the memorizer had closed.
	closed := strings.Replace(string(onDisk), "lifecycle: open", "lifecycle: filled", 1)
	if _, _, err := StorePage(ctx, pages, presenceID, path, closed, first); err != nil {
		t.Fatal(err)
	}
	third := again
	third.SessionID = "s3"
	if _, err := RecordListenerMiss(ctx, pages, root, presenceID, third); err != nil {
		t.Fatal(err)
	}
	if v, _ := pages.Voids(ctx, presenceID, path, "open"); len(v) != 1 {
		t.Errorf("void after a third miss = %+v, want open", v)
	}
}

func TestGuardKeepsListenerMissesOutOfTheDonorTree(t *testing.T) {
	void := pageWith("title: School\norigin: listener_miss\nlifecycle: open", "Someone asked about school.")
	for path, want := range map[string]string{
		"compiled/voids/school.md":                            "origin: listener_miss",
		"compiled/kodama/listeners/L_1/entities/school.md":    "origin: listener_miss",
		"compiled/kodama/voids/school.md":                     "origin: listener_miss",
		"compiled/kodama/listeners/L_1/voids/asked-school.md": "",
	} {
		wantRefusal(t, CheckWrite(path, void, nil), want)
	}
	wantRefusal(t, CheckWrite("compiled/voids/school.md", strings.Replace(void, "listener_miss", "deferral", 1), nil), "")
}
