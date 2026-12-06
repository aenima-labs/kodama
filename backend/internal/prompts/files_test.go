package prompts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckName(t *testing.T) {
	t.Parallel()
	if err := CheckName(Friend); err != nil {
		t.Fatal(err)
	}
	if err := CheckName("classifier"); err == nil {
		t.Fatal("expected unknown name")
	}
}

func TestWriteReadRoundTripAndSchemaFill(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	slug := "donor-test"
	if err := WriteFactory(root, slug, "Ada", WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	friend, err := Read(root, slug, Friend)
	if err != nil {
		t.Fatal(err)
	}
	if friend != Factory(Friend) {
		t.Fatal("friend body mismatch")
	}
	schema, err := Read(root, slug, SchemaDefault)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(schema, "{{.DonorName}}") {
		t.Fatal("SCHEMA.md still has placeholder")
	}
	if !strings.Contains(schema, "Ada") {
		t.Fatal("SCHEMA.md missing donor name")
	}
	if _, err := os.Stat(filepath.Join(root, slug, "prompts", "friend.md")); err != nil {
		t.Fatal(err)
	}
}

func TestSkipSchemaIfExists(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	slug := "donor-elias"
	path := filepath.Join(root, slug, "SCHEMA.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("custom schema\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(root, slug, SchemaDefault, Factory(SchemaDefault), "Elias", WriteOptions{SkipSchemaIfExists: true}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "custom schema" {
		t.Fatalf("SCHEMA.md overwritten: %q", got)
	}
}

func TestEnsureRoleFilesDoesNotWriteSchema(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	slug := "donor-x"
	if err := EnsureRoleFiles(root, slug); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(root, slug, Friend); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(root, slug, SchemaDefault); err == nil {
		t.Fatal("SCHEMA.md should not be created")
	}
	if err := EnsureRoleFiles(root, slug); err != nil {
		t.Fatal(err)
	}
}

func TestWriteRejectsUnknownAndEmpty(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := Write(root, "s", "nope", "body", "", WriteOptions{}); err == nil {
		t.Fatal("expected unknown name")
	}
	if err := Write(root, "s", Friend, "  ", "", WriteOptions{}); err == nil {
		t.Fatal("expected empty body")
	}
}

func TestNameForRole(t *testing.T) {
	t.Parallel()
	if NameForRole("donor") != Interviewer {
		t.Fatal(NameForRole("donor"))
	}
	if NameForRole("listener") != Friend {
		t.Fatal(NameForRole("listener"))
	}
}

func TestWriteSkipsUnchangedFile(t *testing.T) {
	root := t.TempDir()
	if err := Write(root, "p", Friend, "hello", "", WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(root, "p", "prompts", "friend.md")
	// A read-only file proves the second write never opens it for writing.
	if err := os.Chmod(abs, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(abs, 0o644) })
	if err := Write(root, "p", Friend, "hello\n", "", WriteOptions{}); err != nil {
		t.Fatalf("unchanged write: %v", err)
	}
	if err := Write(root, "p", Friend, "changed", "", WriteOptions{}); err == nil {
		t.Fatal("changed body should have tried to write the read-only file")
	}
}
