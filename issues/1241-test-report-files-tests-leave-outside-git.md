# 1241 (test): 検査が git の外に残したファイルを、名指しで知らせる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-29〜）

起票日: 2026-12-29

## 概要

検査 (テスト・構文の確認・lint・計測) が、手元のキャッシュ・記録・設定の置き場へ書いても、今はどこにも出ない。
`git status` は repo の外を見ず、`make test` の前後で比べる指紋 (`scripts/tree_fingerprint.sh`) も作業ツリーだけを見る。
検査を走らせた前後で、git の外に増えた・変わったファイルを数え、path を出して知らせる。

## 起きたこと

- `tests/nvim` の 21 本のうち 19 本が、手元の nvim の undo と Lua のキャッシュに書き続けていた。元のファイルの無いキャッシュが 26,467 個になっていて、別の作業の中で見つかった
  ([1237](done/1237-retro-nvim-input-gone-sources-2026-12-28.md) の 2)
- 19 本を直し、分かれているかを見るテスト (`tests/nvim/test_sandbox.sh`) を置いた後も、`make test-syntax` (`scripts/check_syntax.zsh`) が書いていた。
  直す対象を検査の一覧から数えたので、一覧の外の入口が漏れた。同じスクリプトは、前にも手元の `~/.cache/tt-restore-trigger.log` に書いていた ([011](done/011-research-tmux-config-audit-2026-07-10.md) の 5)
- `$TMPDIR` に、`tmp.*` が 2,935 件と、Go のテストの dir が約 1,450 件溜まっていた。その翌日に増えた `tmp.*` 229 件を中身で分けると、198 件が `bin/ja-textlint`、26 件がテストだった
  ([1129](done/1129-bug-tmpdir-leaks-from-ja-textlint-and-tests.md))
- `/private/tmp/tmux-<uid>/` に、テストが残した tmux の socket が溜まっていた ([189](done/189-bug-schedkeys-state-dir-shared-across-servers.md)・[304](done/304-human-approve-reaping-6-orphan-tmux-test-servers.md))

## 対応方針

- 検査の一覧からではなく、増えたファイルから数える
- 見る置き場は、`~/.cache`・`~/.config`・`~/.local`・`~/Library`・ホームの直下・`$TMPDIR` の直下・`/private/tmp`
- 前後で、path・大きさ・更新時刻の一覧を比べる。個数だけでは、上書きが出ない
- まず CI の Tests (`.github/workflows/tests.yml` の 4 つの組) で、`Run dotfiles test suite` の前後に入れる。Go のテスト (`_go-project.yml`)・lint (`lint.yml`)・計測 (`bench.yml`) は別の workflow で走るので、出方を見てから同じ段を足す
- CI の runner でも macOS の常駐がファイルを書く。検査を挟まない前後を 1 回数え、`~/Library` を見るかを決める (runner での数は未確認)
- 手元でも、`~/Library` を除けば数えられる見込み。検査を回していない 10 分の間に変わったファイルは、`~/Library` が (Go のキャッシュを除いて) 256 個、`~/.cache`・`~/.config`・`~/.local` が合わせて 9 個だった。
  9 個は全部、Claude Code の hook と道具の記録。全部を数える時間は、`~/Library` (約 102 万個) が 25 秒、残りの 3 つ (約 12 万個) が 2 秒 (どれも 2026-12-29 に 1 回ずつ)
- 書いてよいものは、理由つきの一覧で除く。テストの失敗の記録 (`~/.cache/dotfiles-test-fails/`)・Go のビルドとモジュールのキャッシュ・lint のキャッシュが入る
- 最初は知らせるだけにして、出たものを直すか一覧に足す。0 件になってから、赤にするかを決める

検出しない形:

- どのテストが書いたか (テストは並べて走るので、出せるのは path だけ)
- CI で飛ばすテスト (本物の環境が要るもの) と、手元にだけある設定やプラグインがあるときにだけ書くもの

## 受け入れ条件

- [ ] `~/.cache` へ 1 つファイルを書くテストをわざと足すと、その path が CI の出力に出る (確かめたら外す)。既に在るファイルへの上書きも出る
- [ ] 置き場ごとに、数えたファイルの数を出す。在るはずの置き場が 0 個か、読めなければ失敗にする (「見ていない」と「増えていない」を分ける)
- [ ] 除く一覧の行ごとに理由がある
- [ ] 1 回目に出たものを全部、直すか一覧に足す
- [ ] Go のテスト・lint・計測の workflow にも入れるか、入れない理由をここに書く
