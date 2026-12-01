#!/usr/bin/env bash
# _claude/hooks/english-report-check.sh (Stop で、最後の応答が英語なら日本語で書き直させる) の unit テスト。
#
# なぜ: 判定を誤ると、英語の報告を素通しする (hook が無いのと同じ) か、識別子の多い日本語の報告を止める (毎回の書き直し) かになる。
# 止める・止めない境界と、block の続き・off・本文の取り方 (stdin / transcript) を固定する。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/english-report-check.sh"
if ! command -v python3 >/dev/null 2>&1; then echo "SKIP: python3 が無い環境"; exit 77; fi
command -v jq >/dev/null 2>&1 || { echo "✗ jq が無い" >&2; exit 1; }
unset CLAUDE_ENGLISH_REPORT_CHECK
WORK="$(mktemp -d "${TMPDIR:-/tmp}/english-report.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT
fails=0

# $1=期待 (block / pass) $2=名前 $3=stdin の JSON
expect() {
  local out err rc=0
  out=$(printf '%s' "$3" | "$HOOK" 2>"$WORK/err") || rc=$?
  err=$(cat "$WORK/err")
  if [ "$rc" -ne 0 ]; then echo "✗ $2: rc=$rc"; fails=$((fails+1)); return; fi
  local got=pass
  [ -n "$out" ] && got=$(jq -r '.decision // "?"' <<<"$out")
  if [ "$got" = "$1" ]; then echo "✓ $2"; else echo "✗ $2: 期待 $1 / 実際 $got (out=$out err=$err)"; fails=$((fails+1)); fi
}
msg() { jq -cn --arg m "$1" '{hook_event_name:"Stop", stop_hook_active:false, last_assistant_message:$m}'; }

EN='I checked the remote branch and it points at the same commit as the local one, so the push went through. The main checkout is up to date.'
expect block "英語の報告は止める" "$(msg "$EN")"
expect pass "日本語の報告は止めない" "$(msg 'リモートのブランチを確かめました。ローカルと同じ commit を指しているので、push は通っています。本体の checkout も追い付いています。')"

# 識別子・パス・コマンド・コードブロック・引用の多い日本語の報告 (本物の transcript で 0.11〜0.30 に落ちていた形)
JA_IDENT=$(cat <<'EOF'
`_lazy-lock.json` の差分はクリーンでした: flash / vim-ambiwidth / vim-terraform / vimdoc-ja の更新だけです。
ファイルは [device-log-for-pr.md](tmp/issue190-2026-11-24/device-log-for-pr.md) です。
plain テキストでも書いておきます:
ubiregi aws --profile ubiregi-developer iam list-users --output json
````
```sh
git push origin HEAD:master
```
This is a long English log line that should be ignored because it is inside the fence.
````
> The reviewer said this whole section is fine and nothing needs to change in English.
EOF
)
expect pass "識別子・コードブロック・引用の多い日本語の報告は止めない" "$(msg "$JA_IDENT")"

# 本文が英語で、コードブロックの中だけ日本語の応答は止める (コードブロックを除いて数えている)
EN_FENCE=$(printf '%s\n```\n%s\n```\n' "$EN" 'ここはコードブロックの中の日本語の文で、本文の言語の判定には数えない。ここはコードブロックの中の日本語の文で、本文の言語の判定には数えない。')
expect block "コードブロックの中の日本語は数えない" "$(msg "$EN_FENCE")"

expect pass "短い応答は判定しない" "$(msg 'Done. Pushed.')"
expect pass "block からの続きでは止めない" "$(jq -cn --arg m "$EN" '{stop_hook_active:true, last_assistant_message:$m}')"
expect pass "空の入力では何もしない" ''
expect pass "壊れた JSON では何もしない" '{'
CLAUDE_ENGLISH_REPORT_CHECK=off expect pass "CLAUDE_ENGLISH_REPORT_CHECK=off では止めない" "$(msg "$EN")"

# last_assistant_message が無いときは transcript の最後の assistant の text を読む。合成の応答 (<synthetic>) は飛ばす
tp="$WORK/t.jsonl"
{
  jq -cn --arg m "$EN" '{type:"assistant", message:{model:"claude", content:[{type:"text", text:$m}]}}'
  jq -cn '{type:"user", message:{content:[{type:"tool_result", content:"x"}]}}'
  jq -cn '{type:"assistant", message:{model:"claude", content:[{type:"tool_use", name:"Bash", input:{}}]}}'
} >"$tp"
expect block "transcript の最後の text が英語なら止める" "$(jq -cn --arg p "$tp" '{stop_hook_active:false, transcript_path:$p}')"
jq -cn '{type:"assistant", message:{model:"claude", content:[{type:"text", text:"確認しました。ローカルと同じ commit を指しているので、push は通っています。本体の checkout も追い付いています。"}]}}' >>"$tp"
jq -cn --arg m "You've hit your session limit · resets 5pm (Asia/Tokyo). Please wait and try again later on." '{type:"assistant", message:{model:"<synthetic>", content:[{type:"text", text:$m}]}}' >>"$tp"
expect pass "合成の応答を飛ばして、その前の日本語を読む" "$(jq -cn --arg p "$tp" '{stop_hook_active:false, transcript_path:$p}')"

# 本文を取れないときは止めずに warn を出す
printf '%s' '{"stop_hook_active":false,"transcript_path":"/nonexistent/x.jsonl"}' | "$HOOK" >"$WORK/out" 2>"$WORK/err"
if [ ! -s "$WORK/out" ] && grep -q '最後の応答の本文を取れなかった' "$WORK/err"; then echo "✓ 本文を取れないと warn を出して止めない"; else echo "✗ 本文を取れないとき: out=$(cat "$WORK/out") err=$(cat "$WORK/err")"; fails=$((fails+1)); fi

# 配線: settings.json の Stop から呼ばれている
if jq -e '[.hooks.Stop[].hooks[].command] | index("~/dotfiles/_claude/hooks/english-report-check.sh")' "$ROOT_DIR/_claude/settings.json" >/dev/null; then
  echo "✓ settings.json の Stop に配線されている"
else
  echo "✗ settings.json の Stop に english-report-check.sh が無い"; fails=$((fails+1))
fi

[ "$fails" -eq 0 ] || { echo "✗ english-report-check: $fails 件失敗"; exit 1; }
echo "OK: english-report-check"
