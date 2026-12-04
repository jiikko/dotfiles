#!/usr/bin/env bash
# shellcheck disable=SC2016 # 検査に渡すコマンドの文字は展開させずにそのまま書く
# _claude/hooks/deny-heredoc-delimiter-in-body.sh (heredoc の本文の途中に区切り語だけの行があり、残りがコマンドとして走る Bash を deny) の
# unit テスト。合成した hook JSON を stdin で流して deny / allow を pin する。配線 (settings.json) も見る。
# 判定は bash のバージョンで変わりうる (lib の awk を bash から呼ぶ) ので、PATH の bash と /bin/bash (macOS の 3.2) の両方で回す。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/deny-heredoc-delimiter-in-body.sh"
SETTINGS="$ROOT_DIR/_claude/settings.json"
HOOK_TIMEOUT=10 # 本番の配線 (settings.json) と同じ上限
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR" || exit 1

[ -x "$HOOK" ] || { printf '✗ フックが無いか実行権限が無い: %s\n' "$HOOK"; exit 1; }
command -v jq >/dev/null 2>&1 || { printf '✗ jq が無いため判定を検査できない (フックも jq 不在時は無効)\n'; exit 1; }
jq -e '[.hooks.PreToolUse[]? | select((.matcher // "") | split("|") | index("Bash")) | .hooks[]?.command // ""]
       | map(test("deny-heredoc-delimiter-in-body")) | any' "$SETTINGS" >/dev/null \
  || { printf '✗ settings.json の PreToolUse(Bash) にフックが配線されていない\n'; exit 1; }
printf '✓ settings.json の PreToolUse(Bash) に配線されている\n'

BASHES=()
for b in "$(command -v bash)" /bin/bash; do
  [ -x "$b" ] || continue
  BASHES+=("$b")
done
[ "${#BASHES[@]}" -gt 0 ] || { printf '✗ bash が見つからない\n'; exit 1; }

LAST_OUT=""
decision() {  # $1=bash $2=tool $3=コマンド → deny / allow / timeout / error (deny の文は LAST_OUT に残す)
  local out rc=0
  local filter='{tool_name:$t,cwd:"/",tool_input:{command:$c}}'
  [ "$2" = Bash ] || filter='{tool_name:$t,cwd:"/",tool_input:{file_path:"/x/f.sh",content:$c}}'
  out=$(jq -n --arg t "$2" --arg c "$3" "$filter" \
    | "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$1" "$HOOK" 2>/dev/null) || rc=$?
  LAST_OUT=$out
  if [ "$rc" -ne 0 ]; then
    [ "$rc" -eq 124 ] && echo timeout || echo "error"
  elif [ -z "$out" ]; then
    echo allow
  else
    printf '%s' "$out" | jq -r '.hookSpecificOutput.permissionDecision // "error"' 2>/dev/null || echo error
  fi
}

FAIL_COUNT=0
CHECKED=0
expect() {  # $1=期待 $2=説明 $3=コマンド [$4=tool]
  local b got
  for b in "${BASHES[@]}"; do
    got=$(decision "$b" "${4:-Bash}" "$3")
    CHECKED=$((CHECKED + 1))
    if [ "$got" != "$1" ]; then
      printf '✗ %s [%s]\n  期待=%s 実際=%s\n  input: %.300s\n' "$2" "$b" "$1" "$got" "$3"
      FAIL_COUNT=$((FAIL_COUNT + 1))
      continue
    fi
    printf '✓ %s [%s] (%s)\n' "$2" "$b" "$1"
  done
}

# 入力は 1 行を 1 引数の引用符の文字列で書き、lines で改行で繋ぐ。`$'…\'EOF\'…'` で書くと、scripts/check_test_sleeps.sh の heredoc の
# 読み手が `\'` を解かず、引用符の外の `<<'EOF'` と読んで終端が見つからないと落ちる
lines() { local IFS=$'\n'; printf '%s' "$*"; }
expect_l() { local want=$1 name=$2; shift 2; expect "$want" "$name" "$(lines "$@")"; }  # $1=期待 $2=説明 $3…=行
T=$'\t'

# 本文のコードブロックに写した heredoc の `EOF` の行で閉じ、残りに別の語の開き (<<'M') と git の行がある形
origin=$(lines "cat > /x/issues/1159-a.md <<'EOF'" "# 1159" "" '```' "cat > f <<'EOF'" "hi" "EOF" '```' "" \
  "git add f; git commit -q -F - -- f <<'M'" "msg" "M" "git push origin HEAD:master" "EOF")

# --- deny ---
expect deny "起源の形 (写した heredoc の閉じで早く閉じ、残りに別の語の開きがある)" "$origin"
expect_l deny "本文に区切り語だけの行が 1 つある" "cat > f <<'EOF'" a EOF "git push" EOF
expect_l deny "開きが引用符なし (<<EOF)" "cat > f <<EOF" a EOF b EOF
expect_l deny "開きが二重引用符 (<<\"EOF\")" 'cat > f <<"EOF"' a EOF b EOF
expect_l deny "開きの前に空白 (<< EOF)" "cat > f << EOF" a EOF b EOF
expect_l deny "開きがバックスラッシュ (<<\\EOF)" 'cat > f <<\EOF' a EOF b EOF
expect_l deny "<<- の開きで、タブ付きの区切りの行が本文の途中にある" "cat > f <<-EOF" "${T}a" "${T}EOF" "${T}b" "${T}EOF"
expect_l deny "&& で繋いだ後ろの heredoc" "mkdir -p d && cat > d/f <<'PY'" x PY y PY
expect_l deny "区切り語の行が早く閉じた後に 2 回ある" "cat > f <<'EOF'" a EOF b EOF c EOF

# --- allow ---
expect_l allow "区切り語が 1 回だけの普通の heredoc" "cat > f <<'EOF'" a b EOF
expect_l allow "同じ区切り語を別々に開き直す 2 つの heredoc" "cat > f <<'EOF'" a EOF "cat > g <<'EOF'" b EOF
expect_l allow "commit message の heredoc の本文に別の語 (EOF) の行がある" "git commit -F - -- a b <<'MSGEOF'" "fix: x" EOF MSGEOF
expect_l allow "本文に別の heredoc を写しても、外側の区切り語が本文に現れない" "cat > f <<'MSGEOF'" "cat <<'EOF'" hi EOF MSGEOF
expect_l allow "<<EOF (タブを許さない) の本文にあるタブ付きの EOF は閉じではない" "cat > f <<EOF" "${T}EOF" EOF
expect_l allow "<<- の開きで、閉じの行がタブ付き 1 回だけ" "cat > f <<-EOF" "${T}a" "${T}EOF"
expect_l allow "here-string (<<<) は heredoc と読まない" "cat <<<EOF" EOF
expect allow "閉じの行が後ろに無い算術の <<" 'echo $((1<<n))'
expect allow "heredoc の無いコマンド" 'git status --short'
expect_l allow "閉じた後の行継続の引数に、タブで字下げした語 (<<EOF の閉じはタブを許さない)" "cat > a <<'EOF'" x EOF "printf '%s\n' \\" "${T}EOF"
expect_l allow "閉じた後の配列の要素に、空白で字下げした語" "cat > a <<'EOF'" x EOF "delims=(" "  EOF" "  PY" ")"
expect_l allow "<<- で閉じた後の配列の要素に、空白で字下げした語 (<<- が許すのはタブだけ)" "cat > a <<-EOF" "${T}x" "${T}EOF" "delims=(" "  EOF" ")"
expect_l allow "commit message を \$(cat <<'EOF' … EOF) で渡す" 'git commit -m "$(cat <<'"'EOF'" "fix: x" "" body EOF ')"'
expect_l allow "python の heredoc の本文にシフトの <<" "python3 - <<'PY'" "x = 1 << 3" "print(x)" PY
w=$(lines "cat > f <<'EOF'" a EOF b EOF)
expect allow "Write の本文に区切り語が重なる heredoc を書く (コマンドではない)" "$w" Write

# --- 出力の中身: 語と行の番号を出し、Write と別の区切り語へ案内する ---
decision "${BASHES[0]}" Bash "$origin" >/dev/null
reason=$(printf '%s' "$LAST_OUT" | jq -r '.hookSpecificOutput.permissionDecisionReason // ""')
CHECKED=$((CHECKED + 1))
case $reason in
  *'「EOF」'*'7 行目'*'14 行目'*Write*MSGEOF*) printf '✓ deny の文が語・早く閉じた行 (7)・残った閉じの行 (14)・Write・別の区切り語を出す\n' ;;
  *) printf '✗ deny の文が想定と違う: %s\n' "$reason"; FAIL_COUNT=$((FAIL_COUNT + 1)) ;;
esac

# --- 大きな入力でも上限の内に判定する (lib は awk で入力長に比例する時間。行を積んでも timeout で素通りにしない) ---
nl=$'\n'
big="cat > f <<'EOF'$nl"
for _ in $(seq 1 20000); do big+="x <<'EOF' y$nl"; done
big+="EOF${nl}b${nl}EOF"
expect deny "2 万行の本文に開きの字面が並ぶ大きな入力" "$big"
# 残る区切りの行が pipe の容量を超える量: 最初の 1 行だけ読んで閉じる読み手だと、awk が SIGPIPE で落ちて fail-open で通る
many="cat > f <<'EOF'${nl}a${nl}EOF$nl"
for _ in $(seq 1 20000); do many+="EOF$nl"; done
expect deny "早く閉じた後に区切り語だけの行が 2 万行残る" "$many"

[ "$CHECKED" -gt 0 ] || { printf '✗ 検査が 1 件も走っていない\n'; exit 1; }
if [ "$FAIL_COUNT" -ne 0 ]; then
  printf '\n%d 件失敗 (検査 %d 件。bash: %s)\n' "$FAIL_COUNT" "$CHECKED" "${BASHES[*]}"
  exit 1
fi
printf '\nAll deny-heredoc-delimiter-in-body tests passed successfully! (検査 %d 件。bash: %s)\n' "$CHECKED" "${BASHES[*]}"
