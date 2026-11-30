package diff

import (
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
