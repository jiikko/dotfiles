package main

import (
	"testing"
	"time"

	"glogx/internal/gitdata"
	"glogx/internal/gitexec"
	"glogx/internal/statusview"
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

// stage が終わったら、次の stage の終了は 1 回目からやり直す。
func TestQuitHoldRearmsAfterStage(t *testing.T) {
	m := stagingBrowse(t)
	m.handleKey("ctrl+c")
	m.Update(statusview.StatusStageMsg{})
	if m.statusOv.Staging() || m.stageQuitArmed {
		t.Fatalf("staging=%v armed=%v, want どちらも false", m.statusOv.Staging(), m.stageQuitArmed)
	}
}

func TestRestartHeldWhileStagingLeavesNoReservation(t *testing.T) {
	m := stagingBrowse(t)
	m.restartForNewBinary()
	if m.restartRequested {
		t.Error("断った再起動の予約が残った (次の普通の終了が再起動になる)")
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

// 取得の失敗が続く間は間隔を延ばし、1 度成功したら元の間隔へ戻す。
func TestCIPollBacksOffWhileFailing(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	fail := ciPollResultMsg{gen: m.ciPollGen, ghErr: &gitdata.GHError{Kind: gitdata.GHRateLimited}}
	var got []time.Duration
	for range 5 {
		m.Update(fail)
		got = append(got, ciPollDelay(m.ciPollFails))
	}
	want := []time.Duration{6 * time.Second, 12 * time.Second, 24 * time.Second, ciPollMaxInterval, ciPollMaxInterval}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("間隔 = %v, want %v", got, want)
		}
	}
	m.Update(ciPollResultMsg{gen: m.ciPollGen, batch: gitdata.EmptyBatch()})
	if d := ciPollDelay(m.ciPollFails); d != ciPollInterval {
		t.Errorf("成功した後の間隔 = %v, want %v", d, ciPollInterval)
	}
}
