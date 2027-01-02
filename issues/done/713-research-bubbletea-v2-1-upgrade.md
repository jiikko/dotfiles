# 713 (research): bubbletea v2.1.0 (と x/ansi v0.11.9・ultraviolet) へ上げる余地

起票日: 2026-10-11

> 凍結 (pending)。再開の条件: go 行を 1.26 へ上げる判断をしたとき / tmux の popup の resize で消し残しが出たとき /
> v2.1.x の修正バージョンが出て公開から 2 週間以上経ったとき (詳細は「再開の条件」)
> 2026-12-31: 再開の条件の 3 つ目は満たされた (v2.1.2 の公開は 2026-11-18)。v2.4.2 と並べて測った結果は「2026-12-31 の測り直し」。
> 上げるかはユーザーの判断待ち (1253 は完了した。判断はこの issue で続ける)
> 2027-01-02: 決着した。ユーザーの指示で、slack-bbs を `src/archive/` へ移し、残る 7 module を v2.4.2 へ上げた (1263)。go 行は 1.26.0 になった。この issue は done へ移した

## 概要

ユーザーの問い (2026-10-11): bubbletea のバージョンを上げる余地は無いか。

repo の 6 module (glogx / pro-con / treefiler / tuikit / schedkeys / restartable) は `charm.land/bubbletea/v2` v2.0.8・
`github.com/charmbracelet/x/ansi` v0.11.7・ultraviolet `v0.0.0-20260803092147-8b693049ce2a` を使う。出ているバージョンは v2.0.9・v2.0.10
(2026-09-24)・v2.1.0 (2026-10-08)、x/ansi v0.11.9、ultraviolet `v0.0.0-20261008173134-6b8d4baf91b4`。

## 結論 (2026-10-11): 今は上げない

モジュールキャッシュの v2.0.8 と v2.1.0 (と ultraviolet・x/ansi) を diff した結果 (sonnet の読み取り専用の調査を検閲。幅の値は
調査役が `go run` で実測した):

1. **go 1.26.0 を要求する**: bubbletea v2.1.0 と新しい ultraviolet の go.mod は `go 1.26.0`。6 module の go 行は `go 1.25.0` で、
   `docs/glogx-bubbletea-v2.md` の「Go ツールチェーンは 1.26 へ上げない」と衝突する (上げると 6 module の go 行が 1.26.0 になる)。
   CI は `.github/go-version` = 1.26.x なので CI だけなら動く
2. **幅モデルの食い違いが新しく出る**: x/ansi v0.11.9 で WcWidth の計算が rune ごとの幅の合計に変わった (`wcwidth.go` /
   `FirstGraphemeCluster` の `wcClusterWidth`)。エンジンの既定は WcWidth のまま (`tea.go` の `setWidthMethod` は mode 2027 で
   GraphemeWidth へ上がるだけ) なので、glogx の `dispWidth` (Grapheme) と次が食い違う (Wc / Grapheme):
   - 👨‍👩‍👧‍👦 (ZWJ): v0.11.7 は 2/2 → v0.11.9 は **8/2**
   - 👍🏽 (肌色): 2/2 → **4/2**
   - 🇯🇵 (国旗): 1/2 → 2/2 (こちらは揃う)
   - keycap・VS16・ambiguous・かな・é は変わらない
   `docs/glogx-bubbletea-v2.md` の幅モデルの表 (「ZWJ 絵文字と肌色は 2/2 で一致」) が崩れ、ZWJ・肌色を含む行の右枠がずれうる
3. **日本語の行の描画が重くなりうる (未実測)**: ultraviolet の `terminal_renderer.go` に `paintLine` / `lineHasDrift` / `repaintLine` が
   入り、wide セル (日本語・絵文字) を含む行は差分描画せず行ごと描き直す。端末が mode 2027 を報告しないと autowrap の切り替えと
   カーソルの絶対位置も足す。glogx / pro-con / treefiler は日本語の行が多い
4. 速くなる側もある (未実測): x/ansi の `StringWidth` が WcWidth のとき書記素の分割を省く、ultraviolet の `Render` が行データを
   使い回す (毎フレームの確保が減る)。resize の後の消し残し (`pendingErase`)・縮めたときの古い行の修正も入った
5. 公開 API の削除・型の変更は見当たらない。`tea.Exec` / `ReleaseTerminal` / `RestoreTerminal` の手順は変わらない
   (`tuikit/foreground` の取り戻し (issue 707) はそのまま要る)。キーボード拡張の列が `CSI = flags ; 1 u` から push / pop
   (`CSI > flags u` / `CSI < 1 u`) に変わった。tmux・Terminal.app での扱いは未確認

上げる価値 (4・5 の修正) に対して、1 (toolchain の方針)・2 (幅の表の崩れ)・3 (日本語の行の描画) の確認が要り、2・3 と
キーボード拡張は実 TTY での目視が要る (`docs/glogx-bubbletea-v2.md` のチェックリスト 4。エージェントの環境からは測れない)。

## 再開の条件 (trigger)

- go 行を 1.26 へ上げる判断をしたとき (1 の衝突が消える)
- tmux の popup の resize で消し残し・古い行が残る不具合が出たとき (5 の修正で直る見込み)
- v2.1.0 の公開から 2 週間以上経ち、v2.1.x の修正バージョンが出たとき

上げるときの手順は `docs/glogx-bubbletea-v2.md` のチェックリスト。加えて:
- ZWJ・肌色を含む行を実 TUI で描かせ、右枠の位置を ASCII 行と比べる (2)。`termwidth` の表と docs の表を測り直す
- pro-con `BenchmarkFrame*Rendered` / glogx `BenchmarkCursorMoveViewJARendered` を上げる前後で比べる (3。日本語の行)
- `src/tuikit/framebench` の冒頭の「v2.0.8 の cursedRenderer.flush を再現」を新しい flush (`pendingErase`・`viewEquals`) と読み比べる
- 6 module のバージョンの一致は `tests/scripts/test_tuikit_consumers_aligned.sh` が見る (ultraviolet を直接 require するのは tuikit だけ)

## 未確認

- v2.0.9 / v2.0.10 だけに入った修正 (v2.0.8 と v2.1.0 の差分しか見ていない)
- 実 TUI での描画のバイト数の増減、tmux 3.7b での `CSI > u`

## 関連ファイル

- `docs/glogx-bubbletea-v2.md` (幅モデル・上げるときのチェックリスト・1.26 へ上げない理由)
- `src/tuikit/framebench/framebench.go` / `tests/scripts/test_tuikit_consumers_aligned.sh`

## 進捗

- 2026-10-11: 起票。調査の結論は「今は上げない」(上の節)

## 2026-12-31 の測り直し (v2.4.2。1253 の作業の中で)

glogx だけを v2.4.2 (x/ansi v0.12.0・ultraviolet `v0.0.0-20261229025949-248a43a2084f`・`go 1.26.0`) へ上げたビルドと、今の v2.0.8 を比べた
(この Mac、隔離した tmux 3.7c。時間は同じ条件で交互に測った)。

- **待機中**: v2.0.8 は、描くものが無くても 60fps の刻みを回し続ける。v2.1.2 から止まる。CPU は 0.89% → 0.08%、起床は 240 → 47 回/秒
- **キーから最初の出力まで** (各 80 回。中央値 / p90): git log の一覧の `j` / `k` は 9.4 / 18.3ms → 1.3 / 9.5ms、issues viewer は 10.9 / 17.3ms → 1.9 / 3.0ms
- **最初の画面**: 速くならない (各 10 回の中央値で 180 → 192ms)
- **幅** (上の 2): tmux 3.7c は mode 2027 の問い合わせに「知らない」(`?2027;0$y`) と答えるので、エンジンは WcWidth のまま。x/ansi v0.12.0 の WcWidth は、
  家族の絵文字が 8、技術者の絵文字と肌色つきの絵文字が 4 になる (glogx の幅と tmux の実際の桁は、どれも 2)。
  一覧を描かせて最初の画面の右枠を見ると、**家族の絵文字を含む行は右枠が消え、keycap を含む行は右枠が 1 桁ずれた**。技術者・肌色・国旗・日本語の行は今と同じ位置だった。
  dotfiles の commit の件名 10,178 件に、ZWJ・keycap・肌色を含むものは無い
- **日本語の行の描画** (上の 3): 端末へ送る量は、キー 27 種の合計で 569KB → 885KB (1.55 倍。各 6 回の中央値の和)。出力が止まるまでの時間は 23 種で短くなり、
  長くなったのは 4 種。3 種は 2〜3ms、残る `s` (status) は `git status` の返事しだいで、同じビルドどうしでも 100ms ほど動く

上げずに待機中の刻みだけを止める案 (試していない): v2.0.8 を repo に写し、`startRenderer` に v2.1.2 以降の「描くものが無ければ止め、変わったら起こす」を入れる。Go 1.26 も幅の変化も避けられる。
ただし、テストを除いて 4,414 行の写しを持つことになり、起こす合図を 1 か所でも落とすと、次のキーを打つまで画面が変わらなくなる。勧めない。

上げるなら残っているもの: `go 1.26.0` (上の 1。tuikit を使う 8 module の go.mod が変わる)・上の 2 行の右枠・glogx のほかの 7 module の実画面での確認・Terminal.app でのキーボード拡張の列。

## 2027-01-02 の追記 (1263)

- ユーザーの指示 (2027-01-01) で、8 module を v2.4.2 へ上げた木を作って測った。結果は 1263
- 決着 (2027-01-02): ユーザーの指示で、slack-bbs を `src/archive/` へ移し、残る 7 module を v2.4.2 へ上げて統合した (1263)。go 行は 1.26.0 になった。
  この issue の問い (上げる余地があるか) は答えが出たので、1263 と一緒に done へ移す
- 訂正: 上の「keycap を含む行は右枠が 1 桁ずれた」は、桁を自前で数えた道具の誤りだった。tmux に桁を数えさせると、keycap の行の右枠は新旧とも同じ桁にある (1263 の「幅」)
- 上の「端末へ送る量は 1.55 倍」は、popup の中の glogx だけを測った合計だった (測った道具は popup で起こしていた)。popup の中では、上げる前のビルドでも 1 行送りのたびに 9〜16KB を外側へ送るので、
  27 種に入っていた diff と本文の行送り・半ページ送りの 4 種は 1.4〜1.9 倍にしかならなかった。全幅の pane では測っていなかった。
  全幅の pane で日本語の行が並ぶ画面を 1 行送ると、0.3〜2.5KB → 23〜70KB になる (1263 の「全角の行のスクロール」)
