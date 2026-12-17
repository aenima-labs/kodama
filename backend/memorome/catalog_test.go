package memorome

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMD(t *testing.T, root, rel, body string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshCatalogAddsMissingPageAndKeepsSummary(t *testing.T) {
	root := t.TempDir()
	writeMD(t, root, "compiled/index.md", `---
title: Index
---

# Test Donor — Memorome Index

## Entities

- [aino-karvonen](entities/aino-karvonen.md) — Elias's wife
`)
	writeMD(t, root, "compiled/entities/aino-karvonen.md", `---
title: Aino Karvonen
---

# Aino
`)
	writeMD(t, root, "compiled/events/new-event.md", `---
title: New Event
---

# New Event
`)
	writeMD(t, root, "compiled/log.md", "# log\n")
	writeMD(t, root, "compiled/kodama/index.md", "# kodama\n")
	writeMD(t, root, "compiled/kodama/entities/listener.md", `---
title: Listener note
---

# Listener
`)

	if err := RefreshCatalog(root, SubjectDonor, "Test Donor"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "compiled", "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	if !strings.Contains(s, "[Aino Karvonen](entities/aino-karvonen.md) - Elias's wife") &&
		!strings.Contains(s, "[aino-karvonen](entities/aino-karvonen.md) - Elias's wife") {
		t.Fatalf("expected preserved summary, got:\n%s", s)
	}
	if !strings.Contains(s, "[New Event](events/new-event.md)") {
		t.Fatalf("expected new page listed, got:\n%s", s)
	}
	if strings.Contains(s, "log.md") {
		t.Fatal("log.md must not be catalogued")
	}
	if strings.Contains(s, "listener.md") || strings.Contains(s, "kodama/entities") {
		t.Fatalf("kodama pages must not appear on the donor catalog:\n%s", s)
	}
	if !strings.Contains(s, "[kodama/](kodama/index.md)") {
		t.Fatalf("expected kodama pointer, got:\n%s", s)
	}
	if strings.Contains(s, "compiled/entities/") {
		t.Fatalf("hrefs must be relative to the index, got:\n%s", s)
	}
}

func TestRefreshCatalogKodamaSubject(t *testing.T) {
	root := t.TempDir()
	writeMD(t, root, "compiled/kodama/index.md", "# old\n")
	writeMD(t, root, "compiled/kodama/synthesis/current.md", `---
title: Current briefing
---

# brief
`)
	writeMD(t, root, "compiled/kodama/log.md", "# log\n")
	writeMD(t, root, "compiled/entities/aino.md", `---
title: Aino
---

# Aino
`)

	if err := RefreshCatalog(root, SubjectKodama, "Test Donor"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "compiled", "kodama", "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	if !strings.Contains(s, "[Current briefing](synthesis/current.md)") &&
		!strings.Contains(s, "[current](synthesis/current.md)") {
		t.Fatalf("expected kodama current.md, got:\n%s", s)
	}
	if strings.Contains(s, "aino.md") {
		t.Fatalf("donor pages must not appear on kodama catalog:\n%s", s)
	}
	if strings.Contains(s, "log.md") {
		t.Fatal("kodama log.md must not be catalogued")
	}
}

func TestSubjectForMode(t *testing.T) {
	if SubjectForMode("interaction") != SubjectKodama {
		t.Fatal("interaction ingest writes kodama")
	}
	if SubjectForMode("donation") != SubjectDonor {
		t.Fatal("donation ingest writes donor")
	}
	if SubjectForMode("") != SubjectDonor {
		t.Fatal("empty mode is donor")
	}
}

func TestParseIndexSummariesTableAndBullets(t *testing.T) {
	table := `| [life-overview](synthesis/life-overview.md) | High-level overview |`
	got := parseIndexSummaries(table, "compiled/")
	if got["compiled/synthesis/life-overview.md"] != "High-level overview" {
		t.Fatalf("table summary: %#v", got)
	}
	bullet := `- [current](synthesis/current.md) — Short briefing`
	got = parseIndexSummaries(bullet, "compiled/")
	if got["compiled/synthesis/current.md"] != "Short briefing" {
		t.Fatalf("bullet summary: %#v", got)
	}
}
