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
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", Filter{})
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

// TestPackagesChecksAMutantInABodyWithoutTheOtherBodies: the type check of
// a mutant in a function body leaves the other bodies out, so the import
// only Upper uses is unused then; that alone must not make a mutant not
// viable. First, a generic function, keeps a body, as the type checker
// requires one, and Pass, whose parameter is named panic, a body that does
// not call it. A mutant the compiler rejects is still not viable.
func TestPackagesChecksAMutantInABodyWithoutTheOtherBodies(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":   "module example.com/bodies\n\ngo 1.26\n",
		"upper.go": "package bodies\n\nimport \"strings\"\n\n// Upper returns s in upper case.\nfunc Upper(s string) string {\n\treturn strings.ToUpper(s)\n}\n",
		"sizes.go": "package bodies\n\nconst name = \"onions\"\n\n// Buffer has a constant capacity.\nfunc Buffer() []byte {\n\treturn make([]byte, 0, 5+len(name))\n}\n\n" +
			"// Offset is a constant the compiler accepts either way.\nfunc Offset() int {\n\treturn 2 + 3\n}\n",
		"generic.go": "package bodies\n\n// First returns the first of xs.\nfunc First[T any](xs []T) T {\n\treturn xs[0]\n}\n",
		"shadow.go":  "package bodies\n\n// Pass returns its parameter, named panic.\nfunc Pass(panic int) int {\n\treturn panic\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", Filter{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, s := range pkgs[0].Sites {
		if filepath.Base(s.File) != "sizes.go" {
			continue
		}
		for _, m := range s.Mutants {
			got[fmt.Sprintf("%d %s", s.Line, m.To)] = m.NotViable
		}
	}
	want := map[string]bool{"7 -": true, "12 -": false}
	if !maps.Equal(got, want) {
		t.Errorf("not viable %v, want %v", got, want)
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
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", Filter{})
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

// TestPackagesChecksViabilityWithTheTargetsSizes: the type checks ran with
// the sizes of amd64 whatever GOARCH was, so on 386 a constant that
// overflows a 32-bit int was taken as viable and its switched helper
// wrapped around instead.
func TestPackagesChecksViabilityWithTheTargetsSizes(t *testing.T) {
	t.Setenv("GOOS", "linux") // 386 is no target of every GOOS, such as darwin.
	t.Setenv("GOARCH", "386")
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":       "module example.com/wide\n\ngo 1.26\n",
		"wide.go":      "package wide\n\n// F returns the largest int but one.\nfunc F() int {\n\treturn 2147483647 - 1\n}\n",
		"wide_test.go": "package wide\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs[0].Sites) != 1 || !pkgs[0].Sites[0].Mutants[0].NotViable {
		t.Errorf("sites %+v, want 2147483647 + 1 not viable on 386", pkgs[0].Sites)
	}
}
