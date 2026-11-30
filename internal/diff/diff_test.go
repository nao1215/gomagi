package diff

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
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
	got, err := Parse([]byte(unified), root)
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
	if _, err := Parse([]byte("+++ b/a.go\n@@ -1 +x @@\n"), "/repo"); err == nil {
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
		lines, err := Parse(out, root)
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

// TestSinceThroughASymlink reaches the repository through a symbolic link,
// as /var reaches /private/var on macOS: git names the real directory, and
// the changed lines must still be found under the path the caller used.
func TestSinceThroughASymlink(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	repo := t.TempDir()
	gitIn := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(context.Background(), "git", append([]string{"-c", "user.name=gomagi", "-c", "user.email=gomagi@example.com"}, args...)...) // #nosec G204 -- git with the arguments of this test
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(repo, "sub", "a.go")
	if err := os.WriteFile(file, []byte("package a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn("init", "-q")
	gitIn("add", ".")
	gitIn("commit", "-qm", "base")
	if err := os.WriteFile(file, []byte("package a\n\nvar x = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(repo, link); err != nil {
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
