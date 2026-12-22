# 1216 (bug): bin/land の後の本体の pull が「Cannot rebase onto multiple branches」で止まる

起票日: 2026-12-22

## 概要

`bin/land` が push に成功した後、`scripts/pull_main_checkout.sh` の `git pull --rebase` が
`fatal: Cannot rebase onto multiple branches.` (rc 128) で止まり、land が rc 4 で worktree を残した (2026-12-22、swift-smbee のセッションから land した 523d1aebd)。
手で `git -C ~/dotfiles merge --ff-only origin/master` を打って追い付かせた。
同じ文言は swift-smbee の本体で素の `git pull --rebase` を打ったときにも出ている (2026-12-18)。retro 566 の 4 も同じ文言で、
そのときは「素の pull を同時に打った」と読み、`pull_main_checkout.sh` を通す決まり (issue 544 の lock) で閉じていた。

## 原因

`git pull --rebase` は fetch が書いた `.git/FETCH_HEAD` を読み直して rebase 先を決める。同じ checkout で別の `git fetch` が
その間に FETCH_HEAD を書き換えると、for-merge の行が複数に見えて止まる。`pull_main_checkout.sh` の lock はこのスクリプトを通る pull どうししか並べず、
本体の cwd で打つほかの fetch (人の手・ほかの道具) とは並ばない。FETCH_HEAD は worktree ごとに別なので、別の worktree の fetch は当たらない。

一時の repo (branch 150 本) で測った (2026-12-22、git 2.55.0):

| 組み合わせ | 止まった回数 |
|---|---|
| 同じ checkout で fetch を回しながら `git pull --rebase` | 150 回中 101 回 (62 回が「Cannot rebase onto multiple branches」、37 回が「no such ref was fetched」、2 回が「not something we can merge」) |
| 別の worktree で fetch を回しながら `git pull --rebase` | 150 回中 0 回 |
| 同じ checkout で fetch を回しながら `git fetch && git rebase` | 150 回中 0 回 |

## 対応

- `pull_main_checkout.sh` を、lock の中で `git fetch` してから引数なしの `git rebase` (upstream の fork-point から。`pull --rebase` と同じ) を打つ形にした。
  rebase は remote-tracking の ref を読むので、間の fetch は ref を進めるだけになる。引数は取らない (以前は pull へ素通しした。呼び出し元は引数を渡していない)
- `tests/scripts/test_pull_main_checkout.sh` に、同じ checkout で fetch を回し続ける間に 20 回 pull するケースを足した。並べた fetch が 1 回も通らなければ赤にする (競合を作れていない緑を出さない)
- `src/pro-con/integrator-guide.md` の説明を追従させた

## 進捗

- [x] 直した (commit「fix(scripts): 本体の pull を fetch と rebase に分け、FETCH_HEAD を読み直さない (issue 1216)」)
- [x] テストを元の `pull --rebase` に戻すと 14/20 回落ちる。直した形は 20/20 回通る
- [x] 反証レビュー (opus): P1 なし。引数なしの `git rebase` は `pull --rebase` と同じ upstream・fork-point・autostash を使い、upstream が無い・detached・rebase の途中・dirty では両方とも rc≠0 (違いは先に fetch するだけ)。bin/land は rc しか見ず、引数も渡さない。採った指摘: 競合が起きたことを数えていなかった・異常終了の後始末で fetch の子が残りうる・古い説明 2 か所。残した指摘は下の「残る制約」
- [x] land して本体へ取り込んだ (2026-12-22 に、4 つの commit が origin/master と `~/dotfiles` の HEAD の両方に入っていることを確かめた)

## 残る制約

- 本体の外 (他の repo の本体の checkout) で素の `git pull` を打つと、同じ競合で止まりうる。道具で直せるのはこのスクリプトを通る経路だけ
- glogx の `u` / `p` (`src/glogx/external_commands.go` の pull) と `bin/mp` も `git pull --rebase` を lock なしで打つ。`~/dotfiles` で開いて打つと同じ文言で止まりうる (推論。再現していない)。どの repo でも使う画面の操作の挙動を変えることになるので、この issue では直していない → 1221 で直した
