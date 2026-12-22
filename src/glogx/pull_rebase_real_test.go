package main

import (
	"context"
	"errors"
	"glogx/internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runGitPullRebase を実 git で検証する。守りたい不変条件は「pull の後始末の abort は、pull が起こした rebase だけに
// 掛ける」で、rebase の途中かどうかは git dir の中身 (rebase-merge) で決まるため、stub では確かめられない。
//
// 🚨 このテストは `git rebase --abort` を本物で走らせる。継承した GIT_DIR / GIT_WORK_TREE があると、cwd ではなく
// その repo を相手にする (hook から起動された go test 等)。下の pullSandbox が環境変数を外し、cwd の repo が
// 使い捨ての repo であることを確かめてから走らせる (違えば実行しない)。

// pullSandbox は ./tmp に bare の origin と clone を作り、clone へ cd して clone のパスを返す。
func pullSandbox(t *testing.T) string {
	t.Helper()
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR", "GIT_PREFIX"} {
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
	base, err := os.MkdirTemp(testenv.RepoTmpDir(t), "glogx-pull-real") //nolint:usetesting // 使い捨て repo は ./tmp 規約 (worktree_status_real_test.go 冒頭の doc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	origin, work := filepath.Join(base, "origin.git"), filepath.Join(base, "work")
	gitIn(t, base, "init", "-q", "--bare", "-b", "master", origin)
	gitIn(t, base, "clone", "-q", origin, work)
	gitIn(t, work, "config", "user.email", "t@example.com")
	gitIn(t, work, "config", "user.name", "t")
	for _, name := range []string{"a", "b", "c"} {
		writeFileIn(t, work, name, name+"\n")
		gitIn(t, work, "add", name)
		gitIn(t, work, "commit", "-q", "-m", name)
	}
	gitIn(t, work, "push", "-q", "origin", "master")
	t.Chdir(work)
	// 🚨 実行前の拒否: cwd の repo が使い捨ての clone でなければ、破壊的な git を 1 つも走らせない
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatalf("cwd の repo を解決できない: %v", err)
	}
	gotTop, _ := filepath.EvalSymlinks(strings.TrimSpace(string(top)))
	wantTop, _ := filepath.EvalSymlinks(work)
	if gotTop != wantTop {
		t.Fatalf("cwd の repo が使い捨ての clone ではない (got %s, want %s)。実 repo を触らないよう中止する", gotTop, wantTop)
	}
	return work
}

func gitIn(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func writeFileIn(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func rebaseMergeExists(t *testing.T, work string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(work, ".git", "rebase-merge"))
	return err == nil
}

// ユーザーが `git rebase -i` を edit で止めたまま u を押しても、pull を断り、その rebase を abort しない。
func TestPullRebaseRefusesWhileUsersRebaseInProgress(t *testing.T) {
	work := pullSandbox(t)
	cmd := exec.Command("git", "rebase", "-i", "HEAD~2")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "GIT_SEQUENCE_EDITOR=sed -i.bak s/^pick/edit/", "GIT_EDITOR=true")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("前提: rebase -i を edit で止められない: %v\n%s", err, out)
	}
	if !rebaseMergeExists(t, work) {
		t.Fatal("前提: rebase-merge が無い (rebase が止まっていない)")
	}

	err := runGitPullRebase(context.Background())
	if err == nil || !strings.Contains(err.Error(), "rebase の途中") {
		t.Fatalf("rebase の途中なのに pull を断らなかった: %v", err)
	}
	if !rebaseMergeExists(t, work) {
		t.Fatal("🚨 ユーザーが止めていた rebase を abort した (rebase-merge が消えた)")
	}
}

// pull 自身が conflict で止めた rebase は、これまでどおり abort して元に戻す。
func TestPullRebaseAbortsItsOwnConflict(t *testing.T) {
	work := pullSandbox(t)
	other := filepath.Join(filepath.Dir(work), "other")
	gitIn(t, filepath.Dir(work), "clone", "-q", filepath.Join(filepath.Dir(work), "origin.git"), other)
	gitIn(t, other, "config", "user.email", "t@example.com")
	gitIn(t, other, "config", "user.name", "t")
	writeFileIn(t, other, "a", "theirs\n")
	gitIn(t, other, "commit", "-q", "-am", "theirs")
	gitIn(t, other, "push", "-q", "origin", "master")

	writeFileIn(t, work, "a", "ours\n")
	gitIn(t, work, "commit", "-q", "-am", "ours")
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))

	err := runGitPullRebase(context.Background())
	if err == nil || !strings.Contains(err.Error(), "中断して元に戻しました") {
		t.Fatalf("pull の conflict を abort しなかった: %v", err)
	}
	// 理由は git の出力の 1 行目 (From <remote>) ではなく CONFLICT の行。全文は w でコピーできるよう別に持つ
	if !strings.Contains(err.Error(), "CONFLICT") || strings.Contains(err.Error(), "From ") {
		t.Errorf("conflict の理由の行を選んでいない: %v", err)
	}
	var ge *gitOutputError
	if !errors.As(err, &ge) || !strings.Contains(ge.Output, "From ") {
		t.Errorf("git の出力の全文を持っていない: %#v", err)
	}
	if rebaseMergeExists(t, work) {
		t.Fatal("pull が起こした rebase が残っている (abort されていない)")
	}
	if got := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD")); got != head {
		t.Fatalf("abort 後の HEAD が pull 前と違う: got %s, want %s", got, head)
	}
}

// 空になった cherry-pick で止まった状態 (CHERRY_PICK_HEAD があり作業ツリーは clean) でも pull を断り、その状態を消さない。
func TestPullRebaseRefusesWhileCherryPickInProgress(t *testing.T) {
	work := pullSandbox(t)
	cmd := exec.Command("git", "cherry-pick", "HEAD")
	cmd.Dir = work
	_ = cmd.Run() // 空の cherry-pick は rc≠0 で止まる。止まったことは下の CHERRY_PICK_HEAD で確かめる
	head := filepath.Join(work, ".git", "CHERRY_PICK_HEAD")
	if _, err := os.Stat(head); err != nil {
		t.Fatalf("前提: CHERRY_PICK_HEAD が無い (cherry-pick が止まっていない): %v", err)
	}

	err := runGitPullRebase(context.Background())
	if err == nil || !strings.Contains(err.Error(), "cherry-pick の途中") {
		t.Fatalf("cherry-pick の途中なのに pull を断らなかった: %v", err)
	}
	if _, statErr := os.Stat(head); statErr != nil {
		t.Fatal("🚨 ユーザーが止めていた cherry-pick の状態を消した (CHERRY_PICK_HEAD が無い)")
	}
}

// branch の上で bisect を始めた直後も pull を断る (断らないと pull が bisect 中の branch を動かす)。
func TestPullRebaseRefusesWhileBisecting(t *testing.T) {
	work := pullSandbox(t)
	gitIn(t, work, "bisect", "start")
	if _, err := os.Stat(filepath.Join(work, ".git", "BISECT_LOG")); err != nil {
		t.Fatalf("前提: BISECT_LOG が無い: %v", err)
	}
	if err := runGitPullRebase(context.Background()); err == nil || !strings.Contains(err.Error(), "bisect の途中") {
		t.Fatalf("bisect の途中なのに pull を断らなかった: %v", err)
	}
}

// conflict で止まった merge は作業ツリーが汚れているが、「commit か stash」ではなく「merge の途中」と案内する
// (途中状態の検査が作業ツリーの検査より先)。
func TestPullRebaseTellsMergeInProgressBeforeDirtyTree(t *testing.T) {
	work := pullSandbox(t)
	gitIn(t, work, "checkout", "-q", "-b", "side")
	writeFileIn(t, work, "a", "side\n")
	gitIn(t, work, "commit", "-q", "-am", "side")
	gitIn(t, work, "checkout", "-q", "master")
	writeFileIn(t, work, "a", "master\n")
	gitIn(t, work, "commit", "-q", "-am", "master")
	cmd := exec.Command("git", "merge", "side")
	cmd.Dir = work
	_ = cmd.Run() // conflict で rc≠0。止まったことは MERGE_HEAD で確かめる
	if _, err := os.Stat(filepath.Join(work, ".git", "MERGE_HEAD")); err != nil {
		t.Fatalf("前提: MERGE_HEAD が無い (merge が conflict で止まっていない): %v", err)
	}
	if err := runGitPullRebase(context.Background()); err == nil || !strings.Contains(err.Error(), "merge の途中") {
		t.Fatalf("conflict で止まった merge で「merge の途中」と案内しなかった: %v", err)
	}
}

// 本物の partial clone (clone --filter=blob:none) でも u の pull --rebase が通る。相手が変えたファイルの旧 blob は手元に無く、
// rebase がそれを取りに行く (git に --no-lazy-fetch を付けたままだと rc=128 で落ちる)。
func TestPullRebaseWorksInPartialClone(t *testing.T) {
	work := pullSandbox(t)
	base := filepath.Dir(work)
	origin := filepath.Join(base, "origin.git")
	gitIn(t, origin, "config", "uploadpack.allowFilter", "true")
	other := filepath.Join(base, "other")
	gitIn(t, base, "clone", "-q", origin, other)
	part := filepath.Join(base, "part")
	gitIn(t, base, "clone", "-q", "--filter=blob:none", "file://"+origin, part)
	gitIn(t, part, "config", "user.email", "t@example.com")
	gitIn(t, part, "config", "user.name", "t")
	gitIn(t, other, "config", "user.email", "t@example.com")
	gitIn(t, other, "config", "user.name", "t")
	writeFileIn(t, other, "a", "theirs\n")
	gitIn(t, other, "commit", "-q", "-am", "theirs")
	gitIn(t, other, "push", "-q", "origin", "master")
	writeFileIn(t, part, "d", "ours\n")
	gitIn(t, part, "add", "d")
	gitIn(t, part, "commit", "-q", "-m", "ours")
	t.Chdir(part)

	if err := runGitPullRebase(context.Background()); err != nil {
		t.Fatalf("partial clone で pull --rebase が失敗した: %v", err)
	}
	if got := strings.TrimSpace(gitIn(t, part, "show", "HEAD~1:a")); got != "theirs" {
		t.Fatalf("pull 後の HEAD~1:a = %q (相手の commit の上に載っていない)", got)
	}
}

// pushFromOther は別の clone から branch へ 1 commit 積んで push する。
func pushFromOther(t *testing.T, work, branch, file string) {
	t.Helper()
	base := filepath.Dir(work)
	other := filepath.Join(base, "other-"+file)
	gitIn(t, base, "clone", "-q", "-b", branch, filepath.Join(base, "origin.git"), other)
	gitIn(t, other, "config", "user.email", "t@example.com")
	gitIn(t, other, "config", "user.name", "t")
	writeFileIn(t, other, file, "theirs\n")
	gitIn(t, other, "add", file)
	gitIn(t, other, "commit", "-q", "-m", "theirs "+file)
	gitIn(t, other, "push", "-q", "origin", branch)
}

func headSubject(t *testing.T, work string) string {
	t.Helper()
	return strings.TrimSpace(gitIn(t, work, "log", "-1", "--format=%s"))
}

// 同じ checkout の別の fetch が FETCH_HEAD を書き換えて pull が止まったら、打ち直して通す。
func TestPullRebaseRetriesWhenAnotherFetchRewritesFetchHead(t *testing.T) {
	work := pullSandbox(t)
	pushFromOther(t, work, "master", "m")
	// 重なりを時間に頼らずに作る: pull の中の fetch が ref を更新する直前に、別の fetch が書く行を FETCH_HEAD へ足す。
	// 2 回目の pull では更新する ref が無く、hook は何も足さない
	ran := filepath.Join(filepath.Dir(work), "hook-ran")
	writeHook(t, work, "reference-transaction", `[ "$1" = prepared ] && grep -q refs/remotes/ || exit 0
: > '`+ran+`'
printf "%s\t\tbranch 'other' of x\n" "$(git rev-parse HEAD)" >> "$(git rev-parse --git-dir)/FETCH_HEAD"`)

	if err := runGitPullRebase(context.Background()); err != nil {
		t.Fatalf("別の fetch と重なった pull が通らない: %v", err)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Fatal("前提: hook が走っていない (重なりを作れていない)")
	}
	if got := headSubject(t, work); got != "theirs m" {
		t.Errorf("HEAD = %q", got)
	}
}

func TestPullHitConcurrentFetch(t *testing.T) {
	for out, want := range map[string]bool{
		"fatal: Cannot rebase onto multiple branches.":                                        true,
		"from the remote, but no such ref was fetched.":                                       true,
		"merge: 0d80b6a - not something we can merge":                                         true,
		"error: could not apply 0d80b6a... fix: Cannot rebase onto multiple branches で止まる":    false,
		"CONFLICT (content): Merge conflict in a":                                             false,
		"fatal: Could not read from remote repository.":                                       false,
		"There is no tracking information for the current branch.":                            false,
		"fatal: unable to access 'https://example.com/': Could not resolve host: example.com": false,
	} {
		if got := pullHitConcurrentFetch(out); got != want {
			t.Errorf("pullHitConcurrentFetch(%q) = %v", out, got)
		}
	}
}

func writeHook(t *testing.T, work, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(work, ".git", "hooks", name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// 今の branch だけでなく、ほかの branch の remote-tracking の ref と tag も更新する。fast-forward では post-merge hook が走る。
func TestPullRebaseFastForwardUpdatesOtherRefsAndRunsPostMerge(t *testing.T) {
	work := pullSandbox(t)
	gitIn(t, work, "push", "-q", "origin", "HEAD:refs/heads/side")
	gitIn(t, work, "fetch", "-q")
	pushFromOther(t, work, "side", "s")
	pushFromOther(t, work, "master", "m")
	gitIn(t, filepath.Join(filepath.Dir(work), "other-m"), "push", "-q", "origin", "HEAD:refs/tags/v1")
	marker := filepath.Join(filepath.Dir(work), "post-merge-ran")
	writeHook(t, work, "post-merge", ": > '"+marker+"'")

	if err := runGitPullRebase(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := headSubject(t, work); got != "theirs m" {
		t.Errorf("HEAD = %q", got)
	}
	if got := strings.TrimSpace(gitIn(t, work, "log", "-1", "--format=%s", "origin/side")); got != "theirs s" {
		t.Errorf("origin/side = %q (ほかの branch が更新されていない)", got)
	}
	if got := strings.TrimSpace(gitIn(t, work, "tag")); got != "v1" {
		t.Errorf("tag = %q", got)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("post-merge hook が走っていない")
	}
}

// remote で消えた branch を「pull できた」にしない (手元には古い remote-tracking の ref が残っている)。打ち直しは上限で終わり、
// 失敗しても、ほかの branch の remote-tracking の ref は更新する。
func TestPullRebaseFailsWhenUpstreamBranchIsGone(t *testing.T) {
	work := pullSandbox(t)
	base := filepath.Dir(work)
	gitIn(t, work, "checkout", "-q", "-b", "side")
	gitIn(t, work, "push", "-q", "-u", "origin", "side")
	gitIn(t, filepath.Join(base, "origin.git"), "branch", "-D", "side")
	pushFromOther(t, work, "master", "m")
	count, script := filepath.Join(base, "fetches"), filepath.Join(base, "upload-pack.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho x >> '"+count+"'\nexec git-upload-pack \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "config", "remote.origin.uploadpack", script)

	err := runGitPullRebase(context.Background())
	if err == nil {
		t.Fatal("remote で消えた branch の pull が成功と出た")
	}
	if got := strings.TrimSpace(gitIn(t, work, "log", "-1", "--format=%s", "origin/master")); got != "theirs m" {
		t.Errorf("origin/master = %q (ほかの branch が更新されていない)", got)
	}
	fetches, _ := os.ReadFile(count)
	if got := strings.Count(string(fetches), "x"); got != pullAttempts {
		t.Errorf("fetch の回数 = %d (上限 %d)", got, pullAttempts)
	}
}

// remote が force-push で捨てた commit を、rebase.forkPoint=false の repo でも手元に残さない。
func TestPullRebaseDropsCommitsRemovedByForcePush(t *testing.T) {
	work := pullSandbox(t)
	writeFileIn(t, work, "mine", "mine\n")
	gitIn(t, work, "add", "mine")
	gitIn(t, work, "commit", "-q", "-m", "mine")
	other := filepath.Join(filepath.Dir(work), "other")
	gitIn(t, filepath.Dir(work), "clone", "-q", filepath.Join(filepath.Dir(work), "origin.git"), other)
	gitIn(t, other, "push", "-q", "-f", "origin", "HEAD~1:master")
	gitIn(t, work, "config", "rebase.forkPoint", "false")

	if err := runGitPullRebase(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(gitIn(t, work, "log", "--format=%s")); strings.Join(got, " ") != "mine b a" {
		t.Errorf("log = %v (remote が捨てた c が残っている)", got)
	}
}

// branch の remote が URL (gh pr checkout で取った fork の PR) だと remote-tracking の ref が無い。それでも pull できる。
func TestPullRebaseWorksWhenRemoteIsURL(t *testing.T) {
	work := pullSandbox(t)
	gitIn(t, work, "config", "branch.master.remote", filepath.Join(filepath.Dir(work), "origin.git"))
	pushFromOther(t, work, "master", "m")

	if err := runGitPullRebase(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := headSubject(t, work); got != "theirs m" {
		t.Errorf("HEAD = %q", got)
	}
}

// submodule.recurse=true の repo では、pull が submodule の作業ツリーも更新する。
func TestPullRebaseUpdatesSubmodulesWhenRecurse(t *testing.T) {
	work := pullSandbox(t)
	base := filepath.Dir(work)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	origin, sub := filepath.Join(base, "origin.git"), filepath.Join(base, "sub.git")
	gitIn(t, base, "clone", "-q", "--bare", origin, sub)
	gitIn(t, work, "submodule", "--quiet", "add", sub, "sub")
	gitIn(t, work, "commit", "-q", "-m", "add sub")
	gitIn(t, work, "push", "-q", "origin", "master")
	other := filepath.Join(base, "other")
	gitIn(t, base, "clone", "-q", "--recurse-submodules", origin, other)
	for _, dir := range []string{filepath.Join(other, "sub"), other} {
		gitIn(t, dir, "config", "user.email", "t@example.com")
		gitIn(t, dir, "config", "user.name", "t")
	}
	writeFileIn(t, filepath.Join(other, "sub"), "n", "new\n")
	gitIn(t, filepath.Join(other, "sub"), "add", "n")
	gitIn(t, filepath.Join(other, "sub"), "commit", "-q", "-m", "n")
	gitIn(t, filepath.Join(other, "sub"), "push", "-q", "origin", "HEAD:master")
	gitIn(t, other, "commit", "-q", "-am", "bump sub")
	gitIn(t, other, "push", "-q", "origin", "master")
	gitIn(t, work, "config", "submodule.recurse", "true")

	if err := runGitPullRebase(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, "sub", "n")); err != nil {
		t.Errorf("submodule の作業ツリーが更新されていない: %v", err)
	}
}

// push が remote に先を越されて拒否されたとき、理由の行 (! [rejected]) を選び、u で pull する次の手を添える。
// git の出力の 1 行目 (To <remote>) は理由にならない。
func TestPushRejectedNamesTheReasonAndTheNextStep(t *testing.T) {
	work := pullSandbox(t)
	other := filepath.Join(filepath.Dir(work), "other")
	gitIn(t, filepath.Dir(work), "clone", "-q", filepath.Join(filepath.Dir(work), "origin.git"), other)
	gitIn(t, other, "config", "user.email", "t@example.com")
	gitIn(t, other, "config", "user.name", "t")
	writeFileIn(t, other, "d", "theirs\n")
	gitIn(t, other, "add", "d")
	gitIn(t, other, "commit", "-q", "-m", "theirs")
	gitIn(t, other, "push", "-q", "origin", "master")

	writeFileIn(t, work, "e", "ours\n")
	gitIn(t, work, "add", "e")
	gitIn(t, work, "commit", "-q", "-m", "ours")
	err := runGitPush(context.Background())
	if err == nil {
		t.Fatal("先を越された push が通った (前提が崩れている)")
	}
	if !strings.Contains(err.Error(), "[rejected]") || strings.HasPrefix(err.Error(), "To ") || !strings.Contains(err.Error(), "u で pull") {
		t.Errorf("拒否の理由と次の手を出していない: %q", err.Error())
	}
	var ge *gitOutputError
	if !errors.As(err, &ge) || !strings.Contains(ge.Output, "To ") {
		t.Errorf("git の出力の全文を持っていない: %#v", err)
	}
}

// rebase の abort が失敗したときは、その理由も理由の文と全文に入れる (無いと「手動で abort して」も同じ理由で失敗する)。
func TestAbortRebaseFailureKeepsTheAbortReason(t *testing.T) {
	_ = pullSandbox(t) // rebase の途中ではない使い捨ての clone (abort は失敗する)
	err := abortRebase([]byte("CONFLICT (content): Merge conflict in a\n"))
	if err == nil || !strings.Contains(err.Error(), "失敗しました (") || !strings.Contains(err.Error(), "CONFLICT") {
		t.Fatalf("abort の失敗の理由が入っていない: %v", err)
	}
	var ge *gitOutputError
	if !errors.As(err, &ge) || !strings.Contains(ge.Output, "--- git rebase --abort ---") {
		t.Errorf("全文に abort の失敗が入っていない: %#v", err)
	}
}
