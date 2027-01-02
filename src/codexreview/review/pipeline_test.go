package review

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jiikko/dotfiles/src/testwait"
)

func (f *fixture) before(first, second string) {
	f.t.Helper()
	ev := f.events()
	i, j := slices.Index(ev, first), slices.Index(ev, second)
	if i < 0 || j < 0 || i > j {
		f.t.Errorf("%q が %q より先に起きていない: %v", first, second, ev)
	}
}

func (f *fixture) contains(what, got string, want ...string) {
	f.t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			f.t.Errorf("%s に %q が無い\n%s", what, w, got)
		}
	}
}

func (f *fixture) lacks(what, got string, bad ...string) {
	f.t.Helper()
	for _, w := range bad {
		if strings.Contains(got, w) {
			f.t.Errorf("%s に %q が在る\n%s", what, w, got)
		}
	}
}

func (f *fixture) cwd(round string) string {
	line := firstLine(f.called(round, "call"))
	return strings.TrimPrefix(line, "cwd=")
}

func TestDetectionAndMutationRunTogetherThenEachFileIsVerified(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	// s1 は、m1 が動き始めるまで終わらない。変異を検出の後に回す流れなら、20 秒待って落ちる
	must(t, syscall.Mkfifo(filepath.Join(f.fake, "m1.up"), 0o600))
	f.script("m1", "run.sh", `echo up > "$FAKE/m1.up"`)
	f.script("s1", "run.sh", `read -r -t 20 _ <> "$FAKE/m1.up" || echo 9 > "$s/rc"`)

	f.review(RCOK, nil, "[s1-1]", "[s2-1]", "確定 (実験)")
	f.ran("s1", "s2", "m1", "e1a", "e1b")
	f.before("end s1", "start e1a")
	f.before("end s2", "start e1b")

	f.contains("e1a のプロンプト", f.called("e1a", "prompt"), "次の ID の項目だけを扱う (1 件):\n[s1-1]", "/s1/review.out.md\n", "/s2/review.out.md\n")
	f.contains("e1b のプロンプト", f.called("e1b", "prompt"), "次の ID の項目だけを扱う (1 件):\n[s2-1]")
	if st := f.git("status", "--porcelain"); st != " M a.go\n M b.go" {
		t.Errorf("対象の checkout が変わった: %q", st)
	}
}

func TestRoundsReadACopyAndExperimentsWriteTheirOwn(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.script("s1", "run.sh", `cat a.go > "$s/saw"`)
	f.script("e1a", "run.sh", `cat a.go > "$s/saw"; echo broken > a.go; echo new > made.go; echo '- s1-1 / 確定 (実験)' > "$TMPDIR/progress.md"`)
	f.script("e1b", "run.sh", `cat a.go > "$s/saw"`)
	f.review(RCOK, nil)

	tmp := filepath.Dir(f.repo)
	for round, want := range map[string]struct{ sandbox, parent string }{
		"s1": {"read-only", tmp + "/private/"}, "s2": {"read-only", tmp + "/private/"},
		"m1": {"workspace-write", tmp + "/lab/"}, "e1a": {"workspace-write", tmp + "/lab/"},
	} {
		f.contains(round+" の引数", f.called(round, "args"), "\n-s\n"+want.sandbox+"\n", "\n-m\ngpt-6-luna\n", "\n--effort\nmax\n", "\n--ephemeral\n")
		if cwd := f.cwd(round); !strings.HasPrefix(cwd, want.parent) {
			t.Errorf("%s の cwd = %s、期待は %s の下", round, cwd, want.parent)
		}
	}
	if f.cwd("e1a") == f.cwd("e1b") {
		t.Error("実験の 2 本が同じ worktree を使った")
	}
	for _, round := range []string{"s1", "e1a", "e1b"} {
		if got := f.called(round, "saw"); !strings.Contains(got, "return 2") {
			t.Errorf("%s は対象の変更を見ていない: %s", round, got)
		}
	}
	f.contains("e1a の環境", f.called("e1a", "call"), "TMPDIR="+filepath.Dir(f.cwd("e1a"))+"/t", "GOCACHE="+filepath.Dir(f.cwd("e1a"))+"/t/go")
	f.contains("実験の差分", f.roundFile("e1a", patchFile), "+broken", "+++ b/made.go")
	f.contains("実験の途中の記録", f.roundFile("e1a", progressFile), "s1-1")
	if left := f.git("worktree", "list"); strings.Contains(left, tmp+"/private/") || !strings.Contains(left, tmp+"/lab/") {
		t.Errorf("読む周の worktree だけが外れているはず:\n%s", left)
	}
}

func TestNoExperimentWithoutFindings(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.write("README.md", "y\n")
	f.says("s1", body(nil, nil, seenAll))
	f.says("s2", body(nil, nil, seenAll))
	f.review(RCOK, nil, "検出の項目が 0 件", "対象外 (テスト・文書・バイナリ) 1 ファイル: README.md")
	f.ran("s1", "s2", "m1")
	for _, name := range []string{"s1", "m1"} {
		f.lacks(name+" のプロンプト", f.called(name, "prompt"), "  - README.md")
	}
}

func TestOneFileIsVerifiedByOneRound(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("a.go", "package x\n\nfunc A() int { return 2 }\n")
	f.says("s1", body([]string{item("s1-1", "a.go:3"), item("s1-2", "b.go:1")}, nil, []string{"- a.go: 指摘 1 件"}))
	f.says("s2", body(nil, nil, []string{"- a.go: 候補なし"}))
	f.says("m1", quietMutation())
	f.says("e1", body(nil, []string{proven("s1-1"), proven("s1-2")}, nil))
	f.review(RCOK, nil)
	f.ran("s1", "s2", "m1", "e1")
	f.lacks("e1 のプロンプト", f.called("e1", "prompt"), "同じ時間に、別の裏取りの周が")
}

func TestSharedTestsAreNotRunTogether(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.says("e1", body(nil, []string{proven("s1-1"), proven("s2-1")}, nil))
	// m1 は、検出が 2 本とも終わってから、e1 が起きてくるのを 1 秒待つ。並べて回す流れなら、その間に e1 が起きる
	must(t, syscall.Mkfifo(filepath.Join(f.fake, "e1.up"), 0o600))
	f.script("e1", "run.sh", `echo up 1<> "$FAKE/e1.up"`)
	f.script("m1", "run.sh", `ended s 2; ! read -r -t 1 _ <> "$FAKE/e1.up" || echo "e1 が並んで走っている" > "$FAKE/overlap"`)
	f.review(RCOK, []string{"--shared-tests"})
	f.ran("s1", "s2", "m1", "e1")
	f.before("end m1", "start e1")
	if got := f.called("", "overlap"); got != "" {
		t.Error(got)
	}
}

func TestTimedOutDetectionIsSplitByFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.script("s1", "rc", "124")
	f.says("s1a", body([]string{item("s1a-1", "a.go:3")}, nil, []string{"- a.go: 指摘 1 件"}))
	f.says("s1b", body(nil, nil, []string{"- b.go: 候補なし"}))
	f.says("e1a", body(nil, []string{proven("s1a-1")}, nil))
	f.review(RCOK, nil, "s1 は時間切れだったので", "[s1a-1]")
	f.ran("s1", "s1a", "s1b", "s2", "m1", "e1a", "e1b")
	f.contains("s1a のプロンプト", f.called("s1a", "prompt"), "この周は次のファイルの変更だけを見る (呼び出し元・テスト・仕様は、この外でも読む):\n- a.go\n\n")
	f.contains("s1b のプロンプト", f.called("s1b", "prompt"), "読む):\n- b.go\n\n")
	f.lacks("標準出力", f.out.String(), "欠けたもの")
}

func TestTimedOutDetectionOfOneFileIsReported(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("a.go", "package x\n\nfunc A() int { return 2 }\n")
	f.script("s1", "rc", "124")
	f.says("s2", body(nil, nil, []string{"- a.go: 候補なし"}))
	f.says("m1", quietMutation())
	f.review(RCPartial, nil, "欠けたもの", "s1: 時間切れ (40 分で打ち切った)")
	f.ran("s1", "s2", "m1")
}

func TestBrokenDetectionIsNotTreatedAsNoFindings(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		spoil func(f *fixture)
		want  string
	}{
		"何も読んでいない": {func(f *fixture) {
			f.says("s1", body(nil, nil, []string{"- a.go: 未読 (コマンドを実行できない)", "- b.go: 未読 (コマンドを実行できない)"}))
		}, "s1: 空振り"},
		"本文が無い": {func(f *fixture) { must(t, os.Remove(filepath.Join(f.fake, "s1", "out"))) }, "s1: 本文なし"},
		"異常終了": {func(f *fixture) {
			f.script("s1", "rc", "2")
			f.script("s1", "log", "error: invalid UTF-8\n")
		}, "s1: 異常終了 (rc=2: error: invalid UTF-8)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.standard()
			f.says("s2", body([]string{item("s2-1", "b.go:3"), item("s2-2", "a.go:3")}, nil, seenAll))
			f.says("e1", body(nil, []string{proven("s2-1"), proven("s2-2")}, nil))
			tt.spoil(f)
			f.review(RCPartial, nil, "欠けたもの", tt.want, "[s2-1]")
			f.lacks("標準出力", f.out.String(), "[s1-1]")
			// 検出が 1 本だけ残ったので、裏取りは分けない
			f.ran("s1", "s2", "m1", "e1")
		})
	}
}

func TestDetectionWithoutTheHeadingsIsReported(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.says("s1", "a.go の 3 行目は、空の入力で落ちます。\n")
	f.says("e1", body(nil, []string{proven("s2-1")}, nil))
	f.review(RCPartial, nil, "s1: 本文の見出しが決まった形ではない", "/s1/review.out.md を直接読む", "[s2-1]")
}

func TestAllDetectionsFailed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.script("s1", "rc", "2")
	f.script("s2", "rc", "2")
	f.review(RCError, []string{"--sol"}, "s1: 異常終了", "s2: 異常終了")
	f.ran("s1", "s2", "m1")
	f.lacks("標準出力", f.out.String(), "検出の項目が 0 件")
}

func TestFailedExperimentIsReplacedByReading(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ file, content string }{
		"時間切れ":  {"rc", "124"},
		"判定が無い": {"out", body(nil, nil, seenAll)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.standard()
			f.script("e1a", tt.file, tt.content)
			f.script("e1a", "run.sh", `echo '- s1-1 / 再現した' > "$TMPDIR/progress.md"`)
			f.says("v1a", body(nil, []string{"- [s1-1] 確定 / a.go:3"}, nil))
			f.review(RCPartial, nil, "e1a: ", "途中までの記録: ", "e1a が失敗したので、担当の項目は v1a が読むだけで裏取りした", "s1 指摘 → v1a 確定")
			f.ran("s1", "s2", "m1", "e1a", "e1b", "v1a")
			f.contains("v1a のプロンプト", f.called("v1a", "prompt"), "(1 件):\n[s1-1]", "/e1a/progress.md\n", "この周の観点: 裏取り")
			f.contains("v1a の引数", f.called("v1a", "args"), "\n-s\nread-only\n")
		})
	}
}

func TestUnverifiedFindingIsReported(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.says("s1", body([]string{item("s1-1", "a.go:3"), item("s1-2", "a.go:1")}, nil, seenAll))
	f.review(RCPartial, nil, "裏取りの周の判定が無い項目: [s1-2]")
}

func TestLinesThatCannotBeReadAreReported(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.says("s1", body([]string{item("s1-1", "a.go:3"), "- a.go:9 / ID を書き忘れた / P1 / 指摘 / x"}, nil, seenAll))
	f.review(RCPartial, nil, "s1: 項目か判定として読み取れなかった行が 1 行ある", "- s1: - a.go:9 / ID を書き忘れた")
}

func TestFileNobodyReadIsPickedUp(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.says("s1", body([]string{item("s1-1", "a.go:3")}, nil, []string{"- a.go: 指摘 1 件", "- b.go: 未読 (時間が無い)"}))
	f.says("s2", body(nil, nil, []string{"- a.go: 候補なし"}))
	f.says("e1", body(nil, []string{proven("s1-1")}, nil))
	f.says("gap", body(nil, nil, []string{"- b.go: 候補なし"}))
	f.review(RCOK, nil, "どの検出も読んでいないファイルを gap に読ませた: b.go")
	f.ran("s1", "s2", "m1", "e1", "gap")
	f.contains("gap のプロンプト", f.called("gap", "prompt"), "ほかの周が読まなかった次のファイルの変更だけを見る", "読む):\n- b.go\n\n")
}

func TestUsageLimitStopsNewRoundsAndReportsWhatFinished(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.usageLimit("s2")
	f.review(RCLimited, nil, "s2: 枠切れ (ERROR: You've hit your usage limit. try again at Oct 10th)", "e1: 見送り", "[s1-1]")
	f.ran("s1", "s2", "m1")
}

func TestResumeRunsOnlyWhatIsMissing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.usageLimit("e1a")
	f.review(RCLimited, nil)
	f.ran("s1", "s2", "m1", "e1a", "e1b")
	f.lacks("標準出力", f.out.String(), "v1a")

	w, err := openWork(f.runDir())
	must(t, err)
	w.release()
	f.git("worktree", "add", "-q", "--detach", w.Src, w.Target.To) // 道具が強制終了されると、読む周の worktree が残る
	f.script("e1a", "rc", "0")
	f.env.now = func() time.Time { return time.Now().Add(48 * time.Hour) }
	f.resume(RCOK, "s1 指摘 → e1a 確定 (実験)", "s2 指摘 → e1b 確定 (実験)")
	f.lacks("所要", f.out.String(), "・所要 2880 分") // 止まっていた時間は数えない
	f.ran("e1a")
	f.contains("前の失敗の記録", f.roundFile("e1a.old1", logFile), "usage limit")
	h := f.history()
	for _, r := range h[len(h)-1].Rounds {
		if r.Reused != (r.Name != "e1a") {
			t.Errorf("前の起動の結果を使ったかの記録が違う: %+v", r)
		}
	}
}

func TestResumeDoesNotRepeatTheDetectionThatWasSplit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.script("s1", "rc", "124")
	f.says("s1a", body([]string{item("s1a-1", "a.go:3")}, nil, []string{"- a.go: 指摘 1 件"}))
	f.usageLimit("s1b")
	f.review(RCLimited, nil)

	f.script("s1b", "rc", "0")
	f.says("s1b", body(nil, nil, []string{"- b.go: 候補なし"}))
	f.says("e1a", body(nil, []string{proven("s1a-1")}, nil))
	f.resume(RCOK, "s1 は時間切れだったので", "s1a 指摘 → e1a 確定 (実験)", "s2 指摘 → e1b 確定 (実験)")
	f.ran("s1b", "e1a", "e1b")
}

func TestResumeDoesNotRepeatRoundsThatTimedOut(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.script("m1", "rc", "124")
	f.script("e1a", "rc", "124")
	f.usageLimit("v1a")
	f.review(RCLimited, nil)

	f.script("v1a", "rc", "0")
	f.says("v1a", body(nil, []string{"- [s1-1] 確定 / a.go:3"}, nil))
	f.resume(RCPartial, "m1: 時間切れ", "e1a: 時間切れ", "s1 指摘 → v1a 確定")
	f.ran("v1a")
}

func TestResumeVerifiesAgainWhenDetectionFoundMore(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.script("s2", "rc", "2")
	f.says("e1", body(nil, []string{proven("s1-1")}, nil))
	f.review(RCPartial, []string{"--shared-tests"})
	f.ran("s1", "s2", "m1", "e1")

	f.script("s2", "rc", "0")
	f.says("e1", body(nil, []string{proven("s1-1"), proven("s2-1")}, nil))
	f.resume(RCOK, "s2 指摘 → e1 確定 (実験)")
	f.ran("s2", "e1")
}

func TestResumeRefuses(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		prepare func(f *fixture, w *work)
		want    string
	}{
		"前の周の codex が残っている": {func(f *fixture, w *work) { f.opens(filepath.Join(w.Hold, markFile)) }, "一時 dir を使っているプロセスがある"},
		"前の周の出力が消えている":      {func(f *fixture, w *work) { must(f.t, os.RemoveAll(w.Hold)) }, "前の周の出力が無い"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			_, w := f.finishedRun()
			tt.prepare(f, w)
			f.resume(RCError)
			f.ran()
			f.contains("標準エラー", f.err.String(), tt.want)
		})
	}
}

func TestInterruptStopsCodexAndCanBeResumed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.script("s1", "run.sh", `echo $$ > "$s/pid"; exec tail -f /dev/null`)
	ctx, cancel := context.WithCancel(testwait.ChildContext(t))
	defer cancel()
	rc := make(chan int, 1)
	go func() { rc <- Run(ctx, f.env, []string{"-C", f.repo}) }()
	testwait.Until(t, "s1 が動き始める", func() bool { return f.called("s1", "pid") != "" })
	pid, err := strconv.Atoi(strings.TrimSpace(f.called("s1", "pid")))
	must(t, err)
	cancel()
	if got := testwait.Recv(t, "run が終わる", rc); got == RCOK {
		t.Errorf("中断したのに rc=%d", got)
	}
	if err := syscall.Kill(pid, 0); err == nil {
		t.Errorf("周の codex (pid %d) が残っている", pid)
	}
	f.contains("標準エラー", f.err.String(), "codex-review run --resume "+f.runDir())

	must(t, os.Remove(filepath.Join(f.fake, "s1", "run.sh")))
	f.resume(RCOK)
}

// 中断した run は報告を出さないので、残ったプロセスはその場で知らせる。
func TestProcessLeftByAnInterruptedExperimentIsNamed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.script("m1", "run.sh", leaveProcess+`; echo $$ > "$s/pid"; exec tail -f /dev/null`)
	f.killsLeft()
	ctx, cancel := context.WithCancel(testwait.ChildContext(t))
	defer cancel()
	rc := make(chan int, 1)
	go func() { rc <- Run(ctx, f.env, []string{"-C", f.repo}) }()
	testwait.Until(t, "m1 がプロセスを残す", func() bool { return f.called("m1", "pid") != "" && f.called("", "left.pid") != "" })
	cancel()
	testwait.Recv(t, "run が終わる", rc)
	f.contains("標準エラー", f.err.String(), "🚨 m1 が起こして止めなかったプロセスが残っている:\n", " tail -f "+f.env.LabTmp+"/")
}

func TestNothingRunsWhenCodexCannotRunCommands(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.says("ping", "コマンドは実行できませんでした。")
	f.script("ping", "run.sh", ":")
	f.review(RCNotStarted, nil)
	f.ran()
	f.contains("標準エラー", f.err.String(), "疎通確認が通らない", "コマンドを実行できていない")
	f.lacks("原因の分からない失敗", f.err.String(), "xattr")

	installed := filepath.Dir(f.env.Codex)
	link := filepath.Join(t.TempDir(), "codex")
	must(t, os.Symlink(f.env.Codex, link))
	f.env.Codex = link
	f.script("ping", "log", "ERROR codex_core::tools::router: error=gRPC code-mode host timed out waiting for session opening response\n")
	f.review(RCNotStarted, nil)
	f.contains("標準エラー", f.err.String(), "xattr -l "+filepath.Join(installed, "codex-code-mode-host"))
}

func TestQuotaIsCheckedBeforeAnythingRuns(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	ratelimit := filepath.Join(f.env.Root, "bin", "ratelimit")
	f.tool(ratelimit, `echo "codex 5h 91%"; exit 1`)
	f.review(RCNotStarted, nil)
	f.ran()
	f.contains("標準エラー", f.err.String(), "codex 5h 91%")

	f.review(RCOK, []string{"--force"})

	f.tool(ratelimit, `echo "読めない" >&2; exit 3`)
	f.review(RCOK, nil)
	f.contains("標準エラー", f.err.String(), "codex の枠を読めない")
}

func TestNoChange(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.review(RCNotStarted, nil)
	f.ran()
	f.contains("標準エラー", f.err.String(), "対象の差分が空")

	f.write("README.md", "y\n")
	f.review(RCNotStarted, nil)
	f.ran()
	f.contains("標準エラー", f.err.String(), "製品コードの変更が無い")
}

func TestDryRunShowsTheDiffWithoutCodex(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.change()
	f.tool(f.env.tool("ratelimit"), "exit 1") // 枠を使わないので、枠を超えていても出せる
	f.review(RCOK, []string{"--dry-run"}, "対象: 未コミットの変更 (通常・検出 2 本)\n製品コード 2 ファイル 4 行\n差分: ", "codex-review: 未コミットの変更の写し\n")
	f.ran()
	if dirs, _ := filepath.Glob(filepath.Join(filepath.Dir(f.repo), "out")); len(dirs) > 0 {
		t.Errorf("run の置き場を作った: %v", dirs)
	}
	_, after, _ := strings.Cut(f.out.String(), "\n差分: git -C "+f.repo+" ")
	f.contains("出したコマンドの差分", f.git(strings.Fields(firstLine(after))...), "+func A() int { return 2 }")

	f.review(RCOK, []string{"--dry-run", "--label-only"}, "(通常・簡易・1 本)")
	f.git("commit", "-q", "-a", "-m", "直す")
	f.review(RCNotStarted, []string{"--dry-run"})
	f.review(RCOK, []string{"--dry-run", "HEAD"}, " t 直す\n")
	f.lacks("HEAD だけの commit の一覧", f.out.String(), " t 最初")
	f.review(RCOK, []string{"--dry-run", f.git("rev-list", "--max-parents=0", "HEAD")}, " t 最初\n")
}

func TestMutationIsSkippedOnlyForAReason(t *testing.T) {
	t.Parallel()
	t.Run("呼び出し側が理由を渡した", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.standard()
		f.review(RCOK, []string{"--no-mutate", "実機が無いと走らない"}, "変異の検査は回していない: 実機が無いと走らない")
		f.ran("s1", "s2", "e1a", "e1b")
	})
	t.Run("前の回のテストの不足を直した回も、製品コードに変異を当て直す", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		first := f.git("rev-parse", "HEAD")
		prev := first + ".." + f.commit("a.go", "package x // 見た\n")
		f.write("a_test.go", "package x // 境界の assert\n")
		f.says("k2s1", body(nil, nil, []string{"- a.go: 候補なし"}))
		f.says("k2s2", body(nil, nil, []string{"- a.go: 候補なし"}))
		f.says("k2m1", quietMutation())
		notes := filepath.Join(filepath.Dir(f.repo), "notes")
		must(t, os.WriteFile(notes, []byte("- [m1-1] 直した: a_test.go に境界の assert を足した"), 0o600))
		f.review(RCOK, []string{"--round", "2", "--prev", prev, "--notes", notes})
		f.ran("k2s1", "k2s2", "k2m1")
		f.contains("k2m1 のプロンプト", f.called("k2m1", "prompt"), "a_test.go に境界の assert を足した")
	})
	t.Run("何も試していない変異は欠けに数える", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.standard()
		for _, out := range []string{body(nil, nil, nil), "### 当てた変異\n- F (a.go:1) / - / - / 試していない\n\n" + body(nil, nil, nil)} {
			f.says("m1", out)
			f.review(RCPartial, nil, "m1: 空振り (変異を 1 つも試していない)")
		}
	})
}

func TestStrongerModelReadsEverythingAtTheEnd(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.says("sol", body(nil, []string{"- [s1-1] 却下 / b.go:3 が防ぐ"}, seenAll))
	f.script("m1", "run.sh", "ended e1 2") // 変異の周が最後に終わっても、それを待ってから読ませる
	f.review(RCOK, []string{"--sol"}, "e1a 確定 (実験) → sol 却下")
	for _, r := range []string{"m1", "e1a", "e1b"} {
		f.before("end "+r, "start sol")
		f.contains("sol のプロンプト", f.called("sol", "prompt"), "/"+r+"/review.out.md\n")
	}
	f.contains("sol の引数", f.called("sol", "args"), "\n-m\ngpt-6.2-sol\n", "\n--effort\nhigh\n")
}

func TestStrongerModelThatReadNothingIsReported(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.says("sol", body(nil, nil, nil))
	f.review(RCPartial, []string{"--sol"}, "sol: 空振り (変更したファイルを 1 つも読んでいない)")
	// 最後の周なので、読んだだけの項目をほかの周が確かめていない
	for _, it := range []string{item("sol-1", "a.go:1"), "- [sol-1] a.go:1 / x / P1 / 確定 (実験) / 読んだだけ"} {
		f.says("sol", body([]string{it}, nil, seenAll))
		f.review(RCPartial, []string{"--sol"}, "裏取りの周の判定が無い項目: [sol-1]")
	}
}

func TestLabelOnlyIsOneRound(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.change()
	f.says("light", "文言だけ: はい\n\n指摘なし")
	f.review(RCOK, []string{"--label-only"}, "文言だけ: はい\n\n指摘なし\n", "片付ける")
	f.ran("light")

	f.says("light", "**文言だけ: いいえ** (a.go:3)")
	f.review(RCOK, []string{"--label-only"})
	for _, unfinished := range []string{"これから差分を読む", "文言だけ: 未確認", "1 行目に「文言だけ: はい」と書くために、これから差分を読む"} {
		f.says("light", unfinished)
		f.review(RCPartial, []string{"--label-only"}, "🚨 「文言だけ: はい / いいえ」の行が無い")
	}

	f.script("light", "rc", "124")
	f.review(RCError, []string{"--label-only"}, "失敗: s1: 時間切れ (20 分で打ち切った)")
	f.usageLimit("light")
	f.review(RCLimited, []string{"--label-only"}, "失敗: s1: 枠切れ")
}

func TestRoundNumberIsInEveryName(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	for _, r := range []string{"s1", "s2", "m1", "e1a", "e1b"} {
		b := strings.NewReplacer("[s1-1]", "[k2s1-1]", "[s2-1]", "[k2s2-1]").Replace(f.called(r, "out"))
		f.says("k2"+r, b)
	}
	f.review(RCOK, []string{"--round", "2"}, "[k2s1-1]", "k2s1 指摘 → k2e1a 確定 (実験)")
	f.ran("k2s1", "k2s2", "k2m1", "k2e1a", "k2e1b")
	// 置き場の名前には付けない (呼び出し側の skill が、回によらず同じ名前で引く)
	f.contains("e1a の本文", f.roundFile("e1a", outFile), "[k2s1-1]")
}

func TestLastLineOfTheReportStartsTheNextRound(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	next := func() string {
		f.t.Helper()
		lines := strings.Split(strings.TrimSpace(f.out.String()), "\n")
		flags, ok := strings.CutPrefix(lines[len(lines)-1], nextRoundLine)
		if !ok {
			t.Fatalf("報告の最後の行 = %q", lines[len(lines)-1])
		}
		return flags
	}
	f.review(RCOK, nil)
	first := next()

	f.write("a.go", "package x\n\nfunc A() int { return 3 }\n")
	f.says("k2s1", body(nil, nil, []string{"- a.go: 候補なし"}))
	f.says("k2m1", quietMutation())
	f.review(RCOK, append(strings.Fields(first), "--only-fixes"), "前の回のレビューの指摘を直した差分")
	_, cmd, _ := strings.Cut(f.called("k2s1", "prompt"), "と `git diff ")
	cmd, _, _ = strings.Cut(cmd, "`")
	diff := f.git(append([]string{"diff"}, strings.Fields(cmd)...)...)
	f.contains("2 回目に見た差分", diff, "-func A() int { return 2 }", "+func A() int { return 3 }")
	f.lacks("2 回目に見た差分", diff, "func B()")
	if second, head := next(), f.git("rev-parse", "HEAD"); !strings.HasPrefix(second, "--round 3 --prev "+head+"..") || second == first {
		t.Errorf("3 回目に渡す指定 = %q (始点は %s のまま)", second, head)
	}
}

func TestUnbrokenClaimsArePrintedWhereTheReportUsesThem(t *testing.T) {
	t.Parallel()
	unbroken := strings.Replace(body([]string{item("s1-1", "a.go:3")}, nil, seenAll), "### 壊せなかった箇所\nなし", "### 壊せなかった箇所\n- 並行に呼んでも壊れない", 1)
	f := newFixture(t)
	f.standard()
	f.says("s1", unbroken)
	f.review(RCOK, []string{"--detect", "2"})
	f.lacks("標準出力", f.out.String(), "並行に呼んでも壊れない")
	b, err := os.ReadFile(filepath.Join(f.runDir(), ledgerFile))
	must(t, err)
	f.contains(ledgerFile, string(b), "並行に呼んでも壊れない")

	f.review(RCOK, []string{"--detect", "2", "--adversarial"}, "並行に呼んでも壊れない")
	notes := filepath.Join(filepath.Dir(f.repo), "notes.md")
	must(t, os.WriteFile(notes, []byte("- [s1-9] a.go:3 / 直した"), 0o600))
	f.says("k2s1", strings.ReplaceAll(unbroken, "[s1-1]", "[k2s1-1]"))
	f.review(RCPartial, []string{"--detect", "2", "--round", "2", "--notes", notes}, "並行に呼んでも壊れない")
}

type historyLine struct {
	Repo   string
	Files  int
	Rounds []struct {
		Name          string
		Tokens, Items int
		Reused        bool
	}
}

// history は、この fixture の repo の、所要の記録の行。
func (f *fixture) history() []historyLine {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("XDG_STATE_HOME"), "codex-review", "history.jsonl"))
	must(f.t, err)
	var out []historyLine
	for line := range strings.Lines(string(b)) {
		var h historyLine
		must(f.t, json.Unmarshal([]byte(line), &h))
		if h.Repo == f.repo {
			out = append(out, h)
		}
	}
	return out
}

func TestHistoryRecordsEachRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.review(RCOK, nil)
	h := f.history()
	if len(h) != 1 || len(h[0].Rounds) != 5 || h[0].Files != 2 {
		t.Fatalf("記録 = %+v", h)
	}
	if r := h[0].Rounds[0]; r.Name != "s1" || r.Tokens != 12345 || r.Items != 1 || r.Reused {
		t.Errorf("s1 の記録 = %+v", r)
	}
}
