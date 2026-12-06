//go:build sqlite_fts5

package data_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/memorome/chunk"
)

func openTestDB(t *testing.T) *data.DB {
	t.Helper()
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestPresenceRepo_CreateAndResolve(t *testing.T) {
	db := openTestDB(t)
	repo := data.NewPresenceRepo(db)
	ctx := context.Background()

	id, err := repo.Create(ctx, "Alice", "alice")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if id == "" {
		t.Fatal("got empty id")
	}

	resolved, err := repo.ResolveSlug(ctx, "alice")
	if err != nil {
		t.Fatalf("ResolveSlug: %v", err)
	}
	if resolved != id {
		t.Fatalf("ResolveSlug returned %q, want %q", resolved, id)
	}

	presences, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(presences) != 1 {
		t.Fatalf("expected 1 presence, got %d", len(presences))
	}
}

func TestPresenceRepo_SettingsRoundTrip(t *testing.T) {
	db := openTestDB(t)
	repo := data.NewPresenceRepo(db)
	ctx := context.Background()

	id, err := repo.Create(ctx, "Carol", "carol")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	_, err = repo.GetActiveSettings(ctx, id)
	if !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("GetActiveSettings (initial): %v", err)
	}

	const doc = `{"models":{},"prompts":{"friend":1,"interviewer":1,"schema_default":1}}`
	row, err := repo.InsertPresenceSettings(ctx, id, doc, "test")
	if err != nil {
		t.Fatalf("InsertPresenceSettings: %v", err)
	}
	if row.Active {
		t.Fatal("draft should not be active")
	}
	if err := repo.DeployPresenceSettings(ctx, id, row.ID); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	got, err := repo.GetActiveSettings(ctx, id)
	if err != nil {
		t.Fatalf("GetActiveSettings: %v", err)
	}
	if string(got.Document) != doc {
		t.Fatalf("document = %s, want %s", got.Document, doc)
	}
	if err := repo.UpdatePresenceSettingsDocument(ctx, row.ID, doc); !errors.Is(err, catalog.ErrFrozen) {
		t.Fatalf("update frozen: %v", err)
	}
}

func TestPresenceRepo_Delete(t *testing.T) {
	db := openTestDB(t)
	repo := data.NewPresenceRepo(db)
	ctx := context.Background()

	if _, err := repo.Create(ctx, "Bob", "bob"); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := repo.DeleteSlug(ctx, "bob"); err != nil {
		t.Fatalf("DeleteSlug: %v", err)
	}

	if _, err := repo.ResolveSlug(ctx, "bob"); err == nil {
		t.Fatal("expected ResolveSlug to fail after delete, got nil error")
	}

	presences, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(presences) != 0 {
		t.Fatalf("expected 0 presences after delete, got %d", len(presences))
	}
}

func TestPresenceRepo_DeleteMissingSlug(t *testing.T) {
	db := openTestDB(t)
	repo := data.NewPresenceRepo(db)
	ctx := context.Background()

	err := repo.DeleteSlug(ctx, "does-not-exist")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}

func TestPresenceRepo_UpsertMirrorYieldsCollidingSlug(t *testing.T) {
	db := openTestDB(t)
	repo := data.NewPresenceRepo(db)
	ctx := context.Background()

	oldID, err := repo.Create(ctx, "Elias", "donor-elias")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	catalogID := "11111111-1111-1111-1111-111111111111"
	if err := repo.UpsertMirror(ctx, catalogID, "Elias Karvonen", "donor-elias", "real"); err != nil {
		t.Fatalf("UpsertMirror: %v", err)
	}
	got, err := repo.GetBySlug(ctx, "donor-elias")
	if err != nil {
		t.Fatalf("GetBySlug: %v", err)
	}
	if got.ID != catalogID {
		t.Fatalf("catalog slug owner %s, want %s", got.ID, catalogID)
	}
	orphans, err := repo.ListAll(ctx)
	if err != nil {
		t.Fatalf("ListAll: %v", err)
	}
	var foundOld bool
	for _, p := range orphans {
		if p.ID == oldID {
			foundOld = true
			if p.Slug == "donor-elias" {
				t.Fatalf("old row still owns slug: %+v", p)
			}
		}
	}
	if !foundOld {
		t.Fatal("expected colliding sqlite row to be kept under an orphan slug")
	}
}

func TestConversationRepo_SaveAndRecall(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	presenceRepo := data.NewPresenceRepo(db)
	presenceID, err := presenceRepo.Create(ctx, "Bob", "bob")
	if err != nil {
		t.Fatalf("Create presence: %v", err)
	}

	convRepo := data.NewConversationRepo(db)
	listenerID := "listener-1"

	turn := data.Turn{
		SessionID:   "session-1",
		PresenceID:  presenceID,
		ListenerID:  listenerID,
		Mode:        "interaction",
		Role:        "donor",
		TurnID:      "session-1-1",
		ContentText: "Hello from the test",
	}
	id, err := convRepo.Save(ctx, turn)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if id == "" {
		t.Fatal("got empty turn id")
	}

	// Recall recent — should return the saved turn.
	recent, err := convRepo.Recent(ctx, listenerID, presenceID, 10)
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(recent) != 1 {
		t.Fatalf("expected 1 turn, got %d", len(recent))
	}
	if recent[0].ContentText != "Hello from the test" {
		t.Fatalf("unexpected content: %q", recent[0].ContentText)
	}
	if recent[0].TurnID != "session-1-1" {
		t.Fatalf("turn_id = %q", recent[0].TurnID)
	}

	// FTS search.
	fts, err := convRepo.RecallByListenerFTS(ctx, listenerID, presenceID, "Hello", 10)
	if err != nil {
		t.Fatalf("RecallByListenerFTS: %v", err)
	}
	if len(fts) == 0 {
		t.Fatal("FTS returned no results for 'Hello'")
	}
}

func TestConversationRepo_PageByPresence(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	presenceRepo := data.NewPresenceRepo(db)
	presenceID, err := presenceRepo.Create(ctx, "Dana", "dana")
	if err != nil {
		t.Fatalf("Create presence: %v", err)
	}
	otherID, err := presenceRepo.Create(ctx, "Evan", "evan")
	if err != nil {
		t.Fatalf("Create other presence: %v", err)
	}

	insert := func(id, session, presence, mode, text string, created int64) {
		t.Helper()
		_, err := db.Exec(ctx, `
			INSERT INTO conversations (id, session_id, presence_id, mode, role, content_text, created_at)
			VALUES (?, ?, ?, ?, 'donor', ?, ?)`,
			id, session, presence, mode, text, created,
		)
		if err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	// Two sessions, plus a same-timestamp tie, an empty row, another mode,
	// and another presence — only the donation rows for Dana should page.
	insert("a", "session-old", presenceID, "donation", "one", 100)
	insert("b", "session-old", presenceID, "donation", "two", 101)
	insert("c", "session-new", presenceID, "donation", "three", 200)
	insert("e", "session-new", presenceID, "donation", "tie-high", 201)
	insert("d", "session-new", presenceID, "donation", "tie-low", 201)
	insert("empty", "session-new", presenceID, "donation", "", 300)
	insert("other-mode", "session-x", presenceID, "interaction", "nope", 400)
	insert("other-presence", "session-y", otherID, "donation", "nope", 500)

	repo := data.NewConversationRepo(db)
	page, err := repo.PageByPresence(ctx, presenceID, "donation", time.Time{}, "", 2)
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if got := turnIDs(page); !equalStrings(got, []string{"d", "e"}) {
		t.Fatalf("first page = %v, want [d e] (oldest-first, id DESC within the timestamp)", got)
	}

	cursor := page[0]
	page, err = repo.PageByPresence(ctx, presenceID, "donation", cursor.CreatedAt, cursor.ID, 2)
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if got := turnIDs(page); !equalStrings(got, []string{"b", "c"}) {
		t.Fatalf("second page = %v, want [b c]", got)
	}

	cursor = page[0]
	page, err = repo.PageByPresence(ctx, presenceID, "donation", cursor.CreatedAt, cursor.ID, 2)
	if err != nil {
		t.Fatalf("third page: %v", err)
	}
	if got := turnIDs(page); !equalStrings(got, []string{"a"}) {
		t.Fatalf("third page = %v, want [a]", got)
	}
}

func turnIDs(turns []data.Turn) []string {
	out := make([]string, len(turns))
	for i, t := range turns {
		out[i] = t.ID
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestMemoromePageRepo_UpsertAndSearch(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	presenceRepo := data.NewPresenceRepo(db)
	presenceID, err := presenceRepo.Create(ctx, "Carol", "carol")
	if err != nil {
		t.Fatalf("Create presence: %v", err)
	}

	memoromeRepo := data.NewMemoromePageRepo(db)

	id, err := memoromeRepo.Upsert(ctx, presenceID, "compiled/home.md", "Welcome to the memorome", metaJSON(t, "Home"), time.Now())
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if id == "" {
		t.Fatal("got empty page id")
	}

	// Get by path.
	page, err := memoromeRepo.Get(ctx, presenceID, "compiled/home.md")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if page.Title != "Home" {
		t.Fatalf("unexpected title: %q", page.Title)
	}

	// FTS search.
	hits, err := memoromeRepo.Search(ctx, presenceID, "Welcome", nil, "", 5, data.PageFilter{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(hits) == 0 {
		t.Fatal("Search returned no hits for 'Welcome'")
	}

	// List.
	paths, err := memoromeRepo.List(ctx, presenceID, "compiled/")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(paths) != 1 || paths[0] != "compiled/home.md" {
		t.Fatalf("List returned unexpected paths: %v", paths)
	}

	// Upsert again (update path).
	id2, err := memoromeRepo.Upsert(ctx, presenceID, "compiled/home.md", "New content", metaJSON(t, "Home Updated"), time.Now())
	if err != nil {
		t.Fatalf("Upsert update: %v", err)
	}
	if id2 != id {
		t.Fatalf("upsert returned different id on update: got %q, want %q", id2, id)
	}

	page2, err := memoromeRepo.Get(ctx, presenceID, "compiled/home.md")
	if err != nil {
		t.Fatalf("Get after update: %v", err)
	}
	if page2.Title != "Home Updated" {
		t.Fatalf("title not updated: %q", page2.Title)
	}
}

func TestMemoromePageRepo_SearchExcerptSpan(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	presenceID := mustPresence(t, db, "Elias", "elias-span")
	repo := data.NewMemoromePageRepo(db)

	body := strings.Repeat("word ", 80) + "They met at a dance in Tampere in 1972."
	meta, err := json.Marshal(map[string]any{
		"title": "Aino Karvonen",
		"tags":  []string{"entity", "person"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Upsert(ctx, presenceID, "compiled/entities/aino-karvonen.md", body, string(meta), time.Now()); err != nil {
		t.Fatal(err)
	}
	hits, err := repo.Search(ctx, presenceID, "Tampere", nil, "", 5, data.PageFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %#v", hits)
	}
	hit := hits[0]
	if !strings.Contains(hit.Excerpt, "Tampere") || strings.Contains(hit.Excerpt, "tags:") {
		t.Fatalf("excerpt = %q", hit.Excerpt)
	}
	if hit.Excerpt != body[hit.ExcerptStart:hit.ExcerptEnd] {
		t.Fatalf("excerpt %q != body[%d:%d]", hit.Excerpt, hit.ExcerptStart, hit.ExcerptEnd)
	}
	parsed, err := data.ParsePageMetadata(hit.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	if parsed["title"] != "Aino Karvonen" {
		t.Fatalf("metadata = %#v", parsed)
	}

	lead := "The page opens with a quiet morning."
	if _, err := repo.Upsert(ctx, presenceID, "compiled/entities/aino.md", lead, metaJSON(t, "Aino Karvonen"), time.Now()); err != nil {
		t.Fatal(err)
	}
	hits, err = repo.Search(ctx, presenceID, "Aino", nil, "", 5, data.PageFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var titleHit *data.MemoromeHit
	for i := range hits {
		if hits[i].Path == "compiled/entities/aino.md" {
			titleHit = &hits[i]
		}
	}
	if titleHit == nil {
		t.Fatalf("title match missing: %#v", hits)
	}
	if titleHit.ExcerptStart != 0 || titleHit.Excerpt != lead[:titleHit.ExcerptEnd] {
		t.Fatalf("title-only span = %d:%d %q", titleHit.ExcerptStart, titleHit.ExcerptEnd, titleHit.Excerpt)
	}
}

func TestMemoromePageRepo_SearchSubjectIsolation(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	presenceRepo := data.NewPresenceRepo(db)
	presenceID, err := presenceRepo.Create(ctx, "Isol", "isol")
	if err != nil {
		t.Fatalf("Create presence: %v", err)
	}
	repo := data.NewMemoromePageRepo(db)
	now := time.Now()
	if _, err := repo.Upsert(ctx, presenceID, "compiled/events/lake.md", "the smell of the lake", metaJSON(t, "Lake"), now); err != nil {
		t.Fatalf("upsert donor: %v", err)
	}
	if _, err := repo.Upsert(ctx, presenceID, "compiled/kodama/themes/lake.md", "the smell of the lake as a listener told it", metaJSON(t, "Listener lake"), now); err != nil {
		t.Fatalf("upsert kodama: %v", err)
	}

	donorHits, err := repo.Search(ctx, presenceID, "lake", nil, "", 10, data.DonorCompiledFilter())
	if err != nil {
		t.Fatalf("donor search: %v", err)
	}
	if len(donorHits) != 1 || donorHits[0].Path != "compiled/events/lake.md" {
		t.Fatalf("donor search should exclude kodama pages, got %+v", donorHits)
	}

	kodamaHits, err := repo.Search(ctx, presenceID, "lake", nil, "", 10, data.KodamaCompiledFilter())
	if err != nil {
		t.Fatalf("kodama search: %v", err)
	}
	if len(kodamaHits) != 1 || kodamaHits[0].Path != "compiled/kodama/themes/lake.md" {
		t.Fatalf("kodama search should only hit kodama pages, got %+v", kodamaHits)
	}

	defaultHits, err := repo.Search(ctx, presenceID, "lake", nil, "", 10, data.PageFilter{})
	if err != nil {
		t.Fatalf("zero filter search: %v", err)
	}
	if len(defaultHits) != 1 || defaultHits[0].Path != "compiled/events/lake.md" {
		t.Fatalf("zero PageFilter must default to donor, got %+v", defaultHits)
	}
}

func TestMemoromeLogRepo_AppendAndRecent(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	presenceRepo := data.NewPresenceRepo(db)
	presenceID, _ := presenceRepo.Create(ctx, "Dan", "dan")

	logRepo := data.NewMemoromeLogRepo(db)
	if err := logRepo.Append(ctx, presenceID, "session-42", "update", "compiled/foo.md", "wrote intro"); err != nil {
		t.Fatalf("Append: %v", err)
	}

	entries, err := logRepo.Recent(ctx, presenceID, 10)
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].Op != "update" {
		t.Fatalf("unexpected op: %q", entries[0].Op)
	}
}

func TestEmbeddingRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	presenceRepo := data.NewPresenceRepo(db)
	presenceID, _ := presenceRepo.Create(ctx, "Eve", "eve")

	memoromeRepo := data.NewMemoromePageRepo(db)
	id, _ := memoromeRepo.Upsert(ctx, presenceID, "compiled/a.md", "content", metaJSON(t, "A"), time.Now())

	// Store a small embedding.
	vec := []float32{0.1, 0.2, 0.3}
	if err := memoromeRepo.UpdateEmbedding(ctx, id, "m", vec); err != nil {
		t.Fatalf("UpdateEmbedding: %v", err)
	}

	// ANN search (brute-force cosine) should return the page.
	hits, err := memoromeRepo.Search(ctx, presenceID, "", vec, "", 5, data.PageFilter{})
	if err != nil {
		t.Fatalf("Search with vec: %v", err)
	}
	if len(hits) == 0 {
		t.Fatal("ANN search returned no hits")
	}
	if hits[0].ID != id {
		t.Fatalf("expected page %q, got %q", id, hits[0].ID)
	}
}

func TestPresenceRepo_EvalKindIsolation(t *testing.T) {
	db := openTestDB(t)
	repo := data.NewPresenceRepo(db)
	ctx := context.Background()

	realID, err := repo.Create(ctx, "Real", "donor-real")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	evalID, err := repo.CreateEval(ctx, "Eval", "eval-trial-1")
	if err != nil {
		t.Fatalf("CreateEval: %v", err)
	}
	if realID == "" || evalID == "" {
		t.Fatal("empty ids")
	}

	list, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].Slug != "donor-real" {
		t.Fatalf("List = %#v, want only donor-real", list)
	}

	got, err := repo.GetBySlug(ctx, "eval-trial-1")
	if err != nil {
		t.Fatalf("GetBySlug: %v", err)
	}
	if got.Kind != data.PresenceKindEval {
		t.Fatalf("kind = %q", got.Kind)
	}

	if err := repo.PurgeEval(ctx, "donor-real"); err == nil {
		t.Fatal("expected PurgeEval to refuse real presence")
	}
	if err := repo.PurgeEval(ctx, "eval-trial-1"); err != nil {
		t.Fatalf("PurgeEval: %v", err)
	}
	if _, err := repo.GetBySlug(ctx, "eval-trial-1"); err == nil {
		t.Fatal("expected purged slug to be gone")
	}
}

func TestMemoromePageRepo_SearchOrAcrossPages(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	presenceID := mustPresence(t, db, "Elias", "elias")
	repo := data.NewMemoromePageRepo(db)
	now := time.Now()
	mustUpsert(t, repo, ctx, presenceID, "compiled/entities/finnish-state-railways.md", "Finnish State Railways",
		"Elias's employer for thirty-four years at the Finnish State Railways.", now)
	mustUpsert(t, repo, ctx, presenceID, "compiled/events/railway-career.md", "Railway Career",
		"Elias worked on the railway. The career ran from 1967.", now)

	hits, err := repo.Search(ctx, presenceID,
		"Elias Karvonen employer Finnish State Railways railway career",
		nil, "", 5, data.PageFilter{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	got := hitPaths(hits)
	for _, path := range []string{
		"compiled/entities/finnish-state-railways.md",
		"compiled/events/railway-career.md",
	} {
		if !got[path] {
			t.Fatalf("missing %s in %#v", path, got)
		}
	}
}

func TestMemoromePageRepo_SearchTokenizer(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	presenceID := mustPresence(t, db, "Elias", "elias")
	repo := data.NewMemoromePageRepo(db)
	mustUpsert(t, repo, ctx, presenceID, "compiled/entities/lake.md", "Lake",
		"Elias watched the railways at Pyhäjärvi.", time.Now())

	for _, query := range []string{"RAILWAYS", "railway", "Pyhajarvi", "Pyhäjärvi", "Elias's", `"Elias"`, "title:Elias"} {
		hits, err := repo.Search(ctx, presenceID, query, nil, "", 5, data.PageFilter{})
		if err != nil {
			t.Fatalf("Search %q: %v", query, err)
		}
		if !hitPaths(hits)["compiled/entities/lake.md"] {
			t.Fatalf("Search %q missed the page: %#v", query, hits)
		}
	}

	hits, err := repo.Search(ctx, presenceID, "...", nil, "", 5, data.PageFilter{})
	if err != nil {
		t.Fatalf("punctuation Search: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("punctuation query returned %#v", hits)
	}
}

func TestConversationRepo_FTSStem(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	presenceID := mustPresence(t, db, "Elias", "elias")
	repo := data.NewConversationRepo(db)
	if _, err := repo.Save(ctx, data.Turn{
		SessionID:   "s",
		PresenceID:  presenceID,
		ListenerID:  "listener-1",
		Mode:        "interaction",
		Role:        "listener",
		TurnID:      "t1",
		ContentText: "he talked about the railways",
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	hits, err := repo.RecallByListenerFTS(ctx, "listener-1", presenceID, "railway", 5)
	if err != nil {
		t.Fatalf("RecallByListenerFTS: %v", err)
	}
	if len(hits) != 1 {
		t.Fatalf("got %d hits, want 1", len(hits))
	}
}

func TestMemoromePageRepo_SearchRefusesMixedEmbeddings(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	presenceID := mustPresence(t, db, "Elias", "elias")
	pages := data.NewMemoromePageRepo(db)
	now := time.Now()
	idA := mustUpsert(t, pages, ctx, presenceID, "compiled/a.md", "A", "alpha page", now)
	idB := mustUpsert(t, pages, ctx, presenceID, "compiled/b.md", "B", "beta page", now)
	mustUpsert(t, pages, ctx, presenceID, "compiled/c.md", "C", "gamma page", now) // no embedding yet
	vecA := []float32{1, 0, 0}
	if err := pages.UpdateEmbedding(ctx, idA, "nomic-embed-text", vecA); err != nil {
		t.Fatalf("embed A: %v", err)
	}

	// One model, one dimension: the cosine leg runs. A page without an
	// embedding is no mismatch.
	hits, err := pages.Search(ctx, presenceID, "", vecA, "nomic-embed-text", 5, data.PageFilter{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if paths := hitPaths(hits); len(paths) != 1 || !paths["compiled/a.md"] {
		t.Fatalf("search = %#v", paths)
	}

	refused := func(label string, vec []float32, model string) *data.EmbeddingMismatchError {
		t.Helper()
		_, err := pages.Search(ctx, presenceID, "alpha", vec, model, 5, data.PageFilter{})
		var mismatch *data.EmbeddingMismatchError
		if !errors.As(err, &mismatch) || !errors.Is(err, data.ErrEmbeddingMismatch) {
			t.Fatalf("%s: err = %v, want an embedding mismatch", label, err)
		}
		return mismatch
	}
	// The query comes from another model than the rows.
	refused("other query model", vecA, "text-embedding-3-small")
	// The query has another dimension than the rows.
	refused("other query dimension", []float32{1, 0}, "nomic-embed-text")
	refused("other query dimension, unnamed model", []float32{1, 0}, "")

	// Rows from two models: refused whichever model the query names, and
	// when it names none.
	if err := pages.UpdateEmbedding(ctx, idB, "text-embedding-3-small", []float32{0, 1, 0}); err != nil {
		t.Fatalf("embed B: %v", err)
	}
	m := refused("mixed rows", vecA, "nomic-embed-text")
	if len(m.Stored) != 2 || !strings.Contains(m.Error(), "text-embedding-3-small/3 (1 pages)") {
		t.Fatalf("mismatch = %v", m)
	}
	refused("mixed rows, unnamed model", vecA, "")

	// A keyword-only search compares no vectors and is not refused.
	hits, err = pages.Search(ctx, presenceID, "alpha", nil, "", 5, data.PageFilter{})
	if err != nil {
		t.Fatalf("keyword search: %v", err)
	}
	if paths := hitPaths(hits); len(paths) != 1 || !paths["compiled/a.md"] {
		t.Fatalf("keyword search = %#v", paths)
	}

	// Mixed rows outside the search scope do not refuse a search inside it.
	idK := mustUpsert(t, pages, ctx, presenceID, "compiled/kodama/listeners/anna/x.md", "X", "listener page", now)
	if err := pages.SetEmbedding(ctx, idB, "nomic-embed-text", []float32{0, 1, 0}); err != nil {
		t.Fatalf("set embedding B: %v", err)
	}
	if err := pages.UpdateEmbedding(ctx, idK, "other-model", []float32{0, 0, 1, 0}); err != nil {
		t.Fatalf("embed K: %v", err)
	}
	if _, err := pages.Search(ctx, presenceID, "", vecA, "nomic-embed-text", 5, data.PageFilter{}); err != nil {
		t.Fatalf("donor search with a foreign listener row: %v", err)
	}

	st, err := pages.EmbeddingStats(ctx, presenceID)
	if err != nil {
		t.Fatalf("EmbeddingStats: %v", err)
	}
	want := data.EmbeddingStats{Pages: 4, Embedded: 3, Missing: 1, Chunks: 3, Groups: []data.EmbeddingGroup{
		{Model: "nomic-embed-text", Dim: 3, Chunker: chunk.Version, Pages: 2, Chunks: 2},
		{Model: "other-model", Dim: 4, Chunker: chunk.Version, Pages: 1, Chunks: 1},
	}}
	if !reflect.DeepEqual(st, want) {
		t.Fatalf("stats = %+v, want %+v", st, want)
	}
}

func TestMemoromePageRepo_EmbeddingProvenance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "prov.db")
	db, err := data.OpenSQLite(path)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	presenceID := mustPresence(t, db, "Elias", "elias")
	pages := data.NewMemoromePageRepo(db)
	now := time.Now()
	idA := mustUpsert(t, pages, ctx, presenceID, "compiled/a.md", "A", "alpha page", now)
	idB := mustUpsert(t, pages, ctx, presenceID, "compiled/b.md", "B", "beta page", now)
	idC := mustUpsert(t, pages, ctx, presenceID, "compiled/c.md", "C", "gamma page", now)
	if err := pages.UpdateEmbedding(ctx, idA, "nomic-embed-text", []float32{1, 0, 0}); err != nil {
		t.Fatalf("embed A: %v", err)
	}
	if err := pages.UpdateEmbedding(ctx, idC, "nomic-embed-text", []float32{0, 0, 1}); err != nil {
		t.Fatalf("embed C: %v", err)
	}
	// A whole-page vector, as stored before chunks.
	if _, err := db.Exec(ctx, `UPDATE memorome_pages SET embedding = x'0000803f00000000', embedding_model = 'old-model', embedding_dim = 2 WHERE id = ?`, idB); err != nil {
		t.Fatalf("legacy row: %v", err)
	}
	marker := func(d *data.DB, id string) (model string, n int, chunker string) {
		t.Helper()
		if err := d.QueryRow(ctx, `SELECT embedding_model, embedding_dim, embedding_chunker FROM memorome_pages WHERE id = ?`, id).Scan(&model, &n, &chunker); err != nil {
			t.Fatalf("read provenance: %v", err)
		}
		return model, n, chunker
	}
	chunks := func(d *data.DB, id string) int {
		t.Helper()
		var n int
		if err := d.QueryRow(ctx, `SELECT COUNT(*) FROM memorome_chunks WHERE page_id = ?`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if model, n, chunker := marker(db, idA); model != "nomic-embed-text" || n != 3 || chunker != chunk.Version {
		t.Fatalf("A = %s/%d/%s", model, n, chunker)
	}
	db.Close()

	db, err = data.OpenSQLite(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db.Close()
	pages = data.NewMemoromePageRepo(db)
	// Opening drops the whole-page vector: it is not a chunk vector.
	if model, n, _ := marker(db, idB); model != "" || n != 0 {
		t.Fatalf("legacy row after reopen = %s/%d, want no marker", model, n)
	}
	var blobs int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM memorome_pages WHERE embedding IS NOT NULL`).Scan(&blobs); err != nil || blobs != 0 {
		t.Fatalf("whole-page vectors after reopen = %d, %v", blobs, err)
	}
	if model, _, _ := marker(db, idA); model != "nomic-embed-text" {
		t.Fatalf("A lost its marker on reopen: %q", model)
	}

	// A changed body clears the marker; the chunk rows stay for reuse.
	if _, err := pages.Upsert(ctx, presenceID, "compiled/a.md", "alpha page, rewritten", `{"title":"A"}`, now); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if model, n, chunker := marker(db, idA); model != "" || n != 0 || chunker != "" {
		t.Fatalf("A after a body change = %q/%d/%q", model, n, chunker)
	}
	if chunks(db, idA) != 1 {
		t.Fatalf("A's chunk rows were dropped by a body change")
	}
	// So does a changed title: it is part of every chunk's context.
	if _, err := pages.Upsert(ctx, presenceID, "compiled/c.md", "gamma page", `{"title":"C renamed"}`, now); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if model, _, _ := marker(db, idC); model != "" {
		t.Fatalf("C after a title change = %q", model)
	}
	// Other metadata leaves it.
	if err := pages.UpdateEmbedding(ctx, idC, "nomic-embed-text", []float32{0, 0, 1}); err != nil {
		t.Fatalf("embed C: %v", err)
	}
	if _, err := pages.Upsert(ctx, presenceID, "compiled/c.md", "gamma page", `{"title":"C renamed","tags":["x"]}`, now); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if model, _, _ := marker(db, idC); model != "nomic-embed-text" {
		t.Fatalf("C after a tag change = %q, want its marker kept", model)
	}

	todo, err := pages.PagesToEmbed(ctx, presenceID, "nomic-embed-text", chunk.Version, false, "", 10)
	if err != nil {
		t.Fatalf("PagesToEmbed: %v", err)
	}
	if len(todo) != 2 || todo[0].Path != "compiled/a.md" || todo[1].Path != "compiled/b.md" || todo[0].Title != "A" {
		t.Fatalf("to embed = %+v", todo)
	}
	if n, err := pages.CountPagesToEmbed(ctx, presenceID, "nomic-embed-text", chunk.Version); err != nil || n != 2 {
		t.Fatalf("CountPagesToEmbed = %d, %v", n, err)
	}
	// A chunker change is treated as a model change.
	if _, err := db.Exec(ctx, `UPDATE memorome_chunks SET chunker = 'md0' WHERE page_id = ?`, idC); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE memorome_pages SET embedding_chunker = 'md0' WHERE id = ?`, idC); err != nil {
		t.Fatal(err)
	}
	if n, err := db.ClearStaleEmbeddings(ctx, "nomic-embed-text"); err != nil || n != 1 {
		t.Fatalf("ClearStaleEmbeddings = %d, %v", n, err)
	}
	if model, _, _ := marker(db, idC); model != "" || chunks(db, idC) != 0 {
		t.Fatalf("C under an old chunker after clearing stale = %q, %d chunks", model, chunks(db, idC))
	}
}

func mustPresence(t *testing.T, db *data.DB, name, slug string) string {
	t.Helper()
	id, err := data.NewPresenceRepo(db).Create(context.Background(), name, slug)
	if err != nil {
		t.Fatalf("Create presence: %v", err)
	}
	return id
}

func mustUpsert(t *testing.T, repo *data.MemoromePageRepo, ctx context.Context, presenceID, path, title, content string, mtime time.Time) string {
	t.Helper()
	id, err := repo.Upsert(ctx, presenceID, path, content, metaJSON(t, title), mtime)
	if err != nil {
		t.Fatalf("Upsert %s: %v", path, err)
	}
	return id
}

func metaJSON(t *testing.T, title string) string {
	t.Helper()
	b, err := json.Marshal(map[string]string{"title": title})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func hitPaths(hits []data.MemoromeHit) map[string]bool {
	out := make(map[string]bool, len(hits))
	for _, h := range hits {
		out[h.Path] = true
	}
	return out
}
