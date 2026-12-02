# 1130 (docs): 常時読み込みの global 層が上限まで残り 21 字しかない

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-02〜）

起票日: 2026-12-02

## 概要

`scripts/check_instruction_budget.sh` の global 層が 110,979 / 111,000 字。rule を 1 行足すと CI が赤くなるので、claude-md-compact で縮めて余裕を作る。
