package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
)

// A dry run changes nothing; a delete removes the listener's turns, its
// memory folder and the raw transcript on disk, and keeps the donor's
// pages and the session row.
func TestSessionDeleteAPI(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := data.OpenSQLite(filepath.Join(dir, "kodama.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	presences := data.NewPresenceRepo(db)
	presenceID, err := presences.Create(ctx, "Aina Kaarnisto", "slush-aina")
	if err != nil {
		t.Fatal(err)
	}
	sessions := data.NewSessionRepo(db)
	if err := sessions.Create(ctx, data.SessionCreate{ID: "s1", PresenceID: presenceID, ListenerID: "kaisa", Role: "listener"}); err != nil {
		t.Fatal(err)
	}
	if err := sessions.AppendTurn(ctx, "s1", "t1", "Should I leave him?", `{}`); err != nil {
		t.Fatal(err)
	}
	if err := sessions.Close(ctx, "s1"); err != nil {
		t.Fatal(err)
	}

	root := filepath.Join(dir, "memoromes")
	files := []string{
		"slush-aina/compiled/kodama/listeners/kaisa/synthesis/current.md",
		"slush-aina/compiled/kodama/listeners/kaisa/voids/partner.md",
		"slush-aina/raw/transcripts/session-s1.md",
		"slush-aina/compiled/people/aina.md",
	}
	for _, f := range files {
		abs := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte("text"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &config.Config{Auth: config.AuthConfig{AdminToken: "admin"}}
	mux := http.NewServeMux()
	registerSessionDeleteRoutes(mux, cfg, db, presences, root)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	post := func(t *testing.T, token, body string) (int, sessionDeleteResponse, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/admin/presences/slush-aina/sessions/delete", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		var out sessionDeleteResponse
		_ = json.Unmarshal(raw, &out)
		return resp.StatusCode, out, string(raw)
	}
	exists := func(rel string) bool {
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		return err == nil
	}

	if code, _, _ := post(t, "donor", `{"listener_id":"kaisa"}`); code != http.StatusUnauthorized {
		t.Fatalf("donor token: %d", code)
	}
	if code, _, body := post(t, "admin", `{}`); code != http.StatusBadRequest {
		t.Fatalf("no filter: %d %s", code, body)
	}
	if code, _, body := post(t, "admin", `{"from":"2026-11-18T00:00:00Z","until":"2026-11-17T00:00:00Z"}`); code != http.StatusBadRequest {
		t.Fatalf("backwards range: %d %s", code, body)
	}

	code, dry, body := post(t, "admin", `{"listener_id":"kaisa"}`)
	if code != http.StatusOK || !dry.DryRun || len(dry.Sessions) != 1 || dry.Turns != 1 || dry.Files != 3 {
		t.Fatalf("dry run: %d %s", code, body)
	}
	for _, f := range files {
		if !exists(f) {
			t.Fatalf("dry run removed %s", f)
		}
	}

	// In the running service the memorome indexer drops a page's row as soon
	// as its file is gone. The trigger does that before the delete reaches the
	// pages: the report still counts them.
	for _, q := range []string{
		`INSERT INTO memorome_pages (id, presence_id, path, content) VALUES ('p1', '` + presenceID + `', 'compiled/kodama/listeners/kaisa/synthesis/current.md', 'text')`,
		`CREATE TRIGGER indexer_first AFTER DELETE ON session_turns BEGIN DELETE FROM memorome_pages WHERE id = 'p1'; END`,
	} {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	code, done, body := post(t, "admin", `{"listener_id":"kaisa","delete":true}`)
	if code != http.StatusOK || done.DryRun || done.Turns != 1 || done.Pages != 1 || done.Files != 3 || len(done.DeletedFolders()) != 1 {
		t.Fatalf("delete: %d %s", code, body)
	}
	for _, f := range files[:3] {
		if exists(f) {
			t.Fatalf("%s survived the delete", f)
		}
	}
	if !exists("slush-aina/compiled/people/aina.md") {
		t.Fatal("the delete removed a donor page")
	}
	got, err := sessions.Get(ctx, "s1")
	if err != nil {
		t.Fatalf("session row: %v", err)
	}
	if len(got.Turns) != 0 {
		t.Fatalf("turns left: %+v", got.Turns)
	}
}

func TestTranscriptRelRefusesPathsOutOfTheFolder(t *testing.T) {
	for _, id := range []string{"", "../x", "a/b", `a\b`, ".."} {
		if _, ok := transcriptRel(id); ok {
			t.Fatalf("%q accepted", id)
		}
	}
	if rel, ok := transcriptRel("0b1c-2d"); !ok || rel != "raw/transcripts/session-0b1c-2d.md" {
		t.Fatalf("got %q %v", rel, ok)
	}
}
