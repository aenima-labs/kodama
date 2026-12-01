//go:build sqlite_fts5

package pipeline

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome"
)

const passPresence = "11111111-1111-1111-1111-111111111111"

// seedPage stores a page with the given change time.
func seedPage(t *testing.T, db *data.DB, path string, changed time.Time) {
	t.Helper()
	ctx := context.Background()
	raw := "---\ntitle: " + filepath.Base(path) + "\nstatus: unverified\n---\n\nSomething the donor said.\n"
	if _, _, err := memorome.StorePage(ctx, data.NewMemoromePageRepo(db), passPresence, path, raw, changed); err != nil {
		t.Fatalf("StorePage %s: %v", path, err)
	}
	if _, err := db.Exec(ctx, `UPDATE memorome_pages SET file_mtime = ? WHERE presence_id = ? AND path = ?`, changed.Unix(), passPresence, path); err != nil {
		t.Fatalf("set mtime: %v", err)
	}
}

func paths(pages []changedPage) []string {
	var out []string
	for _, p := range pages {
		out = append(out, p.Path)
	}
	return out
}

func TestChangedDonorPages_SelectionExclusionsAndCap(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	seedSessionWithTurn(t, db, "s", time.Minute)
	base := time.Now().Add(-time.Hour).Truncate(time.Second)

	seedPage(t, db, "compiled/events/old.md", base.Add(-time.Hour))
	seedPage(t, db, "compiled/events/a.md", base.Add(1*time.Minute))
	seedPage(t, db, "compiled/entities/b.md", base.Add(2*time.Minute))
	seedPage(t, db, "compiled/themes/c.md", base.Add(3*time.Minute))
	for i, p := range []string{
		"compiled/kodama/listeners/l1/themes/x.md", "compiled/voids/conflict-x.md", "compiled/voids/gap.md",
		"compiled/synthesis/current.md", "compiled/implications/y.md", "compiled/index.md", "compiled/log.md",
		"compiled/open-questions.md", "compiled/events/index.md", "raw/transcripts/session-1.md",
	} {
		seedPage(t, db, p, base.Add(time.Duration(10+i)*time.Minute))
	}

	got, err := changedDonorPages(ctx, db, passPresence, time.Time{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"compiled/themes/c.md", "compiled/entities/b.md", "compiled/events/a.md", "compiled/events/old.md"}
	if !reflect.DeepEqual(paths(got), want) {
		t.Errorf("first pass pages = %v, want %v", paths(got), want)
	}

	got, _ = changedDonorPages(ctx, db, passPresence, base.Add(90*time.Second), 0)
	if want := []string{"compiled/themes/c.md", "compiled/entities/b.md"}; !reflect.DeepEqual(paths(got), want) {
		t.Errorf("since-last-pass pages = %v, want %v", paths(got), want)
	}
	got, _ = changedDonorPages(ctx, db, passPresence, time.Time{}, 2)
	if want := []string{"compiled/themes/c.md", "compiled/entities/b.md"}; !reflect.DeepEqual(paths(got), want) {
		t.Errorf("capped pages = %v, want the 2 most recent %v", paths(got), want)
	}
	got, _ = changedDonorPages(ctx, db, passPresence, base.Add(time.Hour), 0)
	if len(got) != 0 {
		t.Errorf("nothing changed, got %v", paths(got))
	}
}

func TestLastContradictionPass_RoundTrip(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	seedSessionWithTurn(t, db, "s", time.Minute)
	logRepo := data.NewMemoromeLogRepo(db)

	if last, err := lastContradictionPass(ctx, db, passPresence); err != nil || !last.IsZero() {
		t.Fatalf("before any pass = (%v, %v), want zero", last, err)
	}
	// Other log entries do not count.
	if err := logRepo.Append(ctx, passPresence, "s", "update", "compiled/events/a.md", "memorizer wrote"); err != nil {
		t.Fatal(err)
	}
	if last, _ := lastContradictionPass(ctx, db, passPresence); !last.IsZero() {
		t.Errorf("an update entry counted as a pass: %v", last)
	}
	if err := recordContradictionPass(ctx, db, passPresence, "contradiction-pass-1", "1 page(s) compared, 0 contradiction(s) filed", time.Now()); err != nil {
		t.Fatal(err)
	}
	last, err := lastContradictionPass(ctx, db, passPresence)
	if err != nil || time.Since(last) > time.Minute || last.IsZero() {
		t.Errorf("after a pass = (%v, %v), want about now", last, err)
	}
	if last, _ := lastContradictionPass(ctx, db, "another-presence"); !last.IsZero() {
		t.Errorf("another presence's pass counted: %v", last)
	}
}

func TestContradictionPresencesDue(t *testing.T) {
	ctx := context.Background()
	const interval = 6 * time.Hour
	now := time.Now()
	setup := func(t *testing.T) (*data.DB, *data.PresenceRepo) {
		db := newTestDB(t)
		seedSessionWithTurn(t, db, "s", time.Minute)
		return db, data.NewPresenceRepo(db)
	}
	due := func(t *testing.T, db *data.DB, repo *data.PresenceRepo) int {
		t.Helper()
		d, err := contradictionPresencesDue(ctx, db, repo, interval, now)
		if err != nil {
			t.Fatal(err)
		}
		return len(d)
	}

	t.Run("no changed pages", func(t *testing.T) {
		db, repo := setup(t)
		if n := due(t, db, repo); n != 0 {
			t.Errorf("due = %d, want 0", n)
		}
	})
	t.Run("changed pages, never run", func(t *testing.T) {
		db, repo := setup(t)
		seedPage(t, db, "compiled/events/a.md", now.Add(-time.Hour))
		if n := due(t, db, repo); n != 1 {
			t.Errorf("due = %d, want 1", n)
		}
	})
	t.Run("only excluded pages changed", func(t *testing.T) {
		db, repo := setup(t)
		seedPage(t, db, "compiled/voids/conflict-x.md", now.Add(-time.Hour))
		if n := due(t, db, repo); n != 0 {
			t.Errorf("due = %d, want 0", n)
		}
	})
	t.Run("last pass younger than the interval", func(t *testing.T) {
		db, repo := setup(t)
		seedPage(t, db, "compiled/events/a.md", now.Add(-time.Hour))
		if _, err := db.Exec(ctx, `INSERT INTO memorome_log (presence_id, op, occurred_at) VALUES (?, ?, ?)`,
			passPresence, contradictionOp, now.Add(-time.Hour).Unix()); err != nil {
			t.Fatal(err)
		}
		seedPage(t, db, "compiled/events/b.md", now.Add(-time.Minute))
		if n := due(t, db, repo); n != 0 {
			t.Errorf("due = %d, want 0 (pass an hour ago, interval 6h)", n)
		}
	})
	t.Run("last pass older than the interval, page changed after it", func(t *testing.T) {
		db, repo := setup(t)
		if _, err := db.Exec(ctx, `INSERT INTO memorome_log (presence_id, op, occurred_at) VALUES (?, ?, ?)`,
			passPresence, contradictionOp, now.Add(-7*time.Hour).Unix()); err != nil {
			t.Fatal(err)
		}
		seedPage(t, db, "compiled/events/a.md", now.Add(-8*time.Hour)) // before the pass
		if n := due(t, db, repo); n != 0 {
			t.Errorf("due = %d, want 0 (nothing changed since the pass)", n)
		}
		seedPage(t, db, "compiled/events/b.md", now.Add(-time.Hour))
		if n := due(t, db, repo); n != 1 {
			t.Errorf("due = %d, want 1", n)
		}
	})
	t.Run("memorizer jobs off", func(t *testing.T) {
		db, repo := setup(t)
		seedPage(t, db, "compiled/events/a.md", now.Add(-time.Hour))
		row, err := repo.InsertPresenceSettings(ctx, passPresence,
			`{"models":{"memorizer_jobs":"off"},"prompts":{"friend":1,"interviewer":1,"schema_default":1}}`, "test")
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.DeployPresenceSettings(ctx, passPresence, row.ID); err != nil {
			t.Fatal(err)
		}
		if n := due(t, db, repo); n != 0 {
			t.Errorf("due = %d, want 0 with memorizer jobs off", n)
		}
	})
}

func TestContradictionWriteAllowed(t *testing.T) {
	for _, ok := range []string{"compiled/voids/conflict-looms.md", "/compiled/voids/conflict-a-b.md"} {
		if err := contradictionWriteAllowed(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"compiled/events/x.md", "compiled/voids/gap.md", "compiled/voids/conflict-x.txt", "compiled/voids/sub/conflict-x.md",
		"compiled/voids/conflict-../events/x.md", "compiled/kodama/voids/conflict-x.md", "compiled/index.md",
	} {
		err := contradictionWriteAllowed(bad)
		if err == nil || !strings.Contains(err.Error(), "never changes donor pages") {
			t.Errorf("%s: err = %v, want a refusal", bad, err)
		}
	}
}

// The tool builder applies the restriction to memorome_write and
// memorome_append in pass mode, and none in ingest mode. It is exercised
// through a scripted model, whose tool results the test reads.
func TestContradictionPass_OnlyConflictVoidsAreWritten(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	seedSessionWithTurn(t, db, "s", time.Minute)
	changed := time.Now().Add(-time.Hour)
	seedPage(t, db, "compiled/events/a.md", changed)
	seedPage(t, db, "compiled/events/b.md", changed)

	root := t.TempDir()
	donorRoot := filepath.Join(root, "test-s")
	if err := atomicWrite(filepath.Join(donorRoot, "SCHEMA.md"), []byte("# Schema\n")); err != nil {
		t.Fatal(err)
	}
	const void = "---\ntitle: Looms\norigin: contradiction\nlifecycle: open\npriority: medium\nquestion: Two looms or three?\nclaims:\n" +
		"  - page: compiled/events/a.md\n    said: two looms\n    session: raw/transcripts/s1.md\n" +
		"  - page: compiled/events/b.md\n    said: three looms\n    session: raw/transcripts/s2.md\n---\n\nTwo looms or three.\n"
	model := &scriptedModel{calls: []toolCall{
		write("compiled/events/x.md", sewingRoom),
		toolCall{"memorome_append", map[string]any{"path": "compiled/events/a.md", "content": "\nmore\n"}},
		write("compiled/voids/conflict-looms.md", void),
	}}
	srv := httptest.NewServer(model)
	t.Cleanup(srv.Close)
	cfg := &config.Config{}
	cfg.Models.LLMProvider = "ollama-local"
	cfg.Ollama.BaseURL = srv.URL
	cfg.Ollama.Model = "scripted"

	opts := ContradictionPassOptions{
		MemoromeRoot: root, PresenceID: passPresence, Slug: "test-s", DisplayName: "Test Donor",
		EmbedPage: func(context.Context, string) error { return nil },
	}
	res, err := RunContradictionPass(ctx, cfg, db, nil, opts)
	if err != nil {
		t.Fatalf("RunContradictionPass: %v", err)
	}
	if res.Status != "done" || !reflect.DeepEqual(res.VoidsWritten, []string{"compiled/voids/conflict-looms.md"}) {
		t.Errorf("result = %+v, want done with the one conflict void", res)
	}
	if len(res.Pages) != 2 {
		t.Errorf("pages considered = %v, want 2", res.Pages)
	}
	got := strings.Join(model.results, "\n")
	if n := strings.Count(got, "never changes donor pages"); n != 2 {
		t.Errorf("want 2 refusals of donor writes, got %d:\n%s", n, got)
	}
	if _, err := os.Stat(filepath.Join(donorRoot, "compiled/events/x.md")); !os.IsNotExist(err) {
		t.Error("a donor page was written in pass mode")
	}
	if last, _ := lastContradictionPass(ctx, db, passPresence); last.IsZero() {
		t.Error("a finished pass was not recorded")
	}
	if !strings.Contains(model.requests[0].Messages[0].Content, "contradiction pass") ||
		!strings.Contains(model.requests[0].Messages[len(model.requests[0].Messages)-1].Content, "compiled/events/a.md") {
		t.Error("the pass did not get its task and the changed page list")
	}

	// Recorded, and nothing changed since: the next pass makes no model call.
	before := len(model.requests)
	res, err = RunContradictionPass(ctx, cfg, db, nil, opts)
	if err != nil || res.Status != "nothing_changed" || len(model.requests) != before {
		t.Errorf("second pass = (%+v, %v), requests %d -> %d; want nothing_changed and no model call", res, err, before, len(model.requests))
	}
}

// In ingest mode the same write is allowed: the restriction is the pass's.
func TestMemorizerTools_IngestModeHasNoWriteRestriction(t *testing.T) {
	f := newIngestFixture(t, "ingest-unrestricted", "donation", write("compiled/events/x.md", sewingRoom))
	if err := f.ingest(); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.donorRoot, "compiled/events/x.md")); err != nil {
		t.Errorf("ingest did not write the page: %v", err)
	}
	if strings.Contains(strings.Join(f.model.results, "\n"), "never changes donor pages") {
		t.Error("ingest mode refused a write as a contradiction pass does")
	}
}

func TestContradictionInterval(t *testing.T) {
	for _, tc := range []struct {
		ms   int
		want time.Duration
	}{{0, 6 * time.Hour}, {-1, 0}, {1000, time.Second}} {
		if got := (config.PipelineConfig{ContradictionIntervalMS: tc.ms}).ContradictionInterval(); got != tc.want {
			t.Errorf("ContradictionInterval(%d) = %v, want %v", tc.ms, got, tc.want)
		}
	}
}
