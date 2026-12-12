package usage

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jiikko/dotfiles/src/tuikit/termwidth"
)

// colOf は行内の sub が始まる表示幅カラム位置を返す (CJK 幅考慮、ANSI 無し行専用)。
func colOf(t *testing.T, row, sub string) int {
	t.Helper()
	i := strings.Index(row, sub)
	if i < 0 {
		t.Fatalf("%q が %q に含まれない", sub, row)
	}
	return termwidth.Of(row[:i])
}

const sampleResult = `You are currently using your subscription to power your Claude Code usage

Current session: 2% used · resets Jul 22 at 3:09am (Asia/Tokyo)
Current week (all models): 29% used · resets Jul 24 at 8am (Asia/Tokyo)
Current week (Fable): 48% used · resets Jul 24 at 8am (Asia/Tokyo)

What's contributing to your limits usage?
Last 24h · 875 requests · 7 sessions`

func TestParse(t *testing.T) {
	now := time.Date(2026, 7, 21, 12, 0, 0, 0, time.Local)
	snap, err := Parse(sampleResult, now)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(snap.Windows) != 3 {
		t.Fatalf("枠数 = %d, want 3", len(snap.Windows))
	}

	w, ok := snap.Find("5h")
	if !ok {
		t.Fatal("5h 枠が見つからない")
	}
	if w.Percent != 2 {
		t.Errorf("5h percent = %d, want 2", w.Percent)
	}
	want := time.Date(2026, 7, 22, 3, 9, 0, 0, time.Local)
	if !w.ResetAt.Equal(want) {
		t.Errorf("5h ResetAt = %v, want %v", w.ResetAt, want)
	}

	wk, ok := snap.Find("7d")
	if !ok {
		t.Fatal("7d 枠が見つからない")
	}
	if wk.Percent != 29 {
		t.Errorf("7d percent = %d, want 29", wk.Percent)
	}
	// 正時 "8am" (分なし) が 8:00 としてパースされる回帰テスト。
	wantWk := time.Date(2026, 7, 24, 8, 0, 0, 0, time.Local)
	if !wk.ResetAt.Equal(wantWk) {
		t.Errorf("7d ResetAt = %v, want %v", wk.ResetAt, wantWk)
	}

	// Fable 週は別ラベルで格納される (既定描画には出ないが Snapshot には残る)。
	if _, ok := snap.Find("7d(Fable)"); !ok {
		t.Errorf("Fable 週枠のラベルが 7d(Fable) でない: %+v", snap.Windows)
	}
}

func TestParseYearRollover(t *testing.T) {
	// 12/31 時点で "Jan 1" のリセットは翌年になる。
	now := time.Date(2026, 12, 31, 23, 0, 0, 0, time.Local)
	snap, err := Parse("Current session: 5% used · resets Jan 1 at 2:00am (Asia/Tokyo)", now)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	w, _ := snap.Find("5h")
	if w.ResetAt.Year() != 2027 {
		t.Errorf("year rollover 失敗: %v", w.ResetAt)
	}
}

// am/pm が大文字でも枠を取りこぼさない (silent partial loss 回帰)。
func TestParseUppercaseMeridiem(t *testing.T) {
	now := time.Date(2026, 7, 21, 12, 0, 0, 0, time.Local)
	snap, err := Parse("Current session: 2% used · resets Jul 22 at 3:09PM (Asia/Tokyo)", now)
	if err != nil {
		t.Fatalf("大文字 PM でパース失敗: %v", err)
	}
	w, _ := snap.Find("5h")
	want := time.Date(2026, 7, 22, 15, 9, 0, 0, time.Local)
	if !w.ResetAt.Equal(want) {
		t.Errorf("3:09PM の解釈 = %v, want %v", w.ResetAt, want)
	}
}

func TestParseError(t *testing.T) {
	if _, err := Parse("no usage lines here", time.Now()); err == nil {
		t.Error("枠なしでエラーにならなかった")
	}
}

func TestRenderLine(t *testing.T) {
	now := time.Date(2026, 7, 21, 12, 0, 0, 0, time.Local)
	snap := &Snapshot{Windows: []Window{
		{Label: "5h", Percent: 2, ResetAt: time.Date(2026, 7, 22, 3, 9, 0, 0, time.Local)},
		{Label: "7d", Percent: 28, ResetAt: time.Date(2026, 7, 24, 7, 59, 0, 0, time.Local)},
		{Label: "7d(Fable)", Percent: 48, ResetAt: time.Date(2026, 7, 24, 7, 59, 0, 0, time.Local)},
	}}
	got := RenderLine(snap, now, false)
	// 5h: 12:00 → 翌日 3:09 = 15時間9分。7d: → 7/24 7:59 = 2日19時間59分。
	want := "5h:[▱▱▱▱▱▱▱▱▱▱]2%(残:15時間9分 / 7月22日03:09) 7d:[▰▰▰▱▱▱▱▱▱▱]28%(残:2日19時間 / 7月24日07:59)"
	if got != want {
		t.Errorf("RenderLine:\n got=%q\nwant=%q", got, want)
	}
}

func TestRenderTable(t *testing.T) {
	now := time.Date(2026, 7, 21, 12, 0, 0, 0, time.Local)
	snap := &Snapshot{Windows: []Window{
		{Label: "5h", Percent: 4, ResetAt: time.Date(2026, 7, 21, 16, 26, 0, 0, time.Local)},
		{Label: "7d", Percent: 29, ResetAt: time.Date(2026, 7, 26, 15, 0, 0, 0, time.Local)},
		{Label: "7d(Fable)", Percent: 48, ResetAt: now}, // 既定描画には出ない
	}}
	header, rows := RenderTable(snap, now, false)
	if want := "枠   使用                         残り / リセット"; header != want {
		t.Errorf("header:\n got=%q\nwant=%q", header, want)
	}
	if len(rows) != 2 {
		t.Fatalf("行数 = %d, want 2 (Fable は既定除外)", len(rows))
	}
	// 残り時間は 日/時間/分 の 3 列に右寄せ整列。時間・分は両行で常に出し (粒度を揃える)、
	// 日は 1 日以上のときだけ。各列は取りうる最大の幅 ("6日" / "23時間" / "59分" / "12月" / "31日") から始める
	// (値で列が広がって箱の幅が変わらないように)。
	if want := "5h   [▱▱▱▱▱▱▱▱▱▱]   4%       4時間26分 /  7月21日16:26"; rows[0] != want {
		t.Errorf("row0:\n got=%q\nwant=%q", rows[0], want)
	}
	if want := "7d   [▰▰▰▱▱▱▱▱▱▱]  29%   5日 3時間 0分 /  7月26日15:00"; rows[1] != want {
		t.Errorf("row1:\n got=%q\nwant=%q", rows[1], want)
	}
}

// 残り時間の単位とリセット時刻の桁位置が、月日/時分の桁数が違っても縦に揃う。
func TestRenderTableAlignsColumns(t *testing.T) {
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.Local)
	snap := &Snapshot{Windows: []Window{
		{Label: "5h", Percent: 4, ResetAt: time.Date(2026, 12, 28, 14, 30, 0, 0, time.Local)},
		{Label: "7d", Percent: 29, ResetAt: time.Date(2026, 7, 3, 9, 5, 0, 0, time.Local)},
	}}
	header, rows := RenderTable(snap, now, false)
	// " / " 区切り = 残り列の右端が両行で同じ桁 (残り時間の整列)。ヘッダーの区切りも
	// データ行と同じ桁に揃う (固定文字列ヘッダーだと横ずれする回帰の防止)。
	if a, b := colOf(t, rows[0], " / "), colOf(t, rows[1], " / "); a != b {
		t.Errorf("残り列の / 位置がずれる: %d vs %d\n%q\n%q", a, b, rows[0], rows[1])
	}
	if a, b := colOf(t, header, " / "), colOf(t, rows[0], " / "); a != b {
		t.Errorf("ヘッダーの / 位置がデータ行とずれる: %d vs %d\n%q\n%q", a, b, header, rows[0])
	}
	// リセット時刻 HH:MM が両行で同じ桁 (月日の桁数が違っても揃う)。
	if a, b := colOf(t, rows[0], "14:30"), colOf(t, rows[1], "09:05"); a != b {
		t.Errorf("リセット時刻の位置がずれる: %d vs %d\n%q\n%q", a, b, rows[0], rows[1])
	}
}

func TestBar(t *testing.T) {
	cases := map[int]string{
		0:   "[▱▱▱▱▱▱▱▱▱▱]",
		2:   "[▱▱▱▱▱▱▱▱▱▱]",
		13:  "[▰▱▱▱▱▱▱▱▱▱]",
		28:  "[▰▰▰▱▱▱▱▱▱▱]",
		50:  "[▰▰▰▰▰▱▱▱▱▱]",
		90:  "[▰▰▰▰▰▰▰▰▰▱]",
		100: "[▰▰▰▰▰▰▰▰▰▰]",
	}
	for pct, want := range cases {
		if got := bar(pct, false); got != want {
			t.Errorf("bar(%d) = %q, want %q", pct, got, want)
		}
	}
}

func TestFormatRemain(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{4*time.Hour + 39*time.Minute, "4時間39分"},
		{2*24*time.Hour + 9*time.Hour, "2日9時間"},
		{-time.Minute, "リセット済み"},
	}
	for _, c := range cases {
		if got := formatRemain(c.d); got != c.want {
			t.Errorf("formatRemain(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

func TestParseVersion(t *testing.T) {
	cases := map[string]string{
		"2.1.216 (Claude Code)\n": "2.1.216",
		"2.1.216":                 "2.1.216",
		"  1.0.0 (x)  ":           "1.0.0",
		"":                        "",
		"   \n":                   "",
	}
	for in, want := range cases {
		if got := parseVersion(in); got != want {
			t.Errorf("parseVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

// parseResetTime の 1 時間緩衝: リセット再計算のレースで「直近に過ぎたリセット」を翌年へ繰り上げ
// ない緩衝 (usage.go の -time.Hour)。定数を 0 に変えても既存 TestParse 系は green のままだった
// 無防備な意図的ロジックなので閾値を pin する。
func TestParseResetTimeOneHourBuffer(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)
	// 30 分前 (緩衝内) は当年のまま — レースで翌年へ繰り上げない
	within, err := parseResetTime("Jun 15", "11:30am", now)
	if err != nil {
		t.Fatal(err)
	}
	if within.Year() != now.Year() {
		t.Errorf("30分前 (緩衝内) が当年でない: %v", within)
	}
	// 2 時間前 (緩衝超え) は過去のリセット = 年境界とみなし翌年へ
	past, err := parseResetTime("Jun 15", "10:00am", now)
	if err != nil {
		t.Fatal(err)
	}
	if past.Year() != now.Year()+1 {
		t.Errorf("2時間前が翌年へ繰り上がらない: %v", past)
	}
}

// 取得中の場所取りの枠 (PendingWindows) は、届いた後と同じ幅の行で「取得中...」だけを出す。
func TestRenderTablePendingKeepsWidth(t *testing.T) {
	now := time.Date(2026, 7, 21, 12, 0, 0, 0, time.Local)
	got := (&Snapshot{}).With(Part{Windows: PendingWindows("", nil)})
	arrived := (&Snapshot{}).With(Part{Windows: []Window{
		{Label: "5h", Percent: 4, ResetAt: now.Add(4*time.Hour + 26*time.Minute)},
		{Label: "7d", Percent: 29, ResetAt: now.Add(5*24*time.Hour + 3*time.Hour)},
	}})
	// スピナーのコマを添えても同じ幅 (毎フレーム入れ替わるので、幅が動くと箱が震える)
	spun := got.Windows
	for i := range spun {
		spun[i].Spinner = "⠋"
	}
	_, rows := RenderTable(got, now, false)
	_, want := RenderTable(arrived, now, false)
	if len(rows) != len(want) {
		t.Fatalf("行の数 = %d, want %d: %q", len(rows), len(want), rows)
	}
	for i := range rows {
		if termwidth.Of(rows[i]) != termwidth.Of(want[i]) {
			t.Errorf("行 %d の幅 = %d, want %d:\n%q\n%q", i, termwidth.Of(rows[i]), termwidth.Of(want[i]), rows[i], want[i])
		}
		if !strings.Contains(rows[i], "⠋ 取得中...") || strings.Contains(rows[i], "/") || strings.Contains(rows[i], "%") {
			t.Errorf("場所取りの行が値や区切りを出す: %q", rows[i])
		}
	}
}

// 盤も、場所取りのカードで届いた後と同じ段の割り付けにする (段の罫線が同じ行に来る)。
func TestRenderDashboardPendingKeepsLayout(t *testing.T) {
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.Local)
	cx := Part{Source: SourceCodex, Windows: []Window{{Label: "cx7d", Source: SourceCodex, Percent: 12, WindowMins: 10080, ResetAt: now.Add(6 * 24 * time.Hour)}}}
	cl := Part{Windows: []Window{
		{Label: "5h", Percent: 34, WindowMins: 300, ResetAt: now.Add(4*time.Hour + 26*time.Minute)},
		{Label: "7d", Percent: 41, WindowMins: 10080, ResetAt: now.Add(5*24*time.Hour + 3*time.Hour)},
	}}
	rules := func(s *Snapshot) []int {
		var at []int
		for i, l := range RenderDashboard(s, now, 110, 34, false) {
			if strings.HasPrefix(l, "──") {
				at = append(at, i)
			}
		}
		return at
	}
	before := rules((*Snapshot)(nil).With(cx).With(Part{Windows: PendingWindows("", nil)}))
	after := rules((*Snapshot)(nil).With(cx).With(cl))
	if len(after) != 2 || fmt.Sprint(before) != fmt.Sprint(after) {
		t.Errorf("段の罫線の位置: 取得中 %v / 届いた後 %v", before, after)
	}
	lines := strings.Join(RenderDashboard((*Snapshot)(nil).With(cx).With(Part{Windows: PendingWindows("", nil)}), now, 110, 34, false), "\n")
	if strings.Count(lines, "復活まで") != 1 || strings.Count(lines, "想定") != 1 {
		t.Errorf("場所取りのカードが値の欄を出す (codex の 1 枚だけのはず):\n%s", lines)
	}
	if strings.Count(lines, "取得中...") != 2 {
		t.Errorf("Claude の 2 枚が場所取りになっていない:\n%s", lines)
	}
}

// codex の場所取りは、前回の枠の構成を写す (プランで 1 枠か 2 枠かが変わる)。無ければ weekly 1 枠。
func TestPendingWindowsCopiesCodexShape(t *testing.T) {
	like := []Window{{Label: "5h", Percent: 9}, {Label: "cx5h", Source: SourceCodex, WindowMins: 300, Percent: 3}, {Label: "cx7d", Source: SourceCodex, WindowMins: 10080}}
	got := PendingWindows(SourceCodex, like)
	if len(got) != 2 || got[0].Label != "cx5h" || got[1].Label != "cx7d" || !got[0].Pending || got[0].Percent != 3 || got[0].WindowMins != 300 {
		t.Errorf("前回の codex の形を写していない: %+v", got)
	}
	// 窓幅を持たない頃のキャッシュの Claude 枠は、既定の窓幅に戻す
	if got := PendingWindows("", []Window{{Label: "5h", Percent: 9}}); got[0].WindowMins != 300 || got[0].Percent != 9 {
		t.Errorf("Claude の窓幅 0 を写した: %+v", got[0])
	}
	if got := PendingWindows(SourceCodex, nil); len(got) != 1 || got[0].Label != "cx7d" {
		t.Errorf("前回が無いときの形: %+v", got)
	}
}

// 盤の場所取りのカードは、届いた後のカードと同じ見出しの形 (AA の 3 行か 1 行か) を採る。
func TestRenderDashboardPendingKeepsCardHead(t *testing.T) {
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.Local)
	cx := Part{Source: SourceCodex, Windows: []Window{{Label: "cx7d", Source: SourceCodex, Percent: 12, WindowMins: 10080, ResetAt: now.Add(6 * 24 * time.Hour)}}}
	cl := Part{Windows: []Window{
		{Label: "5h", Percent: 34, WindowMins: 300, ResetAt: now.Add(4*time.Hour + 26*time.Minute)},
		{Label: "7d", Percent: 41, WindowMins: 10080, ResetAt: now.Add(5*24*time.Hour + 3*time.Hour)},
	}}
	// 5h が前回も今回も未消費 (Unused) の場合も同じ形を取る (下の段の組み方が普通の枠と違う)
	unused := Part{Windows: []Window{{Label: "5h", WindowMins: 300, Unused: true}, cl.Windows[1]}}
	for _, arrivedPart := range []Part{cl, unused} {
		// 前回の値が今回に近ければ一致する (前回は 1 分前に取った 1 pt 低い値)
		like := (*Snapshot)(nil).With(arrivedPart).Windows
		for i := range like {
			if !like[i].Unused {
				like[i].Percent--
				like[i].ResetAt = like[i].ResetAt.Add(time.Minute)
			}
		}
		testPendingCardShape(t, now, cx, arrivedPart, like)
	}
}

func testPendingCardShape(t *testing.T, now time.Time, cx, cl Part, like []Window) {
	t.Helper()
	pendingSnap := (*Snapshot)(nil).With(cx).With(Part{Windows: PendingWindows("", like)})
	arrivedSnap := (*Snapshot)(nil).With(cx).With(cl)
	pc, ac := dialCards(pendingSnap), dialCards(arrivedSnap)
	if len(pc) != len(ac) {
		t.Fatalf("カードの数: 取得中 %d / 届いた後 %d", len(pc), len(ac))
	}
	// カード 1 枚の見出しと下の段の行数 (本体はその残り) が、あらゆる寸法で揃う
	mismatch := 0
	for w := 26; w <= 110; w += 3 {
		for h := 9; h <= 40; h++ {
			for i := range pc {
				ph, pf := cardFrame(pc[i], now, w, h, false, false)
				ah, af := cardFrame(ac[i], now, w, h, false, false)
				if len(ph) != len(ah) || len(pf) != len(af) {
					if mismatch++; mismatch <= 3 {
						t.Errorf("%s %dx%d: (見出し, 下の段) 取得中 (%d, %d) / 届いた後 (%d, %d)", pc[i].label, w, h, len(ph), len(pf), len(ah), len(af))
					}
				}
			}
		}
	}
	if mismatch > 3 {
		t.Errorf("ほか %d 件", mismatch-3)
	}
	// 段の罫線の位置も揃い、場所取りに前回の値の語が漏れない
	for w := 60; w <= 220; w += 16 {
		for h := 16; h <= 70; h += 6 {
			rules := func(s *Snapshot) string {
				var at []int
				for i, l := range RenderDashboard(s, now, w, h, false) {
					if strings.HasPrefix(l, "──") {
						at = append(at, i)
					}
				}
				return fmt.Sprint(at)
			}
			if p, a := rules(pendingSnap), rules(arrivedSnap); p != a {
				t.Errorf("%dx%d: 段の罫線の位置: 取得中 %s / 届いた後 %s", w, h, p, a)
			}
			if all := strings.Join(RenderDashboard(pendingSnap, now, w, h, false), "\n"); strings.Contains(all, "未消費") {
				t.Fatalf("%dx%d: 場所取りに前回の「未消費」が漏れた:\n%s", w, h, all)
			}
		}
	}
}

// 2.1.346 の result: session と週 (all models) の行は used と resets の間に経過の区切りを挟む。
const result2_1_346 = `Current session: 88% used · 3h 5m of 5h · resets Dec 12 at 9:30am (Asia/Tokyo)
Current week (all models): 23% used · day 3 of 7 · resets Dec 16 at 6pm (Asia/Tokyo)
Current week (Fable): 0% used · resets Dec 16 at 6pm (Asia/Tokyo)`

func TestParseReadsRowsWithProgressSeparator(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	snap, err := Parse(result2_1_346, now)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	for _, c := range []struct {
		label string
		pct   int
		reset time.Time
	}{
		{"5h", 88, time.Date(2026, 12, 12, 9, 30, 0, 0, time.Local)},
		{"7d", 23, time.Date(2026, 12, 16, 18, 0, 0, 0, time.Local)},
		{"7d(Fable)", 0, time.Date(2026, 12, 16, 18, 0, 0, 0, time.Local)},
	} {
		w, ok := snap.Find(c.label)
		if !ok {
			t.Fatalf("%s の枠が無い: %+v", c.label, snap.Windows)
		}
		if w.Percent != c.pct || !w.ResetAt.Equal(c.reset) {
			t.Errorf("%s = %d%% %v, want %d%% %v", c.label, w.Percent, w.ResetAt, c.pct, c.reset)
		}
	}
}

// resets を持つのに読めない行があれば、読めた枠だけの snapshot を成功にしない (5h が欠けたまま共有される)。
func TestParseFailsWhenRowWithResetsIsUnreadable(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	in := "Current session: 88% used · resets in 2 hours\n" +
		"Current week (Fable): 0% used · resets Dec 16 at 6pm (Asia/Tokyo)"
	snap, err := Parse(in, now)
	if err == nil {
		t.Fatalf("読めない行があるのに成功した: %+v", snap.Windows)
	}
	if !strings.Contains(err.Error(), "Current session") {
		t.Errorf("誤りに読めなかった行が無い: %v", err)
	}
}

// resets の無い行 (消費が始まっていない枠) は誤りにせず読み飛ばす。
func TestParseSkipsRowWithoutResets(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	snap, err := Parse("Current session: 0% used\nCurrent week (all models): 23% used · day 3 of 7 · resets Dec 16 at 6pm (Asia/Tokyo)", now)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, ok := snap.Find("5h"); ok {
		t.Errorf("resets の無い行を枠にした: %+v", snap.Windows)
	}
	if w, ok := snap.Find("7d"); !ok || w.Percent != 23 {
		t.Errorf("7d = %+v, %v", w, ok)
	}
}

// 2.1.346 で実測した stream-json の usage_report (値は観測のまま。result の文はわざと読めない形にし、構造から読んだことを見る)。
const streamWithLimits = `{"type":"assistant","usage_report":{"rate_limits":{"limits":[` +
	`{"kind":"session","group":"session","percent":6,"resets_at":"2026-12-12T13:40:00.482831+00:00","scope":null},` +
	`{"kind":"weekly_all","group":"weekly","percent":22,"resets_at":"2026-12-17T23:00:00.482852+00:00","scope":null},` +
	`{"kind":"weekly_scoped","group":"weekly","percent":0,"resets_at":"2026-12-17T23:00:00+00:00","scope":{"model":{"display_name":"Fable"},"surface":null}}` +
	`]}}}
{"type":"result","result":"Current session: 6% used · resets someday","is_error":false}`

func TestParseStreamReadsUsageReportLimits(t *testing.T) {
	snap, err := ParseStream([]byte(streamWithLimits), time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	for _, c := range []struct {
		label string
		pct   int
		reset time.Time
		mins  int64
	}{
		{"5h", 6, time.Date(2026, 12, 12, 13, 40, 0, 482831000, time.UTC), 5 * 60},
		{"7d", 22, time.Date(2026, 12, 17, 23, 0, 0, 482852000, time.UTC), 7 * 24 * 60},
		{"7d(Fable)", 0, time.Date(2026, 12, 17, 23, 0, 0, 0, time.UTC), 7 * 24 * 60},
	} {
		w, ok := snap.Find(c.label)
		if !ok {
			t.Fatalf("%s の枠が無い: %+v", c.label, snap.Windows)
		}
		if w.Percent != c.pct || !w.ResetAt.Equal(c.reset) || w.WindowMins != c.mins || w.Unused {
			t.Errorf("%s = %+v, want %d%% %v %d 分", c.label, w, c.pct, c.reset, c.mins)
		}
	}
}

// resets_at が null の枠は「枠はあるが消費が始まっていない」(Unused) として返し、欠けた枠にしない。
func TestParseStreamLimitWithoutResetIsUnused(t *testing.T) {
	out := `{"type":"assistant","usage_report":{"rate_limits":{"limits":[` +
		`{"kind":"session","percent":0,"resets_at":null,"scope":null},` +
		`{"kind":"weekly_all","percent":22,"resets_at":"2026-12-17T23:00:00+00:00","scope":null}]}}}
{"type":"result","result":"","is_error":false}`
	snap, err := ParseStream([]byte(out), time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	if w, ok := snap.Find("5h"); !ok || !w.Unused || !w.ResetAt.IsZero() {
		t.Errorf("5h = %+v, %v (Unused でリセット時刻なしを期待)", w, ok)
	}
}

const (
	limAll  = `{"kind":"weekly_all","percent":99,"resets_at":"2026-12-17T23:00:00+00:00","scope":null}`
	limSess = `{"kind":"session","percent":50,"resets_at":"2026-12-12T13:40:00+00:00","scope":null}`
)

// streamOf は limits (JSON の要素の列) と result の文から stream-json の出力を組む。
func streamOf(limits, result string) []byte {
	res, _ := json.Marshal(struct { // 文字列と bool だけの値は Marshal に失敗しない
		Type    string `json:"type"`
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
	}{"result", result, false})
	return []byte(`{"type":"assistant","usage_report":{"rate_limits":{"limits":[` + limits + `]}}}
` + string(res))
}

// 5h (scope の無い session) の値が欠ける・2 つあるときは、文へ落とさず誤りにする
// (-check は 5h だけで判定するので、5h の欠けた snapshot を成功にしない)。文はわざと読める形にしてある。
func TestParseStreamFailsWhenSessionIsUnreadable(t *testing.T) {
	for _, c := range []struct{ name, limits string }{
		{"使用率があるのにリセット時刻が無い", `{"kind":"session","percent":90,"resets_at":null,"scope":null},` + limAll},
		{"2 つある", limSess + "," + limSess + "," + limAll},
		{"時刻が読めない", `{"kind":"session","percent":50,"resets_at":"tomorrow","scope":null},` + limAll},
		{"使用率が無い", `{"kind":"session","percent":null,"resets_at":"2026-12-12T13:40:00+00:00","scope":null},` + limAll},
		{"使用率が負", `{"kind":"session","percent":-1,"resets_at":"2026-12-12T13:40:00+00:00","scope":null},` + limAll},
	} {
		if snap, err := ParseStream(streamOf(c.limits, result2_1_346), time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)); err == nil {
			t.Errorf("%s: 成功した: %+v", c.name, snap.Windows)
		}
	}
}

// 7d (scope の無い weekly_all) が読めないときは 7d を落として 5h を返す (pro-con は 7d を Missing として見せ、5h で絞る)。
func TestParseStreamDropsUnreadableWeeklyAll(t *testing.T) {
	for _, c := range []struct{ name, limits string }{
		{"使用率が無い", `{"kind":"weekly_all","percent":null,"resets_at":"2026-12-17T23:00:00+00:00","scope":null}`},
		{"2 つある", limAll + "," + limAll},
		{"使用率があるのにリセット時刻が無い", `{"kind":"weekly_all","percent":40,"resets_at":null,"scope":null}`},
	} {
		snap, err := ParseStream(streamOf(limSess+","+c.limits, result2_1_346), time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if w, ok := snap.Find("5h"); !ok || w.Percent != 50 {
			t.Errorf("%s: 5h = %+v, %v (構造の 50%% を期待)", c.name, w, ok)
		}
		if w, ok := snap.Find("7d"); ok {
			t.Errorf("%s: 読めない 7d を返した (文の 23%% を読んだなら文へ落ちている): %+v", c.name, w)
		}
	}
}

// 構造に判定の枠が 1 つでも在れば構造を土台にし、構造に無い枠だけを文で補う。
func TestParseStreamUsesLimitsWhenOneMainLimitIsMissing(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	snap, err := ParseStream(streamOf(limAll, result2_1_346), now)
	if err != nil {
		t.Fatalf("session の無い構造: %v", err)
	}
	if w, ok := snap.Find("7d"); !ok || w.Percent != 99 {
		t.Errorf("7d = %+v, %v (構造の 99%% を期待)", w, ok)
	}
	if w, ok := snap.Find("5h"); !ok || w.Percent != 88 {
		t.Errorf("構造に無い 5h = %+v, %v (文の 88%% で補うことを期待。種類の名前が変わった session は文にだけ出る)", w, ok)
	}
	// 週の枠を持たないプラン: 構造の session (0%・時刻なし) を Unused として読む。文の session の行は resets を持たない
	unused := `{"kind":"session","percent":0,"resets_at":null,"scope":null}`
	snap, err = ParseStream(streamOf(unused, "Current session: 0% used"), now)
	if err != nil {
		t.Fatalf("session だけの構造: %v", err)
	}
	if w, ok := snap.Find("5h"); !ok || !w.Unused {
		t.Errorf("5h = %+v, %v (Unused を期待)", w, ok)
	}
	// 構造の判定の枠がどれも読めなければ、空の snapshot を成功にしない
	bad := `{"kind":"weekly_all","percent":null,"resets_at":null,"scope":null},` +
		`{"kind":"weekly_scoped","percent":0,"resets_at":null,"scope":{"model":{"display_name":"Fable"}}}`
	if snap, err := ParseStream(streamOf(bad, "Current week (all models): 23% used · resets Dec 16 at 6pm (Asia/Tokyo)"), now); err == nil {
		t.Errorf("読める枠が無いのに成功した: %+v", snap.Windows)
	}
}

// 構造に判定の枠が無い (知らない種類・scope 付き・形の読めない要素だけ) ときは文を読む。
func TestParseStreamFallsBackToResultWithoutMainLimits(t *testing.T) {
	limits := `{"kind":"monthly","percent":1,"resets_at":"2026-12-31T00:00:00+00:00","scope":null},` +
		`{"kind":"session","percent":80,"resets_at":"2026-12-12T13:40:00+00:00","scope":{"model":{"display_name":"Opus"}}},` +
		`"壊れた要素"`
	snap, err := ParseStream(streamOf(limits, result2_1_346), time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local))
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	if w, ok := snap.Find("7d"); !ok || w.Percent != 23 {
		t.Errorf("7d = %+v, %v (文の 23%% を期待)", w, ok)
	}
	if _, ok := snap.Find("5h"); !ok {
		t.Errorf("5h が無い: %+v", snap.Windows)
	}
}

// scope の付いた session は 5h に数えない (scope の無い session の 50% を読む)。
func TestParseStreamIgnoresScopedSession(t *testing.T) {
	scoped := `{"kind":"session","percent":80,"resets_at":"2026-12-12T13:40:00+00:00","scope":{"model":{"display_name":"Opus"}}}`
	snap, err := ParseStream(streamOf(scoped+","+limSess+","+limAll, "読めない文"), time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	if w, ok := snap.Find("5h"); !ok || w.Percent != 50 {
		t.Errorf("5h = %+v, %v (scope の無い session の 50%% を期待)", w, ok)
	}
}

// 後の行の usage_report に limits が無くても、前の行で読んだ枠を使う。
func TestParseStreamKeepsLimitsFromEarlierReport(t *testing.T) {
	out := string(streamOf(limSess+","+limAll, "読めない文"))
	out = `{"type":"assistant","usage_report":{"rate_limits":{"limits":[]}}}` + "\n" + out
	i := strings.Index(out, "\n{\"type\":\"result\"")
	out = out[:i] + "\n" + `{"type":"assistant","usage_report":{"rate_limits":{}}}` + out[i:]
	snap, err := ParseStream([]byte(out), time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	if w, ok := snap.Find("5h"); !ok || w.Percent != 50 {
		t.Errorf("5h = %+v, %v", w, ok)
	}
}

// モデル別の週の枠は判定に使わないので、読めない行だけを捨て、構造 (5h 50% / 7d 99%) を使う。
func TestParseStreamDropsUnreadableScopedLimit(t *testing.T) {
	for _, c := range []struct{ name, scoped string }{
		{"scope が null", `{"kind":"weekly_scoped","percent":0,"resets_at":null,"scope":null}`},
		{"model が null (surface 別)", `{"kind":"weekly_scoped","percent":0,"resets_at":null,"scope":{"model":null,"surface":"web"}}`},
		{"名前が空", `{"kind":"weekly_scoped","percent":0,"resets_at":null,"scope":{"model":{"display_name":""}}}`},
		{"使用率があるのにリセット時刻が無い", `{"kind":"weekly_scoped","percent":5,"resets_at":null,"scope":{"model":{"display_name":"Fable"}}}`},
		{"model の型が違う", `{"kind":"weekly_scoped","percent":0,"resets_at":null,"scope":{"model":"Fable"}}`},
	} {
		snap, err := ParseStream(streamOf(limSess+","+limAll+","+c.scoped, "読めない文"), time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		s, okS := snap.Find("5h")
		w, okW := snap.Find("7d")
		if !okS || !okW || s.Percent != 50 || w.Percent != 99 || len(snap.Windows) != 2 {
			t.Errorf("%s: %+v (構造の 5h 50%% と 7d 99%% の 2 枠を期待)", c.name, snap.Windows)
		}
	}
	// 同じモデルの 2 行目 (surface 違い) は捨て、1 行目を残す
	two := `{"kind":"weekly_scoped","percent":3,"resets_at":"2026-12-17T23:00:00+00:00","scope":{"model":{"display_name":"Fable"}}},` +
		`{"kind":"weekly_scoped","percent":8,"resets_at":"2026-12-17T23:00:00+00:00","scope":{"model":{"display_name":"Fable"}}}`
	snap, err := ParseStream(streamOf(limSess+","+limAll+","+two, "読めない文"), time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("モデル別の重複: %v", err)
	}
	if w, ok := snap.Find("7d(Fable)"); !ok || w.Percent != 3 || len(snap.Windows) != 3 {
		t.Errorf("モデル別の重複: %+v", snap.Windows)
	}
}

// 100 を超える使用率は 100 として読み、構造を捨てない (上限に達したときこそ -check が超過を返す)。
func TestParseStreamClampsPercentOver100(t *testing.T) {
	over := `{"kind":"session","percent":104.5,"resets_at":"2026-12-12T13:40:00+00:00","scope":null}`
	snap, err := ParseStream(streamOf(over+","+limAll, "読めない文"), time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	if w, ok := snap.Find("5h"); !ok || w.Percent != 100 {
		t.Errorf("5h = %+v, %v (100 を期待)", w, ok)
	}
}

// 使用率を持たない Current の行 (超過枠など) は、resets があっても読めない行に数えない。
func TestParseSkipsCurrentRowWithoutPercent(t *testing.T) {
	in := "Current month (extra usage): $0.00 of $50 · resets Jan 1 at 12am\n" + result2_1_346
	snap, err := Parse(in, time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, ok := snap.Find("5h"); !ok {
		t.Errorf("5h が無い: %+v", snap.Windows)
	}
}

// 知らない種類は無視し、session と weekly_all が読めれば構造を使う (サーバが種類を足しただけで文へ落とさない)。
// モデル名に "all models" を含んでも、週の枠 (7d) と取り違えない。
func TestParseStreamUsesLimitsDespiteUnknownKindAndOddModelName(t *testing.T) {
	out := `{"type":"assistant","usage_report":{"rate_limits":{"limits":[` +
		`{"kind":"weekly_scoped","percent":7,"resets_at":"2026-12-17T23:00:00+00:00","scope":{"model":{"display_name":"Sonnet (all models)"}}},` +
		`{"kind":"monthly_extra","percent":null,"resets_at":null,"scope":null},` +
		`{"kind":"session","percent":6,"resets_at":"2026-12-12T13:40:00+00:00","scope":null},` +
		`{"kind":"weekly_all","percent":22,"resets_at":"2026-12-17T23:00:00+00:00","scope":null}]}}}
{"type":"result","result":"Current month (extra usage): $0.00 of $50 · resets Jan 1 at 12am","is_error":false}`
	snap, err := ParseStream([]byte(out), time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	if w, ok := snap.Find("7d"); !ok || w.Percent != 22 {
		t.Errorf("7d = %+v, %v (weekly_all の 22%% を期待)", w, ok)
	}
	if w, ok := snap.Find("5h"); !ok || w.Percent != 6 {
		t.Errorf("5h = %+v, %v", w, ok)
	}
	if w, ok := snap.Find("7d(Sonnet (all models))"); !ok || w.Percent != 7 {
		t.Errorf("モデル別の枠 = %+v, %v (%+v)", w, ok, snap.Windows)
	}
}

// 文の経路で、resets を持つのに読めない行の形を 1 つずつ誤りにする。
func TestParseFailsOnUnreadableRowShapes(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	const week = "\nCurrent week (all models): 23% used · resets Dec 16 at 6pm (Asia/Tokyo)"
	for _, c := range []struct{ name, row string }{
		{"日付として読めない", "Current session: 88% used · resets Feb 30 at 9am (Asia/Tokyo)"},
		{"大文字の Resets", "Current session: 88% used · Resets Dec 12 at 9:30am (Asia/Tokyo)"},
		{"後ろの別の resets まで伸びる", "Current session: 88% used · resets in 2h 5m · weekly 23% used · resets Dec 16 at 6pm (Asia/Tokyo)"},
		{"使用率が数として読めない", "Current session: 99999999999999999999% used · resets Dec 12 at 9:30am (Asia/Tokyo)"},
	} {
		if snap, err := Parse(c.row+week, now); err == nil {
			t.Errorf("%s: 成功した: %+v", c.name, snap.Windows)
		}
	}
}

// 文の経路で、モデル別の枠の行は読めなくても誤りにせず読み飛ばし、5h・7d の行は使用率の書式が違えば誤りにする。
func TestParseRequiresOnlyMainRowsToBeReadable(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	snap, err := Parse(result2_1_346+"\nCurrent week (Opus): 3% used · resets Dec 16, 6pm", now)
	if err != nil {
		t.Fatalf("モデル別の行が読めないだけで誤りにした: %v", err)
	}
	if _, ok := snap.Find("5h"); !ok {
		t.Errorf("5h が無い: %+v", snap.Windows)
	}
	for _, row := range []string{
		"Current session: <1% used · resets Dec 12 at 9:30am (Asia/Tokyo)",
		"Current session: 6.5% used · resets Dec 12 at 9:30am (Asia/Tokyo)",
		"Current session: 88% used · renews Dec 12 at 9:30am (Asia/Tokyo)",
	} {
		if snap, err := Parse(row+"\nCurrent week (all models): 23% used · resets Dec 16 at 6pm (Asia/Tokyo)", now); err == nil {
			t.Errorf("%q: 5h の行が読めないのに成功した: %+v", row, snap.Windows)
		}
	}
}

// 判定の枠の形 (型) が読めないときは、文に値が出るので文で読み直す。文がその枠を持たなければ、5h は誤り・7d は落とす。
func TestParseStreamRereadsMisshapedLimitFromResult(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	sessStr := `{"kind":"session","percent":"50","resets_at":"2026-12-12T13:40:00+00:00","scope":null}`
	snap, err := ParseStream(streamOf(sessStr+","+limAll, result2_1_346), now)
	if err != nil {
		t.Fatalf("session の型違い: %v", err)
	}
	if w, ok := snap.Find("5h"); !ok || w.Percent != 88 {
		t.Errorf("5h = %+v, %v (文の 88%% を期待)", w, ok)
	}
	if snap, err := ParseStream(streamOf(sessStr+","+limAll, "Current week (all models): 23% used · resets Dec 16 at 6pm (Asia/Tokyo)"), now); err == nil {
		t.Errorf("文に 5h が無いのに成功した: %+v", snap.Windows)
	}
	allStr := `{"kind":"weekly_all","percent":"99","resets_at":"2026-12-17T23:00:00+00:00","scope":null}`
	snap, err = ParseStream(streamOf(limSess+","+allStr, "読めない文"), now)
	if err != nil {
		t.Fatalf("weekly_all の型違いで文も読めない: %v", err)
	}
	if w, ok := snap.Find("5h"); !ok || w.Percent != 50 {
		t.Errorf("5h = %+v, %v (構造の 50%% を期待)", w, ok)
	}
	if w, ok := snap.Find("7d"); ok {
		t.Errorf("読めない 7d を返した: %+v", w)
	}
}

// 文で補うのは足りない枠だけで、構造から読めた枠の値は文で置き換えない。
func TestParseStreamKeepsLimitValuesWhenRereading(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	allStr := `{"kind":"weekly_all","percent":"99","resets_at":"2026-12-17T23:00:00+00:00","scope":null}`
	snap, err := ParseStream(streamOf(limSess+","+allStr, result2_1_346), now)
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	if w, ok := snap.Find("5h"); !ok || w.Percent != 50 {
		t.Errorf("5h = %+v, %v (構造の 50%% を期待。文は 88%%)", w, ok)
	}
	if w, ok := snap.Find("7d"); !ok || w.Percent != 23 {
		t.Errorf("7d = %+v, %v (形が読めないので文の 23%% を期待)", w, ok)
	}
	// 構造の 5h が Unused で、文の 5h の行は 0% で resets を持たない: 7d を読み直しても 5h は Unused のまま残る
	unused := `{"kind":"session","percent":0,"resets_at":null,"scope":null}`
	snap, err = ParseStream(streamOf(unused+","+allStr,
		"Current session: 0% used\nCurrent week (all models): 23% used · resets Dec 16 at 6pm (Asia/Tokyo)"), now)
	if err != nil {
		t.Fatalf("Unused の 5h: %v", err)
	}
	if w, ok := snap.Find("5h"); !ok || !w.Unused {
		t.Errorf("5h = %+v, %v (Unused のまま残ることを期待)", w, ok)
	}
}

// 鍵が無いのは値の null ではなく形のずれとして、文で読み直す。
func TestParseStreamRereadsLimitWithMissingKey(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	for _, c := range []struct{ name, sess string }{
		{"percent の鍵が無い", `{"kind":"session","utilization":50,"resets_at":"2026-12-12T13:40:00+00:00","scope":null}`},
		{"resets_at の鍵が無い", `{"kind":"session","percent":50,"resets":"2026-12-12T13:40:00+00:00","scope":null}`},
	} {
		snap, err := ParseStream(streamOf(c.sess+","+limAll, result2_1_346), now)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if w, ok := snap.Find("5h"); !ok || w.Percent != 88 {
			t.Errorf("%s: 5h = %+v, %v (文の 88%% を期待)", c.name, w, ok)
		}
	}
}

// 形の読めない 5h が未使用 (0%) なら、文の resets の無い 0% の行から Unused として読む。
// 読み直す枠と関係の無い文の行が読めなくても、読み直しは失敗しない。
func TestParseStreamRereadsUnusedSessionDespiteOtherUnreadableRow(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	sess0 := `{"kind":"session","percent":"0","resets_at":null,"scope":null}`
	snap, err := ParseStream(streamOf(sess0+","+limAll,
		"Current session: 0% used\nCurrent week (all models): 23% used · resets someday"), now)
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	if w, ok := snap.Find("5h"); !ok || !w.Unused {
		t.Errorf("5h = %+v, %v (Unused を期待)", w, ok)
	}
	if w, ok := snap.Find("7d"); !ok || w.Percent != 99 {
		t.Errorf("7d = %+v, %v (構造の 99%% を期待)", w, ok)
	}
}

// 文の経路で、5h・7d の行の使用率が小数で 0 より大きいのに resets が無ければ、読み飛ばさず誤りにする。
func TestParseFailsOnDecimalRowWithoutResets(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	if snap, err := Parse("Current session: 6.5% used\nCurrent week (all models): 23% used · resets Dec 16 at 6pm (Asia/Tokyo)", now); err == nil {
		t.Errorf("成功した: %+v", snap.Windows)
	}
}

// 構造に session が無く (種類の名前が変わった)、文の 5h の行も読めなければ、5h の欠けた snapshot を成功にしない。
func TestParseStreamFailsWhenSessionIsAbsentAndRowIsUnreadable(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	renamed := `{"kind":"five_hour","percent":50,"resets_at":"2026-12-12T13:40:00+00:00","scope":null}`
	for _, row := range []string{
		"Current session: 50% used · resets in 2 hours",
		"Current session: 6% consumed · 2h of 5h",
	} {
		snap, err := ParseStream(streamOf(renamed+","+limAll, row+"\nCurrent week (all models): 23% used · resets Dec 16 at 6pm (Asia/Tokyo)"), now)
		if err == nil {
			t.Errorf("%q: 成功した: %+v", row, snap.Windows)
		} else if !strings.Contains(err.Error(), "構造に session が無く") {
			t.Errorf("%q: 別の経路の誤り: %v", row, err)
		}
	}
}

// 構造にも文にも 5h が無ければ、5h の無い snapshot を返す (誤りにすると pro-con が 7d まで失う)。
func TestParseStreamReturnsWithoutSessionWhenNowhere(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	snap, err := ParseStream(streamOf(limAll, "Current week (all models): 23% used · resets Dec 16 at 6pm (Asia/Tokyo)"), now)
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	if w, ok := snap.Find("5h"); ok {
		t.Errorf("5h = %+v (無いことを期待)", w)
	}
	if w, ok := snap.Find("7d"); !ok || w.Percent != 99 {
		t.Errorf("7d = %+v, %v (構造の 99%% を期待)", w, ok)
	}
}

// 使用率が `<1%` の 5h の行は 0 より大きい: resets が無ければ読めない行にし、Unused として補わない。
func TestLessThanOnePercentRowIsNotUnused(t *testing.T) {
	now := time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local)
	const week = "\nCurrent week (all models): 23% used · resets Dec 16 at 6pm (Asia/Tokyo)"
	if snap, err := Parse("Current session: <1% used"+week, now); err == nil {
		t.Errorf("Parse が成功した: %+v", snap.Windows)
	}
	sessStr := `{"kind":"session","percent":"0.4","resets_at":null,"scope":null}`
	if snap, err := ParseStream(streamOf(sessStr+","+limAll, "Current session: <1% used"+week), now); err == nil {
		t.Errorf("ParseStream が <1%% の 5h を Unused として補った: %+v", snap.Windows)
	}
}

// 鍵の大文字小文字が違っても、値は読めるので形のずれにしない (構造の 50% を読む)。
func TestParseStreamAcceptsKeyCaseDifference(t *testing.T) {
	sess := `{"kind":"session","Percent":50,"Resets_At":"2026-12-12T13:40:00+00:00","scope":null}`
	snap, err := ParseStream(streamOf(sess+","+limAll, result2_1_346), time.Date(2026, 12, 12, 7, 35, 0, 0, time.Local))
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	if w, ok := snap.Find("5h"); !ok || w.Percent != 50 {
		t.Errorf("5h = %+v, %v (構造の 50%% を期待。文は 88%%)", w, ok)
	}
}
