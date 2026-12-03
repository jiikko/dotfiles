package doctorview

import (
	"context"
	"doctor/disk"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// seedDoctorResults は削除前の走査結果 (snapshot と起動トーストのキャッシュ) を置き、トーストの既読時刻を返す。
// snapshot には重いエントリを入れる (再利用の経路が削除前の値を返せる状態から始める)。
func seedDoctorResults(t *testing.T) time.Time {
	t.Helper()
	heavy := disk.Result{Entry: disk.Entry{ID: "thing", Label: "Thing キャッシュ"}, Status: disk.StatusOK, Size: 4096,
		Elapsed: 2 * doctorHeavyElapsed, MeasuredAt: time.Now()}
	writeTestSnapshot(t, doctorSnapshot{ScannedAt: time.Now(), Disk: disk.Report{ScannedAt: time.Now()}.WithResults([]disk.Result{heavy})})
	notified := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := saveDoctorDiskCache(doctorDiskCache{ScannedAt: time.Now(), Total: 4096, LastNotifiedAt: notified,
		Entries: []doctorDiskCacheEntry{{ID: "thing", Label: "Thing キャッシュ", Size: 4096}}}); err != nil {
		t.Fatal(err)
	}
	if sn, ok := loadDoctorSnapshotAny(); !ok || doctorReuseFrom(sn, ok, time.Now()) == nil {
		t.Fatal("前提: 重いエントリを再利用できる snapshot を置けていない")
	}
	return notified
}

// assertDoctorResultsForgotten は、削除前の値を開き直しで戻す経路 (snapshot の復元・重いエントリの再利用・
// 起動トースト) が全部空になり、トーストの既読時刻だけが残ったことを見る。
func assertDoctorResultsForgotten(t *testing.T, notified time.Time) {
	t.Helper()
	if sn, ok := loadDoctorSnapshotAny(); ok {
		t.Error("削除の後に削除前の snapshot が残っている (開き直すと消したはずの値が出る)")
		if doctorReuseFrom(sn, ok, time.Now()) != nil {
			t.Error("削除前の重いエントリを再利用する")
		}
	}
	c, ok := loadDoctorDiskCache()
	if !ok {
		t.Fatal("起動トーストのキャッシュごと消えた (既読時刻が失われ、次の起動で同じ通知が出る)")
	}
	if len(c.Entries) != 0 || c.Total != 0 {
		t.Errorf("起動トーストのキャッシュに削除前の値が残っている: %+v", c)
	}
	if !c.LastNotifiedAt.Equal(notified) {
		t.Errorf("既読時刻 = %v (保つはず %v)", c.LastNotifiedAt, notified)
	}
}

// 本番の削除 (y) が終わったら、前回の走査結果は残らない。下見 (d) だけでは消さない。
func TestDoctorDeleteForgetsPreviousResults(t *testing.T) {
	f := &fakeDelete{}
	v := deleteTestView(t, f)
	notified := seedDoctorResults(t)
	v.HandleKey(" ", 20)
	f.rep = disk.DeleteReport{DryRun: true, Entries: []disk.EntryOutcome{
		{ID: "thing", Label: "Thing キャッシュ", Method: "rm", Outcome: disk.OutcomePlanned, BeforeSize: 4096,
			Items: plannedItemsOf(t, v, "thing")}}}
	v.HandleKey("d", 20)
	_ = runDeleteCmds(t, v, v.TakeDeleteCmd())
	if _, ok := loadDoctorSnapshotAny(); !ok {
		t.Fatal("下見 (何も消さない) で snapshot を消した")
	}
	f.rep = disk.DeleteReport{Freed: 4096, Entries: []disk.EntryOutcome{
		{ID: "thing", Label: "Thing キャッシュ", Outcome: disk.OutcomeDeleted}}}
	if act := v.HandleKey("y", 20); act != DoctorRunDelete {
		t.Fatalf("act = %v", act)
	}
	_ = runDeleteCmds(t, v, v.TakeDeleteCmd())
	if v.del.result == nil {
		t.Fatalf("結果の画面に来ていない: %+v", v.del)
	}
	assertDoctorResultsForgotten(t, notified)
	if out := testText(v, 30); strings.Contains(out, "前回の走査結果を消せませんでした") {
		t.Errorf("消せたのに失敗を出している:\n%s", out)
	}
}

// 削除の途中で画面を閉じても (完了の Msg を誰も受け取らなくても)、前回の走査結果は残らない。
// 走っている間に別の走査が途中の状態を snapshot に書いても、削除が終われば消える。
func TestDoctorDeleteForgetsResultsWhenClosedMidDelete(t *testing.T) {
	f := &fakeDelete{}
	v := deleteTestView(t, f)
	notified := seedDoctorResults(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	v.deps.DeleteFn = func(ctx context.Context, targets []disk.Result, opt disk.DeleteOptions) (disk.DeleteReport, error) {
		if !opt.DryRun {
			close(entered)
			<-release
		}
		return f.fn(ctx, targets, opt)
	}
	v.HandleKey(" ", 20)
	f.rep = disk.DeleteReport{DryRun: true, Entries: []disk.EntryOutcome{
		{ID: "thing", Label: "Thing キャッシュ", Method: "rm", Outcome: disk.OutcomePlanned, BeforeSize: 4096,
			Items: plannedItemsOf(t, v, "thing")}}}
	v.HandleKey("d", 20)
	_ = runDeleteCmds(t, v, v.TakeDeleteCmd())
	f.rep = disk.DeleteReport{Freed: 4096, Entries: []disk.EntryOutcome{
		{ID: "thing", Label: "Thing キャッシュ", Outcome: disk.OutcomeDeleted}}}
	v.HandleKey("y", 20)
	batch, ok := v.TakeDeleteCmd()().(tea.BatchMsg)
	if !ok {
		t.Fatal("削除の Cmd が Batch でない")
	}
	// 画面を閉じた後と同じく、Cmd は走らせるが出た Msg は誰も view へ届けない
	for _, c := range batch {
		if c != nil {
			go c()
		}
	}
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("本番の削除が始まらない")
	}
	if _, ok := loadDoctorSnapshotAny(); ok {
		t.Error("削除が始まった時点で、削除前の snapshot が残っている (この間に開き直すと削除前の値が出る)")
	}
	// 削除と並んで完走した走査が、途中の状態を書いた形
	writeTestSnapshot(t, doctorSnapshot{ScannedAt: time.Now()})
	close(release)
	select {
	case <-doctorCleanup.Wait():
	case <-time.After(10 * time.Second):
		t.Fatal("削除の goroutine が戻らない")
	}
	assertDoctorResultsForgotten(t, notified)
}

// brew / Docker のコマンドの実行 (x → y) も実体を変えるので、終わったら前回の走査結果は残らない。
func TestDoctorCmdRunForgetsPreviousResults(t *testing.T) {
	v := deleteTestView(t, &fakeDelete{})
	notified := seedDoctorResults(t)
	v.deps.BrewRun = func(context.Context, string, ...string) (string, string, int, error) { return "", "", 0, nil }
	_ = runDeleteCmds(t, v, v.startCmdRun([]doctorCmdAction{{label: "掃除", cmd: "brew cleanup"}}))
	if v.del.cmdRep == nil {
		t.Fatalf("実行の結果に来ていない: %+v", v.del)
	}
	assertDoctorResultsForgotten(t, notified)
}

// dupscan:allow intentional src/tmpclean/scan_failure_test.go の unreadable と同じ「権限を戻す Cleanup」の 1 行だが、あちらは別の module の _test.go で import できない (寄せる先が無い)
// lockDoctorCacheDir はキャッシュの dir から書き込みを外す (snapshot も起動トーストのキャッシュも消せなくなる)。
// 外せなかった (root で走っている) ら false。呼び出し元が skip し、structure_ratchet_test.go の skipAllowlist に載せる。
func lockDoctorCacheDir(t *testing.T) bool {
	t.Helper()
	path, err := doctorSnapshotPath()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	_, err = os.Lstat(path)
	if err != nil {
		t.Fatalf("前提: snapshot が無い: %v", err)
	}
	return os.Remove(path) != nil
}

// 前回の走査結果を消せなかったら、削除の結果の画面にそれを出す (黙ると、開き直したときに削除前の値が出る理由が分からない)。
func TestDoctorDeleteShowsForgetFailure(t *testing.T) {
	f := &fakeDelete{}
	v := deleteTestView(t, f)
	seedDoctorResults(t)
	if !lockDoctorCacheDir(t) {
		t.Skip("書き込みを外した dir の中を消せてしまう (root で走っている)")
	}
	deleteThing(t, v, f)
	if out := testText(v, 30); !strings.Contains(out, "前回の走査結果を消せませんでした") {
		t.Errorf("消せなかったことを結果の画面に出していない:\n%s", out)
	}
}

// deleteThing は「thing」を下見 (d) してから本番 (y) で削除し、結果の画面まで進める。
func deleteThing(t *testing.T, v *DoctorView, f *fakeDelete) {
	t.Helper()
	v.HandleKey(" ", 20)
	f.rep = disk.DeleteReport{DryRun: true, Entries: []disk.EntryOutcome{
		{ID: "thing", Label: "Thing キャッシュ", Method: "rm", Outcome: disk.OutcomePlanned, BeforeSize: 4096,
			Items: plannedItemsOf(t, v, "thing")}}}
	v.HandleKey("d", 20)
	_ = runDeleteCmds(t, v, v.TakeDeleteCmd())
	f.rep = disk.DeleteReport{Freed: 4096, Entries: []disk.EntryOutcome{
		{ID: "thing", Label: "Thing キャッシュ", Outcome: disk.OutcomeDeleted}}}
	v.HandleKey("y", 20)
	_ = runDeleteCmds(t, v, v.TakeDeleteCmd())
	if v.del.result == nil {
		t.Fatalf("結果の画面に来ていない: %+v", v.del)
	}
}

// 削除の後に遅れて届いた走査 (brew doctor は最長 60 秒) の結果で、削除の前に測ったメモリの値を snapshot に書かない。
// 走査し直した結果は書く (止めるのは、削除より前に始まった走査の結果だけ)。
func TestDoctorLateScanAfterDeleteDoesNotRestorePreDeleteValues(t *testing.T) {
	f := &fakeDelete{}
	v := deleteTestView(t, f)
	notified := seedDoctorResults(t)
	v.brew = nil // brew doctor がまだ返っていない (d / y はディスクの結果だけで通る)
	deleteThing(t, v, f)
	v.Receive(doctorBrewMsg{gen: v.gen, res: brewDoctorResult{}})
	assertDoctorResultsForgotten(t, notified)
	v.close()
	runCmds(t, v, v.open())
	for _, r := range v.diskResults {
		if r.FromSnapshot {
			t.Errorf("開き直しで削除前の snapshot を復元した: %s size=%d", r.Entry.ID, r.Size)
		}
	}
	if _, ok := loadDoctorSnapshotAny(); !ok {
		t.Error("削除の後に始めた走査の結果を snapshot に書いていない")
	}
}

// コマンドの実行 (x → y) の後に完走したディスクの走査は、実行の前に測った値を起動トーストと snapshot に書かない。
func TestDoctorLateDiskScanAfterCmdRunIsNotSaved(t *testing.T) {
	v := deleteTestView(t, &fakeDelete{})
	pre := *v.diskRep
	notified := seedDoctorResults(t)
	v.diskRep = nil // ディスクの走査がまだ終わっていない
	v.deps.BrewRun = func(context.Context, string, ...string) (string, string, int, error) { return "", "", 0, nil }
	_ = runDeleteCmds(t, v, v.startCmdRun([]doctorCmdAction{{label: "掃除", cmd: "brew cleanup"}}))
	v.Receive(doctorDiskMsg{gen: v.gen, ev: doctorDiskEvent{rep: &pre}})
	assertDoctorResultsForgotten(t, notified)
}

// 消せなかったことは、コマンドの実行の結果の画面にも出す。
func TestDoctorCmdRunShowsForgetFailure(t *testing.T) {
	v := deleteTestView(t, &fakeDelete{})
	seedDoctorResults(t)
	if !lockDoctorCacheDir(t) {
		t.Skip("書き込みを外した dir の中を消せてしまう (root で走っている)")
	}
	v.deps.BrewRun = func(context.Context, string, ...string) (string, string, int, error) { return "", "", 0, nil }
	_ = runDeleteCmds(t, v, v.startCmdRun([]doctorCmdAction{{label: "掃除", cmd: "brew cleanup"}}))
	if out := testText(v, 30); !strings.Contains(out, "前回の走査結果を消せませんでした") {
		t.Errorf("消せなかったことを実行の結果の画面に出していない:\n%s", out)
	}
}

// snapshot だけを消せない (起動トーストのキャッシュは書ける) ときも、消せなかったと出す。
func TestDoctorDeleteShowsSnapshotOnlyForgetFailure(t *testing.T) {
	f := &fakeDelete{}
	v := deleteTestView(t, f)
	seedDoctorResults(t)
	path, err := doctorSnapshotPath()
	if err != nil {
		t.Fatal(err)
	}
	// 中身のある dir に置き換えると os.Remove が失敗する (dir は書けるので起動トーストのキャッシュは書ける)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	deleteThing(t, v, f)
	if c, ok := loadDoctorDiskCache(); !ok || len(c.Entries) != 0 {
		t.Fatalf("前提: 起動トーストのキャッシュは空にできているはず: %+v", c)
	}
	if out := testText(v, 30); !strings.Contains(out, "前回の走査結果を消せませんでした") {
		t.Errorf("snapshot を消せなかったことを出していない:\n%s", out)
	}
}
