# 1250 (chore): 予算検査が、obaket の層が定数を 24 字超えたために手元で赤くなる

起票日: 2026-12-31

## 概要

`make test-instruction-budget` が master の木でも rc=2 で落ちる (2026-12-31 に本体の checkout で確かめた)。
最も重い他の repo の層は jiikko/obaket:macOS の 42,024 字で、`scripts/check_instruction_budget.sh` の `OTHER_REPO_RESERVE=42000` を 24 字超えている。
global 層 107,804 字と足しても 149,828 字で、上限の 150,000 字は超えていない。
CI は他の repo を測らないので緑のまま。手元の `make test-unit` は、`test-lint` を通る変更ならどのセッションでも赤くなる。

## 対応方針 (どちらか)

1. obaket の側の指示ファイルを 24 字以上縮める。dotfiles は変えない
2. 定数を 42,100 に上げる。global 層の上限は 107,900 字になり、今の 107,804 字は収まるが、rule を足せる残りは 96 字になる

前例は 1044 (vlc の層が定数を超えていた)。

## 結果 (2026-12-31)

1 で直した。その repo の側で、同じ内容がほかの文書か道具の `--help` にもある文を外し、その層は 41,930 字になった。
`make test-instruction-budget` は rc=0 (global 層 107,855 字・dotfiles のセッション 125,053 字)。定数は変えていない。
