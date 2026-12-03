#!/usr/bin/env bash
# _claude/hooks/tmux-pane-state.sh の読み上げ (say) の条件と、ベルを鳴らさないことを pin する unit テスト。
#
# なぜ: Claude Code 内蔵のベルは Stop / Notification で無条件に鳴り、bg タスクが
# 走っている最中も「手が空いた」と同じ印を tmux に付ける。内蔵ベルを切って
# (settings.json: preferredNotifChannel=notifications_disabled) このフックだけが
# 知らせる形にしているので、①内蔵ベルの再有効化 ②bg 判定の退行 のどちらでも
# 「実行中なのに知らせる」が戻る。両方をここで検査する。
# フックはベル (pane_tty への \a) を鳴らさない。ベルは alert-bell の帯と Terminal.app へのベルを出し、
# 別 window で IME の変換中の文字を乱した (2026-11-29)。どのケースでも window_bell_flag が 0 のままかを見る。
#
# 🚨 tmux は隔離ソケット (-L) で起こす。素の tmux は $TMUX が優先され本番サーバを向く。
# 規範: _claude/rules/tmux-probe-requires-socket-isolation.md
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/tmux-pane-state.sh"
# tmux が非 ASCII を `_` に潰さないようロケールを UTF-8 に固定する (非 UTF-8 環境で
# このテストの ✓ / ⚙ 等が化ける。実測 2026-09-05)。
# shellcheck source=tests/lib/utf8_locale.sh
. "$ROOT_DIR/tests/lib/utf8_locale.sh"

SETTINGS="$ROOT_DIR/_claude/settings.json"

[ -x "$HOOK" ] || { printf '✗ フックが無い / 実行権限が無い: %s\n' "$HOOK"; exit 1; }
command -v tmux >/dev/null 2>&1 || { printf '✗ tmux が無く検査できない (判定不能)\n'; exit 1; }
command -v jq  >/dev/null 2>&1 || { printf '✗ jq が無いと bg 判定が常に 0 に倒れ検査にならない (判定不能)\n'; exit 1; }

fail=0
ok()   { printf '  ✓ %s\n' "$1"; }
bad()  { printf '  ✗ %s\n' "$1"; fail=1; }

# --- 配線: 内蔵ベルが切れていること (これが on だと本フックで絞った意味が消える) ---
printf 'Test 1: settings.json の配線\n'
if grep -q '"preferredNotifChannel"[[:space:]]*:[[:space:]]*"notifications_disabled"' "$SETTINGS"; then
  ok 'Claude Code 内蔵ベルが notifications_disabled'
else
  bad '内蔵ベルが無効化されていない (Stop / Notification で無条件に鳴り、IME の変換中の文字を乱す)'
fi
if grep -q 'tmux-pane-state.sh idle' "$SETTINGS" && grep -q 'tmux-pane-state.sh input' "$SETTINGS"; then
  ok 'Stop / Notification にフックが配線されている'
else
  bad 'フックが settings.json に配線されていない (誰も知らせない)'
fi
# PostToolUse の working は bg フラグを落とす唯一の契機 (bg の後に再開した承認待ちの読み上げ。Test 6c の前提)。
# bash を起こさないよう tmux-pane-working.sh を直接呼ぶ。matcher の無い (全ツールの) 項目に在ること
if jq -e '[.hooks.PostToolUse[] | select(has("matcher") | not) | .hooks[].command] | index("~/dotfiles/_claude/hooks/tmux-pane-working.sh")' "$SETTINGS" >/dev/null 2>&1; then
  ok 'PostToolUse (全ツール) に tmux-pane-working.sh が配線されている'
else
  bad 'PostToolUse に tmux-pane-working.sh が無い (bg の後の承認待ちを読み上げなくなる)'
fi

# --- 隔離 tmux サーバ ---
SOCKET="pane-state-bell-$$"
TMUX_OUTER_SOCK=${TMUX:-}; TMUX_OUTER_SOCK=${TMUX_OUTER_SOCK%%,*}   # 本番ソケット (tmux 外 = CI では空。set -u なので :- が要る)
unset TMUX TMUX_PANE
# 🚨 socket ファイルも消す。`kill-server` は socket を残すので、
# このテストは走るたびに `pane-state-bell-<pid>` を 1 個ずつ積んでいた。
# shellcheck source=tests/tmux/lib/kill_socket.sh
. "$ROOT_DIR/tests/tmux/lib/kill_socket.sh"
cleanup() { tt_tmux_kill_socket "$SOCKET"; }
trap cleanup EXIT
tmux -L "$SOCKET" -f /dev/null new-session -d -x 80 -y 24 'sleep 300'  # sleep-ok: dummy: pane を生かすだけのコマンド
TMUX_SOCK=$(tmux -L "$SOCKET" display -p '#{socket_path}')

# 🚨 隔離の実証を「-L のサーバに本番セッションが見えないか」で書かないこと (-L は定義上
# その専用ソケットしか見ないので必ず通る = 何も守らない)。実際に壊れうるのは
# **フックを呼ぶときの $TMUX 差し替え**で、抜けるとフックの素の `tmux` が本番を向く。
if [ -n "$TMUX_OUTER_SOCK" ] && [ "$TMUX_SOCK" = "$TMUX_OUTER_SOCK" ]; then
  printf '✗ 隔離できていない (フックへ渡すソケットが本番と同じ: %s)\n' "$TMUX_SOCK"; exit 1
fi

# 読み上げの記録とベルの印 (window_bell_flag はクライアントが見るまで落ちない) はペイン・ウィンドウ単位なので、
# ケース間で持ち越さないよう、ケースごとに新しいウィンドウ = 新しいペインを作る。
fresh_pane() {
  tmux -L "$SOCKET" new-window -d -P -F '#{pane_id}' 'sleep 300'  # sleep-ok: dummy: pane を生かすだけのコマンド
}

# say の stub: 呼ばれた pane と引数を 1 行ずつ記録する (本物の声は出さない)
SAY_DIR=$(mktemp -d)
SAY_LOG="$SAY_DIR/said"
: > "$SAY_LOG"
cat > "$SAY_DIR/say" <<STUB
#!/bin/sh
printf '%s %s\n' "\$TMUX_PANE" "\$*" >> "$SAY_LOG"
STUB
chmod +x "$SAY_DIR/say"
trap 'cleanup; rm -rf "$SAY_DIR"' EXIT
# shellcheck source=tests/lib/wait_until.sh
. "$ROOT_DIR/tests/lib/wait_until.sh"

# フックは素の `tmux` を呼ぶので、$TMUX で隔離ソケットへ向ける
run_hook() { # run_hook <pane> <arg> <stdin-json>
  printf '%s' "$3" | TMUX="$TMUX_SOCK,0,0" TMUX_PANE="$1" PANE_STATE_SAY="$SAY_DIR/say" "$HOOK" "$2"
}
bell_flag() { tmux -L "$SOCKET" display -p -t "$1" '#{window_bell_flag}'; }
state()     { tmux -L "$SOCKET" display -p -t "$1" '#{@claude_state}'; }
said_count() { grep -c "^$1 " "$SAY_LOG" || true; }   # <pane> の読み上げの回数
said_some()  { [ "$(said_count "$1")" -gt 0 ]; }

# 🚨 say は背景で起こすので、hook が返った時点では記録がまだ無いことがある。「読まない」の判定は
# 時間で待たず、**対照**を使う: 隠れた別のペインで読み上げる hook を打ち、その行が出るまで待つ。
# 先に起こした背景の say は、後から起こした対照より先に記録される (順序は保証されないが、
# 逆転しても「読んだのに読まない」と判定する向き (偽の緑) にしか転ばない)。
settle() {
  local ctl; ctl=$(fresh_pane)
  run_hook "$ctl" idle '{"hook_event_name":"Stop","background_tasks":[]}'
  TT_WAIT_TICKS=150 tt_wait_until said_some "$ctl" || { bad "ハーネス異常: 対照の読み上げが 15 秒待っても記録されない"; return 1; }
}

PANE=''  # 直前のケースのペイン (状態の確認用)
# judge <pane> <期待 0|1> <label>: 読み上げの有無と、ベルを鳴らしていないことを見る
judge() {
  local got
  if [ "$2" = 1 ]; then
    if TT_WAIT_TICKS=150 tt_wait_until said_some "$1"; then got=1; else got=0; fi
  else
    settle || return
    if said_some "$1"; then got=1; else got=0; fi
  fi
  if [ "$got" = "$2" ]; then ok "$3 (say=$got)"; else bad "$3: 期待 say=$2 / 実際 say=$got"; fi
  [ "$(bell_flag "$1")" = 0 ] || bad "$3: ベルを鳴らした (alert-bell の帯と Terminal.app へのベルが IME の変換を乱す)"
}
expect_say() { # expect_say <arg> <json> <期待 0|1> <label>
  PANE=$(fresh_pane)
  run_hook "$PANE" "$1" "$2"
  judge "$PANE" "$3" "$4"
}
# 同じペインで hook を順に打ち、最後の 1 本が読み上げたかを見る。
# 先行が 1 本でも読んだら「前提が崩れた」として落とす (静かに合格させると、抑制が壊れていても緑のままになる)。
expect_say_seq() { # expect_say_seq <期待 0|1> <label> <arg> <json> [<arg> <json> ...]
  local want="$1" label="$2"; shift 2
  PANE=$(fresh_pane)
  while [ "$#" -gt 2 ]; do
    run_hook "$PANE" "$1" "$2"; shift 2
  done
  settle || return
  said_some "$PANE" && { bad "$label: 先行 hook が読み上げた (このケースの前提が崩れている)"; return; }
  run_hook "$PANE" "$1" "$2"
  judge "$PANE" "$want" "$label"
}
expect_state_pane() { # expect_state_pane <pane> <期待> <label>
  local got; got=$(state "$1")
  if [ "$got" = "$2" ]; then ok "$3"; else bad "$3: 期待 '$2' / 実際 '$got'"; fi
}
expect_state() { # expect_state <期待> <label>
  local got; got=$(state "$PANE")
  if [ "$got" = "$1" ]; then ok "$2"; else bad "$2: 期待 '$1' / 実際 '$got'"; fi
}

printf 'Test 2: Stop (bg タスクなし) → 読む\n'
expect_say idle '{"hook_event_name":"Stop","background_tasks":[]}' 1 '応答完了で読み上げ'
# 文はセッション名で始まる。`-` で始まる名前が say のオプションとして読まれないよう、文の前に `--` を置く
if grep -q "^$PANE -v Kyoko -- " "$SAY_LOG"; then ok '文の前に -- を置く'; else bad "文の前に -- が無い: $(grep "^$PANE " "$SAY_LOG")"; fi
expect_state '✓ idle' '状態は ✓ idle' 

printf 'Test 3: Stop (bg タスク実行中) → 読まない\n'
expect_say idle '{"hook_event_name":"Stop","background_tasks":[{"id":"a","status":"running"}]}' 0 'bg 実行中は読み上げなし'
expect_state '⚙ working (bg:1)' '状態は ⚙ working (bg:1)' 

printf 'Test 3b: Stop (bg タスクが pending / paused) → 読まない\n'
# 🚨 status は 6 値あり、Claude Code は background_tasks を
# "In-flight background work (running/pending + backgrounded)" と定義している
# (バイナリの enum と説明文を実測 2026-09-05)。"running" だけの allowlist だと
# ここが素通りする = 直したはずの「実行中なのに知らせる」がそのまま残る
expect_say idle '{"hook_event_name":"Stop","background_tasks":[{"id":"a","status":"pending"}]}' 0 'pending は読み上げなし'
expect_state '⚙ working (bg:1)' '状態は ⚙ working (bg:1)'
expect_say idle '{"hook_event_name":"Stop","background_tasks":[{"id":"a","status":"paused"}]}' 0 'paused は読み上げなし'

printf 'Test 4: Stop (bg タスクは終端状態) → 読む\n'
expect_say idle '{"hook_event_name":"Stop","background_tasks":[{"id":"a","status":"completed"}]}' 1 'completed のみなら応答完了扱い'
expect_say idle '{"hook_event_name":"Stop","background_tasks":[{"id":"a","status":"failed"},{"id":"b","status":"killed"}]}' 1 'failed / killed のみなら応答完了扱い'

printf 'Test 5: Notification (入力待ち) → 読む\n'
expect_say input '{"hook_event_name":"Notification","notification_type":"idle_prompt"}' 1 '入力待ちで読み上げ'
# 🚨 「人が答えないと前へ進まない」種別を 1 つずつ pin する。denylist を足すときに
# ここへ紛れ込ませると、承認待ちが無音になって誰も気づけない
for nt in permission_prompt elicitation_dialog elicitation_url_dialog agent_needs_input worker_permission_prompt quota_auto_resume_disabled; do
  expect_say input "{\"hook_event_name\":\"Notification\",\"notification_type\":\"$nt\"}" 1 "$nt は読み上げあり"
done

printf 'Test 6: Notification (入力不要な種別) → 読まない\n'
# claude 2.1.263 のバイナリが持つ notification_type の enum (14 値) のうち、人が
# 何もしなくてよい 7 値。🚨 elicitation_complete /
# elicitation_response は enum に無く何も除外しないので denylist に置かない (実在するのは
# Test 5 の elicitation_dialog / elicitation_url_dialog で、どちらも入力が要る)
for nt in auth_success agent_completed push_notification computer_use_enter computer_use_exit quota_auto_resume_fired quota_auto_resume_stale; do
  expect_say input "{\"hook_event_name\":\"Notification\",\"notification_type\":\"$nt\"}" 0 "$nt は読み上げなし"
done

printf 'Test 6b: bg 待機中の Notification → 読まない (🔔 も出さない)\n'
# Notification hook の stdin には background_tasks が無い (claude 2.1.263 のスキーマ)
# ので、Stop が書いた @claude_bg を input が読む。bg 完了を待って止まっているだけの
# ときに入力待ちの催促で読み上げられても、人がやることは無い
BG_JSON='{"hook_event_name":"Stop","background_tasks":[{"id":"a","status":"running"}]}'
expect_say_seq 0 'bg 待機中は idle_prompt でも読み上げなし' \
  idle "$BG_JSON" \
  input '{"hook_event_name":"Notification","notification_type":"idle_prompt"}'
expect_state '⚙ working (bg:1)' '状態も 🔔 input にせず ⚙ working (bg:1) のまま'
# 承認待ちも同じ (ユーザー指定: bg があるうちは知らせない)
expect_say_seq 0 'bg 待機中は permission_prompt でも読み上げなし' \
  idle "$BG_JSON" \
  input '{"hook_event_name":"Notification","notification_type":"permission_prompt"}'

printf 'Test 6c: bg が終わって Claude が再開したら、また読む\n'
# 🚨 @claude_bg を落とす経路が死ぬと「一度 bg を挟んだら以降ずっと無音」になる。
# working (UserPromptSubmit / PostToolUse = Claude が動いている) が落とす契機
expect_say_seq 1 'working を挟めば bg フラグが落ちて読み上げが戻る' \
  idle "$BG_JSON" \
  working '{}' \
  input '{"hook_event_name":"Notification","notification_type":"permission_prompt"}'
# bg なしの Stop でも落ちる。🚨 この経路は読み上げの有無では判定できない (途中の
# 「bg なし Stop」自身が読み上げるので、最後の input が読んだのか区別がつかない)。状態で見る
CLR_PANE=$(fresh_pane)
run_hook "$CLR_PANE" idle "$BG_JSON"
run_hook "$CLR_PANE" idle '{"hook_event_name":"Stop","background_tasks":[]}'
run_hook "$CLR_PANE" input '{"hook_event_name":"Notification","notification_type":"permission_prompt"}'
expect_state_pane "$CLR_PANE" '🔔 input' 'bg なしの Stop でも bg フラグが落ちる'

printf 'Test 7: 作業中 (working / start) → 読まない\n'
expect_say working '{}' 0 'working は読み上げなし'
expect_say start   '{}' 0 'start は読み上げなし'

printf 'Test 8: 見えているウィンドウ → 読み上げない\n'
# 🚨 クライアントを attach しないと構造的に観測できないケース (attach が無いと window_active_clients は常に 0)。
# pty でクライアントを attach して対象ウィンドウを前面にし、その間に hook を打つ。
VIS_PANE=$(fresh_pane)
# sleep-ok: other: python 本文のコメントの中の sleep
if python3 - "$SOCKET" "$VIS_PANE" "$TMUX_SOCK" "$HOOK" "$SAY_DIR/say" <<'PYEOF'
import os, pty, subprocess, sys, threading, time
socket, pane, sock_path, hook, say = sys.argv[1:6]
def tmux(*a):
    return subprocess.run(['tmux', '-L', socket, *a], capture_output=True, text=True).stdout.strip()
def wait_until(pred, limit=15):
    deadline = time.monotonic() + limit
    while time.monotonic() < deadline:
        if pred():
            return True
        time.sleep(0.05)
    return pred()
# 対象ウィンドウを current にしてから pty で attach する (= 人が見ている状態)
subprocess.run(['tmux', '-L', socket, 'select-window', '-t', pane], check=True)
# 🚨 pty の子には TERM を必ず与える。CI runner は TERM 未設定で、その pty で `tmux attach` は
# 何も出さずに即終了する (手元で `env -u TERM` で再現。run 33937946213 の「15 秒待っても
# window_active_clients=0」の正体)
child_env = dict(os.environ)
child_env.setdefault('TERM', 'xterm-256color')
pid, fd = pty.fork()
if pid == 0:
    os.execvpe('tmux', ['tmux', '-L', socket, 'attach'], child_env)
# クライアントの描画を読み捨てる。読まないと pty のバッファが埋まり、クライアントが書き込みで止まる
def drain():
    try:
        while os.read(fd, 65536):
            pass
    except OSError:
        pass
threading.Thread(target=drain, daemon=True).start()
rc = 2
try:
    if not wait_until(lambda: tmux('display', '-p', '-t', pane, '#{window_active_clients}') != '0'):
        print('  (ハーネス異常: client を attach して 15 秒待っても window_active_clients=0)')
    else:
        env = dict(os.environ, TMUX=f'{sock_path},0,0', TMUX_PANE=pane, PANE_STATE_SAY=say)
        subprocess.run([hook, 'idle'], input='{"hook_event_name":"Stop","background_tasks":[]}',
                       text=True, env=env)
        rc = 0
finally:
    try:
        os.kill(pid, 15)
    except ProcessLookupError:
        pass
sys.exit(rc)
PYEOF
then
  judge "$VIS_PANE" 0 '見えているウィンドウでは読み上げない'
  expect_state_pane "$VIS_PANE" '✓ idle' '見えていても状態表示は更新する'
else
  bad '見えているウィンドウの検査ができなかった (判定不能)'
fi

# PostToolUse から直接呼ぶ tmux-pane-working.sh も、単体で同じ 3 つを書く (bg フラグを落とす・状態・時刻)
printf 'Test 9: tmux-pane-working.sh を直接呼ぶ (PostToolUse の経路)\n'
WK_PANE=$(fresh_pane)
run_hook "$WK_PANE" idle "$BG_JSON"
printf '{}' | TMUX="$TMUX_SOCK,0,0" TMUX_PANE="$WK_PANE" "$ROOT_DIR/_claude/hooks/tmux-pane-working.sh"
expect_state_pane "$WK_PANE" '⚙ working' '状態を ⚙ working にする'
if [ -z "$(tmux -L "$SOCKET" show -p -v -t "$WK_PANE" @claude_bg 2>/dev/null)" ]; then ok 'bg フラグを落とす'; else bad 'bg フラグが残っている (承認待ちを読み上げなくなる)'; fi
case "$(tmux -L "$SOCKET" show -p -v -t "$WK_PANE" @claude_state_since 2>/dev/null)" in
  '' | *[!0123456789]*) bad '@claude_state_since が epoch 秒でない' ;;
  *) ok '@claude_state_since に epoch 秒を書く' ;;
esac

# mod bg-watchdog が呼ぶ経路。bg 待機で抑えた読み上げを、止まったと判断したときだけ行う
printf 'Test 10: bg-stuck (mod bg-watchdog) → bg 待機中でも読み、bg フラグは残す\n'
expect_say_seq 1 'bg 待機中でも bg-stuck は読み上げる' \
  idle "$BG_JSON" \
  bg-stuck '{}'
expect_state '🔔 input (bg 停滞)' '状態は 🔔 input (bg 停滞)'
if [ "$(tmux -L "$SOCKET" show -p -v -t "$PANE" @claude_bg 2>/dev/null)" = 1 ]; then ok 'bg フラグは残す (bg はまだ走っている)'; else bad 'bg フラグが落ちた (後の承認待ちの催促で読み上げすぎる)'; fi

[ "$fail" -eq 0 ] || { printf '✗ 失敗あり\n'; exit 1; }
printf '✓ すべて成功\n'
