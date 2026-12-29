package review

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"codexreview/ledger"
)

// codex は、標準エラーにトークンの合計を、標準出力に最後の応答を出す。log には両方がこの順で入る。
const logTail = "codex\n応答の写し\ntokens used\n198,751\n応答\n- 1 行目\n- 2 行目\n"

func TestTokensUsed(t *testing.T) {
	t.Parallel()
	for log, want := range map[string]int{
		logTail:                                198751,
		"tokens used\n5\n" + logTail:           198751,
		"tokens used\n42\n":                    42,
		"tokens used: 7\n":                     0,
		"":                                     0,
		"tokens used\n99999999999999999999\n応": 0,
	} {
		if got := tokensUsed([]byte(log)); got != want {
			t.Errorf("tokensUsed(%q) = %d、期待 = %d", log, got, want)
		}
	}
}

func TestSalvageTakesOnlyThisRoundsAnswer(t *testing.T) {
	t.Parallel()
	mine := body([]string{item("s1-1", "a.go:3")}, nil, seenAll)
	for name, tt := range map[string]struct{ out, log, want string }{
		"本文が log にだけある":   {"", "codex\n" + mine + "tokens used\n12\n", mine},
		"本文が在れば触らない":      {"本文", "codex\n" + mine, "本文"},
		"log に在るのは前の周のもの": {"", "cat e1/review.out.md\n" + body([]string{item("s2-1", "a.go:3")}, nil, nil), ""},
		"どこにも無い":          {"", "error\n", ""},
	} {
		dir := t.TempDir()
		if tt.out != "" {
			must(t, os.WriteFile(filepath.Join(dir, outFile), []byte(tt.out), 0o600))
		}
		must(t, salvage(dir, "s1", []byte(tt.log)))
		b, err := os.ReadFile(filepath.Join(dir, outFile))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if strings.TrimSpace(string(b)) != strings.TrimSpace(tt.want) {
			t.Errorf("%s: 本文 = %q", name, b)
		}
	}
}

func TestAssignKeepsAFileAndItsTestTogether(t *testing.T) {
	t.Parallel()
	of := func(locs ...string) []ledger.Item {
		var items []ledger.Item
		for i, loc := range locs {
			items = append(items, ledger.Item{ID: string(rune('a' + i)), Loc: loc})
		}
		return items
	}
	for name, tt := range map[string]struct {
		items    []ledger.Item
		parallel bool
		want     []string
	}{
		"分けない":               {of("x.go:1", "y.go:1"), false, []string{"ab"}},
		"1 つのファイルだけ":         {of("x.go:1", "x.go:9"), true, []string{"ab"}},
		"多いファイルと残り":          {of("x.go:1", "y.go:1", "x.go:2", "z.go:1", "x.go:3"), true, []string{"ace", "bd"}},
		"テストは、試すコードと同じ担当":    {of("dir/x.go:1", "dir/x_test.go:4", "y.go:1", "Tests/XTests.swift:1"), true, []string{"abd", "c"}},
		"場所の無い項目も、どれかの担当に入る": {of("", "x.go:1"), true, []string{"a", "b"}},
	} {
		var got []string
		for _, ids := range assign(tt.items, tt.parallel) {
			got = append(got, strings.Join(ids, ""))
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v、期待 = %v", name, got, tt.want)
		}
	}
}

func TestGoModules(t *testing.T) {
	t.Parallel()
	tree := t.TempDir()
	for _, d := range []string{"src/a/deep", "src/b", "docs"} {
		must(t, os.MkdirAll(filepath.Join(tree, d), 0o755))
	}
	must(t, os.WriteFile(filepath.Join(tree, "src/a/go.mod"), nil, 0o600))
	must(t, os.WriteFile(filepath.Join(tree, "src/b/go.mod"), nil, 0o600))
	if got := goModules(tree, []string{"src/a/deep/x.go", "src/a/y.go", "docs/z.md"}); !slices.Equal(got, []string{"src/a"}) {
		t.Errorf("module = %v", got)
	}
	must(t, os.WriteFile(filepath.Join(tree, "go.mod"), nil, 0o600))
	if got := goModules(tree, []string{"docs/z.md", "src/b/x.go"}); !slices.Equal(got, []string{".", "src/b"}) {
		t.Errorf("module = %v", got)
	}
}

func TestExperimentsStartWithTheirDependencies(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.script("e1a", "run.sh", `cat deps > "$s/saw"`)
	f.review(RCOK, []string{"--prepare", "echo 依存 > deps"})
	if got := f.called("e1a", "saw"); got != "依存\n" {
		t.Errorf("実験の周が見た依存 = %q", got)
	}
	f.lacks("実験の差分", f.roundFile("e1a", patchFile), "依存")
}

func TestGoModulesAreFetchedWithAndWithoutPrepare(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"--prepare", "true"}} {
		f := newFixture(t)
		f.write("go.mod", "この行は go.mod として読めない\n")
		f.git("add", "go.mod")
		f.git("commit", "-q", "-m", "module")
		f.standard()
		f.review(RCOK, args)
		f.contains("標準エラー", f.err.String(), "go.mod の依存を取れない")
	}
}

func TestFailedPreparationIsReportedAndReplacedByReading(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.says("v1a", body(nil, []string{"- [s1-1] 確定 / a.go:3"}, nil))
	f.says("v1b", body(nil, []string{"- [s2-1] 確定 / b.go:3"}, nil))
	f.review(RCPartial, []string{"--prepare", "echo 取れない >&2; exit 7"}, "m1: 見送り (実験の worktree を用意できない", "取れない", "v1b 確定")
	f.ran("s1", "s2", "v1a", "v1b")
}

// leaveProcess は、置き場のファイルを開いたままのプロセスを残す台本。runtimeout が子孫として止めないよう、親から切り離す。
const leaveProcess = `touch "$TMPDIR/keep"; perl -MPOSIX -e 'exit if fork; POSIX::setsid(); open F, ">", $ARGV[1]; print F $$; close F; exec "tail", "-f", $ARGV[0]' "$TMPDIR/keep" "$FAKE/left.pid" >/dev/null 2>&1`

// killsLeft は、leaveProcess が残したプロセスを、テストの終わりに止める。
func (f *fixture) killsLeft() {
	f.t.Helper()
	f.t.Cleanup(func() {
		pid, err := strconv.Atoi(f.called("", "left.pid"))
		must(f.t, err)
		must(f.t, syscall.Kill(pid, syscall.SIGKILL))
	})
}

func TestProcessLeftByAnExperimentIsNamed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.standard()
	f.script("e1a", "run.sh", leaveProcess)
	f.killsLeft()
	f.review(RCOK, nil, "### 残っているプロセス", " tail -f "+f.env.LabTmp+"/")
}
