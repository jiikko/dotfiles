package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseSelfSerializedSkipsCommentsAndRejectsBadLines(t *testing.T) {
	src := "# 先頭のコメント\n\n.\tlint\n./macOS/   lint-fast  # 行末のコメント\n" +
		"macOS lint extra\nmacOS\n/abs lint\n../out lint\nmacOS -k\nmacOS V=1\n"
	decls, bad := parseSelfSerialized(src)
	want := []selfDecl{{dir: ".", target: "lint"}, {dir: "macOS", target: "lint-fast"}}
	if !reflect.DeepEqual(decls, want) {
		t.Fatalf("decls=%#v want %#v", decls, want)
	}
	if len(bad) != 6 || !strings.HasPrefix(bad[0], "5 行目: ") || !strings.HasPrefix(bad[5], "10 行目: ") {
		t.Fatalf("書式の誤りの行: %q", bad)
	}
}

// selfRepo は宣言のファイルを置いた git の repo を作り、(toplevel, macOS の dir, other の dir) を返す
func selfRepo(t *testing.T, decl string) (top, macos, other string) {
	t.Helper()
	top = gitRepo(t, "r")
	macos, other = filepath.Join(top, "macOS"), filepath.Join(top, "other")
	for _, d := range []string{macos, other} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if decl != "" {
		if err := os.WriteFile(filepath.Join(top, selfSerializedFile), []byte(decl), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return top, macos, other
}

// clearMakeEnv は make の下から go test を起こしたときに継承する MAKEFLAGS・MAKEFILES を外す (どちらかがあると宣言を当てない)
// dupscan:allow intentional glogx の testenv.PinFallbackEditor と形が同じだが、別 module で外す環境変数も意味も違う (片方の仕様が変わってももう片方は変わらない)
func clearMakeEnv(t *testing.T) {
	t.Helper()
	t.Setenv("MAKEFLAGS", "")
	t.Setenv("MAKEFILES", "")
}

func TestSelfSerializedDecision(t *testing.T) {
	clearMakeEnv(t)
	top, macos, other := selfRepo(t, ". lint\nmacOS lint\nmacOS\tlint-fast\nmacOS lint-bad extra\n")
	link := filepath.Join(t.TempDir(), "via-link")
	if err := os.Symlink(macos, link); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, cwd string
		argv      []string
		want      bool
	}{
		{"宣言どおり", macos, []string{"make", "lint"}, true},
		{"root の宣言", top, []string{"make", "lint"}, true},
		{"symlink 越しの cwd", link, []string{"make", "lint"}, true},
		{"全部の target が宣言済み", macos, []string{"make", "lint", "lint-fast"}, true},
		{"オプション・代入・-j の値は target に数えない", macos, []string{"make", "-j", "4", "-k", "V=1", "lint"}, true},
		{"gmake と絶対パス", macos, []string{"/usr/bin/gmake", "lint"}, true},
		{"dir が違う", other, []string{"make", "lint"}, false},
		{"target の一部だけ宣言", macos, []string{"make", "lint", "test"}, false},
		{"宣言の無い target", macos, []string{"make", "test"}, false},
		{"target が無い", macos, []string{"make"}, false},
		{"-C で別の dir", macos, []string{"make", "-C", ".", "lint"}, false},
		{"-C の束", macos, []string{"make", "-kC", ".", "lint"}, false},
		{"-C に値をつなげた形", macos, []string{"make", "-C.", "lint"}, false},
		{"--directory=", macos, []string{"make", "--directory=.", "lint"}, false},
		{"-f で別の Makefile", macos, []string{"make", "-f", "Makefile", "lint"}, false},
		{"--file", macos, []string{"make", "--file", "Makefile", "lint"}, false},
		{"dry-run", macos, []string{"make", "-n", "lint"}, false},
		{"書式の誤りの行の target", macos, []string{"make", "lint-bad"}, false},
		{"make でない", macos, []string{"go", "test", "lint"}, false},
		{"包みの後ろの make", macos, []string{"env", "make", "lint"}, false},
	}
	for _, c := range cases {
		var warn strings.Builder
		_, got := selfSerialized(c.cwd, c.argv, &warn)
		if got != c.want {
			t.Errorf("%s: %v in %s: got %v want %v", c.name, c.argv, c.cwd, got, c.want)
		}
		if c.argv[0] == "make" && len(c.argv) > 1 && c.argv[1] == "lint-bad" && !strings.Contains(warn.String(), "4 行目") {
			t.Errorf("書式の誤りを警告していない: %q", warn.String())
		}
	}
	if dir, _ := selfSerialized(link, []string{"make", "lint"}, nil); dir != "macOS" {
		t.Errorf("宣言の dir: %q", dir)
	}
	for _, name := range []string{"MAKEFILES", "MAKEFLAGS"} {
		t.Setenv(name, "x")
		if _, ok := selfSerialized(macos, []string{"make", "lint"}, nil); ok {
			t.Errorf("%s があるのに列から外した", name)
		}
		t.Setenv(name, "")
	}
}

func TestSelfSerializedWithoutDeclarationQueues(t *testing.T) {
	_, macos, _ := selfRepo(t, "")
	var warn strings.Builder
	if _, ok := selfSerialized(macos, []string{"make", "lint"}, &warn); ok || warn.Len() != 0 {
		t.Fatalf("宣言が無いのに外した / 警告した: ok=%v warn=%q", ok, warn.String())
	}
	if _, ok := selfSerialized(t.TempDir(), []string{"make", "lint"}, nil); ok {
		t.Fatal("git の repo の外で外した")
	}
}

func TestSelfSerializedInHookReadsLeadingCd(t *testing.T) {
	clearMakeEnv(t)
	top, macos, _ := selfRepo(t, "macOS lint\n")
	cases := []struct {
		cmd, cwd string
		want     bool
	}{
		{"make lint", macos, true},
		{"make lint 2>&1 | tee x.log", macos, true},
		{"cd macOS && make lint", top, true},
		{"cd " + macos + " && make lint && git push", top, true},
		{"make lint", top, false},
		{"make test", macos, false},
		{"cd macOS; make lint", top, false},
		{"cd macOS; true && make lint", top, false},
		{"cd other && make lint", top, false},
		{"cd macOS && cd .. && make lint", top, false},
		{"(cd macOS && make lint)", top, false},
		{"cd $D && make lint", top, false},
		{"make lint && make lint", macos, false},
		{"make lint", "", false},
	}
	for _, c := range cases {
		if got := selfSerializedInHook(c.cmd, c.cwd); got != c.want {
			t.Errorf("%q in %q: got %v want %v", c.cmd, c.cwd, got, c.want)
		}
	}
}

// hook は宣言で列から外れる run に「順番待ちに入る」と知らせない (差し込みはそのまま)
func TestHookOmitsQueueNoteForSelfSerializedRun(t *testing.T) {
	clearMakeEnv(t)
	state := t.TempDir()
	t.Setenv("SERIAL_RUN_STATE_DIR", state)
	_, macos, _ := selfRepo(t, "macOS lint\n")
	lock, _ := lockFor(macos)
	q, err := openQueue(filepath.Join(state, lock))
	if err != nil {
		t.Fatal(err)
	}
	tk, err := q.enqueue(ticketInfo{Pid: os.Getpid(), Start: time.Now(), Cwd: macos, Cmd: "make test"}, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer tk.release(nil)
	hook := func(cmd string) hookOutput {
		b, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}, "cwd": macos})
		got, _ := runHookJSON(t, string(b))
		return got
	}
	if got := hook("make lint"); got.UpdatedInput["command"] != "serial-run -- make lint" || got.AdditionalContext != nil {
		t.Fatalf("宣言の run: %#v", got)
	}
	if got := hook("make test"); got.AdditionalContext == nil {
		t.Fatal("宣言の無い run に順番待ちを知らせていない")
	}
}

// 宣言の run は、前の札が走っていても札を出さずに走り、history に self を残す。宣言の無い target は列に並ぶ
func TestSelfSerializedMakeSkipsQueue(t *testing.T) {
	clearMakeEnv(t)
	f := newFixture(t)
	_, macos, _ := selfRepo(t, "macOS lint\n")
	fake := filepath.Join(f.dir, "fakebin")
	if err := os.Mkdir(fake, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho \"make $*\" >> " + f.log + "\n"
	if err := os.WriteFile(filepath.Join(fake, "make"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	pathEnv := "PATH=" + fake + ":" + os.Getenv("PATH")
	ga := f.gate("a")
	a := f.startIn(macos, nil, "--", "/bin/sh", "-c", "echo start A >> "+f.log+"; read _ < "+ga)
	f.waitStarted("A")
	t.Setenv(scopeEnv, "repo") // startIn と同じ repo ごとの列の置き場を見る
	lock, _ := lockFor(macos)
	q := queue{dir: filepath.Join(f.state, lock)}

	var stderr strings.Builder
	s := f.commandIn(macos, []string{pathEnv}, "--max-wait", "2", "--", "make", "lint")
	s.Stderr = &stderr
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if rc := exitCode(t, s); rc != 0 || !f.hasLog("make lint") {
		t.Fatalf("宣言の run が待たされた / 走らなかった: rc=%d log=%q stderr=%q", rc, f.logText(), stderr.String())
	}
	if want := "serial-run: macOS の make lint は repo が自分で列に並べると宣言しているので、順番待ちに入れない (" + selfSerializedFile + ")\n"; stderr.String() != want {
		t.Fatalf("stderr: %q want %q", stderr.String(), want)
	}
	if n := countTickets(t, q); n != 1 {
		t.Fatalf("宣言の run が札を出した (札 %d 枚)", n)
	}
	hist := readFile(q.historyPath())
	if !strings.Contains(hist, "\tmake lint\tself\t") {
		t.Fatalf("history に self が無い:\n%s", hist)
	}
	if rc := exitCode(t, f.startIn(macos, []string{pathEnv}, "--max-wait", "1", "--", "make", "test")); rc != rcTool || f.hasLog("make test") {
		t.Fatalf("宣言の無い target が列に並ばずに走った: rc=%d", rc)
	}
	f.release(ga)
	_ = exitCode(t, a)
}

func countTickets(t *testing.T, q queue) int {
	t.Helper()
	seqs, err := q.tickets()
	if err != nil {
		t.Fatal(err)
	}
	return len(seqs)
}
