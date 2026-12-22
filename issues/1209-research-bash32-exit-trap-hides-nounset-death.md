# 1209 (research): bash 3.2 で、途中で落ちたスクリプトが rc=0 で終わる形を調べ、lint で止めるかを決める

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-22〜）

起票日: 2026-12-22

## 概要

`/bin/bash` (3.2.57) と `/bin/sh` は、`set -e` と EXIT trap があるスクリプトが展開のエラー (未設定の変数・`${変数:?文}` など) で落ちると、rc=0 で終わる。
未設定の変数で落ちるのは `set -u` もあるときなので、実際に多いのは `set -eu` と EXIT trap の組み合わせ。
呼び出し元には成功に見える。`bin/ci-log -w` は、この形で「CI は緑」と読める終わり方をしていた (issue 1208 で直した)。

## 実測 (2026-12-22、`set -euo pipefail` と `trap 'rm -f …' EXIT` の下)

| 落ち方 | bash 3.2 | bash 5 |
|---|---|---|
| 未設定の変数の展開 | **0** | 1 |
| `${変数:?文}` の失敗 | **0** | 1 |
| 空の配列の `"${a[@]}"` | **0** | 落ちない (最後まで進む) |
| コマンドの失敗・`pipefail`・`x=$(false)` | 1 | 1 |
| 見つからないコマンド | 127 | 127 |
| 0 での除算 (`$((1/0))`) | 落ちずに次の行へ進み **0** (`/bin/sh` として起こすと 1) | 0 |
| `exit 3` | 3 | 3 |
| コマンド置換の中での未設定の変数 (`x=$(echo $zz)`) | 1 | 1 |

- `set -e` か EXIT trap のどちらかが無ければ、未設定の変数で落ちたときの rc は 1。`${変数:?文}` は `set -u` が無くても 0 になる
- `/bin/sh` も 3.2 と同じ結果になる。shebang が sh のスクリプトは、PATH の bash に関係なくこの形になる
- trap の中の `$?` も 0 なので、`rc=$?; …; exit $rc` と書いても防げない。最後まで来たかを目印の変数で持てば防げる
  (前例は `bin/skill-eval` の `on_exit` と `bin/ci-log` の `finish_wait`)

## 対象

`set -…e…u` を 1 行で書き、`trap … EXIT` を持つもの。shebang が bash のものは道具 14 本とテスト 102 本、sh のものは道具 1 本とテスト 5 本 (字面で数えた。`set -e` と `set -u` を別の行に書いたものは数えていない)。

道具:
- `bin/ci-log`
- `bin/concat_movies`
- `bin/ja-textlint`
- `bin/kernel-alloc-watch` (shebang が `/bin/bash`)
- `bin/repair_avi_vorbis_audio.sh`
- `bin/skill-eval` (shebang が `/bin/bash`)
- `devtool/bin/comment-provenance`
- `devtool/bin/mutate`
- `scripts/go_packages_index.sh`
- `scripts/golangci_lint.sh`
- `scripts/issue_claim.sh`
- `scripts/issue_done.sh`
- `src/ja-writing/bench/pybench.sh`
- `src/ja-writing/deadcode_check.sh`
- `_claude/hooks/normalize-settings.sh` (shebang が sh。`on_exit` は `rc=$?` をそのまま返すので、対策になっていない)

このうち `bin/ci-log` と `bin/skill-eval` は対策済み。ほかの道具とテストが、落ちたときに実際に rc=0 になるかは 1 本ずつは見ていない。
shebang が `env bash` のものは、PATH に Homebrew の bash があれば 5 系で動くので、この形にならない。

## 決めたこと

- **lint で止める** (ユーザー決定 2026-12-22)。`scripts/check_exit_trap_finished.sh` を `make test-lint` で回す
- 対象は shebang が `/bin/bash`・`/bin/sh`・`env sh` のもの。いつも 3.2 の動きになるため
- `env bash` のものは対象にしない。手元も CI も PATH の先頭に Homebrew の bash 5 があり、この形にならない。`/bin/bash <script>` と名指しで起こす呼び出し元が
  できたら見直す (検出しない形として lint の冒頭に書いた)
- 対策済みと見なすのは、`finished=1` の代入と `$finished` を読む式があるもの。書き方は lint の冒頭

## 受け入れ条件

- [x] 3.2 で動くスクリプトを直す: `_claude/hooks/normalize-settings.sh`・`bin/kernel-alloc-watch`・テスト 5 本・`scripts/with_fresh_worktree.sh`
- [x] lint と、その契約のテスト (`tests/selftest/test_check_exit_trap_finished.sh`。本物の `/bin/bash` で rc=0 になることも見る)
- [x] 直した道具 3 本に、途中で落とすと失敗になるテスト
- [x] 敵対的レビュー
- [x] テスト 5 本の後始末を `tests/lib/cleanup_on_exit.sh` の 1 つにまとめる (ユーザー指示 2026-12-22)

`tests/devtool/test_mutate_verify_list.sh` は `set -e` を付けておらず、この形にならないので、例外の印だけを付けた。

## レビューの結果 (2026-12-22、opus の敵対的レビュー 2 周)

1 周目で直したもの:
- `scripts/with_fresh_worktree.sh` の見落とし。EXIT trap を source 先の `wts_init` が張るので、lint が対象に数えていなかった。`make test-fresh` の入口で、
  途中で落ちるとテストを 1 本も回さずに成功していた。`wts_cleanup` が目印を見るようにし、lint は `wts_init` も EXIT trap と数える
- trap の書き方 (小文字・引用符付きの signal 名・`trap : EXIT`)、同じ行の 2 つ目の `set -e`、行末コメントの中の目印の見落とし
- `set -- a -e` を `set -e` と読む誤検出
- 対象が 0 件でも緑になる形と、本番の発見の経路を selftest が通していなかったこと

2 周目 (直した差分だけ) で直したもの:
- 1 周目の直しで入れた退行 2 件。`trap … 0 1 2 15` のように数字の signal やリダイレクトが続く trap の素通りと、trap の次の行の `exit 0` を EXIT trap と読む誤検出
- lib の目印の名前を `WTS_FINISHED` に変えた。`finished` という環境変数を持つ環境で、目印を使わない `mutate-verify` の rc が変わりうるため
- 行頭でない `wts_init` の見落とし、selftest 2 本が人の git の設定と継承した `GIT_DIR` に左右されること

直さないもの:
- 文字列の中の ` # ` を行末コメントと読む: 対策済みのものが赤になるだけで、素通りではない
- root で回すと「読めないファイル」のテストが赤になるはず (未確認): 手元も CI も root では回さない
- 引用符の連結・行継続をまたぐ trap・`shopt -so errexit`: repo に 1 件も無く、字句では決まらない。検出しない形に書いた
- lint 自身を `/bin/bash` で起こすと構文エラーになる: rc=2 で赤になり、素通りではない (`check_var_before_multibyte.sh` も同じ)
- 存在しない locale で「走査に失敗」になる: 赤になるだけで、素通りではない
- 算術のエラー: 目印では防げない (下の行)。今回直した中に当てはまるものは無い

## 関連ファイル

`scripts/check_exit_trap_finished.sh`・`bin/ci-log`・`bin/skill-eval`・`scripts/check_var_before_multibyte.sh` (3.2 で変数名を読み違えて落ちる形を止める、別の lint)

## 進捗

- 2026-12-22: 起票した。スクリプトは変えていない (issue 1208 で直した `bin/ci-log` を除く)
- 2026-12-22: lint を足し、3.2 で動く 8 本を直した。敵対的レビュー 2 周の指摘を反映した
- 2026-12-22: master へ載せた (先端は「refactor(tests): /bin/sh のテスト 5 本の後始末を tests/lib/cleanup_on_exit.sh にまとめる」)。`make test`・`make test-self` は rc=0、最後に足した変異 2 本も想定どおり赤
