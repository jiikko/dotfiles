# 1137 (feat): mutate-verify が --expect に一致しない (rc=7) とき、xcodebuild の「Failing tests」の一覧も出す

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-02〜）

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
