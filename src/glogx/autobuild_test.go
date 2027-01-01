package main

import (
	"fmt"
	"glogx/internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"glogx/internal/app"
	"glogx/internal/gitdata"
	"glogx/internal/term"
	"oplog"

	tea "charm.land/bubbletea/v2"
)

func TestClassifyAutobuild(t *testing.T) {
	base := time.Date(2026, 7, 31, 12, 0, 0, 0, time.Local)
	later := base.Add(time.Minute)
	cases := []struct {
		name        string
		before, now autobuildTimes
		want        autobuildResult
	}{
		{"変化なし = 未決着", autobuildTimes{bin: base}, autobuildTimes{bin: base}, autobuildRunning},
		{"バイナリが新しくなった = 導入済み", autobuildTimes{bin: base}, autobuildTimes{bin: later}, autobuildInstalled},
		{"失敗記録が現れた = 失敗", autobuildTimes{bin: base}, autobuildTimes{bin: base, failed: later}, autobuildFailed},
		{"失敗記録が更新された = 失敗", autobuildTimes{bin: base, failed: base}, autobuildTimes{bin: base, failed: later}, autobuildFailed},
		// 成功時 go_autobuild.zsh は失敗記録を消す (= zero へ後退) ので失敗と誤判定しない。
		{"失敗記録が消えてバイナリ更新 = 導入済み", autobuildTimes{bin: base, failed: base}, autobuildTimes{bin: later}, autobuildInstalled},
		// 古い失敗記録が残っているだけでは失敗と言わない (前回起動より前の失敗)。
		{"失敗記録が据え置き = 未決着", autobuildTimes{bin: base, failed: base}, autobuildTimes{bin: base, failed: base}, autobuildRunning},
	}
	for _, c := range cases {
		if got := classifyAutobuild(c.before, c.now); got != c.want {
			t.Errorf("%s: classifyAutobuild = %v, want %v", c.name, got, c.want)
		}
	}
}

// 自バイナリのパスが取れなければ監視せず、tick を 1 本も増やさない。
func TestNewAutobuildWatchInactive(t *testing.T) {
	w := newAutobuildWatch("", autobuildTimes{}, time.Now())
	if w.active {
		t.Error("active=true (監視すべきでない)")
	}
	if w.tickCmd() != nil {
		t.Error("tickCmd が非 nil (tick を増やしている)")
	}
}

// go_autobuild.zsh は一時ファイルへビルドして mv で置き換えるので、パスの mtime が進む。
func TestAutobuildWatchDetectsInstall(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "glogx")
	if err := os.WriteFile(bin, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(bin, old, old); err != nil {
		t.Fatal(err)
	}
	w := newAutobuildWatch(bin, readAutobuildTimes(bin), time.Now())
	if !w.active {
		t.Fatal("active=false (監視すべき)")
	}
	mkdir(t, filepath.Join(dir, autobuildLockDir))
	// 差し替え前は未決着。
	if got := w.observe().result; got != autobuildRunning {
		t.Errorf("差し替え前 = %v, want autobuildRunning", got)
	}
	// mv 相当 (新しい mtime で置き換え) → 導入済みになる。
	if err := os.WriteFile(bin, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := w.observe().result; got != autobuildInstalled {
		t.Errorf("差し替え後 = %v, want autobuildInstalled", got)
	}
}

// 失敗記録はバイナリと同じディレクトリから探す (go_autobuild.zsh の置き場)。
func TestAutobuildWatchDetectsFailure(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "glogx")
	if err := os.WriteFile(bin, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	w := newAutobuildWatch(bin, readAutobuildTimes(bin), time.Now())
	if err := os.WriteFile(filepath.Join(dir, autobuildFailedStamp), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := w.observe().result; got != autobuildFailed {
		t.Errorf("失敗記録あり = %v, want autobuildFailed", got)
	}
}

// 決着しないまま lock が無くなったら、待つ相手が居ない。見ている最中に入ったビルドは、居なくなったと読まない。
func TestAutobuildWatchDetectsVanishedBuilder(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "glogx")
	writeStamp(t, bin, time.Now().Add(-time.Hour))
	w := newAutobuildWatch(bin, readAutobuildTimes(bin), time.Now())
	if got := w.observe().result; got != autobuildVanished {
		t.Errorf("誰もビルドしていない = %v, want autobuildVanished", got)
	}
	testenv.Restore(t, &autobuildLocked)
	autobuildLocked = func(exe string) bool { // lock を見る直前に、バイナリが入って lock が消えた
		writeStamp(t, exe, time.Now())
		return false
	}
	if got := w.observe().result; got != autobuildInstalled {
		t.Errorf("見ている最中に入った = %v, want autobuildInstalled", got)
	}
}

func TestAutobuildWatchHandle(t *testing.T) {
	now := time.Date(2026, 7, 31, 12, 0, 0, 0, time.Local)
	for _, c := range []struct {
		name              string
		idle              bool // 監視していない (zero value)
		res               autobuildResult
		at                time.Time
		settled, watching bool
	}{
		{name: "未決着なら監視を続ける", res: autobuildRunning, at: now, watching: true},
		{name: "完成は知らせて監視を終える", res: autobuildInstalled, at: now, settled: true},
		{name: "失敗は知らせて監視を終える", res: autobuildFailed, at: now, settled: true},
		{name: "作っている側が居なくなったら監視を終える", res: autobuildVanished, at: now, settled: true},
		{name: "期限が来たら無言で監視を終える", res: autobuildRunning, at: now.Add(autobuildWatchTimeout)},
		{name: "監視していなければ何もしない", idle: true, res: autobuildInstalled, at: now},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := autobuildWatch{active: !c.idle, until: now.Add(autobuildWatchTimeout)}
			if got := w.handle(c.res, c.at); got != c.settled {
				t.Errorf("settled = %v, want %v", got, c.settled)
			}
			if watching := w.tickCmd() != nil; watching != c.watching {
				t.Errorf("次の観測の予約 = %v, want %v", watching, c.watching)
			}
		})
	}
}

func TestAutobuildToast(t *testing.T) {
	if text, ok := autobuildToast(autobuildStarted); text == "" || !ok {
		t.Errorf("started = %q/%v (成功色で文面が要る)", text, ok)
	}
	if text, _ := autobuildToast(autobuildInstalled); text != "" {
		t.Errorf("installed = %q, want 空 (成功は無言)", text)
	}
	if text, ok := autobuildToast(autobuildFailed); text == "" || ok {
		t.Errorf("failed = %q/%v (失敗色で文面が要る)", text, ok)
	}
	if text, _ := autobuildToast(autobuildRunning); text != "" {
		t.Errorf("running = %q, want 空 (未決着は出さない)", text)
	}
}

// Update 経路の結合: ビルド完了は消えるトーストでなく再起動ダイアログで出す
// (ユーザー要望 2026-08-01)。🚨 トーストだと目を離している間に行動の機会だけが消える。
func TestAutobuildMsgInstalledOpensRestartPrompt(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.toast.Clear()
	m.autobuild = autobuildWatch{active: true, until: app.TimeNow().Add(autobuildWatchTimeout)}

	m.Update(autobuildMsg{result: autobuildInstalled})
	if !m.restartPending {
		t.Error("完成しても再起動ダイアログが出ない")
	}
	if m.toast.Visible() {
		t.Errorf("ダイアログとトーストが二重に出た: %q", m.toast.Text())
	}
	if m.autobuild.active {
		t.Error("完了後も監視が続いている (tick が残る)")
	}
	if out := term.StripANSI(m.View().Content); !strings.Contains(out, "新しいバージョンが利用可能です") {
		t.Fatalf("ダイアログが画面に出ていない:\n%s", out)
	}
}

// 中断できない処理 (claude update / push / pull) の最中は再起動ダイアログを出さない。
//
// 🚨 実際に起きた不具合の回帰防止: 「キーは actModal が先に飲む」「描画は再起動ダイアログを
// 後に重ねる」の順序を 2 箇所へ別々に書くと、update 中に裏ビルドが完成すると
// 「最前面のダイアログにどのキーも届かない」= 操作不能になった (実測: r/j/q/esc/enter/ctrl+g の
// すべてが無反応)。しかもダイアログが更新中モーダルを覆うので、効かない理由も画面から消えていた。
//
// 出さないのは届かないからだけではない: このダイアログの r は cancelAll で走行中の
// claude update / git を殺す = Ctrl-C をブロックしてまで防いでいる当のものなので、
// 押させてはいけない選択肢を提示しないのが正しい。完成の事実は restartPending が保持する。
func TestRestartPromptDefersWhileBlockingOperation(t *testing.T) {
	// running() の各状態で同じ規律にする (どれも走行中の subprocess を殺す点で同じ)
	for _, tc := range []struct {
		name  string
		apply func(*browseModel)
	}{
		{"claude update 中", func(m *browseModel) { m.actModal.beginUpdate("claude") }},
		{"push 中", func(m *browseModel) { m.actModal.pushing = true }},
		{"pull 中", func(m *browseModel) { m.actModal.pulling = true }},
		// 🚨 確認待ち (y/N) も同じ。むしろこちらが危険だった: キーは確認モーダルが持つのに
		// 最前面が再起動ダイアログになり、「その他のキー: 後で」に従って押した y が push を
		// 実行した (実測)。無反応より悪い = 画面の指示どおりに押すと破壊的操作が走る。
		{"push 確認中", func(m *browseModel) { m.actModal.pushConfirm = true }},
		{"pull 確認中", func(m *browseModel) { m.actModal.pullConfirm = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
			tc.apply(m)
			m.restartPending = true

			if out := term.StripANSI(m.View().Content); strings.Contains(out, "新しいバージョンが利用可能です") {
				t.Errorf("actModal が出ているのに再起動ダイアログを重ねた:\n%s", out)
			}
			// 🚨 1 キーだけ押して見る: 確認待ちは 1 キーで解けるので、続けて押すと「解けた後の
			// ダイアログに答えた」ことになり、この分岐の主張と混ざる。
			// r はこのダイアログの実行キー = 一番危険なキーなので、これで代表させる。
			m.handleKey("r")
			if m.restartRequested {
				t.Errorf("actModal が出ている間の r で再起動してしまった (走行中の処理を殺す)")
			}
			if !m.restartPending {
				t.Error("actModal へ行ったキーで保留が消えた (完成を伝える機会が失われる)")
			}
		})
	}
}

// 🚨 実際に起きた事故そのものの回帰防止。push 確認 (y/N) 中に裏ビルドが完成して
// 再起動ダイアログが最前面へ重なると、キーの持ち主は確認モーダルのままなので、画面の
// 「その他のキー: 後で」に従って押した y が push を実行した (無反応より悪い: 画面の指示に
// 従うと破壊的操作が走る)。ダイアログを出さないことで「見えている選択肢 = 効く選択肢」を保つ。
func TestRestartPromptDoesNotShadowPushConfirm(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.actModal.pushConfirm = true
	m.restartPending = true

	out := term.StripANSI(m.View().Content)
	if strings.Contains(out, "r: 今すぐ再起動") {
		t.Fatalf("push 確認中に再起動ダイアログを重ねた (押したキーの行き先と表示が食い違う):\n%s", out)
	}
	if !strings.Contains(out, "push") {
		t.Fatalf("push 確認が見えていない (前提が崩れた):\n%s", out)
	}
}

// 走行中の処理が終われば、保留していたダイアログが出て答えられる。
func TestRestartPromptAppearsAfterOperationFinishes(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.actModal.beginUpdate("claude")
	m.restartPending = true

	// 更新中は更新中モーダルが見えている (ダイアログに覆われない = 効かない理由が画面にある)
	if out := term.StripANSI(m.View().Content); !strings.Contains(out, "完了まで終了できません") {
		t.Fatalf("更新中モーダルが見えない (ダイアログが覆っている):\n%s", out)
	}

	m.Update(updateMsg{target: "claude"}) // 更新が決着
	if out := term.StripANSI(m.View().Content); !strings.Contains(out, "新しいバージョンが利用可能です") {
		t.Fatalf("走行中の処理が終わっても保留していたダイアログが出ない:\n%s", out)
	}
	m.handleKey("r")
	if !m.restartRequested || !m.done {
		t.Errorf("出た後の r が効かない: restartRequested=%v done=%v", m.restartRequested, m.done)
	}
}

// r で確認なしに再起動 (ユーザー要望)。exec は main.go が行うので、ここでは印と終了を見る。
func TestRestartPromptKeys(t *testing.T) {
	t.Run("r で再起動を予約して終了", func(t *testing.T) {
		m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
		m.restartPending = true
		m.handleKey("r")
		if !m.restartRequested {
			t.Error("r で再起動が予約されない")
		}
		if !m.done {
			t.Error("r で終了していない (exec は終了後に main.go が行う)")
		}
		if m.restartPending {
			t.Error("ダイアログが残っている")
		}
	})
	// 🚨 r は issues viewer の再読込・job パネルの再実行にも割り当たっている。ダイアログが
	// 出ている間は 1 キーで必ず閉じ、r 以外では再起動しない ("再読込のつもりが再起動" を防ぐ)。
	for _, key := range []string{"j", "q", "esc", "i", "R"} {
		t.Run(key+" は再起動しない", func(t *testing.T) {
			m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
			m.restartPending = true
			m.handleKey(key)
			if m.restartRequested {
				t.Errorf("%q で再起動してしまった", key)
			}
			if m.restartPending {
				t.Errorf("%q でダイアログが閉じない", key)
			}
		})
	}
	// viewer は全画面で全キーを飲むが、ダイアログには答えられる (答えられないと再起動できない)
	t.Run("issues viewer を開いていても r が届く", func(t *testing.T) {
		m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
		m.handleKey("i")
		m.restartPending = true
		m.handleKey("r")
		if !m.restartRequested {
			t.Error("viewer 表示中に r が viewer の再読込へ吸われた")
		}
	})
}

// 「ビルド中」を伝えたときに、決着の観測を予約し忘れない。予約を落とすと、その後のビルド失敗が二度と知らされない
// (監視は失敗を検出する唯一の経路)。
func TestAutobuildSpawnNotifiesAndWatches(t *testing.T) {
	stubSelfExe(t, filepath.Join(t.TempDir(), "glogx"))
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.toast.Clear()
	clearTick(m) // single-flight で maybeTick が nil を返すと Batch の要素が減る
	_, cmd := m.Update(autobuildSpawnMsg{spawned: true})
	if !strings.Contains(m.toast.Text(), "ビルド中") {
		t.Fatalf("開始の通知が出ていない: %q", m.toast.Text())
	}
	if !m.autobuild.active {
		t.Fatal("開始を伝えただけで監視していない (失敗を拾えない)")
	}
	// maybeTick は 1 本なので、2 本以上あれば観測の予約も入っている (Batch は nil を捨てる)
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) < 2 {
		t.Fatalf("通知の tick と観測の予約が両方束ねられていない: ok=%v len=%d", ok, len(batch))
	}
}

// pull で自分のソースが更新されたら、その場で裏ビルドを始めて完成したら再起動を案内する
// (ユーザー要望 2026-08-05: glogx を手で起動し直す手間をなくす)。
//
// 🚨 「pull した repo が dotfiles か」は判定しない。shim の指紋比較は自分のソースディレクトリ
// だけを見るので、無関係な repo の pull では stale にならず何も起きない (判定を写経しない)。
func TestPullStartsAutobuildAndOffersRestart(t *testing.T) {
	var asked []string
	testenv.Restore(t, &spawnAutobuild)
	spawnAutobuild = func(exe string) bool { asked = append(asked, exe); return true }

	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.toast.Clear()
	m.actModal.pulling = true
	// 🚨 pullMsg の Batch をそのまま走らせる (配線ごと固定する)。deliverMsgs は Batch を
	// 再帰展開して match したものだけ Update へ渡すので、tick が状態を進めてしまうことはない。
	_, cmd := m.Update(pullMsg{})
	if cmd == nil {
		t.Fatal("pull 成功で Cmd が返らない")
	}
	deliverMsgs(m, cmd(), func(msg tea.Msg) bool {
		_, ok := msg.(autobuildSpawnMsg)
		return ok
	})

	if len(asked) != 1 {
		t.Fatalf("pull 成功で shim へ問い合わせていない (呼び出し %d 回)", len(asked))
	}
	if !m.autobuild.active {
		t.Fatal("ビルドを起動したのに監視を張っていない (完成を検出できない)")
	}
	if !strings.Contains(m.toast.Text(), "ビルド中") {
		t.Errorf("「ビルド中」を伝えていない: %q", m.toast.Text())
	}
	// 完成すれば通常の autobuildMsg 経路が再起動ダイアログを出す
	m.Update(autobuildMsg{result: autobuildInstalled})
	if !m.restartPending {
		t.Fatal("完成しても再起動を案内しない")
	}
	if out := term.StripANSI(m.View().Content); !strings.Contains(out, "新しいバージョンが利用可能です") {
		t.Fatalf("再起動ダイアログが画面に出ていない:\n%s", out)
	}
}

// pull で起こしたビルドの決着は、起こす直前からの変化で見分ける。すぐ終わっても見落とさず、起動した後に入っていた
// 別のビルドを、このビルドの完成と読まない。
func TestPullAutobuildSettlement(t *testing.T) {
	for _, c := range []struct {
		name  string
		build func(exe string)
		want  autobuildResult
	}{
		{"すぐ入った", func(exe string) { writeStamp(t, exe, time.Now().Add(time.Hour)) }, autobuildInstalled},
		{"まだ終わらない", func(exe string) { mkdir(t, filepath.Join(filepath.Dir(exe), autobuildLockDir)) }, autobuildRunning},
	} {
		t.Run(c.name, func(t *testing.T) {
			exe := filepath.Join(t.TempDir(), "glogx")
			writeStamp(t, exe, time.Now().Add(-2*time.Hour))
			stubSelfExe(t, exe)
			writeStamp(t, exe, time.Now().Add(-time.Hour)) // 起動した後に入った別のビルド
			testenv.Restore(t, &spawnAutobuild)
			spawnAutobuild = func(exe string) bool { c.build(exe); return true }

			m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
			m.Update(spawnAutobuildCmd()())
			if !m.autobuild.active {
				t.Fatal("前提: 監視していない")
			}
			if got := m.autobuild.observe().result; got != c.want {
				t.Errorf("決着 = %v, want %v", got, c.want)
			}
		})
	}
}

// ビルドが不要 (最新) なら何も起きない。shim が「起動しなかった」と答えた場合、監視も
// トーストも増やさない (無関係な repo を pull したときにここへ来る)。
func TestPullWithoutSourceChangeIsQuiet(t *testing.T) {
	testenv.Restore(t, &spawnAutobuild)
	spawnAutobuild = func(string) bool { return false }

	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.toast.Clear()
	m.Update(autobuildSpawnMsg{spawned: false})
	if m.autobuild.active {
		t.Error("ビルドを起動していないのに監視を張った (tick が増える)")
	}
	if m.toast.Visible() {
		t.Errorf("何も起きていないのにトーストを出した: %q", m.toast.Text())
	}
}

// 起動時に spawn された分をまだ監視中なら、pull で二重に問い合わせない
// (shim の lock で二重ビルドは起きないが、トーストが重複する)。
func TestPullDoesNotStackAutobuildWatch(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.autobuild = newAutobuildWatch("/some/dir/glogx", autobuildTimes{}, app.TimeNow())
	if cmd := m.autobuildAfterPull(); cmd != nil {
		t.Error("監視中なのに 2 本目の問い合わせを出した")
	}
}

// stubAutobuildCheck は、shim が裏で走らせる判定の代わりに、rc で終わる子を渡す (rc 0 = 裏のビルドを起こした)。
func stubAutobuildCheck(t *testing.T, rc int) {
	t.Helper()
	startAutobuildCheck(t, "exit "+strconv.Itoa(rc))
}

// startAutobuildCheck は script を判定の代わりの子として起こし、その pid を shim と同じ形で渡す (args は $1 から)。
func startAutobuildCheck(t *testing.T, script string, args ...string) {
	t.Helper()
	cmd := exec.Command("/bin/sh", append([]string{"-c", script, "sh"}, args...)...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Setenv(autobuildCheckEnv, strconv.Itoa(cmd.Process.Pid))
}

// startupAutobuildNotice は、起動時の判定の答えだけを受け取った画面を返す。
func startupAutobuildNotice(t *testing.T) *browseModel {
	t.Helper()
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.toast.Clear()
	m.Update(startupAutobuildCmd()())
	return m
}

// 裏のビルドが始まっていれば、CI の取得の有無によらず、起動時に「ビルド中」を出して決着を監視する。
func TestAutobuildNotifiesAtStartup(t *testing.T) {
	for _, fetching := range []bool{false, true} {
		t.Run(fmt.Sprintf("CI の取得中=%v", fetching), func(t *testing.T) {
			stubStartupCommands(t)
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			stubSelfExe(t, filepath.Join(t.TempDir(), "glogx"))
			stubAutobuildCheck(t, 0)
			m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
			m.toast.Clear()
			if fetching {
				m.fetch = func() tea.Msg { return nil }
				m.pendingFetches = 1
			}
			var spawned tea.Msg
			if !findMsg(m.Init(), func(msg tea.Msg) bool {
				_, ok := msg.(autobuildSpawnMsg)
				spawned = msg
				return ok
			}) {
				t.Fatal("裏のビルドが始まったのに、起動した画面へ届かない")
			}
			m.Update(spawned)
			// 🚨 「次回起動で反映」とは書かない: 完成したら再起動ダイアログを出すので、その場で反映できる。
			// ビルド中であることと、完成後に行動できることの両方が伝わっているか。
			testenv.ContainsAll(t, "文面", m.toast.Text(), "ビルド中", "再起動")
			if !m.autobuild.active {
				t.Error("開始を伝えただけで監視していない (失敗を拾えない)")
			}
		})
	}
}

// 起動時の知らせは多くても 1 枚。裏のビルドが始まっていれば、前の失敗記録が残っていても「ビルド中」だけを出す
// (その決着は監視が伝える)。始まっていなくて古ければ警告し、どちらでもなければ何も出さない。
func TestAutobuildStartupNotice(t *testing.T) {
	for _, c := range []struct {
		name     string
		rc       int
		stale    bool
		failed   bool   // 起動した後に、別の起動のビルドが失敗した
		want     string // 文面に入る語。"" は何も出さない
		watching bool
	}{
		{"始まった", 0, false, false, "ビルド中", true},
		{"始まった (前の失敗記録が残っている)", 0, true, false, "ビルド中", true},
		{"始まっていない・古い", 1, true, false, "古い版", false},
		{"始まっていない・別の起動のビルドが失敗した", 1, false, true, "古い版", false},
		{"始まっていない・新しい", 1, false, false, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			exe := staleWorkdir(t, c.stale)
			stubSelfExe(t, exe)
			if c.failed {
				writeStamp(t, filepath.Join(filepath.Dir(exe), autobuildFailedStamp), time.Now().Add(time.Hour))
			}
			stubAutobuildCheck(t, c.rc)
			m := startupAutobuildNotice(t)
			if m.toast.Visible() != (c.want != "") || !strings.Contains(m.toast.Text(), c.want) {
				t.Errorf("トースト = %q, want %q を含む", m.toast.Text(), c.want)
			}
			if n := len(m.toast.Entries()); n > 1 {
				t.Errorf("1 つの出来事に %d 枚積まれた: %+v", n, m.toast.Entries())
			}
			if m.autobuild.active != c.watching {
				t.Errorf("監視 = %v, want %v", m.autobuild.active, c.watching)
			}
		})
	}
}

// 裏のビルドが、始まったという知らせより先に決着しても見落とさない。別の起動のビルドが入れ違いに入ったときは、判定は新しいバイナリを
// 見て「起こしていない」と答えるが、動いているのは古い方なので同じように知らせる。
func TestAutobuildSettledBeforeStartupNotice(t *testing.T) {
	for _, c := range []struct {
		name    string
		rc      int
		settled string // 起動した後に書き換わったファイル
		want    autobuildResult
	}{
		{"起こしたビルドが入った", 0, "glogx", autobuildInstalled},
		{"起こしたビルドが失敗した", 0, autobuildFailedStamp, autobuildFailed},
		{"別の起動のビルドが入った", 1, "glogx", autobuildInstalled},
	} {
		t.Run(c.name, func(t *testing.T) {
			exe := staleWorkdir(t, false)
			stubSelfExe(t, exe)
			writeStamp(t, filepath.Join(filepath.Dir(exe), c.settled), time.Now().Add(time.Hour))
			stubAutobuildCheck(t, c.rc)
			m := startupAutobuildNotice(t)
			if !m.autobuild.active {
				t.Fatal("決着を見に行かない (古いバイナリで動いていることが伝わらない)")
			}
			if got := m.autobuild.observe().result; got != c.want {
				t.Errorf("決着 = %v, want %v", got, c.want)
			}
		})
	}
}

// 判定の答えを待っている間に別の起動のビルドが入っても、見落とさない。
func TestAutobuildInstalledWhileWaitingForCheck(t *testing.T) {
	exe := staleWorkdir(t, false)
	writeStamp(t, exe, time.Now().Add(-time.Hour))
	stubSelfExe(t, exe)
	// sleep-ok: window: 判定が走っている時間 (この間に差し替わる)
	startAutobuildCheck(t, `sleep 0.1; touch "$1"; exit 1`, exe)
	if m := startupAutobuildNotice(t); !m.autobuild.active {
		t.Error("待っている間に入ったビルドを見落とした (古いバイナリで動いていることが伝わらない)")
	}
}

// startedAtInit は、テストが差し替える前の startedTimes。
var startedAtInit = startedTimes

// 比べる元は起動したときに読む。読んでいないと、裏のビルドが無くても、起動のたびに差し替わったと読む。
func TestStartedTimesAreReadAtStart(t *testing.T) {
	if want := readAutobuildTimes(selfExePath()); want.bin.IsZero() || !startedAtInit.bin.Equal(want.bin) {
		t.Errorf("起動したときの値 = %v, want %v", startedAtInit.bin, want.bin)
	}
}

// 決着しないまま作っている側が居なくなったら、「ビルド中」を引っ込めて監視を終える。古いバイナリのまま残ったなら、それを伝える。
func TestAutobuildVanishedBuilderEndsWatch(t *testing.T) {
	for _, c := range []struct {
		name  string
		stale bool
		want  string // 文面に入る語。"" は何も出さない
	}{
		{"古いまま", true, "古い版"},
		{"新しい", false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			stubSelfExe(t, staleWorkdir(t, c.stale))
			stubAutobuildCheck(t, 0)
			m := startupAutobuildNotice(t)
			if !m.autobuild.active || !autobuildToastShown(m) {
				t.Fatal("前提: 「ビルド中」を出して監視していない")
			}
			_, cmd := m.Update(m.autobuild.observe())
			deliverMsgs(m, cmd(), func(msg tea.Msg) bool { _, ok := msg.(autobuildStaleMsg); return ok })
			if m.autobuild.active {
				t.Error("居ない相手を待ち続けている")
			}
			if (m.lastWarning != "") != (c.want != "") || !strings.Contains(m.lastWarning, c.want) {
				t.Errorf("警告 = %q, want %q を含む", m.lastWarning, c.want)
			}
			settleToasts(m)
			if autobuildToastShown(m) {
				t.Error("誰もビルドしていないのに「ビルド中」が残っている")
			}
		})
	}
}

// 判定の途中で死んだ子は「ビルドを起こした」に数えず、警告を残す。
func TestAutobuildCheckKilledIsNotSpawned(t *testing.T) {
	var warned []string
	oplog.StartTo(func(line string) { warned = append(warned, line) })
	t.Cleanup(func() { oplog.StartTo(nil) })
	cmd := exec.Command("/bin/sh", "-c", "kill -KILL $$")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if autobuildCheckSpawned(cmd.Process.Pid) {
		t.Error("シグナルで死んだ判定を、ビルドを起こしたと読んだ")
	}
	if len(warned) != 1 || !strings.Contains(warned[0], "killed") {
		t.Errorf("警告 = %q", warned)
	}
}

// shim が渡したものでない値では、ほかの処理が待つ子を横取りせず、警告を残して何も起こしていない扱いにする。
func TestAutobuildCheckIgnoresForeignPid(t *testing.T) {
	for _, v := range []string{"-1", "0", "x", "", strconv.Itoa(os.Getppid())} {
		t.Run(v, func(t *testing.T) {
			var warned []string
			oplog.StartTo(func(line string) { warned = append(warned, line) })
			t.Cleanup(func() { oplog.StartTo(nil) })
			other := exec.Command("/bin/sh", "-c", "exit 0")
			if err := other.Start(); err != nil {
				t.Fatal(err)
			}
			t.Setenv(autobuildCheckEnv, v)
			if autobuildCheckSpawned(takeAutobuildCheck()) {
				t.Error("ビルドを起こしたと読んだ")
			}
			if err := other.Wait(); err != nil {
				t.Errorf("ほかの子の終了を横取りした: %v", err)
			}
			if len(warned) != 1 {
				t.Errorf("警告 = %q, want 1 行", warned)
			}
		})
	}
}

// 受け取った合図は環境に残さない。残すと、再起動 (exec) の後の自分が、もう居ない子を待ちにいく。
func TestAutobuildCheckIsTakenOnce(t *testing.T) {
	stubAutobuildCheck(t, 0)
	if !autobuildCheckSpawned(takeAutobuildCheck()) {
		t.Fatal("前提: 判定の答えを受け取れていない")
	}
	if v, ok := os.LookupEnv(autobuildCheckEnv); ok {
		t.Errorf("合図が環境に残っている: %q", v)
	}
}
func TestAutobuildMsgShowsFailureToast(t *testing.T) {
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.toast.Clear()
	m.autobuild = autobuildWatch{active: true, until: app.TimeNow().Add(autobuildWatchTimeout)}

	m.Update(autobuildMsg{result: autobuildFailed})
	if !m.toast.Visible() || m.toast.OK() {
		t.Errorf("失敗通知が失敗色のトーストになっていない: visible=%v ok=%v", m.toast.Visible(), m.toast.OK())
	}
	if !strings.Contains(m.toast.Text(), ".autobuild.log") {
		t.Errorf("失敗の調べ方 (ログの場所) が文面に無い: %q", m.toast.Text())
	}
}

// 前回のビルドが失敗したまま再挑戦も止まっている状態は、起動時に警告として出す。
//
// 🚨 この経路が無いと完全に無言になる: backoff が効いているので裏のビルドは始まらず、監視も何も検出しない。
// 「新しいコードを書いたのに旧バイナリが動き続ける」ことに誰も気づけない (実例 2026-07-31: 13 分間 stale なバイナリで操作していた)。
func TestAutobuildStaleWarnsAtStartup(t *testing.T) {
	stubSelfExe(t, staleWorkdir(t, true))
	m := startupAutobuildNotice(t)
	if !m.toast.Visible() {
		t.Fatal("失敗が残っているのに起動時の警告が出ない")
	}
	if m.toast.OK() {
		t.Error("失敗の警告が成功色になっている")
	}
	// 文面は原因 (失敗記録 / 誰もビルドしていない) ではなく次の行動を出す。どちらの根拠でも
	// 復旧手順は同じで、理由はログにある。
	testenv.ContainsAll(t, "文面", m.toast.Text(), "古い版", "GO_AUTOBUILD_SYNC=1", ".autobuild.log")
	// w でコピーできるよう lastWarning にも残す (調べ方をユーザーが持ち出せる)
	if !strings.Contains(m.lastWarning, ".autobuild.log") {
		t.Errorf("lastWarning に残っていない: %q", m.lastWarning)
	}
}

// 失敗記録が無い / 記録より新しいバイナリが動いている場合は何も出さない (通常起動にノイズを
// 足さない)。後者は「失敗の後に手動 build で反映済み」の状態で、警告すると嘘になる。
func TestAutobuildStaleSilentWhenNotStale(t *testing.T) {
	fresh := filepath.Join(t.TempDir(), "glogx")
	writeStamp(t, fresh, time.Now())
	for _, c := range []struct{ name, exe string }{
		{"失敗記録が無い", fresh},
		{"失敗記録より新しいバイナリが動いている", staleWorkdir(t, false)},
	} {
		t.Run(c.name, func(t *testing.T) {
			stubSelfExe(t, c.exe)
			if m := startupAutobuildNotice(t); m.toast.Visible() {
				t.Errorf("通常起動で警告が出た: %q", m.toast.Text())
			}
		})
	}
}

// staleWorkdir は「失敗記録が自バイナリより新しい」(stale=true) / その逆 のディレクトリを作り、
// 自バイナリのパスを返す。
func staleWorkdir(t *testing.T, stale bool) string {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "glogx")
	stamp := filepath.Join(dir, autobuildFailedStamp)
	now := time.Now()
	if stale {
		writeStamp(t, exe, now.Add(-time.Hour))
		writeStamp(t, stamp, now)
	} else {
		writeStamp(t, stamp, now.Add(-time.Hour))
		writeStamp(t, exe, now)
	}
	return exe
}

// writeStamp は指定 mtime のファイルを作る (mtime 比較の基準を作るため)。
func writeStamp(t *testing.T, path string, mtime time.Time) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

// stubSelfExe は selfExePath を差し替える (自バイナリの位置を偽装して失敗記録を読ませる)。起動したのは今ということにする。
func stubSelfExe(t *testing.T, exe string) {
	t.Helper()
	testenv.Restore(t, &selfExePath)
	selfExePath = func() string { return exe }
	testenv.Restore(t, &startedTimes)
	startedTimes = readAutobuildTimes(exe)
}

// autobuildStaleBinary は失敗記録と自バイナリの前後関係だけで判定する (env に依存しない)。
func TestAutobuildStaleBinary(t *testing.T) {
	if !autobuildStaleBinary(staleWorkdir(t, true)) {
		t.Error("記録が新しいのに stale と判定されない")
	}
	if autobuildStaleBinary(staleWorkdir(t, false)) {
		t.Error("バイナリが新しいのに stale と判定された")
	}
	if autobuildStaleBinary(filepath.Join(t.TempDir(), "glogx")) {
		t.Error("失敗記録が無いのに stale と判定された")
	}
	if autobuildStaleBinary("") {
		t.Error("パス不明 (os.Executable 失敗) で stale と判定された")
	}
}

// ソースが自バイナリより新しい = 誰もビルドしていない、も stale の根拠にする。
//
// 🚨 これが無いと無言で旧版に固定される経路が残る: lock 残留で shim が
// 「他がビルド中」と誤認する / 同期ツールでソースの mtime が巻き戻り shim の -nt が偽になる /
// shim を経ずバイナリを直接起動する。失敗記録はどれでも作られない。
func TestAutobuildStaleFromNewerSources(t *testing.T) {
	old, now := time.Now().Add(-time.Hour), time.Now()
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, dir string)
		want  bool
	}{
		{"直下の .go が新しい", func(t *testing.T, dir string) {
			writeStamp(t, filepath.Join(dir, "main.go"), now)
		}, true},
		{"サブパッケージの .go が新しい", func(t *testing.T, dir string) {
			mkdir(t, filepath.Join(dir, "issues"))
			writeStamp(t, filepath.Join(dir, "issues", "parse.go"), now)
		}, true},
		{"go.sum が新しい", func(t *testing.T, dir string) {
			writeStamp(t, filepath.Join(dir, "go.sum"), now)
		}, true},
		{"ソースが古い (通常の起動)", func(t *testing.T, dir string) {
			writeStamp(t, filepath.Join(dir, "main.go"), old)
		}, false},
		{"新しいのはテストだけ (go build の入力ではない)", func(t *testing.T, dir string) {
			writeStamp(t, filepath.Join(dir, "main_test.go"), now)
		}, false},
		{"新しいのは .go 以外", func(t *testing.T, dir string) {
			writeStamp(t, filepath.Join(dir, "README.md"), now)
		}, false},
		{"サブモジュールの go.mod (shim も直下しか見ない)", func(t *testing.T, dir string) {
			mkdir(t, filepath.Join(dir, "tools", "probe"))
			writeStamp(t, filepath.Join(dir, "tools", "probe", "go.mod"), now)
		}, false},
		{"dot ディレクトリの中 (shim の ** も辿らない)", func(t *testing.T, dir string) {
			mkdir(t, filepath.Join(dir, ".git"))
			writeStamp(t, filepath.Join(dir, ".git", "hook.go"), now)
		}, false},
		{"ビルド中 (lock がある) は黙る", func(t *testing.T, dir string) {
			writeStamp(t, filepath.Join(dir, "main.go"), now)
			mkdir(t, filepath.Join(dir, autobuildLockDir))
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, "glogx")
			writeStamp(t, filepath.Join(dir, "go.mod"), old) // ソース木の印
			writeStamp(t, exe, old.Add(time.Minute))         // バイナリは go.mod より後・now より前
			c.setup(t, dir)
			if got := autobuildStaleBinary(exe); got != c.want {
				t.Errorf("stale = %v, want %v", got, c.want)
			}
		})
	}
}

// ソース木の外 (go.mod が隣に無い) では判定しない。配布・コピーされたバイナリや、テストバイナリの
// 一時ディレクトリで「古い」と言い出さないため。
func TestAutobuildStaleSilentOutsideSourceTree(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "glogx")
	writeStamp(t, exe, time.Now().Add(-time.Hour))
	writeStamp(t, filepath.Join(dir, "main.go"), time.Now()) // go.mod は作らない
	if autobuildStaleBinary(exe) {
		t.Error("ソース木の外で stale と判定された")
	}
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

// 「古い版で動いています」に、動いている版の手がかりを添える。
// 🚨 判定には使わない (tree hash はコミット済みしか見ないので「今より古いか」は言えない)。
// ここで言えるのは「どの版か」だけで、追う人が git show で辿れれば足りる。
func TestAutobuildRunningRev(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "glogx")

	if got := autobuildRunningRev(exe); got != "" {
		t.Fatalf("記録が無いのに何か言った: %q", got)
	}
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, autobuildRevStamp), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("88a4e09ede06805e5cb6403eb2c17cee621b9edb\n")
	if got := autobuildRunningRev(exe); !strings.Contains(got, "88a4e09ede06") {
		t.Fatalf("tree hash が出ない: %q", got)
	}
	if got := autobuildRunningRev(exe); strings.Contains(got, "805e5cb6403") {
		t.Fatalf("短縮していない (トーストが長くなる): %q", got)
	}
	// 未コミットから作った版はそう言う (同じ tree hash でも中身が違いうるため)
	write("88a4e09ede06805e5cb6403eb2c17cee621b9edb +dirty\n")
	if got := autobuildRunningRev(exe); !strings.Contains(got, "+dirty") {
		t.Fatalf("+dirty が落ちている: %q", got)
	}
	write("   \n")
	if got := autobuildRunningRev(exe); got != "" {
		t.Fatalf("空の記録で何か言った: %q", got)
	}
}

// go.mod の replace 先 (相対パス) のソースが新しければ stale (glogx → ../doctor の形。
// 取り込み先だけを直しても src_dir の下は変わらないので、ここを見ないと shim と glogx の両方が黙る)。
func TestAutobuildSourcesNewerSeesReplaceTargets(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "glogx")
	shared := filepath.Join(root, "shared")
	if err := os.MkdirAll(filepath.Join(shared, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	binAt := now.Add(-time.Hour)
	writeStamp(t, filepath.Join(dir, "main.go"), now.Add(-2*time.Hour))
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module glogx\n\nrequire shared v0.0.0\n\nreplace (\n\tshared => ../shared\n)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, "go.mod"), binAt.Add(-time.Hour), binAt.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	writeStamp(t, filepath.Join(shared, "pkg", "p.go"), now.Add(-2*time.Hour))
	if autobuildSourcesNewer(dir, binAt) {
		t.Fatal("何も新しくないのに stale")
	}
	writeStamp(t, filepath.Join(shared, "pkg", "p.go"), now)
	if !autobuildSourcesNewer(dir, binAt) {
		t.Fatal("replace 先の変更を見ていない")
	}
	writeStamp(t, filepath.Join(shared, "pkg", "p.go"), now.Add(-2*time.Hour))
	writeStamp(t, filepath.Join(shared, "pkg", "p_test.go"), now)
	if autobuildSourcesNewer(dir, binAt) {
		t.Fatal("replace 先の *_test.go で stale になった")
	}
	if got := autobuildReplaceDirs(dir); len(got) != 1 || got[0] != shared {
		t.Fatalf("replace 先の解決: %v", got)
	}
}

// go.mod の書きかけ (`=>` で終わる行) やコメントアウトした replace で、起動経路の走査が panic しない / 拾わない。
func TestAutobuildReplaceDirsToleratesPartialAndCommentedLines(t *testing.T) {
	dir := t.TempDir()
	mod := "module x\n\n// replace c => ../commented\nreplace a => ../a // ローカルの a\nreplace b =>\nreplace (\n\td => ../d\n)\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	got := autobuildReplaceDirs(dir)
	want := []string{filepath.Clean(filepath.Join(dir, "../a")), filepath.Clean(filepath.Join(dir, "../d"))}
	if !slices.Equal(got, want) {
		t.Errorf("autobuildReplaceDirs = %v, want %v", got, want)
	}
}

// settleToasts はトーストのアニメを止まるまで進め、静止明けのタイマーもその場で Update へ戻す。
// Hold で引っ込む枚はこれで消え、留めた枚だけが残る。
func settleToasts(m *browseModel) {
	for guard := 0; guard < 500 && m.toast.Visible(); guard++ {
		timers := m.toast.Advance()
		for _, tm := range timers {
			m.Update(tm.Msg)
		}
		if len(timers) == 0 && !m.toast.Animating() {
			return
		}
	}
}

func autobuildToastShown(m *browseModel) bool {
	for _, e := range m.toast.Entries() {
		if strings.Contains(e.Text, "ビルド中") {
			return true
		}
	}
	return false
}

func startAutobuildForToast(t *testing.T) *browseModel {
	t.Helper()
	stubSelfExe(t, filepath.Join(t.TempDir(), "glogx"))
	m := newTestBrowse(t, 1, map[string]gitdata.CIState{}, nil)
	m.toast.Clear()
	m.Update(autobuildSpawnMsg{spawned: true})
	settleToasts(m)
	if !autobuildToastShown(m) {
		t.Fatal("「ビルド中」トーストが Hold で引っ込んだ (再起動ダイアログまで間が空く)")
	}
	return m
}

// 「ビルド中」は再起動ダイアログが出るまで留まり、出たら引っ込む (ユーザー要望 2026-11-09)。
func TestAutobuildToastStaysUntilRestartPrompt(t *testing.T) {
	m := startAutobuildForToast(t)
	m.Update(autobuildMsg{result: autobuildInstalled})
	if !m.restartPromptVisible() {
		t.Fatal("前提: ダイアログが出ていない")
	}
	settleToasts(m)
	if autobuildToastShown(m) {
		t.Error("ダイアログが出たのに「ビルド中」が残っている")
	}
}

// 完成してもダイアログが止められている間 (claude update 中) は留め、ダイアログが出たら引っ込む。
func TestAutobuildToastStaysWhilePromptDeferred(t *testing.T) {
	m := startAutobuildForToast(t)
	m.actModal.beginUpdate("claude")
	m.Update(autobuildMsg{result: autobuildInstalled})
	settleToasts(m)
	if !autobuildToastShown(m) {
		t.Fatal("ダイアログが出る前に「ビルド中」が引っ込んだ")
	}
	m.Update(updateMsg{target: "claude"})
	settleToasts(m)
	if !m.restartPromptVisible() || autobuildToastShown(m) {
		t.Errorf("update の決着後: prompt=%v building=%v", m.restartPromptVisible(), autobuildToastShown(m))
	}
}

// ダイアログが出ない決着 (失敗・期限切れ) でも留めたままにしない。
func TestAutobuildToastReleasedWithoutPrompt(t *testing.T) {
	t.Run("失敗", func(t *testing.T) {
		m := startAutobuildForToast(t)
		m.Update(autobuildMsg{result: autobuildFailed})
		settleToasts(m)
		if autobuildToastShown(m) {
			t.Error("失敗したのに「ビルド中」が残っている")
		}
	})
	t.Run("期限切れ", func(t *testing.T) {
		m := startAutobuildForToast(t)
		m.autobuild.until = app.TimeNow().Add(-time.Second)
		m.Update(autobuildMsg{result: autobuildRunning})
		settleToasts(m)
		if autobuildToastShown(m) {
			t.Error("監視を諦めたのに「ビルド中」が残っている")
		}
	})
}

// pull 中に 1 本目が完成し (ダイアログは pull の後に出る)、pull の後に 2 本目のビルドが始まったとき、
// 2 本目の「ビルド中」は 1 本目のダイアログが出ていても、2 本目の決着まで留まる。
func TestAutobuildToastOfSecondBuildStaysWhileFirstPromptShown(t *testing.T) {
	testenv.Restore(t, &spawnAutobuild)
	spawnAutobuild = func(string) bool { return true }
	m := startAutobuildForToast(t)
	m.actModal.pulling = true
	m.Update(autobuildMsg{result: autobuildInstalled})
	_, cmd := m.Update(pullMsg{})
	deliverMsgs(m, cmd(), func(msg tea.Msg) bool {
		_, ok := msg.(autobuildSpawnMsg)
		return ok
	})
	if !m.autobuild.active || !m.restartPromptVisible() {
		t.Fatalf("前提: 2 本目の監視とダイアログ: active=%v prompt=%v", m.autobuild.active, m.restartPromptVisible())
	}
	settleToasts(m)
	if !autobuildToastShown(m) {
		t.Fatal("2 本目のビルド中なのに「ビルド中」が引っ込んだ")
	}
	m.Update(autobuildMsg{result: autobuildInstalled})
	settleToasts(m)
	if autobuildToastShown(m) {
		t.Error("2 本目の完成でダイアログが出ているのに「ビルド中」が残っている")
	}
}
