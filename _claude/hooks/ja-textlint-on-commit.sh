#!/usr/bin/env bash
# PostToolUse / PostToolUseFailure(Bash) フック: いま作った commit のメッセージと、その commit が足した Markdown の行に、
# 避ける語 (AI が書きがちな語・直訳・比喩・表示されない太字) があれば知らせる。
#
# なぜ: ja-textlint-on-edit.sh は Write / Edit にしか掛からない。コミットメッセージと、Bash (python・sed・heredoc) で書いた Markdown には
# 何も出ない (2026-12-22 に数えて、コミットメッセージ 309 本のうち 35 本に残っていた)。commit は書き方によらず通るので、push の前に知らせる。
#
# 🚨 **止めない (additionalContext だけ)**。当たりには残してよい語 (定義した用語・引用) が混ざる。どんな失敗も rc=0・stderr なし。
# 🚨 **知らせるのは commit が足した行だけ** (メッセージは全部の行)。検査を終えた中身は session に 1 回だけ (lib/ja_commit_text.py の冒頭)。
# 見る規則・依存とビルドの扱い・失敗の記録は lib/ja_lint.sh、commit の見つけ方と見ない commit は lib/fresh_commit.sh と lib/fresh_commit.py。
# 時間の配分 (hook の上限は 15 秒): 書き出し 4 + textlint 7。ja-writing lint は 1 件ごとに最大 1 + 1 秒で、hook を始めてから 12 秒を過ぎたら次の 1 件に進まない。
# 知らせは 1 件につき 10 行、全部で 30 行まで。残りは件数だけを出す。
#
# 検出しない形 (silent): commit の呼び出しと読めない起動 (スクリプトの中の commit。scripts/issue_done.sh など)・20 KB を超えるコマンド・
#   160KB か 3000 行を超えるファイル (合わせた大きさも同じ上限)・21 本目からの Markdown・vendor/ third_party/ testdata/ node_modules/ の下・
#   Markdown 以外のファイル (コードのコメント)・hook を始めてから 12 秒を過ぎた後のファイル (記録に残る)・
#   textlint か ja-writing lint が時間切れのとき (もう片方の知らせだけを出す。記録に残り、その中身は次の機会に検査し直す)・
#   textlint を起動できないとき (ja-writing lint の知らせだけを出す。記録に残り、その中身は検査を終えた扱いにして、同じ session では検査し直さない)・
#   同じ Bash の中で commit の後に worktree を消したとき (reflog ごと無くなる)・同じ Bash の後ろの rebase が 10 本以上を積み直したとき
# 分かっていて受ける形: Write / Edit で知らせた行を直さずに commit すると、もう 1 回出る /
#   共有の checkout で直前 120 秒以内にほかの人が commit していると、その commit も知らせる (reflog に誰の操作かが無い) /
#   同じ 120 秒の中で reset して作り直した commit は、捨てた方も知らせる / symlink の Markdown は、リンク先のパスの文字列を本文として見る

set -uo pipefail
unset CDPATH
export HOME="${HOME-}"

command -v python3 >/dev/null 2>&1 || exit 0
command -v git >/dev/null 2>&1 || exit 0
self=$(readlink -f "$0" 2>/dev/null) || exit 0
here=$(dirname "$self")
hook_repo=$(cd "$here/../.." && pwd -P) || exit 0
# shellcheck source=_claude/hooks/lib/fresh_commit.sh
. "$here/lib/fresh_commit.sh" 2>/dev/null || exit 0
fresh_commit_dirs "$here" || exit 0
# shellcheck source=_claude/hooks/lib/ja_lint.sh
. "$here/lib/ja_lint.sh" 2>/dev/null || exit 0
ja_lint_init "$hook_repo" || exit 0

started=0 # commit を見つけるまでの時間も数える (SECONDS は hook の起動から)
work=$(mktemp -d 2>/dev/null) || { ja_lint_warn mktemp "$?" "$started"; exit 0; }
trap 'rm -rf "$work"' EXIT
printf '%s' "$HOOK_INPUT" | "$JA_LINT_RUNTIMEOUT" 4 python3 -I -B "$here/lib/ja_commit_text.py" "$here/lib" "$work" \
  ${FRESH_COMMIT_DIRS[@]+"${FRESH_COMMIT_DIRS[@]}"} >/dev/null 2>&1 || ja_lint_warn commit-text "$?" "$started"

# 合わせた大きさも 1 本の上限に収める: textlint の時間は合計で伸びる。先頭 (メッセージ) から順に入れ、入らないものだけを外す
files=()
bytes=0
lines=0
for ((n = 1; ; n++)); do
  f="$work/$n.md"
  [ -f "$f" ] && [ -f "$work/$n.label" ] || break
  ja_lint_size_ok "$f" || continue
  b=$(wc -c <"$f"); l=$(wc -l <"$f")
  [ $((bytes + b)) -le "$JA_LINT_MAX_BYTES" ] && [ $((lines + l)) -le "$JA_LINT_MAX_LINES" ] || continue
  bytes=$((bytes + b)); lines=$((lines + l))
  files+=("$f")
done
[ "${#files[@]}" -gt 0 ] || exit 0

tl_rc=0
ja_lint_textlint 7 "$work/textlint.json" "${files[@]}" || { tl_rc=$?; : >"$work/textlint.json"; }
# 結果は全部のファイルの分が 1 つの配列なので、先に 1 本を 1 行 (1 件の配列) に分ける。
# 1 本ごとに全体を読み直すと、所要が本数と指摘の件数の積で伸び、本数の多い commit で後ろのファイルを見る前に時間が尽きる
if [ -s "$work/textlint.json" ]; then
  jq -c '.[] | [{filePath, messages: [.messages[] | {ruleId, line, column, message}]}]' "$work/textlint.json" >"$work/textlint.jsonl" 2>/dev/null ||
    { ja_lint_warn textlint-split "$?" "$started"; tl_rc=1; }
fi
parts=""
room=30
seen=() # 検査を終えた中身の印
for f in "${files[@]}"; do
  if [ $((SECONDS - started)) -ge 12 ]; then ja_lint_warn commit-budget 0 "$started"; break; fi
  base=${f%.md}
  # このファイルの行を取り出す。文の中の引用符は JSON では \" なので、filePath の終わりにしか当たらない
  grep -F "/${f##*/}\",\"messages\"" "$work/textlint.jsonl" >"$work/one.json" 2>/dev/null || : >"$work/one.json"
  jrc=0
  ja_lint_notices "$f" "$(cat "$base.dir")" "$base.json" "$work/one.json" "$work" >"$work/notice" || jrc=1
  if [ "$jrc" -eq 0 ] && [ "$tl_rc" -ne 1 ]; then seen+=("$(cat "$base.key")"); fi
  [ -s "$work/notice" ] || continue
  cap=$((room < 10 ? room : 10))
  parts+="$(cat "$base.label")
$(ja_lint_cap "$cap" <"$work/notice")
"
  shown=$(wc -l <"$work/notice")
  room=$((room - (shown < cap ? shown : cap)))
done
if [ "${#seen[@]}" -gt 0 ]; then
  python3 -I -B "$here/lib/session_marks.py" put claude-ja-lint-commit.seen "$(jq -r '.session_id // ""' <<<"$HOOK_INPUT" 2>/dev/null)" text "${seen[@]}" >/dev/null 2>&1
fi
[ -n "$parts" ] || exit 0

msg="ja-textlint: いま作った commit に、AI が書きがちな語・直訳・比喩・表示されない太字がある (数字は行)
${parts}起きていることの言葉に直す (skill ja-writing の規範 7)。言い換えると意味が変わる所 (定義した用語・引用・画面の文言) は元の語を残す。
メッセージは、それが自分の commit で、HEAD にあり、まだ push していないときだけ \`git commit --amend --only -F -\` で直す。push 済みなら直さず、次から避ける"
jq -n --arg c "$msg" --arg e "$(hook_event_name PostToolUse)" '{hookSpecificOutput: {hookEventName: $e, additionalContext: $c}}'
exit 0
