package review

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"safefs"
	"slices"
	"strings"
	"subproc"
	"sync"
	"time"
)

// addWorktree は対象の木を取り出した worktree を作る。
// 🚨 本体の checkout に足す: 対象の worktree は、レビューの間に統合されて消えることがある。
func addWorktree(ctx context.Context, repo, dir, commit string) error {
	_, err := git(ctx, repo, "worktree", "add", "--quiet", "--detach", dir, commit)
	return err
}

// gitInside は使い捨ての worktree で git を打つ。書く周に .git を消されていると、git は上の dir を辿り、一時領域を中に含む
// 別の repo へ add や commit をするので、dir より上を探させない。
// .git が別の repo を指すものに差し替えられていないかは確かめない: 書く周の sandbox は、cwd の .git への書き込みも、cwd の改名も拒む
// (codex 0.180.0 で実測)。拒まなくなったら、指す先の gitdir ファイルが dir を指し返すかを先に照合する。
func gitInside(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	return gitEnv(ctx, dir, append([]string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(dir)}, env...), "", args...)
}

// removeWorktree は使い捨ての worktree を外す。中に残った変更は、どこからも参照されない commit にしてから外す
// (--force を使わない。最後の commit は git の gc が消すまで reflog の外から sha で戻せる)。
func removeWorktree(ctx context.Context, repo, dir string) error {
	if _, err := gitInside(ctx, dir, nil, "add", "-A"); err != nil {
		return err
	}
	if _, err := gitInside(ctx, dir, botIdent, "commit", "--quiet", "--allow-empty", "--no-gpg-sign", "-m", "codex-review の実験 (捨てる)"); err != nil {
		return err
	}
	_, err := git(ctx, repo, "worktree", "remove", dir)
	return err
}

// worktreesUnder は、repo に登録された worktree のうち dirs の下にあるもの。
func worktreesUnder(ctx context.Context, repo string, dirs []string) ([]string, error) {
	out, err := git(ctx, repo, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var found []string
	for f := range strings.SplitSeq(out, "\x00") {
		dir, ok := strings.CutPrefix(f, "worktree ")
		if ok && slices.ContainsFunc(dirs, func(d string) bool { return safefs.Within(dir, d) }) {
			found = append(found, dir)
		}
	}
	return found, nil
}

// lab は書く周が自由に書き換えてよい worktree と、その周の一時 dir。
type lab struct {
	dir  string // この周だけの dir (下の 2 つの親)
	tree string
	tmp  string
	base string // codex が書く前の木
}

// env は、sandbox の中で書ける場所 (worktree と tmp) へキャッシュの置き場を向ける。worktree の中に置くと、codex が書いたものと混ざる。
func (l *lab) env() []string {
	return append([]string{"TMPDIR=" + l.tmp, "XDG_CACHE_HOME=" + filepath.Join(l.tmp, "cache")}, l.goEnv()...)
}

// goEnv は GOMODCACHE を向けない。利用者の module のキャッシュへ足すのは、道具が sandbox の外で打つ go mod download だけで、
// 向けると、どの run も依存を最初から取り直す。
func (l *lab) goEnv() []string {
	return []string{"GOCACHE=" + filepath.Join(l.tmp, "go"), "GOTMPDIR=" + l.tmp, "GOFLAGS=-mod=mod"}
}

// labs は書く周の worktree を作る。
type labs struct {
	env  Env
	work *work

	mu     sync.Mutex // git worktree add を並べて打たない
	parent string
}

const prepareLimit = 20 * time.Minute

// make は name の周の worktree を作り、依存を揃え、codex が書く前の木を控える。sandbox の中はネットワークが無いので、
// 依存の取得はここで済ませる。
func (ls *labs) make(ctx context.Context, name string) (*lab, error) {
	l, err := ls.add(ctx, name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, prepareLimit)
	defer cancel()
	if err := ls.prepare(ctx, l); err != nil {
		return nil, err
	}
	if _, err := git(ctx, l.tree, "add", "-A"); err != nil {
		return nil, err
	}
	l.base, err = git(ctx, l.tree, "write-tree")
	return l, err
}

func (ls *labs) add(ctx context.Context, name string) (*lab, error) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	if ls.parent == "" {
		p, err := ls.work.tempDir(ls.env.LabTmp, tmpPrefix+".")
		if err != nil {
			return nil, err
		}
		ls.parent = p
	}
	dir := filepath.Join(ls.parent, name)
	l := &lab{dir: dir, tree: filepath.Join(dir, "x"), tmp: filepath.Join(dir, "t")}
	if err := os.MkdirAll(l.tmp, 0o700); err != nil {
		return nil, err
	}
	return l, addWorktree(ctx, ls.work.Target.Repo, l.tree, ls.work.Target.To)
}

// prepare は依存を取得する。--prepare があれば打ち、失敗したら周を起こさせない。変更したファイルの Go の module の依存は、
// どちらでも取り、失敗は知らせて続ける (キャッシュにあれば走る)。
func (ls *labs) prepare(ctx context.Context, l *lab) error {
	if p := ls.work.Options.Prepare; p != "" {
		cmd := subproc.CommandContext(ctx, "bash", "-c", p)
		cmd.Dir, cmd.Env = l.tree, append(os.Environ(), l.env()...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("--prepare が失敗した: %w: %s", err, tail(out, 500))
		}
	}
	for _, mod := range goModules(l.tree, ls.work.Target.paths()) {
		cmd := subproc.CommandContext(ctx, "go", "mod", "download")
		cmd.Dir, cmd.Env = filepath.Join(l.tree, mod), append(os.Environ(), l.goEnv()...)
		if out, err := cmd.CombinedOutput(); err != nil {
			ls.env.logf("🚨 %s の依存を取れない (%v)。実験でビルドが通らないことがある: %s", path.Join(mod, "go.mod"), err, tail(out, 300))
		}
	}
	return nil
}

func tail(b []byte, n int) string {
	return string(bytes.TrimSpace(bytes.ToValidUTF8(b[max(0, len(b)-n):], nil)))
}

// goModules は、files を含む Go の module の dir (tree からの相対)。
func goModules(tree string, files []string) []string {
	var mods []string
	for _, f := range files {
		for d := path.Dir(f); ; d = path.Dir(d) {
			if _, err := os.Stat(filepath.Join(tree, d, "go.mod")); err == nil {
				if !slices.Contains(mods, d) {
					mods = append(mods, d)
				}
				break
			}
			if d == "." {
				break
			}
		}
	}
	return mods
}

// collect は、codex が書いた差分と途中の記録を、周の置き場へ写す。worktree は clean が消すので、証拠はここに残す。
func (l *lab) collect(ctx context.Context, dst string) error {
	b, err := os.ReadFile(filepath.Join(l.tmp, progressFile))
	switch {
	case err == nil:
		if err := os.WriteFile(filepath.Join(dst, progressFile), b, 0o644); err != nil {
			return err
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	if _, err := gitInside(ctx, l.tree, nil, "add", "-A"); err != nil {
		return err
	}
	patch, err := gitInside(ctx, l.tree, nil, "diff", "--cached", "--binary", "--no-ext-diff", "--no-textconv", l.base)
	if err != nil {
		return err
	}
	if patch != "" {
		patch += "\n"
	}
	return os.WriteFile(filepath.Join(dst, patchFile), []byte(patch), 0o644)
}
