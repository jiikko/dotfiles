package doctorview

import (
	"fmt"
	"glogx/internal/app"
	"os"
	"time"
)

// doctorCleanup は走行中の doctor 走査 (disk / svc / brew) の完了 latch。
//
// なぜ要るか: `DoctorView.Stop()` は ctx を cancel するだけで、**子プロセスの死を
// 待たない**。`runner.Exec` の kill は `exec.CommandContext` が起こす watchdog goroutine が
// `Kill(-pgid)` を打つ形なので、cancel が戻った時点では brew の子孫 (bash → ruby → git) は
// まだ生きている (実測 3/3: cancel 直後 alive=true / 2 秒後 alive=false)。
//
// 再起動 (`r`) は `syscall.Exec` でプロセス像を置き換えるため、**その watchdog goroutine ごと
// 消える**。子は Setpgid で別プロセスグループなので端末の SIGINT も届かず、走り続ける
// (pid は保たれるので厳密には「孤児」ではなく、誰も wait しないゾンビになる)。
//
// 形は pullCleanup (external_commands.go) と同じで、**同じ app.CleanupLatch を使う**
// 登録は走査を起こす側
// (DoctorView.start)、看取りは main.go。**pull 用とは別のインスタンスを持つ**: 待ちの上限も
// 出すメッセージも別で、片方の遅れをもう片方の理由として表示すると診断を誤らせる。
var doctorCleanup app.CleanupLatch

// doctorTrack は走査 1 本を latch に登録して走らせる。goroutine は呼び出し側が作る
// (tea.Cmd の closure からも使うため)。
//
// 🚨 **add は f を呼ぶ前に済ませる**。子プロセスを起こすのは f の中なので、この順序が
// 「子が生まれる前に登録されている」を保証する。
func doctorTrack(f func()) {
	doctorCleanup.Add()
	defer doctorCleanup.Done()
	f()
}

// WaitDoctorCleanup は走行中の doctor の走査と削除の帰還を看取ってから戻る (終了・再起動の直前用)。
// 走査の待ちは runner.Exec の ctx cancel + WaitDelay (2 秒) で有限。削除は 1 件の途中で止めない
// (disk.Delete の os.RemoveAll は ctx を取らない) ので、大きな木を消している途中なら消し終えるまで待つ。
// すぐ終わらないときだけ理由を出す (無言で固まったように見せない。waitPullCleanup と同じ作法)。
func WaitDoctorCleanup() {
	done := doctorCleanup.Wait()
	select {
	case <-done:
		return
	case <-time.After(200 * time.Millisecond):
		fmt.Fprintln(os.Stderr, "glogx: doctor の走査・削除 (brew / du / 削除中の 1 件) の終了を待っています...")
	}
	<-done
}
