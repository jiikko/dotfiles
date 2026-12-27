#!/usr/bin/env bash
# _claude/hooks/next-step-check.sh (Stop で、次の行動を予告して終わろうとしたターンを 1 度だけ差し戻す) の unit テスト。
# test-scope: reads _claude/hooks/lib/next_step_check.py _claude/hooks/lib/transcript_bash.py
# なぜ: 差し戻さないと、頼まれた作業が利用者の気づくまで止まる。差し戻しすぎると、正しい終わりが 1 ターン延びるか、終われなくなる。
# 言い切りの境界・差し戻さない場合・同じ利用者の文での 2 度目・記録の中身を固定する。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/next-step-check.sh"
if ! command -v python3 >/dev/null 2>&1; then echo "SKIP: python3 が無い環境"; exit 77; fi
command -v jq >/dev/null 2>&1 || { echo "✗ jq が無い" >&2; exit 1; }
# shellcheck source=bin/lib/runtimeout.sh
source "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR"
unset CLAUDE_NEXT_STEP_CHECK
export TZ=Asia/Tokyo
WORK="$(mktemp -d "${TMPDIR:-/tmp}/next-step.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT
export XDG_CACHE_HOME="$WORK/cache"
LOG="$XDG_CACHE_HOME/claude-next-step-check.log"
TP="$WORK/t.jsonl"
fails=0

ok() { echo "✓ $1"; }
ng() { echo "✗ $1"; fails=$((fails + 1)); }

# 会話の記録に足す行
human() { jq -cn --arg id "$1" '{type:"user", uuid:$id, promptSource:"typed", origin:{kind:"human"}, message:{role:"user", content:"お願い"}}' >>"$TP"; }
queued() { jq -cn --arg id "$1" '{type:"attachment", uuid:$id, attachment:{type:"queued_command", commandMode:"prompt", origin:{kind:"human"}, prompt:"お願い"}}' >>"$TP"; }
notified() { jq -cn '{type:"user", uuid:"n1", promptSource:"system", origin:{kind:"task-notification"}, message:{role:"user", content:"完了"}}' >>"$TP"; }
desktop_notified() { jq -cn '{type:"user", uuid:"n2", promptSource:"sdk", origin:{kind:"task-notification"}, message:{role:"user", content:"完了"}}' >>"$TP"; }
sdk() { jq -cn --arg t "$1" '{type:"user", uuid:"p1", promptSource:"sdk", turnOrigin:"sdk", message:{role:"user", content:[{type:"text", text:$t}]}}' >>"$TP"; }
sdk_command() { jq -cn '{type:"user", uuid:"p2", turnOrigin:"sdk", message:{role:"user", content:"<command-message>hello</command-message>\n<command-name>/hello</command-name>"}}' >>"$TP"; }
old_desktop() { jq -cn '{type:"user", uuid:"p3", promptSource:"sdk", message:{role:"user", content:"お願い"}}' >>"$TP"; }
summary() { jq -cn '{type:"user", uuid:"m1", turnOrigin:"sdk", isCompactSummary:true, message:{role:"user", content:"これまでの要約"}}' >>"$TP"; }
tool() { jq -cn '{type:"assistant", message:{role:"assistant", content:[{type:"text", text:"読みます"}, {type:"tool_use", name:"Bash", input:{}}]}}' >>"$TP"; }
blocked_by() { # 1 つの終わりを差し戻した hook
  local h; for h in "$@"; do jq -cn --arg h "$h" --arg e "${EVENT:-Stop}" '{type:"attachment", attachment:{type:"hook_blocking_error", hookEvent:$e, toolUseID:$e, blockingError:{blockingError:"x", command:"~/dotfiles/_claude/hooks/\($h)"}}}' >>"$TP"; done
}
# 利用者の文が 1 つある、まだ差し戻していない session。記録には、読めない行も混ざる
fresh() { rm -rf "$XDG_CACHE_HOME"; printf '["human"]\n{"origin":{"kind":"human"\n\xff"human"\n' >"$TP"; human h1; }
# $1=最後の応答 $2=入力を変える jq の式
stop() {
  jq -cn --arg m "$1" --arg p "$TP" '{hook_event_name:"Stop", session_id:"s1", transcript_path:$p, stop_hook_active:false, permission_mode:"auto",
    last_assistant_message:$m, background_tasks:[], session_crons:[]}' | jq -c "${2:-.}"
}
# $1=期待 (block / pass) $2=名前 $3=stdin の JSON $4=stderr に出るはずの語 (渡さなければ、stderr が空であることを見る)
expect() {
  local out rc=0 got=pass err
  # hang guard: 長い入力でも 0.2 秒で終わる。合否は時間でなく rc=124 (時間切れ) で見る
  out=$(printf '%s' "$3" | "$RUNTIMEOUT" 5 "$HOOK" 2>"$WORK/err") || rc=$?
  err=$(cat "$WORK/err")
  printf '%s' "$out" >"$WORK/out"
  [ -z "$out" ] || got=$(jq -r '.decision // "?"' <<<"$out") || got="JSON でない"
  if [ "$rc" -ne 0 ] || [ "$got" != "$1" ]; then ng "$2: 期待 $1 / 実際 $got rc=$rc (out=$out err=$err)"
  elif [ -z "${4:-}" ] && [ -n "$err" ]; then ng "$2: stderr に出た: $err"
  elif [[ "$err" != *"${4:-}"* ]]; then ng "$2: stderr に「$4」が無い: $err"
  else ok "$2"; fi
}
# $1=名前 $2=記録の全部に当てる jq の式 (真なら通る)
logged() {
  if jq -se "$2" "$LOG" >/dev/null 2>&1; then ok "$1"; else ng "$1: $(cat "$LOG" 2>&1)"; fi
}
unlogged() { if [ ! -e "$LOG" ]; then ok "$1"; else ng "$1: $(cat "$LOG")"; fi; }
STEP='次は **302** に入ります。'

while IFS= read -r text; do fresh; expect block "差し戻す: $text" "$(stop "$(printf '%b' "$text")")"; done <<'EOF'
次は **302** に入ります。
残りの 2 件を直します
検査は通りました。\n\n次は B に着手します。
次は、残りの画面をまとめて確認します（30 分ほど）。
次は B を直します（30 分ほど）。
続けて B を実装します。ここまでの結果は issue に書いてあります。
このまま 2 段目へ進みます。
次に、`make test` を実行します。
次は B に着手します。\n\n> 前の報告の引用です。
まず設定の読み込みから始めます。
調査をサブエージェント 3 体に出します。
見本の画面を作ります。
次は、利用者の設定を読み込む所と画面に出す所の両方を、まとめて見直します。
起動したときに落ちる不具合は直しました。残りの 2 件に着手します。
起動したときに落ちる不具合は直しました。続けて B を実装します。結果は issue に書いてあります。
A は終わりました、次は B に着手します（30 分ほど）。
次は、利用者の設定を読み込む所と、画面に出す所と、保存する所と、別の端末へ送る所の 4 つに分かれている同じ判定を、1 つの関数にまとめて直します（30 分ほど）。
次は、落ちてはならない検査を直します（30 分ほど）。
EOF
while IFS= read -r text; do fresh; expect pass "差し戻さない: $text" "$(stop "$(printf '%b' "$text")")"; done <<'EOF'
直して push しました。CI も全部通っています。
次にこのファイルを触るときは、先に古い検査を直します。
引き続き CI の結果を見ます。
進めてよければ、次はそちらを片付けます。
CI が緑になったら、次は B に入ります。
問題が無いなら、次は B に入ります。
レビューが済んだら B に着手します。
CI が終わり次第、マージに進みます。
ご確認後、実装に入ります。
アプリを開くと、前回の位置から再生を始めます。
次回は、残りの 3 画面を直します。
今後は push の前に必ず lint を回します。
残りはお任せします。
次は実機での確認をお願いします。
次は B に入ります。先に A を直しますか？
次は B に入ります。先に A の設定を見てください。
いまは承認待ちです。次は B に入ります。
次は B に入ります。\n\nここまでの検査は全部通りました。
次は B です。22:30 に残りの検査を回します。
CI が終わると、自動で残りを片付けます。
直した文はこれです。\n\n> 次は B に着手します。
応答の例です。\n\n```\n次は B に着手します。\n```
`次は B に着手します。` のような文で終わったときに差し戻す検査です。
この hook は会話の記録を読みます。見つからなければ何も書きません。
終わるたびに記録を読みます。
保存の前に入力の形を確かめますが、送信はしません。
検査が終わったら B に着手します。
失敗した場合は、原因の調査を始めます。
結果が出そろったら、ここに書き足します。次は B に着手します。
次は B に着手します。この順でよいですか。
EOF

fresh; expect pass "背景の仕事が動いている" "$(stop "$STEP" '.background_tasks=[{id:"a", status:"completed"}, {id:"b", status:"running"}]')"
fresh; expect pass "背景の仕事が始まるのを待っている" "$(stop "$STEP" '.background_tasks=[{id:"a", status:"pending"}]')"
fresh; expect block "背景の仕事が全部終わっている" "$(stop "$STEP" '.background_tasks=[{id:"a", status:"completed"}, {id:"b", status:"failed"}, {id:"c", status:"killed"}]')"
fresh; expect pass "予約がある" "$(stop "$STEP" '.session_crons=[{id:"a", schedule:"7 8 28 12 *"}]')"
fresh; expect pass "plan mode" "$(stop "$STEP" '.permission_mode="plan"')"
fresh; expect pass "本文の無い終わり" "$(stop "$STEP" 'del(.last_assistant_message)')"
fresh; expect block "ほかの hook の差し戻しの続きでも差し戻す" "$(stop "$STEP" '.stop_hook_active=true')"
fresh; CLAUDE_NEXT_STEP_CHECK=off expect pass "CLAUDE_NEXT_STEP_CHECK=off" "$(stop "$STEP")"
fresh; expect pass "背景の仕事の欄が無い" "$(stop "$STEP" 'del(.background_tasks)')"
expect pass "背景の仕事の欄が無い (2 度目)" "$(stop "$STEP" 'del(.background_tasks)')"
logged "欄が無いことは、session ごとに 1 度だけ warn に残す" 'length==1 and .[0].event=="warn" and (.[0].reason | contains("background_tasks"))'

# 同じ利用者の文の下では 1 度だけ。通知で始まったターンも同じ文の下に数える
fresh
expect block "1 度目" "$(stop "$STEP")"
if jq -e '.reason | contains("「次は 302 に入ります。」") and contains("今その 1 手目を実行する")' "$WORK/out" >/dev/null; then ok "差し戻す文に、予告の文とやることを書く"; else ng "差し戻す文に、予告の文とやることを書く: $(cat "$WORK/out")"; fi
if jq -e '.reason | contains("ほかの Stop hook の求めも届いていれば") and contains("待っているなら") and contains("予告ではなかったなら")' "$WORK/out" >/dev/null; then ok "差し戻す文に、ほかの hook の求めとの順と、続きをしなくてよい場合を書く"; else ng "差し戻す文に、ほかの hook の求めとの順と、続きをしなくてよい場合を書く: $(cat "$WORK/out")"; fi
# shellcheck disable=SC2016  # $now は jq の変数
logged "差し戻しを記録する" '. as $all | now as $now | length==1 and (.[0] | .event=="blocked" and .session=="s1" and .human=="h1" and .step=="次は 302 に入ります。"
  and ((.at | sub("\\.[0-9]+Z$"; "Z") | fromdateiso8601) - $now | fabs < 3600))'
case "$(ls -l "$LOG")" in -rw-------*) ok "応答の文が入る記録は、本人だけが読める" ;; *) ng "応答の文が入る記録は、本人だけが読める: $(ls -l "$LOG")" ;; esac
blocked_by next-step-check.sh; EVENT=PostToolUse blocked_by lint.sh
expect pass "同じ文の下の 2 度目" "$(stop "$STEP" '.stop_hook_active=true')"
logged "続きで道具を使わず、また予告で終わったことを記録する" 'length==2 and (.[1] | .event=="continued" and .tools==0 and .again and .others==[] and (.interrupted | not)) and .[1].blocked_at==.[0].at'
notified
expect pass "通知で始まったターンでも、同じ文の下なら 2 度目" "$(stop "$STEP")"
logged "続きの記録は 1 度だけ" 'length==2'
human h2
expect block "次の利用者の文の下では、もう 1 度差し戻す" "$(stop "$STEP")"
tool; tool; queued h3; tool
expect pass "差し戻しの後の、正しい終わり" "$(stop '直して push しました。')"
logged "続きで使った道具だけを数える (途中で打たれた利用者の文の後は数えない)" 'length==4 and (.[3] | .event=="continued" and .tools==2 and .interrupted and (.again | not)) and .[3].blocked_at==.[2].at'
expect block "途中で打たれた利用者の文の下でも、1 度差し戻す" "$(stop "$STEP")"
: >"$TP"
expect pass "会話の記録が短くなった" "$(stop '直して push しました。')"
logged "数えられないことを 0 回と書かない" '.[-1] | .event=="continued" and .tools==null'
fresh; expect block "続きを止められる差し戻し" "$(stop "$STEP")"
tool; human h2; tool
expect pass "止めて打たれた文の後の、正しい終わり" "$(stop '直して push しました。')"
logged "続きを止めて打たれた利用者の文の後も数えない" '.[-1] | .event=="continued" and .tools==1 and .interrupted'
fresh; expect block "長い予告" "$(stop "$(printf 'あ%.0s' $(seq 300))に入ります。")"
logged "長い予告は 200 字までを残す" '.[0].step | length==200'
fresh; expect block "分かれる前の session" "$(stop "$STEP")"
expect block "写された同じ文でも、別の session なら数えない" "$(stop "$STEP" '.session_id="s2"')"

# ほかの hook と同じ終わりを差し戻した回は数えない。どのみちターンは続いていて、そちらの求めだけを済ませて同じ予告で終わることがある
fresh
expect block "ほかの hook と同じ終わりの差し戻し" "$(stop "$STEP")"
blocked_by commit-followup-check.sh next-step-check.sh; tool
expect block "その続きが同じ予告で終わったら、もう 1 度だけ差し戻す" "$(stop "$STEP" '.stop_hook_active=true')"
logged "一緒に差し戻した hook を記録する" '.[1] | .event=="continued" and .tools==1 and .again and .others==["commit-followup-check.sh"]'
blocked_by commit-followup-check.sh next-step-check.sh
expect pass "3 度目は差し戻さない" "$(stop "$STEP" '.stop_hook_active=true')"

# 無人の claude -p は差し戻さない。最後の応答を、呼び出し元が読む
printf '' >"$TP"; rm -rf "$XDG_CACHE_HOME"; sdk "お願い"; expect pass "無人の実行" "$(stop "$STEP")"
unlogged "無人の実行は記録しない"
printf '' >"$TP"; rm -rf "$XDG_CACHE_HOME"; sdk_command; expect pass "スラッシュコマンドで起こした無人の実行" "$(stop "$STEP")"
unlogged "スラッシュコマンドで起こした無人の実行も記録しない"
fresh; sdk "お願い"; expect pass "対話の会話を無人で続けた実行" "$(stop "$STEP")"
fresh; sdk_command; expect pass "対話の会話を、スラッシュコマンドで無人で続けた実行" "$(stop "$STEP")"
fresh; old_desktop; expect block "デスクトップアプリの古い記録で、利用者が打った文" "$(stop "$STEP")"
fresh; desktop_notified; expect block "デスクトップアプリの完了の通知で始まったターン" "$(stop "$STEP")"
fresh; summary; expect block "知らせで始まったターンの中で、会話が要約された後の終わり" "$(stop "$STEP")"
fresh; sdk "<system-reminder>知らせ</system-reminder>"; expect block "デスクトップアプリが足した知らせの後の終わり" "$(stop "$STEP")"
fresh; sdk "お願い"; human h2; expect block "無人で続けた会話に、利用者が戻った" "$(stop "$STEP")"
fresh; notified; printf '' >"$TP"; expect pass "利用者の文が見つからない session" "$(stop "$STEP")"
logged "見つからないことは warn に残す" 'length==1 and .[0].event=="warn"'

# 差し戻したことを残せないと、同じ終わりを何度も差し戻す
fresh; mkdir -p "$XDG_CACHE_HOME"; : >"$LOG"; chmod 200 "$LOG"; expect pass "記録を読めない" "$(stop "$STEP")" 決められなかった
fresh; mkdir -p "$XDG_CACHE_HOME"; ln -s /nonexistent/x "$LOG"; expect pass "記録を書けない" "$(stop "$STEP")" 決められなかった
fresh; mkdir -p "$XDG_CACHE_HOME"; ln -s /dev/null "$LOG"; expect pass "書いた記録が残らない" "$(stop "$STEP")" 決められなかった
fresh; mkdir -p "$XDG_CACHE_HOME"; printf '{"session":"s1","ev' >"$LOG"; expect block "記録の最後の行が途中で切れている" "$(stop "$STEP")"
expect pass "切れた行の後に書いた差し戻しも数える" "$(stop "$STEP")"
fresh; expect pass "会話の記録が無い" "$(stop "$STEP" '.transcript_path="/nonexistent/x.jsonl"')" 決められなかった
if grep -q '決められなかった' "$XDG_CACHE_HOME/claude-hook-marks.log"; then ok "決められなかった理由をファイルに残す"; else ng "決められなかった理由をファイルに残す"; fi
fresh; expect pass "空の入力" ''
fresh; expect pass "壊れた JSON" '{'
fresh; expect pass "辞書でない JSON" '[]'
# 絵文字の片割れは、UTF-8 の文字列として書けない
fresh; expect block "絵文字の片割れを含む予告" "$(stop '次は @@ に入ります。' | sed 's/@@/\\ud83d/')"
# 新しい python3 は locale に関わらず UTF-8 で読み書きするので、macOS に付属の 3.9 で見る
fresh; PATH="/usr/bin:$PATH" LC_ALL=en_US.US-ASCII expect block "古い python3 と ASCII の locale" "$(stop "$STEP")"
fresh; expect pass "予告の語が続く長い入力" "$(stop "$(printf '次は、%.0s' $(seq 13000))")"
blank=$(printf '\n%.0s' $(seq 200000); echo x) # コマンド置換は末尾の改行を落とす
fresh; expect block "空行が続く長い入力" "$(stop "報告です。${blank%x}$STEP")"

# 同じ終わりを 2 本が差し戻すと、求めは両方とも届く。片方の文が「〜と述べて終える」だと、もう片方の求めをせずに終わる
ends=$(cd "$ROOT_DIR/_claude/hooks" && jq -r '.hooks.Stop[].hooks[].command | sub(".*/"; "") | sub("[.]sh.*"; "")' ../settings.json | while IFS= read -r hook; do
  grep -lE '(述べて|書いて)終える' "$hook.sh" "lib/${hook//-/_}.py" 2>/dev/null || true
done)
if [ "$ends" = lib/next_step_check.py ]; then ok "ほかの Stop hook の文は、続きを終わらせない"; else ng "ほかの Stop hook の文は、続きを終わらせない: $ends"; fi
# async の hook の差し戻しは届かない
if jq -e '[.hooks.Stop[].hooks[] | select(.command == "~/dotfiles/_claude/hooks/next-step-check.sh")] | length==1 and all((.async | not) and .timeout != null)' "$ROOT_DIR/_claude/settings.json" >/dev/null; then
  ok "settings.json の Stop に、async でない上限つきの hook として配線されている"
else
  ng "settings.json の Stop に next-step-check.sh が無いか、async か、上限が無い"
fi

[ "$fails" -eq 0 ] || { echo "✗ next-step-check: $fails 件失敗"; exit 1; }
echo "OK: next-step-check"
