# 1169 (bug): test-instruction-budget が master で赤い (他の repo の層が OTHER_REPO_RESERVE を 296 字超える)

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-06〜）

起票日: 2026-12-06

## 概要

`make test-instruction-budget` (`scripts/check_instruction_budget.sh`) が master (8de823f76) で rc=2 になる:
`✗ 他の repo の層が定数 OTHER_REPO_RESERVE を 296 字超えている。そのセッションは global 層 110992 字と合わせて 150288 字になる`。
この検査は手元の他の repo の指示ファイルも数えるので、dotfiles の commit と関係なく赤くなる。make test が赤いままになり、bin/land の照合が通らない。

## 対応方針

メッセージの案内どおり、重い repo を縮めるか、定数を上げて global 層を縮める (issue 1044 の続き)。どの repo が超えたかを検査の出力で確かめてから決める。
