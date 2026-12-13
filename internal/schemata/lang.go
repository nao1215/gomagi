package schemata

import (
	"bytes"
	"fmt"
	"go/build/constraint"
	"go/version"
	"slices"
)

// raisedGo is the language version a rewritten file is raised to when its
// module declares an older one. The helpers are generic, which needs go1.18,
// and a //go:build line raises the version of its file only from go1.21.
const raisedGo = "go1.21"

// NeedsRaise reports whether the files of a module that declares goVersion,
// such as "1.16" or "" for a go.mod without a go line, must be raised to
// compile the rewritten sources.
func NeedsRaise(goVersion string) bool {
	if goVersion == "" {
		// The go command reads a go.mod without a go line as go 1.16.
		goVersion = "1.16"
	}
	return version.Compare("go"+goVersion, raisedGo) < 0
}

// Raise returns src, the content of the file at path, with its language
// version raised to go1.21 and its build constraint kept: the constraint
// lines of the header, in either syntax, are emptied in place, and a
// constraint line that requires go1.21 and the old constraint is put first.
// A line directive after it gives the original lines their numbers again.
func Raise(path string, src []byte) ([]byte, error) {
	var expr constraint.Expr = &constraint.TagExpr{Tag: raisedGo}
	var plus []constraint.Expr
	var goBuild constraint.Expr
	// Go accepts a byte order mark only as the first bytes of a file: it
	// goes before the header, and the constraint after it is the file's.
	bom := []byte("\xef\xbb\xbf")
	if !bytes.HasPrefix(src, bom) {
		bom = nil
	}
	out := bytes.Clone(src[len(bom):])
	inBlock := false
	for start := 0; start < len(out); {
		end := bytes.IndexByte(out[start:], '\n')
		if end < 0 {
			end = len(out) - start
		}
		line := bytes.TrimSpace(out[start : start+end])
		next := start + end + 1
		switch {
		case inBlock:
			inBlock = !bytes.Contains(line, []byte("*/"))
			start = next
			continue
		case bytes.HasPrefix(line, []byte("/*")):
			// A block comment, such as a license, may come before the
			// constraint lines.
			inBlock = !bytes.Contains(line[2:], []byte("*/"))
			start = next
			continue
		case len(line) > 0 && !bytes.HasPrefix(line, []byte("//")):
			// The header ends at the first line that is not a comment.
			start = len(out)
			continue
		}
		text := string(line)
		switch {
		case constraint.IsGoBuild(text), constraint.IsPlusBuild(text):
			e, err := constraint.Parse(text)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if constraint.IsGoBuild(text) {
				goBuild = e
			} else {
				plus = append(plus, e)
			}
			blank(out[start : start+end])
		}
		start = next
	}
	switch {
	case goBuild != nil:
		// With a //go:build line the go command ignores +build lines.
		expr = &constraint.AndExpr{X: expr, Y: goBuild}
	default:
		for _, e := range plus {
			expr = &constraint.AndExpr{X: expr, Y: e}
		}
	}
	header := fmt.Sprintf("//go:build %s\n\n//line %s:1\n", expr, path)
	return slices.Concat(bom, []byte(header), out), nil
}

// blank turns a comment line into an empty comment of the same length, so
// no byte offset after it moves.
func blank(line []byte) {
	i := bytes.Index(line, []byte("//"))
	for j := i + 2; j < len(line); j++ {
		line[j] = ' '
	}
}
