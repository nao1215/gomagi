package load

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"runtime"
	"slices"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"

	"github.com/nao1215/gomagi/internal/mutant"
)

// markNotViable type-checks the package once per mutant of a site marked
// CheckEach, with that one file replaced by its mutated source, and marks
// each mutant the type checker rejects: the switched binary would run some
// that the compiler rejects, such as a folded negative constant capacity.
func markNotViable(p *packages.Package, sources map[string][]byte, sites []mutant.Site) {
	index := map[string]int{}
	for i, f := range p.Syntax {
		index[p.Fset.File(f.Pos()).Name()] = i
	}
	if !slices.ContainsFunc(sites, func(s mutant.Site) bool { return s.CheckEach }) {
		return
	}
	if len(p.Syntax) == 0 || !check(p, p.Syntax) {
		// The unmutated package must pass this check, or a rejection
		// would say nothing about the mutant.
		return
	}
	// The checks share only the imported packages, which resolve their
	// objects once and safely, and the file set, which locks; each writes
	// the mark of its own mutant. They run side by side, as a package of
	// thousands of mutants has hundreds to check.
	bare := make([]*ast.File, len(p.Syntax))
	for i, f := range p.Syntax {
		bare[i] = bodiless(f, nil)
	}
	var wg sync.WaitGroup
	limit := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i := range sites {
		s := &sites[i]
		if !s.CheckEach {
			continue
		}
		pos, ok := index[s.File]
		if !ok {
			continue
		}
		for j := range s.Mutants {
			limit <- struct{}{}
			wg.Go(func() {
				defer func() { <-limit }()
				s.Mutants[j].NotViable = !typeChecks(p, bare, pos, s.OpOffset, mutant.Apply(sources[s.File], s, s.Mutants[j]))
			})
		}
	}
	wg.Wait()
}

// typeChecks reports whether the package type-checks with file number pos
// replaced by src, whose change is at byte offset at. A change inside a
// function body can break no other body, so when it is in one, the other
// bodies are left out, as in bare, the package's files with none; a change
// outside them checks the whole package.
func typeChecks(p *packages.Package, bare []*ast.File, pos, at int, src []byte) bool {
	file, err := parser.ParseFile(p.Fset, p.Fset.File(p.Syntax[pos].Pos()).Name(), src, parser.SkipObjectResolution)
	if err != nil {
		return false
	}
	base := p.Fset.File(file.Pos()).Base()
	var in *ast.FuncDecl
	for _, d := range file.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil && int(fd.Body.Lbrace)-base < at && at < int(fd.Body.Rbrace)-base {
			in = fd
		}
	}
	files := slices.Clone(p.Syntax)
	if in != nil {
		files = slices.Clone(bare)
		file = bodiless(file, in)
	}
	files[pos] = file
	return check(p, files)
}

// bodiless returns f with the body of every function declaration but keep
// replaced by a lone panic(0), which ends a function with results and
// leaves a generic function a body, as it needs one; f itself is shared and
// stays as it is.
func bodiless(f *ast.File, keep *ast.FuncDecl) *ast.File {
	c := *f
	c.Decls = slices.Clone(f.Decls)
	for i, d := range c.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd != keep && fd.Body != nil {
			bare := *fd
			bare.Body = &ast.BlockStmt{Lbrace: fd.Body.Lbrace, Rbrace: fd.Body.Rbrace, List: []ast.Stmt{
				&ast.ExprStmt{X: &ast.CallExpr{Fun: ast.NewIdent("panic"), Args: []ast.Expr{&ast.BasicLit{Kind: token.INT, Value: "0"}}}},
			}}
			c.Decls[i] = &bare
		}
	}
	return &c
}

// check reports whether files type-check as package p. An unused import
// does not count: with bodies left out, imports that only they use are
// unused. Any other error does, an unused variable as well, which the
// compiler rejects too.
func check(p *packages.Package, files []*ast.File) bool {
	hard := false
	conf := types.Config{
		Importer: importerOf(p),
		Sizes:    p.TypesSizes,
		Error: func(err error) {
			if te, ok := errors.AsType[types.Error](err); !ok || !te.Soft || !strings.Contains(te.Msg, " and not used") || !strings.Contains(te.Msg, "imported") {
				hard = true
			}
		},
	}
	if p.Module != nil && p.Module.GoVersion != "" {
		conf.GoVersion = "go" + p.Module.GoVersion
	}
	_, err := conf.Check(p.PkgPath, p.Fset, files, nil)
	return err == nil || !hard
}

// importer resolves imports to the packages the first type check of p
// already imported.
type importer map[string]*types.Package

func importerOf(p *packages.Package) importer {
	m := importer{"unsafe": types.Unsafe}
	for _, imp := range p.Types.Imports() {
		m[imp.Path()] = imp
	}
	return m
}

func (m importer) Import(path string) (*types.Package, error) {
	pkg, ok := m[path]
	if !ok {
		return nil, fmt.Errorf("import %s: not loaded", path)
	}
	return pkg, nil
}
