#!/usr/bin/env bash
#
# PreToolUse(Bash) フック: 検査 (lint・テスト・ビルド) の出力を、ファイルへ保存せずに head / tail / grep などへ直接流す Bash を見つけたら知らせる。
#
# なぜ: 削った出力では赤の原因が見えず、再実行で緑になると原因が失われる (`| tail -3` で落ちたテストの名前を失い、13 回回しても再現しなかった)。
# 規範は _claude/rules/verify-execution-not-just-exit-code.md の「検証コマンドの出力を tail / head / grep で削って読まない」にあるが、文だけでは
# 4 回破られた。
#
# 🚨 止めない (additionalContext だけ)。検査の出力を `grep -c` で数えるだけ・短い出力を head で見るだけの正当な使い方があり、止めると
#   回避の書き方 (変数に入れて echo する等) を誘う。
#
# ## 脅威モデル (adversarial-review-own-safeguards.md §8)
#
# 知らせるのは「1 本の Bash の中で、検査のコマンドの出力を、最初のパイプの先の削る道具へ直接渡す」形だけ。heredoc の本文を落とした文字の上で:
#   1. 区切り (行頭・; & | ( { 改行) の後に、前置き (lib/check_cmd_vocab.sh) と検査の語 (同じ lib)
#   2. その単純コマンドの後ろの最初の `|` / `|&`
#   3. パイプの先の最初の語が削る道具 (head・tail・grep・egrep・fgrep・rg・sed・awk・cut)
# 検査の語で始まるが検査でないコマンドは、最初の引数で外す (go version・go env・go list・go doc・go mod・make -n・make -p・make help・
# npm view・npm ls・… の一覧は下の NONCHECK)。
# シェルの構文を真似て解釈しない (引用符・コメント・グループの段を追わない。deny-piped-push-then-destroy.sh の冒頭と同じ理由)。
#
# ## 知らせない形 (意図的)
#   - 保存してから読む形: `… > log 2>&1` の後の別のコマンドの grep / tail、`| tee <file> | tail` (最初のパイプの先が tee)
#   - 検査を変数・関数・別のスクリプト (`bash tests/x.sh`・`bin/` の検査) の中から呼ぶ形、検査の語の一覧に無いコマンド
#   - 検査でないコマンドの出力を削る形 (`git log | head`)
#
# ## 分かっていて受ける偽陽性 (字面で見る代わり)
#   - 引用符・コメントの中に同じ並びを書いた形 (`echo "make test | tail"`)
#   - NONCHECK に無い、検査の語で始まる検査でないコマンド
#
# 判定できないとき (jq が無い・lib が読めない・awk が失敗した・入力が大きすぎる) は何も言わずに通す (知らせるだけの hook なので fail-open)。
#
# 入力: PreToolUse の hook JSON (stdin)。.tool_input.command を見る。
# 出力: 当たったときだけ additionalContext の JSON。それ以外は無出力 exit 0。
set -uo pipefail

# shellcheck source=_claude/hooks/lib/hook_io.sh
. "$(dirname "$0")/lib/hook_io.sh" 2>/dev/null || exit 0
# shellcheck source=_claude/hooks/lib/check_cmd_vocab.sh
. "$(dirname "$0")/lib/check_cmd_vocab.sh" 2>/dev/null || exit 0
hook_read_bash_command || exit 0
cmd=$HOOK_CMD
case "$cmd" in *'|'*) ;; *) exit 0 ;; esac

# 大きすぎる入力は見ない。/bin/bash 3.2 の置換は `>&` が数千個並ぶ 6KB 程度の入力でも 5 秒かかり、10 秒の timeout まで Bash の呼び出しを待たせる
# (殺されても知らせが出ないだけ)。知らせるだけの hook なので、普段のコマンドに足りる 32KB で諦める
[ "${#cmd}" -le 32768 ] || exit 0

cmd="${cmd//\\$'\n'/ }"
body=$(hook_strip_heredocs "$cmd") || exit 0

# 同じ単純コマンドの続きを切らないリダイレクトの & を畳む (`2>&1` の & を区切りと読まない)
text="$body"
text="${text//>&/> }"
text="${text//<&/< }"
text="${text//&>/ >}"

NL=$'\n'
TRUNC='(head|tail|grep|egrep|fgrep|rg|sed|awk|cut)'
# BASH_REMATCH: [4] 以降の番号は CHECK_CMD_PREFIX の中の括弧の数で動くので、検査の語と引数は名前の付いた位置を数えずに後で切り出す
RE="(^|[;&|(\\{${NL}])[[:blank:]]*${CHECK_CMD_PREFIX}([^[:space:]|;&]*/)?${CHECK_CMD_WORDS}(([[:blank:]][^|;&${NL}]*)?)\\|&?[[:space:]]*([^[:space:]|;&]*/)?${TRUNC}([^[:alnum:]_.-]|\$)"
# 検査の語で始まるが検査でないもの: 語と最初の引数の組
NONCHECK='^([^[:space:]]+[[:blank:]]+(-h|--help|-help|-v|--version|-version)|go[[:blank:]]+(version|env|list|doc|mod|help|run|tool|fmt|work|generate|install|get|clean)|make[[:blank:]]+(-s[[:blank:]]+)?(-n|-p|-q|--dry-run|--just-print|help)|(npm|pnpm|yarn)[[:blank:]]+(view|info|ls|list|why|outdated|config|bin|root|run[[:blank:]]*$)|cargo[[:blank:]]+(--list|tree)|swift[[:blank:]]+package[[:blank:]]+(describe|show-dependencies|dump-package)|golangci-lint[[:blank:]]+linters|xcodebuild[[:blank:]]+(-showsdks|-list|-showBuildSettings))([^[:alnum:]_-]|$)'

hit=""
rest="$text"
guard=0
while [[ "$rest" =~ $RE ]]; do
  m=${BASH_REMATCH[0]}
  guard=$((guard + 1))
  [ "$guard" -le 200 ] || break
  # 照合した区間から、検査の語から最初のパイプの手前までを切り出す (前置きを剥ぐ)
  seg=${m%%|*}
  if [[ "$seg" =~ (^|[^[:alnum:]_.-])(${CHECK_CMD_WORDS}([[:blank:]].*)?)$ ]] || [[ "$seg" =~ /(${CHECK_CMD_WORDS}([[:blank:]].*)?)$ ]]; then
    core=${BASH_REMATCH[2]:-${BASH_REMATCH[1]}}
  else
    core=$seg
  fi
  core=${core#"${core%%[![:blank:]]*}"}
  if ! [[ "$core" =~ $NONCHECK ]]; then
    hit=$m
    break
  fi
  # 検査でないコマンドだった区間の後ろから、次の検査を探す (`go version | head; make test | tail`)
  rest=${rest#*"$m"}
done
[ -n "$hit" ] || exit 0

snippet=$(printf '%s' "$hit" | tr '\n' ' ' | sed -E 's/^[;&|({[:blank:]]+//' | cut -c1-120)
msg="検査の出力を保存せずに削っています (\`$snippet\`)。削った出力では赤の原因が見えず、再実行で緑になると原因を失います。\
保存してから読んでください: <検査> > <本体 checkout>/tmp/<作業名>-<日付>/x.log 2>&1; rc=\$?; tail -n 20 <そのログ> (置き場は ~/.claude/CLAUDE.md「一時ファイルの配置」)。\
数えるだけ・短い出力を見るだけで原因を失う心配が無いなら、このまま進めてよい。規範: _claude/rules/verify-execution-not-just-exit-code.md"
jq -n --arg c "$msg" '{hookSpecificOutput: {hookEventName: "PreToolUse", additionalContext: $c}}' 2>/dev/null || exit 0
exit 0
