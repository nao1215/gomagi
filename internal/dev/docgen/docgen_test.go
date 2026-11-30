package docgen

import (
	"path/filepath"
	"slices"
	"testing"
)

// TestDocsMatchTheCode runs gomagi on a fixture and changes the working
// directory meanwhile, so it does not run in parallel.
func TestDocsMatchTheCode(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	problems, err := Check(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

func TestGomagiFlags(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"an inline flag", "Use `--min-score` or `--output report.html`.", []string{"--min-score", "--output"}},
		{"a flag with a value", "`--shard=1/4` splits it.", []string{"--shard"}},
		{"a gomagi command line", "gomagi run --diff origin/main --min-score 80 ./...", []string{"--diff", "--min-score"}},
		{"a workflow step", "      - run: gomagi run --covering-only ./...", []string{"--covering-only"}},
		{"another command's flags", "cosign verify-blob checksums.txt \\\n  --certificate-oidc-issuer x", nil},
		{"text outside code", "Use --nothing here, and `go test` there.", nil},
		{"the end of the flags and the decrement operator", "`--` ends the flags; `++` and `--` swap.", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := gomagiFlags(c.text); !slices.Equal(got, c.want) {
				t.Errorf("gomagiFlags = %q, want %q", got, c.want)
			}
		})
	}
}

func TestFlagsReadTheHelp(t *testing.T) {
	t.Parallel()
	flags, err := Flags()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Flag{}
	for _, f := range flags {
		byName[f.Name] = f
	}
	if f := byName["--memory-limit"]; f.Usage != "--memory-limit MIB" || f.Meaning == "" {
		t.Errorf("--memory-limit = %+v", f)
	}
	if _, ok := byName["--help"]; !ok {
		t.Error("--help is missing")
	}
}
