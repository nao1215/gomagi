// Command harai runs gomagi's maintainer checks: unreachable functions,
// duplicated statements and misnamed test files. Run it from the module root
// with `go tool harai`; it exits 1 when it finds anything.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/nao1215/gomagi/internal/dev/harai"
)

func main() {
	os.Exit(run(os.Stdout, os.Stderr))
}

func run(stdout, stderr io.Writer) int {
	root, err := os.Getwd()
	if err != nil {
		return fail(stderr, err.Error())
	}
	findings, err := harai.Lint(root)
	if err != nil {
		return fail(stderr, err.Error())
	}
	if len(findings) == 0 {
		return 0
	}
	var b strings.Builder
	for _, f := range findings {
		b.WriteString(f.String())
		b.WriteByte('\n')
	}
	if _, err := io.WriteString(stdout, b.String()); err != nil {
		return 1
	}
	return fail(stderr, fmt.Sprintf("%d findings", len(findings)))
}

// fail writes "harai: msg" to w and returns the failing exit code.
func fail(w io.Writer, msg string) int {
	_, _ = io.WriteString(w, "harai: "+msg+"\n") //nolint:errcheck // the exit code reports the failure when stderr cannot.
	return 1
}
