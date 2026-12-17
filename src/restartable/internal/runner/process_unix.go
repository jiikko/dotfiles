//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package runner

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type processResult struct {
	Code     int
	Err      error
	reapedAt time.Time
}

type process struct {
	cmd       *exec.Cmd
	pid       int
	finished  atomic.Bool
	result    processResult
	done      chan struct{}
	reader    *os.File
	outputEnd chan struct{}
	closeOnce sync.Once
}

type serializedReader struct {
	mu     sync.Mutex
	reader io.Reader
}

func (r *serializedReader) Read(data []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reader.Read(data)
}

func startProcess(argv []string, shell bool, env []string, stdin io.Reader, sink *logSink, stdinIsTerminal bool) (*process, error) {
	if len(argv) == 0 {
		return nil, errors.New("empty command")
	}
	var cmd *exec.Cmd
	if shell {
		cmd = exec.Command("/bin/sh", "-c", argv[0])
	} else {
		cmd = exec.Command(argv[0], argv[1:]...)
	}
	cmd.Env = env
	if stdinIsTerminal {
		devNull, err := os.Open(os.DevNull)
		if err != nil {
			return nil, fmt.Errorf("open child stdin: %w", err)
		}
		cmd.Stdin = devNull
		defer func() { _ = devNull.Close() }()
	} else {
		cmd.Stdin = stdin
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = w
	cmd.Stderr = w
	if err := cmd.Start(); err != nil {
		_ = r.Close()
		_ = w.Close()
		return nil, err
	}
	_ = w.Close()
	p := &process{cmd: cmd, pid: cmd.Process.Pid, done: make(chan struct{}), reader: r, outputEnd: make(chan struct{})}
	go func() {
		defer close(p.outputEnd)
		defer p.closeOutput()
		sink.CopyFrom(p.reader)
	}()
	go func() {
		err := cmd.Wait()
		result := processResult{Code: processExitCode(cmd.ProcessState, err), Err: err, reapedAt: time.Now()}
		p.result = result
		p.finished.Store(true)
		close(p.done)
	}()
	return p, nil
}

// wait returns the stored result after the broadcast close. Multiple actor
// paths can wait for the same process without consuming one another's result.
func (p *process) wait() processResult {
	<-p.done
	return p.result
}

// settled reports that the leader was reaped, its output copy ended, and its
// process group is empty. Forced shutdown and output drain have nothing left to
// do for such a record. An empty group cannot be rejoined, so a later group
// with the same id is an unrelated process reusing the pid; keeping the record
// would only let forced shutdown signal it.
func (p *process) settled() bool {
	if !p.finished.Load() {
		return false
	}
	select {
	case <-p.outputEnd:
	default:
		return false
	}
	return !groupExists(p.pid)
}

func (p *process) closeOutput() { p.closeOnce.Do(func() { _ = p.reader.Close() }) }

func processExitCode(state *os.ProcessState, err error) int {
	if state == nil {
		return 1
	}
	if status, ok := state.Sys().(syscall.WaitStatus); ok {
		if status.Signaled() {
			return 128 + int(status.Signal())
		}
		return status.ExitStatus()
	}
	if err == nil {
		return 0
	}
	return 1
}

func signalGroup(pid int, signal syscall.Signal) error {
	if pid <= 0 {
		return nil
	}
	err := syscall.Kill(-pid, signal)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

func groupExists(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(-pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
