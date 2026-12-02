# 1141 (perf): issue_done.sh の参照探しが ignore された dir (node_modules など) まで歩いて遅い

起票日: 2026-12-02

## 概要

`scripts/issue_done.sh` の `scan_candidates` が repo の木を全部歩くので、node_modules の大きい repo では 1 回の走査に 35 秒かかる (本文は後で書く)。
