package internal

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/riyaz7us/deployberry/"

// forbidden lists, per layer, the packages it may not import. Dependencies point one way:
// cmd -> server, core, containerapps -> shared.
var forbidden = map[string][]string{
	"shared":        {"internal/containerapps", "internal/core", "internal/server", "internal/cli", "ui"},
	"containerapps": {"internal/core", "internal/server", "internal/cli", "ui"},
	"core":          {"internal/server", "internal/cli", "ui"},
	"server":        {"internal/containerapps", "internal/core", "internal/cli", "ui"},
}

func TestLayering(t *testing.T) {
	for layer, banned := range forbidden {
		err := filepath.WalkDir(layer, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				for _, b := range banned {
					if p == module+b || strings.HasPrefix(p, module+b+"/") {
						t.Errorf("%s imports %s: the %s layer may not depend on %s", path, p, layer, b)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
