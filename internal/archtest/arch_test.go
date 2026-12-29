// Package archtest checks the layout and type rules that linters do not cover.
package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	root   = "../.."
	module = "github.com/aam9063/skipproof/internal/"
)

func TestLayout(t *testing.T) {
	allowed := []string{"archtest", "core", "features", "platform"}
	entries, err := os.ReadDir(filepath.Join(root, "internal"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !slices.Contains(allowed, e.Name()) {
			t.Errorf("internal/%s: code belongs in one of %v", e.Name(), allowed)
		}
	}
}

func goFiles(t *testing.T, dir string, visit func(rel string, f *ast.File)) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		visit(filepath.ToSlash(rel), f)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestFeaturesAreIsolated(t *testing.T) {
	goFiles(t, "internal/features", func(rel string, f *ast.File) {
		own := strings.Split(rel, "/")[2]
		for _, imp := range f.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			other, ok := strings.CutPrefix(path, module+"features/")
			if ok && strings.Split(other, "/")[0] != own {
				t.Errorf("%s: imports feature %q", rel, other)
			}
		}
	})
}

func TestCoreExportsNoAny(t *testing.T) {
	goFiles(t, "internal/core", func(rel string, f *ast.File) {
		for _, decl := range f.Decls {
			for _, n := range exportedTypes(decl) {
				if usesAny(n) {
					t.Errorf("%s: exported declaration uses any", rel)
				}
			}
		}
	})
}

func exportedTypes(decl ast.Decl) []ast.Node {
	var nodes []ast.Node
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if d.Name.IsExported() {
			nodes = append(nodes, d.Type)
		}
	case *ast.GenDecl:
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.TypeSpec:
				if s.Name.IsExported() {
					nodes = append(nodes, s)
				}
			case *ast.ValueSpec:
				if s.Type != nil && slices.ContainsFunc(s.Names, (*ast.Ident).IsExported) {
					nodes = append(nodes, s.Type)
				}
			}
		}
	}
	return nodes
}

func usesAny(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			found = found || x.Name == "any"
		case *ast.InterfaceType:
			found = found || len(x.Methods.List) == 0
		}
		return !found
	})
	return found
}
