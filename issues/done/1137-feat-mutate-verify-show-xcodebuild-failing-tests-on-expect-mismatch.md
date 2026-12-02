# 1137 (feat): mutate-verify が --expect に一致しない (rc=7) とき、xcodebuild の「Failing tests」の一覧も出す

起票日: 2026-12-02

出どころ: obaket retro 1637 の提案 C (ユーザー決定 2026-12-02「全部進めて」)。

## 概要

obaket の `make test-only` (xcodebuild の `-only-testing`) を `--verify` にした変異で、狙ったテストが落ちたのに `mutate-verify` が rc=7 (別の検査が落ちた) と判定した。
`--expect` を `✘ Test "<表示名>` にしていたが、`make test-only` の要約は Swift Testing の個別の ✘ 行を出さず、落ちたテストは「Failing tests:」の欄に `Suite.func()` の形で並ぶ。

rc=7 のとき `devtool/bin/mutate-verify` は `(FAIL|NG:|✗|Error)` に当たる行だけを出すので (`--expect` に一致しない分岐)、「Failing tests:」の次の行のテスト名は出ず、
帰属 (狙ったテストが落ちたのか、別の検査が先に落ちたのか) を確かめるには全体のログを開く必要があった。

## 対応方針 (案)

- rc=7 の材料として、変異の出力に「Failing tests:」があれば、その次の行から空行までを出す (xcodebuild の形)
- `--expect` の書き方の案内 (`hint_fixed_match` の近く) に、xcodebuild の要約では `Suite.func\(\)` で照合できることを書く

`--expect` の照合そのものは変えない (想定の検査かどうかの判定は呼び出し側の責任のまま)。

## 関連

- `devtool/bin/mutate-verify` の `--expect` に一致しない分岐・`hint_fixed_match`
- obaket の memory (`project-mutation-verify-without-mutate-verify`) に、`-only-testing` の要約の読み方を書いてある

## 進捗

- 2026-12-02: 起票
- commit「feat(mutate-verify): --expect に一致しない (rc=7) とき、落ちたテストの名前と xcodebuild の照合の書き方を出す (1137)」で実装した
  - 対応方針の 1 つ目は、「Failing tests:」の欄を自前で読まず `devtool/bin/mutate --summarize` に読ませる形にした (ゼロ幅スペース・欄の中の重複・Swift Testing / XCTest / 並列の行の名前を、同じ処理で読む)。
    `show_failed_test_names` が、名前が 1 件以上あるときだけ「落ちたテスト」の一覧を出す。名前の読めない出力 (bash の検査など) では何も出さない
  - 2 つ目は `hint_fixed_match` の近くではなく、Failing tests の欄があったときの rc=7 の案内として出した (`--expect 'Suite\.func\(\)'`)。ファイル冒頭の `--expect` の説明にも同じ例を足した
  - テスト: `tests/devtool/test_mutate_verify.sh` の 5d (本物の xcodebuild の出力 `tests/devtool/testdata/mutate/xcodebuild-parallel-failed.out` を流す偽の検証) と、5 に「名前の読めない出力では一覧を出さない」の検査を足した。51 ケース全部通過
  - 実装をわざと壊して確かめた (`bin/mutate-verify`。3 本とも rc=0): 呼び出しを消す / xcodebuild の案内の条件を外す / 名前が 0 件のときの return を外す
  - Swift の repo (obaket) の実物では流していない。fixture は obaket の `make test-only` の実際の出力
