package gitexec

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// 時間切れで殺された git は stderr が空で ExitError (signal) になるので、ctx を見て時間切れだと言う。
func TestTimeoutReasonNamesTheTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sleep", "5") // subproc: no-waitdelay — RunGitCmd が張る。ctx の時間切れで殺される
	_, err := RunGitCmd(cmd)
	err = timeoutReason(ctx, gitOpTimeout, err, []string{"status"})
	if err == nil || !strings.Contains(err.Error(), "git status が") || !strings.Contains(err.Error(), "以内に終わりませんでした") {
		t.Fatalf("時間切れを言っていない: %v", err)
	}
	// 時間切れでない失敗には付けない
	if got := timeoutReason(context.Background(), gitOpTimeout, &GitExitError{Stderr: "boom", Code: 1}, []string{"status"}); got.Error() != "boom" {
		t.Errorf("時間切れでない失敗の理由を変えた: %q", got.Error())
	}
}

// stage の時間切れで index.lock を残さない (残ると、以後その repo の git が全部失敗する)。
func TestStageTimeoutLeavesNoIndexLock(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, args := range [][]string{
		{"init", "-q"},
		// add を index.lock を持ったまま止める clean filter。lock を見つけたら印を置く
		{"config", "filter.slow.clean", "exec 2>/dev/null; test -e .git/index.lock && touch .git/locked; exec sleep 30"},
	} {
		if _, err := RunGitTimeout(args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(".gitattributes", []byte("*.txt filter=slow\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("a.txt", []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := runGitIndexWrite(3*time.Second, "add", "--", "a.txt")
	var ge *GitExitError
	if !errors.As(err, &ge) || !ge.TimedOut {
		t.Fatalf("時間切れにならなかった: %v", err)
	}
	if _, err := os.Stat(".git/locked"); err != nil {
		t.Fatal("add が index.lock を取る前に止まった (このテストでは何も確かめられない)")
	}
	if _, err := os.Stat(".git/index.lock"); !os.IsNotExist(err) {
		t.Errorf("index.lock が残った (stat err=%v)", err)
	}
}
