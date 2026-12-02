# 1144 (bug): pro-con の wtclean の inBase が、patch-id の一致だけで中身が master にあると読み、worktree とブランチを消しうる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-03〜）

起票日: 2026-12-03

## 概要

`src/pro-con/wtclean/judge.go` の `inBase` は、git cherry と `patch-id --verbatim` が全部一致すれば中身が取り込む先にあると判定する。
patch-id は行番号を見ないので、同じ patch が別の場所に入った・入った後に revert された master でも一致する (bin/land の 1133 で見つけた穴と同じ形)。本文は検証の後に書く。
