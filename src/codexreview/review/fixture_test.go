package review

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"safefs/sandbox"
	"slices"
	"strings"
	"subproc"
	"sync"
	"testing"
	"time"

	"github.com/jiikko/dotfiles/src/testwait"
)

// box は、テストが登録した一時 dir の外を消そうとしたら、実行の前に拒否する。
var box sandbox.Sandbox

// scratch は、テストどうしで共有するもの (ビルドした runtimeout・所要の記録) の置き場。TestMain が作って消す。
var scratch string

func TestMain(m *testing.M) {
	os.Exit(func() int {
		if err := subproc.UnsetGitLocationEnv(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		var err error
		if scratch, err = os.MkdirTemp("", "codexreview-test."); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer func() { _ = os.RemoveAll(scratch) }()
		for k, v := range map[string]string{
			"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1", "XDG_STATE_HOME": filepath.Join(scratch, "state"),
			"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com",
		} {
			if err := os.Setenv(k, v); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		rc := m.Run()
		if v := box.Violations(); len(v) > 0 {
			fmt.Fprintf(os.Stderr, "登録していない場所を消そうとした: %v\n", v)
			return 1
		}
		return rc
	}())
}

// fakeCodex は、プロンプトの 1 行目の周の名前ごとに、台本の dir ($FAKE/<周の名前>/) のとおりに振る舞う:
// run.sh を読み込み、out を -o へ写し、log を標準出力へ出し、rc で終わる。呼ばれ方は call に、起動と終了の順は $FAKE/events に残す。
// run.sh は、名前が $1 で始まる周が $2 本終わるまで待つ ended を使える (20 秒待っても終わらなければ、待っている周が落ちる)。
const fakeCodex = `#!/bin/bash
FAKE='%s'
ended() {
  for _ in {1..400}; do
    [ "$(grep -c "^end $1" "$FAKE/events")" != "$2" ] || return 0
    sleep 0.05
  done
  echo 9 > "$s/rc"
}
prompt="${!#}"
printf '%%s\n' "$@" > "$FAKE/args.$$"
out='' dir=''
while [ $# -gt 1 ]; do
  case "$1" in -o) out=$2; shift 2 ;; -C) dir=$2; shift 2 ;; *) shift ;; esac
done
case "$prompt" in
'コマンド'*) name=ping ;;
'この周の名前: '*) name=${prompt%%%%$'\n'*}; name=${name#'この周の名前: '} ;;
*) name=light ;;
esac
s="$FAKE/$name"
mkdir -p "$s"
mv "$FAKE/args.$$" "$s/args"
printf '%%s' "$prompt" > "$s/prompt"
{ echo "cwd=$(/bin/pwd -P)"; echo "dir=$dir"; echo "TMPDIR=$TMPDIR"; echo "GOCACHE=$GOCACHE"; } > "$s/call"
echo "start $name" >> "$FAKE/events"
if [ -f "$s/run.sh" ]; then . "$s/run.sh"; elif [ "$name" = ping ]; then f=${prompt#*cat }; cat "${f%%%%\` + "`" + `*}"; fi
if [ -f "$s/out" ]; then cp "$s/out" "$out"; fi
if [ -f "$s/log" ]; then cat "$s/log"; fi
echo "end $name" >> "$FAKE/events"
rc=0; [ ! -f "$s/rc" ] || rc=$(cat "$s/rc")
[ "$rc" != 0 ] || printf 'tokens used\n12,345\n'
exit "$rc"
`

type fixture struct {
	t    *testing.T
	env  Env
	repo string
	fake string
	out  bytes.Buffer
	err  bytes.Buffer
}

var buildRuntimeout = sync.OnceValues(func() (string, error) {
	bin := filepath.Join(scratch, "runtimeout")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = "../../runtimeout"
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("runtimeout をビルドできない: %w: %s", err, out)
	}
	return bin, nil
})

// newFixture は、変更前の a.go・b.go・a_test.go・README.md を commit した repo と、偽の codex を用意する。
func newFixture(t *testing.T) *fixture {
	t.Helper()
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	box.Allow(t, tmp)
	f := &fixture{t: t, repo: filepath.Join(tmp, "repo"), fake: filepath.Join(tmp, "fake")}
	root := filepath.Join(tmp, "root")
	for _, d := range []string{f.repo, f.fake, root + "/bin/lib", tmp + "/private", tmp + "/lab"} {
		must(t, os.MkdirAll(d, 0o755))
	}
	runtimeout, err := buildRuntimeout()
	must(t, err)
	must(t, os.Symlink(runtimeout, root+"/bin/runtimeout"))
	for link, target := range map[string]string{
		"codex-usage-limit": "../../../bin/codex-usage-limit",
		"main-checkout":     "../../../bin/main-checkout",
	} {
		abs, err := filepath.Abs(target)
		must(t, err)
		must(t, os.Symlink(abs, filepath.Join(root, "bin", link)))
	}
	f.tool(root+"/bin/ratelimit", "exit 0")
	f.tool(root+"/bin/skill-tmpdir", fmt.Sprintf(`mkdir -p '%s/out' && echo '%s/out'`, tmp, tmp))
	f.tool(root+"/bin/codex", "")
	must(t, os.WriteFile(root+"/bin/codex", fmt.Appendf(nil, fakeCodex, f.fake), 0o755))
	f.env = Env{
		Root: root, Codex: root + "/bin/codex", Templates: "../../../_claude/skills/codex-review/templates",
		Stdout: &f.out, Stderr: &f.err, PrivateTmp: tmp + "/private", LabTmp: tmp + "/lab", Guard: box.Guard, now: time.Now,
		progress: log.New(&f.err, "", 0),
	}

	f.git("init", "-q", "-b", "main")
	f.write("a.go", "package x\n\nfunc A() int { return 1 }\n")
	f.write("b.go", "package x\n\nfunc B() int { return 1 }\n")
	f.write("a_test.go", "package x\n")
	f.write("README.md", "x\n")
	f.write(".gitignore", "ignored/\n")
	f.git("add", "-A")
	f.git("commit", "-q", "-m", "最初")
	return f
}

// dupscan:allow intentional 3 行のテストの補助。codexevents・zundamon-kaisetsu の must に寄せると、別の module への依存だけが増える
func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) tool(path, body string) {
	f.t.Helper()
	must(f.t, os.WriteFile(path, []byte("#!/bin/bash\n"+body+"\n"), 0o755))
}

func (f *fixture) git(args ...string) string {
	f.t.Helper()
	return f.gitIn(f.repo, args...)
}

func (f *fixture) gitIn(dir string, args ...string) string {
	f.t.Helper()
	out, err := git(testwait.ChildContext(f.t), dir, args...)
	must(f.t, err)
	return out
}

func (f *fixture) write(name, body string) {
	f.t.Helper()
	p := filepath.Join(f.repo, name)
	must(f.t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(f.t, os.WriteFile(p, []byte(body), 0o644))
}

// change は a.go と b.go を未コミットのまま変える。
func (f *fixture) change() {
	f.t.Helper()
	f.write("a.go", "package x\n\nfunc A() int { return 2 }\n")
	f.write("b.go", "package x\n\nfunc B() int { return 2 }\n")
}

// script は周の台本の 1 ファイルを書く。
func (f *fixture) script(round, file, body string) {
	f.t.Helper()
	must(f.t, os.MkdirAll(filepath.Join(f.fake, round), 0o755))
	must(f.t, os.WriteFile(filepath.Join(f.fake, round, file), []byte(body), 0o755))
}

// says は周の本文を決める。
func (f *fixture) says(round, body string) { f.t.Helper(); f.script(round, "out", body) }

// called は、偽の codex が残した周の記録。呼ばれていなければ空。
func (f *fixture) called(round, file string) string {
	b, err := os.ReadFile(filepath.Join(f.fake, round, file))
	if err != nil {
		return ""
	}
	return string(b)
}

// started は起こした周を、起こした順に返す (疎通確認は除く)。
func (f *fixture) started() []string {
	var out []string
	for _, e := range f.events() {
		if name, ok := strings.CutPrefix(e, "start "); ok && name != "ping" {
			out = append(out, name)
		}
	}
	return out
}

func (f *fixture) events() []string {
	b, err := os.ReadFile(filepath.Join(f.fake, "events"))
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// ran は、起こした周の集まりが want と同じかを見る (並べて走るので、順は見ない)。
func (f *fixture) ran(want ...string) {
	f.t.Helper()
	got := slices.Sorted(slices.Values(f.started()))
	slices.Sort(want)
	if !slices.Equal(got, want) {
		f.t.Errorf("起こした周 = %v、期待 = %v\n%s", got, want, f.err.String())
	}
}

// review は repo を対象に run を打ち、終了コードと、標準出力に在るはずの文を確かめる。
func (f *fixture) review(rc int, args []string, want ...string) {
	f.t.Helper()
	f.ends(rc, append([]string{"-C", f.repo}, args...), want...)
}

// resume は最後の run の続きを打つ。events は消し、続きで起こした周だけを残す。
func (f *fixture) resume(rc int, want ...string) {
	f.t.Helper()
	must(f.t, os.Remove(filepath.Join(f.fake, "events")))
	f.ends(rc, []string{"--resume", f.runDir()}, want...)
}

func (f *fixture) ends(rc int, args []string, want ...string) {
	f.t.Helper()
	f.out.Reset()
	f.err.Reset()
	if got := Run(testwait.ChildContext(f.t), f.env, args); got != rc {
		f.t.Fatalf("rc = %d、期待 = %d\n--- stderr\n%s--- stdout\n%s", got, rc, f.err.String(), f.out.String())
	}
	f.printed(want...)
}

func (f *fixture) printed(want ...string) {
	f.t.Helper()
	for _, w := range want {
		if !strings.Contains(f.out.String(), w) {
			f.t.Errorf("標準出力に %q が無い\n%s", w, f.out.String())
		}
	}
}

// runDir は最後に作られた run の置き場。
func (f *fixture) runDir() string {
	f.t.Helper()
	dirs, err := filepath.Glob(filepath.Join(filepath.Dir(f.repo), "out", "run.*"))
	must(f.t, err)
	if len(dirs) == 0 {
		f.t.Fatal("run の置き場が無い")
	}
	return dirs[len(dirs)-1]
}

func (f *fixture) roundFile(round, file string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.runDir(), "rounds", round, file))
	must(f.t, err)
	return string(b)
}

// body は周の本文を、決まった 4 つの節の形で組む。
func body(items, verdicts, seen []string) string {
	section := func(name string, lines []string) string {
		if len(lines) == 0 {
			lines = []string{"なし"}
		}
		return "### " + name + "\n" + strings.Join(lines, "\n") + "\n"
	}
	return section("新しい項目", items) + section("判定", verdicts) + section("見た範囲", seen) + section("壊せなかった箇所", nil)
}

var seenAll = []string{"- a.go: 指摘 1 件", "- b.go: 候補なし"}

func item(id, loc string) string {
	return "- [" + id + "] " + loc + " / 見出し " + id + " / P2 / 指摘 / 発火条件 " + id
}

func proven(id string) string { return "- [" + id + "] 確定 (実験) / go test で落ちた" }

// quietMutation は、変異の周が 1 つ試して、落ちた本文。
func quietMutation() string {
	return "### 当てた変異\n- A (a.go:3) / 緑 / 条件の反転 / TestA\n" + body(nil, nil, nil)
}

// standard は、検出 2 本が a.go と b.go に 1 件ずつ挙げ、裏取りの 2 本がそれを実験で確かめる台本。
func (f *fixture) standard() {
	f.t.Helper()
	f.change()
	f.says("s1", body([]string{item("s1-1", "a.go:3")}, nil, seenAll))
	f.says("s2", body([]string{item("s2-1", "b.go:3")}, nil, seenAll))
	f.says("m1", quietMutation())
	f.says("e1a", body(nil, []string{proven("s1-1")}, nil))
	f.says("e1b", body(nil, []string{proven("s2-1")}, nil))
}

func (f *fixture) usageLimit(round string) {
	f.t.Helper()
	f.script(round, "rc", "1")
	f.script(round, "log", "ERROR: You've hit your usage limit. try again at Oct 10th\n")
}
