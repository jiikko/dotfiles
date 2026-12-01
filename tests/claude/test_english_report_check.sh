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
# shellcheck source=bin/lib/runtimeout.sh
source "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR"
unset CLAUDE_ENGLISH_REPORT_CHECK
WORK="$(mktemp -d "${TMPDIR:-/tmp}/english-report.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT
fails=0

# $1=期待 (block / pass) $2=名前 $3=stdin の JSON
expect() {
  local out err rc=0
  # hang guard: 2 乗の退行は 6 万字の入力で 4〜90 秒かかった (直した後は 0.03 秒以下)。合否は時間でなく rc=124 (時間切れ) で見る。
  # 上限を 5 秒にしない: fence を正規表現で除く退行 (6 万字で 4 秒) が収まって緑になる
  out=$(printf '%s' "$3" | "$RUNTIMEOUT" 2 "$HOOK" 2>"$WORK/err") || rc=$?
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

expect pass "短い応答は判定しない" "$(msg 'Pushed it. Waiting for the CI now.')"

# 日本語の字に空白なしで続けた識別子・パスも除く (空白で区切った語だけを除くと、短い日本語の報告が英語に見える)
expect pass "日本語に続けて書いた識別子は数えない" "$(msg 'src/glogx/internal/app/cleanup_latch.goとsrc/glogx/internal/view/render_header.goを直し、_claude/hooks/lib/english_report_check.pyも合わせました。')"
# 閾値 (0.3) の両側: 0.24 は止め、0.33 は止めない
expect block "日本語の字の割合 0.24 の応答は止める" "$(msg 'リモートのブランチを確かめました。結果です。I checked the remote branch and it points at the same commit, so it went through.')"
expect pass "日本語の字の割合 0.33 の応答は止めない" "$(msg 'リモートのブランチを確かめ、本体の作業場所も追い付かせました。I checked the remote and it points at the same commit, so it went through.')"
# 機能語の数 (3) の両側。大文字で始まる機能語も数える
expect pass "日本語の字がある応答で機能語が 2 語なら止めない" "$(msg 'リモートのブランチを確かめました。Remote branch matches local commit; push succeeded and CI passed now.')"
expect block "日本語の字がある応答で機能語が 3 語なら止める" "$(msg 'リモートのブランチを確かめました。Remote branch matches the local commit; push succeeded and CI passed now.')"
expect block "大文字で始まる機能語も数える" "$(msg 'リモートのブランチを確かめました。The Remote Branch Matches Local. It Pushed Fine. The CI Passed Quickly.')"
# 日本語の字が少ない (割合 0.1 未満の) 応答は、機能語の少ない電報調でも止める。0.1 の両側
expect block "日本語の字が無い電報調の英語は止める" "$(msg 'Fixed hook regex. Added tests. Updated docs. Ran lint. Pushed changes. Verified CI. All green now.')"
expect block "日本語の字が 1 語だけの電報調の英語は止める" "$(msg 'Fixed hook regex. Added tests. Updated docs. Ran lint. Pushed changes. Verified CI. All green now. 完了')"
expect block "割合 0.09 の電報調は機能語が少なくても止める" "$(msg '結果の要約です: Fixed hook regex. Added tests. Updated docs. Ran lint. Pushed changes. Verified CI now.')"
expect pass "割合 0.13 で機能語の無い応答は止めない" "$(msg '結果をまとめます: Fixed hook regex. Added tests. Updated docs. Ran lint. Pushed changes.')"
# 直後に (空白を挟んで) 日本語の字が続く A・I・No は機能語に数えない (日本語の報告で機能語の数を水増しすると、字の割合が閾値の近い報告を止める)
expect pass "A案・I案・No案 は機能語に数えない" "$(msg 'リモートを確かめました。A案 matches remote; I案 fails on CI. No案 also passes lint checks here today.')"
expect pass "Aさん・Iターン (かなが続く) は機能語に数えない" "$(msg 'リモートを確かめました。Aさん matches remote; Iターン fails on CI. Noタッチ also passes lint checks here today.')"
expect block "冠詞の後ろに日本語の語を置いた英語の報告は止める" "$(msg 'Fixed the 新着 tab, the 既読 marker, the 一覧 view, plus the 詳細 pane. Pushed; CI green.')"
expect pass "A 案 (空白を挟む) は機能語に数えない" "$(msg 'A 案 と B 案 を比べました。A 案 は Lint, Tests, Bench, unused, Issues, dupscan gate が success、B 案 は Tests が failure です。A 案 にします。')"
# fence は開きと同じ字の行でしか閉じない (``` の中の ~~~ の行で閉じると、後ろの英文を本文として数える)
MIXED_FENCE=$(printf '%s\n%s\n%s\n%s\n%s\n%s\n' 'ログを貼ります。' '```' '~~~' "$EN" '```' '上のログのとおり、push は通っています。本体の checkout も追い付いています。')
expect pass "backtick の fence は ~~~ の行では閉じない" "$(msg "$MIXED_FENCE")"
# info string の付いた行 (```bash) は閉じにしない
INFO_LINE=$(printf '%s\n%s\n%s\n%s\n%s\n%s\n' 'ログを貼ります。' '```' '```bash' "$EN" '```' '上のログのとおり、push は通っています。本体の checkout も追い付いています。')
expect pass "info string の付いた行では fence は閉じない" "$(msg "$INFO_LINE")"
# 行の頭のインラインコード (3 つの backtick で囲んだ語) は fence の開きにしない (開きと読むと、後ろの本物の fence と組が食い違う)
INLINE_HEAD=$(printf '%s\n%s\n%s\n%s\n%s\n' '```make test``` を回しました。結果は次のとおりです:' '```' "$EN" '```' '以上で、失敗は TestFoo の 1 件だけです。原因は初期化の漏れなので直します。')
expect pass "行の頭の 3 つの backtick のインラインコードは fence にしない" "$(msg "$INLINE_HEAD")"
# 閉じない fence の後ろは全部コードとして除く
expect pass "閉じない fence の後ろの英文は数えない" "$(msg "$(printf '%s\n%s\n%s\n' '次のログを貼ります。テストの出力です。' '```' "$EN")")"
# 長い記号の連なり・長い backtick の行でも、時間の上限 (expect の hang guard) に届かない
expect pass "長い記号の連なりで時間切れにならない" "$(msg "$(printf '%60000s' '' | tr ' ' '=')")"
expect pass "長い backtick の行で時間切れにならない" "$(msg "$(printf '%60000s' '' | tr ' ' '`')")"
expect pass "長い ~ の行で時間切れにならない" "$(msg "$(printf '%60000s' '' | tr ' ' '~')")"
# 閉じない fence の開きの行の繰り返し (正規表現で fence を除くと 2 乗になる形)。止める側の経路も通す
FENCE_LINES=$(for _ in $(seq 12000); do printf '```a\n'; done)
expect pass "閉じない fence の開きの行が並んでも時間切れにならない" "$(msg "$FENCE_LINES")"
expect block "英文の後に閉じない fence の開きの行が並んでも時間切れにならない" "$(msg "$EN
$FENCE_LINES")"
# 英単語でできた識別子 (URL・ファイル名) も除く。機能語を含むので、除かないと英語に見える
expect pass "日本語に続けて書いた英単語の URL は数えない" "$(msg '手順はhttps://example.com/docs/how-to-push-it-to-the-main-branch-and-then-wait-for-the-ci.htmlにあります。')"
# 英語の用語が並ぶだけの短い日本語の報告は、字の割合が低くても機能語が無いので止めない
expect pass "英語の用語が並ぶだけの日本語の報告は止めない" "$(msg 'make test は green。Lint, Tests, Bench, unused の CI も全部 success でした。push 済みです。')"
# インラインコードの中の英文は数えない
expect pass "インラインコードの中の英文は数えない" "$(msg '次の行を足しました: `if the user is not in the list and the flag is set, then skip it for now`。テストは通っています。')"
# 開きより長い fence で閉じた後の英文は本文として数える
EN_LONGCLOSE=$(printf '%s\n%s\n%s\n%s\n' '```sh' 'git push' '````' "$EN")
expect block "開きより長い fence で閉じた後の英文は数える" "$(msg "$EN_LONGCLOSE")"
# 日本語の語が少し混ざった英語の報告も止める (本物で英語と言われた応答の割合は 0.07 以下、止めた英語の報告の最大は 0.16)
expect block "日本語の語が少し混ざった英語の報告は止める" "$(msg 'The new tab (新着のタブ) is committed in its worktree but not pushed yet, and I am still waiting for the review (敵対的レビュー) to finish.')"
expect pass "block からの続きでは止めない" "$(jq -cn --arg m "$EN" '{stop_hook_active:true, last_assistant_message:$m}')"
expect pass "空の入力では何もしない" ''
expect pass "壊れた JSON では何もしない" '{'
CLAUDE_ENGLISH_REPORT_CHECK=off expect pass "CLAUDE_ENGLISH_REPORT_CHECK=off では止めない" "$(msg "$EN")"

# last_assistant_message が無いときは transcript の最後の assistant の行の text を読む
tp="$WORK/t.jsonl"
on_transcript() { jq -cn --arg p "$tp" '{stop_hook_active:false, transcript_path:$p}'; }
jq -cn '{type:"assistant", message:{model:"claude", content:[{type:"tool_use", name:"Bash", input:{}}]}}' >"$tp"
jq -cn --arg m "$EN" '{type:"assistant", message:{model:"claude", content:[{type:"text", text:$m}]}}' >>"$tp"
expect block "transcript の最後の行の text が英語なら止める" "$(on_transcript)"
# 最後の行に text が無い (thinking・tool_use で終わった) ターンは、前のターンの text を拾わずに見送る
{
  jq -cn '{type:"user", message:{content:"次をお願い"}}'
  jq -cn '{type:"assistant", message:{model:"claude", content:[{type:"thinking", thinking:"..."}]}}'
} >>"$tp"
expect pass "最後の行に text が無ければ前のターンの英語を拾わない" "$(on_transcript)"
# 最後の行が合成の応答 (<synthetic>) なら、それも前の行も読まずに見送る。dict でない行・message が dict でない行でも落ちない
{
  jq -cn --arg m "$EN" '{type:"assistant", message:{model:"claude", content:[{type:"text", text:$m}]}}'
  jq -cn --arg m "API Error: the server is overloaded and it will be back soon, so please try again in a moment." '{type:"assistant", message:{model:"<synthetic>", content:[{type:"text", text:$m}]}}'
  echo '"assistant"'
  echo '{"type":"assistant","message":"assistant"}'
} >>"$tp"
expect pass "最後の行が合成の応答なら、それも前の行の英語も読まない" "$(on_transcript)"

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
