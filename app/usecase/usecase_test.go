package usecase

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

// allowedImport reports whether a use case package may import path: a domain
// package, another use case package, or the standard library, whose paths have
// no dot in their first element.
func allowedImport(path string) bool {
	for _, own := range []string{module + "/app/domain", module + "/app/usecase"} {
		if path == own || strings.HasPrefix(path, own+"/") {
			return true
		}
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
		{"context", true},
		{"time", true},
		{"cubecrafter/app/domain", true},
		{"cubecrafter/app/domain/solve", true},
		{"cubecrafter/app/usecase", true},
		{"cubecrafter/app/usecasex", false},
		{"cubecrafter/app/adapter/postgres", false},
		{"cubecrafter/app/adapter/discord", false},
		{"cubecrafter/app/endpoints", false},
		{"cubecrafter/app/storage", false},
		{"cubecrafter/app/platform/config", false},
		{"cubecrafter", false},
		{"github.com/jackc/pgx/v5", false},
		{"C", false},
	}
	for _, tt := range tests {
		if got := allowedImport(tt.path); got != tt.want {
			t.Errorf("allowedImport(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

// TestImportsNoAdapter checks every non-test file under app/usecase.
func TestImportsNoAdapter(t *testing.T) {
	fset := token.NewFileSet()
	checked := 0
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
		checked++
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			if !allowedImport(p) {
				t.Errorf("%s imports %q: app/usecase may import only the standard library, the domain and itself", path, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The walk must have reached the files, or the test proves nothing.
	if checked == 0 {
		t.Error("no files checked in app/usecase")
	}
}
