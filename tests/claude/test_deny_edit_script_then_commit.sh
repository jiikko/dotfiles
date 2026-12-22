#!/usr/bin/env bash
# test-scope: local hook に渡すコマンドの文字列として書いているだけで、走査は実行しない
# shellcheck disable=SC2016 # 検査に渡すコマンドの文字は展開させずにそのまま書く ($f / $(...) を含む)
# _claude/hooks/deny-edit-script-then-commit.sh (PreToolUse(Bash): 書き換えのスクリプトの後ろに成否を見ずに git commit / push を並べた Bash を deny) の
# unit テスト。合成した hook JSON を stdin で流し、deny / allow の判定を pin する。
#
# なぜ: python の置換が assert で止まっても、改行や ; で並べた git add; git commit; git push は走り、検証していない中身が origin に載る。
# 判定式の退行 = 事故の再発経路が開く。脅威モデルと「検出しない形」は lib/deny_edit_script_then_commit.py の冒頭が正本。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/deny-edit-script-then-commit.sh"
SETTINGS="$ROOT_DIR/_claude/settings.json"
HOOK_TIMEOUT=10 # 本番の配線 (settings.json) と同じ上限。殺されると無出力 = 素通り
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR" || exit 1
[ -x "$HOOK" ] || { printf '✗ フック本体が無い / 実行権限が無い: %s\n' "$HOOK"; exit 1; }
command -v jq >/dev/null 2>&1 || { printf '✗ jq が無いため判定を検査できない\n'; exit 1; }
# フック本体は python3 が無いと fail-open (防御ゼロ) なので、ここを成功にしない
command -v python3 >/dev/null 2>&1 || { printf '✗ python3 が無いため判定を検査できない (フック自体も無効)\n'; exit 1; }
jq -e '[.hooks.PreToolUse[]? | select((.matcher // "") | test("Bash")) | .hooks[]?.command // ""]
       | map(test("deny-edit-script-then-commit")) | any' "$SETTINGS" > /dev/null \
  || { printf '✗ settings.json の PreToolUse(Bash) にフックが配線されていない (防御が丸ごと無効)\n'; exit 1; }
printf '✓ settings.json の PreToolUse(Bash) に配線されている\n'

fail=0
checked=0
# judge <command>: deny / allow / error:<rc> を出す
judge() {
  local out rc=0
  out=$(jq -n --arg c "$1" '{tool_name: "Bash", tool_input: {command: $c}}' | "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$HOOK") || rc=$?
  if [ "$rc" -ne 0 ]; then
    echo "error:$rc"
  elif [ -z "$out" ]; then
    echo allow
  elif printf '%s' "$out" | jq -e '.hookSpecificOutput.permissionDecision == "deny"' > /dev/null 2>&1; then
    echo deny
  else
    echo "error:unexpected-output"
  fi
}
expect() { # expect <deny|allow> <説明> <command>
  local got
  got=$(judge "$3")
  checked=$((checked + 1))
  if [ "$got" = "$1" ]; then
    printf '✓ %s: %s\n' "$1" "$2"
  else
    printf '✗ %s を期待したが %s: %s\n    %s\n' "$1" "$got" "$2" "$3"
    fail=1
  fi
}

# --- 止める形 ----------------------------------------------------------------------------------------
expect deny "起源の形 (python の heredoc → 改行 → grep; git add; git commit の heredoc → push)" 'f=issues/1707-x.md
python3 - "$f" <<P
import sys
p = sys.argv[1]; s = open(p).read()
assert s.count("old") == 1
open(p, "w").write(s.replace("old", "new"))
P
grep -c new "$f"; git add "$f"; git commit -q -F - -- "$f" <<M && git log --oneline -1
issue(1707): 本文
M
for i in 1 2 3; do git fetch -q && git rebase -q origin/master && git push origin HEAD:master && break; done'
expect deny "sed -i の後ろに ; で commit" "sed -i '' 's/a/b/' x.md; git commit -m y -- x.md"
expect deny "perl -pi の後ろに改行で push" 'perl -pi -e "s/a/b/" x
git push origin HEAD:master'
expect deny "python をパイプに通してから && で commit (rc は tail のもの)" 'python3 -c "import x" | tail -1 && git commit -m y -- a'
expect deny "|| true で失敗を握る" 'python3 - <<P || true
x
P
git commit -m y -- a'
expect deny "&& の列が ; で終わった後ろ" 'python3 -c "x" && echo ok; git commit -m y -- a'
expect deny "git apply の後ろに git -C の commit" 'git apply p.patch; git -C /r commit -m y -- a'
expect deny "set -e を先に書いても通さない (Bash ツールでは効かない)" 'set -e; python3 -c "x"; git commit -m y -- a'
expect deny "|| の右が exit で抜けない { }" 'python3 -c "x" || { echo failed; }; git commit -m y -- a'
expect deny "env の前置き" 'env FOO=1 python3 -c "x"; git commit -m y -- a'
expect deny "node -e" 'node -e "x"; git push'
expect deny "ruby の標準入力" 'ruby - < s.rb; git commit -m y -- a'
expect deny "patch" 'patch -p1 < x.diff
git commit -m y -- a'
expect deny "& で背景に回した書き換え" 'python3 -c "x" & git commit -m y -- a'
expect deny '${#…} の # をコメントと読まない' 'python3 -c "x"; n=${#arr[@]}; git commit -m y -- a'
expect deny '$( ) の中の heredoc の本文の引用符で、後ろの commit を隠さない' 'sed -i "" s/a/b/ x
msg="$(cat <<'"'"'EOF'"'"'
say "hi
EOF
)"
git commit -m "$msg" -- x'
expect deny "コメントの中の ' で、後ろの push を隠さない" "sed -i '' s/a/b/ x # it's fine
git push"
expect deny "if の条件の書き換えで、if の中に exit が無いまま fi の後ろで commit" 'if ! python3 - <<P; then echo failed; fi
x
P
git commit -m y -- a'
expect deny "xargs で起こした sed -i" 'grep -rl foo . | xargs sed -i "" s/foo/bar/; git commit -am x'
expect deny "find -exec で起こした sed -i" 'find . -name "*.md" -exec sed -i "" s/a/b/ {} +; git commit -am x'
expect deny "&& x || <exit でないもの>" 'python3 -c x && git add a || echo ng; git commit -m y -- a'
expect deny '<<\EOF の heredoc' 'python3 - <<\EOF
x
EOF
git commit -m y -- a'
expect deny "空白を含む git -C の値" 'sed -i "" s/a/b/ x; git -C "/p a/b" commit -m y'
expect deny "heredoc を開いた行の二重引用符の中の改行で、本文を始めない" 'python3 - <<P; echo "multi
line"
x
P
git commit -m y'
expect deny "heredoc を開いた行の \$( ) の中の改行で、本文を始めない" 'python3 - <<P; x=$(echo a
)
x
P
git commit -m y'
expect deny "fi) のように括弧が付いた閉じ" '(if python3 -c x; then :; fi); git commit -m y'
# sleep-ok: other: hook に渡す入力の文字列で、実行しない
expect deny "until の条件の書き換え" 'until python3 -c x; do sleep 1; done; git push'
expect deny "elif の条件の書き換え" 'if false; then :; elif python3 -c x; then :; fi; git push'
expect deny "(( )) の << を heredoc と読まない" 'sed -i "" s/a/b/ f; (( y = 1 << 2 ))
git push'
expect deny "case の分岐の中の書き換え" 'case $a in x) sed -i "" s/a/b/ f;; esac; git commit -m y'
expect deny "time -p の前置き" 'time -p python3 -c x; git commit -m y'
expect deny "! E || exit (E の失敗で exit は走らない)" '! python3 -c x || exit 1; git push'
expect deny "-I の後ろの -pi" 'perl -Ilib -pi -e s/a/b/ f; git commit -m y'
expect deny "sudo と git --git-dir" 'sed -i "" s/a/b/ x; sudo git --git-dir .git commit -m y'
expect deny "<<- の heredoc" 'python3 - <<-P
	x
	P
git commit -m y'
expect deny "|& で繋いだ書き換え" 'python3 -c x |& tail -1 && git commit -m y -- a'
expect deny "/dev/stdin からスクリプトを読む" 'python3 /dev/stdin "$f" <<P
x
P
git commit -m y'
expect deny "中に区切りのある (( は入れ子の subshell" '((cd x; sed -i s/a/b/ f); git commit -m y)'
expect deny "-- の後ろに名前の無いインタプリタは標準入力から読む" 'perl -- <<P
x
P
git push'
expect deny "深さの違う heredoc を 2 つ開いた行" 'python3 - <<P "$(cat <<E
x
E
)"
body
P
git commit -m y'
expect deny "case の分岐の pat ) (空白つき)" 'case "$m" in fix ) python3 -c x;; esac; git commit -m y'
expect deny "for (( )) の <<= を heredoc と読まない" 'for ((i=1; i<8; i<<=1)); do :; done
sed -i s/a/b/ f
git commit -m x'
expect deny "(( )) の中の && と << は算術式" '(( x << 2 && y ))
sed -i s/a/b/ f
git commit -m x'
expect deny "subshell の中の 1 語の patch (case の分岐の pat ) と読まない)" '( patch ); git commit -m x'
expect deny "3 つ目の case の分岐の書き換え (;; の後ろの pat ) を外す)" 'case $a in x) echo;; y) echo;; z ) python3 -c x;; esac; git commit -m y'
expect deny "case の分岐ごとに改行した 2 つ目の分岐" "$(printf 'case $x in\na) echo a;;\nb) sed -i s/a/b/ f;;\nesac\ngit commit -m x')"
expect deny "case の ;; を単独の行に置いた 2 つ目の分岐" "$(printf 'case $x in\na) echo a\n;;\nb) sed -i s/a/b/ f\n;;\nesac\ngit commit -m x')"
expect deny "case の ;; の後ろのコメントと改行" "$(printf 'case $x in a) echo;; # c\nb) sed -i s/a/b/ f;; esac; git commit -m x')"
expect deny "case の ;& の後ろの改行" "$(printf 'case $x in a) echo a;&\nb) sed -i s/a/b/ f;; esac; git commit -m x')"
expect allow "case の分岐ごとに改行した書き換えの無い case" "$(printf 'case $x in\na) echo a\n;;\nb) echo b\n;;\nesac\ngit commit -m x')"
expect deny "-- の後ろの /dev/stdin" 'python3 -- /dev/stdin <<P
x
P
git commit -m y'

# --- 通す形 ------------------------------------------------------------------------------------------
expect allow "書き換えの直後に || exit 1" 'python3 - <<P || exit 1
x
P
git commit -m y -- a'
expect allow "&& で同じ列に繋いで commit" 'python3 -c "x" && git add a && git commit -m y -- a'
expect allow "引用符の中の ; は区切りでない" 'python3 -c "a; b" && git commit -m y -- a'
expect allow "|| { echo; exit 1; }" 'sed -i "" s/a/b/ x || { echo failed; exit 1; }; git commit -m y -- x'
expect allow "|| return" 'perl -pi -e s/a/b/ x || return 1; git push'
expect allow "書き換えだけ" 'python3 - <<P
open("x","w").write("y")
P'
expect allow "commit だけ" 'git add a; git commit -m y -- a; git push'
expect allow "if の条件の位置の書き換え" 'if python3 -c "x"; then git commit -m y -- a; fi'
expect allow "heredoc の本文の中の git commit は命令でない" 'python3 - <<P
print("git commit -m x")
P'
expect allow "ファイルを引数に取る python (検出しない形)" 'python3 script.py; git commit -m y -- a'
expect allow "commit が書き換えより前" 'git commit -m y -- a; sed -i "" s/a/b/ x'
expect allow "git stash push は commit / push でない" 'sed -i "" s/a/b/ x; git stash push -m wip'
expect allow "引用符の中の語" 'echo "python3 -c x; git commit"'
expect allow "sed -n は書き換えでない" "sed -n 1p x; git commit -m y -- a"
expect allow "python3 -m pytest は書き換えの命令に数えない" 'python3 -m pytest; git commit -m y -- a'
expect allow "コメントの中の語" 'git status # python3 -c x; git commit'
expect allow "if ! E; then …; exit 1; fi の後ろの commit" 'if ! python3 - <<P; then echo failed; exit 1; fi
x
P
git commit -m y -- a'
expect allow "group の最後の E の後ろの } || exit 1" '{ python3 - <<P
x
P
} || exit 1
git commit -m y -- a'
expect allow "if の条件の && の後ろの書き換え" 'if [ -f a ] && python3 -c "x"; then git commit -m y -- a; fi'
expect allow "スクリプトの名前の後ろの -c は python のオプションでない" 'python3 tools/gen.py -c conf.yml; git commit -m y -- a'
expect allow "&& x || exit 1" 'python3 -c x && git add a || exit 1; git commit -m y -- a'
expect allow "heredoc の本文の行頭の git push は命令でない" 'sed -i "" s/a/b/ x
cat > note <<E
git push
E'
expect deny "算術式の << を heredoc と読んで、後ろの push を落とさない" 'sed -i "" s/a/b/ x; echo $((1<<2))
git push'
expect allow "if の中の for の done で if を閉じない" 'if ! python3 -c x; then for i in 1; do :; done; exit 1; fi; git commit -m y'
expect allow "! E && exit" '! python3 -c x && exit 1; git push'
expect allow "ファイルを引数に取る python の標準入力のリダイレクト" 'python3 gen.py </dev/null; git commit -m y'
expect allow "perl -Ilib の i は -i でない" 'perl -Ilib x.pl; git commit -m y'
expect allow "group の後ろのリダイレクトと || exit 1" '{ sed -i "" s/a/b/ f; } > out.log 2>&1 || exit 1; git push'
expect allow "2>&1 の & は区切りでない" 'python3 -c x 2>&1 && git commit -m y'
expect allow "\$( ) の中の heredoc の本文の語" 'git commit -m "$(cat <<EOF
x; sed -i "" a b; git push
EOF
)" -- a'
expect allow "! E || git commit (E の失敗で commit は走らない)" '! python3 -c x || git commit -m y'
expect allow "-- の後ろのスクリプトの名前" 'python3 -- s.py; git push'
expect allow "E && (( )) の中の || は区切りでない" 'sed -i s/a/b/ f && ((a||b)) && git commit -m x'
expect allow "-- の後ろの heredoc はスクリプト x.py の標準入力" 'python3 -- <<P x.py
x
P
git commit -m y'
expect allow "! E || { …; git commit; }" '! python3 -c x || { echo ok; git commit -m y; }'

[ "$checked" -ge 86 ] || { printf '✗ 検査した項目が %d 件しかない (想定 86 件以上)\n' "$checked"; exit 1; }
printf '検査した項目: %d 件\n' "$checked"
exit "$fail"
