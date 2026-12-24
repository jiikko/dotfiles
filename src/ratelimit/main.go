// ratelimit — Claude Code / codex の利用枠 (5h / weekly) を表示・判定する単独コマンド。
//
// 取得と整形は同じ module の usage パッケージ (glogx の利用枠画面と共有)。zsh・hook・skill から呼ぶ。
//
// 使い方:
//
//	ratelimit [-source claude|codex|all] [-json] [-check] [-cached] [-warn-5h N]
//
//	-source   見る出所 (既定 all)。hook は claude だけ、codex 系 skill は codex だけを見る
//	-check    閾値を超えた 5h 枠と、使い切った (100%) codex の weekly を 1 行ずつ出す。rc: 0 = 超過なし / 1 = 超過あり / 3 = 判定不能。
//	          weekly は使い切りの他は判定しない (ユーザーが自分で把握している。見落とすのは 5h なので、そこだけを見張る)。
//	          codex の weekly を使い切ると codex は起こしても失敗するので、判断ではなく動かない事実として出す。
//	          Claude の weekly は使い切っても出さない
//	-cached   取得で待たない。キャッシュが古ければ裏で更新を起こし、手元の値で答える (hook 用)
//	-json     枠を JSON で出す
//
// アプリ (Claude の desktop) のセッションの中で打つと、Claude の枠はそのセッションのアカウントのものを出し、「アプリのアカウント」と添える。
// アプリは端末の claude と別のアカウントで動くことがあり、その枠はアプリの statusline が書いた値でしか分からない。30 分以内の値が無ければ
// 判定不能 (rc 3) にし、端末のアカウントの値で代わりにしない。アプリのセッションの中から起こした claude -p の hook も、環境が同じなので
// アプリの枠を答える (そのセッション自身は端末のアカウントで動く)。
//
// キャッシュは出所ごとに ~/.cache/glog/ratelimit-<source>.json。glogx の claude-usage.json とは
// 分けている: あちらは「Claude 枠必須・codex 枠も揃っていること」を鮮度の契約にしているため、
// 片方の出所だけを取るこのコマンドが書き込むと、その契約を壊すか、古い codex 枠を新しい時刻で
// 上書きしてしまう。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"atomicfile"
	"doctor/cachedir"
	"github.com/jiikko/dotfiles/src/termsafe"
	"ratelimit/usage"
	"subproc"

	"golang.org/x/term"
)

type source string

const (
	srcClaude source = "claude"
	srcCodex  source = "codex"
)

const (
	// cacheTTL: hook は毎プロンプト読むが、使用率は分単位でしか動かない。
	cacheTTL = 5 * time.Minute
	// refreshInterval: 裏の更新を起こす間隔の下限。取得が失敗し続ける環境 (未ログイン等) で、
	// プロンプトのたびに claude / codex を起こさないため。
	refreshInterval = time.Minute
	fetchTimeout    = 30 * time.Second
	// maxStale: 取得せずに / 取得に失敗して、古いキャッシュで答えてよい上限。裏の取得が失敗し続ける (未ログイン・
	// /usage の書式変更) と古い % で判定し続け、実際は超過していても黙るため、超えたら判定不能にする。
	maxStale = 30 * time.Minute
	// envRefreshing は裏の更新プロセスとその子 (claude -p /usage) に付ける印。`claude -p` の中でも
	// UserPromptSubmit hook が走りうるので、印があるときは更新を起こさない (再帰の連鎖を止める)。
	envRefreshing = "RATELIMIT_REFRESHING"
	// アプリが起こしたセッションの環境に在る印。値は _claude/statusline-command.sh が書き先を分けるときに見るものと同じ
	envEntrypoint     = "CLAUDE_CODE_ENTRYPOINT"
	entrypointDesktop = "claude-desktop"
)

const (
	rcOK      = 0
	rcOver    = 1
	rcUsage   = 2
	rcUnknown = 3
)

type cacheEntry struct {
	Windows   []usage.Window `json:"windows"`
	FetchedAt time.Time      `json:"fetchedAt"`
}

// fresh / usable は未来の時刻を真にしない (時計の巻き戻しで古い値を使い続けないため)。
func (e cacheEntry) fresh(now time.Time) bool { return e.ageWithin(now, cacheTTL) }

// usable は取得せずに (-cached) / 取得に失敗して、手元の値で答えてよいか。
func (e cacheEntry) usable(now time.Time) bool { return e.ageWithin(now, maxStale) }

func (e cacheEntry) ageWithin(now time.Time, limit time.Duration) bool {
	age := now.Sub(e.FetchedAt)
	return age >= 0 && age < limit
}

// env はテストで差し替える外界。
type env struct {
	now       time.Time
	cacheDir  string
	fetch     func(ctx context.Context, s source) ([]usage.Window, error)
	spawn     func(s source) error
	stdout    io.Writer
	stderr    io.Writer
	colored   bool
	getenv    func(string) string
	lookupBin func(string) bool
}

type sourceResult struct {
	src       source
	windows   []usage.Window
	fetchedAt time.Time
	err       error // 取得に失敗した (古い値で答えている / 値が無い)
	desktop   bool  // アプリのアカウントの枠
}

// accountNote は、どのアカウントの枠かを文に添える語。端末のアカウントには何も添えない。
func (r sourceResult) accountNote(sep string) string {
	if !r.desktop {
		return ""
	}
	return sep + "アプリのアカウント"
}

func main() {
	os.Exit(run(os.Args[1:], env{
		now:       time.Now(),
		fetch:     fetchSource,
		spawn:     spawnRefresh,
		stdout:    os.Stdout,
		stderr:    os.Stderr,
		colored:   term.IsTerminal(int(os.Stdout.Fd())),
		getenv:    os.Getenv,
		lookupBin: hasBin,
	}))
}

func run(args []string, e env) int {
	fs := flag.NewFlagSet("ratelimit", flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	srcFlag := fs.String("source", "all", "claude | codex | all")
	jsonOut := fs.Bool("json", false, "枠を JSON で出す")
	check := fs.Bool("check", false, "閾値を超えた 5h 枠と、使い切った codex の weekly を出す (rc 0=なし 1=あり 3=判定不能)")
	cached := fs.Bool("cached", false, "取得で待たない (古ければ裏で更新)")
	warn5h := fs.Int("warn-5h", 80, "5h 枠の警告閾値 (%)")
	refresh := fs.Bool("refresh", false, "(内部用) 取得してキャッシュへ書くだけ")
	if err := fs.Parse(args); err != nil {
		return rcUsage
	}
	srcs, err := parseSources(*srcFlag)
	if err != nil {
		fmt.Fprintln(e.stderr, "ratelimit:", err)
		return rcUsage
	}
	if e.cacheDir == "" {
		d, err := cachedir.Base()
		if err != nil {
			fmt.Fprintln(e.stderr, "ratelimit: cache dir:", err)
			return rcUnknown
		}
		e.cacheDir = d
	}

	if *refresh {
		rc := rcOK
		for _, s := range srcs {
			if _, err := fetchAndSave(e, s); err != nil {
				fmt.Fprintf(e.stderr, "ratelimit: %s: %v\n", s, err)
				rc = rcUnknown
			}
		}
		return rc
	}

	// -source all でも、入っていない CLI の出所は黙って外す (codex 未導入の環境で毎回失敗を出さない)。
	// 名指しされた出所は外さない (見に来た人に「無い」を伝える)。
	if *srcFlag == "all" {
		kept := srcs[:0]
		for _, s := range srcs {
			if e.lookupBin(string(s)) {
				kept = append(kept, s)
			}
		}
		srcs = kept
	}

	results := make([]sourceResult, 0, len(srcs))
	for _, s := range srcs {
		results = append(results, resolve(e, s, *cached))
	}

	switch {
	case *jsonOut:
		return printJSON(e, results)
	case *check:
		return printCheck(e, results, *warn5h)
	default:
		return printLine(e, results)
	}
}

func parseSources(v string) ([]source, error) {
	switch v {
	case "claude":
		return []source{srcClaude}, nil
	case "codex":
		return []source{srcCodex}, nil
	case "all":
		return []source{srcClaude, srcCodex}, nil
	}
	return nil, fmt.Errorf("-source は claude / codex / all のいずれか: %q", v)
}

// resolve はキャッシュを優先して 1 出所ぶんの枠を返す。
func resolve(e env, s source, cached bool) sourceResult {
	if s == srcClaude && e.getenv(envEntrypoint) == entrypointDesktop {
		return resolveDesktop(e)
	}
	entry, ok := loadCache(cachePath(e.cacheDir, s))
	if ok && entry.fresh(e.now) {
		return sourceResult{src: s, windows: entry.Windows, fetchedAt: entry.FetchedAt}
	}
	if cached {
		if err := maybeSpawn(e, s); err != nil {
			fmt.Fprintf(e.stderr, "ratelimit: %s: 裏の更新を起こせない: %v\n", s, err)
		}
		if ok && entry.usable(e.now) {
			return sourceResult{src: s, windows: entry.Windows, fetchedAt: entry.FetchedAt}
		}
		return sourceResult{src: s, err: errors.New("新しいキャッシュが無い (裏で取得中)")}
	}
	got, err := fetchAndSave(e, s)
	if err == nil {
		return sourceResult{src: s, windows: got.Windows, fetchedAt: got.FetchedAt}
	}
	if ok && entry.usable(e.now) {
		return sourceResult{src: s, windows: entry.Windows, fetchedAt: entry.FetchedAt, err: err}
	}
	return sourceResult{src: s, err: err}
}

// resolveDesktop はアプリのアカウントの Claude の枠を返す。出所ごとのキャッシュには端末のアカウントの枠が入っているので、読みも書きもしない。
func resolveDesktop(e env) sourceResult {
	snap, observed := usage.ReadDesktop(e.cacheDir, e.now, maxStale)
	if snap == nil {
		return sourceResult{src: srcClaude, desktop: true, err: errors.New(
			"アプリのアカウントの枠が分からない (アプリのセッションが 30 分以内に書いた値が無い)。アプリの使用量の表示で見る")}
	}
	return sourceResult{src: srcClaude, desktop: true, windows: snap.Windows, fetchedAt: observed}
}

func fetchAndSave(e env, s source) (cacheEntry, error) {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	ws, err := e.fetch(ctx, s)
	if err != nil {
		return cacheEntry{}, err
	}
	for i := range ws {
		ws[i].Label = termsafe.PlainLine(ws[i].Label)
	}
	entry := cacheEntry{Windows: ws, FetchedAt: e.now}
	// 裏の更新が 2 本並ぶと、後から書き終えた側が勝つ。先に始まった (= 古い) 取得で新しい値を
	// 上書きしないよう、書く直前に読み直して、自分より新しければ書かずにそちらを返す。
	// 「後から始まった更新」の取得時刻は自分の開始から fetchTimeout 以内にしか来ない。それより先の
	// 時刻は時計の巻き戻しで残った壊れたキャッシュなので、守らずに上書きする (fresh と同じく未来を信用しない)。
	// 既知のずれ: e.now は起動時に 1 回だけ決まるので、-source all の同期経路では 2 つ目の出所の実際の
	// 開始が最大 fetchTimeout 遅れ、この判定もそのぶんずれる (鮮度差は数十秒。裏の更新は出所ごとに 1 本なので起きない)。
	if cur, ok := loadCache(cachePath(e.cacheDir, s)); ok &&
		cur.FetchedAt.After(entry.FetchedAt) && !cur.FetchedAt.After(entry.FetchedAt.Add(fetchTimeout)) {
		return cur, nil
	}
	// 保存の失敗は取得結果を捨てる理由にしない (次回が取り直しになるだけ)。
	if err := saveCache(e.cacheDir, s, entry); err != nil {
		fmt.Fprintf(e.stderr, "ratelimit: %s: キャッシュを書けない: %v\n", s, err)
	}
	return entry, nil
}

func saveCache(dir string, s source, entry cacheEntry) error {
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return atomicfile.Write(cachePath(dir, s), data, 0o600)
}

func cachePath(dir string, s source) string { return sourceFile(dir, s, ".json") }

func stampPath(dir string, s source) string { return sourceFile(dir, s, ".refresh") }

// sourceFile は出所 s の状態ファイルの置き場所 (キャッシュと更新の印は拡張子だけが違う)。
func sourceFile(dir string, s source, ext string) string {
	return filepath.Join(dir, "ratelimit-"+string(s)+ext)
}

func loadCache(path string) (cacheEntry, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return cacheEntry{}, false
	}
	var entry cacheEntry
	if err := json.Unmarshal(data, &entry); err != nil || len(entry.Windows) == 0 {
		return cacheEntry{}, false
	}
	// 表示に載る文字列は入口で 1 回 termsafe を通す (src/glogx/CLAUDE.md。キャッシュは書き換えうる)。
	for i := range entry.Windows {
		entry.Windows[i].Label = termsafe.PlainLine(entry.Windows[i].Label)
	}
	return entry, true
}

// maybeSpawn は refreshInterval に 1 回だけ裏の更新を起こす。複数セッションが同時に起こす
// 競合は許す (claude / codex が 2 回起きるだけで、キャッシュは atomic に置き換わる)。
func maybeSpawn(e env, s source) error {
	if e.getenv(envRefreshing) != "" {
		return nil
	}
	stamp := stampPath(e.cacheDir, s)
	if fi, err := os.Stat(stamp); err == nil {
		if age := e.now.Sub(fi.ModTime()); age >= 0 && age < refreshInterval {
			return nil
		}
	}
	if err := os.MkdirAll(e.cacheDir, 0o700); err != nil {
		return err
	}
	if err := atomicfile.Write(stamp, nil, 0o600); err != nil {
		return err
	}
	// atomicfile は temp + rename なので、mtime は書いた瞬間になる。テストの時刻と揃える。
	_ = os.Chtimes(stamp, e.now, e.now)
	return e.spawn(s)
}

func spawnRefresh(s source) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	// Wait しない切り離しの起動。stdio は nil (= /dev/null) なので、呼び出し元 (hook) の
	// パイプを握らず、WaitDelay の出番は無い (subproc.go の doc: パイプを持たない実行は事情が違う)。
	cmd := subproc.CommandContext(context.Background(), self, "-refresh", "-source", string(s))
	cmd.Env = refreshEnv(os.Environ()) // この配線自体はテストに無い (実プロセスを起こすため)。消すと再帰止めが外れる
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// refreshEnv は裏の更新プロセスの環境。印を付けないと、その子の claude -p が走らせる hook から
// また更新が起き、連鎖する (読む側は maybeSpawn)。
func refreshEnv(base []string) []string {
	return append(base[:len(base):len(base)], envRefreshing+"=1")
}

func fetchSource(ctx context.Context, s source) ([]usage.Window, error) {
	if s == srcCodex {
		return usage.FetchCodex(ctx)
	}
	snap, err := usage.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return snap.Windows, nil
}

func hasBin(name string) bool {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if fi, err := os.Stat(filepath.Join(dir, name)); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return true
		}
	}
	return false
}

// overLimit は閾値を超えた 5h 枠と使い切った codex の weekly、判定できた 5h 枠の数を返す。長さの分からない枠・
// リセット済み (キャッシュ後に境界を跨いだ) の枠は判定しない。未消費 (Unused) の 5h 枠は
// 「0% で超過なし」と判定済みに数える: weekly を見ていないので、ここを外すと 5h を使っていない
// 時間帯に判定できた枠が 0 になり、rc=3 (判定不能) へ落ちる。
func overLimit(r sourceResult, now time.Time, warn5h int) (out []usage.Window, judged int) {
	for _, w := range r.windows {
		if exhaustedCodexWeekly(r.src, w, now) {
			out = append(out, w)
			continue
		}
		if w.Span() != 5*time.Hour {
			continue
		}
		if w.Unused {
			judged++
			continue
		}
		if !w.ResetAt.After(now) {
			continue
		}
		judged++
		if w.Percent >= warn5h {
			out = append(out, w)
		}
	}
	return out, judged
}

// exhaustedCodexWeekly は、まだリセットされていない codex の 5h より長い枠 (weekly) を使い切っているか。7d に限らない: codex の枠はどれを使い切っても
// codex は動かない。Percent は取得時に丸めた値なので、99.5% も使い切りに数える (残り 0.5% では run が持たない)。判定できた枠の数 (judged) には
// 数えない: 使い切っていない weekly を「判定できた」に数えると、5h が読めないときの rc=3 を weekly の値が隠す。
func exhaustedCodexWeekly(src source, w usage.Window, now time.Time) bool {
	return src == srcCodex && !w.Unused && w.Span() > 5*time.Hour && w.ResetAt.After(now) && w.Percent >= 100
}

func printCheck(e env, results []sourceResult, warn5h int) int {
	// over は出所をまたいで OR、判定不能は出所ごと: どれか 1 つでも判定できない出所があれば、残りが
	// 「超過なし」でも rc=3 (-source all で片方の判定不能がもう片方の緑に隠れないように)。
	over, unknown := false, len(results) == 0
	for _, r := range results {
		if r.err != nil {
			fmt.Fprintf(e.stderr, "ratelimit: %s: %v\n", r.src, r.err)
		}
		over1, judged := overLimit(r, e.now, warn5h)
		if judged == 0 {
			unknown = true
		}
		for _, w := range over1 {
			over = true
			fmt.Fprintf(e.stdout, "%s %s %d%% (%s にリセット%s)\n",
				r.src, w.Label, w.Percent, formatReset(w.ResetAt, e.now), r.accountNote("。"))
		}
	}
	switch {
	case over:
		return rcOver
	case unknown:
		return rcUnknown
	}
	return rcOK
}

func printLine(e env, results []sourceResult) int {
	if len(results) == 0 {
		fmt.Fprintln(e.stderr, "ratelimit: claude / codex のどちらの CLI も見つからない")
		return rcUnknown
	}
	rc := rcOK
	for _, r := range results {
		if r.err != nil {
			fmt.Fprintf(e.stderr, "ratelimit: %s: %v\n", r.src, r.err)
		}
		if len(r.windows) == 0 {
			rc = rcUnknown
			continue
		}
		snap := &usage.Snapshot{Windows: r.windows}
		line := usage.RenderLine(snap, e.now, e.colored)
		if r.src == srcClaude {
			// RenderLine は Claude を 5h / 7d だけ選ぶ。モデル別の週枠 (7d(Fable) 等) は足す。
			var extra []string
			for _, w := range r.windows {
				if w.Source == "" && strings.HasPrefix(w.Label, "7d(") && !w.Unused {
					extra = append(extra, fmt.Sprintf("%s:%d%%", w.Label, w.Percent))
				}
			}
			if len(extra) > 0 {
				line += " " + strings.Join(extra, " ")
			}
		}
		fmt.Fprintf(e.stdout, "%-6s %s  [%s%s]\n", r.src, line, formatAge(e.now.Sub(r.fetchedAt)), r.accountNote("・"))
	}
	return rc
}

type jsonWindow struct {
	Source     string    `json:"source"`
	Label      string    `json:"label"`
	Percent    int       `json:"percent"`
	ResetAt    time.Time `json:"resetAt,omitzero"`
	WindowMins int64     `json:"windowMins,omitempty"`
	Unused     bool      `json:"unused,omitempty"`
	FetchedAt  time.Time `json:"fetchedAt"`
	Desktop    bool      `json:"desktop,omitempty"` // アプリのアカウントの枠
}

func printJSON(e env, results []sourceResult) int {
	out := struct {
		Windows []jsonWindow `json:"windows"`
		Errors  []string     `json:"errors,omitempty"`
	}{Windows: []jsonWindow{}}
	rc := rcOK
	if len(results) == 0 {
		out.Errors = append(out.Errors, "claude / codex のどちらの CLI も見つからない")
		rc = rcUnknown
	}
	for _, r := range results {
		if r.err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", r.src, r.err))
		}
		if len(r.windows) == 0 {
			rc = rcUnknown
		}
		for _, w := range r.windows {
			out.Windows = append(out.Windows, jsonWindow{
				Source: string(r.src), Label: w.Label, Percent: w.Percent, ResetAt: w.ResetAt,
				WindowMins: w.WindowMins, Unused: w.Unused, FetchedAt: r.fetchedAt, Desktop: r.desktop,
			})
		}
	}
	enc := json.NewEncoder(e.stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return rcUnknown
	}
	return rc
}

func formatReset(t, now time.Time) string {
	t = t.Local()
	if y1, m1, d1 := t.Date(); y1 == now.Year() && m1 == now.Month() && d1 == now.Day() {
		return t.Format("15:04")
	}
	return t.Format("1/2 15:04")
}

func formatAge(d time.Duration) string {
	switch {
	// 自分より少し後に始まった更新の値を返したとき (fetchAndSave の競合の守り) は、fetchTimeout 以内だけ
	// 未来になる。それは正常なので「今取得」と出し、「未来」は時計の巻き戻しと言える幅に限る
	case d < -fetchTimeout:
		return "取得時刻が未来"
	case d < 0:
		return "今取得"
	case d < time.Minute:
		return "今取得"
	case d < time.Hour:
		return fmt.Sprintf("%d分前に取得", int(d/time.Minute))
	}
	return fmt.Sprintf("%d時間前に取得", int(d/time.Hour))
}
