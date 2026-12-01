package main

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDouble(t *testing.T) {
	if Double(0) != 0 {
		t.Error("Double(0) is not 0")
	}
}

func TestBinary(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "builds")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "3").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "6" {
		t.Errorf("builds 3 printed %s, want 6", got)
	}
}
