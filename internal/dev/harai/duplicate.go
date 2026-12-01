package harai

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// duplicateOptions bounds what counts as a duplicate.
type duplicateOptions struct {
	// Statements is how many consecutive statements a window holds.
	Statements int
	// Tokens is the fewest tokens a window must hold to be compared, so that
	// short idioms such as an error check are not reported.
	Tokens int
}

// defaultDuplicate is the bound make lint uses.
var defaultDuplicate = duplicateOptions{Statements: 4, Tokens: 60}

type window struct {
	file      string
	startLine int
	endLine   int
}

// findDuplicates reports runs of consecutive statements in the non-test Go files
// under root that appear again elsewhere once identifiers and literals are
// replaced by placeholders. Each repeated run is reported once, at its later
// copy, naming the earlier one.
func findDuplicates(root string, o duplicateOptions) ([]Finding, error) {
	files, err := sourceFiles(root)
	if err != nil {
		return nil, err
	}
	d := &duplicates{opts: o, seen: map[string]window{}, reported: map[string]window{}}
	for _, path := range files {
		if err := d.file(root, path); err != nil {
			return nil, err
		}
	}
	return d.out, nil
}

// duplicates is the state of one findDuplicates run: the first place each
// normalized window was seen, and the last report per pair of files.
type duplicates struct {
	opts     duplicateOptions
	seen     map[string]window
	reported map[string]window
	out      []Finding
}

func (d *duplicates) file(root, path string) error {
	src, err := os.ReadFile(path) // #nosec G304 -- a source file of the module under check.
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	rel := relative(root, path)
	for _, list := range statementLists(file) {
		for i := 0; i+d.opts.Statements <= len(list); i++ {
			if onlyCalls(list[i : i+d.opts.Statements]) {
				continue
			}
			first, last := list[i], list[i+d.opts.Statements-1]
			key, n := normalize(fset, src, first.Pos(), last.End())
			if n < d.opts.Tokens {
				continue
			}
			d.window(key, window{file: rel, startLine: fset.Position(first.Pos()).Line, endLine: fset.Position(last.End()).Line})
		}
	}
	return nil
}

// window records w under key and reports it when key was seen elsewhere.
func (d *duplicates) window(key string, w window) {
	earlier, dup := d.seen[key]
	if !dup {
		d.seen[key] = w
		return
	}
	if overlaps(earlier, w) || extends(d.reported, earlier, w) {
		return
	}
	d.reported[earlier.file+":"+w.file] = w
	d.out = append(d.out, Finding{
		Check: Duplicate, File: w.file, Line: w.startLine,
		Message: fmt.Sprintf("lines %d-%d repeat %s:%d-%d; share one implementation", w.startLine, w.endLine, earlier.file, earlier.startLine, earlier.endLine),
	})
}

// onlyCalls reports whether every statement is a bare call. A run of calls
// that differ only in their arguments, such as flag definitions, is a
// declarative list rather than logic to share.
func onlyCalls(stmts []ast.Stmt) bool {
	for _, st := range stmts {
		if _, ok := st.(*ast.ExprStmt); !ok {
			return false
		}
	}
	return true
}

// extends reports whether w continues a duplicate already reported between
// the same two files, so a long copy is reported once and not per window.
func extends(reported map[string]window, earlier, w window) bool {
	prev, ok := reported[earlier.file+":"+w.file]
	if !ok {
		return false
	}
	return w.startLine <= prev.endLine+1 && w.file == prev.file
}

func overlaps(a, b window) bool {
	return a.file == b.file && a.startLine <= b.endLine && b.startLine <= a.endLine
}

// statementLists returns every statement list of file: blocks and the
// bodies of case and select clauses.
func statementLists(file *ast.File) [][]ast.Stmt {
	var lists [][]ast.Stmt
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BlockStmt:
			lists = append(lists, n.List)
		case *ast.CaseClause:
			lists = append(lists, n.Body)
		case *ast.CommClause:
			lists = append(lists, n.Body)
		}
		return true
	})
	return lists
}

// normalize returns the tokens of src between from and to with every
// identifier and literal replaced by its class, and how many tokens there are.
func normalize(fset *token.FileSet, src []byte, from, to token.Pos) (string, int) {
	start, end := fset.Position(from).Offset, fset.Position(to).Offset
	var s scanner.Scanner
	file := token.NewFileSet().AddFile("", -1, end-start)
	s.Init(file, src[start:end], nil, 0)
	var b strings.Builder
	n := 0
	for {
		_, tok, _ := s.Scan()
		if tok == token.EOF {
			break
		}
		n++
		switch {
		case tok == token.IDENT:
			b.WriteString("I ")
		case tok.IsLiteral():
			b.WriteString("L ")
		default:
			b.WriteString(tok.String())
			b.WriteByte(' ')
		}
	}
	return b.String(), n
}

// sourceFiles lists the non-test Go files of the module at root, skipping
// testdata and nested modules.
func sourceFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".") || hasGoMod(path)) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	return files, nil
}

func hasGoMod(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil
}

func relative(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}
