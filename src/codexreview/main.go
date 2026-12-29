// codex-review は codex のコードレビューを通しで回す CLI。使い方は review.Usage。
package main

import (
	"codexreview/ledger"
	"codexreview/review"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"proctree/childrun"
	"strings"
	"subproc"
	"syscall"
)

// rootEnv は dotfiles の checkout。bin/codex-review が自分の置き場所から決めて渡す。
const rootEnv = "CODEX_REVIEW_ROOT"

func main() {
	// git の hook から起こされると GIT_DIR などを継承し、-C で指した repo と別の repo を触る
	if err := subproc.UnsetGitLocationEnv(); err != nil {
		fmt.Fprintf(os.Stderr, "codex-review: %v\n", err)
		os.Exit(review.RCError)
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	if !signal.Ignored(syscall.SIGHUP) { // nohup で起こされた run を、端末が閉じたときに止めない
		signal.Notify(sigs, syscall.SIGHUP)
	}
	var got syscall.Signal
	done := make(chan struct{})
	go func() {
		defer close(done)
		if s, ok := (<-sigs).(syscall.Signal); ok {
			got = s
			cancel(fmt.Errorf("シグナル %s を受けた", s))
		}
	}()
	rc := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	if ctx.Err() != nil {
		<-done
		rc = childrun.ExitAs(128+int(got), got)
	}
	os.Exit(rc)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, review.Usage)
		return review.RCUsage
	}
	name, rest := args[0], args[1:]
	var command func(context.Context, review.Env, []string) int
	switch name {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, review.Usage)
		return review.RCOK
	case "ledger":
		return runLedger(rest, stdout, stderr)
	case "run":
		command = review.Run
	case "ping":
		command = review.Ping
	case "clean":
		command = review.Clean
	default:
		fmt.Fprintf(stderr, "codex-review: 知らない副命令: %s (使い方は codex-review help)\n", name)
		return review.RCUsage
	}
	root := os.Getenv(rootEnv)
	if root == "" {
		fmt.Fprintf(stderr, "codex-review: %s が無い (bin/codex-review から起こす)\n", rootEnv)
		return review.RCError
	}
	env, err := review.NewEnv(root, stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "codex-review: %v\n", err)
		return review.RCError
	}
	return command(ctx, env, rest)
}

// runLedger は、ほかの道具 (codex-run など) で起こした周の出力を合わせる。
func runLedger(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ledger", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	design := fs.Bool("design", false, "")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, review.Usage)
		return review.RCOK
	} else if err != nil || fs.NArg() == 0 {
		fmt.Fprintf(stderr, "codex-review ledger: 使い方は ledger [--design] [<周の名前>=]<周の dir か出力>… (%v)\n", err)
		return review.RCUsage
	}
	in := ledger.Input{Design: *design}
	rc := review.RCOK
	for _, arg := range fs.Args() {
		round, path, ok := strings.Cut(arg, "=")
		if !ok {
			round, path = "", arg
		}
		out, err := readRound(round, path)
		if err != nil {
			fmt.Fprintf(stderr, "codex-review ledger: %v\n", err)
			return review.RCError
		}
		if why := out.Trouble(); why != "" {
			fmt.Fprintf(stderr, "🚨 %s: %s: %s\n", out.Round, why, path)
			rc = review.RCPartial
		}
		in.Outputs = append(in.Outputs, out)
	}
	if _, err := fmt.Fprint(stdout, ledger.Build(in).Markdown(true)); err != nil {
		fmt.Fprintf(stderr, "codex-review ledger: 台帳を書けない: %v\n", err)
		return review.RCError
	}
	return rc
}

func readRound(round, path string) (ledger.Output, error) {
	st, err := os.Stat(path)
	if err != nil {
		return ledger.Output{}, err
	}
	file, dir := path, filepath.Dir(path)
	if st.IsDir() {
		file, dir = filepath.Join(path, "review.out.md"), path
	}
	if round == "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return ledger.Output{}, err
		}
		round = filepath.Base(abs)
	}
	b, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ledger.Output{}, err
	}
	return ledger.Parse(round, string(b)), nil
}
