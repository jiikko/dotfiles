# docs/ — 設計文書・仕様・調査記録の索引

- [Forgeの共通手順](forge.md) — Dot、Claude Code、ほかのAIアシスタントからの入口と確認手順。
- [エージェント共通指示の導入](agent-instructions.md) — 共通・固有の分け方、リンクの設定と移行手順。

**コードの What はソースが出典**。ここに置くのは実装から読み取れない判断 (なぜそうしたか / なぜそうしなかったか) と、
検証しないと壊れる前提、そして時点の調査結果。

読む順は「触る対象」で決める。下の表から 1 本選べば足りるように書いてあるので、全部開かない。

## ツールの使い方 (`tools/`)

dotfiles が入れる道具の使い方。root の README からはここへ案内している。

| 文書 | 内容 |
|---|---|
| [`tools/tmux.md`](tools/tmux.md) | tmux のキー (prefix `C-t`)・ペインの見え方・ウィンドウ名の自動反映・Claude Code の作業状態表示。設定の正本は `_tmux.conf` |
| [`tools/src-env.md`](tools/src-env.md) | `~/src` の下で `.src-env` の `KEY=パス` を export するシェルの仕組み (allow の要らない direnv。`zshlib/_src_env.zsh`) |
| [`tools/video-functions.md`](tools/video-functions.md) | 動画のシェル関数 `repair` / `av1ify` (`av1c`) / `concat` (`zshlib/`) と `bin/repair-mp4-editlist`・`bin/repair-mp4-aac` |
| [`tools/serial-run.md`](tools/serial-run.md) | serial-run を他のプロジェクトに組み込むガイド (hook で自動で並ぶもの・Makefile の入口を包む・Makefile の無い repo・確かめ方・注意) |
| [`../src/serialrun/README.md`](../src/serialrun/README.md) | `serial-run`: 重いコマンド (make test / go test / xcodebuild / mutate-verify) を 1 本ずつ流す (既定は repo ごと、`SERIAL_RUN_SCOPE=machine` でマシン全体)。Claude Code の hook が自動で差し込み、このセッションの検証が走っている作業ツリーへの Write / Edit を止める。rc=125 は道具の失敗 (待ちの上限など。テストの失敗ではない)。止め方は Claude Code の環境に `SERIAL_RUN_HOOK_DISABLE=1` |
| `bin/session-timeline --help` | `session-timeline`: Claude Code の session の時間がどこに使われたか (道具ごと・背景の結果の待ち・モデルの生成・人の番・Stop hook・compaction) と、serial-run の列の待ち (どの run が前で走っていたか) を transcript と `history.log` から出す (読み取りだけ)。session が遅いと感じたとき・スループットの改善の前後を比べるときに打つ。transcript を手で python で読まない |
| [`tools/macos.md`](tools/macos.md) | Karabiner-Elements の設定の扱い / `kernel-alloc-watch` / Finder Quick Actions |
| `bin/check-cdpath-capture --help` | `check-cdpath-capture`: どの repo でも、`$(cd …)` でパスを取る前に `unset CDPATH` していない shell script と、Makefile の `$$(cd …)`・`$(shell cd …)` を落とす (git の知っているファイルを全部見る。他人のコードは `--exclude`)。my-products の各 repo の `make lint` が呼ぶ。dotfiles 自身は `make test-cdpath-capture` (lint の発見規約で対象を探して同じ判定に渡す) |
| [`../keyboards/kinesis-360/README.md`](../keyboards/kinesis-360/README.md) | Kinesis Advantage360 の設定ファイルの写しと、v-Drive (ドライブモード) の開き方・設定の入れ方 |

## 触る前に読むもの (制約が書かれている)

これらは「知らずに触ると壊す」類。該当領域を変更する前に読む。

| 文書 | 何が書かれているか | 読む trigger |
|---|---|---|
| [`claude-mods.md`](claude-mods.md) | Claude Code の mods (関数 hook の plugin) の置き場所・読み込み (`CLAUDE_CODE_PLUGIN_DIRS`)・読まれる経路の実測・**このマシンで mod に届かないイベント**・テストと CI の扱い | `_claude/mods/` に mod を足す / settings の hook を mod へ移す |
| [`claude-mods-guide.md`](claude-mods-guide.md) | mods の全体像 (どのファイルが何をするか)・各 mod の仕組み (desktop-statusline のデータの流れ、`/statusline-refresh` とは何か)・変更と試し方の手順・反映のタイミング・つまずき | mod を初めて触る / 直す / 足す / desktop に出ない |
| [`../devtool/README.md`](../devtool/README.md) | 別の repo へ切り出す前提の開発の道具の置き場 (道具ごとの使い方と repo からの呼び出し例は `devtool/docs/`)。**devtool/ の外を参照しない**約束、dotfiles の道具を `bin/devtool-run` が環境変数で渡す仕組み、各 repo の wrapper からの起こし方、テストを `tests/devtool/` に置く理由 | `devtool/` に道具を足す・直す / app の `bin/mutate` を触る |
| [`glogx-bubbletea-v2.md`](glogx-bubbletea-v2.md) | glogx が bubbletea v2 で動く前提、v2 の新機能を採らなかった判断、次に上げるとき測り直すもの。**v1 のまま repo の外へ出たモジュール (parallel-each) を上げない理由**と、charm 依存のバージョンを module 間で揃える検査も | glogx の TUI を触る / bubbletea を上げる |
| [`nvim-ruby-lsp.md`](nvim-ruby-lsp.md) | nvim の Ruby LSP。定義ジャンプが索引をどう引くか、索引がいつ作られどこに在るか (ディスクには無い)、参照検索だけ 11 秒かかる理由、2026-09-08 の高速化で何を書き何を書かなかったか | Ruby のサーバ選択・`<C-k>`・ステータスラインの進捗を触る / 「遅い」と言われた |
| [`theme-colors.md`](theme-colors.md) | 色は「意味 (role) → 定数」で管理する。**使用箇所ではなく定数を触る**。色の意味マップ | tmux か nvim の色を変えたい |
| [`tmux-plugins.md`](tmux-plugins.md) | セッション永続化 (resurrect + continuum)。イベント駆動の debounce 保存と、全保存経路を直列化する単一 lock | tmux の保存・復元経路を触る |
| [`tmux-production-kill-guard.md`](tmux-production-kill-guard.md) | 本番 tmux サーバの誤殺を防ぐ二層ガード (`bin/tmux` shim + deny hook)。なぜ文字列 hook では止まらなかったか、保護対象の判定、kill-server/kill-session の別扱い、エスケープ、残存リスク | `bin/tmux` / `deny-bare-tmux-kill.sh` を触る / 本番 tmux が消えた |

## 仕様 (契約。実装より仕様が先)

glogx の画面のうち、**複数 repo をこの規約に寄せる** / **書き込みを行う**ために契約が要るもの。

| 文書 | 対象 | 性格 |
|---|---|---|
| [`issues-viewer-spec.md`](issues-viewer-spec.md) | glogx の issues viewer (`i` キー) が `issues/` をどう解釈するか | repo を寄せるための契約。読み方だけでなく、なぜその読み方かを実測つきで |
| [`glogx-ui-guide.md`](glogx-ui-guide.md) | tuikit を使う TUI (glogx の全画面など) に共通する操作感とキー語彙 (vim 層 / emacs 別名層 / 動作層、開閉・破壊的操作・案内の規律、`J`/`K` 項目送り、入力欄の編集キー、tuikit の部品の地図と通知の語彙) | 新しいキーを足す / 画面を足す / tuikit の部品を足す前に読む。個別キーの一覧は `src/glogx/README.md` |
| [`treefiler-spec.md`](treefiler-spec.md) | treefiler: glogx の `F` と単体の `bin/treefiler` で開くファイラー (issue 662 で実装済み)。treebeard を写す | §0 が glogx での決定 (変える所・組み込み先・未決)、§1〜9 が treebeard のソースから抜いた配色・線・レイアウト・ばねの定数・キー・設定、§10 が treebeard の README とソースの食い違い |
| [`status-viewer-spec.md`](status-viewer-spec.md) | glogx の status viewer (`s` キー) の stage / unstage | **write する画面**なので「何を絶対にしないか」が本体 |
| [`macos-health-check.md`](macos-health-check.md) | Mac の健康診断の項目 (`bin/mac-healthcheck` と skill `mac-healthcheck` が実装済み。glogx のヘルス画面は開くキーが未定で**未実装**) | 画面の前段の情報源。項目・取得コマンド・判定と、コマンドごとの stdout / stderr / rc の実測 (macOS 27.0)。壊れていないかに加えて、推奨の設定 (CIS 由来のログイン・共有、Homebrew・Brewfile・CLT などの開発環境) になっているかも。点数を付ける方針 (健康と設定で分ける・判定不能は数えない) と `D` の doctor との境界も |

## 時点の調査記録 (実測。コードが動けば古くなる)

| 文書 | 何を測ったか |
|---|---|
| [`../nvim/ruby-refs-index/README.md`](../nvim/ruby-refs-index/README.md) | ruby-lsp の参照検索がなぜ遅いか (索引に呼び出し側が無い) と、呼び出し側索引の実測 (構築 1 秒 / 37 MB / クエリ数 µs)。ripgrep との精度差も。issue 334 |
| [`shell-append-write-unit-2027-01-02.md`](shell-append-write-unit-2027-01-02.md) | 複数の process が bash の `printf … >>` で同じファイルへ追記するとき、行がどの大きさまで壊れないか (改行を入れて 1024 バイトまで。書き出しは行ごと)。行を長くしたときに測り直す性質と、既にある書き手の一覧も。issue 1267 |

## 仕組みの説明 (作ったものの設計)

| 文書 | 何の仕組みか |
|---|---|
| [`tmux-as-platform.md`](tmux-as-platform.md) | tmux を「小さなツールの土台」として使う。popup / menu / prompt / formats / hooks を UI と自動化の primitive として捉える見方。**この repo の tmux 系スクリプトの設計思想**と、キー・実装ファイルの対応表（本番サーバの kill 防護 shim `bin/tmux` を含む） |
| [`tmux-window-fade.md`](tmux-window-fade.md) | window list の放置フェード (最近作業した window ほど派手に光る) |
| [`tmux-toast.md`](tmux-toast.md) | `bin/tmux-toast`。フォーカスを奪わない通知 (display-popup との違い) |
| [`dupscan-overview.md`](dupscan-overview.md) | dupscan（Swift と Go に実装済み。epic 890）: Claude Code の実装中に重複したメソッドを作らせない・既存のメソッドを見つけやすくする道具 (構文木で重複を組にする・書く前に引く索引・`make test` で新しい重複を落とす `gate`)。構成・成果物・言語の足し方・既存の道具との関係の 1 枚の要約。現行仕様は src/dupscan/README.md、設計の経緯は issue 891 |
| [`dupscan-detection.md`](dupscan-detection.md) | dupscan が類似メソッドを検出する現行の方法・既定値・解析失敗の制約: 段ごとの正規化 (L1〜L3) とハッシュ、例、検出しないもの、誤検知と除外の設定、いつ使うか (書く前・セルフレビュー・`make test`) |
| [`claude-fork-popup.md`](claude-fork-popup.md) | Claude の会話を `--fork-session` で枝分かれさせ、`C-t b` の popup で覗く。**現在は休眠中**（bind はコメントアウト。使わないと決めた理由と復活手順つき） |
| [`nvim-plugin-load-tracker.md`](nvim-plugin-load-tracker.md) | 使っていないプラグインを勘でなく数値で棚卸しする仕組み |

## 調査・棚卸し (時点の記録。鮮度に注意)

**書かれた時点のスナップショット**なので、日付を見て古ければ測り直す。コードが動けば嘘になる類。

| 文書 | 時点 | 内容 |
|---|---|---|
| [`nvim-plugins.md`](nvim-plugins.md) | 2026-08 | プラグイン単位の棚卸し。カテゴリごとのデファクト候補と乗り換え可否 |
| [`nvim-trends-2026-08.md`](nvim-trends-2026-08.md) | 2026-08 | Neovim 生態系の流れ (0.12 / vim.pack / treesitter main / ACP) と、この設定の立ち位置 |
| [`pro-con-vs-parallel-sessions-2026-09-26.md`](pro-con-vs-parallel-sessions-2026-09-26.md) | 2026-09-26 | (pro-con は 2026-12-29 に repo から消した) pro-con 経由で作業させるか、Claude を何本も立ち上げてチャットで指示するかのトレードオフ (2 日の dogfooding の実測つき) |
| [`pro-con-vs-chat-cli-2026-09-27.md`](pro-con-vs-chat-cli-2026-09-27.md) | 2026-09-27 | (pro-con は 2026-12-29 に repo から消した) pro-con は便利か。普通の Claude Code CLI のチャットと比べた Claude の観点 (チャット側の調査と pro-con のカード 10 枚を並べた 1 日の実例つき) |
| [`feedback-nvim-tmux-2026-07-29.md`](feedback-nvim-tmux-2026-07-29.md) | 2026-07-29 | nvim 約 2,000 行 + tmux 約 2,600 行の全読レビュー (実測つき) |

## アイデア (未着手)

まだ着手していない案。実装する前に、それぞれの「確かめること」を実測する。

| 文書 | 何の案か |
|---|---|
| [`ideas/anomaly-notification.md`](ideas/anomaly-notification.md) | 暴走しているプロセスや「いつもと違う」状態を、楽に知らせる仕組み。プロセスごとの「いつもの値」との比較と、「使っていないのに熱い」の判定。既製品 (Netdata など) の調べ |

## ここに置かないもの

| 種類 | 置き場 |
|---|---|
| 全プロジェクト共通の作業規範 (毎セッション読まれる) | [`_claude/rules/`](../_claude/rules/) — 本文は規範だけ。根拠は `_claude/rules-rationale/` |
| dotfiles 固有の作業規範 | [`.claude/rules/`](../.claude/rules/) — dotfiles で作業するときに読まれる。踏む場所をファイルの glob で言えるもの (zsh の hook / trap・Bench の確認・skill の評価・変換コマンドのアップスケールの禁止・共有の記録への shell の追記) は frontmatter の `paths:` で、その glob のファイルを Read・Write・Edit したときだけ読ませる (発火の条件と測り方は [CLAUDE.md](../CLAUDE.md) の `_claude/` 節)。他プロジェクトでも成り立つ規範なら `_claude/rules/` へ (全プロジェクトで毎セッション全文が読まれるので、足すほど全セッションの文脈を食う) |
| ディレクトリ固有の規約 | そのディレクトリの `CLAUDE.md` (`scripts/` / `tests/` / `_claude/` / `src/<name>/` の各 module など) |
| Go で書いた各ツールの使い方 | `src/<name>/README.md` と `<tool> --help` (tmux・シェル関数・macOS 連携は上の `tools/`) |
| 作業の記録・残課題・振り返り | [`issues/`](../issues/) (共通規約は [`_claude/issue-rules.md`](../_claude/issue-rules.md)、dotfiles 固有は `issues/README.md`) |
| 検証レポートの中間生成物 | `./tmp` (gitignore。**結論は issue かコードへ移す**。掃除は `make clean-tmp`) |

## 書くときの規律

- **What を書かない**。ソースが出典。ここには「なぜ」と「検証しないと壊れる前提」を書く
- **調査は日付を入れる**。ファイル名か本文冒頭に時点を書き、古くなったら測り直す前提にする
- **新しく足したらこの索引に 1 行足す** ([`new-tool-requires-entrypoint-docs.md`](../_claude/rules/new-tool-requires-entrypoint-docs.md))。
  索引に載っていない文書は、存在を知っている人にしか届かない
