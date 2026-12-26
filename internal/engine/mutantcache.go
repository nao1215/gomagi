package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go/ast"
	"go/parser"
	goscanner "go/scanner"
	"go/token"
	"go/types"
	"hash"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/nao1215/gomagi/internal/coverage"
	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/mutant"
)

// A mutant whose package changed keeps its outcome when nothing it depends
// on changed: what every mutant of the package depends on (see
// mutantCommon), the text of its function and its place there, and the code
// each test that runs it executed without a mutant. The tests' coverage
// says which code that is, so an edit to one function runs again only the
// mutants whose tests reach it. A mutant that turns its tests into code they
// never ran without it, and that changed since, can keep an outcome it would
// no longer have.

// mutantEntry is the stored outcome of one mutant and the tests it rests
// on, by name with the hash of the code each ran alone. A kill that the
// failing tests repeated alone rests on them only; any other outcome rests
// on every test that ran for the mutant, any of which could decide it
// differently once its code changed.
type mutantEntry struct {
	Status      Status
	KilledBy    []string          `json:",omitempty"`
	SuiteOnly   bool              `json:",omitempty"`
	OutOfMemory bool              `json:",omitempty"`
	Alone       bool              `json:",omitempty"`
	Tests       map[string]string `json:",omitempty"`
}

// mutantFile is what a package keeps between runs: what all its mutants
// depend on, what its tests read, and each mutant's outcome by its key.
type mutantFile struct {
	Common     string
	Decls      map[string]string
	Inputs     testInputs
	InputsHash string
	Mutants    map[string]mutantEntry
}

// mutantCacheName returns the name, without .json, of the file of the cache
// directory that holds the outcomes of the mutants of the package
// importPath for the gomagi self.
func mutantCacheName(self, importPath string) string {
	sum := sha256.Sum256([]byte(self + "\n" + importPath))
	return "mutants-" + hex.EncodeToString(sum[:])
}

// mutantCommon hashes what every mutant of u depends on: gomagi, the
// options and the go command's settings as the package's cache key has
// them, go.mod and go.sum, and every file a build of the package's tests
// reads from the module but the package's own Go files, whose declarations
// outside the functions it keeps in u.decls instead. What the tests read
// while they run, the inputs check.
func (r *runner) mutantCommon(ctx context.Context, u *unit) (string, error) {
	p := u.pkg
	h := sha256.New()
	u.decls = map[string]string{}
	// The text of each test function joins the digest of that test, so an
	// edit to one test runs again only the mutants that rest on it.
	tests := map[string][]byte{}
	for _, name := range u.tests {
		if name != "TestMain" {
			tests[name] = nil
		}
	}
	defer foldTests(u, tests)
	if err := r.keyBase(ctx, h, p.ModuleDir); err != nil {
		return "", err
	}
	_, files, err := gotool.LocalDeps(ctx, gotool.BuildOptions{ModuleDir: p.ModuleDir, ImportPath: p.ImportPath, Tags: r.opts.Tags})
	if err != nil {
		return "", err
	}
	for _, file := range files {
		if err := hashBuildFile(u, h, file, tests); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// foldTests adds to the digest of each test of u the hash of its function
// that tests holds.
func foldTests(u *unit, tests map[string][]byte) {
	for i, name := range u.tests {
		if sum := tests[name]; sum != nil && i < len(u.digests) && u.digests[i] != "" {
			both := sha256.Sum256(append([]byte(u.digests[i]+"\n"), sum...))
			u.digests[i] = hex.EncodeToString(both[:])
		}
	}
}

// hashBuildFile takes file, which a build of u's tests reads, into what
// u's mutants depend on: the declarations of a Go file of the package into
// u.decls, the content of any other into h.
func hashBuildFile(u *unit, h hash.Hash, file string, tests map[string][]byte) error {
	own := filepath.Dir(file) == u.pkg.Dir
	if src, ok := u.pkg.Sources[file]; ok && own {
		return declsOf(u.decls, "src "+filepath.Base(file), src, nil)
	}
	b, err := os.ReadFile(file) // #nosec G304 -- a file a build of the module reads
	if err != nil {
		return err
	}
	if own && strings.HasSuffix(file, "_test.go") {
		return declsOf(u.decls, "test "+filepath.Base(file), b, tests)
	}
	keyLine(h, "file %s %d\n", filepath.ToSlash(relTo(u.pkg.ModuleDir, file)), len(b))
	h.Write(b)
	return nil
}

// declsOf adds to decls, by a name under prefix, the kind and a hash of
// each declaration of src outside the functions that coverage counts: the
// imports, constants, variables, types, and in a test file the functions
// other than the tests that tests names, whose text it keeps there instead.
// Comments and spacing do not count, but for //go: directives, and a file
// that uses cgo counts whole. Which of these may come or go between runs
// without running every mutant again, and which may not, is up to
// declChanged.
func declsOf(decls map[string]string, prefix string, src []byte, tests map[string][]byte) error {
	d := declScan{decls: decls, prefix: prefix, src: src, tests: tests, fset: token.NewFileSet()}
	file, err := parser.ParseFile(d.fset, "", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	for _, imp := range file.Imports {
		d.importSpec(imp)
	}
	for i, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if tests != nil {
				// What a function of the package does, coverage tells.
				d.testFileFunc(i, decl)
			}
		case *ast.GenDecl:
			if decl.Tok != token.IMPORT {
				d.genDecl(i, decl)
			}
		}
	}
	// Go initializes variables in the order of their declarations where
	// their references leave it a choice, so the order counts too.
	if len(d.vars) > 0 {
		sum := sha256.Sum256([]byte(strings.Join(d.vars, "\n")))
		d.decls[d.prefix+" var order"] = "fixed " + hex.EncodeToString(sum[:])
	}
	return nil
}

// declScan is what declsOf works on for one file.
type declScan struct {
	decls  map[string]string
	prefix string
	src    []byte
	tests  map[string][]byte
	fset   *token.FileSet
	// vars holds the names of the file's variables in their order.
	vars []string
}

// text returns the source between from and to.
func (d *declScan) text(from, to token.Pos) []byte {
	return d.src[d.fset.Position(from).Offset:d.fset.Position(to).Offset]
}

// add keeps the declaration name of kind between from and to, with the
// //go: directives of its doc comment.
func (d *declScan) add(kind, name string, from, to token.Pos, doc *ast.CommentGroup) {
	h := sha256.New()
	if doc != nil {
		for _, c := range doc.List {
			if strings.HasPrefix(c.Text, "//go:") {
				keyLine(h, "%s\n", c.Text)
			}
		}
	}
	tokensOf(h, d.text(from, to))
	d.decls[d.prefix+" "+name] = kind + " " + hex.EncodeToString(h.Sum(nil))
}

// importSpec keeps an import; one of C keeps the whole file.
func (d *declScan) importSpec(imp *ast.ImportSpec) {
	if imp.Path.Value == `"C"` {
		sum := sha256.Sum256(d.src)
		d.decls[d.prefix+" cgo"] = "fixed " + hex.EncodeToString(sum[:])
	}
	if imp.Name != nil && (imp.Name.Name == "_" || imp.Name.Name == ".") {
		d.add("fixed", "import "+imp.Path.Value, imp.Pos(), imp.End(), nil)
		return
	}
	// By the name the file's code says, so that another path under the
	// same name is a changed import, and no new one.
	d.add("import", "import "+importName(imp), imp.Path.Pos(), imp.Path.End(), nil)
}

// importName returns the name the code of a file uses for imp: the one the
// import gives it, or the last element of its path that is no major
// version, which is the package's name by convention.
func importName(imp *ast.ImportSpec) string {
	if imp.Name != nil {
		return imp.Name.Name
	}
	path, err := strconv.Unquote(imp.Path.Value)
	if err != nil {
		return imp.Path.Value
	}
	elems := strings.Split(path, "/")
	last := elems[len(elems)-1]
	if len(elems) > 1 && len(last) > 1 && last[0] == 'v' && strings.Trim(last[1:], "0123456789") == "" {
		last = elems[len(elems)-2]
	}
	return last
}

// testFileFunc keeps the function f, the i-th declaration of a test file:
// a test's into tests, any other into decls.
func (d *declScan) testFileFunc(i int, f *ast.FuncDecl) {
	name := f.Name.Name
	if f.Recv != nil && len(f.Recv.List) > 0 {
		name = types.ExprString(f.Recv.List[0].Type) + "." + name
	}
	if earlier, ok := d.tests[name]; ok && f.Recv == nil {
		h := sha256.New()
		// A package and its external test package may each hold a test of
		// this name, and both run.
		h.Write(earlier)
		tokensOf(h, d.text(f.Pos(), f.End()))
		if strings.HasPrefix(name, "Example") {
			// The comment that ends an example says what it must print.
			h.Write(d.text(f.Pos(), f.End()))
		}
		d.tests[name] = h.Sum(nil)
		return
	}
	kind := "func"
	if name == "init" || name == "TestMain" {
		kind = "fixed"
		name += " " + strconv.Itoa(i)
	}
	d.add(kind, "func "+name, f.Pos(), f.End(), f.Doc)
}

// genDecl keeps each spec of g, the i-th declaration of the file.
func (d *declScan) genDecl(i int, g *ast.GenDecl) {
	for j, spec := range g.Specs {
		kind, name := g.Tok.String(), ""
		switch sp := spec.(type) {
		case *ast.TypeSpec:
			name = sp.Name.Name
		case *ast.ValueSpec:
			for _, n := range sp.Names {
				name += n.Name + ","
			}
		}
		if strings.Trim(name, "_,") == "" {
			name = strconv.Itoa(i) + "." + strconv.Itoa(j)
		}
		if kind == "const" && len(g.Specs) > 1 {
			// Inherited expressions and iota depend on the order within the group.
			d.add("fixed", "const group "+name, g.Pos(), g.End(), g.Doc)
			return
		}
		if kind == "var" {
			d.vars = append(d.vars, name)
			kind = "fixed"
		}
		doc := g.Doc
		if len(g.Specs) > 1 {
			// Inside a group each variable has its own directives.
			doc = nil
			if vs, ok := spec.(*ast.ValueSpec); ok {
				doc = vs.Doc
			}
		}
		d.add(kind, g.Tok.String()+" "+name, spec.Pos(), spec.End(), doc)
	}
}

// tokensOf writes the Go tokens of src to h, without comments or spacing.
func tokensOf(h hash.Hash, src []byte) {
	var sc goscanner.Scanner
	fset := token.NewFileSet()
	sc.Init(fset.AddFile("", -1, len(src)), src, nil, 0)
	for {
		_, tok, lit := sc.Scan()
		if tok == token.EOF {
			return
		}
		if tok == token.SEMICOLON && lit == "\n" {
			lit = ";"
		}
		keyLine(h, "%s %s\n", tok, lit)
	}
}

// declChanged returns, by file and name, the first declaration that keeps
// the outcomes stored with the declarations was from standing now, or ""
// when there is none. Declarations may come and go when they are imports by
// name, constants outside a group, types and functions of test files, which
// no code that stayed the same can use. A variable, an init function, a
// TestMain, a blank or dot import or a file that uses cgo that came, went
// or changed, or any declaration that changed, runs every mutant again.
func declChanged(was, now map[string]string) string {
	movable := func(v string) bool {
		kind, _, _ := strings.Cut(v, " ")
		return kind == "import" || kind == "const" || kind == "type" || kind == "func"
	}
	// came holds the declarations that are new, by their names without
	// the file: one that went from a file and came changed in another is
	// no new declaration.
	came := map[string]string{}
	var changed []string
	for k, v := range now {
		if _, ok := was[k]; ok {
			continue
		}
		if !movable(v) {
			changed = append(changed, k)
		}
		came[anyFile(k)] = v
	}
	for k, v := range was {
		w, ok := now[k]
		if moved, other := came[anyFile(k)]; !ok && other {
			w, ok = moved, true
		}
		if ok && w != v || !ok && !movable(v) {
			changed = append(changed, k)
		}
	}
	if len(changed) == 0 {
		return ""
	}
	// The name is "src file decl" or "test file decl".
	_, name, _ := strings.Cut(slices.Min(changed), " ")
	file, decl, _ := strings.Cut(name, " ")
	return file + ": " + strings.TrimSuffix(decl, ",")
}

// anyFile returns the name k of a declaration, "src file decl" or "test
// file decl", without its file.
func anyFile(k string) string {
	side, name, _ := strings.Cut(k, " ")
	_, decl, _ := strings.Cut(name, " ")
	return side + " " + decl
}

// blockDigest hashes the text of every block of u's sources that lines ran.
func blockDigest(u *unit, lines coverage.Executed) string {
	h := sha256.New()
	files := make([]string, 0, len(u.pkg.Sources))
	for file := range u.pkg.Sources {
		files = append(files, file)
	}
	slices.Sort(files)
	for _, file := range files {
		src, starts := u.pkg.Sources[file], u.lines[file]
		keyLine(h, "file %s\n", filepath.Base(file))
		heads := u.headsOf(file)
		ran := make([]bool, len(heads))
		lines.Ran(file, func(start, end coverage.Pos) {
			from, to := offsetOf(starts, start), offsetOf(starts, end)
			if from < 0 || to < from || to > len(src) {
				keyLine(h, "block %d.%d,%d.%d\n", start.Line, start.Column, end.Line, end.Column)
				return
			}
			keyLine(h, "block %d\n", to-from)
			h.Write(src[from:to])
			for i, head := range heads {
				ran[i] = ran[i] || head.from <= from && from < head.to
			}
		})
		for i, head := range heads {
			if ran[i] {
				keyLine(h, "head %d\n", len(head.text))
				h.Write(head.text)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// funcHead is what coverage counts in no block of the function between
// from and to: its receiver, parameters and results, and the labels of its
// cases, which a block starts after.
type funcHead struct {
	from, to int
	text     []byte
}

// headsOf returns the heads of the functions of file, a source of u, which
// it parses on the first call.
func (u *unit) headsOf(file string) []funcHead {
	u.headsMu.Lock()
	defer u.headsMu.Unlock()
	if heads, ok := u.heads[file]; ok {
		return heads
	}
	if u.heads == nil {
		u.heads = map[string][]funcHead{}
	}
	u.heads[file] = funcHeads(u.pkg.Sources[file])
	return u.heads[file]
}

// funcHeads returns the heads of the functions src declares, and none for
// a source that does not parse.
func funcHeads(src []byte) []funcHead {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	at := func(p token.Pos) int { return fset.Position(p).Offset }
	var heads []funcHead
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		head := funcHead{from: at(fn.Pos()), to: at(fn.End())}
		head.text = append(head.text, src[head.from:at(fn.Body.Lbrace)]...)
		// stmts holds the statements around the node being visited, and a
		// nil for every other node, which Inspect leaves with a nil too.
		var stmts []ast.Stmt
		tailed := map[ast.Stmt]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if n == nil {
				stmts = stmts[:len(stmts)-1]
				return true
			}
			stmt, _ := n.(ast.Stmt) //nolint:errcheck // nil for a node that is no statement
			stmts = append(stmts, stmt)
			switch n := n.(type) {
			case *ast.CaseClause:
				head.text = append(append(head.text, '\n'), src[at(n.Case):at(n.Colon)]...)
			case *ast.CommClause:
				head.text = append(append(head.text, '\n'), src[at(n.Case):at(n.Colon)]...)
			case *ast.FuncLit:
				head.text = append(append(head.text, '\n'), src[at(n.Pos()):at(n.Body.Lbrace)]...)
				// The statement goes on after the literal, in no block.
				// The first literal of a statement is followed by the
				// others, so its tail holds theirs.
				if stmt := innermost(stmts); stmt != nil && !tailed[stmt] {
					tailed[stmt] = true
					head.text = append(append(head.text, '\n'), src[at(n.Body.Rbrace):at(stmt.End())]...)
				}
			}
			return true
		})
		heads = append(heads, head)
	}
	return heads
}

// innermost returns the last statement of stmts that is not nil, or nil.
func innermost(stmts []ast.Stmt) ast.Stmt {
	for _, stmt := range slices.Backward(stmts) {
		if stmt != nil {
			return stmt
		}
	}
	return nil
}

// offsetOf returns the byte offset of p, or -1 when no line of starts holds
// it.
func offsetOf(starts []int, p coverage.Pos) int {
	if p.Line < 1 || p.Line > len(starts) {
		return -1
	}
	return starts[p.Line-1] + p.Column - 1
}

// mutantKey returns the key of mutant m of site s: its file, the text of
// its function and its place there, and what it turns into; or "" when its
// outcome is not kept, for a site outside a function.
func (u *unit) mutantKey(common string, s int, m mutant.Mutant) string {
	site := &u.sites[s]
	src := u.pkg.Sources[site.File]
	if site.Func == [2]int{} || site.Func[1] > len(src) {
		return ""
	}
	h := sha256.New()
	keyLine(h, "common %s\n", common)
	keyLine(h, "file %s\nfunc %d\n", filepath.Base(site.File), site.Func[1]-site.Func[0])
	h.Write(src[site.Func[0]:site.Func[1]])
	// Only init and _ can be declared twice, so other keys stay as they
	// were.
	if n := bytes.Count(src[:site.Func[0]], src[site.Func[0]:site.Func[1]]); n > 0 {
		keyLine(h, "\nafter %d of the same text", n)
	}
	keyLine(h, "\nsite %d %d %d %d %d\n", site.Shape, site.Op, site.Start-site.Func[0], site.End-site.Func[0], site.OpOffset-site.Func[0])
	keyLine(h, "mutant %s %s %s\n", m.Kind, m.From, m.To)
	if m.Forced != "" {
		// Only a forcing mutant has it, so other keys stay as they were.
		keyLine(h, "forced %s\n", m.Forced)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// testsOf returns the tests a mutant of site s runs, the whole suite where
// its survivors run that, each with the hash of the code it ran alone; nil
// when some test did not run alone, so the code it reaches is not known.
func (u *unit) testsOf(s int) map[string]string {
	if slices.Contains(u.excluded, true) || len(u.digests) != len(u.tests) {
		return nil
	}
	tests := u.covering[s]
	if u.reach[s] || u.wholeSuite || len(u.starters) > 0 {
		tests = make([]int, len(u.tests))
		for i := range tests {
			tests[i] = i
		}
	}
	out := make(map[string]string, len(tests))
	for _, i := range tests {
		if u.digests[i] == "" {
			return nil
		}
		out[u.tests[i]] = u.digests[i]
	}
	return out
}

// digestOf returns the hash of the code test name ran alone, or "".
func (u *unit) digestOf(name string) string {
	if i := slices.Index(u.tests, name); i >= 0 && i < len(u.digests) {
		return u.digests[i]
	}
	return ""
}

// holds reports whether e still decides the mutant of site s: tests reach
// the site alone, every test it
// rests on ran the same code alone, and for any outcome but a kill by
// tests alone, the mutant runs exactly those tests. A kill by a test that
// is flaky now does not hold.
func (u *unit) holds(e mutantEntry, s int) bool {
	if len(e.Tests) == 0 || u.suiteOnlySite(s) {
		return false
	}
	// A kill by a flaky test counts only when it repeats, which the run
	// that stored it may not have asked of it.
	if e.Status == Killed && slices.ContainsFunc(e.KilledBy, u.isFlaky) {
		return false
	}
	if e.Alone {
		for name, digest := range e.Tests {
			if u.digestOf(name) != digest {
				return false
			}
		}
		return true
	}
	return maps.Equal(e.Tests, u.testsOf(s))
}

// reuseMutants takes, for the mutants of u whose stored outcome still
// holds, that outcome into u.reuse, and keeps every mutant's key for
// storing.
func (r *runner) reuseMutants(ctx context.Context, u *unit) {
	common, err := r.mutantCommon(ctx, u)
	if err != nil {
		r.note(u, "%s: running every mutant: %v", u.pkg.ImportPath, err)
		return
	}
	u.mutantCommon = common
	u.mutantKeys = map[int]string{}
	u.mutantSites = map[int]int{}
	u.reusedEntries = map[int]mutantEntry{}
	for s := range u.sites {
		for _, m := range u.sites[s].Mutants {
			if key := u.mutantKey(common, s, m); key != "" {
				u.mutantKeys[m.ID] = key
				u.mutantSites[m.ID] = s
			}
		}
	}
	stored, ok := r.loadMutants(u)
	if !ok {
		return
	}
	if u.reuse == nil {
		u.reuse = map[int]Mutant{}
	}
	reused := 0
	for s := range u.sites {
		site := &u.sites[s]
		for _, m := range site.Mutants {
			e, ok := stored.Mutants[u.mutantKeys[m.ID]]
			if !ok || u.reuse[m.ID].ID != 0 || m.NotViable || !u.holds(e, s) {
				continue
			}
			res := newResult(site, m, e.Status)
			res.KilledBy, res.SuiteOnly, res.OutOfMemory = e.KilledBy, e.SuiteOnly, e.OutOfMemory
			u.reuse[m.ID] = res
			u.reusedEntries[m.ID] = e
			reused++
		}
	}
	// What the reused mutants made the tests read stays in the inputs.
	u.inputs.merge(stored.Inputs)
	u.leftOut = leftOut(stored, u.mutantKeys, u.decls, r.opts.Shard.Count > 0 || r.opts.Include != nil)
	if reused > 0 {
		r.note(u, "%s: %d mutants from the cache by what they depend on", u.pkg.ImportPath, reused)
	}
}

// leftOut returns, for a run of a part of the mutants, the stored outcomes
// of the mutants that have none of keys, those of the run: the mutants of
// the other shards, or of the lines a diff leaves out. Such a run keeps
// them, as what they all depend on is as it was. A run of them all keeps
// none, which drops the outcomes of mutants that are gone, so the file does
// not grow with every edit. Nor does a run where a declaration came or
// went: a function left out may come back as it was beside a constant of
// another value, which declChanged lets come because no code that stayed
// uses it.
func leftOut(stored mutantFile, keys map[int]string, decls map[string]string, part bool) map[string]mutantEntry {
	if !part || !maps.Equal(stored.Decls, decls) {
		return nil
	}
	mine := map[string]bool{}
	for _, key := range keys {
		mine[key] = true
	}
	out := map[string]mutantEntry{}
	for key, e := range stored.Mutants {
		if !mine[key] {
			out[key] = e
		}
	}
	return out
}

// loadMutants reads the stored outcomes of u's mutants when what they all
// depend on and what the tests read are as they were then.
func (r *runner) loadMutants(u *unit) (mutantFile, bool) {
	b, err := os.ReadFile(filepath.Join(r.opts.CacheDir, mutantCacheName(r.self, u.pkg.ImportPath)+".json"))
	if err != nil {
		return mutantFile{}, false
	}
	var f mutantFile
	if err := json.Unmarshal(b, &f); err != nil || f.InputsHash == "" {
		return mutantFile{}, false
	}
	why := ""
	switch {
	case f.Common != u.mutantCommon:
		why = "go.mod, the flags, a file of the package other than its Go files or a package its tests build changed"
	case declChanged(f.Decls, u.decls) != "":
		why = declChanged(f.Decls, u.decls) + " changed, came or went"
	case f.Inputs.hash(u.pkg.ModuleDir) != f.InputsHash:
		why = "a file or variable the tests read changed"
	}
	if why != "" {
		r.note(u, "%s: running every mutant: %s", u.pkg.ImportPath, why)
		return mutantFile{}, false
	}
	return f, true
}

// storeMutants writes the outcome of every mutant of res that has a key,
// with those u.leftOut holds, replacing what the package stored before.
func (r *runner) storeMutants(u *unit, res Package) error {
	if u.mutantCommon == "" {
		return nil
	}
	f := mutantFile{Common: u.mutantCommon, Decls: u.decls, Inputs: u.inputs, InputsHash: u.inputs.hash(u.pkg.ModuleDir), Mutants: map[string]mutantEntry{}}
	maps.Copy(f.Mutants, u.leftOut)
	for _, m := range res.Mutants {
		if e, ok := u.entryOf(m, r.opts.Matrix); ok {
			f.Mutants[u.mutantKeys[m.ID]] = e
		}
	}
	return r.writeCache(mutantCacheName(r.self, u.pkg.ImportPath), f)
}

// suiteOnly reports whether only the suite reaches the site of mutant id.
// What a test ran alone says nothing of the code the suite ran on its way
// there, so a change in that code would go unseen.
func (u *unit) suiteOnly(id int) bool {
	s, ok := u.mutantSites[id]
	return ok && u.suiteOnlySite(s)
}

// entryOf returns what to store for the outcome of m, or false when it is
// not kept: a mutant without a key, one that runs again on the next run
// anyway, one not viable or not covered, one at a site only the suite
// reaches, or one some test of which did not run alone.
func (u *unit) entryOf(m Mutant, matrix bool) (mutantEntry, bool) {
	if u.mutantKeys[m.ID] == "" || slices.Contains(u.again, m.ID) || m.Status == NotViable || m.Status == NotCovered || u.suiteOnly(m.ID) {
		return mutantEntry{}, false
	}
	if e, ok := u.reusedEntries[m.ID]; ok {
		return e, true
	}
	e := mutantEntry{Status: m.Status, KilledBy: m.KilledBy, SuiteOnly: m.SuiteOnly, OutOfMemory: m.OutOfMemory}
	// The matrix needs every killing test, even when a single kill proves the verdict.
	if e.Alone = !matrix && m.Status == Killed && !m.SuiteOnly && !m.OutOfMemory && u.killedAlone(m.ID) && len(m.KilledBy) > 0; e.Alone {
		e.Tests = map[string]string{}
		for _, name := range m.KilledBy {
			e.Tests[name] = u.digestOf(name)
		}
	} else {
		e.Tests = u.testsOf(u.mutantSites[m.ID])
	}
	return e, len(e.Tests) > 0 && !slices.Contains(slices.Collect(maps.Values(e.Tests)), "")
}

// noteKilledAlone records that the kill of mutant stood by its failing
// tests run alone.
func (u *unit) noteKilledAlone(mutant int) {
	u.aloneMu.Lock()
	defer u.aloneMu.Unlock()
	if u.aloneKills == nil {
		u.aloneKills = map[int]bool{}
	}
	u.aloneKills[mutant] = true
}

// killedAlone reports whether the kill of mutant stood by its failing
// tests run alone.
func (u *unit) killedAlone(mutant int) bool {
	u.aloneMu.Lock()
	defer u.aloneMu.Unlock()
	return u.aloneKills[mutant]
}
