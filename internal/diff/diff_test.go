package diff

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const unified = `diff --git a/shell/save.go b/shell/save.go
index 1111111..2222222 100644
--- a/shell/save.go
+++ b/shell/save.go
@@ -10,0 +11,2 @@ func save() {
+	x := 1
+	y := 2
@@ -40 +42 @@ func other() {
-	return a < b
+	return a <= b
@@ -60,3 +61,0 @@ func gone() {
-	a
-	b
-	c
diff --git a/old.go b/old.go
deleted file mode 100644
--- a/old.go
+++ /dev/null
@@ -1,2 +0,0 @@
-package p
-
`

func TestParse(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/repo")
	got, err := parse([]byte(unified), at(root))
	if err != nil {
		t.Fatal(err)
	}
	save := filepath.Join(root, "shell", "save.go")
	cases := []struct {
		line int
		want bool
	}{{10, false}, {11, true}, {12, true}, {13, false}, {42, true}, {61, false}}
	for _, c := range cases {
		if got.Contains(save, c.line) != c.want {
			t.Errorf("Contains(save.go, %d) = %v, want %v", c.line, !c.want, c.want)
		}
	}
	if len(got) != 1 {
		t.Errorf("a deleted file left ranges: %v", got)
	}
}

func TestParseRejectsAMalformedHunk(t *testing.T) {
	t.Parallel()
	if _, err := parse([]byte("+++ b/a.go\n@@ -1 +x @@\n"), at("/repo")); err == nil {
		t.Error("Parse accepted a hunk without a line number")
	}
}

// FuzzParse checks that Parse never panics, keeps only non-empty ranges and
// reports every line of a kept range as changed.
func FuzzParse(f *testing.F) {
	f.Add([]byte("diff --git a/p.go b/p.go\n--- a/p.go\n+++ b/p.go\n@@ -3,0 +4,2 @@\n+x\n+y\n@@ -9 +11 @@\n"))
	f.Add([]byte("+++ /dev/null\n@@ -1,3 +0,0 @@\n"))
	f.Add([]byte("+++ b/q.go\n@@ -1 +1,0 @@\n@@ x\n"))
	f.Fuzz(func(t *testing.T, out []byte) {
		root := filepath.FromSlash("/r")
		lines, err := parse(out, at(root))
		if err != nil {
			return
		}
		for file, ranges := range lines {
			for _, r := range ranges {
				if r.End < r.Start {
					t.Fatalf("%s: empty range %+v kept", file, r)
				}
				if !lines.Contains(file, r.Start) || !lines.Contains(file, r.End) {
					t.Errorf("%s: range %+v kept, but its ends are not reported as changed", file, r)
				}
			}
		}
	})
}

// repo commits files, by slash path, to a new git repository with the
// extra config entries, then appends a line to each file. It returns the
// at is the spelling of a repository whose top is the caller's directory.
func at(root string) spelling {
	return spelling{top: root, dir: root, below: "."}
}

// repository directory.
func repo(t *testing.T, config []string, files ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	gitIn := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(context.Background(), "git", append([]string{"-c", "user.name=gomagi", "-c", "user.email=gomagi@example.com"}, args...)...) // #nosec G204 -- git with the arguments of this test
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range files {
		write(name, "package a\n")
	}
	gitIn("init", "-q")
	for _, entry := range config {
		key, value, _ := strings.Cut(entry, "=")
		gitIn("config", key, value)
	}
	gitIn("add", ".")
	gitIn("commit", "-qm", "base")
	for _, name := range files {
		write(name, "package a\n\nvar x = 1\n")
	}
	return dir
}

// TestSinceThroughASymlink reaches the repository through a symbolic link,
// as /var reaches /private/var on macOS: git names the real directory, and
// the changed lines must still be found under the path the caller used.
func TestSinceThroughASymlink(t *testing.T) {
	t.Parallel()
	dir := repo(t, nil, "sub/a.go")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}
	lines, err := Since(context.Background(), filepath.Join(link, "sub"), "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if !lines.Contains(filepath.Join(link, "sub", "a.go"), 3) {
		t.Errorf("line 3 of a.go through the link is not reported as changed: %v", lines)
	}
}

// TestSinceThroughASymlinkToADirectoryOfTheRepository: the link names a
// directory below the top of the repository, so no directory above the
// link holds the repository, and the changed lines of the files under the
// link are still found under the path the caller used.
func TestSinceThroughASymlinkToADirectoryOfTheRepository(t *testing.T) {
	t.Parallel()
	dir := repo(t, nil, "sub/a.go", "sub/deep/b.go", "c.go")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(dir, "sub"), link); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}
	lines, err := Since(context.Background(), link, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{filepath.Join(link, "a.go"), filepath.Join(link, "deep", "b.go")} {
		if !lines.Contains(file, 3) {
			t.Errorf("line 3 of %s is not reported as changed: %v", file, lines)
		}
	}
}

// TestSinceIgnoresTheUsersDiffSettings: settings that change the prefixes or
// quote the paths of git diff output used to leave every file unmatched, so
// --diff mutated nothing.
func TestSinceIgnoresTheUsersDiffSettings(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		config []string
		file   string
	}{
		{"mnemonic prefixes", []string{"diff.mnemonicPrefix=true"}, "a.go"},
		{"no prefixes", []string{"diff.noprefix=true"}, "a.go"},
		{"a quoted non-ASCII path", []string{"core.quotePath=true"}, "\u00e9t\u00e9.go"},
		{"a directory with a space", nil, "my project/a.go"},
		{"a path git quotes always", nil, "tab\there.go"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS == "windows" && strings.Contains(c.file, "\t") {
				t.Skip("Windows file names cannot hold a tab")
			}
			dir := repo(t, c.config, c.file)
			lines, err := Since(context.Background(), dir, "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			if !lines.Contains(filepath.Join(dir, c.file), 3) {
				t.Errorf("line 3 of %s is not reported as changed: %v", c.file, lines)
			}
		})
	}
}

func TestSinceFromSubdirectoryWithRelativeDiff(t *testing.T) {
	t.Parallel()
	dir := repo(t, []string{"diff.relative=true"}, "sub/a.go", "other.go")
	lines, err := Since(context.Background(), filepath.Join(dir, "sub"), "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"sub/a.go", "other.go"} {
		if !lines.Contains(filepath.Join(dir, filepath.FromSlash(file)), 3) {
			t.Errorf("changed line 3 of %s missing from %v", file, lines)
		}
	}
}

func TestSinceKeepsSeparateHunks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		config []string
		header string
	}{
		{"inter-hunk context configured", []string{"diff.interHunkContext=10"}, "// header"},
		{"added comment looks like a file header", nil, "/*\n++ b/other.go\n*/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := repo(t, tc.config, "a.go")
			file := filepath.Join(dir, "a.go")
			src := tc.header + "\npackage a\nvar x = 1\n"
			if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
			lines, err := Since(context.Background(), dir, "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			last := strings.Count(src, "\n")
			if !lines.Contains(file, 1) || lines.Contains(file, last-1) || !lines.Contains(file, last) {
				t.Errorf("want both changes in a.go with the package line excluded, got %v", lines)
			}
		})
	}
}

// TestSinceReportsUntrackedFiles: a file the change adds but nobody has
// staged yet is not in git diff, so --diff used to skip new code silently.
// Ignored files stay out, and a file in another directory of the repository
// is found from a subdirectory too.
func TestSinceReportsUntrackedFiles(t *testing.T) {
	t.Parallel()
	dir := repo(t, nil, "sub/a.go", ".gitignore")
	for name, content := range map[string]string{
		"sub/new.go":     "package a\n\nvar y = 2\n",
		"other/other.go": "package other\n",
		"sub/gen.go":     "package a\n",
		".gitignore":     "sub/gen.go\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lines, err := Since(context.Background(), filepath.Join(dir, "sub"), "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		file string
		line int
		want bool
	}{
		{"sub/new.go", 1, true},
		{"sub/new.go", 3, true},
		{"other/other.go", 1, true},
		{"sub/gen.go", 1, false},
		{"sub/a.go", 1, false},
		{"sub/a.go", 3, true},
	}
	for _, c := range cases {
		if got := lines.Contains(filepath.Join(dir, filepath.FromSlash(c.file)), c.line); got != c.want {
			t.Errorf("Contains(%s, %d) = %v, want %v: %v", c.file, c.line, got, c.want, lines)
		}
	}
}

func TestSinceReadsARevisionThatLooksLikeAnOption(t *testing.T) {
	t.Parallel()
	dir := repo(t, nil, "a.go")
	out := filepath.Join(dir, "written")
	if _, err := Since(context.Background(), dir, "--output="+out); err == nil {
		t.Error("a revision that looks like an option was accepted")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("git read the revision as an option and wrote %s", out)
	}
}

// TestSpelledLikeRejectsADirectoryOutsideTheTop covers a directory above the
// top and one beside it.
func TestSpelledLikeRejectsADirectoryOutsideTheTop(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	top := filepath.Join(parent, "top")
	sibling := filepath.Join(parent, "sibling")
	for _, d := range []string{top, sibling} {
		if err := os.Mkdir(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name, dir string
	}{
		{"the parent of the top", parent},
		{"a sibling of the top", sibling},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if root, err := spelledLike(c.dir, top); err == nil {
				t.Errorf("spelledLike(%s, %s) = %v, want an error", c.dir, top, root)
			}
		})
	}
}

func TestParseReadsALongLine(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/repo")
	out := "+++ b/a.go\n@@ -1 +1 @@\n+" + strings.Repeat("x", 70000) + "\n@@ -5 +5 @@\n"
	got, err := parse([]byte(out), at(root))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Contains(filepath.Join(root, "a.go"), 5) {
		t.Errorf("the hunk after a 70000-byte line is missing: %v", got)
	}
}

func TestHunk(t *testing.T) {
	t.Parallel()
	cases := []struct {
		header string
		want   lineRange
	}{
		{"@@ -1 +2 @@", lineRange{Start: 2, End: 2}},
		{"@@ -1 +2,3", lineRange{Start: 2, End: 4}},
		{"@@ -1,2 +7,0 @@", lineRange{Start: 7, End: 6}},
	}
	for _, c := range cases {
		got, err := hunk(c.header)
		if err != nil {
			t.Errorf("hunk(%q): %v", c.header, err)
			continue
		}
		if got != c.want {
			t.Errorf("hunk(%q) = %+v, want %+v", c.header, got, c.want)
		}
	}
}

// TestSinceIgnoresTheUsersDiffEnvironment: GIT_DIFF_OPTS sets the context
// lines over --unified, and the lines around a change are no change.
func TestSinceIgnoresTheUsersDiffEnvironment(t *testing.T) {
	t.Setenv("GIT_DIFF_OPTS", "--unified=5")
	dir := repo(t, nil, "a.go")
	lines, err := Since(context.Background(), dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "a.go")
	if lines.Contains(file, 1) || !lines.Contains(file, 3) {
		t.Errorf("want line 3 of a.go and not line 1, got %v", lines)
	}
}

// TestSinceReadsTheFileAndNotItsTextConversion: a textconv filter gives
// git diff other lines than the file has.
func TestSinceReadsTheFileAndNotItsTextConversion(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the filter is a shell command")
	}
	dir := repo(t, []string{"diff.body.textconv=tail -n +2"}, "a.go")
	if err := os.WriteFile(filepath.Join(dir, ".git", "info", "attributes"), []byte("a.go diff=body\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err := Since(context.Background(), dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "a.go")
	if lines.Contains(file, 1) || !lines.Contains(file, 3) {
		t.Errorf("want line 3 of a.go and not line 1, got %v", lines)
	}
}

// TestSinceReadsAFileThatGitTakesForBinary: an attribute can tell git to
// show no lines of a file, which it then reports as "Binary files differ".
// The changed lines of a Go file are wanted all the same.
func TestSinceReadsAFileThatGitTakesForBinary(t *testing.T) {
	t.Parallel()
	dir := repo(t, nil, "a.go")
	if err := os.WriteFile(filepath.Join(dir, ".git", "info", "attributes"), []byte("a.go -diff\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err := Since(context.Background(), dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if file := filepath.Join(dir, "a.go"); !lines.Contains(file, 3) {
		t.Errorf("line 3 of a.go is not reported as changed: %v", lines)
	}
}

// TestSinceLeavesOutFilesThatAreNotGo: with --text git prints a changed
// binary as lines, and one without a line break for megabytes is longer
// than a line of a diff may be. No mutant is in such a file.
func TestSinceLeavesOutFilesThatAreNotGo(t *testing.T) {
	t.Parallel()
	dir := repo(t, nil, "a.go", "sub/blob.bin")
	if err := os.WriteFile(filepath.Join(dir, "sub", "blob.bin"), make([]byte, 17<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err := Since(context.Background(), dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if !lines.Contains(filepath.Join(dir, "a.go"), 3) || lines.Contains(filepath.Join(dir, "sub", "blob.bin"), 1) {
		t.Errorf("want line 3 of a.go and nothing of blob.bin, got %v", lines)
	}
}
