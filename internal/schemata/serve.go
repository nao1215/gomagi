package schemata

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
)

// EnvServe is the variable that, when it holds a token, keeps a test
// binary running: it reads one request per line from descriptor 3, runs the
// test the request names with the request's environment, and ends the
// output of the run with a line of the token, the exit code of the run and
// how often the active mutant ran; gotool.Worker drives it. A process
// started for each run of a few milliseconds spends most of it starting and
// initializing the package.
const EnvServe = "GOMAGI_SERVE"

// EnvFlush starts the name of the variable a serving process looks up
// after each run that logs. The name is longer than the buffer of the log,
// which the testing package writes out itself only after the first run of
// a process, so the lookup pushes what the run logged into its file.
const EnvFlush = "GOMAGI_FLUSH_"

// ServeFile returns a test file of the package of src, a source file of the
// rewritten package, whose TestMain runs the tests as usual unless EnvServe
// is set, and then serves requests. It needs the runtime WithRuntime adds.
// With ownMain the file leaves TestMain out, for a package whose tests
// declare one that ServeMain rewrote.
func ServeFile(src []byte, ownMain bool) ([]byte, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "", src, parser.PackageClauseOnly)
	if err != nil {
		return nil, fmt.Errorf("find the package clause: %w", err)
	}
	out := fmt.Appendf(nil, serveCore, file.Name.Name, EnvServe, EnvActive, EnvHitLimit, EnvLoopLimit, EnvFlush)
	if ownMain {
		out = fmt.Appendf(out, serveValue, EnvServe)
	} else {
		out = append(out, serveMain...)
	}
	return out, nil
}

// ServeMain returns test, a test file of the package itself, with its
// TestMain rewritten to serve: each m.Run() becomes the serving loop of
// ServeFile, which runs m.Run() once as usual unless EnvServe is set, and
// m handed to a function, as goleak.VerifyTestMain(m) takes it, becomes a
// value whose Run method serves and then ends the process. The setup and
// teardown around m.Run() run once, as without serving. It reports false
// when test declares no TestMain, belongs to the external test package, or
// uses m otherwise. A function that wants *testing.M itself rejects the
// value, and the build fails in this file.
func ServeMain(test []byte) ([]byte, bool, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", test, parser.SkipObjectResolution)
	if err != nil {
		return nil, false, err
	}
	fn := testMainOf(file)
	if fn == nil || strings.HasSuffix(file.Name.Name, "_test") || len(fn.Type.Params.List) != 1 || len(fn.Type.Params.List[0].Names) != 1 {
		return nil, false, nil
	}
	m := fn.Type.Params.List[0].Names[0].Name
	uses, ok := servingUses(fn.Body, m)
	if !ok || len(uses) == 0 || exitsWithoutResult(fn.Body, m) {
		return nil, false, nil
	}
	out := slices.Clone(test)
	for _, use := range slices.Backward(uses) {
		start, end := fset.Position(use.Pos()).Offset, fset.Position(use.End()).Offset
		with := "_gomagiServing(" + m + ")"
		if _, run := use.(*ast.CallExpr); run {
			with = "_gomagiServeRun(" + m + ")"
		}
		out = slices.Replace(out, start, end, []byte(with)...)
	}
	return out, true, nil
}

// testMainOf returns the TestMain file declares, or nil.
func testMainOf(file *ast.File) *ast.FuncDecl {
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Recv == nil && f.Name.Name == "TestMain" && f.Body != nil {
			return f
		}
	}
	return nil
}

// servingUses returns, in order, the calls m.Run() in body and m where a
// call takes it as an argument, and whether body names m nowhere else.
func servingUses(body *ast.BlockStmt, m string) ([]ast.Node, bool) {
	var uses []ast.Node
	ok := true
	ast.Inspect(body, func(n ast.Node) bool {
		call, isCall := n.(*ast.CallExpr)
		if isCall && isRunOf(call, m) {
			uses = append(uses, call)
			return false
		}
		if isCall {
			for _, arg := range call.Args {
				if id, isIdent := arg.(*ast.Ident); isIdent && id.Name == m {
					uses = append(uses, id)
				}
			}
		}
		if id, isIdent := n.(*ast.Ident); isIdent && id.Name == m && !slices.Contains(uses, ast.Node(id)) {
			ok = false
		}
		return ok
	})
	slices.SortFunc(uses, func(a, b ast.Node) int { return int(a.Pos() - b.Pos()) })
	return uses, ok
}

// exitsWithoutResult reports whether body drops the result of m.Run() and
// calls os.Exit after it. The process then ends with a code the tests did
// not decide, as with m.Run() and then os.Exit(0), where a failing test
// leaves go test passing. A serving run takes the result of m.Run() itself
// and would count that failure, so such a TestMain is not served. Without
// the os.Exit the testing package ends the process with the result.
func exitsWithoutResult(body *ast.BlockStmt, m string) bool {
	dropped := token.NoPos
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch {
		case !dropped.IsValid():
			if s, ok := n.(ast.Stmt); ok && dropsRun(s, m) {
				dropped = n.Pos()
			}
		case n != nil && n.Pos() > dropped:
			call, ok := n.(*ast.CallExpr)
			found = ok && isExit(call)
		}
		return !found
	})
	return found
}

// dropsRun reports whether s is m.Run() or _ = m.Run(), which use the
// result for nothing.
func dropsRun(s ast.Stmt, m string) bool {
	var e ast.Expr
	switch s := s.(type) {
	case *ast.ExprStmt:
		e = s.X
	case *ast.AssignStmt:
		if len(s.Lhs) == 1 && len(s.Rhs) == 1 && blankName(s.Lhs[0]) {
			e = s.Rhs[0]
		}
	}
	call, ok := e.(*ast.CallExpr)
	return ok && isRunOf(call, m)
}

// blankName reports whether e is the blank identifier.
func blankName(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "_"
}

// isExit reports whether call is os.Exit(...), as the source spells it.
func isExit(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Exit" {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == "os"
}

// isRunOf reports whether call is m.Run().
func isRunOf(call *ast.CallExpr, m string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) != 0 || sel.Sel.Name != "Run" {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == m
}

// serveCore is the serving test file. Each run selects its one test with
// -test.run rather than -test.failfast, which stops every later run once a
// test failed: the testing package never resets its count of failures.
const serveCore = `package %[1]s

import (
	_gomagiBufio "bufio"
	_gomagiJSON "encoding/json"
	_gomagiFlag "flag"
	_gomagiFmt "fmt"
	_gomagiServeOS "os"
	_gomagiRegexp "regexp"
	_gomagiStrings "strings"
	_gomagiTesting "testing"
)

func _gomagiServeRun(m *_gomagiTesting.M) int {
	token := _gomagiServeOS.Getenv(%[2]q)
	if token == "" {
		return m.Run()
	}
	// A test that starts its own binary again runs its tests as usual.
	_ = _gomagiServeOS.Unsetenv(%[2]q)
	_gomagiFlag.Parse()
	// The requests come on descriptor 3, and the end of each run goes to
	// the standard output as it was before any test ran: a test may read
	// its standard input or replace os.Stdout.
	in := _gomagiBufio.NewReader(_gomagiServeOS.NewFile(3, "gomagi-requests"))
	out := _gomagiServeOS.Stdout
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return 0
		}
		var req struct {
			Test  string
			Set   []string
			Unset []string
			Log   string
		}
		if err := _gomagiJSON.Unmarshal(line, &req); err != nil {
			_gomagiFmt.Fprintln(_gomagiServeOS.Stderr, "gomagi: bad request:", err)
			_gomagiServeOS.Exit(2)
		}
		for _, k := range req.Unset {
			_ = _gomagiServeOS.Unsetenv(k)
		}
		for _, kv := range req.Set {
			k, v, _ := _gomagiStrings.Cut(kv, "=")
			_ = _gomagiServeOS.Setenv(k, v)
		}
		_gomagiActive = int(_gomagiEnv(%[3]q))
		_gomagiLimit = _gomagiNoLimit(_gomagiEnv(%[4]q))
		_gomagiHits.Store(0)
		_gomagiLoopLimit = _gomagiNoLimit(_gomagiEnv(%[5]q))
		_gomagiLoops.Store(0)
		_ = _gomagiFlag.Set("test.run", "^"+_gomagiRegexp.QuoteMeta(req.Test)+"$")
		// Each run that logs has a log of its own, which gomagi creates:
		// m.Run() creates only the first and appends to the others. Set
		// here, the flag is not among the arguments a test passes to a
		// process it starts from its own binary.
		if req.Log != "" {
			_ = _gomagiFlag.Set("test.testlogfile", req.Log)
		}
		code := m.Run()
		if req.Log != "" {
			_ = _gomagiServeOS.Getenv(%[6]q + _gomagiStrings.Repeat("x", 8192))
		}
		_gomagiFmt.Fprintf(out, "\n%%s %%d %%d\n", token, code, _gomagiHits.Load())
	}
}
`

// serveValue declares _gomagiServing, whose value serves the runs when a
// function that took it in place of m calls its Run method. Once the
// requests end it ends the process, leaving out what the function does
// after m.Run(), such as looking for leaked goroutines.
const serveValue = `
type _gomagiServingM struct{ m *_gomagiTesting.M }

func (s _gomagiServingM) Run() int {
	serving := _gomagiServeOS.Getenv(%[1]q) != ""
	code := _gomagiServeRun(s.m)
	if serving {
		_gomagiServeOS.Exit(code)
	}
	return code
}

func _gomagiServing(m *_gomagiTesting.M) _gomagiServingM { return _gomagiServingM{m} }
`

// serveMain is the TestMain of a package without one of its own.
const serveMain = `
func TestMain(m *_gomagiTesting.M) {
	_gomagiServeOS.Exit(_gomagiServeRun(m))
}
`
