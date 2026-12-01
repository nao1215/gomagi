package load

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"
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
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", nil)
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

// TestPackagesMarksARemovedShiftOfAnotherTypeNotViable: x <<= n with n of
// another integer type has no removal, since x = n does not compile; the
// switched helper used to convert n and run a mutant no source can hold.
func TestPackagesMarksARemovedShiftOfAnotherTypeNotViable(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod": "module example.com/shift\n\ngo 1.26\n",
		"shift.go": "package shift\n\n// F shifts x left by n.\nfunc F(x uint8, n uint16) uint8 {\n\tx <<= n\n\treturn x\n}\n\n" +
			"// G shifts y left by m.\nfunc G(y, m uint8) uint8 {\n\ty <<= m\n\treturn y\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, s := range pkgs[0].Sites {
		for _, m := range s.Mutants {
			got[fmt.Sprintf("%d %s", s.Line, m.To)] = m.NotViable
		}
	}
	want := map[string]bool{"5 >>=": false, "5 =": true, "11 >>=": false, "11 =": false}
	if !maps.Equal(got, want) {
		t.Errorf("not viable %v, want %v", got, want)
	}
}
