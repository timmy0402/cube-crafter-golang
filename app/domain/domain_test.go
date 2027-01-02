package domain

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// module is the module path from go.mod. It has no dot, so the standard
// library rule in allowedImport would accept it if it weren't checked first.
const module = "cubecrafter"

// allowedImport reports whether a domain package may import path: another
// domain package, or the standard library, whose paths have no dot in their
// first element.
func allowedImport(path string) bool {
	if path == module+"/app/domain" || strings.HasPrefix(path, module+"/app/domain/") {
		return true
	}
	if path == module || strings.HasPrefix(path, module+"/") || path == "C" {
		return false
	}
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

func TestAllowedImport(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"time", true},
		{"net/http", true},
		{"cubecrafter/app/domain/puzzle", true},
		{"cubecrafter/app/domain", true},
		{"cubecrafter/app/domainx", false},
		{"cubecrafter/app/adapter/postgres", false},
		{"cubecrafter/app/usecase", false},
		{"cubecrafter", false},
		{"github.com/jackc/pgx/v5", false},
		{"golang.org/x/text", false},
		{"C", false},
	}
	for _, tt := range tests {
		if got := allowedImport(tt.path); got != tt.want {
			t.Errorf("allowedImport(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

// TestImportsOnlyStdlib checks every non-test file under app/domain.
func TestImportsOnlyStdlib(t *testing.T) {
	fset := token.NewFileSet()
	checked := map[string]bool{} // package directory, relative to app/domain
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		checked[filepath.ToSlash(filepath.Dir(path))] = true
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			if !allowedImport(p) {
				t.Errorf("%s imports %q: app/domain may import only the standard library and other domain packages", path, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The walk must have reached the packages, or the test proves nothing.
	for _, pkg := range []string{"challenge", "civil", "level", "puzzle", "reminder", "solve", "user"} {
		if !checked[pkg] {
			t.Errorf("no files checked in app/domain/%s", pkg)
		}
	}
}
