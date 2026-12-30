# 1243 (chore): codex の effort の指定を、非推奨になった `-c model_reasoning_effort` から `--effort` へ移す

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-31〜）

起票日: 2026-12-29

- 由来: codex-review を道具にした作業 (issue 1200) の途中で、周の log に出ている警告に気づいた
- 反証レビューは通していない。書いたことは、起票した日の `git grep` と、codex 0.180.0 の log・`codex exec --help` で確かめた範囲

## 概要

codex 0.180.0 は、`-c model_reasoning_effort=…` を付けて起こすと、log の 1 行目に次の警告を出す。指定は今も反映されている (log の `reasoning effort: max` で確かめた。2026-12-29)。

```
Warning: -c/--config for model_reasoning_effort is deprecated. Use --effort <LEVEL>.
```

`codex exec --help` でも `-c, --config` は「Deprecated. Override a legacy configuration key.」で、`--effort <LEVEL>` が別にある。
この指定が外されると、effort が `~/.codex/config.toml` の対話用の値に変わり、レビューの深さが変わる。codex が誤りで落ちるか、無視して走るかは分からない。

## 書いている所 (2026-12-29 に `git grep model_reasoning_effort` で数えた。issues/ は除く)

- 起こすコード: `src/codexreview/review/round.go` の `launch`・`bin/codex-fanout` (2 か所)
- 手順書のコマンド例: `_claude/skills/codex-drive/` の SKILL.md・phases-1-2.md・phases-3-review.md・phases-R-S-D.md、`_claude/skills/codex-lead/SKILL.md` (2 か所)、`_claude/skills/codex-review/SKILL.md`
- 字面を照合する検査: `tests/claude/test_codex_drive_effort_consistency.sh`・`src/codexreview/review/pipeline_test.go`・`tests/codex_run.bats`・`tests/codex_fanout.bats`

## 対応方針

1. `--effort` を付けた run の log に `reasoning effort: max` が出ることを、本物の codex で 1 回確かめる (`-c` と両方を渡したときにどちらが勝つかも見る)
2. 上の全部を同じ変更で `--effort` に替える。照合の検査は字面で見ているので、コードと手順書だけを替えると、検査が 0 件を見て緑になる恐れがある。替えた後に、手順書の 1 か所をわざと違う値にして赤くなることを確かめる
3. ほかの `-c` (`-c` で渡している設定が在れば) も、専用の指定が在るかを `codex exec --help` で見る

codex の古いバージョンに `--effort` が在るかは確かめていない。ほかのマシンの codex が古いと、知らない引数として落ちるので、替える前に各マシンの `codex --version` を見る。

## ついでの観測

同じ log に「Codex is ignoring 2 unrecognized configuration settings.」も出る。`~/.codex/config.toml` の `network_access` と `web_search_request` が、今の codex では読まれていない。
repo の外の、マシンごとの設定なので、この issue では変えない (消すか、今の名前に替えるかはユーザーが決める)。

## 進捗

- [x] 1 を確かめる (2026-12-31、codex 0.180.0、gpt-6-luna)
  - `--effort max` だけを付けた run は、log が `reasoning effort: max` になり、非推奨の警告が消えた。`codex exec review` でも `--effort` は反映された
  - `-c model_reasoning_effort=low` と `--effort high` を両方渡すと、どちらを先に書いても `high` になった (警告は出る)
  - `--effort` を 2 回書くと、引数の誤りで rc=2。知らない値 (`bogus`) は API の誤りで rc=1
- [x] 2 で全部を替える (`chore(codex): effort の指定を -c model_reasoning_effort から --effort に替える`)
  - 手順書だけ・コードだけを `-c` の形で残しても赤くなるよう、`test_codex_drive_effort_consistency.sh` に、前の書き方が残っていたら落とす判定を足した
  - 手順書と `round.go` を 1 か所ずつ壊した 10 通り (違う値・前の書き方・指定なし・2 回指定・値の後ろに余分な字) で、この検査が全部赤になった。
    `bin/codex-fanout` を前の書き方に戻すと、`codex_run.bats` の 2 件と `codex_fanout.bats` の 1 件が赤になった
  - 替えた後の `bin/codex-run` を本物の codex で 1 回通し、`reasoning effort: max` と警告が無いことを見た
- [x] 3 ほかの `-c`: `round.go` の `-c approval_policy="never"` だけが残る。`codex exec --help` に専用の指定が無く、警告も出ず、log は `approval: never` になるので変えない
- codex のバージョン: `--effort` は 0.180.0 から在る (足した commit は 0.179.0 の tag に入っていない)。ほかの Mac を上げる作業は 1251
