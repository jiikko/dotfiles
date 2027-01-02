package review

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"proctree/childrun"
	"strings"
	"subproc"
)

// 終了コード。
const (
	RCOK         = 0
	RCError      = 1
	RCUsage      = 2
	RCPartial    = 3 // 終わったが、欠けた周か、読み取れなかった行か、裏取りを通っていない項目がある
	RCNotStarted = 4 // 周を起こす前に止めた (枠の超過・疎通確認・差分が空)
	RCLimited    = 5 // 途中で枠が切れた
)

// Run は副命令 run。
func Run(ctx context.Context, e Env, args []string) int {
	opts, resume, err := ParseOptions(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(e.Stdout, Usage)
		return RCOK
	}
	if err != nil {
		fmt.Fprintf(e.Stderr, "codex-review run: %v (使い方は codex-review help)\n", err)
		return RCUsage
	}
	if opts.DryRun {
		return e.dryRun(ctx, opts)
	}
	if !opts.Force {
		if over := e.overQuota(ctx); over != "" {
			fmt.Fprintf(e.Stderr, "codex-review run: 周を起こさずに止めた。codex の枠を超えている: %s\n", over)
			return RCNotStarted
		}
	}
	w, err := e.open(ctx, opts, resume)
	if err != nil {
		return e.refused(err)
	}
	defer w.release()
	rc, err := e.review(ctx, w)
	if err != nil {
		fmt.Fprintf(e.Stderr, "codex-review run: %v\n%s", err, w.hints())
	}
	return rc
}

// refused は、対象か置き場を決められずに終わるときの終了コード。
func (e Env) refused(err error) int {
	if errors.Is(err, ErrNoChange) || errors.Is(err, ErrNoProduct) {
		fmt.Fprintf(e.Stderr, "codex-review run: 周を起こさずに止めた。%v\n", err)
		return RCNotStarted
	}
	fmt.Fprintf(e.Stderr, "codex-review run: %v\n", err)
	return RCError
}

// dryRun は、周を起こさずに、見る差分と検出の本数を出す。
func (e Env) dryRun(ctx context.Context, o Options) int {
	t, err := e.ResolveTarget(ctx, o)
	if err != nil {
		return e.refused(err)
	}
	commits, err := t.log(ctx)
	if err != nil {
		return e.refused(err)
	}
	rounds := fmt.Sprintf("検出 %d 本", detectCount(o, t))
	if o.LabelOnly {
		rounds = "簡易・1 本"
	}
	size := t.size()
	if line := t.skippedLine(); line != "" {
		size += "\n" + line
	}
	fmt.Fprintf(e.Stdout, "対象: %s (%s・%s)\n%s\n差分: git -C %s diff %s %s\n変更の全体に入る commit:\n%s\n",
		t.Label, o.Mode, rounds, size, t.Tree, t.From, t.To, commits)
	return RCOK
}

// open は新しい run を作るか、前の run を開く。
func (e Env) open(ctx context.Context, opts Options, resume string) (*work, error) {
	if resume == "" {
		t, err := e.ResolveTarget(ctx, opts)
		if err != nil {
			return nil, err
		}
		return createWork(ctx, e, opts, t)
	}
	w, err := openWork(resume)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(w.rounds()); err != nil {
		w.release()
		return nil, fmt.Errorf("前の周の出力が無いので続きを回せない: %w", err)
	}
	// 道具が強制終了されると、周の codex だけが残って、同じ置き場へ書き続ける
	users, err := w.users(ctx)
	if err == nil && len(users) > 0 {
		err = fmt.Errorf("この run の一時 dir を使っているプロセスがある (前の周の残りか、出力を開いているだけのもの)。終わりを待つか、pid を確かめて止めてから打ち直す:\n%s", shorten(users))
	}
	if err != nil {
		w.release()
		return nil, err
	}
	return w, nil
}

// overQuota は、codex の枠が閾値を超えていれば、その行を返す。読めないときは知らせて続ける (本当に切れていれば、疎通確認で止まる)。
func (e Env) overQuota(ctx context.Context) string {
	line, err := output(subproc.CommandContext(ctx, e.tool("ratelimit"), "-source", "codex", "-check"))
	switch childrun.WaitStatus(err) {
	case 0:
		return ""
	case 1:
		return orNone(line)
	default:
		e.logf("🚨 codex の枠を読めない (%v)。このまま続ける", err)
		return ""
	}
}

// review は周を回して台帳を出す。
func (e Env) review(ctx context.Context, w *work) (int, error) {
	if err := e.checkOutSource(ctx, w); err != nil {
		return RCError, err
	}
	defer e.dropSource(context.WithoutCancel(ctx), w)
	runCtx, abort := context.WithCancelCause(ctx)
	defer abort(nil)
	r, err := newRunner(runCtx, e, w, abort)
	if err != nil {
		return RCError, err
	}
	e.logf("対象: %s。%s。置き場: %s", w.Target.Label, w.Target.size(), w.dir)
	if w.Options.LabelOnly {
		r.light(runCtx)
	} else {
		r.full(runCtx)
	}
	if cause := context.Cause(runCtx); errors.Is(cause, errNotReady) {
		return RCNotStarted, cause
	} else if cause != nil {
		return RCError, fmt.Errorf("途中で止めた (%w)", cause)
	}
	return r.report()
}

// checkOutSource は読む周の worktree を作る。--resume のときは同じパスに作り直す。
func (e Env) checkOutSource(ctx context.Context, w *work) error {
	if w.Src == "" {
		parent, err := w.tempDir(e.PrivateTmp, tmpPrefix+"-src.")
		if err != nil {
			return err
		}
		w.Src = filepath.Join(parent, "src")
		if err := w.save(); err != nil {
			return err
		}
	}
	if fileExists(w.Src) {
		return nil
	}
	return addWorktree(ctx, w.Target.Repo, w.Src, w.Target.To)
}

func (e Env) dropSource(ctx context.Context, w *work) {
	if _, err := git(ctx, w.Target.Repo, "worktree", "remove", w.Src); err != nil {
		e.logf("🚨 読む周の worktree を外せない (clean がもう一度外す): %v", err)
	}
}

// hints は、終わった後に打てるコマンド。
func (w *work) hints() string {
	return fmt.Sprintf("続きを回す (終わった周と時間切れの周は回し直さない。項目が増えたら、裏取りは回し直す): codex-review run --resume %s\n片付ける: codex-review clean %s\n", w.dir, w.dir)
}

// shorten は、プロセスの行を読める長さに切る (codex のコマンド行はプロンプトの全文を含む)。
func shorten(lines []string) string {
	const width = 200
	var b strings.Builder
	for _, l := range lines {
		if r := []rune(l); len(r) > width {
			l = string(r[:width]) + " …"
		}
		b.WriteString("  " + l + "\n")
	}
	return b.String()
}
