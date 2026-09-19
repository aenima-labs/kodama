//go:build sqlite_fts5

package data_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
)

func TestPromptRepo_SeedAndIdempotentOpen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kodama.db")
	ctx := context.Background()

	db, err := data.OpenSQLite(path)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	repo := data.NewPromptRepo(db)
	listed, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(listed) != 3 {
		t.Fatalf("seed names = %d, want 3", len(listed))
	}
	for _, n := range listed {
		if len(n.Versions) != 1 || n.Versions[0] != 1 {
			t.Fatalf("%s versions = %v, want [1]", n.Name, n.Versions)
		}
		p, err := repo.Get(ctx, n.Name, 1)
		if err != nil {
			t.Fatalf("Get %s: %v", n.Name, err)
		}
		if p.Prompt != data.FactoryPrompt(n.Name) {
			t.Fatalf("%s v1 body != factory", n.Name)
		}
	}
	db.Close()

	again, err := data.OpenSQLite(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { again.Close() })
	listed, err = data.NewPromptRepo(again).List(ctx)
	if err != nil {
		t.Fatalf("List after reopen: %v", err)
	}
	if len(listed) != 3 {
		t.Fatalf("reopen names = %d, want 3", len(listed))
	}
	for _, n := range listed {
		if len(n.Versions) != 1 || n.Versions[0] != 1 {
			t.Fatalf("reopen %s versions = %v", n.Name, n.Versions)
		}
	}
}

func TestPromptRepo_InsertDedupAndBump(t *testing.T) {
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	repo := data.NewPromptRepo(db)
	ctx := context.Background()

	same, err := repo.Insert(ctx, data.PromptFriend, data.FactoryPrompt(data.PromptFriend))
	if err != nil {
		t.Fatalf("Insert same: %v", err)
	}
	if same.Version != 1 {
		t.Fatalf("same body version = %d, want 1", same.Version)
	}

	next, err := repo.Insert(ctx, data.PromptFriend, "friend body v2")
	if err != nil {
		t.Fatalf("Insert v2: %v", err)
	}
	if next.Version != 2 || next.Prompt != "friend body v2" {
		t.Fatalf("v2 = %+v", next)
	}
	latest, err := repo.Latest(ctx, data.PromptFriend)
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if latest.Version != 2 {
		t.Fatalf("Latest version = %d, want 2", latest.Version)
	}
}

func TestPromptRepo_MirrorLatestOverwrites(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "kodama.db")
	db, err := data.OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "prompts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	wrong := filepath.Join(dir, "friend.md")
	if err := os.WriteFile(wrong, []byte("stale local edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := data.MaybeMirrorLatest(ctx, db, false, dbPath, dir); err != nil {
		t.Fatalf("file_sync false: %v", err)
	}
	got, err := os.ReadFile(wrong)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "stale local edit\n" {
		t.Fatalf("false sync overwrote mirror")
	}

	if err := data.MaybeMirrorLatest(ctx, db, true, dbPath, dir); err != nil {
		t.Fatalf("MirrorLatest: %v", err)
	}
	for _, name := range []string{data.PromptFriend, data.PromptInterviewer, data.PromptSchemaDefault} {
		body, err := os.ReadFile(filepath.Join(dir, name+".md"))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		want := data.FactoryPrompt(name) + "\n"
		if string(body) != want {
			t.Fatalf("%s.md = %q, want factory", name, body[:min(len(body), 40)])
		}
	}
}

func TestMirrorDir_Default(t *testing.T) {
	got := data.MirrorDir("/data/kodama.db", "")
	if got != "/data/prompts" {
		t.Fatalf("MirrorDir = %q, want /data/prompts", got)
	}
	got = data.MirrorDir("/data/kodama.db", "/tmp/review")
	if got != "/tmp/review" {
		t.Fatalf("configured MirrorDir = %q", got)
	}
}
