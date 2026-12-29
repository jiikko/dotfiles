package review

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Ping は副命令 ping。codex が、この環境でモデルに届き、コマンドを実行できるかを 1 本で確かめる。
func Ping(ctx context.Context, e Env, args []string) int {
	fs := flag.NewFlagSet("ping", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("C", ".", "")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(e.Stdout, Usage)
		return RCOK
	} else if err != nil || fs.NArg() > 0 {
		fmt.Fprintf(e.Stderr, "codex-review ping: 使い方は ping [-C <dir>] (%v)\n", err)
		return RCUsage
	}
	cwd, err := filepath.Abs(*dir)
	if err != nil {
		fmt.Fprintf(e.Stderr, "codex-review ping: %v\n", err)
		return RCError
	}
	tmp, err := os.MkdirTemp(e.PrivateTmp, tmpPrefix+"-ping.")
	if err != nil {
		fmt.Fprintf(e.Stderr, "codex-review ping: %v\n", err)
		return RCError
	}
	out := filepath.Join(tmp, "ping")
	if err := e.ping(ctx, out, cwd); err != nil {
		fmt.Fprintf(e.Stderr, "codex-review ping: 通らない: %v\nlog: %s\n", err, filepath.Join(out, logFile))
		return RCNotStarted
	}
	// 通ったら log は要らない。失敗したときは残す (原因はそこにだけある)
	if err = e.Guard("remove", tmp); err == nil {
		err = os.RemoveAll(tmp)
	}
	if err != nil {
		e.logf("🚨 %s を消せない: %v", tmp, err)
	}
	fmt.Fprintln(e.Stdout, "OK: codex がコマンドを実行できた")
	return RCOK
}

// hostDown は、codex がコマンドを走らせる補助の実行ファイルと話せないときに、log に出る語。
const hostDown = "code-mode host"

// ping は codex がコマンドを実行できるかを確かめる。補助の実行ファイルが動いていないなら、疑う所を誤りに添える:
// codex の log は待ちの時間切れとしか言わず、macOS が起動を止めていても、どこにも表示が出ない。
func (e Env) ping(ctx context.Context, dir, cwd string) error {
	err := e.askForValue(ctx, dir, cwd)
	if err == nil {
		return nil
	}
	if log, _ := os.ReadFile(filepath.Join(dir, logFile)); !bytes.Contains(log, []byte(hostDown)) {
		return err
	}
	return fmt.Errorf("%w\n%s", err, e.hostHint())
}

func (e Env) hostHint() string {
	real, err := filepath.EvalSymlinks(e.Codex)
	if err != nil {
		real = e.Codex
	}
	return fmt.Sprintf("codex の補助の実行ファイルが応答していない。codex を更新した後は、macOS が起動を止めていることがある。"+
		"`xattr -l %s` に com.apple.quarantine が出たら、その疑いがある (印を外すのは、署名を確かめ、ユーザーの承認を得てから)",
		filepath.Join(filepath.Dir(real), "codex-code-mode-host"))
}

// askForValue は、乱数を書いたファイルを codex に読ませる。
// 🚨 codex の返事の有無や rc では決めない: コマンドを実行できない環境でも、codex は rc=0 で返事をする。
// 返事に乱数があることだけが、コマンドが動いた証拠になる (プロンプトに乱数は無い)。
func (e Env) askForValue(ctx context.Context, dir, cwd string) error {
	if err := freshDir(dir); err != nil {
		return err
	}
	value := rand.Text()
	valueFile := filepath.Join(dir, "value")
	if err := os.WriteFile(valueFile, []byte(value+"\n"), 0o600); err != nil {
		return err
	}
	j := job{name: "ping", round: "ping", dir: cwd, model: luna, limit: pingLimit,
		prompt: fmt.Sprintf("コマンド `cat %s` を実行し、出力された 1 行だけをそのまま返して。ほかのことはしない。", valueFile)}
	m, err := e.launch(ctx, dir, j)
	if err != nil {
		return err
	}
	if m, err = e.finish(context.WithoutCancel(ctx), dir, j, m); err != nil {
		return err
	}
	if res := judge(dir, j, m, nil, nil); !res.ok() && res.cause != empty {
		return fmt.Errorf("%s: %s", res.cause, res.detail)
	}
	for _, f := range []string{outFile, logFile} {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if bytes.Contains(b, []byte(value)) {
			return nil
		}
	}
	return fmt.Errorf("codex は返事をしたが、コマンドを実行できていない: %s", lastLines(filepath.Join(dir, logFile), 3))
}
