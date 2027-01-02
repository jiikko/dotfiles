package review

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"proctree/childrun"
	"regexp"
	"strconv"
	"strings"
	"subproc"
)

// File は変更した製品コードのファイル 1 つ。
type File struct {
	Path  string `json:"path"`
	Lines int    `json:"lines"` // 追加と削除の合計
}

// Target はレビューする変更。未コミットの変更も写しの commit にするので、どの対象も 2 つの commit の差で表せる。
type Target struct {
	Tree    string `json:"tree"`              // 変更のある checkout
	Repo    string `json:"repo"`              // worktree を足す・外す本体の checkout (Tree は、レビューの間に統合されて消えることがある)
	Label   string `json:"label"`             //
	Base    string `json:"base"`              // 始点。変更の全体の始まり
	From    string `json:"from"`              // この回に見る差分の始まり。直した差分に絞った回だけ Base と違う
	To      string `json:"to"`                // 見た木
	Commits string `json:"commits,omitempty"` // commit message を読むコマンド
	Files   []File `json:"files"`             // レビューする製品コード
	// Skipped は、差分にあるがレビューしないファイル (テスト・文書・バイナリ)。判定を誤ると見落としになるので、報告に出す
	Skipped []string `json:"skipped,omitempty"`
}

// ErrNoChange は、対象の差分が空のときの誤り。
var ErrNoChange = errors.New("対象の差分が空")

// ErrNoProduct は、差分はあるが製品コードが 1 つも変わっていないときの誤り。
var ErrNoProduct = errors.New("製品コードの変更が無い")

// ResolveTarget は指定から、見る差分を決める。
func (e Env) ResolveTarget(ctx context.Context, o Options) (Target, error) {
	tree, err := git(ctx, o.Dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return Target{}, err
	}
	t := Target{Tree: tree}
	if t.Repo, err = e.mainCheckout(ctx, tree); err != nil {
		return t, err
	}
	if err := e.resolveRange(ctx, &t, o.Target); err != nil {
		return t, err
	}
	t.From = t.Base
	if o.Prev != "" {
		if err := usePrevious(ctx, &t, o); err != nil {
			return t, err
		}
	}
	if t.Files, t.Skipped, err = changedFiles(ctx, tree, t.From, t.To); err != nil {
		return t, err
	}
	if len(t.Files) == 0 {
		if len(t.Skipped) == 0 {
			return t, fmt.Errorf("%w (%s)", ErrNoChange, t.Label)
		}
		hint := ""
		if o.Round > 0 {
			hint = "。テストの不足を直した回なら、--only-fixes を外すか、対象を前の回に見た製品コードから始まる範囲にすると、変異を当て直す"
		}
		return t, fmt.Errorf("%w (%s)%s。%s", ErrNoProduct, t.Label, hint, t.skippedLine())
	}
	if o.OnlyFixes {
		if files, lines := t.extent(); files > maxFixFiles || lines > maxFixLines {
			return t, fmt.Errorf("直した差分に絞れない: 製品コードが %d 行・%d ファイルある (%d 行・%d ファイルまで)。--only-fixes を外すと、前の回に見た変更からの全体を見る",
				lines, files, maxFixLines, maxFixFiles)
		}
	}
	return t, nil
}

func (e Env) mainCheckout(ctx context.Context, tree string) (string, error) {
	repo, err := output(subproc.CommandContext(ctx, e.tool("main-checkout"), tree))
	if err == nil {
		return repo, nil
	}
	if childrun.WaitStatus(err) != 1 {
		return "", fmt.Errorf("本体の checkout を決められない: %w", err)
	}
	// bare の repo の worktree など、本体の checkout が決まらない形
	list, err := git(ctx, tree, "worktree", "list", "--porcelain")
	return strings.TrimPrefix(firstLine(list), "worktree "), err
}

// resolveRange は対象の始まりと終わりの commit を決める。
func (e Env) resolveRange(ctx context.Context, t *Target, spec string) error {
	if spec == "" {
		return e.resolveUncommitted(ctx, t)
	}
	if base, head, ok := strings.Cut(spec, ".."); ok {
		return resolveBetween(ctx, t, base, strings.TrimPrefix(head, "."))
	}
	sha, err := commitOf(ctx, t.Tree, spec)
	if err != nil {
		return fmt.Errorf("%w (重点観点は --focus で渡す)", err)
	}
	t.To = sha
	if t.Base, err = parentOf(ctx, t.Tree, sha); err != nil {
		return err
	}
	subject, err := git(ctx, t.Tree, "log", "-1", "--format=%h %s", sha)
	t.Label = "commit " + subject
	t.Commits = "git log -1 --format=%B " + sha
	return err
}

func resolveBetween(ctx context.Context, t *Target, base, head string) error {
	if base == "" {
		return errors.New("範囲の始まりが無い (<始まり>..<終わり>)")
	}
	from, err := commitOf(ctx, t.Tree, base)
	if err != nil {
		return err
	}
	if head == "" {
		head = "HEAD"
	}
	if t.To, err = commitOf(ctx, t.Tree, head); err != nil {
		return err
	}
	if t.Base, err = git(ctx, t.Tree, "merge-base", from, t.To); err != nil {
		return err
	}
	t.Label = fmt.Sprintf("%s..%s の差分", base, head)
	t.Commits = fmt.Sprintf("git log --reverse %s..%s", t.Base, t.To)
	return nil
}

func (e Env) resolveUncommitted(ctx context.Context, t *Target) error {
	t.Label = "未コミットの変更"
	head, err := commitOf(ctx, t.Tree, "HEAD")
	if err != nil {
		if t.Base, err = emptyTree(ctx, t.Tree); err != nil { // まだ commit の無い repo
			return err
		}
	} else {
		t.Base = head
	}
	e.warnDirtySubmodules(ctx, t.Tree)
	t.To, err = e.snapshot(ctx, t.Tree, head)
	return err
}

// commitOf は rev を commit の sha にする。
func commitOf(ctx context.Context, tree, rev string) (string, error) {
	sha, err := git(ctx, tree, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("%q は commit として読めない", rev)
	}
	return sha, nil
}

// parentOf は 1 つ目の親の sha。最初の commit なら空の tree。
func parentOf(ctx context.Context, tree, sha string) (string, error) {
	if parent, err := commitOf(ctx, tree, sha+"^1"); err == nil {
		return parent, nil
	}
	raw, err := git(ctx, tree, "cat-file", "-p", sha)
	if err != nil {
		return "", err
	}
	header, _, _ := strings.Cut(raw, "\n\n")
	if strings.Contains(header, "\nparent ") {
		return "", fmt.Errorf("%s の親の commit が手元に無い (浅い clone)。git fetch --deepen で取ってから回す", sha)
	}
	return emptyTree(ctx, tree)
}

func emptyTree(ctx context.Context, tree string) (string, error) {
	return git(ctx, tree, "hash-object", "-t", "tree", "/dev/null")
}

// snapshot は未コミットの変更を commit にする。対象の checkout の index もファイルも変えず、どの branch からも参照されない。
// 未追跡のファイルも入れる。ただし tmp/ は、ignore していない repo でも入れない (ほかのレビューの出力が並ぶ)。
func (e Env) snapshot(ctx context.Context, tree, head string) (string, error) {
	dir, err := os.MkdirTemp(e.PrivateTmp, "codex-review-index.")
	if err != nil {
		return "", err
	}
	index := filepath.Join(dir, "index")
	defer func() { // 自分で作った 2 つだけを消す
		_ = os.Remove(index)
		_ = os.Remove(dir)
	}()
	// 空の index からではなく写しから始める: `git add -f` で足した ignore 対象のファイルが漏れる
	if err := copyIndex(ctx, tree, index); err != nil {
		return "", err
	}
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := gitEnv(ctx, tree, env, "", "add", "-u"); err != nil {
		return "", err
	}
	untracked, err := gitEnv(ctx, tree, env, "", "ls-files", "-z", "--others", "--exclude-standard", "--", ":!:tmp/")
	if err != nil {
		return "", err
	}
	if untracked != "" {
		if _, err := gitEnv(ctx, tree, env, untracked, "update-index", "-z", "--add", "--stdin"); err != nil {
			return "", err
		}
	}
	snap, err := gitEnv(ctx, tree, env, "", "write-tree")
	if err != nil {
		return "", err
	}
	args := []string{"commit-tree", "--no-gpg-sign", snap, "-m", "codex-review: 未コミットの変更の写し"}
	if head != "" {
		args = append(args, "-p", head)
	}
	return gitEnv(ctx, tree, botIdent, "", args...)
}

// copyIndex は index を時刻ごと写す。時刻が新しくなると、直前に書き換えたファイルを git が「変わっていない」と読むことがある。
func copyIndex(ctx context.Context, tree, dst string) error {
	src, err := git(ctx, tree, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return err
	}
	st, err := os.Stat(src)
	if errors.Is(err, os.ErrNotExist) {
		return nil // まだ何も add していない repo
	}
	if err != nil {
		return err
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		return err
	}
	return os.Chtimes(dst, st.ModTime(), st.ModTime())
}

// warnDirtySubmodules は、写しに入らない変更 (submodule の中の未コミットの変更) があることを知らせる。
func (e Env) warnDirtySubmodules(ctx context.Context, tree string) {
	out, err := git(ctx, tree, "status", "--porcelain=v2", "--ignore-submodules=none")
	if err != nil {
		e.logf("🚨 submodule の状態を読めない: %v", err)
		return
	}
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		if len(f) > 2 && f[0] != "?" && strings.HasPrefix(f[2], "S") && strings.ContainsAny(f[2], "MU") {
			e.logf("🚨 submodule %s の中の未コミットの変更は見ない (中の repo を対象にして別に回す)", f[len(f)-1])
		}
	}
}

// usePrevious は前の回の続きとして見る差分を決める。
func usePrevious(ctx context.Context, t *Target, o Options) error {
	first, seen, ok := strings.Cut(o.Prev, "..")
	if !ok || first == "" || seen == "" {
		return fmt.Errorf("--prev は <前の回の始点>..<前の回の見た木>: %s", o.Prev)
	}
	for _, sha := range []string{first, seen} {
		if _, err := git(ctx, t.Tree, "cat-file", "-e", sha+"^{tree}"); err != nil {
			return fmt.Errorf("前の回の %s が手元に無い (git の gc が消した)。--prev と --only-fixes を外して、変更の全体を見る", sha)
		}
	}
	// 前の回の始点より前へ対象が広がっていると、まだ誰も見ていない commit が、絞った差分にも前の回の差分にも入らない。
	// 始点が commit でないのは、最初の commit から見た回 (空の tree) だけで、それより前へは広がらない
	if _, err := commitOf(ctx, t.Tree, first); err == nil {
		if _, err := git(ctx, t.Tree, "merge-base", "--is-ancestor", first, t.Base); err != nil {
			return fmt.Errorf("前の回の始点 %s は、今回の始点 %s の祖先ではない。--prev と --only-fixes を外して、変更の全体を見る", first, t.Base)
		}
	}
	t.Base, t.From = first, first
	fixes, skipped, err := changedFiles(ctx, t.Tree, seen, t.To)
	if err != nil {
		return err
	}
	unchanged := len(fixes)+len(skipped) == 0
	switch {
	case o.OnlyFixes && unchanged:
		return fmt.Errorf("%w: 対象の終わりが、前の回に見た木と同じ (直しが未コミットなら対象を書かない。commit したなら、直しの commit を終わりにする)", ErrNoChange)
	case o.OnlyFixes:
		t.From = seen
		t.Label = "前の回のレビューの指摘を直した差分"
	case unchanged:
		t.Label = "前の回に見た変更 (その後の直しは入っていない)"
	default:
		t.Label = "前の回に見た変更と、その後の直しを合わせた差分"
	}
	t.Commits = "git log --reverse " + commitRange(ctx, t.Tree, first, t.To)
	return nil
}

// changedFiles は 2 つの木の差のファイルを、製品コードと、それ以外に分ける。改名は新しい名前の 1 つに数える。
func changedFiles(ctx context.Context, tree, from, to string) (files []File, skipped []string, err error) {
	out, err := git(ctx, tree, "diff", "--numstat", "-z", "-M", "--no-ext-diff", "--no-textconv", from, to)
	if err != nil {
		return nil, nil, err
	}
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i < len(fields) && fields[i] != ""; i++ {
		stat := strings.SplitN(fields[i], "\t", 3)
		if len(stat) != 3 {
			return nil, nil, fmt.Errorf("git diff --numstat の行を読めない: %q", fields[i])
		}
		p, product := stat[2], false
		if p == "" { // 改名: 「増\t減\t」の後に、古い名前と新しい名前が続く
			if i+2 >= len(fields) {
				return nil, nil, fmt.Errorf("git diff --numstat の改名の行を読めない: %q", fields[i])
			}
			p, product = fields[i+2], isProduct(fields[i+1]) // テストや文書の名前へ移した製品コードは、消えたことを見る
			i += 2
		}
		added, errA := strconv.Atoi(stat[0])
		deleted, errD := strconv.Atoi(stat[1])
		binary := errA != nil || errD != nil // 「-\t-」
		if binary || !product && !isProduct(p) {
			skipped = append(skipped, p)
			continue
		}
		files = append(files, File{Path: p, Lines: added + deleted})
	}
	return files, skipped, nil
}

var (
	testDirRe  = regexp.MustCompile(`(?i)(^|/)(tests?|spec|__tests__|testdata|fixtures?|e2e)/`)
	testFileRe = regexp.MustCompile(`(?i)[._]test\.[a-z]+$|_spec\.[a-z]+$|\.spec\.[a-z]+$|(^|/)test_[^/]*$|\.bats$|\.snap$`)
	// Swift / Java などの FooTests.swift。大文字の T に限る (latest.go を拾わない)
	testNameRe = regexp.MustCompile(`Tests?\.(swift|java|kt|cs|m|mm)$|(^|/)[^/]*Tests/`)
	// scripts/ と bin/ の test_* は、テストを回す道具の本体
	testToolRe = regexp.MustCompile(`(^|/)(scripts|bin)/([^/]+/)*test_[^/]*$`)
	// 🚨 外したファイルは誰も見ないので、迷うものは文書に数えない。.txt は、埋め込む語の一覧・設定・依存の定義にも使われるので、
	// docs/ の下と、決まった名前だけを文書とみなす
	docRe = regexp.MustCompile(`(?i)\.(md|mdx|markdown|rst|adoc)$|(^|/)docs?/.*\.txt$|(^|/)(LICENSE|CHANGELOG|README|NOTICE)(-[^/.]*)?(\.txt)?$`)
	// 文書の拡張子でも、道具や人がそのとおりに動く手順書は、製品コードに数える
	docCodeRe = regexp.MustCompile(`(^|/)(skills|agents|commands|rules|rules-checklists|[^/]*-rules\.d|references|_common)/|(^|/)(SKILL|CLAUDE|AGENTS?|[^/]*-rules)\.md$`)
)

func isTest(p string) bool {
	return testDirRe.MatchString(p) || testNameRe.MatchString(p) || testFileRe.MatchString(p) && !testToolRe.MatchString(p)
}

// isProduct は製品コード (テスト・文書ではない) か。
//
// dupscan の IsTestPath・scripts/test_scope.py の is_test・_claude/hooks/lib の TEST_PATH とは 1 つに寄せない。
// あちらは写しの報告・回すテストの選択・知らせの絞り込みに使い、それぞれの都合で範囲が変わる。ここが外したファイルは
// 誰もレビューしないので、あちらに合わせて範囲が広がると見落としになる。外したファイルを別の手段でも見るようになったら見直す
func isProduct(p string) bool {
	if isTest(p) {
		return false
	}
	return !docRe.MatchString(p) || docCodeRe.MatchString(p)
}

// 差分の大きさの区切り。🚨 どれも計測で決めた値ではないので、精度や所要の根拠に使わない。
const (
	maxFixLines, maxFixFiles = 600, 15 // 直した差分に絞れる上限
	largeLines, largeFiles   = 600, 15 // これを超えたら検出を 3 本にする
	smallLines, smallFiles   = 40, 2   // これ以下で、危険な領域に触れないなら 1 本
)

// extent はレビューする製品コードの大きさ。
func (t Target) extent() (files, lines int) {
	for _, f := range t.Files {
		lines += f.Lines
	}
	return len(t.Files), lines
}

func (t Target) size() string {
	files, lines := t.extent()
	return fmt.Sprintf("製品コード %d ファイル %d 行", files, lines)
}

// skippedLine は、レビューしないファイルの一覧の 1 行。無ければ空。件数で切らない: 判定の誤りに人が気づけるのは、この行だけ。
func (t Target) skippedLine() string {
	n := len(t.Skipped)
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("対象外 (テスト・文書・バイナリ) %d ファイル: %s", n, strings.Join(t.Skipped, "・"))
}

// log は変更の全体に入っている commit。未コミットの変更なら、その写しだけが出る。
func (t Target) log(ctx context.Context) (string, error) {
	return git(ctx, t.Tree, "log", "--reverse", "--format=  %h %an %s", commitRange(ctx, t.Tree, t.Base, t.To))
}

// commitRange は git log に渡す範囲。始点が空の tree (最初の commit から見る) なら、終わりだけを渡す。
func commitRange(ctx context.Context, tree, from, to string) string {
	if _, err := commitOf(ctx, tree, from); err != nil {
		return to
	}
	return from + ".." + to
}

func (t Target) paths() []string {
	out := make([]string, len(t.Files))
	for i, f := range t.Files {
		out[i] = f.Path
	}
	return out
}

// detectCount は検出の周の本数。
func detectCount(o Options, t Target) int {
	files, lines := t.extent()
	switch {
	case o.Detect > 0:
		return o.Detect
	case o.Mode != Normal || lines > largeLines || files > largeFiles:
		return maxDetect
	case (o.NotCritical || o.OnlyFixes) && lines <= smallLines && files <= smallFiles:
		return 1
	default:
		return 2
	}
}

// stem はファイルの名前から拡張子とテストの印を外したもの。テストと、それが試すコードを同じ組に入れるのに使う。
func stem(p string) string {
	b := path.Base(p)
	b, _, _ = strings.Cut(b, ".")
	low := strings.ToLower(b)
	for _, s := range []string{"_test", "_spec", "tests", "test"} {
		if t, ok := strings.CutSuffix(low, s); ok && t != "" {
			return t
		}
	}
	if t, ok := strings.CutPrefix(low, "test_"); ok && t != "" {
		return t
	}
	return low
}
