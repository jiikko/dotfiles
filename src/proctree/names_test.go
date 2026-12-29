package proctree

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"proctree/localetest"
)

// 本物の lsof が書き換えて返した名前を、元の名前に戻す。書き換え方は locale で変わる。
func TestUnescapeLsofNameAgainstRealLsof(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var opened []string
	for _, name := range []string{"plain", "メモ", "か\u3099", "ゼロ幅\u200b", "家\u200d族", "👍🏽", `a\b`, `a\x41`, `ッ\x`, `末尾\`, "tab\t改行\n", "bs\bff\fcr\r", "a^[b"} {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		opened = append(opened, f.Name())
	}
	localetest.Each(t, func(t *testing.T) {
		out, err := exec.Command("/usr/sbin/lsof", "-nP", "-Fn", "-p", strconv.Itoa(os.Getpid())).Output()
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for line := range strings.SplitSeq(string(out), "\n") {
			if name, ok := strings.CutPrefix(line, "n"); ok {
				got = append(got, UnescapeLsofName(name))
			}
		}
		for _, p := range opened {
			if !slices.Contains(got, p) {
				t.Errorf("開いている %q が、戻した名前に無い", p)
			}
		}
	})
}

// PSLocale を渡した ps は、日本語の名前を元の字のまま返す。
func TestPSLocaleKeepsJapaneseNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "日本語の名前のプログラム")
	cmd := localetest.Program(t, path)
	localetest.Start(t, cmd)
	localetest.Each(t, func(t *testing.T) {
		out, err := exec.Command("/usr/bin/env", PSLocale, "/bin/ps", "-ww", "-o", "comm=", "-p", strconv.Itoa(cmd.Process.Pid)).Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimRight(string(out), "\n"); got != path {
			t.Errorf("ps の comm = %q, want %q", got, path)
		}
	})
}
