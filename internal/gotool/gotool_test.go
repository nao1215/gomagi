package gotool

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestParseCompileErrors(t *testing.T) {
	t.Parallel()
	dir := filepath.FromSlash("/mod")
	out := []byte("# example.com/calc [example.com/calc.test]\n" +
		"./calc.go:12:7: invalid operation: x < y (mismatched types)\n" +
		"/tmp/gomagi-1/p0/src/save.go:325:22: invalid operation: cannot take address\n" +
		"calc.go:3: some error without a column\n" +
		"note: module requires Go 1.27\n")
	got := parseCompileErrors(dir, out)
	want := []CompileError{
		{File: filepath.Join(dir, "calc.go"), Line: 12, Text: "invalid operation: x < y (mismatched types)"},
		{File: filepath.FromSlash("/tmp/gomagi-1/p0/src/save.go"), Line: 325, Text: "invalid operation: cannot take address"},
		{File: filepath.Join(dir, "calc.go"), Line: 3, Text: "some error without a column"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("parseCompileErrors:\n got %+v\nwant %+v", got, want)
	}
}

func TestFailedTests(t *testing.T) {
	t.Parallel()
	out := []byte("=== RUN   TestA\n--- FAIL: TestA (0.00s)\n    --- FAIL: TestA/sub (0.00s)\n--- PASS: TestB (0.00s)\n--- FAIL: TestC (1.20s)\nFAIL\n")
	if got := failedTests(out); !slices.Equal(got, []string{"TestA", "TestC"}) {
		t.Errorf("failedTests = %q", got)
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
