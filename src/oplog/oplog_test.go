package oplog

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"atomicfile"
)

// 操作のログは 1 行ずつ追記し、自分だけが読める権限で作り、上限を超えたら新しい方の半分だけを残す。
func TestFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "logs", "tool.log")
	log := File(p)
	log("a")
	log("b")
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "a\nb\n" {
		t.Fatalf("ログ = %q %v", b, err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("権限 = %v (0600 にする)", fi.Mode().Perm())
	}
	if err := os.WriteFile(p, []byte(strings.Repeat("古い行\n", Max/10)+strings.Repeat("新しい行\n", Max/20)), 0o600); err != nil {
		t.Fatal(err)
	}
	log("c")
	b, _ = os.ReadFile(p)
	if len(b) > Max/2+10 || !strings.HasSuffix(string(b), "新しい行\nc\n") || strings.HasPrefix(string(b), "行\n") {
		t.Errorf("上限を超えても新しい方の半分を残さない (%d 字、行の頭から始まるか)", len(b))
	}
}

// 別のプロセスが先に切り詰めて上限より短くなったファイルでも、切り詰めで panic しない (負の添字で TUI ごと落ちた)。
// 既に在る 0644 のファイルも 0600 にする。
func TestFileTrimRaceAndPerm(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tool.log")
	if err := os.WriteFile(p, []byte("short\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	trim(p) // Stat の後に別のプロセスが切り詰めた形
	File(p)("x")
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("既に在る 0644 のファイルを 0600 にしない: %v", fi.Mode().Perm())
	}
}

func TestWarn(t *testing.T) {
	var got []string
	now := time.Date(2026, 12, 23, 1, 2, 3, 0, time.UTC)
	var w warner
	w.warn(now, "x", "書き先を決める前", "")
	w.start(func(line string) bool { got = append(got, line); return true })
	w.warn(now, "ime", "戻せない\n\x1b[2J", "com.apple")
	w.warn(now.Add(time.Second), "ime", "戻せない\n\x1b[2J", "com.apple") // 同じ失敗は 1 回だけ
	w.warn(now, "ime", "戻せない\n\x1b[2J", "")
	want := []string{
		`2026-12-23 01:02:03.000 warn ime: "戻せない\n\x1b[2J" id="com.apple"`,
		`2026-12-23 01:02:03.000 warn ime: "戻せない\n\x1b[2J"`,
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("ログ = %q\n期待 = %q", got, want)
	}
}

func TestWarnStopsAtLimit(t *testing.T) {
	var got []string
	var w warner
	w.start(func(line string) bool { got = append(got, line); return true })
	for i := range warnMax * 2 {
		w.warn(time.Time{}, "x", strconv.Itoa(i), "")
	}
	if len(got) != warnMax+1 || !strings.Contains(got[warnMax], "これ以上書かない") {
		t.Fatalf("%d 行、最後は %q", len(got), got[len(got)-1])
	}
	w.warn(time.Time{}, "別の処理", "失敗", "")
	if len(got) != warnMax+2 {
		t.Fatal("1 つの処理が上限に達すると、別の処理の警告も消える")
	}
}

// 書けなかった警告は、書けるようになった後の同じ失敗で残る。
func TestWarnRetriesAfterWriteFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Cleanup(func() { StartTo(nil) })
	blocker := filepath.Join(home, "Library")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	Start("tool")
	Warn("x", "失敗", "")
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	Warn("x", "失敗", "")
	b, err := os.ReadFile(filepath.Join(home, "Library", "Logs", "tool.log"))
	if err != nil || strings.Count(string(b), "失敗") != 1 {
		t.Fatalf("%v %q", err, b)
	}
}

func TestStartWritesUnderHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Cleanup(func() { StartTo(nil) })
	Start("tool")
	Warn("x", strings.Repeat("長", reasonMax*2), "")
	b, err := os.ReadFile(filepath.Join(home, "Library", "Logs", "tool.log"))
	if err != nil || strings.Count(string(b), "長") != reasonMax {
		t.Fatalf("%v %q", err, b)
	}
}

func TestFailureReasonHidesInput(t *testing.T) {
	if s := describe(fmt.Errorf("match timeout on input `%s`", "秘密")); strings.Contains(s, "秘密") {
		t.Errorf("入力が理由に出た: %q", s)
	}
	if s := describe("unknown state x"); s != "unknown state x" {
		t.Errorf("文字列の panic の理由 = %q", s)
	}
	defer func() {
		if s := describe(recover()); !strings.Contains(s, "index out of range") {
			t.Errorf("runtime の panic の文が出ない: %q", s)
		}
	}()
	list := make([]int, len(os.Args))
	_ = list[len(os.Args)]
}

func TestWarnErr(t *testing.T) {
	var got []string
	StartTo(func(line string) { got = append(got, line) })
	t.Cleanup(func() { StartTo(nil) })
	WarnErr("保存", nil)
	WarnErr("保存", os.ErrPermission)
	if len(got) != 1 || !strings.Contains(got[0], "permission denied") {
		t.Fatalf("ログ = %q", got)
	}
}

// 一時ファイルの名前は毎回違うが、同じ保存の失敗は 1 回だけ残す。
func TestWarnErrFoldsAtomicWriteFailures(t *testing.T) {
	dir := t.TempDir()
	blocked := filepath.Join(dir, "dir") // rename で失敗する (置き換える先が空でない dir)
	if err := os.MkdirAll(filepath.Join(blocked, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(dir, "無い", "c.json"), blocked} {
		var got []string
		StartTo(func(line string) { got = append(got, line) })
		t.Cleanup(func() { StartTo(nil) })
		for range 3 {
			WarnErr("保存", atomicfile.Write(path, nil, 0o600))
		}
		if len(got) != 1 || !strings.HasSuffix(got[0], fmt.Sprintf("id=%q", path)) {
			t.Errorf("%s: ログ = %q", path, got)
		}
	}
}
