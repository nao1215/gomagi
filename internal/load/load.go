// Package load reads the packages to mutate with their syntax and types and
// finds their mutation sites.
package load

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	// GoVersion is the go version the module's go.mod declares, such as
	// "1.16", empty when it has none.
	GoVersion string
	// Sources holds the content of every non-test Go file, by absolute path.
	Sources map[string][]byte
	// Sites are the mutation sites, with mutant IDs numbered from 1.
	Sites []mutant.Site
}

// errNoPackages is returned when the patterns match no package.
var errNoPackages = errors.New("no packages matched")

// Packages loads the packages that patterns name, resolved from dir, with
// the given build tags (comma separated, may be empty), and finds their
// mutants: those on the lines include accepts, every one when include is
// nil. Cancelling ctx stops the go command it runs.
func Packages(ctx context.Context, dir string, patterns []string, tags string, include func(file string, line int) bool) ([]Package, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
			packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedTypesSizes | packages.NeedModule,
		Context: ctx,
		Dir:     dir,
	}
	if tags != "" {
		cfg.BuildFlags = []string{"-tags=" + tags}
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if ctx.Err() != nil {
		// go/packages reports a cancelled go command as text, without the
		// context's error, on some paths.
		return nil, fmt.Errorf("load packages: %w", ctx.Err())
	}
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
		pkg, err := convert(p, include)
		if err != nil {
			return nil, err
		}
		out = append(out, pkg)
	}
	if len(out) == 0 {
		return nil, errNoPackages
	}
	return out, nil
}

func convert(p *packages.Package, include func(string, int) bool) (Package, error) {
	sources := make(map[string][]byte, len(p.GoFiles))
	for _, f := range p.GoFiles {
		b, err := os.ReadFile(f) // #nosec G304 -- f is a file of a package the user named.
		if err != nil {
			return Package{}, fmt.Errorf("read %s: %w", f, err)
		}
		sources[f] = b
	}
	moduleDir := filepath.Dir(p.GoFiles[0])
	modulePath, goVersion := "", ""
	if p.Module != nil && p.Module.Dir != "" {
		moduleDir, modulePath, goVersion = p.Module.Dir, p.Module.Path, p.Module.GoVersion
	}
	sites := mutant.Find(p.Fset, p.Syntax, p.TypesInfo, p.Types)
	if include != nil {
		// Before the viability checks, which type-check the package once
		// per mutant they look at.
		sites = slices.DeleteFunc(sites, func(s mutant.Site) bool { return !include(s.File, s.Line) })
	}
	markNotViable(p, sources, sites)
	return Package{
		ImportPath: p.PkgPath,
		Name:       p.Name,
		Dir:        filepath.Dir(p.GoFiles[0]),
		ModuleDir:  moduleDir,
		GoVersion:  goVersion,
		ModulePath: modulePath,
		Sources:    sources,
		Sites:      sites,
	}, nil
}
