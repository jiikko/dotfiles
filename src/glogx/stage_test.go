package main

import (
	"slices"
	"testing"
	"time"

	"glogx/internal/gitdata"
	"glogx/internal/gitexec"
	"glogx/internal/statusview"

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

// 取得の失敗が続く間は次の予約の間隔を延ばし、1 度成功したら元の間隔へ戻す。
func TestCIPollBacksOffWhileFailing(t *testing.T) {
	orig := ciPollTick
	t.Cleanup(func() { ciPollTick = orig })
	var got []time.Duration
	ciPollTick = func(d time.Duration, _ func(time.Time) tea.Msg) tea.Cmd {
		got = append(got, d)
		return nil
	}
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	for range 5 {
		m.Update(ciPollResultMsg{gen: m.ciPollGen, ghErr: &gitdata.GHError{Kind: gitdata.GHRateLimited}})
		m.scheduleCIPoll()
	}
	m.Update(ciPollResultMsg{gen: m.ciPollGen, batch: gitdata.EmptyBatch()})
	m.scheduleCIPoll()
	want := []time.Duration{6 * time.Second, 12 * time.Second, 24 * time.Second, ciPollMaxInterval, ciPollMaxInterval, ciPollInterval}
	if !slices.Equal(got, want) {
		t.Fatalf("間隔 = %v, want %v", got, want)
	}
}
