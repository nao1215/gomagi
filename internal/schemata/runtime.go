package schemata

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"strings"
)

// The environment variables the rewritten package reads at start-up.
const (
	// EnvActive selects the one running mutant by ID; empty or 0 runs
	// none. One mutant at a time is what mutation testing measures: two
	// active at once can hide each other's effect.
	EnvActive = "GOMAGI_ACTIVE"
	// EnvHitLimit caps how often the active mutant may run before the process stops itself as an endless loop.
	EnvHitLimit = "GOMAGI_HIT_LIMIT"
	// EnvMemoryLimit caps the memory the Go runtime may hold, in bytes,
	// before the process stops itself.
	EnvMemoryLimit = "GOMAGI_MEMORY_LIMIT"
)

// Exit codes a rewritten test binary uses to stop itself. They are outside
// the codes go test uses (0, 1 and 2).
const (
	// ExitEndless means the active mutant ran more often than EnvHitLimit.
	ExitEndless = 97
	// ExitMemory means the process held more memory than EnvMemoryLimit.
	ExitMemory = 98
)

// memoryCheckEvery is how many runs of the active mutant pass between two
// reads of the runtime's memory statistics.
const memoryCheckEvery = 4096

// WithRuntime returns src, a rewritten file of the package, with the
// helpers added: their imports on the line of the package clause, after a
// semicolon, and their declarations after the last line. Every line of src
// keeps its number, and the package gains no file, which a tool that reads
// the files the go command lists, such as go/packages, could not find.
func WithRuntime(src []byte) ([]byte, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "", src, parser.PackageClauseOnly)
	if err != nil {
		return nil, fmt.Errorf("find the package clause: %w", err)
	}
	end := int(file.Name.End()) - 1
	var b strings.Builder
	b.Grow(len(src) + 8192)
	b.Write(src[:end])
	b.WriteString("; import (" + strings.Join(runtimeImports, "; ") + ")")
	b.Write(src[end:])
	if !bytes.HasSuffix(src, []byte("\n")) {
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, runtimeCore, EnvActive, EnvHitLimit, EnvMemoryLimit, ExitEndless, memoryCheckEvery, ExitMemory)
	for _, h := range binaryHelpers {
		fmt.Fprintf(&b, "\nfunc %s[T %s](id int, x, y T) T {\n\tif _gomagiOn(id) {\n\t\treturn x %s y\n\t}\n\treturn x %s y\n}\n", h.name, h.constraint, h.mutant, h.original)
	}
	for _, h := range shiftHelpers {
		fmt.Fprintf(&b, "\nfunc %s[T, U _gomagiInteger](id int, x T, y U) T {\n\tif _gomagiOn(id) {\n\t\treturn x %s y\n\t}\n\treturn x %s y\n}\n", h.name, h.mutant, h.original)
	}
	for _, h := range orderedHelpers {
		fmt.Fprintf(&b, "\nfunc %s[T _gomagiCmp.Ordered](b, n int, x, y T) bool {\n\tswitch {\n\tcase _gomagiOn(b):\n\t\treturn x %s y\n\tcase _gomagiOn(n):\n\t\treturn x %s y\n\t}\n\treturn x %s y\n}\n", h.name, h.boundary, h.negation, h.original)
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
		fmt.Fprintf(&b, "\nfunc %s[%s](inv, rem int, p *T, y %s) {\n\tswitch {\n\tcase _gomagiOn(inv):\n\t\t*p %s y\n\tcase _gomagiOn(rem):\n\t\t*p = %s\n\tdefault:\n\t\t*p %s y\n\t}\n}\n", h.name, params, operand, h.mutant, set, h.original)
	}
	return []byte(b.String()), nil
}

// runtimeImports are the packages the helpers use, under names no Go
// source of the package is likely to declare.
var runtimeImports = []string{
	`_gomagiCmp "cmp"`,
	`_gomagiOS "os"`,
	`_gomagiMetrics "runtime/metrics"`,
	`_gomagiStrconv "strconv"`,
	`_gomagiAtomic "sync/atomic"`,
}

// runtimeCore holds the switch, the guards and the helpers whose shape is
// unlike the generated families.
const runtimeCore = `
var (
	_gomagiActive = int(_gomagiEnv(%[1]q))
	_gomagiLimit  = _gomagiEnv(%[2]q)
	_gomagiMemory = _gomagiEnv(%[3]q)
	_gomagiHits   _gomagiAtomic.Int64
)

func _gomagiEnv(name string) int64 {
	n, err := _gomagiStrconv.ParseInt(_gomagiOS.Getenv(name), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// _gomagiOn reports whether mutant id is active, and counts the run.
func _gomagiOn(id int) bool {
	// Every site checks its mutants on every run, so the common case, a
	// mutant that is not active, costs one comparison.
	if id == 0 || id != _gomagiActive {
		return false
	}
	n := _gomagiHits.Add(1)
	if _gomagiLimit > 0 && n > _gomagiLimit {
		_gomagiStop(%[4]d, "gomagi: the mutant ran more than "+_gomagiStrconv.FormatInt(_gomagiLimit, 10)+" times; stopping it as an endless loop\n")
	}
	if _gomagiMemory > 0 && n%%%[5]d == 0 && _gomagiHeld() > _gomagiMemory {
		_gomagiStop(%[6]d, "gomagi: the mutant holds more than "+_gomagiStrconv.FormatInt(_gomagiMemory, 10)+" bytes; stopping it\n")
	}
	return true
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

func _gomagiLand(id int, x bool, y func() bool) bool {
	if _gomagiOn(id) {
		return x || y()
	}
	return x && y()
}

func _gomagiLor(id int, x bool, y func() bool) bool {
	if _gomagiOn(id) {
		return x && y()
	}
	return x || y()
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
