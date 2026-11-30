package report

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden files from the current output")

func TestHTML(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	source := []byte("package calc\n\nfunc Clamp(n int) int { if n < 0 { return 0 }; return n }\n\n\n\n" +
		"func Add(a, b int) int {\n\t// add\n\treturn a + b // <script>\n}\nfunc Down(n int) {\n\tfor n > 0 { n-- }\n}\n")
	read := func(path string) ([]byte, error) {
		if path != filepath.Join(root, "calc", "calc.go") {
			return nil, os.ErrNotExist
		}
		return source, nil
	}
	var b bytes.Buffer
	if err := HTML(&b, root, results(root), 1500*time.Millisecond, read); err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "report.html.golden")
	if *update {
		if err := os.WriteFile(golden, b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden) //nolint:gosec // a fixed file of this package.
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b.Bytes(), want) {
		t.Errorf("HTML differs from %s; run go test ./internal/report -update and review the diff\n%s", golden, b.String())
	}
}

func TestHTMLWithoutSource(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	var b bytes.Buffer
	read := func(string) ([]byte, error) { return nil, os.ErrNotExist }
	if err := HTML(&b, root, results(root), time.Second, read); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b.Bytes(), []byte("calc/calc.go")) {
		t.Error("a file whose source cannot be read is left out")
	}
}
