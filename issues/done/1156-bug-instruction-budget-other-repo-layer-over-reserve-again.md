# 1156 (bug): 他の repo の層が OTHER_REPO_RESERVE を再び超え、root の make test が赤のまま (1044 の再発)

起票日: 2026-12-04

## 概要

`make test-instruction-budget` (root の `make test` の `test-lint` の中) が、手元で次のように落ちる (2026-12-04 に実測):

```
他の repo の層: 最大 39007 字 (jiikko/dropbox-multi-video-player-electron:. (jiikko/my-products の apps/dropbox-multi-video-player-electron)。定数 39000)
✗ 他の repo の層が定数 OTHER_REPO_RESERVE を 7 字超えている。そのセッションは global 層 110981 字と合わせて 149988 字になる。
```

dotfiles の木は関係なく、dropbox-multi-video-player-electron の指示ファイルの伸びで赤になった。同じ形を 1044 で一度直して done にしている。

## 詳細

- 他の repo の層の上位 (2026-12-04 の `make test-instruction-budget` の出力): dropbox-multi-video-player-electron 39,007 / obaket の macOS 38,601 / obaket 32,807 / vlc-multi-video-player 31,572 / ThumbnailThumb 28,156。
  obaket の macOS も定数まで 399 字しかない
- dropbox の 2026-12-03 の変更: CLAUDE.md が 5 回 (`0dc18b80`・`37d2c016`・`1ecfb214`・`edaa9113`・`29498901`)、`.claude/` が 4 回 (`37d2c016`・`65ade07b`・`7580e2de`・`5d8d68c4`)
  (`gh api 'repos/jiikko/dropbox-multi-video-player-electron/commits?path=<path>&since=2026-12-03T00:00:00Z&until=2026-12-04T00:00:00Z'`)。層は両方を数える。どの commit で 39,000 を超えたかは測っていない
- global 層は 110,981 字で、上限 111,000 (= 150,000 − 39,000) まで 19 字
- 赤の影響: root の `make test` が緑で終わらないので、`scripts/verified_trees.sh` に緑の記録が書かれない。`bin/land` は「最後に緑で終わった検査が見ていない」で止まり、
  どのセッションも、検査が壊れたときの口の `--untested '<理由>'` で通すことになる (retro 1155 の踏んだ所 4。issue 1145 と 1150 の land は 3 回とも `--untested` だった)。
  `INSTRUCTION_BUDGET_REPOS=off` で他の repo を測らずに緑にもできるが、テスト用の口なので使わない
- CI では他の repo を測らない (`scripts/check_instruction_budget.sh` の「CI では測らない」の行) ので、CI の Lint は緑のまま。赤は手元の `make test` にだけ出る

## 対応方針 (案。どれを採るかはユーザーが決める)

1. **dropbox の指示ファイルを縮める** (1044 の方針 2 と同じで、1044 では vlc と dropbox に当てた。claude-md-compact で規範を残して実例・重複を外へ移す)。my-products の作業で、dotfiles の変更ではない。
   1044 で一度当てて CLAUDE.md を 27,687 → 21,314 字にしたが、umbrella を足した層は 1 か月足らずで 39,000 を超えた
   (`scripts/measure_repo_instruction_layers.py` は umbrella の層を足して数える。dropbox と umbrella のどちらがどれだけ伸びたかは測っていない)
2. **定数を上げて global 層を縮める** (1044 の方針 1 の形)。たとえば定数を 40,000 にするなら、global 層を 110,000 以下へ 981 字以上縮める (claude-md-compact)。
   他の repo が伸びるたびに同じ判断を繰り返すことになる
3. 1 と 2 を両方当てる (dropbox を縮めて余裕を作り、定数にも余裕を持たせる)

## 関連ファイル

- `scripts/check_instruction_budget.sh` (`OTHER_REPO_RESERVE`)
- [issue 1044](1044-chore-instruction-budget-other-repo-reserve-underestimated.md)
- [retro 1155](1155-retro-deny-edit-hook-and-tmux-audit-session-2026-12-04.md)

## 進捗

- [x] 反証レビュー (opus 1 体。retro 1155 と一緒に。12-03 の変更の数え違い (CLAUDE.md は 5 回・`.claude/` も 4 回)・`INSTRUCTION_BUDGET_REPOS=off` の口・対応方針の前置きの誤りを直した)
- [x] 方針を決める (ユーザー): 2026-12-04 に方針 1 (dropbox の指示ファイルを縮める) を選んだ。dotfiles の定数は変えない
- [x] retro 1155 は提案 1〜5 を当て終えて 2026-12-04 に done へ移した。この issue は残りの 1 項 (下) のために open のまま
- 2026-12-05 の実測 (`make test-instruction-budget`): 赤のまま。他の repo の層の最大は dropbox-multi-video-player-electron の 39,007 字で変わらず (定数を 7 字超過)、obaket の macOS は 38,835 字 (定数まで 165 字)。
  global 層は 110,992 字で、上限 111,000 まで 8 字。この日の checklist への追記 (commit「変異を何本当てるか・測定の使い回しを checklist に足す」) も `bin/land --untested` で通した
  (理由にこの issue でなく done の 1044 を書いた。書く番号は 1156)
- [x] dropbox-multi-video-player-electron の指示ファイルを claude-md-compact で縮め、`make test-instruction-budget` が緑になることを確かめる (my-products の作業)
  - 2026-12-05 に縮めた (dropbox の commit「docs: move tool examples and mechanics out of CLAUDE.md into docs/DEV_TOOLS.md」。umbrella の参照も上げて push 済み)。
    repo 直下の CLAUDE.md が 22,307 → 20,293 字、umbrella を足した層が 39,007 → 36,993 字 (`scripts/measure_repo_instruction_layers.py`)。定数 39,000 まで 2,007 字。umbrella の指示ファイルは変えていない
  - 移したもの: 「主要コマンド」の例と仕組みの説明 (ログの分類の例・dev のトーストの印・統合ログを書く経路・dev-fg-loop とスタブの詳細・app-cdp のコマンド例) と、クリーンアップ機構の 3 行の要約。
    移し先は dropbox の `docs/DEV_TOOLS.md` (起動時に読まれない)。関門 (`fidelity.py`) は消えた部品 0 件。反証レビュー (opus 1 体) が挙げた、言い換えで落ちた条件・手順 4 件は CLAUDE.md に戻した
  - `make test-instruction-budget` は rc=0 (2026-12-05)。他の repo の層の最大は obaket の macOS の 38,835 字に替わった (定数まで 165 字)。global 層は 110,992 字のまま (上限まで 8 字)
  - 残り: obaket の macOS の層と global 層は余裕が小さく、どちらかが伸びると同じ赤になる。この issue の範囲 (dropbox を縮める) の外なので、ここでは扱っていない
