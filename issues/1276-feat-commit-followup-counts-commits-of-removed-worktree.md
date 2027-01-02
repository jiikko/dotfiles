# 1276 (feat): commit-followup-check が、統合で消えた worktree の commit も数える (「検出しないもの」の見直し)

起票日: 2027-01-02

## 概要

Stop hook `commit-followup-check` は、worktree で出力を log に落として作った commit を、同じターンの `bin/land` が worktree を消した後では見つけられないことがある。受け入れ済みのこの形を見直す提案。
番号を取るための骨組みで、本文は反証レビューの後に入れる。
