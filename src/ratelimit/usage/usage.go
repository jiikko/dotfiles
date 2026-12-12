// Package usage は Claude Code の `/usage` 出力と codex の rateLimits を取得・整形する。
//
// glogx / bubbletea には一切依存しない自己完結パッケージ (ユーザー要望 2026-07-21: 「切り離しやすく設計」)。
// 消費者は glogx (利用枠のオーバーレイ・ダッシュボード) と、この module の main (bin/ratelimit)。
// codex 側のデータ源と経路選定の理由は codex.go 冒頭を参照。
//
// データ源の注意: `/usage` の % は「このマシンのローカルセッションに基づく近似」で、
// 他デバイス・claude.ai の消費を含まない (出力自身がそう明記している)。リセット時刻は
// サーバのウィンドウ境界由来。`claude -p "/usage"` は LLM を呼ばない (num_turns=0・
// ゼロコスト) ため高速で、確認のために利用枠を減らさない。
// ただしサーバの `/api/oauth/usage` は 1 回ずつ叩くので、頻度には上限がある (shared.go)。
package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"subproc"

	"github.com/jiikko/dotfiles/src/termsafe"
)

// Window は 1 つの利用枠 (5h セッション / weekly) の残量とリセット時刻。
type Window struct {
	Label string // 表示用ラベル ("5h" / "7d" / "7d(Fable)" / "cx7d")
	// 🚨 `/usage` の**元ラベル**を持つ `Raw` フィールドは消した。
	// production の読み手が 0 の write-only で、しかも `usage_cache.go` の termsafe は
	// `Label` しか通さないため、**サニタイズ対象外の untrusted 文字列が永続キャッシュに
	// 載り続ける**形だった。既存キャッシュに `"Raw"` が残っていても、Go の JSON は
	// 未知フィールドを無視するので読み込みは壊れない。
	Percent int       // 使用率 0-100
	ResetAt time.Time // 枠がリセットされる時刻 (ローカルタイム)
	// Source は枠の出所 (SourceCodex = codex、空文字 = Claude Code)。omitempty により
	// codex 対応前のディスクキャッシュ (フィールドなし) は Claude 枠として読める。
	Source string `json:",omitempty"`
	// WindowMins は枠の長さ (分)。codex は API の windowDurationMins、Claude は元ラベル
	// ("Current session" 等) から確定する。0 = 不明 (窓幅を返さない codex 枠 / この項目が
	// 無い頃のディスクキャッシュ)。全画面ダッシュボードの盤はこれが無いと描けないので、
	// 不明のときはテキストカードへ落ちる (dial.go)。
	WindowMins int64 `json:",omitempty"`
	// Unused は「枠は存在するが、まだ消費が始まっていない」。この状態の枠はリセット時刻を
	// 持たない (codex の rateLimits は resetsAt を null で返す。窓は最初の消費で開くため、
	// 開いていない窓に締め切りは無い)。ResetAt はゼロ値で、経過率・残り時間は計算しない。
	// 🚨 この枠を「表示情報が欠けている」として読み飛ばさない。5h を使っていない
	// 時間帯にダッシュボードの 5h カードが黙って消え、壊れたように見える。
	// 「無い」と「まだ使っていない」は別の事実なので、型で区別して描画側に伝える。
	Unused bool `json:",omitempty"`
	// Pending は「この枠はまだ取得中」の場所取り (PendingWindows が作る。値は持たない)。取得を待つ間も
	// 表と盤のレイアウトを、届いた後と同じにするため。表示だけのもので、キャッシュへは書かない。
	Pending bool `json:"-"`
	// Spinner は場所取りの語の前に添えるスピナーのコマ (呼び出し側が毎フレーム入れ替える。空なら添えない)。
	Spinner string `json:"-"`
}

// pendingWord は場所取りの枠に出す語。
const pendingWord = "取得中..."

// pendingText は場所取りの枠に出す文字列 (スピナーのコマ + 語)。
func pendingText(w Window) string {
	if w.Spinner == "" {
		return pendingWord
	}
	return w.Spinner + " " + pendingWord
}

// PendingWindows は出所 src の場所取りの枠を返す。Claude は描く枠が defaultOrder で決まっているので
// 届いた後と同じ枠になる。codex は枠の構成がプランで変わるので、like (前回取れた枠。古くてよい) にある codex の枠の
// 形を写し、無ければよくある形 (weekly 1 枠) を置く (外れたら届いたときに行の数が変わる)。
//
// 値 (Percent / ResetAt) は表示しない目安で、盤のカードの見出しと下の段の形 (中央の大きな数字が入るか・下の段を
// 何行に畳むか。dial.go の renderCard / cardHead) を届いた後と揃えるために持つ。like の同じ枠の値 (前回) を写し、
// 無ければ 2 桁の使用率だけを置く (外れると盤のカードの中の形が変わりうる)。
func PendingWindows(src string, like []Window) []Window {
	const guess = 50
	// Unused も目安として残す (盤の下の段の形が変わるため)。場所取りのカードは語も値も描かない (dial.go の cardFrame / textCardBody)
	pending := func(w Window) Window {
		w.Pending = true
		return w
	}
	if src == SourceCodex {
		var ws []Window
		for _, w := range like {
			if w.Source == SourceCodex {
				ws = append(ws, pending(w))
			}
		}
		if len(ws) > 0 {
			return ws
		}
		week := int64((7 * 24 * time.Hour) / time.Minute)
		return []Window{{Label: codexLabel(&week), Source: SourceCodex, WindowMins: week, Percent: guess, Pending: true}}
	}
	prev := &Snapshot{Windows: like}
	// 窓幅は /usage の元ラベルから決める経路 (windowMinsFor) を通す (Claude 枠の窓幅の出典を 1 つに保つ)
	mins := map[string]int64{"5h": windowMinsFor("Current session"), "7d": windowMinsFor("Current week")}
	ws := make([]Window, 0, len(defaultOrder))
	for _, l := range defaultOrder {
		if w, ok := prev.Find(l); ok && w.Source == "" {
			if w.WindowMins == 0 {
				w.WindowMins = mins[l] // 窓幅を持たない頃のキャッシュ (Window.WindowMins の doc)
			}
			ws = append(ws, pending(w))
			continue
		}
		ws = append(ws, Window{Label: l, WindowMins: mins[l], Percent: guess, Pending: true})
	}
	return ws
}

// Span は枠の長さ。不明なら 0 (呼び出し側が「窓のどこにいるか」を出さない判断に使う)。
func (w Window) Span() time.Duration { return time.Duration(w.WindowMins) * time.Minute }

// Snapshot は `/usage` 一回分のパース結果。
type Snapshot struct {
	Windows []Window
	Version string // Claude Code の CLI バージョン ("2.1.216" 等)。取得失敗時は空
	// CodexVersion は codex CLI のバージョン ("0.144.6" 等)。未導入・取得失敗時は空
	// (omitempty により codex バージョン対応前のディスクキャッシュも欠損として読める)。
	CodexVersion string `json:",omitempty"`
	// ClaudeErr は Claude 側の最後の取得が失敗したときの理由 (Snapshot.With が載せ、Claude が取れたら消す)。
	// codex だけ取れた回も表示は成立するので、これが無いと呼び出し側は「Claude が取れない」ことも理由も
	// 知る手段が無い (前回の Claude 枠が残り続け、古い値が黙って表示される)。
	ClaudeErr string `json:",omitempty"`
}

// Find は label ("5h" / "7d" 等) に一致する Window を返す。
func (s *Snapshot) Find(label string) (Window, bool) {
	for _, w := range s.Windows {
		if w.Label == label {
			return w, true
		}
	}
	return Window{}, false
}

// claudeResult は `claude ... --output-format stream-json` の行の必要フィールドだけ。
type claudeResult struct {
	Type    string  `json:"type"`
	Result  *string `json:"result"`
	IsError bool    `json:"is_error"`
	// UsageReport は assistant 行 (local command の /usage) にだけ載る。rate_limits が null =
	// CLI がサーバから枠を受け取れなかった。キーごと無い (古い版) とは区別する。
	UsageReport *struct {
		RateLimits json.RawMessage `json:"rate_limits"`
	} `json:"usage_report"`
}

// streamResult は stream-json の行を集めた結果。
type streamResult struct {
	Result   string
	IsError  bool
	noLimits bool
	limits   []json.RawMessage // usage_report.rate_limits.limits の要素 (無い・空なら nil)
}

// reportLimit は usage_report.rate_limits.limits の 1 枠 (2.1.346 で実測した形)。
type reportLimit struct {
	Kind     string   `json:"kind"`      // "session" / "weekly_all" / "weekly_scoped"
	Percent  *float64 `json:"percent"`   // 使用率
	ResetsAt *string  `json:"resets_at"` // ISO 8601。null = 窓が開いていない
	Scope    *struct {
		Model *struct {
			DisplayName string `json:"display_name"`
		} `json:"model"`
	} `json:"scope"`
}

// scopedNameMax はモデル別の週の枠のラベルに入れるモデル名の上限 (字)。サーバの文字列で表の列幅を崩さない。
const scopedNameMax = 24

// limitWindow は 1 枠を Window にする。読めない (使用率が無い・負・時刻が読めない・使用率があるのにリセット時刻が無い) ときは誤り。
// 使用率が 100 を超えたら 100 として読む (上限に達した時点で枠を捨てると、-check が超過を返すべき時に判定不能になる)。
func limitWindow(l reportLimit, label string, mins int64) (Window, error) {
	if l.Percent == nil || *l.Percent < 0 {
		return Window{}, fmt.Errorf("%s の使用率を読めない", l.Kind)
	}
	w := Window{Label: label, Percent: int(math.Floor(min(*l.Percent, 100))), WindowMins: mins}
	switch {
	case l.ResetsAt != nil:
		t, err := time.Parse(time.RFC3339Nano, *l.ResetsAt)
		if err != nil {
			return Window{}, fmt.Errorf("%s のリセット時刻を読めない: %q", l.Kind, termsafe.ClipRunes(termsafe.PlainLine(*l.ResetsAt), 40))
		}
		w.ResetAt = t.Local()
	case w.Percent == 0:
		w.Unused = true // 窓が最初の消費で開く前 (Window.Unused の doc)
	default:
		// Unused にすると -check が超過を「未使用」と読む。推測で埋めない
		return Window{}, fmt.Errorf("%s は使用率 %d%% なのにリセット時刻が無い", l.Kind, w.Percent)
	}
	return w, nil
}

// limitsRead は windowsFromLimits の結果。
type limitsRead struct {
	main   map[string]Window // 判定の枠 (5h・7d) のうち値が読めたもの
	scoped []Window          // モデル別の週の枠
	known  bool              // 構造が判定の枠 (scope の無い session・weekly_all) を 1 つでも持つ
	seen   map[string]bool   // 構造に在った判定の枠のラベル (読めたかを問わない)
	reread []string          // 形 (型・鍵) が読めなかった判定の枠のラベル。文で読み直す
}

// windowsFromLimits は usage_report の枠を読む。known が偽なら、呼び出し側は文を読む。
// 値の欠け (使用率が null・負・時刻が読めない・使用率があるのにリセット時刻が null) は文で補わない:
// 文は同じ値から作られるので、値の欠けた枠は文にも出ない。形が読めない (型が違う・鍵が無い) 枠だけは文に値が出うるので、reread に載せる。
//   - 5h (session) の値が欠ける・2 つあるときは err。-check は 5h だけで判定するので、在るのに読めない 5h を成功にしない
//   - 7d (weekly_all) の値が欠ける・2 つあるときは、その枠を落とす。pro-con の usageOf は欠けた枠を Missing として画面に出し、
//     読める側で絞る (誤りにすると、5h まで失って 30 分後から絞らずに起動する)
//
// 要素は 1 つずつ decode する (判定に使わない枠の形が変わっただけで、構造全体を捨てさせない)。scope の付いた session・weekly_all は
// 判定の枠に数えない。モデル別の週の枠 (weekly_scoped) は、読めない行・名前の無い行 (scope は model の代わりに surface を持ちうる)・
// 同じラベルの 2 行目を捨てる。知らない種類は無視する (サーバが種類を足しただけで取得を失敗させない)。
func windowsFromLimits(limits []json.RawMessage) (limitsRead, error) {
	r := limitsRead{main: map[string]Window{}, seen: map[string]bool{}}
	week := windowMinsFor("Current week")
	type slot struct {
		w      Window
		n      int
		err    error
		shapes bool // 形が読めなかった (値の欠けではない)
	}
	judged := map[string]*slot{}
	scoped := map[string]bool{}
	for _, raw := range limits {
		var head struct {
			Kind  string          `json:"kind"`
			Scope json.RawMessage `json:"scope"`
		}
		if json.Unmarshal(raw, &head) != nil {
			continue
		}
		unscoped := len(head.Scope) == 0 || string(head.Scope) == "null"
		var label string
		var mins int64
		switch {
		case head.Kind == "session" && unscoped:
			label, mins = "5h", windowMinsFor("Current session")
		case head.Kind == "weekly_all" && unscoped:
			label, mins = "7d", week
		case head.Kind == "weekly_scoped":
			var l reportLimit
			if json.Unmarshal(raw, &l) != nil || l.Scope == nil || l.Scope.Model == nil {
				continue
			}
			name := termsafe.ClipRunes(termsafe.PlainLine(l.Scope.Model.DisplayName), scopedNameMax)
			label := "7d(" + name + ")"
			if name == "" || scoped[label] {
				continue
			}
			if w, err := limitWindow(l, label, week); err == nil {
				scoped[label] = true
				r.scoped = append(r.scoped, w)
			}
			continue
		default:
			continue
		}
		r.known, r.seen[label] = true, true
		sl := judged[label]
		if sl == nil {
			sl = &slot{}
			judged[label] = sl
		}
		sl.n++
		var l reportLimit
		if e := json.Unmarshal(raw, &l); e != nil {
			sl.err, sl.shapes = fmt.Errorf("%s の形が読めない: %w", head.Kind, e), true
			continue
		}
		// 鍵が無いのは値の null ではなく形のずれ (鍵の改名)。文には値が出うる
		// encoding/json は鍵の大文字小文字を区別せずに decode するので、有無の照合も区別しない
		var keys map[string]json.RawMessage
		if json.Unmarshal(raw, &keys) == nil {
			if k := missingKey(keys, "percent", "resets_at"); k != "" {
				sl.err, sl.shapes = fmt.Errorf("%s に %s の鍵が無い", head.Kind, k), true
				continue
			}
		}
		sl.w, sl.err = limitWindow(l, label, mins)
	}
	if sl := judged["5h"]; sl != nil && !(sl.n == 1 && sl.shapes) {
		if sl.n > 1 {
			return limitsRead{}, errors.New("session の枠が 2 つある")
		}
		if sl.err != nil {
			return limitsRead{}, sl.err
		}
	}
	for _, label := range []string{"5h", "7d"} {
		switch sl := judged[label]; {
		case sl == nil:
		case sl.n == 1 && sl.err == nil:
			r.main[label] = sl.w
		case sl.n == 1 && sl.shapes:
			r.reread = append(r.reread, label)
		}
	}
	return r, nil
}

// ParseStream は `claude -p /usage --output-format stream-json --verbose` の出力を Snapshot にする。
// サーバから枠を受け取れなかった (usage_report.rate_limits が null で、枠の行が無い) ときは errNoLimits を包んで返す。
// `claude -p /usage` を自分の引数で起こす呼び出し元 (pro-con の dispatcher) も、これと FetchShared を使う。
func ParseStream(out []byte, now time.Time) (*Snapshot, error) {
	res, err := parseStream(out)
	if err != nil {
		return nil, err
	}
	if res.IsError {
		return nil, errors.New("/usage がエラーを返した")
	}
	// 構造の枠を主に読む (文は表示のための書式で、CLI のバージョンで区切りが変わる)。文は構造に足りない判定の枠を補うときだけ読む
	lr, err := windowsFromLimits(res.limits)
	if err != nil {
		return nil, fmt.Errorf("/usage の利用枠を読めない: %w", err)
	}
	if lr.known {
		// 構造を土台にし、構造に無い・形の読めない判定の枠だけを文の同じラベルの行で補う (構造から読めた値は文で置き換えない)。
		// 補えなければ、形の読めない 5h は誤り、それ以外は欠けたまま返す
		rows := parseRows(res.Result, now)
		var ws []Window
		for _, label := range []string{"5h", "7d"} {
			if w, ok := lr.main[label]; ok {
				ws = append(ws, w)
				continue
			}
			// 構造に在って値が欠けた枠は補わない (文も同じ値から作られる。文の値を採ると欠けた値を推測で埋める)
			if lr.seen[label] && !slices.Contains(lr.reread, label) {
				continue
			}
			if w, ok := rows.find(label); ok {
				ws = append(ws, w)
				continue
			}
			if label != "5h" {
				continue
			}
			if slices.Contains(lr.reread, "5h") {
				return nil, errors.New("/usage の利用枠を読めない: session の形が読めず、文からも読めない")
			}
			if line, ok := rows.unreadOf("5h"); ok {
				return nil, fmt.Errorf("/usage の利用枠を読めない: 構造に session が無く、文の行も読めない: %q",
					termsafe.ClipRunes(termsafe.PlainLine(line), 80))
			}
			// 構造にも文にも 5h が無い: 5h の無い snapshot を返す (-check は判定不能になる)。窓の始まっていない 5h をサーバが省くのかは未確認
		}
		if len(ws) == 0 {
			return nil, errors.New("/usage の利用枠を読めない: 構造の判定の枠がどれも読めない")
		}
		return &Snapshot{Windows: append(ws, lr.scoped...)}, nil
	}
	snap, err := Parse(res.Result, now)
	switch {
	case err == nil:
		return snap, nil
	case res.noLimits:
		return nil, errNoLimits
	}
	// 実際に返った文の 1 行目を添える (未認証・書式変更などの原因を取り違えて見せない)
	if line := firstNonEmptyLine(res.Result); line != "" {
		return nil, fmt.Errorf("%w: %q", err, termsafe.ClipRunes(termsafe.PlainLine(line), 80))
	}
	return nil, err
}

// parseStream は stream-json の出力 (1 行 1 JSON) から result 行と usage_report を拾う。
// result 行は `result` キーを持ち、`type` が無いか "result" の行 (json 形式の 1 行も同じ形で読める)。
func parseStream(out []byte) (streamResult, error) {
	var res streamResult
	found := false
	for line := range strings.Lines(string(out)) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var r claudeResult
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return streamResult{}, fmt.Errorf("/usage 出力の JSON パース失敗: %w", err)
		}
		if r.UsageReport != nil {
			switch rl := r.UsageReport.RateLimits; {
			case string(rl) == "null":
				res.noLimits = true
			case len(rl) > 0:
				var v struct {
					Limits []json.RawMessage `json:"limits"`
				}
				// 形が想定と違えば構造を使わず文の解析に任せる (文の側が読めなければそこで誤りになる)。
				// 後の行の空の limits で、前の行で読んだ枠を消さない
				if json.Unmarshal(rl, &v) == nil && len(v.Limits) > 0 {
					res.limits = v.Limits
				}
			}
		}
		if r.Result != nil && (r.Type == "" || r.Type == "result") {
			res.Result, res.IsError, found = *r.Result, r.IsError, true
		}
	}
	if !found {
		return streamResult{}, errors.New("/usage 出力に result が無い")
	}
	return res, nil
}

// fetchClaude は `claude -p "/usage"` を実行して結果をパースする。呼び出し側は Fetch (shared.go) で、
// 全プロセス共有のゲートを通してからここへ来る。
//
// --output-format stream-json で読むのは、サーバが枠を返さなかったことを区別するため: CLI はそのとき
// 枠の行を黙って省くだけで、result の文面では「書式が変わって読めない」と見分けられない。assistant 行の
// usage_report.rate_limits が null なら errNoLimits にする (2.1.287 で実測。usage_report が無い版では
// 区別できず、従来どおりパースの失敗になる)。
//
// --model haiku を明示する: /usage はローカルコマンド処理で LLM を呼ばない
// (num_turns=0・total_cost_usd=0・duration_api_ms=0 を実測) ためモデル指定は結果に影響
// しないが、将来 /usage が推論を伴う実装に変わった場合に備え最小モデルへ固定しておく (保険)。
func fetchClaude(ctx context.Context) (*Snapshot, error) {
	// バージョンは /usage と独立なので並列取得して起動 fork の直列化を避ける。取得失敗は
	// 致命ではない (バージョン表示が消えるだけ) ため error は握りつぶし空文字にする。
	verCh := make(chan string, 1)
	go func() { verCh <- FetchVersion(ctx) }()

	cmd := subproc.CommandContext(ctx, "claude", "-p", "/usage", "--model", "haiku", "--output-format", "stream-json", "--verbose")
	// claude -p は cwd の project にセッション記録 (~/.claude/projects/<cwd>/*.jsonl) を作る (実測 2026-09-26)。
	// 呼び出し元の cwd (glogx / hook ならユーザーの作業 repo) のままだと、その repo の --resume 一覧に
	// /usage だけのセッションが取得のたびに溜まるので、一時ディレクトリで起こして 1 か所に寄せる。
	// 一時ディレクトリが無い環境 (TMPDIR の指す先が消えた等) では起動自体が失敗するので、そのときは
	// 呼び出し元の cwd のまま起こす (記録の寄せ先より取得の成功を優先する)。
	if fi, err := os.Stat(os.TempDir()); err == nil && fi.IsDir() {
		cmd.Dir = os.TempDir()
	}
	// exit status だけでは原因 (PATH 上の別の claude が壊れている等) が分からないので、
	// stderr の最初の行を失敗の理由に添える。
	stderr := &headWriter{max: stderrKeep}
	cmd.Stderr = stderr
	out, err := cmd.Output()
	if err != nil {
		// stderr は端末へ出る (ratelimit の -refresh / glogx) ので、ここで制御列を落とす
		if line := termsafe.PlainLine(firstNonEmptyLine(stderr.buf.String())); line != "" {
			return nil, fmt.Errorf("claude /usage 実行失敗: %w: %s", err, line)
		}
		return nil, fmt.Errorf("claude /usage 実行失敗: %w", err)
	}
	snap, err := ParseStream(out, time.Now())
	if err != nil {
		return nil, err
	}
	snap.Version = <-verCh
	return snap, nil
}

// FetchVersion は `claude --version` から CLI バージョン番号だけを取り出す。
// 出力例: "2.1.216 (Claude Code)" → "2.1.216"。取得・パース失敗はすべて空文字を返す
// (バージョン表示は付加情報であり、欠けても呼び出し側の主処理は成立させる)。
func FetchVersion(ctx context.Context) string {
	cmd := subproc.CommandContext(ctx, "claude", "--version")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return parseVersion(string(out))
}

// parseVersion は `claude --version` の出力先頭トークンを返す純関数 (テスト容易性のため分離)。
// "2.1.216 (Claude Code)" → "2.1.216"。空・空白のみは空文字。
func parseVersion(out string) string {
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// 例: "Current session: 2% used · resets Jul 22 at 3:09am (Asia/Tokyo)"
// 中点は環境により U+00B7 (·) のことがあるため \s+.\s+ で 1 文字だけ許容する。
// 時刻は "3:10am" (分あり) と "8am" (正時・分なし) の両形式があり、am/pm は大文字表記でも
// 1 枠だけ黙って欠落しないよう case-insensitive にする (parseResetTime 側で小文字化して parse)。
// used と resets の間には経過の区切り ("3h 5m of 5h ·" / "day 3 of 7 ·") が挟まることがある (2.1.346)。
var lineRe = regexp.MustCompile(
	`^(Current [^:]+):\s*(\d+)%\s+used\s+.\s+(.*?\s+.\s+)?resets\s+([A-Z][a-z]{2}\s+\d{1,2})\s+at\s+(\d{1,2}(?::\d{2})?\s*(?i:[ap]m))`)

// headRe は枠の行の頭 (元のラベル)。
var headRe = regexp.MustCompile(`^(Current [^:]+):`)

// pctRe は枠の行の使用率。
var pctRe = regexp.MustCompile(`^Current [^:]+:\s*(<?\d+(?:\.\d+)?)%\s+used`)

// missingKey は want のうち keys に無い最初の鍵を返す (大文字小文字は区別しない)。全部あれば "" を返す。
func missingKey(keys map[string]json.RawMessage, want ...string) string {
next:
	for _, w := range want {
		for k := range keys {
			if strings.EqualFold(k, w) {
				continue next
			}
		}
		return w
	}
	return ""
}

// positivePct は pctRe が取った使用率が 0 より大きいか (`<1` は 0 より大きい)。
func positivePct(s string) bool {
	if strings.HasPrefix(s, "<") {
		return true
	}
	f, err := strconv.ParseFloat(s, 64)
	return err == nil && f > 0
}

// Parse は `/usage` の result 文字列から利用枠を抽出する。now はリセット時刻の年補完に使う
// (`/usage` は年を出力しないため)。1 枠も取れなければエラー。
// 5h・7d の行 (`Current session`・`Current week (all models)`) が読めなければエラーにする: 読める枠だけを返すと、
// 5h が欠けた snapshot が成功として共有のキャッシュに載り、読み手 (-check・pro-con) は欠けたことを知らずに判定不能や「枠が無い」になる。
// モデル別の枠・超過枠の行は、読めなければ読み飛ばす (判定に使わない)。使用率 0 で resets の無い 5h・7d の行 (消費が始まっていない枠) も読み飛ばす
// (pro-con の usageOf はその枠を 0% として扱う)。
func Parse(result string, now time.Time) (*Snapshot, error) {
	rows := parseRows(result, now)
	if len(rows.unread) > 0 {
		return nil, fmt.Errorf("/usage 出力の利用枠の行を読めない (%d 行): %q", len(rows.unread),
			termsafe.ClipRunes(termsafe.PlainLine(rows.unread[0].line), 80))
	}
	if len(rows.ws) == 0 {
		return nil, errors.New("/usage 出力から利用枠を検出できず")
	}
	return &Snapshot{Windows: rows.ws}, nil
}

// textRows は result の文の枠の行を 1 行ずつ読んだ結果。
type textRows struct {
	ws     []Window
	unused map[string]string // 使用率 0 で resets の無い 5h・7d の行 (消費が始まっていない枠) のラベル → 元のラベル
	unread []unreadRow       // 5h・7d の行のうち、消費が始まっていない形でもなく読めないもの
}

type unreadRow struct{ label, line string }

// unreadOf は label の読めない行を返す。
func (r textRows) unreadOf(label string) (string, bool) {
	for _, u := range r.unread {
		if u.label == label {
			return u.line, true
		}
	}
	return "", false
}

// find は label の枠を返す。行が読めていればその値、使用率 0 で resets の無い行なら Unused の枠。
func (r textRows) find(label string) (Window, bool) {
	for _, w := range r.ws {
		if w.Label == label {
			return w, true
		}
	}
	if raw, ok := r.unused[label]; ok {
		return Window{Label: label, Unused: true, WindowMins: windowMinsFor(raw)}, true
	}
	return Window{}, false
}

func parseRows(result string, now time.Time) textRows {
	rows := textRows{unused: map[string]string{}}
	for line := range strings.Lines(result) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Current ") {
			continue
		}
		label, mustRead := "", false
		if h := headRe.FindStringSubmatch(line); h != nil {
			label = labelFor(strings.TrimSpace(h[1]))
			hasResets := strings.Contains(strings.ToLower(line), "resets")
			used := pctRe.FindStringSubmatch(line)
			judged := label == "5h" || label == "7d"
			// 5h・7d の行は、消費が始まっていない形 (使用率 0 で resets が無い) のほかは読めなければ誤りにする
			unusedRow := !hasResets && used != nil && !positivePct(used[1])
			mustRead = judged && !unusedRow
			if judged && unusedRow {
				rows.unused[label] = strings.TrimSpace(h[1])
				continue
			}
		}
		m := lineRe.FindStringSubmatch(line)
		// 区切りの部分に resets があれば、日付の形に合わない resets を飛ばして後ろの別の resets を読んだ形なので採らない
		ok := m != nil && !strings.Contains(strings.ToLower(m[3]), "resets")
		var pct int
		var reset time.Time
		if ok {
			var err error
			pct, err = strconv.Atoi(m[2])
			ok = err == nil
		}
		if ok {
			var err error
			reset, err = parseResetTime(m[4], m[5], now)
			ok = err == nil
		}
		if !ok {
			if mustRead {
				rows.unread = append(rows.unread, unreadRow{label, line})
			}
			continue
		}
		raw := strings.TrimSpace(m[1])
		rows.ws = append(rows.ws, Window{
			Label:      labelFor(raw),
			Percent:    pct,
			ResetAt:    reset,
			WindowMins: windowMinsFor(raw),
		})
	}
	return rows
}

// labelFor は `/usage` の元ラベルを短い表示ラベルへ写像する。
func labelFor(raw string) string {
	switch {
	case strings.HasPrefix(raw, "Current session"):
		return "5h"
	case strings.Contains(raw, "all models"):
		return "7d"
	case strings.HasPrefix(raw, "Current week"):
		// week(all models) 以外の週枠 (Fable 等)。括弧内をそのまま添える。
		if i := strings.Index(raw, "("); i >= 0 {
			return "7d" + strings.TrimSuffix(raw[i:], ")") + ")"
		}
		return "7d"
	}
	return raw
}

// windowMinsFor は `/usage` の元ラベルから枠の長さ (分) を決める。Claude 側は窓幅を出力
// しないので、ラベルの語が唯一の出典になる ("Current session" = 5 時間、"Current week" 系 =
// 7 日)。未知のラベルは 0 (不明) にして、推測で盤を描かせない。
func windowMinsFor(raw string) int64 {
	switch {
	case strings.HasPrefix(raw, "Current session"):
		return int64((5 * time.Hour) / time.Minute)
	case strings.HasPrefix(raw, "Current week"):
		return int64((7 * 24 * time.Hour) / time.Minute)
	}
	return 0
}

// parseResetTime は "Jul 22" + "3:09am" をローカルタイムの時刻へ変換する。`/usage` は年を
// 出さないため now の年を補い、過去に落ちた場合 (年末→年始境界) だけ翌年へ繰り上げる。
func parseResetTime(date, clock string, now time.Time) (time.Time, error) {
	clock = strings.ToLower(strings.ReplaceAll(clock, " ", "")) // "8PM" → "8pm" (Go の layout は小文字 pm)
	layout := "Jan 2 3:04pm"                                    // "3:10am"
	if !strings.Contains(clock, ":") {
		layout = "Jan 2 3pm" // 正時 "8am"
	}
	t, err := time.ParseInLocation(layout, date+" "+clock, time.Local)
	if err != nil {
		return time.Time{}, err
	}
	res := time.Date(now.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
	// リセットは常に未来。1 時間以上過去なら年境界とみなし翌年へ (誤差吸収に 1h の緩衝)。
	if res.Before(now.Add(-time.Hour)) {
		res = res.AddDate(1, 0, 0)
	}
	return res, nil
}

// firstNonEmptyLine は s の空白以外を含む最初の行を前後の空白を落として返す (無ければ空)。
func firstNonEmptyLine(s string) string {
	for line := range strings.Lines(s) {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

// stderrKeep は失敗の理由のために残す stderr の先頭のバイト数 (最初の行しか使わない)。
const stderrKeep = 4096

// headWriter は先頭 max バイトだけを残して残りを捨てる io.Writer。子の stderr を上限なしに
// メモリへ溜めない (Output が Stderr=nil のときに使う内部バッファも上限つき)。
type headWriter struct {
	buf bytes.Buffer
	max int
}

func (w *headWriter) Write(p []byte) (int, error) {
	if room := w.max - w.buf.Len(); room > 0 {
		w.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil // 捨てた分も書けたことにする (子を EPIPE で止めない)
}
