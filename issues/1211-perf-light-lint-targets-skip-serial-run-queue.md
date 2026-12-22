# 1211 (perf): 数秒で終わる lint を serial-run の順番待ちに入れない

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-22〜）

起票日: 2026-12-22

## 概要

`make test-exit-trap-finished` (1 秒もかからない lint) が、別の worktree の `make test` を 14 分 34 秒待った。
serial-run の hook は `make test-…` を全部重いと数え、repo の列に 1 本ずつ並べる。
単独で打つ軽い lint を列から外す (ユーザー指示 2026-12-22)。

## 実測 (2026-12-22、14 コア。別の `make test` が走っている中で 1 回ずつ。秒)

| target | 所要 | CPU (user + sys) | 扱い |
|---|---|---|---|
| test-go-packages-index | 74.2 | 25.9 | 列に残す |
| test-trigger-log-writers | 11.0 | 13.4 | 列に残す |
| ほかの `scripts/check_*.sh` 15 本 | 0.05〜4.7 | 0.03〜4.8 | 列から外す |

shellcheck・zsh の構文検査・`test-lint` のような、ファイルごとにプロセスを起こすもの・束ねるものは測っておらず、列に残す。

## 対応方針

- repo の root に `.serial-run-self-serialized` を置き、15 本を宣言する。仕組みは既にある (2026-12-06 に、自分で列に並べる target のために入れた)。`isHeavy` の判定は変えない
- 宣言の意味を「自分で並べる」に加えて「軽いので並べる必要がない」にも広げ、出す文と README を直す
- 宣言した target が後で重くなる・名前が変わるのを、テストで落とす (Makefile の recipe が `scripts/check_*.sh` 1 本だけで、`test-lint` に入っていること)

## 失うもの

- 列の外で走るので、走っている間に同じ worktree を編集しても edit-guard が止めない。`serial-run status` にも出ない
- 重いテストと同時に走るので、そのテストの所要が少し延びうる

## 進捗

- [x] 宣言 (`.serial-run-self-serialized`)・文言・README・`docs/tools/serial-run.md`・`scripts/CLAUDE.md`
- [x] 宣言が軽い形のままかを見るテスト (`tests/selftest/test_light_lint_targets.sh`)
- [x] 別の `make test` が走っている列で実際に打つ (2026-12-22): `serial-run -- make test-cd-rc` は待たずに 6.7 秒 (serial-run のビルド込み) で終わり、宣言していない `make test-trigger-log-writers` は待ちに入った
- [x] `src/serialrun` の lint と Go のテスト (rc=0)
- [x] 敵対的レビュー (下の節)
- [x] `make test`・`make test-self` (rc=0)。変異は書き直したテストに 13 本を当て直し、全部想定どおり赤

## レビューの結果 (2026-12-22、opus の敵対的レビュー 1 周。P1 なし・P2 3 件・P3 6 件)

15 本の script は 1 本ずつ読んで実行し、作業ツリー・指紋・検査済みの木の記録を変えるものは無かった。書くのは一時ファイルと、`test-instruction-budget` の `~/.cache` のキャッシュだけ。

直したもの:
- 宣言のテストの素通り。末尾に改行の無い宣言の最後の行を読まない / 空行・コメントを挟んだ recipe、複数 target の規則、変数の target、include 先で足した重い処理を見ない。
  Makefile を字面で読むのをやめ、`make -pq` が出す規則の一覧を見る形にした。レビューの案の `make -n` は、`+` の付いた行を本当に走らせるので採らない
- 測って列に残した 2 本 (`test-trigger-log-writers`・`test-go-packages-index`) を宣言しても緑だった。テストが名前で断る
- 宣言のテストは `make test` に入っておらず、push の前に気づけない。`scripts/CLAUDE.md` に「足したら `make test-self`」と、`make -C` では並ぶことを書いた

直さないもの:
- `make <宣言した target> MAKEFILES=<別の Makefile>` と未追跡の `GNUmakefile` は、列の外で重い処理を走らせうる。わざと書かないと起きず、前からある仕組みの形なので、テストの「検出しない形」に書いた
- 宣言した target を `&&` で並べると、待たないのに「順番待ちに入る」と知らせが出る。README に書いてある既知の形
- `test-instruction-budget` はキャッシュが無いと GitHub への問い合わせで 24.6 秒かかった。待つだけで CPU は軽いので、列に入れない
- 15 本を 1 回の make に並べると、全部が列の外で走る。1 本ずつが軽く、`test-lint` で足りるので縛らない
- 宣言の行末のコメントや `./` をテストが断る。赤になるだけで、素通りではない

未確認: 同じ worktree の `make test` と同時に走らせたときの偽の赤。
