# 1142 (retro): issue_done の走査の変更と、残骸を作る不具合の再現で踏んだこと

起票日: 2026-12-03

## 概要

2026-12-02〜03 のセッションの振り返り。1132 (issue_done の grep が FIFO で止まる) の残りの確認、
1141 (issue_done の参照探しが ignore された dir まで歩いて遅い) の起票と対応、1129 (HOME を差し替えるテストが
go の module cache を $TMPDIR に残す) を fable のサブエージェントに任せた分、その後片付けを扱った。

## どこで踏んだか

### 1. スクリプトの所要を、Claude Code の Bash の grep (ugrep の関数) で測った

1141 の before を手で測ったとき、元の走査が 0.35 秒と出た。Bash ツールの `grep` は ugrep の関数で、
`scripts/issue_done.sh` の中で動くのは `/usr/bin/grep`。測り直すと 32 秒 → 3.7 秒だった。
数えるときの同じ罠は `tests/CLAUDE.md` に書いてあったが、所要には触れていなかった。

- 却下 (新しい rule にしない): 「測る前に今走っている実体を確かめる」は `instrument-before-second-fix.md` (バイナリ・パッケージを直接測るときは
  `which -a` / `--version` で実体を確かめる) に既にあり、適用し損ねた (3 と同じ形)。`tests/CLAUDE.md` の既存の ugrep の行に、所要も違うことだけ足した (済)

### 2. `set -e` の下で、関数の最後の行を `[ … ] && printf` で書いた

1141 の 1 周目の直しで足した `scan_list_files` が `[ -f ] && [ ! -L ] && printf` で終わり、一覧の最後の行が
通常ファイルでないと rc=1 で返った。`< <(…)` の中は set -e を引き継ぐので、そこで止まって issues/ の find まで届かなかった。
2 周目の反証レビューが見つけた。テストの fixture の一覧の最後が通常ファイルだったので、テストは緑だった。

- 提案 (一般形): set -e の下の関数は最後の行を `&&` の列で終えない。ループの最後の要素でだけ偽になる形は、最後の要素を偽にする fixture を置く。
  切り出し先: `_claude/rules-checklists/adversarial-review-own-safeguards.md` の trap / cleanup の項に追記 (済。起動時には読まれない置き場なので上限に掛からない)
- lint にする案は却下: `scripts` `bin` `tests` の `set -e` を持つ `.sh` で、`&&` を含む行の直後が `}` だけの行になる箇所を awk で数えると 12 件
  (2026-12-03。全部 tests/ の下)。どれも真偽を返す述語の関数か、失敗で止まってよい行だった。字句で区別できず、誤検出だけになる

### 3. 走査の母集合を find から git ls-files に替えたとき、旧い母集合にあって新しい方に無い形を先に挙げなかった

外側の repo の ignore された dir では一覧が空になる・未追跡の FIFO は一覧に出ない・一覧の側に canary が無い、を 1 周目の反証レビューで指摘された。
`list-masked-failure-modes-before-removing-guard.md` の「分類・判定の述語を置き換える・狭めるとき」がこの形を既に求めていて、適用し損ねた。

- 却下 (新しい rule にしない): 既存の rule に書いてある。足しても同じ所で読み落とす

### 4. 残骸を作る不具合の再現を任せたら、再現の run が $TMPDIR の直下に残骸を作った

1129 の再現で、テスト自身の `mktemp -d` が `$TMPDIR` の直下に dir を作り、読み取り専用の module cache ごと残った (5.7M)。
エージェントへの指示には実験の dir の置き場 (`tmp/1129-modcache-20261203/`) を書いていたが、テストの中の `mktemp -d` には届かない。
「自分が作ったものは消す」とも書いたが、`$TMPDIR` の直下を消す操作は hook が止め、`tmpclean` も 1 日未満は候補にしないので、
ユーザーが `!` で消すことになった。

- 却下: 「再現の run の `TMPDIR` を実験の dir に向ける」を rule に足したが、反証レビューで取り消した。この macOS では引数の無い `mktemp -d` は
  `TMPDIR` を見ない (1129 の本文の実測。confstr の `_CS_DARWIN_USER_TEMP_DIR` が先に使われる)。残骸を作った `tests/tmux/test_tmux.sh` も引数の無い
  `mktemp -d` なので、向けても防げない。再現の残骸は避けられず、`tmpclean` の 1 日を待つかユーザーが消すしかない。
  指示の側の誤りは「自分が作ったものは消す」と hook が止める操作を頼んだことで、`subagent-model-tiering.md` の「制約が正道と衝突する経路を
  1 つ想像する」に既にある
- 未確認: `tests/tmux/lib/isolate_env.sh` の冒頭のコメント「テストが起動する repo のスクリプトの `mktemp` は `${TMPDIR:-/tmp}` 配下へ落ちる」は、
  テンプレートを渡す `mktemp` についてだけ正しい。引数の無い `mktemp` を使うスクリプトが TMPDIR の隔離をすり抜けるかは調べていない

## 残り

なし (2 の checklist と 1 の `tests/CLAUDE.md` は直した。1・3・4 の rule 化と 2 の lint は却下。4 の `isolate_env.sh` のコメントは未確認として記録だけ)。
