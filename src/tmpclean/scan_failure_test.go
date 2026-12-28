package tmpclean

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// unreadable は dir の読み取りの権限を外し、テストの後に戻す (戻さないと t.TempDir の片付けが失敗する)。
// mode は 0o000 (何もできない)・0o300 (中のパスは辿れるが、一覧を読めない)・0o400 (一覧は読めるが、中を辿れない)
func unreadable(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	_, listErr := os.ReadDir(dir)
	_, walkErr := os.Lstat(dir + "/.")
	if listErr == nil && walkErr == nil {
		t.Skip("権限を外しても読めて辿れる (root で走っている)")
	}
}

// 一覧を読めないのと、一覧は読めるが中を辿れないのの両方で試す
var unreadableModes = []os.FileMode{0o300, 0o400}

// 種類の根を読めなければ、候補 0 件の成功にせず止める
func TestRootReadFailureStops(t *testing.T) {
	cases := []struct {
		kind string
		root func(f *fixture) string
		msg  string
	}{
		{kindTmpdir, func(f *fixture) string { return f.tmpdir }, "TMPDIR の根を読めない"},
		{kindDerivedData, func(f *fixture) string { return f.derivedData }, "DerivedData の根を読めない"},
		// session は自分の scratchpad の確認 (checkSelf) が先に止める。どちらで止まっても 0 件の成功にしない
		{kindSession, func(f *fixture) string { return f.session }, "止めた:"},
	}
	for _, c := range cases {
		for _, mode := range unreadableModes {
			t.Run(fmt.Sprintf("%s/%o", c.kind, mode), func(t *testing.T) {
				f := newFixture(t)
				// 中に 1 つ置く (辿れないときに、中の Lstat の失敗を「dir でない」などに化けさせない)
				f.mkdir(filepath.Join(c.root(f), "x-"+ddHashA, "Build"))
				unreadable(t, c.root(f), mode)
				rc, out, errOut := f.runCLI("plan", "-kinds", c.kind, "-out", f.out)
				if rc != exitStopped || !strings.Contains(errOut, c.msg) {
					t.Fatalf("rc=%d (want %d) で %q が出ていない\n%s\n%s", rc, exitStopped, c.msg, out, errOut)
				}
			})
		}
	}
}

// readRootNames は一覧を読めない・辿れない根で止める (session の plan は checkSelf が先に止めるので、ここで直接確かめる)
func TestReadRootNamesStops(t *testing.T) {
	for _, mode := range unreadableModes {
		t.Run(fmt.Sprintf("%o", mode), func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "x"), 0o700); err != nil {
				t.Fatal(err)
			}
			unreadable(t, dir, mode)
			if _, err := readRootNames("テストの根", dir); err == nil || !isStop(err) || !strings.Contains(err.Error(), "テストの根 の根を読めない") {
				t.Fatalf("止まらなかった: %v", err)
			}
		})
	}
}

// prefs-shapes と sweep も、根を読めなければ 0 件にせず止める (readDirSorted を通らない経路を残さない)
func TestPrefsShapesAndSweepRootUnreadableStop(t *testing.T) {
	for _, mode := range unreadableModes {
		t.Run(fmt.Sprintf("prefs-shapes/%o", mode), func(t *testing.T) {
			f := newFixture(t)
			if err := os.WriteFile(filepath.Join(f.prefs, "test.favorites.11111111-2222-3333-4444-555555555555.plist"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			unreadable(t, f.prefs, mode)
			rc, out, errOut := f.runCLI("prefs-shapes")
			if rc != exitStopped || !strings.Contains(errOut, "Preferences の根を読めない") {
				t.Fatalf("rc=%d\n%s\n%s", rc, out, errOut)
			}
		})
		t.Run(fmt.Sprintf("sweep/%o", mode), func(t *testing.T) {
			f := newFixture(t)
			f.oldTmp("TemporaryDirectory.abc123", 30)
			unreadable(t, f.tmpdir, mode)
			rc, out, errOut := f.runCLI("sweep")
			if rc != exitStopped || !strings.Contains(errOut, "TMPDIR の根を読めない") {
				t.Fatalf("rc=%d\n%s\n%s", rc, out, errOut)
			}
		})
	}
}

// 根でない 1 つの project の dir を読めないときは、その dir を「読めない」で残し、他の判定は続ける
func TestProjectDirUnreadableIsKept(t *testing.T) {
	for _, mode := range unreadableModes {
		t.Run(fmt.Sprintf("%o", mode), func(t *testing.T) {
			f := newFixture(t)
			dead := f.deadSession("-dead-proj", deadSID, 30)
			blocked := filepath.Join(f.session, "-blocked-proj")
			f.mkdir(filepath.Join(blocked, deadSID2))
			unreadable(t, blocked, mode)
			rc, out, errOut := f.runCLI("plan", "-kinds", kindSession, "-out", f.out)
			if rc != exitOK {
				t.Fatalf("rc=%d\n%s\n%s", rc, out, errOut)
			}
			for _, want := range []string{"kept (読めない): 1", "candidate (session): " + dead} {
				if !strings.Contains(out, want) {
					t.Errorf("%q が出ていない:\n%s", want, out)
				}
			}
			if strings.Contains(out, "kept (セッション dir の形でない)") {
				t.Errorf("辿れない project の中を「形でない」と読んだ:\n%s", out)
			}
		})
	}
}

// 選んでいない種類の根は、検査点に渡る roots に入れない
func TestGatherWorldLeavesUnselectedRootsEmpty(t *testing.T) {
	f := newFixture(t)
	w, err := gatherWorld(context.Background(), f.d, selection{Kinds: []string{kindTmpdir}, TmpdirDays: 3})
	if err != nil {
		t.Fatal(err)
	}
	if w.roots.session != "" || w.roots.tmpdir != f.tmpdir {
		t.Errorf("tmpdir だけの roots = %+v (want session は空・tmpdir は %s)", w.roots, f.tmpdir)
	}
	w, err = gatherWorld(context.Background(), f.d, selection{Kinds: []string{kindDerivedData}})
	if err != nil {
		t.Fatal(err)
	}
	if w.roots.session != "" || w.roots.tmpdir != "" {
		t.Errorf("derived-data だけの roots = %+v (want どちらも空)", w.roots)
	}
}

// apply の途中で DerivedData の根を読み直せなくなったら、移さずに「移せなかった」に数える (持ち主が戻ったと同じ扱いにしない)
func TestDerivedDataRecheckFailureIsFailure(t *testing.T) {
	f := newFixture(t)
	gone := filepath.Join(filepath.Dir(f.derivedData), "src", "gone", "App.xcodeproj")
	orphan := f.dd("App-"+ddHashA, ptr(gone))
	id, path := f.plan(kindDerivedData)
	f.d.beforeRecheck = func(string) { unreadable(t, f.derivedData, 0o300) }
	rc, out, errOut := f.apply(id, path)
	if rc != exitFailed || !exists(orphan) || !strings.Contains(out, "DerivedData の根を読み直せない") {
		t.Fatalf("rc=%d (want %d) exists=%v\n%s\n%s", rc, exitFailed, exists(orphan), out, errOut)
	}
}

// count も /private/tmp (scratchpad の根の親) を読めなければ、他の数を 0 にせず止める
func TestCountStopsWhenParentUnreadable(t *testing.T) {
	f := newFixture(t)
	unreadable(t, filepath.Dir(f.session), 0o300)
	if _, err := count(context.Background(), f.d); err == nil || !isStop(err) {
		t.Fatalf("止まらなかった: %v", err)
	}
}

// session を選んでいなければ scratchpad の根を見ない (無くても他の種類の plan を作れる)
func TestPlanWithoutSessionSkipsScratchpadRoot(t *testing.T) {
	f := newFixture(t)
	tmp := f.oldTmp("go-build123456", 30)
	f.d.sessionRoot = filepath.Join(filepath.Dir(f.session), "claude-missing")
	rc, out, errOut := f.runCLI("plan", "-kinds", kindTmpdir, "-out", f.out)
	if rc != exitOK || !strings.Contains(out, "candidate (tmpdir): "+tmp) {
		t.Fatalf("rc=%d\n%s\n%s", rc, out, errOut)
	}
	// 選んでいれば今までどおり止める
	if rc, _, _ := f.runCLI("plan", "-kinds", kindSession+","+kindTmpdir, "-out", f.out); rc != exitStopped {
		t.Fatalf("session を選んだ plan は根が無ければ止めるはず: rc=%d", rc)
	}
}

// session を選ばなかった apply の検査点は、scratchpad の根の下を通さない (根が空のとき)
func TestTrashGuardWithoutSessionRoot(t *testing.T) {
	g := trashGuard(trashScope{roots: roots{tmpdir: "/r/T"}}, "/h/.Trash/tmpclean-x", func(string, string) error { return nil })
	if err := g("trash", "/r/claude-501/-p/"+deadSID); err == nil {
		t.Fatal("session の根が空なのに、その深さのパスを通した")
	}
	if err := g("trash", "/r/T/go-build1"); err != nil {
		t.Fatalf("tmpdir は通るはず: %v", err)
	}
}

// 自分の scratchpad が 2 つ見つかって止めるときは、止まる種類と見つかったパスを出す
func TestCheckSelfStopNamesPaths(t *testing.T) {
	f := newFixture(t)
	other := f.mkdir(filepath.Join(f.session, "-other-proj", selfSID, "x"))
	rc, out, errOut := f.runCLI("plan", "-kinds", kindSession, "-out", f.out)
	if rc != exitStopped {
		t.Fatalf("rc=%d\n%s\n%s", rc, out, errOut)
	}
	for _, want := range []string{
		"session の種類は止める",
		filepath.Join(f.session, "-self-proj", selfSID),
		filepath.Dir(other),
		"session を -kinds から外せば",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("%q が出ていない:\n%s", want, errOut)
		}
	}
}

// 残した理由を、持ち主が在る・分からない・同じ hash の info.plist が無い で分ける (候補を選ぶ条件は変えない)
func TestDerivedDataKeptReasonsByOwnerState(t *testing.T) {
	f := newFixture(t)
	root := filepath.Dir(f.derivedData)
	live := f.mkdir(filepath.Join(root, "src", "live", "App.xcodeproj"))
	f.dd("Live-"+ddHashA, ptr(live))
	f.dd("live-build-"+ddHashA, nil)
	f.dd("Vol-"+ddHashB, ptr("/Volumes/NoSuchVolume-tmpclean-test/x/App.xcodeproj"))
	f.dd("vol-build-"+ddHashB, nil)
	f.dd("alone-"+ddHashC, nil)
	rc, out, errOut := f.runCLI("plan", "-kinds", kindDerivedData, "-out", f.out)
	if rc != exitOK {
		t.Fatalf("rc=%d\n%s\n%s", rc, out, errOut)
	}
	for _, want := range []string{
		"kept (持ち主が在る): 1",
		"kept (持ち主が分からない): 1",
		"kept (info.plist が無く、同じ hash の持ち主が在る): 1",
		"kept (info.plist が無く、同じ hash の持ち主が分からない): 1",
		"kept (info.plist が無く、同じ hash の info.plist も無い (持ち主が分からない)): 1",
		"candidates.derived-data: 0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("%q が出ていない:\n%s", want, out)
		}
	}
}

// -kept-detail は残した理由ごとの件数・容量と、大きい順のパスを出す。付けなければ測らない
func TestKeptDetail(t *testing.T) {
	f := newFixture(t)
	small := f.oldTmp("go-build-small", 1)
	big := f.oldTmp("go-build-big", 1)
	if err := os.WriteFile(filepath.Join(big, "blob"), make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	f.age(big, 1)
	rc, out, errOut := f.runCLI("plan", "-kinds", kindTmpdir, "-out", f.out, "-kept-detail", "-json")
	if rc != exitOK {
		t.Fatalf("rc=%d\n%s\n%s", rc, out, errOut)
	}
	var o planOutput
	if err := json.Unmarshal([]byte(out), &o); err != nil {
		t.Fatalf("JSON を読めない: %v\n%s", err, out)
	}
	var fresh *keptReason
	for i := range o.KeptDetail {
		if o.KeptDetail[i].Reason == "新しい" {
			fresh = &o.KeptDetail[i]
		}
	}
	if fresh == nil || fresh.Count != 2 || len(fresh.Paths) != 2 {
		t.Fatalf("「新しい」の内訳が違う: %+v", o.KeptDetail)
	}
	if fresh.Paths[0].Path != big || fresh.Paths[1].Path != small || fresh.Paths[0].Bytes <= fresh.Paths[1].Bytes {
		t.Errorf("大きい順に並んでいない: %+v", fresh.Paths)
	}
	if fresh.Bytes != fresh.Paths[0].Bytes+fresh.Paths[1].Bytes {
		t.Errorf("合計が内訳と合わない: %d / %+v", fresh.Bytes, fresh.Paths)
	}
	// 付けなければ kept_detail を出さない (同じ条件の plan は ID が同じになるので、別の dir に書く)
	out2 := filepath.Join(f.out, "without-detail")
	if err := os.Mkdir(out2, 0o700); err != nil {
		t.Fatal(err)
	}
	rc, out, _ = f.runCLI("plan", "-kinds", kindTmpdir, "-out", out2)
	if rc != exitOK || strings.Contains(out, "kept_detail") {
		t.Fatalf("-kept-detail なしで内訳を出した: rc=%d\n%s", rc, out)
	}
}

// 持ち主の Lstat が「無い」以外で失敗したら (辿れない dir の下など)、消えたと言わずに分からないとする
func TestOwnerOfLstatErrorIsUnknown(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(dir, "deep", "locked")
	if err := os.MkdirAll(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	unreadable(t, locked, 0o000)
	if got := ownerOf(filepath.Join(locked, "App.xcodeproj")); got != ownerIsUnknown {
		t.Fatalf("辿れない dir の下の持ち主を %v と判定した (want 分からない)", got)
	}
}

// pathBytes はファイルならその大きさ、dir なら配下の通常のファイルの合計を返す
func TestPathBytes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), make([]byte, 10), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "b"), make([]byte, 5), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, ok := pathBytes(context.Background(), filepath.Join(dir, "a")); n != 10 || !ok {
		t.Errorf("ファイル: %d %v", n, ok)
	}
	if n, ok := pathBytes(context.Background(), dir); n != 15 || !ok {
		t.Errorf("dir: %d %v", n, ok)
	}
	if _, ok := pathBytes(context.Background(), filepath.Join(dir, "missing")); ok {
		t.Error("無いパスを読めたと返した")
	}
	// 辿れない dir の中のファイルは数えられないので、一部を読めないと返す (0 bytes を全部と言わない)
	unreadable(t, filepath.Join(dir, "sub"), 0o400)
	if n, ok := pathBytes(context.Background(), dir); ok || n != 10 {
		t.Errorf("辿れない dir を含む: %d %v (want 10 false)", n, ok)
	}
}
