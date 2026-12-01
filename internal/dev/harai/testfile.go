package harai

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// sharedTestFiles may sit in any package without a source file of the same
// name: they hold a package's examples, fuzz targets, benchmarks or tests
// that span several files.
var sharedTestFiles = map[string]bool{
	"example_test.go":   true,
	"fuzz_test.go":      true,
	"benchmark_test.go": true,
}

// testFiles reports test files under root named after no source file: name
// x_test.go tests x.go. A test of behavior that spans files goes in a
// *_integration_test.go file, and examples, fuzz targets and benchmarks in
// their shared files.
func testFiles(root string) ([]Finding, error) {
	var out []Finding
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
		name := d.Name()
		if !strings.HasSuffix(name, "_test.go") || sharedTestFiles[name] || strings.HasSuffix(name, "_integration_test.go") {
			return nil
		}
		source := strings.TrimSuffix(name, "_test.go") + ".go"
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), source)); err == nil {
			return nil
		}
		out = append(out, Finding{Check: TestFile, File: relative(root, path), Line: 1, Message: fmt.Sprintf("no %s next to it; name a test file after the source file it tests", source)})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	return out, nil
}
