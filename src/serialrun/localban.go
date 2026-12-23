package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"subproc"
)

// localBanFile は、repo が「この make の target は Claude の Bash から打たせない」と宣言するファイル。git の toplevel に置く。
// 書式は selfSerializedFile と同じ (1 行 1 件 `<toplevel からの dir> <target>`)
const localBanFile = ".serial-run-local-ban"

// localBanReasonEnv は、宣言した target を理由つきで通す口。コマンドの前置き (`MAKE_TEST_REASON='…' make test`・`env MAKE_TEST_REASON=… make test`) か、
// Claude Code の環境に置く
const localBanReasonEnv = "MAKE_TEST_REASON"

// 宣言した repo が toplevel に持つ判定の道具。後ろに、当たった target を引数で付けて呼ぶ。rc=0 は「この差なら通す」、rc=3 は「止める」(stdout は代わりに打つコマンドの案内)。
// どの差を通すかの表は repo の側だけが持つ (ここへ写さない)
var localBanJudge = []string{"python3", "scripts/test_scope.py", "--local-gate"}

const (
	localBanJudgeDeny = 3
	// hook の上限 (_claude/settings.json の timeout) より短くする。同じだと、道具が遅いときに hook ごと打ち切られ、hook.log に何も残らない
	localBanJudgeTimeout = 10 * time.Second
)

// localBanDenial は、cmd が、repo の宣言 (localBanFile) で止める make の target を打つなら、止める理由を返す。止めないなら空。
// cwd は hook の入力の cwd。
//
// ## 脅威モデル
// 守るのは、Claude が Bash で `make test` のような「全部か、差に関係するものを広く回す」入口を、1 ファイルの変更のたびに打つ形だけ。
// 迂回を防ぐものではない (理由を付ければ通る)。CI・人の端末・hook を通らない起こし方 (スクリプトの中・pro-con のテストの係) は止めない。
//
// ## 止める形
//   - `make <target>`・`make -C <dir> <target>`・`cd <dir> && make <target>` (; 改行 || の後も)・`serial-run -- make <target>`・
//     前置きの包み (env・nice・nohup・command・runtimeout) を付けた形。( ) や制御構文の中の make も見る
//   - 走る dir (hook の cwd → いちばん外の cd → -C) の git の toplevel に宣言があり、dir が宣言の dir と同じで、target のどれかが宣言にある
//
// ## 止めない形
//   - dry-run 等 (`-n` `-q` `-p` `-t` `--help`)・理由つき (localBanReasonEnv が空でない)・判定の道具が rc=0 を返した差
//   - 宣言の無い repo (ほかの repo の make test)
//
// ## 検出しない形 (読み切れないものは止めない)
//   - heredoc (`<<`)・算術 (`((`) を字面に含むコマンド、scanner が読み切れない形 (関数定義・case・$'…' 等)
//   - ( ) や制御構文の中の cd・展開を含む cd の引数 ($X・~・置換)・pushd / popd・chdir・builtin cd・command cd の後の make、-C を 2 つ以上・-f を付けた make
//   - 走る dir やフラグを別の口で変える形: `env -C <dir> make`・`env --chdir=<dir> make`・途中までの綴りの長いオプション (`--dir=<dir>`・`--dry`)・
//     MAKEFLAGS / MFLAGS / GNUMAKEFLAGS を前置きか env の引数で渡した make
//   - 引用で包んだ呼び出し (`bash -c "make test"`)・一覧に無い前置き (noglob・xargs・sudo)・変数や関数やスクリプトの中の make
//   - `export MAKE_TEST_REASON=…; make test` の理由 (前置きでないので読まない。止める)
//   - 判定の道具が無い・落ちた・時間切れ (止めない。hook.log に残す)
func localBanDenial(cmd, cwd string) string {
	if cwd == "" || strings.Contains(cmd, "<<") || strings.Contains(cmd, "((") {
		return ""
	}
	s := scanner{src: cmd, dir: cwd}
	if _, ok := s.scan(); !ok {
		return ""
	}
	judged := map[string]string{} // toplevel と target → 止める理由 (空なら通す)
	for _, mc := range s.makes {
		top, hit := bannedMake(mc)
		if top == "" {
			continue
		}
		if why := banReason(mc); why != "" {
			appendHookLog("local-ban:pass", printable("理由つき ("+why+"): make "+strings.Join(hit, " ")))
			continue
		}
		key := top + "\x00" + strings.Join(hit, " ")
		deny, done := judged[key]
		if !done {
			deny = judgeLocalBan(top, hit)
			judged[key] = deny
		}
		if deny != "" {
			return "この repo は、Claude の Bash から `make " + strings.Join(hit, " ") + "` を打つのを止めています (" + localBanFile + "。CI と人の端末は止めない)。\n" +
				deny + "\n" +
				"理由があって回すなら、同じコマンドの make の前に " + localBanReasonEnv + "='<理由>' を付けてください (理由は hook.log に残る)。"
		}
	}
	return ""
}

// bannedMake は make の呼び出しが宣言に当たるなら、その repo の toplevel と当たった target を返す。当たらなければ空
func bannedMake(mc makeCall) (top string, hit []string) {
	if !mc.ok {
		return "", nil
	}
	w := unwrapPrefix(stripSerialRun(mc.words))
	ma := readMakeArgs(w[1:])
	if ma.noRun || ma.otherFile || len(ma.dirs) > 1 || len(ma.targets) == 0 || unreadMake(mc, w) {
		return "", nil
	}
	dir := mc.dir
	if len(ma.dirs) == 1 {
		if !plainDir(ma.dirs[0]) {
			return "", nil
		}
		dir = ma.dirs[0]
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(mc.dir, dir)
		}
	}
	out, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", nil
	}
	top = strings.TrimSpace(string(out))
	b, err := os.ReadFile(filepath.Join(top, localBanFile))
	if err != nil {
		return "", nil
	}
	decls, _ := parseSelfSerialized(string(b))
	banned := map[string]bool{}
	for _, d := range decls {
		if sameFile(filepath.Join(top, d.dir), dir) {
			banned[d.target] = true
		}
	}
	for _, t := range ma.targets {
		if banned[t] {
			hit = append(hit, t)
		}
	}
	if len(hit) == 0 {
		return "", nil
	}
	return top, hit
}

// unreadMake は、走る dir かレシピを走らせるかを、ここで読まない口で変えている make か。w は前置きの包みを外した語
func unreadMake(mc makeCall, w []string) bool {
	prefix := mc.words[:len(mc.words)-len(w)]
	for _, a := range append(append([]string(nil), mc.assigns...), prefix...) {
		name, _, _ := strings.Cut(a, "=")
		switch name {
		case "MAKEFLAGS", "MFLAGS", "GNUMAKEFLAGS", "--chdir":
			return true
		}
		if strings.HasPrefix(name, "-C") { // `env -C<dir>` (値を続けて書く形)
			return true
		}
	}
	for _, a := range w[1:] {
		name, _, _ := strings.Cut(a, "=")
		if !strings.HasPrefix(name, "--") || len(name) < 3 {
			continue
		}
		// make は長いオプションを途中までの綴りでも受ける。readMakeArgs は全部の綴りだけを読む
		for _, full := range []string{"--directory", "--file", "--makefile", "--dry-run", "--just-print", "--recon", "--touch", "--question"} {
			if name != full && strings.HasPrefix(full, name) {
				return true
			}
		}
	}
	return false
}

// banReason は理由つきで通す口の値を返す (前置きの代入 → env の引数 → hook の環境の順)。無ければ空
func banReason(mc makeCall) string {
	prefix := mc.words[:len(mc.words)-len(unwrapPrefix(stripSerialRun(mc.words)))]
	for _, kv := range append(append([]string(nil), mc.assigns...), prefix...) {
		if v, ok := strings.CutPrefix(kv, localBanReasonEnv+"="); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return strings.TrimSpace(os.Getenv(localBanReasonEnv))
}

// judgeLocalBan は repo の判定の道具を回し、止めるならその案内 (stdout) を返す。通すなら空。
// 道具が無い・起こせない・時間切れ・決めた rc 以外は通す (hook は失敗でコマンドを止めない)
func judgeLocalBan(top string, targets []string) string {
	if _, err := os.Stat(filepath.Join(top, localBanJudge[1])); err != nil {
		appendHookLog("local-ban:pass", printable("判定の道具が無い: "+filepath.Join(top, localBanJudge[1])))
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), localBanJudgeTimeout)
	defer cancel()
	c := subproc.CommandContext(ctx, localBanJudge[0], append(append([]string(nil), localBanJudge[1:]...), targets...)...)
	c.Dir = top
	c.Env = envWithoutGitLocation()
	out, err := c.Output()
	text := strings.TrimSpace(string(out))
	var ee *exec.ExitError
	switch {
	case err == nil:
		appendHookLog("local-ban:pass", printable(firstLine(text)))
		return ""
	case ctx.Err() == nil && errors.As(err, &ee) && ee.ExitCode() == localBanJudgeDeny && text != "":
		return text
	}
	appendHookLog("local-ban:pass", printable("判定の道具が答えない: "+err.Error()))
	return ""
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
