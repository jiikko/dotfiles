package health

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"doctor/runner"
	"proctree/localetest"
)

// 別のプロセスが開いている swap は、名前に日本語や `\` があっても、本物の lsof で見て「開かれていないもの」に数えない。
func TestNvimSwapSeesOpenSwapWithRewrittenName(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".local/state/nvim/swap")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/cat")
	for _, name := range []string{"%a%メモ.txt.swp", `%a%b\c.txt.swp`} {
		touch(t, dir, name, 30*24*time.Hour)
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		cmd.ExtraFiles = append(cmd.ExtraFiles, f)
	}
	localetest.Start(t, cmd)
	touch(t, dir, "%a%残り.txt.swp", 30*24*time.Hour)

	s := &scanner{o: Options{Home: home, Now: func() time.Time { return now }, Run: runner.Exec}}
	localetest.Each(t, func(t *testing.T) {
		if c := s.nvimSwap(context.Background()); !strings.Contains(c.Value, "開かれていないもの 1 個") || c.Fix == "" {
			t.Errorf("開かれている 2 個を外して、残りの 1 個だけを数える: %+v", c)
		}
	})
}

// 日本語の名前で動いているプロセスの実行ファイルを、本物の ps から元の字のまま読む。表示する名前は途中で切れるが、壊れた字を残さない。
func TestSnapshotKeepsJapaneseNames(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "メモ帳.app", "Contents", "MacOS", "長い名前のメモ帳")
	cmd := localetest.Program(t, exe)
	localetest.Start(t, cmd)
	localetest.Each(t, func(t *testing.T) {
		s := &scanner{o: Options{Run: runner.Exec, Sleep: func(context.Context, time.Duration) error { return nil }}}
		snap, err := s.snapshot(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if p := snap.secondByPID()[cmd.Process.Pid]; p.Exe != exe || p.Name() != "長い名前の" {
			t.Errorf("Exe = %q, Name = %q, want %q, 長い名前の", p.Exe, p.Name(), exe)
		}
	})
}
