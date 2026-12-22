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

## 調べて決めること

- [ ] shebang が sh の 6 本 (いつも 3.2 と同じ動きになるので、先に見る)
- [ ] `env bash` の道具とテストが 3.2 で動く場面が実際にあるか (Homebrew を PATH に持たない起動・`/bin/bash` を名指しする呼び出し元)
- [ ] rc を成否の判定に使われる道具から順に、対策が要るものを選ぶ
- [ ] テスト 107 本の扱い。1 件ずつ目印を足すか、runner が「最後まで来た」ことを出力で確かめるか
- [ ] 目印の無い組み合わせを lint で落とすか。落とすなら、対策済みと見分ける字面を決める

## 関連ファイル

`bin/ci-log`・`bin/skill-eval`・`scripts/check_var_before_multibyte.sh` (3.2 で変数名を読み違えて落ちる形を止める、別の lint)

## 進捗

- 2026-12-22: 起票した。スクリプトは変えていない (issue 1208 で直した `bin/ci-log` を除く)
