//go:build sqlite_fts5

package data_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome/chunk"
)

// putChunks stores one vector per chunk of the page as chunk.Page cuts it
// and completes the page. vecs[i] is chunk i's vector.
func putChunks(t *testing.T, repo *data.MemoromePageRepo, id, model string, vecs ...[]float32) data.PageText {
	t.Helper()
	ctx := context.Background()
	page, err := repo.PageToEmbed(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	chunks := chunk.Page(page.Title, page.Content)
	if len(chunks) != len(vecs) {
		t.Fatalf("%s has %d chunks, %d vectors given", page.Path, len(chunks), len(vecs))
	}
	for i, c := range chunks {
		ok, err := repo.PutChunk(ctx, page, data.ChunkVector{
			Ord: c.Ord, N: len(chunks), Start: c.Start, End: c.End, Context: c.Context, Hash: c.Hash(),
			Chunker: chunk.Version, Model: model, Vector: vecs[i],
		})
		if err != nil || !ok {
			t.Fatalf("PutChunk %d: %v %v", i, ok, err)
		}
	}
	if ok, err := repo.CompletePage(ctx, page, model, chunk.Version, len(chunks), len(vecs[0])); err != nil || !ok {
		t.Fatalf("CompletePage: %v %v", ok, err)
	}
	return page
}

func longBody(sections ...string) string {
	var b strings.Builder
	for _, s := range sections {
		b.WriteString("## " + s + "\n\n")
		b.WriteString(strings.Repeat("The weaving mill by the lake kept forty looms busy. ", 16))
		b.WriteString("\n\n")
	}
	return b.String()
}

func TestChunkVectorsRollUpToTheirPage(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	presenceID := mustPresence(t, db, "Aina", "aina")
	repo := data.NewMemoromePageRepo(db)
	now := time.Now()

	body := longBody("Childhood", "The mill", "Succession")
	idLong := mustUpsert(t, repo, ctx, presenceID, "compiled/events/long.md", "Long", body, now)
	idShort := mustUpsert(t, repo, ctx, presenceID, "compiled/events/short.md", "Short", "A short page.", now)
	if n := len(chunk.Page("Long", body)); n != 3 {
		t.Fatalf("long page has %d chunks, want 3", n)
	}
	// The query matches the long page's last chunk best, the short page
	// second; the long page's other chunks are far from it.
	query := []float32{0, 0, 1}
	putChunks(t, repo, idLong, "m", []float32{1, 0, 0}, []float32{1, 0, 0}, []float32{0, 0.1, 1})
	putChunks(t, repo, idShort, "m", []float32{0, 1, 0.5})

	hits, err := repo.Search(ctx, presenceID, "", query, "m", 5, data.PageFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].ID != idLong || hits[1].ID != idShort {
		t.Fatalf("hits = %+v", hits)
	}
	c := chunk.Page("Long", body)[2]
	if hits[0].Chunk == nil || hits[0].Chunk.Ord != 2 || hits[0].Chunk.Start != c.Start || hits[0].Chunk.End != c.End {
		t.Fatalf("matched chunk = %+v, want ord 2 at %d..%d", hits[0].Chunk, c.Start, c.End)
	}
	// Found by vector only: the excerpt is at the matched chunk, not the head.
	if hits[0].ExcerptStart < c.Start || !strings.HasPrefix(hits[0].Excerpt, "## Succession") {
		t.Fatalf("excerpt at %d: %q", hits[0].ExcerptStart, hits[0].Excerpt)
	}
	if body[hits[0].ExcerptStart:hits[0].ExcerptEnd] != hits[0].Excerpt {
		t.Fatal("excerpt offsets do not point at the excerpt")
	}

	// A keyword hit keeps its keyword excerpt and still names the chunk.
	hits, err = repo.Search(ctx, presenceID, "short", query, "m", 5, data.PageFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		if h.ID == idShort && (h.Chunk == nil || h.Chunk.Ord != 0) {
			t.Fatalf("short page hit = %+v", h)
		}
	}

	st, err := repo.EmbeddingStats(ctx, presenceID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Embedded != 2 || st.Chunks != 4 || len(st.Groups) != 1 || st.Groups[0].Chunks != 4 || st.Groups[0].Pages != 2 {
		t.Fatalf("stats = %+v", st)
	}
	var seen []string
	if err := repo.EachEmbedding(ctx, presenceID, func(e data.ChunkEmbedding) error {
		seen = append(seen, e.Path+":"+string(rune('0'+e.Ord)))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, ",") != "compiled/events/long.md:0,compiled/events/long.md:1,compiled/events/long.md:2,compiled/events/short.md:0" {
		t.Fatalf("EachEmbedding = %v", seen)
	}
}

func TestIncompletePagesAreNotSearched(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	presenceID := mustPresence(t, db, "Aina", "aina")
	repo := data.NewMemoromePageRepo(db)
	body := longBody("One", "Two")
	id := mustUpsert(t, repo, ctx, presenceID, "compiled/events/a.md", "A", body, time.Now())
	page, err := repo.PageToEmbed(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	chunks := chunk.Page(page.Title, page.Content)
	put := func(i int) bool {
		t.Helper()
		c := chunks[i]
		ok, err := repo.PutChunk(ctx, page, data.ChunkVector{Ord: i, N: len(chunks), Start: c.Start, End: c.End,
			Hash: c.Hash(), Chunker: chunk.Version, Model: "m", Vector: []float32{1, 0}})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !put(0) {
		t.Fatal("first chunk not stored")
	}
	// One of two chunks: not complete, not searched.
	if ok, err := repo.CompletePage(ctx, page, "m", chunk.Version, len(chunks), 2); err != nil || ok {
		t.Fatalf("CompletePage with a chunk missing = %v, %v", ok, err)
	}
	hits, err := repo.Search(ctx, presenceID, "", []float32{1, 0}, "m", 5, data.PageFilter{})
	if err != nil || len(hits) != 0 {
		t.Fatalf("partial page searched: %v %v", hits, err)
	}
	// The page is rewritten mid-embed: the old text's vector is refused.
	if _, err := repo.Upsert(ctx, presenceID, "compiled/events/a.md", body+"More.\n", `{"title":"A"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if put(1) {
		t.Fatal("a chunk of the old text was stored after the page changed")
	}
	if ok, _ := repo.CompletePage(ctx, page, "m", chunk.Version, len(chunks), 2); ok {
		t.Fatal("a page was completed from an old text")
	}
	// Deleting the page takes its chunks.
	if err := repo.DeleteByPath(ctx, presenceID, "compiled/events/a.md"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM memorome_chunks`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("chunks after delete = %d, %v", n, err)
	}
}

func TestOnePresenceEntryServesEverySubject(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	presenceID := mustPresence(t, db, "Aina", "aina")
	repo := data.NewMemoromePageRepo(db)
	now := time.Now()
	idD := mustUpsert(t, repo, ctx, presenceID, "compiled/events/d.md", "D", "donor page", now)
	idK := mustUpsert(t, repo, ctx, presenceID, "compiled/kodama/listeners/anna/k.md", "K", "listener page", now)
	putChunks(t, repo, idD, "m", []float32{1, 0})
	putChunks(t, repo, idK, "m", []float32{1, 0})
	for _, c := range []struct {
		filter data.PageFilter
		want   string
	}{
		{data.PageFilter{}, idD},
		{data.KodamaCompiledFilter(), idK},
		{data.ListenerCompiledFilter("anna"), idK},
	} {
		hits, err := repo.Search(ctx, presenceID, "", []float32{1, 0}, "m", 5, c.filter)
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != 1 || hits[0].ID != c.want {
			t.Fatalf("filter %+v: hits %+v", c.filter, hits)
		}
	}
}

func TestReplacePresencePagesStoresChunks(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	presenceID := mustPresence(t, db, "Aina", "aina")
	repo := data.NewMemoromePageRepo(db)
	body := longBody("One", "Two")
	chunks := chunk.Page("A", body)
	var vecs []data.ChunkVector
	for _, c := range chunks {
		vecs = append(vecs, data.ChunkVector{Ord: c.Ord, N: len(chunks), Start: c.Start, End: c.End,
			Context: c.Context, Hash: c.Hash(), Chunker: chunk.Version, Model: "m", Vector: []float32{0, 1}})
	}
	_, err := repo.ReplacePresencePages(ctx, presenceID, []data.PageImport{
		{Path: "compiled/a.md", Content: body, Metadata: `{"title":"A"}`, Mtime: time.Now(), Chunks: vecs},
		{Path: "compiled/b.md", Content: "b", Metadata: `{"title":"B"}`, Mtime: time.Now()},
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := repo.EmbeddingStats(ctx, presenceID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Embedded != 1 || st.Missing != 1 || st.Chunks != len(chunks) {
		t.Fatalf("stats = %+v", st)
	}
	// A chunk list with a gap is refused.
	_, err = repo.ReplacePresencePages(ctx, presenceID, []data.PageImport{
		{Path: "compiled/a.md", Content: body, Metadata: `{"title":"A"}`, Mtime: time.Now(), Chunks: vecs[1:]},
	})
	if err == nil {
		t.Fatal("an incomplete chunk list was stored")
	}
}
