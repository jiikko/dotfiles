# 1247 (feat): shell のスクリプトを書いた直後に、そのファイルの shellcheck の指摘を知らせる

起票日: 2026-12-30

## 概要

shell のスクリプトを Edit / Write した直後に、そのファイルだけへ shellcheck を掛けて、指摘を知らせる PostToolUse の hook を足す。
[1246](done/1246-retro-lsof-ja-and-outside-files-2026-12-29.md) の提案 P-5 から (ユーザーの承認 2026-12-30)。

## 詳細

- 今は `make test-lint` と、それを毎回含む `make test-unit`、CI でだけ出る。1246 では、1 行で直る SC2034 のために約 1 分の `make test-lint` を回し直した
- `Write|Edit` の PostToolUse の hook は 4 本ある (`gofmt-on-edit.sh`・`comment-provenance-on-edit.sh`・`why-not-names-code-on-edit.sh`・`ja-textlint-on-edit.sh`)。shellcheck を掛けるものは無い
- shellcheck は 1 ファイル 0.2〜0.3 秒 (`bin/land`・`scripts/verified_trees.sh`。2026-12-30 に手元で各 1 回)

今の検査は、置き場で掛け方が 2 通りに分かれる。

| 対象 | target | 掛け方 |
|---|---|---|
| `scripts/discover_shell_scripts.sh` が見つけたもの (`bin/` の拡張子の無いものも) から `ZSH_SYNTAX_FILES` を引いたもの | `test-shellcheck` | 全部を 1 回の `shellcheck` に渡す。重さは絞らない |
| `tests/` の下の `*.sh` | `test-lint-tests` (`scripts/lint_test_scripts.sh`) | shebang が zsh なら `zsh -n`、それ以外は `shellcheck -S warning` |

## 対応方針

- 形は `comment-provenance-on-edit.sh` に合わせる: 止めずに知らせるだけ・指摘が無ければ何も出さない・dotfiles の checkout (本体か worktree) の中だけ
- 対象の選び方と重さは、上の表と同じ出典から取り、hook に写さない。1 ファイルを渡すと「掛けるか・どの重さか」を答える口を、`scripts/` に 1 つ作って make と hook の両方が使う
  - `ZSH_SYNTAX_FILES` は `Makefile` にしか無い。口から読める形にする
  - `discover_shell_scripts.sh` は全部を探すので 1.5 秒かかる。1 ファイルの判定では、全部を探さない
- 🚨 実行するのは、hook と同じ repo の `scripts/` のものだけにする。`ZSH_SYNTAX_FILES` の一覧は、書いた先の checkout の `Makefile` から、make を使わずに文字として読む。
  本体の一覧を読むと、worktree で足したばかりの zsh のファイルに shellcheck を掛ける。書いた先を make で評価すると、編集のたびに他の checkout の中身を実行する
- 🚨 1 ファイルだけを渡すと、`source` 先が入力に無いので SC1091 が出る (`bin/land` で 3 件・`bin/ci-log` で 2 件。全部を渡す `make` では出ない)。`-x` を付け、書いた先の repo の root へ移ってから掛ける (`-x` は cwd から `source` 先を探す。`bin/` や `/` から打つと 3 件戻る)。
  この形で今の全部 (`tests/` の外 205 本・中 230 本) を 1 本ずつ通すと、0 件だった (2026-12-30 の反証レビュー)
- 知らせの文に「続きを書けば消えるものもある」と入れる。変数を足す Edit と使う Edit を分けると、間で SC2034 が出る
- 検出しない形として hook の冒頭に書く: `tests/` の下は、make は `-x` 無しで `tests/` のファイルだけを渡す。`bin/lib/` で決めた変数を使うテストの SC2154 は、make では出て、`-x` の 1 本では出ない

## 受け入れ条件

- [ ] `bin/` の拡張子の無いスクリプト・`scripts/*.sh`・`tests/**/*.sh` に未使用の変数 (SC2034) を書くと、直後に知らせが出る
- [ ] `ZSH_SYNTAX_FILES` のファイルと、shebang が zsh のテストでは、shellcheck を掛けない
- [ ] 今の全部のファイルを 1 本ずつ通して、指摘が 0 件 (`make test-lint` が緑の木で、余計な知らせを出さない)
- [ ] worktree で zsh のファイルと `ZSH_SYNTAX_FILES` の行を一緒に足したとき、そのファイルに shellcheck を掛けない
- [ ] `_claude/settings.json` に載せ、`tests/claude/` に hook のテストを足し、root の `CLAUDE.md` の「何をどこに書くか」の hook の並びに 1 行書く

## 対象にしないもの

- Go の lint。1246 で出た golangci-lint の `intrange` は、この hook では知らせない
- Bash の書き込み (`sed`・heredoc)。ほかの 4 本と同じく PostToolUse の `Write|Edit` だけを見る

## 関連ファイル

`Makefile` (`SHELLCHECK_FILES`・`ZSH_SYNTAX_FILES`・`test-shellcheck`)・`scripts/discover_shell_scripts.sh`・`scripts/lint_test_scripts.sh`・`_claude/hooks/comment-provenance-on-edit.sh`・`_claude/settings.json`
