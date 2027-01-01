package issues

import (
	"glogx/internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// mkIssueDir はテスト用に dir/名前 のファイルを作る。
func mkFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		writeFileContent(t, filepath.Join(dir, n), "# x\n")
	}
}

func TestFindDirsFindsRootAndOneLevelDeep(t *testing.T) {
	root := t.TempDir()
	mkFiles(t, filepath.Join(root, "issues"), "001-feat-a.md")
	mkFiles(t, filepath.Join(root, "macOS", "issues"), "002-bug-b.md")
	got := FindDirs(root)
	want := []string{filepath.Join(root, "issues"), filepath.Join(root, "macOS", "issues")}
	if len(got) != len(want) {
		t.Fatalf("見つかった数が違う: %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d 番目: want %q got %q", i, want[i], got[i])
		}
	}
}

func TestFindDirsIgnoresDirWithoutMarkdown(t *testing.T) {
	// 名前が issues でも issue 管理でないディレクトリが実在する
	// (ubiregi-server/script/issues/19951 は権限 fixture の .yml 置き場)
	root := t.TempDir()
	mkFiles(t, filepath.Join(root, "script", "issues", "19951"), "permissions.yml")
	if got := FindDirs(root); len(got) != 0 {
		t.Fatalf(".md の無い issues ディレクトリを拾ってしまった: %q", got)
	}
}

func TestFindDirsFindsDirWhereAllIssuesAreDone(t *testing.T) {
	// 全 issue が done/ に片付いていても issue ディレクトリとして拾う
	root := t.TempDir()
	mkFiles(t, filepath.Join(root, "issues", "done"), "001-feat-a.md")
	if got := FindDirs(root); len(got) != 1 {
		t.Fatalf("done/ だけの issues を拾えていない: %q", got)
	}
}

// issue ディレクトリ直下に md が無く、epic/<name>/ だけに issue がある repo も viewer の
// 探索対象にする。FindDirs だけでなく Scan まで通すことで、探索と 2 段走査の片方だけを
// 実装した退行を見逃さない。
func TestFindDirsFindsEpicOnlyRepoAndScanReadsIt(t *testing.T) {
	root := t.TempDir()
	groupDir := filepath.Join(root, "issues", EpicDirName, "cloud")
	mkFiles(t, groupDir, "710-feat-drive.md")

	dirs := FindDirs(root)
	if len(dirs) != 1 || dirs[0] != filepath.Join(root, "issues") {
		t.Fatalf("epic だけの issues を見つけられていない: %q", dirs)
	}
	found, _ := Scan(dirs)
	if len(found) != 1 || found[0].Rel != filepath.Join(EpicDirName, "cloud", "710-feat-drive.md") {
		t.Fatalf("FindDirs -> Scan で epic issue を拾えていない: %+v", found)
	}
}

func TestFindDirsAcceptsSkipDirNameAsEpicGroup(t *testing.T) {
	root := t.TempDir()
	mkFiles(t, filepath.Join(root, "issues", EpicDirName, "build"), "710-feat-build.md")

	got := FindDirs(root)
	if len(got) != 1 || got[0] != filepath.Join(root, "issues") {
		t.Fatalf("skipDirs と同名の Epic group を探索で除外した: %q", got)
	}
}

func TestFindDirsSkipsGeneratedDirs(t *testing.T) {
	root := t.TempDir()
	mkFiles(t, filepath.Join(root, "node_modules", "issues"), "001-feat-a.md")
	mkFiles(t, filepath.Join(root, ".git", "issues"), "002-feat-b.md")
	mkFiles(t, filepath.Join(root, "tmp", "issues"), "003-feat-c.md")
	if got := FindDirs(root); len(got) != 0 {
		t.Fatalf("生成物・VCS 配下を拾ってしまった: %q", got)
	}
}

func TestFindDirsAcceptsSingularName(t *testing.T) {
	root := t.TempDir()
	mkFiles(t, filepath.Join(root, "issue"), "001-feat-a.md")
	if got := FindDirs(root); len(got) != 1 {
		t.Fatalf("issue (単数形) を拾えていない: %q", got)
	}
}

func TestRepoRootFallsBackToCwdOutsideGit(t *testing.T) {
	dir := t.TempDir()
	// t.TempDir は /var → /private/var の symlink 下に作られるため実体パスで比較する
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := RepoRoot(dir); got != dir && got != real {
		t.Fatalf("git 管理外で cwd を返していない: want %q got %q", dir, got)
	}
}

func TestRepoRootResolvesToplevelFromSubdir(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		testenv.SkipEnv(t, "git が無い")
	}
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		testenv.SkipEnv(t, "git init 失敗: %v %s", err, out)
	}
	sub := filepath.Join(root, "src", "deep")
	mkFiles(t, sub, "dummy.txt")
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := RepoRoot(sub); got != root && got != real {
		t.Fatalf("サブディレクトリから toplevel を解決できていない: want %q got %q", root, got)
	}
}

// 一度解決した cwd は、.git の在りかが変わらない間だけ git を起こさずに答える。
func TestRepoRootAsksGitAgainOnlyWhenGitDirMoved(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir()) // git の答えは symlink を解いたパス
	if err != nil {
		t.Fatal(err)
	}
	testenv.GitInRepo(t, root, "init", "-q")
	nested := filepath.Join(root, "src")
	sub := filepath.Join(nested, "deep")
	mkFiles(t, sub, "dummy.txt")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(sub, link); err != nil {
		t.Fatal(err)
	}
	for _, cwd := range []string{sub, link} {
		if got := RepoRoot(cwd); got != root {
			t.Fatalf("前提: RepoRoot(%q) = %q, want %q", cwd, got, root)
		}
	}
	t.Run("変わっていなければ git を起こさない", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir()) // git を起こせば失敗して cwd が返る
		for _, cwd := range []string{sub, link} {
			if got := RepoRoot(cwd); got != root {
				t.Errorf("RepoRoot(%q) = %q, want %q", cwd, got, root)
			}
		}
		if got, ok := ResolveRepoRoot(sub); ok {
			t.Errorf("ResolveRepoRoot が git に聞かず、覚えた %q を返した", got)
		}
	})
	t.Run("間に repo ができたら、そちらを返す", func(t *testing.T) {
		testenv.GitInRepo(t, nested, "init", "-q")
		if got := RepoRoot(sub); got != nested {
			t.Errorf("RepoRoot = %q, want %q", got, nested)
		}
	})
	t.Run("repo が消えたら cwd に戻す", func(t *testing.T) {
		for _, dir := range []string{nested, root} {
			if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
				t.Fatal(err)
			}
		}
		if got := RepoRoot(sub); got != sub {
			t.Errorf("RepoRoot = %q, want %q", got, sub)
		}
	})
}

// cwd が消えていると、呼び出し元は "." を渡す (app.CurrentDir)。上へ辿れないので、そこで終わる。
func TestNearestCheckoutEndsAtRelativePath(t *testing.T) {
	t.Chdir(t.TempDir())
	if got := NearestCheckout("."); got != "" {
		t.Errorf("NearestCheckout = %q, want 無し", got)
	}
}

// repo root の名前の末尾が空白でも、そのまま返す (空白を削ると在りもしないパスを root として返し、status viewer の指紋が
// 別のパスを stat し続ける)。
func TestResolveRepoRootKeepsTrailingSpace(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo ")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.GitInRepo(t, root, "init", "-q")
	got, ok := ResolveRepoRoot(root)
	want, err := filepath.EvalSymlinks(root) // macOS の TempDir は /var → /private/var の symlink 越し
	if err != nil {
		t.Fatal(err)
	}
	if !ok || got != want {
		t.Errorf("ResolveRepoRoot = %q (ok=%v), want %q", got, ok, want)
	}
}
