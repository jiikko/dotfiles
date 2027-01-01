package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/jiikko/dotfiles/src/testwait"
)

// fakeCommands は names を、起こされ方を 1 行ずつ残して失敗する偽物だけに差し替え、その記録のパスを返す。
func fakeCommands(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	fake := "#!/bin/sh\nprintf '%s\\n' \"${0##*/} $*\" >>'" + started + "'\nexit 128\n"
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(fake), 0o700); err != nil { //nolint:gosec // 実行する偽物
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	return started
}

// 起動の問い合わせは互いに独立なので、どれかを待つ前に全部始める (直列に積むと、その所要だけ最初の画面が遅れる)。
// 入力ソースの問い合わせを「ほかが全部始まるまで終わらない」偽物にして、後回しにされた問い合わせを名指しする。
func TestRunLogStartsEveryQueryBeforeWaitingForOne(t *testing.T) {
	started := fakeCommands(t, "git", "tmux")
	t.Setenv("TMUX", "/nonexistent,1,0")

	// 名前は 1 本の起動だけに現れる語 (全部を待つので、偽物はこのテストが終わった後に書き込まない)
	queries := []string{" log --pretty=", " log --decorate=", " rev-list ", " remote get-url ", "@{upstream}", "tmux display "}
	var waiting []string
	stubInputSources(t, func() (string, bool) {
		testwait.Until(t, "入力ソースの問い合わせが返る前に、ほかの問い合わせが全部始まること", func() bool {
			log, _ := os.ReadFile(started) // まだ 1 本も始まっていなければ無い
			waiting = waiting[:0]
			for _, q := range queries {
				if !strings.Contains(string(log), q) {
					waiting = append(waiting, q)
				}
			}
			return len(waiting) == 0
		}, testwait.Diag(func() string { return "始まっていない: " + strings.Join(waiting, " / ") }))
		return asciiInputSource, true
	}, nil)

	if rc := runLog(&Options{MaxCount: 1}, true, true); rc != 128 {
		t.Fatalf("rc = %d (git log の失敗をそのまま返していない)", rc)
	}
}

// lipgloss は package の初期化で色の対応を colorprofile に聞く。上流の colorprofile は、tmux の中だとそこでコマンドを起こして返事を待つので、
// main が始まる前の待ちになる (third_party/colorprofile/README.md)。
func TestColorDetectionStartsNoCommandInsideTmux(t *testing.T) {
	started := fakeCommands(t, "tmux")

	got := colorprofile.Detect(io.Discard, []string{"TTY_FORCE=1", "TERM=tmux-256color", "TMUX=/nonexistent,1,0"})
	if got != colorprofile.ANSI256 {
		t.Errorf("tmux の中の色の対応 = %v, want %v", got, colorprofile.ANSI256)
	}
	if log, err := os.ReadFile(started); err == nil {
		t.Errorf("色の対応を聞いただけでコマンドが起きた: %s", log)
	}
}
