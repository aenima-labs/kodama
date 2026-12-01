package scaffold

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

var testVoids = []onboarding.VoidTemplate{
	{ID: "childhood-rooms", Title: "Childhood rooms", Covers: []string{"childhood"}, Priority: "high", Elicitation: "Take me to a room."},
	{ID: "hinge-year", Title: "The hinge year", Covers: []string{"turning-point"}, Priority: "high", Elicitation: "Which year?"},
	{ID: "places", Title: "Places", Covers: []string{"places"}, Priority: "low", Elicitation: "A station?"},
}

var scaffoldNow = time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)

func readFront(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(string(b), "---\n", 3)
	if len(parts) != 3 {
		t.Fatalf("%s has no frontmatter:\n%s", path, b)
	}
	var meta map[string]any
	if err := yaml.Unmarshal([]byte(parts[1]), &meta); err != nil {
		t.Fatal(err)
	}
	return meta
}

func TestMemorome_WritesTemplateVoidsOnce(t *testing.T) {
	root := t.TempDir()
	if err := Memorome(root, "donor-x", "Ada Example", testVoids); err != nil {
		t.Fatal(err)
	}
	voidsDir := filepath.Join(root, "donor-x", "compiled", "voids")
	for _, v := range testVoids {
		meta := readFront(t, filepath.Join(voidsDir, v.ID+".md"))
		got := data.ParseVoid("compiled/voids/"+v.ID+".md", meta)
		if got.Origin != "template" || got.Lifecycle != onboarding.VoidOpen || got.Title != v.Title {
			t.Fatalf("%s = %+v", v.ID, got)
		}
		if !reflect.DeepEqual(got.Covers, v.Covers) || got.Priority != data.ImportanceRank(v.Priority) {
			t.Fatalf("%s covers/priority = %+v", v.ID, got)
		}
	}
	logMD, _ := os.ReadFile(filepath.Join(root, "donor-x", "compiled", "log.md"))
	if n := strings.Count(string(logMD), "| Template void:"); n != len(testVoids) {
		t.Fatalf("log has %d template lines:\n%s", n, logMD)
	}
	index, _ := os.ReadFile(filepath.Join(root, "donor-x", "compiled", "index.md"))
	if !strings.Contains(string(index), "voids/hinge-year.md") {
		t.Fatalf("index does not list the voids:\n%s", index)
	}

	// A second scaffold of the same presence changes nothing.
	before := snapshot(t, filepath.Join(root, "donor-x"))
	if err := Memorome(root, "donor-x", "Ada Example", testVoids); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, filepath.Join(root, "donor-x")); !reflect.DeepEqual(before, after) {
		t.Fatal("second scaffold changed the memorome")
	}
}

func TestTemplateVoids_NeverOverwritesOrResurrects(t *testing.T) {
	root := t.TempDir()
	if _, err := TemplateVoids(root, "donor-x", "Ada", testVoids, scaffoldNow); err != nil {
		t.Fatal(err)
	}
	voidsDir := filepath.Join(root, "donor-x", "compiled", "voids")

	// The memorizer schedules one void and moves another away.
	changed := "---\ntitle: Childhood rooms\norigin: template\nlifecycle: scheduled\n---\n\nShe said: after the harvest.\n"
	if err := os.WriteFile(filepath.Join(voidsDir, "childhood-rooms.md"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(voidsDir, "places.md")); err != nil {
		t.Fatal(err)
	}

	written, err := TemplateVoids(root, "donor-x", "Ada", testVoids, scaffoldNow.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 0 {
		t.Fatalf("rewrote %v", written)
	}
	got, _ := os.ReadFile(filepath.Join(voidsDir, "childhood-rooms.md"))
	if string(got) != changed {
		t.Fatalf("changed page overwritten:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(voidsDir, "places.md")); !os.IsNotExist(err) {
		t.Fatalf("removed void came back: %v", err)
	}
}

func TestTemplateVoids_KeepsFixturePageWithSameID(t *testing.T) {
	root := t.TempDir()
	compiled := filepath.Join(root, "donor-x", "compiled")
	if err := os.MkdirAll(filepath.Join(compiled, "voids"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A fixture ships its own deferral void under a template id, never
	// logged (a starter's log may be hand-written).
	deferral := "---\ntitle: Childhood rooms\norigin: deferral\nlifecycle: scheduled\n---\n\nNot today.\n"
	if err := os.WriteFile(filepath.Join(compiled, "voids", "childhood-rooms.md"), []byte(deferral), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(compiled, "log.md"), []byte("# Ada — Change Log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	written, err := TemplateVoids(root, "donor-x", "Ada", testVoids, scaffoldNow)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"compiled/voids/hinge-year.md", "compiled/voids/places.md"}; !reflect.DeepEqual(written, want) {
		t.Fatalf("written = %v, want %v", written, want)
	}
	if got, _ := os.ReadFile(filepath.Join(compiled, "voids", "childhood-rooms.md")); string(got) != deferral {
		t.Fatalf("fixture void overwritten:\n%s", got)
	}
}

func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
