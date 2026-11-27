package api

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKnownFixture(t *testing.T) {
	t.Parallel()
	name, ok := knownFixture("donor-elias")
	if !ok || name != "Elias Karvonen" {
		t.Fatalf("donor-elias: name=%q ok=%v", name, ok)
	}
	name, ok = knownFixture("donor-aina")
	if !ok || name != "Aina Kaarnisto" {
		t.Fatalf("donor-aina: name=%q ok=%v", name, ok)
	}
	if _, ok := knownFixture("arnold"); ok {
		t.Fatal("arnold is not a git-shipped fixture")
	}
}

func TestOverlayStarter_CopiesSkipsAndForce(t *testing.T) {
	t.Parallel()
	starter := t.TempDir()
	volume := t.TempDir()
	writeStarter(t, starter, "donor-elias", "railway-career.md", "orig\n")

	if err := overlayStarter(starter, volume, "donor-elias", false); err != nil {
		t.Fatalf("first overlay: %v", err)
	}
	page := filepath.Join(volume, "donor-elias", "compiled", "events", "railway-career.md")
	got, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "orig\n" {
		t.Fatalf("got %q", got)
	}

	if err := os.WriteFile(page, []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := overlayStarter(starter, volume, "donor-elias", false); err != errFixtureAlreadySeeded {
		t.Fatalf("want already seeded, got %v", err)
	}
	got, _ = os.ReadFile(page)
	if string(got) != "dirty\n" {
		t.Fatalf("skip should leave dirty page, got %q", got)
	}

	if err := overlayStarter(starter, volume, "donor-elias", true); err != nil {
		t.Fatalf("force: %v", err)
	}
	got, _ = os.ReadFile(page)
	if string(got) != "orig\n" {
		t.Fatalf("force should restore starter, got %q", got)
	}
}

func TestOverlayStarter_UnknownSlug(t *testing.T) {
	t.Parallel()
	err := overlayStarter(t.TempDir(), t.TempDir(), "no-such", false)
	if err == nil {
		t.Fatal("want missing starter error")
	}
}

func writeStarter(t *testing.T, root, slug, eventFile, body string) {
	t.Helper()
	dir := filepath.Join(root, slug, "compiled", "events")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, slug, "SCHEMA.md"), []byte("slug: "+slug+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, eventFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEvalFixtures_ProbePathShipsInStarter(t *testing.T) {
	t.Parallel()
	starter := filepath.Join("..", "..", "..", "..", "data", "memorome-starter")
	for slug, f := range evalFixtures {
		if f.Snapshot {
			continue // seeded from a snapshot; nothing ships in the image
		}
		if _, err := os.Stat(filepath.Join(starter, fixtureStarter(slug), f.ProbePath)); err != nil {
			t.Errorf("%s: probe %s not in starter: %v", slug, f.ProbePath, err)
		}
	}
}

func TestOverlayStarter_SecondPresenceFromTheSameStarter(t *testing.T) {
	t.Parallel()
	starter := t.TempDir()
	volume := t.TempDir()
	writeStarter(t, starter, "donor-aina", "declining-the-offer-2009.md", "2009\n")

	if name, ok := knownFixture("slush-aina"); !ok || name != "Aina Kaarnisto" {
		t.Fatalf("slush-aina = %q, %v", name, ok)
	}
	if err := overlayStarter(starter, volume, "slush-aina", false); err != nil {
		t.Fatalf("overlay: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(volume, "slush-aina", "compiled", "events", "declining-the-offer-2009.md"))
	if err != nil || string(got) != "2009\n" {
		t.Fatalf("slush-aina page = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(volume, "donor-aina")); !os.IsNotExist(err) {
		t.Fatalf("seeding slush-aina touched donor-aina: %v", err)
	}
}
