package issuesview

import (
	"errors"
	"glogx/internal/issuesview/issuesviewtest"
	"glogx/internal/testenv"
	"glogx/issues"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/fsnotify/fsnotify"

	"github.com/jiikko/dotfiles/src/testwait"
)

// 回帰 (2026-08-21 実測): 消えて戻ったディレクトリを再び watch する。
// issues_watch_test.go の同名検査は実 fsnotify 版で CI では skip されるため、不変条件は
// ここで環境非依存に固定する。
func TestIssuesWatchReAddsRecreatedDirWithoutFsnotify(t *testing.T) {
	testenv.FakeWatcherSeam(t)
	root, path := issuesviewtest.WatchTree(t, "# 001 feat: x\n")
	done := filepath.Join(root, "issues", "done")
	if err := os.MkdirAll(done, 0o755); err != nil {
		t.Fatal(err)
	}
	// 🚨 空ディレクトリは watch 対象にならない (FindDirs は markdown を含むものだけ拾う)
	issuesviewtest.WriteIssue(t, filepath.Join(done, "000-feat-old.md"), "# 000 feat: old\n", time.Now().Add(-time.Hour))
	v := openedWatchView(t, root, path)
	fw := requireFake(t, v)
	if !slices.Contains(fw.WatchList(), done) {
		t.Fatalf("前提: done/ が watch されていない: %v", fw.WatchList())
	}

	// ディレクトリが消える (git switch 相当)。OS は watch を黙って落とす
	if err := os.RemoveAll(done); err != nil {
		t.Fatal(err)
	}
	fw.LoseWatch(done)
	v.startWatch() // 消えている間の取り直し (Add は失敗する)
	if slices.Contains(fw.WatchList(), done) {
		t.Fatal("消えているディレクトリが watch されている (フェイクが実 fsnotify と食い違っている)")
	}

	before := fw.AddCount(done)
	if err := os.MkdirAll(done, 0o755); err != nil {
		t.Fatal(err)
	}
	v.startWatch() // 戻った後の取り直し: ここで再び Add されなければならない

	if fw.AddCount(done) == before {
		t.Fatal("戻ってきた done/ に Add が呼ばれていない (「Add 済み」を覚えて skip している)")
	}
	if !slices.Contains(fw.WatchList(), done) {
		t.Fatalf("消えて戻った done/ が再 watch されていない: %v", fw.WatchList())
	}
}

// scannedView は開いた viewer と、最初の走査の結果を渡したときに返る登録の Cmd (まだ走らせていない)。
func scannedView(t *testing.T, root string) (*IssuesView, tea.Cmd) {
	t.Helper()
	v := newTestIssuesView()
	v.Toggle(root)
	open := v.Receive(scanOf(t, root))
	if open == nil {
		t.Fatal("走査の結果を受け取っても、見張りの登録が始まらない")
	}
	return &v, open
}

// 登録は issue のファイル数だけ open が走るので、画面を止める Update の中では行わない。終えたらすぐイベントを待つ。
func TestIssuesWatchRegistersOutsideUpdate(t *testing.T) {
	fw := testenv.FakeWatcherSeam(t)
	root, _ := issuesviewtest.WatchTree(t, "# 001 feat: x\n")
	dir := filepath.Join(root, "issues")
	v, open := scannedView(t, root)
	if v.watch.W != nil || fw.AddCount(dir) != 0 {
		t.Fatal("走査の結果を受け取る中で見張りを登録した")
	}

	v.HandleWatch(testenv.TakeMsg[IssuesWatchMsg](t, open))
	if got := requireFake(t, v); !slices.Contains(got.WatchList(), dir) {
		t.Fatalf("登録を終えたのに issue のディレクトリを見張っていない: %v", got.WatchList())
	}
	if !v.watch.EvArmed {
		t.Fatal("登録を終えてもイベントを待っていない (保険のポーリングまで外部の編集に気づかない)")
	}
}

// 走査が読んでから登録が終わるまでの編集はイベントにならない。それでもポーリング (30s) を待たずに一覧へ反映する。
func TestIssuesWatchCatchesEditBeforeRegistration(t *testing.T) {
	testenv.FakeWatcherSeam(t)
	root, path := issuesviewtest.WatchTree(t, "# 001 feat: 編集前\n")
	v, open := scannedView(t, root)

	issuesviewtest.WriteIssue(t, path, "# 001 feat: 編集後\n", time.Now())
	v.HandleWatch(testenv.TakeMsg[IssuesWatchMsg](t, open))
	if !v.watch.verifyArmed {
		t.Fatal("登録までの編集に気づいていない (確認を予約していない)")
	}
	v.Receive(drainScanMsg(t, v.HandleWatch(verified(observeIssues(v)))))
	if got := v.rows[0].Display(); got != "feat: 編集後" {
		t.Fatalf("登録までの編集が一覧に反映されていない: %q", got)
	}
}

// 登録している間に viewer を閉じたら、後から届いた watcher は引き取らずに閉じる (fd を残さない)。
func TestIssuesWatchClosesWatcherOpenedAfterClosing(t *testing.T) {
	fw := testenv.FakeWatcherSeam(t)
	root, _ := issuesviewtest.WatchTree(t, "# 001 feat: x\n")
	v, open := scannedView(t, root)
	v.StopWatch()

	if cmd := v.HandleWatch(testenv.TakeMsg[IssuesWatchMsg](t, open)); cmd != nil || v.watch.W != nil {
		t.Fatal("閉じた後に届いた登録で見張りを始めた")
	}
	if err := fw.Add(root); !errors.Is(err, fsnotify.ErrClosed) {
		t.Fatalf("引き取られなかった watcher が開いたまま (Add err=%v)", err)
	}
}

// 登録している間に届いた取り直しは 2 つ目の登録を始めず、そこで増えたディレクトリも引き取った後に見張る。
func TestIssuesWatchAddsDirsFoundWhileRegistering(t *testing.T) {
	fw := testenv.FakeWatcherSeam(t)
	root, _ := issuesviewtest.WatchTree(t, "# 001 feat: x\n")
	v, open := scannedView(t, root)

	group := filepath.Join(root, "issues", issues.EpicDirName, "new")
	if err := os.MkdirAll(group, 0o755); err != nil {
		t.Fatal(err)
	}
	if v.Receive(scanOf(t, root)) != nil {
		t.Fatal("登録している途中に 2 つ目の登録を始めた")
	}
	v.HandleWatch(testenv.TakeMsg[IssuesWatchMsg](t, open))
	if !slices.Contains(fw.WatchList(), group) {
		t.Fatalf("登録している間に増えた group を見張っていない: %v", fw.WatchList())
	}
}

// イベント駆動経路 (eventCmd → 指紋 → 取り直し) を実 fsnotify 無しで通す。CI ではこの経路が
// 一度も走っていなかった (指紋ポーリングだけで緑になっていた)。
func TestIssuesWatchEventPathWithoutFsnotify(t *testing.T) {
	testenv.FakeWatcherSeam(t)
	root, path := issuesviewtest.WatchTree(t, "# 001 feat: 編集前\n")
	v := openedWatchView(t, root, path)
	fw := requireFake(t, v)

	v.watch.EvArmed = false // 既に張られているチェーンをテストが引き取る
	cmd := v.eventCmd()
	if cmd == nil {
		t.Fatal("イベント待ちの Cmd が作れない")
	}
	// 🚨 先に走らせて「イベントが来るまで返らない」ことを確かめる。emit の後で走らせると、
	// select を消して即座に指紋を返す実装でも緑になる (指紋は emit 前の書き込みを拾うため)。
	// 待ちの検査は片側だけ厳しい: ブロックしている実装は絶対に早く返らないので、CI が遅くても
	// 偽の失敗にはならない (偽の成功に倒れるだけ)。
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	select {
	case early := <-got:
		t.Fatalf("イベントが来る前に観測が返った (eventCmd がチャネルを待っていない): %+v", early)
	case <-time.After(150 * time.Millisecond):
	}

	issuesviewtest.WriteIssue(t, path, "# 001 feat: 編集後\n", time.Now())
	fw.Emit(fsnotify.Event{Name: path, Op: fsnotify.Write})

	raw := testwait.Recv(t, "イベントを流したのに観測が返らない", got, testwait.Within(5*time.Second))
	msg, ok := raw.(IssuesWatchMsg)
	if !ok || msg.closed {
		t.Fatalf("イベントで観測が返らない: %+v", msg)
	}
	if !msg.fromEvent {
		t.Fatal("イベント由来の観測に fromEvent が立っていない (札の降ろし先が変わる)")
	}
	if msg.fp == v.watch.seen {
		t.Fatal("イベント経路の指紋が変化を捉えていない")
	}
	v.HandleWatch(msg)                     // 1 回目: 安定待ち
	reload := v.HandleWatch(verified(msg)) // 2 回目: 安定 → 取り直し
	if reload == nil {
		t.Fatal("イベント由来の変化で取り直しが走らない")
	}
	v.Receive(drainScanMsg(t, reload))
	if got := v.rows[0].Display(); got != "feat: 編集後" {
		t.Fatalf("イベント経由の編集が反映されていない: %q", got)
	}
}

// 1 回の保存で届くイベントは 1 回だけなので、その後の確認は viewer が自分で起こす。保険のポーリング (30s) が
// 予約済みの平常時でも、イベントもポーリングも来ないまま確認が届いて一覧に反映される。閉じて開き直した画面でも同じ。
func TestIssuesWatchReflectsSingleSaveWithoutWaitingForIdlePoll(t *testing.T) {
	testenv.FakeWatcherSeam(t)
	root, path := issuesviewtest.WatchTree(t, "# 001 feat: 編集前\n")
	v := openedWatchView(t, root, path)
	v.StopWatch()              // 開き直し: 見張りの世代が 1 つ進む
	testenv.FakeWatcherSeam(t) // 閉じた watcher は使い回せない
	receiveAndWatch(t, v, scanOf(t, root))
	requireFake(t, v)
	if !v.watch.PollArmed {
		t.Fatal("前提が崩れた: 保険のポーリングが予約されていない")
	}

	issuesviewtest.WriteIssue(t, path, "# 001 feat: 編集後\n", time.Now())
	event := observeIssues(v)
	event.fromEvent = true
	msgs := make(chan tea.Msg, 8)
	runWatchChains(t, v.HandleWatch(event), msgs)

	msg, ok := testwait.Recv(t, "確認の観測が届かない", msgs, testwait.Within(5*time.Second)).(IssuesWatchMsg)
	if !ok || !msg.verify {
		t.Fatalf("確認の観測ではない: %+v", msg)
	}
	v.Receive(drainScanMsg(t, v.HandleWatch(msg)))
	if got := v.rows[0].Display(); got != "feat: 編集後" {
		t.Fatalf("保存が一覧に反映されていない: %q", got)
	}
}

// 安定と認めるのは、その指紋を待って予約した確認だけ。別の経路の観測が直後に同じ指紋を届けても、書いている途中かもしれない。
func TestIssuesWatchOnlyItsOwnVerifySettles(t *testing.T) {
	testenv.FakeWatcherSeam(t)
	root, path := issuesviewtest.WatchTree(t, "# 001 feat: x\n")
	v := openedWatchView(t, root, path)
	changed := observeIssues(v)
	changed.fp = "書きかけ 2"
	older := verified(changed)
	older.expect = "書きかけ 1" // 前の指紋を待って予約した確認が、今の指紋を測った

	for _, msg := range []IssuesWatchMsg{changed, changed, older} {
		v.HandleWatch(msg)
		if v.scanning || v.watch.pending != changed.fp || !v.watch.verifyArmed {
			t.Fatalf("間隔を空けずに安定と認めた: %+v scanning=%v pending=%q", msg, v.scanning, v.watch.pending)
		}
	}
	v.HandleWatch(verified(changed))
	if !v.scanning {
		t.Fatal("自分の確認でも読み直さない")
	}
}

// 開いた直後 (走査の前) に予約した観測は対象が空で、指紋も空になる。安定待ちの空と一致しても読み直さない。
func TestIssuesWatchEmptyFingerprintDoesNotReload(t *testing.T) {
	testenv.FakeWatcherSeam(t)
	root, path := issuesviewtest.WatchTree(t, "# 001 feat: x\n")
	v := openedWatchView(t, root, path)
	v.HandleWatch(IssuesWatchMsg{gen: v.watch.Gen})
	if v.scanning {
		t.Fatal("変化が無いのに読み直した")
	}
}

// 確認は同時に 1 本だけで、変化が片付いたら張らない (viewer を開いている間ずっと 300ms ごとに stat しない)。
func TestIssuesWatchVerifyIsSingleFlightAndStops(t *testing.T) {
	testenv.FakeWatcherSeam(t)
	root, path := issuesviewtest.WatchTree(t, "# 001 feat: x\n")
	v := openedWatchView(t, root, path)
	if v.verifyCmd() != nil {
		t.Fatal("変化が無いのに確認を予約した")
	}
	before := observeIssues(v)
	v.watch.pending = "変化"
	if v.verifyCmd() == nil {
		t.Fatal("安定待ちなのに確認を予約しない")
	}
	if v.verifyCmd() != nil {
		t.Fatal("確認を二重に予約した")
	}
	// イベント待ちを張れない状態 (watcher 無し) にすると、ポーリングも確認も予約済みなので、新しく張るものは無い
	w := v.watch.W
	v.watch.W = nil
	if cmd := v.HandleWatch(IssuesWatchMsg{fp: "変化", fromEvent: true, gen: v.watch.Gen}); cmd != nil {
		t.Fatal("確認が飛んでいる間に、別の経路の観測で確認を二重に予約した")
	}
	v.watch.W, v.watch.EvArmed = w, true
	before.verify = true
	// 元へ戻った。イベント待ちとポーリングは予約済みのままなので、新しく張るものは無い
	// (札の値では見えない: 確認の観測がポーリングの札まで降ろす実装でも、同じ呼び出しの中で張り直して true に戻る)
	if cmd := v.HandleWatch(before); cmd != nil {
		t.Fatal("確認の観測で、予約済みのイベント待ちかポーリングを二重に張った")
	}
	if v.watch.pending != "" || v.watch.verifyArmed {
		t.Fatalf("変化が片付いたのに確認が残っている: pending=%q armed=%v", v.watch.pending, v.watch.verifyArmed)
	}
}

// 回帰 (リーク監査 2026-08-01) を CI でも走らせる版: ポーリング由来の観測でイベント待ちの札まで
// 降ろすと、観測 1 回につきイベント待ちの goroutine が 1 本積み上がる。
//
// 🚨 liveEventChains の 300ms 窓は、実 fsnotify を使わずに無条件に走る。
// 極端な混雑下での flaky は理論上否定できないが、CPU 飽和 + GOMAXPROCS=1 + -race で 80 回
// 回しても再現しなかった (実測 2026-08-21)。実際に intermittent な失敗が出たら、
// 窓を広げる推測ベースの防御ではなく「チャネル close の完了を ack で同期する」形へ直すこと。
func TestIssuesWatchPollDoesNotStackEventChainsWithoutFsnotify(t *testing.T) {
	testenv.FakeWatcherSeam(t)
	root, path := issuesviewtest.WatchTree(t, "# 001 feat: x\n")
	v := openedWatchView(t, root, path)
	requireFake(t, v)

	msgs := make(chan tea.Msg, 64)
	v.watch.EvArmed = false // 既に張られている札をテストが引き取り、実体の goroutine を作る
	runWatchChains(t, v.eventCmd(), msgs)

	for range 3 {
		runWatchChains(t, v.HandleWatch(observeIssues(v)), msgs) // ポーリング由来 (fromEvent=false)
	}
	if n := liveEventChains(v, msgs); n != 1 {
		t.Fatalf("イベント待ちの goroutine が %d 本生きている (1 本のはず): 観測のたびに積み上がっている", n)
	}
}
