# src/glogx/

使い方・ファイル境界・設計判断の正本は README.md (「開発」「設計メモ」)。ここは「触る前に読まないと壊す」前提だけ。

## ファイルの地図

画面とデータの取得は `internal/` のパッケージに割ってあり、`package main` に残すのは起動・配線・browseModel の状態機械だけ (issue 742 で始め issue 817 で仕上げた。下の「構造の判断」)。責務のまとまりごとに:

- `main.go` / `options.go` — エントリポイント・CLI フラグ (`Options`)
- `tui.go` — Bubble Tea の状態機械本体 (`browseModel`) の型・起動 (`newBrowseModel` / `Init`)・メッセージの振り分け (`update`。3 文以上の処理は受け手のファイルの `on<Msg>` へ)。git log の対話ブラウズ
- `browse_*.go` — browseModel のメソッドを責務ごとに分けたもの (issue 971。状態は tui.go の型 1 つのまま): `browse_keys.go` (キーの入口と振り分け) / `browse_screens.go` (全画面へのキーと非同期の結果) / `browse_ci.go` (CI の取得・ポーリングと job パネル。同じ状態を同じ順に触るので 1 ファイル) / `browse_overlays.go` (diff / PR / PR status と URL) / `browse_log.go` (git log の読み直しと push / pull とその演出) / `browse_lifecycle.go` (終了・再起動・更新の知らせ) / `browse_anim.go` (tick と知らせ) / `browse_usage.go` (利用枠) / `browse_view.go` (描画)。時刻の forbidigo (`app.TimeNow` を通す) は tui.go と browse_*.go の両方に掛かる (`.golangci.local.yml` の path-except)
- `internal/term/` — 描画の土台 (画面のパッケージと main の両方が使う)。`render.go` は ANSI 色と `Paint` / 切り詰め・折り返しの純関数、`width.go` は幅計算 (`term.DispWidth`。tuikit termwidth の別名)、`box.go` は枠のレイアウト純関数、`terminal.go` は termsafe の入口、`scroll_glide.go` は glide のキー語彙、`hint_items.go` は最下行の案内の詰め (`term.FitHintItems`)。🚨 main の宣言を import できない (main は下位から import できない) ので、ここへ main の型を持ち込まない
- `render.go` — コミット行の整形 (git log の行。`internal/gitdata` の型を使う)
- `gitlog_watch.go` — git log の外部変更の監視 (取得は `internal/gitdata`)
- `internal/gitdata/` (`gitlog.go`, `github.go`, `cache.go`) — git log の取得 (制御文字レコードでコミット境界を識別)、CI 状態の GraphQL 取得とローカルキャッシュ。取得の条件は CLI の Options ではなく `LogQuery` で受け取る。テストの fake の `CommandRunner` は `internal/gitdata/gitdatatest` (main のテストと gitdata の中のテストの両方が使う。gitdata を import しない)。一括取得は `PlanCIChunks` で丸めてから割る (issue 817 の G-1)
- `external_commands.go` — git/tmux/claude を叩くラッパー群 (テストの差し替え点)
- `internal/extcmd/` — 画面と main が共有する外部コマンドの口 (エディタ・ブラウザ・クリップボード) と結果の Msg (`extcmd.RunEditorCmd` などテストの差し替え点)
- `internal/gitexec/` — git の実行の共通入口 (`gitexec.RunGitTimeout` / `RunGitReadTimeout` / `RunGitCmd`・失敗の型 `GitExitError`・status viewer の write 操作の差し替え点)。bubbletea を持たない末端の package (gitdata が使う)
- `internal/fswatch/` — fsnotify のイベント待ち + 保険のポーリングの 2 本のチェーンの札と世代 (`fswatch.Chain`。git log と issues viewer の見張りが共有。札と世代はメソッドだけが書く) と watcher の seam (`fswatch.DirWatcher` / `fswatch.NewDirWatcher`)
- `cli_health.go`, `claude_version.go`, `codex_version.go` — claude/codex CLI のログイン状態検査・新バージョン検出
- `action_modal.go` — push/pull/claude update の確認→実行→結果モーダル (それらを起こす配線そのものなので main に残す。issue 817 の G-2)
- `internal/commitview/` (`diff_overlay.go`, `pr_status_overlay.go`, `job_detail_overlay.go`) — コミットに重ねるポップアップ群 (いずれも「対象 SHA/key を持つ pager」型。issue 817 の G-2)。main のテストの口は overlay ごとの `Fixture()` (`fixture.go`)
- `internal/statusview/` (`status_view.go`, `worktree_status.go`) — status viewer (`s`)。仕様は `docs/status-viewer-spec.md`。main のテストが状態を置くのは `Fixture()` の口だけ (git status の取得の差し替えは `statusview.FixtureStubWorktree`)
- `internal/issuesview/` (`issues_view.go`, `issues_drawer.go`, `issues_state.go`, `issues_watch.go`, `issues_number_filter.go`, `issues_linkjump.go`, `issues_group_expansion.go`, `url_picker.go`) — issues viewer (`i`) の画面側 (`issues_group_expansion.go` は epic group の展開状態 3 集合の整合、`issues_linkjump.go` は本文のファイルパスのジャンプモード `Tab`、`url_picker.go` は本文 pager の `u` の URL ピッカー)。仕様は `docs/issues-viewer-spec.md`。ドメイン (探索・parse・表示整形) は独立パッケージ `issues/`。テストは画面の中だけで閉じるものを `package issuesview` に、browseModel と組み合わせる配線のテストを main に置く。両方が使う issue の fixture は `internal/issuesview/issuesviewtest` (issuesview を import しない)
- `internal/doctorview/` (`doctor_view.go`, `doctor_brew*.go`, `doctor_cache.go`, `doctor_cleanup.go`, `doctor_delete.go`, `doctor_docker.go`, `doctor_keys.go`, `doctor_resume.go`, `doctor_rowcursor.go`, `doctor_ssd.go`, `doctor_tmp.go`) — doctor 画面 (`D`)。テストは 2 か所: 画面の中を直接見るテスト (`package doctorview`)、browseModel と組み合わせるテスト (main の `doctor_*_test.go`。キーの振り分け・トースト・終了経路の配線)。両方が共有する部品 (テスト用の DoctorView・fake) は `internal/doctorview/doctortest` (本番からの import は depguard が止める)。新しい doctor のテストは、browseModel が要らない限り doctorview の中に書く (main のテストを増やすと、main を直すたびの再コンパイルが重くなる。issue 742)。判定は `doctor/disk` `doctor/svc` `doctor/docker` `doctor/ssd` と `tmpclean` の `Count` / `CountDir` (一時領域のタブ。`CountDir` は repo の `tmp/`。数えるだけ) を直接呼ぶ (削除の破壊的操作は `doctor_delete.go` ではなく `doctor/disk.Delete` が持つ)
- `internal/usageview/` (`usage_overlay.go`, `usage_cache.go`) — 右上の利用枠オーバーレイ (`U`) とそのキャッシュ
- `internal/ratelimitview/` (`ratelimit_dashboard.go`, `ratelimit_resume.go`) — 全画面 ratelimit ダッシュボード (`R`)。取得・整形は `ratelimit/usage`
- `internal/filerview/` (`filer_view.go`, `filer_resume.go`) — 全画面 treefiler (`F`)。main のテストの口は `fixture.go` (issue 817)。`filer_resume.go` は F を出したまま終えたときの場所の記憶 (C-g で開き直すと戻る)。画面の部品は `src/treefiler` の `filer` パッケージ (replace で取り込む)。仕様は `docs/treefiler-spec.md`
- `internal/lanview/` (`lan_view.go`, `lan_resume.go`) — 全画面 mac-lan-manager (`L`)。main のテストの口は `fixture.go` (issue 817)。画面の部品は `src/mac-lan-manager` の `lanmgr` パッケージ、本物へのつなぎは `live` (replace で取り込む)。要件は issue 747
- `internal/app/` — 画面のパッケージと main が共有する状態・道具。`clock.go` は時刻のシーム (`app.TimeNow`。テストが差し替える)、`screen_memory.go` は全画面 (issues / doctor / ratelimit / F / L) を閉じたときの記憶の保存・読み込み (30 分で失効。照合は各画面の `*_resume.go`)、`cleanup_latch.go` は終了前の完了待ち latch、`cache_io.go` はキャッシュの置き場 (`app.CacheBaseDir`) と atomic 書き込み (`app.WriteAtomic`)、`notice.go` は viewer の操作結果の種類 (`app.NoticeKind`) と小さな道具 (`app.FirstLine` / `app.ClampIdx` など)、`timing.go` は取得の timeout と再取得の間隔の定数 (`app.FetchTimeout` / `app.UsageRefreshInterval` など)、`text.go` は `app.CurrentDir`。bubbletea・fsnotify を import しない (gitdata が依存するため。`.golangci.local.yml` の depguard `data-layer-no-ui`)
- `internal/testenv/` — テストを持つ各パッケージ (main と internal) の TestMain が呼ぶ共通の前処理と、外部作用の差し替えの helper。TestMain の前処理はパッケージ単位でしか掛からず、テストを別のパッケージへ移すと気づかないうちに外れるので、写さずここを呼ぶ (本番からの import は depguard が止める)
- `cmd/issue-claim/` — `bin/issue-claim` の main (claim の目印とバナーを付ける。本体は `issues.MoveToSubdir` = viewer の `n` と同じ)
- `ime.go`, `ime_tis_darwin.go`, `ime_tis_stub.go` — ブラウズ中の IME 英数切替 (macOS TIS 直接呼び出し)
- `zoom.go`, `hint_surfaces.go` — 開閉演出・最下行ヒントの共有ロジック
- `autobuild.go`, `probe.go`, `fullscreen.go` — 自動再ビルド通知・計測フック・全画面ビューアの排他制御 (どれが出ているか・開く口)
- `fullscreen_id.go` — 全画面ビューアの ID と横断キーの行き先 (`CrossTarget`)。画面のパッケージは ID を知らず、`internal/crosskey` (横断キーの集合) で判定して押されたキーを返す (画面を足しても他の画面が作り直されない)。2 か所の一致は `TestCrossKeysMatchCrossTarget`
- `open_workspace.go` — `e` で nvim を repo root で起動
- `internal/linecache/` — diff / job / status が共有する行キャッシュと取得の単発化 (`linecache.Cache`。他に依存しない道具なので独立のパッケージ)
- `issues/` — 独立パッケージ。issue markdown の探索・分類・parse・本文整形 (glogx 本体に非依存)
- `third_party/colorprofile/` — 依存の写し (`go.mod` の `replace` で使う)。起動のたびに `tmux info` を待たないために 1 か所だけ変えてある。中身を直す・消す前に同じ dir の README.md を読む
- `gorules/` — ruleguard のカスタム lint 規則 (`make lint` が `go vet -tags ruleguard` で型検査)
- `tools/` — 表示のサンプルレンダラ (`border-preview.sh` / `dial-preview` / `width-probe`)。本体へ入れる前にここで見た目を固める

## 触る前に読むもの

- Bubble Tea は v2 (`charm.land/bubbletea/v2`)。バージョンを上げる / 描画・キー入力に手を入れる前に `docs/glogx-bubbletea-v2.md` を読む (幅モデルの一致がエンジンの実装詳細に依存しており、勝手に一致し続けない)
- 画面仕様がある機能は docs が先: issues viewer = `docs/issues-viewer-spec.md`、status viewer = `docs/status-viewer-spec.md`、色 = `docs/theme-colors.md`
- 表示・レイアウトの判断は本体へ入れる前にサンプルで回す (罫線色は `tools/border-preview.sh`、全画面 ratelimit ダッシュボードの盤は `go run ./tools/dial-preview -w 120 -h 36` — 後者は本体の `usage.RenderDashboard` をそのまま呼ぶので「プレビューでは良かったのに本体で違う」が起きない。`-mono` で色を外すと幅ズレだけを見られる。`~/.claude/rules/decide-layout-in-sample-renderer-first.md`)。幅ズレは推測せず `go run ./tools/width-probe` で端末に聞く (glogx / 描画エンジン / tmux / 端末のどの層かを実測で切り分ける)

## 不変条件は lint / test が正本 (ここにもコードにも再掲しない)

render.go (main と `internal/term` の両方) の純粋描画層・幅計算の単一出典・stdout / 時刻のシーム・外部プロセスの WaitDelay・switch の網羅は `.golangci.local.yml` (depguard / forbidigo) / 共通の `src/.golangci.yml` (exhaustive) / `gorules/rules.go` (gocritic の ruleguard。🚨 **glogx 直下に置くと package 名衝突で型検査されない**ので独立ディレクトリ。`make lint` が `go vet -tags ruleguard ./gorules` も回す。issue 202) / `waitdelay_discipline_test.go` / `clock_rollback_test.go` (永続キャッシュの鮮度判定に時計の巻き戻しガードを強制。issue 201) / `hint_width_test.go` (最下行の hint が幅に収まること。収まらないと**抜ける手段が案内から消える**) が強制し、理由もそこに書いてある。新しい規律を足すときも、まず lint / test で強制できないかを考える (`~/.claude/rules/comment-no-restate-enforced.md`)。

## 構造の判断 (lint では守れないもの)

- サブパッケージを切る基準は「実在する第二消費者」か「明示的な分離要望」(issues/ の前例。usage / subproc / atomicfile は第二消費者 = ratelimit ができたので独立 module へ出した)。行数や責務の見た目で割らない (README「glog との共通コード分離について」)。`internal/` への画面ごとの分割は明示的な分離要望 (issue 742 で始め、issue 817 で「main は起動・配線・browseModel の状態機械だけ」を設計として続けた。移設の罠は issue 742 と retro 815)
- main を薄く保つのは `structure_ratchet_test.go` が検査する: main の直下の非テストのファイルと browseModel のメソッドを持つファイルの一覧 (足すには理由を書く)、internal の各パッケージの公開名の golden (`testdata/api/`。更新は `GLOGX_API_UPDATE=1`)。画面を足すときは internal/ のパッケージに置き、公開名は main が画面に頼む口 (開く・閉じる・キー・描く・非同期の結果・画面からの合図) だけにする。テストを書くためだけに公開名を足さず、テストは検査する package の中に置く (issue 817)
  - golden (`testdata/api/`) が数えるのは本番の公開面で、テストから書ける範囲ではない。各画面の `Fixture()` の口は状態に書け、フィールドへのポインタを返すもの (commitview・statusview の pager) もある。テストから書ける範囲を狭めたいときは、golden の行数ではなく Fixture の口を数える
- 🚨 移したファイルを cwd 相対で読むテストは、移すと読めずに **Skip / 0 件で緑** になりうる (`internal/term/box_test.go` の theme/colors.yml は `../../` → `../../../../` に直した)。移す前に `".."` と `testdata` を grep する
- main から下位パッケージへ値・規律を共有したくなったら独立パッケージへ出す。main は下位から import できず、置くと「値を写す」運用になる (subproc がその教訓: issue 105)
- 外部由来の文字列 (git / CI ログ / issue markdown / ファイル名) は表示前に termsafe を入口で 1 回通す。出所ごとに書き分けると漏れる (issue markdown と git status のパスが実際に漏れた / doctor の live 経路が 1 度も通っていなかった = issue 228)
  - termsafe は **`src/termsafe` の独立 module** (各 module が replace で取り込む)。doctor 側の CLI (`bin/diskdoctor` / `bin/svcdoctor`) は **stdout へ直接書く**ので、TUI と違って描画層による後段の落としが無い = そちらこそ関門が要る、というのが分離の理由
  - doctor の走査結果は `disk.SanitizeForDisplay` / `svc.SanitizeForDisplay` を CLI と共有する。🚨 **`Item.Path` は書き換えず、制御文字を含むものを落とす** — 書き換えると画面のパスと実体が食い違い、削除の照合 (`planDelete` の itemKey) から外れて「見えているものと消えるものが違う」を作る
- glog (`40d4a28` で退役) の派生だが、glog との差分管理はもう無い

- **表示に使う記号は表示幅が安定するものだけ**。警告は 🚨 (U+1F6A8、常に 2 桁) を使い、⚠️ (U+26A0 + VS16) は
  使わない — 端末によって 1 桁と 2 桁で揺れ、行の右端がフレームごとに動いて見える (doctor 画面で実測 2026-09-02)。
  コメント内の 🚨 は表示に乗らないので対象外

## ビルド・テスト

- 起動は `bin/glogx` (autobuild `--async-check`: 旧バージョンで即起動し、再ビルドの判定とビルドは裏で行う。新バージョンは次回から。今すぐ欲しければ `GO_AUTOBUILD_SYNC=1 glogx`)。`.autobuild.*` は autobuild の作業ファイル (gitignore 済み)
- `make -C src/glogx test` は `-race` 付き。描画の確保回数は `frame_alloc_test.go`、bench の配管と予算は `tests/glogx/` (`bench_budgets.ci`)
- 幅・描画のテストは LANG 非依存が前提 (issue 027 で runewidth を排除)。ロケールで結果が変わったら幅の出典が二重化している疑い (issue 112 の系)
