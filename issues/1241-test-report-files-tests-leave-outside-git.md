# 1241 (test): 検査が git の外に残したファイルを、名指しで知らせる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-29〜）

起票日: 2026-12-29

## 概要

検査 (テスト・構文の確認・lint・計測) が、手元のキャッシュ・記録・設定の置き場へ書いても、今はどこにも出ない。
`git status` は repo の外を見ず、`make test` の前後で比べる指紋 (`scripts/tree_fingerprint.sh`) も作業ツリーだけを見る。
検査を走らせた前後で、git の外に増えた・変わったファイルを数え、path を出して知らせる。

## 起きたこと

- `tests/nvim` の 21 本のうち 19 本が、手元の nvim の undo と Lua のキャッシュに書き続けていた。元のファイルの無いキャッシュが 26,467 個になっていて、別の作業の中で見つかった
  ([1237](done/1237-retro-nvim-input-gone-sources-2026-12-28.md) の 2)
- 19 本を直し、分かれているかを見るテスト (`tests/nvim/test_sandbox.sh`) を置いた後も、`make test-syntax` (`scripts/check_syntax.zsh`) が書いていた。
  直す対象を検査の一覧から数えたので、一覧の外の入口が漏れた。同じスクリプトは、前にも手元の `~/.cache/tt-restore-trigger.log` に書いていた ([011](done/011-research-tmux-config-audit-2026-07-10.md) の 5)
- `$TMPDIR` に、`tmp.*` が 2,935 件と、Go のテストの dir が約 1,450 件溜まっていた。その翌日に増えた `tmp.*` 229 件を中身で分けると、198 件が `bin/ja-textlint`、26 件がテストだった
  ([1129](done/1129-bug-tmpdir-leaks-from-ja-textlint-and-tests.md))
- `/private/tmp/tmux-<uid>/` に、テストが残した tmux の socket が溜まっていた ([189](done/189-bug-schedkeys-state-dir-shared-across-servers.md)・[304](done/304-human-approve-reaping-6-orphan-tmux-test-servers.md))

## 対応方針

- 検査の一覧からではなく、増えたファイルから数える
- 見る置き場は、`~/.cache`・`~/.config`・`~/.local`・`~/Library` の 5 つの dir (Caches・Application Support・Preferences・LaunchAgents・Logs)・ホームの直下・`$TMPDIR` の直下・`/private/tmp`
- 前後で、path・大きさ・更新時刻の一覧を比べる。個数だけでは、上書きが出ない
- まず CI の Tests (`.github/workflows/tests.yml` の 4 つの組) で、`Run dotfiles test suite` の前後に入れる。出方を見てから、別の workflow で走る検査 (Go の検査・lint・計測) にも同じ段を足す
- CI の runner でも macOS の常駐がファイルを書く。検査を挟まない前後を 1 回数え、`~/Library` のどこを見るかを決める (結果は「進捗」)
- 手元でも、`~/Library` を除けば数えられる見込み。検査を回していない 10 分の間に変わったファイルは、`~/Library` が (Go のキャッシュを除いて) 256 個、`~/.cache`・`~/.config`・`~/.local` が合わせて 9 個だった。
  9 個は全部、Claude Code の hook と道具の記録。全部を数える時間は、`~/Library` (約 102 万個) が 25 秒、残りの 3 つ (約 12 万個) が 2 秒 (どれも 2026-12-29 に 1 回ずつ)
- 書いてよいものは、理由つきの一覧で除く。テストの失敗の記録 (`~/.cache/dotfiles-test-fails/`)・Go のビルドとモジュールのキャッシュ・lint のキャッシュが入る
- 最初は知らせるだけにして、出たものを直すか一覧に足す。0 件になってから、赤にするかを決める

検出しない形:

- どのテストが書いたか (テストは並べて走るので、出せるのは path だけ)
- CI で飛ばすテスト (本物の環境が要るもの) と、手元にだけある設定やプラグインがあるときにだけ書くもの

## 受け入れ条件

- [x] `~/.cache` へ 1 つファイルを書くテストをわざと足すと、その path が CI の出力に出る (確かめたら外す)。既に在るファイルへの上書きも出る
- [x] 置き場ごとに、数えたファイルの数を出す。在る置き場を読めないか、ホームの直下が空なら失敗にする (「見ていない」と「増えていない」を分ける。
  0 個の置き場を全部失敗にするのは、runner の `/private/tmp` が本当に 0 個だったのでやめた)
- [x] 除く一覧の行ごとに理由がある (無い行は道具が誤りとして止める)
- [ ] 1 回目に出たものを全部、直すか一覧に足す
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

直したもの:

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
