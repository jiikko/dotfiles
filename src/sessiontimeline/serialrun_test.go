package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 行の形は src/serialrun/queue.go の appendHistory が書くもの。値は作った値
func histText(seq, enq, wait, ran, cwd, cmd string, rest ...string) string {
	return strings.Join(append([]string{seq, enq, "wait=" + wait, "ran=" + ran, "rc=0", cwd, cmd}, rest...), "\t")
}

func TestParseHistoryLineColumns(t *testing.T) {
	for _, c := range []struct {
		name    string
		line    string
		ok      bool
		hasSess bool
		session string
	}{
		{"結末の無い古い行", histText("1", "2026-12-05T19:00:00+09:00", "1.0s", "2.0s", "/w", "make"), true, false, ""},
		{"結末つき", histText("2", "2026-12-05T19:00:00+09:00", "1.0s", "-", "/w", "make", "timeout"), true, false, ""},
		{"session つき", histText("3", "2026-12-05T19:00:00+09:00", "0.0s", "2.0s", "/w", "make", "ran", "sess-a"), true, true, "sess-a"},
		{"Claude の外", histText("4", "2026-12-05T19:00:00+09:00", "0.0s", "2.0s", "/w", "make", "ran", "-"), true, true, "-"},
		{"時刻が壊れている", histText("5", "yesterday", "0.0s", "2.0s", "/w", "make"), false, false, ""},
		{"列が足りない", "6\t2026-12-05T19:00:00+09:00\twait=1s", false, false, ""},
		{"列が多い (知らない形)", histText("7", "2026-12-05T19:00:00+09:00", "0.0s", "2.0s", "/w", "make", "ran", "sess-a", "extra"), false, false, ""},
	} {
		h, ok := parseHistoryLine("lock", c.line)
		if ok != c.ok || h.hasField != c.hasSess || h.session != c.session {
			t.Errorf("%s: ok %v hasField %v session %q, want %v %v %q", c.name, ok, h.hasField, h.session, c.ok, c.hasSess, c.session)
		}
	}
	h, _ := parseHistoryLine("lock", histText("2", "2026-12-05T19:00:00+09:00", "1.5s", "-", "/w", "make", "timeout"))
	if h.wait != 1500*time.Millisecond || h.ran != 0 {
		t.Errorf("wait %s ran %s, want 1.5s と 0 (走らなかった run)", h.wait, h.ran)
	}
}

func bashCall(id string, start, stop float64, cmd string) *call {
	c := &call{id: id, name: "Bash", cmd: cmd, start: t0.Add(sec(start)), result: t0.Add(sec(stop))}
	c.paths = absPath.FindAllString(cmd, -1)
	return c
}

func hist(seq string, enq, wait, ran float64, cwd, cmd string, session ...string) histLine {
	h := histLine{lock: "repo-x", seq: seq, enq: t0.Add(sec(enq)).Truncate(time.Second), wait: sec(wait), ran: sec(ran), cwd: cwd, cmd: cmd}
	if len(session) == 1 {
		h.session, h.hasField = session[0], true
	}
	return h
}

func TestMatchHistory(t *testing.T) {
	calls := []*call{
		bashCall("b1", 10.6, 200, "cd /Users/me/wt-a && serial-run -- make -C macOS test"),
		bashCall("b2", 300, 400, "cd /Users/me/repo && serial-run -- swift test"),
		bashCall("b3", 500, 600, "cd /Users/me/wt-b && bin/test-shared --filter FooTests"),
		bashCall("b4", 700, 800, "cd /Users/me/wt-c && mutate-verify --file a.swift --verify 'swift test'"),
	}
	lines := []histLine{
		hist("1", 50, 0, 10, "/elsewhere", "whatever", "sess-a"),                            // session の id で確定 (時刻・cwd を問わない)
		hist("2", 60, 0, 10, "/Users/me/wt-a", "make -C macOS test", "sess-b"),              // 別の session
		hist("3", 10.6, 30, 100, "/Users/me/wt-a", "make -C macOS test"),                    // 呼び出しと同じ秒に並んだ古い行 (秒で切った時刻)
		hist("4", 310, 0, 10, "/Users/me/repo/.claude/worktrees/x", "swift test"),           // 共有 checkout の下の別の session の worktree
		hist("5", 320, 0, 10, "/Users/me/repo/shared", "/usr/bin/swift test"),               // 下の dir・先頭の語はパスを外して照合
		hist("6", 330, 0, 200, "/Users/me/repo", "swift test"),                              // 呼び出しの後まで走った run
		hist("7", 340, 0, 10, "/Users/me/repo", "xcodebuild -scheme X"),                     // コマンドに出てこない語 (取りこぼしの目安に数える)
		hist("8", 350, 0, 10, "/Users/me/repo/shared/.build/x", "swift test"),               // 下の dir のさらに下の隠しディレクトリ
		hist("9", 520, 0, 10, "/Users/me/wt-b/shared", "/usr/bin/swift test --filter"),      // bin/test-shared が渡した swift
		hist("10", 720, 0, 10, "/var/folders/x/T/dotfiles-mutant.123/shared", "swift test"), // mutate-verify の一時の worktree
		hist("11", 730, 0, 10, "/var/folders/x/T/other/shared", "swift test"),               // 一時の dir でも mutate-verify のものでない
		hist("12", 60, 0, 10, "/Users/me/wt-a", "make -C macOS test", ""),                   // session の列が空 (書き手が id を持たない)
	}
	matches, nearMiss := matchHistory(lines, "sess-a", calls)
	got := map[string]serialMatch{}
	for _, m := range matches {
		got[m.line.seq] = m
	}
	if nearMiss != 1 {
		t.Errorf("取りこぼしの目安 = %d, want 1 (行 7)", nearMiss)
	}
	if none, _ := matchHistory(lines[11:12], "", calls); len(none) != 0 {
		t.Errorf("session の id が分からない transcript で、session の列が空の行を確定で結び付けた: %+v", none)
	}
	want := map[string]bool{"1": true, "3": false, "5": false, "9": false, "10": false}
	if len(got) != len(want) {
		t.Errorf("結び付けた行 %v, want %v", keys(got), want)
	}
	for seq, exact := range want {
		m, ok := got[seq]
		if !ok {
			t.Errorf("行 %s を結び付けていない", seq)
			continue
		}
		if m.exact != exact {
			t.Errorf("行 %s: exact %v, want %v", seq, m.exact, exact)
		}
	}
	if m := got["3"]; m.call == nil || m.call.id != "b1" {
		t.Errorf("行 3 の呼び出し = %+v, want b1", m.call)
	}
}

func keys(m map[string]serialMatch) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestBlockersAreRunsThatRanDuringTheWait(t *testing.T) {
	waiting := hist("3", 100, 50, 10, "/w", "make test")
	lines := []histLine{
		hist("1", 0, 0, 120, "/a", "make lint"), // 待ちの間ずっと走っていた
		hist("2", 0, 0, 90, "/b", "make lint"),  // 待ちが始まる前に終わった
		waiting,
		hist("4", 160, 0, 10, "/c", "make lint"), // 待ちの後に走った
	}
	other := hist("5", 0, 0, 120, "/d", "make lint") // 別の列で走っていた
	other.lock = "repo-y"
	lines = append(lines, other)
	var seqs []string
	for _, b := range blockers(lines, waiting) {
		seqs = append(seqs, b.seq)
	}
	if strings.Join(seqs, ",") != "1" {
		t.Errorf("前で走っていた run = %v, want [1]", seqs)
	}
}

// 番号の無い行 ("-") どうしを同じ行と取り違えない
func TestHistKeyDistinguishesUnnumberedRuns(t *testing.T) {
	a, b := hist("-", 0, 0, 1, "/a", "make"), hist("-", 5, 0, 1, "/a", "make")
	if a.key() == b.key() {
		t.Error("並んだ時刻の違う番号の無い行が同じ鍵になった")
	}
}

func TestInRange(t *testing.T) {
	lines := []histLine{hist("1", 0, 0, 1, "/a", "x"), hist("2", 50, 0, 1, "/a", "x"), hist("3", 200, 0, 1, "/a", "x")}
	got := inRange(lines, t0.Add(sec(10)), t0.Add(sec(100)))
	if len(got) != 1 || got[0].seq != "2" {
		t.Errorf("範囲の中の行 = %+v, want 行 2 だけ", got)
	}
}

func TestReadHistoryReadsEveryLock(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"repo-a": histText("1", "2026-12-05T19:00:00+09:00", "1.0s", "2.0s", "/a", "make", "ran", "sess-a") + "\nbroken\n",
		"repo-b": histText("1", "2026-12-05T18:00:00+09:00", "0.0s", "2.0s", "/b", "make") + "\n",
	} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name, "history.log"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lines, bad, err := readHistory(dir)
	if err != nil || len(lines) != 2 || bad != 1 {
		t.Fatalf("lines %d bad %d err %v, want 2 1 nil", len(lines), bad, err)
	}
	if lines[0].lock != "repo-b" {
		t.Errorf("並んだ時刻の順でない: %+v", lines)
	}
	if lines, _, err := readHistory(filepath.Join(dir, "none")); err != nil || len(lines) != 0 {
		t.Errorf("置き場が無いとき lines %d err %v, want 空で nil", len(lines), err)
	}
}

func TestRunUsageAndErrors(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := run([]string{"--help"}, &out, &errb, t0); rc != 0 || !strings.Contains(out.String(), "rc: 0") {
		t.Errorf("--help: rc %d out %q", rc, out.String())
	}
	for _, args := range [][]string{{"--top", "0", "x.jsonl"}, {"a.jsonl", "b.jsonl"}, {"--since", "きのう", "x.jsonl"}, {"/no/such.jsonl"}, {"NOT-AN-ID"}} {
		out.Reset()
		errb.Reset()
		if rc := run(args, &out, &errb, t0); rc != 2 || errb.Len() == 0 {
			t.Errorf("%v: rc %d stderr %q, want 2 と理由", args, rc, errb.String())
		}
	}
}

// 入口から通す: 位置の引数の後ろのフラグ、serial-run の節 (history.log の session の列で確定し、前で走っていた別の session の run を出す)、
// transcript のコマンドの本文を出さないこと
func TestRunReportsATranscript(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sess-a.jsonl")
	body := strings.Join([]string{
		human(t, 0, "x"),
		toolUse(t, 1, "r", bash("b1", "テストを回す", "cd /Users/me/w && TOKEN=SECRET-VALUE serial-run -- make test", false)),
		result(t, 31, "b1", nil),
		answer(t, 32, "end_turn"),
	}, "\n")
	if err := os.WriteFile(path, []byte(body+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, "state")
	if err := os.MkdirAll(filepath.Join(state, "repo-x"), 0o755); err != nil {
		t.Fatal(err)
	}
	hist := histText("1", "2026-12-05T10:00:00Z", "0.0s", "10.0s", "/w", "make lint", "ran", "sess-b") + "\n" +
		histText("2", "2026-12-05T10:00:05Z", "5.0s", "20.0s", "/w", "make test", "ran", "sess-a") + "\n" +
		histText("3", "2026-12-05T10:00:20Z", "0.0s", "5.0s", "/Users/me/w", "make test", "ran") + "\n" // session の列が無い古い行
	if err := os.WriteFile(filepath.Join(state, "repo-x", "history.log"), []byte(hist), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERIAL_RUN_STATE_DIR", state)
	var out, errb bytes.Buffer
	if rc := run([]string{path, "--skipped"}, &out, &errb, t0); rc != 0 {
		t.Fatalf("rc %d stderr %s", rc, errb.String())
	}
	for _, want := range []string{"session-timeline: sess-a", "30s", catTest, "この session の run 2 本 (session の id で確定 1・時刻と cwd とコマンドで推定 1)",
		"← 実行      10s  別の session  make lint", "時間を割り当てなかった記録 (種類ごと)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("出力に %q が無い:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "SECRET-VALUE") {
		t.Errorf("出力に transcript のコマンドの本文が出た:\n%s", out.String())
	}
	// --since の前に始まった Bash が範囲の中に並べた run も、推定で結び付ける
	out.Reset()
	errb.Reset()
	if rc := run([]string{"--since", "2026-12-05T10:00:10Z", path}, &out, &errb, t0); rc != 0 {
		t.Fatalf("--since: rc %d stderr %s", rc, errb.String())
	}
	if want := "この session の run 1 本 (session の id で確定 0・時刻と cwd とコマンドで推定 1)"; !strings.Contains(out.String(), want) {
		t.Errorf("--since の出力に %q が無い:\n%s", want, out.String())
	}
	out.Reset()
	errb.Reset()
	if rc := run([]string{"--since", "2026-12-05T11:00:00Z", path}, &out, &errb, t0); rc != 2 {
		t.Errorf("--since が最後の記録より後: rc %d, want 2", rc)
	}
}

func TestResolveTranscriptByIDPrefix(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	proj := filepath.Join(cfg, "projects", "-Users-me-repo")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"d46fadd1-0000.jsonl", "d46fbbbb-0000.jsonl"} {
		if err := os.WriteFile(filepath.Join(proj, n), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := resolveTranscript("d46fadd1"); err != nil || filepath.Base(got) != "d46fadd1-0000.jsonl" {
		t.Errorf("id の先頭で引けない: %q %v", got, err)
	}
	if _, err := resolveTranscript("d46f"); err == nil {
		t.Error("2 つに当たる id を受け入れた")
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	if _, err := resolveTranscript(""); err == nil {
		t.Error("引数も環境の id も無いのに受け入れた")
	}
}
