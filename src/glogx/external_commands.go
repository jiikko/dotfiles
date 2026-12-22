package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"ratelimit/usage"

	"subproc"

	"github.com/jiikko/dotfiles/src/tuikit/termcaps"

	"glogx/internal/app"
	"glogx/internal/gitdata"
	"glogx/internal/gitexec"
)

// 外部プロセス (git / tmux / claude / ブラウザ / クリップボード) を叩くラッパー群。
// browseModel の状態には一切触れない (結合ゼロ) ため、Bubble Tea の状態機械本体
// (tui.go と browse_*.go) から分離している。多くは `var f = func(...)` の形でテストの差し替え点になる。

// noPromptGitCmd は remote に触る git (push/pull) 用のコマンドを組む。GIT_TERMINAL_PROMPT=0
// で「認証情報が要るのに helper が無い」場合に /dev/tty へ対話プロンプトを出させず即エラーに
// する: bubbletea が同じ端末を raw mode で握っているため、git が tty を奪うと表示が壊れ入力
// 挙動が未定義になる (対話認証は TUI の外でやるべき作業)。
//
// 🚨 ctx には deadline を付けない (レビュー K2: 正当な巨大 push が遅い回線で timeout 中断される
// 方が push 失敗として有害)。ただし cancel は張る: quit (Ctrl-C) 時に走行中の push/pull を
// cancel できないと、ネットワーク stall 中に抜けたとき git 子プロセスが孤児化して事実上無期限に
// 居残る (leak 監査 2026-07-23)。呼び出し側 (actionModal) が deadline 無しの cancel context を
// 渡し、quit からのみ cancel する。
//
// キーを押した操作なので、partial clone の手元に無い blob は取りに行く (subproc.GitArgsLazyFetch の doc)。
func noPromptGitCmd(ctx context.Context, args ...string) *exec.Cmd {
	// quit の cancel が kill するのは直接の子だけで、hook の孫が pipe を握ると Wait が
	// 戻らない (理由は subproc.WaitDelay の doc。subproc.CommandContext が張る)
	cmd := subproc.GitCommandLazyFetch(ctx, args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// runGitPush はテストで実 push しないための差し替え点。ctx は quit 中断用 (deadline 無し)。
var runGitPush = func(ctx context.Context) error {
	out, err := noPromptGitCmd(ctx, "push").CombinedOutput()
	if err != nil {
		line := gitFailureLine(string(out))
		return newGitOutputError(line+pushRetryHint(line), out, err)
	}
	return nil
}

// gitOutputError は git の失敗を、トーストに出す 1 行 (Error) と git の出力の全文 (Output。w でコピーする) に分けて持つ。
// 🚨 git の出力の 1 行目をそのまま理由にしない: push の拒否は 1 行目が `To <remote>`、pull の衝突は `From <remote>` で、
// 理由は 2 行目以降にある (gitFailureLine)。
type gitOutputError struct {
	line   string
	Output string
}

func (e *gitOutputError) Error() string { return e.line }

// newGitOutputError は理由の行 line と出力 out から作る。出力が空 (git が起動できない等) で line も空なら、
// 起動の失敗 cause の文を理由にする (空のトーストにしない)。
func newGitOutputError(line string, out []byte, cause error) error {
	if strings.TrimSpace(line) == "" && cause != nil {
		line = cause.Error()
	}
	return &gitOutputError{line: line, Output: strings.TrimSpace(string(out))}
}

// gitGenericLines は理由の行に選ばない決まり文句 (本当の理由は別の行にある: ssh の接続の失敗・remote の説明)。
var gitGenericLines = []string{
	"fatal: Could not read from remote repository.",
	"error: failed to push some refs",
	"Please make sure you have the correct access rights",
	"and the repository exists.",
}

// isInformationalGitLine は失敗の理由ではないお知らせの行 (`notice:` / `warning:` / `info:`、remote の進み具合など)。
func isInformationalGitLine(l string) bool {
	for _, p := range []string{"notice:", "warning:", "info:", "remote: ", "Enumerating ", "Counting ", "Compressing ", "Writing ", "Total "} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return isRefUpdateLine(l)
}

// isRefUpdateLine は通った ref の更新の行 (`abc..def  main -> main`・`* [new branch]`・`= [up to date]`)。送り先が複数の push では、
// 先の送り先の成功の行が後の送り先の失敗の理由より前に出る。拒否 (`! [`) は理由なので数えない。
func isRefUpdateLine(l string) bool {
	return strings.Contains(l, " -> ") && !strings.HasPrefix(l, "!")
}

func isGenericGitLine(l string) bool {
	if strings.HasPrefix(l, "hint:") || strings.HasPrefix(l, "To ") || strings.HasPrefix(l, "From ") {
		return true
	}
	for _, g := range gitGenericLines {
		if strings.HasPrefix(l, g) {
			return true
		}
	}
	return false
}

// gitFailureLine は git の出力から理由の 1 行を選ぶ。優先順: 衝突の行 (`CONFLICT`) → remote が書いた理由
// (`remote: error:` / `remote: fatal:`) → ref の拒否 (`! [`) → 決まり文句でない `fatal:` / `error:` →
// ssh の接続・認証の失敗 → 決まり文句の `fatal:` / `error:` → 決まり文句でない行 → 最初の空でない行。
// 🚨 git の出力の 1 行目をそのまま使わない (push は `To <remote>`、pull は `From <remote>` で始まる)。決まり文句
// (`fatal: Could not read from remote repository.` など) も選ばない: 本当の理由はその前の行にある
func gitFailureLine(out string) string {
	lines := strings.Split(out, "\n")
	pick := func(match func(string) bool) string {
		for _, l := range lines {
			if t := strings.TrimSpace(l); t != "" && match(t) {
				return t
			}
		}
		return ""
	}
	for _, match := range []func(string) bool{
		func(l string) bool { return strings.HasPrefix(l, "CONFLICT") },
		func(l string) bool {
			return strings.HasPrefix(l, "remote: error:") || strings.HasPrefix(l, "remote: fatal:")
		},
		func(l string) bool { return strings.HasPrefix(l, "! [") },
		func(l string) bool {
			return (strings.HasPrefix(l, "fatal:") || strings.HasPrefix(l, "error:")) && !isGenericGitLine(l)
		},
		func(l string) bool { return strings.HasPrefix(l, "ssh:") || strings.Contains(l, "Permission denied") },
		// 決まり文句でもお知らせでもない行 (`ERROR: Repository not found.` / `Host key verification failed.` など、
		// 接頭辞を持たない本当の理由) は決まり文句の fatal より前
		func(l string) bool { return !isGenericGitLine(l) && !isInformationalGitLine(l) },
		// 🚨 明確な理由が無いときは、お知らせの行 (ssh のラッパーの notice など) より決まり文句の fatal / error を選ぶ
		func(l string) bool { return strings.HasPrefix(l, "fatal:") || strings.HasPrefix(l, "error:") },
		func(l string) bool { return !isGenericGitLine(l) && !isRefUpdateLine(l) }, // 通った ref の更新は失敗の理由にしない
		// 通った ref の更新の行しか無ければ "" (理由が無い。newGitOutputError は起動の失敗の文へ落とす)
		func(l string) bool { return !isRefUpdateLine(l) },
	} {
		if l := pick(match); l != "" {
			return l
		}
	}
	return ""
}

// pushRetryHint は選んだ理由の行が「remote が先に進んでいて拒否された」ときだけ次の手を添える。
// 🚨 出力全体からは判定しない: 別の ref の non-fast-forward や hook の説明文の語を拾って、保護ブランチ・hook・権限の拒否
// (pull しても通らない) に pull を勧めてしまう
func pushRetryHint(line string) string {
	if strings.HasPrefix(line, "! [rejected]") && (strings.HasSuffix(line, "(fetch first)") || strings.HasSuffix(line, "(non-fast-forward)")) {
		return " (u で pull してから b で push してください)"
	}
	return ""
}

// pullCleanup は走行中の pull (と conflict 時の rebase --abort 後始末) の完了 latch。
// bubbletea は tea.Cmd の goroutine を待たずに Run を抜けるため、quit で pull が cancel
// された直後に main が os.Exit すると、「quit で cancel された場合こそ後始末が要る」はずの
// abort (runGitPullRebase 内) が走り切る前にプロセスごと消え、repo に rebase-merge が残る。
// 登録は tea.Cmd の closure 側 (actionModal.handleKey)、看取りは main.go の waitPullCleanup。
//
// 🚨 **sync.WaitGroup ではなく app.CleanupLatch を使う**。登録が
// tea.Cmd の closure 側なので、**カウント 0 での Add が Wait と同時に走りうる**形になっている。
// WaitGroup はそれを禁じており、`race.Enabled` に囲まれていない panic
// (`sync: WaitGroup misuse: Add called concurrently with Wait`) なので **production でも落ちうる**。
// 現状は登録地点が 1 か所で pull も `a.pulling` が二重起動を塞ぐため発火経路は未確認だったが、
// 同じ形の doctor 側 (doctorview の doctorCleanup) は登録地点が 3 つあり `-race` で実際に赤くなった。
// 「今は当たらない」に依存せず、構造で閉じる。
var pullCleanup app.CleanupLatch

// waitPullCleanup は走行中の pull 後始末を看取ってから戻る (main の終了直前用)。
// 待ちは runGitTimeout (gitOpTimeout) と WaitDelay で構造的に有限。すぐ終わらないときだけ
// 理由を出す (無言で固まったように見せない)。
func waitPullCleanup() {
	// wait() は channel を返すだけでブロックしないので、goroutine を挟まず同期に取る
	// (doctorview.WaitDoctorCleanup と同じ形。WaitGroup のように Wait() をブロックさせないので goroutine は要らない。
	// goroutine を挟むと latch を読む瞬間だけ非決定になる)
	done := pullCleanup.Wait()
	select {
	case <-done:
		return
	case <-time.After(200 * time.Millisecond):
		fmt.Fprintln(os.Stderr, "glogx: pull の後始末 (git rebase --abort) を待っています...")
	}
	<-done
}

// runGitPullRebase はテストで実 pull しないための差し替え点。conflict で rebase が
// 途中停止したら自動で abort して pull 前の状態へ戻す (TUI 内に「rebase 進行中」の
// 壊れた状態を残さない。解決が必要な conflict はシェルでやるべき作業)。
//
// git pull --rebase は tracked の未コミット変更 (staged/unstaged) があると
// "cannot pull with rebase: You have unstaged changes" で拒否する (untracked は無害)。
// 素の git エラーは分かりにくいので、事前に検知して glogx らしい案内を返す (自動 stash は
// しない: 復元 pop の衝突で working tree に壊れた状態を残しうるため。ユーザー選定 2026-07-22)。
var runGitPullRebase = func(ctx context.Context) error {
	// 途中状態の検査を作業ツリーの検査より先に回す。conflict で止まった rebase / merge は作業ツリーが汚れているので、
	// 逆の順だと「commit か stash して」と案内し、rebase の途中で commit を勧めてしまう
	op, opErr := operationInProgress()
	if opErr == nil && op != "" {
		return fmt.Errorf("%s の途中なので pull (--rebase) しません。シェルで続けるか中止して片付けてから u で再度 pull してください", op)
	}
	if st, stErr := noPromptGitCmd(ctx, "status", "--porcelain").Output(); stErr == nil && pullBlockedByDirtyTree(string(st)) {
		return errors.New("未コミットの変更があるため pull (--rebase) できません。commit か stash してから u で再度 pull してください")
	}
	// 🚨 ユーザーが自分で止めている rebase (`git rebase -i` の edit / break・conflict の途中) があるなら pull しない。
	// 作業ツリーは clean なので上の検査を通り、pull は失敗し、下の後始末が**ユーザーの rebase を abort して**進めていた
	// 成果を捨てていた (2026-10-02 の監査で前提を再現)。後始末の abort は「pull の前には rebase が無かった」と
	// 確かめられたときだけにする (確かめられないなら、その rebase が pull の起こしたものだと言えないので触らない)
	// rebase 以外の途中状態 (cherry-pick / revert / merge / 複数の pick の sequencer) も断る。空になった cherry-pick で止まった状態は
	// 作業ツリーが clean で、pull --rebase がその CHERRY_PICK_HEAD を消していた
	// 🚨 検査は fetch の前の 1 回だけ。fetch の最中 (ネットワークの数秒) に別の端末で rebase を始めると、その rebase を
	// pull のものと区別できず、pull が conflict すると後始末が abort しうる (2026-10-02 に指摘された。同じ repo で
	// u を押した数秒のうちに手で rebase を始めた場合だけで、記録に留める)
	out, err := gitPullRebase(ctx)
	if err == nil {
		return nil
	}
	// 🚨 以降の rev-parse / abortRebase は pull の ctx を使わない (runGitTimeout の独立 timeout):
	// quit で pull が cancel された場合こそ rebase 途中状態の後始末が要るのに、cancel 済み ctx を
	// 渡すと abort が実行されないまま repo に rebase-merge が残る。独立 timeout なら quit 後も
	// 後始末が走り、かつハング (.git ロック競合等) しても有限で終わる。
	// opErr の条件が効くのは、pull の前の rev-parse だけが一時的に失敗した (ロック競合・時間切れ) ときだけで、
	// テストでは作れない (外す変異は緑のまま。2026-10-02)。前が分からないなら、その rebase を pull のものと言えない
	if opErr == nil { // ここに来るのは「pull の前は何の途中でもない」と確かめられたときだけ
		if after, afterErr := rebaseInProgress(); afterErr == nil && after {
			return abortRebase(out)
		}
	}
	return newGitOutputError(gitFailureLine(string(out)), out, err)
}

// pullAttempts は別の fetch と重なって止まった pull を打つ回数の上限 (最初の 1 回を含む)。
const pullAttempts = 3

// gitPullRebase は git pull --rebase を打ち、同じ checkout の別の fetch と重なって止まったときだけ打ち直す。
//
// 打ち直さずに済むように fetch と rebase へ分けることはしない。git pull と結果が変わる repo が多い:
//   - remote で消えた branch: 手元に残った古い ref への rebase が成功し、pull できたように見える
//   - branch の remote が URL (`gh pr checkout` で取った fork の PR): remote-tracking の ref が無く rebase できない
//   - fast-forward: merge ではなく rebase になり、post-merge hook (git-lfs・husky) が走らない
//   - submodule.recurse=true: submodule の作業ツリーが更新されない
//   - rebase.forkPoint=false: remote が force-push で捨てた commit が手元に残る (pull はこの設定を見ない)
//   - 途中で glogx を終える: checkout をする git が直接の子になって SIGKILL され、index.lock が残る
func gitPullRebase(ctx context.Context) (out []byte, err error) {
	for range pullAttempts {
		out, err = noPromptGitCmd(ctx, "pull", "--rebase").CombinedOutput()
		if err == nil || ctx.Err() != nil || !pullHitConcurrentFetch(string(out)) {
			break
		}
	}
	return out, err
}

// pullHitConcurrentFetch は、pull が別の fetch と重なって止まったときの文が出力にあるかを返す。git pull は fetch が書いた
// .git/FETCH_HEAD を読み直して rebase 先を決めるので、間に書き換えられるとこのどれかで止まる。どれも commit と作業ツリーを
// 変える前なので、打ち直してよい。「no such ref was fetched」は remote で消えた branch でも出る (そのときは打ち直しても同じ文で終わる)。
func pullHitConcurrentFetch(out string) bool {
	for l := range strings.Lines(out) {
		l = strings.TrimSpace(l)
		// 行の形で見る: 衝突した commit の件名 (`error: could not apply …`) に同じ文があっても拾わない
		if strings.HasPrefix(l, "fatal: Cannot rebase onto multiple branches") ||
			strings.HasPrefix(l, "from the remote, but no such ref was fetched") ||
			strings.HasPrefix(l, "merge: ") && strings.HasSuffix(l, "not something we can merge") {
			return true
		}
	}
	return false
}

// rebaseInProgress は今の repo で rebase が途中で止まっているか (git dir の下に rebase-merge / rebase-apply があるか)。
// git dir を引けないときは err を返す (呼び出し側は「分からない」を「途中ではない」に丸めない)。
func rebaseInProgress() (bool, error) {
	op, err := gitDirMarker("rebase-merge", "rebase-apply")
	return op != "", err
}

// operationInProgress は途中で止まっている git の操作の名前を返す (無ければ "")。pull の前に断る判定に使う。
func operationInProgress() (string, error) {
	names := map[string]string{
		"rebase-merge": "rebase", "rebase-apply": "rebase / am", "MERGE_HEAD": "merge",
		"CHERRY_PICK_HEAD": "cherry-pick", "REVERT_HEAD": "revert", "sequencer": "cherry-pick / revert",
		"BISECT_LOG": "bisect", // branch の上で bisect を始めた直後は pull が branch を動かす
	}
	marker, err := gitDirMarker("rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer", "BISECT_LOG")
	return names[marker], err
}

// gitDirMarker は git dir の下にある最初の印 (ファイルかディレクトリ) の名前を返す (無ければ "")。
func gitDirMarker(markers ...string) (string, error) {
	gitDir, err := gitexec.RunGitTimeout("rev-parse", "--git-dir")
	if err != nil {
		return "", err
	}
	dir := strings.TrimSuffix(gitDir, "\n") // 改行だけを外す (末尾が空白のパスを削らない。issues.ResolveRepoRoot と同じ)
	for _, name := range markers {
		if _, statErr := os.Stat(dir + "/" + name); statErr == nil {
			return name, nil
		}
	}
	return "", nil
}

// abortRebase は途中停止した rebase を中断し、結果に応じたメッセージを返す。
// abort 自体が失敗したら「元に戻した」とは主張せず (壊れた状態が残っている可能性がある)、
// 手動復旧を促す。out は pull --rebase の出力 (conflict 内容の提示用)。
func abortRebase(out []byte) error {
	conflict := gitFailureLine(string(out))
	if _, err := gitexec.RunGitTimeout("rebase", "--abort"); err != nil {
		// abort が失敗した理由 (index.lock が残っている等) も出す。無いと「手動で abort して」も同じ理由で失敗する
		why := strings.TrimSpace(app.FirstLine(err.Error()))
		detail := append(append([]byte(nil), out...), []byte("\n\n--- git rebase --abort ---\n"+err.Error())...)
		return newGitOutputError("conflict のため rebase 中断を試みましたが失敗しました ("+why+")。手動で `git rebase --abort` してください: "+conflict, detail, err)
	}
	return newGitOutputError("conflict のため rebase を中断して元に戻しました: "+conflict, out, nil)
}

// pullBlockedByDirtyTree は git status --porcelain の出力に rebase を阻む tracked 変更
// (staged / unstaged) が含まれるかを返す純関数。untracked (先頭 "??") は rebase を阻まない
// ため無視する。git status は内部で index を refresh するので stat-dirty の偽陽性は出ない。
func pullBlockedByDirtyTree(porcelain string) bool {
	for _, line := range strings.Split(porcelain, "\n") {
		if line == "" || strings.HasPrefix(line, "??") {
			continue
		}
		return true
	}
	return false
}

// updateTimeout は claude update の上限。通常の自己更新 (npm/ダウンロード) はこれより十分速く
// 完了するため、到達したら更新が本当にハングしている合図。この上限が無いと updating 中は
// q/Ctrl-C を握りつぶす (handleKey の updating ガード) 設計上、無限ハング時に端末を外部から
// kill するしか脱出できず、子プロセスが孤児化し raw mode も残る。寛大な値で「更新中は中断させ
// ない」意図を保ちつつ、病的なハングだけを断ち切る。
const updateTimeout = 5 * time.Minute

// runCLIUpdate は CLI 自己更新の共通実装 (claude / codex で 1 行単位に同一だった鏡像 2 本を
// 一本化。差はコマンド名とバージョン取得関数だけ)。update 前後の CLI バージョンを挟んで取得し
// (何→何に変わったか表示するため)、CLI を自己更新する。remote に触るが git ではないので
// noPromptGitCmd は使わない (対話プロンプトは CLI 側の責務)。updateTimeout で context を張り、
// 無期限ブロックを防ぐ (超過時は updateMsg{err} 経由で updating が必ず解ける)。
func runCLIUpdate(name string, fetchVersion func(context.Context) string) (before, after, note string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	before = fetchVersion(ctx)
	// 🚨 WaitDelay が必須 (subproc.CommandContext が張る)。ctx の deadline が kill するのは直接の
	// 子だけで、子が残した孫が親のパイプを握っていると CombinedOutput は孫が閉じるまで戻らない
	// (理由は subproc.WaitDelay の doc)。戻らないと updateMsg が発行されず
	// actModal.updating が立ったままになり、上の updateTimeout が約束している
	// 「超過時は必ず解ける」が成立しない = updating 中は q も Ctrl-C も握り潰す設計なので
	// TUI から二度と抜けられなくなる。
	cmd := subproc.CommandContext(ctx, name, "update")
	out, e := cmd.CombinedOutput()
	if e != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return before, "", "", fmt.Errorf("%s update がタイムアウトしました (%s)", name, updateTimeout)
		}
		// 出力が無い失敗 (CLI が PATH に無い・シグナルで終わった) は理由を e から取る。末尾行だけだとトーストが「更新に失敗: 」で終わる
		if line := gitdata.LastLine(strings.TrimSpace(string(out))); line != "" {
			return before, "", "", errors.New(line)
		}
		return before, "", "", e
	}
	after = fetchVersion(ctx)
	// 成功時も出力の末尾行を返す。🚨 捨てないこと: CLI は「更新しなかった」ときも exit 0 で
	// 成功するため (codex は自前の stale なキャッシュを見て "Codex is already up to date." を
	// 出して終わる。実測 2026-09-03 / ~/.codex/version.json が 44 日前で止まっていた)、
	// before == after だけでは「最新だった」のか「CLI が更新をサボった」のかを区別できない。
	// この行が唯一その理由を持っている。
	return before, after, gitdata.LastLine(strings.TrimSpace(string(out))), nil
}

// runClaudeUpdate はテストで実 update しないための差し替え点。
var runClaudeUpdate = func() (before, after, note string, err error) {
	return runCLIUpdate("claude", usage.FetchVersion)
}

// runCodexUpdate はテストで実 update しないための差し替え点 (runClaudeUpdate の codex 版)。
// `codex update` は codex CLI の自己更新サブコマンド (0.144 で実在確認 2026-08-09)。
var runCodexUpdate = func() (before, after, note string, err error) {
	return runCLIUpdate("codex", fetchInstalledCodexVersion)
}

// runJobRerun はテストで実 rerun しないための差し替え点 (本体は jobRerun)。
var runJobRerun = func(ctx context.Context, repo gitdata.Repo, jobID int64) error {
	return jobRerun(ctx, gitdata.ExecRunner, repo, jobID)
}

// jobRerun は失敗 job を GitHub Actions 上で再実行する (`gh run rerun --job <id>`)。
// run 全体でなく job 単位なのは、パネルのフォーカス単位が job であり run id を
// 保持していないため。認証は gh へ委譲。
func jobRerun(ctx context.Context, run gitdata.CommandRunner, repo gitdata.Repo, jobID int64) error {
	_, stderr, err := run(ctx, "gh", "run", "rerun",
		"--job", strconv.FormatInt(jobID, 10), "-R", repo.Owner+"/"+repo.Name)
	if err != nil {
		detail := gitdata.LastLine(string(stderr))
		if detail == "" {
			detail = err.Error()
		}
		return errors.New(detail)
	}
	return nil
}

// localCmdTimeout は tmux などローカルの補助コマンドの実行上限 (クリップボードは subproc/clipboard の Timeout)。
// ハングしても機能が 1 つ欠ける (prefix ガード無効など) だけで済む操作なので、
// gitOpTimeout (30s) より短く切る。tea.Cmd の goroutine や Update の同期経路から呼ばれる
// ため、上限が無いと応答しないサーバ (tmux デッドロック) で goroutine と
// 子プロセスが glogx 終了まで残る。
const localCmdTimeout = 5 * time.Second

// loadTmuxPrefix は tmux サーバの現在の prefix を bubbletea キー表記で返す
// ("" = tmux 外 / 取得失敗 / 未対応表記)。テストが差し替えるので var。
var loadTmuxPrefix = func() string {
	// ctx の kill は直接の子にしか効かず、tmux サーバ側が I/O fd を握ると Wait が戻らない
	// (理由は subproc.WaitDelay の doc。以降のクリップボード系も同じ)
	return termcaps.TmuxPrefix(os.Getenv("TMUX"), subproc.Output)
}

// scratchSessionName は scripts/tmux_scratch_popup.sh が作るセッションの名前の写し (一致は TestScratchSessionNameMatchesScript)。
const scratchSessionName = "scratch"

// scratchClientOption は glogx を開いた tmux クライアントの名前を持つ tmux のユーザーオプション。_tmux.conf の g / C-g の bind が
// popup を開く直前に `set -gF` で書く。
// 🚨 popup のコマンドの環境変数 (VAR=#{client_name} / display-popup -e) では渡せない: 3.7c ではどちらも format が展開されず
// 字面のまま届く (隔離サーバで実測 2026-11-12)。
const scratchClientOption = "@glogx_client"

// scratchClientEnv は loadScratchClient が読んだ結果を、再起動 (restartSelf の exec) へ引き継ぐ環境変数。値は "<pid>:<client>"
// (client が空なら scratch の外)。
// 🚨 再起動でオプションを読み直さない: 再起動は bind を通らないので、オプションには別の端末が後から書いた値が入っている。
// 🚨 pid を付けて自分の値だけを信じる: 環境変数は子に引き継がれ、e で開いた nvim の中から起こした glogx が同じ scratch を閉じると、
// 待っている親の glogx が後始末をせずに SIGHUP で落ちる。exec の再起動は pid が変わらない。
const scratchClientEnv = "GLOGX_SCRATCH_CLIENT"

// loadScratchClient は glogx を開いたクライアントが scratch セッションに居ればその名前を返す ("" = scratch の外 / tmux 外)。
// err は tmux にオプションを読めない・消せないとき (prefix の後の t で scratch を閉じる機能が無効になる)。
//
// 🚨 target 無しの `display -p '#{session_name}'` で聞かない: popup の中の TMUX が持つセッション番号は、popup を開いた
// セッションと一致しない (3.7c を隔離サーバで実測 2026-11-12: main の popup でも scratch を返した)。それで判定すると、
// 別の端末で開いている scratch を閉じる。クライアントは bind から名指しで受け、そのクライアントのセッションを聞く。
var loadScratchClient = func() (string, error) {
	if os.Getenv("TMUX") == "" {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), localCmdTimeout)
	defer cancel()
	return resolveScratchClient(os.Getpid(), os.LookupEnv, os.Setenv, func(args ...string) (string, error) {
		return subproc.Output(ctx, "tmux", args...)
	})
}

// resolveScratchClient は自分の pid の印が付いた環境変数があればそれを使い、無ければ tmux のオプションを読んで結果を環境変数に残す。
// 失敗したときも空の結果を残す: 残さないと、その後の再起動がオプションを読み直し、別の端末の bind が書いた名前を拾う。
func resolveScratchClient(pid int, lookup func(string) (string, bool), setenv func(string, string) error, tmux func(...string) (string, error)) (string, error) {
	self := strconv.Itoa(pid) + ":"
	if v, ok := lookup(scratchClientEnv); ok && strings.HasPrefix(v, self) {
		return strings.TrimPrefix(v, self), nil
	}
	client, err := readScratchClientOption(tmux)
	if serr := setenv(scratchClientEnv, self+client); serr != nil && err == nil {
		err = serr
	}
	return client, err
}

// readScratchClientOption は bind が書いたクライアントの名前を読んで消し、そのクライアントが scratch に居ればその名前を返す。
//
// オプションは読んだら消す。残すと、popup の外で起動した glogx や後の起動が、もう居ないクライアントの名前
// (pty の名前なので別の端末の scratch に再利用されうる) を読む。2 つの端末でほぼ同時に bind を押すと、先の glogx が
// 後の端末の名前を読む窓は残る (起動から読むまでの数十 ms。後の glogx は空を読み、閉じる機能が無いだけになる)。
func readScratchClientOption(tmux func(...string) (string, error)) (string, error) {
	opt, err := tmux("show-options", "-gqv", scratchClientOption)
	if err != nil {
		return "", fmt.Errorf("tmux の %s を読めません: %w", scratchClientOption, err)
	}
	name := strings.TrimSpace(opt)
	if name == "" {
		return "", nil
	}
	if _, err := tmux("set-option", "-gu", scratchClientOption); err != nil {
		return "", fmt.Errorf("tmux の %s を消せません: %w", scratchClientOption, err)
	}
	return pickScratchClient(name, func(c string) (string, error) {
		return tmux("display-message", "-p", "-c", c, "#{client_session}")
	}), nil
}

// pickScratchClient は client のセッションが scratch ならその名前を返す ("" = scratch の外)。
// 問い合わせの失敗も scratch の外にする: 閉じた後の popup のクライアントは居なくなっているのが普通で、閉じる機能が無いだけで済む。
func pickScratchClient(client string, sessionOf func(client string) (string, error)) string {
	out, err := sessionOf(client)
	if err != nil || strings.TrimSpace(out) != scratchSessionName {
		return ""
	}
	return client
}

// runTmuxDetachClient は scratch の入れ子のクライアントを detach する (scratch の popup が閉じる)。
// scripts/tmux_scratch_popup.sh の閉じる側と同じ操作。glogx が後始末を済ませて抜けた後に main が呼ぶ。テストが差し替えるので var。
var runTmuxDetachClient = func(client string) error {
	ctx, cancel := context.WithTimeout(context.Background(), localCmdTimeout)
	defer cancel()
	out, err := subproc.CommandContext(ctx, "tmux", "detach-client", "-t", client).CombinedOutput()
	if err != nil {
		if line := app.FirstLine(strings.TrimSpace(string(out))); line != "" {
			return errors.New(line)
		}
		return err
	}
	return nil
}
