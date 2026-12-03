package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jiikko/dotfiles/src/tuikit/toast"

	"glogx/internal/app"
	"glogx/internal/doctorview"
	"glogx/internal/extcmd"
	"glogx/internal/gitdata"
	"glogx/internal/gitexec"
	"glogx/internal/statusview/statusviewtest"
	"glogx/internal/term"
	"glogx/internal/testenv"

	tea "charm.land/bubbletea/v2"

	"github.com/jiikko/dotfiles/src/testwait"
)

// b → y/N → git push (glogx の独自機能)。
// push/pull 確認は Enter を y と同じ「実行」として扱う (ユーザー要望 2026-07-21)。
func TestBrowseConfirmEnterConfirms(t *testing.T) {
	// push: Enter で実行
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.statuses[m.commits[0].SHA] = gitdata.StateUnpushed
	stubPushPlan(t, gitdata.PushPlan{N: 1, Exact: true})
	var pushed int
	testenv.Restore(t, &runGitPush)
	runGitPush = func(context.Context) error { pushed++; return nil }
	m.handleKey("b")
	if !m.actModal.pushConfirm {
		t.Fatal("b で push 確認に入らない")
	}
	if _, cmd := m.handleKey("enter"); cmd == nil || !m.actModal.pushing || m.actModal.pushConfirm {
		t.Fatalf("Enter で push が実行されない: cmd=%v pushing=%v confirm=%v", cmd != nil, m.actModal.pushing, m.actModal.pushConfirm)
	}
	// pull: Enter で実行
	m2 := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	testenv.Restore(t, &runGitPullRebase)
	runGitPullRebase = func(context.Context) error { return nil }
	m2.handleKey("u")
	if !m2.actModal.pullConfirm {
		t.Fatal("u で pull 確認に入らない")
	}
	if _, cmd := m2.handleKey("enter"); cmd == nil || !m2.actModal.pulling || m2.actModal.pullConfirm {
		t.Fatalf("Enter で pull が実行されない: cmd=%v pulling=%v confirm=%v", cmd != nil, m2.actModal.pulling, m2.actModal.pullConfirm)
	}
}

// C → claude update (確認なし即実行。glogx の独自機能)。
func TestBrowseUpdateFlow(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	var calls int
	testenv.Restore(t, &runClaudeUpdate)
	runClaudeUpdate = func() (string, string, string, error) { calls++; return "2.1.216", "2.2.0", "", nil }

	// C 直後は「既に latest か」の判定中で、モーダルはまだ出ない (早期リターン時に
	// 一瞬モーダルが光るのを防ぐ 2 段構え。ユーザー指摘 2026-08-12)
	_, cmd := m.handleKey("C")
	if cmd == nil || m.actModal.anyUpdating() {
		t.Fatalf("C 直後にモーダルが立っている (判定前に updating が立つと早期リターンで光る): cmd=%v updating=%v", cmd != nil, m.actModal.updatingTargets())
	}
	// 判定 Cmd を実行 → テスト環境はキャッシュ無しなので updateBeginMsg → 実更新開始
	var begin tea.Msg
	var walk func(tea.Msg)
	walk = func(msg tea.Msg) {
		switch v := msg.(type) {
		case tea.BatchMsg:
			for _, c := range v {
				if c != nil {
					walk(c())
				}
			}
		case updateBeginMsg:
			begin = v
		}
	}
	walk(cmd())
	if begin == nil {
		t.Fatal("判定 Cmd が updateBeginMsg を返さない")
	}
	_, runCmd := m.Update(begin)
	if runCmd == nil || !m.actModal.isUpdating("claude") {
		t.Fatalf("updateBeginMsg で claude update が始まらない: cmd=%v updating=%v", runCmd != nil, m.actModal.updatingTargets())
	}
	cmd = runCmd
	// 実行中は spinner モーダルが出て、終了できない旨も表示する
	m.width, m.height = 80, 20
	if v := term.StripANSI(m.View().Content); !strings.Contains(v, "claude update") || !strings.Contains(v, "updating") ||
		!strings.Contains(v, "完了まで終了できません") {
		t.Fatal("claude update 実行中モーダルが描画されない")
	}
	// update 中は Ctrl-G/Ctrl-C で終了できない (自己更新の途中 kill を防ぐ)
	if _, qcmd := m.handleKey("ctrl+g"); qcmd != nil || m.done || !m.actModal.anyUpdating() {
		t.Fatalf("update 中に Ctrl-G で終了してしまう: cmd=%v done=%v", qcmd != nil, m.done)
	}
	// cmd を実行して updateMsg を配送
	var deliver func(msg tea.Msg)
	deliver = func(msg tea.Msg) {
		switch v := msg.(type) {
		case tea.BatchMsg:
			for _, c := range v {
				if c != nil {
					deliver(c())
				}
			}
		case updateMsg:
			m.Update(v)
		}
	}
	deliver(cmd())
	if calls != 1 {
		t.Fatalf("claude update 実行回数 = %d, want 1", calls)
	}
	if m.actModal.anyUpdating() {
		t.Fatal("updateMsg 後も updating のまま")
	}
	// 変わった場合は成功トーストに "vX → vY" が出る (旧: キー待ちの結果ダイアログ)
	if !m.toast.Visible() || !m.toast.OK() || !strings.Contains(m.toast.Text(), "v2.1.216 → v2.2.0") {
		t.Fatalf("バージョン変化がトーストに出ない: visible=%v ok=%v text=%q", m.toast.Visible(), m.toast.OK(), m.toast.Text())
	}
	// トーストなのでキー待ちで塞がらない: 通常キーは本来の動作 (カーソル移動) をする
	if _, _ = m.handleKey("j"); m.cursor != 0 {
		t.Fatalf("トースト表示中に j が消費された (cursor=%d)", m.cursor)
	}

	// 変わらなかった場合。🚨 ここで「最新版です」と言わないことがこのテストの主張:
	// update が走った上で before == after なのは「CLI が更新しなかった」であって、
	// 「これが最新である」は glogx には言えない (CLI は stale なキャッシュを見て
	// 更新不要と判断しても exit 0 で成功する)。CLI の言い分 (note) を添えて事実だけ出す。
	m2 := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	runClaudeUpdate = func() (string, string, string, error) {
		return "2.2.0", "2.2.0", "claude is already up to date.", nil
	}
	_, cmd2 := m2.handleKey("C")
	deliverUpdateMsg(m2, cmd2)
	if !m2.toast.Visible() || !strings.Contains(m2.toast.Text(), "変化なし") || !strings.Contains(m2.toast.Text(), "v2.2.0") {
		t.Fatalf("変化なしがトーストに出ない: visible=%v text=%q", m2.toast.Visible(), m2.toast.Text())
	}
	if strings.Contains(m2.toast.Text(), "最新版") {
		t.Fatalf("update 実行結果を「最新版」と偽っている: text=%q", m2.toast.Text())
	}
	if !strings.Contains(m2.toast.Text(), "claude is already up to date.") {
		t.Fatalf("CLI の言い分 (note) がトーストに出ない: text=%q", m2.toast.Text())
	}
}

// 更新失敗 (runClaudeUpdate が err を返す) 経路: updating が必ず解けて error トーストに
// エラー理由が出る。updateTimeout 超過時のエラーもこの経路を通るため、無限ブロックからの
// 復帰 (updating 解除 → q/Ctrl-C が再び効く) を保証する回帰テスト。
func TestBrowseUpdateFailureShowsDialogAndClearsUpdating(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	testenv.Restore(t, &runClaudeUpdate)
	runClaudeUpdate = func() (string, string, string, error) {
		return "2.1.216", "", "", errors.New("claude update がタイムアウトしました (5m0s)")
	}

	_, cmd := m.handleKey("C")
	deliverUpdateMsg(m, cmd)

	if m.actModal.anyUpdating() {
		t.Fatal("更新失敗後も updating のまま (無限ブロックから復帰できない)")
	}
	if !m.toast.Visible() || m.toast.OK() || !strings.Contains(m.toast.Text(), "更新に失敗") || !strings.Contains(m.toast.Text(), "タイムアウト") {
		t.Fatalf("失敗理由が error トーストに出ない: visible=%v ok=%v text=%q", m.toast.Visible(), m.toast.OK(), m.toast.Text())
	}
	// 失敗文言は w でコピーできるよう lastWarning にも残る (showWarning 経由)
	if !strings.Contains(m.lastWarning, "更新に失敗") {
		t.Fatalf("更新失敗が lastWarning に残らない (w でコピーできない): %q", m.lastWarning)
	}
	// updating が解けたので q は本来の終了として効く (トーストはキー待ちで塞がない)
	m.handleKey("q")
	if !m.done {
		t.Fatal("updating 解除後に q で終了できない")
	}
}

// quit (Ctrl-C) 時に走行中の push/pull が孤児化しないよう actModal.stop() が実行中の git を
// cancel する (leak 監査 2026-07-23: stall 中に Ctrl-C で抜けると git 子プロセスが孤児化する穴)。
// stub を ctx.Done() で block させ、stop() で解除されることを確認する。
func TestActionModalStopCancelsRunningPush(t *testing.T) {
	testenv.Restore(t, &runGitPush)
	runGitPush = func(ctx context.Context) error {
		<-ctx.Done() // cancel されるまでブロック (stall した git を模す)
		return ctx.Err()
	}

	a := &actionModal{pushConfirm: true}
	consumed, action := a.handleKey("y")
	if !consumed || action == nil || !a.pushing {
		t.Fatalf("push が始まらない: consumed=%v action=%v pushing=%v", consumed, action != nil, a.pushing)
	}
	if a.cancel == nil {
		t.Fatal("走行中 push の cancel が保持されていない (quit で中断できない)")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- action() }() // action は runGitPush(ctx) で block
	a.stop()                         // quit 相当: 走行中 push を cancel
	msg := testwait.Recv(t, "stop() が走行中 push を cancel しなかった (git が孤児化する)", done, testwait.Within(2*time.Second))
	if pm, ok := msg.(pushMsg); !ok || pm.err == nil {
		t.Errorf("cancel 後の結果 = %#v; want pushMsg{err=context.Canceled}", msg)
	}
}

// push 演出の時間経過が app.TimeNow シームを通ることを固定時計で pin する。上の
// TestBrowsePushFlow は pushAnimNext のゼロ値書き換えで段を進めるため、実装が time.Now 直呼びに
// 退行しても green のままになる。こちらは時計を凍結し「実時間がいくら経っても、凍結時計が
// pushAnimStep 進むまでは段が進まない」ことでシーム経由を守る。
func TestPushAnimUsesClockSeam(t *testing.T) {
	advance := testenv.StubClock(t)
	m := newTestBrowse(t, 2, map[string]gitdata.CIState{}, nil)
	m.statuses[m.commits[0].SHA] = gitdata.StateUnpushed
	m.statuses[m.commits[1].SHA] = gitdata.StateUnpushed
	if !m.startPushAnim() {
		t.Fatal("未 push が 2 件あるのに startPushAnim が始まらない")
	}
	fireTick(m)
	if _, ok := m.statuses[m.commits[1].SHA]; !ok {
		t.Fatal("凍結時計で pushAnimStep 経過前なのに演出が進んだ (time.Now 直呼びの疑い)")
	}
	advance(pushAnimStep)
	fireTick(m)
	if _, ok := m.statuses[m.commits[1].SHA]; ok {
		t.Fatal("凍結時計を pushAnimStep 進めても最古の unpushed が消えない")
	}
	if _, ok := m.pushSlides[m.commits[1].SHA]; !ok {
		t.Fatal("境界通過した区画の沈み込み開始時刻が記録されない")
	}
	// 沈み込みの掃除も凍結時計基準: pushSlideDuration 経過で区画が通常表示へ戻る
	advance(pushSlideDuration)
	fireTick(m)
	if _, ok := m.pushSlides[m.commits[1].SHA]; ok {
		t.Fatal("pushSlideDuration 経過後も沈み込みが掃除されない")
	}
}

func TestBrowsePushFlow(t *testing.T) {
	m := newTestBrowse(t, 2, map[string]gitdata.CIState{}, nil)
	m.statuses[m.commits[0].SHA] = gitdata.StateUnpushed
	m.statuses[m.commits[1].SHA] = gitdata.StateUnpushed // 2 コミットまとめて push するケース
	var pushed int
	testenv.Restore(t, &runGitPush)
	runGitPush = func(context.Context) error { pushed++; return nil }
	// b で確認に入り、n でキャンセル (push されない)
	m.handleKey("b")
	if !m.actModal.pushConfirm {
		t.Fatal("b で push 確認に入らない")
	}
	// 確認中は中央モーダルが出る (幅より狭いボックス + 左パディングでセンタリング)
	m.width, m.height = 80, 20
	if v := term.StripANSI(m.View().Content); !strings.Contains(v, "git push") || !strings.Contains(v, "push します") {
		t.Fatal("push 確認モーダルが描画されない")
	}
	m.handleKey("n")
	if m.actModal.pushConfirm || pushed != 0 {
		t.Fatalf("n でキャンセルされない: confirm=%v pushed=%d", m.actModal.pushConfirm, pushed)
	}
	// y で push が走り、成功で未 push が unknown へ落ちて再取得に乗る
	m.handleKey("b")
	_, cmd := m.handleKey("y")
	if cmd == nil || !m.actModal.pushing {
		t.Fatal("y で push が始まらない")
	}
	deliverMsgs(m, cmd(), func(msg tea.Msg) bool { _, ok := msg.(pushMsg); return ok })
	if pushed != 1 {
		t.Fatalf("push 実行回数 = %d, want 1", pushed)
	}
	if m.actModal.pushing {
		t.Fatal("pushMsg 後も pushing のまま")
	}
	// push 成功でまず演出が始まる: 未 push が古い順に 1 tick ごとにスピナー表示へ落ち、
	// push 境界の罫線が 1 段ずつ上へスライドする (startPushAnim)
	if !m.pushAnimating {
		t.Fatal("push 成功で演出が始まらない")
	}
	// pushAnimStep 経過前の tick では進まない (80ms tick ごとに 1 段進むと目で追えない)
	fireTick(m)
	if _, ok := m.statuses[m.commits[1].SHA]; !ok {
		t.Fatal("pushAnimStep 経過前に演出が進んだ")
	}
	// 以降は経過済みとして 1 tick = 1 段で進める
	m.pushAnimNext = time.Time{}
	fireTick(m)
	if _, ok := m.statuses[m.commits[1].SHA]; ok {
		t.Fatal("1 tick 目で最古の unpushed が消えない")
	}
	if m.statuses[m.commits[0].SHA] != gitdata.StateUnpushed {
		t.Fatal("tip が先に消えた (演出は古い順のはず)")
	}
	m.pushAnimNext = time.Time{}
	fireTick(m) // 残る tip が消える
	m.pushAnimNext = time.Time{}
	fireTick(m) // 全部消えた次の段で演出終了 → 再取得へ
	if m.pushAnimating {
		t.Fatal("演出が終わらない")
	}
	// 演出後はリスト全体のキャッシュが破棄され、全 SHA が再取得に乗る
	for i, c := range m.commits {
		if _, ok := m.statuses[c.SHA]; ok {
			t.Fatalf("push 成功後も commits[%d] の status キャッシュが残っている", i)
		}
	}
	if !m.fetching() || len(m.toFetch) != len(m.commits) {
		t.Fatalf("push 成功で全件再取得に入らない: fetching=%v toFetch=%d", m.fetching(), len(m.toFetch))
	}
	// CI 出現待ち (awaitCI) の対象は tip (最新の unpushed) だけ。途中のコミットには CI が走らないため
	newSHA := m.commits[0].SHA
	if !m.awaitCI[newSHA] {
		t.Fatal("push の tip が CI 出現待ちにならない")
	}
	if m.awaitCI[m.commits[1].SHA] || len(m.awaitCI) != 1 {
		t.Fatalf("tip 以外まで CI 出現待ちになった: %v", m.awaitCI)
	}
	// tip の「CI がまだ見えない (none)」応答は捨てられ、ネガティブキャッシュに乗らず
	// 再ポーリング。途中コミットの none は本物なので通常どおり残る
	m.Update(ciResultMsg{epoch: m.fetchEpoch, shas: []string{newSHA, m.commits[1].SHA}, batch: gitdata.CIBatch{Statuses: map[string]gitdata.CIState{
		newSHA: gitdata.StateNone, m.commits[1].SHA: gitdata.StateNone,
	}}})
	if _, ok := m.statuses[newSHA]; ok {
		t.Fatal("CI が見えない応答が statuses に残った (スピナーに戻るべき)")
	}
	if _, ok := m.fetched[newSHA]; ok {
		t.Fatal("CI が見えない応答が fetched に残った (ネガティブキャッシュされる)")
	}
	if !m.awaitCI[newSHA] {
		t.Fatal("CI が見えないのに出現待ちが止まった")
	}
	if m.statuses[m.commits[1].SHA] != gitdata.StateNone || m.fetched[m.commits[1].SHA] != gitdata.StateNone {
		t.Fatal("途中コミットの none (本物) まで捨てられた")
	}
	// ciPollMsg で再取得が走る (CI 未出現の SHA は追従対象)
	m.pendingFetches = 0 // 一括取得は完了済み (fetching() はここから導出。issue 224)
	if _, cmd := m.Update(ciPollMsg{gen: m.ciPollGen}); cmd == nil || !m.ciPollInFlight {
		t.Fatal("ciPollMsg で再取得が始まらない")
	}
	m.Update(ciPollResultMsg{batch: gitdata.CIBatch{Statuses: map[string]gitdata.CIState{newSHA: gitdata.StateNone}}})
	if !m.awaitCI[newSHA] || m.ciPollInFlight {
		t.Fatalf("ciPollResultMsg の後始末が効いていない: awaitCI=%v inFlight=%v", m.awaitCI, m.ciPollInFlight)
	}
	// CI が見えたら (pending) 出現待ちを卒業し、以降は statuses 起点で完了まで追う
	m.Update(ciResultMsg{epoch: m.fetchEpoch, shas: []string{newSHA}, batch: gitdata.CIBatch{Statuses: map[string]gitdata.CIState{newSHA: gitdata.StatePending}}})
	if m.awaitCI[newSHA] {
		t.Fatal("CI が見えても出現待ちから外れない")
	}
	if !m.ciPolling {
		t.Fatal("pending が見えたのに追従チェーンが張られていない")
	}
	if m.statuses[newSHA] != gitdata.StatePending {
		t.Fatalf("pending が反映されない: %v", m.statuses[newSHA])
	}
	if !m.toast.Visible() || !m.toast.OK() || !strings.Contains(m.toast.Text(), "push") {
		t.Fatalf("push 完了トーストが出ない: visible=%v ok=%v text=%q", m.toast.Visible(), m.toast.OK(), m.toast.Text())
	}
}

// u → y/N → git pull --rebase → 一覧の全面リロード (glogx の独自機能)。
func TestBrowsePullFlow(t *testing.T) {
	testenv.NewTempRepo(t, []string{"first", "second"}) // reloadAfterPull が実 git を読むため
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.opts = &Options{MaxCount: 20}
	var pulled int
	testenv.Restore(t, &runGitPullRebase)
	runGitPullRebase = func(context.Context) error { pulled++; return nil }
	// u で確認に入り、n でキャンセル
	m.handleKey("u")
	if !m.actModal.pullConfirm {
		t.Fatal("u で pull 確認に入らない")
	}
	m.width, m.height = 80, 20
	if v := term.StripANSI(m.View().Content); !strings.Contains(v, "pull --rebase") {
		t.Fatal("pull 確認モーダルが描画されない")
	}
	m.handleKey("n")
	if m.actModal.pullConfirm || pulled != 0 {
		t.Fatalf("n でキャンセルされない: confirm=%v pulled=%d", m.actModal.pullConfirm, pulled)
	}
	// y で pull が走り、成功で一覧が実 repo の内容にリロードされる
	m.handleKey("u")
	_, cmd := m.handleKey("y")
	if cmd == nil || !m.actModal.pulling {
		t.Fatal("y で pull が始まらない")
	}
	m.details["stale"] = []gitdata.CheckDetail{{Name: "old"}}
	m.cursor = 0
	var deliver func(msg tea.Msg)
	deliver = func(msg tea.Msg) {
		switch v := msg.(type) {
		case tea.BatchMsg:
			for _, c := range v {
				if c != nil {
					deliver(c())
				}
			}
		case pullMsg:
			m.Update(v)
		}
	}
	deliver(cmd())
	if pulled != 1 {
		t.Fatalf("pull 実行回数 = %d, want 1", pulled)
	}
	if m.actModal.pulling {
		t.Fatal("pullMsg 後も pulling のまま")
	}
	if len(m.commits) != 2 || m.commits[0].Subject != "second" {
		t.Fatalf("pull 後に一覧がリロードされない: %+v", m.commits)
	}
	if len(m.details) != 0 {
		t.Fatal("pull 後に旧 SHA の details キャッシュが残っている")
	}
	// 失敗は notice に出す (リロードしない)
	m2 := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	runGitPullRebase = func(context.Context) error {
		return errors.New("conflict のため rebase を中断して元に戻しました")
	}
	m2.handleKey("u")
	m2.handleKey("y")
	m2.Update(pullMsg{err: errors.New("conflict のため rebase を中断して元に戻しました")})
	if m2.toast.Visible() == false || m2.toast.OK() || !strings.Contains(m2.toast.Text(), "conflict") {
		t.Fatalf("pull 失敗トーストが出ない: visible=%v ok=%v text=%q", m2.toast.Visible(), m2.toast.OK(), m2.toast.Text())
	}
}

// newTestBrowseWithPrefix は tmux prefix を認識済みの一覧モデルを返す
// (prefixMsg の配達まで済ませる。prefix="" を渡せば tmux 外 = 機能オフの状態)。
func newTestBrowseWithPrefix(t *testing.T, prefix string) *browseModel {
	t.Helper()
	m := newTestBrowse(t, 2, map[string]gitdata.CIState{}, nil)
	m.width, m.height = 80, 20
	m.Update(prefixMsg{key: prefix})
	return m
}

// tmux prefix (popup 内では tmux に届かない) の誤爆フィードバック。
// prefix キー自体だけを飲んで右下 toast で通知し、続くキーは通常操作として処理する。
func TestBrowseTmuxPrefixFeedback(t *testing.T) {
	// prefix 単体: 飲んで案内を出す (カーソルは動かない)
	t.Run("prefix は飲んで案内", func(t *testing.T) {
		m := newTestBrowseWithPrefix(t, "ctrl+t")
		m.handleKey("ctrl+t")
		if !strings.Contains(m.toast.Text(), "効きません") || m.toast.Info() || m.toast.OK() {
			t.Fatalf("prefix の失敗 toast が出ない: text=%q info=%v ok=%v", m.toast.Text(), m.toast.Info(), m.toast.OK())
		}
		if m.cursor != 0 {
			t.Fatal("prefix 単体でカーソルが動いた")
		}
	})
	// 押し間違い後の打ち直しがそのまま効く (続くキーを飲まない・2 枚目の toast も出さない)
	t.Run("続くキーは通常操作", func(t *testing.T) {
		m := newTestBrowseWithPrefix(t, "ctrl+t")
		m.handleKey("ctrl+t")
		m.handleKey("j")
		if m.cursor != 1 {
			t.Fatal("prefix 直後のキーが飲み込まれてカーソルが動かない")
		}
		if strings.Contains(m.toast.Text(), "prefix+j") {
			t.Fatalf("prefix に続くキーで失敗 toast が出た: %q", m.toast.Text())
		}
	})
	// prefix 連打 (tmux のリテラル送信の癖) は毎回同じ案内を出すだけ
	t.Run("prefix 連打も案内のまま", func(t *testing.T) {
		m := newTestBrowseWithPrefix(t, "ctrl+t")
		m.handleKey("ctrl+t")
		m.handleKey("ctrl+t")
		if !strings.Contains(m.toast.Text(), "効きません") || m.cursor != 0 {
			t.Fatalf("prefix 連打の案内が出ない: text=%q cursor=%d", m.toast.Text(), m.cursor)
		}
	})
	// y/N 確認モーダル中はモーダルの語彙を優先: C-t は「任意キー = キャンセル」で
	// prefix 検知は発動しない (続く y が飲み込まれる事故の防止)
	t.Run("確認モーダル中はキャンセル語彙が優先", func(t *testing.T) {
		m := newTestBrowseWithPrefix(t, "ctrl+t")
		m.statuses[m.commits[0].SHA] = gitdata.StateUnpushed
		m.handleKey("b")
		if !m.actModal.pushConfirm {
			t.Fatal("b で push 確認に入らない")
		}
		m.handleKey("ctrl+t")
		if m.actModal.pushConfirm {
			t.Fatalf("確認モーダル中の C-t がキャンセルにならない: confirm=%v", m.actModal.pushConfirm)
		}
	})
	// tmux 外 (prefix 不明) では機能オフ = ctrl+t は何もしない
	t.Run("tmux 外では機能オフ", func(t *testing.T) {
		m := newTestBrowseWithPrefix(t, "")
		m.handleKey("ctrl+t")
		if m.toast.Visible() {
			t.Fatalf("tmux 外で prefix 案内が出た: %q", m.toast.Text())
		}
	})
}

// stubDetach は tmux の detach-client を差し替え、呼ばれたクライアント名を記録する。
func stubDetach(t *testing.T, err error) *[]string {
	t.Helper()
	testenv.Restore(t, &runTmuxDetachClient)
	var calls []string
	runTmuxDetachClient = func(client string) error {
		calls = append(calls, client)
		return err
	}
	return &calls
}

// pressThenExit はキーを順に押し、glogx が抜けた後の main の処理 (detachScratchOnExit) まで走らせる。
func pressThenExit(m *browseModel, keys ...string) {
	for _, k := range keys {
		m.handleKey(k)
	}
	detachScratchOnExit(m)
}

// scratch の中で開いた glogx では、prefix の次の t / C-t が tmux の bind t / C-t の代わりに scratch を閉じる。
// それ以外の次のキーと、scratch の外の glogx は今までどおり。
func TestBrowseTmuxPrefixClosesScratch(t *testing.T) {
	const client = "/dev/ttys089"
	scratchModel := func(t *testing.T) *browseModel {
		m := newTestBrowse(t, 2, map[string]gitdata.CIState{}, nil)
		m.width, m.height = 80, 20
		m.Update(prefixMsg{key: "ctrl+t", scratchClient: client})
		return m
	}
	for _, second := range []string{"t", "ctrl+t"} {
		t.Run("prefix の次の "+second+" で終了してから閉じる", func(t *testing.T) {
			calls := stubDetach(t, nil)
			m := scratchModel(t)
			m.handleKey("ctrl+t")
			if !strings.Contains(m.toast.Text(), "scratch") {
				t.Errorf("scratch の中の prefix の案内が閉じ方を言わない: %q", m.toast.Text())
			}
			m.handleKey(second)
			if !m.done && !m.zoom.closing() {
				t.Fatal("閉じるキーで glogx の終了の経路に入らない")
			}
			if len(*calls) != 0 {
				t.Fatalf("終了より先に detach した (後始末を素通りする): %v", *calls)
			}
			detachScratchOnExit(m)
			if len(*calls) != 1 || (*calls)[0] != client {
				t.Fatalf("抜けた後の detach の呼び出し = %v, want [%s]", *calls, client)
			}
		})
	}
	// 本番は閉じる演出が有効で、終了の経路は done ではなく演出の途中 (closing) に入る (テストの helper は演出を切っている)
	t.Run("閉じる演出が有効でも抜けた後に閉じる", func(t *testing.T) {
		calls := stubDetach(t, nil)
		m := scratchModel(t)
		m.zoom.off = false
		m.handleKey("ctrl+t")
		m.handleKey("t")
		if m.done || !m.zoom.closing() {
			t.Fatalf("前提が崩れた: 閉じる演出に入っていない (done=%v)", m.done)
		}
		detachScratchOnExit(m)
		if len(*calls) != 1 || (*calls)[0] != client {
			t.Fatalf("演出の途中で抜けたときの detach = %v, want [%s]", *calls, client)
		}
	})
	// 終了を止めている間 (doctor の削除) は閉じない。detach は popup ごと glogx を落とし、削除の中断の経路を素通りする
	t.Run("doctor の削除中は閉じない", func(t *testing.T) {
		calls := stubDetach(t, nil)
		m := scratchModel(t)
		m.doctorOv.Fixture().Show()
		m.doctorOv.Fixture().Delete(doctorview.DeleteRunning, nil)
		pressThenExit(m, "ctrl+t", "t")
		if m.done || len(*calls) != 0 {
			t.Fatalf("削除中に閉じた: done=%v detach=%v", m.done, *calls)
		}
	})
	t.Run("prefix の無い t では閉じない", func(t *testing.T) {
		calls := stubDetach(t, nil)
		m := scratchModel(t)
		pressThenExit(m, "t")
		if m.done || len(*calls) != 0 {
			t.Fatalf("prefix 無しで閉じた: done=%v detach=%v", m.done, *calls)
		}
	})
	t.Run("prefix の次が別のキーなら通常操作で、その後の t では閉じない", func(t *testing.T) {
		calls := stubDetach(t, nil)
		m := scratchModel(t)
		m.handleKey("ctrl+t")
		m.handleKey("j")
		if m.cursor != 1 {
			t.Fatal("prefix の次の j が通常操作にならない")
		}
		pressThenExit(m, "t")
		if m.done || len(*calls) != 0 {
			t.Fatalf("prefix から 2 つ目のキーで閉じた: done=%v detach=%v", m.done, *calls)
		}
	})
	t.Run("scratch の外では prefix の次の t でも閉じない", func(t *testing.T) {
		calls := stubDetach(t, nil)
		m := newTestBrowseWithPrefix(t, "ctrl+t")
		m.handleKey("ctrl+t")
		if strings.Contains(m.toast.Text(), "scratch") {
			t.Errorf("scratch の外で scratch を閉じる案内が出た: %q", m.toast.Text())
		}
		pressThenExit(m, "t")
		if m.done || len(*calls) != 0 {
			t.Fatalf("scratch の外で閉じた: done=%v detach=%v", m.done, *calls)
		}
	})
	t.Run("クライアントを読めないときは警告で出す", func(t *testing.T) {
		m := scratchModel(t)
		m.Update(prefixMsg{key: "ctrl+t", scratchErr: errors.New("tmux の @glogx_client を読めません")})
		if m.scratchClient != "" || !strings.Contains(m.lastWarning, "@glogx_client") {
			t.Fatalf("読めないときの状態: client=%q lastWarning=%q", m.scratchClient, m.lastWarning)
		}
	})
}

// クライアントのセッションが scratch のときだけ閉じる対象にする。問い合わせの失敗 (居なくなったクライアント) は対象にしない。
func TestPickScratchClient(t *testing.T) {
	for _, c := range []struct {
		name    string
		session string
		err     error
		want    string
	}{
		{"scratch", "scratch\n", nil, "/dev/ttys089"},
		{"別のセッション", "main\n", nil, ""},
		{"名前が scratch を含むだけ", "scratch2\n", nil, ""},
		{"問い合わせの失敗", "", errors.New("can't find client"), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := pickScratchClient("/dev/ttys089", func(string) (string, error) { return c.session, c.err })
			if got != c.want {
				t.Errorf("pickScratchClient = %q, want %q", got, c.want)
			}
		})
	}
}

// fakeScratchTmux は resolveScratchClient に渡す tmux の偽物。打たれた引数を記録し、オプションと各クライアントのセッションを返す。
type fakeScratchTmux struct {
	option   string
	sessions map[string]string
	failOn   string // この引数で始まる呼び出しを失敗させる
	calls    []string
}

func (f *fakeScratchTmux) run(args ...string) (string, error) {
	call := strings.Join(args, " ")
	f.calls = append(f.calls, call)
	if f.failOn != "" && strings.HasPrefix(call, f.failOn) {
		return "", errors.New("tmux failed")
	}
	switch args[0] {
	case "show-options":
		return f.option + "\n", nil
	case "set-option":
		if call != "set-option -gu "+scratchClientOption {
			return "", errors.New("unexpected: " + call)
		}
		f.option = ""
		return "", nil
	case "display-message":
		s, ok := f.sessions[args[3]]
		if !ok {
			return "", errors.New("can't find client")
		}
		return s + "\n", nil
	}
	return "", errors.New("unexpected: " + call)
}

// 起動時はオプションを読んで消し、結果を自分の pid の印つきで環境変数に残す。環境変数は自分の pid のときだけ使う
// (exec の再起動は pid が変わらない / 子の glogx は変わる)。失敗したときも空の結果を残す。
func TestResolveScratchClient(t *testing.T) {
	const pid = 4242
	run := func(f *fakeScratchTmux, env map[string]string) (string, error) {
		return resolveScratchClient(pid, func(k string) (string, bool) { v, ok := env[k]; return v, ok },
			func(k, v string) error { env[k] = v; return nil }, f.run)
	}
	t.Run("起動時に読んで消し、環境変数に残す", func(t *testing.T) {
		f := &fakeScratchTmux{option: "/dev/ttys089", sessions: map[string]string{"/dev/ttys089": "scratch"}}
		env := map[string]string{}
		got, err := run(f, env)
		if err != nil || got != "/dev/ttys089" {
			t.Fatalf("got %q err %v", got, err)
		}
		if f.option != "" {
			t.Error("読んだオプションを消していない (後の起動が古い名前を読む)")
		}
		if env[scratchClientEnv] != "4242:/dev/ttys089" {
			t.Errorf("環境変数 = %q", env[scratchClientEnv])
		}
	})
	for _, c := range []struct{ name, env, want string }{
		{"scratch の中", "4242:/dev/ttys089", "/dev/ttys089"},
		{"scratch の外", "4242:", ""},
	} {
		t.Run("再起動では環境変数を使いオプションを読み直さない ("+c.name+")", func(t *testing.T) {
			f := &fakeScratchTmux{option: "/dev/ttys100", sessions: map[string]string{"/dev/ttys100": "scratch"}}
			env := map[string]string{scratchClientEnv: c.env}
			got, err := run(f, env)
			if err != nil || got != c.want || len(f.calls) != 0 {
				t.Fatalf("got %q err %v calls %v, want %q で tmux を打たない", got, err, f.calls, c.want)
			}
		})
	}
	// 親の pid が自分の pid (4242) を頭に含む組 (42424) も、区切りの ':' で別物にする
	for _, parent := range []string{"1111", "42424"} {
		t.Run("子に引き継がれた親 ("+parent+") の値は使わない", func(t *testing.T) {
			f := &fakeScratchTmux{}
			env := map[string]string{scratchClientEnv: parent + ":/dev/ttys089"}
			got, err := run(f, env)
			if err != nil || got != "" {
				t.Fatalf("親の値 %q で scratch の中と判定した: got %q err %v", env[scratchClientEnv], got, err)
			}
			if env[scratchClientEnv] != "4242:" {
				t.Errorf("環境変数 = %q", env[scratchClientEnv])
			}
		})
	}
	for _, fail := range []string{"show-options", "set-option"} {
		t.Run(fail+" の失敗でも空の結果を残す", func(t *testing.T) {
			f := &fakeScratchTmux{option: "/dev/ttys089", sessions: map[string]string{"/dev/ttys089": "scratch"}, failOn: fail}
			env := map[string]string{}
			got, err := run(f, env)
			if err == nil || got != "" {
				t.Fatalf("got %q err %v", got, err)
			}
			if v, ok := env[scratchClientEnv]; !ok || v != "4242:" {
				t.Errorf("失敗のときに環境変数を残していない (再起動がオプションを読み直す): %q %v", v, ok)
			}
		})
	}
}

// detach は glogx の後始末 (子の看取り・IME の復元) を全部済ませてから打つ。detach すると popup ごと閉じて SIGHUP を受けるので、
// main の defer で最初に積む (最後に走る)。
func TestDetachScratchDeferredFirst(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	detach := strings.Index(s, "defer detachScratchOnExit(browse)")
	if detach < 0 {
		t.Fatal("main.go に defer detachScratchOnExit(browse) が無い")
	}
	for _, later := range []string{"defer waitPullCleanup()", "defer doctorview.WaitDoctorCleanup()", "defer browse.cancelAll()", "defer restore()"} {
		if i := strings.Index(s, later); i < 0 || i < detach {
			t.Errorf("%q が detach より先に積まれている (detach の後に走る) か無い", later)
		}
	}
}

// scratch のセッション名とクライアントの渡し方は Go の外 (スクリプトと tmux の設定) との写し。片方だけ変えると、
// scratch の中でも閉じる機能が気づかないうちに無効になる。
func TestScratchSessionNameMatchesScript(t *testing.T) {
	script, err := os.ReadFile("../../scripts/tmux_scratch_popup.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`[ "$session" = "` + scratchSessionName + `" ]`, "attach -t " + scratchSessionName} {
		if !strings.Contains(string(script), want) {
			t.Errorf("scripts/tmux_scratch_popup.sh に %q が無い (scratchSessionName と食い違う)", want)
		}
	}
	conf, err := os.ReadFile("../../_tmux.conf")
	if err != nil {
		t.Fatal(err)
	}
	want := "set -gF " + scratchClientOption + " '#{client_name}' ; display-popup"
	if n := strings.Count(string(conf), want); n != 2 {
		t.Errorf("_tmux.conf の glogx の bind (g と C-g) で %q が %d 回、want 2", want, n)
	}
}

// 未 push が 1 件も無いときは確認に入らない。
func TestBrowsePushNoUnpushed(t *testing.T) {
	m := newTestBrowse(t, 2, map[string]gitdata.CIState{}, nil)
	m.statuses[m.commits[0].SHA] = gitdata.StateSuccess
	m.statuses[m.commits[1].SHA] = gitdata.StateSuccess
	stubPushPlan(t, gitdata.PushPlan{N: 0, Exact: true})
	m.handleKey("b")
	if m.actModal.pushConfirm {
		t.Fatal("未 push なしで push 確認に入った")
	}
	// キー待ちのモーダルでなく右下トーストで出す (ユーザー要望 2026-07-25)
	if !m.toast.Visible() || m.toast.OK() || !strings.Contains(m.toast.Text(), "未 push のコミットはありません") {
		t.Fatalf("未 push なしの通知がトーストで出ない: visible=%v ok=%v text=%q", m.toast.Visible(), m.toast.OK(), m.toast.Text())
	}
	// 入場スライドを holding まで進めてから描画を見る (entering の途中は shown=0 で未描画)
	m.width, m.height = 80, 20
	m.maybeTick()
	for i := 0; i < 200 && m.toast.Phase() != toast.Holding; i++ {
		fireTick(m)
	}
	if v := term.StripANSI(m.View().Content); !strings.Contains(v, "未 push のコミットはありません") {
		t.Fatalf("トーストが描画されない (phase=%d frame=%d)", m.toast.Phase(), m.toast.Frame())
	}
	// トーストはキーを消費しない (モーダルと違い、次のキーが本来の動作をする)
	m.handleKey("j")
	if m.cursor != 1 {
		t.Fatalf("トースト表示中に j が消費された (cursor=%d, want 1)", m.cursor)
	}
}

// 実行中 (pushing/pulling) ガードは一般キーを飲むが、quit だけは updating のときのみブロック
// される (pushing/pulling 中の Ctrl-C は終了できる)。この非対称は claude update だけ自己
// バイナリ更新の中断が危険なため。抽出でこの分岐が壊れないよう固定する。
// push/pull 実行中の終了ガード (ユーザー選定 2026-07-23): 途中終了は不整合を招くので 1 回目の
// Ctrl-C はブロックし、2 回目で強制終了する。update は自己更新中断が危険なので常にブロック。
func TestBrowseRunningQuitGuard(t *testing.T) {
	// pushing 中: 一般キー (j) は飲まれてカーソルは動かない
	m := newTestBrowse(t, 3, map[string]gitdata.CIState{}, nil)
	m.statuses = statusesFor(m, gitdata.StateSuccess)
	m.actModal.pushing = true
	m.handleKey("j")
	if m.cursor != 0 {
		t.Errorf("pushing 中に j が飲まれずカーソルが動いた: cursor=%d", m.cursor)
	}
	// pushing 中の 1 回目 Ctrl-C はブロック (終了しない) し、force-quit を arm する
	if _, _ = m.handleKey("ctrl+c"); m.done {
		t.Error("pushing 中の 1 回目 Ctrl-C で終了してしまった (1 回目はブロックする契約)")
	}
	if !m.actModal.forceQuitArmed {
		t.Error("1 回目 Ctrl-C で force-quit が arm されていない")
	}
	// 2 回目の Ctrl-C で強制終了 (quit() が actModal.stop() で走行中 git を cancel)
	if _, _ = m.handleKey("ctrl+c"); !m.done {
		t.Error("pushing 中の 2 回目 Ctrl-C で強制終了できない")
	}

	// pulling も同じ (1 回目ブロック → 2 回目で終了)
	m2 := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m2.actModal.pulling = true
	if _, _ = m2.handleKey("ctrl+c"); m2.done {
		t.Error("pulling 中の 1 回目 Ctrl-C で終了してしまった")
	}
	if _, _ = m2.handleKey("ctrl+c"); !m2.done {
		t.Error("pulling 中の 2 回目 Ctrl-C で強制終了できない")
	}

	// updating 中: Ctrl-C は何回押しても終了しない (自己更新中断が危険。escape は updateTimeout のみ)
	m3 := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m3.actModal.beginUpdate("claude")
	m3.handleKey("ctrl+c")
	if _, _ = m3.handleKey("ctrl+c"); m3.done {
		t.Error("updating 中は Ctrl-C 2 回でも終了してはいけない (常にブロック)")
	}
}

// pullBlockedByDirtyTree: tracked の未コミット変更 (staged/unstaged) だけを検知し、
// untracked (??) は rebase を阻まないため無視する (u の dirty-tree 事前検知の要)。
func TestPullBlockedByDirtyTree(t *testing.T) {
	cases := []struct {
		name      string
		porcelain string
		want      bool
	}{
		{"クリーン", "", false},
		{"untracked のみは無害", "?? new.go\n?? tmp/\n", false},
		{"unstaged 変更", " M tui.go\n", true},
		{"staged 変更", "M  tui.go\n", true},
		{"untracked と tracked 混在", "?? new.go\n M tui.go\n", true},
	}
	for _, c := range cases {
		if got := pullBlockedByDirtyTree(c.porcelain); got != c.want {
			t.Errorf("%s: pullBlockedByDirtyTree()=%v, want %v", c.name, got, c.want)
		}
	}
}

func TestBrowseRerunFlow(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.statuses = statusesFor(m, gitdata.StateFailure)
	withFailedJob(m, 0, 7, gitdata.StateFailure)
	var gotJobID int64
	var gotRepo gitdata.Repo
	testenv.Restore(t, &runJobRerun)
	runJobRerun = func(_ context.Context, repo gitdata.Repo, jobID int64) error {
		gotRepo, gotJobID = repo, jobID
		return nil
	}
	m.openPanel()
	m.handleKey("j") // job へフォーカス
	// r で確認に入り、n でキャンセル (実行されない)
	m.handleKey("r")
	if !m.actModal.rerunConfirm || m.actModal.rerunJobName != "lint" {
		t.Fatalf("r で再実行確認に入らない: confirm=%v name=%q", m.actModal.rerunConfirm, m.actModal.rerunJobName)
	}
	if v := term.StripANSI(m.View().Content); !strings.Contains(v, "CI 再実行") || !strings.Contains(v, "lint") {
		t.Fatal("再実行確認モーダルが描画されない")
	}
	m.handleKey("n")
	if m.actModal.rerunConfirm || gotJobID != 0 {
		t.Fatalf("n でキャンセルされない: confirm=%v jobID=%d", m.actModal.rerunConfirm, gotJobID)
	}
	// y で実行され、成功でトースト + 猶予ポーリングが始まる
	m.handleKey("r")
	_, cmd := m.handleKey("y")
	if cmd == nil || !m.actModal.rerunning {
		t.Fatal("y で再実行が始まらない")
	}
	deliverMsgs(m, cmd(), func(msg tea.Msg) bool { _, ok := msg.(rerunMsg); return ok })
	if gotJobID != 7 || gotRepo.Owner != "o" || gotRepo.Name != "r" {
		t.Fatalf("gh run rerun の対象が違う: repo=%+v jobID=%d", gotRepo, gotJobID)
	}
	if m.actModal.rerunning {
		t.Fatal("rerunMsg 後も rerunning のまま")
	}
	if !m.toast.Visible() || !strings.Contains(m.toast.Text(), "再実行") {
		t.Fatalf("成功トーストが出ない: %q", m.toast.Text())
	}
	if m.panelGrace != rerunPollGrace {
		t.Fatalf("猶予ポーリングが張られない: grace=%d want %d", m.panelGrace, rerunPollGrace)
	}
}

func TestBrowseRerunGuards(t *testing.T) {
	testenv.Restore(t, &runJobRerun)
	called := false
	runJobRerun = func(context.Context, gitdata.Repo, int64) error { called = true; return nil }
	// StatusContext (CheckID=0) は再実行不可
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.statuses = statusesFor(m, gitdata.StateFailure)
	withFailedJob(m, 0, 0, gitdata.StateFailure)
	m.openPanel()
	m.handleKey("j")
	m.handleKey("r")
	if m.actModal.rerunConfirm || !strings.Contains(m.toast.Text(), "GitHub Actions") {
		t.Fatalf("StatusContext job で確認に入った / トーストが出ない: %q", m.toast.Text())
	}
	// 失敗以外の job は再実行不可
	m2 := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m2.statuses = statusesFor(m2, gitdata.StateSuccess)
	withFailedJob(m2, 0, 7, gitdata.StateSuccess)
	m2.openPanel()
	m2.handleKey("j")
	m2.handleKey("r")
	if m2.actModal.rerunConfirm || !strings.Contains(m2.toast.Text(), "失敗") {
		t.Fatalf("成功 job で確認に入った / トーストが出ない: %q", m2.toast.Text())
	}
	// タイトル行フォーカス (job 未選択) では確認に入らず、選択を促すトーストを出す
	// (o/Y と挙動を揃える。UX 統一のためユーザー判断で無言 no-op から変更)
	m2.toast.Clear()
	m2.panelCursor = -1
	m2.handleKey("r")
	if m2.actModal.rerunConfirm {
		t.Fatal("タイトル行フォーカスで r が確認に入った")
	}
	if !strings.Contains(m2.toast.Text(), "job を選択") {
		t.Fatalf("タイトル行フォーカスの r で選択を促すトーストが出ない: %q", m2.toast.Text())
	}
	// o (ブラウザで開く) も同様に選択を促す (o/r/Y の挙動統一)
	m2.toast.Clear()
	m2.handleKey("o")
	if !strings.Contains(m2.toast.Text(), "job を選択") {
		t.Fatalf("タイトル行フォーカスの o で選択を促すトーストが出ない: %q", m2.toast.Text())
	}
	if called {
		t.Fatal("ガード経路で runJobRerun が呼ばれた")
	}
}

func TestBrowseRerunFailureShowsToast(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.statuses = statusesFor(m, gitdata.StateFailure)
	withFailedJob(m, 0, 7, gitdata.StateFailure)
	testenv.Restore(t, &runJobRerun)
	runJobRerun = func(context.Context, gitdata.Repo, int64) error { return errors.New("run cannot be rerun") }
	m.openPanel()
	m.handleKey("j")
	m.handleKey("r")
	_, cmd := m.handleKey("y")
	if cmd == nil {
		t.Fatal("y で再実行が始まらない")
	}
	deliverMsgs(m, cmd(), func(msg tea.Msg) bool { _, ok := msg.(rerunMsg); return ok })
	if m.actModal.rerunning {
		t.Fatal("失敗後も rerunning のまま")
	}
	if !m.toast.Visible() || m.toast.OK() || !strings.Contains(m.toast.Text(), "失敗") {
		t.Fatalf("失敗トーストが出ない: %q ok=%v", m.toast.Text(), m.toast.OK())
	}
	if m.panelGrace != 0 {
		t.Fatal("失敗なのに猶予ポーリングが張られた")
	}
}

// version 通知 は先行トーストを潰さない。🚨 「1 枠を譲り合う」ための専用
// タイマーでの遅延再送はしない。トーストが積めるので両方が同時に出るのが正しい姿
// (ユーザー要望 2026-07-31)。
func TestBrowseClaudeUpdateToastStacksWithExisting(t *testing.T) {
	// 空きトースト → version 通知 (成功色) を表示
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.Update(claudeUpdateAvailableMsg{latest: "9.9.9"})
	if !m.toast.Visible() || !m.toast.OK() || !strings.Contains(m.toast.Text(), "9.9.9") {
		t.Fatalf("空きトーストで version 通知が出ない: visible=%v ok=%v text=%q", m.toast.Visible(), m.toast.OK(), m.toast.Text())
	}

	// 先行 error トースト表示中 → 上に積まれ、先行も残る (どちらも読める)
	m2 := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m2.height = 24 // 🚨 2 枚出すには窓の高さが要る (低い窓では行数上限で古い方を出さない。toast の doc)
	m2.toast.Show("先行警告: ...", false)
	m2.Update(claudeUpdateAvailableMsg{latest: "9.9.9"})
	if !strings.Contains(m2.toast.Text(), "9.9.9") {
		t.Errorf("最上段が version 通知でない: %q", m2.toast.Text())
	}
	if (len(m2.toast.Entries())-1) != 1 || !strings.Contains(m2.toast.Entries()[1].Text, "先行警告") {
		t.Errorf("先行 error が消えた (積まれていない): %+v", m2.toast.Entries())
	}
	// 描画にも両方出る (上が新しい = version 通知)。滑り込みを進めてから見る
	for range 40 {
		if !m2.toast.Animating() {
			break
		}
		m2.toast.Advance()
	}
	out := term.StripANSI(m2.View().Content)
	if !strings.Contains(out, "9.9.9") || !strings.Contains(out, "先行警告") {
		t.Errorf("両方が画面に出ていない:\n%s", out)
	}
}

// w で直近の警告をクリップボードへコピー。核となる不変条件は「トーストが消えた後も
// コピーできる」= lastWarning が表示ライフサイクルと独立に保持されること。
func TestBrowseCopyLastWarning(t *testing.T) {
	var copied string
	stubbed := false
	testenv.StubClipboardFunc(t, func(text string) error { copied = text; stubbed = true; return nil })

	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)

	// 警告がまだ無い → コピーせず error トースト (ユーザー要望 2026-07-23)。lastWarning は汚さない
	m.handleKey("w")
	if stubbed || m.toast.OK() || !strings.Contains(m.toast.Text(), "コピーできる警告はありません") {
		t.Fatalf("警告無しで w が誤動作: copied=%q toast=%q ok=%v", copied, m.toast.Text(), m.toast.OK())
	}
	if m.lastWarning != "" {
		t.Fatalf("『警告なし』トーストが lastWarning を汚した: %q", m.lastWarning)
	}

	// 失敗トースト発行 → lastWarning に残る
	m.showWarning("push に失敗: boom")
	if m.lastWarning != "push に失敗: boom" {
		t.Fatalf("showWarning が lastWarning に残さない: %q", m.lastWarning)
	}

	// 不変条件の核: トースト表示状態をリセット (消滅) しても w でコピーできる
	m.toast.Clear()
	m.handleKey("w")
	if copied != "push に失敗: boom" || !strings.Contains(m.toast.Text(), "警告をコピーしました") {
		t.Fatalf("トースト消滅後に w でコピーできない: copied=%q toast=%q", copied, m.toast.Text())
	}
	if !m.toast.OK() {
		t.Fatalf("コピー成功トーストが緑 (ok) でない: ok=%v", m.toast.OK())
	}
}

// コピー失敗時は理由を error トーストに出す。lastWarning は汚さない (コピー対象の警告を保持)。
func TestBrowseCopyLastWarningError(t *testing.T) {
	testenv.StubClipboardFunc(t, func(string) error { return errors.New("clipboard down") })
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.showWarning("なにか失敗")
	m.handleKey("w")
	if m.toast.OK() || !strings.Contains(m.toast.Text(), "コピーに失敗しました") {
		t.Fatalf("コピー失敗の error トーストが出ない: %q ok=%v", m.toast.Text(), m.toast.OK())
	}
	if m.lastWarning != "なにか失敗" {
		t.Fatalf("コピー失敗トーストが lastWarning を汚した: %q", m.lastWarning)
	}
}

// 成功トースト (toast.show(…, true)) は showWarning を通さないので lastWarning を汚さない。
func TestBrowseSuccessToastDoesNotClobberLastWarning(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.showWarning("失敗A")
	m.toast.Show("push しました", true) // 成功トースト (showWarning 非経由)
	if m.lastWarning != "失敗A" {
		t.Fatalf("成功トーストで lastWarning が上書きされた: %q", m.lastWarning)
	}
}

// ghErr (CI 取得失敗の sticky 警告) は lastWarning に無くても w で fallback コピーできる。
func TestBrowseCopyWarningGhErrFallback(t *testing.T) {
	copied := testenv.StubClipboard(t)
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.ghErr = &gitdata.GHError{Kind: gitdata.GHOther, Detail: "boom detail"}
	m.handleKey("w")
	if !strings.Contains(*copied, "取得に失敗") {
		t.Fatalf("ghErr fallback で w がコピーしない: copied=%q", *copied)
	}
}

// 取得失敗系エラー (showWarning 経由) は表示トーストが消えても w でコピーできる。
func TestBrowseCopyWarningFromShowWarning(t *testing.T) {
	copied := testenv.StubClipboard(t)
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.showWarning("diff の取得に失敗しました: boom")
	if m.lastWarning != "diff の取得に失敗しました: boom" {
		t.Fatalf("showWarning が lastWarning に残さない: %q", m.lastWarning)
	}
	m.toast.Clear()  // トースト消滅をシミュレート
	m.handleKey("w") // トーストが消えても lastWarning は残る
	if !strings.Contains(*copied, "diff の取得に失敗") {
		t.Fatalf("showWarning が w でコピーされない: copied=%q", *copied)
	}
}

// フレーム ON の browseModel (newTestBrowse は NoFrame:true 固定なので直接構築)。
func newFramedBrowse(t *testing.T, w, h int) *browseModel {
	t.Helper()
	sha := strings.Repeat("a", 40)
	commits := []gitdata.Commit{{SHA: sha, ShortSHA: sha[:7], Subject: "subject", Author: "koji", AuthorEmail: "k@x", Date: "Thu Jul 16 19:12:47 2026 +0900", RelDate: "now", Message: "subject"}}
	m := newBrowseModel(commits, map[string]gitdata.CIState{sha: gitdata.StateSuccess}, nil, gitdata.Repo{Owner: "o", Name: "r"}, true, &Options{}, false, w, h)
	t.Cleanup(m.cancel)
	return m
}

// 最外周フレーム有効時の寸法と View 出力。
func TestBrowseFrameView(t *testing.T) {
	m := newFramedBrowse(t, 64, 16)
	if !m.frameActive() {
		t.Fatal("64x16 で frameActive が false")
	}
	if m.contentWidth() != 64-frameHOverhead {
		t.Errorf("contentWidth = %d; want %d", m.contentWidth(), 64-frameHOverhead)
	}
	if m.pageSize() != 16-frameVOverhead {
		t.Errorf("pageSize = %d; want %d", m.pageSize(), 16-frameVOverhead)
	}
	v := m.View().Content
	lines := strings.Split(strings.TrimRight(v, "\n"), "\n")
	// View 出力の行数 = m.height (板 + hint でビューポート一杯)
	if len(lines) != 16 {
		t.Fatalf("View 行数 = %d; want 16 (= m.height)", len(lines))
	}
	// 幅 canary: 全行の実効幅 <= m.width (contentWidth() 置換漏れの最短検出)
	for i, l := range lines {
		if w := term.DispWidth(l); w > 64 {
			t.Errorf("行 %d の実効幅 = %d > 64: %q", i, w, l)
		}
	}
	// 枠 (上辺 ┌) と下辺/影 (▁) が描かれている
	// 上辺は二重罫線 ╔、下辺は接地ブロック ▁ (ユーザー要望 2026-07-24)
	if !strings.Contains(v, "╔") || !strings.Contains(v, "▁") {
		t.Error("フレーム (二重上辺 + 接地下辺) が描かれていない")
	}
}

// --no-frame / 極小端末では自動 OFF し従来寸法へフォールバック。
func TestBrowseFrameAutoOffAndNoFrame(t *testing.T) {
	// --no-frame 相当 (showFrame=false): 従来寸法
	m := newFramedBrowse(t, 64, 16)
	m.showFrame = false
	if m.frameActive() {
		t.Fatal("showFrame=false でも frameActive")
	}
	if m.contentWidth() != 64 || m.pageSize() != 15 {
		t.Errorf("no-frame で寸法が従来と違う: cw=%d ps=%d; want 64/15", m.contentWidth(), m.pageSize())
	}
	// width < frameMinWidth → 自動 OFF
	if newFramedBrowse(t, 50, 16).frameActive() {
		t.Error("width<frameMinWidth で自動 OFF されない")
	}
	// height < frameMinHeight → 自動 OFF
	if newFramedBrowse(t, 64, 10).frameActive() {
		t.Error("height<frameMinHeight で自動 OFF されない")
	}
}

// 押しっぱなし (キーリピート) は 1 回の入力として扱う (ユーザー報告 2026-08-01)。
//
// 🚨 端末はキーを離したことを教えてくれないので、離鍵の代わりに時間で判定する。窓は押される
// たびに更新するので、押し続けている限り 1 回にまとまり、指を離して窓が切れてから次の 1 回になる。
func TestKeyRepeatIsOneInput(t *testing.T) {
	advance := testenv.StubClock(t)

	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.handleKey("i")
	if !m.issuesOv.Visible() {
		t.Fatal("前提が崩れた: i で viewer が開かない")
	}
	// 実機の自動リピート (最初 225ms → 以降 30ms。実測) を模して押しっぱなしにする
	advance(225 * time.Millisecond)
	m.handleKey("i")
	for range 20 {
		advance(30 * time.Millisecond)
		m.handleKey("i")
	}
	if !m.issuesOv.Visible() {
		t.Fatal("押しっぱなしで viewer が開閉を繰り返した (1 回の入力として扱われていない)")
	}
	// 指を離す = 窓が切れる。次の 1 回は効く
	advance(keyRepeatGuard + time.Millisecond)
	m.handleKey("i")
	if m.issuesOv.Visible() {
		t.Fatal("押し直しが効かない (離しても 1 回扱いのまま)")
	}
}

// s (status viewer) も i と同じ toggle なので押しっぱなしを 1 回に丸める (ユーザー報告 2026-08-07)。
func TestKeyRepeatIsOneInputStatusViewer(t *testing.T) {
	advance := testenv.StubClock(t)

	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	statusviewtest.StubWorktree(t, testenv.StatusRec(" M a.go"), nil)
	m.handleKey("s")
	if !m.statusOv.Visible() {
		t.Fatal("前提が崩れた: s で viewer が開かない")
	}
	advance(225 * time.Millisecond)
	m.handleKey("s")
	for range 20 {
		advance(30 * time.Millisecond)
		m.handleKey("s")
	}
	if !m.statusOv.Visible() {
		t.Fatal("押しっぱなしで viewer が開閉を繰り返した (1 回の入力として扱われていない)")
	}
	advance(keyRepeatGuard + time.Millisecond)
	m.handleKey("s")
	if m.statusOv.Visible() {
		t.Fatal("押し直しが効かない (離しても 1 回扱いのまま)")
	}
}

// 🚨 移動系は潰さない: 押しっぱなしでスクロールし続けるのは期待される動作で、潰すと
// 「押しても動かない」壊れ方になる。
func TestKeyRepeatDoesNotBlockMovement(t *testing.T) {
	advance := testenv.StubClock(t)

	m := newTestBrowse(t, 5, map[string]gitdata.CIState{}, nil)
	for range 3 {
		advance(30 * time.Millisecond) // 自動リピートの間隔
		m.handleKey("j")
	}
	if m.cursor != 3 {
		t.Fatalf("j の押しっぱなしでスクロールが止まった: cursor=%d (3 のはず)", m.cursor)
	}
}

// deliverUpdateMsg は startUpdate 系 tea.Cmd の返す Batch を展開し、updateBeginMsg /
// updateMsg を Update へ配送してチェーンを完走させる (判定 → 実更新 → 結果の 2 段構えを
// テストから 1 呼び出しで進める)。
// collectUpdateMsg は cmd (tea.Batch を含む) を辿って最初の updateMsg を取り出す。
// deliverUpdateMsg は model へ配送してしまうため、メッセージの中身自体を検査したいときに使う。
func collectUpdateMsg(t *testing.T, cmd tea.Cmd) updateMsg {
	t.Helper()
	var found *updateMsg
	var walk func(tea.Cmd)
	walk = func(c tea.Cmd) {
		if c == nil || found != nil {
			return
		}
		switch v := c().(type) {
		case tea.BatchMsg:
			for _, inner := range v {
				walk(inner)
			}
		case updateMsg:
			m := v
			found = &m
		}
	}
	walk(cmd)
	if found == nil {
		t.Fatal("cmd から updateMsg を取り出せなかった (早期リターンになっていない可能性)")
	}
	return *found
}

func deliverUpdateMsg(m *browseModel, cmd tea.Cmd) {
	var dl func(tea.Msg)
	dl = func(msg tea.Msg) {
		switch v := msg.(type) {
		case tea.BatchMsg:
			for _, c := range v {
				if c != nil {
					dl(c())
				}
			}
		case updateBeginMsg, updateMsg:
			_, next := m.Update(v)
			if next != nil {
				dl(next())
			}
		}
	}
	dl(cmd())
}

// writeVersionCache は latest キャッシュを fetchedAt 時点の取得としてテスト用に書く。
func writeVersionCache(t *testing.T, cacheFile, latest string, fetchedAt time.Time) {
	t.Helper()
	base, err := app.CacheBaseDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := saveClaudeVersionCache(filepath.Join(base, cacheFile), latest, fetchedAt); err != nil {
		t.Fatal(err)
	}
}

// C / X: 起動時チェックのキャッシュで既に latest と分かるときは自己更新プロセスを起動せず
// 「すでに最新版です」で早期リターンする (ユーザー要望 2026-08-12。従来は毎回 update が走り
// モーダルにロックされた)。
func TestBrowseUpdateSkipsWhenAlreadyLatest(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	// claude 側: installed == cached latest → runClaudeUpdate は呼ばれない
	writeVersionCache(t, claudeVersionCacheFile, "2.2.0", time.Now())
	testenv.Restore(t, &fetchInstalledClaudeVersion)
	fetchInstalledClaudeVersion = func(context.Context) string { return "2.2.0" }
	testenv.Restore(t, &runClaudeUpdate)
	var runCalls int
	runClaudeUpdate = func() (string, string, string, error) { runCalls++; return "2.2.0", "2.2.0", "", nil }

	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	_, cmd := m.handleKey("C")
	// C 直後にモーダルが立たない (判定前に立てると早期リターン時に一瞬光る。ユーザー指摘 2026-08-12)
	if m.actModal.anyUpdating() {
		t.Fatal("C 直後 (判定前) に updating モーダルが立っている")
	}
	deliverUpdateMsg(m, cmd)
	if runCalls != 0 {
		t.Fatalf("latest 一致でも claude update が実行された (calls=%d)", runCalls)
	}
	if m.actModal.anyUpdating() {
		t.Fatal("早期リターン後も updating のまま")
	}
	// トーストは主語 (CLI 名) 付き (ユーザー要望 2026-08-12)
	if !m.toast.Visible() || !strings.Contains(m.toast.Text(), "claude") || !strings.Contains(m.toast.Text(), "最新版") || !strings.Contains(m.toast.Text(), "v2.2.0") {
		t.Fatalf("主語付きの最新版トーストが出ない: visible=%v text=%q", m.toast.Visible(), m.toast.Text())
	}

	// codex 側も同じ早期リターン (鏡像)
	writeVersionCache(t, codexVersionCacheFile, "0.144.6", time.Now())
	testenv.Restore(t, &fetchInstalledCodexVersion)
	fetchInstalledCodexVersion = func(context.Context) string { return "0.144.6" }
	testenv.Restore(t, &runCodexUpdate)
	var codexCalls int
	runCodexUpdate = func() (string, string, string, error) { codexCalls++; return "0.144.6", "0.144.6", "", nil }

	m2 := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	_, cmd2 := m2.handleKey("X")
	deliverUpdateMsg(m2, cmd2)
	if codexCalls != 0 {
		t.Fatalf("latest 一致でも codex update が実行された (calls=%d)", codexCalls)
	}
	if !m2.toast.Visible() || !strings.Contains(m2.toast.Text(), "codex") || !strings.Contains(m2.toast.Text(), "最新版") {
		t.Fatalf("codex 最新版トーストが出ない: visible=%v text=%q", m2.toast.Visible(), m2.toast.Text())
	}
}

// 早期リターンしない側の保証: キャッシュが stale / installed が古い場合は従来どおり update を実行する。
func TestBrowseUpdateRunsWhenNotConfirmedLatest(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	testenv.Restore(t, &fetchInstalledClaudeVersion)
	testenv.Restore(t, &runClaudeUpdate)
	var runCalls int
	runClaudeUpdate = func() (string, string, string, error) { runCalls++; return "2.1.0", "2.2.0", "", nil }

	// installed が cached latest より古い → 実行される
	writeVersionCache(t, claudeVersionCacheFile, "2.2.0", time.Now())
	fetchInstalledClaudeVersion = func(context.Context) string { return "2.1.0" }
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	_, cmd := m.handleKey("C")
	deliverUpdateMsg(m, cmd)
	if runCalls != 1 {
		t.Fatalf("installed が古いのに update が実行されない (calls=%d)", runCalls)
	}

	// キャッシュが stale (TTL 切れ) → latest 不明扱いで実行される (オフライン等で塞がない)
	writeVersionCache(t, claudeVersionCacheFile, "2.2.0", time.Now().Add(-2*claudeVersionTTL))
	fetchInstalledClaudeVersion = func(context.Context) string { return "2.2.0" }
	m2 := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	_, cmd2 := m2.handleKey("C")
	deliverUpdateMsg(m2, cmd2)
	if runCalls != 2 {
		t.Fatalf("stale キャッシュなのに update が実行されない (calls=%d)", runCalls)
	}

	// installed 取得失敗 ("") → 実行される
	writeVersionCache(t, claudeVersionCacheFile, "2.2.0", time.Now())
	fetchInstalledClaudeVersion = func(context.Context) string { return "" }
	m3 := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	_, cmd3 := m3.handleKey("C")
	deliverUpdateMsg(m3, cmd3)
	if runCalls != 3 {
		t.Fatalf("installed 不明なのに update が実行されない (calls=%d)", runCalls)
	}
}

// 比較不能なバージョン形式 (pre-release 等) が latest キャッシュに入っても「最新扱い」で
// update を塞がない (2026-08-12: versionLess の比較不能=false を否定すると
// 「比較できない = skip」に反転する罠の回帰テスト)。
func TestBrowseUpdateRunsWhenVersionsIncomparable(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	writeVersionCache(t, claudeVersionCacheFile, "2.2.0-beta.1", time.Now())
	testenv.Restore(t, &fetchInstalledClaudeVersion)
	fetchInstalledClaudeVersion = func(context.Context) string { return "2.1.0" }
	testenv.Restore(t, &runClaudeUpdate)
	var runCalls int
	runClaudeUpdate = func() (string, string, string, error) { runCalls++; return "2.1.0", "2.2.0", "", nil }

	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	_, cmd := m.handleKey("C")
	deliverUpdateMsg(m, cmd)
	if runCalls != 1 {
		t.Fatalf("比較不能な latest 形式で update が塞がれた (calls=%d)", runCalls)
	}
}

// extcmd.EditorCommand は $VISUAL → $EDITOR → nvim の順に解決し、値の引数部分を保つ。
// issue を開く経路 (issuesView.editCmd) だけがこれを使う。
func TestEditorCommand(t *testing.T) {
	for _, tt := range []struct {
		name         string
		visual       string
		editor       string
		wantPath     string   // 実行ファイル (末尾一致で見る: 絶対パス指定も許す)
		wantArgsTail []string // path を含む引数列 (Args[1:])
	}{
		{name: "どちらも未設定なら nvim", wantPath: "nvim", wantArgsTail: []string{"/tmp/a.md"}},
		{name: "EDITOR を使う", editor: "vim", wantPath: "vim", wantArgsTail: []string{"/tmp/a.md"}},
		{
			name: "VISUAL が EDITOR より優先", visual: "hx", editor: "vim",
			wantPath: "hx", wantArgsTail: []string{"/tmp/a.md"},
		},
		{
			name: "引数つきの指定を語分割して保つ", editor: "code -w",
			wantPath: "code", wantArgsTail: []string{"-w", "/tmp/a.md"},
		},
		{
			name: "空白だけの指定は未設定と同じ", editor: "   ",
			wantPath: "nvim", wantArgsTail: []string{"/tmp/a.md"},
		},
		{
			name: "VISUAL が空白なら EDITOR に落ちる", visual: " ", editor: "vim",
			wantPath: "vim", wantArgsTail: []string{"/tmp/a.md"},
		},
		{
			// 🚨 PATH で解決できない絶対パスにする。実在するエディタの絶対パスを使うと
			// 「指定を捨てて PATH 上の同名を起動する」実装でも Path が偶然一致して assert が
			// 空振りする (実測: /opt/homebrew/bin/nvim だと変異が通った)。
			name: "絶対パス + 引数", editor: "/opt/glogx-test/bin/myeditor -p",
			wantPath: "/opt/glogx-test/bin/myeditor", wantArgsTail: []string{"-p", "/tmp/a.md"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("VISUAL", tt.visual)
			t.Setenv("EDITOR", tt.editor)
			cmd := extcmd.EditorCommand("/tmp/a.md")
			// exec.Command は PATH 解決するので Path は絶対パスになりうる。🚨 HasSuffix で見ると
			// want="vim" が ".../bin/nvim" にも一致して別物を通すので、Base の完全一致で見る。
			if got, want := filepath.Base(cmd.Path), filepath.Base(tt.wantPath); got != want {
				t.Errorf("実行ファイル名が違う: got=%q want=%q (Path=%q)", got, want, cmd.Path)
			}
			// 🚨 絶対パス指定は Path そのものを見る。Base 一致だけだと「指定を捨てて PATH 上の
			// 同名を起動する」実装 (= ユーザーが指定した実体が無視される) を通してしまう。
			if filepath.IsAbs(tt.wantPath) && cmd.Path != tt.wantPath {
				t.Errorf("絶対パス指定の実体が起動されない: Path=%q want=%q", cmd.Path, tt.wantPath)
			}
			if got := cmd.Args[1:]; !slices.Equal(got, tt.wantArgsTail) {
				t.Errorf("引数が違う: got=%v want=%v", got, tt.wantArgsTail)
			}
			if cmd.Args[0] != tt.wantPath {
				t.Errorf("Args[0] が指定どおりでない: got=%q want=%q", cmd.Args[0], tt.wantPath)
			}
		})
	}
}

// 回帰 (2026-08-21 実測): status viewer が自分でキーを解釈し切る状態 (全画面 pager / 破棄確認) では
// browseModel の p / b / u / U 横取りを止める。止めないと viewer のキー語彙を外側が奪い、
// 全画面 diff の `b` (半ページ戻り) が push 確認に化けて、続く Enter (pager を閉じるつもり) で
// **実 git push が走る**。破棄確認中の `p` も同様に pull 確認を重ね、y → y で作業ツリー破棄へ到達する。
func TestStatusViewerOwnsKeysBlocksRemoteHijack(t *testing.T) {
	pushes := 0
	testenv.Restore(t, &runGitPush)
	runGitPush = func(context.Context) error { pushes++; return nil }

	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.statusOv = *statusviewtest.NewView(t, testenv.StatusRec(" M a.go"))
	if !m.statusOv.Visible() {
		t.Fatal("前提: status viewer が開いていない")
	}

	// --- 陽性対照: 通常状態 (ownsKeys=false) では b が push 確認を出す ---
	// confirmPush は未 push が 0 件だとトーストで断るので、1 件だけ未 push にする (件数は pushPlan が見積もる)
	stubPushPlan(t, gitdata.PushPlan{N: 1, Exact: true})
	m.handleKey("b")
	if !m.actModal.pushConfirm {
		t.Fatal("通常状態で b が push 確認を出さない (ガードが広すぎる = viewer の外まで殺した)")
	}
	m.handleKey("n") // 確認を畳む
	if m.actModal.pushConfirm {
		t.Fatal("前提: n で確認が畳めていない")
	}

	// --- 全画面 pager 表示中: b は viewer のスクロールへ届き、push 確認は出ない ---
	m.statusOv.Fixture().OpenPager(m.statusOpts().Viewport())
	if !m.statusOv.OwnsKeys() {
		t.Fatal("前提: pager を開いても ownsKeys が false")
	}
	m.handleKey("b")
	if m.actModal.pushConfirm {
		t.Error("pager 中の b が push 確認を出した (Enter で実 push に化ける経路)")
	}
	m.handleKey("enter") // pager を閉じるつもりの Enter
	if pushes != 0 {
		t.Fatalf("pager 中の b → Enter で実 push が走った: %d 回", pushes)
	}

	// --- 破棄確認中: p が pull 確認を重ねない ---
	m.statusOv.Fixture().SetPagerKey("")
	m.statusOv.Fixture().AskDiscard()
	if !m.statusOv.Fixture().Discarding() {
		t.Fatal("前提: 破棄確認に入れていない")
	}
	m.handleKey("p")
	if m.actModal.pullConfirm {
		t.Error("破棄確認中の p が pull 確認を重ねた (y → y で作業ツリー破棄へ到達する)")
	}
}

// C の判定 Cmd が走っている窓 (実測 40-80ms) で b を押すと push 確認が立つ。そこへ update
// モーダルを重ねると、描かれるのは update なのにキーを受け取るのは確認になり、
// 「完了まで終了できません」の画面で Enter が git push を起動した (audit 2026-08-20 で実測)。
// update を譲る形で塞いだので、その不変条件を固定する。
// 本来の直し方は「描画とキー判定を同一の状態値から導出する」(未対応)。
func TestUpdateDoesNotOverlapConfirmModal(t *testing.T) {
	for _, st := range []struct {
		name  string
		apply func(*browseModel)
		want  string // モーダルに出ているべき語
	}{
		{"push 確認中", func(m *browseModel) { m.actModal.pushConfirm = true }, "push"},
		{"pull 確認中", func(m *browseModel) { m.actModal.pullConfirm = true }, "pull"},
		{"rerun 確認中", func(m *browseModel) { m.actModal.rerunConfirm = true }, "再実行"},
	} {
		t.Run(st.name, func(t *testing.T) {
			m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
			var pushed int
			testenv.Restore(t, &runGitPush)
			runGitPush = func(context.Context) error { pushed++; return nil }
			st.apply(m)

			// 判定を通過した update 開始要求が届く
			mm, _ := m.Update(updateBeginMsg{target: "claude"})
			m = mm.(*browseModel)
			if m.actModal.anyUpdating() {
				t.Fatalf("確認モーダル中に update を重ねた (画面と操作がずれる): updating=%v",
					m.actModal.updatingTargets())
			}
			out := term.StripANSI(m.View().Content)
			if strings.Contains(out, "完了まで終了できません") {
				t.Errorf("update モーダルが確認モーダルを覆っている:\n%s", out)
			}
			if !strings.Contains(out, st.want) {
				t.Errorf("確認モーダルが消えた (期待する語 %q が無い):\n%s", st.want, out)
			}
			// 譲ったことを伝えるトーストが唯一のフィードバック。消えると「C が効かない」だけに
			// なる。🚨 View() には入場アニメーションの途中なので出ない。状態で検査する。
			if !strings.Contains(m.toast.Text(), "claude update は確認") {
				t.Errorf("update を譲った理由のトーストが無い: text=%q", m.toast.Text())
			}

			// この状態の Enter は「確認への応答」として働く (update 画面での誤爆ではない)。
			// 実行 Cmd は返るだけでここでは走らせないので、遷移した状態で判定する
			// (既存 TestBrowseActionModalKeys と同じ流儀)。
			m.handleKey("enter")
			if st.name == "push 確認中" && !m.actModal.pushing {
				t.Error("push 確認中の Enter が確認への応答になっていない (実行へ進まない)")
			}
			if st.name != "push 確認中" && m.actModal.pushing {
				t.Errorf("%s の Enter で push が始まった (キーが別のモーダルへ流れた)", st.name)
			}
			if pushed != 0 {
				t.Errorf("Cmd を実行していないのに runGitPush が %d 回走った", pushed)
			}
		})
	}
}

// 並走中の Ctrl-C は「どちらか 1 つでも走っていればブロック」。片方だけ終わった状態で
// 終了できてしまうと、残った自己更新が孤児のまま進む。
func TestQuitBlockedWhileAnyUpdateRuns(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.actModal.beginUpdate("claude")
	m.actModal.beginUpdate("codex")
	for _, key := range []string{"ctrl+c", "ctrl+g"} {
		if _, cmd := m.handleKey(key); cmd != nil || m.done {
			t.Fatalf("並走中の %q で終了できた (自己更新が孤児になる): done=%v", key, m.done)
		}
	}
	m.Update(updateMsg{target: "claude"}) // 片方だけ決着
	if _, cmd := m.handleKey("ctrl+c"); cmd != nil || m.done {
		t.Fatalf("片方が残っているのに終了できた: updating=%v", m.actModal.updatingTargets())
	}
	m.Update(updateMsg{target: "codex"}) // 両方決着
	if _, cmd := m.handleKey("ctrl+c"); cmd == nil && !m.done {
		t.Error("両方終わったのに終了できない")
	}
}

// update 走行中の C / X が全画面 viewer のキー語彙へ漏れないこと。
// 2026-08-21 の実測: C の判定窓で s を押して status viewer を開き、その上に update
// モーダルが乗った状態で X を押すと statusView の「変更の破棄」確認が立ち、update 完了後の
// y で git restore が着弾した (作業ツリーの喪失)。TestStatusViewerOwnsKeysBlocksRemoteHijack
// の鏡像 (方向が「外→viewer」ではなく「actModal→viewer」)。
func TestUpdateKeysDoNotLeakIntoStatusViewer(t *testing.T) {
	restores := 0
	testenv.Restore(t, &gitexec.RunGitRestoreWorktree)
	gitexec.RunGitRestoreWorktree = func([]string) error { restores++; return nil }

	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.statusOv = *statusviewtest.NewView(t, testenv.StatusRec(" M a.go"))
	if !m.statusOv.Visible() {
		t.Fatal("前提: status viewer が開いていない")
	}
	// 陽性対照: update が走っていなければ X は viewer の破棄確認を出す (ガードが広すぎないこと)
	m.handleKey("X")
	if !m.statusOv.Fixture().Discarding() {
		t.Fatal("通常状態で X が破棄確認を出さない (対照が無意味 = ガードが viewer の外まで殺した)")
	}
	m.statusOv.Fixture().SetDiscarding(false)

	// update 走行中は X を actionModal が消費する = viewer へ届かない
	m.actModal.beginUpdate("claude")
	for _, key := range []string{"X", "C"} {
		m.handleKey(key)
		if m.statusOv.Fixture().Discarding() {
			t.Fatalf("update 中の %q が viewer の破棄確認を立てた (git restore が着弾する経路)", key)
		}
	}
	if restores != 0 {
		t.Errorf("git restore が %d 回走った (0 であるべき)", restores)
	}
	// 並列化そのものは効いていること (X が codex の判定を始める)
	if !m.actModal.isUpdating("claude") {
		t.Error("claude の走行中フラグが消えた")
	}
}

// 「すでに latest」の早期リターンが、走行中の update を降ろさないこと。
// 2026-08-21 の実測: C 連打で判定 Cmd が並走すると、その早期リターンが走行中の
// claude を集合から外し、モーダルが閉じて Ctrl-C が通り、runClaudeUpdate が 2 本走った。
func TestEarlyLatestJudgmentDoesNotDropRunningUpdate(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.actModal.beginUpdate("claude")
	m.actModal.beginUpdate("codex")

	// 走行中の target に早期リターンが届いても降ろさない (トーストも出さない = 嘘を言わない)
	for _, target := range []string{"claude", "codex"} {
		mm, _ := m.Update(updateMsg{target: target, before: "1.0", after: "1.0", early: true})
		m = mm.(*browseModel)
		if !m.actModal.isUpdating(target) {
			t.Fatalf("%s の早期リターンで走行中の update が降りた (終了ガードが解ける)", target)
		}
	}
	if _, cmd := m.handleKey("ctrl+c"); cmd != nil || m.done {
		t.Fatalf("早期リターン後に終了できた (自己更新が孤児になる): updating=%v",
			m.actModal.updatingTargets())
	}

	// 実行結果 (early でない) は正しく降ろす
	m.Update(updateMsg{target: "claude", before: "1.0", after: "2.0"})
	if m.actModal.isUpdating("claude") {
		t.Error("実行結果で claude が降りない (モーダルが閉じられなくなる)")
	}
	// 走っていない target への早期リターンは通常どおり扱う (「すでに最新版です」の通知)
	m.Update(updateMsg{target: "claude", before: "2.0", after: "2.0", early: true})
	if m.actModal.isUpdating("claude") {
		t.Error("走っていない target の早期リターンで走行中フラグが立った")
	}
}

// 「すでに latest」の判定が返す updateMsg に early 印が付くこと。
// 🚨 印が付かないと、走行中の update を降ろさないためのガード (early && isUpdating) が
// 常に偽になり、2026-08-21 に実測した「走行中の自己更新が孤児化 / 二重起動」が
// 黙って復活する (ガード側のテストだけでは印の脱落を検出できなかった)。
func TestLatestJudgmentMarksMsgEarly(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	for _, tc := range []struct {
		name       string
		cacheFile  string
		setFetch   func(func(context.Context) string) func()
		startKey   string
		wantTarget string
	}{
		{
			name: "claude", cacheFile: claudeVersionCacheFile, startKey: "C", wantTarget: "claude",
			setFetch: func(f func(context.Context) string) func() {
				orig := fetchInstalledClaudeVersion
				fetchInstalledClaudeVersion = f
				return func() { fetchInstalledClaudeVersion = orig }
			},
		},
		{
			name: "codex", cacheFile: codexVersionCacheFile, startKey: "X", wantTarget: "codex",
			setFetch: func(f func(context.Context) string) func() {
				orig := fetchInstalledCodexVersion
				fetchInstalledCodexVersion = f
				return func() { fetchInstalledCodexVersion = orig }
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeVersionCache(t, tc.cacheFile, "9.9.9", time.Now())
			t.Cleanup(tc.setFetch(func(context.Context) string { return "9.9.9" }))

			m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
			_, cmd := m.handleKey(tc.startKey)
			if cmd == nil {
				t.Fatalf("%s の判定 Cmd が返らない", tc.startKey)
			}
			msg := collectUpdateMsg(t, cmd)
			if msg.target != tc.wantTarget {
				t.Fatalf("target=%q (期待 %q)", msg.target, tc.wantTarget)
			}
			if !msg.early {
				t.Errorf("latest 判定の updateMsg に early 印が無い (走行中を降ろすガードが無効化される)")
			}
			if msg.before != msg.after {
				t.Errorf("latest 判定なのに before(%q) != after(%q)", msg.before, msg.after)
			}
		})
	}
}

// browseModel のキー経路でも並走できること (actionModal 単体の検査だけでは、browse_keys.go の C / X
// 分岐に 1 行足すだけで機能が無音で死ぬ。2026-08-21 に実測)。
// ヒント行が走行中の CLI 名を出すことも併せて固定する (codex 単独更新中に「claude update...」と
// 嘘をつく退行を捕まえる)。
func TestBrowseParallelUpdateThroughKeys(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.actModal.beginUpdate("claude")

	// codex 単独ではないので、まずは claude だけの表示を確認
	if hint := term.StripANSI(m.View().Content); !strings.Contains(hint, "claude update...") {
		t.Errorf("ヒント行に走行中の claude が出ていない:\n%s", hint)
	}

	// update 走行中の X が codex の判定を始める (キー経路)
	_, cmd := m.handleKey("X")
	if cmd == nil {
		t.Fatal("update 走行中の X が何も返さない (並列化がキー経路で死んでいる)")
	}
	mm, _ := m.Update(updateBeginMsg{target: "codex"})
	m = mm.(*browseModel)
	if got := m.actModal.updatingTargets(); !reflect.DeepEqual(got, []string{"claude", "codex"}) {
		t.Fatalf("並走していない: %v", got)
	}
	if hint := term.StripANSI(m.View().Content); !strings.Contains(hint, "claude + codex update...") {
		t.Errorf("ヒント行が並走を示していない:\n%s", hint)
	}
}

// push が stall したときの脱出口 (Ctrl-C 2 回) が、update と共存しても消えないこと。
// 🚨 現状は updateBeginMsg の譲りで共存しないが、その if 1 つに依存させない。
// 2026-08-21 に「共存させると anyUpdating 分岐が常時ブロックに化け、push の
// 強制終了が不可能になる」ことを状態直組みで実測した。
func TestForceQuitSurvivesUpdateCoexistence(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.actModal.pushing = true
	m.actModal.beginUpdate("claude") // 共存 (通常は起きないが構造として許してはいけない)

	if _, cmd := m.handleKey("ctrl+c"); cmd != nil || m.done {
		t.Fatal("1 回目の Ctrl-C で終了した (push 中断の 2 段ガードが効いていない)")
	}
	if !m.actModal.forceQuitArmed {
		t.Fatal("1 回目の Ctrl-C で強制終了がアームされない (2 回目の脱出口が無い)")
	}
	if _, cmd := m.handleKey("ctrl+c"); cmd == nil && !m.done {
		t.Error("2 回目の Ctrl-C で強制終了できない (stall した push から抜けられない)")
	}
}

// git の失敗は、トーストに理由の 1 行だけを出し、w でコピーする警告に git の出力の全文 (改行を残して無害化) を付ける。
func TestShowGitFailureCopiesTheWholeOutput(t *testing.T) {
	m := newTestBrowse(t, 3, map[string]gitdata.CIState{}, nil)
	out := "To github.com:o/r.git\n ! [rejected]        main -> main (fetch first)\nerror: failed to push some refs\x1b]52;c;eA==\x07"
	line := gitFailureLine(out)
	m.showGitFailure("push に失敗", newGitOutputError(line+pushRetryHint(line), []byte(out), nil))
	if got := m.toast.Text(); !strings.Contains(got, "[rejected]") || strings.Contains(got, "\n") || strings.Contains(got, "To github.com") {
		t.Errorf("トースト = %q (理由の 1 行だけのはず)", got)
	}
	testenv.ContainsAll(t, "w でコピーする警告", m.lastWarning, "push に失敗: ! [rejected]", "To github.com:o/r.git", "error: failed to push some refs")
	if testenv.HasControlExceptNewline(m.lastWarning) {
		t.Errorf("w でコピーする警告に制御文字が残った: %q", m.lastWarning)
	}
}

// 理由の行の選び方: 拒否・衝突の行 > fatal: / error: > 最初の空でない行。
func TestGitFailureLinePicksTheReason(t *testing.T) {
	for _, tc := range []struct{ out, want string }{
		{"To r\n ! [rejected] main -> main (fetch first)\nerror: failed", "! [rejected] main -> main (fetch first)"},
		{"From r\nAuto-merging a\nCONFLICT (content): Merge conflict in a\nerror: could not apply", "CONFLICT (content): Merge conflict in a"},
		{"Enumerating\nfatal: unable to access", "fatal: unable to access"},
		{"\n  boom  \n", "boom"},
		// 送り先が複数の push: 先の送り先の成功の行 (ref の更新) を、後の送り先の失敗の理由として選ばない
		{"To /repos/one.git\n   abc1234..def5678  main -> main\nERROR: Repository not found.\nfatal: Could not read from remote repository.", "ERROR: Repository not found."},
		// 理由が何も出ていなくても、通った ref の更新の行を理由として選ばない (最初の行へ落ちる)
		{"To /repos/one.git\n   abc1234..def5678  main -> main\n", "To /repos/one.git"},
		{"   abc1234..def5678  main -> main\nTo /repos/one.git\n", "To /repos/one.git"},
		{"   abc1234..def5678  main -> main\n", ""}, // 通った ref の更新しか無い
	} {
		if got := gitFailureLine(tc.out); got != tc.want {
			t.Errorf("gitFailureLine(%q) = %q, want %q", tc.out, got, tc.want)
		}
	}
	if pushRetryHint("! [remote rejected] main -> main (pre-receive hook declined)") != "" {
		t.Error("hook の拒否に pull の案内を添えた (pull しても通らない)")
	}
}

// git が stderr に何も書かずに失敗した (起動できない・時間切れ) ときも、終了時に理由を出し、0 以下の終了コードを返さない。
func TestWriteGitErrorExplainsSilentFailures(t *testing.T) {
	var buf strings.Builder
	rc := writeGitError(&buf, &gitexec.GitExitError{Code: -1, Err: errors.New("git status が 10s 以内に終わりませんでした")})
	if rc != 1 || !strings.Contains(buf.String(), "以内に終わりませんでした") {
		t.Errorf("rc=%d 出力=%q (理由を出し rc=1 のはず)", rc, buf.String())
	}
	buf.Reset()
	if rc := writeGitError(&buf, &gitexec.GitExitError{Stderr: "fatal: bad revision\n", Code: 128}); rc != 128 || buf.String() != "fatal: bad revision\n" {
		t.Errorf("stderr のある失敗: rc=%d 出力=%q", rc, buf.String())
	}
}

// b の件数は git push が送るものから数える。画面の statuses に未 push が無くても (path filter・-n・GitHub を解決できない
// repo)、送るものがあれば確認を出し、その件数を出す。数えられなければ 0 件と読まずに理由を出す。
func TestPushConfirmCountsWhatGitPushSends(t *testing.T) {
	m := newTestBrowse(t, 2, map[string]gitdata.CIState{}, nil)
	m.statuses[m.commits[0].SHA] = gitdata.StateNone
	m.statuses[m.commits[1].SHA] = gitdata.StateNone
	stubPushPlan(t, gitdata.PushPlan{N: 3, Exact: true})
	m.handleKey("b")
	if !m.actModal.pushConfirm {
		t.Fatal("送るものがあるのに push の確認が出ない")
	}
	if box := strings.Join(m.centerModalLines(), "\n"); !strings.Contains(box, "未 push の 3 コミット") {
		t.Errorf("確認の件数が git push の送る数でない:\n%s", box)
	}
	m.handleKey("n")

	// 見積もりが確かでない (ref の作成だけ・push の refspec の設定) ときの 0 件は断らず、件数を出さずに確認する
	stubPushPlan(t, gitdata.PushPlan{N: 0, Exact: false})
	m.handleKey("b")
	if !m.actModal.pushConfirm {
		t.Fatal("見積もりが確かでない 0 件で push を断った (ref の作成だけの push を止める)")
	}
	if box := strings.Join(m.centerModalLines(), "\n"); strings.Contains(box, "0 コミット") || !strings.Contains(box, "件数は数えていません") {
		t.Errorf("確かでない件数を出した:\n%s", box)
	}
}

// GitHub の repo を解決できない repo では、CI と URL の手 (Enter / o / p / P / y) を案内しない (押しても断るだけ)。
func TestBaseHintHidesGitHubOnlyKeysWithoutRepo(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.width = 300
	m.hasRepo = true
	if h := m.hintLine(); !strings.Contains(h, "o: ブラウザ") {
		t.Fatalf("前提が崩れている: GitHub の repo のときの hint に o が無い: %q", h)
	}
	m.hasRepo = false
	h := m.hintLine()
	for _, k := range []string{"Enter: CI job", "o: ブラウザ", "p: PR", "P: PR 状態", "y: URL コピー"} {
		if strings.Contains(h, k) {
			t.Errorf("GitHub の repo が無いのに %q を案内した: %q", k, h)
		}
	}
	if !strings.Contains(h, "b: push") {
		t.Errorf("push の手まで消えた: %q", h)
	}
}

// 理由の行は決まり文句ではなく本当の理由を選ぶ: ssh の接続の失敗 / remote が書いた理由 (hook・保護ブランチ)。
// 次の手 (pull) は選んだ行が non-fast-forward のときだけ添え、別の ref の拒否や説明文の語を拾わない。
func TestGitFailureLineSkipsBoilerplate(t *testing.T) {
	ssh := "ssh: connect to host example.invalid port 22: Connection refused\nfatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists."
	if got := gitFailureLine(ssh); !strings.Contains(got, "Connection refused") {
		t.Errorf("ssh の失敗の理由を選んでいない: %q", got)
	}
	remote := "remote: error: At least 1 approving review is required.\nTo example.invalid:r.git\n ! [remote rejected] main -> main (pre-receive hook declined)\nerror: failed to push some refs"
	if got := gitFailureLine(remote); !strings.HasPrefix(got, "remote: error: At least 1 approving review") {
		t.Errorf("remote が書いた理由を選んでいない: %q", got)
	}
	multi := "To r\n ! [remote rejected] main -> main (protected branch hook declined)\n ! [rejected] topic -> topic (non-fast-forward)\nerror: failed to push some refs"
	line := gitFailureLine(multi)
	if hint := pushRetryHint(line); hint != "" {
		t.Errorf("保護ブランチの拒否 %q に pull を勧めた: %q", line, hint)
	}
	if pushRetryHint("! [rejected]        main -> main (fetch first)") == "" {
		t.Error("remote に先を越された拒否に次の手を添えていない")
	}
}

// git が起動できない (出力が空) ときも push の失敗の理由を空にしない。
func TestPushFailureWithoutOutputKeepsTheReason(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	err := runGitPush(context.Background())
	if err == nil || strings.TrimSpace(err.Error()) == "" {
		t.Fatalf("起動できない push の理由が空: %v", err)
	}
}

// 明確な理由が無いときは、ただの通知の行より決まり文句の fatal を選ぶ (ssh のラッパーの notice を理由にしない)。
func TestGitFailureLinePrefersFatalOverNotice(t *testing.T) {
	out := "notice: corporate SSH wrapper enabled\nfatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists."
	if got := gitFailureLine(out); got != "fatal: Could not read from remote repository." {
		t.Errorf("gitFailureLine = %q (通知ではなく fatal のはず)", got)
	}
	// 接頭辞を持たない本当の理由は、決まり文句の fatal より前 (GitHub の SSH で多い 2 つ)
	for _, tc := range []struct{ out, want string }{
		{"ERROR: Repository not found.\nfatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights", "ERROR: Repository not found."},
		{"Host key verification failed.\nfatal: Could not read from remote repository.", "Host key verification failed."},
	} {
		if got := gitFailureLine(tc.out); got != tc.want {
			t.Errorf("gitFailureLine(%q) = %q, want %q", tc.out, got, tc.want)
		}
	}
}

// GitHub の repo を解決できない repo でも、push の成功の後に git log を読み直す (🔼 を消す)。
func TestPushWithoutRepoReloadsTheLog(t *testing.T) {
	testenv.NewTempRepo(t, []string{"c1", "c2"}) // remote の無い実 repo (どのコミットも未 push)
	m := newTestBrowse(t, 3, map[string]gitdata.CIState{}, nil)
	m.hasRepo = false
	m.opts.MaxCount = 10
	_ = m.reloadLog(false, "") // 偽のコミットを実 repo のものに入れ替える (カーソルの錨が実在する SHA になる)
	m.statuses = map[string]gitdata.CIState{}
	m.cursor = 1 // 2 件目を見ていた
	m.Update(pushMsg{})
	if !strings.Contains(m.toast.Text(), "push しました") {
		t.Errorf("トースト = %q", m.toast.Text())
	}
	if len(m.commits) != 2 {
		t.Fatalf("push の成功の後に git log を読み直していない: コミット %d 件 (実 repo は 2 件)", len(m.commits))
	}
	if m.cursor != 1 {
		t.Errorf("push の後にカーソルが動いた: %d (押す前の 1 のまま)", m.cursor)
	}
	for _, c := range m.commits {
		if m.statuses[c.SHA] != gitdata.StateUnpushed {
			t.Errorf("%s の状態 = %v (remote が無いので 🔼 のはず)", c.ShortSHA, m.statuses[c.SHA])
		}
	}
}

// 閉じる演出の間に届いた、取り消した一括取得の結果を、API の答え (fetched = 終了時に保存する負キャッシュ) として入れない。
// 入れると、30 秒以内に開き直したときに取ったことのない SHA が ❓ のまま取り直されない。
func TestQuitDoesNotSaveCancelledFetchAsFetched(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	holdTick(m)
	sha := m.commits[0].SHA
	m.pendingFetches = 1
	epoch := m.fetchEpoch // 取得を発行した時点の世代
	m.zoom.off = false
	m.quitWith(true)
	if m.done {
		t.Fatal("前提: 閉じる演出の途中であること")
	}
	m.Update(ciResultMsg{shas: []string{sha}, epoch: epoch, batch: gitdata.EmptyBatch(), ghErr: &gitdata.GHError{Kind: gitdata.GHOther, Detail: "signal: killed"}})
	if _, ok := m.fetched[sha]; ok {
		t.Errorf("取り消した取得の結果を fetched に入れた (終了時に負キャッシュとして保存される)")
	}
}
