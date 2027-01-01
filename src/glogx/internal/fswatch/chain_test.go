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

// watcher を作れなくても結果は届き (呼び出し側はポーリングへ縮退する)、次の取り直しでまた試す。
func TestOpenCmdDeliversWithoutWatcherAndRetries(t *testing.T) {
	logged := captureLog(t)
	prev := fswatch.NewDirWatcher
	fswatch.NewDirWatcher = func() (fswatch.DirWatcher, error) { return nil, errors.New("too many open files") }
	t.Cleanup(func() { fswatch.NewDirWatcher = prev })
	type opened struct{ w fswatch.DirWatcher }
	arm := func() ([]string, func(fswatch.DirWatcher) tea.Msg) {
		return []string{"/r"}, func(w fswatch.DirWatcher) tea.Msg { return opened{w} }
	}
	var c fswatch.Chain
	msg, ok := c.OpenCmd(arm)().(opened)
	if !ok || msg.w != nil || c.Adopt(msg.w) {
		t.Fatalf("作れなかった watcher が届いた: %+v", msg)
	}
	if len(*logged) != 1 || !strings.Contains((*logged)[0], "too many open files") {
		t.Fatalf("ログ = %q", *logged)
	}
	if c.OpenCmd(arm) == nil {
		t.Fatal("作れなかった後、もう試さない")
	}
}

// 作り方は頼んだ時点のものを使う (後から差し替えても、走っている Cmd には及ばない)。
func TestOpenCmdUsesOpenerOfRequest(t *testing.T) {
	prev := fswatch.NewDirWatcher
	t.Cleanup(func() { fswatch.NewDirWatcher = prev })
	want := errWatcher{addErr: syscall.ENOENT}
	fswatch.NewDirWatcher = func() (fswatch.DirWatcher, error) { return want, nil }
	var c fswatch.Chain
	open := c.OpenCmd(func() ([]string, func(fswatch.DirWatcher) tea.Msg) {
		return nil, func(w fswatch.DirWatcher) tea.Msg { return w }
	})
	fswatch.NewDirWatcher = func() (fswatch.DirWatcher, error) { return errWatcher{}, nil }
	if got := open(); got != want {
		t.Errorf("届いた watcher = %+v, want %+v", got, want)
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
