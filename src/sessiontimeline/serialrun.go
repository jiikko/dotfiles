package main

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// histLine は serial-run の history.log の 1 行 (src/serialrun/queue.go の appendHistory が書く)。
// 列: 番号・並んだ時刻・wait=・ran=・rc=・cwd・コマンド (120 字で切り、空白を畳んだもの)・結末・session の id。
// 結末は古いバージョンの行に無く (7 列)、session の id は 2026-12-05 より前の行に無い (8 列)
type histLine struct {
	lock     string
	seq      string // 列の中の番号 (1 列目)
	enq      time.Time
	wait     time.Duration
	ran      time.Duration // 走らなかった run (上限・シグナル・unqueued) は 0
	cwd      string
	cmd      string
	session  string // 列が無ければ ""、Claude の外から打った run は "-"
	hasField bool   // session の列があるか
}

func (h histLine) runEnd() time.Time { return h.enq.Add(h.wait + h.ran) }

// histKey は history.log の行の同一性。番号だけだと、番号の無い行 ("-"。順番を待たずに走った run) どうしと、
// 置き場を作り直して振り直した番号が同じ鍵になる
type histKey struct {
	lock string
	seq  string
	enq  time.Time
}

func (h histLine) key() histKey { return histKey{h.lock, h.seq, h.enq} }

// serialMatch は transcript の Bash に結び付けた history.log の行
type serialMatch struct {
	line  histLine
	call  *call // 結び付けた Bash (見つからなければ nil)
	exact bool  // session の id で結び付けた (false は時刻・cwd・コマンドの推定)
}

// stateDir は serial-run の状態の置き場 (src/serialrun/main.go の stateDir と同じ順で決める)
func stateDir() (string, error) {
	if d := os.Getenv("SERIAL_RUN_STATE_DIR"); d != "" {
		return d, nil
	}
	if d := os.Getenv("XDG_STATE_HOME"); d != "" && filepath.IsAbs(d) {
		return filepath.Join(d, "serial-run"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("serial-run の置き場を決められない: %w", err)
	}
	return filepath.Join(home, ".local", "state", "serial-run"), nil
}

// readHistory は置き場の下の列ごとの history.log を全部読む。置き場が無ければ空 (serial-run を一度も使っていない)
func readHistory(dir string) ([]histLine, int, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*", "history.log"))
	if err != nil {
		return nil, 0, fmt.Errorf("history.log を探せない: %w", err)
	}
	var out []histLine
	bad := 0
	for _, f := range files {
		lines, b, err := readHistoryFile(f)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, 0, err
		}
		out, bad = append(out, lines...), bad+b
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].enq.Before(out[j].enq) })
	return out, bad, nil
}

func readHistoryFile(name string) ([]histLine, int, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, 0, fmt.Errorf("history.log を開けない: %w", err)
	}
	defer f.Close()
	lock := filepath.Base(filepath.Dir(name))
	var out []histLine
	bad := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		if h, ok := parseHistoryLine(lock, sc.Text()); ok {
			out = append(out, h)
		} else {
			bad++
		}
	}
	if err := sc.Err(); err != nil {
		return nil, 0, fmt.Errorf("%s を読めない: %w", name, err)
	}
	return out, bad, nil
}

func parseHistoryLine(lock, line string) (histLine, bool) {
	cols := strings.Split(line, "\t")
	if len(cols) < 7 || len(cols) > 9 {
		return histLine{}, false
	}
	enq, err := time.Parse(time.RFC3339, cols[1])
	if err != nil {
		return histLine{}, false
	}
	wait, ok := seconds(cols[2], "wait=")
	if !ok {
		return histLine{}, false
	}
	ran, ok := seconds(cols[3], "ran=")
	if !ok {
		return histLine{}, false
	}
	h := histLine{lock: lock, seq: cols[0], enq: enq, wait: wait, ran: ran, cwd: cols[5], cmd: cols[6]}
	if len(cols) == 9 {
		h.session, h.hasField = cols[8], true
	}
	return h, true
}

// seconds は "wait=12.3s" / "ran=-" を読む ("-" は走らなかった run で 0)
func seconds(col, prefix string) (time.Duration, bool) {
	v, ok := strings.CutPrefix(col, prefix)
	if !ok {
		return 0, false
	}
	if v == "-" {
		return 0, true
	}
	f, err := strconv.ParseFloat(strings.TrimSuffix(v, "s"), 64)
	if err != nil || f < 0 {
		return 0, false
	}
	return time.Duration(f * float64(time.Second)), true
}

// matchHistory は history.log の行のうちこの session の run を選び、Bash の呼び出しに結び付ける。
// session の列がある行は id だけで決める。列の無い古い行は推定する: 並んだ時刻から終わりまでが Bash の呼び出しの中に収まり、
// sameWork が合うもの
//
// 戻り値の nearMiss は、列の無い行のうち時刻と cwd は Bash の呼び出しに合ったが、コマンドが合わずに結び付けなかった行の数 (推定の取りこぼしの目安)
func matchHistory(lines []histLine, sessionID string, calls []*call) (out []serialMatch, nearMiss int) {
	var bash []*call
	for _, c := range calls {
		if c.name == "Bash" {
			bash = append(bash, c)
		}
	}
	for _, h := range lines {
		switch {
		case h.hasField && h.session == sessionID && sessionID != "":
			out = append(out, serialMatch{line: h, call: containing(bash, h, false), exact: true})
		case !h.hasField:
			if c := containing(bash, h, true); c != nil {
				out = append(out, serialMatch{line: h, call: c})
			} else if containingIgnoringCommand(bash, h) {
				nearMiss++
			}
		}
	}
	return out, nearMiss
}

// guessSlack は推定の照合で、run の終わりが Bash の終わりより後でもよい幅 (記録の時刻の丸めと書き出しの遅れ)
const guessSlack = 5 * time.Second

func containing(bash []*call, h histLine, guess bool) *call {
	for _, c := range bash {
		if !within(c, h) {
			continue
		}
		if !guess {
			return c
		}
		if h.runEnd().After(c.stop().Add(guessSlack)) || !sameWork(c, h) {
			continue
		}
		return c
	}
	return nil
}

func containingIgnoringCommand(bash []*call, h histLine) bool {
	for _, c := range bash {
		if within(c, h) && !h.runEnd().After(c.stop().Add(guessSlack)) && underAny(h.cwd, c.paths) {
			return true
		}
	}
	return false
}

// within は run が呼び出しの間に並んだか。history.log の時刻は秒で切った RFC3339 なので、呼び出しの始まりも秒で切って比べる
func within(c *call, h histLine) bool {
	stop := c.stop()
	return !stop.IsZero() && !h.enq.Before(c.start.Truncate(time.Second)) && !h.enq.After(stop)
}

// mutantDir は mutate-verify が変異を当てる一時の worktree の名前 (cwd が Bash のコマンドに出てこない)
const mutantDir = "/dotfiles-mutant."

// sameWork は列の無い行が、その Bash の起こした run に見えるか。cwd がコマンドに出てくるパスの下にあり、run のコマンドの先頭の語が
// Bash のコマンドに出てくるもの。Bash が wrapper (bin/test・bin/test-shared は swift・xcodebuild を、mutate-verify は一時の worktree の中の
// 検証を serial-run に渡す) を呼んだときは、wrapper が渡すものも合うとみなす
func sameWork(c *call, h histLine) bool {
	word := firstWord(h.cmd)
	if strings.Contains(c.cmd, "mutate-verify") && strings.Contains(h.cwd, mutantDir) {
		return true
	}
	if !underAny(h.cwd, c.paths) {
		return false
	}
	if strings.Contains(c.cmd, word) {
		return true
	}
	return strings.Contains(c.cmd, "bin/test") && (word == "swift" || word == "xcodebuild")
}

// stop は呼び出しが終わった時刻 (背景へ回ったものは知らせの時刻)
func (c *call) stop() time.Time {
	// 知らせの無い背景の呼び出し (TaskStop で止めた・上限を超えて背景へ回った後に知らせが来なかった) は、結果の時刻までを照合に使う。
	// zero にすると、結果より前に終わった run (推定の照合は run の終わりが stop の 5 秒後までのものだけ) も照合から消える
	if c.bg && !c.end.IsZero() {
		return c.end
	}
	return c.result
}

// underAny は cwd が paths のどれかと同じか、その下にあるか。その下の隠しディレクトリ (.claude/worktrees など) は数えない:
// 共有 checkout の下に別の session の worktree が置かれる
func underAny(cwd string, paths []string) bool {
	for _, p := range paths {
		p = strings.TrimRight(p, "/")
		if cwd == p {
			return true
		}
		if rest, ok := strings.CutPrefix(cwd, p+"/"); ok && !strings.HasPrefix(rest, ".") && !strings.Contains(rest, "/.") {
			return true
		}
	}
	return false
}

func firstWord(cmd string) string {
	w, _, _ := strings.Cut(cmd, " ")
	return path.Base(w)
}

// blockers は h が待っていた間に、同じ列で走っていた run (待ちの区間と走りの区間が重なるもの)
func blockers(lines []histLine, h histLine) []histLine {
	waitEnd := h.enq.Add(h.wait)
	var out []histLine
	for _, o := range lines {
		if o.lock != h.lock || o.key() == h.key() {
			continue
		}
		runStart := o.enq.Add(o.wait)
		if runStart.Before(waitEnd) && o.runEnd().After(h.enq) {
			out = append(out, o)
		}
	}
	return out
}
