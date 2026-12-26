// Package coverage reads the text coverage profiles a test binary writes and
// answers which source positions a run executed.
package coverage

import (
	"bufio"
	"bytes"
	"cmp"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Executed holds the executed blocks of each file, by absolute path.
type Executed map[string][]span

// Pos is a 1-based line and byte column.
type Pos struct {
	Line   int
	Column int
}

func (p Pos) compare(q Pos) int {
	return cmp.Or(cmp.Compare(p.Line, q.Line), cmp.Compare(p.Column, q.Column))
}

// span is a counted source range, from Start to End inclusive.
type span struct {
	Start Pos
	End   Pos
	// Count is how many times the block ran; profiles written in set mode
	// record 1 for any number of runs.
	Count int64
}

func (b span) contains(p Pos) bool {
	return b.Start.compare(p) <= 0 && p.compare(b.End) <= 0
}

// Runs returns how many times the code at p ran. A block is a run of
// statements without branches, so a position inside a counted block ran as
// often as the block did. Some positions lie in no block, such as the
// condition of a case clause or the post statement of a for loop; for those
// the count is that of the block holding the statement at anchor.
func (e Executed) Runs(file string, p, anchor Pos) int64 {
	inBlock := false
	for i, b := range e[file] {
		if b.contains(p) {
			if b.Count > 0 {
				return b.Count + again(e[file][i+1:], b)
			}
			inBlock = true
		}
	}
	if inBlock {
		return 0
	}
	for i, b := range e[file] {
		if b.Count > 0 && b.contains(anchor) {
			return b.Count + again(e[file][i+1:], b)
		}
	}
	return 0
}

// again returns how often the block b ran by the counts in rest, where a
// process that the tests started wrote its own count of the block.
func again(rest []span, b span) int64 {
	var n int64
	for _, o := range rest {
		if o.Start == b.Start && o.End == b.End {
			n += o.Count
		}
	}
	return n
}

// FirstIn returns how many times the block that starts first between from
// and to, both included, ran; 0 when no block starts there. The first block
// of a loop body runs once per iteration, whether the compiler starts it at
// the opening brace or at the first statement.
func (e Executed) FirstIn(file string, from, to Pos) int64 {
	var first *span
	for i := range e[file] {
		b := &e[file][i]
		if from.compare(b.Start) <= 0 && b.Start.compare(to) <= 0 && (first == nil || b.Start.compare(first.Start) < 0) {
			first = b
		}
	}
	if first == nil {
		return 0
	}
	return first.Count
}

// Ran calls fn once for each block of file that ran, in source order. A
// block the profile lists more than once, as a child process's profile
// adds it again, counts once.
func (e Executed) Ran(file string, fn func(start, end Pos)) {
	blocks := slices.Clone(e[file])
	slices.SortFunc(blocks, func(a, b span) int { return cmp.Or(a.Start.compare(b.Start), a.End.compare(b.End)) })
	var last *span
	for i := range blocks {
		b := &blocks[i]
		if b.Count == 0 || (last != nil && last.Start == b.Start && last.End == b.End) {
			continue
		}
		fn(b.Start, b.End)
		last = b
	}
}

// locate returns the package and the path of the file that a profile names
// file. A package names its files by import path. A command built from
// named files, as go run main.go builds it, names them by their path, and
// byDir maps the directory of such a file to its package.
func locate(file string, dirs, byDir map[string]string) (importPath, abs string, ok bool) {
	if dir, ok := dirs[path.Dir(file)]; ok {
		return path.Dir(file), filepath.Join(dir, path.Base(file)), true
	}
	i := strings.LastIndexAny(file, `/\`)
	if i < 0 {
		return "", "", false
	}
	importPath, ok = byDir[file[:i]]
	return importPath, file, ok
}

// Parse reads a profile written by -test.coverprofile. Only blocks of the
// package importPath, whose files live in dir, are kept.
func Parse(profile []byte, importPath, dir string) (Executed, error) {
	each, err := ParseEach(profile, map[string]string{importPath: dir})
	return each[importPath], err
}

// ParseEach reads a profile written by -test.coverprofile once for several
// packages: dirs maps the import path of each to the directory of its
// files. It returns what ran of each, by import path; a package with no
// block in the profile maps to an empty Executed.
func ParseEach(profile []byte, dirs map[string]string) (map[string]Executed, error) {
	each := make(map[string]Executed, len(dirs))
	for importPath := range dirs {
		each[importPath] = Executed{}
	}
	byDir := make(map[string]string, len(dirs))
	for importPath, dir := range dirs {
		byDir[dir] = importPath
	}
	sc := bufio.NewScanner(bytes.NewReader(profile))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		text := sc.Text()
		if text == "" || strings.HasPrefix(text, "mode:") {
			continue
		}
		// The block follows the last colon: a path on Windows has one of
		// its own.
		i := strings.LastIndexByte(text, ':')
		if i < 0 {
			return nil, fmt.Errorf("coverage profile: malformed line %q", text)
		}
		file, block := text[:i], text[i+1:]
		// A block of another package, or a name that is no Go file, such as
		// "p/." from a damaged profile, is not one of the packages' files.
		importPath, abs, ok := locate(file, dirs, byDir)
		if !ok || !strings.HasSuffix(file, ".go") {
			continue
		}
		b, count, err := parseBlock(block)
		if err != nil {
			return nil, err
		}
		b.Count = count
		executed := each[importPath]
		executed[abs] = append(executed[abs], b)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("coverage profile: %w", err)
	}
	return each, nil
}

// parseBlock reads "startLine.startCol,endLine.endCol statements count".
func parseBlock(block string) (span, int64, error) {
	fields := strings.Fields(block)
	if len(fields) != 3 {
		return span{}, 0, fmt.Errorf("coverage profile: malformed block %q", block)
	}
	from, to, ok := strings.Cut(fields[0], ",")
	if !ok {
		return span{}, 0, fmt.Errorf("coverage profile: malformed range %q", fields[0])
	}
	start, err := parsePos(from)
	if err != nil {
		return span{}, 0, err
	}
	end, err := parsePos(to)
	if err != nil {
		return span{}, 0, err
	}
	count, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil {
		return span{}, 0, fmt.Errorf("coverage profile: malformed count %q", fields[2])
	}
	return span{Start: start, End: end}, count, nil
}

func parsePos(s string) (Pos, error) {
	line, col, ok := strings.Cut(s, ".")
	l, err := strconv.Atoi(line)
	if err != nil || !ok {
		return Pos{}, fmt.Errorf("coverage profile: malformed position %q", s)
	}
	c, err := strconv.Atoi(col)
	if err != nil {
		return Pos{}, fmt.Errorf("coverage profile: malformed position %q", s)
	}
	return Pos{Line: l, Column: c}, nil
}
