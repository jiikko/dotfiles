package disk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"safefs"
	"safefs/sandbox"
)

// deleteRunner は stdout / stderr / rc / err を**別々に**返す fake。scan_test.go の fakeRunner は
// 一致した応答の stderr を固定文字列にしてしまうので、削除側 (stderr にしか真相が無い形を再現する)
// では使えない。onCall で「コマンドが実際にディスクを変える」も模せる。
type deleteRunner struct {
	mu     sync.Mutex
	calls  [][]string
	resp   map[string]cmdResp // key: コマンド行の prefix
	onCall func(args []string)
}

type cmdResp struct {
	stdout, stderr string
	rc             int
	err            error
}

func (f *deleteRunner) run(_ context.Context, name string, args ...string) (string, string, int, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	f.mu.Lock()
	f.calls = append(f.calls, append([]string{name}, args...))
	f.mu.Unlock()
	if f.onCall != nil {
		f.onCall(append([]string{name}, args...))
	}
	best := longestCommandPrefix(line, f.resp)
	if best == "" {
		return "", "unexpected: " + line, 1, nil
	}
	r := f.resp[best]
	return r.stdout, r.stderr, r.rc, r.err
}

func (f *deleteRunner) callLines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.calls))
	for _, c := range f.calls {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

// deleteFixture は「HOME の下にツリーがあり、それを指すカタログ 1 件」を用意して走査まで通す。
type deleteFixture struct {
	env    Env
	entry  Entry
	target string
	run    *deleteRunner
	opt    DeleteOptions
}

func newDeleteFixture(t *testing.T, e Entry, kb int) *deleteFixture {
	t.Helper()
	env := testEnv(t)
	sandboxAllow(t, env.Home) // ハーネス: この HOME の外は破壊的操作を拒否する
	target := filepath.Join(env.Home, "Library", "Caches", "testcache")
	mkfile(t, filepath.Join(target, "blob"), kb)
	e.Paths = []string{"~/Library/Caches/testcache"}
	run := &deleteRunner{}
	if m, argv, err := parseDeleteVia(e.DeleteVia); err == nil && m == methodCLI {
		sandboxAllowCommand(t, argv[0]) // cli: は登録したコマンドしか実行できない
	}
	return &deleteFixture{env: env, entry: e, target: target, run: run,
		opt: DeleteOptions{Env: env, Run: run.run, BootTime: okBoot, Catalog: []Entry{e},
			HistoryDir: sandboxTempDir(t, "history"),
			TrashDir:   filepath.Join(env.Home, ".Trash"), Now: time.Now}}
}

func (f *deleteFixture) scan(t *testing.T) Result {
	t.Helper()
	rep := Scan(context.Background(), Options{Env: f.env, Run: f.run.run, Catalog: []Entry{f.entry}, BootTime: okBoot})
	if rep.Results[0].Status != StatusOK {
		t.Fatalf("前提が崩れている: 走査が ok でない: %+v", rep.Results[0])
	}
	return rep.Results[0]
}

func (f *deleteFixture) delete(t *testing.T, r Result) DeleteReport {
	t.Helper()
	return f.deleteWith(t, r, f.opt.DryRun)
}

// deleteWith は dryRun を指定して Delete を呼ぶ (下見と本番の両方で同じ結末になることを見るテスト用)。
func (f *deleteFixture) deleteWith(t *testing.T, r Result, dryRun bool) DeleteReport {
	t.Helper()
	opt := f.opt
	opt.DryRun = dryRun
	rep, err := Delete(context.Background(), []Result{r}, opt)
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	return rep
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

var rmEntry = Entry{ID: "testcache", Label: "テストキャッシュ", Tier: 1, Risk: RiskSafe, DeleteVia: "rm", Recover: "再生成されます"}

// 🚨 走査していない結果 (Reused / FromSnapshot) と、走査に失敗した結果は削除しない。
// これが崩れると、ユーザー権限で書き換えられる doctor-snapshot.json の任意パスが削除対象になる。
func TestDeleteRefusesUnscannedResults(t *testing.T) {
	for _, tc := range []struct {
		name string
		mut  func(*Result)
		want string
	}{
		{"Reused", func(r *Result) { r.Reused = true }, "再利用"},
		{"FromSnapshot", func(r *Result) { r.FromSnapshot = true }, "復元"},
		{"blocked", func(r *Result) { r.Status = StatusBlocked }, "走査できていない"},
		{"failed", func(r *Result) { r.Status = StatusFailed }, "走査できていない"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDeleteFixture(t, rmEntry, 64)
			r := f.scan(t)
			tc.mut(&r)
			rep := f.delete(t, r)
			got := rep.Entries[0]
			if got.Outcome != OutcomeFailed {
				t.Fatalf("outcome = %s (failed であるべき): %+v", got.Outcome, got)
			}
			if !strings.Contains(got.Reason, tc.want) {
				t.Errorf("理由に %q が無い: %q", tc.want, got.Reason)
			}
			if !exists(f.target) {
				t.Fatal("拒否したのに対象が消えている")
			}
		})
	}
}

// 削除の作法と危険度は、渡された Result.Entry ではなく**カタログ**から引き直す
// (Result は保存経路を通ってくるので、DeleteVia を差し替えられる)。
func TestDeleteResolvesMethodFromCatalogNotResult(t *testing.T) {
	f := newDeleteFixture(t, Entry{ID: "testcache", Label: "cli のもの", Tier: 1, Risk: RiskSafe,
		DeleteVia: "cli:faketool purge", Recover: "x"}, 64)
	f.run.resp = map[string]cmdResp{"faketool purge": {rc: 0}}
	r := f.scan(t)
	r.Entry.DeleteVia = "rm" // 細工: rm に差し替える
	rep := f.delete(t, r)
	if !exists(f.target) {
		t.Fatal("Result 側の DeleteVia を信じて rm した (カタログを正本にすること)")
	}
	if got := rep.Entries[0].Method; got != methodCLI {
		t.Errorf("method = %q, want cli", got)
	}
}

func TestDeleteRefusesUnknownCatalogID(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	r := f.scan(t)
	r.Entry.ID = "not-in-catalog"
	rep := f.delete(t, r)
	if rep.Entries[0].Outcome != OutcomeFailed {
		t.Fatalf("outcome = %s", rep.Entries[0].Outcome)
	}
	if !exists(f.target) {
		t.Fatal("カタログにない ID なのに消した")
	}
}

// risk: confirm はユーザーのファイルでありうるので、ゴミ箱以外の経路では削除しない。
func TestDeleteRiskConfirmRefusesNonTrash(t *testing.T) {
	f := newDeleteFixture(t, Entry{ID: "testcache", Label: "confirm なのに rm", Tier: 3,
		Risk: RiskConfirm, DeleteVia: "rm", Recover: "x", Inspect: true}, 64)
	rep := f.delete(t, f.scan(t))
	if rep.Entries[0].Outcome != OutcomeFailed {
		t.Fatalf("outcome = %s (failed であるべき)", rep.Entries[0].Outcome)
	}
	if !exists(f.target) {
		t.Fatal("risk: confirm を rm した")
	}
}

// カタログの不変条件: risk: confirm は必ずゴミ箱経路。
func TestCatalogConfirmEntriesUseTrash(t *testing.T) {
	n := 0
	for _, e := range catalog {
		if e.Risk != RiskConfirm {
			continue
		}
		n++
		if e.DeleteVia != "trash" {
			t.Errorf("%s: risk confirm なのに deleteVia=%q (trash にすること)", e.ID, e.DeleteVia)
		}
	}
	if n == 0 {
		t.Fatal("risk: confirm のエントリが 1 件も無い (検査が空振りしている)")
	}
}

// カタログの全エントリが解釈できる作法を持つ (未知の綴りを混ぜたら落ちる)。
func TestCatalogDeleteViaIsParsable(t *testing.T) {
	if len(catalog) == 0 {
		t.Fatal("カタログが空")
	}
	for _, e := range catalog {
		if _, _, err := parseDeleteVia(e.DeleteVia); err != nil {
			t.Errorf("%s: %v", e.ID, err)
		}
	}
}

func TestDeleteRmRemovesAndCountsFreedFromRescan(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 256)
	r := f.scan(t)
	rep := f.delete(t, r)
	got := rep.Entries[0]
	if got.Outcome != OutcomeDeleted {
		t.Fatalf("outcome = %s: %+v", got.Outcome, got)
	}
	if exists(f.target) {
		t.Fatal("削除されていない")
	}
	if got.AfterSize != 0 || got.Freed != got.BeforeSize || got.Freed <= 0 {
		t.Errorf("before=%d after=%d freed=%d", got.BeforeSize, got.AfterSize, got.Freed)
	}
	if rep.Freed != got.Freed {
		t.Errorf("合計 freed = %d, entry = %d", rep.Freed, got.Freed)
	}
}

// 削除の直前に走査し直すので、UI の走査と削除のあいだに実体が入れ替わっていても
// **測り直した方**を対象にする (guard も同じ経路で再評価される)。
// plan と exec のあいだの差し替えを弾くのは removeItem 側 (TestRemoveItemRefusesLateIdentitySwap)。
func TestDeleteRemeasuresBeforeDeleting(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	r := f.scan(t)
	stale := r.Items[0].Size
	rmFixture(t, f.target)
	mkfile(t, filepath.Join(f.target, "other"), 8) // 同じパス・別 inode・別サイズ
	rep := f.delete(t, r)
	got := rep.Entries[0]
	if got.Outcome != OutcomeDeleted {
		t.Fatalf("outcome = %s: %+v", got.Outcome, got)
	}
	if got.BeforeSize == stale {
		t.Errorf("走査時の申告値 %d をそのまま使っている (測り直すこと)", stale)
	}
	if got.Freed != got.BeforeSize {
		t.Errorf("freed = %d before = %d", got.Freed, got.BeforeSize)
	}
}

var cliEntry = Entry{ID: "testcache", Label: "cli で消すもの", Tier: 1, Risk: RiskSafe,
	DeleteVia: "cli:faketool purge", Recover: "x"}

// `deleteVia: cli:` の対象を rm しない。
func TestDeleteCLIDoesNotRemovePath(t *testing.T) {
	f := newDeleteFixture(t, cliEntry, 64)
	f.run.resp = map[string]cmdResp{"faketool purge": {rc: 0}}
	rep := f.delete(t, f.scan(t))
	if !exists(f.target) {
		t.Fatal("cli: の対象を rm した")
	}
	if want := "faketool purge"; len(f.run.callLines()) == 0 || f.run.callLines()[0] != want {
		t.Fatalf("実行されたコマンド = %v, want %q", f.run.callLines(), want)
	}
	// コマンドは成功したが対象は残っている = 第 3 の状態
	if got := rep.Entries[0].Outcome; got != OutcomeIncomplete {
		t.Fatalf("outcome = %s (incomplete であるべき)", got)
	}
	if rep.Entries[0].Freed != 0 {
		t.Errorf("消えていないのに freed=%d", rep.Entries[0].Freed)
	}
	// 項目も「削除した」と記録しない。Entry の理由の文は、残った項目を「完了しなかった」と 2 度数えない
	if it := rep.Entries[0].Items[0]; it.Outcome != OutcomeIncomplete || it.Reason != itemReasonRemained {
		t.Errorf("item = %s %q (残っているのに削除したと記録している)", it.Outcome, it.Reason)
	}
	if want := "削除を要求しましたが 1 件が残っています (時間をおいて再スキャンしてください)"; rep.Entries[0].Reason != want {
		t.Errorf("reason = %q, want %q", rep.Entries[0].Reason, want)
	}
	// 削除の記録にも、書き換えた後の項目が残る
	b, err := os.ReadFile(rep.HistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	var inv inventory
	if err := json.Unmarshal(b, &inv); err != nil {
		t.Fatal(err)
	}
	if len(inv.Report.Entries) != 1 || len(inv.Report.Entries[0].Items) != 1 {
		t.Fatalf("記録の中身 = %+v", inv.Report.Entries)
	}
	if it := inv.Report.Entries[0].Items[0]; it.Outcome != OutcomeIncomplete || it.Reason != itemReasonRemained {
		t.Errorf("記録の item = %s %q (削除したと記録している)", it.Outcome, it.Reason)
	}
}

// カタログに無い ID で走査し直せないときも、実行した項目を「削除した」と記録しない。
func TestVerifyEntryWithoutCatalogDoesNotClaimDeleted(t *testing.T) {
	out := EntryOutcome{ID: "gone", Outcome: OutcomeDeleted, Items: []ItemOutcome{{Path: "/a", Outcome: OutcomeDeleted}}}
	verifyEntry(context.Background(), &out, DeleteOptions{VerifyTimeout: time.Second})
	if it := out.Items[0]; it.Outcome != OutcomeIncomplete || it.Reason != itemReasonUnverified {
		t.Errorf("item = %s %q (確かめていないのに削除したと記録している)", it.Outcome, it.Reason)
	}
}

// 走査し直しに出た対象が元の項目と同じ実体かの判定。どちらかが (dev, ino) を持たない (simctl の ref の行) なら照合できないので、
// 消えたとは言わない側に倒す。
func TestSameOrUnknownIdentity(t *testing.T) {
	for _, c := range []struct {
		name     string
		dev, ino uint64
		after    Item
		want     bool
	}{
		{"同じ実体", 1, 2, Item{Dev: 1, Ino: 2}, true},
		{"作り直された別の実体", 1, 2, Item{Dev: 1, Ino: 3}, false},
		{"項目が (dev, ino) を持たない", 0, 0, Item{Dev: 1, Ino: 3}, true},
		{"走査し直しが (dev, ino) を持たない", 1, 2, Item{}, true},
	} {
		if got := sameOrUnknownIdentity(ItemOutcome{dev: c.dev, ino: c.ino}, c.after); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// cli が実際に消したときは、再走査で確認してから deleted にする。
func TestDeleteCLIVerifiedByRescan(t *testing.T) {
	f := newDeleteFixture(t, cliEntry, 128)
	f.run.resp = map[string]cmdResp{"faketool purge": {rc: 0}}
	f.run.onCall = func(args []string) {
		if strings.Join(args, " ") == "faketool purge" {
			_ = os.RemoveAll(f.target) // destructive-op: allow fixture 内。sandboxAllow 済みの HOME 配下
		}
	}
	rep := f.delete(t, f.scan(t))
	got := rep.Entries[0]
	if got.Outcome != OutcomeDeleted || got.Freed != got.BeforeSize {
		t.Fatalf("outcome=%s freed=%d before=%d", got.Outcome, got.Freed, got.BeforeSize)
	}
}

// 外部コマンドの stdout / stderr / exit code を分けて扱う (simctl は rc≠0 + stderr のみを返す)。
func TestDeleteCLIKeepsStreamsSeparate(t *testing.T) {
	f := newDeleteFixture(t, cliEntry, 64)
	f.run.resp = map[string]cmdResp{"faketool purge": {stdout: "", stderr: "Please retry in 48s", rc: 24}}
	rep := f.delete(t, f.scan(t))
	got := rep.Entries[0]
	if len(got.Commands) != 1 {
		t.Fatalf("コマンドの記録が %d 件", len(got.Commands))
	}
	rec := got.Commands[0]
	if rec.RC != 24 || rec.Stderr != "Please retry in 48s" || rec.Stdout != "" {
		t.Errorf("記録 = %+v (rc / stdout / stderr を分けて残すこと)", rec)
	}
	if got.Outcome != OutcomeFailed || !strings.Contains(got.Items[0].Reason, "Please retry in 48s") {
		t.Errorf("outcome=%s item=%+v (stderr にしか真相が無い形)", got.Outcome, got.Items[0])
	}
	if !exists(f.target) {
		t.Fatal("失敗したのに対象が消えている")
	}
}

// simctl 経路: `<id>` にランタイム識別子が入り、SIP 配下のパスには触らない。
func TestDeleteSimRuntimeUsesIdentifierNotPath(t *testing.T) {
	env := testEnv(t)
	sandboxAllow(t, env.Home)
	rtPath := filepath.Join(env.Home, "fake-runtime")
	mkfile(t, filepath.Join(rtPath, "blob"), 32)
	e := Entry{ID: "simulator-runtimes", Label: "ランタイム", Tier: 1, Risk: RiskCaution,
		DeleteVia: "cli:xcrun simctl runtime delete <id>", Recover: "x", Guard: GuardSimRuntime}
	list := `{"a":{"identifier":"ABC-123.def_x","runtimeIdentifier":"com.apple.iOS-18-0","version":"18.0","build":"22A","sizeBytes":1024,"lastUsedAt":"2026-01-01T00:00:00Z","path":"` + rtPath + `"}}`
	sandboxAllowCommand(t, "xcrun")
	run := &deleteRunner{resp: map[string]cmdResp{
		"xcrun simctl runtime list":   {stdout: list},
		"xcrun simctl runtime delete": {stderr: "Please retry in 48s", rc: 24},
	}}
	opt := DeleteOptions{Env: env, Run: run.run, BootTime: okBoot, Catalog: []Entry{e},
		HistoryDir: sandboxTempDir(t, "h"), TrashDir: filepath.Join(env.Home, ".Trash"), Now: time.Now}
	rep := Scan(context.Background(), Options{Env: env, Run: run.run, Catalog: []Entry{e}, BootTime: okBoot})
	out, err := Delete(context.Background(), rep.Results, opt)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range run.callLines() {
		if l == "xcrun simctl runtime delete ABC-123.def_x" {
			found = true
		}
	}
	if !found {
		t.Fatalf("識別子を渡していない: %v", run.callLines())
	}
	if !exists(rtPath) {
		t.Fatal("simctl 経路のパスを rm した (SIP 配下なので触ってはいけない)")
	}
	if out.Entries[0].Outcome != OutcomeFailed {
		t.Errorf("outcome = %s (rc=24 は失敗)", out.Entries[0].Outcome)
	}
}

func TestDeleteProposeExecutesNothing(t *testing.T) {
	f := newDeleteFixture(t, Entry{ID: "testcache", Label: "提示だけ", Tier: 4, Risk: RiskCaution,
		DeleteVia: "propose", Recover: "x"}, 64)
	rep := f.delete(t, f.scan(t))
	if rep.Entries[0].Outcome != OutcomeProposed {
		t.Fatalf("outcome = %s", rep.Entries[0].Outcome)
	}
	if n := len(f.run.callLines()); n != 0 {
		t.Errorf("コマンドを %d 回実行した (propose は実行しない)", n)
	}
	if !exists(f.target) {
		t.Fatal("propose なのに消した")
	}
}

func TestParseDeleteViaRejectsSudoAndUnknown(t *testing.T) {
	for _, s := range []string{"cli:sudo rm -rf /x", "cli:", "rm -rf", "", "trash it"} {
		if _, _, err := parseDeleteVia(s); err == nil {
			t.Errorf("%q を受け入れた", s)
		}
	}
	for _, s := range []string{"rm", "trash", "propose", "cli:go clean -modcache"} {
		if _, _, err := parseDeleteVia(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
}

func TestValidateRefRejectsArgumentInjection(t *testing.T) {
	for _, s := range []string{"", "-f", "--all", "a b", "a;b", "a/b", "$(x)", strings.Repeat("a", 129)} {
		if err := validateRef(s); err == nil {
			t.Errorf("%q を受け入れた", s)
		}
	}
	for _, s := range []string{"ABC-123", "com.apple.CoreSimulator.SimRuntime.iOS-18-0", "a_b:c"} {
		if err := validateRef(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
}

// ゴミ箱: 移動先が埋まっていても**上書きしない**。
func TestTrashMoveDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	trash := filepath.Join(dir, "Trash")
	mkfile(t, filepath.Join(trash, "victim"), 1)
	keep, err := os.ReadFile(filepath.Join(trash, "victim"))
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "src", "victim")
	mkfile(t, src, 2)
	sandboxAllow(t, dir)
	dev, ino := identityOf(t, src)
	dst, err := trashMove(src, trash, dev, ino)
	if err != nil {
		t.Fatal(err)
	}
	if dst != filepath.Join(trash, "victim 2") {
		t.Errorf("移動先 = %q (連番にすること)", dst)
	}
	got, err := os.ReadFile(filepath.Join(trash, "victim"))
	if err != nil || len(got) != len(keep) {
		t.Fatalf("既にゴミ箱にあった同名を上書きした (err=%v len=%d/%d)", err, len(got), len(keep))
	}
	if exists(src) {
		t.Error("移動元が残っている")
	}
}

func TestDeleteTrashMovesAndDoesNotCountAsFreed(t *testing.T) {
	f := newDeleteFixture(t, Entry{ID: "testcache", Label: "ユーザーデータかも", Tier: 3,
		Risk: RiskConfirm, DeleteVia: "trash", Recover: "ゴミ箱から戻せます", Inspect: true}, 128)
	rep := f.delete(t, f.scan(t))
	got := rep.Entries[0]
	if got.Outcome != OutcomeTrashed {
		t.Fatalf("outcome = %s: %+v", got.Outcome, got)
	}
	if exists(f.target) {
		t.Error("移動元が残っている")
	}
	if !exists(filepath.Join(f.opt.TrashDir, "testcache")) {
		t.Error("ゴミ箱に無い")
	}
	if got.Freed != 0 || got.Trashed <= 0 {
		t.Errorf("freed=%d trashed=%d (ゴミ箱移動では容量は戻らない)", got.Freed, got.Trashed)
	}
}

func TestDeleteWritesInventory(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	rep := f.delete(t, f.scan(t))
	if rep.HistoryPath == "" || rep.HistoryError != "" {
		t.Fatalf("history=%q err=%q", rep.HistoryPath, rep.HistoryError)
	}
	b, err := os.ReadFile(rep.HistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	var inv inventory
	if err := json.Unmarshal(b, &inv); err != nil {
		t.Fatal(err)
	}
	if inv.Phase != "done" {
		t.Errorf("phase = %q", inv.Phase)
	}
	if len(inv.Report.Entries) != 1 || inv.Report.Entries[0].ID != "testcache" {
		t.Fatalf("記録の中身 = %+v", inv.Report.Entries)
	}
	// パスは validateTarget の正規化 (/var → /private/var) を通っているので末尾で見る
	if len(inv.Report.Entries[0].Items) == 0 || !strings.HasSuffix(inv.Report.Entries[0].Items[0].Path, "/Library/Caches/testcache") {
		t.Errorf("消したパスが記録に無い: %+v", inv.Report.Entries[0].Items)
	}
	// 一時ファイルは os.CreateTemp が付ける乱数入りの名前なので、置き場ごと見る
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(rep.HistoryPath), "*.tmp"))
	if len(leftovers) > 0 {
		t.Errorf("一時ファイルが残っている: %v", leftovers)
	}
}

// 記録が残せないなら削除しない (fail-closed)。
func TestDeleteFailsClosedWhenHistoryUnwritable(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.opt.HistoryDir = filepath.Join(blocker, "history") // ファイルの下にはディレクトリを作れない
	// 記録の置き場も検査点を通る。一時領域配下なので登録してよい
	sandboxAllow(t, f.opt.HistoryDir)
	if _, err := Delete(context.Background(), []Result{f.scan(t)}, f.opt); err == nil {
		t.Fatal("記録を残せないのに削除を続けた")
	}
	if !exists(f.target) {
		t.Fatal("記録を残せないのに消した")
	}
}

func TestDeleteDryRunTouchesNothing(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	f.opt.DryRun = true
	rep := f.delete(t, f.scan(t))
	if rep.Entries[0].Outcome != OutcomePlanned {
		t.Fatalf("outcome = %s", rep.Entries[0].Outcome)
	}
	if !exists(f.target) {
		t.Fatal("dry-run で消した")
	}
	if left, _ := filepath.Glob(filepath.Join(f.opt.HistoryDir, "*")); len(left) != 0 {
		t.Errorf("dry-run で記録を書いた: %v", left)
	}
}

// ---- 追加の穴を塞ぐテスト ----

// 🚨 細工した Result: ID だけ本物で Items のパスがそのエントリのものでない。
// Reused / FromSnapshot の 3 フラグを立てなければ素通りしていた (任意パスの削除が成立した)。
func TestDeleteRefusesPathsOutsideTheEntry(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	victim := filepath.Join(f.env.Home, "Documents", "photos")
	mkfile(t, filepath.Join(victim, "wedding.jpg"), 8)
	vfi, err := os.Lstat(victim)
	if err != nil {
		t.Fatal(err)
	}
	dev, ino, _ := statIdentity(vfi)

	r := f.scan(t)
	r.Items = []Item{{Path: victim, Size: 8192, Dev: dev, Ino: ino}}
	rep := f.delete(t, r)
	if !exists(victim) {
		t.Fatal("このエントリの対象でないパスを消した")
	}
	got := rep.Entries[0]
	if got.Items[0].Outcome != OutcomeFailed || !strings.Contains(got.Items[0].Reason, "いまは削除の候補ではありません") {
		t.Errorf("item = %+v", got.Items[0])
	}
	if got.Freed != 0 {
		t.Errorf("freed = %d (何も消えていない)", got.Freed)
	}
}

// 実体を識別できない Item (Dev も Ino も 0) は触らない。
// 「識別できないときは素通り」だと、守りが自分を無効化する条件を持つことになる。
func TestPlanItemSkipsItemWithoutIdentity(t *testing.T) {
	env := testEnv(t)
	sandboxAllow(t, env.Home)
	target := filepath.Join(env.Home, "Library", "Caches", "x")
	mkfile(t, filepath.Join(target, "blob"), 8)
	got := planItem(methodRM, nil, Item{Path: target, Size: 8192}, DeleteOptions{Env: env})
	if got.Outcome != OutcomeSkipped || !strings.Contains(got.Reason, "識別できません") {
		t.Errorf("item = %+v", got)
	}
}

// 呼び出し側が申告した Item のサイズは使わない (測り直した値で数える)。
func TestDeleteIgnoresClaimedItemSize(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	r := f.scan(t)
	r.Items[0].Size = 1 << 40 // 1TB と申告する
	r.Size = 1 << 40
	rep := f.delete(t, r)
	got := rep.Entries[0]
	if got.BeforeSize >= 1<<40 || got.Freed >= 1<<40 {
		t.Errorf("申告値を信じた: before=%d freed=%d", got.BeforeSize, got.Freed)
	}
	if got.Outcome != OutcomeDeleted {
		t.Errorf("outcome = %s", got.Outcome)
	}
}

// 複数 Item: 片方が既に消えていたら、そちらは触らず解放量にも数えない。
// (Item 1 個の fixture だけだと「合計」と「先頭」を取り違える変異が素通りする)
func TestDeleteHandlesMixedItemOutcomes(t *testing.T) {
	env := testEnv(t)
	sandboxAllow(t, env.Home)
	a := filepath.Join(env.Home, "Library", "Caches", "multi", "a")
	b := filepath.Join(env.Home, "Library", "Caches", "multi", "b")
	mkfile(t, filepath.Join(a, "blob"), 128)
	mkfile(t, filepath.Join(b, "blob"), 64)
	e := Entry{ID: "multi", Label: "2 つある", Tier: 1, Risk: RiskSafe, DeleteVia: "rm",
		Recover: "x", Paths: []string{"~/Library/Caches/multi/*"}}
	run := &deleteRunner{}
	opt := DeleteOptions{Env: env, Run: run.run, BootTime: okBoot, Catalog: []Entry{e},
		HistoryDir: sandboxTempDir(t, "h"), TrashDir: filepath.Join(env.Home, ".Trash"), Now: time.Now}
	scan := Scan(context.Background(), Options{Env: env, Run: run.run, Catalog: []Entry{e}, BootTime: okBoot})
	r := scan.Results[0]
	if len(r.Items) != 2 {
		t.Fatalf("前提が崩れている: Item が %d 件", len(r.Items))
	}
	rmFixture(t, b) // 画面を見ているあいだに b が消えた

	rep, err := Delete(context.Background(), []Result{r}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if exists(a) {
		t.Error("残っている方を消していない")
	}
	got := rep.Entries[0]
	var skipped, deleted int
	var deletedSize int64
	for _, it := range got.Items {
		switch it.Outcome {
		case OutcomeSkipped:
			skipped++
		case OutcomeDeleted:
			deleted++
			deletedSize += it.Size
		case OutcomePlanned, OutcomeTrashed, OutcomeProposed, OutcomeIncomplete, OutcomeFailed:
			// このテストでは出ない結末 (出たら下の内訳チェックが落ちる)
		}
	}
	if deleted != 1 || skipped != 1 {
		t.Fatalf("結末の内訳 = deleted %d / skipped %d: %+v", deleted, skipped, got.Items)
	}
	if got.Freed != deletedSize || deletedSize == 0 {
		t.Errorf("freed = %d, 消えた Item の合計 = %d (触った分だけを数えること)", got.Freed, deletedSize)
	}
}

// 削除の直前に実体が差し替わっていたら、fd で掴んだ親から見て違うので触らない。
func TestRemoveItemRefusesLateIdentitySwap(t *testing.T) {
	root := t.TempDir()
	sandboxAllow(t, root)
	target := filepath.Join(root, "tree")
	mkfile(t, filepath.Join(target, "x"), 1)
	dev, ino := identityOf(t, target)
	// plan の後・exec の前に差し替わった状況
	rmFixture(t, target)
	mkfile(t, filepath.Join(target, "IMPORTANT"), 1)

	o := &ItemOutcome{Path: target, dev: dev, ino: ino}
	if err := removeItem(o); err == nil {
		t.Fatal("差し替わった実体を消した")
	}
	if !exists(filepath.Join(target, "IMPORTANT")) {
		t.Fatal("差し替え後の実体が消えた")
	}
	if o.Outcome != OutcomeSkipped {
		t.Errorf("outcome = %s", o.Outcome)
	}
}

// 中に何かがマウントされている木は、一時名へ改名する前に断る (途中まで消えた木も、一時名の残骸も作らない)。
func TestRemoveItemRefusesMountInside(t *testing.T) {
	root := t.TempDir()
	sandboxAllow(t, root)
	target := filepath.Join(root, "tree")
	mkfile(t, filepath.Join(target, "x"), 1)
	point := filepath.Join(target, "mnt")
	sandbox.MountImage(t, point)
	dev, ino := identityOf(t, target)

	o := &ItemOutcome{Path: target, dev: dev, ino: ino}
	if err := removeItem(o); !errors.Is(err, safefs.ErrMountInside) {
		t.Fatalf("err = %v, want ErrMountInside", err)
	}
	if o.Outcome != OutcomeFailed || !strings.Contains(o.Reason, "tree/mnt") {
		t.Errorf("outcome = %s (%s)", o.Outcome, o.Reason)
	}
	if o.Staged != "" || !exists(filepath.Join(target, "x")) || !exists(filepath.Join(point, sandbox.MountedFile)) {
		t.Errorf("触った: staged=%q", o.Staged)
	}
}

// 中断: ctx が切れていたら、以降のエントリを 1 つも触らない。
func TestDeleteStopsOnCancel(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	r := f.scan(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rep, err := Delete(ctx, []Result{r}, f.opt)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(f.target) {
		t.Fatal("中断済みなのに消した")
	}
	if got := rep.Entries[0]; got.Outcome != OutcomeSkipped || !strings.Contains(got.Reason, "中断") {
		t.Errorf("entry = %+v", got)
	}
}

// 削除の**前**に guard が閉じていたら、消さずに飛ばす (「いまは対象外」)。
func TestDeleteSkipsWhenGuardClosesBeforeDelete(t *testing.T) {
	env, e, run, target := guardedFixture(t)
	scan := Scan(context.Background(), Options{Env: env, Run: run.run, Catalog: []Entry{e}, BootTime: okBoot})
	if scan.Results[0].Status != StatusOK || len(scan.Results[0].Items) == 0 {
		t.Fatalf("前提が崩れている: %+v", scan.Results[0])
	}
	// 画面を見ているあいだに FakeApp が起動した (guard が閉じた)
	run.mu.Lock()
	run.resp["pgrep -x FakeApp"] = cmdResp{rc: 0}
	run.mu.Unlock()
	rep, err := Delete(context.Background(), scan.Results, deleteOptFor(t, env, e, run))
	if err != nil {
		t.Fatal(err)
	}
	if got := rep.Entries[0]; got.Outcome != OutcomeSkipped || !strings.Contains(got.Reason, "いまは対象外") {
		t.Fatalf("entry = %+v", got)
	}
	if !exists(target) {
		t.Fatal("guard が閉じているのに消した")
	}
}

// 削除の**後**の再走査が blocked を返したら「消えた」にしない。
// blocked は Items が nil / Size 0 で返るので、素通りさせると全額 freed に化ける。
func TestDeleteBlockedRescanIsIncomplete(t *testing.T) {
	env, e, run, target := guardedFixture(t)
	// cli は成功を申告するが何もしない。その実行を境に guard が閉じる
	run.onCall = func(args []string) {
		if strings.Join(args, " ") == "faketool purge" {
			run.mu.Lock()
			run.resp["pgrep -x FakeApp"] = cmdResp{rc: 0}
			run.mu.Unlock()
		}
	}
	scan := Scan(context.Background(), Options{Env: env, Run: run.run, Catalog: []Entry{e}, BootTime: okBoot})
	if scan.Results[0].Status != StatusOK {
		t.Fatalf("前提が崩れている: %+v", scan.Results[0])
	}
	rep, err := Delete(context.Background(), scan.Results, deleteOptFor(t, env, e, run))
	if err != nil {
		t.Fatal(err)
	}
	got := rep.Entries[0]
	if got.Outcome != OutcomeIncomplete {
		t.Fatalf("outcome = %s (blocked は「消えた」の根拠にならない): %+v", got.Outcome, got)
	}
	if got.Freed != 0 || rep.Freed != 0 {
		t.Errorf("freed = %d / %d (確認できていないのに数えた)", got.Freed, rep.Freed)
	}
	if it := got.Items[0]; it.Outcome != OutcomeIncomplete || it.Reason != itemReasonUnverified {
		t.Errorf("item = %s %q (確かめられていないのに削除したと記録している)", it.Outcome, it.Reason)
	}
	if !exists(target) {
		t.Fatal("cli: の対象を消した")
	}
}

// guardedFixture は「プロセスの有無で対象が変わる cli: エントリ」を用意する。
func guardedFixture(t *testing.T) (Env, Entry, *deleteRunner, string) {
	t.Helper()
	env := testEnv(t)
	sandboxAllow(t, env.Home)
	sandboxAllowCommand(t, "faketool")
	target := filepath.Join(env.Home, "Library", "Caches", "guarded")
	mkfile(t, filepath.Join(target, "blob"), 128)
	e := Entry{ID: "guarded", Label: "プロセス次第", Tier: 1, Risk: RiskSafe,
		DeleteVia: "cli:faketool purge", Recover: "x", Guard: GuardProcessAbsent,
		Processes: []string{"FakeApp"}, Paths: []string{"~/Library/Caches/guarded"}}
	run := &deleteRunner{resp: map[string]cmdResp{
		"pgrep -x FakeApp": {rc: 1}, // 走査時は起動していない
		"faketool purge":   {rc: 0}, // 成功を申告するが実際には何もしない
	}}
	return env, e, run, target
}

func deleteOptFor(t *testing.T, env Env, e Entry, run *deleteRunner) DeleteOptions {
	t.Helper()
	return DeleteOptions{Env: env, Run: run.run, BootTime: okBoot, Catalog: []Entry{e},
		HistoryDir: sandboxTempDir(t, "h"), Now: time.Now}
}

// コマンドが起動できなかった / 中断されたを、rc≠0 と同じ扱いにしない。
func TestDeleteCLICancelledIsIncompleteNotFailed(t *testing.T) {
	f := newDeleteFixture(t, cliEntry, 64)
	f.run.resp = map[string]cmdResp{"faketool purge": {rc: -1, err: context.DeadlineExceeded}}
	rep := f.delete(t, f.scan(t))
	got := rep.Entries[0]
	if got.Items[0].Outcome != OutcomeIncomplete {
		t.Errorf("item = %+v (途中まで消している可能性があるので incomplete)", got.Items[0])
	}
	if got.Commands[0].Err == "" {
		t.Error("起動失敗 / 中断の error を記録していない")
	}
	if !strings.Contains(got.Items[0].Reason, "コマンドを実行できません") {
		t.Errorf("理由 = %q", got.Items[0].Reason)
	}
}

// 起動そのものに失敗したときは failed (何も起きていない)。
func TestDeleteCLIStartupFailureIsFailed(t *testing.T) {
	f := newDeleteFixture(t, cliEntry, 64)
	f.run.resp = map[string]cmdResp{"faketool purge": {rc: -1, err: errors.New(`exec: "faketool": not found`)}}
	rep := f.delete(t, f.scan(t))
	if got := rep.Entries[0].Items[0]; got.Outcome != OutcomeFailed {
		t.Errorf("item = %+v", got)
	}
}

// simctl 経路の成功: 識別子で消えたことを再走査で確認する。
func TestDeleteSimRuntimeSuccess(t *testing.T) {
	env := testEnv(t)
	sandboxAllow(t, env.Home)
	e := Entry{ID: "simulator-runtimes", Label: "ランタイム", Tier: 1, Risk: RiskCaution,
		DeleteVia: "cli:xcrun simctl runtime delete <id>", Recover: "x", Guard: GuardSimRuntime}
	list := `{"a":{"identifier":"ABC-123","runtimeIdentifier":"com.apple.iOS-18-0","version":"18.0","build":"22A","sizeBytes":2048,"lastUsedAt":"2026-01-01T00:00:00Z","path":"/nonexistent"}}`
	sandboxAllowCommand(t, "xcrun")
	run := &deleteRunner{resp: map[string]cmdResp{
		"xcrun simctl runtime list":   {stdout: list},
		"xcrun simctl runtime delete": {rc: 0},
	}}
	run.onCall = func(args []string) {
		if strings.HasPrefix(strings.Join(args, " "), "xcrun simctl runtime delete") {
			run.mu.Lock()
			run.resp["xcrun simctl runtime list"] = cmdResp{stdout: `{}`} // 消えた
			run.mu.Unlock()
		}
	}
	scan := Scan(context.Background(), Options{Env: env, Run: run.run, Catalog: []Entry{e}, BootTime: okBoot})
	rep, err := Delete(context.Background(), scan.Results, DeleteOptions{Env: env, Run: run.run,
		BootTime: okBoot, Catalog: []Entry{e}, HistoryDir: sandboxTempDir(t, "h"), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	got := rep.Entries[0]
	if got.Outcome != OutcomeDeleted || got.Freed != 2048 {
		t.Fatalf("outcome=%s freed=%d before=%d", got.Outcome, got.Freed, got.BeforeSize)
	}
}

// 既に消えていた対象は「解放した」と数えない。
func TestDeleteAlreadyGoneIsSkipped(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	r := f.scan(t)
	rmFixture(t, f.target)
	rep := f.delete(t, r)
	got := rep.Entries[0]
	if got.Items[0].Outcome != OutcomeSkipped || !strings.Contains(got.Items[0].Reason, "既に存在しません") {
		t.Errorf("item = %+v", got.Items[0])
	}
	if got.Outcome != OutcomeSkipped || got.Freed != 0 {
		t.Errorf("outcome=%s freed=%d (無かったものを解放量に数えない)", got.Outcome, got.Freed)
	}
}

// 対象 0 件のエントリを「消えた」にしない。
func TestDeleteNoItemsIsSkipped(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	r := f.scan(t)
	r.Items, r.Size = nil, 0
	rep := f.delete(t, r)
	if got := rep.Entries[0]; got.Outcome != OutcomeSkipped || got.Freed != 0 {
		t.Errorf("entry = %+v", got)
	}
}

// 同じエントリを 2 回渡しても 1 回しか処理しない (解放量の二重計上を防ぐ)。
func TestDeleteDedupesTargets(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 128)
	r := f.scan(t)
	rep, err := Delete(context.Background(), []Result{r, r}, f.opt)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Entries) != 1 {
		t.Fatalf("エントリが %d 件", len(rep.Entries))
	}
	if rep.Freed != rep.Entries[0].BeforeSize {
		t.Errorf("freed = %d (二重計上している)", rep.Freed)
	}
}

// 🚨 記録の一時ファイルが symlink を辿ると、任意のファイルが上書きされ、しかも記録は
// 実体を持たない (fail-closed が無音で破れる)。名前は秒粒度で予測できるので現実的な穴だった。
func TestHistoryWriteDoesNotFollowSymlink(t *testing.T) {
	dir := t.TempDir()
	sandboxAllow(t, dir)
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("PRECIOUS"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &history{path: filepath.Join(dir, "20260903-000000.json")}
	// 攻撃者が撒く形: 固定名の .tmp を victim への symlink にしておく
	if err := os.Symlink(victim, h.path+".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := h.write(DeleteReport{}, phasePlanned); err != nil {
		t.Fatalf("write: %v", err)
	}
	b, err := os.ReadFile(victim)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "PRECIOUS" {
		t.Fatalf("symlink を辿って上書きした: %q", string(b))
	}
	if fi, err := os.Lstat(h.path); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("記録が実体を持っていない (err=%v)", err)
	}
}

// 記録の名前は同じ秒に 2 回消しても衝突しない (ヘッダの主張を実測で固定する)。
func TestNewHistoryAvoidsCollision(t *testing.T) {
	dir := sandboxTempDir(t, "h")
	fixed := time.Date(2026, 9, 3, 12, 0, 0, 0, time.UTC)
	opt := DeleteOptions{HistoryDir: dir, Now: func() time.Time { return fixed }}
	seen := map[string]bool{}
	for range 3 {
		h, err := newHistory(opt)
		if err != nil {
			t.Fatal(err)
		}
		if seen[h.path] {
			t.Fatalf("同じ名前を 2 回確保した: %s", h.path)
		}
		seen[h.path] = true
	}
}

// 確保だけして書けなかった記録ファイルは消す (0 バイトの .json を残すと、次に記録を読む処理が
// JSON のパースエラーになる)。
func TestHistoryDiscardRemovesClaimedFile(t *testing.T) {
	dir := sandboxTempDir(t, "h")
	h, err := newHistory(DeleteOptions{HistoryDir: dir, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	if !exists(h.path) {
		t.Fatal("名前を確保できていない")
	}
	h.discard()
	if exists(h.path) {
		t.Fatal("確保だけした記録ファイルが残っている")
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(left) != 0 {
		t.Errorf("残骸: %v", left)
	}
}

func TestWithDeleteDefaults(t *testing.T) {
	got := withDeleteDefaults(DeleteOptions{Env: Env{Home: "/h"}})
	if got.TrashDir != "/h/.Trash" {
		t.Errorf("TrashDir = %q", got.TrashDir)
	}
	if got.ScanTimeout <= 0 || got.VerifyTimeout <= 0 || got.CmdTimeout <= 0 || got.Now == nil ||
		got.Run == nil || got.BootTime == nil || len(got.Catalog) == 0 {
		t.Errorf("既定値が埋まっていない: %+v", got)
	}
}

func TestDeleteReportHasFailures(t *testing.T) {
	for _, tc := range []struct {
		o    Outcome
		want bool
	}{{OutcomeDeleted, false}, {OutcomeTrashed, false}, {OutcomeSkipped, false},
		{OutcomeFailed, true}, {OutcomeIncomplete, true}} {
		r := DeleteReport{Entries: []EntryOutcome{{Outcome: tc.o}}}
		if got := r.HasFailures(); got != tc.want {
			t.Errorf("%s: HasFailures = %v", tc.o, got)
		}
	}
}

func TestParseDeleteViaRejectsEmbeddedPlaceholder(t *testing.T) {
	if _, _, err := parseDeleteVia("cli:faketool --runtime=<id>"); err == nil {
		t.Error("埋め込まれた <id> を受け入れた (リテラルのまま渡る)")
	}
	if _, _, err := parseDeleteVia("cli:/usr/bin/sudo rm"); err == nil {
		t.Error("絶対パスの sudo を受け入れた")
	}
}

func TestProposeHasNoCommand(t *testing.T) {
	f := newDeleteFixture(t, Entry{ID: "testcache", Label: "提示だけ", Tier: 4, Risk: RiskCaution,
		DeleteVia: "propose", Recover: "x"}, 64)
	rep := f.delete(t, f.scan(t))
	if got := rep.Entries[0].Command; got != "" {
		t.Errorf("Command = %q (propose には提示するコマンドが無い。カタログに形式を足すまで空)", got)
	}
}

// カタログの ID は一意 (lookupEntry は先勝ちなので、重複すると別のエントリの作法で消える)。
func TestCatalogIDsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range catalog {
		if seen[e.ID] {
			t.Errorf("ID が重複している: %s", e.ID)
		}
		seen[e.ID] = true
	}
	if len(seen) < 20 {
		t.Fatalf("カタログが %d 件しかない (走査が壊れている)", len(seen))
	}
}

// rm / trash のエントリは Paths を持つ (空だと永久に「対象がありません」になり、誰も気づかない)。
func TestCatalogPathEntriesHavePaths(t *testing.T) {
	n := 0
	for _, e := range catalog {
		m, _, err := parseDeleteVia(e.DeleteVia)
		if err != nil || (m != methodRM && m != methodTrash) {
			continue
		}
		n++
		if len(e.Paths) == 0 {
			t.Errorf("%s: %s なのに Paths が空 (永久に候補 0 件になる)", e.ID, m)
		}
	}
	if n == 0 {
		t.Fatal("rm / trash のエントリが 1 件も無い (検査が空振りしている)")
	}
}

// ---- 追加の穴 (中断・記録失敗) を塞ぐテスト ----

// 記録が**途中で**書けなくなったら、残りのエントリを触らずに止める
// (fail-closed は最初の 1 回だけでなく途中でも成り立たせる)。
func TestDeleteStopsWhenHistoryBecomesUnwritable(t *testing.T) {
	env := testEnv(t)
	sandboxAllow(t, env.Home)
	sandboxAllowCommand(t, "faketool")
	hist := sandboxTempDir(t, "h")
	first := Entry{ID: "first", Label: "1 件目", Tier: 1, Risk: RiskSafe, DeleteVia: "cli:faketool purge",
		Recover: "x", Paths: []string{"~/Library/Caches/first"}}
	second := Entry{ID: "second", Label: "2 件目", Tier: 1, Risk: RiskSafe, DeleteVia: "rm",
		Recover: "x", Paths: []string{"~/Library/Caches/second"}}
	t1 := filepath.Join(env.Home, "Library", "Caches", "first")
	t2 := filepath.Join(env.Home, "Library", "Caches", "second")
	mkfile(t, filepath.Join(t1, "blob"), 16)
	mkfile(t, filepath.Join(t2, "blob"), 16)
	run := &deleteRunner{resp: map[string]cmdResp{"faketool purge": {rc: 0}}}
	// 1 件目の処理中に置き場が書けなくなる (ディスク満杯・権限変更を模す)
	run.onCall = func(args []string) {
		if strings.Join(args, " ") == "faketool purge" {
			_ = os.Chmod(hist, 0o500)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(hist, 0o700) })
	cat := []Entry{first, second}
	scan := Scan(context.Background(), Options{Env: env, Run: run.run, Catalog: cat, BootTime: okBoot})
	rep, err := Delete(context.Background(), scan.Results, DeleteOptions{Env: env, Run: run.run,
		BootTime: okBoot, Catalog: cat, HistoryDir: hist, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	if rep.HistoryError == "" {
		t.Fatal("記録の失敗が報告されていない")
	}
	var stopped bool
	for _, e := range rep.Entries {
		if e.ID == "second" {
			stopped = e.Outcome == OutcomeSkipped && strings.Contains(e.Reason, "記録を残せなくなった")
		}
	}
	if !stopped {
		t.Errorf("記録が書けなくなった後もエントリを処理した: %+v", rep.Entries)
	}
	if !exists(t2) {
		t.Fatal("記録を残せないのに 2 件目を消した")
	}
}

// 中断で終わった run に done (= 最後まで行った) と書かない。
func TestDeleteRecordsAbortedPhase(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	r := f.scan(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rep, err := Delete(ctx, []Result{r}, f.opt)
	if err != nil {
		t.Fatal(err)
	}
	var inv inventory
	b, err := os.ReadFile(rep.HistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &inv); err != nil {
		t.Fatal(err)
	}
	if inv.Phase != phaseAborted {
		t.Errorf("phase = %q (中断なので %q)", inv.Phase, phaseAborted)
	}
}

// 記録の時刻は opt.Now から取る (テストが時刻を差せる場所を 1 箇所も残さない)。
func TestHistoryUsesInjectedClock(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	fixed := time.Date(2026, 9, 3, 1, 2, 3, 0, time.UTC)
	f.opt.Now = func() time.Time { return fixed }
	rep := f.delete(t, f.scan(t))
	b, err := os.ReadFile(rep.HistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	var inv inventory
	if err := json.Unmarshal(b, &inv); err != nil {
		t.Fatal(err)
	}
	if !inv.Written.Equal(fixed) {
		t.Errorf("written = %s (注入した時刻 %s のはず)", inv.Written, fixed)
	}
}

// 削除が成功したら、途中で使う一時名の残骸を残さない。
func TestRemoveItemLeavesNoStagingLeftover(t *testing.T) {
	root := t.TempDir()
	sandboxAllow(t, root)
	target := filepath.Join(root, "tree")
	mkfile(t, filepath.Join(target, "x"), 1)
	dev, ino := identityOf(t, target)
	if err := removeItem(&ItemOutcome{Path: target, dev: dev, ino: ino}); err != nil {
		t.Fatal(err)
	}
	left, _ := filepath.Glob(filepath.Join(root, ".glogx-delete-*"))
	if len(left) != 0 {
		t.Errorf("一時名の残骸: %v", left)
	}
}

// ゴミ箱の**経路の途中**に symlink があれば移動しない
// (最終要素だけを見る Lstat / O_NOFOLLOW では、HOME 自体が symlink の構成を素通りする)。
func TestTrashMoveRejectsSymlinkedAncestor(t *testing.T) {
	root := t.TempDir()
	sandboxAllow(t, root)
	real := filepath.Join(root, "real-home")
	if err := os.MkdirAll(filepath.Join(real, ".Trash"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "home")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "victim")
	mkfile(t, src, 1)
	dev, ino := identityOf(t, src)
	if _, err := trashMove(src, filepath.Join(link, ".Trash"), dev, ino); err == nil {
		t.Fatal("経路の途中に symlink があるゴミ箱へ移動した")
	}
	if !exists(src) {
		t.Fatal("移動元が消えた")
	}
}

// 進捗の口は plan の走査でも呼ばれる (DryRun = 確認プロンプトの下見でも数秒かかるため)。
func TestDeleteReportsScanPhaseEvenInDryRun(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	var phases []DeletePhase
	f.opt.OnPhase = func(_, _ int, _ string, p DeletePhase) { phases = append(phases, p) }
	f.opt.DryRun = true
	f.delete(t, f.scan(t))
	if len(phases) != 1 || phases[0] != PhaseScanning {
		t.Fatalf("dry-run の進捗 = %v (走査の 1 件だけのはず)", phases)
	}
	phases = nil
	f.opt.DryRun = false
	f.delete(t, f.scan(t))
	want := []DeletePhase{PhaseScanning, PhaseDeleting, PhaseVerifying}
	if len(phases) != len(want) {
		t.Fatalf("進捗 = %v, want %v", phases, want)
	}
	for i := range want {
		if phases[i] != want[i] {
			t.Fatalf("進捗 = %v, want %v", phases, want)
		}
	}
}

// cli: のコマンドは 1 本ごとに流れる (実行中の画面へ出すため)。stdout / stderr / 終了コードは
// 分けたまま渡す。
func TestDeleteStreamsCommands(t *testing.T) {
	f := newDeleteFixture(t, cliEntry, 64)
	f.run.resp = map[string]cmdResp{"faketool purge": {stdout: "out", stderr: "err", rc: 3}}
	var got []CommandRecord
	f.opt.OnCommand = func(rec CommandRecord) { got = append(got, rec) }
	f.delete(t, f.scan(t))
	if len(got) != 1 {
		t.Fatalf("流れたコマンド = %d 件", len(got))
	}
	if got[0].Name != "faketool" || got[0].RC != 3 || got[0].Stdout != "out" || got[0].Stderr != "err" {
		t.Errorf("記録 = %+v (stdout / stderr / rc を分けたまま渡すこと)", got[0])
	}
}

// CommandLines は「確認画面に出すコマンド」と「実際に実行するコマンド」の単一の出典。
func TestEntryOutcomeCommandLines(t *testing.T) {
	withRef := EntryOutcome{Method: methodCLI, Command: "xcrun simctl runtime delete <id>",
		Items: []ItemOutcome{{Ref: "ABC-1"}, {Ref: "DEF-2"}, {Ref: "-f"}}}
	got := withRef.CommandLines()
	want := []string{"xcrun simctl runtime delete ABC-1", "xcrun simctl runtime delete DEF-2"}
	if len(got) != len(want) {
		t.Fatalf("%v (識別子ごとに 1 本。使えない識別子は落とす)", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	noRef := EntryOutcome{Method: methodCLI, Command: "go clean -modcache", Items: make([]ItemOutcome, 3)}
	if got := noRef.CommandLines(); len(got) != 1 || got[0] != "go clean -modcache" {
		t.Errorf("識別子を使わないコマンドは 1 本: %v", got)
	}
	for _, e := range []EntryOutcome{{Method: methodRM}, {Method: methodTrash}, {Method: methodPropose, Command: "x"}} {
		if got := e.CommandLines(); got != nil {
			t.Errorf("%s で外部コマンドを出した: %v", e.Method, got)
		}
	}
}

// 記録が途中で書けなくなって止めた run を `done` (= 最後まで行った) と記録しない。
//
// 🚨 `ctx.Err()` だけで phase を決めていたので、**書込失敗が一時的なら** (ENOSPC → 削除で
// 空きが戻る、はディスク掃除ツールでは現実的) 最後の write が成功し、記録は「最後まで行った」と
// 言っていた。中断した事実は変数で持ち回る。
func TestDeleteRecordsAbortedWhenHistoryFailsMidRun(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	t.Cleanup(func() { _ = os.Chmod(f.opt.HistoryDir, 0o700) })

	// 🚨 **書込失敗は一時的**にする (それが条件)。恒久的に書けないと
	// 最後の write も失敗して記録が executing のまま残り、phase の誤りを観測できない。
	// h.at() は opt.Now を通るので、Now の呼び出し回数で窓を作る。実測した順序:
	//   #1 StartedAt / #2 write(planned) / #3〜#4 走査と write(executing) / #5 FinishedAt / #6 最終 write
	// #4 の直前に書けなくし (= executing の write が失敗して中断)、#5 で戻す (= 最終 write は成功)。
	n := 0
	f.opt.Now = func() time.Time {
		n++
		switch n {
		case 4:
			_ = os.Chmod(f.opt.HistoryDir, 0o500) // ここからの write が失敗する
		case 5:
			_ = os.Chmod(f.opt.HistoryDir, 0o700) // ENOSPC が解消した状況 (削除で空きが戻る)
		}
		return time.Now()
	}

	rep := f.delete(t, f.scan(t))
	// ハーネスが窓を作れなかったら「判定不能」で落とす (緑に畳まない)
	if rep.HistoryError == "" {
		t.Fatal("判定不能: 記録の書込が一度も失敗していない (Now の順序が変わった可能性)")
	}
	data, err := os.ReadFile(rep.HistoryPath)
	if err != nil {
		t.Fatalf("判定不能: 最後の記録が書けていない (一時的な失敗になっていない): %v", err)
	}
	var inv struct {
		Phase string `json:"phase"`
	}
	if err := json.Unmarshal(data, &inv); err != nil {
		t.Fatalf("記録を解釈できない: %v", err)
	}
	if inv.Phase != phaseAborted {
		t.Errorf("記録を残せなくなって止めた run の phase = %q (%q であるべき)", inv.Phase, phaseAborted)
	}
}

// 記録の置き場は**経路全体**の symlink を見る。
// os.Lstat(dir) で最終要素しか見ないと、ゴミ箱側 (noSymlinkInPath) と非対称になる。
func TestHistoryDirRejectsSymlinkInPath(t *testing.T) {
	base := sandboxTempDir(t, "hist-symlink")
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	// 最終要素は普通のディレクトリだが、その **親**が symlink
	if _, err := newHistory(DeleteOptions{HistoryDir: filepath.Join(link, "history"), Now: time.Now}); err == nil {
		t.Error("経路の途中が symlink なのに記録の置き場として受け入れた")
	}
}

// 対象が全部消えた後は、cli の非 ref 版でもコマンドを実行しない。
//
// 🚨 assert は **fake が呼ばれた回数**で行う。結末語 (Skipped) は修正前も同じなので、
// 語だけを見ると修正の有無で結果が変わらず、何も守らないテストになる。
func TestDeleteCLISkipsCommandWhenNothingToTouch(t *testing.T) {
	f := newDeleteFixture(t, cliEntry, 64)
	f.run.resp = map[string]cmdResp{"faketool purge": {rc: 0}}
	scanned := f.scan(t)
	// 確認画面を出してから y を押すまでの間に、他のプロセスが消した状況を作る
	if err := os.RemoveAll(f.target); err != nil { // destructive-op: allow fixture 内。sandboxAllow 済みの HOME 配下
		t.Fatal(err)
	}
	rep := f.delete(t, scanned)
	for _, line := range f.run.callLines() {
		if line == "faketool purge" {
			t.Fatalf("触る対象が 1 件も無いのにコマンドを実行した: %v", f.run.callLines())
		}
	}
	if got := rep.Entries[0].Outcome; got != OutcomeSkipped {
		t.Errorf("outcome = %s (skipped であるべき)", got)
	}
}

// ディレクトリ単位で一部だけ選んで消したとき、解放量と結末は**選んだ対象だけ**で数える
// 残した兄弟がエントリ全体の再走査に載るせいで incomplete になり、
// Freed = BeforeSize - AfterSize が別物になっていた。
func TestDeletePartialSelectionCountsOnlySelected(t *testing.T) {
	// 🚨 兄弟が選んだ側より**大きい場合と小さい場合の両方**を通す。片方だけだと
	// 引き算の符号の効果 (負に落ちて 0 / 「選んだ分 - 兄弟」) のどちらかが見えない
	for _, tc := range []struct {
		name   string
		keepKB int
	}{
		{"兄弟のほうが大きい", 512},
		{"兄弟のほうが小さい", 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := testEnv(t)
			sandboxAllow(t, env.Home)
			base := filepath.Join(env.Home, "Library", "Caches", "multi")
			mkfile(t, filepath.Join(base, "gone", "blob"), 128)
			mkfile(t, filepath.Join(base, "keep", "blob"), tc.keepKB)
			e := Entry{ID: "multi", Label: "複数対象", Tier: 1, Risk: RiskSafe, DeleteVia: "rm",
				Recover: "再生成されます", Paths: []string{"~/Library/Caches/multi/*"}}
			run := &deleteRunner{}
			opt := DeleteOptions{Env: env, Run: run.run, BootTime: okBoot, Catalog: []Entry{e},
				HistoryDir: sandboxTempDir(t, "history"), TrashDir: filepath.Join(env.Home, ".Trash"), Now: time.Now}

			scanned := Scan(context.Background(), Options{Env: env, Run: run.run, Catalog: []Entry{e}, BootTime: okBoot}).Results[0]
			if scanned.Status != StatusOK || len(scanned.Items) != 2 {
				t.Fatalf("前提が崩れている: status=%s items=%d", scanned.Status, len(scanned.Items))
			}
			// 「Enter で開いて Space で 1 本だけ選んだ」形 = Items を部分集合にして渡す
			var picked Item
			for _, it := range scanned.Items {
				if filepath.Base(it.Path) == "gone" {
					picked = it
				}
			}
			if picked.Path == "" {
				t.Fatalf("選ぶ対象が見つからない: %+v", scanned.Items)
			}
			partial := scanned
			partial.Items = []Item{picked}

			rep, err := Delete(context.Background(), []Result{partial}, opt)
			if err != nil {
				t.Fatal(err)
			}
			got := rep.Entries[0]
			if got.Outcome != OutcomeDeleted {
				t.Errorf("outcome = %s reason=%q (deleted であるべき。残した兄弟を未完了の根拠にしている)",
					got.Outcome, got.Reason)
			}
			if got.Freed != picked.Size {
				t.Errorf("freed = %d, want %d (選んだ対象のサイズ。before=%d after=%d)",
					got.Freed, picked.Size, got.BeforeSize, got.AfterSize)
			}
			if len(got.Remaining) != 0 {
				t.Errorf("触っていない兄弟を残存に数えている: %v", got.Remaining)
			}
			if !exists(filepath.Join(base, "keep")) {
				t.Error("選んでいない兄弟を消した")
			}
		})
	}
}

// 削除後の再走査に対象が**残っていたら** incomplete にする。
//
// 🚨 このテストが要るのは、232 が「エントリ全体が残っているか」という粗い判定を外して
// 「触った対象が残っているか」に絞ったから。粗い判定は rm / trash の取り残しも巻き添えで
// 検出していたので、絞り込みが壊れても cli 経路のテストしか落ちない状態になっていた
// (変異で実測 2026-09-04: cli 以外で残存を記録しない変異が緑のまま通った)。
func TestDeleteRmResidueIsIncomplete(t *testing.T) {
	env := testEnv(t)
	sandboxAllow(t, env.Home)
	sandboxAllowCommand(t, "pgrep")
	target := filepath.Join(env.Home, "Library", "Caches", "recreated")
	mkfile(t, filepath.Join(target, "blob"), 64)
	e := Entry{ID: "recreated", Label: "他のプロセスが作り直す", Tier: 1, Risk: RiskSafe, DeleteVia: "rm",
		Recover: "再生成されます", Guard: GuardProcessAbsent, Processes: []string{"FakeApp"},
		Paths: []string{"~/Library/Caches/recreated"}}
	run := &deleteRunner{resp: map[string]cmdResp{"pgrep -x FakeApp": {rc: 1}}}
	// 走査は 3 回走る (最初 / 削除の直前 / 削除後の確認)。guard の pgrep は**パス展開より前**に
	// 呼ばれるので、3 回目以降でパスを作り直すと「消したのに再走査では在る」形になる。
	// 🚨 t.Fatal は使わない (走査の goroutine から呼ばれる)。作れなければ target が残らず、
	// outcome の assert が落ちて分かる
	var scans atomic.Int64
	run.onCall = func(args []string) {
		if strings.Join(args, " ") != "pgrep -x FakeApp" {
			return
		}
		if scans.Add(1) >= 3 {
			_ = os.MkdirAll(target, 0o755)
			_ = os.WriteFile(filepath.Join(target, "blob"), make([]byte, 64*1024), 0o644)
		}
	}
	opt := DeleteOptions{Env: env, Run: run.run, BootTime: okBoot, Catalog: []Entry{e},
		HistoryDir: sandboxTempDir(t, "history"), TrashDir: filepath.Join(env.Home, ".Trash"), Now: time.Now}
	scanned := Scan(context.Background(), Options{Env: env, Run: run.run, Catalog: []Entry{e}, BootTime: okBoot}).Results[0]
	if scanned.Status != StatusOK || len(scanned.Items) != 1 {
		t.Fatalf("前提が崩れている: status=%s items=%d", scanned.Status, len(scanned.Items))
	}
	rep, err := Delete(context.Background(), []Result{scanned}, opt)
	if err != nil {
		t.Fatal(err)
	}
	got := rep.Entries[0]
	if got.Outcome != OutcomeIncomplete {
		t.Errorf("outcome = %s reason=%q (残っているので incomplete であるべき)", got.Outcome, got.Reason)
	}
	if len(got.Remaining) != 1 {
		t.Errorf("残っている対象を記録していない: %v", got.Remaining)
	}
	if got.Freed != 0 {
		t.Errorf("残っているのに freed=%d", got.Freed)
	}
	// 再走査に出たのは作り直された別の実体で、消した元の項目は消えている
	if it := got.Items[0]; it.Outcome != OutcomeDeleted {
		t.Errorf("item = %s %q (作り直された別の実体を、消した項目の残りと読んでいる)", it.Outcome, it.Reason)
	}
}

// 対象が全部「いまは削除の候補ではない」(実体は在る) になったときも、cli のコマンドを実行しない。
//
// 🚨 ゲートは planned == 0 で発火し、結末語は failed の有無で 2 通りに分かれる。
// 危険なのは**こちら (failed > 0)** で、実体が残っているのに `brew cleanup` /
// `go clean -modcache` を走らせる形になる。既存の Skipped 側のテストはこの半分を守らない
// (変異で実測 2026-09-04)。
func TestDeleteCLISkipsCommandWhenTargetsAreNoLongerCandidates(t *testing.T) {
	f := newDeleteFixture(t, cliEntry, 64)
	f.run.resp = map[string]cmdResp{"faketool purge": {rc: 0}}
	scanned := f.scan(t)
	// 実体は在るが、走査し直しても候補には出てこないパス (glob が拾うのは親のディレクトリだけ)
	child := filepath.Join(f.target, "blob")
	if !exists(child) {
		t.Fatalf("前提が崩れている: %s が無い", child)
	}
	scanned.Items = []Item{{Path: child, Size: 1024}}
	rep := f.delete(t, scanned)
	for _, line := range f.run.callLines() {
		if line == "faketool purge" {
			t.Fatalf("候補から外れた対象しか無いのにコマンドを実行した: %v", f.run.callLines())
		}
	}
	if got := rep.Entries[0].Outcome; got != OutcomeFailed {
		t.Errorf("outcome = %s (failed であるべき。実体は残っている)", got)
	}
	if !exists(child) {
		t.Error("候補でない対象を消した")
	}
}

// 下見 (DryRun) の走査中に中断されたら、その事実が結末に出る。
//
// 🚨 ctx を**最初から**閉じたテストでは planDelete に届かない (Delete の DryRun ループが
// 手前で打ち切るため)。実際の中断は「走査している最中に Ctrl-C」なので、guard の呼び出しを
// seam にして**走査の途中で**閉じる。最初にこれを ctx 閉じ済みで書いたところ、planDelete の
// 分岐を消す変異が green のまま通った (ループ側の打ち切りが影になっていた)。
//
// 中断で真になるのは fresh.Partial の側で、そのとき cur.Status は ok のまま Reason も空。
// 「削除の前に走査し直せませんでした: 」という理由がコロンの後で切れた文言になると、
// しかも Outcome が Failed なので planHasWork が false になり、確認画面の見出しが
// 「消せるものがありません」= 中断した事実がどこにも出ない形になる。
func TestDryRunAbortDuringScanSaysAborted(t *testing.T) {
	env := testEnv(t)
	sandboxAllow(t, env.Home)
	sandboxAllowCommand(t, "pgrep")
	mkfile(t, filepath.Join(env.Home, "Library", "Caches", "a", "blob"), 16)
	e := Entry{ID: "a", Label: "a", Tier: 1, Risk: RiskSafe, DeleteVia: "rm", Recover: "x",
		Guard: GuardProcessAbsent, Processes: []string{"FakeApp"},
		Paths: []string{"~/Library/Caches/a"}}
	run := &deleteRunner{resp: map[string]cmdResp{"pgrep -x FakeApp": {rc: 1}}}
	scanned := Scan(context.Background(),
		Options{Env: env, Run: run.run, Catalog: []Entry{e}, BootTime: okBoot}).Results[0]
	if scanned.Status != StatusOK {
		t.Fatalf("前提が崩れている: status=%s", scanned.Status)
	}
	ctx, cancel := context.WithCancel(context.Background())
	// planDelete が走らせる走査の**中**で中断する (guard は パス展開より前に呼ばれる)
	run.onCall = func(args []string) {
		if strings.Join(args, " ") == "pgrep -x FakeApp" {
			cancel()
		}
	}
	rep, err := Delete(ctx, []Result{scanned}, DeleteOptions{Env: env, Run: run.run, BootTime: okBoot,
		Catalog: []Entry{e}, HistoryDir: sandboxTempDir(t, "h"), Now: time.Now, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	got := rep.Entries[0]
	if got.Outcome != OutcomeSkipped {
		t.Errorf("outcome = %s reason=%q, want skipped", got.Outcome, got.Reason)
	}
	if !strings.Contains(got.Reason, "中断") {
		t.Errorf("中断したことが結末に出ない: reason=%q", got.Reason)
	}
	// 🚨 理由を持たない分岐が「理由を連結する文面」を使っていないこと。
	// 尻切れ (末尾がコロン) は、この形の退行の見分けがつく唯一の印
	if strings.HasSuffix(strings.TrimRight(got.Reason, " "), ":") {
		t.Errorf("理由が空のまま連結されている: reason=%q", got.Reason)
	}
}

// 中断後は残りのエントリを走査し直さない。
//
// 🚨 assert は **走査が走った証拠 (guard の pgrep 呼び出し)** で行う。結末語だけを見ると、
// 「1 件ずつ Scan が個別に落ちる」実装でも同じ Skipped になるので何も守らない。
func TestDryRunAbortStopsScanningRest(t *testing.T) {
	env := testEnv(t)
	sandboxAllow(t, env.Home)
	sandboxAllowCommand(t, "pgrep")
	names := []string{"a", "b", "c"}
	entries := make([]Entry, 0, len(names))
	results := make([]Result, 0, len(names))
	run := &deleteRunner{resp: map[string]cmdResp{"pgrep -x FakeApp": {rc: 1}}}
	for _, name := range names {
		mkfile(t, filepath.Join(env.Home, "Library", "Caches", name, "blob"), 16)
		e := Entry{ID: name, Label: name, Tier: 1, Risk: RiskSafe, DeleteVia: "rm", Recover: "x",
			Guard: GuardProcessAbsent, Processes: []string{"FakeApp"},
			Paths: []string{"~/Library/Caches/" + name}}
		entries = append(entries, e)
		results = append(results, Scan(context.Background(),
			Options{Env: env, Run: run.run, Catalog: []Entry{e}, BootTime: okBoot}).Results[0])
	}
	before := len(run.callLines())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rep, err := Delete(ctx, results, DeleteOptions{Env: env, Run: run.run, BootTime: okBoot,
		Catalog: entries, HistoryDir: sandboxTempDir(t, "h"), Now: time.Now, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(run.callLines()) - before; got != 0 {
		t.Errorf("中断後に走査を %d 回走らせた (0 であるべき)", got)
	}
	for i, e := range rep.Entries {
		if e.Outcome != OutcomeSkipped || !strings.Contains(e.Reason, "中断") {
			t.Errorf("entries[%d]: outcome=%s reason=%q", i, e.Outcome, e.Reason)
		}
	}
}

// ゴミ箱の**宛先**も検査点を通る。src だけを見ると、
// 登録済みの src から未登録のディレクトリへの移動が err == nil で成功し、違反記録も 0 件になる。
// TrashDir はテストが自由に渡せるので、1 行間違えると実データの場所へファイルが移る。
func TestTrashDestGoesThroughHook(t *testing.T) {
	f := newDeleteFixture(t, Entry{ID: "testcache", Label: "テストキャッシュ", Tier: 1,
		Risk: RiskConfirm, DeleteVia: "trash", Recover: "ゴミ箱から戻せます"}, 64)
	// 一時領域配下だが **sandbox に登録しない** 宛先 (「登録し忘れ」の再現)
	unregistered := filepath.Join(t.TempDir(), "unregistered-trash")
	f.opt.TrashDir = unregistered
	rep, err := Delete(context.Background(), []Result{f.scan(t)}, f.opt)
	if err != nil {
		t.Fatalf("Delete 自体が失敗した: %v", err)
	}
	if got := rep.Entries[0].Items[0].Outcome; got != OutcomeFailed {
		t.Errorf("未登録の宛先への移動が止まらなかった: outcome=%s reason=%q", got, rep.Entries[0].Items[0].Reason)
	}
	if !exists(f.target) {
		t.Error("止まったのに元を消した")
	}
	if _, err := os.Stat(unregistered); err == nil {
		t.Error("未登録の宛先ディレクトリを作った (検査点は MkdirAll の前に置くこと)")
	}
	// 違反として記録されていること (沈黙のまま素通りしない)
	if got := takeSandboxViolations("trash-dest"); len(got) == 0 {
		t.Error("違反記録が 0 件 (ハーネスが見ていない)")
	}
}

// 記録の置き場も**作る前に**検査点を通る。AST ゲートは「消す・動かす」だけを
// 見る設計なので、ここが無いと実ディレクトリと 0 バイトの JSON を作れてしまう。
func TestHistoryCreateGoesThroughHook(t *testing.T) {
	f := newDeleteFixture(t, rmEntry, 64)
	unregistered := filepath.Join(t.TempDir(), "unregistered-history")
	f.opt.HistoryDir = unregistered
	if _, err := Delete(context.Background(), []Result{f.scan(t)}, f.opt); err == nil {
		t.Fatal("未登録の置き場でも削除を続けた")
	}
	if _, err := os.Stat(unregistered); err == nil {
		t.Error("未登録の置き場を作った (検査点は MkdirAll の前に置くこと)")
	}
	if !exists(f.target) {
		t.Error("記録を残せないのに消した")
	}
	if got := takeSandboxViolations("history-create"); len(got) == 0 {
		t.Error("違反記録が 0 件 (ハーネスが見ていない)")
	}
}

// 差し替わり・識別不能の文言は doctor の操作 (再スキャン) を案内する (本体は safefs。文言は trashMove が付け直す)。
func TestTrashMoveKeepsDoctorWording(t *testing.T) {
	dir := t.TempDir()
	sandboxAllow(t, dir)
	src := filepath.Join(dir, "src", "victim")
	mkfile(t, src, 1)
	dev, ino := identityOf(t, src)
	for _, c := range []struct {
		dev, ino uint64
		want     string
	}{{dev, ino + 1, "直前に別の実体へ差し替わりました (再スキャンしてください)"}, {0, 0, "走査時の実体を識別できません (再スキャンしてください)"}} {
		if _, err := trashMove(src, filepath.Join(dir, "Trash"), c.dev, c.ino); err == nil || err.Error() != c.want {
			t.Errorf("err = %v, want %q", err, c.want)
		}
	}
	if !exists(src) {
		t.Fatal("移動元が動いた")
	}
}

// cli の非 ref 版は、まだ在るのに候補から外れた Item が混ざると (候補の Item が残っていても) 実行しない。
// コマンドの効果は Item ごとに絞れないので、実行すると確認画面で「省く」と出した Item まで消す。
func TestDeleteCLISkipsCommandWhenSomeTargetsAreNoLongerCandidates(t *testing.T) {
	f := newDeleteFixture(t, cliEntry, 64)
	f.run.resp = map[string]cmdResp{"faketool purge": {rc: 0}}
	scanned := f.scan(t)
	child := filepath.Join(f.target, "blob")
	if len(scanned.Items) == 0 || !exists(child) {
		t.Fatalf("前提が崩れている: items=%v child の有無=%v", scanned.Items, exists(child))
	}
	scanned.Items = append(scanned.Items, Item{Path: child, Size: 1024})
	for _, dry := range []bool{true, false} {
		rep := f.deleteWith(t, scanned, dry)
		if got := rep.Entries[0].Outcome; got != OutcomeFailed {
			t.Errorf("dryRun=%v: outcome = %s (failed であるべき。一部の対象が候補から外れている)", dry, got)
		}
	}
	for _, line := range f.run.callLines() {
		if line == "faketool purge" {
			t.Fatalf("候補から外れた対象が混ざっているのにコマンドを実行した: %v", f.run.callLines())
		}
	}
}

// ConsentedTargets は下見の Planned のエントリと Item だけを残す。plan のパスは validateTarget を通した形
// (/var → /private/var) なので、選択の側の /var の形とも一致する。
func TestConsentedTargets(t *testing.T) {
	sel := []Result{
		{Entry: Entry{ID: "rm"}, Items: []Item{
			{Path: "/var/folders/x/keep", Size: 1}, {Path: "/var/folders/x/dropped", Size: 2}, {Path: "/var/folders/x/unplanned", Size: 4}}},
		{Entry: Entry{ID: "sim"}, Items: []Item{{Path: "/Library/a", Ref: "R1", Size: 8}, {Path: "/Library/b", Ref: "R2", Size: 16}}},
		{Entry: Entry{ID: "failed"}, Items: []Item{{Path: "/tmp/x/a", Size: 32}}},
		{Entry: Entry{ID: "rm"}, Items: []Item{{Path: "/var/folders/x/keep", Size: 1}}}, // 重複
	}
	plan := DeleteReport{Entries: []EntryOutcome{
		{ID: "rm", Method: methodRM, Outcome: OutcomePlanned, Items: []ItemOutcome{
			{Path: "/private/var/folders/x/keep", Outcome: OutcomePlanned},
			{Path: "/private/var/folders/x/dropped", Outcome: OutcomeFailed}}},
		{ID: "sim", Method: methodCLI, Outcome: OutcomePlanned, Items: []ItemOutcome{
			{Path: "/elsewhere", Ref: "R2", Outcome: OutcomePlanned}}},
		{ID: "failed", Method: methodRM, Outcome: OutcomeFailed, Items: []ItemOutcome{{Path: "/tmp/x/a", Outcome: OutcomePlanned}}},
	}}
	got := ConsentedTargets(plan, sel)
	if len(got) != 2 {
		t.Fatalf("対象 = %+v (rm と sim の 2 件のはず)", got)
	}
	if r := got[0]; r.Entry.ID != "rm" || len(r.Items) != 1 || r.Items[0].Path != "/var/folders/x/keep" || r.Size != 1 {
		t.Errorf("rm = %+v (keep だけが残り Size も 1 のはず)", r)
	}
	if r := got[1]; r.Entry.ID != "sim" || len(r.Items) != 1 || r.Items[0].Ref != "R2" {
		t.Errorf("sim = %+v (cli は Ref で照合し R2 だけが残るはず)", r)
	}
}

// cli の非 ref 版は、同意していない候補 (内訳から一部だけを選んだ / 確認の後に増えた) があれば実行しない。
// コマンドは走査し直した候補の全部に効くので、実行すると選んでいない対象まで消える。全部を選べば実行する。
func TestDeleteCLISkipsCommandWhenCandidatesOutsideConsent(t *testing.T) {
	f := newDeleteFixture(t, cliEntry, 64)
	mkfile(t, filepath.Join(f.target, "blob2"), 64)
	f.entry.Paths = []string{"~/Library/Caches/testcache/*"}
	f.opt.Catalog = []Entry{f.entry}
	f.run.resp = map[string]cmdResp{"faketool purge": {rc: 0}}
	scanned := f.scan(t)
	if len(scanned.Items) != 2 {
		t.Fatalf("前提が崩れている: 候補が %d 件 (2 件のはず): %+v", len(scanned.Items), scanned.Items)
	}
	one := scanned.WithItems(scanned.Items[:1])
	for _, dry := range []bool{true, false} {
		rep := f.deleteWith(t, one, dry)
		if got := rep.Entries[0].Outcome; got != OutcomeFailed {
			t.Errorf("dryRun=%v: outcome = %s (failed であるべき。選んでいない候補がある)", dry, got)
		}
	}
	for _, line := range f.run.callLines() {
		if line == "faketool purge" {
			t.Fatalf("選んでいない候補があるのにコマンドを実行した: %v", f.run.callLines())
		}
	}
	if rep := f.deleteWith(t, scanned, false); rep.Entries[0].Outcome == OutcomeFailed {
		t.Errorf("全部を選んだのに実行しない: %+v", rep.Entries[0])
	}
}

// 確認の後に ~/go の symlink を付け替えると、go clean -modcache は付け替えた先 (B) を消し、同意した A は残る。
// 確かめは「走査し直しに A が出ない」だけで消えたと読まず、A の実体がまだ在れば「残っている」と数える。
func TestDeleteVerifyCountsSurvivingItemAsRemaining(t *testing.T) {
	got, consented := deleteGoModcacheWithSwap(t, nil)
	if got.Freed != 0 {
		t.Errorf("同意した対象は残っているのに freed=%d", got.Freed)
	}
	if got.Outcome != OutcomeIncomplete || !slices.Contains(got.Remaining, consented) {
		t.Errorf("outcome=%s remaining=%v (incomplete で、%s が残っていると数えるべき)", got.Outcome, got.Remaining, consented)
	}
	if it := got.Items[0]; it.Outcome != OutcomeIncomplete || it.Reason != itemReasonRemained {
		t.Errorf("item = %s %q (残っているのに削除したと記録している)", it.Outcome, it.Reason)
	}
}

// 残った対象の中身が一部だけ消えていたら、残りの大きさは走査の時の値でなく今の大きさで数える
// (走査の時の値で数えると、実際に減った分を解放した量に数えない)。
func TestDeleteVerifyMeasuresSurvivingItemNow(t *testing.T) {
	got, _ := deleteGoModcacheWithSwap(t, func(consented string) {
		rmFixture(t, filepath.Join(consented, "cache", "x"))
		mkfile(t, filepath.Join(consented, "cache", "y"), 4)
	})
	if got.AfterSize <= 0 || got.AfterSize >= got.BeforeSize {
		t.Errorf("残りの大きさ %d が、減った後の今の大きさになっていない (走査の時 %d)", got.AfterSize, got.BeforeSize)
	}
	if got.Freed != got.BeforeSize-got.AfterSize {
		t.Errorf("freed=%d (走査の時 %d - 今 %d)", got.Freed, got.BeforeSize, got.AfterSize)
	}
}

// 元のパスに在るのが別の実体 (消えた後に作り直されたもの) なら、同意した対象は消えたと数える。ただし作り直された分が
// 取っている場所は、解放した量から引く。
func TestDeleteVerifyCountsReplacedItemAsGone(t *testing.T) {
	got, _ := deleteGoModcacheWithSwap(t, func(consented string) {
		rmFixture(t, consented)
		mkfile(t, filepath.Join(consented, "cache", "z"), 4)
	})
	if got.Outcome != OutcomeDeleted || len(got.Remaining) != 0 || got.Items[0].Outcome != OutcomeDeleted {
		t.Errorf("outcome=%s item=%s remaining=%v (作り直された別の実体を、同意した対象の残りと数えている)",
			got.Outcome, got.Items[0].Outcome, got.Remaining)
	}
	if got.AfterSize <= 0 || got.Freed != got.BeforeSize-got.AfterSize {
		t.Errorf("after=%d freed=%d (走査の時 %d。作り直された分の大きさを解放した量に数えている)", got.AfterSize, got.Freed, got.BeforeSize)
	}
}

// 残った対象の今の大きさを測れなければ (中に読めない dir がある)、残っていると数え、解放した量は出さない
// (走査の時の大きさで代わりに数えると、走査の後に増えていた分を解放した量に数える)。
func TestDeleteVerifyReportsNoFreedWhenSurvivorUnmeasurable(t *testing.T) {
	got, consented := deleteGoModcacheWithSwap(t, func(consented string) {
		locked := filepath.Join(consented, "cache", "locked")
		mkfile(t, filepath.Join(locked, "f"), 4)
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	})
	if got.Freed != 0 || got.Outcome != OutcomeIncomplete || !slices.Contains(got.Remaining, consented) {
		t.Errorf("freed=%d outcome=%s remaining=%v (測れない残りを抱えたまま解放した量を出している)", got.Freed, got.Outcome, got.Remaining)
	}
	if it := got.Items[0]; it.Outcome != OutcomeIncomplete || it.Reason != itemReasonUnverified {
		t.Errorf("item = %s %q (消えたか分からないのに削除したと記録している)", it.Outcome, it.Reason)
	}
}

// survivorItem は dir を走査した形の実行済みの対象にする (dev, ino は今の dir のもの)。
func survivorItem(t *testing.T, dir string) ItemOutcome {
	t.Helper()
	fi, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	dev, ino, _ := statIdentity(fi)
	return ItemOutcome{Path: dir, Outcome: OutcomeDeleted, dev: dev, ino: ino}
}

// hard link を共有する 2 つの対象が残っていたら、共有するブロックは 1 回だけ数える (du と同じ)。
func TestVerifyUnlistedCountsSharedHardLinkOnce(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	mkfile(t, filepath.Join(a, "f"), 64)
	if err := os.MkdirAll(b, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(a, "f"), filepath.Join(b, "f")); err != nil {
		t.Fatal(err)
	}
	one, err := duSize(context.Background(), a, map[[2]uint64]struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	out := EntryOutcome{Method: methodRM, Items: []ItemOutcome{survivorItem(t, a), survivorItem(t, b)}}
	verifyUnlisted(context.Background(), &out, nil, map[int]string{})
	if out.AfterSize >= 2*one.Size || len(out.Remaining) != 2 {
		t.Errorf("after=%d (a だけで %d。共有するファイルを 2 回数えている) remaining=%v", out.AfterSize, one.Size, out.Remaining)
	}
}

// rm は一時名へ改名してから消すので、RemoveAll が途中で失敗した残りは一時名に在る。元のパスに無いだけで消えたと数えない。
func TestVerifyUnlistedFindsRemainsUnderStagedName(t *testing.T) {
	parent := t.TempDir()
	staged := filepath.Join(parent, ".glogx-delete-0123456789abcdef")
	mkfile(t, filepath.Join(staged, "left"), 16)
	it := survivorItem(t, staged)
	it.Path, it.Staged, it.Outcome = filepath.Join(parent, "cache"), filepath.Base(staged), OutcomeIncomplete
	out := EntryOutcome{Method: methodRM, Items: []ItemOutcome{it}}
	verifyUnlisted(context.Background(), &out, nil, map[int]string{})
	if out.AfterSize <= 0 || !slices.Contains(out.Remaining, staged) {
		t.Errorf("after=%d remaining=%v (一時名に残ったものを数えていない)", out.AfterSize, out.Remaining)
	}
}

// 測り直しは渡された ctx の期限で打ち切り、打ち切ったら「測れない」と返す (確認の上限を越えて全部を歩かない)。
func TestVerifyUnlistedStopsAtContextDeadline(t *testing.T) {
	dir := t.TempDir()
	for i := range 300 { // duSize は 256 件ごとに ctx を見る
		mkfile(t, filepath.Join(dir, fmt.Sprintf("f%03d", i)), 1)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := EntryOutcome{Method: methodRM, Items: []ItemOutcome{survivorItem(t, dir)}}
	if !verifyUnlisted(ctx, &out, nil, map[int]string{}) {
		t.Errorf("期限の切れた ctx で最後まで測った: after=%d", out.AfterSize)
	}
}

// deleteGoModcacheWithSwap は go-modcache の行を ~/go → A で走査し、go clean -modcache の実行の中で ~/go を B へ付け替えて
// B の pkg/mod を消してから (alsoInA があれば同意した A の pkg/mod にも手を加えて) 削除の結末を返す。
func deleteGoModcacheWithSwap(t *testing.T, alsoInA func(consented string)) (EntryOutcome, string) {
	t.Helper()
	env := testEnv(t)
	sandboxAllow(t, env.Home)
	sandboxAllowCommand(t, "go")
	a := filepath.Join(env.Home, "stores", "a")
	b := filepath.Join(env.Home, "stores", "b")
	for _, root := range []string{a, b} {
		mkfile(t, filepath.Join(root, "1.26.0", "pkg", "mod", "cache", "x"), 16)
	}
	goDir := filepath.Join(env.Home, "go")
	if err := os.Symlink(a, goDir); err != nil {
		t.Fatal(err)
	}
	e, _ := CatalogEntry("go-modcache")
	run := &deleteRunner{resp: map[string]cmdResp{
		"go env GOMODCACHE":  {stdout: filepath.Join(goDir, "1.26.0", "pkg", "mod") + "\n"},
		"go clean -modcache": {rc: 0},
	}}
	scanned := Scan(context.Background(), Options{Env: env, Run: run.run, Catalog: []Entry{e}, BootTime: okBoot}).Results[0]
	if scanned.Status != StatusOK || len(scanned.Items) != 1 {
		t.Fatalf("前提が崩れている: status=%s items=%v reason=%s", scanned.Status, scanned.Items, scanned.Reason)
	}
	consented := scanned.Items[0].Path
	run.onCall = func(args []string) {
		if strings.Join(args, " ") != "go clean -modcache" {
			return
		}
		// 走査し直しの後、go が GOMODCACHE を読む前に付け替えられた形
		rmFixture(t, goDir)
		if err := os.Symlink(b, goDir); err != nil {
			t.Error(err)
		}
		rmFixture(t, filepath.Join(b, "1.26.0", "pkg", "mod"))
		if alsoInA != nil {
			alsoInA(consented)
		}
	}
	rep, err := Delete(context.Background(), []Result{scanned}, DeleteOptions{Env: env, Run: run.run, BootTime: okBoot,
		Catalog: []Entry{e}, HistoryDir: sandboxTempDir(t, "history"), TrashDir: filepath.Join(env.Home, ".Trash"), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	if !exists(consented) {
		t.Fatalf("前提が崩れている: 同意した %s が消えている", consented)
	}
	return rep.Entries[0], consented
}

// 消えたと確かめられなかった項目のうち、「消した」「ゴミ箱へ移した」と記録しているものだけを未完了にする。実行の時に既に
// 未完了の項目はその理由を残し、ゴミ箱の移動先は残す。失敗した項目は書き換えない。
func TestMarkUnconfirmedRewritesOnlyClaimedItems(t *testing.T) {
	out := EntryOutcome{Items: []ItemOutcome{
		{Path: "/a", Outcome: OutcomeDeleted},
		{Path: "/b", Outcome: OutcomeTrashed, Dest: "/trash/b"},
		{Path: "/c", Outcome: OutcomeIncomplete, Reason: "一部だけ消えた可能性があります: x"},
		{Path: "/d", Outcome: OutcomeFailed, Reason: "exit 1"},
		{Path: "/e", Outcome: OutcomeDeleted},
	}}
	markUnconfirmed(&out, map[int]string{0: itemReasonRemained, 1: itemReasonRemained, 2: itemReasonRemained, 3: itemReasonUnverified})
	want := []ItemOutcome{
		{Path: "/a", Outcome: OutcomeIncomplete, Reason: itemReasonRemained},
		{Path: "/b", Outcome: OutcomeIncomplete, Reason: itemReasonRemained, Dest: "/trash/b"},
		{Path: "/c", Outcome: OutcomeIncomplete, Reason: "一部だけ消えた可能性があります: x"},
		{Path: "/d", Outcome: OutcomeFailed, Reason: "exit 1"},
		{Path: "/e", Outcome: OutcomeDeleted},
	}
	for i := range want {
		if g, w := out.Items[i], want[i]; g.Outcome != w.Outcome || g.Reason != w.Reason || g.Dest != w.Dest {
			t.Errorf("items[%d] = %s %q dest=%q, want %s %q dest=%q", i, g.Outcome, g.Reason, g.Dest, w.Outcome, w.Reason, w.Dest)
		}
	}
}
