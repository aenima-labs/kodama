// Package adk_import_test verifies that adk-go v2 packages compile
// and are importable.
package adkimport_test

import (
	"testing"

	_ "google.golang.org/adk/v2/agent"
	_ "google.golang.org/adk/v2/model"
	_ "google.golang.org/adk/v2/runner"
	_ "google.golang.org/adk/v2/session"
	_ "google.golang.org/adk/v2/tool"
)

func TestADKImports(t *testing.T) {
	t.Log("adk-go packages import successfully")
}
