//go:build sqlite_fts5

package memorome

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome/chunk"
)

type snapStack struct {
	db    *data.DB
	pages *data.MemoromePageRepo
	root  string
	p     SnapshotPresence
}

// newSnapStack is one stack: a database and a memorome root, as a laptop or
// the hosted service has.
func newSnapStack(t *testing.T, slug string) *snapStack {
	t.Helper()
	db, err := data.OpenSQLite(filepath.Join(t.TempDir(), "kodama.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(db.Close)
	id, err := data.NewPresenceRepo(db).Create(context.Background(), "Aina Kaarnisto", slug)
	if err != nil {
		t.Fatalf("create presence: %v", err)
	}
	root := t.TempDir()
	return &snapStack{
		db: db, pages: data.NewMemoromePageRepo(db), root: root,
		p: SnapshotPresence{ID: id, Slug: slug, DisplayName: "Aina Kaarnisto", Root: root},
	}
}

// write stores a page as the product does: a row, and its export on disk.
func (s *snapStack) write(t *testing.T, rel, raw string) string {
	t.Helper()
	id, exported, err := StorePage(context.Background(), s.pages, s.p.ID, rel, raw, time.Now())
	if err != nil {
		t.Fatalf("store %s: %v", rel, err)
	}
	s.file(t, rel, exported)
	return id
}

func (s *snapStack) file(t *testing.T, rel, body string) {
	t.Helper()
	abs := filepath.Join(s.root, s.p.Slug, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// tree lists the files of the presence folder with their contents.
func (s *snapStack) tree(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	folder := filepath.Join(s.root, s.p.Slug)
	err := filepath.Walk(folder, func(abs string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(folder, abs)
		raw, err := os.ReadFile(abs)
		out[filepath.ToSlash(rel)] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// rows lists the page rows of the presence: path to body, metadata and vector.
func (s *snapStack) rows(t *testing.T) map[string]string {
	t.Helper()
	ctx := context.Background()
	paths, err := s.pages.List(ctx, s.p.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	vectors := map[string]string{}
	if err := s.pages.EachEmbedding(ctx, s.p.ID, func(e data.ChunkEmbedding) error {
		vectors[e.Path] += fmt.Sprintf("%d %d..%d %s %s %v;", e.Ord, e.Start, e.End, e.Hash, e.Model, e.Vector)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, rel := range paths {
		page, err := s.pages.Get(ctx, s.p.ID, rel)
		if err != nil {
			t.Fatal(err)
		}
		out[rel] = page.Content + "\x00" + page.Metadata + "\x00" + vectors[rel]
	}
	return out
}

func TestSnapshotRoundTripBetweenStacks(t *testing.T) {
	ctx := context.Background()
	local := newSnapStack(t, "aina-full")
	idA := local.write(t, "compiled/events/declining-the-offer-2009.md",
		"---\ntitle: Declining the offer\nstatus: current\nvalid_from: 2009\nlinks:\n  - to: compiled/entities/kaisa.md\n    kind: mentions\n    cues: [kitchen radio]\n---\nShe said no in 2009.\n")
	idB := local.write(t, "compiled/entities/kaisa.md", "---\ntitle: Kaisa\n---\nA colleague.\n")
	local.write(t, "compiled/kodama/listeners/anna/events/first-talk.md", "---\ntitle: First talk\n---\nAnna asked about 2009.\n")
	local.write(t, "compiled/themes/work.md", "---\ntitle: Work\n---\nNot embedded yet.\n")
	local.file(t, "compiled/index.md", "# Index\n")
	local.file(t, "SCHEMA.md", "schema\n")
	local.file(t, "raw/transcripts/session-1.md", "transcript\n")
	local.file(t, "raw/media/photo.bin", "\x00\x01\x02binary")
	local.file(t, "staging/batch-1/upload.bin", "not part of a memorome")
	for id, vec := range map[string][]float32{idA: {0.5, -1.25, 3}, idB: {1, 0, 0}} {
		page, err := local.pages.PageToEmbed(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if r, err := EmbedPage(ctx, local.pages, fixedEmbedder{"nomic-embed-text", vec}, page, false); err != nil || !r.Complete {
			t.Fatalf("embed: %+v %v", r, err)
		}
	}
	// The row is the record: a file edited by hand is not what is exported.
	local.file(t, "compiled/entities/kaisa.md", "edited on disk only\n")

	var snap bytes.Buffer
	man, err := ExportSnapshot(ctx, &snap, local.pages, local.p, true)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if man.Pages != 4 || man.Files != 8 || len(man.Embeddings) != 1 || man.Embeddings[0] != (data.EmbeddingGroup{Model: "nomic-embed-text", Dim: 3, Chunker: chunk.Version, Pages: 2, Chunks: 2}) {
		t.Fatalf("manifest = %+v", man)
	}

	// The other stack already has an older memorome under the slug.
	hosted := newSnapStack(t, "aina-full")
	hosted.write(t, "compiled/events/declining-the-offer-2009.md", "---\ntitle: Old\n---\nAn older body.\n")
	hosted.write(t, "compiled/events/gone.md", "---\ntitle: Gone\n---\nNot in the snapshot.\n")
	hosted.file(t, "staging/batch-9/keep.bin", "a donor's pending upload")

	var queued []string
	res, err := ImportSnapshot(ctx, bytes.NewReader(snap.Bytes()), hosted.pages, hosted.p, ImportOptions{
		Publish: func(id string) { queued = append(queued, id) },
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.Pages != 4 || res.Files != 8 || res.Embeddings != 2 || res.Removed != 2 {
		t.Fatalf("import = %+v", res)
	}
	if res.Stats.Missing != 2 || len(queued) != 2 {
		t.Fatalf("pages left to embed: stats %+v, queued %d", res.Stats, len(queued))
	}

	// Rows: the same pages, bodies, metadata, vectors and models. No stale row.
	wantRows := local.rows(t)
	if got := hosted.rows(t); !reflect.DeepEqual(got, wantRows) {
		t.Fatalf("rows differ\n got %q\nwant %q", got, wantRows)
	}
	if _, err := hosted.pages.Get(ctx, hosted.p.ID, "compiled/events/gone.md"); err == nil {
		t.Fatal("a page that is not in the snapshot kept its row")
	}

	// Folder: the same files, with pages as their rows export them; staging
	// is neither exported nor removed.
	wantTree := local.tree(t)
	delete(wantTree, "staging/batch-1/upload.bin")
	page, _ := local.pages.Get(ctx, local.p.ID, "compiled/entities/kaisa.md")
	meta, _ := data.ParsePageMetadata(page.Metadata)
	wantTree["compiled/entities/kaisa.md"], _ = ExportPage(meta, page.Content)
	wantTree["staging/batch-9/keep.bin"] = "a donor's pending upload"
	if got := hosted.tree(t); !reflect.DeepEqual(got, wantTree) {
		t.Fatalf("folder differs\n got %q\nwant %q", keys(got), keys(wantTree))
	}

	// Search on the imported store: the local model's query works, the
	// hosted model's is refused until the presence is re-embedded.
	hits, err := hosted.pages.Search(ctx, hosted.p.ID, "2009", []float32{0.5, -1.25, 3}, "nomic-embed-text", 4, data.PageFilter{})
	if err != nil || len(hits) == 0 || hits[0].Path != "compiled/events/declining-the-offer-2009.md" {
		t.Fatalf("search after import: %+v, %v", hits, err)
	}

	// Without the vectors: the same pages, none embedded.
	bare := newSnapStack(t, "aina-full")
	res, err = ImportSnapshot(ctx, bytes.NewReader(snap.Bytes()), bare.pages, bare.p, ImportOptions{SkipEmbeddings: true})
	if err != nil || res.Pages != 4 || res.Embeddings != 0 || res.Stats.Missing != 4 {
		t.Fatalf("import without embeddings = %+v, %v", res, err)
	}

	// An export without vectors has none, and says so.
	var plain bytes.Buffer
	man, err = ExportSnapshot(ctx, &plain, local.pages, local.p, false)
	if err != nil || len(man.Embeddings) != 0 {
		t.Fatalf("export without embeddings = %+v, %v", man, err)
	}
	if names := tarNames(t, plain.Bytes()); contains(names, snapshotEmbeddingsName) || names[0] != snapshotManifestName {
		t.Fatalf("entries = %v", names)
	}
}

func TestSnapshotOfAFewThousandPages(t *testing.T) {
	ctx := context.Background()
	const pages, dim = 3000, 768
	src := newSnapStack(t, "aina-full")
	batch := make([]data.PageImport, 0, pages)
	rng := rand.New(rand.NewSource(3)) // vectors that compress as real ones do: barely
	body := strings.Repeat("A sentence from a generated sitting about a year in her life. ", 30)
	for i := 0; i < pages; i++ {
		vec := make([]float32, dim)
		for j := range vec {
			vec[j] = float32(rng.NormFloat64())
		}
		rel := fmt.Sprintf("compiled/events/sitting-%04d.md", i)
		title, content := fmt.Sprintf("Sitting %d", i), fmt.Sprintf("%s page %d\n", body, i)
		var vecs []data.ChunkVector
		chunks := chunk.Page(title, content)
		for _, c := range chunks {
			vecs = append(vecs, data.ChunkVector{Ord: c.Ord, N: len(chunks), Start: c.Start, End: c.End, Context: c.Context,
				Hash: c.Hash(), Chunker: chunk.Version, Model: "nomic-embed-text", Vector: vec})
		}
		batch = append(batch, data.PageImport{
			Path: rel, Content: content, Metadata: fmt.Sprintf(`{"title":%q}`, title), Mtime: time.Now(), Chunks: vecs,
		})
	}
	if _, err := src.pages.ReplacePresencePages(ctx, src.p.ID, batch); err != nil {
		t.Fatalf("fill: %v", err)
	}

	var snap bytes.Buffer
	start := time.Now()
	if _, err := ExportSnapshot(ctx, &snap, src.pages, src.p, true); err != nil {
		t.Fatalf("export: %v", err)
	}
	exportTook := time.Since(start)

	dst := newSnapStack(t, "aina-full")
	start = time.Now()
	res, err := ImportSnapshot(ctx, bytes.NewReader(snap.Bytes()), dst.pages, dst.p, ImportOptions{})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	t.Logf("%d pages, %d dimensions: snapshot %.1f MB, export %s, import %s",
		pages, dim, float64(snap.Len())/(1<<20), exportTook.Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
	if res.Pages != pages || res.Embeddings != res.Stats.Chunks || res.Skipped != 0 || res.Stats.Missing != 0 {
		t.Fatalf("import = %+v", res)
	}
	if !reflect.DeepEqual(dst.rows(t), src.rows(t)) {
		t.Fatal("rows differ after the round trip")
	}
	if got := len(dst.tree(t)); got != pages {
		t.Fatalf("%d files on disk, want %d", got, pages)
	}
}

func TestImportSnapshotRefusesWhatItCannotTrust(t *testing.T) {
	ctx := context.Background()
	manifest := fmt.Sprintf(`{"format":%q,"version":%d,"slug":"aina-full"}`, SnapshotFormat, SnapshotVersion)
	oneDim := encodeVector([]float32{1})
	cases := map[string][]tarEntry{
		"path out of the folder": {{name: "manifest.json", body: manifest}, {name: "folder/../../etc/passwd", body: "x"}},
		"absolute path":          {{name: "manifest.json", body: manifest}, {name: "folder//etc/passwd", body: "x"}},
		"a link":                 {{name: "manifest.json", body: manifest}, {name: "folder/compiled/a.md", link: "/etc/passwd"}},
		"an unknown entry":       {{name: "manifest.json", body: manifest}, {name: "extra.txt", body: "x"}},
		"no manifest":            {{name: "folder/compiled/a.md", body: "x"}},
		"another format":         {{name: "manifest.json", body: `{"format":"something-else","version":1}`}},
		"a newer version":        {{name: "manifest.json", body: fmt.Sprintf(`{"format":%q,"version":99}`, SnapshotFormat)}},
		"a vector without a model": {
			{name: "manifest.json", body: manifest},
			{name: "folder/compiled/a.md", body: "body\n"},
			{name: "embeddings.jsonl", body: `{"path":"compiled/a.md","model":"","dim":1,"vector":"` + oneDim + `"}` + "\n"},
		},
		"a vector of the wrong size": {
			{name: "manifest.json", body: manifest},
			{name: "folder/compiled/a.md", body: "body\n"},
			{name: "embeddings.jsonl", body: `{"path":"compiled/a.md","model":"m","dim":3,"vector":"` + oneDim + `"}` + "\n"},
		},
		"front matter that is not YAML": {{name: "manifest.json", body: manifest}, {name: "folder/compiled/a.md", body: "---\n: : :\n\t- x\n---\nbody\n"}},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSnapStack(t, "aina-full")
			s.write(t, "compiled/events/kept.md", "---\ntitle: Kept\n---\nStill here.\n")
			before, beforeTree := s.rows(t), s.tree(t)
			_, err := ImportSnapshot(ctx, bytes.NewReader(tarGz(t, entries)), s.pages, s.p, ImportOptions{})
			if err == nil {
				t.Fatal("import accepted it")
			}
			// A refused snapshot changes nothing.
			if !reflect.DeepEqual(s.rows(t), before) || !reflect.DeepEqual(s.tree(t), beforeTree) {
				t.Fatalf("a refused import changed the presence (%v)", err)
			}
		})
	}
	if _, err := ImportSnapshot(ctx, strings.NewReader("not gzip"), nil, SnapshotPresence{ID: "x", Slug: "aina-full", Root: t.TempDir()}, ImportOptions{}); err == nil {
		t.Fatal("import accepted a file that is not gzip")
	}
}

func TestSyncFolder(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write := func(root, rel, body string) {
		t.Helper()
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(src, "compiled/events/a.md", "a")
	write(src, "compiled/events/b.md", "b, new")
	write(src, "SCHEMA.md", "schema")
	write(src, "staging/x.bin", "never copied")
	write(dst, "compiled/events/a.md", "a") // already right
	write(dst, "compiled/events/b.md", "b, old")
	write(dst, "compiled/kodama/listeners/anna/events/c.md", "stale")
	write(dst, "staging/batch/keep.bin", "kept")
	same := filepath.Join(dst, "compiled/events/a.md")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(same, old, old); err != nil {
		t.Fatal(err)
	}

	written, removed, err := SyncFolder(src, dst)
	if err != nil {
		t.Fatalf("SyncFolder: %v", err)
	}
	if written != 2 || removed != 1 {
		t.Fatalf("written %d, removed %d; want 2 and 1", written, removed)
	}
	got := map[string]string{}
	_ = filepath.Walk(dst, func(abs string, info os.FileInfo, err error) error {
		rel, _ := filepath.Rel(dst, abs)
		if err == nil && !info.IsDir() {
			raw, _ := os.ReadFile(abs)
			got[filepath.ToSlash(rel)] = string(raw)
		} else if err == nil && rel != "." {
			got[filepath.ToSlash(rel)+"/"] = ""
		}
		return nil
	})
	want := map[string]string{
		"compiled/": "", "compiled/events/": "", "compiled/events/a.md": "a", "compiled/events/b.md": "b, new",
		"SCHEMA.md": "schema", "staging/": "", "staging/batch/": "", "staging/batch/keep.bin": "kept",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("dst = %v\nwant %v", keys(got), keys(want))
	}
	// A file that was already right was not rewritten.
	if info, err := os.Stat(same); err != nil || time.Since(info.ModTime()) < 30*time.Minute {
		t.Fatalf("an unchanged file was rewritten: %v", err)
	}
}

type tarEntry struct {
	name, body, link string
}

func tarGz(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if e.link != "" {
			hdr.Typeflag, hdr.Linkname, hdr.Size = tar.TypeSymlink, e.link, 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil && e.link == "" {
			t.Fatal(err)
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func tarNames(t *testing.T, raw []byte) []string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var names []string
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		names = append(names, hdr.Name)
	}
	return names
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// fixedEmbedder returns one vector for every text.
type fixedEmbedder struct {
	model string
	vec   []float32
}

func (f fixedEmbedder) Model() string { return f.model }

func (f fixedEmbedder) EmbedDocument(context.Context, string) ([]float32, error) { return f.vec, nil }

// A version 1 snapshot's whole-page vectors, and vectors from another
// chunker, are not chunk vectors of this build: the pages import as text and
// are left for the embed worker.
func TestImportSnapshotSkipsVectorsOfAnotherChunking(t *testing.T) {
	ctx := context.Background()
	vec := encodeVector([]float32{1, 0, 0})
	page := "---\ntitle: A\n---\nbody\n"
	c := chunk.Page("A", "body\n")[0]
	cases := map[string]struct {
		version int
		line    string
		want    int
	}{
		"version 1 whole-page vector": {1, `{"path":"compiled/a.md","model":"m","dim":3,"vector":"` + vec + `"}`, 0},
		"another chunker": {2, fmt.Sprintf(`{"path":"compiled/a.md","ord":0,"n":1,"start":0,"end":%d,"context":%q,"hash":%q,"chunker":"md0","model":"m","dim":3,"vector":%q}`,
			c.End, c.Context, c.Hash(), vec), 0},
		"another text": {2, fmt.Sprintf(`{"path":"compiled/a.md","ord":0,"n":1,"start":0,"end":%d,"context":%q,"hash":"00","chunker":%q,"model":"m","dim":3,"vector":%q}`,
			c.End, c.Context, chunk.Version, vec), 0},
		"this chunking": {2, fmt.Sprintf(`{"path":"compiled/a.md","ord":0,"n":1,"start":0,"end":%d,"context":%q,"hash":%q,"chunker":%q,"model":"m","dim":3,"vector":%q}`,
			c.End, c.Context, c.Hash(), chunk.Version, vec), 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSnapStack(t, "aina-full")
			manifest := fmt.Sprintf(`{"format":%q,"version":%d,"slug":"aina-full"}`, SnapshotFormat, tc.version)
			res, err := ImportSnapshot(ctx, bytes.NewReader(tarGz(t, []tarEntry{
				{name: "manifest.json", body: manifest},
				{name: "folder/compiled/a.md", body: page},
				{name: "embeddings.jsonl", body: tc.line + "\n"},
			})), s.pages, s.p, ImportOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if res.Embeddings != tc.want || res.Skipped != 1-tc.want || res.Stats.Embedded != tc.want {
				t.Fatalf("import = %+v", res)
			}
		})
	}
}
