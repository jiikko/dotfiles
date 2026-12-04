#!/usr/bin/env bash
#
# PreToolUse(Bash) フック: heredoc の本文の途中に区切り語だけの行があって heredoc がそこで閉じ、残りの本文がシェルのコマンドとして走る
# Bash を deny する。
#
# なぜ: `cat > f <<'EOF'` でファイルを書くとき、本文 (写したコマンド例のコードブロックなど) に `EOF` だけの行があると、heredoc はそこで
# 閉じる。残りの行は Bash の cwd (本体 checkout のことが多い) でコマンドとして解釈され、本文に書いた git commit / push の例が走りうる。
# 構文エラーにならないので、走った後にしか気づけない。
#
# 脅威モデル: 悪意のある入力ではなく、エージェントが書いた本文がたまたま区切り語の行を含む事故。字面で決まる形だけを見る。
#
# 判定: hook_strip_heredocs (lib/hook_io.sh) が heredoc の本文を落とした後に残る行のうち、それより前の残る行で開かれた区切り語だけの行
# (<<- の開きなら先頭のタブを許す) があれば deny する (hook_heredoc_stray_closers)。本来の閉じの行が、早く閉じた heredoc の後ろに残った印。
# 同じ語を別々に開き直す heredoc は、開き直した分も落ちるので止めない。
#
# lib は bash の構文を解かず、行ごとに最初の `<<WORD` を開きと読む。そのため次を見誤る。どれも直さない: 直すには引用符・コメント・
# `$(…)` の入れ子を解く構文の読み手が要り (`"$(cat <<'EOF'` は二重引用符の中でも本物の heredoc)、同じ lib を使う 7 本の hook の読み方も
# 変わる。誤って止めても Write で書けば通る。再提起するなら、エージェントが実際に打った Bash でこの形が止まった・すり抜けた例を添える。
# 検出しないもの (bash では早く閉じて残りが走るのに通す):
#   - 区切り語が [A-Za-z_][A-Za-z0-9_]* でない形 (`<<'MSG-EOF'`)・語の途中に引用符がある形 (`<<"E"OF`。lib は E と読む)
#   - 1 行の 2 つ目以降の開き。同じ行の前に heredoc でない `<<` (`$((1<<n))`・`(( m = 1 << s ))`・`'<<X'`) があると、後ろの本物の開きを読まない
#   - 開きより前の行の、heredoc でない `<<WORD` (コメント・引用符・grep のパターンの中) が、後ろの行を本文として飲み込む形
#   - 早く閉じた後の残りに同じ語の開きがあり、それが本来の閉じの行を自分の閉じとして使う形 (本文に `x <<'EOF'` / `EOF` / `y <<'EOF'` を
#     写したとき。行が余らないので見つからない)
#   - 本来の閉じの行を書き忘れた形 (早く閉じた後に区切り語の行が残らない)
#   - 閉じの行の字面が区切り語と完全には一致しない形: CRLF の改行 (bash は `EOF\r` を語と読む)・`$(…)` の中の `EOF)` (bash はそこで閉じる)
#   - here-string (`<<<`) は heredoc と読まない
# 誤って止めうるもの (bash では正しく走るのに止める):
#   - 開きより前の行の、heredoc でない `<<WORD` (コメント・引用符・grep のパターン) が、別の語の heredoc の本文の中の WORD の行まで飲み込み、
#     その本文に WORD の行がもう 1 つあるとき (この不具合を説明する文書を、別の区切り語の heredoc で書くときに起きうる)
#   - 1 行に同じ語の開きが 2 つある形 (`cat <<EOF > a; cat <<EOF > b`)・語の形が lib の外の区切り語 (`<<'MD-END'`) の本文に、前に開いた語の行があるとき
#   - 閉じた語を開き直す行の前に heredoc でない `<<X` (`grep -c '<<X' a && cat > b <<'EOF'`) があり、開き直しを読まないとき
#   - heredoc の外の複数行の引用符の文字列 (`-m "…"` など) に、前で開いた区切り語だけの行 (<<- の語ならタブ付きも) があるとき
#
# 入力: PreToolUse の hook JSON (stdin)。出力: 違反時のみ permissionDecision=deny の JSON。それ以外は無出力 exit 0 (fail-open)。
set -uo pipefail
unset CDPATH

here=$(dirname "$0")
# shellcheck source=_claude/hooks/lib/hook_io.sh
. "$here/lib/hook_io.sh" 2>/dev/null || exit 0
hook_read_bash_command || exit 0
case "$HOOK_CMD" in *'<<'*) ;; *) exit 0 ;; esac

# head に通さない: pipefail の下で awk が SIGPIPE で落ちると rc≠0 になり、止めるべき入力を fail-open で通す
stray=$(hook_heredoc_stray_closers "$HOOK_CMD" 2>/dev/null) || exit 0
[ -n "$stray" ] || exit 0
IFS=$'\t' read -r at word closed <<<"${stray%%$'\n'*}"
hook_deny "heredoc の区切り語「${word}」だけの行が、heredoc の本文の途中 (コマンドの ${closed} 行目) にもあります。heredoc はそこで閉じ、その後ろの行 (本来の閉じのつもりの ${at} 行目まで) は本文でなくシェルのコマンドとして読まれます (本文に写した git commit / push の例も走ります)。ファイルの本文は Write で書くか、区切り語を本文に現れない語 (MSGEOF・PYEOF など) に変えてください (issue 1160)"
