package gotool

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// TestDeps is a package with tests and what its test binary links.
type TestDeps struct {
	// ImportPath is the package whose tests are compiled.
	ImportPath string
	// Dir is its directory and ModuleDir the root of its module.
	Dir, ModuleDir string
	// Deps are the import paths of every package the test binary links,
	// the package itself included.
	Deps []string
	// Execs says that the package, its tests or a package of the patterns
	// that the binary links imports os/exec, so its tests may start a
	// process. Deps does not tell: every test binary links os/exec through
	// the testing package.
	Execs bool
}

// ListTestDeps returns the packages that patterns name, resolved from dir
// with the given build tags, that have tests, and what each test binary
// links.
func ListTestDeps(ctx context.Context, dir string, patterns []string, tags string) ([]TestDeps, error) {
	args := []string{"list", "-e", "-test", "-f", "{{if .ForTest}}{{else if .Module}}{{.ImportPath}}\t{{.Dir}}\t{{.Module.Dir}}\t{{join .Deps \",\"}}\t{{join .Imports \",\"}},{{join .TestImports \",\"}},{{join .XTestImports \",\"}}{{end}}"}
	if tags != "" {
		args = append(args, "-tags", tags)
	}
	cmd := goCommand(ctx, dir, append(args, patterns...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list -test: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return parseTestDeps(out), nil
}

// parseTestDeps reads the lines ListTestDeps asks go list for and keeps
// those of test binaries, whose import path ends in ".test".
func parseTestDeps(out []byte) []TestDeps {
	var list []TestDeps
	// execs holds the packages that import os/exec, their tests counted.
	execs := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		fields := strings.Split(sc.Text(), "\t")
		if len(fields) != 5 {
			continue
		}
		path, ok := strings.CutSuffix(fields[0], ".test")
		if !ok {
			if slices.Contains(strings.Split(fields[4], ","), "os/exec") {
				name, _, _ := strings.Cut(fields[0], " ")
				execs[name] = true
			}
			continue
		}
		var deps []string
		// A dependency compiled again for the test, as one that imports
		// the package under test, is "path [pkg.test]": the list is joined
		// with commas, which no import path holds.
		for d := range strings.SplitSeq(fields[3], ",") {
			if i := strings.Index(d, " "); i >= 0 {
				d = d[:i]
			}
			deps = append(deps, d)
		}
		list = append(list, TestDeps{ImportPath: path, Dir: fields[1], ModuleDir: fields[2], Deps: deps})
	}
	for i := range list {
		list[i].Execs = execs[list[i].ImportPath] || slices.ContainsFunc(list[i].Deps, func(d string) bool { return execs[d] })
	}
	return list
}

// PackageDirs returns the directories of the packages that patterns name,
// resolved from dir with the given build tags. A pattern that names no
// package is an error, as is a package go list cannot load, such as a
// directory that does not exist: -e is passed whatever GOFLAGS says, so
// those come back as errors of their packages and not as a failed command.
func PackageDirs(ctx context.Context, dir string, patterns []string, tags string) ([]string, error) {
	args := []string{"list", "-e", "-f", "{{.Dir}}\t{{with .Error}}{{.Err}}{{end}}"}
	if tags != "" {
		args = append(args, "-tags", tags)
	}
	cmd := goCommand(ctx, dir, append(args, patterns...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	// go list only warns about a pattern that matches nothing.
	for line := range strings.Lines(stderr.String()) {
		if strings.Contains(line, "matched no packages") {
			return nil, errors.New(strings.TrimSpace(strings.TrimPrefix(line, "go: warning: ")))
		}
	}
	var dirs []string
	for line := range strings.Lines(string(out)) {
		pkgDir, failed, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		if failed != "" {
			return nil, errors.New(failed)
		}
		dirs = append(dirs, pkgDir)
	}
	return dirs, nil
}
