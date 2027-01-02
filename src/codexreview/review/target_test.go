package review

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jiikko/dotfiles/src/testwait"
)

func (f *fixture) resolve(o Options) (Target, error) {
	f.t.Helper()
	o.Dir = f.repo
	return f.env.ResolveTarget(testwait.ChildContext(f.t), o)
}

func (f *fixture) target(o Options) Target {
	f.t.Helper()
	t, err := f.resolve(o)
	must(f.t, err)
	return t
}

func (f *fixture) refuses(o Options, want string) {
	f.t.Helper()
	if _, err := f.resolve(o); err == nil || !strings.Contains(err.Error(), want) {
		f.t.Errorf("誤り = %v、期待は %q を含む", err, want)
	}
}

func (f *fixture) commit(name, content string) string {
	f.t.Helper()
	f.write(name, content)
	f.git("add", "-A")
	f.git("commit", "-q", "-m", name+" を変える")
	return f.git("rev-parse", "HEAD")
}

func wantPaths(t *testing.T, got Target, want ...string) {
	t.Helper()
	paths := got.paths()
	slices.Sort(paths)
	slices.Sort(want)
	if !slices.Equal(paths, want) {
		t.Errorf("変更したファイル = %v、期待 = %v", paths, want)
	}
}

func TestUncommittedChangesAreSnapshotted(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("a.go", "package x // 直した\n")
	f.write("staged.go", "package x\n")
	f.git("add", "staged.go")
	f.write("new.go", "package x // 未追跡\n")
	f.write("ignored/x.go", "package x\n")
	f.write("ignored/forced.go", "package x\n")
	f.git("add", "-f", "ignored/forced.go")
	f.write("tmp/other-review.md", "別のレビューの出力\n")
	must(t, os.Remove(filepath.Join(f.repo, "b.go")))
	index, err := os.ReadFile(filepath.Join(f.repo, ".git/index"))
	must(t, err)
	before := f.git("status", "--porcelain", "--untracked-files=all", "--ignored")
	refs := f.git("for-each-ref")

	got := f.target(Options{})
	wantPaths(t, got, "a.go", "b.go", "staged.go", "new.go", "ignored/forced.go")
	if body := f.git("show", got.To+":new.go"); body != "package x // 未追跡" {
		t.Errorf("写しの new.go = %q", body)
	}
	if got.Base != f.git("rev-parse", "HEAD") || got.From != got.Base {
		t.Errorf("始点 = %s / %s", got.Base, got.From)
	}
	after, err := os.ReadFile(filepath.Join(f.repo, ".git/index"))
	must(t, err)
	if string(after) != string(index) || f.git("status", "--porcelain", "--untracked-files=all", "--ignored") != before {
		t.Error("対象の checkout の index か状態が変わった")
	}
	if f.git("for-each-ref") != refs {
		t.Error("対象の repo の ref が変わった")
	}
	if left, _ := filepath.Glob(filepath.Join(f.env.PrivateTmp, "*")); len(left) > 0 {
		t.Errorf("index の写しが残っている: %v", left)
	}
}

func TestUncommittedChangesBeforeTheFirstCommit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.repo = filepath.Join(filepath.Dir(f.repo), "fresh")
	must(t, os.Mkdir(f.repo, 0o755))
	f.git("init", "-q")
	f.write("a.go", "package x\n")
	wantPaths(t, f.target(Options{}), "a.go")
}

func TestCommitIsComparedWithItsFirstParent(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first := f.git("rev-parse", "HEAD")
	wantPaths(t, f.target(Options{Target: first}), "a.go", "b.go", ".gitignore")

	second := f.commit("a.go", "package x // 2\n")
	f.commit("b.go", "package x // 3\n")
	got := f.target(Options{Target: second})
	wantPaths(t, got, "a.go")
	if got.Base != first || got.To != second {
		t.Errorf("範囲 = %s..%s", got.Base, got.To)
	}

	f.git("switch", "-q", "-c", "side", first)
	f.commit("side.go", "package x\n")
	f.git("switch", "-q", "main")
	f.git("merge", "-q", "--no-ff", "-m", "side を入れる", "side")
	wantPaths(t, f.target(Options{Target: "HEAD"}), "side.go")
}

func TestShallowParentIsNotReadAsTheFirstCommit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	second := f.commit("a.go", "package x // 2\n")
	must(t, os.WriteFile(filepath.Join(f.repo, ".git/shallow"), []byte(second+"\n"), 0o644))
	f.refuses(Options{Target: second}, "浅い clone")
}

func TestRangeStartsAtTheMergeBase(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first := f.git("rev-parse", "HEAD")
	f.git("switch", "-q", "-c", "side")
	f.commit("side.go", "package x\n")
	f.git("switch", "-q", "main")
	f.commit("a.go", "package x // main だけの変更\n")
	f.git("switch", "-q", "side")
	for _, spec := range []string{"main..side", "main...side", "main.."} {
		got := f.target(Options{Target: spec})
		wantPaths(t, got, "side.go")
		if got.Base != first {
			t.Errorf("%s の始点 = %s、期待は merge-base の %s", spec, got.Base, first)
		}
	}
	f.refuses(Options{Target: "..side"}, "範囲の始まりが無い")
	f.refuses(Options{Target: "認証を見て"}, "重点観点は --focus")
	f.refuses(Options{Target: "main..main"}, "対象の差分が空")
	if _, err := f.resolve(Options{Target: "main..main"}); !errors.Is(err, ErrNoChange) {
		t.Errorf("差分が空の誤り = %v", err)
	}
}

func TestSecondRoundLooksAtTheFixes(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first := f.git("rev-parse", "HEAD")
	seen := f.commit("a.go", "package x // 見た\n")
	f.write("b.go", "package x // 直し\n")
	prev := first + ".." + seen

	whole := f.target(Options{Round: 2, Prev: prev})
	wantPaths(t, whole, "a.go", "b.go")
	fixes := f.target(Options{Round: 2, Prev: prev, OnlyFixes: true})
	wantPaths(t, fixes, "b.go")
	if fixes.Base != first || fixes.From != seen {
		t.Errorf("直した差分 = %s (始点 %s)", fixes.From, fixes.Base)
	}

	gone := strings.Repeat("0", 39) + "1"
	f.refuses(Options{Round: 2, Prev: first + ".." + gone, OnlyFixes: true}, "手元に無い")
	f.refuses(Options{Round: 2, Prev: first}, "--prev は")
	// 直しを含まない対象を渡した回
	f.refuses(Options{Round: 2, Target: seen, Prev: prev, OnlyFixes: true}, "前の回に見た木と同じ")
	if got := f.target(Options{Round: 2, Target: seen, Prev: prev}).Label; !strings.Contains(got, "直しは入っていない") {
		t.Errorf("対象の名前 = %q", got)
	}
	if strings.Contains(whole.Label, "入っていない") {
		t.Errorf("直しを含む回の対象の名前 = %q", whole.Label)
	}

	// 前の回の始点より前から始まる対象には、まだ誰も見ていない commit がある
	third := f.commit("b.go", "package x // 直し\n")
	f.refuses(Options{Round: 2, Target: first + ".." + third, Prev: seen + ".." + third, OnlyFixes: true}, "祖先ではない")
}

// 最初の commit を見た回の始点は、commit ではなく空の tree。
func TestSecondRoundAfterTheFirstCommit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first := f.target(Options{Target: "HEAD"})
	f.write("b.go", "package x // 直し\n")
	prev := first.Base + ".." + first.To
	wantPaths(t, f.target(Options{Round: 2, Prev: prev, OnlyFixes: true}), "b.go")
	whole := f.target(Options{Round: 2, Prev: prev})
	wantPaths(t, whole, "a.go", "b.go", ".gitignore")
	if want := "git log --reverse " + whole.To; whole.Commits != want {
		t.Errorf("commit message の読み方 = %q、期待 = %q", whole.Commits, want)
	}
}

func TestLargeFixesAreNotNarrowed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first := f.git("rev-parse", "HEAD")
	prev := first + ".." + f.commit("a.go", "package x // 見た\n")
	f.write("b.go", strings.Repeat("// 行\n", maxFixLines+1))
	f.refuses(Options{Round: 2, Prev: prev, OnlyFixes: true}, "直した差分に絞れない")
	f.target(Options{Round: 2, Prev: prev})
}

func TestWorktreeOfTheTargetIsNotWhereRoundsAreAdded(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	main := f.repo
	f.repo = filepath.Join(filepath.Dir(main), "side")
	f.gitIn(main, "worktree", "add", "-q", "--detach", f.repo)
	f.change()
	got := f.target(Options{})
	if got.Tree != f.repo || got.Repo != main {
		t.Errorf("変更のある checkout = %s、worktree を足す repo = %s", got.Tree, got.Repo)
	}
}

func TestWorktreeOfABareRepo(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	bare := filepath.Join(filepath.Dir(f.repo), "bare.git")
	f.git("init", "-q", "--bare", bare)
	f.git("push", "-q", bare, "main")
	f.repo = filepath.Join(filepath.Dir(bare), "side")
	f.gitIn(bare, "worktree", "add", "-q", "--detach", f.repo, "main")
	f.change()
	if got := f.target(Options{}); got.Repo != bare {
		t.Errorf("worktree を足す repo = %s", got.Repo)
	}
}

func TestDirtySubmoduleIsAnnounced(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	sub := filepath.Join(filepath.Dir(f.repo), "sub")
	must(t, os.Mkdir(sub, 0o755))
	f.gitIn(sub, "init", "-q")
	must(t, os.WriteFile(filepath.Join(sub, "x"), []byte("1\n"), 0o644))
	f.gitIn(sub, "add", "x")
	f.gitIn(sub, "commit", "-q", "-m", "x")
	f.git("-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "libs/sub")
	f.git("commit", "-q", "-m", "submodule")
	f.change()
	f.target(Options{})
	f.lacks("標準エラー", f.err.String(), "submodule")
	f.write("libs/sub/x", "2\n")
	f.target(Options{})
	f.contains("標準エラー", f.err.String(), "submodule libs/sub の中の未コミットの変更は見ない")
}

func TestChangedFilesAreClassified(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.commit("old.go", strings.Repeat("package x // 同じ中身\n", 20))
	f.git("mv", "old.go", "renamed.go")
	f.write("bin.dat", "\x00\x01\x00")
	f.write("a.go", "package x\n")
	got := f.target(Options{})
	want := map[string]File{
		"renamed.go": {Path: "renamed.go"},
		"a.go":       {Path: "a.go", Lines: 2},
	}
	if len(got.Files) != len(want) {
		t.Errorf("変更したファイル = %+v", got.Files)
	}
	for _, g := range got.Files {
		if g != want[g.Path] {
			t.Errorf("%+v、期待 = %+v", g, want[g.Path])
		}
	}
	if !slices.Equal(got.Skipped, []string{"bin.dat"}) {
		t.Errorf("対象外 = %v", got.Skipped)
	}
}

func TestOnlyProductCodeIsReviewed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	first := f.git("rev-parse", "HEAD")
	f.write("a_test.go", "package x // 境界の assert\n")
	f.write("README.md", "y\n")
	f.refuses(Options{}, "製品コードの変更が無い (未コミットの変更)。対象外 (テスト・文書・バイナリ) 2 ファイル: README.md・a_test.go")

	seen := f.commit("a.go", "package x // 見た\n")
	got := f.target(Options{Target: "HEAD"})
	wantPaths(t, got, "a.go")
	if !slices.Equal(got.Skipped, []string{"README.md", "a_test.go"}) {
		t.Errorf("対象外 = %v", got.Skipped)
	}

	// 前の回のテストの不足を直しただけの回
	f.write("a_test.go", "package x // 落ちるようにした\n")
	prev := first + ".." + seen
	f.refuses(Options{Round: 2, Prev: prev, OnlyFixes: true}, "--only-fixes を外すか")
	f.refuses(Options{Round: 2, Notes: "x"}, "前の回に見た製品コードから始まる範囲")
	whole := f.target(Options{Round: 2, Prev: prev})
	wantPaths(t, whole, "a.go")
	if strings.Contains(whole.Label, "入っていない") {
		t.Errorf("テストだけを直した回の対象の名前 = %q", whole.Label)
	}
}

func TestProductCodeRenamedToATestIsReviewed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.commit("limiter.go", strings.Repeat("package x // 同じ中身\n", 20))
	f.git("mv", "limiter.go", "limiter_test.go")
	wantPaths(t, f.target(Options{}), "limiter_test.go")
}

func TestIsProduct(t *testing.T) {
	t.Parallel()
	for p, want := range map[string]bool{
		"src/a.go": true, "bin/tool": true, "Makefile": true, "latest.go": true, "contest.py": true, "attestation/x.rb": true,
		"readme_parser.go": true, "src/license.ts": true, "changelog.py": true,
		"CMakeLists.txt": true, "requirements.txt": true, "requirements-dev.txt": true, "requirements/base.txt": true,
		"_claude/skills/x/SKILL.md": true, "_claude/rules/x.md": true, "CLAUDE.md": true,
		"src/a_test.go": false, "tests/x.sh": false, "spec/models/user_spec.rb": false, "app/x.test.ts": false, "app/x.spec.ts": false,
		"App/FooTests.swift": false, "AppTests/Helper.swift": false, "test_x.py": false, "x/testdata/skills/a.md": false, "x.snap": false,
		"README.md": false, "README": false, "LICENSE-MIT": false, "docs/x.md": false, "LICENSE": false, "LICENSE.txt": false, "docs/notes.txt": false, "scripts/foo_test.go": false,
		"data/words.txt": true, "robots.txt": true, "scripts/test_scope.py": true, "scripts/lib/test_result_line.py": true, "tests/scripts/test_x.sh": false,
		"_claude/issue-rules.md": true, "_claude/issue-rules.d/x.md": true, "_claude/rules-checklists/x.md": true, "_codex/AGENT.md": true, "_claude/rules-rationale/x.md": false,
	} {
		if got := isProduct(p); got != want {
			t.Errorf("isProduct(%q) = %v、期待 = %v", p, got, want)
		}
	}
}

func TestDetectCount(t *testing.T) {
	t.Parallel()
	files := func(n, lines int) Target {
		var tg Target
		for range n {
			tg.Files = append(tg.Files, File{Path: "a.go", Lines: lines / n})
		}
		return tg
	}
	for name, tt := range map[string]struct {
		o    Options
		t    Target
		want int
	}{
		"ふつうの差分":  {Options{Mode: Normal}, files(3, 300), 2},
		"行が多い":    {Options{Mode: Normal}, files(1, 601), 3},
		"上限ちょうど":  {Options{Mode: Normal}, files(1, 600), 2},
		"ファイルが多い": {Options{Mode: Normal}, files(16, 160), 3},
		"小さい":     {Options{Mode: Normal}, files(2, 40), 2},
		"小さく、危険な領域に触れない":   {Options{Mode: Normal, NotCritical: true}, files(2, 40), 1},
		"危険な領域に触れないが小さくない": {Options{Mode: Normal, NotCritical: true}, files(1, 41), 2},
		"小さい直しだけを見る回":      {Options{Mode: Normal, OnlyFixes: true}, files(2, 40), 1},
		"厳しめ":              {Options{Mode: Strict, NotCritical: true}, files(1, 1), 3},
		"敵対的":              {Options{Mode: Adversarial, NotCritical: true}, files(1, 1), 3},
		"本数の指定が優先":         {Options{Mode: Adversarial, Detect: 1}, files(1, 1), 1},
	} {
		if got := detectCount(tt.o, tt.t); got != tt.want {
			t.Errorf("%s: %d 本、期待 = %d", name, got, tt.want)
		}
	}
}
