package check

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"syscall"
	"time"

	"ja-writing/internal/pyos"
)

// 登録のロック (本家の _ArmedLock と _os_lock)。

// osLockState は _os_lock の結果 (本家の True・False・None)。
type osLockState int

const (
	osLockUnavailable osLockState = iota // このファイルシステムではかけられない (時間だけで古さを決める)
	osLockTaken                          // 取れた
	osLockBusy                           // ほかのプロセスが持っている
)

// osLock は _os_lock (開いたロックのファイルに、待たずに OS の排他ロックをかける)。閉じれば外れる。
func osLock(file *os.File) osLockState {
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return osLockTaken
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.EAGAIN), errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM), errors.Is(err, syscall.EDEADLK):
			return osLockBusy
		}
		return osLockUnavailable
	}
}

// armedLock は _ArmedLock (armed/ の下に O_CREAT | O_EXCL でロックのファイルを作り、持つ間はそのファイルに OS の排他ロックもかける)。
// 更新から armedStale 秒を超えたロックは、OS のロックを取れたとき (持っていたプロセスが終わっている) だけ消して取り直す。
// 使用中のロックは、古く見えても消さない。
type armedLock struct {
	path     string
	deadline float64
	identity [2]uint64
	handle   *os.File // 閉じると OS のロックが外れるので、release まで持つ
}

// newArmedLock は _ArmedLock(state, run_id, budget, source)。budget は Runtime.Monotonic の締め切り (hook。2 秒まで待つ)。nil は check のコマンドで、12 秒まで待つ。
func newArmedLock(rt Runtime, state, runID string, budget *float64, source bool) (*armedLock, error) {
	if RunIDProblem(runID) != "" {
		return nil, valueError("run_id")
	}
	prefix := ""
	if source {
		prefix = ".source-"
	}
	l := &armedLock{path: armedFile(state, prefix+runID+".lock")}
	if budget != nil {
		l.deadline = min(rt.Monotonic()+armedWaitHook, *budget)
	} else {
		l.deadline = rt.Monotonic() + armedWaitCLI
	}
	return l, nil
}

// fileIdentity は (st_dev, st_ino)。
func fileIdentity(info fs.FileInfo) [2]uint64 {
	st := info.Sys().(*syscall.Stat_t)
	return [2]uint64{uint64(st.Dev), st.Ino}
}

// acquire は __enter__ (POSIX の枝。Windows の PermissionError の待ち直しは写さない)。締め切りまでに取れなければ TimeoutError("armed_lock")。
// ctx が取り消されたら待つのをやめる (本家はシグナルのハンドラが待ちの途中で例外を投げる)。
func (l *armedLock) acquire(ctx context.Context, rt Runtime) error {
	for rt.Monotonic() < l.deadline {
		if err := stopped(ctx); err != nil {
			return err
		}
		file, err := pyos.OpenFile(l.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			info, serr := file.Stat()
			if serr != nil {
				_ = file.Close()
				_ = pyos.Unlink(l.path) // 作った直後に失敗しても、ロックを残さない (本家も消せなければそのまま元の例外を出す)
				return serr
			}
			l.identity, l.handle = fileIdentity(info), file
			osLock(file) // かけられないファイルシステムでは、ファイルの有無と古さだけで守る
			return nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
		info, err := pyos.Stat(l.path)
		again := false
		if err == nil && time.Since(info.ModTime()).Seconds() > armedStale {
			again, err = l.takeOver()
		}
		if errors.Is(err, syscall.ENOENT) {
			continue
		}
		if err != nil {
			return err
		}
		if again {
			continue
		}
		armedLockPause(min(0.02, max(0, l.deadline-rt.Monotonic())))
	}
	return timeoutException("armed_lock")
}

// takeOverOpened は takeOver が古いロックを開いた後に呼ぶ差し込み口 (テストが、確かめている間に作り直されたロックを作る)。
var takeOverOpened = func() {}

// takeOver は _take_over (古く見えるロックを確かめる)。持っていたプロセスが終わっていれば消して真。使用中なら偽。
// 消す前に、OS のロックを取ったファイルが今もその名前のファイルかを確かめ (ほかのプロセスが先に作り直していれば消さない)、ロックを持ったまま消す。
func (l *armedLock) takeOver() (bool, error) {
	// O_NONBLOCK が無いと、ロックの名前が FIFO のとき書き手を待って止まり、締め切りもシグナルも受けない (本家は止まるが、シグナルでは抜ける)
	file, err := pyos.OpenFile(l.path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	// ほかの OS ユーザーのロックは開けない。古さだけで消す
	if err != nil && !errors.Is(err, fs.ErrPermission) {
		return false, err
	}
	if err == nil {
		defer func() { _ = file.Close() }()
		takeOverOpened()
		if osLock(file) == osLockBusy {
			return false, nil
		}
		held, err := file.Stat()
		if err != nil {
			return false, err
		}
		current, err := pyos.Stat(l.path)
		if err != nil {
			return false, err
		}
		if fileIdentity(current) != fileIdentity(held) {
			return true, nil
		}
	}
	if err := pyos.Unlink(l.path); err != nil {
		return false, err
	}
	return true, nil
}

// release は __exit__ (自分が作ったロック (dev, ino が同じ) だけを消し、その後に閉じて OS のロックを外す)。
func (l *armedLock) release() error {
	defer func() {
		_ = l.handle.Close()
		l.handle = nil
	}()
	info, err := pyos.Stat(l.path)
	if errors.Is(err, syscall.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	if fileIdentity(info) != l.identity {
		return nil
	}
	if err := pyos.Unlink(l.path); err != nil && !errors.Is(err, syscall.ENOENT) {
		return err
	}
	return nil
}

// withArmedLock は with _ArmedLock(...): body。body の誤りと panic の後もロックを外す。外すときの誤りは body の誤りより先に返す
// (本家の __exit__ が投げた例外が、with の中の例外に代わって出るのと同じ)。
func withArmedLock(ctx context.Context, rt Runtime, state, runID string, budget *float64, source bool, body func() error) (err error) {
	lock, err := newArmedLock(rt, state, runID, budget, source)
	if err != nil {
		return err
	}
	if err := lock.acquire(ctx, rt); err != nil {
		return err
	}
	defer func() {
		if rerr := lock.release(); rerr != nil {
			err = rerr
		}
	}()
	return body()
}
