#!/usr/bin/env bash
# test-scope: local hook に渡すコマンドの文字列として書いているだけで、走査は実行しない
# shellcheck disable=SC2016 # 検査に渡すコマンドの文字は展開させずにそのまま書く
# _claude/hooks/warn-ere-word-boundary-in-git-grep.sh (PreToolUse(Bash): `git grep -E` の pattern の `\b` などを知らせる) の unit テスト。
# 合成した hook JSON を stdin で流し、warn / quiet の判定を固定する。検出しない形はフック冒頭が正本。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/warn-ere-word-boundary-in-git-grep.sh"
SETTINGS="$ROOT_DIR/_claude/settings.json"
HOOK_TIMEOUT=10 # 本番の配線 (settings.json) と同じ上限
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR" || exit 1
[ -x "$HOOK" ] || { printf '✗ フック本体が無い / 実行権限が無い: %s\n' "$HOOK"; exit 1; }
# hook と lib を一時の dir に写して起こす (lib の import が repo の hooks/lib に書くものを、下の検査で見えるようにする)
TMP_ROOT=$(mktemp -d); trap 'rm -rf "$TMP_ROOT"' EXIT
mkdir -p "$TMP_ROOT/hooks/lib"
cp "$HOOK" "$TMP_ROOT/hooks/"
cp "$ROOT_DIR/_claude/hooks/lib/hook_io.sh" "$ROOT_DIR/_claude/hooks/lib/shell_split.py" "$TMP_ROOT/hooks/lib/"
HOOK="$TMP_ROOT/hooks/$(basename "$HOOK")"
command -v jq >/dev/null 2>&1 || { printf '✗ jq が無いため判定を検査できない\n'; exit 1; }
command -v python3 >/dev/null 2>&1 || { printf '✗ python3 が無いため判定を検査できない\n'; exit 1; }
jq -e '[.hooks.PreToolUse[]? | select((.matcher // "") | test("Bash")) | .hooks[]?.command // ""]
       | map(test("warn-ere-word-boundary-in-git-grep")) | any' "$SETTINGS" > /dev/null \
  || { printf '✗ settings.json の PreToolUse(Bash) にフックが配線されていない\n'; exit 1; }
printf '✓ settings.json の PreToolUse(Bash) に配線されている\n'

fail=0
checked=0
# judge <command>: warn:<見つけた書き方> / quiet / error:<理由> を出す
judge() {
  local out rc=0
  out=$(jq -n --arg c "$1" '{tool_name: "Bash", tool_input: {command: $c}}' | "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$HOOK") || rc=$?
  if [ "$rc" -ne 0 ]; then
    echo "error:$rc"
  elif [ -z "$out" ]; then
    echo quiet
  elif printf '%s' "$out" | jq -e '.hookSpecificOutput.hookEventName == "PreToolUse"
        and (.hookSpecificOutput.permissionDecision == null)' > /dev/null 2>&1; then
    printf 'warn:%s\n' "$(printf '%s' "$out" | jq -r '.hookSpecificOutput.additionalContext' | sed -n 's/^.*pattern に \(.*\) がある。.*$/\1/p')"
  else
    echo "error:unexpected-output"
  fi
}
expect() { # expect <warn:<書き方> | quiet> <説明> <command>
  local got
  got=$(judge "$3")
  checked=$((checked + 1))
  if [ "$got" = "$1" ]; then
    printf '✓ %s\n' "$2"
  else
    printf '✗ %s: 期待 %s / 実際 %s\n    %s\n' "$2" "$1" "$got" "$3"
    fail=$((fail + 1))
  fi
}

# macOS の git grep -E で語の境界・文字の種類として効かない書き方
expect 'warn:\b' '\b...\b' "git grep -E '\\bSingleConnectionRepository\\b' -- shared"
expect 'warn:\< \>' '\<...\>' "git grep -E '\\<SingleConnectionRepository\\>'"
expect 'warn:\w' '\w' "git grep -E 'Single\\wonnectionRepository'"
expect 'warn:\s' '\s' "git grep -E 'struct\\sSingleConnectionRepository'"
expect 'warn:\S \W' '\S と \W' "git grep -E 'a\\Sb\\Wc'"
# ERE を選ぶ別の書き方と、pattern の置き場所
expect 'warn:\b' '-c grep.patternType=extended' "git -c grep.patternType=extended grep '\\bFoo\\b'"
expect 'warn:\b' '-e を 2 つ並べた 2 つ目' "git grep -E -e zzzz -e '\\bFoo\\b'"
expect 'warn:\b' '--extended-regexp' "git grep --extended-regexp '\\bFoo'"
expect 'warn:\b' '束ねた -nE' "git grep -nE '\\bFoo'"
expect 'warn:\b' '-e に値をくっつけた形' "git grep -E -n '-e\\bFoo'"
expect 'warn:\b' 'git -C <dir> grep' "git -C /tmp/x grep -E '\\bFoo' -- '*.go'"
expect 'warn:\b' 'cd の後ろのコマンド' "cd /tmp && git grep -E '\\bFoo' | head"
expect 'warn:\b' '二重引用符の \\b (シェルが \b にする)' 'git grep -E "\\bFoo"'
expect 'warn:\b' '-G の後に -E (最後が効く)' "git grep -G -E '\\bFoo'"
expect 'warn:\b' '-A の値の後の pattern' "git grep -E -A 3 '\\bFoo'"
expect 'warn:\d' '\d' "git grep -E 'a\\d'"
expect 'warn:\B \D' '\B と \D' "git grep -E 'o\\Bb\\D'"
expect 'warn:\b' '-- の直後の pattern' "git grep -E -n -- 'foo\\b' a.txt"
expect 'warn:\s' 'if の条件' "if git grep -qE 'foo\\s'; then echo y; fi"
expect 'warn:\s' '! の後' "! git grep -E 'foo\\s'"
expect 'warn:\s' '{ } の中' "{ git grep -E 'foo\\s'; }"
expect 'warn:\s' '代入のコマンド置換' "n=\$(git grep -cE 'foo\\s')"
expect 'warn:\s' '引数のコマンド置換' "echo \$(git grep -cE 'foo\\s')"
expect 'warn:\s' 'command の後' "command git grep -E 'foo\\s'"
expect 'warn:\b' '-c grep.extendedRegexp=true' "git -c grep.extendedRegexp=true grep 'foo\\b'"
# 知らせない形
expect quiet '-f があると位置引数は pathspec' "git grep -E -f pats 'd\\b'"
expect quiet '--no-extended-regexp (BRE に戻る)' "git grep -E --no-extended-regexp 'foo\\b'"
expect quiet '--no-perl-regexp (BRE に戻る)' "git grep -P --no-perl-regexp 'foo\\b'"
expect quiet '-c grep.patternType=basic は extendedRegexp より強い' "git -c grep.extendedRegexp=true -c grep.patternType=basic grep 'foo\\b'"
expect quiet 'time の後 (検出しない形)' "time git grep -E 'foo\\s'"
expect quiet '-G (BRE は \b を解する)' "git grep -G '\\bFoo\\b'"
expect quiet '-P' "git grep -P '\\bFoo\\b'"
expect quiet '-E の後に -P (最後が効く)' "git grep -E -P '\\bFoo'"
expect quiet '-c で extended でも -P' "git -c grep.patternType=extended grep -P '\\bFoo'"
expect quiet '-F (文字として探す)' "git grep -E -F '\\bFoo'"
expect quiet '-w だけ' "git grep -w -E 'Foo'"
expect quiet 'オプション無し (BRE)' "git grep '\\bFoo'"
expect quiet 'バックスラッシュそのもの (\\\\b)' "git grep -E '\\\\bFoo'"
expect quiet '括弧の中 ([\s])' "git grep -E '[\\s]x'"
expect quiet '[[:space:]] の中の閉じ括弧の後' "git grep -E '[[:space:]\\]]x'"
expect quiet 'git grep 以外の grep -E' "grep -E '\\bFoo' file.txt"
expect quiet '-- の後の pathspec' "git grep -E Foo -- '\\bdir'"
expect quiet 'echo の中の文字列' "echo \"git grep -E '\\bFoo'\""
expect quiet 'heredoc の本文' "$(printf 'git commit -F - <<%sM%s\ngit grep -E %s\\bFoo%s\nM' "'" "'" "'" "'")"
expect quiet 'git log -G' "git log -G '\\bFoo'"
expect 'warn:\b' '二重引用符の中の $(...)' "x=\"\$(git grep -E 'foo\\b')\""
expect 'warn:\b' '[ ] の中の "$(...)"' "[ -z \"\$(git grep -E 'foo\\b')\" ]"
expect 'warn:\b' 'バッククォート' "x=\`git grep -E 'foo\\b'\`"
expect 'warn:\b' 'プロセス置換' "while read l; do :; done < <(git grep -E 'foo\\b')"
expect 'warn:\b' '-O<pager> の後の pattern' "git grep -E -Ovim 'foo\\b'"
expect quiet '単一引用符の中の $(...) (git を起こさない)' "echo '\$(git grep -E \"foo\\b\")'"
expect quiet '単一引用符の中のバッククォート (commit の message)' "git commit -m 'fix: \`git grep -E \"x\\b\"\` を直す'"
expect quiet 'エスケープした \$(' "echo \"use \\\$(git grep -E 'x\\b') here\""
expect quiet 'コメントの中の $(...)' "ls # \$(git grep -E 'x\\b')"
expect 'warn:\b' '$(...) の中の | の左' "echo \$(git grep -E 'x\\b' | wc -l)"
expect 'warn:\b' '行継続の後の pattern' "$(printf 'git grep -E \\\n  %sfoo\\b%s' "'" "'")"
expect 'warn:\b' '\ で終わるコメントの次の行' "$(printf '# note \\\ngit grep -E %sfoo\\b%s' "'" "'")"
expect 'warn:\b' '\\ + 改行の次の行 (行継続ではない)' "$(printf 'echo x\\\\\ngit grep -E %sfoo\\b%s' "'" "'")"
expect 'warn:\b' '二重引用符の中の置換の "it'"'"'s" の後の行継続' "$(printf 'x="$(echo "it%ss")"; git grep -E \\\n %sa\\b%s .' "'" "'" "'")"
expect 'warn:\b' "&&# の後のコメントの中の ' の後の行継続" "$(printf 'true &&# don%st\ngit grep -E \\\n %sa\\b%s .' "'" "'" "'")"
expect 'warn:\b' "\$'…' の中の \\' の後の行継続" "$(printf 'echo $%sa\\%sb%s; git grep -E \\\n %sa\\b%s .' "'" "'" "'" "'" "'")"
expect 'warn:\b' '行継続の後の # (コメントではない) の後の行継続' "$(printf 'echo a\\\n#b; git grep -E \\\n %sa\\b%s .' "'" "'")"
expect 'warn:\b' "\$'…' の中の \\' の後ろの置換" "echo \$'it\\'s' \$(git grep -E 'foo\\b')"
expect 'warn:\b' 'git --config-env <値> の後' "git --config-env core.foo=FOO grep -E 'foo\\b'"
expect 'warn:\b' '値を取る長いオプションの省略形 (--max-c 5)' "git grep -l -E --max-c 5 'foo\\b'"

# 本物の git grep を oracle にした差分の検査: 同じ引数で git が ERE として読む (`foo\b` が foobar に当たり foo bar に当たらない) ときだけ知らせる。
# 手で選んだ expect は自分の理解の範囲しか試さないので、モードを決めるオプションの組み合わせはここで git と突き合わせる
ORACLE_REPO="$TMP_ROOT/oracle"
git init -q "$ORACLE_REPO"
# ERE なら foo\b は a.txt (foobar) だけに当たり、BRE / PCRE なら b.txt (foo bar) だけに当たる。-l でファイル名だけを見るので、-n や -A の出力に左右されない
printf 'foobar\n' > "$ORACLE_REPO/a.txt"
printf 'foo bar\n' > "$ORACLE_REPO/b.txt"
git -C "$ORACLE_REPO" add a.txt b.txt
# oracle_ere <git の大域オプション> <grep の引数 (PAT が pattern)>: git が ERE として読んだら rc=0
oracle_ere() {
  local -a global args
  local out w
  read -ra global <<<"$1"
  args=()
  for w in $2; do
    if [ "$w" = PAT ]; then args+=('foo\b'); else args+=("$w"); fi
  done
  # 人の global の設定 (grep.patternType など) に判定を左右させない
  out=$(env -u GIT_DIR -u GIT_WORK_TREE GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 \
    git -C "$ORACLE_REPO" ${global[@]+"${global[@]}"} grep -l "${args[@]}" 2>/dev/null) || true
  [ "$out" = a.txt ]
}
oracle_ere_seen=0
oracle_bre_seen=0
while IFS='|' read -r global args; do
  [ -n "$args" ] || continue
  # ${args//PAT/'…'} は bash 3.2 と 5 で引用符の残り方が違うので、語ごとに組む
  cmd="git ${global:+$global }grep"
  for w in $args; do
    if [ "$w" = PAT ]; then cmd+=" 'foo\\b'"; else cmd+=" $w"; fi
  done
  if oracle_ere "$global" "$args"; then want='warn:\b'; oracle_ere_seen=1; else want=quiet; oracle_bre_seen=1; fi
  expect "$want" "git と一致: $cmd" "$cmd"
done <<'FORMS'
|-E PAT
|-nE PAT
|-G PAT
|-P PAT
|-F PAT
|PAT
|-E -G PAT
|-G -E PAT
|-E -P PAT
|-P -E PAT
|-E -F PAT
|-F -E PAT
|--extended-regexp PAT
|--perl-regexp PAT
|-E --no-extended-regexp PAT
|-E --no-fixed-strings PAT
|-E --no-basic-regexp PAT
|-P --no-perl-regexp PAT
|-E --basic PAT
|-E --fixed PAT
|-E -- PAT
|-E -e PAT
|-Ee PAT
|-E -e zz -e PAT
|-E -A 1 PAT
|-E -A1 PAT
|-E -m 1 PAT
|-i -E PAT
-c grep.patternType=extended|PAT
-c grep.patternType=extended|-G PAT
-c grep.patternType=perl|PAT
-c grep.extendedRegexp=true|PAT
-c grep.extendedRegexp=2|PAT
-c grep.extendedRegexp=false|PAT
-c grep.extendedRegexp=1k|PAT
-c grep.extendedRegexp=0x1|PAT
-c grep.extendedRegexp=+1|PAT
-c grep.extendedRegexp=-1|PAT
-c grep.extendedRegexp=0|PAT
-c grep.extendedRegexp=0x0|PAT
-c grep.extendedRegexp=0k|PAT
-c grep.extendedRegexp=|PAT
-c grep.extendedRegexp|PAT
|-E --max-c 5 PAT
-c grep.extendedRegexp=true|--no-fixed-strings PAT
-c grep.extendedRegexp=true|-G --no-basic-regexp PAT
-c grep.extendedRegexp=true|-G PAT
-c grep.patternType=extended|--no-fixed-strings PAT
-c grep.extendedRegexp=true -c grep.patternType=basic|-E --no-extended-regexp PAT
-c grep.extendedRegexp=true -c grep.patternType=default|PAT
|-E --after 1 PAT
|-E --thr 1 PAT
-c grep.extendedRegexp=true -c grep.patternType=basic|PAT
-c grep.patternType=basic -c grep.extendedRegexp=true|PAT
FORMS
checked=$((checked + 1))
if [ "$oracle_ere_seen" = 1 ] && [ "$oracle_bre_seen" = 1 ]; then
  printf '✓ oracle が ERE と ERE でない形の両方を出した\n'
else
  printf '✗ oracle が片方しか出さない (ERE=%s / それ以外=%s)。git の挙動か oracle の組み立てが変わった\n' "$oracle_ere_seen" "$oracle_bre_seen"; fail=$((fail + 1))
fi

# lib が欠けたら、知らせずに止まるのではなく stderr に warn を出す
mkdir -p "$TMP_ROOT/nolib/hooks/lib"
cp "$HOOK" "$TMP_ROOT/nolib/hooks/"
cp "$ROOT_DIR/_claude/hooks/lib/hook_io.sh" "$TMP_ROOT/nolib/hooks/lib/"
checked=$((checked + 1))
nolib_rc=0
nolib_out=$(jq -n --arg c "git grep -E '\\bFoo'" '{tool_name: "Bash", tool_input: {command: $c}}' |
  "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$TMP_ROOT/nolib/hooks/$(basename "$HOOK")" 2>"$TMP_ROOT/nolib.err") || nolib_rc=$?
if [ "$nolib_rc" -eq 0 ] && [ -z "$nolib_out" ] && grep -q 'shell_split.py が無い' "$TMP_ROOT/nolib.err"; then
  printf '✓ lib が無いときは stderr に warn を出す\n'
else
  printf '✗ lib が無いときの warn: rc=%s out=%s err=%s\n' "$nolib_rc" "$nolib_out" "$(cat "$TMP_ROOT/nolib.err")"; fail=$((fail + 1))
fi

checked=$((checked + 1))
if [ -e "$TMP_ROOT/hooks/lib/__pycache__" ]; then
  printf '✗ hooks/lib に __pycache__ ができた\n'; fail=$((fail + 1))
else
  printf '✓ hooks/lib に __pycache__ を作らない\n'
fi

printf '%s: checked=%d fail=%d\n' "$(basename "$0" .sh)" "$checked" "$fail"
[ "$checked" -gt 0 ] || { printf '✗ 検査が 1 件も走っていない\n'; exit 1; }
[ "$fail" -eq 0 ]
