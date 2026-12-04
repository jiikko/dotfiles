# 1160 (feat): heredoc の区切り語が本文の中に行として現れる Bash を止める hook

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-04〜）

起票日: 2026-12-04

## 概要

Bash ツールで `cat > file <<'EOF'` のように heredoc でファイルの本文を書くとき、本文の中に区切り語だけの行 (`EOF`) があると、heredoc はそこで閉じる。
残りの本文はシェルのコマンドとして解釈され、本文に書いたコマンド例 (git commit・push など) が Bash の cwd で走りうる。
PreToolUse(Bash) の hook で、入力の字面から見つけて止める。

## 詳細

### 起源 (obaket retro 1710、2026-12-04)

- この issue の隣の dotfiles issue 1159 の本文を、`cat > $DW/issues/1159-….md <<'EOF'` で書いた。本文に、起源の Bash を写したコードブロックがあり、
  その中に `EOF` だけの行 (写した heredoc の区切り) があった
- heredoc はその行で閉じた。残りの行 (`git add $f; git commit -q -F - -- $f <<'M' …`・`git rebase …`・`git push origin HEAD:master …` を含む) は、
  Bash の cwd (obaket の本体 checkout) でシェルのコマンドとして解釈された。2 分で時間切れになったので止めた。出力は `[killed]` だけで、どの行まで走ったかは分からない
- 被害は無かった: obaket の本体 checkout の HEAD・reflog・作業ツリーは変わらず、git のプロセスも残っていない。走りえた git の行は、引数が `…` の書きかけだった。
  ファイルは 20 行で切れていたので Write で書き直した
- 本文に、実際に打てる形のコマンド例があれば、その場で走る。Bash の cwd が本体 checkout なので、並行セッションの作業に届く

### 既存の網との関係

- heredoc を解釈する hook はある (`_claude/hooks/deny-bare-tmux-kill.sh` は heredoc の本文をコマンド列として割り直して kill を探す) が、区切り語の重なりは見ない
- `~/.claude/rules/commit-with-pathspec.md` は「1 コマンドに heredoc を 2 つ書くと、片方を落としても構文エラーにならない」と書いているが、本文の中の区切り語には触れていない

## 対応方針

- `_claude/hooks/lib/hook_io.sh` の `hook_strip_heredocs` を土台にする (開きの次の行から、同じ区切り語だけの行までを落とす。7 つの hook が使っている)。
  落とした後の字面に、入力の中で heredoc の区切り語として開かれた語だけの行 (`<<-` の開きなら先頭のタブを許す) が残っていたら deny する
  (heredoc が本文の途中で閉じ、本来の閉じの行が残った印)。同じ語を開き直す普通の使い方は、開き直した分も lib が落とすので残らない。
  本文の残りに別の語の開き (起源の形では本文に写した `<<'M'`) があっても、判定は残った行だけを見るので影響しない
- deny の文で、ファイルの本文は Write で書くか、区切り語を本文に現れない語 (`MSGEOF`・`PYEOF` など) に変えるよう案内する
- 検出しない形 (lib の限界をそのまま引き継ぐ): 区切り語が `[A-Za-z_][A-Za-z0-9_]*` でない形 (`<<'MSG-EOF'`。`deny-soft-reset-to-non-ancestor.sh`・
  `deny-tmp-root-write.sh` のヘッダに同じ限界)。here-string (`<<<`) は heredoc と読まない。算術の `<<` は、後ろに閉じの行があるときだけ heredoc と読む
- 脅威モデルと検出しない形は `adversarial-review-own-safeguards.md` の §8 に沿って実装時に書く (例: 区切り語が本文に現れても、閉じた後の行が区切り語だけでない形。
  本文がたまたま区切り語の行を 1 回だけ持つ場合は、後ろの残りが空なら見つけられない)
- テストは起源の形 (本文のコードブロックに `EOF` の行があり、残りに別の語の開き `<<'M'` を含む `cat > f <<'EOF'`) が止まり、区切り語が 1 回だけの普通の heredoc と、同じ区切り語を
  別々に開き直す 2 つの heredoc (`<<'EOF'` … `EOF` … `<<'EOF'` … `EOF`) が通ることを見る

## 関連ファイル

- `_claude/hooks/lib/hook_io.sh` (`hook_strip_heredocs`)・`_claude/hooks/deny-bare-tmux-kill.sh` (heredoc の本文を割り直す別の読み方)
- `~/.claude/rules/commit-with-pathspec.md` (heredoc の注意)
- dotfiles issue 1159 (同じ retro から切り出した、書き換えと commit の並びを止める hook)
- obaket (`~/src/my-products/apps/obaket`) の retro 1710

## 進捗

- [ ] hook を書き、起源の形が止まり、普通の heredoc が通ることをテストで見る
- [ ] settings.json に配線し、検出の条件を外して壊すとテストが落ちることを確かめる
- 起票時の反証レビュー (sonnet の read-only。obaket retro 1710・1159 と一緒に 1 本): 検出の条件の「新しい開きを挟まずに」が、起源の形 (残りに別の語の開きがある) で素通りしうる指摘と、lib `hook_strip_heredocs` を土台にできる・区切り語の形の限界・`<<-`・`<<<`・算術の扱いの指摘を直した。同じ語を開き直す普通の使い方が止まらないことは反証されなかった
