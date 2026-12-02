#!/usr/bin/env zsh
#
# /fork-scratch + prefix+b fork popup + scratch popup (bind t) の回帰テスト。
# インタラクティブな popup の開閉体感 (display-popup -E) は tty 必須で自動検証できないため、
# その手前までの「壊れると気づきにくい不変条件」を検査する:
#   A) bind b が claude-fork popup (tmux_fork_popup.sh) を参照して登録されている
#      (fork popup が無効化中は skip。bind b 本体の new-session -A 検査も含む)
#   B) scratch (bind t。2026-06-28 復活済み) は fork の無効状態と独立して常時検査する:
#      bind t / C-t が tmux_scratch_popup.sh を参照し、bind 本体にもスクリプト実体の
#      コード行にも new-session -A が無い (= popup を閉じるのに 2 回押す回帰のガード)
#   C) tmux_fork_popup.sh が new-session を含まない (= 空セッションを作らず偽 fork を生まない不変条件)
#      かつ has-session ガードを持つ
#   D) popup 専用セッション (scratch/claude-fork) の fzf 候補除外が、共有 lib
#      (lib/tmux_popup_sessions.sh) と jump / pane_move の両利用側で配線されている
#   E) [挙動] claude-fork 不在時、popup script は案内を出すだけでセッションを作らない
#   F) [挙動] /fork-scratch の起動コマンドは、env 未設定なら guard で中断し、設定済みなら
#      stub claude で claude-fork を作り `--resume <id> --fork-session` を正しく渡す
#
# 隔離方針: conf ロード/bind 検査は named socket (-L)。スクリプトの挙動検査は、スクリプトが
# 素の `tmux` (= default socket) を叩くため、TMUX_TMPDIR を temp に倒した default socket で行う。
# 🚨 TMUX_TMPDIR 隔離だけでは不十分: tmux クライアントの socket 解決は
#   -S > -L > $TMUX(継承) > TMUX_TMPDIR/default
# の優先順で、tmux ペイン内から実行すると継承 $TMUX が TMUX_TMPDIR を上書きし、本テストの
# bare `tmux kill-server` が実運用サーバを直撃する（2026-07-07 に実発生: ペイン内の make test が
# default サーバを kill し全セッション消滅 = "[server exited]"）。対策は二段:
#   (1) 下の Darwin ガード = 開発機 macOS では挙動テストを実行しない
#   (2) unset TMUX = 実行される環境 (CI/Linux) でも継承 socket 経路を遮断する

set -euo pipefail
unset CDPATH

# 実 tmux サーバと同居する環境では走らせない設計 (bare `tmux` を叩く挙動テストを含むため)。
# 🚨 判定を `uname` にしないこと。CI を macOS へ移した 途端に**このテストが CI から
#    消えた** — 2026-07-07 の「make test が本番サーバを kill した」再発防止テストなのに、
#    ファイル単位では skip が緑に見えるので気づけない。避けたいのは「開発機の実サーバとの
#    同居」であって macOS そのものではないので、CI かどうかで切る (runner に本番サーバは無い)。
# tmux ペイン内なら同じ事故が起きるため、無条件の unset TMUX も必須 (下記)。
if [[ -z "${CI:-}" ]] && [[ "$(uname -s)" == "Darwin" ]]; then
  print "[test-fork-scratch:zsh] skipped: macOS (開発機) では実行しない。実 tmux サーバ誤 kill 防止 (2026-07-07 の再発防止)"
  exit 77
fi

# 継承 $TMUX を遮断: これが残っていると bare `tmux` が TMUX_TMPDIR でなく実サーバの socket に
# 接続する (上記 🚨 参照)。TMUX_PANE も対で消す。
unset TMUX TMUX_PANE 2>/dev/null || true

TMUX_BIN_PATH=${TMUX_BIN:-tmux}
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/../.." && pwd)
. "$ROOT_DIR/tests/lib/wait_until.sh"
CONF_FILE="$ROOT_DIR/_tmux.conf"
POPUP_SCRIPT="$ROOT_DIR/scripts/tmux_fork_popup.sh"
CMD_FILE="$ROOT_DIR/_claude/commands/fork-scratch.md"
JUMP_SCRIPT="$ROOT_DIR/scripts/tmux_fzf_jump.sh"

SCRATCH_SCRIPT="$ROOT_DIR/scripts/tmux_scratch_popup.sh"

TMUX_TMPDIR=$(mktemp -d)
export TMUX_TMPDIR
# このテストが作った temp dir を控える。cleanup の bare kill-server はこの値と一致するときだけ叩き、
# 万一 TMUX_TMPDIR が外れても実本番サーバ (/tmp/tmux-$UID/default) を巻き込まないための安定キー。
EXPECTED_TMPDIR="$TMUX_TMPDIR"
. "$ROOT_DIR/tests/lib/pin_go_caches.sh"   # HOME を差し替える前に (理由は同ファイルの冒頭)
export HOME="$TMUX_TMPDIR/home"
export DOTFILES_DIR="$ROOT_DIR"
mkdir -p "$HOME"
# socket 名は短く保つ: TMUX_TMPDIR が /var/folders 配下の長い mktemp dir になる環境では、
# 長い socket 名と合わさって unix socket のパス長上限 (macOS sun_path 104 byte) を超えて
# "File name too long" で接続失敗する（実測: dotfiles-fork-test-<pid> で超過）。
SOCKET_NAME="dffk-$$"

fail() { print -u2 "[test-fork-scratch:zsh] FAIL: $1"; exit 1; }
ok()   { print "[test-fork-scratch:zsh] ok: $1"; }

cleanup() {
  "$TMUX_BIN_PATH" -L "$SOCKET_NAME" kill-server >/dev/null 2>&1 || true
  # 挙動テストで使う default socket は隔離 TMUX_TMPDIR 内にある。bare kill-server が実本番
  # サーバを巻き込まない不変条件として、TMUX_TMPDIR が「このテストが mktemp で作った temp dir
  # そのもの」のときだけ叩く。空/別値なら実サーバ保護を優先してスキップする。
  if [[ -n "${TMUX_TMPDIR:-}" && "$TMUX_TMPDIR" == "$EXPECTED_TMPDIR" ]]; then
    "$TMUX_BIN_PATH" kill-server >/dev/null 2>&1 || true
  fi
  rm -rf "$TMUX_TMPDIR"
}
# EXIT に加え INT/TERM でも cleanup を確実に走らせる。シグナルは `exit 130` 経由で EXIT trap に
# 集約する（二重実行を避けつつ、テスト中断時に temp socket 上のサーバを孤児化させない。中断で
# cleanup が走らず孤児が残る経路が、今回の continuum Gate2 破り＝復元不発の発生源だった）。
trap cleanup EXIT
trap 'exit 130' INT TERM

command -v "$TMUX_BIN_PATH" >/dev/null 2>&1 || { print -u2 "tmux not found (set \$TMUX_BIN)"; exit 1; }
[[ -f "$CONF_FILE" ]]    || fail "conf not found: $CONF_FILE"
[[ -f "$POPUP_SCRIPT" ]] || fail "popup script not found: $POPUP_SCRIPT"
[[ -f "$CMD_FILE" ]]     || fail "command file not found: $CMD_FILE"
[[ -f "$JUMP_SCRIPT" ]]  || fail "jump script not found: $JUMP_SCRIPT"
[[ -f "$SCRATCH_SCRIPT" ]] || fail "scratch script not found: $SCRATCH_SCRIPT"

# ---- conf を named socket でロードして bind を検査 (A, B) ----
log="$TMUX_TMPDIR/tmux.log"
if ! "$TMUX_BIN_PATH" -L "$SOCKET_NAME" -f "$CONF_FILE" new-session -d -s fork_test "tail -f /dev/null" >"$log" 2>&1; then
  if grep -qiE "operation not permitted|permission denied" "$log"; then
    print -u2 "[test-fork-scratch:zsh] skipped: tmux cannot create sockets in this environment"
    cat "$log" >&2
    exit 77
  fi
  cat "$log" >&2
  fail "failed to create test session"
fi

keys=$("$TMUX_BIN_PATH" -L "$SOCKET_NAME" list-keys -T prefix)

# fork popup (bind b) は _tmux.conf でコメントアウトされ**休眠中**。無効中は bind b が
# 登録されないため、bind b 依存の検査 (A) だけ skip する。
# 🚨 理由は「A/B 観測期間」ではない (その観測は 2026-06-28〜07-04 で終わっている)。現在の理由は
# 「便利そうだが使いたい気持ちにならなかった」という 2026-07-04 のユーザー判断で、復活させない
# ことが決まっている (正本: docs/claude-fork-popup.md の冒頭 + 復活手順)。したがってこの skip は
# 期限つきの一時措置ではなく、**bind を復活させたときに自動で再検査が始まる**形の休眠。
# scratch (bind t) は同日にユーザ判断で先行復活済みのため、B は fork の無効状態と独立して
# 常時検査する（A/B を bind b の有効判定に相乗りさせると、scratch 復活後も
# その回帰ガードが一度も走らない false-skip になる）。C〜F はスクリプト/コマンド
# ファイル自体を直接検査するので有効/無効に関係なく走らせる。
# NOTE: 「有効」の判定に bind の有無を使ってはいけない。tmux の既定で prefix+t は clock-mode に
#   bind 済みのため、popup 無効でも bind t は list-keys に現れる（誤検知の元）。有効か否かは
#   「bind が対応スクリプトを参照しているか」で判定する。
bind_b=$(print -r -- "$keys" | grep -E '^bind-key +-T prefix +b ' || true)
if ! grep -q 'tmux_fork_popup.sh' <<< "$bind_b"; then
  print "[test-fork-scratch:zsh] skip A: fork popup (bind b) は休眠中 (2026-07-04 のユーザー判断。docs/claude-fork-popup.md)。B〜F を検査する。"
else
  # A) bind b が claude-fork と tmux_fork_popup.sh を参照し、new-session -A を使わない
  grep -q 'claude-fork' <<< "$bind_b"         || fail "bind b が claude-fork を参照していない"
  grep -q 'tmux_fork_popup.sh' <<< "$bind_b"  || fail "bind b が tmux_fork_popup.sh を参照していない"
  if grep -qE 'new-session[^|]*-A' <<< "$bind_b"; then
    fail "bind b が new-session -A を使用 (popup を閉じるのに 2 回押す回帰の恐れ)"
  fi
  ok "A: bind b が claude-fork popup (tmux_fork_popup.sh) を参照 + new-session -A 不使用"
fi

# B) scratch popup (bind t / C-t。復活済み) の 2 回押し回帰ガード。fork の無効状態と独立して常時検査。
for k in t C-t; do
  body=$(print -r -- "$keys" | grep -E "^bind-key +-T prefix +$k " || true)
  [[ -n "$body" ]] || fail "bind $k が見つからない (scratch 復活状態の前提が変わった可能性)"
  grep -q 'tmux_scratch_popup.sh' <<< "$body" \
    || fail "bind $k が tmux_scratch_popup.sh を参照していない (開閉判定の集約が壊れた可能性)"
  if grep -qE 'new-session[^|]*-A' <<< "$body"; then
    fail "bind $k が new-session -A を使用 (popup を閉じるのに 2 回押す回帰の恐れ)"
  fi
done
# bind 本体は run-shell でスクリプトを呼ぶだけなので、実体の new-session が -A を
# 使っていないこともコード行 (コメント除外) で検査する (check C と同型)。
if grep -qE 'new-session[^|]*-A' <<< "$(grep -vE '^[[:space:]]*#' "$SCRATCH_SCRIPT")"; then
  fail "tmux_scratch_popup.sh のコード行が new-session -A を使用 (2 回押し回帰の恐れ)"
fi
ok "B: bind t / C-t が scratch script を参照 + bind/実体とも new-session -A 不使用"

# C) popup script は new-session を含まない (空セッション非生成) + has-session ガードを持つ。
# 検査対象は「実コード」であって説明コメントではない。tmux_fork_popup.sh は「なぜ new-session を
# 使わないか」をコメントで明記しているため、コメント行を除外してから検査する（さもないと説明文の
# "new-session" に grep が誤反応して false positive になる）。
if grep -q 'new-session' <<< "$(grep -vE '^[[:space:]]*#' "$POPUP_SCRIPT")"; then
  fail "tmux_fork_popup.sh のコード行が new-session を含む (空セッション非生成の不変条件に違反)"
fi
grep -q 'has-session' "$POPUP_SCRIPT" || fail "tmux_fork_popup.sh に has-session ガードがない"
ok "C: popup script は new-session 不使用 + has-session ガードあり"

# D) popup 専用セッション (scratch / claude-fork) が fzf 候補から除外されること。
# 除外パターンは lib/tmux_popup_sessions.sh に一本化された (2026-07-08)。jump スクリプト本文への直書き '(scratch|claude-fork):' を pin すると、
# 一本化で恒久 false-fail になる。よって (1) lib のパターンが両セッションを含む / (2) jump と
# pane_move の両方が lib を source しパターン変数でフィルタしている、の 2 段で検査する。
POPUP_SESSIONS_LIB="$ROOT_DIR/scripts/lib/tmux_popup_sessions.sh"
PANE_MOVE_SCRIPT="$ROOT_DIR/scripts/tmux_fzf_pane_move.sh"
[[ -f "$POPUP_SESSIONS_LIB" ]] || fail "popup sessions lib not found: $POPUP_SESSIONS_LIB"
[[ -f "$PANE_MOVE_SCRIPT" ]]   || fail "pane_move script not found: $PANE_MOVE_SCRIPT"
for _name in scratch claude-fork; do
  grep -q "$_name" <<< "$(grep -E '^TT_POPUP_SESSION_RE=' "$POPUP_SESSIONS_LIB")" \
    || fail "除外 lib のパターンに $_name が含まれていない"
done
for _s in "$JUMP_SCRIPT" "$PANE_MOVE_SCRIPT"; do
  grep -q 'lib/tmux_popup_sessions.sh' "$_s" \
    || fail "$(basename "$_s") が共有除外 lib を source していない"
  grep -q 'TT_POPUP_SESSION_RE' "$_s" \
    || fail "$(basename "$_s") が除外パターン変数 (TT_POPUP_SESSION_RE) でフィルタしていない"
done
ok "D: 除外 lib が scratch/claude-fork を含み、jump / pane_move とも lib 経由で除外"

# ---- 挙動テスト (default socket は隔離 TMUX_TMPDIR 内) ----

# E) claude-fork 不在時: popup script は案内を出すだけでセッションを作らない
"$TMUX_BIN_PATH" kill-server >/dev/null 2>&1 || true
e_out=$( (unset TMUX; sh "$POPUP_SCRIPT" </dev/null) 2>&1 || true )
grep -q 'フォーク未作成' <<< "$e_out" \
  || fail "popup script else 分岐の案内が出ない (出力: $e_out)"
if "$TMUX_BIN_PATH" has-session -t claude-fork 2>/dev/null; then
  fail "else 分岐で claude-fork セッションが作られてしまった"
fi
ok "E: 未作成時は案内表示のみ・セッション非生成"

# /fork-scratch.md の bash ブロックを抽出 (出荷物そのものをテストする)
block_file="$TMUX_TMPDIR/fork_cmd.sh"
awk '/^```bash$/{f=1;next} /^```/{if(f){f=0}} f' "$CMD_FILE" > "$block_file"
[[ -s "$block_file" ]] || fail "fork-scratch.md から bash ブロックを抽出できなかった"

# /fork-scratch コマンドも早期 exit ガードで無効化されている (block 冒頭に
# `echo "...一時無効化中です"; exit 0`)。無効スタブのときは本物の fork ロジックを検査できないので
# F-1/F-2 を skip して正常終了する。コマンドを復活させたら自動的に再検査される。
# 🚨 休眠の理由は上の bind b と同じ (A/B 観測ではなくユーザー判断。docs/claude-fork-popup.md)。
if grep -q '一時無効化' "$block_file"; then
  print "[test-fork-scratch:zsh] skip F: /fork-scratch コマンドは休眠中 (2026-07-04 のユーザー判断。docs/claude-fork-popup.md)。C〜E のみ検査した。"
  print "[test-fork-scratch:zsh] done"
  exit 0
fi

# F-1) env 未設定: guard で中断し claude-fork を作らない
"$TMUX_BIN_PATH" kill-server >/dev/null 2>&1 || true
f1_out=$(env -u CLAUDE_CODE_SESSION_ID PWD="$ROOT_DIR" sh "$block_file" 2>&1 || true)
grep -q '未設定' <<< "$f1_out" \
  || fail "空 env で未設定ガードのメッセージが出ない (出力: $f1_out)"
if "$TMUX_BIN_PATH" has-session -t claude-fork 2>/dev/null; then
  fail "空 env で claude-fork が作られてしまった (guard すり抜け)"
fi
ok "F-1: env 未設定で guard が効く (セッション非生成)"

# F-2) env 設定 + stub claude: claude-fork を作り --resume <id> --fork-session を正しく渡す
stub_bin="$TMUX_TMPDIR/bin"
mkdir -p "$stub_bin"
args_file="$TMUX_TMPDIR/claude_args"
cat > "$stub_bin/claude" <<STUB
#!/bin/sh
# 受け取った引数を記録し、セッションを生かしたまま待機する (本物の claude の代役)
printf '%s\n' "\$*" > "$args_file"
exec tail -f /dev/null
STUB
chmod +x "$stub_bin/claude"

fake_id="testsess-0000-1111-2222"
"$TMUX_BIN_PATH" kill-server >/dev/null 2>&1 || true
f2_out=$(env CLAUDE_CODE_SESSION_ID="$fake_id" PWD="$ROOT_DIR" PATH="$stub_bin:$PATH" sh "$block_file" 2>&1 || true)
grep -q 'fork OK' <<< "$f2_out" || fail "stub env で 'fork OK' が出ない (出力: $f2_out)"
"$TMUX_BIN_PATH" has-session -t claude-fork 2>/dev/null || fail "claude-fork セッションが作られていない"

# stub が引数を書き出すのを待つ (detached 起動直後は未書き込みのことがある)
TT_WAIT_TICKS=60 TT_WAIT_TICK=0.05 tt_wait_until test -s "$args_file" || :
[[ -s "$args_file" ]] || fail "stub claude が引数を記録しなかった (起動失敗の可能性)"
recorded=$(cat "$args_file")
grep -q -- '--resume' <<< "$recorded"       || fail "claude 引数に --resume がない (実際: $recorded)"
grep -q -- "$fake_id" <<< "$recorded"        || fail "claude 引数に session id がない (実際: $recorded)"
grep -q -- '--fork-session' <<< "$recorded"  || fail "claude 引数に --fork-session がない (実際: $recorded)"
ok "F-2: stub で claude-fork 作成 + 引数 (--resume <id> --fork-session) を検証"
"$TMUX_BIN_PATH" kill-server >/dev/null 2>&1 || true

print "[test-fork-scratch:zsh] done"
