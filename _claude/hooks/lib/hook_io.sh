# shellcheck shell=bash
# hook の入出力の定型。PreToolUse / PostToolUse の Bash の hook と、状態の一覧を注入する hook が使う。
#
# 🚨 どの関数も fail-open: jq が無い・入力の JSON が読めないときは rc≠0 を返すだけで、呼ぶ側が exit 0 で諦める
# (誤って deny しない・何も注入しない)。lib 自体を読めないときも、呼ぶ側は `|| exit 0` で諦める。

# hook_read_bash_command: stdin の hook の JSON を読み、全体を HOOK_INPUT、.tool_input.command を HOOK_CMD に入れる。
# jq が無い・JSON として読めないなら rc=1。
# shellcheck disable=SC2034  # HOOK_INPUT / HOOK_CMD は呼び出し側 (source した hook) が読む
hook_read_bash_command() {
  HOOK_INPUT=$(cat)
  HOOK_CMD=""
  command -v jq >/dev/null 2>&1 || return 1
  HOOK_CMD=$(printf '%s' "$HOOK_INPUT" | jq -r '.tool_input.command // ""' 2>/dev/null) || return 1
}

# hook_event_name <既定>: hook_read_bash_command が読んだ入力の .hook_event_name を出す (無い・読めないなら <既定>)。
# 同じ script を PostToolUse と PostToolUseFailure (ツールが失敗したときだけ走る。PostToolUse は走らない) の両方に配線したとき、
# 返す hookSpecificOutput.hookEventName を入力のイベントに合わせるために使う。
hook_event_name() {
  local ev
  ev=$(printf '%s' "${HOOK_INPUT:-}" | jq -r '.hook_event_name // empty' 2>/dev/null)
  printf '%s' "${ev:-$1}"
}

# hook_head_marked <行数>: stdin の先頭 <行数> 行を出し、切ったときだけ残りの行数を書いた行を足す。
# 印の無い `| head -N` を注入に使わない: 読むモデルには、切れた一覧と全部の一覧の区別が付かない
hook_head_marked() {
  LC_ALL=C awk -v n="$1" 'NR <= n { print } END { if (NR > n) printf "(以下略: ほか %d 行)\n", NR - n }'
}

# hook_deny <理由>: PreToolUse で permissionDecision=deny を返して終わる (exit 0。deny は JSON で伝える)。
hook_deny() {
  jq -n --arg reason "$1" '{
    hookSpecificOutput: {
      hookEventName: "PreToolUse",
      permissionDecision: "deny",
      permissionDecisionReason: $reason
    }
  }'
  exit 0
}

# hook_strip_heredocs <text>: heredoc の本文を落とす。`<<EOF` / `<<-EOF` / `<<'EOF'` / `<<"EOF"` の次の行から、区切り語だけの行 (<<- なら先頭のタブを許す) まで。
# 🚨 終わりの区切りが後ろに見つかるときだけ落とす (見つからない `<<` は heredoc でない: 算術の `$((1<<n))` を heredoc と読むと、
# 後ろの行を全部落として素通りになる)。`<<<` (here-string) は heredoc でない。
# 🚨 awk で入力長に比例する時間に収める (bash のループで区切りを探すと、開始の数 × 行数に比例し、/bin/bash 3.2 では行を積むだけで
# 10 秒の timeout を越えて無出力 = 素通りになった)。後ろから 1 回走って「その語が次に現れる行」を求め、
# 前から 1 回走って落とす。1 行に開きが 2 つあっても読むのは最初の 1 つだけ
hook_strip_heredocs() {
  printf '%s\n' "$1" | LC_ALL=C awk "$_HOOK_HEREDOC_AWK"'
    { line[NR] = $0 }
    END {
      heredoc_scan(NR)
      for (i = 1; i <= NR; i++) {
        print line[i]
        if (i in end_at) i = end_at[i]
      }
    }'
}

# hook_heredoc_stray_closers <text>: hook_strip_heredocs が落とした後に残る行のうち、それより前の残る行で heredoc の区切り語として開かれた語
# だけの行 (<<- の開きなら先頭のタブを許す) を `<その行の番号>\t<語>\t<その語の heredoc が閉じた行の番号>` で出す (無ければ何も出さない)。
# 本文の途中に区切り語だけの行があって heredoc がそこで閉じ、本来の閉じの行がシェルのコマンドとして残った印。
# 同じ語を開き直す heredoc は開き直した分も落ちるので出ない。
# 空白で字下げした語の行は数えない: 書き手が閉じのつもりで書く行は bash の閉じと同じ形 (<< なら字下げなし、<<- ならタブ) で、
# 字下げした語の行は行継続 (\) の引数や配列の要素 (`delims=(\n  EOF\n)`) として普通に現れる
hook_heredoc_stray_closers() {
  printf '%s\n' "$1" | LC_ALL=C awk "$_HOOK_HEREDOC_AWK"'
    { line[NR] = $0 }
    END {
      heredoc_scan(NR)
      for (i = 1; i <= NR; i++) {
        t = line[i]; sub(/^\t+/, "", t)
        if (line[i] in closed_plain) print i "\t" line[i] "\t" closed_plain[line[i]]
        else if (t in closed_tab) print i "\t" t "\t" closed_tab[t]
        if (i in end_at) {
          if (dashed[i]) closed_tab[word[i]] = end_at[i]; else closed_plain[word[i]] = end_at[i]
          i = end_at[i]
        }
      }
    }'
}

# 上の 2 つが共有する awk の関数。heredoc_scan(n) は line[1..n] を後ろから 1 回走り、閉じの行が後ろに見つかった開きの行 i についてだけ
# end_at[i] (閉じの行)・word[i] (区切り語)・dashed[i] (<<- か) を埋める
_HOOK_HEREDOC_AWK='
function heredoc_scan(n,   i, op, d, dash, e, t, next_plain, next_tab) {
  for (i = n; i >= 1; i--) {
    if (match(line[i], /(^|[^<])<<-?[ \t]*\\?["\047]?[A-Za-z_][A-Za-z0-9_]*["\047]?([^<]|$)/)) {
      op = substr(line[i], RSTART, RLENGTH)
      sub(/^[^<]?<</, "", op); dash = (substr(op, 1, 1) == "-"); if (dash) op = substr(op, 2)
      gsub(/^[ \t]*\\?["\047]?/, "", op); match(op, /^[A-Za-z_][A-Za-z0-9_]*/); d = substr(op, RSTART, RLENGTH)
      e = dash ? next_tab[d] : next_plain[d]
      if (e > i) { end_at[i] = e; word[i] = d; dashed[i] = dash }
    }
    next_plain[line[i]] = i
    t = line[i]; sub(/^\t+/, "", t); next_tab[t] = i
  }
}
'
