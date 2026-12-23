package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// banRepo は宣言と判定の道具 (rc と stdout を決めた偽物) を置いた git の repo を作り、toplevel を返す。
// judge が空なら道具を置かない。道具は呼ばれるたびに toplevel の judge.calls へ 1 行足す
func banRepo(t *testing.T, decl, judge string) string {
	t.Helper()
	top := gitRepo(t, "r")
	for _, d := range []string{"sub", "scripts"} {
		if err := os.Mkdir(filepath.Join(top, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if decl != "" {
		if err := os.WriteFile(filepath.Join(top, localBanFile), []byte(decl), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if judge != "" {
		src := "import sys\nopen('judge.calls', 'a').write(' '.join(sys.argv[1:]) + '\\n')\n" + judge + "\n"
		if err := os.WriteFile(filepath.Join(top, localBanJudge[1]), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return top
}

const (
	judgeDeny = "print('差に共通の部品が無い。\\nmake test-unit PATHS=\"a.sh\"')\nsys.exit(3)"
	judgePass = "print('共通の部品: Makefile')"
)

func TestLocalBanDeniesDeclaredTargets(t *testing.T) {
	t.Setenv(localBanReasonEnv, "")
	top := banRepo(t, ". test\n. test-full\nsub heavy\n", judgeDeny)
	other := gitRepo(t, "other")
	sub := filepath.Join(top, "sub")
	cases := []struct {
		name, cwd, cmd string
		deny           bool
	}{
		{"素の make test", top, "make test", true},
		{"別の target と一緒", top, "make test-lint test-full", true},
		{"-C で repo を指す", other, "make -C " + top + " test", true},
		{"-C を値と繋げた形", other, "make -C" + top + " test", true},
		{"--directory=", other, "make --directory=" + top + " test", true},
		{"cd してから", other, "cd " + top + " && make test", true},
		{"cd を ; と改行で繋ぐ", other, "cd " + top + "; echo x\nmake test", true},
		{"相対の cd を重ねる", top, "cd sub && cd .. && make test", true},
		{"serial-run の前置き", top, "serial-run -- make test", true},
		{"env と runtimeout の包み", top, "env X=1 runtimeout 600 make test", true},
		{"関係ない代入の前置き", top, "V=1 make test V=2", true},
		{"パイプとリダイレクト", top, "make test > log 2>&1; echo $?", true},
		{"( ) の中", top, "(make test)", true},
		{"tee へのパイプ", top, "make test 2>&1 | tee log", true},
		{"sub の宣言は sub で打ったときだけ", sub, "make heavy", true},
		{"sub の宣言を -C で", top, "make -C sub heavy", true},
		{"sub の宣言を相対の cd の後で", top, "cd sub && make heavy", true},
		{"別の文の export は理由に数えない", top, "export " + localBanReasonEnv + "=x; make test", true},

		{"宣言に無い target", top, "make test-unit PATHS=a.sh", false},
		{"target が前方一致するだけ", top, "make test-lint", false},
		{"dir が違う", sub, "make test", false},
		{"root で sub の target", top, "make heavy", false},
		{"相対の cd で宣言の dir を出る", top, "cd sub && make test", false},
		{"宣言の無い repo", other, "make test", false},
		{"cd で宣言の無い repo へ出る", top, "cd " + other + " && make test", false},
		{"dry-run", top, "make -n test", false},
		{"束ねた dry-run", top, "make -kn test", false},
		{"理由つき (前置き)", top, localBanReasonEnv + "='Go を上げた' make test", false},
		{"理由つき (env の引数)", top, "env " + localBanReasonEnv + "=x make test", false},
		{"理由つき (serial-run の前)", top, localBanReasonEnv + "=x serial-run -- make test", false},
		{"展開を含む cd の後", top, "cd \"$D\" && make test", false},
		{"( ) の中の cd の後", top, "(cd sub) && make test", false},
		{"pushd の後", top, "pushd sub; make test", false},
		{"builtin cd でほかの repo へ出る", top, "builtin cd " + other + " && make test", false},
		{"command cd でほかの repo へ出る", top, "command cd " + other + " && make test", false},
		{"chdir でほかの repo へ出る", top, "chdir " + other + " && make test", false},
		{"env -C でほかの repo を指す", top, "env -C " + other + " make test", false},
		{"env -C に値を続けて書く", top, "env -C" + other + " make test", false},
		{"env --chdir= でほかの repo を指す", top, "env --chdir=" + other + " make test", false},
		{"途中までの綴りの --dir=", top, "make --dir=" + other + " test", false},
		{"途中までの綴りの --dry", top, "make --dry test", false},
		{"前置きの MAKEFLAGS", top, "MAKEFLAGS=-n make test", false},
		{"env の引数の MAKEFLAGS", top, "env MAKEFLAGS=-n make test", false},
		{"-f つき", top, "make -f other.mk test", false},
		{"-C が 2 つ", top, "make -C sub -C .. test", false},
		{"heredoc を含む", top, "cat <<E\nx\nE\nmake test", false},
		{"引用の中の呼び出し", top, "bash -c 'make test'", false},
		{"make でないコマンドの引数", top, "echo make test", false},
		{"git の外", t.TempDir(), "make test", false},
	}
	for _, c := range cases {
		got := localBanDenial(c.cmd, c.cwd)
		if (got != "") != c.deny {
			t.Errorf("%s: %q (cwd=%s) deny=%v want %v\n%s", c.name, c.cmd, c.cwd, got != "", c.deny, got)
		}
		if c.deny && !strings.Contains(got, `make test-unit PATHS="a.sh"`) {
			t.Errorf("%s: 判定の道具が出した、代わりのコマンドが理由に無い: %q", c.name, got)
		}
	}
	if got := localBanDenial(localBanReasonEnv+"= make test", top); got == "" {
		t.Error("空の理由で通った")
	}
	t.Setenv(localBanReasonEnv, "CI の再現")
	if got := localBanDenial("make test", top); got != "" {
		t.Errorf("hook の環境に理由があるのに止めた: %q", got)
	}
}

// 判定の道具は repo の toplevel で、決めた引数で 1 回だけ呼ぶ。止めるのは rc=3 のときだけで、落ちた・無い道具では止めない
func TestLocalBanFollowsJudge(t *testing.T) {
	t.Setenv(localBanReasonEnv, "")
	for _, c := range []struct {
		name, judge string
		deny        bool
	}{
		{"rc=0 は通す", judgePass, false},
		{"rc=3 は止める", judgeDeny, true},
		{"rc=3 でも案内が空なら止めない", "sys.exit(3)", false},
		{"ほかの rc は止めない", "print('x')\nsys.exit(1)", false},
		{"例外で落ちても止めない", "raise SystemExit('boom')", false},
		{"道具が無ければ止めない", "", false},
	} {
		top := banRepo(t, ". test\n. test-full\n", c.judge)
		got := localBanDenial("cd sub && cd .. && make test && make test", top)
		if (got != "") != c.deny {
			t.Errorf("%s: deny=%v want %v (%q)", c.name, got != "", c.deny, got)
		}
		if c.judge == "" {
			continue
		}
		calls, err := os.ReadFile(filepath.Join(top, "judge.calls"))
		want := strings.Join(localBanJudge[2:], " ") + " test\n"
		// 通した make が 2 つあっても、同じ repo の同じ target の判定は 1 回で済ませる
		if err != nil || string(calls) != want {
			t.Errorf("%s: 判定の道具の呼び出し=%q err=%v want %q", c.name, calls, err, want)
		}
	}
}

// 判定の道具には、当たった target を渡す (道具は target ごとに通す差を変えられる)
func TestLocalBanJudgeGetsTargets(t *testing.T) {
	t.Setenv(localBanReasonEnv, "")
	top := banRepo(t, ". test\n. test-self\n", "sys.exit(0 if sys.argv[2:] == ['test-self'] else 3) if print('x') is None else 0")
	if got := localBanDenial("make test-self", top); got != "" {
		t.Errorf("道具が通す target を止めた: %q", got)
	}
	if got := localBanDenial("make test-lint test-self test", top); got == "" {
		t.Error("道具が止める target の組を通した")
	}
}

// 判定の道具には、継承した git の場所 (GIT_DIR など) を渡さない (渡すと、道具が別の repo の差を見る)
func TestLocalBanJudgeDoesNotInheritGitLocation(t *testing.T) {
	t.Setenv(localBanReasonEnv, "")
	top := banRepo(t, ". test\n", "import os\nsys.exit(3 if print(os.environ.get('GIT_DIR', '無い')) is None and 'GIT_DIR' in os.environ else 0)")
	t.Setenv("GIT_DIR", filepath.Join(top, ".git"))
	if got := localBanDenial("make test", top); got != "" {
		t.Errorf("判定の道具に GIT_DIR が渡った: %q", got)
	}
}

func TestHookDeniesLocalBanAndLogs(t *testing.T) {
	t.Setenv(localBanReasonEnv, "")
	state := t.TempDir()
	t.Setenv("SERIAL_RUN_STATE_DIR", state)
	top := banRepo(t, ". test\n", judgeDeny)
	in, err := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": top, "tool_input": map[string]any{"command": "make test"}})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if rc := runHook(strings.NewReader(string(in)), &out); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	var got struct {
		HookSpecificOutput map[string]any `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatalf("JSON でない: %q", out.String())
	}
	h := got.HookSpecificOutput
	reason, _ := h["permissionDecisionReason"].(string)
	if h["permissionDecision"] != "deny" || h["updatedInput"] != nil ||
		!strings.Contains(reason, "make test-unit") || !strings.Contains(reason, localBanReasonEnv) {
		t.Fatalf("deny になっていない: %q", out.String())
	}
	log, _ := os.ReadFile(filepath.Join(state, "hook.log"))
	if !strings.Contains(string(log), "denied:local-ban\tmake test") {
		t.Errorf("hook.log に止めた記録が無い: %q", log)
	}

	// 宣言の無い cwd では、今までどおり serial-run で包む
	out.Reset()
	in, _ = json.Marshal(map[string]any{"tool_name": "Bash", "cwd": gitRepo(t, "plain"), "tool_input": map[string]any{"command": "make test"}})
	if rc := runHook(strings.NewReader(string(in)), &out); rc != 0 || !strings.Contains(out.String(), `"serial-run -- make test"`) {
		t.Errorf("宣言の無い repo の make test を包んでいない: %q", out.String())
	}
}
