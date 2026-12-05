package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jiikko/dotfiles/src/testwait"
)

// heldAt は held と同じ子を dir で起こす (dir ごとに checkout が別になる。git の外なので cwd の実パスが checkout)
func (f *fixture) heldAt(dir, name, gate string, extraEnv []string, args ...string) *exec.Cmd {
	f.t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	script := "echo start " + name + " >> " + f.log + "; read _ < " + gate + "; echo end " + name + " >> " + f.log
	argv := append(append([]string{}, args...), "--", "/bin/sh", "-c", script)
	cmd := exec.Command(bin, argv...)
	cmd.Dir = dir
	cmd.Env = f.env(append([]string{"PWD=" + dir}, extraEnv...)...)
	f.track(cmd)
	if err := cmd.Start(); err != nil {
		f.t.Fatal(err)
	}
	return cmd
}

func (f *fixture) sub(name string) string { return filepath.Join(f.dir, name) }

// neverStarts は窓の間 name が始まらないことを見る (起きないことの確認なので条件で待てない。窓は見直しの刻みの 5 回分)
func (f *fixture) neverStarts(name, why string) {
	f.t.Helper()
	time.Sleep(negWindow(testTick, 5)) // sleep-ok: negative: 起きないことを見る窓
	if f.hasLog("start " + name) {
		f.t.Fatalf("%s: %q", why, f.logText())
	}
}

func shortTicks() []string {
	return []string{tickEnv("SERIAL_RUN_TEST_RECHECK", testTick), tickEnv("SERIAL_RUN_TEST_FALLBACK", testTick)}
}

func wantRC0(t *testing.T, cmds ...*exec.Cmd) {
	t.Helper()
	for _, c := range cmds {
		if rc := exitCode(t, c); rc != 0 {
			t.Fatalf("rc=%d", rc)
		}
	}
}

func TestClassifyKind(t *testing.T) {
	for _, c := range []struct {
		argv []string
		want runKind
	}{
		{[]string{"swift", "build"}, kindBuild},
		{[]string{"/usr/bin/swift", "build", "--build-tests", "-c", "release"}, kindBuild},
		{[]string{"env", "FOO=1", "swift", "build"}, kindBuild},
		{[]string{"swift", "test"}, kindTest},
		{[]string{"swift"}, kindTest},
		{[]string{"xcodebuild", "-scheme", "App", "build"}, kindBuild},
		{[]string{"xcodebuild", "-scheme", "App", "build-for-testing"}, kindBuild},
		{[]string{"xcodebuild", "-scheme", "App"}, kindBuild},
		{[]string{"xcodebuild", "-scheme", "App", "test"}, kindTest},
		{[]string{"xcodebuild", "build", "test"}, kindTest},
		{[]string{"xcodebuild", "test-without-building", "-scheme", "App"}, kindTest},
		{[]string{"xcodebuild", "-xctestrun", "a.xctestrun", "-destination", "x"}, kindTest},
		{[]string{"env", "-S", "sh -c 'go test ./...'", "swift", "build"}, kindTest},
		{[]string{"swift", "build", "--scratch-path", "/shared"}, kindTest},
		{[]string{"xcodebuild", "-scheme", "App", "build", "-derivedDataPath", "/shared"}, kindTest},
		{[]string{"xcodebuild", "-exportArchive", "-archivePath", "a", "-exportPath", "b"}, kindTest},
		{[]string{"xcodebuild", "-scheme", "App", "clean", "build"}, kindTest},
		{[]string{"xcodebuild", "-scheme", "App", "archive"}, kindTest},
		{[]string{"xcodebuild", "-resolvePackageDependencies"}, kindTest},
		{[]string{"xcodebuild", "-showBuildSettings"}, kindTest},
		{[]string{"xcodebuild", "-scheme", "App", "build", "SYMROOT=/shared"}, kindTest},
		{[]string{"xcodebuild", "-scheme", "App", "build", "CONFIGURATION_BUILD_DIR[sdk=iphonesimulator*]=/shared"}, kindTest},
		{[]string{"xcodebuild", "-downloadPlatform", "iOS"}, kindTest},
		{[]string{"xcodebuild", "-scheme", "App", "build", "ONLY_ACTIVE_ARCH=YES"}, kindBuild},
		{[]string{"xcodebuild", "-scheme", "test", "build"}, kindBuild},
		{[]string{"xcodebuild", "-scheme", "clean", "-configuration", "archive"}, kindBuild},
		{[]string{"xcodebuild", "-scheme", "App", "-xcconfig", "common.xcconfig", "build"}, kindTest},
		{[]string{"xcodebuild", "-scheme", "App", "build", "BUILT_PRODUCTS_DIR=/shared"}, kindTest},
		{[]string{"env", "-C", "/x", "swift", "build"}, kindTest},
		{[]string{"env", "--chdir=/x", "swift", "build"}, kindTest},
		{[]string{"make", "test"}, kindTest},
		{[]string{"go", "test", "./..."}, kindTest},
		{[]string{"mutate-verify", "--apply", "x"}, kindTest},
		{[]string{"/bin/sh", "-c", "swift build"}, kindTest},
	} {
		if got := classifyKind(c.argv); got != c.want {
			t.Errorf("classifyKind(%q) = %s, want %s", c.argv, got, c.want)
		}
	}
}

// 別の checkout のビルドどうしは同時に走る
func TestBuildsInOtherCheckoutsRunTogether(t *testing.T) {
	f := newFixture(t)
	ga, gb := f.gate("a"), f.gate("b")
	a := f.heldAt(f.sub("wa"), "A", ga, nil, "--kind", "build")
	f.waitStarted("A")
	b := f.heldAt(f.sub("wb"), "B", gb, nil, "--kind", "build")
	f.waitStarted("B") // A が走っている間に始まる
	f.release(ga)
	f.release(gb)
	wantRC0(t, a, b)
}

// 同じ checkout のビルドは 1 本ずつ (同じ checkout の xcodebuild と swift build が重なると package graph の解決が止まる)
func TestBuildsInSameCheckoutRunOneAtATime(t *testing.T) {
	f := newFixture(t)
	ga, gb := f.gate("a"), f.gate("b")
	a := f.heldAt(f.sub("wa"), "A", ga, nil, "--kind", "build")
	f.waitStarted("A")
	b := f.heldAt(f.sub("wa"), "B", gb, shortTicks(), "--kind", "build")
	f.waitTickets(2)
	f.neverStarts("B", "同じ checkout のビルドが重なった")
	f.release(ga)
	f.waitStarted("B")
	f.release(gb)
	wantRC0(t, a, b)
}

// テストは走っているビルドを待ち、テストの後ろのビルドはテストを追い越さない (テストの間はビルドも走らない)
func TestTestWaitsForBuildsAndBlocksLaterBuilds(t *testing.T) {
	f := newFixture(t)
	ga, gt, gb := f.gate("a"), f.gate("t"), f.gate("b")
	// 上限なしで回す: 上限 2 だと、待っているテストの札を前のビルドと数え違える退行が、上限で止まって隠れる
	env := append(shortTicks(), maxBuildsEnv+"=0")
	a := f.heldAt(f.sub("wa"), "A", ga, env, "--kind", "build")
	f.waitStarted("A")
	tc := f.heldAt(f.sub("wt"), "T", gt, env, "--kind", "test")
	f.waitTickets(2)
	b := f.heldAt(f.sub("wb"), "B", gb, env, "--kind", "build")
	f.waitTickets(3)
	f.neverStarts("T", "ビルドが走っている間にテストが始まった")
	f.neverStarts("B", "待っているテストを後ろのビルドが追い越した")
	f.release(ga)
	f.waitStarted("T")
	f.neverStarts("B", "テストが走っている間にビルドが始まった")
	f.release(gt)
	f.waitStarted("B")
	f.release(gb)
	wantRC0(t, a, tc, b)
	if got := strings.Join(strings.Fields(f.logText()), " "); got != "start A end A start T end T start B end B" {
		t.Fatalf("区間が重なったか順番が違う: %s", got)
	}
}

// 同時に走るビルドは上限まで。上限で待つビルドは、前のどのビルドが先に終わっても走り出す (最後の札だけを見ない)
func TestBuildCapAndWakeOnAnyBuild(t *testing.T) {
	f := newFixture(t)
	ga, gb, gc := f.gate("a"), f.gate("b"), f.gate("c")
	env := []string{maxBuildsEnv + "=2"}
	a := f.heldAt(f.sub("wa"), "A", ga, env, "--kind", "build")
	f.waitStarted("A")
	b := f.heldAt(f.sub("wb"), "B", gb, env, "--kind", "build")
	f.waitStarted("B")
	// 保険の見直しは長いまま (既定の 2 分) にする: 先に終わる A の札の flock で起きることを見る
	c := f.heldAt(f.sub("wc"), "C", gc, env, "--kind", "build")
	f.waitTickets(3)
	f.neverStarts("C", "上限 2 本のときに 3 本目のビルドが始まった")
	f.release(ga)
	testwait.Until(t, "A が終わって C が始まる (B はまだ走っている)", func() bool { return f.hasLog("start C") }, testwait.Within(20*time.Second))
	f.release(gb)
	f.release(gc)
	wantRC0(t, a, b, c)
}

// 種類の無い札 (古いバージョンの serial-run が出した札) はテストとして扱い、ビルドもその後ろで待つ (バージョンが混ざる間に排他を破らない)
func TestBuildWaitsForTicketWithoutKind(t *testing.T) {
	f := newFixture(t)
	q, err := openQueue(filepath.Join(f.state, defaultLock))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tk, err := q.enqueue(ticketInfo{Pid: startSleeper(t), Start: now, RunStart: now, Cwd: "/x", Cmd: "make test", V: 4}, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	gb := f.gate("b")
	b := f.heldAt(f.sub("wb"), "B", gb, shortTicks(), "--kind", "build")
	f.waitTickets(2)
	f.neverStarts("B", "種類の無い札が走っている間にビルドが始まった")
	tk.release(nil)
	f.waitStarted("B")
	f.release(gb)
	wantRC0(t, b)
}

// 札の順番の判定と別に、run.lock の flock がテストとビルドを分ける (札を出さずに run.lock を LOCK_EX で持つ古いバージョンの持ち主とも重ならない)
func TestBuildWaitsForExclusiveRunLock(t *testing.T) {
	f := newFixture(t)
	q, err := openQueue(filepath.Join(f.state, defaultLock))
	if err != nil {
		t.Fatal(err)
	}
	rf, err := os.OpenFile(q.runPath(), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(rf.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	gb := f.gate("b")
	b := f.heldAt(f.sub("wb"), "B", gb, nil, "--kind", "build")
	f.waitTickets(1)
	f.neverStarts("B", "run.lock を LOCK_EX で持たれている間にビルドが始まった")
	_ = rf.Close()
	f.waitStarted("B")
	f.release(gb)
	wantRC0(t, b)
}

// テストは、ビルドが run.lock を LOCK_SH で持っている間は走らない (札の順番の判定と別の歯止め)
func TestTestWaitsForSharedRunLock(t *testing.T) {
	f := newFixture(t)
	q, err := openQueue(filepath.Join(f.state, defaultLock))
	if err != nil {
		t.Fatal(err)
	}
	rf, err := os.OpenFile(q.runPath(), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(rf.Fd()), syscall.LOCK_SH); err != nil {
		t.Fatal(err)
	}
	gt := f.gate("t")
	tc := f.heldAt(f.sub("wt"), "T", gt, nil, "--kind", "test")
	f.waitTickets(1)
	f.neverStarts("T", "run.lock を LOCK_SH で持たれている間にテストが始まった")
	_ = rf.Close()
	f.waitStarted("T")
	f.release(gt)
	wantRC0(t, tc)
}

// 同じ checkout のビルドは、札の順番の判定と別に checkout の lock でも分かれる
func TestBuildWaitsForCheckoutLock(t *testing.T) {
	f := newFixture(t)
	q, err := openQueue(filepath.Join(f.state, defaultLock))
	if err != nil {
		t.Fatal(err)
	}
	dir := f.sub("wa")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c, ok := checkoutOf(dir, nil)
	if !ok {
		t.Fatal("checkout を決められない")
	}
	cf, err := os.OpenFile(q.checkoutLockPath(c), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	// LOCK_SH で持つ: ビルドが checkout の lock を共有で取る退行も止まることを見る (LOCK_EX で持つと、共有の要求も止まって退行が隠れる)
	if err := syscall.Flock(int(cf.Fd()), syscall.LOCK_SH); err != nil {
		t.Fatal(err)
	}
	gb := f.gate("b")
	b := f.heldAt(dir, "B", gb, nil, "--kind", "build")
	f.waitTickets(1)
	f.neverStarts("B", "checkout の lock を持たれている間に同じ checkout のビルドが始まった")
	_ = cf.Close()
	f.waitStarted("B")
	f.release(gb)
	wantRC0(t, b)
}

// nestedUnder は、2 本並んで走るビルド (A は wa、B は wb) のうち先頭でない B の中から inner を打ち、その rc を返す。
// 先頭でない B で打つのは、入れ子の判定が先頭の札だけを見る退行を見分けるため
func (f *fixture) nestedUnder(inner string) (rc int, done func()) {
	f.t.Helper()
	ga := f.gate("a")
	a := f.heldAt(f.sub("wa"), "A", ga, nil, "--kind", "build")
	f.waitStarted("A")
	dir := f.sub("wb")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	b := exec.Command(bin, "--kind", "build", "--", "/bin/sh", "-c", inner+"; echo rc=$? >> "+f.log)
	b.Dir = dir
	b.Env = f.env("PWD=" + dir)
	f.track(b)
	if err := b.Start(); err != nil {
		f.t.Fatal(err)
	}
	wantRC0(f.t, b)
	return f.innerRC(), func() { f.release(ga); wantRC0(f.t, a) }
}

func (f *fixture) innerRC() int {
	f.t.Helper()
	for _, l := range strings.Split(f.logText(), "\n") {
		if v, ok := strings.CutPrefix(l, "rc="); ok {
			n, err := strconv.Atoi(v)
			if err != nil {
				f.t.Fatalf("rc の行を読めない: %q", l)
			}
			return n
		}
	}
	f.t.Fatalf("入れ子の rc が無い: %q", f.logText())
	return -1
}

// 並んで走るビルドの中から打った同じ checkout のビルドは、入れ子として素通しする (SERIAL_RUN_HELD があってもなくても)。
// 素通しにならないと、外側の札の後ろに並んで待ちの上限 (3 秒) で 125 になる
func TestNestedBuildInSameCheckoutPassesThrough(t *testing.T) {
	for _, c := range []struct{ name, prefix string }{
		{"held あり", ""},
		{"held を落とす", "env -u SERIAL_RUN_HELD "}, // 自分の列の札の持ち主が祖先か (heldByAncestorProcess) だけで見分ける
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			rc, done := f.nestedUnder(c.prefix + bin + " --max-wait 3 --kind build -- /bin/sh -c 'echo inner >> " + f.log + "'")
			if rc != 0 || !f.hasLog("inner") {
				t.Fatalf("並んで走るビルドの中の同じ checkout のビルドが素通しにならない: rc=%d log=%q", rc, f.logText())
			}
			done()
		})
	}
}

// 並んで走るビルドの中から打ったテスト・別の checkout のビルドは、走らせずに 125 で断る
// (素通しにすると、並んで走る別のビルドと重なる。別の列 (-l) で打っても同じ)
func TestNestedTestUnderBuildIsRefused(t *testing.T) {
	for _, c := range []struct{ name, inner string }{
		{"テスト", "--max-wait 3 -- /bin/sh -c 'echo inner >> LOG'"},
		{"別の checkout のビルド", "--max-wait 3 --kind build -- /bin/sh -c 'echo inner >> LOG'"},
		{"別の列のテスト", "-l other --max-wait 3 -- /bin/sh -c 'echo inner >> LOG'"}, // 別の列の札の持ち主が祖先か (heldInOtherLock) で見分ける
		{"列を開けないテスト", "--max-wait 3 -- /bin/sh -c 'echo inner >> LOG'"},        // 置き場を使えず順番を待たずに走る経路 (heldByToken)
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			inner := "env -u SERIAL_RUN_HELD " + bin + " " + strings.ReplaceAll(c.inner, "LOG", f.log)
			if c.name == "列を開けないテスト" {
				blocked := f.sub("statefile")
				if err := os.WriteFile(blocked, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				inner = "env SERIAL_RUN_STATE_DIR=" + blocked + "/x " + bin + " " + strings.ReplaceAll(c.inner, "LOG", f.log)
			}
			errLog := f.sub("inner.err")
			inner += " 2>> " + errLog
			if c.name == "別の checkout のビルド" {
				other := f.sub("wc")
				if err := os.MkdirAll(other, 0o700); err != nil {
					t.Fatal(err)
				}
				inner = "cd " + other + " && " + inner
			}
			rc, done := f.nestedUnder(inner)
			if rc != rcTool || f.hasLog("inner") {
				t.Fatalf("並んで走るビルドの中の入れ子を断らない: rc=%d log=%q", rc, f.logText())
			}
			// 125 は待ちの上限でも出るので、断った理由が出ていることを見る (列に並んで祖先を待った形を通さない)
			if e := readFile(errLog); !strings.Contains(e, "ビルドとして並んだ") || strings.Contains(e, "待ちの上限") {
				t.Fatalf("断った理由が出ていない: %q", e)
			}
			done()
		})
	}
}

// SERIAL_RUN_HELD だけで持ち主と読む (子孫でないプロセスに値を渡す)。先頭でない走っているビルドの値でも素通しになる
func TestHeldTokenOfSecondRunningBuildPassesThrough(t *testing.T) {
	f := newFixture(t)
	ga, gb := f.gate("a"), f.gate("b")
	a := f.heldAt(f.sub("wa"), "A", ga, nil, "--kind", "build")
	b := f.heldAt(f.sub("wb"), "B", gb, nil, "--kind", "build")
	f.waitStarted("A")
	f.waitStarted("B")
	// 2 本は同時に起こすので、どちらが先に札を取るかは決まらない。後ろの札 (先頭でない方) の値を渡す
	info, ok := f.queue().readInfo(2)
	if !ok {
		t.Fatal("2 番の札を読めない")
	}
	in := exec.Command(bin, "--max-wait", "3", "--kind", "build", "--", "/bin/sh", "-c", "echo inner >> "+f.log)
	in.Dir = info.Cwd
	in.Env = f.env("PWD="+in.Dir, heldEnv+"="+heldToken(f.queue().dir, 2, info.Nonce))
	f.track(in)
	if err := in.Start(); err != nil {
		t.Fatal(err)
	}
	if rc := exitCode(t, in); rc != 0 || !f.hasLog("inner") {
		t.Fatalf("先頭でない走っているビルドの SERIAL_RUN_HELD で素通しにならない: rc=%d log=%q", rc, f.logText())
	}
	f.release(ga)
	f.release(gb)
	wantRC0(t, a, b)
}

// --kind を省くと、コマンドから種類を決めて札に書く (分類の関数だけでなく、引数の解釈から配線されていること)
func TestParseArgsClassifiesKind(t *testing.T) {
	for _, c := range []struct {
		args []string
		want runKind
	}{
		{[]string{"--", "swift", "build"}, kindBuild},
		{[]string{"--", "xcodebuild", "-scheme", "App", "build"}, kindBuild},
		{[]string{"--", "swift", "test"}, kindTest},
		{[]string{"--kind", "build", "--", "make", "x"}, kindBuild},
	} {
		opt, err := parseArgs(c.args)
		if err != nil || opt.kind != c.want {
			t.Fatalf("parseArgs(%q).kind = %q, %v (want %q)", c.args, opt.kind, err, c.want)
		}
	}
}

// checkout は cwd ではなく対象のパスから決める。git の中なら toplevel (同じ repo の別のサブディレクトリも同じ checkout)
func TestCheckoutOf(t *testing.T) {
	repo := gitRepo(t, "r")
	realRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "pkg", "a")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(sub, link); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	key := func(p string) string {
		t.Helper()
		k, ok := dirKey(p)
		if !ok {
			t.Fatalf("dirKey(%q) を取れない", p)
		}
		return k
	}
	realRepo, realOut := key(realRepo), key(out)
	for _, c := range []struct {
		name string
		cwd  string
		argv []string
		want string
	}{
		{"サブディレクトリは toplevel", sub, []string{"swift", "build"}, realRepo},
		{"--package-path", out, []string{"swift", "build", "--package-path", sub}, realRepo},
		{"--package-path=", out, []string{"env", "A=1", "swift", "build", "--package-path=" + sub}, realRepo},
		{"相対の --package-path", repo, []string{"swift", "build", "--package-path", "pkg/a"}, realRepo},
		{"-project の親", out, []string{"xcodebuild", "-project", filepath.Join(sub, "App.xcodeproj"), "build"}, realRepo},
		{"-workspace=", out, []string{"xcodebuild", "-workspace=" + filepath.Join(sub, "App.xcworkspace")}, realRepo},
		{"git の外は cwd", out, []string{"swift", "build"}, realOut},
		{"引数を見ないコマンドは cwd", out, []string{"make", "-C", sub, "build"}, realOut},
		{"symlink 越しの cwd", link, []string{"swift", "build"}, realRepo},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok := checkoutOf(c.cwd, c.argv)
			if !ok || got != c.want {
				t.Fatalf("checkoutOf(%q, %q) = %q, %v (want %q)", c.cwd, c.argv, got, ok, c.want)
			}
		})
	}
}

// 大小文字を区別しない APFS では、綴りの違う 2 つのパスが同じ dir を指す。checkout は綴りでなく実体で比べる
func TestCheckoutOfIgnoresSpelling(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Package")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	alt := filepath.Join(filepath.Dir(dir), "package")
	if _, err := os.Stat(alt); err != nil {
		t.Skip("大小文字を区別するファイルシステム")
	}
	a, okA := checkoutOf(dir, nil)
	b, okB := checkoutOf(alt, nil)
	if !okA || !okB || a != b {
		t.Fatalf("同じ dir の別の綴りが別の checkout になった: %q %v / %q %v", a, okA, b, okB)
	}
}

// git の rc 128 は、repo の外なら dir を checkout にし、repo の中 (safe.directory で拒まれた) なら決めない
func TestCheckoutOfGit128InsideRepo(t *testing.T) {
	bindir := t.TempDir()
	if err := os.WriteFile(filepath.Join(bindir, "git"), []byte("#!/bin/sh\nexit 128\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bindir+":"+os.Getenv("PATH"))
	repo := t.TempDir()
	sub := filepath.Join(repo, "pkg")
	for _, d := range []string{filepath.Join(repo, ".git"), sub} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if c, ok := checkoutOf(sub, nil); ok {
		t.Fatalf("repo の中の rc 128 で checkout を決めた: %q", c)
	}
	if _, ok := checkoutOf(t.TempDir(), nil); !ok {
		t.Fatal("repo の外の rc 128 で checkout を決めない")
	}
}

// checkout の dir が無いときは決めない (排他に倒す)
func TestCheckoutOfMissingDir(t *testing.T) {
	if c, ok := checkoutOf(t.TempDir(), []string{"swift", "build", "--package-path", "/nonexistent/x"}); ok {
		t.Fatalf("無い dir の checkout を決めた: %q", c)
	}
}

// git が rc 128 (git の外) 以外で失敗したら checkout を決めず、ビルドをテストとして並べる (cwd に落とすと別の checkout と読みうる)
func TestSettleRunFallsBackToTestWhenGitFails(t *testing.T) {
	bindir := t.TempDir()
	if err := os.WriteFile(filepath.Join(bindir, "git"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bindir+":"+os.Getenv("PATH"))
	var errb strings.Builder
	opt := settleRun(options{kind: kindBuild, argv: []string{"swift", "build"}}, t.TempDir(), &errb)
	if opt.kind != kindTest || opt.checkout != "" {
		t.Fatalf("git が失敗したのにビルドのまま: kind=%s checkout=%q", opt.kind, opt.checkout)
	}
	if !strings.Contains(errb.String(), "決められない") {
		t.Fatalf("テストとして並べることを stderr に出していない: %q", errb.String())
	}
}

// 既知のテストに --kind build を付けても、テストとして並べる (テストの排他を呼び出し側の指定で外させない)
func TestSettleRunKeepsKnownTestExclusive(t *testing.T) {
	for _, argv := range [][]string{{"swift", "test"}, {"xcodebuild", "-scheme", "A", "test"}, {"go", "test", "./..."}, {"go", "-C", "/x", "test"}, {"go", "-C=/x", "test"}, {"env", "-S", "swift test"}, {"env", "-C", "/x", "swift", "build"},
		{"xcodebuild", "test-without-building"}, {"xcodebuild", "-xctestrun", "a.xctestrun"}} {
		var errb strings.Builder
		if opt := settleRun(options{kind: kindBuild, argv: argv}, t.TempDir(), &errb); opt.kind != kindTest {
			t.Fatalf("%q が --kind build でビルドになった", argv)
		}
	}
	for _, argv := range [][]string{{"make", "build"}, {"xcodebuild", "-scheme", "test", "build"}} {
		var errb strings.Builder
		if opt := settleRun(options{kind: kindBuild, argv: argv}, t.TempDir(), &errb); opt.kind != kindBuild {
			t.Fatalf("テストではない %q の --kind build を外した", argv)
		}
	}
}

// checkout の lock を開けないビルドは、run.lock を排他で取って走る (走らずに 125 で落ちない。並んで走るビルドとも重ならない)
func TestBuildRunsExclusiveWhenCheckoutLockUnusable(t *testing.T) {
	f := newFixture(t)
	q, err := openQueue(filepath.Join(f.state, defaultLock))
	if err != nil {
		t.Fatal(err)
	}
	// checkout の lock の置き場をファイルで塞ぐ (openQueue が作った dir を消してファイルを置く。lock を開けなくなる)
	cdir := filepath.Dir(q.checkoutLockPath("x"))
	if err := os.Remove(cdir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cdir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ga, gb := f.gate("a"), f.gate("b")
	a := f.heldAt(f.sub("wa"), "A", ga, nil, "--kind", "build")
	f.waitStarted("A")
	b := f.heldAt(f.sub("wb"), "B", gb, nil, "--kind", "build")
	f.waitTickets(2)
	f.neverStarts("B", "checkout の lock を開けずに排他で走るビルドと、別の checkout のビルドが重なった")
	f.release(ga)
	f.waitStarted("B")
	f.release(gb)
	wantRC0(t, a, b)
}

// status は並んで走るビルドを両方とも実行と出し、種類も出す
func TestStatusShowsConcurrentBuilds(t *testing.T) {
	f := newFixture(t)
	ga, gb := f.gate("a"), f.gate("b")
	a := f.heldAt(f.sub("wa"), "A", ga, nil, "--kind", "build")
	b := f.heldAt(f.sub("wb"), "B", gb, nil, "--kind", "build")
	f.waitStarted("A")
	f.waitStarted("B")
	waitRunStart(f, 1)
	waitRunStart(f, 2)
	st := exec.Command(bin, "status")
	st.Env = f.env()
	out, err := st.Output()
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(out), "実行\tビルド\t#"); n != 2 {
		t.Fatalf("実行中のビルドが 2 行ない (%d):\n%s", n, out)
	}
	f.release(ga)
	f.release(gb)
	wantRC0(t, a, b)
}
