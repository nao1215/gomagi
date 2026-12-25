package schemata

import (
	"fmt"
	"go/parser"
	"go/token"
)

// GuardFile returns a file for the package of src, one of its source files,
// that stops the process with ExitMemory once the Go runtime holds more
// than EnvMemoryLimit bytes. It is for a package compiled with one mutant
// applied, which has no runtime of WithRuntime to watch its memory: a
// mutant that appends as it loops would otherwise grow until the time limit
// ends it, wherever gomagi does not read the memory of the process itself.
// Without the variable, or with 0, the file does nothing.
func GuardFile(src []byte) ([]byte, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "", src, parser.PackageClauseOnly)
	if err != nil {
		return nil, fmt.Errorf("find the package clause: %w", err)
	}
	return fmt.Appendf(nil, guardFile, file.Name.Name, EnvMemoryLimit, ExitMemory), nil
}

// guardFile checks the memory after every garbage collection, as the
// runtime of WithRuntime does and for its reasons, under names of its own.
const guardFile = `package %[1]s

import (
	_gomagiGuardOS "os"
	_gomagiGuardRuntime "runtime"
	_gomagiGuardMetrics "runtime/metrics"
	_gomagiGuardStrconv "strconv"
)

var _gomagiGuardLimit, _ = _gomagiGuardStrconv.ParseUint(_gomagiGuardOS.Getenv(%[2]q), 10, 64)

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
		_gomagiGuardOS.Exit(%[3]d)
	}
	_gomagiGuardArm()
}
`
