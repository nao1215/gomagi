package gotool

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TestLog is what a test binary logged under -test.testlogfile, the log go
// test keys its cache on: the environment variables the tests looked up,
// and the files and directories they opened or looked at, by absolute path
// in the order they appeared.
type TestLog struct {
	Getenv []string
	Open   []string
	Stat   []string
}

// testLogHeader starts the log a test binary writes.
const testLogHeader = "# test log\n"

// ReadTestLog reads the log at path that a test binary run in dir wrote.
// Relative paths resolve against dir, or against the directory of the last
// chdir line before them. An unfinished last line is left out.
func ReadTestLog(path, dir string) (TestLog, error) {
	return readTestLog(path, dir, true)
}

// ReadServedLog reads the log a run served by a Worker wrote at path,
// which has the header only when it is the first log of its process: the
// testing package writes it once.
func ReadServedLog(path, dir string) (TestLog, error) {
	return readTestLog(path, dir, false)
}

func readTestLog(path, dir string, header bool) (TestLog, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- the log is in gomagi's work directory.
	if err != nil {
		return TestLog{}, fmt.Errorf("read test log: %w", err)
	}
	body, found := bytes.CutPrefix(b, []byte(testLogHeader))
	if header && !found {
		return TestLog{}, fmt.Errorf("%s is not a test log", path)
	}
	// A process stopped while it wrote can leave its last line unfinished.
	if i := bytes.LastIndexByte(body, '\n'); i < len(body)-1 {
		body = body[:i+1]
	}
	var log TestLog
	pwd := dir
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		op, name, ok := strings.Cut(sc.Text(), " ")
		if !ok {
			return TestLog{}, fmt.Errorf("malformed test log line %q", sc.Text())
		}
		if (op == "open" || op == "stat") && !filepath.IsAbs(name) {
			name = filepath.Join(pwd, name)
		}
		switch op {
		case "getenv":
			log.Getenv = append(log.Getenv, name)
		case "chdir":
			pwd = name
		case "open":
			log.Open = append(log.Open, name)
		case "stat":
			log.Stat = append(log.Stat, name)
		default:
			return TestLog{}, fmt.Errorf("unknown test log action %q", op)
		}
	}
	if err := sc.Err(); err != nil {
		return TestLog{}, fmt.Errorf("read test log: %w", err)
	}
	return log, nil
}
