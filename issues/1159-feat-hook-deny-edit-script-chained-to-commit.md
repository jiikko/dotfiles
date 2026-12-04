# 1159 (feat): ファイルを書き換えるスクリプトの後ろに、成否を見ずに git commit / push を並べた Bash を止める hook

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-04〜）

起票日: 2026-12-04

## 概要

1 本の Bash の中で、ファイルを書き換えるスクリプト (python の置換など) の後ろに `;` か改行で `git commit` / `git push` を並べると、
スクリプトが途中で止まっても commit と push が走る。書き換えの前の中身が、検証もレビューもされないまま push される。
規範 (`_claude/rules/verify-execution-not-just-exit-code.md` の「検証の手順は `&&` で繋ぎ、`;` で繋がない」) はあるが、長いワンライナーの中で守れなかった。
PreToolUse(Bash) の hook で止める。

## 詳細

### 起源 (obaket retro 1710、2026-12-04)

obaket の issue 1707 の本文に反証レビューの訂正を当てる Bash が、次の並びだった (要約):

1. `python3 - "$f"` に heredoc で置換のスクリプトを渡す。置換の前に `assert s.count(old) == 1` を置いていた
2. 改行の後に `grep …; git add $f; git commit -q -F - -- $f <<'M' && git log --oneline -1`
3. 改行の後に、`git fetch` → `git rebase` → `git push origin HEAD:master` を 3 回まで繰り返す for

置換の 1 つが一致せず、assert で python が止まった。後ろの行は改行と `;` でつながっていたので git add・commit・push が走った。本文は反証レビューの前に
worktree に書いたまま commit していなかったので、`git add` がそれを拾い、**反証レビューの訂正を当てる前の本文が origin の master に載った** (obaket の commit
「issue(1707): pCloud のクイック検索の resolver のテストの flaky の本文を書く」) (同じ日に訂正の commit を push して直した)。obaket の rule
`verify-mechanical-edits-applied.md` が勧める assert は、失敗したときに後ろのコマンドを止めなければ、何も防がない。

### `set -e` は逃げ道にならない (2026-12-04 に実測)

Claude Code の Bash ツールに直接打ったコマンドでは、`set -e` を書いても失敗で止まらない。

| 打ったもの | 結果 |
|---|---|
| `set -e; false; echo after` | `after` が出る。`set -o` では errexit が on |
| `set -e`・`false`・`echo after` を改行で並べる | `after` が出る |
| `bash -c 'set -e; false; echo after'` | `after` は出ず rc=1 |

シェルは `CLAUDE_CODE_SHELL` の `/opt/homebrew/bin/bash` (5.3.9)。errexit が on のまま無視されるので、ツールが打ったコマンドを条件の文脈
(POSIX が errexit を無視する文脈。`_claude/rules-rationale/shell-errexit-off-in-conditions.md`) で走らせていると読める (ツールの実装は見ていない)。
同じ日に obaket で `set -e` を先頭に書いた Bash でも、`git push` が rc=1 で落ちた後に後ろの `echo` が走った。
**hook は `set -e` を「成否を見ている形」として通さない**。

### 既存の網との関係

- `_claude/hooks/deny-piped-push-then-destroy.sh` の形 2 は、検査の語 (`lib/check_cmd_vocab.sh`) の出力をパイプに通したまま `&&` で commit / push へ繋ぐ形を止める。
  「検査と commit を `;` で繋いだ形 (成否で止める意図が無い)」は、検出しない形としてヘッダに明記されている。この issue の形は、検査ではなく書き換えのスクリプトを、
  `;` と改行で commit / push に繋いだもの。今はどの hook も止めない

## 対応方針

- PreToolUse(Bash) で、heredoc の本文を落とした字面の上で次の並びを deny する:
  1. ファイルを書き換える命令: `python`/`python3`/`perl`/`ruby`/`node` が標準入力 (`-`・heredoc) か `-e` / `-c` から読む形、`sed -i`、`perl -pi`、`git apply`、`patch`
  2. 1 の文が `;` か改行で終わり (1 の直後が `&&` / `||` でない)、その後ろのどこかに `git [オプション…] commit` か `git [オプション…] push` がある
     (起源の形では、間に `grep …; git add …` が挟まる)
- 通す形: 1 の直後に `|| exit …` / `|| { …; exit …; }` / `&&` がある。`set -e` / `set -o errexit` は通す理由にしない (上の実測)
- 誤検出として受け入れるもの: 読むだけのスクリプト (`python3 -c 'print(…)'` で確かめてから commit する等) も 1 に当たる。直し方 (`|| exit 1` を付ける・呼び出しを分ける) が
  安いので許す。検出しない形: `tee`・`cp`・`mv`・リダイレクト (`>`) での書き換え (書き換えの語として広すぎ、普通の作業を止めすぎる)
- deny の文で、`|| exit 1` を付けるか、書き換えと commit を別の Bash 呼び出しに分けるかを案内する
- 既存の `deny-piped-push-then-destroy.sh` に形 3 として足すか、別の hook にするかは実装で決める (既存の hook はファイル名を変えられない事情がヘッダにある)。
  足すなら、ヘッダの「検出しない形」の `;` の行を書き換える
- 脅威モデルと検出しない形は `adversarial-review-own-safeguards.md` の §8 に沿って実装時に書く (例: 変数・関数・スクリプトの中の commit、書き換えと commit を別の呼び出しに分けた形)
- テストは起源の形 (python の heredoc → 改行 → `git add; git commit`) を fixture にし、`|| exit 1` を付けた形が通ることも見る。誤検出で通常の作業が止まらないか
  (書き換えのスクリプトだけの Bash・commit だけの Bash が通るか) も見る

## 関連ファイル

- `_claude/hooks/deny-piped-push-then-destroy.sh`・`_claude/hooks/lib/check_cmd_vocab.sh`
- `_claude/rules/verify-execution-not-just-exit-code.md` (「成否で後段を走らせる `&&` のつなぎ」「検証の手順は `&&` で繋ぎ」)
- `_claude/rules/shell-errexit-off-in-conditions.md` とその rationale
- obaket (`~/src/my-products/apps/obaket`) の issue 1707・retro 1710・`.claude/rules/verify-mechanical-edits-applied.md`

## 進捗

- [ ] hook を書き、起源の形が止まり、`|| exit 1` の形が通ることをテストで見る
- [ ] settings.json に配線し、検出の条件を外して壊すとテストが落ちることを確かめる
- 起票時の反証レビュー (sonnet の read-only。obaket retro 1710・1160 と一緒に 1 本): 「1 の直後」だと起源の形 (間に `grep; git add` が挟まる) が当たらない指摘と、命令の一覧の誤検出・素通りの指摘を直した。「訂正前の本文が載った」の裏が取れない指摘は読み違い (commit していなかった本文を `git add` が拾った) で、経路を書き足した
