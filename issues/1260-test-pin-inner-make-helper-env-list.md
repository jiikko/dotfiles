# 1260 (test): 自己テストの helper (inner_make.sh) が落とす変数の一覧を固定するテストが無い

起票日: 2027-01-01

## 概要

`tests/selftest/lib/inner_make.sh` の `tt_inner_make_env` は、自己テストが中の make を起こすときに使う。
外の make のフラグを外し、runner の記録先と集計先を空にして渡す。
この一覧から変数を抜いても、落ちるテストが無い (2027-01-01 に実測)。
記録先を抜くと、テストは緑のまま、わざと落とした偽のテストが記録に載る。
同じ一覧は Makefile の `TEST_CHILD_ENV` にもあり、2 つを突き合わせる検査も無い。

## 詳細

### 同じ規則の置き場が 2 つある

| 置き場 | 変数 | 渡す相手 |
|---|---|---|
| `Makefile` の `TEST_CHILD_ENV` | `TEST_FAIL_LEDGER`・`TEST_FAILS_SUMMARY`・`TEST_SKIPS_SUMMARY`・`TEST_RAN_OUT`・`MAKEFLAGS`・`MFLAGS`・`MAKELEVEL`・`TEST_SHARD` を空にする (ほかに `PATH` を決める) | runner が起こす各テスト |
| `inner_make.sh` の `tt_inner_make_env` | `MAKEFLAGS`・`MFLAGS`・`MAKELEVEL` を外し、`TEST_FAIL_LEDGER`・`TEST_FAILS_SUMMARY`・`TEST_SKIPS_SUMMARY` を空にする | 自己テストが中で起こす make |

helper を呼ぶのは `test_ci_scope_miss.sh`・`test_ci_test_shard.sh`・`test_test_shard.sh` の 3 本。
helper に無いのは `TEST_RAN_OUT` と `TEST_SHARD` の 2 つ。
helper は 2027-01-01 に、この 3 本が別々に持っていた同じ一覧を 1 つに寄せて作った。寄せる前の 3 本にも、この 2 つは無かった。

### 抜けても見えない理由

runner から起こしたテストには、runner が同じ変数を空で渡している。
helper が落とし忘れても、外の値がもう空なので、中の make から見える値は変わらない。
違いが出るのは、runner を通さずにテストを起こしたときだけ。

- テストを手で直接起こす (`./tests/selftest/test_ci_scope_miss.sh`): `TEST_FAIL_LEDGER` が未設定なので、helper が空を渡さなければ、中の runner は決まった置き場 (`~/.cache/dotfiles-test-fails/log.tsv`) に書く
- make のフラグが環境に乗った場所 (make の recipe など) から起こす: `MAKEFLAGS` が中の make に届く。`MAKEFLAGS=n` なら、中の make はテストを 1 本も走らせずに rc 0 を返す

3 本のうち `test_test_shard.sh` は、`HOME` と `XDG_CACHE_HOME` も使い捨ての dir に向けている。記録の置き場を helper だけが守っているのは、残りの 2 本。

### 実測 (2027-01-01)

1. 一覧から抜いても、helper を呼ぶテストは緑のまま (`mutate-verify-list` で 2 通り。どちらも rc 6 = 緑のまま通った)
   - verify は `test_ci_scope_miss.sh` の直接の実行。記録先を未設定にし (`env -u TEST_FAIL_LEDGER`)、記録の置き場だけを `XDG_CACHE_HOME` で使い捨ての dir に向けた
   - `TEST_FAIL_LEDGER=` を抜く: テストは rc 0。使い捨ての記録に、偽の suite のテスト (`tests/bin/test_a.sh`・`tests/issues/test_i.sh`) が 4 行載った。抜かないときは記録のファイルができない
   - `-u MAKEFLAGS -u MFLAGS -u MAKELEVEL` を抜く: テストは rc 0 (外に make のフラグが無いので、違いが出ない)
2. 何も落とさずに中の make を起こすと、記録先と集計先へ書く (helper を作ったときの、1 回限りの比較)
   - 外に `MAKELEVEL` と 3 つの追記先を立てて、偽の suite を本物の Makefile で回した
   - 何も落とさない形: 3 つの追記先に 1 行ずつ書いた (直列の腕 `test-dir` と、並列の腕 `test-discovered-rest-parallel`)。`MAKEFLAGS=n` を足すと、rc 0 で結果の行が 0 本になった
   - helper を通す形: どちらも起きない
3. 見ていないこと
   - `TEST_FAILS_SUMMARY`・`TEST_SKIPS_SUMMARY` だけを抜いた形
   - `TEST_RAN_OUT`・`TEST_SHARD` が外に立っているときの、中の make の動き
   - runner 経由 (`make test-self`) で、一覧から抜いた形。runner が空で渡すので緑のままと見ているが、回していない
   - 2 の比較の、重い腕 `test-discovered-heavy`。所要の一覧を渡さなかったので、落とす形はどれも同じ所で止まり (rc 2)、比べられなかった

実験の出力は `tmp/` に置いたので、commit されない。上の値が記録の全部。

### 影響

検査の道具の中の話で、製品の挙動は変わらない。

- 偽の失敗が記録に載ると、記録を読む側 (`scripts/test_fail_ledger.sh`) が、実在しないテストの失敗を数える
- runner が集計先を増やしたときに helper が古いまま残っても、何も落ちない

### 既にある提案・決定

`TEST_FAIL_LEDGER`・`TEST_FAILS_SUMMARY`・`TEST_SKIPS_SUMMARY`・`TEST_CHILD_ENV`・`inner_make` で issues/ 全体を探した。
当たるのは done の 873 と 1054 の 2 本で、open・pending・waiting には無い。
helper の一覧を固定する・しないを決めた記録は見つけていない。

## 対応方針 (案。選ぶのは着手する人)

| 案 | 何を見るか | 見ないもの |
|---|---|---|
| A. Makefile の `TEST_CHILD_ENV` が空にしている変数の名前を取り出し (`PATH` は除く)、全部に目印の値を立てて `tt_inner_make_env env` を起こす。出力に目印が残っていないことを見る | helper の一覧の抜けと、runner が変数を足したときのずれ | 中の make が実際に書かないこと (make を起こさない) |
| B. helper の 6 個を、テストに書いた一覧で見る | helper の一覧の抜け | runner とのずれ (テストの一覧も古いまま残る) |
| C. 偽の suite を実際に回し、使い捨ての記録に載らないことを見る (実測 1 を自己テストにする) | 記録先が中の runner に届かないこと | 集計先と make のフラグ。偽の suite を回す時間がかかる |
| D. 足さない | — | 今と同じ |

推奨は A。runner が変数を足すと、helper に足すまでテストが落ちる。
`PATH` を除くのは、runner が値を決めているだけの変数で、helper は触らないため (目印を立てると、`env` そのものを探せなくなる)。
A を採るなら、`TEST_RAN_OUT` と `TEST_SHARD` を helper に足すか、足さない理由をテストの除外に書くかを先に決める。決める材料は次のとおり。

- `TEST_RAN_OUT`: `scripts/test_scoped.sh` が渡す追記先。中の make に届くと、偽の suite の結果が「rc 名前」の行で足される (Makefile の、`TEST_RAN_OUT` へ追記する recipe)。
  届く経路は見つけていない。`test_scoped.sh` が `TEST_RAN_OUT` を立てている間に起こすのは make の target だけで (`test-listed`・`test-go` など)、テストのファイルを直接は起こさない。target の下では runner が空で渡す
- `TEST_SHARD`: Makefile のコメントによると、本物の Makefile を読む make は環境の値を拾わない (拾うのは、本物の Makefile を読まない make と `make -e`)。
  `test_ci_test_shard.sh` は、中の make に `TEST_SHARD=1/1` を引数で渡している。`scripts/lib/recipe_tests.sh` は `-u TEST_SHARD` も付けている

どの案でも、足したテストは `mutate-verify` で確かめる (helper の行から 1 つ抜いて、テストが落ちること)。

## 関連ファイル

- `tests/selftest/lib/inner_make.sh` (`tt_inner_make_env`)
- `Makefile` (`TEST_CHILD_ENV`)
- `scripts/test_fail_ledger.sh` (記録先が未設定のときと、空のときの扱い)
- `tests/CLAUDE.md` (helper の入口)
- make のフラグだけを外す別の形がある: `scripts/test_unit.sh`・`scripts/lib/recipe_tests.sh` と、`env -u MAKEFLAGS` を書く自己テスト 7 本。この issue では寄せない

## 進捗

- [ ] 案を決める

### 起票時の反証レビュー (2027-01-01、sonnet 1 体)

指摘は 3 件で、3 件とも本文に入れた。

- 直した: 案 A は `TEST_CHILD_ENV` の全部に目印を立てると書いていた。行には `PATH` も入るので、除くと明記した
- 直した: 重い腕は「どの形でも同じ所で止まった」と書いていた。何も落とさない形に `MAKEFLAGS=n` を足した 1 通りだけは rc 0 だった
- 確かめた: `TEST_RAN_OUT` が中の make に届く経路を「見ていない」と書いていた。`scripts/test_scoped.sh` を読み、make の target だけを起こすことを確かめた

壊せなかったもの: 変数の一覧の表・helper を呼ぶ 3 本・実測 1 の rc 6 と 4 行・実測 2 の追記の値・自己テスト 7 本の数。
runner の 3 か所 (直列・並列・bats) が `TEST_CHILD_ENV` を渡すことと、873・1054 のほかに決定が無いことも壊せなかった。
