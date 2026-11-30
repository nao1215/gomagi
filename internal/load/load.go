// Package load reads the packages to mutate with their syntax and types and
// finds their mutation sites.
package load

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/nao1215/gomagi/internal/mutant"
)

// Package is one package to mutate.
type Package struct {
	// ImportPath is the package path, for example github.com/nao1215/sqly/shell.
	ImportPath string
	// Name is the package clause name.
	Name string
	// Dir is the absolute directory of the package.
	Dir string
	// ModuleDir is the absolute root of the module that holds the package.
	ModuleDir string
	// ModulePath is the path of that module, empty outside a module.
	ModulePath string
	// Sources holds the content of every non-test Go file, by absolute path.
	Sources map[string][]byte
	// Sites are the mutation sites, with mutant IDs numbered from 1.
	Sites []mutant.Site
}

// ErrNoPackages is returned when the patterns match no package.
var ErrNoPackages = errors.New("no packages matched")

// Packages loads the packages that patterns name, resolved from dir, with
// the given build tags (comma separated, may be empty), and finds the
// mutants of the kinds ops selects.
func Packages(dir string, patterns []string, tags string, ops mutant.Operators) ([]Package, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
			packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedModule,
		Dir: dir,
	}
	if tags != "" {
		cfg.BuildFlags = []string{"-tags=" + tags}
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}
	var errs []string
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			errs = append(errs, e.Error())
		}
	})
	if len(errs) > 0 {
		return nil, fmt.Errorf("load packages: %s", strings.Join(errs, "; "))
	}
	out := make([]Package, 0, len(pkgs))
	for _, p := range pkgs {
		if len(p.GoFiles) == 0 {
			continue
		}
		pkg, err := convert(p, ops)
		if err != nil {
			return nil, err
		}
		out = append(out, pkg)
	}
	if len(out) == 0 {
		return nil, ErrNoPackages
	}
	return out, nil
}

func convert(p *packages.Package, ops mutant.Operators) (Package, error) {
	sources := make(map[string][]byte, len(p.GoFiles))
	for _, f := range p.GoFiles {
		b, err := os.ReadFile(f) //nolint:gosec // f is a file of a package the user named.
		if err != nil {
			return Package{}, fmt.Errorf("read %s: %w", f, err)
		}
		sources[f] = b
	}
	moduleDir := filepath.Dir(p.GoFiles[0])
	modulePath := ""
	if p.Module != nil && p.Module.Dir != "" {
		moduleDir, modulePath = p.Module.Dir, p.Module.Path
	}
	sites := mutant.Find(p.Fset, p.Syntax, p.TypesInfo, p.Types, ops)
	markNotViable(p, sources, sites)
	return Package{
		ImportPath: p.PkgPath,
		Name:       p.Name,
		Dir:        filepath.Dir(p.GoFiles[0]),
		ModuleDir:  moduleDir,
		ModulePath: modulePath,
		Sources:    sources,
		Sites:      sites,
	}, nil
}
