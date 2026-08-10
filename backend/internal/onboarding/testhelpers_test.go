package onboarding

import (
	"os"
	"path/filepath"
	"testing"
)

// testDefinitionsRoot resolves the real kodama/onboarding/ directory for
// tests that exercise the actual shipped definitions (as opposed to a
// small hand-built Definition constructed in-test) — e.g. the Albert
// fixture test, which is meaningless against anything but the real
// instrument/module content it was transcribed from.
func testDefinitionsRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	root := filepath.Join(wd, "..", "..", "..", "onboarding")
	if _, err := os.Stat(filepath.Join(root, "onboarding.yaml")); err != nil {
		t.Fatalf("resolved onboarding root %q does not contain onboarding.yaml: %v", root, err)
	}
	return root
}

func loadRealDefinition(t *testing.T) *Definition {
	t.Helper()
	def, err := Load(testDefinitionsRoot(t))
	if err != nil {
		t.Fatalf("load real definitions: %v", err)
	}
	return def
}
