# 1258 (perf): mutate-verify-list が、同じ defaults の baseline を 1 回だけ測って使い回す

起票日: 2027-01-01

## 概要

`mutate-verify-list` は変異 1 本ごとに `mutate-verify` を起こし、`mutate-verify` はそのたびに、変異を当てる前の検証 (baseline) を測り直す。
同じ検証コマンドの変異を何十本も並べると、所要の半分近くが、同じ木・同じコマンドの baseline の繰り返しになる。
1 回の起動の中では、同じ木・同じ検証コマンドの baseline を使い回して、この繰り返しを減らす。

retro [1254](1254-retro-ci-speedup-2026-12-31.md) の提案 3 の切り出し。[580](done/580-feat-mutate-verify-run-a-list-of-mutants.md) が「別の判断にする」と残した案にあたる。

## 詳細

### 実測 (残っているログの時刻から、2027-01-01 に数えた)

対象は 2026-12-31 の 1 回の起動 (変異 50 本。CI のテストの振り分けの検査 `scripts/check_ci_test_shards.sh` をわざと壊す一覧)。
変異ごとの終わりの時刻は `--log-dir` の `<名前>.log` の更新時刻から、起動の時刻は一覧の出力を受けたファイルの作成時刻から取った。

| 検証コマンド | 本数 | 1 本の所要 (中央。最小〜最大) | 合計 |
|---|---|---|---|
| 自己テスト 1 本 (`./tests/selftest/test_test_shard.sh`) | 36 | 32.3 秒 (28.4〜33.9。最初の 1 本を除く 35 本) | 19.4 分 |
| 検査のスクリプト (`scripts/check_ci_test_shards.sh`) | 14 | 3.0 秒 (2.6〜3.4) | 0.7 分 |
| 全体 | 50 | | 20.1 分 |

- 50 本とも、ログに「baseline を測る」と「変異後の検証」の行がある。検証コマンドは 1 本の中で 2 回走っている
- 見積もり (検証 1 回の所要そのものは測っていない): 検証の軽い 14 本の中央が 3.0 秒なので、道具の分 (worktree を作る・構文の検査・ログを写す) は 1 本 3 秒以下。
  重い 36 本は、32.3 秒からそれを引いて 2 で割ると、検証 1 回が 15〜16 秒になる
- 36 本の baseline を最初と最後の 2 回だけにすると、34 回分の 8〜9 分が減り、20.1 分が 11〜12 分になる (見積もり)

### 文書と実装の食い違い

`_claude/rules-checklists/mutation-verify-new-tests.md` は「同じ検証コマンドで 2 本以上当てるなら、変異の前の測定 (baseline) は 1 回だけにする」と定める (ユーザー指示 2026-12-05)。
同じ行は続けて「`mutate-verify-list` は一覧で 1 回測る」と書いていたが、実装がそうだったことは無い。
`devtool/bin/mutate-verify-list` は、変異ごとに `mutate-verify` を 1 回起こすだけ。baseline を受け渡す口は無い (580 もこの案を見送った)。
checklist のこの記述は、この issue の本文と同じ変更で「変異ごとに測り直す」に直した。実装したら戻す。
別の道具の `bin/mutate` は、`--baseline-count N` で件数を受け取って baseline を省ける。

### baseline が見ているもの

`devtool/bin/mutate-verify` は、baseline の前に次のことをする。

1. 使い捨ての worktree を HEAD から作り、元の repo の未コミットの変更と untracked のファイルを持ち込む
2. `--file` を intent-to-add する (`--file` が untracked なら index が変わる)
3. `--syntax` を変異の前のファイルに当てる (検査によっては生成物が残る)

その後の baseline では、`--verify` を走らせて rc=0 と `--baseline-expect` の一致を見る。`--expect` が baseline の出力にも出るなら、rc=2 で断る。
変異の run の後には、baseline の出力と変異の run の出力の差を出す (巻き添えで落ちた検査を人が見るため)。

だから、baseline を使い回してよいのは、次の全部が同じ間だけになる。

- 検証コマンドから見える木 (HEAD・追跡しているファイルの中身・untracked のファイル・index)
- baseline の前に走る `--syntax` と、`--verify`・`--timeout`
- 環境 (同じ起動の中なら同じ)

`--apply`・`--expect`・`--baseline-expect` は違ってよい (残した baseline の出力に照らして、後から判定できる)。

### 測り直しが今していること (使い回すと失うもの)

1. **木が途中で変わったら、新しい木で測る**。鍵に木を入れれば、変わったときは測り直すので失わない
2. **環境が途中で壊れたことに気づく**。前の変異の検証が worktree の外 (`$HOME`・`/tmp`・常駐のプロセス) に残したもので、次の検証が変異と関係なく赤くなることがある。
   今は、次の変異の baseline が赤くなって rc=3 (判定不能) になる。使い回すと、その赤は変異の run にだけ現れ、`--expect` に一致すれば rc=0 (想定どおり red) と読む
3. **ときどき落ちる検証に気づく回数**。今は変異 N 本で baseline を N 回測る。10 回に 1 回落ちる検証なら、36 本のどこかで baseline が赤くなる見込みは 98% (1 − 0.9^36)。測るのが 2 回なら 19% になる。
   ときどき落ちる検証が変異の run で落ちて `--expect` に一致すると、テストが守れていない変異を「想定どおり red」と読む。この読み違いは今も起きうるが、気づく機会が減る
4. **出力の差の読みやすさ**。baseline と変異の run が別の worktree になるので、出力に worktree のパスを出す検証では、パスだけが違う行が差に混ざる

## 対応方針

- 判定は `mutate-verify` が持ち続ける。`mutate-verify` へ、baseline の置き場を受け取る口を足す。置き場に鍵の一致する baseline (出力と rc) があれば、`--verify` の baseline の run だけを省く。
  `--baseline-expect` の一致・`--expect` が baseline に出ないか・出力の差は、残した出力で今と同じに判定する。一致するものが無ければ測って置く
- 鍵は「baseline が見ているもの」の全部から作る (木は、道具が既に持つ `snapshot_tree` の出力を使える)
- `mutate-verify-list` は、起動のたびに新しい置き場を作り、全部の変異に渡す。置き場は起動をまたいで使わない (環境と時刻が変わる)
- 同じ鍵の変異のうち最後の 1 本は、使い回さずに測り直す (上の 2 の、残り続ける壊れ方を拾う)。その baseline が赤ければ、同じ鍵で使い回した変異を全部「判定不能」として表に出す。
  途中で止まって最後の 1 本まで届かなかったときは、測り直していないことを表に出す
- 出力の差は、残した出力の中の worktree のパスを今の worktree のパスに置き換えてから取る (上の 4)
- 使い回したことを各変異のログと表に出す (どの変異の run で測った baseline か・鍵ごとに測った回数)
- 毎回測り直す形も選べるようにする (上の 3 を見たいとき)。何も指定しないときは使い回す (checklist の規範が「1 回だけにする」なので)

採らない案:

- **1 つの worktree の中で複数の変異を順に当てる** (当てる・検証する・戻す): worktree を作る分も減る (1 本 3 秒以下なので、50 本で最大 2.5 分)。
  ただし、前の変異の検証が worktree の中に残したもの (生成物・キャッシュ) が次の変異に持ち越され、「同じ木で測った」と言えなくなる。
  580 の見送りの理由 (後始末が単一の EXIT trap で、判定を exit で返す作りの組み替え) もそのまま残る
- **一覧が baseline を測り、件数だけを渡す** (`bin/mutate --baseline-count` と同じ形): 件数では足りない。`mutate-verify` の判定 (`--expect` が baseline にも出るか・出力の差) は、baseline の出力そのものを使う

## 受け入れ条件

- [ ] 同じ鍵の変異 N 本 (N ≥ 3) で、baseline の `--verify` が 2 回 (最初と最後) しか走らない (検証コマンドに、走った回数を数えさせるテスト)
- [ ] 鍵のどれか (木・`--verify`・`--syntax`・`--timeout`・untracked の `--file`) が違えば測り直す (1 つずつ変えるテスト)
- [ ] 一覧の途中で元の木が変わったら、使い回さない
- [ ] 最後の baseline が赤ければ、同じ鍵で使い回した変異が全部「判定不能」になる
- [ ] 使い回した baseline でも、`--baseline-expect` の不一致 (rc=3) と、`--expect` が baseline に出る (rc=2) の判定が変わらない
- [ ] 上の実測の一覧 (変異 50 本) で、変える前と後の所要を、同じ条件で続けて測る
- [ ] `--help` と、checklist の「baseline は 1 回だけ」の行・「mutate-verify が強制するもの」の節を直す

## 関連ファイル

- `devtool/bin/mutate-verify` (baseline の節・`snapshot_tree`)
- `devtool/bin/mutate-verify-list` (変異ごとに `mutate-verify` を起こすループ)
- `tests/devtool/test_mutate_verify.sh`・`tests/devtool/test_mutate_verify_list.sh`
- `_claude/rules-checklists/mutation-verify-new-tests.md`・`_claude/rules/mutation-verify-new-tests.md` (道具の案内)
- `devtool/bin/mutate` (`--baseline-count`)

## 進捗

- 2027-01-01 起票 (retro 1254 の提案 3。ユーザーが採用)。未着手
