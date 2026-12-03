package wtclean

// 判定に使う git の読み取り。🚨 ここには ref・作業ツリー・index を動かすコマンドを足さない (動かすのは clean.go だけ)。
// status は --no-optional-locks で走らせる (index を書き直さない)。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"pro-con/gitx"

	"subproc"
)

// worktree は `git worktree list --porcelain` の 1 個。
type worktree struct {
	Path       string
	Head       string
	Branch     string // 短い名前。detached なら空
	Locked     bool
	LockReason string
	Prunable   bool
}

func listWorktrees(ctx context.Context, repo string) ([]worktree, error) {
	out, _, err := gitx.Run(ctx, repo, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var wts []worktree
	var cur *worktree
	for _, f := range strings.Split(out, "\x00") {
		k, val, _ := strings.Cut(f, " ")
		switch k {
		case "worktree":
			wts = append(wts, worktree{Path: val})
			cur = &wts[len(wts)-1]
		case "HEAD":
			if cur != nil {
				cur.Head = val
			}
		case "branch":
			if cur != nil {
				cur.Branch = strings.TrimPrefix(val, "refs/heads/")
			}
		case "locked":
			if cur != nil {
				cur.Locked, cur.LockReason = true, val
			}
		case "prunable":
			if cur != nil {
				cur.Prunable = true
			}
		}
	}
	return wts, nil
}

// status は worktree を消すと失うもの: 未 commit の変更 (追跡していないファイルも)・git status に出ない変更の印・無視されたファイル。
type status struct {
	changes []string
	hidden  []string // skip-worktree / assume-unchanged の印 (sparse-checkout も付ける)。変更しても git status に出ない
	ignored []string // 無視されたファイルのうち、作り直せないもの (rebuildable でないもの。disposable なら tmp/ の下のものを除く)
	tmp     []string // 無視されたファイルのうち、worktree の直下の tmp/ の下のもの (disposable のときだけ。退避してから消す。issue 552)
}

// tmpDir は使い捨てとみなす無視されたファイルの置き場 (worktree の直下だけ。src/x/tmp/ は含めない)。
const tmpDir = "tmp"

func underTmp(rel string) bool {
	return rel == tmpDir || strings.HasPrefix(rel, tmpDir+string(filepath.Separator))
}

// readStatus は worktree の状態を読む。disposable なら worktree の直下の tmp/ の無視されたファイルを ignored ではなく tmp に分ける
// (repo の設定 disposable_tmp。🚨 tmp/ の外の .env 等と、無視されていない (追跡していない) tmp/ のファイルは今までどおり残す側)。
func readStatus(ctx context.Context, wt string, disposable bool) (status, error) {
	out, _, err := gitx.Run(ctx, wt, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored=matching")
	if err != nil {
		return status{}, err
	}
	var st status
	ents := strings.Split(out, "\x00")
	for i := 0; i < len(ents); i++ {
		e := ents[i]
		if len(e) < 4 {
			continue
		}
		xy, path := e[:2], e[3:]
		switch xy {
		case "!!":
			files, err := filesUnder(filepath.Join(wt, path))
			if err != nil {
				return status{}, err
			}
			for _, f := range files {
				switch rel := filepath.Join(path, f); {
				case rebuildable(wt, rel):
				case disposable && underTmp(rel):
					st.tmp = append(st.tmp, rel)
				default:
					st.ignored = append(st.ignored, rel)
				}
			}
		default:
			st.changes = append(st.changes, path)
			if xy[0] == 'R' || xy[0] == 'C' { // 名前を変えた・写した行は、次の欄が元の名前
				i++
			}
		}
	}
	ls, _, err := gitx.Run(ctx, wt, "--no-optional-locks", "ls-files", "-v", "-z")
	if err != nil {
		return status{}, err
	}
	for _, e := range strings.Split(ls, "\x00") {
		if len(e) < 3 {
			continue
		}
		if tag := e[0]; tag == 'S' || (tag >= 'a' && tag <= 'z') {
			st.hidden = append(st.hidden, e[2:])
		}
	}
	return st, nil
}

// rebuildable は、消しても作り直せる無視されたファイルか: bin/lib/go_autobuild.zsh の作業ファイル (.autobuild.*) と、
// .autobuild.built の隣に置いた実行ファイル (autobuild が作ったバイナリ)。それ以外 (tmp/ のレポート・.env・settings.local.json・
// 入れ子の repo の中身) は作り直せないとみなす (tmp/ は作り直せないが、使い捨てと決めた repo では退避してから消す。readStatus)。
func rebuildable(wt, rel string) bool {
	base := filepath.Base(rel)
	if strings.HasPrefix(base, ".autobuild.") {
		return true
	}
	full := filepath.Join(wt, rel)
	fi, err := os.Lstat(full)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 {
		return false
	}
	_, err = os.Lstat(filepath.Join(filepath.Dir(full), ".autobuild.built"))
	return err == nil
}

// filesUnder は p の下のファイル (ディレクトリでないもの。symlink も数える) を p からの相対で返す。p がファイルなら "." 。
// 空のディレクトリは数えない (git は無視された空の tmp/ も !! で出す。2026-09-26 の実物では 40 個中 34 個が空)。
func filesUnder(p string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(p, path)
			out = append(out, rel)
		}
		return nil
	})
	return out, err
}

func countMerges(ctx context.Context, repo, base, head string) (int, error) {
	out, _, err := gitx.Run(ctx, repo, "rev-list", "--count", "--merges", base+".."+head)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("git rev-list --count の出力を読めない: %q", out)
	}
	return n, nil
}

// comparePatches は base..head の commit を head..base の patch-id (git patch-id --verbatim) と比べ、
// 空白まで同じ patch が無いもの (missing) と、逆向きの patch (戻す commit) があるもの (reverted) の本数を返す。
// git cherry と同じ組を比べるが、🚨 git cherry の patch-id は空白の違いを落とすので、インデントだけ違う変更 (Python・YAML・Makefile では
// 中身の違い) を「同じ」と読む。こちらで空白まで比べ直す。中身の無い commit (空の commit) は比べる patch が無いので数えない。
// 戻す commit は、取り込んだ後に base が近くの行を変えると merge-tree が衝突して木で見られないので、patch で見る
// (head の中で自分を戻した commit も数えるので、そのときは残す側に倒れる)。戻す側は文脈の行を含めない (-U0): 取り込んだ後・戻す前に
// base が文脈の行を変えると、git revert の patch の文脈が元の逆向きと違う。同じファイルから同じ行を消した無関係な commit も戻す commit と読むが、残す側に倒れる
func comparePatches(ctx context.Context, repo, base, head string) (missing, reverted int, err error) {
	have, err := patchIDs(ctx, repo, head+".."+base)
	if err != nil {
		return 0, 0, err
	}
	want, err := patchIDs(ctx, repo, base+".."+head)
	if err != nil {
		return 0, 0, err
	}
	haveBare, err := patchIDs(ctx, repo, head+".."+base, "-U0")
	if err != nil {
		return 0, 0, err
	}
	// -R は見出しの a/ と b/ も入れ替える。patch-id は見出しのパスも数えるので、入れ替わった後に順向きと同じ a/ b/ になるよう逆に渡す
	undo, err := patchIDs(ctx, repo, base+".."+head, "-U0", "-R", "--src-prefix=b/", "--dst-prefix=a/")
	if err != nil {
		return 0, 0, err
	}
	for id := range want {
		if !have[id] {
			missing++
		}
	}
	for id := range undo {
		if haveBare[id] {
			reverted++
		}
	}
	return missing, reverted, nil
}

// patchIDs は範囲の merge でない commit の patch-id (--verbatim) の集合。diffOpts は git log に足す diff の形 (-U0・-R など)。
// diff の形は設定に左右されないよう固定する。
func patchIDs(ctx context.Context, repo, rng string, diffOpts ...string) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, gitx.Timeout)
	defer cancel()
	log := subproc.GitCommand(ctx, "-C", repo, "-c", "diff.noprefix=false", "-c", "diff.mnemonicPrefix=false", "log", "--no-merges", "-p",
		"--no-renames", "--no-color", "--no-ext-diff", "--no-textconv", "--full-index", "--format=commit %H")
	log.Args = append(append(log.Args, diffOpts...), rng, "--")
	pid := subproc.GitCommand(ctx, "-C", repo, "patch-id", "--verbatim")
	log.Env, pid.Env = gitx.Env(), gitx.Env()
	pipe, err := log.StdoutPipe()
	if err != nil {
		return nil, err
	}
	pid.Stdin = pipe
	var out bytes.Buffer
	pid.Stdout = &out
	if err := log.Start(); err != nil {
		return nil, err
	}
	if err := pid.Run(); err != nil {
		_ = log.Wait()
		return nil, fmt.Errorf("git patch-id: %w", err)
	}
	if err := log.Wait(); err != nil {
		return nil, fmt.Errorf("git log -p %s: %w", rng, err)
	}
	ids := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if id, _, ok := strings.Cut(l, " "); ok {
			ids[id] = true
		}
	}
	return ids, nil
}

// mergeChangesTree は head を base に重ねて (git merge-tree --write-tree) 木が base と変わるか。衝突したら木を比べられないので false。
// 重ねる木の object は repo に書かれる (参照されないので gc で消える)。
func mergeChangesTree(ctx context.Context, repo, base, head string) (bool, error) {
	out, rc, err := gitx.RunLazyFetch(ctx, repo, "merge-tree", "--write-tree", "--no-messages", base, head)
	if err != nil {
		return false, err
	}
	switch rc {
	case 0:
	case 1:
		return false, nil
	default:
		return false, fmt.Errorf("git merge-tree が rc=%d", rc)
	}
	baseTree, rc, err := gitx.Run(ctx, repo, "rev-parse", "--verify", "--quiet", base+"^{tree}")
	if err != nil {
		return false, err
	}
	if rc != 0 {
		return false, fmt.Errorf("%s の木を読めない (rc=%d)", base, rc)
	}
	merged, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	if merged == "" {
		return false, errors.New("git merge-tree が木を返さない")
	}
	return merged != strings.TrimSpace(baseTree), nil
}

// cherry は `git cherry base head` の + (base に無い) と - (同じ patch が base にある) の本数。
func cherry(ctx context.Context, repo, base, head string) (plus, minus int, err error) {
	out, _, err := gitx.Run(ctx, repo, "cherry", base, head)
	if err != nil {
		return 0, 0, err
	}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		switch {
		case l == "":
		case strings.HasPrefix(l, "+ "):
			plus++
		case strings.HasPrefix(l, "- "):
			minus++
		default:
			return 0, 0, fmt.Errorf("git cherry の出力を読めない: %q", l)
		}
	}
	return plus, minus, nil
}

// claudeLockRe は Claude Code が `claude -w <name>` の session に掛ける lock の理由 (2.1.282 で実測 2026-09-26:
// "claude session pc-c-025 (pid 5442 start Fri Sep 25 14:15:38 2026)")。形が変わったら人が掛けた lock として残す側に倒れる。
var claudeLockRe = regexp.MustCompile(`^claude session (\S+) \(pid ([0-9]+) start [^)]*\)$`)

// claudeLock は、その worktree の名前で Claude Code が掛けた lock か。
func claudeLock(reason, name string) bool {
	m := claudeLockRe.FindStringSubmatch(reason)
	return m != nil && m[1] == name
}

// lockHolderAlive は lock の pid に claude のプロセスが居るか (居れば、lock を掛けた session がまだ居るかもしれないので残す)。
// pid は使い回されるので、居てもコマンドが claude でなければ別のプロセス。ps を読めなければ居る側に倒す。
func lockHolderAlive(reason string) bool {
	m := claudeLockRe.FindStringSubmatch(reason)
	if m == nil {
		return true
	}
	out, err := subproc.Command("ps", "-p", m[2], "-o", "command=").Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return strings.Contains(string(out), "claude")
	case errors.As(err, &exit) && exit.ExitCode() == 1 && strings.TrimSpace(string(out)) == "": // その pid のプロセスが無い
		return false
	}
	return true
}
