package gotool

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestParseCompileErrors(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "mod")
	// An absolute path on this platform: C:\... on Windows, /... elsewhere.
	other := filepath.Join(t.TempDir(), "p0", "src", "save.go")
	out := []byte("# example.com/calc [example.com/calc.test]\n" +
		"./calc.go:12:7: invalid operation: x < y (mismatched types)\n" +
		other + ":325:22: invalid operation: cannot take address\n" +
		"calc.go:3: some error without a column\n" +
		"note: module requires Go 1.27\n")
	got := parseCompileErrors(dir, out)
	want := []CompileError{
		{File: filepath.Join(dir, "calc.go"), Line: 12, Text: "invalid operation: x < y (mismatched types)"},
		{File: other, Line: 325, Text: "invalid operation: cannot take address"},
		{File: filepath.Join(dir, "calc.go"), Line: 3, Text: "some error without a column"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("parseCompileErrors:\n got %+v\nwant %+v", got, want)
	}
}

func TestReported(t *testing.T) {
	t.Parallel()
	out := []byte("=== RUN   TestA\n--- FAIL: TestA (0.00s)\n    --- FAIL: TestA/sub (0.00s)\n--- PASS: TestB (0.00s)\n--- FAIL: TestC (1.20s)\n" +
		"--- PASS: TestD (0.00s)\n    --- SKIP: TestD/windows (0.00s)\n--- SKIP: TestE (0.00s)\nFAIL\n")
	cases := []struct {
		prefix string
		want   []string
	}{
		{"--- FAIL: ", []string{"TestA", "TestC"}},
		{"--- SKIP: ", []string{"TestD", "TestE"}},
	}
	for _, c := range cases {
		if got := reported(out, c.prefix); !slices.Equal(got, c.want) {
			t.Errorf("reported(%q) = %q, want %q", c.prefix, got, c.want)
		}
	}
}

func TestLimitedBufferKeepsTheStart(t *testing.T) {
	t.Parallel()
	b := &limitedBuffer{limit: 4}
	for _, s := range []string{"ab", "cdef", "gh"} {
		if n, err := b.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatalf("Write(%q) = %d, %v", s, n, err)
		}
	}
	if got := string(b.Bytes()); got != "abcd" {
		t.Errorf("kept %q, want %q", got, "abcd")
	}
}

func TestBuildErrorShowsTheCompilerOutput(t *testing.T) {
	t.Parallel()
	e := &BuildError{Output: "p.go:3:1: syntax error"}
	if e.Error() != "build failed:\np.go:3:1: syntax error" {
		t.Errorf("Error() = %q", e.Error())
	}
}

func TestExecuteReportsABinaryThatCannotStart(t *testing.T) {
	t.Parallel()
	_, err := Execute(context.Background(), Run{Bin: filepath.Join(t.TempDir(), "missing"), Dir: t.TempDir(), Timeout: time.Second, TempRoot: t.TempDir()})
	if err == nil {
		t.Error("Execute of a missing binary succeeded")
	}
}
