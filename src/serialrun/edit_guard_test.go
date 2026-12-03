package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jiikko/dotfiles/src/testwait"
)

// guardResult は edit-guard の出力 (何も出さなければ全部空)
type guardResult struct {
	decision string // "deny" か ""
	reason   string
	context  string
	raw      string
}

// runGuard は state を状態の置き場にして runEditGuard を呼ぶ (rc≠0・JSON でない出力は落とす)
func runGuard(t *testing.T, state string, in map[string]any) guardResult {
	t.Helper()
	t.Setenv("SERIAL_RUN_STATE_DIR", state)
	// edit-guard が呼ぶ git に人の global の設定 (excludesfile の tmp/ など) を読ませない。読むと tmp/ の除外の退行が check-ignore に隠れ、CI と手元で結果が変わる
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if rc := runEditGuard(strings.NewReader(string(b)), &out); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	res := guardResult{raw: out.String()}
	if res.raw == "" {
		return res
	}
	var got struct {
		HSO struct {
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
			Context  string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(res.raw), &got); err != nil {
		t.Fatalf("JSON でない: %q", res.raw)
	}
	res.decision, res.reason, res.context = got.HSO.Decision, got.HSO.Reason, got.HSO.Context
	return res
}

func editInput(session, path string) map[string]any {
	return map[string]any{"tool_name": "Edit", "session_id": session, "cwd": "/", "tool_input": map[string]any{"file_path": path}}
}

// startHeldIn は dir を cwd にし、session を CLAUDE_CODE_SESSION_ID に持たせて、gate を読むまで止まる子を serial-run で起こす
// (本物の札を本物の runQueued に書かせる。札の Session・RunStart の書き忘れもこの経路で見える)
func startHeldIn(f *fixture, dir, session, name string) (gate string) {
	f.t.Helper()
	gate = f.gate(name)
	cmd := exec.Command(bin, "--", "/bin/sh", "-c", "echo start "+name+" >> "+f.log+"; read _ < "+gate)
	cmd.Dir = dir
	// PWD も dir にする (シェルで cd して打つのと同じ。serial-run の札の cwd は $PWD の綴りになる)。親の PWD を継ぐと getcwd の綴りに戻る
	cmd.Env = f.env(sessionEnv+"="+session, "PWD="+dir)
	f.track(cmd)
	if err := cmd.Start(); err != nil {
		f.t.Fatal(err)
	}
	f.waitStarted(name)
	return gate
}

// waitRunStart は札 seq に子を起こした時刻が載るまで待つ (子の echo は setChild の書き直しより先に起きうる)
func waitRunStart(f *fixture, seq int64) {
	f.t.Helper()
	testwait.Until(f.t, "札に run_start が載る", func() bool {
		info, ok := f.queue().readInfo(seq)
		return ok && !info.RunStart.IsZero()
	})
}

// worktreeOf は repo の worktree を wt に作る
func worktreeOf(t *testing.T, repo, wt string) string {
	t.Helper()
	cmd := exec.Command("git", "-C", repo, "worktree", "add", "-q", "--detach", wt)
	cmd.Env = gitTestEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("worktree: %v\n%s", err, out)
	}
	r, err := filepath.EvalSymlinks(wt)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// realRepo は gitRepo で作った repo を、symlink を解いたパスで返す (macOS の TMPDIR は /var → /private/var の symlink を挟む)
func realRepo(t *testing.T, name string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(gitRepo(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// このセッションが起こした、走っている run の作業ツリーへの書き込みは止める。文に run の cwd とコマンドが出る。
// 同じ run の間でも、別の worktree・別の repo・tmp/ の下・ignore されたファイルは通す
func TestEditGuardDeniesOwnRunningTreeOnly(t *testing.T) {
	t.Setenv(sessionEnv, "")
	f := newFixture(t)
	repo := realRepo(t, "a")
	other := realRepo(t, "b")
	wt := worktreeOf(t, repo, filepath.Join(t.TempDir(), "wt"))
	// repo の dir の中に置いた worktree (dotfiles の .claude/worktrees/ の形)。cwd の下かだけで見ると、repo の root の run がこの中まで止める
	nested := worktreeOf(t, repo, filepath.Join(repo, ".wt", "n"))
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("*.log\n.wt/\n/x.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	g := startHeldIn(f, repo, "S1", "A")
	waitRunStart(f, 1)

	got := runGuard(t, f.state, editInput("S1", filepath.Join(repo, "x.go")))
	if got.decision != "deny" {
		t.Fatalf("走っている自分の run の木を止めない: %q", got.raw)
	}
	for _, want := range []string{repo, "/bin/sh -c echo start A", "TaskStop"} {
		if !strings.Contains(got.reason, want) {
			t.Errorf("deny の文に %q が無い: %s", want, got.reason)
		}
	}
	for name, p := range map[string]string{
		"別の worktree":       filepath.Join(wt, "x.go"),
		"repo の中の worktree": filepath.Join(nested, "x.go"),
		"別の repo":           filepath.Join(other, "x.go"),
		"tmp の下":            filepath.Join(repo, "tmp", "report.md"),
		"ignore されたファイル":    filepath.Join(repo, "out.log"),
		"repo の外":           filepath.Join(t.TempDir(), "x.go"),
		"tmp で始まる別の dir":    filepath.Join(repo, "tmpx", "y.go"), // tmp の除外が前方一致で広がっていないか
		":x.md":             filepath.Join(repo, ":x.md"),        // pathspec の magic として x.md (ignore 済み) と読まない
	} {
		got := runGuard(t, f.state, editInput("S1", p))
		want := ""
		if name == "tmp で始まる別の dir" || name == ":x.md" {
			want = "deny"
		}
		if got.decision != want || got.context != "" {
			t.Errorf("%s: decision=%q context=%q (want %q)", name, got.decision, got.context, want)
		}
	}
	// 大小を区別しない FS では、綴りの大小が違う root・tmp/ でも同じ dir と読む (tmp/ の下は通し、木の中は止める)
	if upper := filepath.Join(filepath.Dir(repo), "A"); sameFile(upper, repo) {
		for name, c := range map[string]struct{ p, want string }{
			"大小違いの root の tmp": {filepath.Join(upper, "tmp", "r.md"), ""},
			"大小違いの TMP":        {filepath.Join(repo, "TMP", "r.md"), ""},
			"大小違いの root の木":    {filepath.Join(upper, "y.go"), "deny"},
		} {
			if got := runGuard(t, f.state, editInput("S1", c.p)); got.decision != c.want {
				t.Errorf("%s: decision=%q (want %q): %s", name, got.decision, c.want, got.raw)
			}
		}
	}
	f.release(g)
}

// 札の cwd の綴りに repo の中の dir の symlink が挟まっても、symlink の先の木を止める。tmp/ の下で起こした run は外の木を止めない
func TestEditGuardRunCwdSpellings(t *testing.T) {
	t.Setenv(sessionEnv, "")
	f := newFixture(t)
	repo := realRepo(t, "a")
	for _, d := range []string{filepath.Join(repo, "src", "foo"), filepath.Join(repo, "tmp", "exp")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("src", filepath.Join(repo, "lnk")); err != nil {
		t.Fatal(err)
	}
	g := startHeldIn(f, filepath.Join(repo, "lnk", "foo"), "S1", "A")
	waitRunStart(f, 1)
	if got := runGuard(t, f.state, editInput("S1", filepath.Join(repo, "src", "foo", "a.go"))); got.decision != "deny" {
		t.Errorf("symlink を挟んだ cwd の run の木を止めない: %q", got.raw)
	}
	if got := runGuard(t, f.state, editInput("S1", filepath.Join(repo, "docs", "a.md"))); got.raw != "" {
		t.Errorf("symlink を挟んだ cwd の外まで止めた: %q", got.raw)
	}
	f.release(g)

	g2 := startHeldIn(f, filepath.Join(repo, "tmp", "exp"), "S1", "B")
	waitRunStart(f, 2)
	if got := runGuard(t, f.state, editInput("S1", filepath.Join(repo, "x.go"))); got.raw != "" {
		t.Errorf("tmp/ の下で起こした run で木を止めた: %q", got.raw)
	}
	f.release(g2)
}

// 他の session・Claude の外 (Session の無い札) の run の木は止めずに知らせる。session_id の無い入力は誰の run とも一致させない
func TestEditGuardOnlyNotesOtherSessionsRun(t *testing.T) {
	t.Setenv(sessionEnv, "")
	f := newFixture(t)
	repo := realRepo(t, "a")
	g := startHeldIn(f, repo, "", "A")
	waitRunStart(f, 1)
	p := filepath.Join(repo, "x.go")
	for name, in := range map[string]map[string]any{
		"Session の無い札":       editInput("S1", p),
		"session_id の無い入力と札": editInput("", p),
	} {
		got := runGuard(t, f.state, in)
		if got.decision != "" || !strings.Contains(got.context, "別の session") || !strings.Contains(got.context, repo) {
			t.Errorf("%s: 知らせるだけにならない: %q", name, got.raw)
		}
	}
	f.release(g)

	f2 := newFixture(t)
	g2 := startHeldIn(f2, repo, "S2", "B")
	waitRunStart(f2, 1)
	got := runGuard(t, f2.state, editInput("S1", p))
	if got.decision != "" || !strings.Contains(got.context, "/bin/sh -c echo start B") {
		t.Errorf("他の session の run で止めた / 知らせない: %q", got.raw)
	}
	// 入力に session_id が無いとき、hook の process の環境の値 (継いだ値かもしれない) へ落とさない
	t.Setenv(sessionEnv, "S2")
	if got := runGuard(t, f2.state, editInput("", p)); got.decision != "" || got.context == "" {
		t.Errorf("session_id の無い入力を環境の値で自分の run と読んだ: %q", got.raw)
	}
	f2.release(g2)
}

// 順番を待っているだけの札 (子を起こしていない) は数えない
func TestEditGuardIgnoresWaitingTicket(t *testing.T) {
	t.Setenv(sessionEnv, "")
	f := newFixture(t)
	a := realRepo(t, "a")
	b := realRepo(t, "b")
	gb := startHeldIn(f, b, "OTHER", "B") // 列 (machine) の先頭を他の session が持つ
	waitRunStart(f, 1)
	wait := exec.Command(bin, "--", "/bin/sh", "-c", "echo start A >> "+f.log)
	wait.Dir = a
	wait.Env = f.env(sessionEnv + "=S1")
	f.track(wait)
	if err := wait.Start(); err != nil {
		t.Fatal(err)
	}
	f.waitTickets(2)
	if info, ok := f.queue().readInfo(2); !ok || info.Session != "S1" || !info.RunStart.IsZero() {
		t.Fatalf("待っている札の前提が崩れている: %+v ok=%v", info, ok)
	}
	if got := runGuard(t, f.state, editInput("S1", filepath.Join(a, "x.go"))); got.raw != "" {
		t.Fatalf("待っているだけの自分の札で反応した: %q", got.raw)
	}
	f.release(gb)
	if rc := exitCode(t, wait); rc != 0 {
		t.Fatalf("待っていた run の rc=%d", rc)
	}
}

// run の cwd がサブディレクトリなら、その下だけを止める
func TestEditGuardLimitsToRunCwdSubtree(t *testing.T) {
	t.Setenv(sessionEnv, "")
	f := newFixture(t)
	repo := realRepo(t, "a")
	sub := filepath.Join(repo, "src", "foo")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// 大小を区別しない FS (macOS の既定) では、run の cwd を書く先と違う綴りで起こす (札の cwd は $PWD の綴りになる)。綴りの文字列で比べると cwd の下を止め損ねる
	runCwd := sub
	if spelled := filepath.Join(repo, "src", "FOO"); sameFile(spelled, sub) {
		runCwd = spelled
	}
	g := startHeldIn(f, runCwd, "S1", "A")
	waitRunStart(f, 1)
	if got := runGuard(t, f.state, editInput("S1", filepath.Join(sub, "a.go"))); got.decision != "deny" {
		t.Errorf("cwd の下を止めない: %q", got.raw)
	}
	if got := runGuard(t, f.state, editInput("S1", filepath.Join(repo, "docs", "a.md"))); got.raw != "" {
		t.Errorf("cwd の外まで止めた: %q", got.raw)
	}
	f.release(g)
}

// 書く先の綴り (symlink 越し・相対パス・まだ無い dir・NotebookEdit の欄) が違っても、実体の作業ツリーで判定する
func TestEditGuardResolvesPathSpellings(t *testing.T) {
	t.Setenv(sessionEnv, "")
	f := newFixture(t)
	repo := realRepo(t, "a")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	// ファイルの symlink (~/.claude/rules/x.md → dotfiles の _claude/rules/x.md の形)。リンクの置き場は repo の外
	if err := os.WriteFile(filepath.Join(repo, "rule.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fileLink := filepath.Join(t.TempDir(), "rule.md")
	if err := os.Symlink(filepath.Join(repo, "rule.md"), fileLink); err != nil {
		t.Fatal(err)
	}
	g := startHeldIn(f, repo, "S1", "A")
	waitRunStart(f, 1)
	cases := map[string]map[string]any{
		"symlink 越し":    editInput("S1", filepath.Join(link, "x.go")),
		"ファイルの symlink": editInput("S1", fileLink),
		"まだ無い dir":      editInput("S1", filepath.Join(repo, "new", "deep", "x.go")),
		"相対パス":          {"tool_name": "Write", "session_id": "S1", "cwd": repo, "tool_input": map[string]any{"file_path": "sub/x.go"}},
		"MultiEdit":     {"tool_name": "MultiEdit", "session_id": "S1", "cwd": "/", "tool_input": map[string]any{"file_path": filepath.Join(repo, "m.go")}},
		"NotebookEdit":  {"tool_name": "NotebookEdit", "session_id": "S1", "cwd": "/", "tool_input": map[string]any{"notebook_path": filepath.Join(repo, "n.ipynb")}},
	}
	for name, in := range cases {
		if got := runGuard(t, f.state, in); got.decision != "deny" {
			t.Errorf("%s: 止めない: %q", name, got.raw)
		}
	}
	if got := runGuard(t, f.state, map[string]any{"tool_name": "Bash", "session_id": "S1", "tool_input": map[string]any{"command": "touch " + repo + "/x"}}); got.raw != "" {
		t.Errorf("Bash に反応した: %q", got.raw)
	}
	f.release(g)
}

// 持ち主の serial-run が死に子だけが走っている札 (孤児) は、Session が同じでも止めずに知らせる (TaskStop の対象が無く、子の同一性も確かめきれない)。
// 子も居ない札は数えない
func TestEditGuardOrphanAndDeadTickets(t *testing.T) {
	t.Setenv(sessionEnv, "")
	f := newFixture(t)
	repo := realRepo(t, "a")
	child := startSleeper(t)
	start, known := procStart(child)
	if !known || start == "" {
		t.Fatal("ps で子の開始時刻を取れない")
	}
	base := ticketInfo{Pid: 999999, Start: time.Now(), RunStart: time.Now(), Cwd: repo, Cmd: "make test", Session: "S1", V: ticketVersion}
	orphan := base
	orphan.ChildPid, orphan.ChildStartUTC = child, start
	writeDeadTicket(t, f, orphan)
	if st := stateOfMode(firstTicket(f), false); st != stateOrphan {
		t.Fatalf("孤児の前提が崩れている: state=%v", st)
	}
	got := runGuard(t, f.state, editInput("S1", filepath.Join(repo, "x.go")))
	if got.decision != "" || !strings.Contains(got.context, "子 pid") {
		t.Errorf("孤児の札で止めた / 知らせない: %q", got.raw)
	}
	// 別の hook の probe が同じ札の lock を持っている間 (並列の Edit) も、生きた自分の run と読まない
	holdProbe := func() func() {
		h, err := os.OpenFile(firstTicket(f), os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(int(h.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		return func() { _ = h.Close() }
	}
	release := holdProbe()
	got = runGuard(t, f.state, editInput("S1", filepath.Join(repo, "x.go")))
	release()
	if got.decision != "" || !strings.Contains(got.context, "子 pid") {
		t.Errorf("probe が重なった孤児の札で止めた / 知らせない: %q", got.raw)
	}
	writeDeadTicket(t, f, base) // 子の無い死んだ札
	if got := runGuard(t, f.state, editInput("S1", filepath.Join(repo, "x.go"))); got.raw != "" {
		t.Errorf("死んだ札で反応した: %q", got.raw)
	}
	release = holdProbe()
	got = runGuard(t, f.state, editInput("S1", filepath.Join(repo, "x.go")))
	release()
	if got.raw != "" {
		t.Errorf("probe が重なった死んだ札で反応した: %q", got.raw)
	}
}

// 判定できないとき (札を開けない・読めない・git が答えない) は通し、hook.log に理由を残す
func TestEditGuardFailsOpenWithLoggedReason(t *testing.T) {
	t.Setenv(sessionEnv, "")
	f := newFixture(t)
	repo := realRepo(t, "a")
	if err := os.MkdirAll(f.qdir(), 0o700); err != nil {
		t.Fatal(err)
	}
	// 読めない札: 持ち主 (このテスト) が flock を持ったまま、中身が JSON でない
	bad, err := os.OpenFile(firstTicket(f), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer bad.Close()
	if err := syscall.Flock(int(bad.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if _, err := bad.WriteString("{broken"); err != nil {
		t.Fatal(err)
	}
	if got := runGuard(t, f.state, editInput("S1", filepath.Join(repo, "x.go"))); got.raw != "" {
		t.Errorf("読めない札で反応した: %q", got.raw)
	}
	logText := readFile(hookLogPath(f.state))
	if !strings.Contains(logText, "edit-guard:pass") || !strings.Contains(logText, "札を読めない") {
		t.Errorf("読めない札の理由が hook.log に無い: %q", logText)
	}

	// git が答えない: 走っている自分の札があり、PATH に git が無い
	f2 := newFixture(t)
	g := startHeldIn(f2, repo, "S1", "A")
	waitRunStart(f2, 1)
	t.Setenv("PATH", t.TempDir())
	if got := runGuard(t, f2.state, editInput("S1", filepath.Join(repo, "x.go"))); got.raw != "" {
		t.Errorf("git が無いのに反応した: %q", got.raw)
	}
	if logText := readFile(hookLogPath(f2.state)); !strings.Contains(logText, "git が答えない") {
		t.Errorf("git の失敗の理由が hook.log に無い: %q", logText)
	}
	f2.release(g)
}
