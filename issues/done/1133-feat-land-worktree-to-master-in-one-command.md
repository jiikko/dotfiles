# 1133 (feat): worktree の成果を master へ届ける手順 (push → 到達の確認 → 本体の pull → worktree の削除) を 1 コマンドにする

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

- [x] non-fast-forward・rebase の衝突・pre-push の失敗・push は rc=0 なのに origin に無い、の各場面を作るテストで、worktree が残り、後段が走らないことを確かめる
- [x] 実装をわざと壊して確かめる: 5 の確認を「HEAD が origin の祖先か」の判定に戻すと、「push は rc=0 なのに origin に無い」場面のテストが落ちる
  (rebase の衝突の場面は 2 で止まるので、5 の検知を確かめるのに使えない)
- [x] `worktree-per-session.md` の手順の節を「`bin/land` を使う」に書き換え、道具の中で守るようになった項 (`;` と `&&`・push の rc・patch-id) を rule の文から外す
- [x] `src/pro-con/integrator-guide.md` の手順を、`bin/land` を使う形か、merge で取り込む場合の扱いを決めた形に直す (`--force` の行も)
- [x] `--help` に段と rc の一覧を出す (`new-tool-requires-entrypoint-docs.md`)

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

### 決めたこと (「決めること」の 3 つ)

- 検査: `--check '<cmd>'` を渡したときだけ、rebase で origin の commit を取り込んだ場合に限って worktree の root で回す (取り込みが無ければ、呼ぶ前に回した検査がそのまま有効)。
  検査が worktree を書き換えたら止める。serial-run の列には並べない (呼ぶ側が `make test` を渡すなら hook がそちらを見る)
- 取り込みの係 (merge で取り込む・他の repo でも動く): 対象にしない。`src/pro-con/integrator-guide.md` は `--force` だけ外し、外した理由を書いた
- 1134: land は `land: pushed <sha> to origin/<branch>` の行を出す。transcript の `git push` から拾う検出は land の push を見ないので、この行も拾う形にするかを 1134 で決める (1134 に 1 行足した)

### 受け入れ条件の 2 つ目の読み替え

5 の確認は「HEAD が origin の祖先か」ではなく「控えた先端が origin/<branch> に入ったか」で書いたので、壊す変異は「push の rc=0 を信じる」形
(`if [ "$push_rc" -eq 0 ]`) にした。pushurl を別の repo に向けた場面のテストが落ちる (下の verify)。

### 実装 (feat(bin): bin/land …)

- `bin/land` (段 1〜8、rc 0/1/2/3/4/130/143。`--help` は冒頭のコメント)、`bin/lib/origin_push.sh` (ブランチ名・fetch・拒否の判定を `scripts/issue_claim.sh` と共有)
- `tests/bin/test_land.sh`: bare の origin・本体の clone・worktree を一時 dir に作り、20 場面 (13〜13g・19 の小場面を含む) を回す
- `scripts/issue_claim.sh` を lib に寄せた。挙動の差: `ls-remote` が失敗したとき、前は set -e で落ちていたが、今は `refs/remotes/origin/HEAD` に戻って続ける
- 入口: `.claude/rules/worktree-per-session.md` の統合の節を `bin/land` に書き換え、手で組むときの注意 (retro 266/450/1003) は 1 項に縮めた。
  `docs/claude-mods-guide.md` の手順 5・`_claude/skills/claude-assets-health/SKILL.md` の届け方の行も land に。skill は語の差し替えだけなので skill-eval は回していない

### 壊す検証 (bin/mutate-verify。全部 red)

| 変異 | 結果 |
|---|---|
| verify (5 を push の rc=0 で判定) | red: pushurl の場面 |
| rebase / dirty / checkalways / noretry / pullrc / scope / bisect / skipflag / checkclean / nomerges / notrap / nokeep / keepall | red: 各場面の期待の行 |
| midrebase | red (rc=7: 途中の rebase は status の汚れでも止まるので、期待した文言と別の層が落とした。2 層で止めている) |
| patchid (merge-tree の確かめを `git cherry` に戻す) | red (rc=7: 変異で関数の rc が壊れた。同じ場面は keepall が見る) |
| rc1tree / noindep / orphan (3 周目の直しを今の判定に当て直した) | red: 13e・13k・13f |
| novia・isanc (4 周目の直し。novia は後の作り直しで消えた) / nocherry・keepall (5 周目) | red: 13h・13i / 13d・近い行 |
| onlytip・nonverb・noid (6 周目: 先端の patch だけ・空白を無視する patch-id・照合を外す) | red: 13l・13m・外れた commit の各場面 |
| nomerges (分岐点からの範囲に merge があれば「無い」を外す) | はじめ緑 → 13n (evil merge) を足して red |
| rc0fb (衝突しないときも patch-id で戻す)・wide (origin の側の範囲を全履歴に広げる) | red: 13o / はじめ緑 → 13p を衝突する形に直して red |

手順の誤り: 4 周目の rc1tree は、変異の文字列の `$'\\n'` が元と同じ判定になり緑に見えた (変異の誤り)。走っている間に同じ worktree の issue を書き換え、rc=9 で判定不能にした回もある (当て直した)。

### 敵対的レビュー (opus、read-only。実験は一時 dir の中だけ)

- 1 周目: push の後に HEAD が自分の commit から外れる・push の後に入った commit・ignored のファイルが黙って消える (P1) → HEAD の再確認・reflog の確かめ・ignored の一覧。
  skip-worktree の印・シグナル (P2)、`--check` が tree を書く・`LAND_BRANCH`・rebase の文言・submodule (P3) → 直した (`LAND_BRANCH` は消した)
- 2 周目: patch-id で「外れた commit」を判定する形が、merge commit・サブシェルの中の SIGINT・reflog 無しで見逃し、amend と近い行の rebase で誤って止める →
  止めずに `refs/land/<sha>` に残す形に変え、判定は `git merge-tree` で中身が origin にあるかを見る。merge commit は 2 で止める。`die` は中断を優先
- 3 周目: バイナリ / symlink の衝突で merge-tree が rc=1 なのに木が origin と同じになり残さない (P1) → rc=1 は常に残す。途中の commit まで残る雑音 → `merge-base --independent`。
  remove の直前のシグナル → `check_signal`。ref 名を worktree の名前から作っていた → `refs/land/<sha>`。orphan → 残す
- 4 周目 (3 周目の直しの差分だけ): `--independent` で外した祖先を、merge の衝突を origin の側で解いた子孫 (`-X theirs`) が隠して取りこぼす (P2) /
  `--is-ancestor`・`--independent` の失敗を握りつぶす (P2) → merge を挟む祖先は個別に判定・rc を見る。空の commit は「検出しないもの」へ
- 5 周目: merge を作らない `merge --squash -X theirs`・`cherry-pick -X theirs` で同じ取りこぼし (P2) → 祖先を外す判定をやめ、候補を全部 1 つずつ判定し、
  残すものの中でだけ `--independent` で先端に絞る形に作り直した。13d の雑音を抑えるため、merge-tree が「無い」と言った親 1 つの commit は `git cherry` で戻した
- 6 周目: cherry が先端の patch だけを見て reflog に載らない祖先を取りこぼす (P1)・patch-id が空白を無視する (P2) →
  分岐点からの全 commit の patch (`--verbatim`) が origin の側に揃い、merge を含まないときだけ戻す。fixup の雑音 (P3) は受け入れた
- 7 周目: patch-id は行番号を見ないので、繰り返す文脈の別の位置の同じ変更と一致して取りこぼす (P2) → 戻しを merge-tree の衝突のときだけに絞った。
  範囲 (`origin --not <全候補>`) をテストが固定していない (P3) → 13p
- 8 周目: 取りこぼしは作れなかった。足してから消す途中の commit が、origin が進んでいると残る雑音 (P3) → 受け入れた (雑音を減らす判定は 4〜7 周目で毎回取りこぼしを生んだ)。
  衝突して、同じ文脈の別の位置の変更と patch が一致する形は「検出しないもの」に書いた

### テストで見ていないもの

- `die` の中断の枝 (中断の後に別の理由で落ちた場合に 130 で返る)。`unlanded_commits` の失敗のうち `--is-ancestor` は 13i が見るが、merge-tree の rc>1・`--independent`・patch-id の計算の失敗は場面を作れていない
- remove の直前の `check_signal` (段 7 で合図を作る差し込み口が無い)
- 本物の repo でのシグナルの時機 (テストはサブシェルの INT 1 場面だけ)
- 所要: 作り直した後の判定は未実測。前の実装では reflog が 303 件の worktree で約 7.7 秒 (1 回測っただけ)。7 周目のレビューの見積もり: 候補 1 件の merge-tree は 0.04 秒、origin の側の patch-id は全履歴 8772 commit で 3.7 秒 (共通の祖先の無い候補があると全履歴になる)
