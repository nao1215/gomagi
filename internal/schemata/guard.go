package schemata

import "fmt"

// WithGuard returns src, a source file of a package compiled with one
// mutant applied, with code that stops the process with ExitMemory once the
// Go runtime holds more than EnvMemoryLimit bytes. Such a binary has no
// runtime of WithRuntime to watch its memory: a mutant that appends as it
// loops would otherwise grow until the time limit ends it, wherever gomagi
// does not read the memory of the process itself. Without the variable, or
// with 0, the code does nothing. It keeps every line of src where it was,
// and adds no file, which a test that reads the files go list names would
// look for.
func WithGuard(src []byte) ([]byte, error) {
	b, err := spliceImports(src, guardImports, "")
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(b, guardCore, EnvMemoryLimit, ExitMemory)
	return []byte(b.String()), nil
}

// guardImports are the packages the guard uses, under names of its own.
var guardImports = []string{
	`_gomagiGuardOS "os"`,
	`_gomagiGuardRuntime "runtime"`,
	`_gomagiGuardMetrics "runtime/metrics"`,
	`_gomagiGuardStrconv "strconv"`,
}

// guardCore checks the memory after every garbage collection, as the
// runtime of WithRuntime does and for its reasons.
const guardCore = `
var _gomagiGuardLimit, _ = _gomagiGuardStrconv.ParseUint(_gomagiGuardOS.Getenv(%[1]q), 10, 64)

func init() {
	if _gomagiGuardLimit > 0 {
		_gomagiGuardArm()
	}
}

type _gomagiGuardCycle struct{ _ *int }

func _gomagiGuardArm() {
	_gomagiGuardRuntime.SetFinalizer(&_gomagiGuardCycle{}, _gomagiGuardAfterGC)
}

func _gomagiGuardAfterGC(*_gomagiGuardCycle) {
	s := []_gomagiGuardMetrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	_gomagiGuardMetrics.Read(s)
	if s[0].Value.Kind() == _gomagiGuardMetrics.KindUint64 && s[1].Value.Kind() == _gomagiGuardMetrics.KindUint64 &&
		s[0].Value.Uint64()-s[1].Value.Uint64() > _gomagiGuardLimit {
		_, _ = _gomagiGuardOS.Stderr.WriteString("gomagi: the mutant holds more than " + _gomagiGuardStrconv.FormatUint(_gomagiGuardLimit, 10) + " bytes; stopping it\n")
		_gomagiGuardOS.Exit(%[2]d)
	}
	_gomagiGuardArm()
}
`
