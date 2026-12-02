package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/aenimalabs/kodama/internal/memorome/scaffold"
	"github.com/aenimalabs/kodama/internal/onboarding"
)

// evalFixture is a git-shipped starter. ProbePath is a compiled page whose
// presence in the index shows the seed was indexed. Starter names the
// starter folder when it is not the slug: a second presence seeded from the
// same memorome.
type evalFixture struct {
	DisplayName string
	ProbePath   string
	Starter     string
	// Snapshot marks a fixture that has no starter in the image. It is
	// seeded by importing a memorome snapshot (kdctl memorome import).
	Snapshot bool
}

// Git-shipped starters Kodama will overlay onto a kind=real presence.
// Eval cases clone these through their kodama.memorome fixture; do not add live Patient-0 slugs.
// donor-aina is the synthetic demo presence (docs/16-demo.md).
var evalFixtures = map[string]evalFixture{
	"donor-elias": {DisplayName: "Elias Karvonen", ProbePath: "compiled/events/railway-career.md"},
	"donor-aina":  {DisplayName: "Aina Kaarnisto", ProbePath: "compiled/events/declining-the-offer-2009.md"},
	// slush-aina is Aina for the Slush quick demo (docs/archive/17-slush-booth.md):
	// the same memorome, its own sessions and listeners, and
	// listener.memory=session so every visitor is a first meeting.
	"slush-aina": {DisplayName: "Aina Kaarnisto", ProbePath: "compiled/events/declining-the-offer-2009.md", Starter: "donor-aina"},
	// donor-tessaly is the fictional memorome of the async-recall pack
	// (evals/packs/kodama-async-recall): 48 one-fact pages, each its own
	// file, written for the recall study. Every name in it is invented.
	"donor-tessaly": {DisplayName: "Tessaly Brackwen", ProbePath: "compiled/events/c-birth.md"},
	// aina-full is the large synthetic copy of Aina for the recall
	// experiment: a few thousand pages compiled from generated sittings. It
	// is too large for the image, so it arrives as a snapshot.
	"aina-full": {DisplayName: "Aina Kaarnisto", Snapshot: true},
}

var (
	errFixtureAlreadySeeded = errors.New("fixture already seeded")
	errSeedEvalKind         = errors.New("refuse to seed kind=eval")
	errFixtureIsSnapshot    = errors.New("this fixture has no starter in the image; seed it with: kdctl memorome import --presence <slug> --in <snapshot>")
)

// snapshotFixture reports whether slug is seeded from a snapshot.
func snapshotFixture(slug string) bool {
	return evalFixtures[slug].Snapshot
}

func knownFixture(slug string) (displayName string, ok bool) {
	f, ok := evalFixtures[slug]
	return f.DisplayName, ok
}

func fixtureProbePath(slug string) string {
	return evalFixtures[slug].ProbePath
}

// fixtureStarter is the starter folder a fixture slug is seeded from.
func fixtureStarter(slug string) string {
	if s := evalFixtures[slug].Starter; s != "" {
		return s
	}
	return slug
}

func hasEventPages(donorDir string) bool {
	return countEventPages(donorDir) > 0
}

func countEventPages(donorDir string) int {
	matches, err := filepath.Glob(filepath.Join(donorDir, "compiled", "events", "*.md"))
	if err != nil {
		return 0
	}
	return len(matches)
}

func overlayStarter(starterRoot, memoromeRoot, slug string, force bool) error {
	src := filepath.Join(starterRoot, fixtureStarter(slug))
	st, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("starter %s not found under %s: %w", slug, starterRoot, err)
	}
	if !st.IsDir() {
		return fmt.Errorf("starter %s is not a directory", src)
	}
	dst := filepath.Join(memoromeRoot, slug)
	if !force && hasEventPages(dst) {
		return errFixtureAlreadySeeded
	}
	if force {
		// Not remove-and-copy: see memorome.SyncFolder.
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return err
		}
		_, _, err := memorome.SyncFolder(src, dst)
		return err
	}
	return copyDir(src, dst)
}

// seedEvalFixture overlays a starter onto a presence, adds the template
// voids the starter does not already have (scaffold.TemplateVoids: a page
// the starter ships, such as a deferral or a declined void, is kept as it
// is), and indexes it. Template voids are written only when the starter was
// copied, so a re-seed that finds the fixture in place does not bring back
// a void the memorizer has since moved. With
// force the presence's page rows are deleted first, so the index holds the
// starter and nothing else: the indexer imports a file only when it has no
// row, and would otherwise keep the row of every page seeded before, changed
// or gone.
func seedEvalFixture(
	ctx context.Context,
	presences data.PresenceStore,
	pages *data.MemoromePageRepo,
	indexer *memorome.Indexer,
	starterRoot, memoromeRoot, slug, displayName string,
	force bool,
	templateVoids []onboarding.VoidTemplate,
) (presenceID string, already bool, err error) {
	if snapshotFixture(slug) {
		return "", false, errFixtureIsSnapshot
	}
	source, err := presences.GetBySlug(ctx, slug)
	if err != nil {
		presenceID, err = presences.Create(ctx, displayName, slug)
		if err != nil {
			return "", false, fmt.Errorf("create presence: %w", err)
		}
	} else {
		if source.Kind == data.PresenceKindEval {
			return "", false, errSeedEvalKind
		}
		presenceID = source.ID
	}
	err = overlayStarter(starterRoot, memoromeRoot, slug, force)
	if errors.Is(err, errFixtureAlreadySeeded) {
		already = true
	} else if err != nil {
		return "", false, err
	} else if _, err := scaffold.TemplateVoids(memoromeRoot, slug, displayName, templateVoids, time.Now()); err != nil {
		return "", false, fmt.Errorf("template voids: %w", err)
	}
	if force && pages != nil {
		if _, err := pages.DeleteByPresence(ctx, presenceID); err != nil {
			return "", false, fmt.Errorf("clear index: %w", err)
		}
	}
	if err := indexer.SweepPresence(ctx, presenceID, slug); err != nil {
		return "", already, fmt.Errorf("index fixture: %w", err)
	}
	return presenceID, already, nil
}

func statusForSeedErr(err error) int {
	if errors.Is(err, errSeedEvalKind) {
		return http.StatusForbidden
	}
	if errors.Is(err, errFixtureIsSnapshot) {
		return http.StatusConflict
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "not found") {
		return http.StatusNotFound
	}
	return http.StatusInternalServerError
}

func writeFixtureStatus(
	w http.ResponseWriter,
	ctx context.Context,
	pages data.MemoromePageStore,
	presenceID, slug, displayName string,
	already bool,
	memoromeRoot string,
) {
	probe := fixtureProbePath(slug)
	indexed := false
	if pages != nil && probe != "" {
		_, err := pages.Get(ctx, presenceID, probe)
		indexed = err == nil
	} else if pages != nil {
		// A snapshot fixture names no probe page: any indexed page counts.
		paths, err := pages.List(ctx, presenceID, data.CompiledPrefix)
		indexed = err == nil && len(paths) > 0
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"slug":         slug,
		"presence_id":  presenceID,
		"display_name": displayName,
		"already":      already,
		"event_pages":  countEventPages(filepath.Join(memoromeRoot, slug)),
		"indexed":      indexed,
		"sample_path":  probe,
	})
}
