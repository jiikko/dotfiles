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

- [ ] 1 を確かめる
- [ ] 2 で全部を替える
