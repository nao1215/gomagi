// Package docgen keeps the README and the website in step with the code.
//
// Parts that restate the code are generated between markers:
//
//	<!-- BEGIN GENERATED: flags -->
//	...
//	<!-- END GENERATED: flags -->
//
// and a command's output shown in the documentation is produced by running
// gomagi on a fixture module:
//
//	<!-- output: testdata/calc -->
//	```text
//	...
//	```
//
// Check reports what Sync would change, with durations ignored, and every
// flag the documentation names that gomagi does not have. `make docs`
// rewrites the files; the test of this package fails when they drift.
package docgen

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/nao1215/gomagi/internal/cli"
	"github.com/nao1215/gomagi/internal/mutant"
)

// Files are the Markdown files docgen reads, relative to the repository root.
func Files(root string) ([]string, error) {
	pages, err := filepath.Glob(filepath.Join(root, "website", "content", "*.md"))
	if err != nil {
		return nil, err
	}
	files := []string{"README.md"}
	for _, p := range pages {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil, err
		}
		files = append(files, filepath.ToSlash(rel))
	}
	return files, nil
}

var (
	generatedRE = regexp.MustCompile(`(?s)(<!-- BEGIN GENERATED: ([a-z-]+) -->\n)(.*?)(<!-- END GENERATED: ([a-z-]+) -->)`)
	outputRE    = regexp.MustCompile("(?s)(<!-- output: ([^ ]+) -->\n```text\n)(.*?)(```\n)")
	durationRE  = regexp.MustCompile(`\d+(\.\d+)?(ns|µs|ms|s)\b`)
	flagRE      = regexp.MustCompile(`(?:^|[\s(` + "`" + `])(--[a-z][a-z-]+)`)
)

// Sync returns the content of the file rel under root with every generated
// section and every command output brought up to date.
func Sync(root, rel string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) // #nosec G304 -- a documentation file of this repository
	if err != nil {
		return "", err
	}
	text := string(data)
	var errs []error
	text = generatedRE.ReplaceAllStringFunc(text, func(block string) string {
		m := generatedRE.FindStringSubmatch(block)
		if m[2] != m[5] {
			errs = append(errs, fmt.Errorf("%s: section %q ends with %q", rel, m[2], m[5]))
			return block
		}
		body, err := Section(root, m[2])
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", rel, err))
			return block
		}
		return m[1] + body + m[4]
	})
	text = outputRE.ReplaceAllStringFunc(text, func(block string) string {
		m := outputRE.FindStringSubmatch(block)
		out, err := Output(root, m[2])
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", rel, err))
			return block
		}
		return m[1] + out + m[4]
	})
	return text, errors.Join(errs...)
}

// Section renders the generated section name; root is the repository root,
// for sections kept in a file of their own.
func Section(root, name string) (string, error) {
	switch name {
	case "features", "speed", "features-brief", "speed-brief":
		// The tables are kept next to the scripts that measure them. The
		// website shows them whole; the README takes the brief form.
		base, brief := strings.CutSuffix(name, "-brief")
		b, err := os.ReadFile(filepath.Join(root, "bench", "compare", base+".md")) // #nosec G304 -- a file of this repository
		if err != nil || !brief {
			return string(b), err
		}
		return briefly(base, string(b)), nil
	case "flags":
		flags, err := Flags()
		if err != nil {
			return "", err
		}
		var b strings.Builder
		b.WriteString("| Flag | Meaning |\n|---|---|\n")
		for _, f := range flags {
			fmt.Fprintf(&b, "| `%s` | %s |\n", f.Usage, f.Meaning)
		}
		return b.String(), nil
	case "mutants":
		var b strings.Builder
		b.WriteString("| Kind | Change |\n|---|---|\n")
		for _, k := range mutant.Kinds {
			fmt.Fprintf(&b, "| `%s` | %s |\n", k.Kind, k.Change)
		}
		return b.String(), nil
	}
	return "", fmt.Errorf("no generated section %q", name)
}

// footnoteRE matches a footnote reference, such as " [^cache]".
var footnoteRE = regexp.MustCompile(` \[\^[a-z]+\]`)

// briefly shortens a comparison for the README: the features table without
// its footnotes and notes, the speed tables without the paragraph on how
// they were measured.
func briefly(name, text string) string {
	if name == "speed" {
		_, rest, _ := strings.Cut(text, "\n\n")
		return rest
	}
	var b strings.Builder
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "|") {
			b.WriteString(footnoteRE.ReplaceAllString(line, "") + "\n")
		}
	}
	return b.String()
}

// Flag is one flag of gomagi run as its help describes it.
type Flag struct {
	// Name is the flag with its dashes, such as --workers.
	Name string
	// Usage is the name with its argument, such as --workers N.
	Usage string
	// Meaning is the help text, continuation lines joined.
	Meaning string
}

// Flags reads the flags of gomagi run from its help, which is the one place
// they are described.
func Flags() ([]Flag, error) {
	var out, errOut bytes.Buffer
	if code := cli.Run(context.Background(), []string{"--help"}, &out, &errOut); code != cli.ExitOK {
		return nil, fmt.Errorf("gomagi --help exited %d: %s", code, errOut.String())
	}
	var flags []Flag
	for line := range strings.SplitSeq(out.String(), "\n") {
		switch {
		case strings.HasPrefix(line, "  --"):
			usage, meaning, _ := strings.Cut(strings.TrimSpace(line), "  ")
			name, _, _ := strings.Cut(usage, " ")
			flags = append(flags, Flag{Name: name, Usage: usage, Meaning: strings.TrimSpace(meaning)})
		case strings.HasPrefix(line, "     ") && len(flags) > 0:
			flags[len(flags)-1].Meaning += " " + strings.TrimSpace(line)
		}
	}
	if len(flags) == 0 {
		return nil, errors.New("gomagi --help lists no flags")
	}
	return flags, nil
}

// Output runs gomagi run --workers 2 on the fixture module dir, relative to
// root, and returns what it writes, progress first, as a terminal shows it
// when both streams go to one place.
func Output(root, dir string) (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if err := os.Chdir(filepath.Join(root, filepath.FromSlash(dir))); err != nil {
		return "", err
	}
	var out bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "--workers", "2", "."}, &out, &out)
	if err := os.Chdir(wd); err != nil {
		return "", err
	}
	if code != cli.ExitOK {
		return "", fmt.Errorf("gomagi run in %s exited %d:\n%s", dir, code, out.String())
	}
	return out.String(), nil
}

// Check returns what differs between the documentation under root and the
// code: generated sections or outputs out of date, durations aside, and
// flags gomagi does not have.
func Check(root string) ([]string, error) {
	files, err := Files(root)
	if err != nil {
		return nil, err
	}
	flags, err := Flags()
	if err != nil {
		return nil, err
	}
	known := map[string]bool{"--help": true, "--version": true}
	for _, f := range flags {
		known[f.Name] = true
	}
	var problems []string
	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) // #nosec G304 -- a documentation file of this repository
		if err != nil {
			return nil, err
		}
		want, err := Sync(root, rel)
		if err != nil {
			return nil, err
		}
		if durationRE.ReplaceAllString(want, "D") != durationRE.ReplaceAllString(string(data), "D") {
			problems = append(problems, rel+": out of date; run make docs")
		}
		for _, name := range gomagiFlags(string(data)) {
			if !known[name] {
				problems = append(problems, fmt.Sprintf("%s: names %s, which gomagi does not have", rel, name))
			}
		}
	}
	codes, err := exitCodes(root)
	if err != nil {
		return nil, err
	}
	if want := []int{cli.ExitOK, cli.ExitFailure, cli.ExitUsage, cli.ExitThreshold}; !slices.Equal(codes, want) {
		problems = append(problems, fmt.Sprintf("%s: documents exit codes %v, gomagi has %v", exitCodePage, codes, want))
	}
	return problems, nil
}

// exitCodePage holds the table of exit codes under its Exit status heading.
const exitCodePage = "website/content/command-line.md"

// exitCodes returns the codes in the first column of the exit status table.
func exitCodes(root string) ([]int, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(exitCodePage))) // #nosec G304 -- a documentation file of this repository
	if err != nil {
		return nil, err
	}
	_, section, ok := strings.Cut(string(data), "## Exit status\n")
	if !ok {
		return nil, fmt.Errorf("%s has no Exit status section", exitCodePage)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	var codes []int
	for line := range strings.SplitSeq(section, "\n") {
		cells := strings.Split(line, "|")
		if len(cells) < 3 {
			continue
		}
		if code, err := strconv.Atoi(strings.TrimSpace(cells[1])); err == nil {
			codes = append(codes, code)
		}
	}
	return codes, nil
}

// gomagiFlags returns the flags text names for gomagi: those in an inline
// code span of their own and those on a command line that runs gomagi.
// Flags of other commands, such as cosign in a code block, are left out.
func gomagiFlags(text string) []string {
	var names []string
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimLeft(strings.TrimSpace(line), "-$ ")
		if strings.HasPrefix(trimmed, "gomagi ") || strings.Contains(line, "run: gomagi ") {
			for _, m := range flagRE.FindAllStringSubmatch(line, -1) {
				names = append(names, m[1])
			}
			continue
		}
		spans := strings.Split(line, "`")
		for i := 1; i < len(spans); i += 2 {
			// A flag has a name; -- alone ends the flags, or is the
			// decrement operator.
			if span := spans[i]; len(span) > 2 && strings.HasPrefix(span, "--") && span[2] >= 'a' && span[2] <= 'z' {
				name, _, _ := strings.Cut(span, " ")
				name, _, _ = strings.Cut(name, "=")
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
