# 1263 (chore): bubbletea を v2.4.2 へ上げる (slack-bbs を src/archive へ移し、残る 7 module を上げる。go 行は 1.26.0 になる)

起票日: 2027-01-01

## 概要

ユーザーの指示 (2027-01-01): bubbletea を上げる。repo の中で bubbletea を使っている module は全部上げる。前の調査は 713 にある。

- 8 module の go.mod / go.sum を v2.4.2 に上げた木を作り、module ごとの lint とテスト・6 つの TUI の実画面・送る量・待機中の費用を
  v2.0.8 と比べた (2027-01-01〜02)
- 全幅の pane (437x104) で日本語の本文を 1 行下へ送ると、端末へ送る量が 0.3〜2.5KB から 23〜70KB に増えると分かった
  (下の「全角の行のスクロール」)。1069 で直した slack-bbs の本文のスクロールがこれに当たり、上げる前の承認のときに伝えた
  「端末へ送る量が 1.55 倍」の範囲を超えるので、統合を止めて選択肢をユーザーに聞いた (2027-01-02)
- **ユーザーの指示 (2027-01-02): slack-bbs を `src/archive/` へ移して依存から外し、bubbletea を上げる**。slack-bbs を移し、残る 7 module
  (tuikit・glogx・treefiler・mac-lan-manager・schedkeys・restartable・ratelimit) を v2.4.2 に上げて統合した (下の「決着」と「統合した中身」)
- 上げた後も残る悪化: popup で起こす glogx は端末へ送る量が合計で 1.5〜1.6 倍、treefiler は 2.2 倍 (1 手ごとには 3 倍を超える手もある)。
  glogx を全幅の pane で起こすと、日本語の行の 1 行送りが 0.3〜2.5KB → 7〜26KB、log を 1 commit 進める手が 6.0KB → 53.8KB (200x50・14 回の中央値) になる。
  Terminal.app での体感は確かめていない (1273 で人が確かめる)
- 良くなったもの: 待機中の起床 (残る 5 つの TUI で 182〜316 回/秒 → 0〜60 回/秒)、キーから最初の出力まで (glogx の一覧の `j` で 17.2ms → 1.0ms)

## 上げる範囲

- 起票の時点で bubbletea を直接 require する module は 7 つ (tuikit・glogx・treefiler・mac-lan-manager・slack-bbs・schedkeys・restartable)。
  tuikit を replace で使う ratelimit も go.mod が追従するので、最初の木では 8 つの go.mod を上げて測った (下の計測は、断りが無ければこの木のもの)
- 統合したのは、slack-bbs を除く 7 つの go.mod / go.sum。slack-bbs は `src/archive/slack-bbs` へ移し、上げていない
  (go.mod は v2.0.8 と `replace … => ../<dir>` のままで、その場所ではビルドできない。戻し方は `src/archive/README.md`)
- 上げた先: `charm.land/bubbletea/v2` v2.4.2 (2026-12-29 公開)・`charmbracelet/x/ansi` v0.12.0・
  ultraviolet `v0.0.0-20261229025949-248a43a2084f`・`go 1.26.0`・`xo/terminfo` v1.0.0・`bits-and-blooms/bitset` v1.24.6。
  colorprofile は v0.4.3 のまま
- v2.5.0 が 2027-01-01 10:02 (UTC) に出ていた (上げ先を v2.4.2 としてユーザーに聞く約 4 時間前。聞いたときは気づいておらず、713 で測った v2.4.2 を上げ先にした。
  承認を得たのは v2.4.2)。ultraviolet は `v0.0.0-20261229074204-f495e02b24d4`、x/ansi は v0.12.3。
  この ultraviolet と v2.4.2 の ultraviolet の差分に `terminal_renderer.go` と `terminal_renderer_hardscroll.go` は入っていないので、
  下のスクロールの費用は同じ見込み (v2.5.0 では測っていない)。bubbletea 自身の差分は diff の出力で 4,987 行 (追加と削除は約 3,090 行。テストを含む) で、読んでいない
- 待機中の刻みが止まるのは v2.1.2 から (713 の調べ)。全角の行を行ごと書き直す処理は ultraviolet の #150 (`006e29f`) で入り、
  スクロールした行に印を付ける `damage` は `v0.0.0-20261008173134` (bubbletea v2.1.0 が使う) にある。
  「刻みは止まるが、スクロールは軽いまま」というバージョンは無い

## 確かめたこと (v2.0.8 と v2.4.2。この Mac・隔離した tmux 3.7c・隔離した HOME)

旧と新のビルドを同じ run の中で交互に起こして比べた。キーごとに、アプリがペインへ書いた量 (`pipe-pane`)・tmux が外側の端末へ送った量
(外側の client は pty。機能は RGB あり・sync なしで、1069 と同じ)・キーから最初の出力までと出力が止まるまでの時間を取り、複数の周は中央値を見た (周の数は下の表)。
画面は `capture-pane -e` を色と属性まで解釈し、セルごとに比べた (hard tab・空白の文字色のような、見た目に出ない違いは同じとみなす)。

### 検査

- 8 module のビルド、`tests/scripts/test_tuikit_consumers_aligned.sh`、`make test-module M=src/<m>` × 8 は通った (8 つを上げた最初の木で)
- 統合した木 (slack-bbs を移し、7 つを上げたもの) の検査は、下の「統合した中身」に書く

### 画面 (旧と新)

| TUI | 条件 | 結果 |
|---|---|---|
| glogx | 200x50・この repo・40 手 × 2 周 (diff・status・本文を送る 6 手は中身が画面に収まって動かず、スクロールを含まない) | 起動と終了後を入れた 42 枚のうち 37 枚が同じ。違った 5 枚は時刻の数字・残量の盤のアニメ・撮るのが早かった手。4 枚は同じビルドどうしでも違い、起動の 1 枚は 2 周のうち 1 周で時刻の数字 2 セルが違う |
| glogx の log と diff | 200x50・ASCII だけの diff と日本語の diff を送り、log を 50 回進める 74 手 × 2 周 (log が動いたのは 14 回) | 76 枚のうち 69 枚が同じ。違った 7 枚は ASCII の diff の手で、同じビルドどうしでも同じだけ違う |
| glogx の issues viewer の本文 | 437x104・一覧を番号で 1 件に絞って本文を送る 21 手 × 2 周、絞らずに 1259 の本文を送る 18 手 × 2 周 | 絞った方は 23 枚とも同じ。絞らない方は、本文を開いている 10 枚で 1 セルの色が違い、同じビルドどうしでも同じだけ違う |
| treefiler | 160x45・作った木・36 手 × 2 周、resize を含む 27 手 | ZWJ・肌色の絵文字の名前を含む行の右端だけが違う (下の「幅」)。`!` でコマンドを実行して戻る手も同じ |
| schedkeys | 36 行・メニュー 13 手 × 3 周、一覧 6 手 × 4 周 | 同じ (一覧の 1 周目だけ、撮るのが早かった手が違う) |
| restartable | 120x36・`/bin/sleep` を子に 6 手 × 3 周 | 同じ (違いは画面に出る pid の数字だけ) |
| mac-lan-manager | 160x45・移動と開閉の 17 手 × 2 周 | 19 枚とも同じ |
| slack-bbs の読む画面 | 合成の板 (2 チャンネル・31 話題・最長 300 発言) を `view.New` に渡して `view.Run` で開く。200x50 の 21 手 × 2 周 (本文が画面に収まる板で、スクロールを含まない)、437x104 の本文 18 手 × 3 周 | 本文を送る手は同じ (違いは見出しの時刻の数字 1 セル)。一覧へ戻る手は、旧にだけ背景色の抜けたセルが残る (下の注) |

- treefiler は、アプリがエンジンへ渡した画面の文字列を別の window にそのまま出した画面と、実際の画面も比べた。新は、比べられた 16 手のうち 7 手が一致し、
  9 手は絵文字の名前を含む行の右端が欠けるだけだった。旧は 18 手のうち 16 手が一致した。残りの 2 手は幅を縮めた直後で、肌色つきの絵文字の名前の行に
  縮める前の描き残りがあった (正解より 6 セル長い行で、枠の 1 セルが空白)
- slack-bbs の一覧へ戻る手 (本文の板が右へ滑って閉じる) の後、旧は、背景色のあるセルに挟まれた背景色の無いセルが 1 桁ぶん縦に残ることがある
  (437x104 の 3 周で 9・9・2 個、押しっぱなしの計測の 3 周で 16・0・0 個)。新は 6 周とも、新 + 下の書き換えは 3 周とも 0 個
- slack-bbs の本物のバイナリは、手元のキャッシュに分類の合う板が無く、空の板しか撮れなかった。そこでは、旧は閉じた知らせの跡に背景色の無いセルが 1 つ残り、新は残らなかった
- 撮っていないもの: glogx の `e` (nvim を開く)・貼り付け (`PasteMsg`)、slack-bbs の購読の画面、各 TUI の外のアプリを開くキー・消すキー

### 待機中 (何も打たない 4〜9 秒)

| TUI | CPU (旧 → 新) | 割り込みの起床 (回/秒。旧 → 新) |
|---|---|---|
| glogx | 0.33% → 0.002〜0.08% | 291〜305 → 0.6〜43 |
| treefiler | 0.61〜0.81% → 0.18% | 207〜263 → 49〜60 |
| schedkeys | 0.17〜0.68% → 0.011〜0.016% | 182 → 7〜9 |
| restartable | 0.62〜0.92% → 0.031〜0.037% | 292〜315 → 10〜11 |
| mac-lan-manager | 0.33〜0.86% → 0.000% | 313〜316 → 0 |
| slack-bbs (合成の板) | 1.4〜2.6% → 1.2〜1.3% | 180〜185 → 40〜42 |

slack-bbs は、待機中もアプリが書き続けている (5.6 秒で旧 3.5KB・新 13KB。何の描画かは確かめていない)。

### キーから最初の出力まで

ほとんどの手で短くなった (旧は次の描画の刻みを待つ。新はキーで描画を起こす)。2 周の中央値で、glogx の一覧の `j` は 17.2ms → 1.0ms、issues viewer の `j` は 14.0ms → 0.5ms。
713 の測定 (各 80 回の中央値で 9.4ms → 1.3ms) と同じ向き。

### 端末へ送る量

**popup の中** (glogx と treefiler の起こし方。437x104 の端末・popup は 90% x 85%。tmux が外側の端末へ送った量。2 周の中央値):

| 手 | 旧 | 新 | 新 + 下の書き換え |
|---|---|---|---|
| glogx: issue の本文の `j` / `k` 1 回 (一覧を絞らない状態) | 17〜27KB | 33〜46KB | 24〜37KB |
| glogx: 日本語の diff の `j` / `k` 1 回 | 30〜31KB | 50〜52KB | 31〜32KB |
| glogx: ASCII だけの diff の `j` 1 回 | 26.0〜26.2KB | 26.3〜26.4KB | 26.0〜26.4KB |
| glogx: log を 1 commit 進める `j` (画面が滑った 12 回の中央値) | 127KB | 198KB | 135KB |
| glogx: log を進める 14 回の合計 | 1,446KB | 2,416KB (1.67 倍) | 1,600KB |
| glogx: log と diff の 38 手の合計 (起動を除く) | 2,359KB | 3,597KB (1.53 倍) | 2,550KB (1.08 倍) |
| glogx: issues viewer の 18 手の合計 (起動を除く) | 841KB | 1,329KB (1.58 倍) | 1,290KB (1.53 倍) |
| glogx: issues viewer を開く / 本文を開く | 41KB / 77KB | 79KB / 156KB | 103KB / 157KB |
| treefiler (枠あり): 35 手の合計 (起動を除く) | 245KB | 530KB (2.16 倍) | (測っていない) |
| treefiler: 1 手で最も多い手 (プレビューを開く `p`) | 17KB | 47KB | (測っていない) |

**全幅の pane** (popup ではない。slack-bbs は `_tmux.conf` に popup の bind が無く、1069 も pane の中で測っている。tmux が外側の端末へ送った量):

| 手 | 旧 | 新 | 新 + 下の書き換え |
|---|---|---|---|
| **slack-bbs: 本文の `j` / `k` 1 回 (437x104。2 回目以降の `j` 9 回と `k`)** | **0.41〜0.78KB** | **69.3〜70.0KB** | 1.4〜3.0KB |
| slack-bbs: 本文を開いた直後の最初の `j` (出力が止まるまで 0.5 秒かかる手) | 22.0KB | 86.3KB | 19.2KB |
| slack-bbs: 本文の半ページ送り (437x104) | 20〜22KB | 629KB | 87〜90KB |
| slack-bbs: 本文で `j` を 30ms おきに 90 回 (押しっぱなしの 2.7 秒。437x104) の合計 | 176KB | 6,278KB | 256KB |
| slack-bbs: 同じく `k` を 90 回の合計 | 68KB | 6,293KB | 210KB |
| glogx: issue の本文の `j` 1 回 (437x104・一覧を絞らない状態) | 1.5〜2.5KB | 22.7〜23.8KB | 10.4〜12.0KB |
| glogx: 同じ画面の `k` 1 回 | 45.2KB | 25.2KB | 13.5KB |
| glogx: 同じ画面の半ページ送り (`C-d` / `C-u`) | 159KB / 333KB | 154KB / 166KB | 102KB / 111KB |
| glogx: issue の本文の `j` / `k` 1 回 (437x104・一覧を 1 件に絞った状態) | 0.27〜0.85KB | 24.8〜26.2KB | 1.3〜2.0KB |
| glogx: 日本語の diff の `j` / `k` 1 回 (200x50) | 0.27〜0.58KB | 6.8〜7.7KB | 0.86〜1.3KB |
| glogx: ASCII だけの diff の `j` 1 回 (200x50) | 0.28〜0.53KB | 0.93〜1.1KB | 0.70〜1.1KB |
| glogx: log を 1 commit 進める `j` (200x50・14 回の中央値。1 回ごとの倍率は 1.7〜25 倍) | 6.0KB | 53.8KB | 12.9KB |
| glogx: 200x50 の 40 手の合計 (起動を除く。diff と本文のスクロールを含まない) | 893KB | 522KB (0.58 倍) | (測っていない) |

- アプリがペインへ書く量は、全幅の pane の同じ手で、slack-bbs の本文の `j` / `k` が 0.36〜0.61KB → 62.4〜63.1KB、glogx の 40 手の合計が 306KB → 624KB (2.04 倍。2 周の中央値)、
  treefiler の 36 手の合計 (160x45) が 149KB → 258KB、mac-lan-manager の 17 手の合計 (160x45) が 129KB → 168KB
- popup の中では、旧でも ASCII の diff の 1 行送りで約 26KB を外側へ送る。tmux が popup の中のスクロールを、外側の端末のスクロールとして渡さずに描き直すためと読んでいる
  (tmux のソースでは確かめていない)。だから popup で起こす TUI では、量の多い手の差が小さい
- popup の 1 手ごとの倍率: 旧が 10KB 以上の手は、glogx で 0.9〜2.2 倍、treefiler で 0.8〜3.0 倍。旧が 10KB 未満の手は、glogx で 1.5〜4.0 倍 (新で最大 15KB)、
  treefiler で 1.0〜21 倍 (検索を閉じる 0.2KB → 5.1KB、ヘルプを閉じる 1.4KB → 17.9KB。新で最大 28KB)
- 全幅の pane では、旧は下へ送るスクロールをそのまま外側へ渡し、1 行送り (`j`) は 0.3〜2.5KB で済む。新はずらした行を書き直すので、日本語の本文の `j` は
  437x104 で 23〜70KB になる (glogx の絞らない本文で約 9〜16 倍、slack-bbs で約 90〜170 倍)。glogx の絞らない本文の `k` と半ページ送りは、旧の方が多いか同じ (上の表)
- 押しっぱなし (この Mac のキーリピートは `KeyRepeat` 2 = 30ms おき) では、新は 2.7 秒で約 6.3MB (毎秒約 2.3MB) を外側へ送る。
  外側をすぐ読む計測の道具が相手なら、3 つのビルドとも最後のキーから 27ms 以内に出力が止まり、90 行進んだ同じ画面に着いた (3 周)。
  Terminal.app がこの量を描く時間は測れていない
- 画面が大きく切り替わる手は、手によって増減が分かれ、旧は計測ごとの揺れも大きい (glogx の issues viewer を開く 346KB → 107KB・本文を開く 809KB → 184KB・
  本文を閉じる 44KB → 199KB、slack-bbs の一覧へ戻る 205〜621KB → 611KB)

## 全角の行のスクロール (統合を一度止めた理由)

- 起きること: 全幅の本文 (日本語の行) を 1 行送ると、旧はスクロール領域でずらして変わった所だけを書く (0.3〜0.9KB)。新は、ずらした後に
  **ずらした行のうち全角文字を含む行を全部、行ごと書き直す** (行ごとに `CSI ?7l`・行頭へ・行の消去・最後の空白でないセルまでの全セル・`CSI ?7h`・カーソルの絶対位置)。
  キーから出力が止まるまでは、全幅の pane の slack-bbs の本文の `j` で 10〜20ms → 27〜33ms (437x104。2 回の計測)
- 重くなる場面: 全幅の pane で起こす TUI の、日本語の行が並ぶ画面のスクロール。slack-bbs の本文 (1069 が全幅にした画面) が当たる。
  glogx と treefiler も、popup でなく pane で直接起こせば当たる。popup の中では、旧も描き直しているので差が小さい (上の表)
- 原因 (ultraviolet `v0.0.0-20261229025949-248a43a2084f` のソースで確認):
  - `terminal_renderer_hardscroll.go` の `scrolln` は、スクロールした範囲の行に `s.damage(top, bot-top+1)` で印を付ける
  - `terminal_renderer.go` の `paintLine` は、`lineHasDrift` が真の行を差分で描かない (前のコマか今のコマの行に、幅 2 以上のセルか、幅の方式で数え方が割れる幅 1 のセルがある行)。モデル (`curbuf`) と同じ行は飛ばすが、
    `damage` の印の付いた行は、モデルと同じでも `repaintLine` で書き直す。ASCII だけの行は `transformLine` が差分を取り、何も書かない
  - `scrolln` のコメントは「スクロールが正しい位置に置いた行は、比較だけで出力は無い。それがハードウェアでスクロールする意味」と言うが、全角を含む行ではそうならない
  - `damage` の印を読むのは 2 か所。差分のループ (アプリが触っていない行も、印があれば見る) と、`paintLine` の上の条件 (印があれば、モデルと同じ全角の行も飛ばさない)。
    スクロールで動かしただけの行に要るのは前者だけ
- upstream の経緯 (`charmbracelet/ultraviolet`):
  - #150 (`006e29f`) が、全角を含む行を毎フレーム行ごと書き直す形にした。#210 (2026-10-10) がそれを退行として報告し、#212 (2026-12-03 に merge) が
    「印が無く、モデルと同じ行は飛ばす」を入れた。#212 の説明は「renderer が自分で動かした・消した行は `damage()` が記録していて、それらは今も書き直す」と書く
    (スクロールした行を書き直すのは、分かった上での安全側の選択)
  - `terminal_renderer.go` と `terminal_renderer_hardscroll.go` への最後の commit は 2026-12-03 で、main も同じ。open の issue・PR の新しい 30 件 (2027-01-02 に一覧) の題に、
    スクロールした全角の行の書き直しを扱うものは見当たらない。近い題に #274「skip redundant width-drift scans」と
    #233「move whole lines when a scroll spans the buffer's width」がある (どちらも題を見ただけで、中身を読んでいない)
- 裏取り (2027-01-02): ultraviolet の写しに「スクロールで動かしただけで、モデルと同じ行は書き直さない」を入れたビルドで測ると、全幅の pane の
  slack-bbs の本文の `j` / `k` は外側へ 1.4〜3.0KB (出力が止まるまで 7〜9ms) に戻った (上の表の右の列)。
  画面は、書き換えていない新と同じだった (slack-bbs 20 枚・glogx の issue の本文 23 枚と 20 枚は全部同じ。glogx の log と diff は 76 枚のうち 69 枚が同じで、
  違った 7 枚は、同じビルドどうしでも色が違う ASCII の diff の手)。
  一覧の切れ端が左に並ぶ glogx の issue の本文では 10〜12KB までしか戻らない (行の一部が変わった全角の行は、この書き換えでも行ごと書き直す)

  ```diff
  --- a/terminal_renderer.go
  +++ b/terminal_renderer.go
   	damaged          []bool       // rows this render disturbed itself, see [TerminalRenderer.damage]
  +	scrolled         []bool       // ハードウェアのスクロールで動かした行
  @@ func (s *TerminalRenderer) paintLine
  -	if drift && !force && (y >= len(s.damaged) || !s.damaged[y]) && lineUnchanged(s.curbuf.Line(y), newbuf.Line(y)) {
  +	if drift && !force && (y >= len(s.damaged) || !s.damaged[y] || (y < len(s.scrolled) && s.scrolled[y])) && lineUnchanged(s.curbuf.Line(y), newbuf.Line(y)) {
   		return
   	}
  @@ func (s *TerminalRenderer) beginDamage(height int)
  +	if len(s.scrolled) != height {
  +		s.scrolled = make([]bool, height)
  +	} else {
  +		clear(s.scrolled)
  +	}
  --- a/terminal_renderer_hardscroll.go
  +++ b/terminal_renderer_hardscroll.go
  @@ func (s *TerminalRenderer) scrolln
   	s.damage(top, bot-top+1)
  +	for i := max(top, 0); i <= bot && i < len(s.scrolled); i++ {
  +		s.scrolled[i] = true
  +	}
  ```

  これは原因を確かめるための書き換えで、テストを足していない。今のソースで `damage` を呼ぶのは `scrolln`・枠の大きさの変化・inline の幅の変化の 3 か所で、
  後の 2 つが起きたコマではスクロールの最適化が走らない (fullscreen の大きさの変化は `s.clear` を立てて全体を描き直す経路へ行き、幅の変化の印は fullscreen では付かない)。
  だから今は、スクロールの前に別の理由で印が付いた行を飛ばすことは無い。`damage` の呼び出し元が増えると崩れるので、使うなら、対象をスクロールだけで印が付いた行へ絞る形にして
  ultraviolet のテストを足す
- 体感は測れていない (Terminal.app が描く時間は tmux の外)。1069 では、1 行あたり約 199KB で「もっさりする」と報告があった。約 54KB、続いて全幅で約 4〜6KB まで減らし、
  4〜6KB の状態を触って「スムーズになった」と返事をもらった。`src/archive/slack-bbs/view/view.go` の `paneAs` のコメントは約 53KB を「もっさりした」量として書く。
  slack-bbs の本文の約 70KB がどう感じるかは、人が触らないと決まらない。glogx は popup の中で、旧でも 1 行 17〜31KB・log を 1 commit 進めて 123KB を送っている
- アプリの側で避ける手は見つからなかった (行に全角があれば必ず書き直しの対象になる。スクロールの最適化を切っても、変わった行は全部書き直しになる。
  エンジンの幅の方式を変えても `lineHasDrift` は幅 2 以上のセルで真になる)

### ユーザーに聞いた選択肢と決着 (2027-01-02)

聞いたときの表 (8 つを上げた木が前提):

| 選択肢 | 何が起きるか | 失うもの |
|---|---|---|
| 上げずに待つ (聞いたときに推奨として出した) | go.mod は v2.0.8 のまま。この issue を pending にし、upstream が直したら上げ直す (こちらから報告は出さない。表の下) | 待機中の起床 (TUI 1 つで 180〜316 回/秒)・CPU (slack-bbs を除く 5 つで 1 コアの 0.2〜0.9%) とキーから最初の出力までの待ち (約 9〜17ms) が今のまま残る |
| このまま v2.4.2 で統合する | 8 module を上げる。待機中の費用とキーの反応は上の表のとおり良くなる。glogx (popup) の送る量は合計で 1.5〜1.6 倍、treefiler (popup) は 2.2 倍 | slack-bbs の本文の 1 行送りが 1KB 未満 → 約 70KB になる (437x104 の全幅の pane)。1069 が本文を全幅にして避けた約 53KB を超え、`paneAs` のコメントの「全幅なら約 5KB」が成り立たなくなる。体感は未確認 |
| 直した ultraviolet で統合する | ultraviolet の fork に上の修正 (製品に使える形に直したもの) を入れ、restartable を除く 7 module の go.mod の replace で差し替えて v2.4.2 で統合する (restartable は `go install …@<バージョン>` で入れるので replace を持てない)。slack-bbs の本文は 1.4〜3.0KB | fork の保守 (bubbletea を上げるたびに合わせ直す)。公開の fork を作ることになる (repo の中に写しを持つ形なら、テストを除いて 16,452 行) |

決着 (2027-01-02): ユーザーの返事は「src/archiveディレクトリにslack-bbsを移動して、依存から外してください。んで、bubbleteaのバージョンあげれる？」。
表の 2 つ目 (このまま v2.4.2) から、いちばん重くなる slack-bbs を外した形になる。ultraviolet は upstream のままで、fork は作っていない。
返事の後半は問いの形で、slack-bbs を外せば上げてよいという指示と読んで、統合まで進めた。この読みも作業した session の解釈で、統合の報告に書く
(もとの依頼 (2027-01-01) は、上げる指示だった)。

- slack-bbs は使うのをやめるものとして扱った。コードを `src/archive/slack-bbs` へ移し、CI の lane・launcher (`bin/slack-bbs`)・skill `slack-bbs` とその eval・
  文書の名指しを外した。`slack-bbs` コマンドと skill は使えなくなる。「依存から外す」をここまで広く読んだのは作業した session の解釈で、ユーザーには確かめていない
  (統合の報告に書く)。根拠は「archive」の語と、この Mac のキャッシュ (`~/.cache/slack-bbs`) の最後の書き込みが 2026-11-27 であること。
  読みが違っていたら `src/archive/README.md` の「戻すとき」で戻す
- 表の 2 つ目の「失うもの」(slack-bbs の本文の 1 行送りが約 70KB) は、動く道具の挙動としては無くなった。archive から戻すときは、戻した木で 1069 の測り方で測り直す
- 表の 1 つ目 (上げずに待つ) は採らなかったので、この issue は pending にしない

upstream への報告: `charmbracelet/ultraviolet` へ報告を出してよいかを聞き、ユーザーの返事は「レポートしないで」だった (2027-01-02)。issue・PR を出さない。

採らなかった案: slack-bbs を動く module のまま v2.0.8 に残す。tuikit を使う module は、x/ansi・bubbletea・ultraviolet を同じバージョンにそろえる約束がある。
この約束は `tests/scripts/test_tuikit_consumers_aligned.sh` で止めている (消費者を、tuikit の幅のテストと違うバージョンでビルドしないため)。slack-bbs も tuikit を使う。
archive へ移した写しは、ビルドと検査の対象ではないので、この約束の外にある (v2.0.8 のまま置いてある)。

## 幅 (x/ansi v0.11.7 → v0.12.0)

tmux 3.7c は mode 2027 の問い合わせに「知らない」(`CSI ?2027;0$y`) と答えるので、bubbletea が画面の文字列をセルへ割り付ける幅の方式は新旧とも WcWidth のまま。47 クラスタを
`ansi.WcWidth.StringWidth`・`ansi.GraphemeWidth.StringWidth`・`termwidth.Of` と、tmux が実際に進めた桁で比べた。

| クラスタ | 旧の Wc | 新の Wc | Grapheme・termwidth (新旧同じ) | tmux 3.7c |
|---|---|---|---|---|
| 家族 (ZWJ 4 人) | 2 | **8** | 2 | 2 |
| 技術者・宇宙飛行士 (ZWJ) | 2 | **4** | 2 | 2 |
| 炎のハート・虹の旗 (ZWJ) | 2 | **3** | 2 | 2 |
| 肌色つき | 2 | **4** | 2 | 2 |
| ハングル字母 3 つの合成 | 2 | **4** | 2 | 2 |
| keycap・単体では幅 1 の記号に VS16 が付いたもの (警告・チェックなど 8 つ) | 1 | 1 | 2 | 2 |
| 国旗 | 2 | 2 | 2 | 2 |
| 半角カナ + 濁点・半濁点 | 2 | 2 | 1 | 2 |

- 新で崩れるのは、エンジンが tmux より多く数える行 (ZWJ・肌色・ハングル字母)。エンジンが行を幅を超えたと見て右端を切るので、その行の右端の 1〜6 セル
  (枠・影・スクロールバー・背景色) が欠ける。隣の行は壊れない (glogx で `j` 9 回・`k` 8 回、treefiler で 36 手を確かめた)
- 🚨 訂正: 713 の「keycap を含む行は右枠が 1 桁ずれた」は、桁を自前で数えた道具の誤りだった。tmux に桁を数えさせると、keycap の行の右枠は新旧とも同じ桁にある。
  旧は keycap の囲みの合成文字 (U+20E3) が画面に出ておらず、新は出る
- 半角カナ + 濁点の行は、旧から右枠が欠ける (アプリは 1、tmux は 2 と数える)。新でも同じ
- `docs/glogx-bubbletea-v2.md` の「国旗 2/1」は今の計測と合わない (旧でも Wc は 2)
- この repo での頻度 (2027-01-02 に数えた。U+200D・肌色の修飾 U+1F3FB〜1F3FF・ハングルの字母を含む行):
  - commit の件名 10,252 件に 0 件、本文 79,301 行に 2 行 (肌色)
  - issues/ と docs/ の md 135,015 行に 12 行 (ZWJ 2・肌色 10)
  - 追跡しているファイル名 5,267 件に 0 件

### 試した案: 幅の方式を GraphemeWidth にそろえる (入れていない)

`termsync.ProgramOptions` の filter で mode 2027 の答えを「リセット」に書き換えると、bubbletea は画面の文字列を GraphemeWidth でセルへ割り付ける。
glogx の実験ビルドでは、tmux の中で家族・技術者・肌色の行の右枠が直った。半角カナ + 濁点の行は「右端が切れる」から「右端に重ね書きされる」へ変わる (隣の行は壊れない)。

入れていない理由: 全部の TUI の幅の方式を変える設計の変更で、Terminal.app で直接起こしたとき (bubbletea が mode 2027 を問い合わせない) は働かず、
mac-lan-manager・schedkeys・restartable は `termsync.ProgramOptions` を使っていない。この repo の実データに該当の行がほぼ無い。
入れるかはユーザーの判断 (2027-01-02 の報告に書いた)。

## ほかに変わる挙動 (ソースと実測)

- **終了時の返事待ち**: 終了 (と `ReleaseTerminal`) のとき、最後の問い合わせから 1 秒以内なら DA1 (`CSI c`) を送り、返事を最大 500ms 待つ。
  pty に直接つないだ glogx で、DA1 に答えない端末では、起動してすぐの `q` から終了までが 164〜172ms → 669〜680ms (各 3 回)。DA1 に答える harness では旧 168〜175ms・新 164〜174ms、
  最初の出力から 1.5 秒後の `q` では旧 163〜173ms・新 173〜176ms で、どちらも差が無い。tmux の中の終了も旧と同じだった。Terminal.app が DA1 に答えるかは、この作業では確かめていない。
  影響を受けるのは、返事をしない pty で TUI を起こしてすぐ終えるテストと道具: restartable の `internal/ui` の pty のテスト 5 本が各 +0.5 秒
  (パッケージで 1.19 秒 → 3.74 秒。全部 PASS)。treefiler の pty のテストは変わらない (8.8 秒 → 8.6 秒)
- **キーボード拡張の列**: 起動は `CSI >4m … CSI >4;2m CSI =1;1u CSI ?u` → `CSI >4m … CSI >4;2m CSI >1u CSI ?u`、終了は `CSI >4m CSI =0;1u` →
  `CSI >4m CSI <1u` (と、上の DA1)。tmux 3.7c の中の 6 つの TUI のキーは上の画面の比較のとおり動いた。Terminal.app で直接起こしたときは確かめていない (機械で確かめられない)
- **`Run()` の戻り値**: v2.4.2 の `Run()` は、出力への書き込みの失敗を戻り値で返す (`Run()` の終わりの `firstWriteErr`。v2.0.8 はこれを持たない)。各 module が error をどう扱うかはソースで確かめた:
  glogx は stderr に「対話ブラウズを開始できません (静的出力に切替)」と出して静的出力へ進む (`main.go` の `RunBrowse` の呼び出し元)。treefiler と mac-lan-manager は
  stderr に出して exit 1、schedkeys は exit 2、restartable は `setRunErr` へ渡す。書き込みが失敗する場面は起こしていない (下の「確かめていないもの」)
- `Kill()` が初期化を待つ (呼ぶのは restartable の `presenter.go` だけ。restartable のテストは通る)。exec の前に画面を消す (`clearView`。`tea.Exec` を使うのは
  glogx の `extcmd`・treefiler・mac-lan-manager。画面の比較で通したのは treefiler の `!` だけ)

## 統合した中身 (2027-01-02)

commit は 6 本 (件名):

1. 「chore(slack-bbs): src/archive へ移し、CI・launcher・skill から外す」: `src/slack-bbs` の 61 ファイルを `src/archive/slack-bbs` へ rename (中身は書き換えていない)。
   消したもの: `.github/workflows/src_slack-bbs.yml`・`bin/slack-bbs` (と root の Makefile の `ZSH_SYNTAX_FILES` の行)・skill `slack-bbs` とその eval・`_claude/CLAUDE.md` の skill の一覧の行。
   `scripts/go_packages_index.sh` は `src/archive/` の下を索引に入れない (自己テスト 2 件を足した)。置き場の約束と戻し方は `src/archive/README.md`。
   名指しを直したもの: `docs/glogx-ui-guide.md`・`src/README.md`・`src/PACKAGES.md` (作り直し)・`src/termsafe/README.md`・`src/atomicfile/CLAUDE.md`・`tuikit/termsync` の package doc。
   slack-bbs を例に使っていたテスト 2 本は、例を別の module に替えた (`tests/scripts/test_go_module_consumers.sh` は mac-lan-manager、`tests/selftest/test_check_bench_paths.sh` は schedkeys)。
   slack-bbs だけが呼んでいた共有の API (`atomicfile.IsTemp`・`tuikit/toast` の `Stack.InfoColor`) は残した (archive から戻すときに要る。消すかは別に決める)
2. 「chore(deps): bubbletea を v2.4.2 へ上げる」: 7 module の go.mod / go.sum
3. 「perf(tuikit): framebench を bubbletea v2.4.2 の描画の手順に合わせる」(下の「上げた後に確かめたこと」)
4. 「docs(archive): module を移した後、元の dir にビルドの成果物が残ることを書く」
5. 「docs(bubbletea): v2.4.2 に合わせて、文書とコメントの前提を直す」: `docs/glogx-bubbletea-v2.md` (バージョン・幅の表・節「v2.0.8 → v2.4.2 で変わったこと」・go 行の節・
   次に上げるときのチェックリスト)・`docs/treefiler-spec.md`・`src/mac-lan-manager/README.md`・restartable の `printableLine` と termwidth の `Truncate` のコメント
6. 「feat(setup): src/archive へ移した module の元の dir が残っていたら、setup.sh が知らせる」(下の「各マシンに残るもの」)

統合の後の見直しで足した 1 本: 「docs(bubbletea): 次に上げるときのチェックリストの、差が出ない測り方の記述を記録に合わせる」(`docs/glogx-bubbletea-v2.md` のチェックリストの 8 の言い回し。文書だけ。
`make test-unit PATHS="docs/glogx-bubbletea-v2.md"` が rc=0)。

その commit の見直しで、同じ文をもう 1 回直した: 「docs(bubbletea): チェックリストの 8 の、popup だけで測ったときの差の書き方を記録に合わせる」。
1 本目は、3 つの測り方を並べて「差が出ない」と書いた。記録では、popup の中だけの計測でも差は出ていて、小さい (行送りと半ページ送りの 4 種で 1.4〜1.9 倍。
上の「全角の行のスクロール」の「popup の中では、旧も描き直しているので差が小さい」)。出ないのは、中身が動かない画面と ASCII の画面。文書だけで、同じ検査が rc=0。

検査 (6 本を origin に重ねた木で、統合の前に回した):

- `make test`: rc=0。差が共通の部品 (root の Makefile) を含むので、差から検査を選ぶ入口が全部の検査に切り替わった。走ったもの:
  tests/ の並列の組 177 本 (ok 175・丸ごと skip 2)、直列の組 (nvim・tmux。起こした行 71・丸ごと skip 1)、Go の 30 module の lint (`0 issues.` が 30 回) と
  テスト (`ok` の package 160・FAIL 0)、production から届かないシンボルの検査 (30 module)、dupscan gate (新しい重複なし)。
  丸ごと skip の 3 本は、この checkout が `~/dotfiles` でないと回らない検査・別の repo の checkout が要る検査・macOS の開発機では回さない検査で、どれもこの変更で触っていない
- `make test-self`: rc=0 (自己テスト 47 本)。検査の仕組み (workflow・Makefile・`scripts/go_packages_index.sh`) を変えたので回した
- 統合の後、本体の checkout で: `tests/claude/test_claude_links_complete.sh` rc=0 (worktree では skip になる検査。153 個)、
  `tests/claude/test_dangling_symlinks.sh` rc=0 (下の「各マシンに残るもの」の切れた link を、この Mac で消した後)

### 上げた後に確かめたこと

- **レンダラ込みの 1 コマの重さ** (`src/glogx` の benchmark。`-benchtime 1s` を 3 回ずつ。M3 Max。3 つの組は別々の木のビルドで、同じ時間帯に続けて測った):
  `src/tuikit/framebench` は bubbletea のレンダラの手順を写して測る道具で、写していたのは v2.0.8 の手順 (毎コマ全体を描き直す) だった。
  v2.4.2 は、変わった行だけを描く。写し直した (commit 3)
  - `BenchmarkCursorMoveViewJARendered` (日本語の一覧で `j` と `k`。View 込み): v2.0.8 が 583〜587µs、v2.4.2 が 184〜196µs (約 3 分の 1)。
    写し直さないまま v2.4.2 を測ると 742〜757µs になり、向きが逆に出る
  - 同じ benchmark で端末へ書くバイトは 1 コマ 182.3 → 422.5 (ultraviolet が全角を含む行を行ごと書き直すため。上の節と同じ原因)
  - `BenchmarkCursorMoveViewJA` (View だけ) は 54.4〜57.3µs で、どの組も同じ範囲。`BenchmarkViewWithDiffJARendered` (全体を描く最初の 1 コマ) は
    809〜830µs → 838〜862µs で、組の中の幅 (約 3%) と同じ大きさの差なので、差があるとは言えない
- **性能の予算** (`tests/glogx/bench_glogx.sh` を新旧の木で 2 回ずつ。25 項目): 4 回とも、`tests/check_bench_budgets.sh` が `tests/glogx/bench_budgets.ci` の値の内と判定した
  (rc=0。値を予算の外に書き換えた写しでは rc=1 になることも見た)。確保の量の 11 項目は、2 回の平均どうしの差が −0.01%〜+0.24% (最大は `issue_scan_alloc_kb`。
  1 回ごとに見て、新の大きい方と旧の小さい方を比べても +0.42%)。時間の 12 項目は 2 回の平均で −4.4%〜+5.5% (同じ木の 2 回でも最大 8.3% 違う) で、差は見分けられない。
  比の 2 項目 (`issues_view_scale_x100`・`status_view_scale_x100`) は新旧とも 111〜118 (予算は 150)。予算は変えていない。
  統合の後の CI の Bench (統合した先端の commit の run) は success で、bench-glogx の job は同じ 25 項目を予算と照合して通った
- **mac-lan-manager の `sigwatch.go`**: コメントが前提にする「bubbletea が合図を捨てる区間」は、新旧とも `releaseTerminal` から `RestoreTerminal` まで
  (`ignoreSignals` を書く所は、この 2 つと `WithoutSignals` だけ)。コメントは直していない
- **restartable の `printableLine`**: 前提の `cursedRenderer.insertAbove` は、v2.4.2 でも空文字列を捨てる。コメントのバージョンの記述だけ直した
- **termwidth の `Truncate`**: x/ansi の切り詰めの走査と `StringWidth` の食い違い (keycap を含む文字列を切ると、幅を超える) は v0.12.0 でも同じ。
  24 通りの入力で新旧の出力が一致し、幅を超えるのは 10 通り。`FirstCluster` の doc と `TestFirstClusterWidthsSumToOf` の前のコメントにある「x/ansi v0.11.7」は、
  日付つきの計測の記録なので残した (v0.12.0 でもテストは落ちない)
- **treefiler の計測ログ** (`perflog/perflog.go` のコメントと `tools/tfperf` の、書き込みをコマへ割り当てる境目): 前提は v2.4.2 でも成り立つ。書き込みは描画の goroutine が行い、
  コマの間隔は 1/fps のまま (待機の後の最初の 1 コマだけ、起こされてすぐ描く。`startRenderer`)、1 コマに 2 回書きうる (`flushFrame` が `p.flush()` と `renderer.flush` を続けて呼ぶ)。
  ソースを読んだだけで、`tfperf` を v2.4.2 で回してはいない
- **lipgloss**: mac-lan-manager が直接 require する `charm.land/lipgloss/v2` は v2.0.5 のまま (glogx は間接の依存)。747 (段取りの 2) は、lipgloss v2.0.6 が x/ansi v0.11.8 と
  新しい ultraviolet を要求するので v2.0.5 に固定し、ultraviolet を上げるかは「全 TUI の見た目と速さの話なので、測ってから別に判断する (mac-lan-manager のついでに上げない)」と決めていた。
  この issue がその判断に当たる。747 は、その ultraviolet (`006e29f`) が全角を含む行を行ごと描き直し、1 コマで書き出す量が増えうることも書いていた (この issue の計測より前の記録)。
  713 の「結論」3 (2026-10-11) も、同じ警告を未実測として書いていた。
  固定の理由 (lipgloss を上げると x/ansi と ultraviolet も上がる) は無くなった (lipgloss v2.1.2 の go.mod は `go 1.26.0`・今と同じ ultraviolet・x/ansi v0.11.9)。lipgloss は上げていない (依頼の外)
- **dupscan gate**: 新しい重複なし。出力の「新しく足された除外 2」は、移した slack-bbs のソースにもとからある除外のコメント 2 つ (`job/job.go` の `digest`・`subs/store.go` の `version`) で、
  パスが変わって新しく数えられただけ (足した除外は無い)
- **Go が 1.26 未満のマシン**: 初回のビルドが Go 1.26 の toolchain の取得 (約 90MB) に頼る。launcher (`bin/lib/go_autobuild.zsh`) の扱いは `docs/glogx-bubbletea-v2.md` の
  「go 行は 1.26.0」の節に書いた。この Mac は go1.26.0 で、取得は起きない (取得の経路は動かしていない)

### 各マシンに残るもの (slack-bbs を移したことで)

| 残るもの | 扱い |
|---|---|
| `~/.cache/slack-bbs/` (Slack の本文と分類のキャッシュ)・`~/.config/slack-bbs/` (購読の一覧) | 消していない (利用者のデータ)。要らなければ人が消す |
| `src/slack-bbs/` (launcher の置いたバイナリと `.autobuild.*`) | module の `.gitignore` も一緒に移るので、pull の後は `git status` に untracked で出る。`./setup.sh` が最後の段で dir と中身を知らせる (`scripts/warn_archived_module_leftovers.sh`)。消すのは人 (自動では消さない。成果物だけかを名前からは決められないため) |
| `~/.claude/skills/slack-bbs` (切れた link) | `./setup.sh` が消す。消すまで、そのマシンの `make test` は `tests/claude/test_dangling_symlinks.sh` で赤くなる |

- `setup.sh` を変えたので、各マシンのシェルが再実行を促す (`_zshrc` の見張り)。上の 2 つ目と 3 つ目は、その再実行で知らされる・片付く。
  適用の道具と、適用漏れを知らせる仕組みに載せたので、human issue にはしていない
- 知らせの script は、実装を 8 通りに壊してテストが落ちることを確かめた (commit 6 の message)
- 作業した Mac では、統合の後に 2 つ目と 3 つ目を片付けた (2027-01-02)。切れた link は、`setup.sh` が使う判定 (`scripts/lib/dotfiles_links.sh`) の答えが dangling なのを見て消した。
  `src/slack-bbs/` は中身が成果物の 4 ファイルだけなのを見て、ユーザーの承認を取って消した。その後、本体の `git status` は clean で、知らせの script は何も出さない

## 確かめていないもの (残り)

- Terminal.app で直接起こしたときの表示・キー・スクロールの体感 → 1273 (human)
- 出力への書き込みが失敗したときの各 TUI の終わり方 (v2.4.2 で `Run()` が error を返すようになった経路)。glogx は、画面を出した後の失敗でも
  「対話ブラウズを開始できません」と出して静的出力へ進む形になる。起こしていない
- glogx の `e` (nvim を開く) と mac-lan-manager の ssh で、exec の前後の画面 (`clearView`)
- `tools/tfperf` を v2.4.2 で回すこと (上の「treefiler の計測ログ」はソースを読んだだけ)
- restartable の `internal/ui` の pty のテストは、各 +0.5 秒のまま (harness に DA1 の返事を足していない。テストは通る)
- Go が 1.26 未満のマシンでの初回のビルド (toolchain の取得)
- v2.5.0 (承認の外。測っていない)
- GitHub の依存グラフは、`src/archive/slack-bbs/go.mod` も読む (統合の後の CI の一覧に「Graph Update: go_modules in /src/archive/slack-bbs, …」の run がある)。
  凍結した写しの依存は上げないので、そこに脆弱性の警告が出うる。警告の設定が有効かどうかと、出た実例は確かめていない

## 反証レビューの結果 (2027-01-02)

- 1 体目 (数字・手数・仕組みの説明を、計測の記録と ultraviolet のソースに突き合わせる。opus・読み取りだけ): 指摘 21 件
  (結論が変わるもの 0・数字や一般化の誤り 7・言い回しが記録より強いもの 14)。21 件とも記録とソースで確かめ、本文に反映した (却下 0)
  - 主な訂正: popup の差を「1.0〜2 倍に収まる」と書いていた (1 手ごとには treefiler で 3 倍、量の小さい手では 21 倍まである)。
    「画面が大きく切り替わる手は新の方が少ない」と書いていた (手によって分かれる)。v2.5.0 が出た時刻を作業の後と書いていた (前だった)。
    glogx の絞らない本文の `k` と半ページ送り (旧の方が多いか同じ) を表に載せていなかった。書き換えの限界の理由を、今の呼び出し元では起きない形で書いていた。
    slack-bbs の一覧へ戻る手の画面の違いを時刻の数字だけと書いていた (旧に背景色の抜けが残る)
  - 反証できなかったもの: 上げる範囲、slack-bbs の本文の 0.41〜0.78KB → 69.3〜70.0KB、待機中の表、仕組みの骨子 (印を付ける所・飛ばす条件・印を読む 2 か所)、
    upstream の経緯、幅の表 (VS16 の行の括り方を除く)
  - 記録が残っていなかった比較 (新と書き換えたビルドの画面・schedkeys・restartable) は、撮った画面から比較をやり直し、本文の数と合うことを確かめた
- 2 体目 (統合の後の本文 = 1263・1273・1274 と 706・713・1069 の追記を、実物・会話の記録・既存の決定に突き合わせる。1273 の手順を頭から辿ることと、
  公開の repo に書けない記述・書かれていない変更を探すことも頼んだ。opus・読み取りだけ): 指摘 18 件 (統合の判断を覆すもの 0・push の前に直すもの 5・小さい訂正 13)。
  ファイルごとには 1263 が 7 件・1273 が 6 件・1274 が 5 件で、706・713・1069 の追記は指摘なし。18 件とも実物で確かめ、本文に反映した (却下 0)
  - 主な訂正 (1273): 手順 2 は、書いた順に打つと一覧の `Esc` で glogx が終わり、次の `C-d` がシェルに届く形だった。DA1 の待ちは起こしてすぐの `q` でしか確かめられないのに、
    ほかのキーの後の `q` で見る手順だった。「約 54KB でもっさり」と書いていた (返事があるのは、約 199KB の報告と約 4〜6KB の「スムーズになった」だけ)。
    手順 0 は、glogx の `L` では `src/mac-lan-manager/` のバイナリが作り直されないことと、schedkeys が `.autobuild.log` を作らないことを書いていなかった
  - 主な訂正 (1274): 原因を「依存の名前で探さなかった」と書いていた。量が増えるという警告は 713 で読んでいた。レビューは「警告を計測と承認の文に入れなかった」と指摘したが、
    記録では、警告を測ったつもりの合計 (713 の「日本語の行の描画」の項) を承認の文に書いていた。測り方が警告の当たる場面を外していた、という形に直した。
    提案の置き場が、余裕の無い常時読み込みの rule だった (上限まで 179 字。checklist へ替えた)
  - 主な訂正 (この issue): 性能の予算の「最大 +0.29%」は、記録から計算し直すと +0.24% だった (+0.29% は新の 1 回目と旧の 2 回目を比べた値)。比の 2 項目・CI の Bench の結果・
    残した共有の API・依存グラフが archive の go.mod を読むこと・聞いたときの推奨と返事の読みを足した
  - 指摘を確かめる中で見つけたもの (指摘の外): 713 の追記の「1.55 倍は、スクロールの手をほとんど含まない」は誤りだった。承認前の計測は popup の中だけで、行送りと半ページ送りを 4 種含んでいた
    (1.4〜1.9 倍)。713 と 1274 を直した。`docs/glogx-bubbletea-v2.md` のチェックリストの 8 も、差が出ない測り方を「window の中だけ」と書いていたので、記録に合わせて直した (下の「統合した中身」の後の 1 本)
  - 反証できなかったもの: go.mod 7 本のバージョンと go 行、framebench の数字、`make test` と `make test-self` の rc と本数、知らせの script を 8 通りに壊した確認、
    `Run()` の戻り値・`Kill()` の待ち・待機で刻みを止めること、CI の 20 本の内訳、承認のときに「1.55 倍」と伝えたこと、時間の差の範囲 (−4.4%〜+5.5%・最大 8.3%)、
    ユーザーの返事の引用、1273 の手順 0 の awk と prefix のキー、公開の repo に書けない記述が無いこと、1274 の経緯の順
  - レビューが確かめられなかったもの: Terminal.app の体感と DA1 の返事 (1273 で人が確かめる)、open の retro 4 本の全文との照合 (語の検索だけ。1266 の J との重なりは 1274 に書いた)

## 関連ファイル

- `src/{tuikit,glogx,treefiler,mac-lan-manager,schedkeys,restartable,ratelimit}/go.mod`・`src/archive/slack-bbs/` (凍結した写し)・`src/archive/README.md`
- `docs/glogx-bubbletea-v2.md`・`src/tuikit/framebench/framebench.go`・`src/tuikit/termsync/termsync.go` (`ProgramOptions`)・
  `src/archive/slack-bbs/view/view.go` (`paneAs` の全幅の理由)
- `setup.sh`・`scripts/warn_archived_module_leftovers.sh`・`tests/scripts/test_warn_archived_module_leftovers.sh`
- 713 (前の調査)・1069 (slack-bbs の本文のスクロールの量)・706 (slack-bbs の設計)・747 (lipgloss の固定)・1273 (Terminal.app での確認)・1274 (振り返り)

## 進捗

- [x] 8 module の go.mod / go.sum を上げた木を作り、module ごとの lint とテストを通した (2027-01-01)
- [x] 6 つの TUI の画面・待機中・送る量を旧と比べた (2027-01-01〜02)
- [x] 全角の行のスクロールの量の原因を、ソースと書き換えたビルドで確かめた (2027-01-02)
- [x] 本文の数字と仕組みの説明を反証レビューに通し、21 件を直した (2027-01-02)
- [x] 統合するかの判断 (ユーザー。2027-01-02: slack-bbs を archive へ移して、上げる)
- [x] slack-bbs を `src/archive/` へ移し、7 module を v2.4.2 に上げた。framebench・文書・コメントを v2.4.2 に合わせ、setup.sh に知らせを足した (2027-01-02。commit は「統合した中身」)
- [x] 統合の後の CI を見た (2027-01-02)。統合した先端の commit の run は 20 本。18 本は 1 回目で success。Tests は後から入った別の push に取り消され、
  この 6 本を含む後の commit の Tests が success。dupscan gate は GitHub の runner が付かずに job が始まらず、`ci-log -r` で起動し直した 2 回目で success
- [x] 反証レビューの 2 体目 (1263・1273・1274 と、706・713・1069 の追記) を通し、18 件を直した (2027-01-02。5h 枠のリセットの後。上の「反証レビューの結果」)
- [x] commit の後の見直しを、統合した 6 本に対して回した (2027-01-02。5h 枠のリセットの後)
  - 用語と追従: 足した行 616 行の語 (成果物・元の dir・凍結・管理外・バージョン) に揺れなし。`slack-bbs` の名指しは、移したことを述べる 3 行だけが残る。旧いバージョンの名指し 14 行は、
    経緯の節と日付つきの計測の記録。go.mod を数え上げる所はどれも archive を対象に入れない。直したのは、上の「統合の後の見直しで足した 1 本」の言い回し 1 か所
    (その 1 本の見直しで、同じ文の popup の書き方をもう 1 回直した。上の同じ節)
  - 判定の置き場所と写し: 寄せる候補なし。`src/archive` を読む script は 2 つ (`scripts/go_packages_index.sh`・`scripts/warn_archived_module_leftovers.sh`) で、判定は別。
    framebench の描き方の分かれ方は、bubbletea の非公開の手順の意図した写し (dupscan gate は新しい重複なし)
  - rule の候補: なし。この変更の決定は、テストが止めるか、その領域の入口の文書 (`src/archive/README.md`・`docs/glogx-bubbletea-v2.md` のチェックリスト) に書いてある。
    作業の進め方の一般化は 1274 の提案に回した
- [x] Terminal.app での確認は、1273 (human。期限 2027-01-09) に切り出した (確認そのものは済んでいない)。この issue は done へ移す。期待と違ったら、1273 の「期待と違ったら」のとおり open に戻す
