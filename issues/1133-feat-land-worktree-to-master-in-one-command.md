# 1133 (feat): worktree の成果を master へ届ける手順 (push → 到達の確認 → 本体の pull → worktree の削除) を 1 コマンドにする

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-02〜）

起票日: 2026-12-02

## 概要

worktree で commit した作業を届ける手順は、複数の rule に分かれて書かれている:
fetch・rebase して取り込む (`commit-with-pathspec.md` の push の再試行の項) → 取り込んだら検査をやり直す (`verify-execution-not-just-exit-code.md`) →
`git push origin HEAD:master` → 自分の commit が origin に載ったかを確かめる → `scripts/pull_main_checkout.sh` → `git -C ~/dotfiles worktree remove`
(ここまで `.claude/rules/worktree-per-session.md`) → push した先端の commit の CI run を `ci-log -i` で名指す (`.claude/rules/use-ci-log-for-ci-inspection.md`)。
この手順を道具にせず毎回手で組んでいるので、手順の途中の失敗が retro に繰り返し出て、そのたびに rule の文が 1 項増えている。

1 コマンド (案: `bin/land`) にまとめ、rule の文で守っている順序と確認を、道具の中の分岐として持たせる。

## 詳細 (手で組んで踏んだ例)

| retro | 踏んだ所 | 今の対処 |
|---|---|---|
| 266 | push が non-fast-forward で弾かれたのに、`;` で繋いだ後段が worktree を消した | rule (`&&` で繋ぐ) |
| 450 | push の出力を `\| tail` に通し、rc が tail のものになった | rule + hook `deny-piped-push-then-destroy.sh` (issue 454) |
| 1003 | 再試行の中の rebase が衝突で止まったのに、HEAD が origin の祖先なので「push 済み」と判定して worktree を消した | rule (HEAD ではなく自分の commit の subject・patch-id で見る) |
| 1118 | まとめて push したのに途中の commit で `ci-log -i` を引き、rc=4 の再試行を使い切った | rule (先端の commit を名指す) |
| 265 | push だけして本体を pull せず、本体の実体パスから動く物が古いまま | rule |

どれも「順序」と「前段の rc を見てから後段へ進む」の取り違えで、1 本のスクリプトの中なら分岐として固定できる。

同じ手順を手で組んでいる入口がもう 1 つある: `src/pro-con/integrator-guide.md` (取り込みの係)。こちらは rebase ではなく merge で取り込み、
worktree の削除は `git -C <repo> worktree remove --force <worktree>` と書いていて、`_claude/hooks/deny-force-worktree-remove.sh` が止める形のまま残っている。

既にある部品: `scripts/issue_claim.sh` (push の拒否の分け方: non-fast-forward・`fetch first`・`[remote rejected] (incorrect old value provided)`・pre-push の失敗で `--no-verify` を使わずに止める・push の後に origin で確かめて rc=3)、
`scripts/pull_main_checkout.sh` (lock 付きの pull)、`bin/ci-log -i` (commit を名指した run の ID)。

## issue 624 の見送りとの違い

pending の 624 (採番の push を 1 コマンドに) は 2026-10-03 のユーザーの判断で見送られた。理由は「衝突が 220 件の採番で 1 件に減り、pre-push が重複を止めるので、
作る側の失敗の入口 (non-fast-forward の再試行・pre-push との関係・PG の扱い) が効果に対して重い」。

この issue は失敗の入口が同じ種類なので、同じ物差しで比べる。違いは効果の側: 624 の衝突は 1 件まで減っていたが、届ける手順の失敗は 266・450・1003・1118 と
減らずに続いていて、そのたびに rule の文が増えた (`deny-piped-push-then-destroy.sh` のような狭い hook も 1 本足した)。
着手する前に、この比べ方でよいかをユーザーに確かめる。

## 対応方針

`bin/land [<worktree>]` (名前は実装時に決める) が次を順に行い、どこかで止まったら後段に進まず、止まった段と rc を出す:

1. worktree に未 commit の変更があれば止める (commit を促す。勝手に commit しない)
2. `git fetch` → `git rebase origin/master`。rc≠0 なら rebase を開いたまま止める (`--abort` するかは人・session が決める)
3. rebase で入った差分があれば、それを出す (検査をやり直すかの判断材料)。検査そのものを道具が回すか (`--check '<cmd>'`) は設計時に決める
4. 最後の rebase の後の自分の commit の patch-id を控えて `git push origin HEAD:master`。push の rc は直接取る。
   拒否は `scripts/issue_claim.sh` と同じ分け方にする: non-fast-forward・`fetch first`・`incorrect old value` → 2 へ戻る (回数の上限つき) / pre-push の失敗 → 止める (`--no-verify` は使わない) / それ以外 → 止める
5. 4 で控えた patch-id が全部 origin/master にあるかを、fetch し直して確かめる。無ければ止める (push は rc=0 なのに載っていない形: pushurl が別の repo・fetch の失敗)
6. `scripts/pull_main_checkout.sh`
7. 5 を通ったときだけ `git -C <本体> worktree remove <worktree>` (`--force` は付けない)
8. push した範囲の先端の commit と、`ci-log -i` で引ける run の ID を出す (待つかは 1134 と合わせて決める)

## 受け入れ条件

- [ ] non-fast-forward・rebase の衝突・pre-push の失敗・push は rc=0 なのに origin に無い、の各場面を作るテストで、worktree が残り、後段が走らないことを確かめる
- [ ] 実装をわざと壊して確かめる: 5 の確認を「HEAD が origin の祖先か」の判定に戻すと、「push は rc=0 なのに origin に無い」場面のテストが落ちる
  (rebase の衝突の場面は 2 で止まるので、5 の検知を確かめるのに使えない)
- [ ] `worktree-per-session.md` の手順の節を「`bin/land` を使う」に書き換え、道具の中で守るようになった項 (`;` と `&&`・push の rc・patch-id) を rule の文から外す
- [ ] `src/pro-con/integrator-guide.md` の手順を、`bin/land` を使う形か、merge で取り込む場合の扱いを決めた形に直す (`--force` の行も)
- [ ] `--help` に段と rc の一覧を出す (`new-tool-requires-entrypoint-docs.md`)

## 決めること

- 検査 (3 の後) を道具が回すか、呼び出し側に任せるか。回すなら serial-run の列に並ぶ (`serial-run-wrap.sh`)
- 取り込みの係 (merge で取り込む) にも同じ道具を使うか、rebase の場合だけにするか
- 1134 の Stop hook は transcript の `git push` から push を拾う案なので、この道具が push すると見えなくなる。道具が push の記録 (session の印) を残すか、1134 の検出をそちらに寄せるか

## 関連ファイル

- `.claude/rules/worktree-per-session.md` / `_claude/rules/commit-with-pathspec.md` (push の再試行の項) / `.claude/rules/use-ci-log-for-ci-inspection.md`
- `scripts/issue_claim.sh` / `scripts/pull_main_checkout.sh` / `bin/ci-log` / `src/pro-con/integrator-guide.md`
- `_claude/hooks/deny-piped-push-then-destroy.sh` (この道具を使えば踏まない形を、字句で止めている hook)
- issue 624 (pending)

## 進捗

- 起票のみ
