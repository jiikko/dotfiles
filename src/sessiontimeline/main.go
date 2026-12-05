// Command session-timeline は Claude Code の session の transcript と serial-run の history.log を読み、時間がどこに使われたか
// (道具の実行・背景の結果の待ち・モデルの生成・人の番・Stop hook・compaction・検証の列の待ち) を出す。読み取りだけで何も書かない。
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const usage = `session-timeline — Claude Code の session の時間がどこに使われたかを、transcript と serial-run の history.log から出す (読み取りだけ)

  session-timeline [--since <時間>] [--top N] [--requests] [--timeline] [--skipped] [<session の id か transcript のパス>]

いつ使う: session が遅いと感じたとき、並行する session のどれが検証の列を待たせているかを知りたいとき、
  スループットの改善の前後を比べるとき (issue 1166)。手で transcript を python で読まない (並べて打った道具の結果の時刻・
  記録の並び・背景の終わりの取り方を誤る)。

session の選び方: 引数がパス (/ を含むか .jsonl で終わる) ならそのファイル。id (先頭の一部でよい) なら ~/.claude/projects/*/ の
  <id>*.jsonl から 1 つに決まるもの。引数が無ければ環境の CLAUDE_CODE_SESSION_ID (Claude Code の中から打てば今の session)。

  --since <時間>  この時刻より前の時間を数えない。2h / 30m のような長さ (今から遡る) か RFC3339 の時刻
  --top N         上位の一覧の件数 (指定しなければ 10)
  --requests      ユーザーの発話ごとの内訳も出す
  --timeline      道具の呼び出しを 1 行ずつ並べる (始まり・所要・fg / bg・区分・description)
  --skipped       時間を割り当てなかった記録を種類ごとに数える

結果の読み方:
  時間の内訳   隣り合う記録の間の時間を 1 つの区分へ割り当てた合計 (合計は範囲の長さと同じ)。結果の返っていない前景の道具が
               あればその道具の区分 (Bash はコマンドの字面で分ける)、turn の途中で待っている道具が無ければ「モデルの生成」
               (応答の記録が 1 つも来ないまま次の turn が始まったら「応答の無い turn」)、turn が終わった後は次に来たもので「人の番」「手が空いて知らせを待つ」「Stop hook の実行」に分ける
  turn を始めたもの  turn の途中の時間を、その turn を起こしたもの (人の発話・Stop hook の差し戻し・背景の知らせ・別の session) ごとに
  serial-run の列  この session の run の列の待ちと実行。history.log の session の列で確定し、列の無い古い行は時刻・cwd・コマンドで推定する
  出力に載せるもの: 道具の description・区分・時刻、--requests では人の発話の先頭 40 字 (貼り付けの中身・host が差し込んだ文を外し、
  トークンに見える長い語を伏せる)、serial-run の節では history.log のコマンドの先頭 120 字と cwd (別の session・Claude の外の run を含む)。
  transcript のコマンドの本文と道具の結果は出さない
  turn の途中に届いた背景の知らせ・人の発話 (transcript の attachment の queued_command) も読む。turnOrigin の無い古い transcript では
  人の発話を文の形から推定し、そう出す

rc: 0 = 出した / 2 = 使い方の誤り・transcript を見つけられない・読めない
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, time.Now()))
}

func run(args []string, stdout, stderr io.Writer, now time.Time) int {
	fs := flag.NewFlagSet("session-timeline", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	since := fs.String("since", "", "")
	top := fs.Int("top", 10, "")
	requests := fs.Bool("requests", false, "")
	timeline := fs.Bool("timeline", false, "")
	skipped := fs.Bool("skipped", false, "")
	// flag は最初の位置の引数で読むのをやめるので、位置の引数の後ろのフラグ (`<path> --skipped`) も読めるよう、位置の引数を外して読み直す
	var positional []string
	for rest := args; ; {
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprint(stdout, usage)
				return 0
			}
			fmt.Fprintf(stderr, "session-timeline: %v\n\n%s", err, usage)
			return 2
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(positional) == 1 && positional[0] == "help" {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if len(positional) > 1 || *top < 1 {
		fmt.Fprintf(stderr, "session-timeline: 引数が多いか --top が 1 未満\n\n%s", usage)
		return 2
	}
	arg := ""
	if len(positional) == 1 {
		arg = positional[0]
	}
	sinceAt, err := parseSince(*since, now)
	if err != nil {
		fmt.Fprintf(stderr, "session-timeline: %v\n", err)
		return 2
	}
	path, err := resolveTranscript(arg)
	if err != nil {
		fmt.Fprintf(stderr, "session-timeline: %v\n", err)
		return 2
	}
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintf(stderr, "session-timeline: transcript を開けない: %v\n", err)
		return 2
	}
	defer f.Close()
	p, err := readTranscript(f)
	if err != nil {
		fmt.Fprintf(stderr, "session-timeline: %s: %v\n", path, err)
		return 2
	}
	if last := p.events[len(p.events)-1].at; !sinceAt.IsZero() && !sinceAt.Before(last) {
		fmt.Fprintf(stderr, "session-timeline: --since が最後の記録 (%s) より後で、数える範囲が無い\n", last.Local().Format(time.RFC3339))
		return 2
	}
	a := walk(p, sinceAt)
	in := reportInput{path: path, parsed: p, an: a}
	opt := reportOptions{top: *top, requests: *requests, timeline: *timeline, skipped: *skipped, location: time.Local}
	opt.stateDir, opt.serialErr = stateDir()
	if opt.serialErr == nil {
		in.history, in.badHist, opt.serialErr = readHistory(opt.stateDir)
		in.matches, in.nearMiss = matchHistory(inRange(in.history, a.from, a.to), p.sessionID, p.callsInOrder())
	}
	writeReport(stdout, in, opt)
	return 0
}

func inRange(lines []histLine, from, to time.Time) []histLine {
	var out []histLine
	for _, h := range lines {
		if !h.enq.Before(from) && !h.enq.After(to) {
			out = append(out, h)
		}
	}
	return out
}

func parseSince(v string, now time.Time) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return now.Add(-d), nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("--since %q を読めない (2h のような長さか RFC3339 の時刻)", v)
}

var sessionIDShape = regexp.MustCompile(`^[0-9a-f-]{4,}$`)

// resolveTranscript は引数 (パス・session の id の先頭・無し) から transcript のパスを決める
func resolveTranscript(arg string) (string, error) {
	if strings.Contains(arg, "/") || strings.HasSuffix(arg, ".jsonl") {
		return arg, nil
	}
	if arg == "" {
		arg = os.Getenv("CLAUDE_CODE_SESSION_ID")
		if arg == "" {
			return "", errors.New("session を指定する (引数に id かパス。Claude Code の外では環境の CLAUDE_CODE_SESSION_ID が無い)")
		}
	}
	if !sessionIDShape.MatchString(arg) {
		return "", fmt.Errorf("session の id の形でない: %q", arg)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("ホームを決められない: %w", err)
	}
	root := filepath.Join(home, ".claude", "projects")
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		root = filepath.Join(d, "projects")
	}
	found, err := filepath.Glob(filepath.Join(root, "*", arg+"*.jsonl"))
	if err != nil {
		return "", fmt.Errorf("transcript を探せない: %w", err)
	}
	sort.Strings(found)
	switch len(found) {
	case 0:
		return "", fmt.Errorf("%s/*/%s*.jsonl が無い", root, arg)
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf("%q に当たる transcript が %d 個ある (id を長くする): %s", arg, len(found), strings.Join(found, ", "))
	}
}
