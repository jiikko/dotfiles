package review

import (
	"atomicfile"
	"bytes"
	"cmp"
	"codexreview/ledger"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"proctree/childrun"
	"regexp"
	"strconv"
	"strings"
	"subproc"
	"syscall"
	"time"
)

// model は codex のモデルと effort の組。🚨 どちらも必ず渡す: 省くと、~/.codex/config.toml の対話用の値で走る。
// 組は codex-drive の SKILL.md のモデル表と同じにする。luna の effort は max より下げない (精度を優先する、ユーザーの決定)。
type model struct{ name, effort string }

var (
	luna = model{"gpt-6-luna", "max"}
	sol  = model{"gpt-6.2-sol", "high"}
)

const (
	roundLimit = 40 * time.Minute
	lightLimit = 20 * time.Minute
	pingLimit  = 3 * time.Minute
	// stopGrace は、止めると決めてから runtimeout が子孫を止め終えるまで待つ長さ (runtimeout 自身の猶予の 5 秒より長くする)
	stopGrace = 15 * time.Second
)

// cause は、周の結果を使えない理由。空なら使える。
type cause string

const (
	timedOut    cause = "時間切れ"
	limited     cause = "枠切れ"
	crashed     cause = "異常終了"
	empty       cause = "本文なし"
	blank       cause = "空振り"
	interrupted cause = "中断"
	skipped     cause = "見送り"
)

// job は 1 つの周の起こし方。
type job struct {
	name   string // 置き場の dir の名前 (s1・m1・e1a …)
	round  string // 周の名前。2 回目からは「k<回>」が付く
	prompt string
	dir    string // codex の cwd
	model  model
	limit  time.Duration
	lab    *lab // 書く周の worktree。nil なら読むだけ
}

// meta は周が終わったときに残す記録。これが在ることが、周が最後まで進んだ印になる。
type meta struct {
	RC      int       `json:"rc"`
	Dir     string    `json:"dir"` // 周が読み書きした worktree
	Started time.Time `json:"started"`
	Seconds int       `json:"seconds"`
	Tokens  int       `json:"tokens,omitempty"`
	Limit   string    `json:"limit,omitempty"` // 枠切れなら、codex が出した上限の行
}

// result は 1 つの周の結果。
type result struct {
	role        role
	name, round string
	cause       cause
	detail      string
	meta        meta
	out         ledger.Output
	reused      bool     // 前に終わっていた結果を使った
	leftovers   []string // 周が終わっても残っているプロセス
}

func (r result) ok() bool { return r.cause == "" }

const (
	promptFile   = "prompt.md"
	outFile      = "review.out.md"
	logFile      = "review.log"
	metaFile     = "meta.json"
	patchFile    = "exp.patch"
	progressFile = "progress.md"
)

// launch は codex を 1 本起こし、終わるまで待つ。出力は dir に置く。結果の良し悪しは judge が決める。
func (e Env) launch(ctx context.Context, dir string, j job) (meta, error) {
	if e.Codex == "" {
		return meta{}, errors.New("codex が PATH に無い")
	}
	log, err := os.Create(filepath.Join(dir, logFile))
	if err != nil {
		return meta{}, err
	}
	defer func() { _ = log.Close() }()

	args := []string{strconv.Itoa(int(j.limit.Seconds())), e.Codex, "exec"}
	if j.lab == nil {
		args = append(args, "-s", "read-only")
	} else {
		args = append(args, "-s", "workspace-write", "-c", `approval_policy="never"`)
	}
	args = append(args, "-C", j.dir, "-m", j.model.name, "-c", fmt.Sprintf("model_reasoning_effort=%q", j.model.effort),
		"--ephemeral", "-o", filepath.Join(dir, outFile), j.prompt)
	cmd := subproc.CommandContext(ctx, e.tool("runtimeout"), args...)
	cmd.Dir = j.dir
	// 🚨 Stdin は nil (/dev/null) のまま: 開いたパイプを渡すと、codex は引数でプロンプトを渡しても stdin の終わりを待ち続ける
	cmd.Stdout, cmd.Stderr = log, log
	if j.lab != nil {
		cmd.Env = append(os.Environ(), j.lab.env()...)
	}
	stopWithTerm(cmd)

	started := e.now()
	if err := cmd.Start(); err != nil {
		return meta{}, err
	}
	rc := childrun.WaitStatus(cmd.Wait())
	return meta{RC: rc, Dir: j.dir, Started: started, Seconds: int(e.now().Sub(started).Seconds())}, nil
}

// stopWithTerm は、打ち切るときに runtimeout へ TERM を送らせる。runtimeout は TERM を受けると子孫ごと止める。
// 指定しないと SIGKILL が runtimeout だけに届き、codex とその子孫が残る。
// dupscan:allow intentional TERM にする理由が相手ごとに違う (glogx の git は、index.lock を自分で消させるため)
func stopWithTerm(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopGrace
}

// finish は、終わった周の置き場を整える: 本文が log にだけ出た run の本文を写し、枠切れかを判定し、記録を残す。
func (e Env) finish(ctx context.Context, dir string, j job, m meta) (meta, error) {
	log, err := os.ReadFile(filepath.Join(dir, logFile))
	if err != nil {
		return m, err
	}
	m.Tokens = tokensUsed(log)
	if m.RC == 0 {
		if err := salvage(dir, j.round, log); err != nil {
			return m, err
		}
	} else if line, err := output(subproc.CommandContext(ctx, e.tool("codex-usage-limit"), filepath.Join(dir, logFile), strconv.Itoa(m.RC))); err == nil {
		m.Limit = cmp.Or(firstLine(line), "利用上限")
	} else if childrun.WaitStatus(err) != 1 {
		return m, fmt.Errorf("枠切れかを判定できない: %w", err)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return m, err
	}
	return m, atomicfile.Write(filepath.Join(dir, metaFile), append(b, '\n'), 0o644)
}

// tokensRe は codex が標準エラーに出すトークンの合計。log では、標準出力に出る最後の応答がこの後ろに続く。
var tokensRe = regexp.MustCompile(`(?m)^tokens used\n([0-9,]+)\n`)

// tokensUsed は使ったトークン。読めなければ 0。
func tokensUsed(log []byte) int {
	found := tokensRe.FindAllSubmatch(log, -1)
	if len(found) == 0 {
		return 0
	}
	n, err := strconv.Atoi(strings.ReplaceAll(string(found[len(found)-1][1]), ",", ""))
	if err != nil {
		return 0
	}
	return n
}

// salvage は、codex が最後の応答を -o に書かず log にだけ出した run の本文を写す。log には、読んだファイルや前の周の出力も
// 入っているので、最後に現れた「### 新しい項目」から後ろだけを見て、この周の項目でなければ写さない。変異の周の「当てた変異」はその前にあるので写らない。
func salvage(dir, round string, log []byte) error {
	path := filepath.Join(dir, outFile)
	if b, err := os.ReadFile(path); err == nil && len(bytes.TrimSpace(b)) > 0 {
		return nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	i := bytes.LastIndex(log, []byte("\n### 新しい項目"))
	if i < 0 {
		return nil
	}
	body := tokensRe.ReplaceAll(log[i+1:], nil)
	for _, it := range ledger.Parse(round, string(body)).Items {
		if !strings.HasPrefix(it.ID, round+"-") {
			return nil
		}
	}
	return os.WriteFile(path, body, 0o644)
}

// judge は終わった周の出力を読み、使えるかを決める。files は、この周が読むはずの変更したファイル。
func judge(dir string, j job, m meta, files []string, roots []string) result {
	r := result{name: j.name, round: j.round, meta: m}
	switch {
	case m.Limit != "":
		r.cause, r.detail = limited, m.Limit
	case m.RC == 124:
		r.cause, r.detail = timedOut, fmt.Sprintf("%d 分で打ち切った", int(j.limit.Minutes()))
	case m.RC != 0:
		r.cause, r.detail = crashed, fmt.Sprintf("rc=%d: %s", m.RC, lastLines(filepath.Join(dir, logFile), 3))
	}
	if !r.ok() {
		return r
	}
	b, err := os.ReadFile(filepath.Join(dir, outFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		r.cause, r.detail = crashed, err.Error()
		return r
	}
	r.out = ledger.Parse(j.round, string(b), roots...)
	switch {
	case r.out.Failed:
		r.cause, r.detail = empty, "rc=0 だが本文が無い: "+lastLines(filepath.Join(dir, logFile), 3)
	case len(files) > 0 && !r.out.Shapeless && ledger.Blank(r.out, files):
		r.cause, r.detail = blank, "変更したファイルを 1 つも読んでいない"
	}
	return r
}

func lastLines(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return err.Error()
	}
	var kept []string
	for line := range strings.Lines(string(b[max(0, len(b)-2000):])) {
		if line = strings.TrimSpace(line); line != "" {
			kept = append(kept, line)
		}
	}
	return orNone(strings.Join(kept[max(0, len(kept)-n):], " / "))
}
