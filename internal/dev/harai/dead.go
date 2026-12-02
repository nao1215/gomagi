package harai

import (
	"fmt"
	"strings"

	"golang.org/x/tools/go/callgraph/rta"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// deadCode reports the functions and methods of the module at root that no
// main package reaches, computed with rapid type analysis from every main
// and init function. Tests are not roots: a function only tests call is dead.
func deadCode(root string) ([]Finding, error) {
	prog, pkgs, err := buildModule(root)
	if err != nil {
		return nil, err
	}
	var roots []*ssa.Function
	for _, main := range ssautil.MainPackages(pkgs) {
		roots = append(roots, main.Func("init"), main.Func("main"))
	}
	if len(roots) == 0 {
		return nil, fmt.Errorf("no main package under %s", root)
	}
	reachable := map[*ssa.Function]bool{}
	for fn := range rta.Analyze(roots, false).Reachable {
		// A generic function is reached through its instantiations, which
		// RTA marks in its place.
		reachable[fn] = true
		if o := fn.Origin(); o != nil {
			reachable[o] = true
		}
	}
	own := map[*ssa.Package]bool{}
	for _, p := range pkgs {
		if p != nil {
			own[p] = true
		}
	}
	var out []Finding
	for fn := range ssautil.AllFunctions(prog) {
		if reachable[fn] || !declared(fn, own) {
			continue
		}
		pos := prog.Fset.Position(fn.Pos())
		if !pos.IsValid() || strings.HasSuffix(pos.Filename, "_test.go") {
			continue
		}
		out = append(out, Finding{Check: Dead, File: relative(root, pos.Filename), Line: pos.Line, Message: "no command reaches " + fn.RelString(fn.Pkg.Pkg) + "; remove it"})
	}
	return out, nil
}

// buildModule loads every package of the module at root, with tests left
// out, and builds its SSA form.
func buildModule(root string) (*ssa.Program, []*ssa.Package, error) {
	cfg := &packages.Config{Mode: packages.LoadAllSyntax, Dir: root}
	initial, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, nil, fmt.Errorf("load module: %w", err)
	}
	if n := packages.PrintErrors(initial); n > 0 {
		return nil, nil, fmt.Errorf("load module: %d package errors", n)
	}
	prog, pkgs := ssautil.AllPackages(initial, ssa.InstantiateGenerics)
	prog.Build()
	return prog, pkgs, nil
}

// declared reports whether fn is a function written in one of the module's
// own packages: not a compiler wrapper, an instantiation of a generic
// function, or a closure, whose reachability follows their origin.
func declared(fn *ssa.Function, own map[*ssa.Package]bool) bool {
	return fn.Synthetic == "" && fn.Origin() == nil && fn.Pkg != nil && own[fn.Pkg] && fn.Parent() == nil
}
