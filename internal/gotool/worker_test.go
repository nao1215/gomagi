package gotool

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

// servingMain is a TestMain that serves as schemata.ServeFile's does,
// without the mutant runtime: its runs end with 0 hits.
const servingMain = `package p

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	token := os.Getenv("SERVE")
	flag.Parse()
	in := bufio.NewReader(os.NewFile(3, "requests"))
	out := os.Stdout
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			os.Exit(0)
		}
		var req struct{ Test string; Set, Unset []string }
		if err := json.Unmarshal(line, &req); err != nil {
			os.Exit(2)
		}
		for _, k := range req.Unset {
			os.Unsetenv(k)
		}
		for _, kv := range req.Set {
			k, v, _ := strings.Cut(kv, "=")
			os.Setenv(k, v)
		}
		flag.Set("test.run", "^"+regexp.QuoteMeta(req.Test)+"$")
		code := m.Run()
		fmt.Fprintf(out, "\n%s %d 0\n", token, code)
	}
}
`

const servedTests = `package p

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPass(t *testing.T) { t.Log("passing") }

func TestFail(t *testing.T) { t.Fatal("failing") }

func TestEnv(t *testing.T) {
	if os.Getenv("X") != "1" {
		t.Fatal("X is not 1")
	}
}

func TestPWD(t *testing.T) {
	want, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("PWD"); got != want {
		t.Fatalf("PWD = %q, want the working directory %q", got, want)
	}
}

func TestStdin(t *testing.T) {
	if b, err := io.ReadAll(os.Stdin); err != nil || len(b) != 0 {
		t.Fatalf("standard input held %q, %v", b, err)
	}
}

func TestPanic(t *testing.T) { panic("boom") }

func TestNoisy(t *testing.T) {
	fmt.Print(strings.Repeat("noise\n", 2<<20/6))
	t.Fatal("failing")
}

func TestSleep(t *testing.T) { time.Sleep(time.Minute) }
`

// TestWorkerRunsOneTestPerRequest drives a serving binary through passing,
// failing and environment-dependent runs, then through a panic and a run
// out of time, each of which ends the process.
func TestWorkerRunsOneTestPerRequest(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("a process started on Windows cannot inherit descriptor 3")
	}
	dir := writeTree(t, map[string]string{
		"go.mod":       "module example.com/p\n\ngo 1.26\n",
		"p.go":         "package p\n",
		"main_test.go": servingMain,
		"p_test.go":    servedTests,
	})
	bin := filepath.Join(t.TempDir(), "p.test")
	if err := BuildTest(context.Background(), BuildOptions{ModuleDir: dir, ImportPath: "example.com/p", Output: bin}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	start := func() *Worker {
		w, err := StartWorker(ctx, Run{Bin: bin, Dir: dir, Args: []string{"-test.count=1"}, TempRoot: t.TempDir()}, "SERVE")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := w.Close(); err != nil {
				t.Error(err)
			}
		})
		return w
	}
	w := start()
	steps := []struct {
		req    WorkerRequest
		passed bool
		failed []string
	}{
		{WorkerRequest{Test: "TestPass"}, true, nil},
		{WorkerRequest{Test: "TestFail"}, false, []string{"TestFail"}},
		{WorkerRequest{Test: "TestPass"}, true, nil},
		{WorkerRequest{Test: "TestEnv"}, false, []string{"TestEnv"}},
		{WorkerRequest{Test: "TestEnv", Set: []string{"X=1"}}, true, nil},
		{WorkerRequest{Test: "TestEnv", Unset: []string{"X"}}, false, []string{"TestEnv"}},
		{WorkerRequest{Test: "TestPWD"}, true, nil},
		{WorkerRequest{Test: "TestStdin"}, true, nil},
		// More than the output kept comes before the failure.
		{WorkerRequest{Test: "TestNoisy"}, false, []string{"TestNoisy"}},
	}
	for _, s := range steps {
		res, _, alive, err := w.Run(ctx, s.req, time.Minute)
		if err != nil || !alive {
			t.Fatalf("%+v: alive %v, %v\n%s", s.req, alive, err, res.Output)
		}
		if res.Passed != s.passed || !slices.Equal(res.Failed, s.failed) {
			t.Errorf("%+v: passed %v, failed %v; want %v, %v\n%.2000s", s.req, res.Passed, res.Failed, s.passed, s.failed, res.Output)
		}
	}
	if w.Runs() != len(steps) {
		t.Errorf("%d runs, want %d", w.Runs(), len(steps))
	}
	res, _, alive, err := w.Run(ctx, WorkerRequest{Test: "TestPanic"}, time.Minute)
	if err != nil || alive || res.Passed || res.TimedOut {
		t.Errorf("a panic: alive %v, passed %v, timed out %v, %v", alive, res.Passed, res.TimedOut, err)
	}
	res, _, alive, err = start().Run(ctx, WorkerRequest{Test: "TestSleep"}, 200*time.Millisecond)
	if err != nil || alive || !res.TimedOut {
		t.Errorf("a run out of time: alive %v, timed out %v, %v", alive, res.TimedOut, err)
	}
}

// TestWorkerThatEndedIsNotTimedOutByAChildItLeft: a test that started a
// process and then ended the worker, as one that panics does, leaves the
// process holding the worker's output. The run ended with the worker, with
// its exit status, and did not wait for the time limit.
func TestWorkerThatEndedIsNotTimedOutByAChildItLeft(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in worker is a shell script")
	}
	ctx := context.Background()
	w, err := StartWorker(ctx, Run{Bin: "/bin/sh", Dir: t.TempDir(), Args: []string{"-c", `read -r req <&3; sleep 30 & exit 1`}, TempRoot: t.TempDir()}, "SERVE")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	res, _, alive, err := w.Run(ctx, WorkerRequest{Test: "TestX"}, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res.TimedOut || res.Passed || res.ExitCode != 1 || alive {
		t.Errorf("timed out %v, passed %v, exit code %d, alive %v; want a run that ended with status 1", res.TimedOut, res.Passed, res.ExitCode, alive)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the run took %s, as long as the child the worker left", took)
	}
	if err := w.Close(); err != nil {
		t.Error(err)
	}
}

// TestWorkerThatEndedBeforeARequestDoesNotWaitForAChildItLeft: a worker
// that ended between two runs, as one whose goroutine panics late does,
// can leave a process holding its output. The request that finds the
// worker gone ends then and does not wait for that process.
func TestWorkerThatEndedBeforeARequestDoesNotWaitForAChildItLeft(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in worker is a shell script")
	}
	ctx := context.Background()
	w, err := StartWorker(ctx, Run{Bin: "/bin/sh", Dir: t.TempDir(), Args: []string{"-c", `exec 3<&-; sleep 30 & exit 1`}, TempRoot: t.TempDir()}, "SERVE")
	if err != nil {
		t.Fatal(err)
	}
	<-w.exited
	start := time.Now()
	res, _, alive, err := w.Run(ctx, WorkerRequest{Test: "TestX"}, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed || alive {
		t.Errorf("passed %v, alive %v; want a run that ended with its worker", res.Passed, alive)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the run took %s, as long as the child the worker left", took)
	}
	if err := w.Close(); err != nil {
		t.Error(err)
	}
}

// TestWorkerStoppedDoesNotWaitForAChildInAnotherGroup: a test that started
// a process in a session of its own and then ran out of time, or was
// interrupted, leaves that process holding the worker's output after the
// worker's group is killed. The run ends then, and does not wait for the
// process to end by itself.
func TestWorkerStoppedDoesNotWaitForAChildInAnotherGroup(t *testing.T) {
	t.Parallel()
	setsid, err := exec.LookPath("setsid")
	if err != nil || runtime.GOOS != "linux" {
		t.Skip("needs setsid, and finds the child by its environment as Linux lets it")
	}
	script := `read -r req <&3; ` + setsid + ` sleep 30 & sleep 60`
	start := func() *Worker {
		t.Helper()
		w, err := StartWorker(context.Background(), Run{Bin: "/bin/sh", Dir: t.TempDir(), Args: []string{"-c", script}, TempRoot: t.TempDir()}, "SERVE")
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	t.Run("out of time", func(t *testing.T) {
		t.Parallel()
		w, began := start(), time.Now()
		res, _, alive, err := w.Run(context.Background(), WorkerRequest{Test: "TestX"}, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if !res.TimedOut || alive {
			t.Errorf("timed out %v, alive %v; want a run that ran out of time", res.TimedOut, alive)
		}
		if took := time.Since(began); took > 15*time.Second {
			t.Errorf("the run took %s, as long as the child it left", took)
		}
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	t.Run("interrupted", func(t *testing.T) {
		t.Parallel()
		w, began := start(), time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if _, _, _, err := w.Run(ctx, WorkerRequest{Test: "TestX"}, time.Minute); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Run = %v, want the end of the context", err)
		}
		if took := time.Since(began); took > 15*time.Second {
			t.Errorf("the run took %s, as long as the child it left", took)
		}
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
}

// TestWorkerStoppedDoesNotWaitForAChildItCannotFind: a child in a session
// of its own that dropped its environment is not found by the temporary
// directory, and holds the worker's output open all the same. The wait for
// that output has an end.
func TestWorkerStoppedDoesNotWaitForAChildItCannotFind(t *testing.T) {
	t.Parallel()
	setsid, err := exec.LookPath("setsid")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("needs setsid")
	}
	script := `read -r req <&3; env -i ` + setsid + ` sleep 40 & sleep 60`
	w, err := StartWorker(context.Background(), Run{Bin: "/bin/sh", Dir: t.TempDir(), Args: []string{"-c", script}, TempRoot: t.TempDir()}, "SERVE")
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	res, _, alive, err := w.Run(context.Background(), WorkerRequest{Test: "TestX"}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !res.TimedOut || alive {
		t.Errorf("timed out %v, alive %v; want a run that ran out of time", res.TimedOut, alive)
	}
	if err := w.Close(); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("the run took %s, as long as the child it left", took)
	}
}
