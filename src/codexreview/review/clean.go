package review

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"safefs"
	"strings"
)

// Clean は副命令 clean。run が作った worktree と一時 dir と、run の置き場を消す。
func Clean(ctx context.Context, e Env, args []string) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(e.Stdout, Usage)
		return RCOK
	}
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(e.Stderr, "codex-review clean: 使い方は clean <run の置き場>")
		return RCUsage
	}
	w, err := openWork(args[0])
	if err != nil {
		fmt.Fprintf(e.Stderr, "codex-review clean: %v\n", err)
		return RCError
	}
	defer w.release()
	if err := e.clean(ctx, w); err != nil {
		fmt.Fprintf(e.Stderr, "codex-review clean: 残したものがある: %v\n", err)
		return RCError
	}
	fmt.Fprintf(e.Stdout, "片付けた: %s\n", w.dir)
	return RCOK
}

func (e Env) clean(ctx context.Context, w *work) error {
	var dirs []string
	for _, d := range w.Tmp {
		switch owned, err := w.owns(d); {
		case errors.Is(err, os.ErrNotExist): // OS か前の clean が消した
		case err != nil:
			return err
		case !owned:
			return fmt.Errorf("%s は、この run が作ったものではない (印が合わない)", d)
		default:
			dirs = append(dirs, d)
		}
	}
	users, err := processesUsing(ctx, dirs)
	if err != nil {
		return err
	}
	if len(users) > 0 {
		return fmt.Errorf("この run の一時 dir を使っているプロセスがある (周の残りか、出力を開いているだけのもの)。pid を確かめて止めてから打ち直す:\n%s", shorten(users))
	}
	// 実験の周が走らせたテストは、ディスクイメージなどを外し損ねることがある。worktree を外す git は、その中身を消してから止まるので、
	// 1 つでもあれば何も消さずに断る
	for _, d := range dirs {
		if err := safefs.RefuseMountInside(d); err != nil {
			return err
		}
	}
	for _, d := range dirs {
		if err := w.inside(d, unlockDirs); err != nil {
			return err
		}
	}
	trees, err := worktreesUnder(ctx, w.Target.Repo, dirs)
	if err != nil {
		return err
	}
	// worktree を外せないまま dir を消すと、git の登録だけが残る
	for _, t := range trees {
		if err := removeWorktree(ctx, w.Target.Repo, t); err != nil {
			return err
		}
	}
	for _, d := range append(dirs, w.dir) {
		if err := e.Guard("remove", d); err != nil {
			return err
		}
		if err := w.inside(d, removeAll); err != nil {
			return err
		}
	}
	return nil
}

// unlockDirs は root の下の全部の dir を、中身を消せる権限にする。Go の module のキャッシュは書き込めない dir でできていて、
// 実験の周は自分の $TMPDIR にもそれを作る。
func unlockDirs(root *os.Root) error {
	return fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}
		return root.Chmod(path, 0o700)
	})
}

// removeAll は root を中身ごと消す。印は最後に消し、dir を消せなければ戻す: 途中で止まっても (変更を禁じた印 uchg の付いたファイルなど)、
// 直してから clean を打ち直せる。
func removeAll(root *os.Root) error {
	mark, err := root.ReadFile(markFile)
	if err != nil {
		return err
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == markFile {
			continue
		}
		if err := root.RemoveAll(entry.Name()); err != nil {
			return err
		}
	}
	if err := root.Remove(markFile); err != nil {
		return err
	}
	if err := os.Remove(root.Name()); err != nil {
		return errors.Join(err, root.WriteFile(markFile, mark, 0o600))
	}
	return nil
}
