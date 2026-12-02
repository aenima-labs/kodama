//go:build sqlite_fts5

package data

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestRewriteCompiledPathsPreservesEmbeddings(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "presence.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec(context.Background(),
		`INSERT INTO memorome_pages (id, presence_id, path, title, content, embedding)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		"p1", "pres", "wiki/events/railway-career.md", "Railway", "drove trains", []byte{1, 2, 3, 4},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := rewriteCompiledPaths(db.db); err != nil {
		t.Fatal(err)
	}

	var pathOut, title string
	var emb []byte
	if err := db.QueryRow(context.Background(),
		`SELECT path, title, embedding FROM memorome_pages WHERE id = 'p1'`,
	).Scan(&pathOut, &title, &emb); err != nil {
		t.Fatal(err)
	}
	if pathOut != "compiled/events/railway-career.md" {
		t.Fatalf("path = %q", pathOut)
	}
	if title != "Railway" {
		t.Fatalf("title = %q", title)
	}
	if string(emb) != "\x01\x02\x03\x04" {
		t.Fatalf("embedding not preserved: %v", emb)
	}
}

func TestRenameWikiTables(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "presence.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := db.db.Exec(`ALTER TABLE memorome_pages RENAME TO wiki_pages`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`ALTER TABLE memorome_log RENAME TO wiki_log`); err != nil {
		t.Fatal(err)
	}
	if err := renameWikiTables(db.db); err != nil {
		t.Fatal(err)
	}
	has, err := tableExists(db.db, "memorome_pages")
	if err != nil || !has {
		t.Fatalf("memorome_pages missing after rename: %v", err)
	}
	hasLog, err := tableExists(db.db, "memorome_log")
	if err != nil || !hasLog {
		t.Fatalf("memorome_log missing after rename: %v", err)
	}
}

func TestRenameWikiTablesIdempotentOnFreshDB(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "fresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
}

func TestOpenSQLiteMigratesLegacyWikiPagesAndFTS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kodama.db")
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx,
		`INSERT INTO memorome_pages (id, presence_id, path, title, content, embedding)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		"p1", "pres", "wiki/events/railway-career.md", "Railway", "drove trains", []byte{1, 2, 3, 4},
	); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`DROP TRIGGER IF EXISTS memorome_pages_ai`,
		`DROP TRIGGER IF EXISTS memorome_pages_ad`,
		`DROP TRIGGER IF EXISTS memorome_pages_au`,
		`DROP TABLE IF EXISTS memorome_pages_fts`,
		`ALTER TABLE memorome_pages RENAME TO wiki_pages`,
		`ALTER TABLE memorome_log RENAME TO wiki_log`,
		`CREATE VIRTUAL TABLE wiki_pages_fts USING fts5(title, content, content=wiki_pages, content_rowid=rowid)`,
		`CREATE TRIGGER wiki_pages_au AFTER UPDATE ON wiki_pages BEGIN
			INSERT INTO wiki_pages_fts(wiki_pages_fts, rowid, title, content)
			    VALUES ('delete', old.rowid, old.title, old.content);
			INSERT INTO wiki_pages_fts(rowid, title, content)
			    VALUES (new.rowid, new.title, new.content);
		END`,
		`INSERT INTO wiki_pages_fts(wiki_pages_fts) VALUES('rebuild')`,
	} {
		if _, err := db.db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	db.Close()

	reopened, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()

	var pathOut string
	var emb []byte
	if err := reopened.QueryRow(ctx,
		`SELECT path, embedding FROM memorome_pages WHERE id = 'p1'`,
	).Scan(&pathOut, &emb); err != nil {
		t.Fatal(err)
	}
	if pathOut != "compiled/events/railway-career.md" {
		t.Fatalf("path = %q", pathOut)
	}
	// Opening drops a whole-page vector: pages are embedded in chunks now.
	if emb != nil {
		t.Fatalf("whole-page vector kept: %v", emb)
	}
	hasLegacy, err := tableExists(reopened.db, "wiki_pages")
	if err != nil || hasLegacy {
		t.Fatalf("wiki_pages still present: has=%v err=%v", hasLegacy, err)
	}
}

func TestOpenSQLiteRestemsLegacyFTS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE memorome_pages (
			id TEXT PRIMARY KEY,
			presence_id TEXT NOT NULL,
			path TEXT NOT NULL,
			title TEXT NOT NULL DEFAULT '',
			content TEXT NOT NULL DEFAULT '',
			embedding BLOB,
			file_mtime INTEGER NOT NULL DEFAULT 0,
			indexed_at INTEGER NOT NULL DEFAULT 0,
			UNIQUE (presence_id, path)
		)`,
		`CREATE VIRTUAL TABLE memorome_pages_fts USING fts5(title, content, content=memorome_pages, content_rowid=rowid)`,
		`INSERT INTO memorome_pages (id, presence_id, path, title, content)
		 VALUES ('p1', 'pres', 'compiled/events/railway.md', 'Railway', 'the railways')`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	hits, err := NewMemoromePageRepo(db).Search(context.Background(), "pres", "railway", nil, "", 5, PageFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Path != "compiled/events/railway.md" {
		t.Fatalf("hits = %#v", hits)
	}
}

func TestRenameFactKeysMovesLocaleToHomeLocation(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "presence.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	presenceID, err := NewPresenceRepo(db).Create(context.Background(), "Test Donor", "test-donor")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(
		`INSERT INTO onboarding_facts (presence_id, key, value, source) VALUES (?, 'locale', 'Tampere, Finland', 'voice')`,
		presenceID,
	); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second pass must be a no-op
		if err := renameFactKeys(db.db); err != nil {
			t.Fatal(err)
		}
	}

	var key, value string
	if err := db.db.QueryRow(`SELECT key, value FROM onboarding_facts WHERE presence_id = ?`, presenceID).Scan(&key, &value); err != nil {
		t.Fatal(err)
	}
	if key != "home_location" || value != "Tampere, Finland" {
		t.Fatalf("fact = %q: %q", key, value)
	}
}
