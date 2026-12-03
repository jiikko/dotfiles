# tuikit — 端末 UI の部品

glogx の issues viewer で作り込んだ「一覧 → 詳細」の画面遷移・演出・幅計算を、別の TUI でも
使えるように切り出した部品集。**描画フレームワークに依存しない** (bubbletea v1 / v2 のどちらでも、
それ以外でも使える)。入出力は「1 要素 = 1 行」の `[]string` と、壁時計で進む小さな状態機械だけ。

![一覧 → 詳細の遷移](examples/listdetail/demo.gif)

(gif は演出を 3 倍に伸ばして撮っている。実速度は `go run ./examples/listdetail` で見る)

## パッケージ

キーの語彙と「どの見た目をどの部品で出すか」(確認の案内・通知の色・入力欄のキャレット) は
[`docs/glogx-ui-guide.md`](../../docs/glogx-ui-guide.md) (TUI ガイド) が正本で、この表は API の正本。
部品を足す・決まりを変えるときは両方を同じ変更で直す。

| パッケージ | 中身 | 使いどころ |
|---|---|---|
| `termwidth` | 表示幅の単一情報源 (`Of` / `Truncate` / `Clip` / `PadSpaces` / `FillRight` …)。折り返しは `Wrap(s, 幅, 頭の空白を落とすか)` (書記素単位) / `WordWrap(s, 幅)` (単語の境目で折る)。`EscLen(s)` は先頭のエスケープ列のバイト長 (使う側が列を読み飛ばすときも終わりの見方を自前で書かない) | 行を幅で切る・揃える・折るときは**必ずここを通す** (x/ansi の `Hardwrap` / `Wrap` はキーキャップで幅を超える。tuikit と、tuikit を使う全 module が lint で禁止) |
| `widthenv` | 幅モデルが支持しない環境変数 (`RUNEWIDTH_EASTASIAN`) の検出 | 起動時の警告・テストのガード |
| `termcaps` | `SyncedOutput(環境変数を読む口, 起こす口)`: 同期出力 (DECSET 2026) が外側の端末まで届くか (tmux の中は `#{client_termfeatures}` に sync があるか、外は Terminal.app 以外か)。`TmuxClientFeatures` は機能の名前の列 (termcolor も使う)。`TmuxPrefix(TMUX の値, 起こす口)` は tmux サーバの今の prefix を bubbletea の表記 (`ctrl+t`) で返す (C-<英字> 以外・tmux の外は "") | false なら、画面全体が動くアニメを減らし、tmux の中では bubbletea に同期出力を使わせない (使うと tmux が外側へ書く量が増える)。Program に渡す設定は `termsync`。treefiler (bin/treefiler と glogx の F)・slack-bbs。`TmuxPrefix` は popup の中に素通りしてくる prefix を捌く glogx (案内) と bin/treefiler (prefix f で閉じる) |
| `termsync` | `ProgramOptions(unsynced)`: unsynced (`termcaps.SyncedOutput` が false) のとき、bubbletea に同期出力を使わせない `tea.ProgramOption` (同期出力の答えを捨てる `tea.WithFilter`) | tmux の中で外側の端末が同期出力を持たない (Terminal.app) と、tmux は同期出力の区間が終わるたびにペインを描き直し、外側へほぼ全画面ずつ書く (issue 1069: slack-bbs の本文の 1 行のスクロールで、Terminal.app の client へ約 199KB。止めると約 54KB)。**bubbletea を import する** (Program の設定そのもの)。bin/treefiler・glogx・slack-bbs が使う |
| `termcolor` | `TrueColorThroughTmux(TMUX の値, 起こす口)`: tmux の中で外側の端末が 24bit の色に対応しているか (`#{client_termfeatures}` に RGB があるか。`HasRGB`)。bubbletea v2 の色の判定は tmux の中では tmux の端末の定義しか見ず、24bit の色を 256 色に落とすので、その補い | true なら `tea.WithColorProfile(colorprofile.TrueColor)` を渡す。24bit の色を描く glogx (treefiler・mac-lan-manager の板) と bin/mac-lan-manager |
| `sgr` | 基本の ANSI 色・装飾 (`Reset` / `Bold` / `Dim` / `Cyan` …)・256 色の番号の RGB (`XtermRGB`。色を混ぜる・暗くする計算用)・`ReapplyAfterReset` (行を地色で塗るとき、行内のリセットの後に地を張り直す) | 色を付けるときの値の単一の出典 |
| `anim` | `Transition` (開く / 閉じる / 途中で逆再生) / `Slide` (画面全体の開閉。逆再生せず、閉じる途中は片付けるまで tick を回す) / `Elapsed` (一方向の演出の進捗) / `ScrollGlide` / `CursorGlide` / easing | 開閉演出と「数行ぶんの移動を滑らせる」演出 |
| `spinner` | 回る印 (点字 10 コマ・各 1 桁) の字形: `Frame(i)` (i 番目。負や Len 超えも回す) / `At(時刻, 1 コマの長さ)` (時刻から選ぶ。描き直しの回数に依らない) / `Len`。状態も tea.Cmd も持たない | 処理中の印を画面ごとに定義しない。いつ tick するか・いつ止めるかは各画面が持つ (回すものがある間だけ回す) |
| `layout` | `ComposeDrawer` (一覧の上に詳細を右から重ねる) / `CoverFromRight` (全幅の板が右端から覆う途中の姿。区切り線なしで、開き切ると板そのもの。止まっている間は板を合成しない画面の開閉の演出に使う) / `DrawerGeometry` / `SlideIn` / `Scrollbar` / `Panel` (落ち影つきの板。`PanelStyle.Fill` で枠の内側にだけ地を敷ける) と `PanelContentWidth` (Panel に渡す幅から中身の幅を出す) / `Overlay` / `OverlayCentered` / `OverlayRight` (右端に寄せて重ねる) / `PadTo` | 画面の合成 |
| `confirm` | y/N 確認ダイアログ: `Dialog` (本文 + 空行 + 案内の板) / `Box` (幅 44 で頭打ちの中央の板) / `WideDialog` (幅の上限を `WideMaxWidth` = 64 にした `Dialog`。揃えた行が 44 では切れる確認用) / `IsYes` (y・Y・Enter) / `IsYesStrict` (y・Enter) / 案内の定型 `HintYesNo` / `HintYesOther` / `FitHint(案内, 幅)` (`Box` に案内の行を自分で並べるとき、`Dialog` と同じ規則で狭い板では短い形に替える) | 破壊的操作の確認を毎回組まない。語彙の正本は `docs/glogx-ui-guide.md` §4 |
| `lineedit` | 1 行の入力欄 (カーソル + readline の編集キー: `ctrl+h` / `ctrl+w` / `ctrl+u` / `ctrl+k` / `ctrl+a` / `ctrl+e` …)。移動と削除は書記素単位 (肌色・ZWJ・国旗・結合文字を割らない)。`Window(幅)` は欄に出す文字列とキャレットの桁 (長ければキャレットが欄に収まるよう前を切る。全角は 2)。保存したカーソルは `SetCursor` で戻す。`KeyText(キー)` はキーの表記から入力する文字を推す (Text を持たない呼び出し側用) | 入力欄を毎回書かない。キーの語彙の正本は `docs/glogx-ui-guide.md` §7 |
| `caret` | `At(x, y, 幅, 高さ)`: 入力欄のキャレットに置く棒の端末のカーソル (bubbletea v2 の `tea.Cursor`。幅の外の桁は最終列へ寄せ、画面の外の行なら nil) | IME の変換中の文字を入力欄に出す (IME は端末のカーソルの位置に出す)。桁は `lineedit.Line.Window` の「欄の左端 + 桁」。**bubbletea を import する** (置く先が `tea.Cursor` そのもの。もう 1 つは `termsync`)。pro-con の入力欄・回答フォームと schedkeys が使う (issue 517) |
| `editor` | 実ファイルを 1 つエディタで開くコマンド ($VISUAL → $EDITOR → nvim、空白で語分割、quote は解釈しない) | glogx・pro-con・treefiler の共通。`foreground.Exec` で前景で待つ前提 (GUI エディタは -w) |
| `foreground` | 端末の前面 (前面のプロセスグループ) の確かめと取り戻し: `Owner` / `Reclaim` (使い捨ての子に移させる) / `Detached` (制御端末を持たせない子の SysProcAttr) / `Exec` (端末を外のコマンドへ渡す bubbletea の ExecCommand。戻った後、入れ直しの前に前面を取り戻す。bubbletea は import しない)。`ptytest` は擬似端末の上で helper を走らせる検査の部品 | 端末を子へ渡すときは `x := foreground.NewExec(cmd)` を `tea.Exec(x, fn)` に渡し、`fn` で `x.Err` (取り戻せなかった理由) を読む (glogx・treefiler は ruleguard、pro-con は forbidigo で `tea.ExecProcess` を禁止)。子の対話のシェルが前面を持ち去ったまま終わっても画面が固まらない (stdin が端末のとき。issue 518 / 707) |
| `toast` | 右下に数秒だけ出る通知のスタック: `Stack` (`Show` 成功 ✓緑・失敗 ✗赤 / `ShowInfo` 進行中 …シアン (`InfoColor` で色を替えられる。背景が青い端末向け) / `ShowPinned` + `Release` で Hold を待たず解放まで留める / `Advance` / `StartLeaving` / `BoxLines`)。右外から滑り込み、`Hold` (3 秒) 止まって、右へ滑り出る。`BoxLines` には重ねる窓の幅を渡す: 収まらない文は箱の中で折り返し (最大 `MaxTextLines` 行。超えた分は末尾を … にする)、窓の右端で切れない。新しい通知は上に積み、古い通知は下から抜ける (最大 3 枚。溢れたら成功・進行中から捨て、警告は残す)。タイマーは張らず `Timer` として返す | 操作の結果を画面の邪魔をせずに知らせる (glogx の push / pull の結果など)。デモの gif は下の「デモ」 |
| `markdown` | markdown の本文を幅で整形する `Render(src, width, colored)` (見出し・箇条書き・チェックボックス・引用・表・水平線・フェンスコードの chroma ハイライト。行ごとのソース行番号も返す)。`RenderLinks` は加えて本文中のリンク (`Link`) の表示位置を返し、`LinkMark` の強調を塗る (塗っても行数・桁は変わらない)。出力は width 桁を超えず、`colored=false` なら ANSI を出さない。本文の制御文字は termsafe で落とす。第三者の本文を渡してよい: 1 段落の時間は長さに線形 (閉じない記法が多くても 2 乗にならない) | issue の本文 (glogx) と PG の応答の文 (pro-con の詳細) を同じ見た目で出す |
| `highlight` | `Diff(lines)` (git の `--color=never` の diff に構造色 + chroma のシンタックスハイライト。行数は変えない) / `Lang(言語名, 1 行)` / `ForPath(パス)` (ファイル名で言語を 1 回だけ選び、1 行を色付けする関数を返す。分からなければ nil)。入力の無害化は使う側 (termsafe)。1 KiB を超える 1 行は色を付けずに返す (lexer が言語によって 2 乗で伸びるので、使う側は長さの上限を持たなくてよい) | glogx の diff の板・pro-con の差分の板・markdown のフェンスコード・treefiler のタイルで同じ色付けを使う |
| `gutter` | 本文の左に出す行番号の溝 (nvim の number): `Width(行数)` (番号 + 空白 1 の桁。最低 2 桁) / `Format(番号, 桁)` (右寄せ・色なし。番号 0 は空白だけ) = `Number(番号, 桁)` (番号の部分) + `Separator`。番号だけを塗るなら `Number` を使い、`Format` の出力を区切りの長さで切らない | 番号は**ソースの行番号**を渡す (表示行の連番ではない。折り返しの続き行は 0)。glogx の issues の本文と treefiler のタイル |
| `hintfit` | `Fit` (最下行のキーの案内を幅に収める。入らない項目は切らずに落とし、元の並び順で繋ぐ。優先度 1 = 抜ける手段は席を予約し、入らなければ最短の 1 つを単独で返す) / `ShortestExit` | 狭い端末でも「何ができてどう抜けるか」を残す (glogx の全画面と mac-lan-manager と slack-bbs が同じ落とし方を使う。issue 785) |
| `listnav` | `MotionOf` (キー → 移動の語彙) / `List` (一覧のカーソル + 窓 + 半ページの滑走) / `Pager` (本文のスクロール) / `Scroll` / `WindowOffset` / `ClampOffset` (窓の計算) / `Cycle` (端で回る選択の位置) | 一覧・本文の移動を毎回書かない |
| `tickchain` | `Chain` の `Want(今, 周期)` (張るべきなら seq を返す) / `Fired(seq)` (届いた tick が最新か) / `Pending()`: 描き直しの tick を 1 本に束ね、張ってある tick より早く要るときだけ張り直す。tea.Cmd は持たない (seq を載せた tick は呼び出し側が作る) | 周期が状態で変わる tick を回す画面 (動きの間は速く、裏の処理を待つ間は遅く)。bool の single-flight で周期を張った時点に決めると、遅い tick が張ってある間に始まった動きが最大でその周期だけ止まる (issue 995) |
| `framebench` | `NewRenderer(幅, 高さ)` / `Frame(content, 属性)` / `Written()`: 画面の文字列を bubbletea v2 のレンダラと同じ手順 (前のコマと同じなら描かない → セルへ書き直す → 端末への差分) で通す計測の道具。部品ではない (ultraviolet を import する。bubbletea は import しない) | フレームのベンチをレンダラ込みで測る。下の「フレームの重さを測る」 |
| `cmd/termwidth` | シェルから `termwidth.Of` で表示幅を測るコマンド (`bin/termwidth <文字列>`)。部品ではない | `bin/tmux-toast` が通知の枠の幅を決める (issue 670 で python3 の east_asian_width を置き換えた) |

## 遷移のパターン

### 一覧 → 詳細: 右から滑り込む引き出し

詳細は一覧を全画面で置き換えず、**右外から滑り込む板**として一覧の上に重ねる。左に一覧の端
(番号・状態・カテゴリ) が残るので、「どの一覧のどこから開いたか」が画面から消えない。

```go
var geo = layout.DrawerGeometry{Ratio: 0.8, Extra: 10, MinList: 8, MaxPeek: 18}
var drawer anim.Transition // zero value = 閉じている

// 開く / 閉じる (所要は動き始めるときに渡す)
drawer.Open(now, 112*time.Millisecond)
drawer.Close(now, 112*time.Millisecond)

// 描画: 詳細は開ききった幅 (geo.Target) で整形しておき、演出中は切るだけ
w := layout.DrawerWidth(geo.Target(width), drawer.Openness(now, anim.EaseOutCubic))
screen := layout.ComposeDrawer(listLines, detailLines, w, width, colored)

// tick のたびに: 閉じ切ったら中身を捨てる
if drawer.Settle(now) { detail = nil }
```

- 閉じる動きは開く動きの**逆再生** (同じカーブを反転して通る)。途中で向きを変えても見えている位置は跳ばない
- 開いたまま隣の項目へ送るときは `Open` を呼ばずに中身だけ差し替える (板が動かないので、左に覗く一覧のカーソルが追従して見える)

### 画面全体を開閉する: 逆再生しない

画面を丸ごと出し入れする (閉じ切ったら見張りや中身を片付ける) ものは `anim.Slide` を使う。引き出しと違い、
向きを変えても途中の位置から引き返さない: 開く途中で閉じたら開いた姿から閉じ、閉じる途中で開き直すときは先に片付けて (`EndClose`) 閉じた姿から開く。

```go
var slide anim.Slide // zero value = 閉じている
slide.Open(now, 175*time.Millisecond)
slide.Close(now, 112*time.Millisecond)

// tick のたびに: 閉じる演出が着地したら片付けを 1 か所で行う
if slide.CloseLanded(now) && slide.EndClose() { teardown() }
// tick を回し続けるかは Unsettled (閉じる途中は時間が過ぎても真。Animating だと片付けの前に tick が止まる)
keepTicking := slide.Unsettled(now)
```

### 一覧を開く: 上から順に右から流れ込む

```go
if p := anim.Elapsed(openedAt, now, 175*time.Millisecond); p < 1 {
	screen = layout.SlideIn(screen, p, width, false, 0.35)
}
```

入ってくるときは行ごとに開始をずらし (stagger)、終端で減速する。**閉じるときは全行同時・等速**
(`closing=true`)。着地点の無い板に減速を掛けると「もう見えないのに畳まれない時間」になる。

### 数行ぶんの移動を滑らせる

- `ScrollGlide`: 表示 offset を論理 offset へ数フレームで寄せる (本文の半ページスクロール)。連打中は積み上げずに即時へ倒す
  (ふつうは `listnav.Pager` / `listnav.List` 越しに使う。直接使うのは offset を自分で持つ画面)
- `CursorGlide`: **描画カーソルだけ**を滑らせる (一覧の半ページ移動)。窓は論理カーソルを含む最小の窓のまま動かさないので、Enter などの決定キーは常に着地点に対して働く

```go
glide.Start(prev, offset, 6) // 6 フレーム (× tick 16ms ≒ 100ms)
drawn := glide.Offset(offset) // 描画だけこの値を使う。論理 offset は使う側が持つ
if glide.Active() { glide.Advance(offset) } // tick のたびに
```

### 一覧を動かす: キーの語彙・カーソル・スクロールバー

一覧を持つ画面で毎回書いていた「j/k・g/G・半ページ・滑走・窓の追従・スクロールバー」は `listnav` と
`layout.Scrollbar` で済む。

| 移動 | vim (一次) | emacs / 矢印 (別名) |
|---|---|---|
| 1 行下 / 上 | `j` / `k` | `ctrl+n` `↓` / `ctrl+p` `↑` |
| 半ページ下 | `ctrl+d` `Space` `f` | `pgdown` |
| 半ページ上 | `ctrl+u` `b` | `pgup` `shift+space` |
| 先頭 / 末尾 | `g` / `G` | `home` / `end` |

```go
var list listnav.List // zero value = 先頭

// キー: 画面固有の動作キー (Enter で開く・Space で選択 など) を先に捌き、残りを語彙へ渡す
list.Move(listnav.MotionOf(key), len(items), rows, 20) // 半ページは 20 フレームかけて滑る

// 描画: 窓 (list.Offset から rows 行) を組み、滑走中の描画カーソルに印を付け、右端にバーを足す
cur := list.DrawCursor(len(items))
lines = layout.Scrollbar(lines, width, len(items), list.Offset, colored) // 行は width-ScrollbarWidth で組む

// tick のたびに
list.Advance()
```

- 半ページ移動では**論理カーソル (`list.Cursor`) は即座に着地**し、描画カーソルだけが滑る。窓は論理カーソルを
  含む最小の窓のまま動かさないので、Enter などの決定キーは常に着地点に対して働く
- 本文 (カーソルの無いスクロール) は `listnav.Pager`。半ページだけが滑り、1 行送りと端へのジャンプは即時
- 🚨 `Pager` は描画で行数が確定するたびに `Clamp(total, rows)` を呼ぶ (`DrawOffset` の前)。呼ばないと、
  折り返しが減った・窓が広がった後の上スクロールが「超えた分」だけ空振りする (理由は `Pager.Clamp` の doc)
- 🚨 動作キーと語彙がぶつかる画面 (Space = 選択、`b` = push など) は、**その画面の動作を先に捌く**。
  `MotionOf` は画面ごとの例外を持たない (持たせると画面ごとに使えるキーがまたずれ始める)
- 表示行数 `rows` が 0 以下でも 1 行として扱う (窓や offset が行数を超えない)。rows=1 の半ページは
  窓の高さ以上に動くので滑らせない (起点が窓の外だと、滑走の間カーソルの強調が描かれない)
- 🚨 「知らないキーは中止に落とす」ような安全側の確認画面には `MotionOf` を当てない (中止のつもりの打鍵が
  移動に化ける)。送るキーはその画面で 1 つずつ列挙する
- Space は bubbletea v1 が `" "`、v2 が `"space"` と綴るが、`MotionOf` は両方を受ける

### 板を浮かせる: 落ち影つきの枠と、中央に重ねる合成

モーダル・トースト・詳細パネルに使う「罫線の枠 + 右下の落ち影」の板と、それを背景の上に重ねる合成。

```go
box := layout.Panel("確認", rows, contentW+layout.PanelChrome, colored,
	layout.PanelStyle{Border: layout.BorderLight, Color: sgr.Dim}) // 影の色の既定は近黒
screen = layout.OverlayCentered(screen, box, width, page, colored)  // 左右の背景 (色も) を残して中央に重ねる
```

- `Panel` の各行の表示幅は `width + Indent` ちょうど (中身が長ければ `…` で切り、短ければ埋める)
- 色なし (`colored=false`) では中身の SGR も落とす (閉じていない色が後続の行へ滲まない)
- `Overlay` は行ごと置き換える (下に収まらなければ引き上げる)。`OverlayCentered` は板が占める列だけを差し替える

### 確認する: y/N のダイアログ

一覧の上に中央の板を浮かべた姿 (実際の出力から色を落としたもの。左右の背景は残る):

```text
  docs/old┌ 削除 ───────────────────────────────────┐
  docs/dra│ 次のファイルを削除します                │▓
→ scripts/│   scripts/legacy_sync.sh                │█
  tmp/benc│                                         │█
  tmp/prof│ y/Enter: 実行   その他: キャンセル      │█
  src/tuik▖▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▗█
            ▓█████████████████████████████████████████
```

```go
if asking {
	box := confirm.Dialog(" git push ", []string{"未 push の 3 コミットを push します"}, confirm.HintYesNo, width, colored)
	screen = layout.OverlayCentered(screen, box, width, page, colored)
}
// キー: 確認中は何が来ても確認を閉じ、実行キーのときだけ実行する
asking = false
if confirm.IsYes(key) { run() }
```

- 🚨 **実行キー以外はすべて取り消しに倒す** (n / Esc を待たない)。知らないキーで実行されるのが最悪の失敗
- 🚨 **確認中のキーに `listnav.MotionOf` を当てない** (取り消しのつもりの打鍵が移動に化ける)。対象が板に
  入り切らず送らせたいなら、送るキーを画面側で 1 つずつ列挙する (glogx の doctor の削除確認)
- 板は `confirm.MaxWidth` (44 桁) で頭打ち。宛先・パスのように切れると確認の意味が無くなるものは独立した行にする

## 使う側の約束

- **tick は使う側が回す**。`Transition.Animating(now)` / `Slide.Unsettled(now)` (片付けを tick で行うもの。閉じる途中は時間が過ぎても真) / `List.Animating()` / `Pager.Animating()`
  (直接使うなら `ScrollGlide.Active()` / `CursorGlide.Active()`) のどれかが真のあいだは再描画を続ける (tuikit は tick を持たない。フレームワーク非依存にするため)
- **時刻は引数で渡す** (部品の中で `time.Now` を呼ばない。lint が止める)。使う側のテストで時刻を固定できる
- **演出中に来たキーは、先に着地させてから反映する** (`Finish()` / `Stop()`)。演出の終わりまで入力を待たせない
- **閉じる演出のあいだは中身を捨てない**。捨てるのは `Settle` / `Finish` が `closed=true` を返してから
- 詳細は**開ききった幅で整形**して渡す。途中の幅で整形し直すと毎フレーム折り返しが変わって文字が踊る
- 幅は `termwidth` だけで測る。別の幅ライブラリ (runewidth 等) を混ぜると、枠の計算が端末・locale でずれる
- `termwidth` に渡すのは `termsafe` を通した文字列 (外部由来の文字列は入口で 1 回通す)。不正な UTF-8・生の C1 バイト・不正な
  エスケープ列を含むと、`Of` / `StripSGR` / `DropColumns` の結果が食い違う (例: ESC を含む行の生の 0x9e で `StripSGR` が後ろの本文を
  落とす)。termwidth の側では直さず、入口の termsafe が先に落とす前提に置いている (issue 702 の 10・759)
- `colored=false` で合成するなら、**渡す行に SGR を含めない** (色を付ける処理そのものを `colored` で止める)。
  layout は色なしのとき reset を 1 つも出さないので、閉じていない SGR があると区切り線・隣の板・後続の行まで
  色が続く。中身の SGR を自分で落とすのは `Panel` だけで、`ComposeDrawer` / `Scrollbar` / `OverlayCentered` は落とさない
- `layout.Overlay` / `OverlayCentered` は**渡した行をその場で書き換える** (`PadTo` の返り値も渡した行と裏の配列を共有する)。
  キャッシュした行・別の画面と共有している行は、コピーしてから渡す
- `RUNEWIDTH_EASTASIAN` が真だと罫線が幅 2 になり枠が崩れる (この env には対応していない)。起動時に
  `widthenv.EastAsianAmbiguous()` で検出して `widthenv.Message` を出し、幅に依存するテストは `TestMain` で
  `widthenv.ExitIfUnsupported()` を呼ぶ

## 不変条件の守り

| 何を | どこで |
|---|---|
| 部品 (`anim` / `confirm` / `editor` / `foreground` / `gutter` / `highlight` / `hintfit` / `layout` / `lineedit` / `listnav` / `markdown` / `sgr` / `spinner` / `termcaps` / `tickchain` / `termcolor` / `termwidth` / `toast` / `widthenv`) は bubbletea を import しない (使ってよいのは `caret`・`termsync` と `examples/`。`framebench` は計測の道具で部品ではない) | `.golangci.local.yml` の depguard (`no-framework-in-parts`) |
| 部品 (上から `editor`・`foreground`・`termcaps`・`termcolor`・`widthenv` を除いたもの) は `os` / `os/exec` / `context` を import しない | `.golangci.local.yml` の depguard (`parts-pure`) |
| 部品を足したら上の 2 つのリスト (または外す理由つきの表) に載せる | `tests/scripts/test_tuikit_depguard_covers_parts.sh` (issue 790) |
| 部品の中で `time.Now` / `time.Since` を呼ばない | `.golangci.local.yml` の forbidigo |
| 幅モデルは 1 系統 (runewidth・uniseg・`ansi.StringWidthWc` を使わない) | `.golangci.local.yml` の depguard / forbidigo |
| 折り返しは `termwidth.Wrap` / `WordWrap` (`ansi.Hardwrap` / `Wrap` / `Wordwrap` を直に呼ばない。issue 590) | tuikit と全消費者の `.golangci.local.yml` の forbidigo |
| tuikit と消費者 (go.mod に tuikit を持つ module) の x/ansi・bubbletea のバージョンが一致し、全部が折り返しの禁止を持つ | `tests/scripts/test_tuikit_consumers_aligned.sh` (`make test` が自動で拾う。issue 603) |
| VS16 付きの文字列リテラルを書かない / 2 本目の幅エンジンを使わない | glogx の `own_sources_test.go` 経由の走査 (tuikit も対象。走査の根は glogx の go.mod の replace と突き合わせて固定) |
| glogx の一覧 4 画面が移動の語彙を `listnav.MotionOf` から取り、半ページが `listnav.Half(各画面が基準に渡す行数)` | glogx の `motion_vocabulary_test.go` (入口 `browseModel.handleKey` から、別名と一次語彙の結果の一致と、半ページの移動量を見る) |

CI は `.github/workflows/src_tuikit.yml` (lint + test)。tuikit を変えると、使う側のうち glogx・pro-con・treefiler・schedkeys・
ratelimit・mac-lan-manager・slack-bbs の CI も走る (各 workflow の paths に `src/tuikit/**` がある)。restartable は tuikit を go.mod のバージョンで固定している
(replace を持たず go install できる形) ので走らない。restartable に取り込むときはバージョンを上げて restartable 側の CI で確かめる。

## フレームの重さを測る

`View()` の文字列を作る時間だけを測るベンチは、bubbletea v2 のレンダラ (文字列を毎回セルへ書き直して前のコマと差分を取る) の分を見ない。
レンダラは pro-con の 200 × 50 で View の約 2 倍、glogx の j/k で約 10 倍かかる (issue 607 の実測)。

- レンダラ込みで測る: `framebench.NewRenderer` を作り、1 コマごとに `r.Frame(v.Content, v.Cursor)`。`r.Written()` は端末へ出たバイト
  (例: pro-con `BenchmarkFrame*Rendered` / glogx `BenchmarkCursorMoveViewJARendered`)。同じ画面を描き続けると描かない (bubbletea と同じ) ので、
  描き直しの重さを測るならコマを動かす
- 件数で伸びないことを守る: 件数を 2 通りにして View の確保バイトの比を見る (時間は合否にしない)。例: pro-con `TestDrawerActivityViewAllocDoesNotGrowWithItems` /
  glogx `TestListFramesAllocBytesDoNotScaleWithItems` / `TestStatusFrameAllocBytesDoNotScaleWithFileCount`
- 🚨 ultraviolet のバージョンは取り込んだ側の go.mod で決まる。tuikit と消費者のバージョンは `tests/scripts/test_tuikit_consumers_aligned.sh` が揃える (x/ansi・bubbletea と同じ)

## デモ

```sh
cd src/tuikit
go run ./examples/listdetail          # 実速度で触る
go run ./examples/listdetail -slow 3  # 演出を 3 倍に伸ばす
go run ./examples/toast               # 通知 (s 成功 / f 失敗 / i 進行中 / l 長い通知 / q 終了)
make demo                             # vhs で 2 つの gif を撮り直す (vhs が要る)
```

撮る手順は [`examples/listdetail/demo.tape`](examples/listdetail/demo.tape) と [`examples/toast/demo.tape`](examples/toast/demo.tape)。部品や演出を変えたら撮り直す。

![toast: 右下の通知のスタック](examples/toast/demo.gif)

- vhs (xterm.js) の描画では、縦の罫線 `│` が字の高さまでしか描かれず、箱の下の辺の角 (`▖` / `▗`) が小さな四角になって縦の線と繋がらない。
  本物の端末では繋がって描かれる (gif だけの見え方の違い)

- 🚨 デモの状態記号は ASCII にしてある。`○ ● ✓` のような East Asian Ambiguous の字は、vhs の描画
  (xterm.js) が 2 桁と数えて差分描画の位置がずれ、gif でだけカーソル行の反転が消える (tmux では正しく出る)

## 取り込み方 (dotfiles の中から)

```
// go.mod
require github.com/jiikko/dotfiles/src/tuikit v0.0.0
replace github.com/jiikko/dotfiles/src/tuikit => ../tuikit
replace github.com/jiikko/dotfiles/src/termsafe => ../termsafe
```

tuikit は `src/termsafe` を require している (`markdown` / `toast` が使う)。replace は推移しないので、手元の termsafe を使うには取り込む側にも termsafe の replace を書く
(glogx・pro-con・ratelimit・treefiler・mac-lan-manager・slack-bbs はそうしている)。
