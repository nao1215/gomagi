package load

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nao1215/gomagi/internal/mutant"
)

func TestFoldedMutantsThatDoNotCompileAreNotViable(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/folded\n\ngo 1.26\n",
		"folded.go": `package folded

const name = "onions"

// Buffer has a constant capacity: 5 - len(name) is a negative constant,
// which the compiler rejects.
func Buffer() []byte {
	return make([]byte, 0, 5+len(name))
}

// Offset is a constant the compiler accepts either way.
func Offset() int {
	return 2 + 3
}
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pkgs, err := Packages(dir, []string{"."}, "", mutant.DefaultOperators)
	if err != nil {
		t.Fatal(err)
	}
	viable := map[int]bool{}
	for _, s := range pkgs[0].Sites {
		for _, m := range s.Mutants {
			viable[s.Line] = !m.NotViable
		}
	}
	if viable[8] || !viable[13] {
		t.Errorf("viable by line = %v, want line 8 not viable and line 13 viable", viable)
	}
}
