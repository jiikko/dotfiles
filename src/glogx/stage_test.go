package main

import (
	"slices"
	"testing"
	"time"

	"glogx/internal/gitdata"
	"glogx/internal/gitexec"
	"glogx/internal/statusview"
	"glogx/internal/testenv"

	tea "charm.land/bubbletea/v2"
)

// stagingBrowse は status viewer で stage を始めた (まだ終わっていない) 画面。
func stagingBrowse(t *testing.T) *browseModel {
	t.Helper()
	orig := gitexec.RunGitAdd
	gitexec.RunGitAdd = func([]string) error { return nil }
	t.Cleanup(func() { gitexec.RunGitAdd = orig })
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.statusOv = *statusRowsFixture(t, 3)
	m.handleKey(" ")
	if !m.statusOv.Staging() {
		t.Fatal("stage が始まっていない")
	}
	return m
}

// どの終了のキーでも、stage の途中の 1 回目は断り、2 回目で終わる。
func TestQuitHeldOnceWhileStaging(t *testing.T) {
	for _, key := range []string{"q", "esc", "ctrl+c", "ctrl+g"} {
		m := stagingBrowse(t)
		if m.handleKey(key); m.done || m.zoom.closing() {
			t.Errorf("%s: 1 回目で終了した (stage が失われる)", key)
		}
		if m.handleKey(key); !m.done && !m.zoom.closing() {
			t.Errorf("%s: 2 回目でも終了できない", key)
		}
	}
}

// 断ってから時間が空いた終了と、stage が終わった後の次の stage は、1 回目からやり直す。
func TestQuitHoldRearms(t *testing.T) {
	advance := testenv.StubClock(t)
	m := stagingBrowse(t)
	m.handleKey("ctrl+c")
	advance(stageQuitWindow)
	if m.handleKey("ctrl+c"); m.done {
		t.Error("断りが消えた後の 1 打で終了した (待っている stage が失われる)")
	}
	m.Update(statusview.StatusStageMsg{})
	if m.statusOv.Staging() || !m.stageQuitUntil.IsZero() {
		t.Errorf("staging=%v until=%v, want 終わったら戻る", m.statusOv.Staging(), m.stageQuitUntil)
	}
}

// 再起動の案内は stage が終わるまで待つ (途中で r を受けると、断るか stage を捨てるかしかない)。
func TestRestartPromptWaitsForStage(t *testing.T) {
	m := stagingBrowse(t)
	m.restartPending = true
	if m.restartPromptVisible() {
		t.Error("stage の途中で再起動の案内を出した")
	}
	m.Update(statusview.StatusStageMsg{})
	if !m.restartPromptVisible() {
		t.Error("stage が終わっても再起動の案内が出ない")
	}
}

// 終了を断ったら treefiler は出したままにする (畳むと、2 回目の終了で画面の記憶が消える)。
func TestFilerStaysWhenQuitHeld(t *testing.T) {
	m := stagingBrowse(t)
	m.statusOv.Fixture().SetShown(false)
	m.openFullScreen(FullScreenFiler)
	if m.handleKey("q"); !m.filerV.Visible() || m.done || m.zoom.closing() {
		t.Errorf("filer=%v done=%v, want 終了せず treefiler が出たまま", m.filerV.Visible(), m.done)
	}
}

func TestPullRefusedWhileStaging(t *testing.T) {
	m := stagingBrowse(t)
	if m.handleKey("p"); m.actModal.pullConfirm {
		t.Error("stage の途中で pull の確認に入った")
	}
	m.Update(statusview.StatusStageMsg{})
	if m.handleKey("p"); !m.actModal.pullConfirm {
		t.Error("stage が終わっても pull の確認に入れない")
	}
}

// 取得の失敗が続く間は次の予約の間隔を延ばし、1 度成功したら予約済みの分も含めて元の間隔へ戻す。
func TestCIPollBacksOffWhileFailing(t *testing.T) {
	origTick, origFetch := ciPollTick, ciPollFetch
	t.Cleanup(func() { ciPollTick, ciPollFetch = origTick, origFetch })
	var got []time.Duration
	ciPollTick = func(d time.Duration, _ func(time.Time) tea.Msg) tea.Cmd {
		got = append(got, d)
		return nil
	}
	ciPollFetch = func(gitdata.Repo, []string, func(gitdata.CIBatch, *gitdata.GHError) tea.Msg) tea.Cmd { return nil }
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.statuses = statusesFor(m, gitdata.StatePending)
	m.ensureCIPoll()
	for range 5 {
		m.Update(ciPollMsg{gen: m.ciPollGen})
		m.Update(ciPollResultMsg{gen: m.ciPollGen, ghErr: &gitdata.GHError{Kind: gitdata.GHRateLimited}})
	}
	m.Update(ciPollMsg{gen: m.ciPollGen})
	stale := m.ciPollGen
	m.Update(ciPollResultMsg{gen: m.ciPollGen, batch: gitdata.EmptyBatch()})
	if last := got[len(got)-1]; last != ciPollInterval {
		t.Errorf("成功した直後の予約 = %v, want その場で %v に張り直す", last, ciPollInterval)
	}
	m.Update(ciPollMsg{gen: stale}) // 延ばした間隔で予約済みだった分は、届いても次を張らない
	want := []time.Duration{
		ciPollInterval, ciPollInterval, 6 * time.Second, 12 * time.Second, 24 * time.Second, ciPollMaxInterval, ciPollMaxInterval,
		ciPollInterval,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("間隔 = %v, want %v", got, want)
	}
}

// 失敗したまま止まったチェーンの間隔を、次の追従 (push・rerun) に持ち込まない。
func TestCIPollNewChainStartsAtBaseInterval(t *testing.T) {
	orig := ciPollTick
	t.Cleanup(func() { ciPollTick = orig })
	var got time.Duration
	ciPollTick = func(d time.Duration, _ func(time.Time) tea.Msg) tea.Cmd { got = d; return nil }
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.statuses = statusesFor(m, gitdata.StatePending)
	m.ciPollFails = 5
	if m.ensureCIPoll(); got != ciPollInterval {
		t.Errorf("新しいチェーンの最初の間隔 = %v, want %v", got, ciPollInterval)
	}
}
