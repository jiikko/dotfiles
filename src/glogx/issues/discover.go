package issues

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"subproc"
	"sync"
)

// issue ディレクトリの探索。
//
// 実測 (このマシンの 6 箇所の issues/ ディレクトリ・計 405 ファイル) に基づく設計判断:
//
//   - 起点は git repo の toplevel。glogx は tmux popup から `-d '#{pane_current_path}'` で
//     起動されるため cwd は repo のサブディレクトリになりうる (nvim を開いていたペイン等)。
//     cwd 起点にすると「repo に issues があるのに viewer が空」という壊れ方をする
//   - 通常は深さ 1 まで掘る: root/issues の他に <sub>/issues を持つ repo が実在する
//     (DualNoteApp は root/issues に 3 件・macOS/issues に 102 件)。ただし issues/epic/<name>
//     だけは glogx の固定契約として 2 段目まで見る
//   - 名前が issues でも issue 管理でないディレクトリが実在する
//     (ubiregi-server/script/issues/19951 は権限 fixture の .yml 置き場)。
//     .md を 1 つも持たないディレクトリは対象外にする

// issueDirNames は issue ディレクトリとして認識するディレクトリ名。
var issueDirNames = map[string]bool{"issues": true, "issue": true}

// skipDirs は深さ 1 を掘るときに入らないディレクトリ (巨大・生成物・VCS)。
var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "Pods": true, "Carthage": true,
	"DerivedData": true, "build": true, ".build": true, "dist": true, "target": true,
	"tmp": true, ".venv": true, ".next": true, "coverage": true, ".terraform": true,
}

// ResolveRepoRoot は cwd を起点に git repo の toplevel を解決する。
// **repo root の解決はここが唯一の実装**。
//
// 🚨 **失敗時の値を返さない。** ok=false のとき何を使うかは呼び出し側が決める。
// 同じ問いに対して失敗時のセマンティクスが **3 通り**に割れうる (呼び出し側の事情):
//
//	open_workspace.go:repoRoot   → "."   (nvim を開く先。cwd では意図が違う)
//	worktree_status.go (インライン) → ""    (untracked プレビューが cwd 相対に落ちるだけ)
//	issues/discover.go:RepoRoot  → cwd   (git 管理外でも issues/ を探せるように)
//
// どれも呼び出し側の事情として正しいので、**分岐を呼び出し側へ返す**形にした
// (`_claude/rules/mutation-verify-new-tests.md`「同じ判定を 2 箇所で別実装していないか」)。
//
// 🚨 この関数が issues パッケージに在るのは歴史的な理由 (元の実装がここだった) で、
// main からも呼ぶ。パッケージを 1 つ増やすより**実装が 1 つであること**を優先した
// (main → issues の依存は browse_screens.go / issues_view.go に既に在り、新しい依存ではない)。
func ResolveRepoRoot(cwd string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), subproc.GitOpTimeout)
	defer cancel()
	// 🚨 subproc.CommandContext を使うこと (素の exec.CommandContext だと WaitDelay が抜ける)。
	// 下の Output() は os.Pipe と copy goroutine を作るので、ctx の deadline だけでは
	// 「子が残した孫がパイプを握って Wait が戻らない」形を防げない。
	cmd := subproc.GitCommand(ctx, "rev-parse", "--show-toplevel")
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	// 改行だけを外す (TrimSpace にしない: 末尾が空白のディレクトリ名を削って、在りもしない root を返す)
	if root := strings.TrimSuffix(string(out), "\n"); root != "" {
		RememberRepoRoot(cwd, root)
		return root, true
	}
	return "", false
}

// rootMemo は git が答えた toplevel (cwd → toplevel)。読むのは RepoRoot だけ: 走査は i を押すたび・外部の編集のたびに走り、
// git を 1 回起こす時間 (数〜20ms) がそのまま一覧が出るまでの時間になる。ResolveRepoRoot は毎回 git に聞く
// (status viewer は、破棄の前に中身が変わっていないかを確かめるパスの起点に使うので、覚えた値で済ませない)。
var rootMemo sync.Map

// RememberRepoRoot は git が cwd について答えた toplevel を覚える。別の用で git に聞いた呼び出し元が、同じ起動で得た答えを
// 渡すためにも使う (git log の見張り)。
func RememberRepoRoot(cwd, root string) { rootMemo.Store(cwd, root) }

// rememberedRoot は覚えた toplevel を、今も git の答えと同じだと言えるときだけ返す。cwd から上へ辿って最初に .git があるのが
// その toplevel でなければ (途中に init・submodule・worktree ができた、repo ごと消えた・移った)、覚えていないのと同じ。
func rememberedRoot(cwd string) (string, bool) {
	root, ok := rootMemo.Load(cwd)
	if !ok {
		return "", false
	}
	dir, err := filepath.EvalSymlinks(cwd) // git の答えは symlink を解いたパス
	if err != nil {
		return "", false
	}
	top := NearestCheckout(dir)
	return top, top != "" && top == root
}

// NearestCheckout は dir から上へ辿って最初に .git (フォルダか worktree のファイル) がある dir。無ければ ""。
//
// 🚨 git の答えの代わりにしない: .git が壊れているか、core.worktree・safe.directory で変わるかは見ない (ResolveRepoRoot)。
func NearestCheckout(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if d == filepath.Dir(d) {
			return ""
		}
	}
}

// WorktreeRoots は root と同じ repo の全 checkout (git worktree list) を返す。root は必ず含む。
// 取れない (git 管理外・git が失敗) ときは root だけ (パスジャンプの「repo の中」の範囲。filelink.go の
// LinkBase.Repos の doc)。
func WorktreeRoots(root string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), subproc.GitOpTimeout)
	defer cancel()
	cmd := subproc.GitCommand(ctx, "worktree", "list", "--porcelain")
	cmd.Dir = root
	out, err := cmd.Output()
	roots := []string{root}
	if err != nil {
		return roots
	}
	for line := range strings.Lines(string(out)) {
		if p, ok := strings.CutPrefix(strings.TrimRight(line, "\n"), "worktree "); ok && p != root {
			roots = append(roots, p)
		}
	}
	return roots
}

// RepoRoot は探索の起点を返す。git repo の toplevel を優先し、取れなければ cwd をそのまま
// 使う (git 管理外のディレクトリでも issues/ があれば見えるように)。
func RepoRoot(cwd string) string {
	if root, ok := rememberedRoot(cwd); ok {
		return root
	}
	if root, ok := ResolveRepoRoot(cwd); ok {
		return root
	}
	return cwd
}

// FindDirs は root 直下と root/*/ から issue ディレクトリを探して返す (name 昇順)。通常の
// 判定は深さ 1 だが、epic/<name>/ のみ 2 段目まで含める。
func FindDirs(root string) []string {
	found := make([]string, 0, 2)
	if dir := filepath.Join(root, "issues"); hasMarkdown(dir) {
		found = append(found, dir)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return found
	}
	for _, e := range entries {
		if !e.IsDir() || skipDirs[e.Name()] || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if issueDirNames[e.Name()] {
			if dir := filepath.Join(root, e.Name()); e.Name() != "issues" && hasMarkdown(dir) {
				found = append(found, dir)
			}
			continue
		}
		for name := range issueDirNames {
			dir := filepath.Join(root, e.Name(), name)
			if hasMarkdown(dir) {
				found = append(found, dir)
			}
		}
	}
	// map の走査順は不定なので並べ直す (タブ順・表示順が起動ごとに変わらないように)
	sort.Strings(found)
	return found
}

// hasMarkdown は dir が issue ディレクトリとして扱えるか (直下または直下のサブディレクトリに
// .md が 1 つでもあるか) を返す。全 issue が done/ に片付いた状態でも拾えるようサブ
// ディレクトリまで見る。
func hasMarkdown(dir string) bool {
	// 🚨 ディレクトリ自体が symlink なら対象外にする。ここは FindDirs が候補を採用するかの
	// 唯一のゲートなので、ファイル単位の symlink 拒否 (isIssueFile) だけでは塞げない穴を
	// ここで閉じる: `issues -> /Users/victim/Documents` を 1 本足した PR を checkout すると、
	// repo 外の .md が一覧・本文として読めてしまう (実機で再現確認済み)。
	// git は mode 120000 でディレクトリ symlink を表現できるので PR 経由で入ってくる。
	if fi, err := os.Lstat(dir); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	subdirs := make([]string, 0, 4)
	for _, e := range entries {
		if e.IsDir() {
			if !skipDirs[e.Name()] {
				subdirs = append(subdirs, e.Name())
			}
			continue
		}
		if isContentIssueFile(e) {
			return true
		}
	}
	for _, sub := range subdirs {
		if strings.EqualFold(sub, EpicDirName) {
			if hasEpicMarkdown(filepath.Join(dir, sub)) {
				return true
			}
			continue // epic/ 直下は hasEpicMarkdown が見た。1 段下として二度読みしない
		}
		subEntries, err := os.ReadDir(filepath.Join(dir, sub))
		if err != nil {
			continue
		}
		for _, e := range subEntries {
			if isContentIssueFile(e) {
				return true
			}
		}
	}
	return false
}

// hasEpicMarkdown は issueDir/epic/<name>/ の固定 2 段構造だけを調べる。任意深さを掘らないのは
// Scan と同じ契約を保ち、巨大な木や意図しない別管理データを拾わないため。
func hasEpicMarkdown(epicDir string) bool {
	entries, err := os.ReadDir(epicDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if isContentIssueFile(e) {
			return true
		}
		if !e.IsDir() {
			continue
		}
		groupEntries, err := os.ReadDir(filepath.Join(epicDir, e.Name()))
		if err != nil {
			continue
		}
		for _, ge := range groupEntries {
			if isContentIssueFile(ge) {
				return true
			}
			if !ge.IsDir() || skipDirs[ge.Name()] {
				continue
			}
			// 状態ディレクトリ (next / done / pending) も未知の名前 (= 迷子として読む) も、
			// Scan が中の md を拾う以上は発見の根拠にする (scanEpicDir と同じ集合を見る)
			childEntries, err := os.ReadDir(filepath.Join(epicDir, e.Name(), ge.Name()))
			if err != nil {
				continue
			}
			for _, ce := range childEntries {
				if isContentIssueFile(ce) {
					return true
				}
			}
		}
	}
	return false
}

func isContentIssueFile(e os.DirEntry) bool {
	return isIssueFile(e) && !metaFiles[strings.ToLower(e.Name())]
}

// isMarkdown は表示対象のファイル名か。実測では issue ファイルは 405/405 が .md で、
// .md 以外は audit-log (拡張子なし TSV) と .gitkeep だけだった。
//
// 🚨 走査で拾うかの判定には isIssueFile を使うこと (名前だけでは symlink を弾けない)。
func isMarkdown(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".md")
}

// isIssueFile は走査で issue として拾うエントリか。判定を DirEntry 受け取りに揃えてあるのは、
// 名前だけの判定 (isMarkdown) を直接使うと symlink チェックを書き忘れられるため。
//
// 🚨 symlink は必ず弾く: os.DirEntry.IsDir() は symlink に false を返すので、拡張子だけ見ると
// 通常ファイルとして通り、ReadBody の os.ReadFile がリンク先を辿って中身を本文として表示する。
// つまり PR に `issues/999-innocuous.md -> ~/.ssh/id_rsa` を 1 本入れておくだけで、その
// ブランチを checkout した人の画面にリンク先の中身が出る (実機で再現確認済み)。
// symlink 先を追う正当な用途は今のところ無いので、静かに無視する。
func isIssueFile(e os.DirEntry) bool {
	// 通常のファイルだけ (symlink・FIFO・デバイスは読まない。FIFO の .md を読むと LoadMeta が戻らず一覧が loading のまま)
	return e.Type().IsRegular() && isMarkdown(e.Name())
}
