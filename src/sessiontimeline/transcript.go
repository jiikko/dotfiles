package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// eventKind は時刻で並べた記録の種類。時間の割り当て (timeline.go の walk) が次の記録の種類を見て区分を決める
type eventKind int

const (
	evToolStart      eventKind = iota // assistant の tool_use
	evToolResult                      // user の tool_result
	evNotification                    // 背景の Bash・非同期のサブエージェントの終わりの知らせ (<task-notification>)
	evHuman                           // 人の発話 (turnOrigin = "human")
	evHumanMidTurn                    // turn の途中に人が送った発話 (queued_command の prompt)。turn は続く
	evHumanOp                         // 人の操作 (slash command・Esc での中断)。turn はそこで終わる
	evAutoPrompt                      // 人以外が始めた turn (別の session の知らせ・host の注入・予約)
	evStopFeedback                    // Stop hook の差し戻し (block されて続きを処理させる文)
	evAssistant                       // assistant の記録 (道具を呼ばないもの)
	evTurnEnd                         // assistant の stop_reason が tool_use 以外 (end_turn・stop_sequence)
	evStopHook                        // system/stop_hook_summary (hook が走り終えた)
	evCompact                         // system/compact_boundary
	evCompactSummary                  // compaction の後の続きの要約 (isCompactSummary)
)

type event struct {
	at   time.Time
	kind eventKind
	seq  int // ファイルの中の位置 (同じ時刻の記録の順を保つ)

	toolID string // evToolStart / evToolResult / evNotification
	tool   *call  // evToolStart

	// evToolResult: 結果がすぐ返り、終わりは後の知らせで来る呼び出し (背景の Bash・非同期のサブエージェント・前景から背景へ回った Bash)
	backgrounded bool
	overran      bool // backgrounded のうち、前景で打って背景へ回ったもの (上限 timedOutAfterMs を超えた・知らせを渡すために回した)

	// evNotification: turn を起こす知らせか。turnOrigin を持つ最初の記録より後では、turnOrigin の無い知らせの後にモデルは応答しない
	// (2.1.335 の transcript 300 本で、task_notification の知らせ 1245 件のうち 1231 件は次の記録が応答。turnOrigin の無い知らせは 53 件中 0 件)
	wakes bool

	durationMs  int64  // evStopHook (hook の所要の合計) / evCompact
	origin      string // evAutoPrompt の turnOrigin
	text        string // evHuman / evHumanMidTurn の先頭 (依頼の見出し)
	hookBlocked bool   // evStopHook
	plainText   bool   // evAutoPrompt のうち turnOrigin が無く、文の形が人の発話のもの (turnOrigin の無い古い transcript で人の発話とみなす)
}

// call は道具の呼び出し 1 回
type call struct {
	id       string
	name     string
	desc     string
	category string
	start    time.Time
	result   time.Time // 結果の記録の時刻 (前景ならここで終わる)
	end      time.Time // 背景へ回ったものは知らせの時刻。知らせが無ければ zero
	bg       bool      // 結果がすぐ返り、終わりは知らせで来る
	overran  bool      // 前景で打ち、背景へ回った (上限 timedOutAfterMs を超えた・知らせを渡すために回した)。結果までは前景で待った
	request  string    // 同じ応答の中で並べて打った呼び出しの組 (assistant の requestId)
	paths    []string  // コマンドに出てくる絶対パス (serial-run の行の推定の照合に使う)
	cmd      string    // 区分と照合にだけ使い、出力しない (秘密を含みうる)
}

// parsed は transcript を読んだ結果
type parsed struct {
	sessionID string
	events    []event
	calls     map[string]*call
	skipped   map[string]int // 読み飛ばした記録の種類ごとの件数 (時間の割り当てに使わない種類・形の分からない行)
	lines     int
	// legacyHuman は turnOrigin を持つ記録が 1 つも無かった (古い transcript)。人の発話を文の形で推定したことを出力に出す
	legacyHuman bool
}

// rawRecord は transcript の 1 行のうち使うフィールド。Claude Code 2.1.335 の transcript から写した
type rawRecord struct {
	Type              string                       `json:"type"`
	Subtype           string                       `json:"subtype"`
	Timestamp         string                       `json:"timestamp"`
	SessionID         string                       `json:"sessionId"`
	IsSidechain       bool                         `json:"isSidechain"`
	IsMeta            bool                         `json:"isMeta"`
	IsCompactSummary  bool                         `json:"isCompactSummary"`
	TurnOrigin        string                       `json:"turnOrigin"`
	RequestID         string                       `json:"requestId"`
	Message           json.RawMessage              `json:"message"`
	ToolUseResult     json.RawMessage              `json:"toolUseResult"`
	CompactMetadata   *struct{ DurationMs int64 }  `json:"compactMetadata"`
	HookInfos         []struct{ DurationMs int64 } `json:"hookInfos"`
	PreventedContinue bool                         `json:"preventedContinuation"`
	Attachment        *rawAttachment               `json:"attachment"`
}

// rawAttachment は turn の途中に届いたもの (queued_command)。背景の知らせと人の発話が、user の記録でなくこの形で残る
type rawAttachment struct {
	Type        string `json:"type"`
	CommandMode string `json:"commandMode"`
	Prompt      any    `json:"prompt"`
}

type rawMessage struct {
	StopReason string          `json:"stop_reason"`
	Content    json.RawMessage `json:"content"`
}

type rawContent struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Text      string          `json:"text"`
}

type rawInput struct {
	Description     string `json:"description"`
	Command         string `json:"command"`
	RunInBackground bool   `json:"run_in_background"`
}

// rawToolResult の backgroundTaskId は背景で起こした Bash にも、前景の上限 (timedOutAfterMs) を超えて背景へ回った Bash にも付く
// (2.1.335 の transcript で上限を超えた 6 件すべてに付いていた)
type rawToolResult struct {
	BackgroundTaskID string `json:"backgroundTaskId"`
	IsAsync          bool   `json:"isAsync"`
	TimedOutAfterMs  int64  `json:"timedOutAfterMs"`
	// backgroundedToDeliverMessage は、前景で走っている Bash を、届いた知らせを渡すために背景へ回したもの
	BackgroundedToDeliverMessage bool `json:"backgroundedToDeliverMessage"`
}

var (
	notifyToolUseID = regexp.MustCompile(`<tool-use-id>([^<]+)</tool-use-id>`)
	absPath         = regexp.MustCompile(`/(?:Users|home|private|tmp|var|opt)/[^\s'"<>|;&)]+`)
)

// readTranscript は transcript (jsonl) を読み、時刻で並べた記録と呼び出しを返す。
// 記録は時刻順に書かれていない (attachment・assistant・user のどれも前の時刻へ戻ることがある) ので、読み終えてから並べ直す
func readTranscript(r io.Reader) (*parsed, error) {
	p := &parsed{calls: map[string]*call{}, skipped: map[string]int{}}
	firstOrigin := 0 // turnOrigin を持つ最初の記録の行。0 なら無い
	br := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			p.lines++
			if p.addLine(line) && firstOrigin == 0 {
				firstOrigin = p.lines
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("transcript を読めない: %w", err)
		}
	}
	if p.lines == 0 {
		return nil, errors.New("transcript が空")
	}
	if len(p.events) == 0 {
		return nil, fmt.Errorf("時間を割り当てる記録が 1 つも無い (%d 行を読んだ。transcript の形が変わった可能性がある)", p.lines)
	}
	p.inferLegacyOrigins(firstOrigin)
	sort.SliceStable(p.events, func(i, j int) bool {
		if !p.events[i].at.Equal(p.events[j].at) {
			return p.events[i].at.Before(p.events[j].at)
		}
		return p.events[i].seq < p.events[j].seq
	})
	p.link()
	return p, nil
}

// inferLegacyOrigins は turnOrigin を書かない Claude Code (2.1.247 など) の記録の起こし手を推定する。文の形が人の発話のものは人の発話にし
// (しないと人の番が 0 になり、人を待った時間が全部「手が空いて知らせを待つ」に入る)、知らせは turn を起こすものとみなす (見分ける手がかりが無い)。
// バージョンをまたいで続いた transcript があるので、turnOrigin を持つ最初の記録 (firstOrigin 行目) より前の記録だけを見る (0 なら全部)
func (p *parsed) inferLegacyOrigins(firstOrigin int) {
	for i := range p.events {
		ev := &p.events[i]
		if firstOrigin > 0 && ev.seq >= firstOrigin {
			continue
		}
		if ev.kind == evAutoPrompt && ev.plainText {
			ev.kind = evHuman
			p.legacyHuman = true
		}
		if ev.kind == evNotification {
			ev.wakes = true
		}
	}
}

// link は呼び出しに結果と終わりの知らせの時刻を付ける。時間の割り当て (walk) は待っている呼び出しのうち結果が最後に返るものを選ぶので、
// 辿る前に全部の結果の時刻が要る (辿りながら付けると、選ぶ時点ではどの結果もまだ空で、結果の順で選べない)。
// 同じ呼び出しの知らせが queued_command と user の記録の両方にあれば、早い方を採る
func (p *parsed) link() {
	for _, ev := range p.events {
		c := p.calls[ev.toolID]
		if c == nil {
			continue
		}
		if ev.kind == evToolResult && c.result.IsZero() {
			c.result = ev.at
			c.overran = ev.overran
			c.bg = c.bg || ev.backgrounded
		}
		if ev.kind == evNotification && c.bg && c.end.IsZero() {
			c.end = ev.at
		}
	}
}

// callsInOrder は全部の呼び出しを始まりの順で返す (範囲の前に始まり、範囲の中に run を並べた呼び出しも含む)
func (p *parsed) callsInOrder() []*call {
	var out []*call
	for _, ev := range p.events {
		if ev.kind == evToolStart {
			out = append(out, ev.tool)
		}
	}
	return out
}

// addLine は 1 行を読む。戻り値は turnOrigin を持つ記録だったか
func (p *parsed) addLine(line []byte) bool {
	var rec rawRecord
	if err := json.Unmarshal(line, &rec); err != nil {
		p.skipped["(JSON として読めない行)"]++
		return false
	}
	if rec.IsSidechain {
		p.skipped["sidechain"]++
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, rec.Timestamp)
	if err != nil {
		p.skipped[rec.Type+" (時刻なし)"]++
		return false
	}
	if p.sessionID == "" && rec.SessionID != "" {
		p.sessionID = rec.SessionID
	}
	base := event{at: at, seq: p.lines}
	switch rec.Type {
	case "assistant":
		p.addAssistant(base, rec)
	case "user":
		p.addUser(base, rec)
	case "attachment":
		p.addAttachment(base, rec)
	case "system":
		switch rec.Subtype {
		case "stop_hook_summary":
			var total int64
			for _, h := range rec.HookInfos {
				total += h.DurationMs
			}
			base.kind, base.durationMs, base.hookBlocked = evStopHook, total, rec.PreventedContinue
			p.events = append(p.events, base)
		case "compact_boundary":
			base.kind = evCompact
			if rec.CompactMetadata != nil {
				base.durationMs = rec.CompactMetadata.DurationMs
			}
			p.events = append(p.events, base)
		default:
			p.skipped["system/"+rec.Subtype]++
		}
	default:
		p.skipped[rec.Type]++
	}
	return rec.TurnOrigin != ""
}

func (p *parsed) addAssistant(base event, rec rawRecord) {
	var msg rawMessage
	if json.Unmarshal(rec.Message, &msg) != nil {
		p.skipped["assistant (message を読めない)"]++
		return
	}
	var contents []rawContent
	_ = json.Unmarshal(msg.Content, &contents)
	used := false
	for _, c := range contents {
		if c.Type != "tool_use" {
			continue
		}
		used = true
		var in rawInput
		_ = json.Unmarshal(c.Input, &in)
		cl := &call{id: c.ID, name: c.Name, desc: in.Description, cmd: in.Command, start: base.at, request: rec.RequestID,
			bg: in.RunInBackground}
		cl.category = classify(cl)
		cl.paths = absPath.FindAllString(in.Command, -1)
		p.calls[c.ID] = cl
		ev := base
		ev.kind, ev.toolID, ev.tool = evToolStart, c.ID, cl
		p.events = append(p.events, ev)
	}
	if used {
		return
	}
	// end_turn のほか stop_sequence (使用上限の知らせなど) も turn の終わり。tool_use は上で扱い、空は途中の記録
	base.kind = evAssistant
	if msg.StopReason != "" && msg.StopReason != "tool_use" {
		base.kind = evTurnEnd
	}
	p.events = append(p.events, base)
}

func (p *parsed) addUser(base event, rec rawRecord) {
	var msg rawMessage
	if json.Unmarshal(rec.Message, &msg) != nil {
		p.skipped["user (message を読めない)"]++
		return
	}
	var text string
	if json.Unmarshal(msg.Content, &text) == nil {
		p.addUserText(base, rec, text)
		return
	}
	var contents []rawContent
	_ = json.Unmarshal(msg.Content, &contents)
	var tr rawToolResult
	_ = json.Unmarshal(rec.ToolUseResult, &tr)
	var texts []string
	results, images := 0, 0
	for _, c := range contents {
		switch c.Type {
		case "tool_result":
			results++
			ev := base
			ev.kind, ev.toolID = evToolResult, c.ToolUseID
			ev.backgrounded = tr.BackgroundTaskID != "" || tr.IsAsync
			ev.overran = tr.TimedOutAfterMs > 0 || tr.BackgroundedToDeliverMessage
			p.events = append(p.events, ev)
		case "text":
			texts = append(texts, c.Text)
		case "image":
			images++
		}
	}
	// 人の発話は文字列のほか、text の block の list (画像を貼ったときなど) でも来る。画像だけの発話も人の発話
	switch {
	case results > 0:
	case len(texts) > 0:
		p.addUserText(base, rec, strings.Join(texts, "\n"))
	case images > 0:
		p.addUserText(base, rec, "(画像)")
	default:
		p.skipped["user (tool_result も text も無い)"]++
	}
}

// addAttachment は turn の途中に届いたもの (queued_command) を読む。背景の知らせと人の発話がこの形で残り、user の記録には出ない
func (p *parsed) addAttachment(base event, rec rawRecord) {
	a := rec.Attachment
	if a == nil || a.Type != "queued_command" {
		kind := "attachment"
		if a != nil {
			kind += "/" + a.Type
		}
		p.skipped[kind]++
		return
	}
	text, _ := a.Prompt.(string)
	switch {
	case a.CommandMode == "task-notification" && strings.HasPrefix(text, "<task-notification"):
		base.kind = evNotification
		if m := notifyToolUseID.FindStringSubmatch(text); m != nil {
			base.toolID = m[1]
		}
	case a.CommandMode == "prompt" && isPlainHumanText(text):
		base.kind, base.text = evHumanMidTurn, headline(text)
	default:
		p.skipped["attachment/queued_command ("+a.CommandMode+")"]++
		return
	}
	p.events = append(p.events, base)
}

func (p *parsed) addUserText(base event, rec rawRecord, text string) {
	switch {
	case rec.IsCompactSummary:
		base.kind = evCompactSummary
	case strings.HasPrefix(text, "<task-notification"):
		base.kind, base.wakes = evNotification, rec.TurnOrigin != ""
		if m := notifyToolUseID.FindStringSubmatch(text); m != nil {
			base.toolID = m[1]
		}
	case rec.TurnOrigin == "human":
		// 人が打った slash command (skill の起動) も turnOrigin=human の <command-message> で来る。人の番を終えた依頼に数える
		base.kind, base.text = evHuman, humanHeadline(text)
	case rec.IsMeta && strings.HasPrefix(text, "Stop hook feedback"):
		base.kind = evStopFeedback
	case rec.TurnOrigin == "" && rec.IsMeta && isInjectedContext(text):
		// host が差し込んだ文脈 (system-reminder・skill の本文など) は turn を始めない。始まりに数えると、その後の人を待つ時間がモデルの生成に入る
		p.skipped["user (host が差し込んだ文脈)"]++
		return
	case rec.TurnOrigin == "" && !rec.IsMeta && isHumanOperation(text):
		base.kind = evHumanOp
	default:
		// turnOrigin の無い isMeta の文でも、文脈と分からないものは turn の起こし手に数える (turnOrigin の無い古い transcript の
		// 別の session の知らせ・予約・再開は isMeta で来る。読み飛ばすと、その turn の時間が前の区分に混ざる)
		base.kind, base.origin = evAutoPrompt, rec.TurnOrigin
		if base.origin == "" {
			base.origin = "other"
			base.plainText, base.text = !rec.IsMeta && isPlainHumanText(text), headline(text)
		}
	}
	p.events = append(p.events, base)
}

// isInjectedContext は、host が turnOrigin も付けずに差し込む文脈の文 (Claude Code 2.1.335 の transcript で数えた形)
func isInjectedContext(text string) bool {
	for _, prefix := range []string{"<system-reminder>", "<local-command-caveat>", "<command-message>", "Base directory for this skill", "# "} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// isHumanOperation は人の操作 (slash command の記録・Esc での中断) の文。turnOrigin が付かない
func isHumanOperation(text string) bool {
	for _, prefix := range []string{"<local-command-", "<command-name>", "<command-message>", "[Request interrupted by user"} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// isPlainHumanText は、人が打った文の形か (host・別の session が差し込む文は < で始まる)
func isPlainHumanText(text string) bool {
	t := strings.TrimSpace(text)
	return t != "" && !strings.HasPrefix(t, "<") && !strings.HasPrefix(t, "[")
}

var (
	pasteBlock    = regexp.MustCompile(`(?s)<pasted_content[^>]*>.*?</pasted_content>`)
	reminderBlock = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	longToken     = regexp.MustCompile(`[A-Za-z0-9_\-/+=]{24,}`)
)

// maskToken はトークンに見える長い語を伏せる。/ を含む語は、大文字・小文字・数字が全部混ざるもの (base64 の鍵) だけを伏せ、
// パス (src/sessiontimeline/transcript など) は残す
func maskToken(word string) string {
	if !strings.Contains(word, "/") {
		return "…"
	}
	var upper, lower, digit bool
	for _, r := range word {
		upper = upper || unicode.IsUpper(r)
		lower = lower || unicode.IsLower(r)
		digit = digit || unicode.IsDigit(r)
	}
	if upper && lower && digit {
		return "…"
	}
	return word
}

var (
	commandName = regexp.MustCompile(`<command-name>([^<]*)</command-name>`)
	commandArgs = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
)

// humanHeadline は人の依頼の見出し。slash command なら command の名前と引数にする
func humanHeadline(text string) string {
	if m := commandName.FindStringSubmatch(text); m != nil && strings.HasPrefix(text, "<command-") {
		args := ""
		if a := commandArgs.FindStringSubmatch(text); a != nil {
			args = " " + a[1]
		}
		return headline(m[1] + args)
	}
	return headline(text)
}

// headline は人の発話の先頭 (依頼の見出し)。貼り付けの中身と host が差し込んだ文を外し、トークンに見える長い語を伏せて 40 字で切る
func headline(text string) string {
	text = pasteBlock.ReplaceAllString(text, " [貼り付け] ")
	text = reminderBlock.ReplaceAllString(text, " ")
	text = longToken.ReplaceAllStringFunc(text, maskToken)
	text = strings.Join(strings.Fields(text), " ")
	r := []rune(text)
	if len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return text
}
