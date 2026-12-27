// Package load reads the packages to mutate with their syntax and types and
// finds their mutation sites.
package load

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/token"
	"go/version"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	// Lines keeps the sites one of whose lines it accepts: the line of the
	// operator, and the other lines of the expression or the statements the
	// site rewrites, less those inside a block within them.
	Lines func(file string, line int) bool
	// Kinds keeps the mutants of the kinds it accepts; a site left with no
	// mutant goes.
	Kinds func(mutant.Kind) bool
	// Disabled lists the kinds Kinds turns away, so that mutant.Find does
	// not leave a mutant to one of them.
	Disabled []mutant.Kind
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
			if e.Pos == "" {
				// Error writes "-" for the missing position.
				errs = append(errs, e.Msg)
				continue
			}
			errs = append(errs, e.Error())
		}
	})
	if len(errs) > 0 {
		return nil, failed(ctx, pkgs, dir, patterns, errs)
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

// newerGo returns, for the first module among pkgs and their dependencies
// whose go line asks for a newer Go language than built is (the
// runtime.Version of the Go that built gomagi), which module that is and how
// to get a gomagi that reads it, and "" when there is none. go/types in
// gomagi checks code only up to the Go that built gomagi, whatever Go the go
// command runs.
func newerGo(pkgs []*packages.Package, built string) string {
	have := version.Lang(built)
	if have == "" {
		// A development build names no release.
		return ""
	}
	var hint string
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if hint != "" || p.Module == nil || p.Module.GoVersion == "" {
			return
		}
		need := p.Module.GoVersion
		if version.Compare(version.Lang("go"+need), have) <= 0 {
			return
		}
		toolchain := "go" + need
		if version.Lang(toolchain) == toolchain {
			// GOTOOLCHAIN names a release, as go1.27.0, not a language.
			toolchain += ".0"
		}
		hint = fmt.Sprintf("%s needs go %s, newer than %s that built this gomagi: install gomagi with Go %s or newer, as in GOTOOLCHAIN=%s go install github.com/nao1215/gomagi/cmd/gomagi@latest", p.Module.Path, need, built, need, toolchain)
	})
	return hint
}

// failed returns the error for packages that loaded with errs, led by what
// gomagi knows of the cause.
func failed(ctx context.Context, pkgs []*packages.Package, dir string, patterns, errs []string) error {
	if hint := newerGo(pkgs, runtime.Version()); hint != "" {
		// The type errors that come with it only restate it, and name
		// neither cause nor cure.
		return fmt.Errorf("load packages: %s", hint)
	}
	if hint := newerCommand(errs, goVersion(ctx, dir), runtime.Version()); hint != "" {
		return fmt.Errorf("load packages: %s", hint)
	}
	if hint := otherModule(dir, patterns); hint != "" {
		errs = slices.Insert(errs, 0, hint)
	}
	return fmt.Errorf("load packages: %s", strings.Join(errs, "; "))
}

// newerCommand returns, when errs has an import whose form is unknown and
// the go command (running, its GOVERSION) is of a newer Go language than
// built, the Go that built gomagi, how to get a gomagi that reads what it
// compiles, and "" otherwise. The go command writes the types of every
// package, the standard library among them, in the form of its own release,
// so the go line of the module does not tell.
func newerCommand(errs []string, running, built string) string {
	have, now := version.Lang(built), version.Lang(running)
	if have == "" || now == "" || version.Compare(now, have) <= 0 {
		return ""
	}
	// The importer of go/types says so of a form it does not know. An
	// import that fails for a reason of the code reads otherwise.
	if !slices.ContainsFunc(errs, func(e string) bool { return strings.Contains(e, "internal error in importing") }) {
		return ""
	}
	return fmt.Sprintf("the go command is %s, newer than %s that built this gomagi, which cannot read the packages it compiles: install gomagi with it, as in GOTOOLCHAIN=%s go install github.com/nao1215/gomagi/cmd/gomagi@latest", running, built, running)
}

// goVersion returns the GOVERSION of the go command that runs in dir, and
// "" when it does not say.
func goVersion(ctx context.Context, dir string) string {
	cmd := exec.CommandContext(ctx, "go", "env", "GOVERSION")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// otherModule returns, for the first pattern that names a directory in a
// module other than the one dir is in, which module that is and how to
// reach it, and "" when there is none. The go command cannot load such a
// package from dir unless go.work lists its module, and its own error names
// neither.
func otherModule(dir string, patterns []string) string {
	home := moduleRoot(dir)
	for _, p := range patterns {
		if !build.IsLocalImport(p) && !filepath.IsAbs(p) {
			continue
		}
		target := filepath.FromSlash(strings.TrimSuffix(strings.TrimSuffix(p, "..."), "/"))
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		root := moduleRoot(target)
		if root == "" || root == home {
			continue
		}
		rel, err := filepath.Rel(dir, root)
		if err != nil {
			rel = root
		}
		rel = filepath.ToSlash(rel)
		return fmt.Sprintf("%s is in the module in %s, not in the module gomagi runs in: run gomagi in %s, or add that module to go.work", p, rel, rel)
	}
	return ""
}

// moduleRoot returns the nearest directory at or above dir that holds a
// go.mod, and "" when there is none.
func moduleRoot(dir string) string {
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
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
	sites := keep.apply(mutant.Find(p.Fset, p.Syntax, p.TypesInfo, p.Types, mutant.Wanted{Optional: keep.Optional, Critical: keep.Critical, CriticalKinds: keep.CriticalKinds, Disabled: keep.Disabled}), newSpans(p.Fset, p.Syntax))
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

// apply returns the sites and mutants f keeps. within gives the lines of
// a site beside the one its operator is on.
func (f Filter) apply(sites []mutant.Site, within spans) []mutant.Site {
	if f.Lines != nil {
		sites = slices.DeleteFunc(sites, func(s mutant.Site) bool {
			if f.Lines(s.File, s.Line) {
				return false
			}
			return !slices.ContainsFunc(within.lines(&s), func(line int) bool { return f.Lines(s.File, line) })
		})
	}
	if f.Kinds != nil {
		for i := range sites {
			sites[i].Mutants = slices.DeleteFunc(sites[i].Mutants, func(m mutant.Mutant) bool { return !f.Kinds(m.Kind) })
		}
		sites = slices.DeleteFunc(sites, func(s mutant.Site) bool { return len(s.Mutants) == 0 })
	}
	return sites
}

// spans holds, by file name, the files of a package and the blocks of
// each: the line a block opens on, and the first and the last line it
// holds after that one. A block is what braces hold, or a case of a switch
// or a select.
type spans map[string]*span

// span is one file of spans.
type span struct {
	file   *token.File
	blocks [][3]int
}

// newSpans returns the spans of files.
func newSpans(fset *token.FileSet, files []*ast.File) spans {
	all := spans{}
	for _, f := range files {
		file := fset.File(f.Pos())
		if file == nil {
			continue
		}
		sp := &span{file: file}
		ast.Inspect(f, func(n ast.Node) bool {
			var open token.Pos
			last := 0
			switch n := n.(type) {
			case *ast.BlockStmt:
				if n.Lbrace.IsValid() && n.Rbrace.IsValid() {
					open, last = n.Lbrace, file.Line(n.Rbrace)-1
				}
			case *ast.CaseClause:
				open, last = n.Colon, file.Line(n.End())
			case *ast.CommClause:
				open, last = n.Colon, file.Line(n.End())
			}
			if open.IsValid() && file.Line(open) < last {
				sp.blocks = append(sp.blocks, [3]int{file.Line(open), file.Line(open) + 1, last})
			}
			return true
		})
		all[file.Name()] = sp
	}
	return all
}

// lines returns the lines of s other than the one its operator is on: the
// lines its expression or its statements go over, less those a block that
// opens within them holds, a function literal's body included. Those belong to the statements of the block, which have sites
// of their own. A site on one line has none.
func (sp spans) lines(s *mutant.Site) []int {
	f := sp[s.File]
	if f == nil || s.Start < 0 || s.End > f.file.Size() || s.Start >= s.End {
		return nil
	}
	first, last := f.file.Line(f.file.Pos(s.Start)), f.file.Line(f.file.Pos(s.End-1))
	if first == last {
		return nil
	}
	var lines []int
	for line := first; line <= last; line++ {
		inBlock := slices.ContainsFunc(f.blocks, func(b [3]int) bool {
			return first <= b[0] && b[2] <= last && b[1] <= line && line <= b[2]
		})
		if line != s.Line && !inBlock {
			lines = append(lines, line)
		}
	}
	return lines
}
