# 1241 (test): 検査が git の外に残したファイルを、名指しで知らせる

起票日: 2026-12-29

## 概要

検査 (テスト・構文の確認・lint・計測) が、手元のキャッシュ・記録・設定の置き場へ書いても、今はどこにも出ない。
`git status` は repo の外を見ず、`make test` の前後で比べる指紋 (`scripts/tree_fingerprint.sh`) も作業ツリーだけを見る。
検査を走らせた前後で、git の外に増えた・変わったファイルを数え、path を出して知らせる。

## 起きたこと

- `tests/nvim` の 21 本のうち 19 本が、手元の nvim の undo と Lua のキャッシュに書き続けていた。元のファイルの無いキャッシュが 26,467 個になっていて、別の作業の中で見つかった
  ([1237](1237-retro-nvim-input-gone-sources-2026-12-28.md) の 2)
- 19 本を直し、分かれているかを見るテスト (`tests/nvim/test_sandbox.sh`) を置いた後も、`make test-syntax` (`scripts/check_syntax.zsh`) が書いていた。
  直す対象を検査の一覧から数えたので、一覧の外の入口が漏れた。同じスクリプトは、前にも手元の `~/.cache/tt-restore-trigger.log` に書いていた ([011](011-research-tmux-config-audit-2026-07-10.md) の 5)
- `$TMPDIR` に、`tmp.*` が 2,935 件と、Go のテストの dir が約 1,450 件溜まっていた。その翌日に増えた `tmp.*` 229 件を中身で分けると、198 件が `bin/ja-textlint`、26 件がテストだった
  ([1129](1129-bug-tmpdir-leaks-from-ja-textlint-and-tests.md))
- `/private/tmp/tmux-<uid>/` に、テストが残した tmux の socket が溜まっていた ([189](189-bug-schedkeys-state-dir-shared-across-servers.md)・[304](304-human-approve-reaping-6-orphan-tmux-test-servers.md))

## 対応方針

- 検査の一覧からではなく、増えたファイルから数える
- 見る置き場は、`~/.cache`・`~/.config`・`~/.local`・`~/Library` の 5 つの dir (Caches・Application Support・Preferences・LaunchAgents・Logs)・ホームの直下・`$TMPDIR` の直下・`/private/tmp`
- 前後で、path・大きさ・更新時刻の一覧を比べる。個数だけでは、上書きが出ない
- まず CI の Tests (`.github/workflows/tests.yml` の 4 つの組) で、`Run dotfiles test suite` の前後に入れる。出方を見てから、別の workflow で走る検査 (Go の検査・lint・計測) にも同じ段を足す
- CI の runner でも macOS の常駐がファイルを書く。検査を挟まない前後を 1 回数え、`~/Library` のどこを見るかを決める (結果は「進捗」)
- 手元でも、`~/Library` を除けば数えられる見込み。検査を回していない 10 分の間に変わったファイルは、`~/Library` が (Go のキャッシュを除いて) 256 個、`~/.cache`・`~/.config`・`~/.local` が合わせて 9 個だった。
  9 個は全部、Claude Code の hook と道具の記録。全部を数える時間は、`~/Library` (約 102 万個) が 25 秒、残りの 3 つ (約 12 万個) が 2 秒 (どれも 2026-12-29 に 1 回ずつ)
- 書いてよいものは、理由つきの一覧で除く。テストの失敗の記録 (`~/.cache/dotfiles-test-fails/`)・Go のビルドとモジュールのキャッシュ・lint のキャッシュが入る
- 最初は知らせるだけにして、出たものを直すか一覧に足す。0 件になってから、赤にするかを決める (決めた範囲は「赤にする範囲」)

検出しない形:

- どのテストが書いたか (テストは並べて走るので、出せるのは path だけ)
- CI で飛ばすテスト (本物の環境が要るもの) と、手元にだけある設定やプラグインがあるときにだけ書くもの

## 受け入れ条件

- [x] `~/.cache` へ 1 つファイルを書くテストをわざと足すと、その path が CI の出力に出る (確かめたら外す)。既に在るファイルへの上書きも出る
- [x] 置き場ごとに、数えたファイルの数を出す。在る置き場を読めないか、ホームの直下が空なら失敗にする (「見ていない」と「増えていない」を分ける。
  0 個の置き場を全部失敗にするのは、runner の `/private/tmp` が本当に 0 個だったのでやめた)
- [x] 除く一覧の行ごとに理由がある (無い行は道具が誤りとして止める)
- [x] 1 回目に出たものを全部、直すか一覧に足す (名前の出なかったものは、2 回目の出力で。持ち主の分からない一時 dir が 1 個だけ残る)
- [x] Go のテスト・lint・計測の workflow にも入れるか、入れない理由をここに書く (下の「入れた workflow」)

## 進捗

### 1 回目: Tests の 4 つの組 (2026-12-29、run 52447420158)

| 置き場 | 検査を走らせない 60 秒 | 検査の間 |
|---|---|---|
| `~/.cache` | 0 個 | self・heavy は 0 個。rest・rest2 は約 12,260 個 (`bin/ja-textlint` が初回に入れる npm の package) と、下の 1 つ |
| `~/.config`・`~/.local` | 0 個 | 0 個 |
| ホームの直下 | 0 個 | rest で 1 個 |
| `/private/tmp` | 0 個 | rest で 2 個・rest2 で 1 個 |
| `$TMPDIR` の直下 | 2〜10 個 | 27〜34 個 |
| `~/Library` | 97〜424 個 | 2,163〜6,683 個 (大半は Go のビルドのキャッシュ) |

- わざと書くテストの 2 つは、どちらも出た: `増えた: ~/.cache/outside-files-probe-new (4 B)`・`変わった: ~/.cache/outside-files-probe-existing (大きさは同じ 2 B)`
- `~/Library` の 301,357 個のうち 271,975 個は Android の SDK、16,877 個は Containers。数えるのに 1 回 9〜27 秒かかっていた。見る 5 つの dir は約 5,000 個
- 検査が書いていたものは 3 つで、どれも直した
  - `~/.cache/tt-restore-trigger.log` (本番の tmux の観測ログ): テストが `-L` の隔離サーバを kill すると、終わりかけのサーバの hook が本番のログに 1 行ずつ書いていた。手元の本物のログにも入っていた
  - `$TMPDIR/tmp.XXXXXXXXXX` 2 個 (0 B): 並列の runner が、テストごとの出力の受け皿を共用の一時領域に作っていた。テストを起こした sh が KILL されると残る
  - `~/Library/Caches/com.apple.python/` 43 個 (584 KB): `tests/bin/test_ci_log_rerun.sh` が PATH を絞って `/usr/bin/python3` を起こすと、標準ライブラリの pyc を書く。
    2 回目で足した許す一覧の `~/Library/*/com.apple.*` が隠していて、反証レビューで見つかった
- ホームの直下の 1 個・`/private/tmp` の 3 個・`$TMPDIR` の大半は、名前が出なかった。名指しする行の上限 (200) を `~/Library` が使い切っていた。上限を置き場ごとに直した

### 入れた workflow

- Tests (4 つの組)・Go の lint と test (`_go-project.yml`。31 本の workflow が通る)・Lint・Bench (4 つの job)・pro-con の e2e (`src_pro-con.yml`。CI ではここでだけ走る)
- 入れない: `src_glogx.yml` の `no-real-commands` は、同じ Go のテストを `_go-project.yml` でも走らせている / `doctor.yml` も同じ。ほかに走らせるのは CLI 2 つのビルドと、HOME と TMPDIR を差し替えた `diskdoctor` と、その出力を読む `python3` だけ / `unused.yml`・`dupscan-gate.yml`・`karabiner.yml` は、
  ソースと設定を読むだけの検査 / `issues.yml` は md とリンクを読むだけで、runner が ubuntu (見る置き場が macOS のもの)

### 2 回目の差分の反証レビュー (opus 1 体を 2 周、2026-12-29)

1 周目 (P1 0・P2 1・P3 9) と、その直しだけを見た 2 周目 (P1 0・P2 1・P3 7)。

1 周目で直したもの:

- (P2) 許す一覧の `~/Library/*/com.apple.*` が広すぎ、テストの書いた 43 個 (上の 3 つ目) も `~/Library/LaunchAgents/com.apple.*` も隠していた。
  行を Caches・Application Support・Preferences の 3 つに分け、検査が書きうる名前は `!` の行に挙げた。この repo の scripts が `defaults` で書く設定と、
  どの置き場の知らない名前も隠れないことを、自己テストが本物の一覧で見る
- `TMUX` が別のサーバを指すシェルから回すと赤になるテストが 2 本できていた (`tests/zshrc/tmux-session/` の test_debounced_save.sh・test_resurrect_save_lock.sh)。`TMUX` を外した
- Ctrl-C のとき、並列の runner が受け皿を先に消し、落ちたテストの出力が出なかった。受け皿も一覧も、先に開いた番号で読み書きする形にした
  (一覧は、runner が消した後に追記すると共用の一時領域に作り直される形も、これで無くなった)
- 空の置き場ができた・消えたのが出ない / `!` とパスの間が空いた行が、誤りにならずに無視される / 実装を壊しても緑のままの形が 7 つある (場面を足し、CI の前と後の step の並びも固定した) /
  Bench の `after` が落ちると、測れた統計が保存されない (`after` を保存の後ろへ移した) / 手で打つ `tmux_snapshot_health.sh` が、対象外のときに何も言わない / 古い記述 (1098・1150・Makefile)

2 周目で直したもの (7 つがテスト・コメント・この文書で、道具の判定は 1 つ):

- (P2) CI の配線を見る自己テストが、LANG の無いシェルで赤になる (`ruby -e` の中の「→」を読めない)。区切りを ASCII にした。
  `/usr/bin/python3` を使う環境で赤になる場面 (差し替えた HOME に pyc を書く) も直した
- 置き場が同じ名前のファイルや symlink に替わっても「変わったものは無い」と出る。上の置き場の中身として出すようにした
- 壊しても緑のままの形: 許す一覧を `$TMPDIR`・`/private/tmp` で広げる / テストに runner の番号を渡す・skip したテストの出力を出さない / 間の検査の step に `if` か `continue-on-error` を足す /
  `defaults` の domain を `-app` やタブ区切りで書く。どれも場面を足した
- 並列の runner のコメントに、例外 (`TEST_RAN_OUT`) が無い / 上の `doctor.yml` の説明に `python3` が無い

2 周目は、runner の新旧を 11 種類のテストと 400 本で比べ、差を見つけていない。3 周目は回していない。
道具の判定の直しは条件 1 つで、レビューの再現 2 つを場面にして、直す前の赤と直した後の緑を見た。

直さないもの:

- 準備の step で落ちた job でも `after` が走り、「前の一覧を読めない」の赤が 1 つ増える: job は先に赤になっている。`before` の成否で `after` を飛ばす形にすると、`before` を消したときに `after` も走らず、緑になる
- `_go-project.yml` を呼ぶ 31 本の workflow の `paths:` に、道具と一覧を足す: 道具を直すたびに macOS の job が 60 余り走る。道具の自己テストは Tests で走り、Go の組は次に Go を変えた push で新しい道具を使う
- `com.apple.*` の行を、検査を走らせない 60 秒で変わった名前 (24 個) まで狭める: 検査の間 (約 13 分) には、常駐の書く名前がほかに 40 余り変わっていて、毎回並ぶ。狭める代わりに、検査が書きうる名前を `!` で出す

### 2 回目: Go・Lint・Bench を足した後 (2026-12-29。29 job 分のログ)

29 job は、`f98927cdd`・`4c77fbe74`・`3bf16447f` の push のうち、前と後の一覧がログに残ったもの。runner が付かずに始まらなかった job は入っていない。

| 置き場 | 変化のあった job | 一覧を引いた後に残ったもの |
|---|---|---|
| `~/.config`・`~/.local`・`~/Library/LaunchAgents` | 0 | なし |
| `~/.cache` | 2 (`bin/ja-textlint` の npm の package) | なし |
| ホームの直下 | 1 | `~/.tmux_history` |
| `/private/tmp` | 2 | `tmux-<uid>/default` と、dir の `tmux-<uid>/` |
| 一時領域の直下 | 29 | `tmp.XXXXXXXXXX/` 2 個・`dotfiles-go-test/`・常駐の dir 1 つ |
| `~/Library` の残り | 29 | golangci-lint のキャッシュ 2 つ・わざと落とすテストのクラッシュの記録・常駐のファイル 4 つ |

検査が書いていたもので、直したもの:

- `~/.tmux_history`: tmux のテスト 3 本が、本物の HOME のまま `_tmux.conf` を読んだサーバを止めていた。サーバは抜けるときに履歴を書き直すので、手元の本人の履歴も、テストのたびに空になっていた
- `/private/tmp/tmux-<uid>/default`: `tests/tmux/test_float_new_pane.sh` が、隔離する前に `tmux list-commands` を打っていた。このコマンドは、サーバが居なければ起こす。CI では、本番と同じ場所のサーバができていた
- `tmp.XXXXXXXXXX/` の 1 個: `tests/nvim/bench_nvim.sh` は、関数の中の失敗で終わると一時 dir を残す (zsh は、そのとき EXIT の trap を呼ばない)。`tests/nvim/test_sandbox.sh` が代わりの nvim で起こすので、テストのたびに残っていた

残り 1 個の `tmp.XXXXXXXXXX/` は、持ち主が分からない。rest の組の 212 本を、CI と同じ環境変数を渡して手元で回した。作られた一時 dir 2,984 個のうち、残ったものは 0 個だった。
道具が、中を見ない深さの dir に中の名前を添えるようにしたので、次に出たら分かる。

書いてよいものとして一覧に足したもの: golangci-lint と goimports のキャッシュ・クラッシュの記録・`dotfiles-go-test/`・`/private/tmp/tmux-<uid>/` の dir (中の socket は名指しする)・常駐の書く 5 つ。

### 赤にする範囲 (2026-12-29)

検査しか書かない置き場 (ホームの直下・`~/.cache`・`~/.config`・`~/.local`・`~/Library/LaunchAgents`・`/private/tmp`) に残ったものがあれば、CI を赤にする。
`~/Library` の残りと一時領域は、ログに出すだけにする。

- 知らせるだけにすると、誰もログを読まない。`~/.tmux_history` は、一番古いテスト (2026-09-04) から約 4 か月、気づかれないまま空にされていた
- 前の 6 か所は、検査を走らせない 60 秒でも (内訳を数えなかった LaunchAgents を除く)、29 job の検査の間でも、検査のほかに書くものが無かった
- 後の 2 つは macOS の常駐が毎回書く。赤にすると、検査のせいでない赤が出る

### 3 回目の反証レビュー (opus 1 体。push の前)

赤にする判定が「検査のせいでない赤」を出さないかを主に攻めさせた。P1 が 1 件、P3 が 7 件。

採って直したもの:

- **P1**: `src/pro-con/dispatcher` の `TestLockSurvivesExec` が、緑でも `/private/tmp/pcfb*/` を 2 個残していた。自分のバイナリを子として起こし、子が `syscall.Exec` と `os.Exit` で抜けるので、
  `TestMain` の片付けが走らない。CI の 29 job に pro-con が無かったので、2 回目の出力には出ていなかった。このまま push していれば、pro-con の test が毎回赤くなっていた
- 後始末の `tt_tmux_stop_server` に時間の上限が無く、固まったサーバがあると job の時間切れまで止まる。上限を付けた
- `/private/tmp` には root の常駐も書く (手元に `powerlog/` があった)。打った人と持ち主の違うものは数えない
- setup-go の無い job で、module の要る道具を初めてビルドすると `~/go` ができる。書いてよいものに足した
- 古くなったコメント 2 件 (`tests/lib/utf8_locale.sh`・`tests/tmux/lib/isolate_env.sh` の一覧と、`test_ctrl_v_paste.sh` の説明)

直さなかったもの:

- nvim の plugin の取り直し (`Lazy! restore`) が失敗すると、間のテストが `~/.local/share/nvim/lazy` へ入れ直して赤になりうる、という指摘 (読んだだけ)。
  テストが本物の置き場へ書いているので、赤になって path が出るのは、この道具の狙いどおり。出たら、取り直しの step の方で止める
- 一覧の `/private/tmp/tmux-*` は、直下のファイルや空の dir も許す、という指摘。そこへ書くものは repo に無い。中の socket は名指しする

P1 を受けて、CI のログに無かった 8 つの module (pro-con・treefiler・glogx・tuikit・ratelimit・restartable・codexreview・mac-lan-manager) を、空の HOME と `-count=1` で全部回した。
どれも緑で、`~/Library` の外と `/private/tmp` に残ったものは 0 個。残りの module は、CI のログにあるか、レビュワーが同じ見方で回して 0 個だった。
pro-con の `e2e_*.sh` と、CI のログに無い module の lint は回していない。

直した差分に 4 周目は回していない。足した判定は「持ち主が違えば数えない」の 1 つで、残りは直接確かめた (止めたサーバ・残る dir の数)。直しを元へ戻す 4 通りで、テストが赤になる。

### push の後 (2026-12-29)

`bench-tmux` が赤くなった。3 回目のレビューの直しで `tt_tmux_stop_server` に上限を付けたとき、Go でビルドする `runtimeout` を使った。`bench-tmux` の job には Go が無い。
`tests/tmux/bench_tmux.sh` は上限を付けない (0) 形にして、`runtimeout` を起こさないようにした。Go を job に入れる形は、conf の hook が呼ぶ道具のビルドが計測に混ざりうるので採らなかった。
Go もビルド済みの `runtimeout` も無い写しの木で、直す前は rc=1 (計測 0 件)、直した後は rc=0 (15 件)。
