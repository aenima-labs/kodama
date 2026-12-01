package memorome

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome/chunk"
)

// A snapshot is one presence's memorome as one gzipped tar file, so a
// memorome compiled on one stack can be loaded on another:
//
//	manifest.json      what the snapshot holds
//	folder/<path>      every file of the presence folder (compiled/, raw/,
//	                   SCHEMA.md, …) except staging/; a compiled page is
//	                   written from its row, which is the record
//	embeddings.jsonl   optional: one line per chunk vector of a complete
//	                   page, with its chunk, chunker and model (version 2;
//	                   version 1 held one whole-page vector per page)
//
// Row ids are not in a snapshot. A page is known by its path on every stack.
const (
	SnapshotFormat  = "kodama-memorome-snapshot"
	SnapshotVersion = 2

	snapshotManifestName   = "manifest.json"
	snapshotFolderPrefix   = "folder/"
	snapshotEmbeddingsName = "embeddings.jsonl"

	// Bounds on what an import will unpack.
	snapshotMaxBytes = 4 << 30
	snapshotMaxFiles = 500_000
)

// SnapshotManifest describes a snapshot.
type SnapshotManifest struct {
	Format      string    `json:"format"`
	Version     int       `json:"version"`
	Slug        string    `json:"slug"`
	DisplayName string    `json:"display_name,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	// Files is the number of files under folder/. Pages is how many of them
	// are indexed pages.
	Files int `json:"files"`
	Pages int `json:"pages"`
	// Embeddings lists the models whose vectors are in embeddings.jsonl. It
	// is empty when the snapshot carries none.
	Embeddings []data.EmbeddingGroup `json:"embeddings,omitempty"`
}

// SnapshotStore is the part of the page store a snapshot reads and writes.
type SnapshotStore interface {
	List(ctx context.Context, presenceID, folderPrefix string) ([]string, error)
	Get(ctx context.Context, presenceID, path string) (*data.MemoromePage, error)
	EmbeddingStats(ctx context.Context, presenceID string) (data.EmbeddingStats, error)
	EachEmbedding(ctx context.Context, presenceID string, fn func(data.ChunkEmbedding) error) error
	ReplacePresencePages(ctx context.Context, presenceID string, pages []data.PageImport) (map[string]string, error)
	PagesMissingEmbedding(ctx context.Context, presenceID string) ([]string, error)
}

// SnapshotPresence names the presence a snapshot is taken from or loaded into.
type SnapshotPresence struct {
	ID          string
	Slug        string
	DisplayName string
	// Root is the memorome root; the presence folder is Root/Slug.
	Root string
}

type snapshotEmbedding struct {
	Path string `json:"path"`
	// The chunk (version 2). A version 1 line has none of these and is a
	// whole-page vector, which is not imported.
	Ord      int    `json:"ord"`
	N        int    `json:"n"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Context  string `json:"context,omitempty"`
	Hash     string `json:"hash,omitempty"`
	Modality string `json:"modality,omitempty"`
	Source   string `json:"source,omitempty"`
	Space    string `json:"space,omitempty"`
	Chunker  string `json:"chunker,omitempty"`
	Model    string `json:"model"`
	Dim      int    `json:"dim"`
	Vector   string `json:"vector"` // base64 of little-endian float32
}

// isIndexedPage reports whether a path relative to the presence folder is a
// page the indexer keeps a row for.
func isIndexedPage(rel string) bool {
	if !strings.HasPrefix(rel, data.CompiledPrefix) || !strings.HasSuffix(rel, ".md") {
		return false
	}
	base := path.Base(rel)
	return base != "index.md" && base != "log.md"
}

// ExportSnapshot writes the presence's memorome to w as one snapshot.
func ExportSnapshot(ctx context.Context, w io.Writer, store SnapshotStore, p SnapshotPresence, withEmbeddings bool) (SnapshotManifest, error) {
	man := SnapshotManifest{
		Format:      SnapshotFormat,
		Version:     SnapshotVersion,
		Slug:        p.Slug,
		DisplayName: p.DisplayName,
		CreatedAt:   time.Now().UTC().Truncate(time.Second),
	}
	folder := filepath.Join(p.Root, p.Slug)
	onDisk := map[string]int64{}
	err := filepath.WalkDir(folder, func(abs string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && abs == folder {
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(folder, abs)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "staging" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		onDisk[rel] = info.Size()
		return nil
	})
	if err != nil {
		return man, fmt.Errorf("export snapshot: read %s: %w", folder, err)
	}
	rowPaths, err := store.List(ctx, p.ID, "")
	if err != nil {
		return man, fmt.Errorf("export snapshot: %w", err)
	}
	hasRow := make(map[string]bool, len(rowPaths))
	all := make([]string, 0, len(onDisk)+len(rowPaths))
	for _, rel := range rowPaths {
		hasRow[rel] = true
		all = append(all, rel)
	}
	for rel := range onDisk {
		if !hasRow[rel] {
			all = append(all, rel)
		}
	}
	sort.Strings(all)
	man.Files = len(all)
	man.Pages = len(rowPaths)
	if withEmbeddings {
		stats, err := store.EmbeddingStats(ctx, p.ID)
		if err != nil {
			return man, fmt.Errorf("export snapshot: %w", err)
		}
		man.Embeddings = stats.Groups
	}

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	writeBytes := func(name string, body []byte) error {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), ModTime: man.CreatedAt, Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := tw.Write(body)
		return err
	}
	rawManifest, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return man, err
	}
	if err := writeBytes(snapshotManifestName, append(rawManifest, '\n')); err != nil {
		return man, fmt.Errorf("export snapshot: %w", err)
	}
	for _, rel := range all {
		if err := ctx.Err(); err != nil {
			return man, err
		}
		if hasRow[rel] {
			// The row is the record; the file on disk is an export of it.
			page, err := store.Get(ctx, p.ID, rel)
			if err != nil {
				return man, fmt.Errorf("export snapshot: %w", err)
			}
			meta, err := data.ParsePageMetadata(page.Metadata)
			if err != nil {
				return man, fmt.Errorf("export snapshot: %s: %w", rel, err)
			}
			text, err := ExportPage(meta, page.Content)
			if err != nil {
				return man, fmt.Errorf("export snapshot: %s: %w", rel, err)
			}
			if err := writeBytes(snapshotFolderPrefix+rel, []byte(text)); err != nil {
				return man, fmt.Errorf("export snapshot: %s: %w", rel, err)
			}
			continue
		}
		if err := copyFileToTar(tw, filepath.Join(folder, filepath.FromSlash(rel)), snapshotFolderPrefix+rel, man.CreatedAt); err != nil {
			return man, fmt.Errorf("export snapshot: %s: %w", rel, err)
		}
	}
	if withEmbeddings && len(man.Embeddings) > 0 {
		// The size of a tar entry is written before its bytes, so the lines
		// are gathered first. 5,000 vectors of 1,536 dimensions are 41 MB.
		var lines []byte
		err := store.EachEmbedding(ctx, p.ID, func(e data.ChunkEmbedding) error {
			line, err := json.Marshal(snapshotEmbedding{
				Path: e.Path, Ord: e.Ord, N: e.N, Start: e.Start, End: e.End, Context: e.Context, Hash: e.Hash,
				Modality: e.Modality, Source: e.Source, Space: e.Space, Chunker: e.Chunker,
				Model: e.Model, Dim: len(e.Vector), Vector: encodeVector(e.Vector),
			})
			if err != nil {
				return err
			}
			lines = append(append(lines, line...), '\n')
			return nil
		})
		if err != nil {
			return man, fmt.Errorf("export snapshot: %w", err)
		}
		if err := writeBytes(snapshotEmbeddingsName, lines); err != nil {
			return man, fmt.Errorf("export snapshot: %w", err)
		}
	}
	if err := tw.Close(); err != nil {
		return man, fmt.Errorf("export snapshot: %w", err)
	}
	if err := gz.Close(); err != nil {
		return man, fmt.Errorf("export snapshot: %w", err)
	}
	return man, nil
}

func copyFileToTar(tw *tar.Writer, abs, name string, modTime time.Time) error {
	f, err := os.Open(abs)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	hdr := &tar.Header{Name: name, Mode: 0o644, Size: info.Size(), ModTime: modTime, Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = io.CopyN(tw, f, info.Size())
	return err
}

func encodeVector(v []float32) string {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return base64.StdEncoding.EncodeToString(b)
}

func decodeVector(s string, dim int) ([]float32, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 || len(b)%4 != 0 || len(b)/4 != dim {
		return nil, fmt.Errorf("vector has %d bytes, want %d dimensions of 4", len(b), dim)
	}
	v := make([]float32, dim)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v, nil
}

// ImportOptions chooses what an import loads.
type ImportOptions struct {
	// SkipEmbeddings loads the pages without the snapshot's vectors.
	SkipEmbeddings bool
	// Publish is called with the id of each page left without an embedding,
	// so the embed worker fills it. Nil leaves them for the worker's own
	// backfill.
	Publish func(pageID string)
}

// ImportResult reports an import.
type ImportResult struct {
	Manifest SnapshotManifest `json:"manifest"`
	Files    int              `json:"files"`
	Pages    int              `json:"pages"`
	// Embeddings is how many chunk vectors of the snapshot were stored.
	// Skipped is how many were not: a page's vectors are kept only when they
	// are every chunk of the page as this build cuts it, so a snapshot from
	// another chunker version or a version 1 snapshot's whole-page vectors
	// leave their pages to the embed worker.
	Embeddings int `json:"embeddings"`
	Skipped    int `json:"skipped_embeddings"`
	// Removed is how many page rows the presence had before.
	Removed int                 `json:"removed"`
	Stats   data.EmbeddingStats `json:"stats"`
}

// ImportSnapshot replaces the presence's memorome with the snapshot read from
// r: the folder on disk (staging/ aside), and every page row. No row from
// before survives. The snapshot is unpacked and checked in full before
// anything is replaced.
func ImportSnapshot(ctx context.Context, r io.Reader, store SnapshotStore, p SnapshotPresence, opts ImportOptions) (ImportResult, error) {
	var res ImportResult
	if p.Slug == "" || p.Root == "" || p.ID == "" {
		return res, fmt.Errorf("import snapshot: presence id, slug and root are required")
	}
	work, err := os.MkdirTemp("", "kodama-snapshot-")
	if err != nil {
		return res, fmt.Errorf("import snapshot: %w", err)
	}
	defer os.RemoveAll(work)

	man, files, err := unpackSnapshot(ctx, r, work)
	if err != nil {
		return res, fmt.Errorf("import snapshot: %w", err)
	}
	res.Manifest = man
	res.Files = len(files)

	staged := filepath.Join(work, "folder")
	var pages []data.PageImport
	var titles []string
	index := map[string]int{}
	for _, rel := range files {
		if !isIndexedPage(rel) {
			continue
		}
		abs := filepath.Join(staged, filepath.FromSlash(rel))
		raw, err := os.ReadFile(abs)
		if err != nil {
			return res, fmt.Errorf("import snapshot: %w", err)
		}
		meta, body, err := ImportPage(string(raw))
		if err != nil {
			return res, fmt.Errorf("import snapshot: %s: %w", rel, err)
		}
		EnsureTitle(meta, body, rel)
		blob, err := json.Marshal(meta)
		if err != nil {
			return res, fmt.Errorf("import snapshot: %s: %w", rel, err)
		}
		// The file is stored as the export of its row, as the indexer does.
		exported, err := ExportPage(meta, body)
		if err != nil {
			return res, fmt.Errorf("import snapshot: %s: %w", rel, err)
		}
		if exported != string(raw) {
			if err := os.WriteFile(abs, []byte(exported), 0o644); err != nil {
				return res, fmt.Errorf("import snapshot: %w", err)
			}
		}
		index[rel] = len(pages)
		pages = append(pages, data.PageImport{Path: rel, Content: body, Metadata: string(blob), Mtime: man.CreatedAt})
		title, _ := meta["title"].(string)
		titles = append(titles, title)
	}
	res.Pages = len(pages)

	if !opts.SkipEmbeddings {
		byPage := map[int][]data.ChunkVector{}
		n, err := readSnapshotEmbeddings(filepath.Join(work, snapshotEmbeddingsName), func(e snapshotEmbedding, vec []float32) {
			if i, ok := index[e.Path]; ok && e.Chunker != "" {
				byPage[i] = append(byPage[i], data.ChunkVector{
					Ord: e.Ord, N: e.N, Start: e.Start, End: e.End, Context: e.Context, Hash: e.Hash,
					Modality: e.Modality, Source: e.Source, Space: e.Space, Chunker: e.Chunker,
					Model: e.Model, Vector: vec,
				})
			}
		})
		if err != nil {
			return res, fmt.Errorf("import snapshot: %w", err)
		}
		for i, vecs := range byPage {
			if matchesChunking(titles[i], pages[i].Content, vecs) {
				pages[i].Chunks = vecs
				res.Embeddings += len(vecs)
			}
		}
		res.Skipped = n - res.Embeddings
	}

	before, err := store.List(ctx, p.ID, "")
	if err != nil {
		return res, fmt.Errorf("import snapshot: %w", err)
	}
	res.Removed = len(before)

	// Rows first, then the files, and each file by rename. The indexer that
	// watches the folder then finds a row for every file it is told about,
	// and is told to remove only pages the snapshot does not have.
	if _, err := store.ReplacePresencePages(ctx, p.ID, pages); err != nil {
		return res, fmt.Errorf("import snapshot: %w", err)
	}
	dst := filepath.Join(p.Root, p.Slug)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return res, fmt.Errorf("import snapshot: %w", err)
	}
	if _, _, err := SyncFolder(staged, dst); err != nil {
		return res, fmt.Errorf("import snapshot: place folder: %w", err)
	}

	if opts.Publish != nil {
		missing, err := store.PagesMissingEmbedding(ctx, p.ID)
		if err != nil {
			return res, fmt.Errorf("import snapshot: %w", err)
		}
		for _, id := range missing {
			opts.Publish(id)
		}
	}
	res.Stats, err = store.EmbeddingStats(ctx, p.ID)
	if err != nil {
		return res, fmt.Errorf("import snapshot: %w", err)
	}
	return res, nil
}

// unpackSnapshot writes the snapshot's entries under work and returns the
// manifest and the folder's file paths, sorted. It refuses an entry that
// would land outside work or that is not a plain file.
func unpackSnapshot(ctx context.Context, r io.Reader, work string) (SnapshotManifest, []string, error) {
	var man SnapshotManifest
	gz, err := gzip.NewReader(r)
	if err != nil {
		return man, nil, fmt.Errorf("not a gzip file: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var files []string
	var total int64
	sawManifest := false
	for {
		if err := ctx.Err(); err != nil {
			return man, nil, err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return man, nil, fmt.Errorf("read archive: %w", err)
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return man, nil, fmt.Errorf("%s is not a plain file", hdr.Name)
		}
		total += hdr.Size
		if total > snapshotMaxBytes || len(files) > snapshotMaxFiles {
			return man, nil, fmt.Errorf("snapshot is larger than an import accepts")
		}
		switch {
		case hdr.Name == snapshotManifestName:
			raw, err := io.ReadAll(io.LimitReader(tr, 1<<20))
			if err != nil {
				return man, nil, fmt.Errorf("read manifest: %w", err)
			}
			if err := json.Unmarshal(raw, &man); err != nil {
				return man, nil, fmt.Errorf("read manifest: %w", err)
			}
			sawManifest = true
		case hdr.Name == snapshotEmbeddingsName:
			if err := writeFileFrom(filepath.Join(work, snapshotEmbeddingsName), tr); err != nil {
				return man, nil, err
			}
		case strings.HasPrefix(hdr.Name, snapshotFolderPrefix):
			raw := strings.TrimPrefix(hdr.Name, snapshotFolderPrefix)
			rel, err := data.NormalizeCompiledPath(raw)
			if err != nil || rel != raw || path.Clean(rel) != rel {
				return man, nil, fmt.Errorf("unsafe path in snapshot: %q", hdr.Name)
			}
			if rel == "staging" || strings.HasPrefix(rel, "staging/") {
				continue
			}
			abs := filepath.Join(work, "folder", filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
				return man, nil, err
			}
			if err := writeFileFrom(abs, tr); err != nil {
				return man, nil, err
			}
			files = append(files, rel)
		default:
			return man, nil, fmt.Errorf("unexpected entry in snapshot: %q", hdr.Name)
		}
	}
	if !sawManifest {
		return man, nil, fmt.Errorf("no %s: not a memorome snapshot", snapshotManifestName)
	}
	if man.Format != SnapshotFormat {
		return man, nil, fmt.Errorf("format is %q, want %q", man.Format, SnapshotFormat)
	}
	if man.Version != SnapshotVersion && man.Version != 1 {
		return man, nil, fmt.Errorf("snapshot version %d is not supported (this build reads version %d)", man.Version, SnapshotVersion)
	}
	if err := os.MkdirAll(filepath.Join(work, "folder"), 0o755); err != nil {
		return man, nil, err
	}
	sort.Strings(files)
	return man, files, nil
}

func writeFileFrom(abs string, r io.Reader) error {
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func readSnapshotEmbeddings(file string, fn func(snapshotEmbedding, []float32)) (int, error) {
	f, err := os.Open(file)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	n := 0
	for sc.Scan() {
		line := sc.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		n++
		var e snapshotEmbedding
		if err := json.Unmarshal(line, &e); err != nil {
			return n, fmt.Errorf("%s line %d: %w", snapshotEmbeddingsName, n, err)
		}
		if e.Model == "" {
			return n, fmt.Errorf("%s line %d: %s has no model", snapshotEmbeddingsName, n, e.Path)
		}
		vec, err := decodeVector(e.Vector, e.Dim)
		if err != nil {
			return n, fmt.Errorf("%s line %d: %s: %w", snapshotEmbeddingsName, n, e.Path, err)
		}
		fn(e, vec)
	}
	return n, sc.Err()
}

// matchesChunking reports whether vecs are every chunk of the page as this
// build cuts it, in order, with the same spans and texts, from one model and
// dimension.
func matchesChunking(title, body string, vecs []data.ChunkVector) bool {
	want := chunk.Page(title, body)
	if len(vecs) != len(want) || len(want) == 0 {
		return false
	}
	sort.Slice(vecs, func(i, j int) bool { return vecs[i].Ord < vecs[j].Ord })
	for i, c := range want {
		v := vecs[i]
		if v.Chunker != chunk.Version || v.Ord != c.Ord || v.N != len(want) || v.Start != c.Start ||
			v.End != c.End || v.Context != c.Context || v.Hash != c.Hash() ||
			v.Model != vecs[0].Model || len(v.Vector) != len(vecs[0].Vector) {
			return false
		}
	}
	return true
}
