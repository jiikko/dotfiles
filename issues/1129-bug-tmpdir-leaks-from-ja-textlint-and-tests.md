# 1129 (bug): ja-textlint とテストが $TMPDIR に一時 dir を残す

起票日: 2026-12-02

## 概要

2026-12-01 に cleanup-tmp-dir で `$TMPDIR` の 4,621 件をゴミ箱へ移した。主な内訳は `tmp.*` が 2,935 件、`Test*` (Go の `t.TempDir()`) が約 1,450 件。
移した後も `tmp.*` は増え続け、2026-12-02 の 10 時までに 229 件できた。出元を中身で分けた。

## 詳細 (出元ごとの実測。2026-12-02)

`ls -A` の中身で 2026-12-02 の `tmp.*` 229 件を分けた結果:

| 中身 | 件数 | 出元 | 扱い |
|---|---|---|---|
| `plan` `plan.err` | 198 | `bin/ja-textlint`。`mktemp -d` の後に `trap 'rm -rf "$work"' EXIT` を張るが、textlint だけを掛ける形 (`quiet`: `--version` など / `only`: `-f json`・`--fix`・`-o` など) では `exec "$bin"` でシェルを置き換えるので、EXIT の trap が走らない | この issue で直す |
| `trigger.log` だけ (dir の権限は 755) | 11 | tmux のテスト (`tests/tmux/test_server_watchdog.sh` の書式の `server-death … socket=/fake/socket` の行)。後始末で `rm -rf` した後に、生きていた watchdog が `tt_trigger_log` (`scripts/lib/tmux_resurrect_guards.sh`) の `mkdir -p` で dir を作り直している (`mktemp -d` の dir は 700) | 残課題 |
| `tmux/resurrect/last` (5)・`home/.tmux_history` など (5) | 10 | tmux のテストが途中で止まった (後始末が走らなかった) と見られる。どのテストかは未特定 | 残課題 |
| 空 | 5 | 未特定 | 残課題 |
| 計 | 224 | 10 時の後に数えた 229 との差 5 は、数える間に増えた分 | |

`Test*` の残骸 (`TestRunStopsChildrenOnSignal*` 545・`TestRunReadsEnvironmentFromEnv` 415・`TestRunKillsChildAfterTimeout` 332・`TestRunStopsWhereUpstreamWouldReadArmedEntries` 163) は、
mtime が全部 2026-11-20 で、`src/ja-writing/check` のテスト。同じ日の `tmp/1077-cont-1120/` に実装をわざと壊してテストを回す手組みの実験 (`x.XXXXXX` の dir) があり、テストのバイナリが途中で止められて
`t.TempDir()` の後始末が走らなかったものと見られる (止めた経路は未特定)。11-20 の後は 1 件も増えていない (2026-12-02 の `$TMPDIR` に 0 件)。テストのコードは直さない。
実験で dir を作る置き場は `~/.claude/rules/subagent-model-tiering.md` の「作業者に実験の dir を作らせるなら」が既に定めている。

## 対応方針

- `bin/ja-textlint`: textlint だけを掛ける 2 か所の `exec` を `exec_textlint_only` に寄せ、exec の前に `$work` を消して trap を外す
- あわせて作業フォルダを `mktemp -d "${TMPDIR:-/tmp}/ja-textlint.XXXXXX"` で作る。引数の無い `mktemp -d` は、この macOS では `TMPDIR` を見なかった
  (`TMPDIR=<dir>/ bash -c 'mktemp -d'` が `/var/folders/…/T/tmp.*` を返した。`man mktemp` のとおり、confstr の `_CS_DARWIN_USER_TEMP_DIR` を TMPDIR より先に使う)。
  このままだとテストが置き場を隔離できず、退行を戻しても緑だった。名前で出元も分かる
- TMPDIR が作れない場所を指すときは、警告を 1 行出して引数の無い `mktemp -d` に戻す (落ちると rc 1 になり、冒頭の表の「指摘あり」と読まれる。hook `ja-textlint-on-edit.sh` は何も知らせずに終わる)
- テストは冒頭で TMPDIR を `$work` の下に隔離し、textlint だけの形と lint の形で作業フォルダが残らないこと・作れない TMPDIR で警告が出ること (置き場を TMPDIR から組んでいることの正の対照) を見る

## 関連ファイル

- `bin/ja-textlint` (`exec_textlint_only`)
- `tests/bin/test_ja_textlint.sh` (末尾の「TMPDIR へ作業フォルダを残さない」)

## 進捗

- [x] ja-textlint の exec の前に作業フォルダを消す (fix(ja-textlint): textlint だけを掛ける exec の前に作業フォルダを消す)
  - 実装をわざと壊して確かめた: `exec_textlint_only` から `rm -rf "$work"` と `trap - EXIT` を外すと、`--version` と `-f json` の 2 件が red (mutate-verify rc=0。ほかの検査は巻き添えで落ちない)
- [ ] 残課題: tmux のテストの watchdog が後始末の後に `trigger.log` を書いて dir を作り直す (後始末で watchdog を止めて待ってから `rm -rf` する形にする)
- [ ] 残課題: `tmux/`・`home/` を残す tmux のテストを特定する
