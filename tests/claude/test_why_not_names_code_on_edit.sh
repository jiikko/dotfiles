#!/usr/bin/env bash
# _claude/hooks/why-not-names-code-on-edit.sh (PostToolUse(Write / Edit): 識別子を禁じるコメントを書いたら、その識別子を使う他の箇所を知らせる) の unit テスト。
#
# なぜ: 知らせが出なくなる退行は無音 (書き込みはそのまま通る)。新しく書いていないコメント・禁止でない文・コメントとテストの中の出現で
# 知らせる退行は雑音になり、読まれなくなる。どちらもテストでしか見えない。
# -e を付けない: 検査を `if` の外で落とすと、✗ を出す前にスクリプトごと終わる
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/why-not-names-code-on-edit.sh"
HOOK_TIMEOUT=10
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR" || exit 1
command -v jq >/dev/null 2>&1 || { echo "✗ jq が無い" >&2; exit 1; }

ok=0; fail=0
TMP_ROOT=$(mktemp -d); trap 'rm -rf "$TMP_ROOT"' EXIT
export TMPDIR="$TMP_ROOT" XDG_CACHE_HOME="$TMP_ROOT/cache"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE

R="$TMP_ROOT/repo"
mkdir -p "$R/Sources/A" "$R/Sources/B" "$R/Tests/ATests" "$R/docs"
printf 'struct Row {\n    var body: some View { Text(v).lineLimit(2).textSelection(.enabled) }\n}\n' > "$R/Sources/B/Row.swift"
printf '// textSelection はここでは説明だけ\nfunc onlyHere() {}\n' > "$R/Sources/B/Doc.swift"
printf 'func t() { _ = decodeLegacyImage(x) }\n' > "$R/Tests/ATests/T.swift"
printf 'struct Header {\n    let a = 1\n}\n' > "$R/Sources/A/Header.swift"
printf '# memo\n' > "$R/docs/memo.md"
( cd "$R" && git init -q . && git add -A && git commit -q -m init ) >/dev/null || { echo "✗ fixture の repo を作れない"; exit 1; }
F="$R/Sources/A/Header.swift"

session=0
run() { # run <tool_input の JSON> [同じ session なら same] → $out・$rc・$err
  [ "${2:-}" = same ] || session=$((session + 1))
  out=$(jq -n --argjson ti "$1" --arg s "s$session" '{session_id:$s, cwd:"/", hook_event_name:"PostToolUse", tool_name:"Edit", tool_input:$ti}' |
    "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$HOOK" 2> "$TMP_ROOT/err")
  rc=$?
  err=$(cat "$TMP_ROOT/err")
}
edit_input() { # edit_input <file> <old> <new>
  jq -n --arg f "$1" --arg o "$2" --arg n "$3" '{file_path:$f, old_string:$o, new_string:$n}'
}
pass() { echo "✓ $1"; ok=$((ok + 1)); }
ng() { echo "✗ $1"; printf '  rc=%s err=%s out=%s\n' "$rc" "$err" "$out"; fail=$((fail + 1)); }
context() { jq -r '.hookSpecificOutput.additionalContext // empty' <<< "$out" 2>/dev/null; }
expect_has() {
  if [ "$rc" -eq 0 ] && [ -z "$err" ] && grep -qF -- "$2" <<< "$(context)"; then pass "$1"; else ng "$1"; fi
}
expect_lacks() {
  if [ "$rc" -eq 0 ] && [ -z "$err" ] && ! grep -qF -- "$2" <<< "$out"; then pass "$1"; else ng "$1"; fi
}
expect_silent() {
  if [ "$rc" -eq 0 ] && [ -z "$err" ] && [ -z "$out" ]; then pass "$1"; else ng "$1"; fi
}

# 1. 識別子を禁じるコメントを足すと、その識別子をコードで使う他の箇所を出す (書いたファイル・コメントの中の出現は出さない)
NEW=$'    /// 🚨 省略表示中は `.textSelection(.enabled)` を付けないこと: はみ出た行が下に重なる。\n    let a = 1'
run "$(edit_input "$F" "    let a = 1" "$NEW")"
expect_has "禁じた識別子を使う他の箇所を出す" "Sources/B/Row.swift:2"
expect_lacks "コメントの中の出現は出さない" "Sources/B/Doc.swift"
if [ "$(jq -r '.hookSpecificOutput.hookEventName' <<< "$out" 2>/dev/null)" = PostToolUse ]; then pass "event の名前は PostToolUse"; else ng "event の名前は PostToolUse"; fi

# 2. 同じ session で同じ識別子を禁じても繰り返さない
run "$(edit_input "$F" "    let a = 1" "$NEW")" same
expect_silent "同じ session の同じ識別子は繰り返さない"

# 3. 禁止の形の無い文の識別子は見ない (同じブロックの別の文に禁止があっても)
run "$(edit_input "$F" "    let a = 1" $'    // 表示は `.textSelection(.enabled)` で選べる。ここは付け替えしない。\n    let a = 1')"
expect_silent "禁止の形の外の識別子は見ない"

# 4. 既に在ったコメント (old_string にもある行だけのブロック) は見ない
OLD=$'    /// `.textSelection(.enabled)` を付けないこと。\n    let a = 1'
run "$(edit_input "$F" "$OLD" $'    /// `.textSelection(.enabled)` を付けないこと。\n    let a = 2')"
expect_silent "新しく書いていないコメントは見ない"

# 5. テストの中でだけ使う識別子は出さない
run "$(edit_input "$F" "    let a = 1" $'    // `decodeLegacyImage` を呼ばない。向きを当てない。\n    let a = 1')"
expect_silent "テストのファイルの出現は出さない"

# 6. 一般の短い語 (大文字・_ が無く 10 字未満) は見ない
printf 'func run() { tick(1) }\n' > "$R/Sources/B/Tick.swift"; ( cd "$R" && git add -A && git commit -q -m tick ) >/dev/null
run "$(edit_input "$F" "    let a = 1" $'    // `tick` で待たない。\n    let a = 1')"
expect_silent "一般の短い語は見ない"

# 6b. 説明の文は禁止と読まない: 後ろに名詞が続く連体の形・間に別の述語が入る形
run "$(edit_input "$F" "    let a = 1" $'    // `textSelection` へ渡さない window は閉じる。`textSelection` が変わっても再読み込みしない。\n    let a = 1')"
expect_silent "連体の形と、間に別の述語が入る形は禁止と読まない"
# 6c. backtick の中の主な名前は `(` の前の最後の名前 (self. や型の名前を取らない)。コードの断片は飛ばす
run "$(edit_input "$F" "    let a = 1" $'    // `self.textSelection(.enabled)` を付けてはいけない。\n    let a = 1')"
expect_has "self. の後ろの名前と「てはいけない」の言い方を拾う" "\`textSelection\`"
run "$(edit_input "$F" "    let a = 1" $'    // `ScrollView { Text(t).textSelection(.enabled) }` にしない。\n    let a = 1')"
expect_silent "空白や { を含むコードの断片は飛ばす"
# 6d. 英語は backtick の直前の never / do not で数える
run "$(edit_input "$F" "    let a = 1" $'    // Never apply `textSelection` to truncated text.\n    let a = 1')"
expect_has "英語の never の後ろの識別子を拾う" "\`textSelection\`"

# 6e. 禁止の言い方の幅: 行末で折り返す形・読点の代わりの , と — ・英字の値を挟む形・点の付いた名前・@ の付いた名前・間の語が多い英語
printf '@MainActor final class M {\n    func go() { DispatchQueue.main.async {}; _ = [kSecAttrSynchronizable: true] }\n}\n' > "$R/Sources/B/Misc.swift"
( cd "$R" && git add -A && git commit -q -m misc ) >/dev/null
run "$(edit_input "$F" "    let a = 1" $'    // `textSelection` を使わない\n    // 使うと重なる\n    let a = 1')"
expect_has "行末で終わる禁止を拾う" "\`textSelection\`"
run "$(edit_input "$F" "    let a = 1" $'    // `textSelection` を使わない, 重なるので\n    let a = 1')"
expect_has "読点の代わりの , で切れる禁止を拾う" "\`textSelection\`"
run "$(edit_input "$F" "    let a = 1" $'    // `kSecAttrSynchronizable` を true にしない。\n    let a = 1')"
expect_has "英字の値を挟む禁止を拾う" "\`kSecAttrSynchronizable\`"
run "$(edit_input "$F" "    let a = 1" $'    // `DispatchQueue.main.async` を使わない。\n    let a = 1')"
expect_has "最後の名前が一般の語なら点ごとで引く" "\`DispatchQueue.main.async\`"
run "$(edit_input "$F" "    let a = 1" $'    // ここに `@MainActor` を付けない。\n    let a = 1')"
expect_has "先頭の @ を外して引く" "\`MainActor\`"
run "$(edit_input "$F" "    let a = 1" $'    // Do not key collections by `textSelection` here.\n    let a = 1')"
expect_has "英語の do not と識別子の間に 4 語まで挟める" "\`textSelection\`"
run "$(edit_input "$F" "    let a = 1" $'    // `textSelection` は存在しない。`kSecAttrSynchronizable` に依存しない。\n    let a = 1')"
expect_silent "存在しない・依存しないは禁止と読まない"
long=''; n=0
while [ "$n" -lt 3000 ]; do long+="x\`textSelection\`y"; n=$((n + 1)); done
run "$(edit_input "$F" "    let a = 1" "    // $long"$'\n    let a = 1')"
expect_silent "句点の無い長いコメントでも時間の上限の中で終わる"

# 7. Write は HEAD の中身と比べる: 新しい禁止のコメントは出し、在ったものだけなら出さない
CONTENT=$'struct Header {\n    // `textSelection` を付けない。重なる。\n    let a = 1\n}\n'
printf '%s' "$CONTENT" > "$F"
run "$(jq -n --arg f "$F" --arg c "$CONTENT" '{file_path:$f, content:$c}')"
expect_has "Write で書いた新しい禁止のコメントも見る" "Sources/B/Row.swift:2"
( cd "$R" && git add -A && git commit -q -m header ) >/dev/null
run "$(jq -n --arg f "$F" --arg c "$CONTENT" '{file_path:$f, content:$c}')"
expect_silent "Write で HEAD に既にあるコメントだけなら見ない"

# 8. コードでないファイル (md) は見ない
run "$(edit_input "$R/docs/memo.md" "# memo" $'# memo\n# `textSelection` を付けない。')"
expect_silent "コードでないファイルは見ない"

# 9. 壊れた入力・git の外のファイルでも rc=0 で stderr は空
out=$(printf 'not json' | "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$HOOK" 2> "$TMP_ROOT/err"); rc=$?; err=$(cat "$TMP_ROOT/err")
expect_silent "壊れた入力でも黙って rc=0"
printf '// x\n' > "$TMP_ROOT/out.swift"
run "$(edit_input "$TMP_ROOT/out.swift" "x" $'// `textSelection` を付けない。')"
expect_silent "git の外のファイルは見ない"

# 10. settings.json の PostToolUse の Write|Edit に配線してある・lib に __pycache__ を作らない
n=$(jq '[.hooks.PostToolUse[] | select(.matcher == "Write|Edit") | .hooks[] | select(.command == "~/dotfiles/_claude/hooks/why-not-names-code-on-edit.sh")] | length' "$ROOT_DIR/_claude/settings.json")
if [ "$n" = 1 ]; then pass "settings.json の PostToolUse (Write|Edit) に配線してある"; else rc=0; err=""; out="n=$n"; ng "settings.json の PostToolUse (Write|Edit) に配線してある"; fi
if [ ! -d "$ROOT_DIR/_claude/hooks/lib/__pycache__" ]; then pass "lib に __pycache__ を作らない"; else rc=0; err=""; out=""; ng "lib に __pycache__ を作らない"; fi

echo "---"
echo "ok=$ok fail=$fail"
[ "$fail" -eq 0 ]
