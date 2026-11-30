// Command docgen rewrites the generated sections and command outputs of the
// README and the website from the code. Run it from the module root with
// `make docs`; with --check it rewrites nothing, lists what drifted from the
// code and exits 1 when anything did.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/nao1215/gomagi/internal/dev/docgen"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(args []string, stderr io.Writer) int {
	root, err := os.Getwd()
	if err != nil {
		return fail(stderr, err)
	}
	if len(args) == 1 && args[0] == "--check" {
		return check(root, stderr)
	}
	files, err := docgen.Files(root)
	if err != nil {
		return fail(stderr, err)
	}
	for _, rel := range files {
		text, err := docgen.Sync(root, rel)
		if err != nil {
			return fail(stderr, err)
		}
		if err := os.WriteFile(rel, []byte(text), 0o600); err != nil {
			return fail(stderr, err)
		}
	}
	return 0
}

func check(root string, stderr io.Writer) int {
	problems, err := docgen.Check(root)
	if err != nil {
		return fail(stderr, err)
	}
	for _, p := range problems {
		if _, err := fmt.Fprintln(stderr, p); err != nil {
			return 2
		}
	}
	if len(problems) > 0 {
		return 1
	}
	return 0
}

func fail(w io.Writer, err error) int {
	if _, werr := fmt.Fprintln(w, "docgen:", err); werr != nil {
		return 2
	}
	return 1
}
