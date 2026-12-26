// Package diff reads which lines of which files changed since a git
// revision, so a run can mutate only the code a pull request touches.
package diff

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Lines holds the changed line ranges of each file, by absolute path.
type Lines map[string][]lineRange

// lineRange is an inclusive range of added or changed lines in the new file.
type lineRange struct {
	Start int
	End   int
}

// Contains reports whether line of file changed.
func (l Lines) Contains(file string, line int) bool {
	for _, r := range l[filepath.Clean(file)] {
		if r.Start <= line && line <= r.End {
			return true
		}
	}
	return false
}

// Since returns the lines that differ between base and the working tree of
// the git repository that holds dir. Deleted lines have no place in the new
// file and are not reported. A file git does not track yet and does not
// ignore, such as a new file nobody has staged, changed in every line.
func Since(ctx context.Context, dir, base string) (Lines, error) {
	top, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	// Zero context lines keep every change its own hunk with exact bounds.
	// The prefixes and unquoted paths Parse reads are set here, whatever the
	// user's git configuration says, and --end-of-options keeps a revision
	// that starts with a dash from being read as an option. --text gives
	// the lines of a file that an attribute marks as binary, and the
	// pathspec keeps it to the Go files of the whole repository: a binary
	// printed as text can hold a line longer than parse reads.
	out, err := git(ctx, dir, "-c", "core.quotePath=false", "-c", "diff.relative=false", "diff", "--unified=0", "--inter-hunk-context=0", "--no-color", "--no-ext-diff", "--no-textconv", "--text",
		"--src-prefix=a/", "--dst-prefix=b/", "--end-of-options", base, "--", ":(top,glob)**/*.go")
	if err != nil {
		return nil, err
	}
	root, err := spelledLike(dir, strings.TrimSpace(string(top)))
	if err != nil {
		return nil, err
	}
	lines, err := parse(out, root)
	if err != nil {
		return nil, err
	}
	// :/ names the whole repository, wherever in it dir lies, and -z keeps
	// every path unquoted.
	untracked, err := git(ctx, dir, "ls-files", "--others", "--exclude-standard", "--full-name", "-z", "--", ":/")
	if err != nil {
		return nil, err
	}
	for name := range strings.SplitSeq(string(untracked), "\x00") {
		if name != "" {
			lines[root.of(name)] = []lineRange{{Start: 1, End: math.MaxInt}}
		}
	}
	return lines, nil
}

// spelledLike returns the repository top as dir spells it. git names the
// real directory, while gomagi names files by the path it was started in,
// which may pass through a symbolic link (/var is /private/var on macOS) or
// a short name on Windows; the same files must match either way.
func spelledLike(dir, top string) (spelling, error) {
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return spelling{}, fmt.Errorf("resolve %s: %w", dir, err)
	}
	realTop, err := filepath.EvalSymlinks(top)
	if err != nil {
		return spelling{}, fmt.Errorf("resolve %s: %w", top, err)
	}
	rel, err := filepath.Rel(realTop, realDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return spelling{}, fmt.Errorf("%s is not inside the repository %s", dir, top)
	}
	// Walk up from dir as many levels as dir lies below the top.
	sp := spelling{top: filepath.Clean(dir), dir: filepath.Clean(dir), below: filepath.ToSlash(rel)}
	if rel != "." {
		for range strings.Count(sp.below, "/") + 1 {
			sp.top = filepath.Dir(sp.top)
		}
	}
	return sp, nil
}

// spelling gives the files of a repository the paths the caller's
// directory gives them. dir is that directory, below its path within the
// repository with slashes, "." at the top, and top the directory that many
// levels above dir.
type spelling struct {
	top, dir, below string
}

// of returns the path of the file git names name. A file under dir is
// spelled from dir: when dir is a symbolic link to a directory of the
// repository, the directories above the link are not the repository's.
func (s spelling) of(name string) string {
	if rest, ok := strings.CutPrefix(name, s.below+"/"); ok {
		return filepath.Join(s.dir, filepath.FromSlash(rest))
	}
	return filepath.Join(s.top, filepath.FromSlash(name))
}

// newPath returns the path of the new file named in a +++ line, without its
// b/ prefix. git quotes a path with a tab, a quote or a newline in it, with
// the escapes of a Go string literal; /dev/null names no file.
func newPath(name string) (string, bool) {
	// Git terminates a path containing spaces with a tab. Tabs in the
	// path itself are escaped inside a quoted name.
	name = strings.TrimSuffix(name, "\t")
	if strings.HasPrefix(name, `"`) {
		unquoted, err := strconv.Unquote(name)
		if err != nil {
			return "", false
		}
		name = unquoted
	}
	return strings.CutPrefix(name, "b/")
}

// parse reads a unified diff with zero context lines. Paths in the diff are
// relative to root.
func parse(out []byte, root spelling) (Lines, error) {
	lines := Lines{}
	var file string
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 16<<20)
	for sc.Scan() {
		text := sc.Text()
		switch {
		case strings.HasPrefix(text, "diff --git "):
			file = ""
		case file == "" && strings.HasPrefix(text, "+++ "):
			if name, ok := newPath(strings.TrimPrefix(text, "+++ ")); ok {
				file = root.of(name)
			}
		case strings.HasPrefix(text, "@@ ") && file != "":
			r, err := hunk(text)
			if err != nil {
				return nil, err
			}
			if r.End >= r.Start {
				lines[file] = append(lines[file], r)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read diff: %w", err)
	}
	return lines, nil
}

// hunk reads the new-file range of "@@ -a,b +c,d @@": lines c to c+d-1,
// where a missing d means 1 and d = 0 means a pure deletion.
func hunk(header string) (lineRange, error) {
	fields := strings.Fields(header)
	if len(fields) < 3 || !strings.HasPrefix(fields[2], "+") {
		return lineRange{}, fmt.Errorf("read diff: malformed hunk %q", header)
	}
	start, count, hasCount := strings.Cut(strings.TrimPrefix(fields[2], "+"), ",")
	first, err := strconv.Atoi(start)
	if err != nil {
		return lineRange{}, fmt.Errorf("read diff: malformed hunk %q", header)
	}
	n := 1
	if hasCount {
		if n, err = strconv.Atoi(count); err != nil {
			return lineRange{}, fmt.Errorf("read diff: malformed hunk %q", header)
		}
	}
	return lineRange{Start: first, End: first + n - 1}, nil
}

func git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...) // #nosec G204 -- fixed git subcommands and the revision the user named.
	cmd.Dir = dir
	// GIT_DIFF_OPTS sets the context lines over --unified.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_DIFF_OPTS=") })
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
