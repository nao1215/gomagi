package harai

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestLintFindsEveryRule(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("testdata", "dirty"))
	if err != nil {
		t.Fatal(err)
	}
	findings, err := Lint(root)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(findings))
	for _, f := range findings {
		got = append(got, f.String())
	}
	want := []string{
		"extra_test.go:1: [test-file] no extra.go next to it; name a test file after the source file it tests",
		"main.go:29: [duplicate] lines 29-36 repeat main.go:16-23; share one implementation",
		"main.go:41: [dead] no command reaches onlyTested; remove it",
	}
	if !slices.Equal(got, want) {
		t.Errorf("findings:\n got %q\nwant %q", got, want)
	}
}

func TestLintPassesThisModule(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	findings, err := Lint(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Error(f)
	}
}
