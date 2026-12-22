# 1221 (bug): glogx の `u` / `p` と `bin/mp` の pull が、同じ checkout の別の fetch と重なると止まる

起票日: 2026-12-23

## 概要

issue 1216 で `scripts/pull_main_checkout.sh` だけを直した競合 (`git pull --rebase` が `.git/FETCH_HEAD` を読み直すので、同じ checkout で別の
`git fetch` が重なると「Cannot rebase onto multiple branches」などで止まる) が、glogx の `u` / `p` と `bin/mp` (`make pull`) に残っている。
1216 では「どの repo でも使う画面の操作の挙動を変える」として見送り、2026-12-23 にユーザーが直すと決めた。

## 採らなかった案: glogx の pull を fetch と rebase に分ける

glogx はどの repo でも開くので、分けると `git pull --rebase` と結果が変わる repo が出る。使い捨ての repo で旧と比べた (git 2.55.0、2026-12-23。後半は敵対的レビューが再現した):

| 場面 | `git pull --rebase` | 分けたとき |
|---|---|---|
| 今の branch が remote で消えた (PR のマージの後など) | 失敗と出る | 古い ref への rebase が成功し、pull できたように見える |
| branch の remote が URL (`gh pr checkout` で取った fork の PR) | 通る | `There is no tracking information` で失敗する |
| fast-forward できる | post-merge hook が走る (git-lfs・husky が使う) | 走らない |
| `rebase.forkPoint=false` で、remote が force-push で commit を捨てた | 手元からも消える | 手元に残り、次の push で remote へ戻る |
| checkout の途中で glogx を終える | 孫の git が 2 秒以内に終われば完了する | 直接の子になった git が SIGKILL され、`index.lock` が残って次の pull が失敗する |

ほかに `submodule.recurse=true`・`fetch.pruneTags=true`・`branch.<name>.merge` が 2 つ・今の branch を除く負の refspec・`refs/heads/*:refs/heads/*` の refspec でも変わる。
一度この差を 1 つずつ埋める形で書いたが、設定ごとの例外が増え続けるのでやめた。

## 対応

- glogx (`src/glogx/external_commands.go` の `gitPullRebase`): `git pull --rebase` のまま、この競合の文で止まったときだけ、合わせて 3 回まで打ち直す。
  どの文も commit と作業ツリーを変える前に出るので、打ち直しても失うものは無い
- `make pull` と `bin/mp`: `git fetch` と `git rebase` に分けた。相手が dotfiles だけなので、上の差は当たらない。
  `scripts/pull_main_checkout.sh` は通さない: lockman は子を別のプロセスグループで起こすので、ssh が端末でパスフレーズを聞くと止まったままになり、Ctrl-C でも終わらない (敵対的レビューが pty で再現した)

## 進捗

- [x] 実装とテスト (`src/glogx/pull_rebase_real_test.go`・`tests/scripts/test_mp_pull.sh`)。競合は hook で FETCH_HEAD に行を足して必ず起こす
- [x] 敵対的レビュー (opus): 分けた形に 9 件 (P1 1・P2 3・P3 5)。どれも旧と並べて再現があった。glogx は分けるのをやめ、`mp` は lock を通すのをやめたので、9 件とも当たらなくなった
- [x] 実装をわざと壊すと、狙ったテストが落ちる (打ち直さない・分けた形に戻す・競合の文を 1 つずつ外す・`make pull` と `mp` を元に戻す の 7 本)
- [x] `make test` と `make test-self` が通り、master へ入れた (commit「fix(glogx,mp): pull が別の fetch と重なって止まらないようにする (issue 1221)」)

## 残る制約

- 打ち直しは 3 回まで。fetch が絶え間なく重なり続ければ止まる
- remote で消えた branch の pull は、失敗と出るまでに fetch を 3 回行う (競合のときと文が同じで区別できない)
- 重なった相手が `git fetch origin <別の branch>` だと、FETCH_HEAD がその branch だけになり、エラーを出さずに別の branch へ rebase しうる (推論。再現していない。変更前から)
- `mp` は lock を取らないので、`bin/land` の pull と同時に打つと issue 544 の形で止まりうる (変更前から)
- `scripts/pull_main_checkout.sh` は、ssh-agent に鍵が無く ssh がパスフレーズを聞く状態だと止まったままになる (変更前から。`bin/land` が通る)
