package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// 記録の形は Claude Code 2.1.335 の transcript から写した。値 (id・時刻・文) は作った値
var t0 = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func at(sec float64) string {
	return t0.Add(time.Duration(sec * float64(time.Second))).Format(time.RFC3339Nano)
}

func line(t *testing.T, v map[string]any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func human(t *testing.T, sec float64, text string) string {
	return line(t, map[string]any{"type": "user", "timestamp": at(sec), "sessionId": "sess-a", "turnOrigin": "human",
		"message": map[string]any{"role": "user", "content": text}})
}

// humanBlocks は画像を貼ったときのように、text の block の list で来る人の発話
func humanBlocks(t *testing.T, sec float64, text string) string {
	return line(t, map[string]any{"type": "user", "timestamp": at(sec), "sessionId": "sess-a", "turnOrigin": "human",
		"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": text}, map[string]any{"type": "image"}}}})
}

func toolUse(t *testing.T, sec float64, req string, uses ...map[string]any) string {
	content := []any{}
	for _, u := range uses {
		content = append(content, u)
	}
	return line(t, map[string]any{"type": "assistant", "timestamp": at(sec), "sessionId": "sess-a", "requestId": req,
		"message": map[string]any{"stop_reason": "tool_use", "content": content}})
}

func bash(id, desc, cmd string, bg bool) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": "Bash",
		"input": map[string]any{"description": desc, "command": cmd, "run_in_background": bg}}
}

func tool(id, name string) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": map[string]any{}}
}

func result(t *testing.T, sec float64, id string, extra map[string]any) string {
	v := map[string]any{"type": "user", "timestamp": at(sec), "sessionId": "sess-a",
		"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id}}}}
	if extra != nil {
		v["toolUseResult"] = extra
	}
	return line(t, v)
}

func notification(t *testing.T, sec float64, id string) string {
	return line(t, map[string]any{"type": "user", "timestamp": at(sec), "sessionId": "sess-a", "turnOrigin": "task_notification",
		"message": map[string]any{"role": "user", "content": "<task-notification>\n<task-id>b1</task-id>\n<tool-use-id>" + id +
			"</tool-use-id>\n<status>completed</status>\n</task-notification>"}})
}

func answer(t *testing.T, sec float64, stop string) string {
	return line(t, map[string]any{"type": "assistant", "timestamp": at(sec), "sessionId": "sess-a",
		"message": map[string]any{"stop_reason": stop, "content": []any{map[string]any{"type": "text", "text": "done"}}}})
}

func stopHook(t *testing.T, sec float64, ms ...int64) string {
	infos := []any{}
	for _, m := range ms {
		infos = append(infos, map[string]any{"command": "hook.sh", "durationMs": m})
	}
	return line(t, map[string]any{"type": "system", "subtype": "stop_hook_summary", "timestamp": at(sec), "sessionId": "sess-a",
		"hookInfos": infos, "preventedContinuation": false})
}

func feedback(t *testing.T, sec float64) string {
	return line(t, map[string]any{"type": "user", "timestamp": at(sec), "sessionId": "sess-a", "isMeta": true,
		"message": map[string]any{"role": "user", "content": "Stop hook feedback:\n[hook.sh]: 続きを書く"}})
}

func compact(t *testing.T, sec float64, ms int64) string {
	return line(t, map[string]any{"type": "system", "subtype": "compact_boundary", "timestamp": at(sec), "sessionId": "sess-a",
		"compactMetadata": map[string]any{"trigger": "auto", "durationMs": ms}})
}

func parse(t *testing.T, lines ...string) *parsed {
	t.Helper()
	p, err := readTranscript(strings.NewReader(strings.Join(lines, "\n") + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func sec(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

func checkWhole(t *testing.T, a *analysis) {
	t.Helper()
	if got, want := a.totals.sum(), a.to.Sub(a.from); got != want {
		t.Fatalf("区分の合計 %s が範囲の長さ %s と一致しない: %v", got, want, a.totals)
	}
}

// 並べて打った組では短い呼び出しの結果が先に返ることも、長い呼び出しと同じ時刻に書かれることもある。
// 時間は結果が最後に返る長い Bash に付け、Edit には付けない (id は Edit が先に並ぶようにして、id の順で選んでも Bash にならないようにする)
func TestParallelGroupChargesTheLastResult(t *testing.T) {
	p := parse(t,
		human(t, 0, "直して"),
		toolUse(t, 2, "req_1", tool("a_early", "Edit"), bash("z_bash", "テストを回す", "make test", false), tool("a_same", "Edit")),
		result(t, 3, "a_early", nil),
		result(t, 62, "a_same", nil),
		result(t, 62, "z_bash", nil),
		answer(t, 70, "end_turn"),
		human(t, 100, "次"),
	)
	a := walk(p, time.Time{})
	checkWhole(t, a)
	if got := a.totals[catTest]; got != sec(60) {
		t.Errorf("テストの区分 = %s, want 1m0s (呼び出しから結果まで)", got)
	}
	if got := a.totals["Edit"]; got != 0 {
		t.Errorf("Edit に %s が付いた (並べて打った組の長い方の時間を短い方へ付けている)", got)
	}
	if got := a.totals[bucketModel]; got != sec(2+8) {
		t.Errorf("モデルの生成 = %s, want 10s", got)
	}
	if got := a.totals[catHuman]; got != sec(30) {
		t.Errorf("人の番 = %s, want 30s", got)
	}
	if len(a.requests) != 2 || a.requests[0].title != "直して" {
		t.Errorf("依頼の区切り = %+v", a.requests)
	}
}

// 優先順位 (Bash > サブエージェント) より、結果が最後に返ることを先に見る。結果の時刻を辿る前に結び付けていないと、
// 選ぶ時点でどの結果も空で、優先順位だけで短い Bash が選ばれる
func TestLongestResultWinsOverPriority(t *testing.T) {
	p := parse(t,
		human(t, 0, "x"),
		toolUse(t, 2, "req_1", bash("b1", "短い", "git status", false), tool("a1", "Agent")),
		result(t, 3, "b1", nil),
		result(t, 62, "a1", nil),
		answer(t, 63, "end_turn"),
	)
	a := walk(p, time.Time{})
	checkWhole(t, a)
	if got := a.totals["Agent"]; got != sec(60) {
		t.Errorf("Agent = %s, want 1m0s (結果が最後に返る呼び出しに全部)", got)
	}
	if got := a.totals[catBash]; got != 0 {
		t.Errorf("短い Bash に %s が付いた", got)
	}
}

// turn の途中の人の発話は turn を切らない。turn を始めたもの (ここでは別の session) はそのまま
func TestMidTurnHumanKeepsTrigger(t *testing.T) {
	p := parse(t,
		human(t, 0, "x"),
		answer(t, 1, "end_turn"),
		line(t, map[string]any{"type": "user", "timestamp": at(10), "sessionId": "sess-a", "turnOrigin": "peer", "isMeta": true,
			"message": map[string]any{"role": "user", "content": "<cross-session-message>…</cross-session-message>"}}),
		queued(t, 20, "prompt", "急ぎで"),
		answer(t, 40, "end_turn"),
	)
	a := walk(p, time.Time{})
	if got := a.triggers["別の起こし手: peer"]; got != sec(30) {
		t.Errorf("別の起こし手: peer = %s, want 30s (turn の途中の発話で起こし手を変えない)", got)
	}
}

// 背景の Bash は結果がすぐ返り、終わりは知らせで来る。turn が終わってから知らせまでは「手が空いて知らせを待つ」、知らせで始まった turn は「背景の知らせ」
func TestBackgroundBashEndsAtNotification(t *testing.T) {
	p := parse(t,
		human(t, 0, "回して"),
		toolUse(t, 1, "req_1", bash("b1", "全体の検証を背景で回す", "serial-run -- make test > out.log", true)),
		result(t, 1.5, "b1", map[string]any{"backgroundTaskId": "bg1", "backgroundOutputPath": "/tmp/x"}),
		answer(t, 3, "end_turn"),
		notification(t, 603, "b1"),
		answer(t, 610, "end_turn"),
	)
	a := walk(p, time.Time{})
	checkWhole(t, a)
	c := p.calls["b1"]
	if !c.bg || !c.end.Equal(t0.Add(sec(603))) {
		t.Fatalf("背景の呼び出しの終わり = bg %v end %v, want 知らせの時刻", c.bg, c.end)
	}
	if got := a.totals[bucketIdle]; got != sec(600) {
		t.Errorf("手が空いて知らせを待つ = %s, want 10m0s", got)
	}
	if got := a.triggers[triggerNotify]; got != sec(7) {
		t.Errorf("背景の知らせで始まった turn = %s, want 7s", got)
	}
	if got := a.totals[catTest]; got != sec(0.5) {
		t.Errorf("背景の Bash に前景の時間 %s が付いた (結果が返るまでの 0.5s だけのはず)", got)
	}
}

// 前景の上限を超えて背景へ回った Bash (timedOutAfterMs と backgroundTaskId が付く) と、非同期のサブエージェント (isAsync) も知らせで終わる
func TestTimedOutAndAsyncCallsAreBackground(t *testing.T) {
	p := parse(t,
		human(t, 0, "x"),
		toolUse(t, 1, "req_1", bash("b1", "長い検証", "make test", false), tool("a1", "Agent")),
		result(t, 2, "a1", map[string]any{"isAsync": true}),
		result(t, 121, "b1", map[string]any{"timedOutAfterMs": 120000, "backgroundTaskId": "bg2"}),
		notification(t, 300, "b1"),
		notification(t, 400, "a1"),
		answer(t, 401, "end_turn"),
	)
	a := walk(p, time.Time{})
	checkWhole(t, a)
	for _, id := range []string{"b1", "a1"} {
		if c := p.calls[id]; !c.bg || c.end.IsZero() {
			t.Errorf("%s: bg %v end %v, want 背景で、知らせの時刻で終わる", id, c.bg, c.end)
		}
	}
	if a.unmatchedNotices != 0 {
		t.Errorf("結び付かない知らせ %d", a.unmatchedNotices)
	}
}

func TestStopHookCompactionAndFeedbackAreCounted(t *testing.T) {
	p := parse(t,
		human(t, 0, "x"),
		answer(t, 5, "end_turn"),
		stopHook(t, 9, 1500, 2500),
		feedback(t, 9.5),
		compact(t, 40, 30000),
		line(t, map[string]any{"type": "user", "timestamp": at(41), "sessionId": "sess-a", "isCompactSummary": true,
			"message": map[string]any{"role": "user", "content": "This session is being continued"}}),
		answer(t, 50, "stop_sequence"),
		human(t, 80, "y"),
	)
	a := walk(p, time.Time{})
	checkWhole(t, a)
	if a.stopHooks != 1 || a.stopHookTime != sec(4) || a.stopFeedbacks != 1 {
		t.Errorf("Stop hook: %d 回 %s 差し戻し %d, want 1 回 4s 1", a.stopHooks, a.stopHookTime, a.stopFeedbacks)
	}
	if a.compactions != 1 || a.compactTime != sec(30) {
		t.Errorf("compaction: %d 回 %s, want 1 回 30s", a.compactions, a.compactTime)
	}
	if got := a.totals[bucketCompaction]; got != sec(31.5) {
		t.Errorf("時間の内訳の compaction = %s, want 31.5s (差し戻しの後から要約まで)", got)
	}
	if got := a.totals[bucketStopHook]; got != sec(4.5) {
		t.Errorf("Stop hook の実行 = %s, want 4.5s (turn の終わりから hook の記録と差し戻しの文まで)", got)
	}
	// stop_sequence (使用上限の知らせなど) で turn が終わり、次の人の発話までは人の番
	if got := a.totals[catHuman]; got != sec(30) {
		t.Errorf("人の番 = %s, want 30s (stop_sequence を turn の終わりに数える)", got)
	}
	if got := a.triggers[triggerFeedback]; got <= 0 {
		t.Errorf("Stop hook の差し戻しで始まった turn の時間が 0")
	}
}

// 人の発話は文字列のほか text の block の list でも来る。list の発話を落とすと依頼の区切りと人の番が消える
func TestHumanTextBlocksStartARequest(t *testing.T) {
	p := parse(t,
		humanBlocks(t, 0, "<pasted_content id=x>貼った</pasted_content> これを見て"),
		answer(t, 4, "end_turn"),
		human(t, 10, "次"),
	)
	a := walk(p, time.Time{})
	if len(a.requests) != 2 || a.requests[0].title != "[貼り付け] これを見て" {
		t.Fatalf("依頼 = %+v, want list の発話も依頼の始まり", a.requests)
	}
	if got := a.totals[catHuman]; got != sec(6) {
		t.Errorf("人の番 = %s, want 6s", got)
	}
}

// 記録は時刻順に書かれていない。時刻で並べ直してから区間を作る (並べ直さないと負の区間や二重の割り当てになる)
func TestRecordsAreSortedByTime(t *testing.T) {
	p := parse(t,
		human(t, 0, "x"),
		result(t, 20, "b1", nil),
		toolUse(t, 1, "req_1", bash("b1", "d", "make lint", false)),
		answer(t, 21, "end_turn"),
	)
	a := walk(p, time.Time{})
	checkWhole(t, a)
	if got := a.totals[catTest]; got != sec(19) {
		t.Errorf("lint の区分 = %s, want 19s", got)
	}
}

func TestSinceCutsTheRange(t *testing.T) {
	p := parse(t,
		human(t, 0, "x"),
		toolUse(t, 1, "req_1", bash("b1", "d", "make lint", false)),
		result(t, 101, "b1", nil),
		answer(t, 102, "end_turn"),
	)
	a := walk(p, t0.Add(sec(51)))
	checkWhole(t, a)
	if got := a.totals[catTest]; got != sec(50) {
		t.Errorf("--since の後の lint = %s, want 50s", got)
	}
}

func TestClassifyBash(t *testing.T) {
	for _, c := range []struct {
		cmd, desc string
		bg        bool
		want      string
	}{
		{"until [ -f out/rc ]; do sleep 10; done", "結果を読む", false, catWait},
		{"cat x", "検証の終わりを待つ", false, catWait},
		// 背景の Bash の中の再試行の sleep は前景を止めない
		{"for i in 1 2 3; do serial-run -- make test && break; sleep 30; done", "検証を回し直す", true, catTest},
		{"git -C /w push origin HEAD:master", "", false, catPush},
		{"bin/land /w", "", false, catPush},
		{"serial-run -- make -C macOS test", "", false, catTest},
		{"go test ./...", "", false, catTest},
		{"cd /w && bin/test-shared --filter FooTests", "", false, catTest},
		{"mutate-verify --file a", "", false, catMutate},
		{"python3 x.py", "壊す確認を流す", false, catMutate},
		{"codex exec -s read-only -", "", false, catCodex},
		{"git log --oneline", "", false, catBash},
	} {
		if got := classifyBash(c.cmd, c.desc, c.bg); got != c.want {
			t.Errorf("classifyBash(%q, %q, %v) = %q, want %q", c.cmd, c.desc, c.bg, got, c.want)
		}
	}
}

// queued_command は turn の途中に届いたもの。実物 (2.1.335) の形を写した
func queued(t *testing.T, sec float64, mode, prompt string) string {
	return line(t, map[string]any{"type": "attachment", "timestamp": at(sec), "sessionId": "sess-a",
		"attachment": map[string]any{"type": "queued_command", "commandMode": mode, "prompt": prompt, "isMeta": mode != "prompt"}})
}

// turn の途中に届いた背景の知らせは user の記録にならず queued_command で残る。読まないと背景の run の終わりが無くなる
func TestMidTurnNotificationEndsBackgroundCall(t *testing.T) {
	p := parse(t,
		human(t, 0, "x"),
		toolUse(t, 1, "r1", bash("b1", "背景で検証", "serial-run -- make test", true)),
		result(t, 1.5, "b1", map[string]any{"backgroundTaskId": "bg1"}),
		toolUse(t, 2, "r2", bash("b2", "読む", "cat a", false)),
		result(t, 200, "b2", nil),
		queued(t, 100, "task-notification", "<task-notification>\n<tool-use-id>b1</tool-use-id>\n<status>completed</status>\n</task-notification>"),
		queued(t, 150, "prompt", "テストの実行長いね？"),
		answer(t, 210, "end_turn"),
	)
	a := walk(p, time.Time{})
	checkWhole(t, a)
	if c := p.calls["b1"]; !c.end.Equal(t0.Add(sec(100))) {
		t.Errorf("背景の呼び出しの終わり = %v, want turn の途中の知らせの時刻", c.end)
	}
	if a.unmatchedNotices != 0 {
		t.Errorf("結び付かない知らせ %d", a.unmatchedNotices)
	}
	if len(a.requests) != 2 || a.requests[1].title != "テストの実行長いね？" {
		t.Errorf("turn の途中の人の発話が依頼に入っていない: %+v", a.requests)
	}
	if got := a.triggers[triggerHuman]; got != sec(210) {
		t.Errorf("人の発話で始まった turn = %s, want 3m30s (turn の途中の発話で turn は切れない)", got)
	}
}

// slash command・Esc での中断は人の操作で、その後に end_turn は来ない。次の発話までをモデルの生成に数えない
func TestHumanOperationEndsTheTurn(t *testing.T) {
	p := parse(t,
		human(t, 0, "x"),
		toolUse(t, 1, "r1", bash("b1", "d", "make lint", false)),
		line(t, map[string]any{"type": "user", "timestamp": at(5), "sessionId": "sess-a",
			"message": map[string]any{"role": "user", "content": "[Request interrupted by user for tool use]"}}),
		line(t, map[string]any{"type": "user", "timestamp": at(20), "sessionId": "sess-a",
			"message": map[string]any{"role": "user", "content": "<command-name>/model</command-name>"}}),
		human(t, 300, "y"),
	)
	a := walk(p, time.Time{})
	checkWhole(t, a)
	if got := a.totals[bucketModel]; got != sec(1) {
		t.Errorf("モデルの生成 = %s, want 1s (中断の後を数えない)", got)
	}
	if got := a.totals[catHuman]; got != sec(295) {
		t.Errorf("人の番 = %s, want 4m55s", got)
	}
}

// turnOrigin の無い古い transcript では、文の形から人の発話を推定する。しないと人の番が 0 になる
func TestLegacyTranscriptWithoutTurnOrigin(t *testing.T) {
	plain := func(sec float64, text string, meta bool) string {
		return line(t, map[string]any{"type": "user", "timestamp": at(sec), "sessionId": "sess-a", "isMeta": meta,
			"message": map[string]any{"role": "user", "content": text}})
	}
	p := parse(t,
		plain(0, "直して", false),
		answer(t, 5, "end_turn"),
		plain(6, "<system-reminder>x</system-reminder>", true),
		plain(60, "次", false),
		answer(t, 61, "end_turn"),
	)
	if !p.legacyHuman {
		t.Error("turnOrigin の無い transcript を古い形と判定していない")
	}
	a := walk(p, time.Time{})
	if len(a.requests) != 2 {
		t.Errorf("依頼 = %d, want 2", len(a.requests))
	}
	// isMeta の文 (6s) は turn を始めないので、turn の終わり (5s) から次の発話 (60s) までが人の番
	if got := a.totals[catHuman]; got != sec(55) {
		t.Errorf("人の番 = %s, want 55s", got)
	}
	// turnOrigin を持つ transcript では、turnOrigin の無い文を人の発話に数えない (別の session の知らせなど)
	q := parse(t, human(t, 0, "x"), answer(t, 1, "end_turn"), plain(30, "別の session から", false), answer(t, 31, "end_turn"))
	if q.legacyHuman || len(walk(q, time.Time{}).requests) != 1 {
		t.Error("turnOrigin を持つ transcript で、turnOrigin の無い文を人の発話にした")
	}
}

// --since の前の記録は状態を作るためだけに辿り、回数・一覧には数えない
func TestSinceCutsCountsAndLists(t *testing.T) {
	p := parse(t,
		human(t, 0, "x"),
		toolUse(t, 1, "r1", bash("b1", "前", "make lint", false)),
		result(t, 2, "b1", nil),
		answer(t, 3, "end_turn"),
		stopHook(t, 4, 1000),
		compact(t, 5, 1000),
		human(t, 100, "y"),
		toolUse(t, 101, "r2", bash("b2", "後", "make lint", false)),
		result(t, 102, "b2", nil),
		answer(t, 103, "end_turn"),
		stopHook(t, 104, 2000),
	)
	a := walk(p, t0.Add(sec(50)))
	if len(a.calls) != 1 || a.calls[0].id != "b2" || a.stopHooks != 1 || a.stopHookTime != sec(2) || a.compactions != 0 || len(a.requests) != 1 {
		t.Errorf("--since の後: calls %d stopHooks %d (%s) compactions %d requests %d, want 1 1 (2s) 0 1",
			len(a.calls), a.stopHooks, a.stopHookTime, a.compactions, len(a.requests))
	}
}

// 別の起こし手 (別の session の知らせ peer・host の注入) で始まった turn は、その起こし手に数える
func TestAutoPromptTrigger(t *testing.T) {
	p := parse(t,
		human(t, 0, "x"),
		answer(t, 1, "end_turn"),
		line(t, map[string]any{"type": "user", "timestamp": at(10), "sessionId": "sess-a", "turnOrigin": "peer", "isMeta": true,
			"message": map[string]any{"role": "user", "content": "<cross-session-message>…</cross-session-message>"}}),
		answer(t, 25, "end_turn"),
	)
	a := walk(p, time.Time{})
	if got := a.triggers["別の起こし手: peer"]; got != sec(15) {
		t.Errorf("別の起こし手: peer = %s, want 15s", got)
	}
	if got := a.totals[bucketIdle]; got != sec(9) {
		t.Errorf("手が空いて知らせを待つ = %s, want 9s", got)
	}
}

// sidechain (サブエージェントの記録) は本体の時間に数えない
func TestSidechainIsSkipped(t *testing.T) {
	side := line(t, map[string]any{"type": "assistant", "timestamp": at(500), "sessionId": "sess-a", "isSidechain": true,
		"message": map[string]any{"stop_reason": "end_turn", "content": []any{}}})
	p := parse(t, human(t, 0, "x"), answer(t, 2, "end_turn"), side)
	if a := walk(p, time.Time{}); a.to.Sub(a.from) != sec(2) {
		t.Errorf("範囲 = %s, want 2s (sidechain の記録で範囲が伸びた)", a.to.Sub(a.from))
	}
}

func TestHeadlineHidesPastesRemindersAndTokens(t *testing.T) {
	got := headline("<system-reminder>host の文</system-reminder>見て <pasted_content id=1>貼った秘密</pasted_content> sk-ABCDEFGHIJKLMNOPQRSTUVWXYZ012345 を")
	if strings.Contains(got, "host の文") || strings.Contains(got, "貼った秘密") || strings.Contains(got, "ABCDEFGHIJKLMNOP") {
		t.Errorf("headline = %q (host の文・貼り付けの中身・トークンが出た)", got)
	}
	if !strings.Contains(got, "見て") {
		t.Errorf("headline = %q (人の文が消えた)", got)
	}
}

func TestReadTranscriptRejectsEmptyAndShapeless(t *testing.T) {
	if _, err := readTranscript(strings.NewReader("")); err == nil {
		t.Error("空の transcript を受け入れた")
	}
	if _, err := readTranscript(strings.NewReader(`{"type":"queue-operation","timestamp":"2026-12-05T10:00:00Z"}` + "\n")); err == nil {
		t.Error("時間を割り当てる記録が無い transcript を受け入れた (形が変わったときに 0 の表を出す)")
	}
}

func TestReportDoesNotPrintCommands(t *testing.T) {
	p := parse(t,
		human(t, 0, "x"),
		toolUse(t, 1, "req_1", bash("b1", "鍵を使って取る", "curl -H 'Authorization: Bearer SECRET-TOKEN' https://x", false)),
		result(t, 3, "b1", nil),
		answer(t, 4, "end_turn"),
	)
	var out bytes.Buffer
	writeReport(&out, reportInput{path: "x.jsonl", parsed: p, an: walk(p, time.Time{})},
		reportOptions{top: 5, timeline: true, requests: true, skipped: true, location: time.UTC, stateDir: "/none"})
	if strings.Contains(out.String(), "SECRET-TOKEN") {
		t.Fatalf("出力に transcript のコマンドの本文が出た:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "鍵を使って取る") {
		t.Fatalf("description が出ていない:\n%s", out.String())
	}
}
