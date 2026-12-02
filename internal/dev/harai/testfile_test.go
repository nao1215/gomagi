package harai

import (
	"slices"
	"testing"
)

func TestTestFiles(t *testing.T) {
	t.Parallel()
	root := writeTree(t, map[string]string{
		"go.mod":                "module example.com/m\n",
		"a.go":                  "package m\n",
		"a_test.go":             "package m\n",
		"orphan_test.go":        "package m\n",
		"a_integration_test.go": "package m\n",
		"example_test.go":       "package m\n",
		"sub/b_test.go":         "package sub\n",
		"testdata/c_test.go":    "package c\n",
		".hidden/d_test.go":     "package d\n",
		"nested/go.mod":         "module example.com/nested\n",
		"nested/e_test.go":      "package e\n",
	})
	findings, err := testFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	got := findingStrings(findings)
	want := []string{
		"orphan_test.go:1: [test-file] no orphan.go next to it; name a test file after the source file it tests",
		"sub/b_test.go:1: [test-file] no b.go next to it; name a test file after the source file it tests",
	}
	if !slices.Equal(got, want) {
		t.Errorf("findings:\n got %q\nwant %q", got, want)
	}
}
