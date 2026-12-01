package load

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/types"
	"slices"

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
			s.Mutants[j].NotViable = !typeChecks(p, pos, mutant.Apply(sources[s.File], s, s.Mutants[j]))
		}
	}
}

// typeChecks reports whether the package type-checks with file number pos
// replaced by src.
func typeChecks(p *packages.Package, pos int, src []byte) bool {
	file, err := parser.ParseFile(p.Fset, p.Fset.File(p.Syntax[pos].Pos()).Name(), src, parser.SkipObjectResolution)
	if err != nil {
		return false
	}
	files := make([]*ast.File, len(p.Syntax))
	copy(files, p.Syntax)
	files[pos] = file
	return check(p, files)
}

// check reports whether files type-check as package p.
func check(p *packages.Package, files []*ast.File) bool {
	conf := types.Config{
		Importer: importerOf(p),
		Sizes:    p.TypesSizes,
		Error:    func(error) {},
	}
	if p.Module != nil && p.Module.GoVersion != "" {
		conf.GoVersion = "go" + p.Module.GoVersion
	}
	_, err := conf.Check(p.PkgPath, p.Fset, files, nil)
	return err == nil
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
