# 1144 (bug): pro-con の wtclean の inBase が、patch-id の一致だけで中身が master にあると読み、worktree とブランチを消しうる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-03〜）

起票日: 2026-12-03

## 概要

`src/pro-con/wtclean/judge.go` の `inBase` は、git cherry と `patch-id --verbatim` が全部一致すれば中身が取り込む先にあると判定する。
patch-id は行番号を見ないので、同じ patch が別の場所に入った・入った後に revert された master でも一致する (bin/land の 1133 で見つけた穴と同じ形)。

## 詳細 (再現)

`TestJudgeKeepsWhenPatchMatchesButContentIsNotInBase` (`src/pro-con/wtclean/wtclean_test.go`) が修正の前の実装で次の 2 つを再現した (2026-12-03):

- 同じ 6 行の塊が 2 つある b.txt の 1 つ目の塊に 1 行足した commit。master には 2 つ目の塊に同じ行を足した commit が入った。
  git cherry は `-`、`patch-id --verbatim` も一致し、判定は「worktree とブランチを消す (中身は全部 origin/master にある)」
- master に cherry-pick された後、master で revert された commit。同じく「worktree とブランチを消す」

どちらも中身は master に無い。worktree とブランチを消すと、残るのは dangling の object だけになる (gc までに object の hash を知っている人しか戻せない)。

## 対応方針

patch が一致した後に、head を取り込む先へ `git merge-tree --write-tree` で重ね、衝突せずに木が取り込む先と変わるなら消さない (bin/land の 1133 と同じ形)。
衝突したら今までどおり patch の一致を採る。木を比べる形だけにしないのは、取り込んだ後に master が同じ行をさらに変えたものが衝突し、
正しく取り込まれたものまで残すため (judge.go の inBase のコメント。2026-09-26 の実物で 36 個中 17 個)。

残る穴: 衝突し、かつ同じ patch が別の場所にしかないものは消す側に判定されたまま。衝突したときに分岐点からの patch を数え直す bin/land の形は、
patch の一致を見る点で同じ穴を持つので、ここでは足さない。

## 関連ファイル

- `src/pro-con/wtclean/judge.go` (`inBase`) / `src/pro-con/wtclean/git.go` (`mergeChangesTree`)
- 同じ穴を閉じた先例: `bin/land` (1133)

## 進捗

- [x] 再現するテストと修正 (fix(pro-con): wtclean が patch-id の一致だけで中身が master にあると読み、worktree とブランチを消すのを止める)。
  変異で red を確認: 木の判定を外す (pc-c-001・002 を消す) / 衝突を「木が変わる」とみなす (pc-c-003 を残す)
- [x] 同じ仕組み (patch の一致で消す・取り込み済みとみなす) を src・bin・scripts・hooks で grep: wtclean と bin/land のほかに無い
- [ ] 敵対的レビュー (opus)
