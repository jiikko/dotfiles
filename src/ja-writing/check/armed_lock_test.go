package check

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
	"time"

	"ja-writing/internal/pyjson"
	"ja-writing/internal/pyops"
)

// staleLock は a1 のロックを 60 秒前の更新時刻で作り、開いたまま返す。
func staleLock(t *testing.T, state string) *os.File {
	t.Helper()
	path := state + "/armed/a1.lock"
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	return file
}

// steppedClock は読むたびに 1 秒進む時計 (使用中のロックを、時間を待たずに待ち終わる)。
func steppedClock() func() float64 {
	now := 0.0
	return func() float64 { now++; return now }
}

func touchA1(state string, rt Runtime) error {
	_, err := ArmedUpdate(context.Background(), rt, state, "a1", func(entry *pyjson.Object) (bool, error) {
		entry.Set("notified", true)
		return true, nil
	}, nil)
	return err
}

// 持ち主が OS のロックを持っている間は、古く見えるロックも消さない。持ち主が閉じれば (プロセスが終わったのと同じ) 取り直す。
func TestStaleArmedLockIsKeptWhileHeld(t *testing.T) {
	state, rt := armedState(t)
	rt.Monotonic = steppedClock()
	holder := staleLock(t, state)
	if got := osLock(holder); got != osLockTaken {
		t.Fatalf("持ち主がロックを取れない: %v", got)
	}
	err := touchA1(state, rt)
	var e *pyops.Exception
	if !errors.As(err, &e) || e.Msg != "armed_lock" {
		t.Fatalf("使用中のロックで err = %v", err)
	}
	if !exists(t, state+"/armed/a1.lock") {
		t.Fatal("使用中のロックを消した")
	}
	if err := holder.Close(); err != nil {
		t.Fatal(err)
	}
	if err := touchA1(state, rt); err != nil {
		t.Fatalf("持ち主の終わったロックを取り直せない: %v", err)
	}
	if exists(t, state+"/armed/a1.lock") {
		t.Fatal("ロックが残った")
	}
}

// ロックを持つ間は、そのファイルに OS の排他ロックもかかっている (古く見えても、ほかのプロセスに消されないため)。
func TestArmedLockHoldsOSLock(t *testing.T) {
	state, rt := armedState(t)
	if _, err := ArmedUpdate(context.Background(), rt, state, "a1", func(*pyjson.Object) (bool, error) {
		other, err := os.Open(state + "/armed/a1.lock")
		if err != nil {
			return false, err
		}
		defer func() { _ = other.Close() }()
		if got := osLock(other); got != osLockBusy {
			t.Errorf("持っている間に、ほかから OS のロックを取れた: %v", got)
		}
		return false, nil
	}, nil); err != nil {
		t.Fatal(err)
	}
}

// 開けない (ほかの OS ユーザーの) 古いロックは、古さだけで消して取り直す。
func TestUnreadableStaleArmedLockIsTakenOver(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root は権限の無いファイルも開ける")
	}
	state, rt := armedState(t)
	if err := staleLock(t, state).Chmod(0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Open(state + "/armed/a1.lock"); !errors.Is(err, syscall.EACCES) {
		t.Fatalf("前提: ロックを開けてしまう (%v)", err)
	}
	rt.Monotonic = steppedClock()
	if err := touchA1(state, rt); err != nil {
		t.Fatal(err)
	}
}

// ロックの名前が FIFO でも、開く所で書き手を待たずに取り直す。
func TestStaleFIFOArmedLockIsTakenOver(t *testing.T) {
	state, rt := armedState(t)
	path := state + "/armed/a1.lock"
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- touchA1(state, rt) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("FIFO のロックを開く所で止まった")
	}
}

// 持っている間にほかのプロセスが作り直したロックは、外すときに消さない。
func TestReleaseKeepsRecreatedLock(t *testing.T) {
	state, rt := armedState(t)
	path := state + "/armed/a1.lock"
	if _, err := ArmedUpdate(context.Background(), rt, state, "a1", func(*pyjson.Object) (bool, error) {
		return false, errors.Join(os.Remove(path), os.WriteFile(path, []byte("新しい持ち主"), 0o600))
	}, nil); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "新しい持ち主" {
		t.Fatalf("新しい持ち主のロックを消した: %q %v", data, err)
	}
}

// 確かめている間にほかのプロセスが作り直したロックは消さない。
func TestTakeOverKeepsRecreatedLock(t *testing.T) {
	state, rt := armedState(t)
	staleLock(t, state)
	lock, err := newArmedLock(rt, state, "a1", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	path := lock.path
	takeOverOpened = func() {
		if err := errors.Join(os.Remove(path), os.WriteFile(path, []byte("新しい持ち主"), 0o600)); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { takeOverOpened = func() {} })
	again, err := lock.takeOver()
	if err != nil || !again {
		t.Fatalf("again=%v err=%v", again, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "新しい持ち主" {
		t.Fatalf("作り直されたロックを消した: %q %v", data, err)
	}
}
