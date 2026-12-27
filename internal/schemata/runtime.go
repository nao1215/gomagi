package schemata

import (
	"bytes"
	"fmt"
	"go/ast"
	gobuild "go/build"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The environment variables the rewritten package reads at start-up.
const (
	// EnvActive selects the one running mutant by ID; empty or 0 runs
	// none.
	EnvActive = "GOMAGI_ACTIVE"
	// EnvHitLimit caps how often the active mutant may run before the process stops itself as an endless loop.
	EnvHitLimit = "GOMAGI_HIT_LIMIT"
	// EnvLoopLimit caps how many iterations the loops of the active
	// mutant's function may run, all together, before the process stops
	// itself as an endless loop.
	EnvLoopLimit = "GOMAGI_LOOP_LIMIT"
	// EnvMemoryLimit caps the memory the Go runtime may hold, in bytes,
	// before the process stops itself.
	EnvMemoryLimit = "GOMAGI_MEMORY_LIMIT"
	// EnvChildLog names a file every process that holds the rewritten
	// package adds its parent's process ID to as it starts. The test
	// process itself adds gomagi's; any other ID shows that a test started
	// a process that runs the package, such as its own binary again or a
	// command it built.
	EnvChildLog = "GOMAGI_CHILDLOG"
)

// Exit codes a rewritten test binary uses to stop itself. They are outside
// the codes go test uses (0, 1 and 2).
const (
	// ExitEndless means the active mutant ran more often than EnvHitLimit.
	ExitEndless = 97
	// ExitMemory means the process held more memory than EnvMemoryLimit.
	ExitMemory = 98
)

// WithRuntime returns src, a rewritten file of the package, with the
// helpers added: their imports on the line of the package clause, after a
// semicolon, the variables that select the mutant on the line where the
// imports of src end, and the other declarations after the last line. Every
// line of src keeps its number, and the package gains no file, which a tool
// that reads the files the go command lists, such as go/packages, could not
// find.
//
// Go initializes a package variable after those its initializer refers to
// and otherwise in declaration order; a call through an interface refers to
// nothing it can see. The switch is therefore set before the variables of
// src and of the files the go command compiles after it, and Host names the
// file that comes first of all where one can hold the helpers.
func WithRuntime(src []byte) ([]byte, error) {
	b, err := spliceImports(src, runtimeImports, fmt.Sprintf(runtimeSwitch, EnvActive, EnvHitLimit, EnvMemoryLimit, EnvLoopLimit))
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(b, runtimeCore, ExitEndless, ExitMemory)
	b.WriteString(operatorCore)
	fmt.Fprintf(b, noteCore, EnvChildLog)
	b.WriteString(passCore())
	for _, h := range binaryHelpers {
		fmt.Fprintf(b, "\nfunc %s[T %s](id int, x, y T) T {\n\tif _gomagiOn(id) {\n\t\treturn x %s y\n\t}\n\treturn x %s y\n}\n", h.name, h.constraint, h.mutant, h.original)
	}
	for _, h := range shiftHelpers {
		fmt.Fprintf(b, "\nfunc %s[T, U _gomagiInteger](id int, x T, y U) T {\n\tif _gomagiOn(id) {\n\t\treturn x %s y\n\t}\n\treturn x %s y\n}\n", h.name, h.mutant, h.original)
	}
	for _, h := range orderedHelpers {
		fmt.Fprintf(b, "\nfunc %s[T _gomagiCmp.Ordered](b, n int, x, y T) bool {\n\tswitch _gomagiPick(b, n) {\n\tcase 1:\n\t\treturn x %s y\n\tcase 2:\n\t\treturn x %s y\n\t}\n\treturn x %s y\n}\n", h.name, h.boundary, h.negation, h.original)
	}
	// %= has only the removal mutant: x %= y with % swapped for * would
	// be another operator's mutant.
	b.WriteString("\nfunc _gomagiRemAssign[T _gomagiInteger](rem int, p *T, y T) {\n\tif _gomagiOn(rem) {\n\t\t*p = y\n\t\treturn\n\t}\n\t*p %= y\n}\n")
	for _, h := range assignHelpers {
		params, set := "T "+h.constraint, "y"
		if h.shift {
			// A shift count may have another integer type than the value.
			params, set = "T, U _gomagiInteger", "T(y)"
		}
		operand := "T"
		if h.shift {
			operand = "U"
		}
		fmt.Fprintf(b, "\nfunc %s[%s](inv, rem int, p *T, y %s) {\n\tswitch _gomagiPick(inv, rem) {\n\tcase 1:\n\t\t*p %s y\n\tcase 2:\n\t\t*p = %s\n\tdefault:\n\t\t*p %s y\n\t}\n}\n", h.name, params, operand, h.mutant, set, h.original)
	}
	return []byte(b.String()), nil
}

// operatorCore computes each operator of a family by its number, in the
// order of mutant.ArithmeticOps, mutant.CompareOps and mutant.BitwiseOps,
// for the helpers of the runtime and of the recorder.
const operatorCore = `
func _gomagiArithOp[T _gomagiNumber](op int, x, y T) T {
	switch op {
	case 0:
		return x + y
	case 1:
		return x - y
	case 2:
		return x * y
	}
	return x / y
}

func _gomagiArithIntOp[T _gomagiInteger](op int, x, y T) T {
	if op == 4 {
		return x % y
	}
	return _gomagiArithOp(op, x, y)
}

func _gomagiCompareOp[T _gomagiCmp.Ordered](op int, x, y T) bool {
	switch op {
	case 0:
		return x < y
	case 1:
		return x <= y
	case 2:
		return x > y
	case 3:
		return x >= y
	case 4:
		return x == y
	}
	return x != y
}

func _gomagiBitsOp[T _gomagiInteger](op int, x, y T) T {
	switch op {
	case 0:
		return x & y
	case 1:
		return x | y
	case 2:
		return x ^ y
	}
	return x &^ y
}
`

// Host returns the path of the file of sources, the non-test Go files of a
// package by path, that WithRuntime is for, or "" when gomagi should keep
// the helpers in the first rewritten file. The go command compiles the
// files that do not import "C" in the order of their names, and Go then
// initializes the package's variables in that order where their references
// leave it a choice; the switch in the first of them is set before any of
// them can reach a mutant. That file is the host only when every build of
// the package holds it: one with no build constraint and no operating
// system or architecture in its name, so a test that builds the package
// for another system or with other tags still finds the helpers its
// rewritten files call. Otherwise a variable in a file before the first
// rewritten one can still initialize before the switch.
func Host(sources map[string][]byte) string {
	for _, path := range slices.Sorted(maps.Keys(sources)) {
		file, err := parser.ParseFile(token.NewFileSet(), path, sources[path], parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			return ""
		}
		if slices.ContainsFunc(file.Imports, func(s *ast.ImportSpec) bool { return s.Path.Value == `"C"` }) {
			continue
		}
		if constrained(file) {
			return ""
		}
		ctx := gobuild.Default
		// A file named for a system or an architecture matches no other.
		ctx.GOOS, ctx.GOARCH = "gomagi", "gomagi"
		ctx.OpenFile = func(path string) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(sources[path])), nil
		}
		if ok, err := ctx.MatchFile(filepath.Dir(path), filepath.Base(path)); err != nil || !ok {
			return ""
		}
		return path
	}
	return ""
}

// constrained reports whether file has a build constraint before its
// package clause.
func constrained(file *ast.File) bool {
	for _, g := range file.Comments {
		if g.Pos() > file.Package {
			return false
		}
		for _, c := range g.List {
			if constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text) {
				return true
			}
		}
	}
	return false
}

// spliceImports returns a builder that holds src with imports joined to
// the line of its package clause, first, a declaration joined to the line
// where the imports of src end, unless it is empty, and a line end at the
// end, ready for declarations.
func spliceImports(src []byte, imports []string, first string) (*strings.Builder, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ImportsOnly)
	if err != nil {
		return nil, fmt.Errorf("find the package clause: %w", err)
	}
	clause := fset.Position(file.Name.End()).Offset
	end := clause
	if n := len(file.Decls); n > 0 {
		end = fset.Position(file.Decls[n-1].End()).Offset
	}
	b := &strings.Builder{}
	b.Grow(len(src) + 8192)
	b.Write(src[:clause])
	b.WriteString("; import (" + strings.Join(imports, "; ") + ")")
	b.Write(src[clause:end])
	if first != "" {
		b.WriteString("; " + first)
	}
	b.Write(src[end:])
	if !bytes.HasSuffix(src, []byte("\n")) {
		b.WriteByte('\n')
	}
	return b, nil
}

// runtimeImports are the packages the helpers use, under names no Go
// source of the package is likely to declare.
var runtimeImports = []string{
	`_gomagiCmp "cmp"`,
	`_gomagiContext "context"`,
	`_gomagiOS "os"`,
	`_gomagiMetrics "runtime/metrics"`,
	`_gomagiStrconv "strconv"`,
	`_gomagiRuntime "runtime"`,
	`_gomagiAtomic "sync/atomic"`,
}

// noteCore is the note of a started process.
const noteCore = `
// A process that starts with the package adds its parent's process ID to
// the file the environment names, so gomagi can tell the tests that start
// processes running the package from those that do not.
func init() {
	if path := _gomagiPassedEnv(%[1]q); path != "" {
		_gomagiNoteStart(path)
	}
}

// _gomagiNoteStart appends the parent's process ID to path. It reports
// nothing: a lost line only makes gomagi run more tests, never fewer.
func _gomagiNoteStart(path string) {
	f, err := _gomagiOS.OpenFile(path, _gomagiOS.O_APPEND|_gomagiOS.O_CREATE|_gomagiOS.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(_gomagiStrconv.Itoa(_gomagiOS.Getppid()) + "\n")
	_ = f.Close()
}
`

// passed are the variables a test process writes for the processes it
// starts with an environment of their own.
var passed = []string{EnvActive, EnvHitLimit, EnvLoopLimit, EnvMemoryLimit, EnvChildLog, EnvRecord}

// passCore returns the helpers that hand gomagi's variables to a process a
// test starts without them, as with cmd.Env = []string{"HELPER=1"}. Such a
// process inherits nothing that names its mutant, so the test process
// writes the variables into a file named by its own process ID, and a
// process that finds EnvParent missing reads the file of its
// parent. Only the process gomagi started writes one, which gomagi
// removes; a serving process writes none, since its mutant changes with
// each request, and a mutant that lives there runs again in a process of
// its own.
func passCore() string {
	names := make([]string, len(passed))
	for i, name := range passed {
		names[i] = strconv.Quote(name)
	}
	return fmt.Sprintf(passSource, PassDir(), EnvParent, EnvServe, strings.Join(names, ", "))
}

// EnvParent holds gomagi's process ID in the environment of every test
// process gomagi starts, as gotool.EnvParent.
const EnvParent = "GOMAGI_PARENT"

// PassDir returns the directory of gotool.PassDir, which gotool makes.
// Its path goes into the rewritten package, so it is the same for every
// run: a path of one run would have the go command compile the package
// again each time.
//
// Without a cache directory of the user it returns nothing, and nothing is
// passed: a directory under the shared temporary one could be made by
// another user, who would then choose what the processes read.
func PassDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "gomagi", "passed")
}

// #nosec G101 -- the source of a helper, which holds no credential.
const passSource = `
// _gomagiPassedEnv returns the variable name of the environment, or of
// what the parent wrote.
func _gomagiPassedEnv(name string) string {
	if v := _gomagiOS.Getenv(name); v != "" {
		return v
	}
	return _gomagiPassed[name]
}

// _gomagiPass returns what the parent wrote for a process started without
// gomagi's environment, for _gomagiPassed, the first variable of the
// switch. The environment itself stays as the test made it, which a test
// that checks it may rely on.

func _gomagiPass() map[string]string {
	const dir = %[1]q
	if dir == "" {
		return nil
	}
	sep := string(_gomagiOS.PathSeparator)
	if parent := _gomagiOS.Getenv(%[2]q); parent != "" {
		if parent != _gomagiStrconv.Itoa(_gomagiOS.Getppid()) || _gomagiOS.Getenv(%[3]q) != "" {
			return nil
		}
		var b []byte
		for _, name := range [...]string{%[4]s} {
			if v := _gomagiOS.Getenv(name); v != "" {
				b = append(b, name+"="+_gomagiStrconv.Quote(v)+"\n"...)
			}
		}
		// The file appears whole or not at all: a process that read the
		// start of one would run the mutant without its limits.
		// It is made anew, which a link left under its name refuses.
		path := dir + sep + _gomagiStrconv.Itoa(_gomagiOS.Getpid())
		_ = _gomagiOS.Remove(path + ".tmp")
		f, err := _gomagiOS.OpenFile(path+".tmp", _gomagiOS.O_WRONLY|_gomagiOS.O_CREATE|_gomagiOS.O_EXCL, 0o600)
		if err != nil {
			return nil
		}
		_, err = f.Write(b)
		if f.Close() != nil || err != nil || _gomagiOS.Rename(path+".tmp", path) != nil {
			_ = _gomagiOS.Remove(path + ".tmp")
		}
		return nil
	}
	b, err := _gomagiOS.ReadFile(dir + sep + _gomagiStrconv.Itoa(_gomagiOS.Getppid()))
	if err != nil {
		return nil
	}
	vars := map[string]string{}
	for start, i := 0, 0; i < len(b); i++ {
		if b[i] != '\n' {
			continue
		}
		line := string(b[start:i])
		start = i + 1
		for j := 0; j < len(line); j++ {
			if line[j] == '=' {
				if v, err := _gomagiStrconv.Unquote(line[j+1:]); err == nil {
					vars[line[:j]] = v
				}
				break
			}
		}
	}
	return vars
}
`

// runtimeSwitch declares, on one line, every package variable the helpers
// read: the active mutant, the limits of its guards, the count of its runs
// and the count of the iterations of the loops of its function's switched
// copy. WithRuntime puts it before the variables of its file, so none of
// them, nor those of the files after it, waits for one of these and is
// initialized out of its order.
const runtimeSwitch = `var (_gomagiPassed = _gomagiPass(); _gomagiActive = int(_gomagiEnv(%[1]q)); _gomagiLimit = _gomagiNoLimit(_gomagiEnv(%[2]q)); _gomagiMemory = _gomagiEnv(%[3]q); _gomagiLoopLimit = _gomagiNoLimit(_gomagiEnv(%[4]q)); _gomagiHits _gomagiAtomic.Int64; _gomagiLoops _gomagiAtomic.Int64)`

// runtimeCore holds the guards and the helpers whose shape is unlike the
// generated families.
const runtimeCore = `

// _gomagiNoLimit returns n, or with n zero the greatest count, which the
// guard then never passes.
func _gomagiNoLimit(n int64) int64 {
	if n == 0 {
		return 1<<63 - 1
	}
	return n
}

func _gomagiEnv(name string) int64 {
	n, err := _gomagiStrconv.ParseInt(_gomagiPassedEnv(name), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// _gomagiOn reports whether mutant id is active, and counts the run. It
// calls nothing, so the compiler inlines it into every helper and the
// helpers into the package: a call per operator made byte scans many times
// slower with no mutant active. Past the run count it panics, which costs
// the inliner next to nothing, and the panic stops the process once it is
// printed.
func _gomagiOn(id int) bool {
	if id != _gomagiActive || id == 0 {
		return false
	}
	if _gomagiHits.Add(1) > _gomagiLimit {
		panic(_gomagiEndless{})
	}
	return true
}

// _gomagiIn reports whether the active mutant is one of lo to hi, the
// mutants of one function, whose switched copy then runs.
func _gomagiIn(lo, hi int) bool {
	return _gomagiActive >= lo && _gomagiActive <= hi
}

// _gomagiTick counts an iteration of a loop of a switched copy, which runs
// only while one of its function's mutants is active.
func _gomagiTick() { _gomagiTicks(1) }

// _gomagiTicks counts n iterations of the loops of a switched copy.
func _gomagiTicks(n int64) {
	if _gomagiLoops.Add(n) > _gomagiLoopLimit {
		panic(_gomagiEndless{loops: true})
	}
}

// _gomagiPick returns 1 when mutant a is active, 2 when b is, and 0
// otherwise, counting the run as _gomagiOn does. It lets a helper with two
// mutants check both within the inlining budget.
func _gomagiPick(a, b int) int {
	active := _gomagiActive
	if active == 0 || (active != a && active != b) {
		return 0
	}
	if _gomagiHits.Add(1) > _gomagiLimit {
		panic(_gomagiEndless{})
	}
	if active == a {
		return 1
	}
	return 2
}

// _gomagiEndless is the panic of a mutant past its run count. The Go
// runtime asks a panic that ends the process for its message after the
// deferred calls ran, and so does code that recovers it and prints it;
// either way the process ends then with the exit code of an endless loop.
type _gomagiEndless struct{ loops bool }

func (e _gomagiEndless) Error() string {
	if e.loops {
		_gomagiStop(%[1]d, "gomagi: the loops of the mutant's function ran more than "+_gomagiStrconv.FormatInt(_gomagiLoopLimit, 10)+" times; stopping it as an endless loop\n")
		return ""
	}
	_gomagiStop(%[1]d, "gomagi: the mutant ran more than "+_gomagiStrconv.FormatInt(_gomagiLimit, 10)+" times; stopping it as an endless loop\n")
	return ""
}

// The memory is checked after every garbage collection, which a growing
// heap cannot avoid, by an object whose finalizer arms the next one. Unlike
// a timer, which keeps Go from reporting a deadlock, or a goroutine of its
// own, which a test that looks for leaked goroutines would find, it leaves
// the process as it was.
func init() {
	if _gomagiActive != 0 && _gomagiMemory > 0 {
		_gomagiArm()
	}
}

type _gomagiCycle struct{ _ *int }

func _gomagiArm() {
	_gomagiRuntime.SetFinalizer(&_gomagiCycle{}, _gomagiAfterGC)
}

func _gomagiAfterGC(*_gomagiCycle) {
	if _gomagiHeld() > _gomagiMemory {
		_gomagiStop(%[2]d, "gomagi: the mutant holds more than "+_gomagiStrconv.FormatInt(_gomagiMemory, 10)+" bytes; stopping it\n")
	}
	_gomagiArm()
}

// _gomagiHeld returns the memory the Go runtime holds and has not returned
// to the operating system.
func _gomagiHeld() int64 {
	s := []_gomagiMetrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	_gomagiMetrics.Read(s)
	if s[0].Value.Kind() != _gomagiMetrics.KindUint64 || s[1].Value.Kind() != _gomagiMetrics.KindUint64 {
		return 0
	}
	return int64(s[0].Value.Uint64() - s[1].Value.Uint64())
}

func _gomagiStop(code int, msg string) {
	_, _ = _gomagiOS.Stderr.WriteString(msg)
	_gomagiOS.Exit(code)
}

type _gomagiInteger interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

type _gomagiUint = uint

// _gomagiBool and _gomagiInt are bool and int under names no parameter or
// variable of the rewritten code hides.
type (
	_gomagiBool = bool
	_gomagiInt  = int
)

type _gomagiNumber interface {
	_gomagiInteger | ~float32 | ~float64 | ~complex64 | ~complex128
}

func _gomagiInc[T _gomagiNumber](id int, p *T) {
	if _gomagiOn(id) {
		*p--
		return
	}
	*p++
}

func _gomagiDec[T _gomagiNumber](id int, p *T) {
	if _gomagiOn(id) {
		*p++
		return
	}
	*p--
}

func _gomagiNeg[T _gomagiNumber](id int, x T) T {
	if _gomagiOn(id) {
		return +x
	}
	return -x
}

// _gomagiLand is x && y(), or x || y() with id active: either returns x
// when x alone decides, which && does for false and || for true. One call
// of y keeps it within the inlining budget.
func _gomagiLand(id int, x bool, y func() bool) bool {
	if x == _gomagiOn(id) {
		return x
	}
	return y()
}

// _gomagiLor is x || y(), or x && y() with id active, in the same way.
func _gomagiLor(id int, x bool, y func() bool) bool {
	if x != _gomagiOn(id) {
		return x
	}
	return y()
}

// _gomagiForce is x, or true with t active and false with f active: x has
// run either way, as the condition it replaces did.
func _gomagiForce(t, f int, x bool) bool {
	switch _gomagiPick(t, f) {
	case 1:
		return true
	case 2:
		return false
	}
	return x
}

// _gomagiNegate is x, or !x with id active.
func _gomagiNegate(id int, x bool) bool {
	return x != _gomagiOn(id)
}

// _gomagiNum is the literal x, or more with up active, less with down and
// zero with zero.
func _gomagiNum[T _gomagiNumber](up, down, zero int, x, more, less T) T {
	switch _gomagiChoose(0, []int{0, up, down, zero}) {
	case 1:
		return more
	case 2:
		return less
	case 3:
		return 0
	}
	return x
}

// _gomagiStr is the literal x, or to with id active.
func _gomagiStr[T ~string](id int, x, to T) T {
	if _gomagiOn(id) {
		return to
	}
	return x
}

// _gomagiChoose is the number of the operator a family helper computes:
// that of the active mutant among ids, or orig, counting the run as
// _gomagiOn does.
func _gomagiChoose(orig int, ids []int) int {
	active := _gomagiActive
	if active == 0 {
		return orig
	}
	for op, id := range ids {
		if id == active {
			if _gomagiHits.Add(1) > _gomagiLimit {
				panic(_gomagiEndless{})
			}
			return op
		}
	}
	return orig
}

func _gomagiArith[T _gomagiNumber](orig int, ids [5]int, x, y T) T {
	return _gomagiArithOp(_gomagiChoose(orig, ids[:]), x, y)
}

func _gomagiArithInt[T _gomagiInteger](orig int, ids [5]int, x, y T) T {
	return _gomagiArithIntOp(_gomagiChoose(orig, ids[:]), x, y)
}

func _gomagiCompare[T _gomagiCmp.Ordered](orig int, ids [6]int, x, y T) bool {
	return _gomagiCompareOp(_gomagiChoose(orig, ids[:]), x, y)
}

func _gomagiBits[T _gomagiInteger](orig int, ids [4]int, x, y T) T {
	return _gomagiBitsOp(_gomagiChoose(orig, ids[:]), x, y)
}

func _gomagiArithAssign[T _gomagiNumber](orig int, ids [5]int, rem int, p *T, y T) {
	if _gomagiOn(rem) {
		*p = y
		return
	}
	*p = _gomagiArithOp(_gomagiChoose(orig, ids[:]), *p, y)
}

func _gomagiArithIntAssign[T _gomagiInteger](orig int, ids [5]int, rem int, p *T, y T) {
	if _gomagiOn(rem) {
		*p = y
		return
	}
	*p = _gomagiArithIntOp(_gomagiChoose(orig, ids[:]), *p, y)
}

func _gomagiBitsAssign[T _gomagiInteger](orig int, ids [4]int, rem int, p *T, y T) {
	if _gomagiOn(rem) {
		*p = y
		return
	}
	*p = _gomagiBitsOp(_gomagiChoose(orig, ids[:]), *p, y)
}

// _gomagiZero is x, or the zero value of its type with id active.
func _gomagiZero[T interface{}](id int, x T) T {
	if _gomagiOn(id) {
		var zero T
		return zero
	}
	return x
}

// _gomagiCtx is x, or nil with z active and context.Background() with b
// active.
func _gomagiCtx(z, b int, x _gomagiContext.Context) _gomagiContext.Context {
	switch _gomagiPick(z, b) {
	case 1:
		return nil
	case 2:
		return _gomagiContext.Background()
	}
	return x
}

// _gomagiCall is f, or g with id active.
func _gomagiCall[F interface{}](id int, f, g F) F {
	if _gomagiOn(id) {
		return g
	}
	return f
}

// _gomagiEmpty is x, or what empty makes, an empty slice or map that is not
// nil, with id active.
func _gomagiEmpty[T interface{}](id int, x T, empty func() T) T {
	if _gomagiOn(id) {
		return empty()
	}
	return x
}

// _gomagiBuf is the capacity of a channel made without one: 0, or 1 with id
// active.
func _gomagiBuf(id int) int {
	if _gomagiOn(id) {
		return 1
	}
	return 0
}

// _gomagiRepanic is r, what recover returned; with id active a panic goes
// on as if nothing recovered it.
func _gomagiRepanic(id int, r interface{}) interface{} {
	if r != nil && _gomagiOn(id) {
		panic(r)
	}
	return r
}

// _gomagiNilErr is err, or nil with id active.
func _gomagiNilErr(id int, err error) error {
	if _gomagiOn(id) {
		return nil
	}
	return err
}

// _gomagiNot is !x, or x with id active.
func _gomagiNot(id int, x bool) bool {
	return x == _gomagiOn(id)
}

func _gomagiStrAddAssign[T ~string](rem int, p *T, y T) {
	if _gomagiOn(rem) {
		*p = y
		return
	}
	*p += y
}
`

type binaryHelper struct{ name, constraint, original, mutant string }

var binaryHelpers = []binaryHelper{
	{"_gomagiAdd", "_gomagiNumber", "+", "-"},
	{"_gomagiSub", "_gomagiNumber", "-", "+"},
	{"_gomagiMul", "_gomagiNumber", "*", "/"},
	{"_gomagiQuo", "_gomagiNumber", "/", "*"},
	{"_gomagiRem", "_gomagiInteger", "%", "*"},
	{"_gomagiAnd", "_gomagiInteger", "&", "|"},
	{"_gomagiOr", "_gomagiInteger", "|", "&"},
	{"_gomagiXor", "_gomagiInteger", "^", "&"},
	{"_gomagiAndNot", "_gomagiInteger", "&^", "&"},
}

type shiftHelper struct{ name, original, mutant string }

var shiftHelpers = []shiftHelper{
	{"_gomagiShl", "<<", ">>"},
	{"_gomagiShr", ">>", "<<"},
}

type orderedHelper struct{ name, original, boundary, negation string }

var orderedHelpers = []orderedHelper{
	{"_gomagiLss", "<", "<=", ">="},
	{"_gomagiLeq", "<=", "<", ">"},
	{"_gomagiGtr", ">", ">=", "<="},
	{"_gomagiGeq", ">=", ">", "<"},
}

// assignHelper is an assignment with an operator. A shift takes its count
// as a second type parameter, since it may be another integer type.
type assignHelper struct {
	name, constraint, original, mutant string
	shift                              bool
}

var assignHelpers = []assignHelper{
	{"_gomagiAddAssign", "_gomagiNumber", "+=", "-=", false},
	{"_gomagiSubAssign", "_gomagiNumber", "-=", "+=", false},
	{"_gomagiMulAssign", "_gomagiNumber", "*=", "/=", false},
	{"_gomagiQuoAssign", "_gomagiNumber", "/=", "*=", false},
	{"_gomagiAndAssign", "_gomagiInteger", "&=", "|=", false},
	{"_gomagiOrAssign", "_gomagiInteger", "|=", "&=", false},
	{"_gomagiXorAssign", "_gomagiInteger", "^=", "&=", false},
	{"_gomagiAndNotAssign", "_gomagiInteger", "&^=", "&=", false},
	{"_gomagiShlAssign", "_gomagiInteger", "<<=", ">>=", true},
	{"_gomagiShrAssign", "_gomagiInteger", ">>=", "<<=", true},
}
