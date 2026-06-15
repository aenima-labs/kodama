// Package adk_import_test verifies that the local adk-go fork compiles
// and the expected packages are importable.
package adkimport_test

import (
	"testing"

	_ "google.golang.org/adk/agent"
	_ "google.golang.org/adk/model"
	_ "google.golang.org/adk/runner"
	_ "google.golang.org/adk/session"
	_ "google.golang.org/adk/tool"
)

func TestADKImports(t *testing.T) {
	t.Log("adk-go packages import successfully")
}
