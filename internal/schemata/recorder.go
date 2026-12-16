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
const recorderSwitch = `var (_gomagiRecord = _gomagiOS.Getenv(%[1]q); _gomagiSeen [%[2]d]_gomagiAtomic.Bool; _gomagiNoted [%[2]d]bool; _gomagiOnce _gomagiSync.Once; _gomagiOut *_gomagiOS.File)`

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
			path = _gomagiOS.Getenv(%[2]q)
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

// _gomagiNum is the literal x; a mutant gives another value unless its
// value rounds to x, as a large float plus one does.
func _gomagiNum[T _gomagiNumber](up, down int, x, more, less T) T {
	if more != x {
		_gomagiOn(up)
	}
	if less != x {
		_gomagiOn(down)
	}
	return x
}

// _gomagiStr is the literal x; its mutant always gives another value.
func _gomagiStr[T ~string](id int, x, _ T) T {
	_gomagiOn(id)
	return x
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
