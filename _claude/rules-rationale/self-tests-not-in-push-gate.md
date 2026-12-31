# self-tests-not-in-push-gate の根拠

## 起源

dotfiles, 2026-12-06。`make test` (push の前の gate。`bin/land` は最後に緑だった `make test` の木と照合する) が手元で 12〜17 分かかっていた。
CI の Tests run (2026-12-05, run 47541376199) の各テストの所要の合計 2627 秒のうち約 600 秒が、lint の `check_*.sh`・Makefile の runner・
CI の構成・golangci の設定を検査するテスト 32 本だった。`make test-lint` も自己テストを 1 本中で回し、同じテストが 2 回走っていた。

ユーザーの指示: 自己テストは通常の lint・test と分ける。遅くなるし、毎回走らせる必要がない (仕組みを変える push は少ない)。
範囲は「仕組みのテストだけ」、実行は「CI で毎回 + 手元は任意」をユーザーが選んだ。

## 実装 (dotfiles)

- `tests/selftest/` に置き、Makefile の `SELF_PRUNE` で `make test` の並列腕から外す。`make test-self` で回す
- CI では rest の並列腕 (`test-discovered-rest-parallel`) が、ほかのテストと一緒に毎 push 回す (2026-12-31 までは self の job が別に回していた。issue 1252)。
  `scripts/check_ci_test_shards.sh` (make test-lint) が、どの job も回さないテスト (自己テストを含む) と 2 回走るテストがある形を落とす。
  `tests/selftest/test_test_shard.sh` は、`make test` の並列腕に入っていないことを見る

## 割り切ったもの

- 仕組みを変えた push で `make test` が緑でも、CI で初めて赤くなることがある (ルールの 3 項目目で補う)
- 敵対的レビューで、hook・skill・別の repo も使う検査の道具 (コメントの経緯の検査・`check-cdpath-capture`・`tree_fingerprint`) のテストが
  gate から外れると指摘された。仕組みの範囲に入るので自己テスト側に置き、退行は CI で見る
