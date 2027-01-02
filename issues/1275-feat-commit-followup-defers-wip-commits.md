# 1275 (feat): commit-followup-check が、後でまとめる途中の commit を後回しにし、まとめた commit で 1 回だけ求める

起票日: 2027-01-02

## 概要

Stop hook `commit-followup-check` は、このセッションの commit のたびに commit の後の段 (見直し・レビュー・rule の候補探し) を求める。
後で 1 本にまとめる前提の途中の commit (件名が `WIP:` で始まるもの) では求めず、まとめた commit で 1 回だけ求める形にする (retro 1266 の提案 D。ユーザーが 2027-01-02 に採ると決めた)。
番号を取るための骨組みで、本文は反証レビューの後に入れる。
