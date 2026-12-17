package memorome_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestImportsStayInsideMemorome keeps memorome/ a library that runs without
// Kodama: nothing under it may import another package of this module.
func TestImportsStayInsideMemorome(t *testing.T) {
	const module = "github.com/aenimalabs/kodama/"
	const own = module + "memorome"
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if strings.HasPrefix(p, module) && p != own && !strings.HasPrefix(p, own+"/") {
				t.Errorf("%s imports %s: memorome/ may import only itself", path, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
