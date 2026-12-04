package schemata

import (
	"fmt"
	"go/parser"
	"go/token"
)

// EnvServe is the variable that, when it holds a token, keeps a test
// binary running: it reads one request per line from descriptor 3, runs the
// test the request names with the request's environment, and ends the
// output of the run with a line of the token, the exit code of the run and
// how often the active mutant ran; gotool.Worker drives it. A process
// started for each run of a few milliseconds spends most of it starting and
// initializing the package.
const EnvServe = "GOMAGI_SERVE"

// ServeFile returns a test file of the package of src, a source file of the
// rewritten package, whose TestMain runs the tests as usual unless EnvServe
// is set, and then serves requests. It needs the runtime WithRuntime adds,
// and a package whose tests declare a TestMain of their own cannot take it.
func ServeFile(src []byte) ([]byte, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "", src, parser.PackageClauseOnly)
	if err != nil {
		return nil, fmt.Errorf("find the package clause: %w", err)
	}
	return fmt.Appendf(nil, serveCore, file.Name.Name, EnvServe, EnvActive, EnvHitLimit), nil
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

func TestMain(m *_gomagiTesting.M) {
	token := _gomagiServeOS.Getenv(%[2]q)
	if token == "" {
		_gomagiServeOS.Exit(m.Run())
	}
	_gomagiFlag.Parse()
	// The requests come on descriptor 3, and the end of each run goes to
	// the standard output as it was before any test ran: a test may read
	// its standard input or replace os.Stdout.
	in := _gomagiBufio.NewReader(_gomagiServeOS.NewFile(3, "gomagi-requests"))
	out := _gomagiServeOS.Stdout
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			_gomagiServeOS.Exit(0)
		}
		var req struct {
			Test  string
			Set   []string
			Unset []string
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
		_ = _gomagiFlag.Set("test.run", "^"+_gomagiRegexp.QuoteMeta(req.Test)+"$")
		code := m.Run()
		_gomagiFmt.Fprintf(out, "\n%%s %%d %%d\n", token, code, _gomagiHits.Load())
	}
}
`
