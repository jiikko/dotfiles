// Package review は codex のレビューを通しで回す: 対象の変更を使い捨ての worktree に取り出し、検出と変異の周を並べて起こし、
// 検出の項目を裏取りと実験の周に確かめさせ、全部の周の出力を台帳 (package ledger) にまとめる。
//
// 周のプロンプトは skill codex-review の templates/ にある。ここが持つのは、何を・いつ・どの木で起こすかと、失敗の扱い。
package review

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"safefs"
	"strings"
	"subproc"
	"time"
)

// Env は道具の置き場と、作るもの・消すものの置き場。
type Env struct {
	Root      string // dotfiles の checkout。bin/ の道具と skill の templates/ をここから引く
	Codex     string // codex の実体。空なら見つからなかった
	Templates string
	Stdout    io.Writer
	Stderr    io.Writer
	// PrivateTmp は周の出力と、読む周の worktree の置き場。🚨 書く周の sandbox が書ける場所 (/tmp) と、対象の checkout の中には置かない:
	// 並べて走る周が、ほかの周の途中の出力を rg で見つけて読む (独立に探したことにならない)
	PrivateTmp string
	// LabTmp は書く周の worktree の置き場。短いパスにする (UNIX ソケットのパスは 104 字まで)
	LabTmp string
	Guard  safefs.Guard // 消す操作の直前に通す検査点
	now    func() time.Time
	// progress は途中経過の行の書き先。並べて走る周が同時に書くので、1 行ずつ書く Logger を通す
	progress *log.Logger
}

// NewEnv は production の Env を作る。root は dotfiles の checkout。
func NewEnv(root string, stdout, stderr io.Writer) (Env, error) {
	codex, err := exec.LookPath("codex")
	if err != nil {
		codex = "" // clean には要らないので、起こすときに断る
	}
	// git が返すパスは symlink を解決した形なので、照合できるように揃える (/var は symlink)
	private, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return Env{}, err
	}
	return Env{
		Root: root, Codex: codex, Templates: filepath.Join(root, "_claude/skills/codex-review/templates"),
		Stdout: stdout, Stderr: stderr,
		PrivateTmp: private, LabTmp: "/private/tmp", Guard: safefs.ProductionGuard, now: time.Now,
		progress: log.New(stderr, "", 0),
	}, nil
}

// botIdent は、この道具が作る、どの branch からも参照されない commit の名義。人の名前とメールを使わない (設定が無い環境でも通る)。
var botIdent = []string{
	"GIT_AUTHOR_NAME=codex-review", "GIT_AUTHOR_EMAIL=codex-review@localhost",
	"GIT_COMMITTER_NAME=codex-review", "GIT_COMMITTER_EMAIL=codex-review@localhost",
}

func (e Env) logf(format string, args ...any) {
	e.progress.Printf(e.now().Format("15:04:05")+" "+format, args...)
}

func (e Env) tool(name string) string { return filepath.Join(e.Root, "bin", name) }

// git は dir の repo で git を打ち、出力を返す (末尾の改行は落とす)。
func git(ctx context.Context, dir string, args ...string) (string, error) {
	return gitEnv(ctx, dir, nil, "", args...)
}

// gitEnv は利用者の hook を走らせない。worktree を作る post-checkout や、一時の index を書く post-index-change が対象の checkout を
// 書き換える repo があり、依存の取得や書式の書き換えをする hook では、時間もかかる。
func gitEnv(ctx context.Context, dir string, env []string, stdin string, args ...string) (string, error) {
	cmd := subproc.GitCommand(ctx, append([]string{"-c", "core.hooksPath=/dev/null", "-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := output(cmd)
	return out, wrapGit(err, args)
}

func wrapGit(err error, args []string) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
}

// output は標準出力を返す。失敗したら、標準エラーの文を誤りに含める。
func output(cmd *exec.Cmd) (string, error) {
	out, err := cmd.Output()
	if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
		if msg := strings.TrimSpace(string(ee.Stderr)); msg != "" {
			err = fmt.Errorf("%w: %s", err, msg)
		}
	}
	return strings.TrimRight(string(out), "\n"), err
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func orNone(s string) string { return cmp.Or(s, "(なし)") }
