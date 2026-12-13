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

// Filter selects the mutants Packages keeps. A nil field keeps every one.
type Filter struct {
	// Lines keeps the sites on the lines it accepts.
	Lines func(file string, line int) bool
	// Kinds keeps the mutants of the kinds it accepts; a site left with no
	// mutant goes.
	Kinds func(mutant.Kind) bool
	// Optional names the mutant.Optional kinds to make; the others are not.
	Optional []mutant.Kind
	// Critical, when not nil, accepts the critical files, by absolute
	// path: mutant.Find also makes there the CriticalKinds.
	Critical func(file string) bool
	// CriticalKinds names the mutant.Optional kinds to make in those files.
	CriticalKinds []mutant.Kind
}

// Packages loads the packages that patterns name, resolved from dir, with
// the given build tags (comma separated, may be empty), and finds their
// mutants: those keep accepts. Canceling ctx stops the go command it runs.
func Packages(ctx context.Context, dir string, patterns []string, tags string, keep Filter) ([]Package, error) {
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
		pkg, err := convert(p, keep)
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

func convert(p *packages.Package, keep Filter) (Package, error) {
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
	// Before the viability checks, which type-check the package once per
	// mutant they look at.
	sites := keep.apply(mutant.Find(p.Fset, p.Syntax, p.TypesInfo, p.Types, mutant.Wanted{Optional: keep.Optional, Critical: keep.Critical, CriticalKinds: keep.CriticalKinds}))
	markNotViable(p, sources, sites)
	return Package{
		ImportPath: p.PkgPath,
		Dir:        filepath.Dir(p.GoFiles[0]),
		ModuleDir:  moduleDir,
		GoVersion:  goVersion,
		ModulePath: modulePath,
		Sources:    sources,
		Sites:      sites,
	}, nil
}

// apply returns the sites and mutants f keeps.
func (f Filter) apply(sites []mutant.Site) []mutant.Site {
	if f.Lines != nil {
		sites = slices.DeleteFunc(sites, func(s mutant.Site) bool { return !f.Lines(s.File, s.Line) })
	}
	if f.Kinds != nil {
		for i := range sites {
			sites[i].Mutants = slices.DeleteFunc(sites[i].Mutants, func(m mutant.Mutant) bool { return !f.Kinds(m.Kind) })
		}
		sites = slices.DeleteFunc(sites, func(s mutant.Site) bool { return len(s.Mutants) == 0 })
	}
	return sites
}
