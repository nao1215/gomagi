package harai

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDeadCodeFollowsInstantiations: a generic function that main calls is
// reached through its instantiation, so it is not dead.
func TestDeadCodeFollowsInstantiations(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":  "module example.com/g\n\ngo 1.26\n",
		"main.go": "package main\n\nfunc gen[T any](v T) T { return v }\n\nfunc main() { println(gen(1)) }\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	findings, err := deadCode(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Error(f) // main.go:3: [dead] no command reaches gen; remove it
	}
}
