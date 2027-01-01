// glogx — git log の対話ブラウザ。push (b → y/N → git push) などの write 操作を持つ。
// 元の read-only な git log ラッパー glog は退役して、この module に一本化した。
// CI キャッシュの置き場 ($XDG_CACHE_HOME/glog/) の名前は glog 時代のまま (atomic write)。
// 設計の一次情報: dotfiles の
// (対話ブラウズは元 issue の非目標だったが 2026-07-16 のユーザー指示で解禁)
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/term"

	"glogx/internal/app"
	"glogx/internal/doctorview"
	"glogx/internal/gitdata"
	"glogx/internal/gitexec"

	"github.com/jiikko/dotfiles/src/tuikit/highlight"
	"github.com/jiikko/dotfiles/src/tuikit/termcaps"
	"github.com/jiikko/dotfiles/src/tuikit/widthenv"

	"oplog"
	"subproc"
)

func main() {
	oplog.Start("glogx")
	highlight.SetFailure(oplog.Failure("色付け"))
	os.Exit(run(os.Args[1:]))
}

func run(argv []string) int {
	opts, err := ParseArgs(argv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 2
	}
	if opts.Help {
		fmt.Println(Usage())
		return 0
	}
	// 支持しない幅 env は黙って壊れさせず、起動時に一度警告する。
	// 🚨 TUI は alt screen へ入るので、対話モードではこの行は終了後に見えることになる。
	// 主な発火先である CI / 非 TTY 実行では stderr にそのまま残る。
	if widthenv.EastAsianAmbiguous() {
		// 🚨 (U+1F6A8、常に 2 桁) を使う。VS16 付きの警告記号は端末で幅が割れるため
		// CLAUDE.md が使用を禁じている (実測 2026-09-02: 同じマシンで
		// tmux 内は 2 桁 / Apple Terminal は 1 桁)。外部由来の文字列は
		// termsafe.DropEmojiVS16 が同じ正規化をしており、自前のリテラルだけ例外にしない。
		fmt.Fprintln(os.Stderr, "🚨 "+widthenv.Message)
	}
	startProbe() // GLOGX_PROBE_DIR があるときだけ動く計測フック (probe.go)

	isTTY := term.IsTerminal(int(os.Stdout.Fd()))
	colored := isTTY && os.Getenv("NO_COLOR") == ""

	if opts.Mode == ModeCached {
		return runCached(opts, colored)
	}
	return runLog(opts, colored, isTTY)
}

// exitGitError は git 自体の失敗。stderr と終了コードをそのまま返す (issue のエラー方針)。
func exitGitError(err error) int { return writeGitError(os.Stderr, err) }

// writeGitError は git の失敗を w へ書き、終了コードを返す (exitGitError の本体。テストが書き出し先を差し替える)。
func writeGitError(w io.Writer, err error) int {
	var gitErr *gitexec.GitExitError
	if errors.As(err, &gitErr) {
		if strings.TrimSpace(gitErr.Stderr) == "" || gitErr.TimedOut {
			fmt.Fprintln(w, "glogx:", gitErr) // 起動できない・時間切れ (stderr が空) でも理由を出す
		} else {
			fmt.Fprint(w, gitErr.Stderr)
		}
		if gitErr.Code <= 0 {
			return 1 // signal で終わった (Code=-1) / 起動できなかった ときに 0 以下の終了コードを返さない
		}
		return gitErr.Code
	}
	fmt.Fprintln(w, "glogx:", err)
	return 1
}

// async は f を裏で走らせ、結果を受け取る channel を返す (受け取らなくても goroutine は残らない)。
func async[T any](f func() T) <-chan T {
	ch := make(chan T, 1)
	go func() { ch <- f() }()
	return ch
}

func runLog(opts *Options, colored, isTTY bool) int {
	// 起動の律速は外部への問い合わせの直列連鎖 (git は 1 fork ≈ 6ms、直列だと最大 9 本 ≈ 55ms。tmux が 1 本、入力ソースは
	// 初回に 23〜51ms)。互いに独立なので、どれかを待つ前に全部始めて、いちばん長い 1 本まで縮める。goroutine は read-only の
	// 問い合わせのみで、エラーで先に return してもプロセス終了で無害に片付く
	planCh := async(func() repoPlan { return gatherRepoPlan(opts) })
	type loadedLog struct {
		commits []gitdata.Commit
		err     error
	}
	logCh := async(func() loadedLog {
		commits, err := gitdata.LoadCommits(opts.LogQuery(), colored)
		return loadedLog{commits, err}
	})
	// decoration の配色 (color.decorate.* + git 既定色) は自前描画のときだけ要る:
	// renderDecoration を呼ぶのは mediumLines (verbatim 失敗時の fallback) と renderOnelineRow
	// (--oneline) だけで、既定の verbatim medium 表示は git --color=always の焼き込み色を使い
	// decor を参照しない。よって 5 本の git fork (config×4 + remote) を毎起動払わず、必ず自前
	// 描画になる --oneline のときだけ並列先出しし、medium は verbatim 不成立が判明してから
	// (rare な fallback) 同期取得する。verbatim 成功時は decor=nil のまま (decorColors の
	// nil→Default ガードが受ける)。
	var decorCh <-chan gitdata.DecorColors
	if colored && opts.Oneline {
		decorCh = async(gitdata.LoadDecorColors)
	}

	// 表示用の verbatim git log (medium 形式のみ)
	var displayCh <-chan []string
	if !opts.Oneline {
		displayCh = async(func() []string {
			raw, err := gitdata.LoadLogDisplay(opts.LogQuery(), colored)
			if err != nil {
				return nil // 失敗は自前レンダリングへ fallback (エラーにしない)
			}
			return raw
		})
	}

	// 対話ブラウズにならない経路 (非 TTY / --no-pager) では、端末と入力ソースには聞かない。
	// 🚨 「1 画面に収まるので静的出力」のショートカット (下の interactive 再判定) に落ちる場合は
	// 問い合わせが空振りするが、read-only で副作用は無い。
	askTerm := termcaps.Memo(subproc.Output)
	var ime *imeSwitch
	if isTTY && !opts.NoPager {
		go termcaps.TmuxClientFeatures(os.Getenv("TMUX"), askTerm) // 答えは askTerm が覚え、RunBrowse が使う
		// 入力ソースの取得・切替・終了時の復元はすべて TIS 直接呼び出しで、外部プロセスは起動しない (ime.go)。ここで取得だけ
		// 済ませ、切替は TUI 開始直前の finish() で行う。🚨 この goroutine で待つので、ほかの問い合わせを全部始めた後に置く
		ime = beginIMESwitch()
	}

	loaded := <-logCh
	if loaded.err != nil {
		return exitGitError(loaded.err)
	}
	commits := loaded.commits
	if len(commits) == 0 {
		if displayCh != nil {
			<-displayCh // goroutine を看取ってから返す
		}
		return 0
	}
	shas := make([]string, len(commits))
	for i, c := range commits {
		shas[i] = c.SHA
	}

	statuses, toFetch, repo, hasRepo, cachePath := mergePlan(<-planCh, shas)
	renderOpts := RenderOpts{Oneline: opts.Oneline, Colored: colored, HasRepo: hasRepo}
	if displayCh != nil {
		if raw := <-displayCh; raw != nil {
			// ヘッダー照合に失敗したら nil = 自前レンダリングへ fallback (silent 劣化を
			// 避けたいが、表示は成立するため警告は出さない。乖離時はテストが検出する)
			renderOpts.Verbatim = VerbatimLines(raw, commits)
		}
	}
	var decor *gitdata.DecorColors
	if colored {
		switch {
		case decorCh != nil: // --oneline: 並列取得済み
			dc := <-decorCh
			decor = &dc
		case renderOpts.Verbatim == nil: // medium だが verbatim fallback: ここで同期取得 (rare)
			dc := gitdata.LoadDecorColors()
			decor = &dc
		}
		renderOpts.Decor = decor // verbatim 成功時は nil (decorColors が Default を返す)
	}
	width, height := terminalSize()

	// 対話ブラウズ (less 風) は TTY のみ。パイプ・リダイレクトへは ANSI カーソル制御を
	// 出さず、取得完了後に静的な最終結果を 1 回だけ出力する (issue の設計)。
	// less -F 相当のショートカット: 取得不要 (全部キャッシュ) かつ 1 画面に収まるなら
	// ブラウズを開かずそのまま出力して終了する。
	interactive := isTTY && !opts.NoPager
	if interactive && len(toFetch) == 0 && fitsTerminal(len(RenderLines(commits, statuses, renderOpts)), height) {
		interactive = false
	}

	if !interactive {
		return showStatic(commits, statuses, toFetch, repo, hasRepo, cachePath, opts, renderOpts)
	}

	browse := newBrowseModel(commits, statuses, toFetch, repo, hasRepo, opts, colored, width, height)
	browse.verbatim = renderOpts.Verbatim
	// quit 経路 (q/Ctrl-C) 以外でも後始末を保証する多重防御 (cancelAll は冪等):
	// RunBrowse のエラー・fetch 無しの即終了に加え、SIGINT/SIGTERM 経由の終了は bubbletea が
	// model.Update を呼ばずに Run を抜けるため quit() が走らない (詳細は cancelAll の doc)。
	// この defer が無いと push/pull 中のシグナル終了で git 子プロセスが孤児化する。
	// waitPullCleanup を先に積む (LIFO): cancelAll が pull を中断した後に、その後始末
	// (rebase --abort) を看取ってから戻る。看取らないと os.Exit が abort ごと消す
	//
	// prefix の後の t で scratch を閉じるなら、最初に積んで最後に走らせる: detach すると popup ごと閉じて glogx は
	// SIGHUP を受けるので、下の後始末 (子の看取り・IME の復元) を全部済ませてから打つ
	defer detachScratchOnExit(browse)
	defer waitPullCleanup()
	// doctor の走査 (brew / du) も看取る。cancelAll は ctx を切るだけで子の死を
	// 待たないので、これが無いとシグナル終了で brew の子孫が走り続ける (Setpgid のため
	// 端末の SIGINT も届かない)。LIFO なので cancelAll → doctor → pull の順に走る
	defer doctorview.WaitDoctorCleanup()
	defer browse.cancelAll()
	browse.decor = decor
	// TUI はキー操作が主なので IME を英数へ。切替そのものは TUI 開始前に完了させる必要がある
	// (未完了だと打鍵が日本語 IME の composition に吸われる) ので、先出しした問い合わせをここで
	// 切り替える。エラー救済経路 (showStatic) を含め runLog を抜けるときに元へ戻す。
	// TIS の取得・切替エラーは warn で受け取り、起動時に toast で通知する。
	restore, imeWarn := ime.finish()
	defer restore()
	if imeWarn != "" {
		// RunBrowse (Init) 前に仕込めば起動時トーストで出る。showWarning 経由で
		// lastWarning にも残し、消えた後も w でコピーできるようにする。
		browse.showWarning(imeWarn)
	}
	model, err := RunBrowse(browse, askTerm)
	if err != nil {
		// TUI 基盤の失敗は静的経路で救済する。無言だと View の panic 等が
		// 「なぜかブラウズが開かない」にしか見えず診断不能なので理由を出す
		fmt.Fprintln(os.Stderr, "glogx: 対話ブラウズを開始できません (静的出力に切替):", err)
		return showStatic(commits, statuses, toFetch, repo, hasRepo, cachePath, opts, renderOpts)
	}
	// Alt Screen なので終了時に表示は消える (git log の pager と同じ)。
	// 静的な最終出力はしない (ユーザー要望 2026-07-17。残したいものは
	// y / o / --no-pager で)。取得結果のキャッシュ保存と警告だけ行う
	saveFetched(cachePath, model.fetched, opts)
	if model.ghErr != nil {
		fmt.Fprintln(os.Stderr, model.ghErr.Warning())
	}
	if model.restartRequested {
		// 🚨 exec はプロセスを置き換えるので、上に積んだ defer は 1 つも走らない。IME 復元と
		// 走行中 subprocess の後始末をここで明示的に済ませてから渡す。特に IME を戻さないと、
		// 次のプロセスが「英数」を元の入力ソースだと記憶し、最終的に英数へ置き去りにする。
		restore()
		browse.cancelAll()
		// 🚨 **cancelAll と restartSelf の間で看取る**。syscall.Exec はプロセス像を
		// 置き換えるので、cancel で起きた kill の watchdog goroutine ごと消える。ここで待たないと
		// brew の子孫が新しいプロセス像の子として走り続ける。上に積んだ defer
		// (waitPullCleanup / doctorview.WaitDoctorCleanup) は exec では 1 つも走らないため、明示で呼ぶ
		doctorview.WaitDoctorCleanup()
		waitPullCleanup()
		if err := restartSelf(); err != nil {
			fmt.Fprintln(os.Stderr, "glogx: 再起動できません:", err)
			return 1
		}
	}
	return 0
}

// restartSelf は新しいバイナリで自分を置き換える (再起動ダイアログの r)。
//
// spawn + 親の終了にしないのは端末の持ち主が変わらないようにするため: glogx は tmux popup の
// 中で動いており、親が終わると popup ごと閉じて子だけが行き場を失う。exec なら pid も端末も
// そのまま引き継がれる。
//
// 🚨 GO_AUTOBUILD_PENDING は落とす。shim が「裏でビルドを spawn した」印として立てるもので、
// 完成後の再起動へ引き継ぐと、新しいプロセスが終わったビルドを待ち続けて「ビルド中」を出す。
func restartSelf() error {
	exe := selfExePath()
	if exe == "" {
		return errors.New("自バイナリのパスが取れない")
	}
	env := os.Environ()
	kept := env[:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, autobuildPendingEnv+"=") {
			kept = append(kept, kv)
		}
	}
	return syscall.Exec(exe, os.Args, kept)
}

func runCached(opts *Options, colored bool) int {
	// runLog と同じく、独立な repo 解決 + キャッシュ読みを HEAD/diff の取得と並列に走らせる
	planCh := async(func() repoPlan { return gatherRepoPlan(opts) })
	head, err := gitdata.LoadHeadCommit()
	if err != nil {
		return exitGitError(err)
	}
	diff, err := gitdata.LoadStagedDiff(opts.LogQuery(), colored)
	if err != nil {
		return exitGitError(err)
	}
	statuses, toFetch, repo, hasRepo, cachePath := mergePlan(<-planCh, []string{head.SHA})
	_, ghErr := fetchStatic(statuses, toFetch, repo, hasRepo, cachePath, opts)
	fmt.Println(RenderCached(head, stateFor(statuses, head.SHA), diff, colored, ""))
	if ghErr != nil {
		fmt.Fprintln(os.Stderr, ghErr.Warning())
	}
	return 0
}

// repoPlan は表示前に必要な repo まわりの情報の束 (gatherRepoPlan が並列に集める)。
type repoPlan struct {
	repo      gitdata.Repo
	hasRepo   bool
	cachePath string
	unpushed  map[string]bool
	cached    map[string]gitdata.CIState
}

// gatherRepoPlan は repo 解決・未 push 判定・キャッシュ読みを並列に行う。
// ResolveRepo (fork 最大 2 本) と UnpushedSHAs (fork 1 本) は互いに独立で、直列に
// つなぐと fork 遅延が足し算になる (起動ボトルネックの実測より)。
// UnpushedSHAs は hasRepo の結果を待たず投機実行する (remote 無し repo では 1 fork
// 無駄になるが、--max-count 上限があるため軽い)。
func gatherRepoPlan(opts *Options) repoPlan {
	var plan repoPlan
	var wg sync.WaitGroup
	wg.Go(func() {
		plan.unpushed = gitdata.UnpushedSHAs(opts.Revs, opts.MaxCount, opts.Paths)
	})
	plan.repo, plan.hasRepo = gitdata.ResolveRepo()
	if plan.hasRepo && !opts.NoCache {
		if p, err := gitdata.CachePath(plan.repo); err == nil {
			plan.cachePath = p
			if !opts.Refresh {
				plan.cached = gitdata.LoadCache(plan.cachePath, time.Now())
			}
		}
	}
	wg.Wait()
	return plan
}

// planStatuses は repo 解決とキャッシュ反映を行い、表示初期状態と未取得 SHA を返す
// (gather と merge の合成。runLog は gather を git log と並列化するため別々に呼ぶ)。
func planStatuses(opts *Options, shas []string) (statuses map[string]gitdata.CIState, toFetch []string, repo gitdata.Repo, hasRepo bool, cachePath string) {
	return mergePlan(gatherRepoPlan(opts), shas)
}

// mergePlan は集めた repoPlan を表示対象 shas へ適用する純関数部分。
func mergePlan(plan repoPlan, shas []string) (statuses map[string]gitdata.CIState, toFetch []string, repo gitdata.Repo, hasRepo bool, cachePath string) {
	statuses = map[string]gitdata.CIState{}
	if !plan.hasRepo {
		// remote なし / GitHub 以外 → Check は存在しないので `–`。ただし未 push は手元で判定できるので 🔼 にする
		// (⬜ は「push 済みだが Check が無い」で、未 push と同じ絵にしない)
		for _, sha := range shas {
			if plan.unpushed[sha] {
				statuses[sha] = gitdata.StateUnpushed
			} else {
				statuses[sha] = gitdata.StateNone
			}
		}
		return statuses, nil, plan.repo, false, ""
	}
	// 未 push の SHA は GitHub 上に存在せず、問い合わせても必ず「無い」と返るため
	// ローカル判定で確定させて取得対象から外す (キャッシュより優先。push 直後に
	// 古い none キャッシュが当たって「Check なし」に見える混同も防ぐ)
	for _, sha := range shas {
		if plan.unpushed[sha] {
			statuses[sha] = gitdata.StateUnpushed
		}
	}
	for _, sha := range shas {
		if _, ok := statuses[sha]; ok {
			continue
		}
		if state, ok := plan.cached[sha]; ok {
			statuses[sha] = state
		}
	}
	for _, sha := range shas {
		if _, ok := statuses[sha]; !ok {
			toFetch = append(toFetch, sha)
		}
	}
	return statuses, toFetch, plan.repo, true, plan.cachePath
}

// showStatic は静的経路の共通処理: 同期取得 → 最終出力 → 警告 → exit 0。
// 非 TTY / --no-pager / less -F 相当のショートカット / TUI 基盤失敗の救済、の
// すべてがここへ落ちる (出力契約の変更はこの 1 箇所で済む)。
func showStatic(commits []gitdata.Commit, statuses map[string]gitdata.CIState, toFetch []string, repo gitdata.Repo, hasRepo bool, cachePath string, opts *Options, renderOpts RenderOpts) int {
	prs, ghErr := fetchStatic(statuses, toFetch, repo, hasRepo, cachePath, opts)
	renderOpts.PRs = prs
	fmt.Println(RenderStatic(commits, statuses, renderOpts))
	if ghErr != nil {
		fmt.Fprintln(os.Stderr, ghErr.Warning())
	}
	return 0
}

// fetchStatic は同期で CI 状態を取得して statuses へマージし、キャッシュへ保存する。
// 取得できなかった SHA は unknown に落とす (「Check なし」と「取得失敗」を混同しない:
// issue の懸念点)。GitHub 側の失敗は警告として返し、コマンドの成否には影響させない。
// 返り値の prs はコミット行の PR バッジ用。
func fetchStatic(statuses map[string]gitdata.CIState, toFetch []string, repo gitdata.Repo, hasRepo bool, cachePath string, opts *Options) (map[string]*gitdata.PRRef, *gitdata.GHError) {
	if !hasRepo || len(toFetch) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), app.FetchTimeout)
	defer cancel()
	batch, ghErr := gitdata.FetchCIStatuses(ctx, gitdata.ExecRunner, repo, toFetch)
	fetched := gitdata.FillUnknownFetched(batch.Statuses, toFetch)
	maps.Copy(statuses, fetched)
	saveFetched(cachePath, fetched, opts)
	return batch.PRs, ghErr
}

// saveFetched は取得結果をキャッシュへ書く。best-effort で失敗してもコマンドの成否に
// 影響させない。
func saveFetched(cachePath string, fetched map[string]gitdata.CIState, opts *Options) {
	if opts.NoCache || cachePath == "" || len(fetched) == 0 {
		return
	}
	oplog.WarnErr("CI のキャッシュ", gitdata.SaveCache(cachePath, fetched, time.Now()))
}

func terminalSize() (width, height int) {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		return 0, 0
	}
	return w, h
}

// fitsTerminal は初期描画が端末の高さに収まるかを判定する (less -F 相当の判定)。
func fitsTerminal(lineCount, height int) bool {
	if height <= 0 {
		return false
	}
	return lineCount+1 <= height
}

// detachScratchOnExit は終了の前に予約された scratch の detach を打つ (browseModel.detachOnExit)。
// popup は閉じる途中なので、失敗は stderr にしか出せない (glogx は閉じ、scratch が残るだけで済む)。
func detachScratchOnExit(m *browseModel) {
	if m.detachOnExit == "" {
		return
	}
	if err := runTmuxDetachClient(m.detachOnExit); err != nil {
		fmt.Fprintln(os.Stderr, "glogx: scratch を閉じられません:", err)
	}
}
