# glogx の Bubble Tea v2 対応状況 — 上げる前 / 機能を足す前に読む

`src/glogx` は **`charm.land/bubbletea/v2` v2.0.8** で動いている (2026-07-25 に v1.3.10 から移行、`ec14a77`)。
このドキュメントは「移行で何が変わったか」「v2 の新機能のうち何を採らなかったか (なぜ)」「次に上げるとき何を測り直すか」を残す。
コードの What はソースが出典。ここに書くのは実装から読み取れない判断と、検証しないと壊れる前提。

## module path の罠

canonical path は **`charm.land/bubbletea/v2`**。`github.com/charmbracelet/bubbletea/v2` にもタグは存在するが、
その go.mod 自身が `module charm.land/bubbletea/v2` を宣言しているので、github パスで require すると path mismatch で落ちる。
lipgloss / bubbles の v2 も同様 (`charm.land/lipgloss/v2` / `charm.land/bubbles/v2`) — ただし glogx はどちらも使っていない
(lipgloss は v1 時代に indirect で入っていただけ。UI は自前描画)。

## v1 → v2 で変えた 4 点

| v1 | v2 | 置き場所 |
|---|---|---|
| `View() string` | `View() tea.View` (画面内容 + 端末モードを毎フレーム宣言) | `browse_view.go` の `View` / 中身は `viewLines()` に分離 |
| `tea.NewProgram(m, tea.WithAltScreen())` | `v.AltScreen = true` (命令的オプション廃止) | `browse_view.go` の `View` / `tui.go` の `RunBrowse` |
| `case tea.KeyMsg` | `case tea.KeyPressMsg` | `tui.go` の `Update` |
| `msg.Type == tea.KeyRunes && len(msg.Runes) > 1` | `[]rune(msg.Text)` | `browse_keys.go` の `onKeyPress` (まとめ配送の分解) |

テスト側は `m.View()` → `m.View().Content` の機械置換のみ。キー文字列 (`esc` / `enter` / `ctrl+c` / `G` 等) は v2 でも同一
なので `handleKey` の語彙は無変更 (v2 で space が `" "` → `"space"` に変わるが glogx は space を bind していない)。

まとめ配送の分解は**残してある**。v2 のデコーダは grapheme クラスタ単位で 1 イベントを返すので原理上まとまらないが、
v1 では pty スモークで実測した回帰 (`TestBrowseBatchedRunesKeyMsg`) であり、削って得られるのは 10 行だけなので保険を優先した。

## 幅モデル — v2 でエンジンの計測ライブラリが変わった

`termwidth` パッケージ (glogx からは `internal/term/width.go` の別名経由) の不変条件は「glogx の幅計算とエンジンの幅計算が一致すること」。**その相手は bubbletea の実装詳細で、勝手に一致し続けない**。

🚨 当初この節に「v2 のエンジンは `clipperhouse/displaywidth` で測る」と書いたが**誤り**（セルフレビューで訂正）。`displaywidth` は `x/ansi` v0.11 以降が内部で使うライブラリで、独立した実装ではない。実際に変わったのは**ライブラリではなく幅モデル (`ansi.Method`)**:

| | エンジンの幅モデル | glogx (`term.DispWidth`) |
|---|---|---|
| v1 (`standardRenderer`) | `ansi.StringWidth` = **GraphemeWidth** | GraphemeWidth（一致） |
| v2 (cursed renderer / `ultraviolet`) | `ansi.Method`、**既定は WcWidth**。端末が Unicode Core (mode 2027) 対応を報告したときだけ GraphemeWidth へ昇格（`tea.go` の `ModeReportMsg` → `setWidthMethod`） | GraphemeWidth（**食い違う**） |

食い違うのは「1 クラスタ = 複数 rune」の字だけ。実測 (Grapheme / Wc): `⚠+VS16` 2/1（`term.DropEmojiVS16` で bare 化するので出てこない）・**国旗 🇯🇵 2/1**・**keycap 1️⃣ 2/1**・ZWJ 絵文字と肌色は 2/2 で一致。

実害を測った結果は「v2 のほうが揃っている」: 国旗を含む行の右枠位置は v1 が 98 セル相当・v2 が 97 セル相当で、**ASCII 行 (97) と一致するのは v2** だった（100 桁 pane・tmux 3.7b で実測）。したがって v2 化で悪化はしていないが、この安定は「エンジンが WcWidth である」ことに乗っている。

以下は GraphemeWidth モデルでの各ライブラリ比較 (詳細な表と適用箇所は `termsafe.DropEmojiVS16` の doc コメントが出典):

| | x/ansi | uniseg | displaywidth | runewidth |
|---|---|---|---|---|
| bare ⚠ (U+26A0) | 1 | 1 | 1 | 1 |
| ⚠+VS16 | 2 | 2 | 2 | **1** |
| 国旗 🇯🇵 | 2 | 2 | 2 | 2 |
| ● (ambiguous) | 1 | 1 | 1 | **1/2 (locale 依存)** |

(2026-07-25 の依存更新 — ultraviolet の新スナップショット / runewidth v0.0.27 — 後にも再計測して
左 3 列の一致を確認済み。runewidth だけが外れ値、というのは移行前から変わっていない)

**bubbletea を上げたらこの一致を測り直すこと。** 食い違いが出たらそれが桁ズレ (Terminal.app + tmux で 2026-07-24 に報告された揺れ) の再発経路。
端末層まで含めて測るなら、実端末で `go run ./tools/width-probe` を tmux の内と外の両方で走らせる (TTY が要るのでエージェント環境からは測れない)。

## v2 化で実際に得たもの / 得なかったもの

得たもの:

- **ペーストがキー操作として実行されなくなった**。v1 は bracketed paste を `KeyRunes` のまとめ配送で渡すため、
  分解ループが貼り付け文字を 1 文字ずつコマンド実行していた (`b` が混ざれば push 確認が開く)。v2 は `PasteMsg` に分離され、
  glogx は未処理 = 無視。**この経路を塞ぐコードは無いので、`PasteMsg` に case を足すとまた実行され始める**
- 上流の保守線 (v1 は fix が薄くなる側) と、下記「未採用機能」の選択肢

得なかったもの (期待しないこと):

- **性能**: `BenchmarkViewSteady` は v1 36–44µs / v2 39–45µs で誤差内 (`tea.NewView` 由来の +2 allocs)。
  glogx の描画コストは自前の行組み立て側で、エンジン差し替えでは動かない
- **コード量**: `tui.go` は微増 (保険を残したため)
- **ちらつき低減 (mode 2026 / synchronized output)**: v2 は端末を選んで有効化する (`shouldQuerySynchronizedOutput`。
  `TERM_PROGRAM` が `Apple*` は除外)。この環境は `TERM_PROGRAM=tmux` なので照会が走り、tmux 3.7c は `?2026;2$y` (対応・今は無効) を
  返すので、アプリ → tmux の出力は 1 フレームずつまとまる (隔離した tmux で実測 2026-10-12。外側が同期出力を持たないときは下の項のとおり今は使わない)。🚨 ただし外側の端末が Terminal.app
  (同期出力に非対応。tmux の `client_termfeatures` に `sync` が無い) なので、tmux → 外側の端末はまとまらない。全画面を毎フレーム
  書き換える動き (treefiler の `G` `g`) で線や色が一瞬残ることがある。Terminal.app を使い続ける前提で、アプリの側の緩和 (遠くへ飛ぶときの
  即着地) も試したが体感は変わらず、直さないことにした (ユーザー判断 2026-10-12)。同期出力に対応した端末へ移るなら `terminal-features` に `sync` を足す
  - 2026-10-25 にユーザー依頼で再び緩和した (子孫を開いた兄弟の間の移動が乱れる)。外側が同期出力を持たないとき (`tuikit/termcaps.SyncedOutput`):
    ①bubbletea に同期出力を使わせない (`tea.WithFilter` で 2026 の答えを捨てる。tmux の中で使うと、tmux は外側へほぼ全画面ずつ書き直し、
    兄弟の移動 1 回で外側へ書く量が 74〜86KB → 15〜16KB に減った) ②treefiler の木が縦に 1 歩 (1 行と行間) より大きく動く回は流さずに寄せ切る (filer の `bigShift`。湧いたばかりの子は数えないので、
    下に兄弟の無いフォルダを開くときの湧き出しは流れる。大きなフォルダではその間の書き直しが残る。行間 (Row spacing) を 1 以上にすると、
    j / k の 1 歩は流すが 1 歩で何行もずれるので、その分の書き直しが残る (行間 >0 の量は未実測)。
    合わせて 3.8〜6.1KB)。どちらも隔離した tmux 3.7c と Terminal.app 相当のクライアント (TERM=xterm-256color・sync なし) で、外側へ書いた量を測った。
    10-12 の即着地との違いは ① と、② の「遠く」ではなく「1 歩より大きい」の条件 (選択線が y=0 に固定なので、兄弟の移動では木の全部が数行ずれる)。
    2026-10-26 にユーザーが Terminal.app で確かめ、乱れが消えたことを了承した。引き換えに、木が大きく動く場面のアニメ (迫力) は無くなった (ユーザーも同じ評価)。① は glogx 全体に掛かる (F 以外の画面の書き込み量・見た目は未測定)。
    判定は起動時の 1 回だけなので、別の端末から attach し直したら起動し直すまで前の判定のまま。SSH 越しで tmux を使わないときは
    TERM_PROGRAM が届かず、同期出力ありと読む (緩和が掛からない)

## 採用していない v2 機能と理由

| 機能 | 判断 | 理由 |
|---|---|---|
| `FocusMsg` / `BlurMsg` で非フォーカス中の tick / usage リフレッシュ停止 | **見送り (2026-07-25 ユーザー判断)** | 実装は小さく (`spinnerActive` と `usageRefreshTick` の再アーム条件に足すだけ)、tmux は `focus-events off` (issue 568。pane の行き来の遅れを避けるため) なので、やるなら on へ戻す判断が先。CPU 節約になるが今は要らないと判断。必要になったら「popup は modal なので Blur は macOS ウィンドウ非アクティブ時に来る」想定の実機確認から |
| `SetClipboard` (OSC52) で pbcopy 置換 | 採らない | tmux popup では copy-mode に入れず OSC52 が最も不安定な経路。pbcopy 直書きが唯一の取り出し口 (`options.go` / `external_commands.go` の `copyToClipboard` にも理由あり) |
| `RequestCapability` / `ModeReportMsg` / `RequestCursorPosition` で幅の自己診断 | 前借りしない | 測る場所は TUI ではなく単発診断ツール `tools/width-probe` 側。桁ズレが再発したときに入れる |
| `RequestBackgroundColor` でライト/ダーク出し分け | 採らない | tmux 越しに問い合わせが通るか不確実で、ライト背景で使う要望がない。色は `docs/theme-colors.md` の意図で固定 |
| `KeyboardEnhancements` (shift+enter 等) | 採らない | 割当を増やす要望がない。有効化すると離鍵イベントも流れるので、`KeyPressMsg` で受けている今の形が前提になる |
| `ProgressBar` / `WindowTitle` / カーソル制御 | 採らない | 端末対応が前提 (Terminal.app は progress bar 未対応の見込み)。中央モーダル + スピナーの方が確実に見える |
| `tea.WithFPS` 等で自前 tick 置換 | 不可 | 80ms / 33ms の tick は再描画ではなく状態遷移 (`advanceScroll` / `advancePullAnim` / `toast.advance`) を進めている |
| bubbles/v2 コンポーネント (viewport / list / help) | 採らない | パネル・diff・overlay は要望起点の独自挙動 (行を差し込まず重ねる等) が固定されており、置換は複雑性の移動にしかならない |

## Go ツールチェーンは 1.26 へ上げない（一度上げて戻した）

`src/glogx/go.mod` の `go` ディレクティブは **1.25.0**。`src/` のほかの module も、1.26.0 の `src/dupscan` を除いて 1.25 のまま。

2026-07-25 に glogx だけ 1.26.0 へ上げたが、6 日後に戻した（`0bc7eb0b`）。**戻した理由は
toolchain の自動取得への依存**: 手元 go が 1.25.4 の環境では `GOTOOLCHAIN=auto` が 1.26.0
（約 90MB）を取りに行くため初回ビルドがネットワークに依存し、実際に別マシンで取得が失敗して
失敗記録の backoff と噛み合いビルドが止まった。1.25.0 なら手元の go でそのままビルドされる。
1.26 固有の機能は元々使っていない（上げた commit も依存更新の chore で、機能上の必要ではなかった）。

CI の Go は go.mod ではなく `.github/go-version` (2026-10-09 から `1.26.x`。stdlib の脆弱性の修正バージョンを CI で使うため) が決める。
go.mod の `go` 行は手元で必要な最小のバージョンで、上げると上の toolchain の自動取得に戻る。

**再評価の trigger**: 1.26 固有の機能が実際に要るようになったとき。候補として挙がっていたのは
goroutine リーク検出器（`GOEXPERIMENT=goroutineleakprofile` + pprof の `goroutineleak`。fetch
goroutine と `context` の cancel 取りこぼしを機械的に検証できる）。上げるなら「手元 go が
1.26 未満の環境で初回ビルドがネットワークに依存する」を許容できるかを先に決める。

## 次に bubbletea を上げるときのチェックリスト

1. `go get charm.land/bubbletea/v2@<version> && go mod tidy`
2. **幅モデルを読み直す**: エンジンが使う `ansi.Method` の既定と昇格条件 (`grep -n "setWidthMethod" $(go env GOMODCACHE)/charm.land/bubbletea/v2@*/tea.go`) が変わっていないか。
   加えて上表のライブラリ間一致を測り直す（国旗・keycap を含む行を実 TUI で 1 度描かせて右枠位置を ASCII 行と比べるのが最短の実害チェック）
3. `make -C src/glogx lint` / `make -C src/glogx test` (CI の 2 job と同一コマンド)
4. tmux 上で実 TUI を起動し、最外周フレーム・usage オーバーレイ・`j/k/G/Enter/Esc/q`・Alt Screen 復帰を目視
5. `PasteMsg` の扱いが変わっていないか (貼り付けがキー実行に戻っていないか)
6. `src/glogx/third_party/colorprofile` の写しを見直す。`go.mod` の `replace` は、依存が求めるバージョンに関係なくこの写しを使わせる。
   新しい bubbletea / lipgloss が求める colorprofile が写しより新しければ写し直し、要らなくなっていれば消す (手順は同じ dir の README.md)
7. `src/tuikit/framebench` が再現している flush の手順 (前のコマとの比較 → Clear → Draw → Render → Flush) が、新しいバージョンの `cursed_renderer.go` の `flush` と食い違っていないかを読み、
   glogx の `BenchmarkCursorMoveViewJARendered` を上げる前後で比べる (issue 607)

## 他の Go プロジェクト

v1 に残っていた `src/parallel-each` は **2026-09-08 にこの repo から出た**
(good-chrome-extensions の `src/parallel-each/` へ移動)。そちらは
`github.com/charmbracelet/bubbletea v1.3.10` + `lipgloss v1.1.0` のままで、
移行コストが高い理由も変わらない: `tea.KeyMsg` / `tea.KeyRunes` の参照が桁違いに多く、
`key.Type`/`Runes` → `Code`/`Text`/`Mod` の書き換えに加えて
**space が `" "` → `"space"` になる変化はコンパイルエラーにならない** (気づかないうちに壊れる)。

なお charm 依存を持つモジュールが**それぞれ独立にバージョンを持つ**ため、揃え忘れは構造的に起きる
(tuikit を使う module の x/ansi と bubbletea のバージョンは `tests/scripts/test_tuikit_consumers_aligned.sh` が一致を見る。issue 603)。🚨 **「同じ依存のバージョンがずれている」ではない — モジュールパスから違う**。
実測 (2026-09-03。schedkeys は 2026-10-01 に v2.0.8 / v0.11.7 へ揃えた):

| モジュール | bubbletea | x/ansi | lipgloss |
|---|---|---|---|
| glogx | `charm.land/bubbletea/v2` v2.0.8 | v0.11.7 | 無し (ultraviolet へ移行) |
| schedkeys | `charm.land/bubbletea/v2` v2.0.8 (2026-09-03 は v2.0.9) | v0.11.7 (同 v0.11.8) | 無し (同上) |

v2 は `charm.land/bubbletea/v2`、v1 は `github.com/charmbracelet/bubbletea` で**別モジュール**なので、
`go get -u` で片方を上げてももう片方は動かない (この repo に残る 2 本はどちらも v2 で
`ultraviolet` へ移行済み、`lipgloss` 依存は無い)。同じ v2 どうしの glogx と schedkeys も
バージョンがずれていた (2.0.8 / 2.0.9。2026-10-01 に揃え、上の検査で止める)。
