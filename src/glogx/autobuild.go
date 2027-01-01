package main

// バックグラウンド再ビルドの決着を監視してトーストで知らせる。
//
// bin/lib/go_autobuild.zsh の --async-check は、旧バイナリで即 exec し、ビルドが要るかの判定もビルドも裏で行う
// (popup に待ちを見せないため)。この結果、走っている glogx からは
//   1. 新版が入った = 次回起動で反映される
//   2. ビルドが失敗して .autobuild.failed が置かれた = ソースを直すまで旧版に固定される
// のどちらも無言だった。2 は特に危険で、気づかないまま旧版を使い続ける (ログは
// src/glogx/.autobuild.log に出るが誰も見ない)。両方をトーストにする。
//
// 監視は、裏でビルドが始まったと分かったとき (autobuildSpawnMsg) だけ回し、決着を通知するか、作っている側が居なくなったら止める。
// 常時ポーリングにしないのは、glogx の tick が「動くものがある間だけ回す」設計
// (spinnerActive / maybeTick) で、通常起動に恒久 wakeup を足さないため。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"oplog"
	"subproc"
)

const (
	// autobuildCheckEnv は、shim が裏で走らせている判定の子の pid を受け取る env 名。
	// 対になる export は bin/lib/go_autobuild.zsh (--async-check)。名前を変えるなら両方直すこと。
	autobuildCheckEnv = "GO_AUTOBUILD_CHECK_PID"
	// autobuildFailedStamp はビルド失敗の記録ファイル名 (go_autobuild.zsh が書く)。
	// 🚨 中身 (失敗した入力の指紋) はここでは読まない。使うのは存在と mtime だけ。
	autobuildFailedStamp = ".autobuild.failed"
	// autobuildRevStamp はビルド元の tree hash の記録 (go_autobuild.zsh が書く。診断用)。
	// これがあると「古い版で動いています」に「どの版が動いているか」を添えられる。
	// 🚨 stale の判定には使わない (判定は shim 側の指紋。理由は go_autobuild.zsh の doc)。
	autobuildRevStamp = ".autobuild.rev"
	// autobuildLockDir はビルド中を示す lock ディレクトリ名 (go_autobuild.zsh が mkdir する)。
	// autobuildFailedStamp と同じく shim との取り決めなので、名前を変えるなら両方直すこと。
	autobuildLockDir = ".autobuild.lock"
	// autobuildPollInterval は決着を見に行く周期。ビルドは数秒で終わるので体感即時に寄せる。
	autobuildPollInterval = 2 * time.Second
	// autobuildWatchTimeout は監視を諦める上限。ビルダーが SIGKILL 等で死ぬと lock が残り、新バイナリも
	// 失敗記録も現れず永遠に決着しないため、無限ポーリングを避ける安全弁。超過時は無言で
	// 止める (嘘の通知を出すより、通知が出ないだけの縮退を選ぶ)。初回の Go toolchain 取得
	// (~90MB DL。go_autobuild.zsh のヘッダ参照) はこれを超えうるので、その場合も無言になる。
	autobuildWatchTimeout = 5 * time.Minute
)

// autobuildResult は監視の決着。
type autobuildResult int

const (
	autobuildRunning   autobuildResult = iota // まだ決着していない
	autobuildStarted                          // 裏でビルドが始まった
	autobuildInstalled                        // 新バイナリが入った (次回起動で反映)
	autobuildFailed                           // ビルドが失敗した (旧版のまま固定)
	autobuildVanished                         // 決着しないまま、作っている側が居なくなった
	autobuildStale                            // 自バイナリが今のソースを反映していない
)

// autobuildWatch はバックグラウンドビルドの決着監視。zero value は「監視しない」で、
// tickCmd が nil を返すため tick が 1 本も増えない。
type autobuildWatch struct {
	exePath string         // 自バイナリのパス
	before  autobuildTimes // ビルドが決着する前の値 (決着は、ここからの変化で見分ける)
	until   time.Time      // この時刻を過ぎたら諦める
	active  bool           // 監視中 (tick を張り続けるか)
}

// newAutobuildWatch は exePath (自バイナリ) を監視する状態を作る。exePath が空なら zero value = 監視しない
// (os.Executable に失敗した呼び出し側は空を渡せばよい)。
//
// 🚨 before をここで読まない。ビルドを起こしてからここへ来るまでに決着すると、その結果を「前からそうだった」と読み、
// 再起動の案内も失敗の知らせも出ない。
func newAutobuildWatch(exePath string, before autobuildTimes, now time.Time) autobuildWatch {
	if exePath == "" {
		return autobuildWatch{}
	}
	return autobuildWatch{exePath: exePath, before: before, until: now.Add(autobuildWatchTimeout), active: true}
}

// autobuildTimes は、裏のビルドが決着すると書き換わる 2 つのファイルの mtime (不在は zero)。
type autobuildTimes struct {
	bin    time.Time // 自バイナリ
	failed time.Time // 失敗記録
}

// readAutobuildTimes は exePath (自バイナリ) と失敗記録を見る。バイナリは go_autobuild.zsh が src_dir 直下へ置くので、
// 失敗記録は同じディレクトリにある。
func readAutobuildTimes(exePath string) autobuildTimes {
	return autobuildTimes{
		bin:    fileMtime(exePath),
		failed: fileMtime(filepath.Join(filepath.Dir(exePath), autobuildFailedStamp)),
	}
}

// startedTimes はこのプロセスが起動したときの値 (裏の判定とビルドは、起動と並んで進む)。
var startedTimes = readAutobuildTimes(selfExePath())

// selfExePath は自バイナリのパス。解決できなければ空 (= 監視しない) に落とす。go run や
// テストバイナリから動かした場合も「その実行ファイル」を返すが、監視は裏のビルドを起こしたときだけ
// 始まるので、通常は shim のある配置でしか使われない。テストが差し替えるため var。
var selfExePath = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return exe
}

// autobuildLocked は誰かが裏でビルドしている (lock がある) かを返す。死んだ lock の始末は shim 側が持つ (pid 生存 + timeout)。
// テストが差し替えるため var。
var autobuildLocked = func(exePath string) bool {
	_, err := os.Stat(filepath.Join(filepath.Dir(exePath), autobuildLockDir))
	return err == nil
}

// autobuildStaleBinary は「動いている自バイナリが今のソースを反映していない」かを返す。
//
// 根拠は 2 つで、どちらも同じ事実 (書いたコードが動いていない) を立証する:
//
//  1. ビルド失敗の記録が自バイナリより新しい。失敗記録は go_autobuild.zsh が成功時に消すので、
//     残っていること自体が「最後の試行は失敗」を意味する
//  2. ソースが自バイナリより新しい (誰もビルドしていない)
//
// 2 を見るのは、shim が再ビルドを spawn しない経路が複数あるため: lock 残留で「他がビルド中」と
// 誤認する / 同期ツール (rsync -a 等) でソースの mtime が巻き戻り shim の -nt が偽になる /
// shim を経ずバイナリを直接起動する。原因を 1 つずつ塞ぐのではなく「ソースの方が新しい」という
// 1 つの事実へ還元する。
//
// 🚨 shim の判定の答えで代えない: 答えが届くのは shim から起こされたときだけなので、バイナリを直接起動した経路・
// 別セッションが撒いた失敗を取りこぼす。ファイルという事実そのものを見れば、どの経路でも同じ結論になる。
func autobuildStaleBinary(exePath string) bool {
	if exePath == "" {
		return false
	}
	dir := filepath.Dir(exePath)
	// ビルド中は黙る: ここで警告すると、走っているビルドを「していない」と嘘をつく。
	if autobuildLocked(exePath) {
		return false
	}
	binAt := fileMtime(exePath)
	if binAt.IsZero() {
		return false // 自バイナリが読めない = 比較の基準が無い
	}
	// 記録より新しいバイナリが置かれている = 失敗の後に (手動 build 等で) 反映済み。
	if fileMtime(filepath.Join(dir, autobuildFailedStamp)).After(binAt) {
		return true
	}
	return autobuildSourcesNewer(dir, binAt)
}

// autobuildSourcesNewer は dir 配下のソースが binAt (自バイナリ) より新しいかを返す。
//
// 🚨 「ソース」の定義は go_autobuild.zsh の再帰 glob と揃える (**/*.go から _test.go を除く +
// 直下の go.mod / go.sum)。食い違うと「shim は再ビルドしないのに glogx は古いと言う」矛盾、
// あるいはその逆 (黙って旧版に固定) が出る。片方を変えたら両方直すこと。
// go_autobuild.zsh は //go:embed が指すファイルも入力に数えるが、ここは数えない: glogx と replace 先に embed が無い
// (tests/bin/test_go_autobuild.sh が、入ったら落とす。そのときはここも .autobuild.embeds を読むよう直す)。
func autobuildSourcesNewer(dir string, binAt time.Time) bool {
	// ソース木の外では判定しない (配布・コピーされたバイナリ、テストバイナリの一時ディレクトリ)。
	// go_autobuild.zsh はバイナリを src_dir 直下へ置くので、隣に go.mod があるのがソース木の印。
	// shim はこのゲートを持たないが、go.mod が無ければ go build 自体が通らないので実質の
	// 食い違いは起きない (不一致が起きるとしても「shim は再ビルドするが glogx は黙る」= 安全側)。
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return false
	}
	for _, root := range append([]string{dir}, autobuildReplaceDirs(dir)...) {
		if autobuildTreeNewer(root, binAt) {
			return true
		}
	}
	return false
}

// autobuildReplaceDirs は go.mod の `replace X => <相対パス>` の先 (別 module を相対パスで取り込む形。
// glogx → ../doctor)。取り込み先だけを直しても dir の下は変わらないので、ここを見ないと
// 「shim は再ビルドするのに glogx は黙る」ではなく**両方が黙る** (shim 側も同じ定義を持つ)。1 行形式とブロック形式の両方を見る。バージョン指定は無視。
func autobuildReplaceDirs(dir string) []string {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return nil
	}
	var dirs []string
	for _, line := range strings.Split(string(data), "\n") {
		// コメントは行末まで (go.mod の文法)。落とさないと `// replace x => ../y` を走査する木として拾う
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		_, target, ok := strings.Cut(line, "=>")
		if !ok {
			continue
		}
		fields := strings.Fields(target)
		if len(fields) == 0 {
			continue // `=>` で終わる行 (書きかけの go.mod)。起動経路なので panic させない
		}
		target = fields[0]
		if strings.HasPrefix(target, "./") || strings.HasPrefix(target, "../") {
			dirs = append(dirs, filepath.Clean(filepath.Join(dir, target)))
		}
	}
	return dirs
}

// autobuildTreeNewer は 1 つの module root 配下に binAt より新しいソースがあるか。
//
// 🚨 Update の外 (Cmd の goroutine) で呼ぶ。木を全部歩くので、replace 先まで合わせると数 ms かかり、ソースと一緒に増える。
func autobuildTreeNewer(dir string, binAt time.Time) bool {
	newer := false
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil //nolint:nilerr // 読めないものは無視する (判定は best-effort。止める理由にはしない)
		case d.IsDir():
			if path != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir // zsh の ** も dot ディレクトリを辿らない
			}
			return nil
		case !autobuildSourceFile(dir, path, d.Name()):
			return nil
		case fileMtime(path).After(binAt):
			newer = true
			return filepath.SkipAll // 1 つ見つかれば結論は出る
		}
		return nil
	})
	return newer
}

// autobuildSourceFile は path が再ビルドの契機になるファイルか (go_autobuild.zsh と同じ定義)。
func autobuildSourceFile(dir, path, name string) bool {
	if strings.HasSuffix(name, ".go") {
		return !strings.HasSuffix(name, "_test.go") // テストは go build の入力ではない
	}
	// go.mod / go.sum は直下だけ (shim も $src_dir 直下しか見ない。サブモジュールは対象外)
	return (name == "go.mod" || name == "go.sum") && filepath.Dir(path) == dir
}

// fileMtime は mtime を返す。不在・stat 失敗は zero (「無い」と同じ扱いで比較に使える)。
func fileMtime(path string) time.Time {
	st, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

// classifyAutobuild はビルドが決着する前と現在の mtime から決着を判定する純関数。
//
// 失敗を先に見る: go_autobuild.zsh は成功時に失敗記録を消すので両方が同時に「新しく」なる
// ことはないが、判定順を固定しておくと将来の実装変更で曖昧にならない。
func classifyAutobuild(before, now autobuildTimes) autobuildResult {
	if now.failed.After(before.failed) {
		return autobuildFailed
	}
	if now.bin.After(before.bin) {
		return autobuildInstalled
	}
	return autobuildRunning
}

// autobuildMsg は 1 回分の観測結果 (tickCmd が goroutine で stat して運ぶ)。
type autobuildMsg struct{ result autobuildResult }

// observe は今の状態を 1 回見る。
//
// 決着が before より前に済んでいたとき (起動してから startedTimes を読むまでに終わったビルド) と、裏のビルドが別のビルドの lock を見て
// 引き返したときは、いつまで待っても変化が出ない。lock が無いことで見分ける (shim は、lock ができるのを待ってから「起こした」と答える)。
// 🚨 lock を先に見る。後で見ると、その間に決着して lock が消えたビルドを「居なくなった」と読む。
func (w *autobuildWatch) observe() autobuildMsg {
	building := autobuildLocked(w.exePath)
	result := classifyAutobuild(w.before, readAutobuildTimes(w.exePath))
	if result == autobuildRunning && !building {
		result = autobuildVanished
	}
	return autobuildMsg{result: result}
}

// tickCmd は次回の観測を予約する。監視していなければ nil (tick を増やさない)。stat は
// この Cmd の goroutine 側で行い、Update には結果だけを渡す (UI 更新経路に I/O を置かない)。
func (w *autobuildWatch) tickCmd() tea.Cmd {
	if !w.active {
		return nil
	}
	at := *w // goroutine で読むので値で捕捉する
	return tea.Tick(autobuildPollInterval, func(time.Time) tea.Msg { return at.observe() })
}

// handle は観測結果を状態へ反映し、もう待つものが無いか (完成・失敗・作っている側が居なくなった) を返す。それと期限切れで監視を終える
// (tickCmd が nil になる)。期限切れは無言。
func (w *autobuildWatch) handle(res autobuildResult, now time.Time) (settled bool) {
	if !w.active {
		return false
	}
	settled = res != autobuildRunning
	// ビルダーがシグナルで死ぬと決着しないので、期限で諦める (tick を永久に残さない安全弁)
	w.active = !settled && now.Before(w.until)
	return settled
}

// autobuildRunningRev は「動いているバイナリがどこから作られたか」を短く返す (" (tree abc1234)")。
// 記録が無ければ空文字 — shim を経ずに置かれたバイナリや、この記録が入る前のビルドで起きる。
//
// 🚨 判定には使わない。tree hash はコミット済みの内容しか見ないので「今より新しいか」は
// 言えない (未コミットの編集が見えない)。ここで言えるのは「どの版か」だけで、それで十分:
// 追う人が git show でその tree を辿れる。
func autobuildRunningRev(exePath string) string {
	if exePath == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(exePath), autobuildRevStamp))
	if err != nil {
		return ""
	}
	rev := strings.TrimSpace(string(b))
	if rev == "" {
		return ""
	}
	short, dirty, _ := strings.Cut(rev, " ")
	if len(short) > 12 {
		short = short[:12]
	}
	if dirty != "" {
		short += " " + dirty
	}
	return " (動いているのは tree " + short + ")"
}

// autobuildSpawnMsg は「裏で再ビルドを起動したか」の答え (起動時の判定・pull 後の問い合わせ)。
type autobuildSpawnMsg struct {
	spawned bool
	before  autobuildTimes // そのビルドが決着する前の値
}

// autobuildStaleMsg は「自バイナリが今のソースを反映しておらず、誰も作り直していない」という警告の文面。
type autobuildStaleMsg struct{ text string }

// startupAutobuildCmd は、shim が裏で走らせている判定の答えを受け取り、知らせることがあれば届ける。
//
// 判定はビルド入力を全部走査するので、shim は子で始めてすぐ exec し、画面はその終わりを待たない。
// exec は pid を保つので、その子はこのプロセスの子として待てる。
//
// 🚨 ビルドを起こしたときは、残っている失敗記録を警告しない。その決着 (成功 / 失敗) は監視が伝えるので、両方出すと
// 1 つの出来事に 2 枚のトーストが積まれる。
func startupAutobuildCmd() tea.Cmd {
	exe, check, started := selfExePath(), takeAutobuildCheck(), startedTimes
	return func() tea.Msg {
		spawned := autobuildCheckSpawned(check)
		// 答えが「起こしていない」でも、起動した後に自バイナリが差し替わっていれば同じ扱いにする: 別の起動のビルドが入れ違いに入ると、
		// 判定は新しいバイナリを見て「最新」と答えるが、動いているのは古い方。
		// 🚨 答えを待った後に見る。先に見ると、待っている間に入ったビルドを見落とす
		if spawned || classifyAutobuild(started, readAutobuildTimes(exe)) == autobuildInstalled {
			return autobuildSpawnMsg{spawned: true, before: started}
		}
		return autobuildStaleNotice(exe)
	}
}

// autobuildStaleNotice は、自バイナリが古いまま誰も作り直していなければ、その警告を返す (そうでなければ nil)。
func autobuildStaleNotice(exe string) tea.Msg {
	if !autobuildStaleBinary(exe) {
		return nil
	}
	text, _ := autobuildToast(autobuildStale)
	return autobuildStaleMsg{text: text}
}

// takeAutobuildCheck は shim が渡した判定の子の pid を取り出す (0 = 渡されていない)。
//
// 🚨 env に残さない。残すと、再起動 (restartSelf の exec) の後の自分が、もう居ない子を待ちにいく。
func takeAutobuildCheck() int {
	v, ok := os.LookupEnv(autobuildCheckEnv)
	if !ok {
		return 0
	}
	oplog.WarnErr("再ビルドの判定の受け取り", os.Unsetenv(autobuildCheckEnv))
	pid, err := strconv.Atoi(v)
	if err != nil || pid <= 0 { // Wait4 の 0 と負の pid は「どの子でも」の意味で、ほかの処理が待つ子を横取りする
		oplog.Warn("再ビルドの判定の受け取り", "pid でない値を渡された", v)
		return 0
	}
	return pid
}

// autobuildCheckSpawned は判定の子の終わりを待ち、ビルドを起こしたかを返す (go_autobuild_spawn_if_stale の戻り値)。
func autobuildCheckSpawned(pid int) bool {
	if pid == 0 {
		return false
	}
	var ws syscall.WaitStatus
	_, err := syscall.Wait4(pid, &ws, 0, nil)
	for errors.Is(err, syscall.EINTR) {
		_, err = syscall.Wait4(pid, &ws, 0, nil)
	}
	switch {
	case err != nil:
		// 判定が shim の exec より先に終わると、shim の zsh がその終わりを先に受け取り、ここは ECHILD になる。起こしたかは分からないまま
		// になるが、出なくなるのは「ビルド中」と決着の知らせだけで、失敗していれば次の起動の autobuildStaleBinary が知らせる。
		//
		// lock が在れば (autobuildLocked)「起こした」と読む、という補い方はしない。在る lock は、この起動の判定が起こしたビルドのものとは
		// 限らない。別の起動のビルドが後始末をしている間の lock なら、この起動が起こしていないビルドを「ビルド中」と出す。持ち主が死んだ
		// lock なら、autobuildWatchTimeout が切れるまで「ビルド中」のままになり、その間は autobuildAfterPull が pull の後の作り直しを起こさない。
		// 見直すのは、この warn が oplog に実際に出るようになったとき (開発機で、本番と同じ起こし方を 16 本並べて 3,200 回起こし、0 回)。
		oplog.Warn("再ビルドの判定の受け取り", err.Error(), strconv.Itoa(pid))
		return false
	case !ws.Exited():
		oplog.Warn("再ビルドの判定の受け取り", "判定の途中でシグナルに止められた: "+ws.Signal().String(), strconv.Itoa(pid))
		return false
	}
	return ws.ExitStatus() == 0
}

// spawnAutobuildCmd は shim へ「今この瞬間ビルドが要るか」を尋ね、要るなら裏ビルドを起動させる。
// 判定も起動も shim (go_autobuild_spawn_if_stale) の側に置く = 起動時とまったく同じ規準になる。
func spawnAutobuildCmd() tea.Cmd {
	exe := selfExePath() // closure は別 goroutine で走るので値で捕捉する
	return func() tea.Msg {
		before := readAutobuildTimes(exe) // startedTimes ではない: 起動した後に入った別のビルドを、このビルドの完成と読む
		return autobuildSpawnMsg{spawned: spawnAutobuild(exe), before: before}
	}
}

// autobuildShimPath は go_autobuild.zsh のパス ("" = 使えない)。
//
// バイナリは shim が src_dir 直下へ置く取り決め (autobuildFailedStamp の在り処と同じ前提) なので、
// そこから repo 内の既知の位置を辿る。🚨 見つからなければこの機能ごと黙って諦める: shim を経ない
// 起動や別レイアウトへコピーされたバイナリでも glogx 本体は動き続けるべきで、再ビルドの自動化は
// あくまで付加価値 (fail-open)。
func autobuildShimPath(exePath string) string {
	if exePath == "" {
		return ""
	}
	shim := filepath.Join(filepath.Dir(exePath), "..", "..", "bin", "lib", "go_autobuild.zsh")
	if _, err := os.Stat(shim); err != nil {
		return ""
	}
	return shim
}

// spawnAutobuild は shim の go_autobuild_spawn_if_stale を呼び、裏ビルドが起動したかを返す。
//
// 🚨 stale の判定 (指紋) と backoff (同じ入力での再挑戦抑制) を Go 側へ写経しない。shim が正本で、
// 二重に実装すると必ずずれる。多重起動は shim の lock が防ぐので、走行中に呼んでも安全。
// テストで実 zsh を叩かないための差し替え点として var。
var spawnAutobuild = func(exePath string) bool {
	shim := autobuildShimPath(exePath)
	if shim == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), localCmdTimeout)
	defer cancel()
	// パスは位置引数で渡す (スクリプトへ文字列連結しない)。$0 に "zsh" を置くので $1 以降が引数。
	cmd := subproc.CommandContext(ctx, "zsh", "-c",
		`source "$1"; go_autobuild_spawn_if_stale "$2" "$3"`,
		"zsh", shim, filepath.Dir(exePath), filepath.Base(exePath))
	return cmd.Run() == nil
}

// autobuildToast は決着に対応するトースト文面と成功色フラグを返す。
func autobuildToast(res autobuildResult) (text string, ok bool) {
	switch res {
	case autobuildStarted:
		// 🚨 「次回起動で反映」とは書かない: 完成したら再起動ダイアログを出すので、その場で
		// 反映できる (起動時に spawn された分も pull 後に spawn した分も同じ)。
		return "新しい glogx をビルド中 (完成したら再起動を案内します)", true
	case autobuildInstalled:
		return "", false // 完成はトーストにしない (再起動ダイアログで出す。onAutobuild)
	case autobuildFailed:
		return "glogx のバックグラウンドビルドが失敗 (旧版で継続。src/glogx/.autobuild.log)", false
	case autobuildStale:
		// 原因 (失敗記録 / 誰もビルドしていない) ではなく次の行動を出す: どちらでも復旧手順は
		// 同じで、理由はログにある。動いている版が分かるなら添える (どれだけ古いかの手がかり)。
		return "glogx が古い版で動いています" + autobuildRunningRev(selfExePath()) +
			" (GO_AUTOBUILD_SYNC=1 glogx で再ビルド。src/glogx/.autobuild.log)", false
	case autobuildRunning, autobuildVanished:
		return "", false
	}
	return "", false
}
