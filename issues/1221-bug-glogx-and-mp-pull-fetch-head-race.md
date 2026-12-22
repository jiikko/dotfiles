# 1221 (bug): glogx の `u` / `p` と `bin/mp` の pull が、同じ checkout の別の fetch と重なると止まる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-23〜）

起票日: 2026-12-23

## 概要

issue 1216 で `scripts/pull_main_checkout.sh` だけを直した競合 (`git pull --rebase` が `.git/FETCH_HEAD` を読み直す) が、glogx の `u` / `p` と
`bin/mp` (`make pull`) に残っている。
