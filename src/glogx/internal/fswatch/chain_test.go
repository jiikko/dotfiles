package fswatch_test

import (
	"errors"
	"io/fs"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/fsnotify/fsnotify"

	"glogx/internal/fswatch"
	"oplog"
)

type errWatcher struct {
	addErr error
	fswatch.DirWatcher
	errs   chan error
	events chan fsnotify.Event
}

func (w errWatcher) Errors() <-chan error { return w.errs }

func (w errWatcher) Events() <-chan fsnotify.Event { return w.events }

func (w errWatcher) Add(string) error { return w.addErr }

func captureLog(t *testing.T) *[]string {
	t.Helper()
	var lines []string
	oplog.StartTo(func(line string) { lines = append(lines, line) })
	t.Cleanup(func() { oplog.StartTo(nil) })
	return &lines
}

func TestWatchErrorsAreLogged(t *testing.T) {
	logged := captureLog(t)
	w := errWatcher{errs: make(chan error, 2), events: make(chan fsnotify.Event)}
	w.errs <- errors.New("overflow-1") // イベント待ちの間
	w.errs <- errors.New("overflow-2") // 静まるのを待つ間
	c := fswatch.Chain{W: w}
	closed := false
	c.EventCmd(50*time.Millisecond, func() func(bool) tea.Msg {
		return func(v bool) tea.Msg { closed = v; return nil }
	})()
	all := strings.Join(*logged, "\n")
	if closed || len(*logged) != 2 || !strings.Contains(all, "overflow-1") || !strings.Contains(all, "overflow-2") {
		t.Fatalf("closed=%v ログ = %q", closed, *logged)
	}
}

func TestWatcherCreationFailureIsLogged(t *testing.T) {
	logged := captureLog(t)
	prev := fswatch.NewDirWatcher
	fswatch.NewDirWatcher = func() (fswatch.DirWatcher, error) { return nil, errors.New("too many open files") }
	t.Cleanup(func() { fswatch.NewDirWatcher = prev })
	var c fswatch.Chain
	if c.EnsureWatcher() || len(*logged) != 1 || !strings.Contains((*logged)[0], "too many open files") {
		t.Fatalf("ログ = %q", *logged)
	}
}

func TestAddFailureIsLoggedExceptMissingDir(t *testing.T) {
	logged := captureLog(t)
	for _, err := range []error{nil, &fs.PathError{Op: "open", Path: "/r/refs/tags", Err: syscall.ENOENT}, &fs.PathError{Op: "lstat", Path: "/r/refs/heads/a/b", Err: syscall.ENOTDIR}, syscall.EMFILE} {
		c := fswatch.Chain{W: errWatcher{addErr: err}}
		c.Add("/r")
	}
	if len(*logged) != 1 || !strings.Contains((*logged)[0], `"too many open files" id="/r"`) {
		t.Fatalf("ログ = %q", *logged)
	}
}

// 静まるのを待つ間に watcher が閉じても落ちない (Errors の閉じたチャネルは nil を返す)。
func TestClosedErrorsWhileDrainingIsQuiet(t *testing.T) {
	logged := captureLog(t)
	w := errWatcher{errs: make(chan error, 1), events: make(chan fsnotify.Event)}
	w.errs <- errors.New("overflow")
	close(w.errs)
	c := fswatch.Chain{W: w}
	c.EventCmd(10*time.Millisecond, func() func(bool) tea.Msg { return func(bool) tea.Msg { return nil } })()
	if len(*logged) != 1 {
		t.Fatalf("ログ = %q", *logged)
	}
}
