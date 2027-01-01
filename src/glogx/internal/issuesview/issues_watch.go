package issuesview

// issues viewer を開いている間だけ issue ファイルの変化を見張り、別プロセス (Claude Code /
// 別ターミナルの $EDITOR / git pull) の編集をその場で反映する。
//
// 反映の機構は既にある (reloadAfterEdit)。ここが足すのは「変わったと気づく」ことだけ。
//
// 方式は「イベントで起こし、指紋で判定する」:
//
//   - fsnotify (Linux=inotify / macOS=kqueue) のイベントで起こす。定期 wakeup が消え、反応も速い
//   - 🚨 イベントは真偽の正本にしない。1 回の保存で Create/Rename/Write が連続する・エディタの
//     tmp+rename で watch 対象の inode が入れ替わる・NFS で無音になる、と嘘をつくため。起こされたら
//     必ず指紋 (mtime + サイズ) を取り直し、本当に変わったときだけ読む
//   - 保険として低頻度 (30s) のポーリングも回す。イベントを取りこぼしても必ず追いつく。
//     fsnotify を作れない環境ではこれが唯一の経路になるので、その場合だけ周期を上げる
//
// 🚨 フレーム tick (spinnerActive) に混ぜない: 混ぜると viewer を開いている間ずっと 12.5fps で
// 起きることになり、「動くものがある間だけ tick を回す」という glogx の設計を崩す。autobuildWatch と
// 同じく、自分の周期で自己再アームする独立チェーンにして viewer を閉じたら止める。

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"glogx/internal/app"
	"glogx/internal/fswatch"
	"glogx/issues"

	tea "charm.land/bubbletea/v2"
)

const (
	// issuesWatchDebounce はイベントのバーストを畳む時間 (静まるまで吸ってから 1 回だけ測る)。
	issuesWatchDebounce = 200 * time.Millisecond
	// issuesWatchIdlePoll はイベントの取りこぼしに備えた保険の周期。
	issuesWatchIdlePoll = 30 * time.Second
	// issuesWatchBlindPoll は fsnotify を作れなかったときの周期 (イベントが来ないので唯一の経路)。
	issuesWatchBlindPoll = time.Second
	// issuesWatchVerifyPoll は「変化を見つけた後」の確認周期。安定の確認と、反映を保留した
	// (URL ピッカー・引き出しのアニメ) 後の再挑戦を兼ねる。
	issuesWatchVerifyPoll = 300 * time.Millisecond
)

// issuesWatchMsg は 1 回分の観測結果 (指紋)。計算は Cmd の goroutine 側で行う。
// closed は「イベントの経路が閉じた」(viewer を閉じた / watcher が死んだ)。
type IssuesWatchMsg struct {
	fp     string
	closed bool
	// fromEvent は発行元がイベント経路か (false = 保険のポーリング)。🚨 受け取り側は「届けた
	// チェーンの札だけ」を降ろすのにこれを使う。両方降ろすと、まだ w.Events でブロックしている
	// goroutine が居るのに evArmed が false になり、single-flight をすり抜けて 2 本目が張られる
	// (観測 1 回につき goroutine が 1 本ずつ積み上がる)。
	fromEvent bool
	// opened は発行元が最初の登録 (startWatch) か。watcher は登録を終えた watcher (作れなければ nil)。
	opened  bool
	watcher fswatch.DirWatcher
	// verify は発行元が安定の確認 (verifyCmd) か。降ろす札はイベント・ポーリングのどちらでもなく verifyArmed。
	verify bool
	// expect は確認を予約した時点で安定待ちだった指紋 (確認の観測だけが持つ)。
	expect string
	// gen は観測を発行した世代。閉じ → 開き直しで増える (stopWatch)。🚨 これが無いと、閉じる前に
	// 張った古いチェーンの closed が、開き直して作った**新しい** watcher を閉じてしまう
	// (以降イベントが来ずポーリングだけに縮退する。無音ではないが即時性を静かに失う)。
	gen int
}

// issuesWatch は見張りの状態。zero value は「見張っていない」。
type issuesWatch struct {
	// fswatch.Chain は watcher・世代・2 本のチェーンの札 (internal/fswatch/chain.go)。世代は閉じるたびに増え、
	// 古いチェーンの観測を弾く。
	// 🚨 「Add 済み」を自前で覚えて skip しないこと。fsnotify の watch は**ディレクトリが
	// 消えると黙って失われる**ので、印だけが残って二度と Add されない状態になる (実測
	// 2026-08-21: 実 repo で git switch により issues/done が消えて戻ると、同一 viewer
	// セッション中は done/ 内の変更が恒久的に無音。手動の取り直し 3 回でも復帰せず、
	// 指紋ポーリング 30s も done/ の未知の新規ファイルは見ないので代替にならない)。
	// Add は冪等 (同一パスの重複配送は起きないことを実測) なので、毎回無条件に Add する。
	fswatch.Chain

	seen    string // 反映済みの指紋 ("" = 次の観測を基準にする)
	pending string // 変化を検出したが、書きかけを避けるため安定を待っている指紋
	// verifyArmed は安定の確認を予約済みか。🚨 確認を保険のポーリングの周期を縮める形で兼ねさせない:
	// 平常時はポーリングが 30s 先で予約済みで、PollCmd は二重に張らないので、縮めた周期は次の 30s まで使われない。
	verifyArmed bool
}

// watchCmd は次の観測を予約する (イベント待ち + 保険のポーリング + 安定待ちの間だけの確認)。viewer を閉じている /
// 既に張っているチェーンは nil を返して増やさない。
//
// 観測対象のパスは値で捕捉する: Issue はポインタで共有されるので、goroutine から構造体を読むと
// View 側の読み取りと競合する (scanCmd と同じ規律)。
func (v *IssuesView) watchCmd() tea.Cmd { return tea.Batch(v.eventCmd(), v.pollCmd(), v.verifyCmd()) }

// startWatch は監視対象のディレクトリを fsnotify へ登録する (スキャン結果が届くたびに呼ぶ)。
//
// fsnotify は再帰しないので、issue ディレクトリと「issue ファイルが実際に居るサブディレクトリ」
// (done/ pending/ とサブグループ) を個別に Add する。予約名の状態ディレクトリ・epic/・全 group dir は
// 空でも登録する。新しいサブディレクトリの作成は親のイベントとして飛び、取り直し → ここで Add されて
// 追従する (予約外の名前は md が入ってからの取り直しで初めて Add される。spec §5)。
// watcher を作れない環境 (fd 上限・未対応 platform) ではログに残してポーリングだけに縮退する。
//
// 最初の登録は issue のファイル数だけ open が走るので、戻り値の Cmd (Update の外) で行う。登録を終えたら指紋を測って届ける:
// 走査が基準を取ってから登録が終わるまでの編集はイベントにならず、測らないと保険のポーリングまで気づかない。
func (v *IssuesView) startWatch() tea.Cmd {
	if !v.shown {
		return nil
	}
	if v.watch.W != nil {
		v.addWatchDirs()
		return nil
	}
	return v.watch.OpenCmd(func() ([]string, func(fswatch.DirWatcher) tea.Msg) {
		gen := v.watch.Gen
		dirs, paths := v.watchTargets()
		return dirs, func(w fswatch.DirWatcher) tea.Msg {
			return IssuesWatchMsg{fp: issuesFingerprint(dirs, paths), opened: true, watcher: w, gen: gen}
		}
	})
}

// addWatchDirs は今の対象を全部 watcher へ Add する。失敗しても次の取り直しで再挑戦する (消えたディレクトリ等)。成功しても
// 印を残さない = 消えて戻ったディレクトリが再び watch される (issuesWatch のフィールドコメント参照)。
func (v *IssuesView) addWatchDirs() {
	for _, dir := range v.watchDirs() {
		v.watch.Add(dir)
	}
}

// stopWatch は watcher を閉じて状態を畳む (fd を残さない)。世代を 1 つ進めて、閉じる前に
// 張ってあったチェーンの観測が開き直した後の状態へ効かないようにする。
func (v *IssuesView) StopWatch() {
	v.watch = issuesWatch{Chain: v.watch.Advance()}
}

// watchDirs は fsnotify へ Add するディレクトリ (issue ディレクトリ + ファイルが居るサブ + epic/ と
// 全 group dir)。空の group dir も含めるのは、そこへ最初の issue が置かれた変化を拾うため。
func (v *IssuesView) watchDirs() []string {
	dirs, _ := v.watchTargets()
	return dirs
}

// eventCmd は fsnotify のイベントを 1 回待ち、バーストを畳んでから指紋を取る。
//
// ブロックする Cmd にするのは、外から Msg を送る口 (Program ハンドル) を持たずに済むため
// (bubbletea では Cmd の goroutine で待つのが定石)。viewer を閉じると watcher が Close され、
// チャネルが閉じてこの Cmd も終わる。
func (v *IssuesView) eventCmd() tea.Cmd {
	if !v.shown {
		return nil
	}
	return v.watch.EventCmd(issuesWatchDebounce, func() func(bool) tea.Msg {
		gen := v.watch.Gen
		dirs, paths := v.watchTargets()
		return func(closed bool) tea.Msg {
			if closed {
				return IssuesWatchMsg{closed: true, fromEvent: true, gen: gen}
			}
			return IssuesWatchMsg{fp: issuesFingerprint(dirs, paths), fromEvent: true, gen: gen}
		}
	})
}

// pollCmd は保険のポーリング。イベントを取りこぼしても必ず追いつく。
func (v *IssuesView) pollCmd() tea.Cmd {
	if !v.shown {
		return nil
	}
	return v.watch.PollCmd(v.pollInterval(), func() func() tea.Msg {
		gen := v.watch.Gen
		dirs, paths := v.watchTargets()
		return func() tea.Msg { return IssuesWatchMsg{fp: issuesFingerprint(dirs, paths), gen: gen} }
	})
}

// verifyCmd は変化を見つけた後の確認 (安定待ち・反映の保留の再挑戦)。安定待ちの指紋がある間だけ、1 本だけ張る。
func (v *IssuesView) verifyCmd() tea.Cmd {
	if !v.shown || v.watch.pending == "" || v.watch.verifyArmed {
		return nil
	}
	v.watch.verifyArmed = true
	gen, expect := v.watch.Gen, v.watch.pending
	dirs, paths := v.watchTargets()
	return tea.Tick(issuesWatchVerifyPoll, func(time.Time) tea.Msg {
		return IssuesWatchMsg{fp: issuesFingerprint(dirs, paths), verify: true, expect: expect, gen: gen}
	})
}

// pollInterval は保険の周期。イベントが来ない環境 (watcher を作れなかった) では唯一の経路になるので上げる。
func (v *IssuesView) pollInterval() time.Duration {
	if v.watch.W == nil {
		return issuesWatchBlindPoll
	}
	return issuesWatchIdlePoll
}

// watchTargets は指紋の対象を値のコピーで返す (goroutine へ渡すため)。
func (v *IssuesView) watchTargets() (dirs, paths []string) {
	return issuesWatchDirs(v.dirs, v.all), issuesWatchPaths(v.all)
}

// issuesWatchDirs は scanIssues と watchTargets が共有するディレクトリ集合を作る。epic の group
// は空でも含めるので、まだ issue が 1 件もない group の最初のファイル作成を検出できる。
func issuesWatchDirs(baseDirs []string, all []*issues.Issue) []string {
	seen := make(map[string]bool, len(baseDirs)+len(all)+4)
	out := make([]string, 0, len(baseDirs)+len(all)+4)
	add := func(dir string) {
		if dir != "" && !seen[dir] {
			seen[dir] = true
			out = append(out, dir)
		}
	}
	for _, dir := range baseDirs {
		add(dir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		// 状態ディレクトリ (done/ pending/ waiting/ next/ …) は空でも見張る。issue のパスからしか
		// 足さないと、空の waiting/ へ新規作成した最初の md を取りこぼす。next/ は目印
		// (symlink) だけが置かれる場所で issue の Path を持たないので、なおさらここで足す。
		// 名前は走査と同じ表 (issues.IsStatusDir) で決める。symlink のディレクトリは IsDir が偽なので入らない
		epicName := ""
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if issues.IsStatusDir(e.Name()) {
				add(filepath.Join(dir, e.Name()))
			}
			if epicName == "" && strings.EqualFold(e.Name(), issues.EpicDirName) {
				epicName = e.Name()
			}
		}
		if epicName == "" {
			continue
		}
		epic := filepath.Join(dir, epicName)
		add(epic)
		entries, err = os.ReadDir(epic)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() && e.Type()&os.ModeSymlink == 0 {
				groupDir := filepath.Join(epic, e.Name())
				add(groupDir)
				// next/ (および規約上迷子になる done/pending/) が先に作られて
				// 空でも、そこへ最初の md が入ったことを拾う。groupDir 自体は
				// non-recursive watcher なので、子ディレクトリも直接見張る。
				groupEntries, groupErr := os.ReadDir(groupDir)
				if groupErr != nil {
					continue
				}
				for _, child := range groupEntries {
					if !child.IsDir() || child.Type()&os.ModeSymlink != 0 {
						continue
					}
					if _, ok := issues.EpicChildStatus(child.Name()); ok {
						add(filepath.Join(groupDir, child.Name()))
					}
				}
			}
		}
	}
	for _, iss := range all {
		add(filepath.Dir(iss.Path))
	}
	return out
}

// issuesWatchPaths は指紋の対象ファイルを組み立てる。
//
// 🚨 スキャン側 (基準を取る scanIssues) と観測側 (変化を見る watchTargets) で必ず同じ集合を
// 作ること。食い違うと、取り直すたびに基準が集合 A・観測が集合 B で決まって永久に一致せず、
// 何も変わっていないのに観測のたびに取り直しが回り続ける (取り直しがまた基準を作るので止まらない)。
//
// 開いている本文を個別に足さないのはそのため: パスは v.all に含まれており、二重に入れると
// スキャン側 (v.open を知らない) と食い違う。ファイルごと消えた場合の再生成はディレクトリの
// mtime で拾える。
func issuesWatchPaths(all []*issues.Issue) []string {
	paths := make([]string, 0, len(all))
	for _, iss := range all {
		paths = append(paths, iss.Path)
	}
	return paths
}

// handleWatch は観測結果を受けて、必要なら取り直しの Cmd を返す (常に次の観測を予約する)。
//
// 変化を検出したら、issuesWatchVerifyPoll 後の確認でも同じ指紋のときだけ読む = 書きかけのファイルを掴まない。エディタの
// tmp+rename なら atomic だが、`>>` で追記するツール (シェルスクリプト・ログ追記) もあるため。
// 🚨 安定を認めるのは、その指紋を待つために予約した確認だけにする。どの観測でも「pending と同じなら安定」とすると、
// 別の経路が pending を置いた数 ms 後に届いた観測が、間隔を空けずに安定と認める。
func (v *IssuesView) HandleWatch(msg IssuesWatchMsg) tea.Cmd {
	if msg.gen != v.watch.Gen {
		if msg.watcher != nil {
			_ = msg.watcher.Close() // 登録している間に見張りを閉じた。引き取る相手がいない
		}
		return nil // 閉じる前に張った古いチェーンの観測 (札も触らない)
	}
	if msg.closed {
		if !v.shown {
			v.StopWatch()
			return nil
		}
		// watcher が死んだ (fd 回収・NFS 等)。閉じてポーリングだけで続ける (無音にはしない)。
		// 世代は進めない: 指紋は goroutine の中で測り終えて届くので、捨てるべき飛行中の測定が無く、
		// 旧世代のポーリングもそのまま有効 (git log の見張りは測定を後段に持つので進める。gitlog_watch.go)
		v.watch.DropDeadWatcher(false)
		return v.watchCmd()
	}
	// 指紋つきの観測は最初の登録・イベント・ポーリング・確認の 4 経路から来る。降ろすのは届けたチェーンの札だけ
	// (理由は fswatch.Chain.Release。平常時のポーリングは 30s 周期なので、両方降ろすと viewer を
	// 開きっぱなしにするだけで goroutine が増え続ける)
	switch {
	case msg.opened:
		if v.watch.Adopt(msg.watcher) {
			v.addWatchDirs() // 登録している間に届いた取り直しで増えた対象を足す
		}
	case msg.verify:
		v.watch.verifyArmed = false
	default:
		v.watch.Release(msg.fromEvent)
	}
	if !v.shown {
		v.StopWatch() // 閉じたら watcher ごと畳む (fd を残さない)
		return nil
	}
	switch {
	case v.watch.seen == "":
		// 基準がまだ無い = スキャン結果より先に観測が届いた (初回スキャン中) / スキャンが
		// 失敗した。通常はスキャン自身が基準を持ってくる (receive) のでここは通らない。
		v.watch.seen = msg.fp
	case msg.fp == v.watch.seen:
		v.watch.pending = "" // 変化なし (安定待ちだったものが元へ戻った場合も含む)
	case !msg.verify || msg.expect != msg.fp || msg.fp != v.watch.pending:
		v.watch.pending = msg.fp // 変化を検出。安定を確かめるまで読まない
	case v.reloadDeferred():
		// 指紋は安定したが今は読めない (下記)。pending を保って次の周期で再挑戦する
	default:
		v.watch.seen, v.watch.pending = msg.fp, ""
		return tea.Batch(v.ReloadAfterEdit(), v.watchCmd())
	}
	return v.watchCmd()
}

// reloadDeferred は「変化に気づいたが今は反映しない」状態か。
//
//   - URL ピッカーは本文の URL 集合を握っているので、下から差し替えると選択が別 URL に化ける
//   - 引き出しの開閉アニメ中は、着地までレイアウトが動いている
//
// どちらも終われば、確認 (verifyCmd) の次の周期で反映される。
func (v *IssuesView) reloadDeferred() bool {
	return v.urlPick.active || v.drawer.animating(app.TimeNow())
}

// issuesFingerprint は監視対象の状態を 1 本の文字列にする。
//
// ディレクトリは mtime だけ (ファイルの追加・削除・done/ への移動で動く)。🚨 ディレクトリの mtime
// では本文の書き換えを検出できない (create/delete/rename でしか動かない) ので、ファイルは
// mtime + サイズまで見る。ハッシュにしないのは、比較しかしないので生の文字列で足りるため。
func issuesFingerprint(dirs, paths []string) string {
	var b strings.Builder
	b.Grow(len(dirs)*32 + len(paths)*48)
	for _, dir := range dirs {
		b.WriteString(dir)
		b.WriteByte(':')
		if st, err := os.Stat(dir); err == nil {
			b.WriteString(strconv.FormatInt(st.ModTime().UnixNano(), 10))
		}
		b.WriteByte('\n')
		if strings.EqualFold(filepath.Base(filepath.Clean(dir)), issues.EpicDirName) {
			b.WriteString(dir)
			b.WriteString(":entries:")
			if entries, err := os.ReadDir(dir); err == nil {
				for _, entry := range entries {
					b.WriteString(entry.Name())
					if entry.IsDir() {
						b.WriteString("/")
					}
					b.WriteByte('\x00')
				}
			}
			b.WriteByte('\n')
		}
	}
	for _, path := range paths {
		b.WriteString(path)
		b.WriteByte(':')
		if st, err := os.Stat(path); err == nil {
			b.WriteString(strconv.FormatInt(st.ModTime().UnixNano(), 10))
			b.WriteByte(':')
			b.WriteString(strconv.FormatInt(st.Size(), 10))
		}
		b.WriteByte('\n')
	}
	return b.String()
}
