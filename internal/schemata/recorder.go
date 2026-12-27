package schemata

import "fmt"

// EnvRecord names the file a recorder appends to: one line with the ID of
// each mutant that, had it been active, would have changed a value or what
// the program evaluates.
const EnvRecord = "GOMAGI_RECORD"

// ExitRecord means a recorder could not write to EnvRecord. The run then
// fails, so no mutant is taken for one that changed nothing.
const ExitRecord = 96

// WithRecorder returns src, a rewritten file of the package, with a
// recorder in place of the helpers: helpers of the same names that compute
// what the original operators compute, run every switched copy, and note
// each mutant whose operator, evaluated in its place, would have given
// another value. An operator whose mutant changes what runs, such as && to
// || or break to continue, is noted whenever it runs. ids is the highest
// mutant ID of the package. Every line of src keeps its number, as with
// WithRuntime.
//
// A mutant never noted in a run of the recorder changed nothing in that
// run: until the first place where its operator gives another value, the
// program with it active does what the original does.
func WithRecorder(src []byte, ids int) ([]byte, error) {
	b, err := spliceImports(src, recorderImports, fmt.Sprintf(recorderSwitch, EnvRecord, ids+1))
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(b, recorderCore, ExitRecord, EnvRecord)
	b.WriteString(passCore())
	b.WriteString(operatorCore)
	b.WriteString(familyRecorder)
	for _, h := range binaryHelpers {
		// Where one of the operator and its mutant divides and the other
		// does not, a zero divisor panics in only one of them: the note
		// comes first, before the original can panic.
		guard := ""
		if divides(h.original) || divides(h.mutant) {
			guard = "\tif y == 0 {\n\t\t_gomagiMark(id)\n\t\treturn x %s y\n\t}\n"
			guard = fmt.Sprintf(guard, h.original)
		}
		fmt.Fprintf(b, "\nfunc %[1]s[T %[2]s](id int, x, y T) T {\n\tif _gomagiNoted[id] {\n\t\treturn x %[4]s y\n\t}\n\treturn %[1]sNote(id, x, y)\n}\n\nfunc %[1]sNote[T %[2]s](id int, x, y T) T {\n%[3]s\to := x %[4]s y\n\tif !_gomagiSame(x %[5]s y, o) {\n\t\t_gomagiMark(id)\n\t}\n\treturn o\n}\n",
			h.name, h.constraint, guard, h.original, h.mutant)
	}
	for _, h := range shiftHelpers {
		fmt.Fprintf(b, "\nfunc %[1]s[T, U _gomagiInteger](id int, x T, y U) T {\n\tif _gomagiNoted[id] {\n\t\treturn x %[2]s y\n\t}\n\treturn %[1]sNote(id, x, y)\n}\n\nfunc %[1]sNote[T, U _gomagiInteger](id int, x T, y U) T {\n\to := x %[2]s y\n\tif !_gomagiSame(x %[3]s y, o) {\n\t\t_gomagiMark(id)\n\t}\n\treturn o\n}\n",
			h.name, h.original, h.mutant)
	}
	for _, h := range orderedHelpers {
		fmt.Fprintf(b, "\nfunc %[1]s[T _gomagiCmp.Ordered](b, n int, x, y T) bool {\n\tif _gomagiNoted[b] && _gomagiNoted[n] {\n\t\treturn x %[2]s y\n\t}\n\treturn %[1]sNote(b, n, x, y)\n}\n\nfunc %[1]sNote[T _gomagiCmp.Ordered](b, n int, x, y T) bool {\n\to := x %[2]s y\n\tif (x %[3]s y) != o {\n\t\t_gomagiMark(b)\n\t}\n\tif (x %[4]s y) != o {\n\t\t_gomagiMark(n)\n\t}\n\treturn o\n}\n",
			h.name, h.original, h.boundary, h.negation)
	}
	for _, h := range assignHelpers {
		params, set, operand := "T "+h.constraint, "y", "T"
		if h.shift {
			params, set, operand = "T, U _gomagiInteger", "T(y)", "U"
		}
		// A zero divisor panics in the inverse alone, or in the original,
		// where the removal, which only sets y, does not: then both differ.
		// Where only the inverse divides, the original and the removal both
		// run and are compared as usual. A negative shift count panics in
		// the original and the inverse, but not in the removal.
		guard := ""
		switch {
		case h.shift:
			guard = "\tif y < 0 {\n\t\t_gomagiMark(rem)\n\t\t*p " + h.original + " y\n\t\treturn\n\t}\n"
		case divides(h.original):
			guard = "\tif y == 0 {\n\t\t_gomagiMark(inv)\n\t\t_gomagiMark(rem)\n\t\t*p " + h.original + " y\n\t\treturn\n\t}\n"
		case divides(h.mutant):
			guard = "\tif y == 0 {\n\t\t_gomagiMark(inv)\n\t\to := *p\n\t\to " + h.original + " y\n\t\tif !_gomagiSame(" + set + ", o) {\n\t\t\t_gomagiMark(rem)\n\t\t}\n\t\t*p = o\n\t\treturn\n\t}\n"
		}
		fmt.Fprintf(b, "\nfunc %[1]s[%[2]s](inv, rem int, p *T, y %[3]s) {\n\tif _gomagiNoted[inv] && _gomagiNoted[rem] {\n\t\t*p %[5]s y\n\t\treturn\n\t}\n\t%[1]sNote(inv, rem, p, y)\n}\n\nfunc %[1]sNote[%[2]s](inv, rem int, p *T, y %[3]s) {\n%[4]s\to, m := *p, *p\n\to %[5]s y\n\tm %[6]s y\n\tif !_gomagiSame(m, o) {\n\t\t_gomagiMark(inv)\n\t}\n\tif !_gomagiSame(%[7]s, o) {\n\t\t_gomagiMark(rem)\n\t}\n\t*p = o\n}\n",
			h.name, params, operand, guard, h.original, h.mutant, set)
	}
	return []byte(b.String()), nil
}

// divides reports whether op divides, so that a zero divisor panics.
func divides(op string) bool {
	return op == "/" || op == "%" || op == "/=" || op == "%="
}

// recorderImports are the packages the recorder uses, under the names the
// runtime gives its own.
var recorderImports = []string{
	`_gomagiCmp "cmp"`,
	`_gomagiContext "context"`,
	`_gomagiOS "os"`,
	`_gomagiStrconv "strconv"`,
	`_gomagiSync "sync"`,
	`_gomagiAtomic "sync/atomic"`,
	`_gomagiUnsafe "unsafe"`,
}

// recorderSwitch declares, on one line, every package variable the
// recorder's helpers read, which WithRecorder puts before the variables of
// its file, as WithRuntime does runtimeSwitch. The record path is read
// then, before any test can change the environment. _gomagiNoted repeats
// _gomagiSeen in plain flags, which a helper reads within the inlining
// budget; a read that misses a note only takes the slower path, which
// checks _gomagiSeen again.
const recorderSwitch = `var (_gomagiPassed = _gomagiPass(); _gomagiRecord = _gomagiPassedEnv(%[1]q); _gomagiSeen [%[2]d]_gomagiAtomic.Bool; _gomagiNoted [%[2]d]bool; _gomagiOnce _gomagiSync.Once; _gomagiOut *_gomagiOS.File)`

// familyRecorder holds the recorder's helpers of the operator families:
// each notes the mutants whose operator gives another value than the
// original's. Where y is 0 a division panics: a mutant that divides where
// the original does not, or the other way round, is noted without being
// computed, and one that divides like the original panics like it.
const familyRecorder = `
func _gomagiDivides(op int) bool { return op >= 3 }

// _gomagiChoose picks the original operator: no mutant is active.
func _gomagiChoose(orig int, ids []int) int { return orig }

func _gomagiArith[T _gomagiNumber](orig int, ids [5]int, x, y T) T {
	for op, id := range ids {
		if id == 0 || _gomagiNoted[id] {
			continue
		}
		switch {
		case y == 0 && _gomagiDivides(op) != _gomagiDivides(orig):
			_gomagiMark(id)
		case y == 0 && _gomagiDivides(op):
		case !_gomagiSame(_gomagiArithOp(op, x, y), _gomagiArithOp(orig, x, y)):
			_gomagiMark(id)
		}
	}
	return _gomagiArithOp(orig, x, y)
}

func _gomagiArithInt[T _gomagiInteger](orig int, ids [5]int, x, y T) T {
	for op, id := range ids {
		if id == 0 || _gomagiNoted[id] {
			continue
		}
		switch {
		case y == 0 && _gomagiDivides(op) != _gomagiDivides(orig):
			_gomagiMark(id)
		case y == 0 && _gomagiDivides(op):
		case _gomagiArithIntOp(op, x, y) != _gomagiArithIntOp(orig, x, y):
			_gomagiMark(id)
		}
	}
	return _gomagiArithIntOp(orig, x, y)
}

func _gomagiCompare[T _gomagiCmp.Ordered](orig int, ids [6]int, x, y T) bool {
	o := _gomagiCompareOp(orig, x, y)
	for op, id := range ids {
		if id != 0 && !_gomagiNoted[id] && _gomagiCompareOp(op, x, y) != o {
			_gomagiMark(id)
		}
	}
	return o
}

func _gomagiBits[T _gomagiInteger](orig int, ids [4]int, x, y T) T {
	o := _gomagiBitsOp(orig, x, y)
	for op, id := range ids {
		if id != 0 && !_gomagiNoted[id] && _gomagiBitsOp(op, x, y) != o {
			_gomagiMark(id)
		}
	}
	return o
}

// _gomagiRemoved notes rem, the mutant that sets y alone, where y differs
// from what the original sets, or where the original panics.
func _gomagiRemoved[T _gomagiNumber](rem int, divides bool, y T, set func() T) T {
	if y == 0 && divides {
		if rem != 0 {
			_gomagiMark(rem)
		}
		return set()
	}
	o := set()
	if rem != 0 && !_gomagiNoted[rem] && !_gomagiSame(y, o) {
		_gomagiMark(rem)
	}
	return o
}

func _gomagiArithAssign[T _gomagiNumber](orig int, ids [5]int, rem int, p *T, y T) {
	*p = _gomagiRemoved(rem, _gomagiDivides(orig), y, func() T { return _gomagiArith(orig, ids, *p, y) })
}

func _gomagiArithIntAssign[T _gomagiInteger](orig int, ids [5]int, rem int, p *T, y T) {
	*p = _gomagiRemoved(rem, _gomagiDivides(orig), y, func() T { return _gomagiArithInt(orig, ids, *p, y) })
}

func _gomagiBitsAssign[T _gomagiInteger](orig int, ids [4]int, rem int, p *T, y T) {
	*p = _gomagiRemoved(rem, false, y, func() T { return _gomagiBits(orig, ids, *p, y) })
}
`

// recorderCore holds the note and the helpers whose shape is unlike the
// generated families.
const recorderCore = `
// A missing mutant of a helper with two, such as one a shard left out, has
// ID 0, which counts as noted so the helper takes its fast path.
func init() {
	_gomagiSeen[0].Store(true)
	_gomagiNoted[0] = true
}

// _gomagiMark notes mutant id once per process. A note that cannot be
// written stops the process, so the run fails rather than lose it.
func _gomagiMark(id int) {
	if id == 0 || _gomagiSeen[id].Load() || !_gomagiSeen[id].CompareAndSwap(false, true) {
		return
	}
	_gomagiNoted[id] = true
	_gomagiOnce.Do(func() {
		// A variable of a file before the one that holds the recorder can
		// reach a helper before _gomagiRecord is read; no test has touched
		// the environment yet then.
		path := _gomagiRecord
		if path == "" {
			path = _gomagiPassedEnv(%[2]q)
		}
		if path == "" {
			// Nor is what the parent wrote read yet then.
			path = _gomagiPass()[%[2]q]
		}
		_gomagiOut, _ = _gomagiOS.OpenFile(path, _gomagiOS.O_APPEND|_gomagiOS.O_CREATE|_gomagiOS.O_WRONLY, 0o600)
	})
	if _gomagiOut == nil {
		_gomagiFail()
	}
	if _, err := _gomagiOut.WriteString(_gomagiStrconv.Itoa(id) + "\n"); err != nil {
		_gomagiFail()
	}
}

func _gomagiFail() {
	_, _ = _gomagiOS.Stderr.WriteString("gomagi: cannot record the mutants this run reaches\n")
	_gomagiOS.Exit(%[1]d)
}

// _gomagiSame reports whether a and b hold the same bits, which tells -0.0
// from 0.0 where == does not.
func _gomagiSame[T _gomagiNumber](a, b T) bool {
	n := _gomagiUnsafe.Sizeof(a)
	return string(_gomagiUnsafe.Slice((*byte)(_gomagiUnsafe.Pointer(&a)), n)) == string(_gomagiUnsafe.Slice((*byte)(_gomagiUnsafe.Pointer(&b)), n))
}

// _gomagiIn runs every switched copy, so every operator reaches a helper.
func _gomagiIn(lo, hi int) bool { return true }

// _gomagiTick and _gomagiTicks count nothing: no mutant is active.
func _gomagiTick()          {}
func _gomagiTicks(n int64) {}

// _gomagiOn notes id, whose mutant changes what runs whenever it runs.
func _gomagiOn(id int) bool {
	if !_gomagiNoted[id] {
		_gomagiMark(id)
	}
	return false
}

type _gomagiInteger interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

type _gomagiUint = uint

type (
	_gomagiBool = bool
	_gomagiInt  = int
)

type _gomagiNumber interface {
	_gomagiInteger | ~float32 | ~float64 | ~complex64 | ~complex128
}

func _gomagiInc[T _gomagiNumber](id int, p *T) {
	if _gomagiNoted[id] {
		*p++
		return
	}
	_gomagiIncNote(id, p)
}

func _gomagiIncNote[T _gomagiNumber](id int, p *T) {
	o, m := *p, *p
	o++
	m--
	if !_gomagiSame(m, o) {
		_gomagiMark(id)
	}
	*p = o
}

func _gomagiDec[T _gomagiNumber](id int, p *T) {
	if _gomagiNoted[id] {
		*p--
		return
	}
	_gomagiDecNote(id, p)
}

func _gomagiDecNote[T _gomagiNumber](id int, p *T) {
	o, m := *p, *p
	o--
	m++
	if !_gomagiSame(m, o) {
		_gomagiMark(id)
	}
	*p = o
}

func _gomagiNeg[T _gomagiNumber](id int, x T) T {
	if _gomagiNoted[id] {
		return -x
	}
	return _gomagiNegNote(id, x)
}

func _gomagiNegNote[T _gomagiNumber](id int, x T) T {
	o := -x
	if !_gomagiSame(+x, o) {
		_gomagiMark(id)
	}
	return o
}

// _gomagiLand is x && y(). Its mutant calls y exactly when the original
// does not, so it is noted whenever it runs; so is _gomagiLor's.
func _gomagiLand(id int, x bool, y func() bool) bool {
	_gomagiOn(id)
	return x && y()
}

func _gomagiLor(id int, x bool, y func() bool) bool {
	_gomagiOn(id)
	return x || y()
}

// _gomagiForce is x. Forcing it to the value it has changes nothing, so
// only the other mutant is noted.
func _gomagiForce(t, f int, x bool) bool {
	if x {
		_gomagiOn(f)
	} else {
		_gomagiOn(t)
	}
	return x
}

// _gomagiNegate is x, whose negation always gives another value.
func _gomagiNegate(id int, x bool) bool {
	_gomagiOn(id)
	return x
}

// _gomagiNum is the literal x; a mutant gives another value unless its
// value rounds to x, as a large float plus one does.
func _gomagiNum[T _gomagiNumber](up, down, zero int, x, more, less T) T {
	if more != x {
		_gomagiOn(up)
	}
	if less != x {
		_gomagiOn(down)
	}
	if zero != 0 && x != 0 {
		_gomagiOn(zero)
	}
	return x
}

// _gomagiStr is the literal x; its mutant always gives another value.
func _gomagiStr[T ~string](id int, x, _ T) T {
	_gomagiOn(id)
	return x
}

// _gomagiZero is x; its mutant may give another value.
func _gomagiZero[T interface{}](id int, x T) T {
	_gomagiOn(id)
	return x
}

// _gomagiCtx is x; both of its mutants change what the call gets.
func _gomagiCtx(z, b int, x _gomagiContext.Context) _gomagiContext.Context {
	_gomagiOn(z)
	_gomagiOn(b)
	return x
}

// _gomagiCall is f; its mutant calls another function.
func _gomagiCall[F interface{}](id int, f, g F) F {
	_gomagiOn(id)
	return f
}

// _gomagiEmpty is x; its mutant returns a new empty slice or map, which a
// caller that appends to, writes to or compares x can tell apart even from
// an empty x.
func _gomagiEmpty[T interface{}](id int, x T, empty func() T) T {
	_gomagiOn(id)
	return x
}

// _gomagiBuf is 0; a buffer changes when a send returns.
func _gomagiBuf(id int) int {
	_gomagiOn(id)
	return 0
}

// _gomagiRepanic is r; its mutant changes what runs when a panic was
// recovered.
func _gomagiRepanic(id int, r interface{}) interface{} {
	if r != nil {
		_gomagiOn(id)
	}
	return r
}

// _gomagiNilErr is err; its mutant gives another value unless err is nil.
func _gomagiNilErr(id int, err error) error {
	if err != nil {
		_gomagiOn(id)
	}
	return err
}

// _gomagiNot is !x, whose mutant always gives another value.
func _gomagiNot(id int, x bool) bool {
	_gomagiOn(id)
	return !x
}

func _gomagiRemAssign[T _gomagiInteger](rem int, p *T, y T) {
	if _gomagiNoted[rem] {
		*p %%= y
		return
	}
	_gomagiRemAssignNote(rem, p, y)
}

func _gomagiRemAssignNote[T _gomagiInteger](rem int, p *T, y T) {
	if y == 0 {
		_gomagiMark(rem)
	}
	o := *p %% y
	if !_gomagiSame(y, o) {
		_gomagiMark(rem)
	}
	*p = o
}

func _gomagiStrAddAssign[T ~string](rem int, p *T, y T) {
	if _gomagiNoted[rem] {
		*p += y
		return
	}
	_gomagiStrAddAssignNote(rem, p, y)
}

func _gomagiStrAddAssignNote[T ~string](rem int, p *T, y T) {
	o := *p + y
	if y != o {
		_gomagiMark(rem)
	}
	*p = o
}
`
