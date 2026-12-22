// Package statusview は glogx の status viewer (s): git status の読み取りと worktree の区画分け・描画。
// 仕様は docs/status-viewer-spec.md。
package statusview

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jiikko/dotfiles/src/tuikit/anim"
	"github.com/jiikko/dotfiles/src/tuikit/confirm"
	"github.com/jiikko/dotfiles/src/tuikit/layout"
	"github.com/jiikko/dotfiles/src/tuikit/listnav"

	"glogx/internal/app"
	"glogx/internal/crosskey"
	"glogx/internal/gitexec"
	"glogx/internal/linecache"
	"glogx/internal/term"

	tea "charm.land/bubbletea/v2"
)

// status viewer (s キー) — 未コミットの変更を一覧し、stage / unstage / 変更を捨てる を行う全画面ビュー。
// 読み書きの規約 (何を読むか・何を絶対にしないか) の一次情報は docs/status-viewer-spec.md。
//
// この型は「一覧 + プレビュー + 確認」の状態機械と描画だけを持ち、browseModel の状態は知らない
// (issuesView と同じ契約)。操作結果は notice に置いて browseModel がトーストにする。
//
// 🚨 一覧は毎回 git status から作り直す派生ビューであり、stage の結果をローカルの配列へ書いて
// 済ませない。glogx は「別プロセス (Claude Code / $EDITOR / git pull) が同じツリーを同時に編集する」
// 環境で使うため、書き換え型は外部編集が入った瞬間に画面が嘘になる (spec 5 節)。
type StatusView struct {
	shown   bool
	loaded  bool // 一度読み込みを完了したか (取り直し中に前回の結果を出してよいかの判定)
	loading bool // git status 実行中 (スピナー + 二重発行の防止)
	// loadReq は「今の木を読んでほしい」の番号。読み込み中に stage / discard / pull などで木が変わったら進め、
	// その前に始まった読み込みの結果は当てずに読み直す (当てると変わる前の一覧が次の poll まで戻る)
	loadReq int

	st   worktreeStatus
	rows []worktreeRow // st.ordered() (表示順)。カーソルはこの index を指す
	err  string        // 直近の読み取り失敗 ("" = 成功)

	cursor int
	offset int // 窓の先頭 (表示行 index。セクション見出しを含む数え方)

	// displayIndex のメモ。行構成は rows だけで決まり、cursor は
	// 「index 内のどこを指すか」にしか影響しないので、両者を分けて持つ
	// (カーソル移動で行構成を作り直さない)。
	//
	// 🚨 有効性の判定は **rows の裏の配列が同じか** で行う (idxRows)。世代カウンタに
	// しないのは、rows への代入箇所が増えたときに「カウンタを上げ忘れる」経路を作らない
	// ため — 新しいスライスを代入すれば裏の配列が変わり、メモは自動的に無効になる。
	// この設計が依存する不変条件は 1 つ: **v.rows へは常に新しいスライスを代入する**
	// (同じ配列を in-place で書き換えない)。現状の代入は receive と applyFresh にあり、
	// どちらも ordered() が make した新しい配列を入れるので満たしている。
	//
	// 🚨 箇所数をここに書かない (すぐ嘘になる)。数え直すときは `grep 'v\.rows ='` では
	// 足りない — applyFresh は `v.st, v.rows, ... = st, st.ordered(), ...` の**タプル代入**で、
	// このパターンに当たらない (実際に 2 箇所と数え落とした。2026-08-14 の R1 レビューと
	// 並行セッションの双方が独立に指摘)。`grep 'rows[ ,]'` 等で広めに拾うこと。
	// in-place で書き換える経路を足すならここも直す —
	// TestDisplayIndexCacheStaleOnInPlaceMutation がその穴を明示している。
	idxCache []statusDisplayLine
	idxRows  []worktreeRow // メモを作ったときの rows (裏の配列の同一性で有効性を見る)
	idxAt    []int         // rows の添字 -> idxCache 内の位置 (cursorAt を O(1) で出す)

	// preview はプレビュー / 全画面 diff が共有する取得結果 (line_cache.go)。キーは previewKey
	// (パス + XY) なので、外部編集で内容が変わると自然にキャッシュミスになる (古い diff を
	// 出し続けない)。上限超過分の evict と取得の単発化は lineCache が持つ。
	preview linecache.Cache
	// previewSeq はカーソル移動のデバウンス世代。キーリピート中に 1 行ごとに git を起動しない
	// ため、止まってから statusPreviewDebounce 後の tick だけが取得を発行する。
	previewSeq int

	// pager は d で開く全画面 diff ("" = 閉じている)。行は preview と同じキャッシュを読む。
	pagerKey   string
	pagerTitle string
	pager      listnav.Pager

	// discard は X の確認 (zero value = 確認なし)。確認に出した時点の行を丸ごと持つ:
	// 実行時に git status を取り直して一致を検証するため (spec 4 節の不変条件 1)。
	discard    worktreeRow
	discarding bool
	// discardPrint は X の確認に入ったときの行の指紋 (rowPrint)。y の直前に取り直して一致しなければ捨てない
	// (確認中に別プロセスが中身だけを変えた = XY は同じ ` M` のまま、を捕まえる。spec 4 節の不変条件 1)
	discardPrint string
	// cachePrints はキャッシュ (preview) にある diff を取ったときの行の指紋 (キーは previewKey。"" = 確かめられなかった)。
	// キャッシュと同じ寿命 (捨てるのは dropPreviews)。取得に失敗した diff の指紋は持たない (見せていないので、描いても
	// seenPrints を進めない)
	cachePrints map[string]string
	// seenPrints はそのキーで最後に**描いた** diff の指紋 (プレビュー欄・全画面 diff。markSeen)。X で今の指紋と比べ、違えば
	// 「最後に見せた diff と今の中身が違う」ので確認に入らずプレビューを読み直す。受け取っただけの diff (1 カラムで欄が
	// 無い・カーソルが別の行) では進めない。🚨 キャッシュと一緒に捨てない: 別の行の変化・r・evict でキャッシュを捨てても、
	// ユーザーが最後に見た diff は画面の記憶に残っている。捨てるのは閉じたときだけ
	seenPrints map[string]string
	// busyGen は取得中の札をどの世代の取得が立てたか (キーは previewKey)。札 (preview.Begin) は世代を持たないので、閉じて開き直した
	// 後に旧い世代の結果が着くと、新しい世代の取得が立てた札まで降ろしてしまう。降ろすのは自分の世代の札だけにする
	busyGen map[string]int

	notice     string
	noticeKind app.NoticeKind

	// wantCross は横断キー (crosskey.Is) で「別の全画面へ切り替えたい」の一度きりの信号 (browseModel が
	// takeWantCross で取り出す。閉じ→開きの連携は viewer 単体では完結しないため)。"" = 無し
	wantCross string
	// wantQuit は「q/esc で glogx ごと終了したい」の一度きりの信号 (同上。quit は browseModel の
	// 仕事で、viewer は tea.Quit を出さない)。
	wantQuit bool

	// 開閉の演出 (左端から生える / 左へ縮む)。issuesView と同じく閉じる途中も shown を
	// 立てたままにして、片付けは FinishClose に一本化する。
	slide        anim.Slide
	closeAnimOff bool // テスト用 (zero value = 演出あり。本番の既定を「演出する」に置く)

	// pollArmed / gen は自動更新チェーンの single-flight と世代 (閉じ → 開き直しで古い tick を弾く)。
	pollArmed bool
	gen       int

	// stageQueue は stage / unstage の待ち行列 (先頭が裏で実行中)。押した順に 1 本ずつ走らせる: 並べると index.lock を
	// 取り合って失敗する。🚨 閉じても捨てない (押した操作は実行し、失敗も知らせる)
	stageQueue []stageOp
	stageSince time.Time // 行列が空でなくなった時刻
}

// stageOp は stage / unstage の 1 回分。
type stageOp struct {
	key  string // 同じ対象の連打を 1 回にまとめる鍵
	run  func() error
	ok   string // 成功の通知 ("" = 出さない)
	fail string // 失敗の通知の前置き
}

// StatusStageMsg は stage / unstage 1 回分の結果。
type StatusStageMsg struct{ err error }

const (
	// statusOpenDuration / statusCloseDuration は開閉の所要。issues viewer の引き出し
	// (issuesDrawerDuration) と同じ値: 「板が 1 枚成長する / 縮む」演出は同じ速さに揃える
	// (行ごとに流し込む issues の issuesAnimDuration とは質感が違うので合わせない)。
	statusOpenDuration  = 112 * time.Millisecond
	statusCloseDuration = 112 * time.Millisecond
	// statusPollInterval は自動更新の周期。fsnotify を張らない理由は spec 5 節
	// (作業ツリー全体の再帰 watch は対象数が読めない一方、git status はシェルの prompt が
	// 毎コマンド叩いている程度のコストしかない)。
	statusPollInterval = 1500 * time.Millisecond
	// statusStageNoticeAfter は「stage しています」を出すまでの猶予 (普通の stage は一瞬で終わり、出すとちらつく)。
	statusStageNoticeAfter = 300 * time.Millisecond
	// statusPreviewDebounce はプレビュー取得のデバウンス (カーソルが止まってから取る)。
	statusPreviewDebounce = 120 * time.Millisecond
	// statusPreviewMinWidth は 2 カラムにする下限幅。これ未満は一覧だけの 1 カラムに落ちる
	// (tmux popup / 小さい pane。diff は d で見る)。
	statusPreviewMinWidth = 100
	// statusListMinWidth / statusListMaxWidth は 2 カラム時の一覧側の幅の範囲。
	statusListMinWidth = 34
	statusListMaxWidth = 60
	// statusSepWidth はカラム間の区切り ("│ ") の幅。
	statusSepWidth = 2
	// statusPreviewMaxBytes は untracked ファイルをプレビューのために読む上限バイト数。
	// 行数上限 (statusPreviewMaxLines) だけでは「改行が 1 つも無い巨大ファイル」を全部読んでしまう。
	statusPreviewMaxBytes = 64 * 1024
	// statusPreviewMaxLines はプレビュー欄に流す行数の上限 (全文は d)。窓の高さで切るので
	// 実際にはそれ以下だが、幅整形のコストを高い端末で払わないための上限。
	statusPreviewMaxLines = 200
)

// statusLoadMsg は git status 1 回分の読み取り結果。
type StatusLoadMsg struct {
	st  worktreeStatus
	err error
	gen int
	req int // 読み始めたときの loadReq
}

// statusPollMsg は自動更新の目覚まし (spec 5 節)。
type StatusPollMsg struct{ gen int }

// statusPreviewMsg はプレビュー / 全画面 diff の取得結果。
type StatusPreviewMsg struct {
	// 🚨 gen は必須 (他の 3 メッセージと同じ)。無いと、無効化 (閉じ / r) を跨いで着地した
	// 取得がキャッシュを**復活させ**、以後 begin() に弾かれて取り直しが二度と走らない
	// (実測: 窓は色付け 5000 行で 200ms 超)。
	gen   int
	key   string
	lines []string
	err   error
	print string // diff を取る直前に採った行の指紋 (rowPrint。"" = 確かめられなかった)
}

// statusPreviewTickMsg はカーソル移動のデバウンス満了。seq が現在の世代と一致するときだけ取得する。
type StatusPreviewTickMsg struct {
	seq int
	gen int
}

// statusRenderOpts は描画に必要な外側の情報 (issuesRenderOpts と同じ役割)。
//
// 🚨 cursorPaint を受け取らない: browseModel の cursorEmphasis は行を contentWidth まで
// 塗るので、2 カラムではプレビュー側まで背景色が伸びる。カーソル強調は一覧カラムの幅で
// 完結させる必要があるため、この型が自分で塗る (statusCursorPaint)。
type StatusRenderOpts struct {
	Width   int
	Page    int
	Colored bool
	Spinner string
}

// statusViewport は「今この窓は何行か」+ 色 (キー処理が取得を発行するのに必要)。
//
// 🚨 colored を含むのは issuesViewport と違う点。diff の色付けは取得時に 1 回だけ行い
// (毎フレーム chroma を回さない)、取得を発行するのはキー処理なのでここに必要になる。
// 🚨 **width は持たない**。桁数を使うのは描画側 (`lines(o statusRenderOpts)`) で、
// キー処理は行数しか要らない。`width` を詰めても読み手が 0 件で、doc の
// 「何桁 × 何行か」だけが残る (`issuesViewport` の方は `vp.width` を読むので紛らわしい)。
type StatusViewport struct {
	page    int
	colored bool
}

func NewStatusView() StatusView {
	return StatusView{preview: linecache.New()}
}

// visible は viewer を表示中か (閉じる演出のあいだも true)。
func (v *StatusView) Visible() bool { return v.shown }

// ownsKeys は viewer 自身がキーを解釈し切る状態か (全画面 pager 表示中 / 破棄の y/N 確認中)。
//
// 🚨 browseModel 側の p / b / u / U 横取り (browse_screens.go の routeKeyToStatus) は、この状態では
// 止めなければならない。止めないと viewer が持つキー語彙を外側が奪う:
//   - 全画面 diff の `b` (半ページ戻り) が push 確認に化け、続く Enter (pager を閉じるつもり) で
//     実 push が走る (実測 2026-08-21)
//   - X の破棄確認中の `p` が pull 確認を重ね、hint 行と中央モーダルが逆を指したまま
//     y → y で作業ツリー破棄まで到達する
//
// 「どのキーを奪うか」を外側に列挙する形にすると、viewer 側でキーを増やすたびに同じ穴が空くので、
// 述語 1 つで「今は viewer のもの」を表す (キー名の二重管理を作らない)。
func (v *StatusView) OwnsKeys() bool { return v.pagerKey != "" || v.discarding }

// loading は git status / diff の取得中か (スピナー tick を回し続ける判定用)。
func (v *StatusView) Fetching() bool {
	return v.loading || v.preview.Fetching() || (v.shown && v.Staging())
}

// Staging は stage / unstage が終わっていないか。
func (v *StatusView) Staging() bool { return len(v.stageQueue) > 0 }

// enqueueStage は stage / unstage を行列に足し、走っているものが無ければ始める。
func (v *StatusView) enqueueStage(op stageOp) tea.Cmd {
	if slices.ContainsFunc(v.stageQueue, func(q stageOp) bool { return q.key == op.key }) {
		v.setNotice("同じ stage が終わるのを待っています", app.NoticeRefused)
		return nil
	}
	v.stageQueue = append(v.stageQueue, op)
	if len(v.stageQueue) > 1 {
		return nil
	}
	v.stageSince = app.TimeNow()
	return v.runStage()
}

func (v *StatusView) runStage() tea.Cmd {
	if !v.Staging() {
		return nil
	}
	run := v.stageQueue[0].run
	return func() tea.Msg { return StatusStageMsg{err: run()} }
}

// ReceiveStage は終わった 1 回分を知らせ、一覧を読み直して次を始める。
func (v *StatusView) ReceiveStage(msg StatusStageMsg) tea.Cmd {
	if !v.Staging() {
		return nil
	}
	op := v.stageQueue[0]
	v.stageQueue = v.stageQueue[1:]
	switch {
	case msg.err != nil:
		v.setNotice(op.fail+": "+app.FirstLine(msg.err.Error()), app.NoticeError)
	case op.ok != "":
		v.setNotice(op.ok, app.NoticeOK)
	}
	return tea.Batch(v.LoadCmd(), v.runStage())
}

// slideAnimating は開閉のスライド演出中か。tickInterval が 125fps へ上げる判定に使う
// (pager glide は含めない: あちらは他の glide と同じ 60fps で足りる)。
// dupscan:allow intentional 開閉の約束は tuikit の anim.Slide が持ち、ここは main (browse_anim.go の tick の周期) が呼ぶ口の 1 行の委譲。issuesview の同名の口と寄せる先は Slide そのもの
func (v *StatusView) SlideAnimating() bool {
	// 🚨 Animating でなく Unsettled: 片付けの SettleClose は tick からしか呼ばれないので、閉じる演出の
	// 時間が過ぎた拍で tick を止めると閉じかけの姿で固まる。
	return v.slide.Unsettled(app.TimeNow())
}

// animating は開閉の演出中か。spinnerActive (tick チェーンを回すか) がこれを見る
// (issuesView.animating と同じ契約)。
func (v *StatusView) Animating() bool {
	if v.pager.Animating() {
		return true // 本文 pager の glide は tick で進むので「アニメ中」に含める
	}
	return v.SlideAnimating()
}

// toggle は viewer の開閉。開くときは status を読み直し、自動更新チェーンを張る。
func (v *StatusView) Toggle() tea.Cmd {
	if v.slide.Closing() {
		v.FinishClose() // 閉じる演出の途中の s は「閉じ切ってから開き直す」
	} else if v.shown {
		v.close()
		return nil
	}
	v.shown = true
	if v.closeAnimOff {
		v.slide.Show()
	} else {
		v.slide.Open(app.TimeNow(), statusOpenDuration)
	}
	return tea.Batch(v.LoadCmd(), v.pollCmd(), v.previewTickCmd())
}

// close は閉じる演出へ入る (演出を切っているときは即座に畳む)。
func (v *StatusView) close() {
	v.slide.Close(app.TimeNow(), statusCloseDuration)
	if v.closeAnimOff {
		v.FinishClose()
	}
}

// settleClose は閉じる演出が終わっていたら畳む (描画・tick のどちらが先でも進むように、
// 判定は 1 箇所へ寄せる。issuesView.settleClose と同じ作法)。
func (v *StatusView) SettleClose() {
	if v.slide.CloseLanded(app.TimeNow()) {
		v.FinishClose()
	}
}

// finishClose は片付けの一本化点 (演出の着地とキーによる即着地の両方がここを通る)。閉じる演出中
// でなければ何もしない — 🚨 この guard は必須: handleKey は毎打鍵でこれを呼ぶ (閉じ演出中のキーを
// viewer に届かせないため) ので、guard が無いと最初のキーで開いている viewer が畳まれる。
// 🚨 gen を進めるのは、閉じる前に張った自動更新チェーンが開き直した後の状態へ効かないため。
// 戻り値の意味は issuesView.finishClose と同じ契約 (実際に畳んだか)。
func (v *StatusView) FinishClose() bool {
	if !v.slide.EndClose() {
		return false
	}
	v.shown = false
	v.pagerKey, v.pagerTitle = "", ""
	v.pager.Reset()
	v.discarding, v.discard = false, worktreeRow{}
	v.pollArmed = false
	// 🚨 走行中の取得の札を降ろす。降ろさないと閉じた瞬間に飛んでいた git status の結果は
	// 世代違いで捨てられる (receive) 一方 loading が立ったまま残り、次に開いたとき loadCmd が
	// 「取得中」と判断して二度と読み直さない = 古い一覧が永久に居座る。busy も同様に、走行中の
	// diff 取得が返らない限り fetching() が true のままフレーム tick を回し続ける。
	v.loading = false
	v.preview.ClearBusy()
	v.busyGen = nil
	// 🚨 キャッシュ本体も捨てる。キー (section+XY+path) は内容を一意に決めないので、閉じている
	// あいだに外部編集されても XY が動かなければキーが一致し、開き直しても**編集前の diff が
	// 出続ける** (プロセスが生きている限り消えない)。
	v.dropPreviews()
	v.seenPrints = nil // 閉じたら最後に見せた diff も画面から消える (seenPrints の doc)
	v.gen++
	return true
}

// advanceGlide は全画面 diff のスクロール glide を 1 フレーム進める。
func (v *StatusView) AdvanceGlide() {
	v.pager.Advance()
}

// stopGlides は進行中の滑走を全部止める (advanceGlide と対。resize で着地点が古くなったとき)。
func (v *StatusView) StopGlides() {
	v.pager.Stop()
}

// setNotice / takeNotice は操作結果の受け渡し (browseModel がトーストにする)。
// 🚨 ここで無害化する: 通知文はパス・git のエラー出力を素で埋め込む呼び出しが多く、
// 呼び出しごとに包むと必ずどこかが漏れる (自前の静的文だけの通知は無害化しても変わらない)。
func (v *StatusView) setNotice(text string, kind app.NoticeKind) {
	v.notice, v.noticeKind = term.SanitizePlainLine(text), kind
}

func (v *StatusView) TakeNotice() (string, app.NoticeKind) {
	text, kind := v.notice, v.noticeKind
	v.notice = ""
	return text, kind
}

// 木を変えた直後 (stage / discard / pull / push) に呼ぶ。読み込み中なら 2 本目は起こさず、走っている読み込みの結果を
// 捨てて読み直す印を付ける (nil を返して黙って取りこぼすと、変える前の一覧が次の poll まで残る)。
func (v *StatusView) LoadCmd() tea.Cmd {
	if v.loading {
		v.loadReq++
		return nil
	}
	return v.startLoad()
}

// startLoad は読み込みを 1 本起こす。読み込み中なら何もしない。
// 🚨 poll はこちらを呼ぶ (LoadCmd にしない)。poll は木を変えていないので、git status が poll の間隔より
// 遅いときに LoadCmd で番号を進めると、毎回の結果が捨てられて一覧が一度も出なくなる
func (v *StatusView) startLoad() tea.Cmd {
	if !v.shown || v.loading {
		return nil
	}
	v.loading = true
	gen, req := v.gen, v.loadReq
	return func() tea.Msg {
		st, err := loadWorktreeStatus()
		return StatusLoadMsg{st: st, err: err, gen: gen, req: req}
	}
}

// pollCmd は次の自動更新を予約する (自己再アームの独立チェーン)。🚨 フレーム tick に混ぜない:
// 混ぜると viewer を開いている間ずっと 12.5fps で起きることになり、「動くものがある間だけ tick を
// 回す」glogx の設計を崩す (issuesWatch と同じ理由)。
func (v *StatusView) pollCmd() tea.Cmd {
	if !v.shown || v.pollArmed {
		return nil
	}
	v.pollArmed = true
	gen := v.gen
	return tea.Tick(statusPollInterval, func(time.Time) tea.Msg { return StatusPollMsg{gen: gen} })
}

// receivePoll は目覚ましを受けて「読み直し + 次の予約」を返す。世代違い (閉じた後に届いた古い
// チェーン) は何もしない。
func (v *StatusView) ReceivePoll(msg StatusPollMsg) tea.Cmd {
	if msg.gen != v.gen || !v.shown {
		return nil
	}
	v.pollArmed = false
	return tea.Batch(v.startLoad(), v.pollCmd())
}

// receive は git status の結果を反映する。返り値は「プレビューを取り直す予約」(内容が変わった
// ときだけ non-nil)。カーソルは「パスで復元、失われていたらセクション内の
// 同じ位置」へ落とす (spec 4 節の不変条件 2 / 5 節のカーソル規約)。
func (v *StatusView) Receive(msg StatusLoadMsg) tea.Cmd {
	if msg.gen != v.gen {
		return nil // 閉じた後に届いた古い結果 (開き直した画面を上書きしない)
	}
	v.loading = false
	if msg.req != v.loadReq {
		return v.startLoad() // 読んでいる間に木が変わった
	}
	if msg.err != nil {
		v.err = term.SanitizePlainLine(app.FirstLine(msg.err.Error())) // git の stderr を含む (issue 417)
		if !v.loaded {
			v.rows = nil
		}
		return nil
	}
	v.err = ""
	anchorSec, anchorPath, anchorIdx := v.anchor()
	first := !v.loaded
	next := msg.st.ordered()
	changed := !sameRows(v.rows, next)
	v.st = msg.st
	v.rows = next
	v.loaded = true
	if first {
		// 初回だけ Unstaged の先頭から始める (spec 2 節)。開いた直後に触りたいのは「まだ
		// stage していない変更」で、Staged の先頭に置くと毎回 Tab か j を押させることになる
		v.cursor = firstRowOfSection(v.rows, sectionUnstaged)
	} else {
		v.restoreCursor(anchorSec, anchorPath, anchorIdx)
	}
	if !changed {
		return nil
	}
	// 全画面 diff は開いた時点のキー (XY を含む) を持つ。同じファイルの XY が外から変わった (` M` → `MM`) とき
	// 張り直さないと、取り直しはカーソル行の新しいキーにだけ掛かり、pager は閉じるまで「(diff はありません)」になる
	if row, ok := v.current(); ok && v.pagerKey != "" && samePreviewFile(v.pagerKey, previewKey(row)) {
		v.pagerKey = previewKey(row)
	}
	// 内容が変わったら古い diff は捨てる (キーに XY を含めているので大半は当たらないが、
	// 同じ XY のまま中身だけ変わる編集 = 保存し直しでは当たってしまう)。
	// 🚨 走行中の札は残す (clearEntries): 下で取り直しを予約するので、札まで降ろすと
	// 走行中の取得と予約が同じキーを二重に取りに行く。
	v.dropPreviews()
	// 🚨 捨てたら取り直しも予約する。捨てるだけだと、外部編集のたびにプレビュー欄が空になり
	// 「カーソルを動かすまで戻らない」= 別プロセスに作業させながら眺める用途で画面が死ぬ。
	return v.previewTickCmd()
}

// anchor は現在のカーソルの (セクション, パス, セクション内の位置) を返す。
func (v *StatusView) anchor() (worktreeSection, string, int) {
	if v.cursor < 0 || v.cursor >= len(v.rows) {
		return sectionStaged, "", 0
	}
	cur := v.rows[v.cursor]
	idx := 0
	for _, r := range v.rows[:v.cursor] {
		if r.section == cur.section {
			idx++
		}
	}
	return cur.section, cur.path, idx
}

// restoreCursor は anchor の位置へカーソルを戻す。パスが残っていればそこへ、消えていれば
// 同じセクションの同じ位置 (= stage した次のファイル) へ。セクション自体が空になったら
// index を丸めるだけにする。
func (v *StatusView) restoreCursor(sec worktreeSection, path string, idx int) {
	if len(v.rows) == 0 {
		v.cursor = 0
		return
	}
	if path != "" {
		for i, r := range v.rows {
			if r.section == sec && r.path == path {
				v.cursor = i
				return
			}
		}
	}
	// セクション内の同じ位置 (無ければ末尾)
	var inSec []int
	for i, r := range v.rows {
		if r.section == sec {
			inSec = append(inSec, i)
		}
	}
	if len(inSec) > 0 {
		v.cursor = inSec[min(idx, len(inSec)-1)]
		return
	}
	v.cursor = min(v.cursor, len(v.rows)-1)
}

// firstRowOfSection は sec の先頭行の index (無ければ 0 = 全体の先頭)。
func firstRowOfSection(rows []worktreeRow, sec worktreeSection) int {
	for i, r := range rows {
		if r.section == sec {
			return i
		}
	}
	return 0
}

// sameRows は 2 つの行列が (セクション, パス, XY) まで同じか。自動更新で「何も変わっていない」
// ときにキャッシュを捨てないための判定。
func sameRows(a, b []worktreeRow) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].section != b[i].section || a[i].path != b[i].path || a[i].x != b[i].x || a[i].y != b[i].y {
			return false
		}
	}
	return true
}

// current はカーソル行 (行が無ければ false)。
func (v *StatusView) current() (worktreeRow, bool) {
	if v.cursor < 0 || v.cursor >= len(v.rows) {
		return worktreeRow{}, false
	}
	return v.rows[v.cursor], true
}

// previewKey は取得結果のキャッシュキー。XY を含めるので、内容が変わって XY が動いたら
// 自然にミスする。
func previewKey(r worktreeRow) string {
	return strconv.Itoa(int(r.section)) + "\x00" + string([]byte{r.x, r.y}) + "\x00" + r.path
}

// samePreviewFile は 2 つのプレビューのキーが同じセクションの同じファイルを指すか (XY は見ない)。
func samePreviewFile(a, b string) bool {
	as, bs := strings.SplitN(a, "\x00", 3), strings.SplitN(b, "\x00", 3)
	return len(as) == 3 && len(bs) == 3 && as[0] == bs[0] && as[2] == bs[2]
}

// previewTickCmd はカーソル移動のデバウンスを張る (満了時に statusPreviewTickMsg)。
func (v *StatusView) previewTickCmd() tea.Cmd {
	if !v.shown {
		return nil
	}
	v.previewSeq++
	seq, gen := v.previewSeq, v.gen
	return tea.Tick(statusPreviewDebounce, func(time.Time) tea.Msg {
		return StatusPreviewTickMsg{seq: seq, gen: gen}
	})
}

// receivePreviewTick はデバウンス満了を受けて、必要ならカーソル行の diff 取得を発行する。
func (v *StatusView) ReceivePreviewTick(msg StatusPreviewTickMsg, colored bool) tea.Cmd {
	if msg.gen != v.gen || msg.seq != v.previewSeq || !v.shown {
		return nil
	}
	row, ok := v.current()
	if !ok {
		return nil
	}
	return v.fetchDiff(row, colored)
}

// fetchDiff はカーソル行の diff を取る (キャッシュヒット / 取得中なら nil)。
func (v *StatusView) fetchDiff(row worktreeRow, colored bool) tea.Cmd {
	key := previewKey(row)
	if !v.preview.Begin(key) {
		return nil // キャッシュ済み / 取得中
	}
	gen := v.gen // 無効化を跨いだ結果を捨てるため (loadCmd と同じ形)
	if v.busyGen == nil {
		v.busyGen = map[string]int{}
	}
	v.busyGen[key] = gen
	paths := row.pathspecs()
	staged := row.section == sectionStaged
	untracked := row.section == sectionUntracked
	isDir := row.isDir()
	// 🚨 ファイルを直接読む経路だけは repo root と結合する (rows のパスは root 相対で、
	// glogx はサブディレクトリから起動されうる。git 側は pathspec の :(top) で解決している)
	filePath := v.rowFilePath(row)
	root := v.st.root
	return func() tea.Msg {
		// 指紋は diff を取る**前**に採る。採った後・diff の前に中身が変わると、画面の diff は指紋より新しくなるが、
		// X で今の指紋と食い違うので読み直しに倒れる (安全側)。逆順だと古い diff に新しい指紋が付く
		before, _ := rowPrint(root, row)
		var lines []string
		var err error
		if untracked {
			lines, err = untrackedPreview(filePath, isDir)
		} else {
			lines, err = loadWorktreeDiff(paths, staged, colored)
		}
		// 後でも採って比べる: 前だけだと、取得の間に変わって元へ戻った (index を差し替えて戻した) 形で、画面の diff が
		// 指紋の状態のものでなくなる。食い違ったら "" (確かめられなかった) にして、X は読み直しに倒れる
		if after, _ := rowPrint(root, row); after != before {
			before = ""
		}
		return StatusPreviewMsg{gen: gen, key: key, lines: lines, err: err, print: before}
	}
}

// untrackedPreview は untracked 行のプレビュー。git diff の対象外なのでファイルの中身を出す。
// ディレクトリ行 ("dir/" に畳まれたエントリ) は中身を列挙しない (畳まれている情報量のまま出す)。
func untrackedPreview(path string, isDir bool) ([]string, error) {
	if isDir {
		return []string{"(未追跡のディレクトリ)"}, nil
	}
	// 🚨 symlink は中身を出さない: untracked のリンクを辿ると、カーソルを合わせただけで
	// リンク先 (~/.ssh/id_rsa 等) の中身が画面に出る。第三者ブランチに 1 本仕込むだけで成立する
	// ので、リンクであること自体を表示して読まない (issues の isIssueFile と同じ判断)。
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return []string{"(シンボリックリンク。リンク先の中身は表示しません)"}, nil
	}
	// 🚨 ファイル全体を読まない: untracked には巨大な生成物 (動画・アーカイブ) が混ざりうるので、
	// カーソルを合わせただけで数百 MB を掴むことになる。プレビューに必要な先頭だけ読む。
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, statusPreviewMaxBytes)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	body := strings.TrimRight(string(buf[:n]), "\n")
	if body == "" {
		return []string{"(空のファイル)"}, nil
	}
	lines := make([]string, 0, min(strings.Count(body, "\n")+1, statusPreviewMaxLines+1))
	for line := range strings.SplitSeq(body, "\n") {
		if len(lines) >= statusPreviewMaxLines {
			lines = append(lines, "... (これ以降は省略)")
			break
		}
		lines = append(lines, term.SanitizeDetailLine(line))
	}
	return lines, nil
}

// receivePreview は diff 取得の結果を反映する。失敗は「取れなかった」ことをプレビュー欄に
// 出すだけで、トーストにはしない (カーソルを動かすたびに出ると騒がしい)。
func (v *StatusView) ReceivePreview(msg StatusPreviewMsg) tea.Cmd {
	if msg.gen != v.gen {
		// 無効化 (閉じ / r) を跨いで着地した結果。捨てるが、**この取得が立てた札は必ず降ろす** —
		// 降ろさないと begin() がこのキーを永久に弾き、取り直しが走らなくなる。
		// 🚨 別の世代の札 (閉じて開き直した後の取得のもの) は降ろさない: 降ろすと同じキーを二重に取りに行く
		if g, ok := v.busyGen[msg.key]; ok && g != msg.gen {
			return nil
		}
		delete(v.busyGen, msg.key)
		v.preview.Cancel(msg.key)
		// 降ろしたら取り直しも予約する: r は世代を進めた後に取り直しを張るが、この札が残っている間はそれが Begin で弾かれる
		// (札を r で降ろさないのは、走行中の取得と予約が同じキーを二重に取りに行かないため。TestStatusReloadKeepsInFlightMark)
		return v.previewTickCmd()
	}
	delete(v.busyGen, msg.key)
	if msg.err != nil {
		// エラー文は git の stderr や os.Open の生のパスを含む。指紋は持たない (diff を見せていない。cachePrints の doc)
		delete(v.cachePrints, msg.key)
		v.storePreview(msg.key, []string{"(diff を取得できませんでした: " + term.SanitizePlainLine(app.FirstLine(msg.err.Error())) + ")"})
		return nil
	}
	if v.cachePrints == nil {
		v.cachePrints = map[string]string{}
	}
	v.cachePrints[msg.key] = msg.print
	if len(msg.lines) == 0 {
		v.storePreview(msg.key, []string{"(差分はありません)"})
		return nil
	}
	v.storePreview(msg.key, msg.lines)
	return nil
}

// dropPreviews はプレビューのキャッシュと、その指紋を一緒に捨てる (走行中の取得の札は残す。clearEntries の doc)。
// 最後に見せた diff の指紋 (seenPrints) は捨てない。
func (v *StatusView) dropPreviews() {
	v.preview.ClearEntries()
	v.cachePrints = nil
}

// markSeen は key の diff を描いたことを控える (描く箇所が呼ぶ。seenPrints の doc)。取得に失敗した diff は指紋が無いので控えない。
// 🚨 描画の中で状態を書くのはここだけ: 「見せた」は描いたときにしか決まらない (幅・全画面 diff・カーソルで変わる)。
func (v *StatusView) markSeen(key string) {
	p, ok := v.cachePrints[key]
	if !ok {
		return
	}
	if v.seenPrints == nil {
		v.seenPrints = map[string]string{}
	}
	v.seenPrints[seenKey(key)] = p
}

// seenKey は seenPrints のキー: previewKey から XY を外した (セクション, パス)。XY を含めると、確認の前に別プロセスが stage して
// XY が ` M` → `MM` に変わったとき、最後に見せた diff の指紋を引けなくなり、見せていない中身で確認に入る。
func seenKey(previewKey string) string {
	sec, rest, _ := strings.Cut(previewKey, "\x00")
	_, path, _ := strings.Cut(rest, "\x00")
	return sec + "\x00" + path
}

// rowFilePath は行のファイルを直接読むときのパス (rows のパスは root 相対。fetchDiff と同じ結合)。
func (v *StatusView) rowFilePath(row worktreeRow) string {
	if v.st.root != "" {
		return filepath.Join(v.st.root, row.path)
	}
	return row.path
}

// storePreview はキャッシュへ入れて上限を超えたぶんを落とす (表示中のキーは残す)。
func (v *StatusView) storePreview(key string, lines []string) {
	v.preview.Store(key, lines, v.visibleKey())
}

// pagerLines は全画面 diff に出す行 (未取得なら nil)。
func (v *StatusView) pagerLines() []string {
	lines, _ := v.preview.Get(v.pagerKey)
	return lines
}

// visibleKey は今画面に出ているプレビューのキー (evict から守る対象)。全画面 diff を開いて
// いればそちら、無ければカーソル行。
func (v *StatusView) visibleKey() string {
	if v.pagerKey != "" {
		return v.pagerKey
	}
	if row, ok := v.current(); ok {
		return previewKey(row)
	}
	return ""
}

// handleKey は viewer 内のキーを捌く。返り値の tea.Cmd は取得・自動更新の予約
// (browseModel が maybeTick と束ねる)。
//
// 🚨 判定順を変えないこと: 確認モーダル (X) が最優先で、次に全画面 diff (pager)、最後に一覧。
// 逆にすると確認中の j が一覧を動かして「確認に出した行」と「カーソル行」が食い違う。
func (v *StatusView) HandleKey(key string, vp StatusViewport) tea.Cmd {
	// 開く演出中のキーは即着地させる (issues viewer の finishAnim と同じ契約。spec 7 節)。
	// 閉じ演出中のキーはここへ届かない (browseModel が finishClose してから routing する)
	v.slide.LandOpen()
	if v.discarding {
		return v.discardKey(key)
	}
	if v.pagerKey != "" {
		return v.pagerKeyPress(key, vp)
	}
	return v.listKey(key, vp)
}

// discardKey は X の確認中のキー。y/Enter で実行、それ以外はキャンセル (push/pull 確認と同じ語彙)。
//
// 🚨 3 経路で述語が違うのは**意図的**で、揃えない:
//
//	discardKey / actionModal は confirm.IsYes で大文字 `Y` も受理、markNextKey は confirm.IsYesStrict で `Y` は取り消し。
//	071 の結論は「厳格側の `Y` は安全側で閉じる、寛容側は意図どおり実行で失敗シナリオが作れない。
//	厳格側は doc + テストで pin 済みの契約なので、揃える方が不変条件を壊す」。
//	123 (ux 監査) が「寛容側が最も不可逆な X で、厳格側が可逆な操作 = 非対称が危険な向き」という
//	新しい角度を出したが、`Y` を y/N プロンプトで押す行為は「はい」の表明であり**実際の失敗
//	シナリオにはならない**ため却下を維持した。
//	→ 再評価するなら「`Y` を押して意図と違う結果になった」実例を先に作ること。
func (v *StatusView) discardKey(key string) tea.Cmd {
	row, print := v.discard, v.discardPrint
	v.discarding, v.discard, v.discardPrint = false, worktreeRow{}, ""
	if !confirm.IsYes(key) {
		return nil
	}
	return v.runDiscard(row, print)
}

// runDiscard は「確認に出した行」を捨てる。🚨 実行前に git status を取り直して
// (パス, XY) の一致を検証する (spec 4 節の不変条件 1): 確認中に別プロセスがそのファイルを
// 変えていたら、ユーザーが見て判断した対象はもう存在しないので捨てない。
func (v *StatusView) runDiscard(row worktreeRow, print string) tea.Cmd {
	fresh, err := loadWorktreeStatus()
	if err != nil {
		v.setNotice("git status に失敗しました: "+app.FirstLine(err.Error()), app.NoticeError)
		return v.LoadCmd()
	}
	now, ok := fresh.find(row.section, row.path)
	// XY が同じでも中身だけが変わる (` M` のまま別プロセスが書き足す) ので、指紋も比べる (採れなければ中止に倒す)。
	// 🚨 この照合から restore / clean までの間の書き込みは見えない (git に「指紋が一致するときだけ消す」口は無い。spec 4 節)
	nowPrint, perr := rowPrint(v.st.root, row)
	if !ok || now.x != row.x || now.y != row.y || perr != nil || nowPrint != print {
		v.setNotice("確認中に "+row.path+" が変わったため中止しました", app.NoticeRefused)
		v.applyFresh(fresh)
		return nil
	}
	if row.section == sectionUntracked {
		err = gitexec.RunGitCleanUntracked([]string{worktreePathspec(row.path)})
	} else {
		err = gitexec.RunGitRestoreWorktree(row.worktreePathspecs())
	}
	if err != nil {
		v.setNotice("捨てられませんでした: "+app.FirstLine(err.Error()), app.NoticeError)
		return v.LoadCmd()
	}
	v.setNotice(row.path+" の変更を捨てました", app.NoticeOK)
	return v.LoadCmd()
}

// applyFresh は同期で取り直した status を画面へ反映する (loadCmd を通さない経路。
// 実行時検証で「変わっていた」と分かった直後に、古い一覧を見せ続けないため)。
func (v *StatusView) applyFresh(st worktreeStatus) {
	sec, path, idx := v.anchor()
	if v.loading {
		v.loadReq++ // 走っている読み込みは fresh より前に始まった
	}
	v.st, v.rows, v.loaded, v.err = st, st.ordered(), true, ""
	v.restoreCursor(sec, path, idx)
	v.dropPreviews() // 走行中の取得は走行中のまま (clearEntries の doc)
}

// pagerKeyPress は全画面 diff のキー (スクロールは共有ロジック、閉じるはここ)。
func (v *StatusView) pagerKeyPress(key string, vp StatusViewport) tea.Cmd {
	switch key {
	case "q", "esc", "h", "left", "d", "enter":
		v.pagerKey, v.pagerTitle = "", ""
		v.pager.Reset()
		return nil
	// 開いたまま隣のファイルへ (J/K。docs/glogx-ui-guide.md §6)。セクション境界は setCursor が
	// 一覧と同じに扱うので、ここで境界を意識しない
	case "J", "shift+down":
		return v.openNeighborPager(1, vp)
	case "K", "shift+up":
		return v.openNeighborPager(-1, vp)
	}
	total := len(v.pagerLines())
	term.PagerScrollKey(key, &v.pager, v.pagerRows(vp.page), total)
	return nil
}

// listKey は一覧のキー。
func (v *StatusView) listKey(key string, vp StatusViewport) tea.Cmd {
	rows := max(vp.page-v.headerRows(), 1)
	// 横断キー (i / R / D。判定は crosskey.Is、行き先は main の CrossTarget)。s は自分自身なので下の toggle (閉じる) に任せる。
	// 確認中 (X) や pager 中はこの関数まで届かないので誤爆しない (handleKey の判定順)
	if crosskey.Is(key) && key != "s" {
		v.close()
		v.wantCross = key
		return nil
	}
	switch key {
	case "tab":
		return v.jumpSection()
	case " ":
		return v.toggleStage()
	case "a":
		return v.stageAll()
	case "X":
		return v.askDiscard()
	case "d", "enter", "l", "right":
		return v.openPager(vp)
	case "r":
		// 🚨 明示的な再読込ではプレビューのキャッシュも捨てる。自動更新での据え置きは意図的
		// (毎 1.5 秒 git diff を走らせないため。TestStatusReceiveSchedulesPreviewRefetchOnChange が
		// pin 済み) だが、**r と開き直しまで据え置くとは spec も README も言っていない**。
		// 捨てるだけだとプレビュー欄が空のまま残るので、receive と同じく取り直しも予約する。
		// 🚨 gen を進めてから捨てる。進めないと、r を押した時点で飛んでいた取得が着地して
		// 古い内容を復活させ、r が張った取り直しが begin() に弾かれる = 押しても何も変わらない。
		// 閉じる側 (finishClose) は元から gen++ している。
		// 🚨 走行中の読み込みと自動更新の札も降ろして張り直す。gen を進めると、飛んでいる結果と旧い tick は着いても
		// 捨てられるので、札が立ったままだと LoadCmd は「取得中」で何もせず、自動更新のチェーンも二度と張られない
		v.gen++
		v.loading, v.pollArmed = false, false
		v.dropPreviews()
		return tea.Batch(v.LoadCmd(), v.pollCmd(), v.previewTickCmd())
	case "q", "esc":
		// viewer からの q/esc は glogx ごと終了する (ユーザー要望 2026-08-06: git log 一覧へは
		// 戻らない)。実際の quit は browseModel が行う (takeWantQuit)。一覧へ戻りたいときは
		// s (toggle) を使う
		v.wantQuit = true
		return nil
	case "s":
		// 🚨 閉じるキーはこの型が持つ (browseModel 側で拾わない): 全画面ビューのキーは
		// すべて handleKey を通る契約なので、ここに無いと「押しても閉じない」になる。
		// s が閉じるのは toggle の語彙 (i = issues viewer と同じ)。
		v.close()
		return nil
	}
	return v.applyMotion(listnav.MotionOf(key), rows) // 移動の語彙 (j/k/g/G/半ページ) は listnav が持つ
}

// applyMotion は一覧のカーソル移動を適用する (移動したらプレビューのデバウンスを張り直す)。
func (v *StatusView) applyMotion(m listnav.Motion, rows int) tea.Cmd {
	switch m {
	case listnav.Down:
		return v.moveCursor(1)
	case listnav.Up:
		return v.moveCursor(-1)
	case listnav.HalfDown:
		return v.moveCursor(listnav.Half(rows))
	case listnav.HalfUp:
		return v.moveCursor(-listnav.Half(rows))
	case listnav.Top:
		return v.setCursor(0)
	case listnav.Bottom:
		return v.setCursor(len(v.rows) - 1)
	case listnav.None:
	}
	return nil
}

// takeWantCross は押された横断キー (無ければ "") を一度だけ取り出す (takeNotice と同じ語彙)。
func (v *StatusView) TakeWantCross() string {
	want := v.wantCross
	v.wantCross = ""
	return want
}

// takeWantQuit は「q/esc で glogx ごと終了したい」を一度だけ取り出す (takeNotice と同じ語彙)。
func (v *StatusView) TakeWantQuit() bool {
	want := v.wantQuit
	v.wantQuit = false
	return want
}

// moveCursor / setCursor はカーソル移動 (移動後はプレビューのデバウンスを張り直す)。
func (v *StatusView) moveCursor(delta int) tea.Cmd {
	return v.setCursor(v.cursor + delta)
}

func (v *StatusView) setCursor(i int) tea.Cmd {
	if len(v.rows) == 0 {
		return nil
	}
	next := max(min(i, len(v.rows)-1), 0)
	if next == v.cursor {
		return nil
	}
	v.cursor = next
	return v.previewTickCmd()
}

// jumpSection は次の (行のある) セクションの先頭へ飛ぶ。末尾のセクションからは先頭へ回る。
func (v *StatusView) jumpSection() tea.Cmd {
	cur, ok := v.current()
	if !ok {
		return nil
	}
	for i := 1; i <= len(v.rows); i++ {
		idx := (v.cursor + i) % len(v.rows)
		if v.rows[idx].section != cur.section {
			return v.setCursor(idx)
		}
	}
	return nil
}

// toggleStage はカーソル行を「セクションを移す」(spec 3 節)。向きはセクションが決めるので
// キーは 1 つで足りる。
func (v *StatusView) toggleStage() tea.Cmd {
	row, ok := v.current()
	if !ok {
		return nil
	}
	if !row.section.mutable() {
		v.setNotice("conflict の解決はシェルで行ってください", app.NoticeRefused)
		return nil
	}
	git := gitexec.RunGitAdd
	if row.section == sectionStaged {
		git = gitexec.RunGitRestoreStaged
	}
	paths := row.pathspecs()
	return v.enqueueStage(stageOp{key: previewKey(row), run: func() error { return git(paths) }, fail: "失敗しました"})
}

// stageAll は Unstaged + Untracked をまとめて stage する。
func (v *StatusView) stageAll() tea.Cmd {
	var paths []string
	seen := map[string]bool{}
	for _, r := range v.rows {
		if r.section != sectionUnstaged && r.section != sectionUntracked {
			continue
		}
		for _, p := range r.pathspecs() {
			if !seen[p] {
				seen[p], paths = true, append(paths, p)
			}
		}
	}
	if len(paths) == 0 {
		v.setNotice("stage するものがありません", app.NoticeRefused) // 押したキーが効かなかった (✗。ガイド §9)
		return nil
	}
	git := gitexec.RunGitAdd
	return v.enqueueStage(stageOp{
		key: strings.Join(paths, "\x00"), run: func() error { return git(paths) },
		ok: strconv.Itoa(len(paths)) + " 件を stage しました", fail: "stage できませんでした",
	})
}

// askDiscard は X の確認へ入る。
//
// 🚨 Staged 行では受けない: 「staged の変更を捨てる」は unstage + 作業ツリーの破棄という
// 二段の破壊で、同じキー・同じ文言では意味が変わる。先に Space で降ろさせて、X の意味を
// 「作業ツリーの変更を捨てる」1 つに保つ (spec 3/4 節)。
func (v *StatusView) askDiscard() tea.Cmd {
	row, ok := v.current()
	if !ok {
		return nil
	}
	switch {
	case v.Staging():
		v.setNotice("stage が終わってから X してください", app.NoticeRefused)
	case !row.section.mutable():
		v.setNotice("conflict の解決はシェルで行ってください", app.NoticeRefused)
	case row.section == sectionStaged:
		v.setNotice("staged の変更は Space で unstage してから X してください", app.NoticeRefused)
	case v.st.root == "":
		// 指紋が見るファイルを決められない (rows は root 相対。cwd に落とすと別のファイルを見る)
		v.setNotice("repo の場所を取得できなかったため、X は使えません", app.NoticeRefused)
	default:
		print, err := rowPrint(v.st.root, row)
		if err != nil {
			v.setNotice(row.path+" の変化を確かめられないため、X は使えません: "+app.FirstLine(err.Error()), app.NoticeError)
			return nil
		}
		// 最後に見せた diff (プレビュー) を取った後に中身が変わっていたら、確認に入らない: 見せていない変更まで捨てる
		// ことになる。プレビューを読み直して、もう一度 X を押させる (一度も diff を受け取っていない行は比べるものが無い)
		if seen, shown := v.seenPrints[seenKey(previewKey(row))]; shown && seen != print {
			v.dropPreviews()
			v.setNotice("プレビューを出した後に "+row.path+" が変わったか、確かめられませんでした。読み直したので、確かめてからもう一度 X してください", app.NoticeRefused)
			return v.previewTickCmd()
		}
		v.discarding, v.discard, v.discardPrint = true, row, print
	}
	return nil
}

// openPager は全画面 diff を開く (未取得なら取得を発行してスピナーを出す)。
func (v *StatusView) openPager(vp StatusViewport) tea.Cmd {
	row, ok := v.current()
	if !ok {
		return nil
	}
	v.pagerKey = previewKey(row)
	v.pagerTitle = row.dispPath() // 画面に出す文字列なので表示用 (dispPath の doc)
	v.pager.Reset()
	return v.fetchDiff(row, vp.colored)
}

// openNeighborPager は全画面 diff を開いたまま隣 (delta = ±1) の行の diff へ差し替える。
// 端では止めて案内する (巻かない。issues / commit diff と同じ)。カーソルは差し替え先へ追従する。
func (v *StatusView) openNeighborPager(delta int, vp StatusViewport) tea.Cmd {
	ni := v.cursor + delta
	if ni < 0 || ni >= len(v.rows) {
		if delta > 0 {
			v.setNotice("これが最後のファイルです", app.NoticeRefused)
		} else {
			v.setNotice("これが最初のファイルです", app.NoticeRefused)
		}
		return nil
	}
	moved := v.setCursor(ni)
	return tea.Batch(moved, v.openPager(vp))
}

// hint は hint 行 (browseModel が枠の下に出す)。
func (v *StatusView) Hint(width int) string {
	switch {
	case v.discarding:
		return "y/Enter: 捨てる  n/Esc: キャンセル"
	case v.pagerKey != "":
		return term.FitHintItems(width, []term.HintItem{
			{Text: "j/k: スクロール", Prio: 2},
			{Text: "J/K: 隣のファイル", Prio: 3},
			{Text: "Space/C-d: 半ページ", Prio: 4},
			{Text: "g/G: 先頭/末尾", Prio: 5},
			{Text: "d/q: 閉じる", Prio: 1}, // 抜ける手段は最優先
		})
	}
	// 🚨 "q: 終了" (glogx ごと終了。一覧へ戻るのは s)。上の pager の "d/q: 閉じる" は
	//   pager を閉じるので正しい — 直すのはこちらだけ
	//
	// 一覧モードの案内は全部で 155 桁あり、popup の実幅 (84 桁前後) には入らない。入らない分は
	// hintLineText が**末尾から黙って切る**ので、素朴に並べると「抜ける手段 (s/q) だけが
	// 画面から消える」状態になっていた。幅に応じて優先度の低い順に落とす。
	return term.FitHintItems(width, []term.HintItem{
		{Text: "j/k: 移動", Prio: 4},
		{Text: "Tab: セクション", Prio: 5},
		{Text: "Space: stage/unstage", Prio: 2}, // この画面の主目的
		{Text: "a: 全 stage", Prio: 5},
		{Text: "X: 変更を捨てる", Prio: 3}, // 破壊操作は案内が消えると危ない
		{Text: "d: diff", Prio: 3},
		{Text: "r: 再読込", Prio: 5},
		{Text: "b: push", Prio: 6},
		{Text: "p: pull", Prio: 6},
		{Text: "U: usage", Prio: 7},
		{Text: "R: 残量", Prio: 7},
		{Text: "s: 一覧へ", Prio: 1}, // 抜ける手段は最後まで残す
		{Text: "q: 終了", Prio: 1},
	})
}

// ---- 描画 ----

// lines は全画面ビューの page 行を返す (issuesView.lines と同じ契約: 常にちょうど page 行)。
func (v *StatusView) Lines(o StatusRenderOpts) []string {
	v.SettleClose()
	// ヘッダー (ブランチ + 件数) は 2 カラムに割らず**全幅**で描く。一覧カラムの中に入れると
	// 幅 48 桁ほどで件数が切り落とされる (実測 2026-08-03: "unstaged 15 / stage…")。
	head := []string{v.headerLine(o, o.Width)}
	if v.headerRows() == 2 {
		// 一度読めた後の読み直しの失敗。一覧は last-good のまま出し続け (spec 5 節)、理由はここに出す
		// (ヘッダーの「🚨 status 取得失敗」だけでは、何が起きているか・次に何をすればいいかが読めない)
		head = append(head, term.Paint(term.ClipToWidth("🚨 status 取得失敗: "+v.err, o.Width), term.AnsiDim, o.Colored))
	}
	rows := max(o.Page-len(head), 1)
	inner := o
	inner.Page = rows
	listW := statusListWidth(o.Width)
	var body []string
	// 一覧に出すものが無い (失敗・読み込み中・クリーン) ときは、右のプレビューにも出すものが無いので 2 カラムに割らない。
	// 割ると案内 (失敗の理由) が一覧の列の幅 (statusListMaxWidth) で切れ、右が空のまま残る
	if listW >= o.Width || v.emptyMessage(o) != "" {
		body = layout.PadTo(v.listLines(inner, o.Width), rows)
	} else {
		left := layout.PadTo(v.listLines(inner, listW), rows)
		right := layout.PadTo(v.previewPane(inner, o.Width-listW-statusSepWidth), rows)
		body = make([]string, 0, rows)
		sep := term.Paint("│ ", term.AnsiDim, o.Colored)
		for i := range rows {
			body = append(body, term.FillRight(left[i], listW)+sep+right[i])
		}
	}
	body = append(head, body...)
	// 🚨 契約 (ちょうど page 行) をここで必ず満たす。ヘッダー 1 行 + 本文の合成は page が
	// 極端に小さいとき (0 / 1 行の窓) に page を超える
	body = layout.PadTo(body, o.Page)
	if box := v.pagerBox(o); len(box) > 0 {
		body = term.OverlayCenteredBox(body, box, o.Width, o.Page, o.Colored)
	}
	if box := v.discardBox(o); len(box) > 0 {
		body = term.OverlayCenteredBox(body, box, o.Width, o.Page, o.Colored)
	}
	if p := v.slide.Progress(app.TimeNow()); p < 1 {
		body = slideLeftWindow(body, p, o.Width, v.slide.Closing(), o.Colored)
	}
	return body
}

// headerRows は一覧の上に出すヘッダーの行数 (Lines の描画とキーの半ページの計算が共有する。別々に数えると、
// 失敗の理由の行が出ている間だけ半ページの移動量が本文の高さとずれる)。
func (v *StatusView) headerRows() int {
	if v.err != "" && v.loaded {
		return 2 // 一度読めた後の読み直しの失敗の理由の行
	}
	return 1
}

// statusListWidth は一覧カラムの幅 (>= o.width なら 1 カラム表示)。
func statusListWidth(total int) int {
	if total < statusPreviewMinWidth {
		return total
	}
	return max(min(total*4/10, statusListMaxWidth), statusListMinWidth)
}

// slideLeftWindow は窓を「板が左端から生えてくる」途中の姿にする (closing なら左へ縮んで消える
// 途中)。全行同時に幅が伸び、方向でどちらの画面が出たか判別できる (issues = 右から、status = 左から)。
// 行ごとの stagger を入れない: 斜めのウェーブに見えて板の成長に見えない (ユーザー選定 2026-08-06。
// 開きは easeOutCubic で着地を減速、閉じは等速で最後まで縮み切る)。
//
// 当初の「下からせり上がる」縦スライドをやめたのは解像度の問題: 縦は行数 (~40 ステップ) しか
// なく 60fps でも 1 コマの移動が粗い。横は桁数 (数百ステップ) で滑らか (ユーザー要望 2026-08-06)。
// 行が左から滑り込む真の平行移動 (term.TruncateDispLeft) にしないのも意図的: 頭が画面外に出て
// 尻尾の桁から現れる見た目になる。左端アンカーの成長なら行頭から読める形で現れる。
func slideLeftWindow(window []string, progress float64, width int, closing, colored bool) []string {
	ratio := 1 - anim.EaseOutCubic(progress)
	if closing {
		ratio = 1 - progress
	}
	if ratio <= 0 {
		return window // 全桁出た (着地したらボーダーも消える)
	}
	cols := width - int(math.Round(ratio*float64(width)))
	// 動く右端は全行に 1 桁の縦ボーダーを立てて可視化する (ユーザー要望 2026-08-07)。板の中身も
	// 画面の地も既定色のため、端を描かないと空白部分で「板がどこまで来ているか」が透明になる。
	// 色はドロップシャドウと同じ語彙 (近黒 █ / NO_COLOR は ▒)。ボーダーは板の幅の内側 1 桁を
	// 使う (外側に足すと終端間際で画面幅からはみ出す)
	edge := term.AnsiShadowFg + layout.ShadowFull + term.AnsiReset
	if !colored {
		edge = layout.ShadowMono
	}
	inner := max(cols-1, 0)
	out := make([]string, 0, len(window))
	for _, ln := range window {
		// term.ClipToWidth でなく tail 無しの term.TruncateDisp: 動く右端に「…」を走らせない。
		// 短い行・空行も term.FillRight でボーダー位置まで詰める (縦に切れ目のない 1 本の端にする)
		out = append(out, term.FillRight(term.TruncateDisp(ln, inner, ""), inner)+edge)
	}
	return out
}

// listLines は一覧カラム (セクション見出し + 行) を組む。ヘッダーは lines が全幅で描くので
// ここには含めない。
func (v *StatusView) listLines(o StatusRenderOpts, width int) []string {
	if msg := v.emptyMessage(o); msg != "" {
		return []string{term.Paint(term.ClipToWidth(msg, width), term.AnsiDim, o.Colored)}
	}
	rows := max(o.Page, 1)
	// 🚨 整形するのは窓の中だけ (displayIndex の doc)。全行を整形してから切ると、画面に出る
	// 行数と無関係に変更ファイル数へ比例したコストになる。
	index, cursorAt := v.displayIndex()
	v.offset = listnav.WindowOffset(v.offset, cursorAt, len(index), rows)
	end := min(v.offset+rows, len(index))
	out := make([]string, 0, rows)
	for _, dl := range index[v.offset:end] {
		out = append(out, v.displayLine(dl, o, width-layout.ScrollbarWidth))
	}
	return layout.Scrollbar(out, width, len(index), v.offset, o.Colored)
}

// headerLine は最上段 (ブランチ + 件数)。
func (v *StatusView) headerLine(o StatusRenderOpts, width int) string {
	left := "status"
	if v.st.branch != "" {
		left += " ── " + v.st.branch
	}
	if v.st.track != "" {
		left += " (" + v.st.track + ")"
	}
	var parts []string
	if v.Staging() && app.TimeNow().Sub(v.stageSince) >= statusStageNoticeAfter {
		parts = append(parts, o.Spinner+" stage しています")
	}
	if v.st.skipped > 0 {
		// 一部だけ解釈できなかったケース (行はあるが取りこぼしている = 一覧が不完全)
		parts = append(parts, fmt.Sprintf("🚨 %d 件解釈不能", v.st.skipped))
	}
	if v.err != "" {
		// last-good の一覧を出しているあいだ、「今の表示は古いかもしれない」ことを示す (理由は Lines がヘッダーの下に出す)
		parts = append(parts, "🚨 status 取得失敗")
	}
	if v.loaded { // まだ一度も読めていない間は件数を出さない (分からない数を 0 と見せない)
		staged, unstaged, untracked, conflicted := v.st.counts()
		if conflicted > 0 {
			parts = append(parts, fmt.Sprintf("conflict %d", conflicted))
		}
		parts = append(parts, fmt.Sprintf("unstaged %d / staged %d", unstaged+untracked, staged))
	}
	right := strings.Join(parts, " / ")
	pad := max(width-term.DispWidth(left)-term.DispWidth(right), 1)
	return term.Paint(term.ClipToWidth(left+term.PadSpaces(pad)+right, width), term.AnsiBold, o.Colored)
}

// emptyMessage は「一覧に出すものが無い」状態の案内 ("" = 行を描く)。
func (v *StatusView) emptyMessage(o StatusRenderOpts) string {
	switch {
	case v.err != "" && !v.loaded:
		// 🚨 読めた履歴があるときは一覧を消さない (last-good を維持する。usage overlay /
		// issues viewer と同じ規律)。自動更新は 1.5 秒ごとに走るので、一時的な失敗で一覧が
		// 消えると「操作しようとした瞬間だけ画面が空になる」ことになる。失敗はヘッダーに出す
		return "git status に失敗しました: " + v.err
	case v.loading && !v.loaded:
		return o.Spinner + " git status を読んでいます..."
	case v.st.clean() && v.st.skipped > 0:
		// 🚨 「読めなかった」を「クリーン」と同じ絵にしない (沈黙を成功にしない)。git の出力形式が
		// 想定と違うとき、変更を見せるための画面が「変更なし」と嘘をつくことになる
		return fmt.Sprintf("git status の出力を解釈できませんでした (%d レコード)", v.st.skipped)
	case v.st.clean():
		// クリーンでも画面は閉じない (自動更新があるのでライブモニタとして置ける。spec 6 節)
		return "作業ツリーはクリーンです (別プロセスの編集を検知したら自動で表示します)"
	default:
		return ""
	}
}

// displayLines はセクション見出しを挟んだ表示行と、カーソル行の表示 index を返す。
// statusDisplayLine は一覧の 1 行が「何を描くか」だけを持つ (文字列にはしない)。
// row < 0 = セクション見出し (件数は n)。
type statusDisplayLine struct {
	sec worktreeSection
	row int
	n   int // 見出しの件数 (row < 0 のときだけ意味を持つ)
}

// displayIndex は一覧の行構成 (見出し + 行) と、カーソルが何行目かを返す。
//
// 🚨 ここで文字列を作らない。整形 (rowLine → パスの切り詰め → 幅計算) は可視の窓の分だけに
// 掛ける (listLines)。全行を整形してから窓で切ると、画面に 40 行しか出ないのに
// 変更ファイル数に比例して働く: 実測で 40 件 103µs / 2000 件 1.65ms (16 倍・627KB/frame)。
// 大きな merge や大量の untracked を抱えた repo で status viewer を開くと、見えない行のために
// 毎フレーム捨てる文字列を作り続けることになる。
//
// 行の数え上げ自体は件数に比例するが、**rows が変わらない間はメモを返す**ので毎フレーム
// 走らせない。カーソル移動でも作り直さない (cursorAt は idxAt から O(1))。
func (v *StatusView) displayIndex() (index []statusDisplayLine, cursorAt int) {
	if !sameRowsBacking(v.idxRows, v.rows) {
		v.rebuildDisplayIndex()
	}
	// cursorAt は cursor だけで決まるので行構成は作り直さない。範囲外の cursor では 0
	// (メモ化前と同じ挙動: 一致する行が無ければ 0 のまま)
	if v.cursor >= 0 && v.cursor < len(v.idxAt) {
		cursorAt = v.idxAt[v.cursor]
	}
	return v.idxCache, cursorAt
}

// rebuildDisplayIndex は行構成のメモを作り直す (rows が差し替わったときだけ)。
func (v *StatusView) rebuildDisplayIndex() {
	index := make([]statusDisplayLine, 0, len(v.rows)+4)
	at := make([]int, len(v.rows))
	for _, sec := range []worktreeSection{sectionStaged, sectionUnstaged, sectionUntracked, sectionConflicted} {
		n := 0
		for _, r := range v.rows {
			if r.section == sec {
				n++
			}
		}
		if n == 0 {
			continue
		}
		index = append(index, statusDisplayLine{sec: sec, row: -1, n: n})
		for i, r := range v.rows {
			if r.section != sec {
				continue
			}
			at[i] = len(index)
			index = append(index, statusDisplayLine{sec: sec, row: i})
		}
	}
	v.idxCache, v.idxAt, v.idxRows = index, at, v.rows
}

// sameRowsBacking は 2 つの rows が同じ裏の配列を指しているか (長さも同じか)。
// スライスの同一性を O(1) で見るために先頭要素のアドレスを比べる。
func sameRowsBacking(a, b []worktreeRow) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	return &a[0] == &b[0]
}

// displayLine は index の 1 行を実際の文字列へ整形する (可視の窓の分だけ呼ぶ)。
func (v *StatusView) displayLine(dl statusDisplayLine, o StatusRenderOpts, width int) string {
	if dl.row < 0 {
		label := fmt.Sprintf("%s (%d)", dl.sec.label(), dl.n)
		return term.Paint(term.ClipToWidth(label, width), sectionColor(dl.sec)+term.AnsiBold, o.Colored)
	}
	return v.rowLine(dl.row, o, width)
}

// sectionColor はセクション (と行) の色。git 標準の語彙に寄せる: staged = 緑 / unstaged = 赤 /
// untracked = dim / conflict = 黄。
func sectionColor(sec worktreeSection) string {
	switch sec {
	case sectionStaged:
		return term.AnsiGreen
	case sectionUnstaged:
		return term.AnsiRed
	case sectionUntracked:
		return term.AnsiDim
	default:
		return term.AnsiYellow
	}
}

// rowLine は 1 行 (溝 + コード + パス + ◐)。
func (v *StatusView) rowLine(i int, o StatusRenderOpts, width int) string {
	r := v.rows[i]
	code := term.Paint(string(r.code), sectionColor(r.section), o.Colored)
	badge := ""
	if r.partial {
		badge = " ◐" // index 側と作業ツリー側の両方に変更がある = 一部だけ staged
	}
	pathW := max(width-term.CursorGutterWidth-2-term.DispWidth(badge), 4)
	text := code + " " + statusPathText(r, pathW, o.Colored) + badge
	if i != v.cursor {
		return term.ClipToWidth(term.CursorGutterBlank+text, width)
	}
	return statusCursorPaint(term.ClipToWidth(term.CursorGutterMark+text, width), width, o.Colored)
}

// statusPathText はパスを「ディレクトリ部分を dim、basename を明るく」描く (幅を超える場合は
// 先頭を削って basename を残す: 末尾から切ると「どのファイルか」が分からなくなる)。
func statusPathText(r worktreeRow, width int, colored bool) string {
	path := r.dispPath()
	if term.DispWidth(path) > width {
		// 🚨 先頭を削る (末尾を残す)。末尾から切ると basename が消えて「どのファイルか」が
		// 分からなくなる = 一覧として役に立たなくなる
		return term.Paint(term.TruncateDispLeft(path, width, "…"), term.AnsiDim, colored)
	}
	dir, base := "", path
	if i := strings.LastIndex(strings.TrimSuffix(path, "/"), "/"); i >= 0 {
		dir, base = path[:i+1], path[i+1:]
	}
	if dir == "" {
		return base
	}
	return term.Paint(dir, term.AnsiDim, colored) + base
}

// statusCursorPaint はカーソル行の強調。🚨 塗る幅は「一覧カラムの幅」で、画面幅ではない
// (browseModel の cursorEmphasis は contentWidth まで塗るのでプレビュー側まで背景が伸びる)。
func statusCursorPaint(text string, width int, colored bool) string {
	if !colored {
		return text
	}
	pad := max(width-term.DispWidth(text), 0)
	return term.AnsiCursorBg + term.ReapplyAfterReset(text, term.AnsiCursorBg) + term.PadSpaces(pad) + term.AnsiReset
}

// previewPane はプレビューカラム (カーソル行の diff の先頭部分)。スクロールは持たない
// (全文は d。spec 6 節)。
func (v *StatusView) previewPane(o StatusRenderOpts, width int) []string {
	row, ok := v.current()
	if !ok || width <= 0 {
		return nil
	}
	kind := map[worktreeSection]string{
		sectionStaged: "staged", sectionUnstaged: "unstaged",
		sectionUntracked: "untracked", sectionConflicted: "conflict",
	}[row.section]
	head := term.ClipToWidth(row.dispPath()+"  ("+kind+")", width)
	out := []string{term.Paint(head, term.AnsiBold, o.Colored), ""}
	key := previewKey(row)
	body, ok := v.preview.Get(key)
	switch {
	case !ok && v.preview.Loading(key):
		out = append(out, term.Paint(o.Spinner+" diff を取得中...", term.AnsiDim, o.Colored))
	case !ok:
		out = append(out, term.Paint("(d で全文)", term.AnsiDim, o.Colored))
	default:
		if o.Page > len(out) { // 本文が 1 行も入らない高さでは、見せたことにしない (見出しだけが描かれる)
			v.markSeen(key)
		}
		rows := max(o.Page-len(out), 1)
		body = body[previewSkipDiffHeader(body):]
		for i, line := range body {
			if i >= rows {
				out = append(out, term.Paint("… 続きは d", term.AnsiDim, o.Colored))
				break
			}
			out = append(out, term.ClipToWidth(line, width))
		}
	}
	return out
}

// previewSkipDiffHeader は diff の**ファイルヘッダー** (diff --git / index / --- / +++ や
// "new file mode" 等の拡張ヘッダー) を飛ばして、最初の hunk (@@) の位置を返す。
//
// プレビュー欄は 10 行前後しかないので、ヘッダー 4〜6 行に埋まると「変更が 1 行も見えない」
// (実測 2026-08-03: 13 行の枠でヘッダーが 4 行)。全画面 diff (d) では飛ばさない — あちらは
// 全文を読む場なので、ファイル名や mode 変更も情報として要る。
//
// @@ が無い diff (mode 変更だけ・binary files differ) は飛ばさない (飛ばすと空になる)。
func previewSkipDiffHeader(lines []string) int {
	const scan = 12 // 拡張ヘッダーを含めてもこの範囲に収まる (超えるものは飛ばさない)
	for i, line := range lines {
		if i >= scan {
			break
		}
		if strings.HasPrefix(term.StripANSI(line), "@@") {
			return i
		}
	}
	return 0
}

// pagerBox は全画面 diff (d) の枠付き本文。閉じているときは nil。
func (v *StatusView) pagerBox(o StatusRenderOpts) []string {
	if v.pagerKey == "" {
		return nil
	}
	// 🚨 diffOverlay.boxLines のような width<=0 の下限ガードは置かない: 幅 0 の窓へ重ねる
	// term.OverlayCenteredBox 自体が何もせず返すため観測できず、テストで壊せない防御になる
	// (ミューテーション検証 2026-08-03: ガードを外しても TestStatusLinesSurvivesExtremeSizes は green)。
	width := o.Width
	rows := v.pagerRows(o.Page)
	lines, ok := v.preview.Get(v.pagerKey)
	var body []string
	title := " diff: " + v.pagerTitle + " "
	switch {
	case !ok && v.preview.Loading(v.pagerKey):
		body = []string{term.Paint(o.Spinner+" diff を取得中...", term.AnsiDim, o.Colored)}
	case !ok:
		body = []string{term.Paint("(diff はありません)", term.AnsiDim, o.Colored)}
	default:
		// 箱は窓の中央に重ねるので、窓が低くても本文の行が残る (Page=5 でも本文が見える)。Page=1 だと上辺 (見出し) の 1 行だけ
		if o.Page > 1 {
			v.markSeen(v.pagerKey)
		}
		// 描画で確定した行数・窓で論理 offset を収束させる (理由は listnav.Pager.Clamp の doc)
		v.pager.Clamp(len(lines), rows)
		start := v.pager.DrawOffset(len(lines), rows)
		end := min(start+rows, len(lines))
		body = append(body, lines[start:end]...)
		title = fmt.Sprintf(" diff: %s [%d-%d/%d] ", v.pagerTitle, start+1, end, len(lines))
		body = term.WithScrollbar(body, width, len(lines), start, o.Colored)
	}
	return term.BuildShadowPanelBox(title, body, width, o.Colored)
}

// pagerRows は全画面 diff の本文行数 (visibleDiffRows と同じ内訳: 枠 2 + 影 1 + 余白 1 + hint 1)。
func (v *StatusView) pagerRows(page int) int { return max(page-5, 3) }

// discardBox は X の確認モーダル。🚨 untracked は restore ではなく削除なので文言を変える
// (同じ見た目のキーで意味が変わるものを同じ文言で確認しない。spec 4 節)。
func (v *StatusView) discardBox(o StatusRenderOpts) []string {
	if !v.discarding {
		return nil
	}
	head := "次のファイルの変更を捨てます (復元できません)"
	switch {
	case v.discard.isDir():
		head = "次のディレクトリを中身ごと削除します (復元できません)"
	case v.discard.section == sectionUntracked:
		head = "次のファイルを削除します (復元できません)"
	}
	body := []string{head, "  " + string(v.discard.code) + " " + v.discard.dispPath()}
	return confirm.Dialog(" 変更を捨てる ", body, confirm.HintYesNo, o.Width, o.Colored)
}

// Viewport は描画情報から「窓の寸法 + 色」を取り出す (キー処理へ渡す形)。
func (o StatusRenderOpts) Viewport() StatusViewport {
	return StatusViewport{page: o.Page, colored: o.Colored}
}
