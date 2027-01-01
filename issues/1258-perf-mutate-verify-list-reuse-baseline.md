# 1258 (perf): mutate-verify-list が、同じ defaults の baseline を 1 回だけ測って使い回す

起票日: 2027-01-01

## 概要

`mutate-verify-list` は 1 本ごとに、壊す前の緑 (baseline) を測り直す。同じ `defaults` の間は 1 回で済ませる案 (retro 1254 の提案 3。本文は反証レビューの後に入れる)。
