package schemata

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

func TestRuntimeCompilesBesideTheNamesItImports(t *testing.T) {
	t.Parallel()
	// A package may declare at file scope the names of the packages the
	// runtime imports, as golang/snappy's tests declare cmp.
	const src = `package p

func cmp(a, b []byte) error { return nil }

var os, metrics, strconv, atomic int
`
	fset := token.NewFileSet()
	pkgFile, err := parser.ParseFile(fset, "/p/p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	runtimeFile, err := parser.ParseFile(fset, "/p/rt.go", Runtime("p"), 0)
	if err != nil {
		t.Fatal(err)
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	if _, err := conf.Check("p", fset, []*ast.File{pkgFile, runtimeFile}, nil); err != nil {
		t.Errorf("the runtime does not type-check beside the package: %v", err)
	}
}
