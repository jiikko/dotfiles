// Package localetest は、ps と lsof の出力を読むテストのための道具。locale の設定を変えてテストを回し、好きな名前のプロセスを動かしておく。
// テストからだけ import する (init が、Program の写しとして起こされたテストのバイナリをそこで止める)。
package localetest

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// holdEnv が付いて起こされたテストのバイナリは、テストを走らせずに、標準入力が閉じるまで居続ける。
const holdEnv = "DOTFILES_LOCALETEST_HOLD"

func init() {
	if os.Getenv(holdEnv) != "" {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
}

// Each は f を、locale の設定が違う 3 つの環境 (LC_ALL=C・LANG も LC_* も無い・ja_JP.UTF-8) と、LC_ALL を more にした環境で 1 回ずつ回す。
func Each(t *testing.T, f func(t *testing.T), more ...string) {
	t.Helper()
	for _, lcAll := range append([]string{"C", "", "ja_JP.UTF-8"}, more...) {
		t.Run("LC_ALL="+lcAll, func(t *testing.T) {
			for _, kv := range os.Environ() {
				if k, _, _ := strings.Cut(kv, "="); k == "LANG" || strings.HasPrefix(k, "LC_") {
					t.Setenv(k, "") // 元の値へ戻すのを任せる
					if err := os.Unsetenv(k); err != nil {
						t.Fatal(err)
					}
				}
			}
			if lcAll != "" {
				t.Setenv("LC_ALL", lcAll)
			}
			f(t)
		})
	}
}

// Program は path に、標準入力が閉じるまで居続ける実行ファイルを作り、それを起こす Cmd を返す。
// /bin/sleep などの写しにしないのは、OS が、置き場を移した OS 付属のプログラムを起動させずに止めるため。
func Program(t *testing.T, path string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path)
	cmd.Env = append(os.Environ(), holdEnv+"=1")
	return cmd
}

// Start は cmd を起こし、テストの終わりに標準入力を閉じて、終わるのを見届ける (標準入力が閉じると終わる cmd を渡す)。
func Start(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("%s: %v", cmd.Path, err)
		}
	})
}
