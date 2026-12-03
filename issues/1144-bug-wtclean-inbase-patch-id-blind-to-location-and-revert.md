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

木の比較だけでは足りない: 実物の取り込み済みのブランチ 150 本を今の origin/master に重ねると、150 本とも衝突した (反証レビューが 2026-12-03 に測定)。
master が同じファイルを触り続けるので、取り込んでから日が経つと木の判定は効かず、revert された後に近くの行が編集されたものも patch の一致で消していた。
そこで patch の比較に、head の commit を逆向きにした patch-id (git log -R) が取り込む先の側にあるかを足す。あれば「戻す commit がある」として消さない
(revert は元の patch の逆向き。`-R` は見出しの a/ b/ も入れ替えるので、`--src-prefix=b/ --dst-prefix=a/` で順向きと同じ見出しに揃える。揃えないと patch-id が一致しない)。
戻す側の比較は文脈の行を含めない (`-U0`)。取り込んだ後・戻す前に master が文脈の行を変えると、本物の `git revert` でも patch の文脈が元の逆向きと違い、一致しない。

残る穴 (消す側に判定されたまま):
- 衝突し、かつ同じ patch が別の場所にしかないもの。衝突したときに分岐点からの patch を数え直す bin/land の形は、patch の一致を見る点で同じ穴を持つので足さない
- `.gitattributes` に merge driver (`merge=ours` など) を書いた repo。merge-tree が driver に従い、別の場所に入った形でも木が変わらない。dotfiles の .gitattributes には merge= の行が無く、core.attributesFile も無い (2026-12-03)
- 手で書き戻した revert (逆向きの patch と空白・変えた行が違う形) と、複数の commit を 1 つにまとめた revert (`git revert -n A B` の後に 1 つの commit)。patch-id は commit 単位なので、どの逆向きとも一致しない

残しすぎる側: head の中で自分を戻した commit と、戻した後にもう一度入れた (revert の revert) もの、同じファイルから同じ行を消した無関係な commit がある (`-U0` なので文脈を見ない) ものは「戻す commit がある」で残す。実物の 196 本 (worktree-pc-* と refs/pro-con/removed/*) では
新しく残すものは 0 本・エラー 0 本で、「消してよい」の判定は 152 本のまま (2026-12-03。`inBase` を直接呼ぶ使い捨てのテストで測定。`-U0` を足した後も同じ)。
所要は 196 本で 436 秒 → 780 秒 (`-U0` の patch-id を 2 回足したため。1 本あたり約 4 秒。`pro-con worktree clean` が一度に見るのは閉じたカードの worktree だけなので、ふだんは数本)

## 関連ファイル

- `src/pro-con/wtclean/judge.go` (`inBase`) / `src/pro-con/wtclean/git.go` (`mergeChangesTree`)
- 同じ穴を閉じた先例: `bin/land` (1133)

## 進捗

- [x] 再現するテストと修正 (fix(pro-con): wtclean が patch-id の一致だけで中身が master にあると読み、worktree とブランチを消すのを止める)。
  変異で red を確認: 木の判定を外す (pc-c-001・002 を消す) / 衝突を「木が変わる」とみなす (pc-c-003 を残す)
- [x] 同じ仕組み (patch の一致で消す・取り込み済みとみなす) を src・bin・scripts・hooks で grep: wtclean と bin/land のほかに無い
- [x] 敵対的レビュー (opus) 1 周目: 指摘 5 件 → 直した 4 件 / 記録 1 件
  - P2-1 revert の後に近くの行を master が変える・P2-2 2 本のうち後の 1 本だけ revert・P3-1 既存のファイルへの変更の revert の後にファイルを消す:
    どれも衝突して patch の一致に戻り、消していた (修正の前からある)。戻す commit (逆向きの patch-id) を見る判定を足した (fix(pro-con): wtclean が戻された commit を patch の一致で消さない)
  - P3-3 merge-tree が失敗した経路をテストが守っていない: 歴史の繋がらない取り込む先 (merge-tree が rc=128) で「比較に失敗した」になるテストを足した
  - P3-2 merge driver の repo (記録): 上の「残る穴」
  - 変異で red を確認: 逆向きの見出しを揃えない (pc-c-004 を消す) / 戻す commit の判定を外す (pc-c-005 を消す) / merge-tree の err を捨てる (比較に失敗しない)
- [x] 敵対的レビュー 2 周目 (opus): 指摘 3 件 → 直した 1 件 / 記録 2 件
  - P2-1 取り込んだ後・revert の前に master が文脈の行を変えると、git revert でも戻す commit と見なさず消す: 戻す側の比較を -U0 にした (pc-c-007)
  - P3-1 まとめた revert・P3-2 issue の「手で書き戻した」が狭い: 上の「残る穴」に書き足した
  - 逆向きの patch-id はファイルの追加・削除・mode・binary・改行の無い末尾・複数ファイルで revert と一致した (反証レビューが確認)。時間切れは inBase の err から「比較に失敗した」で消さない側に倒れる
  - 変異で red を確認: 戻す側の比較の片方から -U0 を外す / 見出しの揃えを外す。両方から -U0 を外した形 (修正の前) は pc-c-007 だけが落ちる
