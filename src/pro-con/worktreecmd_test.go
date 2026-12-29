package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pro-con/agents"
	"pro-con/card"
	"pro-con/config"
	"pro-con/dispatcher"
	"pro-con/gitx"
	"pro-con/live"
	"pro-con/schedule"
	"pro-con/store"
	"pro-con/wtclean"

	"proctree/localetest"
)

// worktreeFixture は sandbox (TestMain が wtclean に登録した置き場) の下に、完了したカード C-001 の PG の worktree を持つ repo と
// 状態の置き場を作る。worktree の先端は origin/master の祖先 (消してよい)。
func worktreeFixture(t *testing.T) (env worktreeEnv, wt string) {
	t.Helper()
	return worktreeFixtureIn(t, "repo")
}

// worktreeFixtureIn は worktreeFixture を、repo の dir の名前を選んで作る。
func worktreeFixtureIn(t *testing.T, name string) (env worktreeEnv, wt string) {
	t.Helper()
	root, err := os.MkdirTemp(worktreeSandbox, "cmd")
	if err != nil {
		t.Fatal(err)
	}
	root, _ = filepath.EvalSymlinks(root)
	repo, dir := filepath.Join(root, name), filepath.Join(root, "state")
	for _, d := range []string{repo, dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = gitx.Env()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "master")
	run("commit", "-q", "--allow-empty", "-m", "base")
	run("update-ref", "refs/remotes/origin/master", "HEAD")
	wt = filepath.Join(repo, ".claude", "worktrees", "pc-c-001")
	run("worktree", "add", "-q", "-b", wtclean.BranchName("pc-c-001"), wt, "master")
	data, err := json.Marshal(store.State{Cards: []card.Card{{ID: "C-001", Repo: "r", State: card.Done}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, store.StateFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return worktreeEnv{dir: dir, repos: map[string]string{"r": repo}, sessions: func(context.Context) ([]agents.Session, error) { return nil, nil },
		procCwds: func(context.Context) ([]string, error) { return []string{"/"}, nil }}, wt
}

func TestWorktreeCleanListsWithoutYes(t *testing.T) {
	env, wt := worktreeFixture(t)
	var out, errOut bytes.Buffer
	if rc := runWorktree([]string{"clean"}, env, &out, &errOut); rc != 0 {
		t.Fatalf("rc = %d: %s", rc, errOut.String())
	}
	if !strings.Contains(out.String(), "消してよい (1 個)") || !strings.Contains(out.String(), "pro-con worktree clean --yes") {
		t.Errorf("一覧 = %q", out.String())
	}
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("--yes なしで消した: %v", err)
	}
}

func TestWorktreeCleanYesRemoves(t *testing.T) {
	env, wt := worktreeFixture(t)
	var out, errOut bytes.Buffer
	if rc := runWorktree([]string{"clean", "--yes"}, env, &out, &errOut); rc != 0 {
		t.Fatalf("rc = %d: %s / %s", rc, out.String(), errOut.String())
	}
	if _, err := os.Stat(wt); !errors.Is(err, os.ErrNotExist) || !strings.Contains(out.String(), "消した pc-c-001") {
		t.Errorf("消していない: %v / %q", err, out.String())
	}
}

// disposable_tmp の repo では、tmp/ の無視されたファイルだけの worktree を --yes で退避してから消し、退避した先を出す。
// 30 日を過ぎた退避は同じ --yes で消す (結果の 1 行は最後のまま)。設定に無い repo の tmp/ は今までどおり残す。
func TestWorktreeCleanYesStashesTmp(t *testing.T) {
	for _, disposable := range []bool{true, false} {
		env, wt := worktreeFixture(t)
		if disposable {
			env.disposableTmp = map[string]bool{"r": true}
		}
		repo := env.repos["r"]
		if err := os.WriteFile(filepath.Join(repo, ".git", "info", "exclude"), []byte("tmp/\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(wt, "tmp"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wt, "tmp", "mut-456.log"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		old := filepath.Join(env.dir, wtclean.TmpStashDir, "r", "pc-c-000")
		if err := os.MkdirAll(old, 0o755); err != nil {
			t.Fatal(err)
		}
		past := time.Now().Add(-wtclean.TmpKeep - time.Hour)
		if err := os.Chtimes(old, past, past); err != nil {
			t.Fatal(err)
		}
		var out, errOut bytes.Buffer
		if rc := runWorktree([]string{"clean", "--yes"}, env, &out, &errOut); rc != 0 {
			t.Fatalf("rc = %d: %s / %s", rc, out.String(), errOut.String())
		}
		dest := filepath.Join(env.dir, wtclean.TmpStashDir, "r", "pc-c-001")
		lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
		if !strings.HasPrefix(lines[len(lines)-1], schedule.ResultPrefix) || !strings.Contains(out.String(), "tmp/ の退避を消した (30 日を過ぎた): "+old) {
			t.Errorf("disposable=%v: 30 日を過ぎた退避を消していないか、結果の行が最後に無い:\n%s", disposable, out.String())
		}
		_, err := os.Stat(wt)
		switch {
		case disposable && (!errors.Is(err, os.ErrNotExist) || !strings.Contains(out.String(), "へ退避した") || !strings.Contains(out.String(), dest)):
			t.Errorf("tmp/ だけの worktree を退避して消していない: %v\n%s", err, out.String())
		case disposable:
			if _, err := os.Stat(filepath.Join(dest, "tmp", "mut-456.log")); err != nil {
				t.Errorf("退避に無い: %v", err)
			}
		case err != nil || !strings.Contains(out.String(), "無視されたファイルがある (tmp/mut-456.log)"):
			t.Errorf("設定に無い repo の tmp/ を理由に残していない: %v\n%s", err, out.String())
		}
	}
}

// disposable_tmp のパスは、設定の repo と同じ場所 (symlink を解いて) のものだけを印にする。
func TestDisposableTmpRepos(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{"real/dotfiles", "src/other"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(home, "real", "dotfiles"), filepath.Join(home, "dotfiles")); err != nil {
		t.Fatal(err)
	}
	repos := map[string]string{"dotfiles": filepath.Join(home, "real", "dotfiles"), "other": filepath.Join(home, "src", "other")}
	if got := disposableTmpRepos(config.Config{}, home, repos); len(got) != 1 || !got["dotfiles"] {
		t.Errorf("既定 (~/dotfiles が link) = %v", got)
	}
	if got := disposableTmpRepos(config.Config{DisposableTmp: []string{}}, home, repos); len(got) != 0 {
		t.Errorf("空の列 = %v", got)
	}
	if got := disposableTmpRepos(config.Config{DisposableTmp: []string{"~/src/other", "~/missing"}}, home, repos); len(got) != 1 || !got["other"] {
		t.Errorf("書いた値 = %v", got)
	}
}

// --yes は最後に結果の 1 行を出す (dispatcher の予定はこの行をそのまま記録と画面に出す)。
// 作業中のカード C-002 の worktree は残した側に数える。
func TestWorktreeCleanYesPrintsResultLine(t *testing.T) {
	env, _ := worktreeFixture(t)
	repo := env.repos["r"]
	add := exec.Command("git", "-C", repo, "worktree", "add", "-q", "-b", wtclean.BranchName("pc-c-002"), filepath.Join(repo, ".claude", "worktrees", "pc-c-002"), "master")
	add.Env = gitx.Env()
	if b, err := add.CombinedOutput(); err != nil {
		t.Fatalf("git worktree add: %v\n%s", err, b)
	}
	if err := store.Update(env.dir, func(s *store.State) error {
		s.Cards = append(s.Cards, card.Card{ID: "C-002", Repo: "r", State: card.Running})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if rc := runWorktree([]string{"clean", "--yes"}, env, &out, &errOut); rc != 0 {
		t.Fatalf("rc = %d: %s / %s", rc, out.String(), errOut.String())
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if got, want := lines[len(lines)-1], schedule.ResultPrefix+"worktree 消した 1・残した 1・失敗 0 / session 消した 0 枚・失敗 0 枚 (rc=0)"; got != want {
		t.Errorf("最後の行 = %q; want %q", got, want)
	}
}

// 走査に失敗した repo があれば rc=1 で、結果の行もその rc を持つ (dispatcher が終わりを待てなかったときも、行から失敗が分かる)。
func TestWorktreeCleanResultLineCarriesRC(t *testing.T) {
	env, _ := worktreeFixture(t)
	env.repos["gone"] = filepath.Join(filepath.Dir(env.dir), "no-such-repo")
	var out, errOut bytes.Buffer
	rc := runWorktree([]string{"clean", "--yes"}, env, &out, &errOut)
	if rc != 1 || !strings.HasSuffix(out.String(), " (rc=1)\n") || !strings.Contains(out.String(), schedule.ResultPrefix) {
		t.Errorf("rc=%d 最後の行:\n%s / %s", rc, out.String(), errOut.String())
	}
}

// 別の worktree clean --yes (dispatcher の予定か人の手の実行) が lock を持っていれば、何も消さずに schedule.ExitLocked で抜ける。
// 一覧だけ (--yes なし) は lock を取らない。
func TestWorktreeCleanYesRefusesWhileLocked(t *testing.T) {
	env, wt := worktreeFixture(t)
	unlock, err := dispatcher.LockWorktreeClean(env.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	loads := 0 // 本物は設定と claude の実体を読む (数秒〜30 秒)。lock を取る前に読まない (dispatcher の予定の子が lock を取るまでの窓を広げない)
	env.load = func(*worktreeEnv) error { loads++; return nil }
	var out, errOut bytes.Buffer
	if rc := runWorktree([]string{"clean", "--yes"}, env, &out, &errOut); rc != schedule.ExitLocked || !strings.Contains(errOut.String(), "別の pro-con worktree clean --yes が動いている") || loads != 0 {
		t.Errorf("rc = %d, stderr = %q, load %d 回", rc, errOut.String(), loads)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("lock を持たれているのに消した: %v", err)
	}
	out.Reset()
	if rc := runWorktree([]string{"clean"}, env, &out, &errOut); rc != 0 || !strings.Contains(out.String(), "消してよい (1 個)") {
		t.Errorf("一覧だけでも lock で止まった: rc=%d %q", rc, out.String())
	}
}

// session を読めないときは 0 本と読まずに止まる (動いている PG の worktree を消さない)。
func TestWorktreeCleanStopsWhenSessionsUnreadable(t *testing.T) {
	env, wt := worktreeFixture(t)
	env.sessions = func(context.Context) ([]agents.Session, error) { return nil, agents.ErrEmptyOutput }
	var out, errOut bytes.Buffer
	if rc := runWorktree([]string{"clean", "--yes"}, env, &out, &errOut); rc != 1 || !strings.Contains(errOut.String(), "session を読めない") {
		t.Errorf("rc = %d, stderr = %q", rc, errOut.String())
	}
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("消した: %v", err)
	}
}

// 1 週間で記録から消したカード (片付けの印だけがある) を --yes で片付ける: worktree とブランチを消した後、pro-con が起動した
// session の transcript と claude の job を消し、起動の記録の行と印を消す依頼 (forget) を受付の箱に置く。--yes なしでは全部並べるだけ。
func TestWorktreeCleanRemovesSessionsOfPurgedCard(t *testing.T) {
	env, wt := worktreeFixture(t)
	const sid = "11111111-1111-4111-8111-111111111111"
	if err := store.Update(env.dir, func(s *store.State) error { s.Cards, s.NextID = nil, 2; return nil }); err != nil {
		t.Fatal(err)
	}
	mark, _ := json.Marshal(store.Purged{CardID: "C-001", Repo: "r", Worktree: wt, Sessions: []store.PurgedSession{{ID: "aaaa0001", SessionID: sid}}})
	if err := os.WriteFile(filepath.Join(env.dir, store.PurgeFile), append(mark, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := live.Register(filepath.Join(env.dir, live.RegistryFile), live.Owned{ID: "aaaa0001", SessionID: sid, PID: 1, CardID: "C-001"}); err != nil {
		t.Fatal(err)
	}
	home := filepath.Dir(env.dir)
	env.projects, env.jobsDir = filepath.Join(home, "projects"), filepath.Join(home, "jobs")
	tr := filepath.Join(env.projects, "-x-pc-c-001", sid+".jsonl")
	cwd, _ := json.Marshal(wt)
	for p, s := range map[string]string{tr: `{"cwd":` + string(cwd) + "}\n", filepath.Join(env.jobsDir, "aaaa0001", "state.json"): `{"sessionId":"` + sid + `","cwd":` + string(cwd) + "}"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var removed []string
	env.removeJob = func(_ context.Context, id string) error {
		removed = append(removed, id)
		return os.RemoveAll(filepath.Join(env.jobsDir, id))
	}
	var out, errOut bytes.Buffer
	if rc := runWorktree([]string{"clean"}, env, &out, &errOut); rc != 0 || !strings.Contains(out.String(), "C-001 (r・記録から消したカード): session 1 本・transcript 1 個") {
		t.Fatalf("一覧 (rc=%d) = %s / %s", rc, out.String(), errOut.String())
	}
	if _, err := os.Stat(tr); err != nil || len(removed) > 0 {
		t.Fatalf("--yes なしで消した: %v %v", err, removed)
	}
	out.Reset()
	if rc := runWorktree([]string{"clean", "--yes"}, env, &out, &errOut); rc != 0 {
		t.Fatalf("rc = %d: %s / %s", rc, out.String(), errOut.String())
	}
	if _, err := os.Stat(wt); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worktree を消していない: %s", out.String())
	}
	if _, err := os.Stat(tr); !errors.Is(err, os.ErrNotExist) || len(removed) != 1 {
		t.Fatalf("transcript / job を消していない: %v %v\n%s", err, removed, out.String())
	}
	reqs := store.PendingRequests(env.dir)
	if len(reqs) != 1 || reqs[0].Kind != store.KindForget || reqs[0].CardID != "C-001" || len(reqs[0].Sessions) != 1 || reqs[0].Sessions[0] != sid {
		t.Fatalf("forget の依頼 = %+v", reqs)
	}
	if !strings.HasSuffix(out.String(), schedule.ResultPrefix+"worktree 消した 1・残した 0・失敗 0 / session 消した 1 枚・失敗 0 枚 (rc=0)\n") {
		t.Errorf("結果の行が session を数えていない:\n%s", out.String())
	}
}

func TestWorktreeUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"prune"}, {"clean", "--force"}, {"clean", "x"}} {
		var out, errOut bytes.Buffer
		if rc := runWorktree(args, worktreeEnv{}, &out, &errOut); rc != 2 || !strings.Contains(errOut.String(), "usage") {
			t.Errorf("%v: rc = %d", args, rc)
		}
	}
}

// 濁点のある名前の dir の repo でも、中でプロセスが動いている worktree は消してよいものに出さない。
// lsof はディスクにある綴り (ここでは濁点を分けたもの) で、git は濁点をまとめた綴りで返す。設定の repo も、人が打つまとめた綴りにする。
func TestWorktreeCleanKeepsBusyWorktreeUnderJapaneseDir(t *testing.T) {
	const onDisk, typed = "フ\u309aロシ\u3099ェクト", "プロジェクト"
	env, wt := worktreeFixtureIn(t, onDisk)
	env.repos["r"] = strings.Replace(env.repos["r"], onDisk, typed, 1)
	env.procCwds = lsofCwds
	cmd := exec.Command("/bin/cat")
	cmd.Dir = wt
	localetest.Start(t, cmd)
	localetest.Each(t, func(t *testing.T) {
		var out, errOut bytes.Buffer
		if rc := runWorktree([]string{"clean"}, env, &out, &errOut); rc != 0 {
			t.Fatalf("rc = %d: %s", rc, errOut.String())
		}
		if !strings.Contains(out.String(), "その中を作業ディレクトリにしたプロセスが居る") {
			t.Errorf("中でプロセスが動いている worktree を、残すものに数えていない:\n%s", out.String())
		}
	})
}

// path に日本語や `\` を含む dir で動いているプロセスを、本物の lsof で見つける。
func TestLsofCwdsFindsRewrittenPaths(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, name := range []string{"作業", `a\b`} {
		cmd := exec.Command("/bin/cat")
		cmd.Dir = filepath.Join(root, name)
		if err := os.Mkdir(cmd.Dir, 0o700); err != nil {
			t.Fatal(err)
		}
		localetest.Start(t, cmd)
		dirs = append(dirs, cmd.Dir)
	}
	localetest.Each(t, func(t *testing.T) {
		got, err := lsofCwds(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, dir := range dirs {
			if !slices.Contains(got, dir) {
				t.Errorf("%s で動いているプロセスを見落とした", dir)
			}
		}
	})
}
