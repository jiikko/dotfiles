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
func seedDoctorResults(t *testing.T) time.Time {
	t.Helper()
	writeTestSnapshot(t, doctorSnapshot{ScannedAt: time.Now()})
	notified := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := saveDoctorDiskCache(doctorDiskCache{ScannedAt: time.Now(), Total: 4096, LastNotifiedAt: notified,
		Entries: []doctorDiskCacheEntry{{ID: "thing", Label: "Thing キャッシュ", Size: 4096}}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadDoctorSnapshotAny(); !ok {
		t.Fatal("前提: snapshot を置けていない")
	}
	return notified
}

// assertDoctorResultsForgotten は、削除前の値を開き直しで戻す経路 (snapshot の復元・重いエントリの再利用・
// 起動トースト) が全部空になり、トーストの既読時刻だけが残ったことを見る。
func assertDoctorResultsForgotten(t *testing.T, notified time.Time) {
	t.Helper()
	if _, ok := loadDoctorSnapshotAny(); ok {
		t.Error("削除の後に削除前の snapshot が残っている (開き直すと消したはずの値が出る)")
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
	if got := doctorReuseFrom(doctorSnapshot{}, false, time.Now()); got != nil {
		t.Error("再利用の元が残っている")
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

// 前回の走査結果を消せなかったら、削除の結果の画面にそれを出す (黙ると、開き直したときに削除前の値が出る理由が分からない)。
func TestDoctorDeleteShowsForgetFailure(t *testing.T) {
	f := &fakeDelete{}
	v := deleteTestView(t, f)
	seedDoctorResults(t)
	path, err := doctorSnapshotPath()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := os.Remove(path); err == nil {
		t.Skip("書き込みを外した dir の中を消せてしまう (root で走っている)")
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
	_ = runDeleteCmds(t, v, v.TakeDeleteCmd())
	if out := testText(v, 30); !strings.Contains(out, "前回の走査結果を消せませんでした") {
		t.Errorf("消せなかったことを結果の画面に出していない:\n%s", out)
	}
}
