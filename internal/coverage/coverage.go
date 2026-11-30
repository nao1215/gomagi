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
	"strconv"
	"strings"
)

// Executed holds the executed blocks of each file, by absolute path.
type Executed map[string][]Block

// Pos is a 1-based line and byte column.
type Pos struct {
	Line   int
	Column int
}

func (p Pos) compare(q Pos) int {
	return cmp.Or(cmp.Compare(p.Line, q.Line), cmp.Compare(p.Column, q.Column))
}

// Block is a counted source range, from Start to End inclusive.
type Block struct {
	Start Pos
	End   Pos
	// Ran reports that the block ran at least once.
	Ran bool
}

func (b Block) contains(p Pos) bool {
	return b.Start.compare(p) <= 0 && p.compare(b.End) <= 0
}

// Covers reports whether the code at p ran. A block is a run of statements
// without branches, so a position inside a counted block ran exactly when
// the block did. Some positions lie in no block, such as the condition of a
// case clause or the post statement of a for loop; for those the answer is
// whether the statement at anchor ran.
func (e Executed) Covers(file string, p, anchor Pos) bool {
	inBlock := false
	for _, b := range e[file] {
		if b.contains(p) {
			if b.Ran {
				return true
			}
			inBlock = true
		}
	}
	if inBlock {
		return false
	}
	for _, b := range e[file] {
		if b.Ran && b.contains(anchor) {
			return true
		}
	}
	return false
}

// Parse reads a profile written by -test.coverprofile. Only blocks of the
// package importPath, whose files live in dir, are kept.
func Parse(profile []byte, importPath, dir string) (Executed, error) {
	executed := Executed{}
	sc := bufio.NewScanner(bytes.NewReader(profile))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		text := sc.Text()
		if text == "" || strings.HasPrefix(text, "mode:") {
			continue
		}
		file, block, ok := strings.Cut(text, ":")
		if !ok {
			return nil, fmt.Errorf("coverage profile: malformed line %q", text)
		}
		if path.Dir(file) != importPath {
			continue
		}
		b, count, err := parseBlock(block)
		if err != nil {
			return nil, err
		}
		b.Ran = count > 0
		abs := filepath.Join(dir, path.Base(file))
		executed[abs] = append(executed[abs], b)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("coverage profile: %w", err)
	}
	return executed, nil
}

// parseBlock reads "startLine.startCol,endLine.endCol statements count".
func parseBlock(block string) (Block, int, error) {
	fields := strings.Fields(block)
	if len(fields) != 3 {
		return Block{}, 0, fmt.Errorf("coverage profile: malformed block %q", block)
	}
	from, to, ok := strings.Cut(fields[0], ",")
	if !ok {
		return Block{}, 0, fmt.Errorf("coverage profile: malformed range %q", fields[0])
	}
	start, err := parsePos(from)
	if err != nil {
		return Block{}, 0, err
	}
	end, err := parsePos(to)
	if err != nil {
		return Block{}, 0, err
	}
	count, err := strconv.Atoi(fields[2])
	if err != nil {
		return Block{}, 0, fmt.Errorf("coverage profile: malformed count %q", fields[2])
	}
	return Block{Start: start, End: end}, count, nil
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
