package main

import (
	"strings"
	"testing"

	"oplog"
)

// stubInputSources は TIS を差し替える。最後に選ばれたレイアウトは分からないことにするので、必ず TIS に聞く。
func stubInputSources(t *testing.T, current func() (string, bool), selectSource func(string) bool) {
	t.Helper()
	origLast, origCurrent, origSelect := lastSelectedLayout, currentInputSource, selectInputSource
	lastSelectedLayout, currentInputSource, selectInputSource = func() string { return "" }, current, selectSource
	t.Cleanup(func() {
		lastSelectedLayout, currentInputSource, selectInputSource = origLast, origCurrent, origSelect
	})
}

func TestIMESwitchAsksTISUnlessASCIIWasSelectedLast(t *testing.T) {
	for last, wantAsk := range map[string]bool{asciiLayout: false, "French": true, "": true} {
		t.Run("最後="+last, func(t *testing.T) {
			asked := false
			stubInputSources(t,
				func() (string, bool) { asked = true; return asciiInputSource, true },
				func(string) bool { t.Error("英数なのに切り替えた"); return true },
			)
			lastSelectedLayout = func() string { return last }

			restore, warn := beginIMESwitch().finish()
			restore()
			if warn != "" || asked != wantAsk {
				t.Errorf("警告=%q TIS に聞いた=%v, want 無警告・%v", warn, asked, wantAsk)
			}
		})
	}
}

// 走ったマシンの設定と TIS を読み比べる (どちらも読むだけ)。設定が英数と言うのに TIS が別の答えなら、起動時に英数へ切り替わらなくなる。
func TestLastSelectedLayoutAgreesWithTIS(t *testing.T) {
	before := lastSelectedLayout()
	current, _ := currentInputSource()
	after := lastSelectedLayout()
	t.Logf("最後に選ばれたレイアウト=%q TIS の答え=%q", before, current)
	// 前後で違うなら、読んでいる間に利用者が切り替えた
	if before == asciiLayout && after == asciiLayout && current != asciiInputSource {
		t.Errorf("設定は英数だが、TIS の答えは %q", current)
	}
}

func TestIMESwitchFinish(t *testing.T) {
	t.Run("nil ハンドルは何もしない", func(t *testing.T) {
		var s *imeSwitch
		restore, warn := s.finish()
		if warn != "" {
			t.Fatalf("warn=%q; want 空", warn)
		}
		restore()
	})

	t.Run("TIS で現在ソースを取得できなければ警告", func(t *testing.T) {
		restore, warn := (&imeSwitch{}).finish()
		if !strings.Contains(warn, "TIS") || !strings.Contains(warn, "取得") {
			t.Fatalf("warn=%q; want TIS 取得警告", warn)
		}
		restore()
	})

	t.Run("既に英数なら選択しない", func(t *testing.T) {
		called := false
		stubInputSources(t,
			func() (string, bool) { return asciiInputSource, true },
			func(string) bool { called = true; return true },
		)
		restore, warn := (&imeSwitch{prev: asciiInputSource, ok: true}).finish()
		if warn != "" || called {
			t.Fatalf("warn=%q called=%v; want 無警告・選択なし", warn, called)
		}
		restore()
	})

	t.Run("英数へ切替後に元のソースへ復元", func(t *testing.T) {
		const japanese = "com.apple.inputmethod.Kotoeri.Japanese"
		current := japanese
		var selected []string
		stubInputSources(t,
			func() (string, bool) { return current, true },
			func(id string) bool {
				selected = append(selected, id)
				current = id
				return true
			},
		)
		s := beginIMESwitch()
		restore, warn := s.finish()
		if warn != "" || current != asciiInputSource {
			t.Fatalf("切替後: current=%q warn=%q", current, warn)
		}
		restore()
		if current != japanese {
			t.Fatalf("復元後: current=%q; want %q", current, japanese)
		}
		if len(selected) != 2 || selected[0] != asciiInputSource || selected[1] != japanese {
			t.Fatalf("選択順=%v", selected)
		}
	})

	t.Run("元へ戻せなかったらログに残す", func(t *testing.T) {
		var logged []string
		oplog.StartTo(func(line string) { logged = append(logged, line) })
		t.Cleanup(func() { oplog.StartTo(nil) })
		current := "com.example.Japanese"
		stubInputSources(t,
			func() (string, bool) { return current, true },
			func(id string) bool {
				if id != asciiInputSource {
					return false
				}
				current = id
				return true
			},
		)
		restore, _ := beginIMESwitch().finish()
		restore()
		if len(logged) != 1 || !strings.Contains(logged[0], "com.example.Japanese") {
			t.Fatalf("ログ = %q", logged)
		}
	})

	t.Run("TIS が選択を拒否したら警告", func(t *testing.T) {
		stubInputSources(t,
			func() (string, bool) { return "com.example.Japanese", true },
			func(string) bool { return false },
		)
		restore, warn := beginIMESwitch().finish()
		if !strings.Contains(warn, "切替") {
			t.Fatalf("warn=%q; want 切替警告", warn)
		}
		restore()
	})
}

func TestSwitchInputSourceRequiresObservedResult(t *testing.T) {
	stubInputSources(t,
		func() (string, bool) { return "com.example.Unchanged", true },
		func(string) bool { return true },
	)
	if switchInputSource(asciiInputSource) {
		t.Fatal("TIS が選択を受理しただけで成功扱いになった")
	}
}
