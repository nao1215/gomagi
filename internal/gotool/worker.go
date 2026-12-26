package gotool

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// WorkerRequest is one run of a Worker: the top-level test to run, the
// environment to set for it and the variables an earlier run set that it
// does not.
type WorkerRequest struct {
	Test  string
	Set   []string
	Unset []string
	// Log, when set, is where the run logs what its tests read, as under
	// -test.testlogfile; ReadServedLog reads it.
	Log string `json:",omitempty"`
}

// Worker is a test binary kept running that runs one top-level test per
// request, so a run does not pay for starting the process and initializing
// the package. The binary serves when the variable named by its serve
// variable holds the worker's token; see schemata.ServeFile.
type Worker struct {
	cmd        *exec.Cmd
	g          *group
	in         *os.File
	token      string
	tmp        string
	removeTemp func()
	stop       context.CancelFunc
	// ends receives each run's last line. exited is closed once the
	// process ended, and done once its output was read as well, which a
	// process it started may hold open; waitErr and readErr hold what
	// ending it returned.
	ends    chan []byte
	exited  chan struct{}
	done    chan struct{}
	waitErr error
	readErr error
	// over and killErr are what the memory watch found and what its kill
	// returned. The process may end, and its run be reported, between the
	// kill and the return, so overMu covers both.
	overMu  sync.Mutex
	over    bool
	killErr error
	// out holds the output of the run under way.
	out   *limitedBuffer
	outMu chan struct{}
	// outR is the read end of the output, which a process the run could
	// not find may hold open after the worker ended.
	outR *os.File
	runs int
}

// StartWorker starts r.Bin serving, with r.Env and r.Args, in r.Dir, under
// a temporary directory of its own in r.TempRoot, its memory watched
// against r.Memory. serve names the variable that holds the token.
func StartWorker(ctx context.Context, r Run, serve string) (*Worker, error) {
	goroot, err := goRoot(ctx, r.Dir)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, r.Bin, r.Args...) // #nosec G204 -- r.Bin is a test binary gomagi compiled.
	cmd.Dir = r.Dir
	token := "gomagi-done-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	cmd.Env = append(inherited(goroot), r.Env...)
	cmd.Env = append(cmd.Env, serve+"="+token)
	if r.Dir != "" {
		cmd.Env = append(cmd.Env, "PWD="+r.Dir)
	}
	tmp, removeTemp, err := privateTemp(cmd, r.TempRoot)
	if err != nil {
		stop()
		return nil, fmt.Errorf("create a temporary directory for %s: %w", r.Bin, err)
	}
	cmd.WaitDelay = time.Second
	g := newGroup(cmd)
	reqR, in, outR, outW, err := workerPipes()
	if err != nil {
		stop()
		removeTemp()
		return nil, err
	}
	// The requests go on descriptor 3; the tests' standard input stays
	// empty, as in a process of their own.
	cmd.ExtraFiles = []*os.File{reqR}
	cmd.Stdout, cmd.Stderr = outW, outW
	w := &Worker{
		cmd: cmd, g: g, in: in, token: token, tmp: tmp, removeTemp: removeTemp, stop: stop,
		ends: make(chan []byte, 1), exited: make(chan struct{}), done: make(chan struct{}),
		out: &limitedBuffer{limit: maxOutput}, outMu: make(chan struct{}, 1), outR: outR,
	}
	if err := cmd.Start(); err != nil {
		w.abandon()
		return nil, errors.Join(fmt.Errorf("start %s: %w", r.Bin, err), outR.Close(), outW.Close(), reqR.Close(), in.Close())
	}
	// The process holds its own copies of these ends.
	if err := errors.Join(outW.Close(), reqR.Close()); err != nil {
		w.abandon()
		return nil, errors.Join(err, g.kill(), cmd.Wait(), outR.Close(), in.Close())
	}
	if err := g.started(); err != nil {
		w.abandon()
		return nil, errors.Join(err, g.kill(), cmd.Wait(), outR.Close(), in.Close())
	}
	go watchMemory(ctx, cmd.Process.Pid, r.Memory, func() {
		w.overMu.Lock()
		defer w.overMu.Unlock()
		w.over = true
		w.killErr = g.kill()
	})
	go func() {
		w.waitErr = cmd.Wait()
		close(w.exited)
	}()
	go w.read(outR)
	return w, nil
}

// abandon releases what a worker that did not start holds.
func (w *Worker) abandon() {
	w.stop()
	w.removeTemp()
	w.g.close()
}

// workerPipes returns the pipe of the requests and the pipe of the output,
// each as its read and its write end.
func workerPipes() (reqR, reqW, outR, outW *os.File, err error) {
	reqR, reqW, err = os.Pipe()
	if err != nil {
		return nil, nil, nil, nil, err
	}
	outR, outW, err = os.Pipe()
	if err != nil {
		return nil, nil, nil, nil, errors.Join(err, reqR.Close(), reqW.Close())
	}
	return reqR, reqW, outR, outW, nil
}

// read copies the process's output into the run under way and hands on the
// line that ends each run, until the output ends with the process.
func (w *Worker) read(r *os.File) {
	defer close(w.done)
	br := bufio.NewReader(r)
	marker := []byte(w.token + " ")
	for {
		line, err := br.ReadBytes('\n')
		if rest, ok := bytes.CutPrefix(line, marker); ok {
			w.ends <- bytes.TrimSpace(rest)
		} else if len(line) > 0 {
			w.outMu <- struct{}{}
			w.out.add(line)
			<-w.outMu
		}
		if err != nil {
			w.readErr = r.Close()
			<-w.exited
			return
		}
	}
}

// Run runs req within timeout and returns its result, how often the active
// mutant ran, and whether the worker is still alive. A worker that died,
// for a test that panicked, ended the process or ran out of time or
// memory, reports the run as a process that ended so would have, and must
// be closed.
func (w *Worker) Run(ctx context.Context, req WorkerRequest, timeout time.Duration) (Result, int64, bool, error) {
	w.outMu <- struct{}{}
	w.out = &limitedBuffer{limit: maxOutput}
	<-w.outMu
	line, err := json.Marshal(req)
	if err != nil {
		return Result{}, 0, false, err
	}
	w.runs++
	mark := markSched(w.cmd.Process.Pid)
	start := time.Now()
	if _, err := w.in.Write(append(line, '\n')); err != nil {
		// The worker ended before this run. A process it left can hold
		// its output open, as after a run that ended it.
		if err := w.drain(); err != nil {
			return Result{}, 0, false, err
		}
		return w.ended(start, false)
	}
	limit := time.NewTimer(timeout)
	defer limit.Stop()
	select {
	case end := <-w.ends:
		return w.finished(start, end)
	case <-w.done:
		return w.ended(start, false)
	case <-w.exited:
		// The output stays open while a process the tests started holds
		// it. Execute gives such a process as long before it stops it.
		if err := w.drain(); err != nil {
			return Result{}, 0, false, err
		}
		// A process that ended after its run ended it, as before.
		select {
		case end := <-w.ends:
			return w.finished(start, end)
		default:
			return w.ended(start, false)
		}
	case <-limit.C:
		ran, waited, known := schedSince(w.cmd.Process.Pid, mark)
		if err := errors.Join(w.g.kill(), w.drain()); err != nil {
			return Result{}, 0, false, err
		}
		res, hits, alive, err := w.ended(start, true)
		if known {
			res.Ran, res.Waited, res.WaitedKnown = ran, waited, true
		}
		return res, hits, alive, err
	case <-ctx.Done():
		err := errors.Join(w.g.kill(), w.drain())
		return Result{}, 0, false, errors.Join(ctx.Err(), err)
	}
}

// drain waits for the output of a worker that ended or was killed to end.
// A process the tests started in a group of its own holds the output open
// and outlives the group, so one still there after the delay Execute
// gives such a process is stopped by its temporary directory.
func (w *Worker) drain() error {
	select {
	case <-w.done:
		return nil
	case <-time.After(w.cmd.WaitDelay):
	}
	if err := stopLeftovers(w.g, w.tmp); err != nil {
		return err
	}
	return w.settle()
}

// settle waits for the output of a worker that was stopped to end. A
// process that left the worker's group and dropped its environment is not
// among the leftovers and keeps the output open, so past the delay of a
// process of its own the reading ends without it.
func (w *Worker) settle() error {
	select {
	case <-w.done:
		return nil
	case <-time.After(w.cmd.WaitDelay):
	}
	err := w.outR.SetReadDeadline(time.Now())
	if errors.Is(err, os.ErrClosed) {
		err = nil
	}
	<-w.done
	return err
}

// finished reports a run that ended with the line end: its exit code and
// the hits of the active mutant.
func (w *Worker) finished(start time.Time, end []byte) (Result, int64, bool, error) {
	fields := strings.Fields(string(end))
	if len(fields) != 2 {
		return Result{}, 0, false, fmt.Errorf("unexpected end of a run of %s: %q", w.cmd.Path, end)
	}
	code, err1 := strconv.Atoi(fields[0])
	hits, err2 := strconv.ParseInt(fields[1], 10, 64)
	if err := errors.Join(err1, err2); err != nil {
		return Result{}, 0, false, err
	}
	out, reports := w.output()
	res := Result{
		Passed: code == 0, ExitCode: code, Elapsed: time.Since(start), Output: out,
		Failed: reported(reports, failLine), Skipped: reported(reports, skipLine),
	}
	return res, hits, true, nil
}

// ended reports a run whose process ended, as Execute would.
func (w *Worker) ended(start time.Time, timedOut bool) (Result, int64, bool, error) {
	<-w.done
	out, reports := w.output()
	res := Result{Elapsed: time.Since(start), Failed: reported(reports, failLine), Skipped: reported(reports, skipLine), Hung: hung(reports), Output: out}
	w.overMu.Lock()
	over, killErr := w.over, w.killErr
	w.overMu.Unlock()
	res, err := settle(res, w.cmd.Path, w.cmd, w.waitErr, over, timedOut, killErr)
	return res, 0, false, errors.Join(err, w.readErr)
}

// output returns what the run under way printed so far, and the lines of
// it that report results; see limitedBuffer.reports.
func (w *Worker) output() (out, reports []byte) {
	w.outMu <- struct{}{}
	defer func() { <-w.outMu }()
	return bytes.Clone(w.out.Bytes()), w.out.reports()
}

// Runs returns how many runs the worker started.
func (w *Worker) Runs() int { return w.runs }

// Close ends the worker and what it left running. The binary ends by
// itself once its requests end; one that does not within a second is
// killed with its process group.
func (w *Worker) Close() error {
	err := w.in.Close()
	select {
	case <-w.done:
	case <-time.After(time.Second):
	}
	err = errors.Join(err, stopLeftovers(w.g, w.tmp), w.settle())
	w.stop()
	w.g.close()
	w.removeTemp()
	return err
}
