#!/usr/bin/env bash
# bin/tmux-toast の unit テスト (PATH stub 方式。実 tmux には触れない)。固定する不変条件:
#   - -e 除外は直近 1 個ではなく複数個 (同時に複数の toast が生きうるため)
#   - 再入ガード: 直近 2 秒以内に toast 済みなら new-pane を呼ばず exit 0
#     (new-pane 自体が after-split-window hook を再発火するため、これが無いと
#      hook 経由の呼び出しで toast が toast を生む無限増殖になる。2026-07-19 実測)
#   - agent panel の quiet 窓 (@agent_panel_busy から 3 秒) も同様に抑止する
#   - -F はその 2 つの抑止だけを外す。**epoch の記録は続ける**
#     (記録をやめると、この toast pane 生成が呼ぶ hook 側の抑止が外れて無限増殖に戻る)
#   - floating pane 経路: new-pane に -d (フォーカス非奪取) と、メッセージの表示セル幅
#     (東アジア文字=2セル) から計算した右下座標が渡ること
#   - zoom 中の window には floating pane を作らず、pane id も記録せず、fallback の描画で出す (作ると消えるときに tmux 3.7b のサーバが落ちる)
#   - fallback 経路 (floating 非対応 tmux): クライアント tty へ直接描画し、
#     表示終了後に refresh-client で消すこと
#   - tmux 外では非 0 で終わる / メッセージ無しは usage (exit 2)
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SCRIPT="$ROOT_DIR/bin/tmux-toast"
# shellcheck source=tests/lib/wait_until.sh
. "$ROOT_DIR/tests/lib/wait_until.sh"
TMP_DIR="$(mktemp -d)"
cleanup() { rm -rf "$TMP_DIR"; }
trap cleanup EXIT

[[ -x "$SCRIPT" ]] || { printf '✗ スクリプトが存在しない/実行不可: %s\n' "$SCRIPT"; exit 1; }

# 🚨 幅を測る bin/termwidth (Go) のバイナリを、PATH を差し替える前に同期でビルドしておく。toast はバイナリが無いと
#    待たずに上限の幅 (全文字 2 桁) で出して裏でビルドするので、CI の新品の checkout ではこのテストの時点でビルドが
#    済んでいるかで幅が変わり、「floating: new-pane の引数」が揺れた (run 37864408046 で -x 10、その前の run では -x 8)。
#    バイナリが無いときの経路は「termwidth 不在」のケースが TMUX_TOAST_TERMWIDTH_BIN で明示的に見る
"$ROOT_DIR/bin/termwidth" x >/dev/null || { printf '✗ bin/termwidth をビルドできない\n'; exit 1; }
[[ -x "$ROOT_DIR/src/tuikit/cmd/termwidth/termwidth" ]] || { printf '✗ termwidth のバイナリが無い\n'; exit 1; }

CALLS="$TMP_DIR/calls.log"
export CALLS
APPENDED="$TMP_DIR/appended"
export APPENDED

# stub tmux: 呼び出しを記録し、応答は環境変数で制御する
#   STUB_FLOATING=0 → list-commands の出力に -X が無い (floating panes 非対応 tmux)
#   STUB_LAST=<epoch> → @tmux_toast_last_epoch の値 (再入ガードの状態)
#   STUB_PANEL=<epoch> → @agent_panel_busy の値 (agent panel の quiet 窓の状態)
mkdir -p "$TMP_DIR/bin"
cat > "$TMP_DIR/bin/tmux" <<'EOS'
#!/bin/sh
echo "tmux $*" >> "$CALLS"
case "$1" in
  list-commands)
    if [ "${STUB_FLOATING:-1}" = 1 ]; then
      echo 'new-pane (newp) [-bdefhIklPvZ] [-X x-position] [-Y y-position] [shell-command]'
    else
      echo 'new-pane (newp) [-bdfhvP] [-l size] [shell-command]'
    fi ;;
  display-message)
    # client_tty と client_width/height は別々の呼び出しで来る (tmux-toast の fallback は
    # tty を単独で読む契約。空 tty のフィールド collapse 対策、2026-07-29)
    case "$*" in
      *client_tty*) echo "${STUB_TTY-}" ;;   # 空 = クライアント不在 (headless) の再現
      *client_width*) echo "${STUB_WIN:-200 50}" ;;
      *window_width*) echo "${STUB_WIN:-200 50}" ;;
    esac ;;
  show-option)
    case "$*" in
      *@tmux_toast_last_epoch*) echo "${STUB_LAST:-}" ;;
      # -ag での追記を再現する (追記後の値を読み直す경路がある)
      *@tmux_toast_pane*)
        # read/echo は builtin。PATH を絞る「幅を測れない」テストでも動く必要がある
        if [ -f "$APPENDED" ]; then read -r _v < "$APPENDED"; echo "$_v"
        else echo "${STUB_TOAST_PANE:-}"; fi ;;
      *@agent_panel_busy*) echo "${STUB_PANEL:-}" ;;
    esac ;;
  set-option)
    # -ag は追記 ($4 が追記される値)。読み直し用にファイルへ持つ
    if [ "$2" = "-ag" ] && [ "$3" = "@tmux_toast_pane" ]; then
      printf '%s%s\n' "${STUB_TOAST_PANE:-}" "$4" > "$APPENDED"
    elif [ "$3" = "@tmux_toast_pane" ]; then
      printf '%s\n' "$4" > "$APPENDED"
    fi ;;
  if-shell)
    # tt_float_new_pane (scripts/lib/tmux_float_geometry.sh) は new-pane を
    # if-shell -F [-t T] '#{window_zoomed_flag}' '' "new-pane \"-d\" ..." で包んで呼ぶ。
    # STUB_ZOOMED=1 で zoom 中 (何も作らず何も出さない) を再現し、それ以外は中のコマンドを解いて自分で受け直す
    # (tmux の二重引用符の escape \\ \" \$ は sh と同じなので eval で解ける)
    [ "${STUB_ZOOMED:-0}" = 1 ] && exit 0
    for last; do :; done
    eval "set -- $last"
    exec "$0" "$@" ;;
  new-pane)
    # STUB_NEWPANE_FAIL=1 で「ジオメトリが収まらず失敗」を再現する (rc=1 + stderr)
    if [ "${STUB_NEWPANE_FAIL:-0}" = 1 ]; then
      echo "create pane failed: pane too small" >&2
      exit 1
    fi
    echo '%42' ;;
esac
exit 0
EOS
chmod +x "$TMP_DIR/bin/tmux"
# stub date: `date +%s` を STUB_NOW に固定する (それ以外の呼び出しは実体へ)。
# 🚨 抑止ガードの判定を壁時計に預けない: テスト側で取った epoch と script 側の `date` の間に
# 1 秒超かかると (make test の並列腕と同時に走る負荷で実際に起きた) 差が閾値に届き、
# ガードが正しくても落ちる。実体は PATH を書き換える前に絶対パスで解決しておく
REAL_DATE="$(command -v date)"
export REAL_DATE
cat > "$TMP_DIR/bin/date" <<'EOS'
#!/bin/sh
if [ -n "${STUB_NOW:-}" ] && [ "$*" = "+%s" ]; then echo "$STUB_NOW"; exit 0; fi
exec "$REAL_DATE" "$@"
EOS
chmod +x "$TMP_DIR/bin/date"
export PATH="$TMP_DIR/bin:$PATH"
NOW=1000000000
export STUB_NOW="$NOW"

fail=0
ok()   { printf '✓ %s\n' "$1"; }
ng()   { printf '✗ %s\n' "$1"; fail=1; }
reset_calls() { : > "$CALLS"; rm -f "$APPENDED"; }

run_toast() { TMUX=stub "$SCRIPT" "$@"; }

# --- tmux 外では実行しない -------------------------------------------------
reset_calls
if env -u TMUX "$SCRIPT" "msg" 2>/dev/null; then
  ng "tmux 外なのに成功した"
else
  ok "tmux 外では非 0 で終わる"
fi

# --- メッセージ無しは usage ------------------------------------------------
if run_toast 2>/dev/null; then
  ng "メッセージ無しなのに成功した"
else
  ok "メッセージ無しは usage (非 0)"
fi

# --- 再入ガード: 直近の toast があれば何もしない ---------------------------
reset_calls
STUB_LAST="$NOW" run_toast "🪟 二発目"
if grep -q '^tmux new-pane' "$CALLS"; then
  ng "再入ガード: 直近 toast ありでも new-pane が呼ばれた (hook 無限増殖の再発)"
else
  ok "再入ガード: 直近 2 秒以内なら new-pane を呼ばない"
fi

# 境界: 1 秒前は窓の内側、2 秒前は外側 (閾値 `-lt 2` を固定する)
reset_calls
STUB_LAST="$((NOW - 1))" run_toast "🪟 1 秒後"
if grep -q '^tmux new-pane' "$CALLS"; then
  ng "再入ガード: 1 秒前の toast でも new-pane が呼ばれた"
else
  ok "再入ガード: 1 秒前の toast は窓の内側"
fi
reset_calls
STUB_LAST="$((NOW - 2))" run_toast "🪟 2 秒後"
if grep -q '^tmux new-pane' "$CALLS"; then
  ok "再入ガード: 2 秒前の toast は窓の外側 (表示する)"
else
  ng "再入ガード: 2 秒経っても抑止された (通知が必要以上に間引かれる)"
fi

# --- agent panel の quiet 窓: 直近に panel が動いていたら何もしない --------
reset_calls
STUB_PANEL="$NOW" run_toast "🪟 panel 直後"
if grep -q '^tmux new-pane' "$CALLS"; then
  ng "panel quiet: 窓の内側でも new-pane が呼ばれた"
else
  ok "panel quiet: 窓の内側では new-pane を呼ばない"
fi

reset_calls
STUB_PANEL="$((NOW - 2))" run_toast "🪟 panel 2 秒後"
if grep -q '^tmux new-pane' "$CALLS"; then
  ng "panel quiet: 2 秒前の panel でも new-pane が呼ばれた"
else
  ok "panel quiet: 2 秒前の panel は窓の内側"
fi
reset_calls
STUB_PANEL="$((NOW - 3))" run_toast "🪟 panel 3 秒後"
if grep -q '^tmux new-pane' "$CALLS"; then
  ok "panel quiet: 3 秒前の panel は窓の外側 (表示する)"
else
  ng "panel quiet: 3 秒経っても抑止された"
fi

# --- -F: 抑止ガードを外す (ユーザー操作への直接の応答を間引かない) ---------
# 用途は C-v のペースト通知。間引かれると押した本人が「効いていない」と読む
# (実測 2026-09-05: window 切替直後のペーストが panel の quiet 窓に食われて無音だった)
reset_calls
STUB_LAST="$NOW" run_toast -F "📋 強制"
if grep -q '^tmux new-pane' "$CALLS"; then
  ok "-F: 再入ガードの内側でも表示する"
else
  ng "-F: 再入ガードに食われた (ペースト通知が無音になる)"
fi
reset_calls
STUB_PANEL="$NOW" run_toast -F "📋 強制"
if grep -q '^tmux new-pane' "$CALLS"; then
  ok "-F: panel quiet 窓の内側でも表示する"
else
  ng "-F: panel quiet 窓に食われた (ペースト通知が無音になる)"
fi
# 🚨 -F でも epoch は記録する。記録をやめると、この new-pane が発火する
# after-split-window hook 側の抑止が外れ、toast が toast を生む形に戻る
reset_calls
STUB_LAST="$NOW" run_toast -F "📋 強制"
if grep -q -- 'set-option -g @tmux_toast_last_epoch' "$CALLS"; then
  ok "-F: 抑止は外すが epoch の記録は続ける (hook 側の無限増殖抑止を壊さない)"
else
  ng "-F: epoch を記録していない (hook 経由の toast が無限増殖する)"
fi

# --- floating pane 経路: -d と右下座標 (セル幅計算込み) --------------------
# 「あ b」= あ(2) + space(1) + b(1) = 4 セル → box_w=8, x=200-8=192, y=50-3=47
reset_calls
run_toast "あ b"
if grep -q -- 'new-pane -d -P -F #{pane_id} -x 8 -y 3 -X 192 -Y 47' "$CALLS"; then
  ok "floating: -d + セル幅からの右下座標で new-pane を呼ぶ"
else
  ng "floating: new-pane の引数が期待と違う: $(grep new-pane "$CALLS" || echo '(呼ばれていない)')"
fi
if grep -q -- 'set-option -g @tmux_toast_last_epoch' "$CALLS"; then
  ok "floating: 再入ガード用の epoch を記録する"
else
  ng "floating: epoch が記録されていない (ガードが効かなくなる)"
fi
if grep -q -- 'set-option -ag @tmux_toast_pane  *%42' "$CALLS"; then
  ok "floating: -e 除外用に toast pane の id を記録する"
else
  ng "floating: toast pane id が記録されていない (閉じ通知の永久ループ防止が効かない)"
fi

# --- zoom 中の window には floating pane を作らない ---------------------------
# (zoom 中に作った floating pane は消えるときに tmux 3.7b のサーバを落とす)
reset_calls
rc=0; STUB_ZOOMED=1 run_toast "zoom 中" || rc=$?
if [ "$rc" = 0 ] && grep -q "^tmux if-shell -F #{window_zoomed_flag}" "$CALLS" && ! grep -q '^tmux new-pane' "$CALLS"; then
  ok "zoom 中: new-pane を呼ばずに exit 0"
else
  ng "zoom 中: rc=$rc / 呼び出し: $(grep -E 'if-shell|new-pane' "$CALLS" || echo '(なし)')"
fi
# 作らなかった通知は捨てずに fallback (クライアント tty への直接描画) へ回す (zoom 中のペーストの通知を消さない)
if grep -q 'display-message -p #{client_tty}' <<< "$(sed -n '/^tmux if-shell -F #{window_zoomed_flag}/,$p' "$CALLS")"; then
  ok "zoom 中: fallback の描画へ回す"
else
  ng "zoom 中: fallback へ回っていない (通知が黙って消える): $(cat "$CALLS")"
fi
if grep -q -- 'set-option -ag @tmux_toast_pane' "$CALLS"; then
  ng "zoom 中: 作っていない pane の id を記録した"
else
  ok "zoom 中: pane の id を記録しない"
fi

# --- -e 除外: toast 自身の pane 終了は通知しない ----------------------------
# (pane-exited hook 経由。除外が無いと toast 終了→閉じ通知→その終了→… の永久ループ)
reset_calls
STUB_TOAST_PANE='%42' run_toast -e '%42' "🗑 pane を閉じました"
if grep -q '^tmux new-pane' "$CALLS"; then
  ng "-e 除外: toast 自身の pane なのに通知が出た (閉じ通知の永久ループ再発)"
else
  ok "-e 除外: toast 自身の pane 終了では通知を出さない"
fi
reset_calls
STUB_TOAST_PANE='%42' run_toast -e '%7' "🗑 pane を閉じました"
if grep -q '^tmux new-pane' "$CALLS"; then
  ok "-e 除外: 通常 pane の終了では通知を出す"
else
  ng "-e 除外: 通常 pane の終了なのに通知が出ない"
fi

# --- -e 除外: 直近 1 個ではなく複数個を覚える ------------------------------
# 🚨 1 個しか覚えないと、toast が同時に 2 枚生きたとき古い方の pane-exited が除外を抜けて
# 「🗑 pane を閉じました」の偽通知になる (実測 2026-09-05: -F のペーストを 2 連発すると
# toast pane が 2 枚でき、1 枚目の終了が第 3 の toast を生んだ)
reset_calls
STUB_TOAST_PANE='%40 %41 %42' run_toast -e '%40' "🗑 pane を閉じました"
if grep -q '^tmux new-pane' "$CALLS"; then
  ng "-e 除外: 古い方の toast pane が除外を抜けた (偽の閉じ通知が出る)"
else
  ok "-e 除外: 直近複数個の toast pane を覚えている (古い方の終了も除外)"
fi

# --- 記録は追記で、上限で切り詰める ----------------------------------------
reset_calls
STUB_TOAST_PANE='%40 %41' run_toast "🪟 3 枚目"
rec="$(cat "$APPENDED" 2>/dev/null)"
# 🚨 追記は tmux の -a に任せる。読んで書き戻す形は 2 本同時に走ると後勝ちで
# 片方の id が消え、その pane の終了が偽の閉じ通知になる (実測 2026-09-05)
if grep -q -- '-ag @tmux_toast_pane' "$CALLS" && grep -q '%40 %41 %42' <<< "$rec"; then
  ok "記録: tmux の -a で追記する (読んで書き戻さない = 競合で消えない)"
else
  ng "記録: 追記になっていない: [$rec] calls=[$(grep @tmux_toast_pane "$CALLS" | tr '\n' ';')]"
fi
reset_calls
STUB_TOAST_PANE='%1 %2 %3 %4 %5 %6 %7 %8' run_toast "🪟 9 枚目"
rec="$(grep -o 'set-option -g @tmux_toast_pane .*' "$CALLS" | tail -1)"
if grep -q '%2 %3 %4 %5 %6 %7 %8 %42' <<< "$rec" && ! grep -q '%1 ' <<< "$rec"; then
  ok "記録: 上限 8 個で古い方から切り詰める (オプション値が伸び続けない)"
else
  ng "記録: 切り詰めが効いていない: [$rec]"
fi

# --- 記録の順序: epoch は new-pane より先に書く ----------------------------
# 🚨 順序が逆だと、new-pane が発火する after-split-window hook が**古い** epoch を見て
# 1 枚余分な toast を出す (無限にはならないが、装飾通知が二重に出る)
reset_calls
run_toast "🪟 順序"
if [ "$(grep -n 'set-option -g @tmux_toast_last_epoch' "$CALLS" | head -1 | cut -d: -f1)" -lt \
   "$(grep -n '^tmux new-pane' "$CALLS" | head -1 | cut -d: -f1)" ]; then
  ok "記録: epoch を new-pane より先に書く (hook が古い epoch を見ない)"
else
  ng "記録: epoch の記録が new-pane より後になっている"
fi

# --- fallback 経路: tty へ直接描画し refresh-client で消す ------------------
reset_calls
STUB_TTY="$TMP_DIR/fake_tty"
: > "$STUB_TTY"
export STUB_TTY
STUB_FLOATING=0 run_toast -d 0.2 "fallback msg"
# 描画ループは background なので refresh-client (終了処理) を最大 2 秒待つ
refresh_called() { grep -q 'refresh-client' "$CALLS"; }
TT_WAIT_TICKS=20 TT_WAIT_TICK=0.1 tt_wait_until refresh_called || :
if grep -q '^tmux new-pane' "$CALLS"; then
  ng "fallback: floating 非対応なのに new-pane が呼ばれた"
else
  ok "fallback: floating 非対応では new-pane を呼ばない"
fi
if grep -q 'fallback msg' "$STUB_TTY" && grep -q $'\e\[48;5;' "$STUB_TTY"; then
  ok "fallback: クライアント tty に色付きでメッセージを描画する"
else
  ng "fallback: tty への描画が無い/色指定が無い"
fi
if grep -q 'refresh-client' "$CALLS"; then
  ok "fallback: 表示終了後に refresh-client で消す"
else
  ng "fallback: refresh-client が呼ばれない (toast が残留する)"
fi

# --- 幅を測れない: 上界概算して表示は続行 (非 0 で hook を汚さない) ---------------
# 幅は bin/termwidth (Go。zsh のラッパー) で測る。実ツール (grep/date) だけ symlink した PATH では zsh も go も無く、
# termwidth を起動できない (縮退の形は同じ)
# (docs/feedback-nvim-tmux-2026-07-29.md パターン5: fallback は再現テストで固定する)
reset_calls
NOPY="$TMP_DIR/nopy"; mkdir -p "$NOPY"
for _t in grep date; do ln -sf "$(command -v "$_t")" "$NOPY/$_t"; done
rc=0
out=$(PATH="$TMP_DIR/bin:$NOPY" TMUX=stub STUB_FLOATING=1 "$SCRIPT" "no width msg" 2>&1) || rc=$?
# 「no width msg」12 文字 × 2 = 24 セル → box_w = 24 + 4 = 28 (測れていれば 12 + 4 = 16)
if [ "$rc" -eq 0 ] && [ -z "$out" ] && grep -q -- '^tmux new-pane .* -x 28 ' "$CALLS"; then
  ok "幅を測れなくても無音 exit 0 + 表示続行 (幅は全文字 2 セルの上界概算)"
else
  ng "幅を測れないとき rc=$rc 出力='$out' new-pane=$(grep '^tmux new-pane' "$CALLS" || true)"
fi

# --- 幅のバイナリがまだ無い: ビルドを待たずに上界で出す ---------------
# 初回のビルドは同期なので、待つと前景で呼ぶペーストの通知が止まる。上界で即座に出し、ビルドは裏で起こす
reset_calls
rc=0
out=$(TMUX_TOAST_TERMWIDTH_BIN="$TMP_DIR/no-such-termwidth" STUB_FLOATING=1 run_toast "no width msg" 2>&1) || rc=$?
if [ "$rc" -eq 0 ] && [ -z "$out" ] && grep -q -- '^tmux new-pane .* -x 28 ' "$CALLS"; then
  ok "幅のバイナリが無ければ待たずに上界で出す"
else
  ng "幅のバイナリが無いとき rc=$rc 出力='$out' new-pane=$(grep '^tmux new-pane' "$CALLS" || true)"
fi

# --- fallback 経路: クライアント不在 (headless) は無音で exit 0 -------------
# hook の run-shell がエラー/出力を拾うと view-mode がアクティブ pane に積まれ、
# tmux 3.4 では copy-mode スクロールが無反応になる (CI test_smooth_scroll step5 の
# 実障害 2026-07-29)。「表示先が無い = 何もしないで成功」の契約を固定する
reset_calls
rc=0
out=$(STUB_TTY="" STUB_FLOATING=0 run_toast "headless msg" 2>&1) || rc=$?
if [ "$rc" -eq 0 ] && [ -z "$out" ]; then
  ok "fallback: クライアント不在は無音で exit 0 (hook を汚さない)"
else
  ng "fallback: クライアント不在で rc=$rc 出力='$out' (無音 exit 0 の契約違反)"
fi

# --- 回帰: 狭い window でも toast が表示される (clamp の境界) ---------------
# 2026-08-21 実測: clamp が `-gt win_w` で box_w == win_w を許していたため、tmux が
# 受理せず new-pane が失敗し **長い toast が一度も表示されなかった** (呼び出し元は || true
# なので完全に無音)。box_w は win_w - 1 以下に収まらなければならない。
reset_calls
STUB_WIN="20 6" run_toast "これはとても長い警告メッセージで箱が window に収まらない"
if grep -qE -- 'new-pane .* -x (19|1?[0-9]) ' "$CALLS"; then
  ok "clamp: 狭い window でも box_w <= win_w - 1 に収める"
else
  ng "clamp: box_w が window 幅を超えた (長い toast が表示されない再発)"
  grep -m1 -- 'new-pane' "$CALLS" || true
fi

# --- 回帰: new-pane が失敗しても無音 exit 0 (hook を汚さない) --------------
# 2026-08-21 実測: 無ガードだったため set -euo pipefail で rc=1 になり、hook
# (after-split-window / pane-exited) 経由の呼び出しでアクティブ pane に view-mode が積まれた。
# fallback 経路は「非 0 や stderr を返さない」と自ら明記しており、ここだけ非対称だった。
reset_calls
if np_out="$(STUB_NEWPANE_FAIL=1 run_toast "🪟 失敗する toast" 2>&1)"; then
  if [ -z "$np_out" ]; then
    ok "new-pane 失敗でも無音 exit 0 (hook にエラーを積まない)"
  else
    ng "new-pane 失敗で出力した (run-shell の hook がアクティブ pane に積む): $np_out"
  fi
else
  ng "new-pane 失敗で非 0 を返した (hook がアクティブ pane を汚す再発)"
fi


exit "$fail"
