package uninstall

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"doctor/runner"
	"proctree/localetest"
)

// 日本語の名前で動いているものを、本物の lsof と ps から見つける。lsof の実行ファイル・ps の comm・ps の args のどれか 1 つにしか出ないものを別々に動かす。
func TestRunningPathsFindsJapaneseNames(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	onlyLsof := filepath.Join(dir, "メモ帳.app", "Contents", "MacOS", "メモ帳")
	renamed := localetest.Program(t, onlyLsof)
	renamed.Args[0] = "x"
	localetest.Start(t, renamed)

	onlyComm := filepath.Join(dir, "近道")
	if err := os.Symlink("/bin/cat", onlyComm); err != nil {
		t.Fatal(err)
	}
	localetest.Start(t, exec.Command(onlyComm))

	onlyArgs := filepath.Join(dir, "書類.txt")
	write(t, onlyArgs, "x")
	localetest.Start(t, exec.Command("/bin/cat", "-", onlyArgs))

	localetest.Each(t, func(t *testing.T) {
		paths, args, err := runningPaths(context.Background(), runner.Exec)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(paths, onlyLsof) {
			t.Errorf("lsof にだけ出る実行ファイルを見落とした: %s", onlyLsof)
		}
		if !slices.Contains(paths, onlyComm) {
			t.Errorf("ps の comm にだけ出る実行ファイルを見落とした: %s", onlyComm)
		}
		if !slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, onlyArgs) }) {
			t.Errorf("ps の args にだけ出る引数を見落とした: %s", onlyArgs)
		}
	})
}

// 日本語の名前のアプリが動いていれば、本物の lsof と ps で見ても計画を断る。
func TestBuildPlanRefusesRunningJapaneseApp(t *testing.T) {
	w := newWorld(t)
	exe := filepath.Join(w.addApp("メモ帳", "com.ex.memo"), "Contents", "MacOS", "メモ帳")
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	localetest.Start(t, localetest.Program(t, exe))
	o := w.opts()
	o.Run = func(ctx context.Context, name string, args ...string) (string, string, int, error) {
		if name == "/usr/bin/env" || filepath.Base(name) == "lsof" {
			return runner.Exec(ctx, name, args...)
		}
		return w.run(ctx, name, args...)
	}
	localetest.Each(t, func(t *testing.T) {
		_, err := BuildPlan(context.Background(), o, Selection{Apps: []string{"com.ex.memo"}})
		if err == nil || !strings.Contains(err.Error(), "メモ帳 が動いている") {
			t.Errorf("err = %v, want 動いているという断り", err)
		}
	})
}
