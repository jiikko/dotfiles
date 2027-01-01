#!/usr/bin/env bash
# bin/lib/go_autobuild.zsh の unit テスト。
#
# 実 go は使わず、PATH 先頭に置いた偽 go でビルドを注入する (成功/失敗を切り替えられる)。
# ここで pin したいのは「ビルドの成否」ではなく機構の不変条件:
#   - stale 検知が再帰する (サブパッケージ・go.mod の変更を拾い、*_test.go では発火しない)
#   - ビルド失敗で既存バイナリが壊れない (一時ファイル → rename の atomicity)
#   - 失敗後はソースが変わるまで再挑戦しない (毎起動ごとにビルドを撒く CPU リークの防止)
#   - lock の持ち主が死んでいたら奪う (kill された builder の lock で旧版に永久固定されない)
#   - --async は旧版で即 exec し、ビルド完了は次回起動から反映される
#   - --async-check は判定の終わりも待たずに exec し、答えを exec したツールの子の終了コードで渡す
#   - install 成功後に新バイナリを 1 回起こす (macOS の署名検証キャッシュの先払い)。
#     失敗したビルドでは起こさない
#
# mtime は「何分前」で明示的に置く (mtime_at)。未来 mtime を打つと以降その file が永久に
# 新しくなり「毎回 stale」になってテストが意味を失うため、常に過去側で差を作る。
set -euo pipefail
unset CDPATH
# shim が環境から読む値 (GO_AUTOBUILD_… と、source した関数が読む _GO_AUTOBUILD_…) が外から残っていると、正しい shim が落ちる
# (値を変える項目は、その起動にだけ渡す)。LOCK_TIMEOUT が 600 秒以下なら、10 分前に置いた生きている持ち主の lock を奪う。SYNC=1 なら、
# 待たないはずの起動がビルドを待つ。FAILED_TTL=0 なら、失敗の記録が在っても作り直す。_GO_AUTOBUILD_MOD_DIR が在ると、関数を直に呼ぶ
# 道具 (freeze など) が別の dir の指紋を取る。名前を並べて外さない (shim の読む変数が増えたときに、ここが漏れる)
unset "${!GO_AUTOBUILD_@}" "${!_GO_AUTOBUILD_@}"

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
LIB="$ROOT_DIR/bin/lib/go_autobuild.zsh"
# 上限付きの起動は runtimeout。PATH・偽の go を差し替える前に解決し、以後はバイナリの絶対パスで呼ぶ
# (PATH を絞るケースではラッパーの zsh / go が見えない)。runtimeout 自身も go_autobuild でビルドされるので、
# go_autobuild が壊れていればここで exit 1 になる (検査対象を道具に使う循環だが、黙って緑にはならない)
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR" || exit 1
TMP_DIR="$(mktemp -d)"
GATES=()
# 🚨 失敗経路でも必ず release する。テストが途中で落ちると、ゲートで待っている偽 go が
# 上限の 60s まで生き残り、TMP_DIR も消せない。
# 🚨 release だけには頼れない: 偽 go が見に来る前に、下の rm が release ごと消すことがある。偽 go は、自分の .entered が消えても待つのをやめる。
# 🚨 rm は 1 回で済ませない: 途中で落ちた直後は、裏の builder と偽 go がまだ書いている (失敗の記録・作業ファイル・gate に入った印)。
# rm が中身を読んだ後に書かれると dir が残り、gate に入った印を書いた偽 go は、release が消えているので上限まで待つ。
# 書き手は release か印の消滅ですぐに終わるので、消えるまで打ち直す。
cleanup() {
  local g i=0
  for g in "${GATES[@]:-}"; do [[ -n "$g" ]] && : > "$g.release" 2>/dev/null || true; done
  until rm -rf "$TMP_DIR" 2>/dev/null && [[ ! -e "$TMP_DIR" ]]; do
    (( i++ < 40 )) || { printf 'test_go_autobuild: 一時 dir を消し切れなかった: %s\n' "$TMP_DIR" >&2; break; }
    sleep 0.05  # sleep-ok: tick: 書き手が終わるのを待つ刻み (上限つき)
  done
}
trap cleanup EXIT

# ビルドの走行中の窓を開け閉めするゲート。呼び出しごとに別のパスを使う
# (同時に 2 本走らせるテストがあるので共有しない)。
gate_new() {  # $1=名前 → $REPLY にゲートのパス
  REPLY="$TMP_DIR/gate.$1"
  rm -f "$REPLY.entered" "$REPLY.release" "$REPLY.left" "$REPLY.polls" "$REPLY.polls.all"
  GATES+=("$REPLY")
}
gate_entered() { [[ -s "$1.entered" ]]; }   # 偽 go がゲートに入った = ビルド走行中
gate_release() { : > "$1.release"; }        # 窓を閉じる = ビルドを完走させる

if [[ ! -f "$LIB" ]]; then
  printf '✗ ライブラリが存在しない: %s\n' "$LIB"
  exit 1
fi
printf '✓ %s exists\n' "${LIB#"$ROOT_DIR"/}"

fail() { printf '✗ %s\n' "$1"; exit 1; }
ok() { printf '✓ %s\n' "$1"; }

# 偽 go。`go build -o <out> .` で out に実行可能な shim を書き、呼ばれた回数を記録する。
mkdir -p "$TMP_DIR/bin"
# sleep-ok: tick: 偽 go の gate 待ちの刻み (上限つき)
cat > "$TMP_DIR/bin/go" <<'EOS'
#!/bin/sh
# launch_before_build が数えるのは shim の待ちだけ。この下の gate 待ちの刻みを数に入れない
unset SPAWN_POLLS
# FAKE_ASK_SELF_KILL は、ビルドの前後で聞かれるコマンド (go env・xcrun・git) が、答える前に受けるシグナル (popup を閉じたときの HUP・
# 端末の Ctrl-C の INT)。継承した SIG_IGN があれば無視され、無ければ死ぬ
if [ "$1" = "env" ]; then
  for _s in ${FAKE_ASK_SELF_KILL:-}; do kill -"$_s" $$; done
  printf '%s\n' "${FAKE_GO_VERSION:-go1.99.0}"; exit 0
fi
# go list (//go:embed の pattern の記録) は build に数えない。出すのは FAKE_GO_EMBEDS のファイルの中身 (本物の
# `{{.Dir}}<TAB>pattern...` の形)。FAKE_GO_LIST_FAIL で落とす
if [ "$1" = "list" ]; then
  [ -n "${FAKE_GO_LIST_FAIL:-}" ] && exit 1
  # popup を閉じたときの HUP を模す。継承した SIG_IGN があれば無視され、無ければ 129 で死ぬ
  [ -n "${FAKE_GO_LIST_SELF_HUP:-}" ] && kill -HUP $$
  # go list の最中を窓として開ける (go build の FAKE_GO_GATE と同じ作り。上限つき)
  if [ -n "${FAKE_GO_LIST_GATE:-}" ]; then
    echo $$ > "$FAKE_GO_LIST_GATE.entered"
    _i=0
    while [ ! -e "$FAKE_GO_LIST_GATE.release" ] && [ -e "$FAKE_GO_LIST_GATE.entered" ]; do
      _i=$((_i + 1))
      if [ "$_i" -gt 1200 ]; then echo "fake go: list の gate が 60s 開かない: $FAKE_GO_LIST_GATE" >&2; exit 70; fi
      sleep 0.05  # sleep-ok: tick: 偽 go の gate 待ちの刻み (上限つき)
    done
    [ -e "$FAKE_GO_LIST_GATE.entered" ] || exit 70
  fi
  [ -n "${FAKE_GO_EMBEDS:-}" ] && [ -f "$FAKE_GO_EMBEDS" ] && cat "$FAKE_GO_EMBEDS"
  exit 0
fi
echo "build" >> "$FAKE_GO_CALLS"
# go build が受け取った SDKROOT を記録する (未設定と空を区別する)
[ -n "${FAKE_GO_SDKLOG:-}" ] && printf '%s\n' "${SDKROOT-<unset>}" >> "$FAKE_GO_SDKLOG"
[ -n "${FAKE_GO_PIDFILE:-}" ] && echo $$ > "$FAKE_GO_PIDFILE"
# 実 go と同じ -C の契約を守る: 最初のフラグでなければ使用法エラー (rc=2)、あれば chdir する。
# 🚨 これが無いと -C の意味論がテストの盲点になる: 引数順を崩す変更 (-trimpath 等を先頭に足す)
# を入れても全テストが緑のまま通り、実環境だけラッパーが起動不能になる。
shift  # "build"
if [ "$1" = "-C" ]; then
  cd "$2" || exit 1
  shift 2
fi
out=""
while [ $# -gt 0 ]; do
  case "$1" in
    -C) echo "invalid value \"$2\" for flag -C: -C flag must be first flag on command line" >&2; exit 2 ;;
    -o) out="$2"; shift ;;
  esac
  shift
done
[ -n "$out" ] || exit 1
# 🚨 出力を書いてから寝る。走行中に一時ファイルが存在する状態を作るため (掃除がそれを
# 巻き込まないことを検査するテストがこの窓を要る)。install は shim の mv なので、
# 先に書いても「ビルド中は旧版のまま」という他テストの前提は変わらない。
# 🚨 記録行は echo より前に置く。binary_mark が tail -1 の最後の語を mark として読むので、
# 後ろに足すとバイナリ判定側のテストが全部壊れる。
# 生成したバイナリは、起動時に受け取った SDKROOT も記録する (go build の外へ漏れていないかを見るため)。
# 頭で SPAWN_POLLS を外す: launch_before_build が数えるのは shim の待ちだけで、起動されたツールの中の刻みは数に入れない。
printf '#!/bin/sh\nunset SPAWN_POLLS\nprintf "%%s\\n" "$*" >> "%s"\n[ -n "${FAKE_BIN_SDKLOG:-}" ] && printf "%%s\\n" "${SDKROOT-<unset>}" >> "$FAKE_BIN_SDKLOG"\necho %s\n' "${FAKE_BIN_CALLS:-/dev/null}" "$FAKE_GO_MARK" > "$out"
chmod +x "$out"
# 「ビルドが走行中」の窓を**時間ではなくイベント**で開ける。テストが release を置くまで待つ。
# 固定 sleep だと窓の長さが当て推量になり (「4 秒あれば足りるだろう」)、遅いマシンでは
# 足りず速いマシンでは待ちが丸ごと無駄になる (_claude/rules/avoid-wall-clock-assertions.md)。
# 🚨 上限つき。release を置き忘れたら**永久ブロックではなく loud に落とす**。
# 🚨 自分の .entered が消えたら待つのをやめる。落ちたテストの片付けは、release を置いた直後に TMP_DIR ごと消す。release だけを
# 待つと、見に来る前に消えたときに上限の 60s まで残る (go list の gate と、判定の gate も同じ形)。
if [ -n "${FAKE_GO_GATE:-}" ]; then
  echo $$ > "$FAKE_GO_GATE.entered"
  _i=0
  while [ ! -e "$FAKE_GO_GATE.release" ] && [ -e "$FAKE_GO_GATE.entered" ]; do
    _i=$((_i + 1))
    if [ "$_i" -gt 1200 ]; then
      echo "fake go: gate が 60s 開かない (テスト側の release 漏れ): $FAKE_GO_GATE" >&2
      : > "$FAKE_GO_GATE.left"
      exit 70
    fi
    sleep 0.05
  done
  # 片付けの途中なら、何も書かずに終わる (書くと、消している最中の TMP_DIR に残る)
  [ -e "$FAKE_GO_GATE.entered" ] || exit 70
  : > "$FAKE_GO_GATE.left"   # gate を出た (開いたときも、諦めたときも)。launch_before_build が読む
fi
if [ -n "${FAKE_GO_FAIL:-}" ]; then rm -f "$out"; echo "fake build error" >&2; exit 1; fi
exit 0
EOS
chmod +x "$TMP_DIR/bin/go"

# 偽 xcrun / xcode-select。本物の開発ツールの状態にテストを依存させない。
# 既定 (FAKE_SDK_DIR 未設定) は「SDK が取れない」なので、他のテストの go build は SDKROOT を受け取らない。
cat > "$TMP_DIR/bin/xcrun" <<'EOS'
#!/bin/sh
[ -n "${FAKE_XCRUN_CALLS:-}" ] && printf '%s\n' "$*" >> "$FAKE_XCRUN_CALLS"
[ "$*" = "--sdk macosx --show-sdk-path" ] || exit 64
for _s in ${FAKE_ASK_SELF_KILL:-}; do kill -"$_s" $$; done
[ -n "${FAKE_SDK_DIR:-}" ] || exit 1
printf '%s\n' "$FAKE_SDK_DIR"
EOS
cat > "$TMP_DIR/bin/xcode-select" <<'EOS'
#!/bin/sh
[ -n "${FAKE_NO_DEVTOOLS:-}" ] && exit 2
echo /Applications/Xcode.app/Contents/Developer
EOS
chmod +x "$TMP_DIR/bin/xcrun" "$TMP_DIR/bin/xcode-select"

mtime_at() {  # $1=何分前, 残り=対象ファイル
  local m="$1"; shift
  local ts
  ts="$(date -v-"${m}"M '+%Y%m%d%H%M.%S' 2>/dev/null || date -d "-${m} minutes" '+%Y%m%d%H%M.%S')"
  touch -t "$ts" "$@"
}

new_project() {  # $1=プロジェクト名 → $TMP_DIR/$1 に src と wrapper を作る (bin/glogx と同じ形)
  local root="$TMP_DIR/$1"
  mkdir -p "$root/bin/lib" "$root/src/tool/sub"
  cp "$LIB" "$root/bin/lib/go_autobuild.zsh"
  printf 'module tool\n\ngo 1.99\n' > "$root/src/tool/go.mod"
  : > "$root/src/tool/go.sum"
  printf 'package main\n' > "$root/src/tool/main.go"
  printf 'package sub\n' > "$root/src/tool/sub/sub.go"
  cat > "$root/bin/tool" <<'EOS'
#!/usr/bin/env zsh
set -u
source "${0:A:h}/lib/go_autobuild.zsh"
if [[ -n ${CHECK_HOLD-} ]]; then   # run_check
  functions -c go_autobuild_spawn_if_stale __spawn_if_stale_real
  go_autobuild_spawn_if_stale() {
    local rc=0 i=0
    : > "$CHECK_HOLD.armed"
    __spawn_if_stale_real "$@" || rc=$?
    unset SPAWN_POLLS   # launch_before_build が数えるのは shim の待ちだけ。この下の刻みを数に入れない
    until [[ -e $CHECK_HOLD ]]; do
      (( i++ < 2000 )) || return 97
      [[ -e $CHECK_HOLD.armed ]] || return 97   # 片付けの途中 (テストが落ちて、一時 dir ごと消えた。偽 go の gate と同じ)
      sleep 0.005  # sleep-ok: tick: probe が待ち始めるのを待つ刻み (上限つき)
    done
    return $rc
  }
fi
if [[ -n ${LOCK_VERDICT-} ]]; then   # 裏の builder が lock を取れたか (rc) と、その builder の pid を、テストへ渡す
  functions -c _go_autobuild_take_lock __take_lock_real
  _go_autobuild_take_lock() {
    local rc=0
    __take_lock_real "$@" || rc=$?
    # 書き終えてから名前を付ける (テストが、書く途中の空を読まない)
    print -r -- "$rc $2" >| "$LOCK_VERDICT.new" && command mv -f "$LOCK_VERDICT.new" "$LOCK_VERDICT"
    return $rc
  }
fi
go_autobuild_exec ${AUTOBUILD_ARGS:-} "${0:A:h}/../src/tool" tool -- "$@"
EOS
  chmod +x "$root/bin/tool"
  printf '%s' "$root"
}

# 全ソースを 60 分前・バイナリを 30 分前に置く = stale でない基準状態。
# 以後 bump (10 分前) した file だけが「新しいソース」になる。
#
# 🚨 判定は指紋 (パス + mtime + サイズ) なので、mtime を動かした時点で指紋も変わる。
# 「stale でない」を作るには、動かした後の状態を「ビルド済み」として記録し直す必要がある。
freeze() {
  local root="$1"
  mtime_at 60 "$root/src/tool/main.go" "$root/src/tool/sub/sub.go" \
    "$root/src/tool/go.mod" "$root/src/tool/go.sum"
  [[ -e "$root/src/tool/sub/sub_test.go" ]] && mtime_at 60 "$root/src/tool/sub/sub_test.go"
  mtime_at 30 "$root/src/tool/tool"
  record_built "$root"
}

# 今の内容を「このバイナリが作られた入力」として記録する (本番のビルド成功時と同じ形)。
# 🚨 形式は「1 行目 = ビルド開始時刻 / 2 行目以降 = 指紋」。本番と同じ形で書かないと、
# 読み出し側が「書きかけ」とみなして常に stale になる。開始時刻は過去に置く (このあと
# 始まるビルドが「自分の方が後」と判断できるように)。
record_built() {
  local root="$1"
  zsh -c "source '$root/bin/lib/go_autobuild.zsh'
zmodload zsh/datetime 2>/dev/null
_go_autobuild_fingerprint '$root/src/tool'
print -rn -- \"\$(( EPOCHREALTIME - 3600 ))\"\$'\\n'\"\$REPLY\"" > "$root/src/tool/.autobuild.built"
}
bump() { mtime_at 10 "$1"; }

# TOOL_LIMIT=<秒> を渡すと、その秒数で起動を止める (時間切れは rc=124)。戻らなくなりうる起動を、止まったままにせず落とす項目が渡す
run_tool() {  # $1=root, 残り=tool 引数
  local root="$1"; shift
  local -a limit=()
  [[ -z "${TOOL_LIMIT:-}" ]] || limit=("$RUNTIMEOUT" "$TOOL_LIMIT")
  PATH="$TMP_DIR/bin:$PATH" \
    FAKE_GO_CALLS="$root/calls" \
    FAKE_GO_MARK="${FAKE_GO_MARK:-v1}" \
    FAKE_GO_PIDFILE="${FAKE_GO_PIDFILE:-}" \
    FAKE_BIN_CALLS="${FAKE_BIN_CALLS:-}" \
    ${limit[@]+"${limit[@]}"} "$root/bin/tool" "$@" 2>>"$root/stderr"
}

# --async-check で起こし、判定の子の答えを probe (write_probe) に読ませる。
#
# 🚨 判定の子は、probe が待ち始めるまで終わらせない (new_project のラッパーが、probe の作る CHECK_HOLD のファイルを待つ。
# 作られなければ、子は 97 で終わる)。子の終わりは、そのとき親であるプロセスが受け取る。偽 go が書くバイナリは /bin/sh の
# スクリプトで、sh は exec の前の zsh と同じく、終わった子を全部受け取る。判定が先に終わると、答えは sh が受け取って probe には
# 届かない。本番は zsh が Go のバイナリを直接 exec するので、受け取られるのは exec の前に終わった判定だけ
# (そのときの扱いは src/glogx/autobuild.go の autobuildCheckSpawned)。
#
# 🚨 止める所は、ラッパーが go_autobuild_spawn_if_stale を包んで作る。shim が判定をこの名前で呼ばなくなると、止まらずに元の順序へ戻り、
# 混んだマシンでだけ落ちるテストになる。判定の子が包んだ関数を通った印 (.armed) が無ければ、ここで落とす。
run_check() {  # $1=root, 残り=tool 引数
  local rc=0
  rm -f "$1/check-hold" "$1/check-hold.armed"
  CHECK_HOLD="$1/check-hold" AUTOBUILD_ARGS=--async-check run_tool "$@" || rc=$?
  if [[ ! -e "$1/check-hold.armed" ]]; then
    printf '✗ run_check: 判定の子が go_autobuild_spawn_if_stale を通っていない (判定を止められず、答えを読む順序が決まらない)\n' >&2
    return 98
  fi
  return "$rc"
}

# 呼ばれた長さを控える sleep。gated_launch が PATH の前に置く。実体は、PATH を変える前に絶対パスで決める。
# 控える先は 2 つ。lock が在る間に始まった待ちは $SPAWN_POLLS (回数を見る)。lock を問わない全部は $SPAWN_POLLS.all (長さと、1 度も待たないことを見る)。
# 🚨 控えるのは shim の待ちだけ。SPAWN_POLLS は起動から先の全部のプロセスへ受け継がれるので、テストの道具のうち sleep を呼ぶもの
# (偽 go・偽 go が書くバイナリ・判定を止めるラッパー 2 つ・lock を取るのを遅らせる mkdir) は、自分の sleep の前に SPAWN_POLLS を外す。
# 外し忘れると、正しい shim が落ちる (lock が在る間の数は、混んだマシンでだけ増える)。
REAL_SLEEP="$(command -v sleep)"  # sleep-ok: stub: 控える stub が最後に呼ぶ実体
[[ "$REAL_SLEEP" == /* && "$REAL_SLEEP" != "$TMP_DIR"/* ]] || fail "待ちの刻みの実体を決められない (got: $REAL_SLEEP)"
mkdir -p "$TMP_DIR/countbin"
# sleep-ok: stub: 呼ばれた長さを控えてから、実体を呼ぶ
cat > "$TMP_DIR/countbin/sleep" <<EOS
#!/bin/sh
if [ -n "\${SPAWN_POLLS:-}" ]; then
  echo "\$*" >> "\$SPAWN_POLLS.all"
  if [ -d "\$SPAWN_POLLS_LOCK" ]; then echo "\$*" >> "\$SPAWN_POLLS"; fi
fi
exec "$REAL_SLEEP" "\$@"
EOS
chmod +x "$TMP_DIR/countbin/sleep"  # sleep-ok: stub: 上の stub
# shim の待ちの刻みの長さ (_go_autobuild_spawn)。shim の刻みを変えたら、ここと、shim の待ちの行を書き換える項目 (pollcount) を一緒に直す
SHIM_TICK=0.002

# 裏のビルドを gate で止めたまま起動する (起動に渡す環境変数は、呼び出しの前に並べる)。gate は $LAUNCH_GATE、起動の出力は $LAUNCH_OUT、
# 終了コードは $LAUNCH_RC、lock が在る間に shim が待ちの刻みを呼んだ回数は $LAUNCH_POLLS に入る (刻みの長さは 1 回 1 行で $LAUNCH_GATE.polls に残る)。
# lock を問わない全部の待ちの回数は $LAUNCH_ALL_POLLS に入る (長さは 1 回 1 行で $LAUNCH_GATE.polls.all に残る)。
# gate は呼び出し側が開ける。
gated_launch() {  # $1=gate の名前 $2=run_tool|run_check $3=root
  LAUNCH_RC=0 LAUNCH_POLLS=0 LAUNCH_ALL_POLLS=0
  gate_new "$1"; LAUNCH_GATE="$REPLY"
  LAUNCH_OUT="$(FAKE_GO_GATE="$LAUNCH_GATE" SPAWN_POLLS="$LAUNCH_GATE.polls" SPAWN_POLLS_LOCK="$3/src/tool/.autobuild.lock" \
    PATH="$TMP_DIR/countbin:$PATH" "$2" "$3")" || LAUNCH_RC=$?
  [[ ! -e "$LAUNCH_GATE.polls" ]] || LAUNCH_POLLS="$(wc -l < "$LAUNCH_GATE.polls" | tr -d ' ')"
  [[ ! -e "$LAUNCH_GATE.polls.all" ]] || LAUNCH_ALL_POLLS="$(wc -l < "$LAUNCH_GATE.polls.all" | tr -d ' ')"
}

# 裏のビルドを gate で止めたまま起動し、起動の出力を $REPLY に入れる。
#
# 🚨 旧バイナリが起動することを見る項目は、これで起こす。止めないと、exec が遅れた起動 (混んだマシン) をビルドが追い越し、
# 新しいバイナリが起動する。
#
# 🚨 止めたままだと、起動がビルドの終わりを待つ退行でも旧バイナリが起動する。待ったことは 3 つの形で見る。
# - 上限なしに待つ起動は、偽 go が gate を諦めて出る (.left) まで戻らない。
# - 上限つきで待つ起動は、lock ができた後も刻みを呼び続ける。正しい待ち (_go_autobuild_spawn) は lock を見たら抜けるので、
#   lock が在る間に始まった刻みは多くて 1 回 (lock を見た直後に lock ができたとき)。
# - 刻み ($SHIM_TICK) と違う長さの待ちは、始まったのが lock の前でも後でも、1 回で落とす。
# 見えるのは PATH の sleep で回す待ちだけ。別の待ち方 (zselect・read -t など) をする退行は見えない。
# 刻みと同じ長さの待ちのうち、lock ができた後に 1 回だけ足すものは、上の 1 回と区別できず、見えないことがある。
# lock ができる前に足すものは、ここでは見えない (--async-check の起動については、判定を gate で止める項目が、起動が 1 度も刻まないことを見る)。
# ほかの builder の lock が先に在るときにだけ待つ起動も、ここでは見えない (ここで起こすのは、lock が無い状態からの起動)。
# 「生存中の builder の lock を尊重する」の項目が、lock を持たれたままの起動が 1 度も刻まないことを見る。
launch_before_build() {  # $1=gate の名前 $2=run_tool|run_check $3=root
  local odd
  gated_launch "$@"
  [[ ! -e "$LAUNCH_GATE.left" ]] || fail "$1: 起動が、裏のビルドの終わりを待った (rc=$LAUNCH_RC / got: $LAUNCH_OUT)"
  (( LAUNCH_POLLS <= 1 )) || fail "$1: 起動が、lock ができた後も待った (待ちの刻みが $LAUNCH_POLLS 回。回数と長さ: $(sort "$LAUNCH_GATE.polls" | uniq -c | tr -s ' \n' ' ')/ got: $LAUNCH_OUT)"
  odd="$(grep -vxF -- "$SHIM_TICK" "$LAUNCH_GATE.polls.all" 2>/dev/null | sort -u | tr '\n' ' ' || true)"
  [[ -z "$odd" ]] || fail "$1: 起動が、待ちの刻み ($SHIM_TICK) と違う長さで待った (長さ: ${odd}/ got: $LAUNCH_OUT)"
  gate_release "$LAUNCH_GATE"
  [[ "$LAUNCH_RC" == 0 ]] || fail "$1: 起動が失敗した (rc=$LAUNCH_RC / got: $LAUNCH_OUT)"
  REPLY="$LAUNCH_OUT"
}

calls() { local f="$1/calls"; if [[ -f "$f" ]]; then wc -l < "$f" | tr -d ' '; else printf '0'; fi; }
# 偽 go が書くバイナリは `echo <mark>` の shim。最終行の最後の語が mark。
binary_mark() { tail -1 "$1/src/tool/tool" 2>/dev/null | awk '{print $NF}'; }
binary_is() { [[ "$(binary_mark "$1")" == "$2" ]]; }

# builder が完全に終わったか (lock を解放したか)。🚨 成果物の設置と指紋の記録は別の操作で、
# 指紋は成果物の後に書かれる。「バイナリが変わった」だけを完了の合図にすると、その間に次の
# 起動が挟まって「バイナリは新しいのに指紋は古い」を見てしまう (実測で flaky になった)。
# 本番でこの窓に入ると余分なビルドが 1 本走るだけ (install ガードが中止する) だが、テストは
# 決定的に書く。
builder_done() { [[ ! -d "$1/src/tool/.autobuild.lock" ]]; }
builder_done_at() { [[ ! -d "$1/.autobuild.lock" ]]; }   # --pkg の cmd/<name> 版
mark_at_is() { [[ "$(tail -1 "$1" 2>/dev/null | awk '{print $NF}')" == "$2" ]]; }   # 任意パスのバイナリの mark

# bounded-wait の実装は tests/lib/wait_until.sh に一本化 (コピペ禁止の理由はそちら)。
# ここは診断つきで落とす薄いラッパ。
# shellcheck source=tests/lib/wait_until.sh
. "$ROOT_DIR/tests/lib/wait_until.sh"
wait_for() {  # $1=説明, 残り=条件コマンド。10 秒まで待つ
  local msg="$1"; shift
  tt_wait_until "$@" || fail "$msg (10 秒待っても成立しない)"
}
# 裏のビルドが失敗して、その記録を書き終えるまで待つ。
# 🚨 記録が在ることだけを待たない。builder は記録を作ってから中身 (指紋) を書く。そのあいだに次の起動が読むと、空の記録を
# 「別の入力での失敗」と読んで再挑戦する
wait_failed() {  # $1=root
  wait_for "失敗記録が作られない" test -f "$1/src/tool/.autobuild.failed"
  wait_for "builder が lock を解放しない" builder_done "$1"
}
# 裏のビルドの成果物が入り、builder が lock を放すまで待つ。
# 🚨 成果物の後に同じ project で続ける項目 (もう一度起こす・lock を作り直す) は、成果物が入ったことだけを待たない。builder は
# その後に記録を書き、lock を放す (上の builder_done)。そのあいだに lock を作り直すと、前の builder の後始末がそれを消す。
# 🚨 lock の不在だけも待たない: ビルドが始まらなかったとき・失敗したときにも真になる。成果物を待ってから、lock の解放を待つ。
wait_built() {  # $1=root $2=mark $3=成果物が入らないときの文
  wait_for "$3" binary_is "$1" "$2"
  wait_for "builder が lock を解放しない" builder_done "$1"
}
# builder の終了は lock の消滅ではなく pid の死で見る。lock を奪われた builder は他人の lock を
# 消さない (「解放してよいのは持ち主だけ」) ので、奪うテストでは lock が残ったまま builder が終わる。
builder_gone() { ! kill -0 "$1" 2>/dev/null; }
# 🚨 wait_for に渡すのは関数にする。`test -n "$(...)"` だと置換が呼び出し時に 1 度だけ展開され、
# 同じ結果を 10 秒ポーリングし続けて「観測しているつもり」になる。
# 作業ファイルの出現 = 偽 go が走り始めた = builder は started_at と指紋の確定を済ませている
# (_go_autobuild_build はその 2 つを go build の前に取る)。「builder が始まった」を lock の pid で
# 見ると、pid が書かれてから started_at が取られるまでの隙間に入れて flaky になる。
has_workfile() { [[ -n "$(find "$1/src/tool" -name '.autobuild.new.*' -print -quit)" ]]; }

printf '\n## 初回ビルド (バイナリ不在なら同期)\n'
ROOT="$(new_project first)"
out="$(FAKE_GO_MARK=v1 run_tool "$ROOT")"
[[ "$out" == "v1" ]] || fail "初回ビルド後に新バイナリが exec されない (got: $out)"
[[ "$(calls "$ROOT")" == "1" ]] || fail "初回ビルドが 1 回で済んでいない"
ok "バイナリ不在なら同期ビルドして exec する"

out="$(FAKE_GO_MARK=v2 run_tool "$ROOT")"
[[ "$out" == "v1" ]] || fail "ソース未変更なのに再ビルドされた (got: $out)"
[[ "$(calls "$ROOT")" == "1" ]] || fail "ソース未変更なのにビルドが走った"
ok "ソース未変更なら再ビルドしない"

printf '\n## stale 検知の範囲\n'
freeze "$ROOT"
bump "$ROOT/src/tool/sub/sub.go"
out="$(FAKE_GO_MARK=v2 run_tool "$ROOT")"
[[ "$out" == "v2" ]] || fail "サブパッケージの変更で再ビルドされない (got: $out)"
ok "サブパッケージ (sub/*.go) の変更で再ビルドする"

freeze "$ROOT"
bump "$ROOT/src/tool/go.mod"
out="$(FAKE_GO_MARK=v3 run_tool "$ROOT")"
[[ "$out" == "v3" ]] || fail "go.mod の変更で再ビルドされない (got: $out)"
ok "go.mod の変更で再ビルドする"

printf 'package sub\n' > "$ROOT/src/tool/sub/sub_test.go"
freeze "$ROOT"
bump "$ROOT/src/tool/sub/sub_test.go"
before="$(calls "$ROOT")"
out="$(FAKE_GO_MARK=v4 run_tool "$ROOT")"
[[ "$(calls "$ROOT")" == "$before" ]] || fail "*_test.go の変更で再ビルドが走った"
[[ "$out" == "v3" ]] || fail "*_test.go 変更後に別バイナリが動いた (got: $out)"
ok "*_test.go の変更では再ビルドしない (再帰 glob でも除外される)"

printf '\n## ビルド失敗時 (同期)\n'
ROOT="$(new_project syncfail)"
FAKE_GO_MARK=v1 run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
if FAKE_GO_FAIL=1 run_tool "$ROOT" >/dev/null; then
  fail "同期ビルド失敗が成功として扱われた"
fi
ok "同期ビルド失敗は非 0 で終わる (loud)"
binary_is "$ROOT" v1 || fail "同期ビルド失敗で既存バイナリが壊れた"
ok "同期ビルド失敗でも既存バイナリは無傷"
out="$(FAKE_GO_MARK=v9 run_tool "$ROOT")"
[[ "$out" == "v9" ]] || fail "失敗後にビルドし直しても復帰しない (got: $out)"
ok "同期経路はソース未変更でも失敗後に再挑戦する"

printf '\n## --async: 旧版で即 exec し、次回から新版\n'
ROOT="$(new_project async)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
AUTOBUILD_ARGS=--async FAKE_GO_MARK=new launch_before_build async run_tool "$ROOT"; out="$REPLY"
[[ "$out" == "old" ]] || fail "--async で初回から新版が動いた (旧版で即起動していない: $out)"
ok "stale でも旧版で即 exec する (ビルド待ちを見せない)"

wait_built "$ROOT" new "バックグラウンドビルドが完了しない"
out="$(AUTOBUILD_ARGS=--async FAKE_GO_MARK=newer run_tool "$ROOT")"
[[ "$out" == "new" ]] || fail "バックグラウンドビルドが次回起動に反映されない (got: $out)"
ok "バックグラウンドビルドの結果が次回起動で反映される"

printf '\n## install 成功後に新バイナリを 1 回起こす (署名検証キャッシュの先払い)\n'
# macOS は新しい inode を初めて exec するときだけカーネルが署名を検証する。17MB の glogx では
# 実測 230ms で、tmux popup の起動の律速がここだった。裏ビルドの中で 1 回起こしておくと
# 次の起動は 0.02s 側から始まる (_go_autobuild_warm_signature)。
# ここで pin するのは「install 成功後に、差し替えたバイナリが実際に exec される」ことだけ
# (署名検証キャッシュ自体は偽 go の shim では再現できないので、実測は bin/lib/go_autobuild.zsh の _go_autobuild_warm_signature のコメントに残す)。
ROOT="$(new_project warmup)"
WARM_LOG="$ROOT/warm.log"
FAKE_BIN_CALLS="$WARM_LOG" FAKE_GO_MARK=w1 run_tool "$ROOT" >/dev/null   # バイナリ不在 = 同期ビルド
wait_for "同期ビルドが完了しない" test -f "$WARM_LOG"
grep -q -- '--__autobuild_warmup__' "$WARM_LOG"   || fail "install 後にバイナリを起こしていない (温めが配線されていない): $(cat "$WARM_LOG" 2>/dev/null)"
ok "install 成功後に未知フラグで 1 回起こす"

# 🚨 log にはラッパー本来の exec (引数なし = 空行) も混ざる。数えるのは温めの行だけ。
# 1 回だけであることを固定するのは、install ごとに 1 回で足りる (署名検証キャッシュは
# vnode 単位なので 2 回目以降は何も先払いしない) ため。
warm_count() { grep -c -- '^--__autobuild_warmup__$' "$1" 2>/dev/null || true; }
[[ "$(warm_count "$WARM_LOG")" == "1" ]] \
  || fail "温めが 1 回でない: $(warm_count "$WARM_LOG") 回 :: $(cat "$WARM_LOG")"
ok "温めは install 1 回につき 1 回だけ"

printf '\n## 失敗したビルドでは温めない\n'
ROOT="$(new_project warmupfail)"
WARM_LOG="$ROOT/warm.log"
FAKE_BIN_CALLS="$WARM_LOG" FAKE_GO_MARK=wf1 run_tool "$ROOT" >/dev/null
: > "$WARM_LOG"
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
FAKE_BIN_CALLS="$WARM_LOG" FAKE_GO_FAIL=1 AUTOBUILD_ARGS=--async run_tool "$ROOT" >/dev/null
wait_for "builder が終わらない" builder_done "$ROOT"
[[ "$(warm_count "$WARM_LOG")" == "0" ]] \
  || fail "ビルド失敗なのに温めが走った (旧バイナリを無駄に起こしている): $(cat "$WARM_LOG")"
ok "install しなかったビルドでは温めない"

printf '\n## --async-check: 判定も裏で行い、答えを exec したツールの子の終了コードで渡す\n'
# 旧バイナリで exec するため、起動したツールからは新しいバイナリの完成もビルド失敗も観測できない。判定の子の答えはその
# 「裏で走っている」ことを伝える唯一の手がかりで、glogx がこれを見て決着をトースト通知する (src/glogx/autobuild.go)。
#
# 起動されるツール (= 既存バイナリ) の代わりを書く。頭は共通で、受け取った判定の子の pid を $pid に入れ、待ち始める合図を出す (run_check)。
# 🚨 合図は、子を待つこのプロセスが出す。手前の sh が出すと、perl へ exec するまでに終わった子を sh が受け取る
write_probe() {  # $1=書く先、stdin=続き
  {
    cat <<'EOS'
#!/usr/bin/perl
my $pid = $ENV{GO_AUTOBUILD_CHECK_PID};
if ($ENV{CHECK_HOLD}) { open(my $h, ">", $ENV{CHECK_HOLD}) or die "CHECK_HOLD: $!"; close $h }
EOS
    cat
  } > "$1"
  chmod +x "$1"
}
# 受け取った pid を自分の子として待ち、答えを出す
CHECK_PROBE="$TMP_DIR/check-probe"
write_probe "$CHECK_PROBE" <<'EOS'
my $answer = !defined $pid ? "none" : waitpid($pid, 0) != $pid ? "not-my-child" : $? & 127 ? "signal" : $? >> 8;
print "check=$answer $ARGV[0]\n";
EOS
# 偽 go は mark を `echo <mark>` として書くので、echo を捨てて probe に代わらせる。最後の語 old は binary_mark が読む
PROBE_OLD=">/dev/null; exec $CHECK_PROBE old"

ROOT="$(new_project asynccheck)"
FAKE_GO_MARK="$PROBE_OLD" run_tool "$ROOT" >/dev/null
freeze "$ROOT"
out="$(run_check "$ROOT")"
[[ "$out" == "check=1 old" ]] || fail "再ビルド不要な起動で、答えが「起こしていない」にならない (got: $out)"
ok "再ビルド不要な起動では、判定の子が 1 で終わる"

for args in --async ''; do
  out="$(AUTOBUILD_ARGS="$args" GO_AUTOBUILD_CHECK_PID=$$ run_tool "$ROOT")"
  [[ "$out" == "check=none old" ]] || fail "判定の子を起こさない起動 ('$args') で、環境から引き継いだ pid をツールへ渡した (got: $out)"
done
out="$(AUTOBUILD_ARGS=--async-check GO_AUTOBUILD_SYNC=1 GO_AUTOBUILD_CHECK_PID=$$ run_tool "$ROOT")"
[[ "$out" == "check=none old" ]] || fail "GO_AUTOBUILD_SYNC=1 が --async-check を打ち消していない (got: $out)"
ok "判定の子を起こさない起動では、ツールへ pid を渡さない"

# 書き込みを禁じた sandbox の中など。ビルドもできないので判定を起こさず、起動のたびに端末へ何かを出すこともしない
chmod 444 "$ROOT/src/tool/.autobuild.log"
: > "$ROOT/stderr"
out="$(AUTOBUILD_ARGS=--async-check run_tool "$ROOT")"
chmod 644 "$ROOT/src/tool/.autobuild.log"
[[ "$out" == "check=none old" && ! -s "$ROOT/stderr" ]] || fail "ログを開けない起動 (got: $out / stderr: $(cat "$ROOT/stderr"))"
ok "ログを開けない所では、何も出さずに旧バイナリで起動する"

bump "$ROOT/src/tool/main.go"
FAKE_GO_MARK=new launch_before_build asynccheck run_check "$ROOT"; out="$REPLY"
[[ "$out" == "check=0 old" ]] || fail "stale な起動で、旧バイナリが動いて答えが「起こした」にならない (got: $out)"
wait_built "$ROOT" new "判定の子が起こしたビルドが完了しない"
ok "stale なら旧バイナリで即 exec し、判定の子は 0 で終わり、次回から新しいバイナリが動く"

# 起こしたと聞いた glogx は、lock が無ければ「作っている側が居なくなった」と読む (autobuild.go の observe)。
# ツールにも HUP の無視が掛かると、popup を閉じても終わらなくなる
STATE_PROBE="$TMP_DIR/state-probe"
write_probe "$STATE_PROBE" <<'EOS'
my $hup = $SIG{HUP} // "default";
waitpid($pid, 0) if defined $pid;
print "check=", (defined $pid ? $? >> 8 : "none"), " lock=", (-d $ARGV[0] ? "yes" : "no"), " hup=$hup\n";
EOS
mkdir -p "$TMP_DIR/slowlock"
# sleep-ok: window: lock を取るのが遅い builder
cat > "$TMP_DIR/slowlock/mkdir" <<'EOS'
#!/bin/sh
# launch_before_build が控えるのは shim の待ちだけ。この下の待ちを入れない
unset SPAWN_POLLS
sleep 0.3
exec /bin/mkdir "$@"
EOS
chmod +x "$TMP_DIR/slowlock/mkdir"
for args in --async-check --async; do
  ROOT="$(new_project "lockfirst$args")"
  FAKE_GO_MARK=">/dev/null; exec $STATE_PROBE $ROOT/src/tool/.autobuild.lock" run_tool "$ROOT" >/dev/null
  freeze "$ROOT"
  bump "$ROOT/src/tool/main.go"
  case "$args" in --async-check) answer=0 run=run_check ;; *) answer=none run=run_tool ;; esac
  PATH="$TMP_DIR/slowlock:$PATH" AUTOBUILD_ARGS="$args" FAKE_GO_MARK=new launch_before_build "lockfirst$args" "$run" "$ROOT"; out="$REPLY"
  [[ "$out" == "check=$answer lock=yes "* ]] || fail "$args: lock ができる前に「起こした」と答えた (動いているビルドを、居なくなったと読む。got: $out)"
  ok "$args: 「起こした」という答えは、lock ができてから届く"
  [[ "$out" == *" hup=default" ]] || fail "$args: 起動したツールが HUP を無視する (got: $out)"
  ok "$args: 起動したツールは HUP で終わるまま"
  wait_built "$ROOT" new "遅く始まったビルドが完了しない"
done

# ログにだけ書ける所 (sandbox など)。builder は lock を取れずに終わるので、lock だけを待つと、ツールが起動しない
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
chmod 555 "$ROOT/src/tool"
rc=0
out="$(PATH="$TMP_DIR/bin:$PATH" AUTOBUILD_ARGS=--async FAKE_GO_CALLS="$ROOT/calls" FAKE_GO_MARK=x "$RUNTIMEOUT" 10 "$ROOT/bin/tool" 2>&1)" || rc=$?
chmod 755 "$ROOT/src/tool"
[[ "$rc" == 0 && "$out" == new ]] || fail "lock を取れない所で、ツールが起動しない (rc=$rc / got: $out)"
ok "lock を取れない所でも、ツールは起動する"

zsh -c 'source "$1"; [[ ! -o posix_traps ]]' zsh "$LIB" || fail "source しただけで、呼び出し側の trap の意味が変わる"
ok "source した側の trap の意味を変えない"

printf '\n## 旧バイナリでの起動を見る項目が、起動の待ちを数えられている\n'
# launch_before_build が待ちを数えられていること。数える仕組み (PATH に置いた刻み・lock の場所) が外れると、数は 0 のままになり、
# 上限つきで待つ退行を通す。lock ができた後も builder の終わりを待つように書き換えた shim で、数が増えることを見る。
# lock を問わない控え (.polls.all) は 2 つの形で見る。控えが空であることを見る項目 (判定を gate で止める起動・lock を持たれたままの起動) が、これに頼る。
# - 同じ起動で、lock が在る間の数より少なくない (gated_launch が読む名前と、stub が書く名前が合っている)。
# - stub を直に呼ぶと、lock が無くても載る (この起動は lock が在る間に必ず刻むので、上だけでは、lock が在るときだけ書く stub が通る)。
# 🚨 書き換えは shim の待ちの行の形に頼る。shim の待ち方を変えたら、ここと launch_before_build の数え方を一緒に直す。
# 🚨 「答えは lock ができてから届く」の項目より後ろに置く。待ちを外す退行で、書き換えられないことを先に知らせると、何が壊れたかが伝わらない
ROOT="$(new_project pollcount)"
# sleep-ok: other: shim の待ちの行を書き換える (待ちではない)
sed 's|do command sleep 0\.002; done$|&; local i=0; while kill -0 "$builder" 2>/dev/null \&\& (( i++ < 20 )); do command sleep 0.002; done|' \
  "$LIB" > "$ROOT/bin/lib/go_autobuild.zsh"
grep -qF '(( i++ < 20 ))' "$ROOT/bin/lib/go_autobuild.zsh" \
  || fail "shim の待ちの行 (_go_autobuild_spawn) を書き換えられない。待ち方を変えたなら、ここの書き換えと launch_before_build の数え方を一緒に直す"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
AUTOBUILD_ARGS=--async FAKE_GO_MARK=new gated_launch pollcount run_tool "$ROOT"
gate_release "$LAUNCH_GATE"
(( LAUNCH_POLLS > 1 )) || fail "lock ができた後も待つ shim なのに、待ちの刻みを数えられていない ($LAUNCH_POLLS 回 / rc=$LAUNCH_RC / got: $LAUNCH_OUT)"
(( LAUNCH_ALL_POLLS >= LAUNCH_POLLS )) || fail "lock ができた後も待つ shim なのに、lock を問わない控えに刻みが載っていない ($LAUNCH_ALL_POLLS 回 / lock が在る間は $LAUNCH_POLLS 回)"
rm -f "$TMP_DIR/stubcheck" "$TMP_DIR/stubcheck.all"
SPAWN_POLLS="$TMP_DIR/stubcheck" SPAWN_POLLS_LOCK="$TMP_DIR/stubcheck.nolock" "$TMP_DIR/countbin/sleep" 0  # sleep-ok: stub: 控える stub を直に呼ぶ (長さ 0)
[[ "$(cat "$TMP_DIR/stubcheck.all" 2>/dev/null)" == 0 && ! -e "$TMP_DIR/stubcheck" ]] \
  || fail "待ちを控える stub が、lock が無いときの待ちを「lock を問わない控え」にだけ載せていない (lock を問わない控え: $(cat "$TMP_DIR/stubcheck.all" 2>/dev/null || echo 無し) / lock が在る間の控え: $(cat "$TMP_DIR/stubcheck" 2>/dev/null || echo 無し)。期待は 0 と 無し)"
wait_built "$ROOT" new "数える見本のビルドが完了しない"
ok "launch_before_build は、lock ができた後も待つ起動を数えられる"

printf '\n## --async-check: 起動は判定を待たず、判定は popup を閉じても終わらない\n'
# 判定 (指紋) が gate の開くまで終わらないラッパー
gated_check_wrapper() {  # $1=root $2=gate
  cat > "$1/bin/tool" <<EOS
#!/usr/bin/env zsh
set -u
source "\${0:A:h}/lib/go_autobuild.zsh"
functions -c _go_autobuild_fingerprint __fp_real
_go_autobuild_fingerprint() {
  local i=0
  unset SPAWN_POLLS   # 起動の待ちを控えるのは shim の待ちだけ。この下の刻みを入れない
  print -r -- entered >> "$2.entered"
  while [[ ! -e "$2.release" && -e "$2.entered" ]] && (( i++ < 400 )); do sleep 0.05; done  # sleep-ok: tick: gate 待ちの刻み (上限つき)
  [[ -e "$2.entered" ]] || exit 70   # 片付けの途中 (偽 go の gate と同じ)
  : > "$2.left"
  __fp_real "\$@"
}
go_autobuild_exec \${AUTOBUILD_ARGS:-} "\${0:A:h}/../src/tool" tool -- "\$@"
EOS
  chmod +x "$1/bin/tool"
}
ROOT="$(new_project checkgate)"
FAKE_GO_MARK='$GO_AUTOBUILD_CHECK_PID' run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
gate_new check; GATE="$REPLY"
gated_check_wrapper "$ROOT" "$GATE"
# 出力をコマンド置換で受ける (gated_launch)。判定の子がツールの stdout を持ったままだと、子が上限まで待って gate を抜けるまで戻らない。
# 🚨 子が生きているか (kill -0) では見分けない。置換は子が fd を閉じた時点で戻るので、終わる途中の子を「生きている」と数える
# 🚨 起動の待ちも控える (gated_launch)。判定が gate の中に居る間は、lock ができず、判定の子も待ちに入らない。判定を待たない起動は、
#    1 度も刻まずにツールを起こす。旧バイナリが起動することだけを見ると、上限つきで待つ起動 (決まった時間・lock ができるまで N 回) が通る
AUTOBUILD_ARGS=--async-check FAKE_GO_MARK=new gated_launch checkbuild run_tool "$ROOT"; check_pid="$LAUNCH_OUT"
gate_release "$LAUNCH_GATE"   # この項目が止めるのは判定だけ。ビルドは止めない
[[ "$LAUNCH_RC" == 0 && "$check_pid" == [0-9]* ]] || fail "ツールが判定の子の pid を受け取っていない (rc=$LAUNCH_RC / got: $check_pid)"
[[ ! -e "$GATE.left" ]] || fail "判定が終わるまで、起動かツールの出力が待たされている"
(( LAUNCH_ALL_POLLS == 0 )) \
  || fail "判定の途中なのに、起動が刻みで待った ($LAUNCH_ALL_POLLS 回。回数と長さ: $(sort "$LAUNCH_GATE.polls.all" | uniq -c | tr -s ' \n' ' '))"
ok "判定の途中でも、ツールは待たずに起動して出力を渡し終える"
wait_for "判定の子が指紋を取り始めない" gate_entered "$GATE"
kill -HUP "$check_pid" || fail "判定の子へ HUP を撃てない (既に終わっている?)"
gate_release "$GATE"
wait_built "$ROOT" new "判定の途中で popup を閉じると、ビルドが始まらない"
ok "判定の子は HUP を無視して、ビルドを起こす"

# 待たないツールに付けるとゾンビが残り、待つツールに付け忘れると裏のビルドを知らせなくなる
senders="$(sed -nE 's|^[[:space:]]*go_autobuild_exec .*--async-check.*/\.\./src/([^/"]+)".*|\1|p' "$ROOT_DIR"/bin/* 2>/dev/null | sort -u)"
[[ "$senders" == glogx ]] \
  || fail "--async-check で起こすツールが glogx だけでない (${senders:-なし})。足すなら、判定の子を待つ実装 (src/glogx/autobuild.go の autobuildCheckSpawned) をそのツールにも置いてから、ここに並べる"
grep -q '"GO_AUTOBUILD_CHECK_PID"' "$ROOT_DIR/src/glogx/autobuild.go" || fail "glogx が判定の子の pid を読まない"
ok "--async-check は、判定の子を待つツール ($senders) にだけ付いている"
# glogx が見るファイルの名前 (lock・失敗記録・ビルド元の記録)。片方だけ変えると、動いているビルドを「居なくなった」と読む
names="$(sed -nE 's|^[[:space:]]*autobuild[A-Za-z]+ = "(\.autobuild\.[a-z]+)"$|\1|p' "$ROOT_DIR/src/glogx/autobuild.go")"
[[ "$(wc -w <<< "$names" | tr -d ' ')" == 3 ]] || fail "glogx が見るファイルの名前を 3 つ拾えない (got: $names)"
for n in $names; do
  grep -qF "\"\$src_dir/$n\"" "$LIB" || fail "glogx が見る $n を、go_autobuild.zsh が使っていない"
done
ok "glogx が見るファイルの名前が、go_autobuild.zsh と揃っている"

printf '\n## 古い失敗記録は無視して再挑戦する (一時的な失敗で永久に止まらない)\n'
# 🚨 backoff の条件は「ソースが失敗記録より新しいか」だが、失敗記録は pull の後に書かれるので
# その条件は二度と成立しない = 一度の一時的な失敗 (toolchain 取得の失敗等) で再ビルドが永久に
# 止まる。実証 (2026-07-31): pull 相当の状態で 1 回失敗させると、要因を解消した後の 3 回の起動で
# go build が 0 回しか呼ばれず古いバイナリに固定された。TTL で救済する。
# 「再挑戦しない」は判定の子が決める (_go_autobuild_should_retry)。答えをバイナリの代わり (CHECK_PROBE) に読ませれば、
# 裏の go が呼ばれないことを時間で待たずに判定できる。
ROOT="$(new_project failttl)"
FAKE_GO_MARK="$PROBE_OLD" run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
AUTOBUILD_ARGS=--async FAKE_GO_FAIL=1 run_tool "$ROOT" >/dev/null
wait_failed "$ROOT"
before="$(calls "$ROOT")"
# TTL 内 (失敗記録は今) はソース未変更でも再挑戦しない = 従来の backoff
out="$(FAKE_GO_MARK=fixed run_check "$ROOT")"
[[ "$out" == "check=1 old" ]] || fail "TTL 内なのに再挑戦した (落ちるビルドを撒く。起動の出力: $out)"
# 🚨 上の判定は「起こすと決めたか」しか見ない。答えと食い違って裏で起こす退行は、裏の go が
#    呼ばれるまで見えないので、ここは否定の確認として待つ (成立条件が無い)
sleep 0.5  # sleep-ok: negative: 起きないことの確認 (直前のコメント参照)
[[ "$(calls "$ROOT")" == "$before" ]] || fail "TTL 内なのに go を呼んだ"
ok "TTL 内はソース未変更で再挑戦しない"
# 失敗記録を TTL より古くすると、ソース未変更でも再挑戦する
mtime_at 30 "$ROOT/src/tool/.autobuild.failed"
AUTOBUILD_ARGS=--async GO_AUTOBUILD_FAILED_TTL=60 FAKE_GO_MARK=fixed run_tool "$ROOT" >/dev/null
wait_for "TTL 超過後も再挑戦しない (一時的な失敗から復帰できない)" \
  binary_is "$ROOT" fixed
ok "TTL を超えた失敗記録は無視して再挑戦する"

printf '\n## 入力を直したら TTL 内でも即座に再挑戦する\n'
# 🚨 「同じ入力で落ちるビルドを撒かない」の裏返し。入力が変われば別の挑戦なので、TTL (既定
# 600 秒) を待つ理由はない。ここが効かないと、コンパイルエラーを直して起動し直しても
# 最大 10 分間ずっと旧版のままになる。既存の「ソースが更新されれば再挑戦する」テストは
# 失敗記録を 30 分前に置いており TTL 経由でも通ってしまうので、この経路を別に縛る。
ROOT="$(new_project fixnow)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
AUTOBUILD_ARGS=--async FAKE_GO_FAIL=1 run_tool "$ROOT" >/dev/null
wait_failed "$ROOT"
printf 'package main\n\n// fixed\n' > "$ROOT/src/tool/main.go"   # 失敗記録は作りたて (TTL 内)
AUTOBUILD_ARGS=--async FAKE_GO_MARK=fixed run_tool "$ROOT" >/dev/null
wait_for "入力を直したのに TTL が切れるまで再挑戦しない" binary_is "$ROOT" fixed
ok "入力が変われば TTL 内でも再挑戦する"

printf '\n## backoff 中の失敗の残り方 (ツール側が stale を判定できる形)\n'
# 失敗が残っていることは env で渡さない: ツール側は「.autobuild.failed が自バイナリより新しいか」で
# 判定する (glogx の autobuildStaleBinary)。ここで固定するのは shim 側の 2 つの前提 —
# 記録が残り続けること・再挑戦していないのに「ビルド中」を名乗らないこと。
ROOT="$(new_project failedstamp)"
FAKE_GO_MARK="$PROBE_OLD" run_tool "$ROOT" >/dev/null   # 初回の同期ビルドで probe を焼き込む
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
AUTOBUILD_ARGS=--async FAKE_GO_FAIL=1 run_tool "$ROOT" >/dev/null
wait_failed "$ROOT"
out="$(run_check "$ROOT")"
[[ "$out" == "check=1 old" ]] || fail "再挑戦していないのに、答えが「起こした」になった (got: $out)"
ok "再挑戦しない間は「ビルド中」を名乗らない"
[[ "$ROOT/src/tool/.autobuild.failed" -nt "$ROOT/src/tool/tool" ]] \
  || fail "失敗記録が自バイナリより新しくない (ツール側が stale を判定できない)"
ok "失敗記録が残り、自バイナリより新しい (stale の判定材料になる)"
grep -q "build failed (exit " "$ROOT/src/tool/.autobuild.log" \
  || fail "ビルド失敗の exit code がログに残らない (シグナル死の原因を追えない)"
ok "ビルド失敗は exit code つきでログに残る"

printf '\n## --async のビルド失敗 (fail-open + backoff)\n'
ROOT="$(new_project asyncfail)"
FAKE_GO_MARK="$PROBE_OLD" run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
out="$(FAKE_GO_FAIL=1 run_check "$ROOT")"
[[ "$out" == "check=0 old" ]] || fail "async ビルド失敗で起動が壊れた (fail-open していない / 裏のビルドを起こしていない: $out)"
ok "async ビルド失敗でも旧版で動き続ける (fail-open)"

wait_failed "$ROOT"
binary_is "$ROOT" old || fail "async ビルド失敗で既存バイナリが壊れた"
ok "ビルド失敗で既存バイナリは壊れない (一時ファイル → rename)"

before="$(calls "$ROOT")"
for _ in 1 2 3; do
  out="$(FAKE_GO_FAIL=1 run_check "$ROOT")"
  [[ "$out" == "check=1 old" ]] || fail "失敗後もソース未変更で再ビルドを撒いている (起動ごとの CPU リーク。起動の出力: $out)"
done
sleep 0.5   # 答えと食い違って裏で起こす退行を見る否定の確認 (上の TTL 内と同じ理由)  # sleep-ok: negative: 起きないことの確認
[[ "$(calls "$ROOT")" == "$before" ]] || fail "失敗後もソース未変更で go を呼んだ"
ok "失敗後はソースが変わるまで再挑戦しない (backoff)"

mtime_at 30 "$ROOT/src/tool/.autobuild.failed"
bump "$ROOT/src/tool/main.go"
AUTOBUILD_ARGS=--async FAKE_GO_MARK=fixed run_tool "$ROOT" >/dev/null
wait_for "ソース更新後も backoff が解除されない (再挑戦しない)" \
  binary_is "$ROOT" fixed
# 失敗記録の削除は install (mv) の後 (_go_autobuild_build の末尾)。バイナリの更新を
# 見てから即時に不在を assert すると、その隙間を踏んで空振りする (CI で実際に踏んだ flake)
wait_for "成功後も失敗記録が残っている" test '!' -f "$ROOT/src/tool/.autobuild.failed"
ok "ソースが更新されれば再挑戦し、成功で失敗記録が消える"

printf '\n## go_autobuild_spawn_if_stale: 走行中のツールから再ビルドを起動する\n'
# glogx が pull 後に呼ぶ入口。判定 (指紋 stale + backoff) は起動時と同じ規準を共有し、
# ツール側へ写経させない。走行中のプロセスを exec で置き換えないのが exec 版との違い。
spawn_if_stale() {  # $1=root → 0 = ビルドを起動した
  PATH="$TMP_DIR/bin:$PATH" FAKE_GO_CALLS="$1/calls" FAKE_GO_MARK="${FAKE_GO_MARK:-v1}" \
    zsh -c 'source "$1"; go_autobuild_spawn_if_stale "$2" tool' zsh \
    "$1/bin/lib/go_autobuild.zsh" "$1/src/tool" 2>>"$1/stderr"
}

ROOT="$(new_project spawnif)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
before="$(calls "$ROOT")"
spawn_if_stale "$ROOT" && fail "最新なのにビルドを起動した"
[[ "$(calls "$ROOT")" == "$before" ]] || fail "最新なのに go build が走った"
ok "最新なら起動しない (rc=1)"

# pull でソースが降ってきた状況 = 指紋が変わる
bump "$ROOT/src/tool/main.go"
FAKE_GO_MARK=pulled spawn_if_stale "$ROOT" || fail "stale なのにビルドを起動しない"
wait_built "$ROOT" pulled "起動したビルドの成果物が設置されない"
ok "stale なら裏ビルドを起動し、成果物が設置される"

# backoff: 同じ入力で失敗した直後は再挑戦しない (起動時と同じ規準)
ROOT="$(new_project spawnifbackoff)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
FAKE_GO_FAIL=1 spawn_if_stale "$ROOT" || fail "stale なのにビルドを起動しない"
wait_failed "$ROOT"
before="$(calls "$ROOT")"
spawn_if_stale "$ROOT" && fail "同じ入力で落ちた直後に再挑戦した (毎回ビルドを撒く)"
[[ "$(calls "$ROOT")" == "$before" ]] || fail "backoff 中に go build が走った"
ok "同じ入力での失敗直後は再挑戦しない (backoff を共有する)"

printf '\n## lock\n'
ROOT="$(new_project lock)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
# 生きている builder の lock は尊重する (自分の pid を持ち主に据える = 確実に生存)
mkdir -p "$ROOT/src/tool/.autobuild.lock"
printf '%s\n' "$$" > "$ROOT/src/tool/.autobuild.lock/pid"
before="$(calls "$ROOT")"
# lock を尊重するかは、shim ではなく裏で起こした builder が決める (_go_autobuild_spawn の _go_autobuild_take_lock)。builder は lock を
# 取れないと何も書かずに抜けるので、ラッパーが包んだ _go_autobuild_take_lock に、判断 (rc) と builder の pid を書かせて待つ。
# 🚨 固定の時間で待たない。判断の前に待ちが切れると、「go を呼んでいない」は何も見ていない。そのうえ、次の項目が lock を死んだ
#    持ち主のものに作り直した後で、この builder がそれを奪って v1 を作る。その間に着いた次の項目の builder は lock を取れずに終わり、
#    taken が入らない (混んだマシンでだけ落ちる)。
# 🚨 shim が lock の判断をこの名前で呼ばなくなると、印は来ない (下の待ちが落ちる)。
# 🚨 起動の待ちも控える (gated_launch)。正しい待ち (_go_autobuild_spawn) は lock が在れば回らないので、lock を持たれたままの起動は
#    1 度も刻まない。控えつきのほかの起動は lock が無い状態から始まるので、「ほかの builder の lock が在る間は待つ」起動
#    (ビルド中に開いた 2 つ目の popup が、ビルドが終わるまで出ない) は、ここでしか見えない。判定を待たない起動 (--async-check) も同じ状態で起こす
# 🚨 lock の古さを 2 通りで回す (どちらも timeout の手前なので、奪われない。時刻は pid を書いた後に置く。書くと dir の時刻が動く)。
#    - 0 分前: できたばかりの lock。ビルド中に開いた 2 つ目の起動が出会うのは、この形。古さで分ける退行 (新しい lock は持ち主を
#      見ずに奪う・新しい lock のときだけ起動が待つ) は、ここでしか見えない。
#    - 10 分前: 断るついでに lock を新しくする退行を見る (pid が使い回された lock が、timeout に届かなくなる)。pid も成果物も変わらないので、
#      時刻でしか見えない。0 分前の周では、動かしても同じ秒になりうる (新しい lock のときだけ動かす退行は、秒の境目をまたいだ回にしか見えない)。
#    時刻は起動のたびに置き直す。古さごとに 1 度だけ置くと、2 つ目の起動が出会う lock は、1 つ目の起動と待ちの分だけ古い。
#    置き直しても、shim が読むまでに秒の境目をまたげば 1 秒になる (できて 1 秒未満の lock でだけ分ける退行は、またいだ回に通る)。
# 🚨 起動には上限を付ける (TOOL_LIMIT)。lock が消えるまで上限なしに待つ起動は、lock の持ち主がこのテスト自身なので、戻らない
#    (ビルドが起きないので、偽 go が gate を諦める上限にも当たらない)。
# ツールへ渡る引数と GO_AUTOBUILD_CHECK_PID は、ここでは見ていない (lock が在るときだけ渡し方を変える shim は通る)。go_autobuild_exec は lock を
# 読まないので、lock の有無で起こし方が分かれる枝は無い。その枝ができたら、ここで見る (pid の受け渡しは、lock が無い状態の項目が見る)。
launch_limit=60
for lock_age in 0 10; do
  for mode in --async --async-check; do
    state="lock: ${lock_age} 分前 / 起動: $mode"
    mtime_at "$lock_age" "$ROOT/src/tool/.autobuild.lock"
    lock_mtime="$(stat -f %m "$ROOT/src/tool/.autobuild.lock")"
    rm -f "$ROOT/lock-verdict"
    TOOL_LIMIT="$launch_limit" LOCK_VERDICT="$ROOT/lock-verdict" AUTOBUILD_ARGS="$mode" gated_launch "lockheld$lock_age$mode" run_tool "$ROOT"
    gate_release "$LAUNCH_GATE"   # ビルドは起きないはず。起きたときに、偽 go を gate の中に残さない
    [[ "$LAUNCH_RC" == 0 ]] \
      || fail "lock を持たれたままの起動が失敗した (rc=${LAUNCH_RC}。124 なら、${launch_limit} 秒たっても戻らなかった。その間の刻みは $LAUNCH_ALL_POLLS 回 / got: $LAUNCH_OUT / $state)"
    [[ "$LAUNCH_OUT" == old ]] \
      || fail "ほかの builder が lock を持っている間の起動で、旧バイナリが動かなかった (got: $LAUNCH_OUT / $state)"
    (( LAUNCH_ALL_POLLS == 0 )) \
      || fail "ほかの builder が lock を持っている間、起動が刻みで待った ($LAUNCH_ALL_POLLS 回。回数と長さ: $(sort "$LAUNCH_GATE.polls.all" | uniq -c | tr -s ' \n' ' ')/ $state)"
    wait_for "裏の builder が lock の判断 (_go_autobuild_take_lock) を終えない ($state)" test -s "$ROOT/lock-verdict"
    read -r verdict builder_pid < "$ROOT/lock-verdict"
    [[ "$verdict" == 1 ]] || fail "生きている builder の lock を取った (lock の判断の rc=$verdict / $state)"
    wait_for "lock を取れなかった builder が終わらない ($state)" builder_gone "$builder_pid"
    [[ "$(calls "$ROOT")" == "$before" ]] || fail "生きている builder がいるのに二重ビルドした ($state)"
    [[ "$(cat "$ROOT/src/tool/.autobuild.lock/pid" 2>/dev/null)" == "$$" ]] \
      || fail "生きている builder の lock を壊した (lock の pid: $(cat "$ROOT/src/tool/.autobuild.lock/pid" 2>/dev/null || echo 無し) / 元の持ち主: $$ / $state)"
    [[ "$(stat -f %m "$ROOT/src/tool/.autobuild.lock" 2>/dev/null)" == "$lock_mtime" ]] \
      || fail "生きている builder の lock の時刻を動かした ($state)"
  done
done
ok "生存中の builder の lock を尊重する (多重ビルドしない。起動は待たず、旧バイナリが動く)"

# 死んだ持ち主の lock は奪う。これが効かないと旧版に永久固定される
rm -rf "$ROOT/src/tool/.autobuild.lock"
mkdir -p "$ROOT/src/tool/.autobuild.lock"
dead_pid="$(bash -c 'echo $$')"  # 即終了した子の pid = 生存していない
printf '%s\n' "$dead_pid" > "$ROOT/src/tool/.autobuild.lock/pid"
AUTOBUILD_ARGS=--async FAKE_GO_MARK=taken run_tool "$ROOT" >/dev/null
wait_built "$ROOT" taken "死んだ builder の lock を奪えず旧版に固定された"
ok "死んだ builder の lock を奪って再ビルドする"

# pid が生きて見えても timeout 超過の lock は奪う (pid 再利用での永久固定の救済)
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
rm -rf "$ROOT/src/tool/.autobuild.lock"
mkdir -p "$ROOT/src/tool/.autobuild.lock"
printf '%s\n' "$$" > "$ROOT/src/tool/.autobuild.lock/pid"
mtime_at 120 "$ROOT/src/tool/.autobuild.lock"
AUTOBUILD_ARGS=--async FAKE_GO_MARK=stolen GO_AUTOBUILD_LOCK_TIMEOUT=60 run_tool "$ROOT" >/dev/null
wait_for "timeout 超過の lock を奪えない (pid 再利用時に永久固定される)" \
  binary_is "$ROOT" stolen
ok "timeout を超えた lock は持ち主が生きて見えても奪う"

# age が取れない環境 (zstat 不在) で「不明なら奪う」にすると生存 builder の lock を毎回
# 奪って多重ビルドになる。age 判定を潰して pid 判定に落ちることを pin する。
# 🚨 3 つを並べて見る (差し替えた age が呼ばれた・生きている持ち主への答え・死んだ持ち主への答え = 1 1 0)。
# - 生きている持ち主への答えは、0 でないことではなく 1 であることを見る。判定まで届かない形 (source の失敗・関数名の変更 = 127) も 0 ではない
# - 1 つ目が無いと、差し替えが外れても通る (本物の age は、作った直後の lock に 0 秒と答えて pid の判定へ進む。age が取れない場面を 1 度も作らない)
# - 3 つ目が無いと、「age が取れなければ、pid を見ずに断る」でも通る (死んだ builder の lock を誰も奪えず、旧バイナリに固定される)
out="$(zsh -c 'source "'"$LIB"'"
  aged=0
  _go_autobuild_age() { aged=1; REPLY=; return 1 }
  d=$(mktemp -d); mkdir "$d/.autobuild.lock"; print -r -- $$ >| "$d/.autobuild.lock/pid"
  _go_autobuild_take_lock "$d/.autobuild.lock" 99999; live=$?
  : & gone=$!; wait $gone
  print -r -- $gone >| "$d/.autobuild.lock/pid"
  _go_autobuild_take_lock "$d/.autobuild.lock" 99999; dead=$?
  rm -rf $d; print -r -- "$aged $live $dead"' 2>/dev/null)" || true
[[ "$out" == "1 1 0" ]] || fail "age 不明 (zstat 不在) のとき、lock を pid で判定していない (age の差し替えが呼ばれた・生きている持ち主への答え・死んだ持ち主への答え = ${out:-出力なし}。期待は 1 1 0。2 つ目が 0 = 奪った = 多重ビルドになる / 3 つ目が 1 = 死んだ持ち主の lock を奪えない)"
ok "age が取れない環境でも、lock は pid で判定する (生きている持ち主は尊重し、死んだ持ち主からは奪う)"

printf '\n## ビルド中に lock を奪われたら install しない\n'
# 奪った側は自分より新しいソースでビルドしている。古い成果物を後から被せると
# 「バイナリ mtime = 今」で stale 判定を欺き、黙って古い版に固定される。
ROOT="$(new_project stolen_mid)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
gate_new stolen_mid; GATE="$REPLY"
AUTOBUILD_ARGS=--async FAKE_GO_GATE="$GATE" FAKE_GO_MARK=slow run_tool "$ROOT" >/dev/null
wait_for "builder が lock を取らない" test -s "$ROOT/src/tool/.autobuild.lock/pid"   # -s: 作った直後の空を読むと、下の builder_gone が何も待たない
builder_pid="$(cat "$ROOT/src/tool/.autobuild.lock/pid")"
printf '%s\n' "$$" > "$ROOT/src/tool/.autobuild.lock/pid"  # 別の builder に奪われた状態にする
gate_release "$GATE"   # 奪われた状態のまま完走させる
wait_for "lock を奪われた builder が終わらない" builder_gone "$builder_pid"
binary_is "$ROOT" old || fail "lock を奪われた builder が古い成果物を install した (got: $(binary_mark "$ROOT"))"
[[ -f "$ROOT/src/tool/.autobuild.failed" ]] && fail "install 中止を失敗として記録した (次回の再挑戦が止まる)"
ok "lock を奪われた builder は install を中止し、失敗記録も残さない"
# 奪った側 (このテスト自身) が持ち主として残るので自分で片付ける。builder は他人の lock を
# 消さない (「lock を解放してよいのは持ち主だけ」) ため、放っておくと末尾の残骸チェックに出る。
rm -rf "$ROOT/src/tool/.autobuild.lock"

printf '\n## GO_AUTOBUILD_SYNC は --async を打ち消す\n'
ROOT="$(new_project syncenv)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
out="$(AUTOBUILD_ARGS=--async GO_AUTOBUILD_SYNC=1 FAKE_GO_MARK=now run_tool "$ROOT")"
[[ "$out" == "now" ]] || fail "GO_AUTOBUILD_SYNC=1 でも旧版が動いた (got: $out)"
ok "GO_AUTOBUILD_SYNC=1 なら同じ起動で新版が動く"

printf '\n## toolchain 警告は手元 go が go.mod より古いときだけ\n'
# 前置き一致で判定すると go1.25.4 vs go.mod 1.25.0 (手元が新しい) でも警告が出る。
# 実際に出ていた誤発火の回帰ガード。
ROOT="$(new_project gover)"
FAKE_GO_VERSION=go1.99.4 run_tool "$ROOT" >/dev/null
grep -q 'toolchain' "$ROOT/stderr" && fail "手元 go が go.mod より新しいのに toolchain 警告が出た"
ok "手元 go が要求より新しければ警告しない (パッチ版の誤発火防止)"

ROOT="$(new_project gover_old)"
FAKE_GO_VERSION=go1.98.0 run_tool "$ROOT" >/dev/null
grep -q 'toolchain' "$ROOT/stderr" || fail "手元 go が go.mod より古いのに toolchain 警告が出ない"
ok "手元 go が要求より古ければ警告する (popup 内のフリーズ見えを説明する)"

printf '\n## zsh/system を持たない zsh でも動く\n'
# ${sysparams[pid]:-$$} と書くと、zsh は未定義の連想配列への添字参照を set -u で fatal に
# するためフォールバックが効かず、ラッパーが起動しなくなる。zmodload 行を落とした複製で
# その経路を決定的に踏む。
NOSYS_LIB="$TMP_DIR/nosys_lib.zsh"
# zmodload を失敗させて else 側 ($$ への縮退) を強制する
sed 's|^if zmodload zsh/system 2>/dev/null; then|if false; then|' "$LIB" > "$NOSYS_LIB"
grep -q 'if false; then' "$NOSYS_LIB" || fail "zsh/system 取得の分岐を潰せていない (テストが経路を踏めていない)"
ROOT="$(new_project nosys)"
cp "$NOSYS_LIB" "$ROOT/bin/lib/go_autobuild.zsh"
out="$(FAKE_GO_MARK=v1 run_tool "$ROOT")"
[[ "$out" == "v1" ]] || fail "zsh/system 不在で初回ビルドが動かない (got: $out / stderr: $(tail -1 "$ROOT/stderr"))"
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
AUTOBUILD_ARGS=--async FAKE_GO_MARK=v2 launch_before_build nosys run_tool "$ROOT"; out="$REPLY"
[[ "$out" == "v1" ]] || fail "zsh/system 不在で --async が旧版起動にならない (got: $out)"
wait_for "zsh/system 不在でバックグラウンドビルドが完了しない" binary_is "$ROOT" v2
ok 'zsh/system が無い zsh でも同期・async ともに動く ($$ への縮退)' 

printf '\n## ビルド中に着地したソース更新を飲まない\n'
# 🚨 成果物の mtime を install した時刻にすると、「ビルド中に入った編集」が永久に取り込まれない:
# 編集の mtime < install の mtime になるので stale 判定が二度と成立しない。glogx を触りながら
# popup で起動する = この repo の開発ループそのもので踏む。
ROOT="$(new_project midedit)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
gate_new midedit; GATE="$REPLY"
AUTOBUILD_ARGS=--async FAKE_GO_GATE="$GATE" FAKE_GO_MARK=mid run_tool "$ROOT" >/dev/null
wait_for "builder が動き出さない" has_workfile "$ROOT"
wait_for "偽 go がゲートに入らない" gate_entered "$GATE"
touch "$ROOT/src/tool/main.go"   # ← ビルド実行中 (指紋の確定後) に着地した編集
gate_release "$GATE"
wait_built "$ROOT" mid "ビルドが完了しない"
AUTOBUILD_ARGS=--async FAKE_GO_MARK=after run_tool "$ROOT" >/dev/null
wait_for "ビルド中の編集が拾われない (以後まったく再ビルドされない)" \
  binary_is "$ROOT" after
ok "ビルド中に着地したソース更新を次の起動で拾う"

printf '\n## 走行中の builder は、あとから入った新しいバイナリを踏まない\n'
# 🚨 同期ビルド (GO_AUTOBUILD_SYNC=1 =「今すぐ新版が欲しい」) は lock を取らないので、走行中の
# async builder は「lock を奪われた」判定に引っかからない。時刻で見ないと、あとから入った
# 新しいバイナリを古い成果物で踏み、ユーザーの復旧操作を黙って巻き戻す。
ROOT="$(new_project revert)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
gate_new revert; GATE="$REPLY"
AUTOBUILD_ARGS=--async FAKE_GO_GATE="$GATE" FAKE_GO_MARK=slow run_tool "$ROOT" >/dev/null
wait_for "builder が動き出さない" has_workfile "$ROOT"   # 同期ビルドは builder の started_at より後に始める
builder_pid="$(cat "$ROOT/src/tool/.autobuild.lock/pid")"
GO_AUTOBUILD_SYNC=1 FAKE_GO_MARK=now run_tool "$ROOT" >/dev/null
binary_is "$ROOT" now || fail "前提が崩れた: 同期ビルドが入っていない (got: $(binary_mark "$ROOT"))"
gate_release "$GATE"   # 新しいバイナリが入った後で走行中の builder を完走させる
wait_for "走行中の builder が終わらない" builder_gone "$builder_pid"
binary_is "$ROOT" now \
  || fail "走行中の builder が新しいバイナリを古い成果物で踏んだ (got: $(binary_mark "$ROOT"))"
ok "走行中の builder は、あとから入った新しいバイナリを踏まない"

# 同じことを go list の最中で: 開始時点の記録 (seen) は go list の前に取る。後に取ると、go list の間に完走した同期ビルドの
# 記録を「開始時点」と読み、自分より後に始まったビルドの成果物を古い成果物で踏む
ROOT="$(new_project revertlist)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
gate_new revertlist; GATE="$REPLY"
AUTOBUILD_ARGS=--async FAKE_GO_LIST_GATE="$GATE" FAKE_GO_MARK=slow run_tool "$ROOT" >/dev/null
wait_for "builder が go list に入らない" gate_entered "$GATE"
builder_pid="$(cat "$ROOT/src/tool/.autobuild.lock/pid")"
GO_AUTOBUILD_SYNC=1 FAKE_GO_MARK=now run_tool "$ROOT" >/dev/null
binary_is "$ROOT" now || fail "前提が崩れた: 同期ビルドが入っていない (got: $(binary_mark "$ROOT"))"
gate_release "$GATE"
wait_for "走行中の builder が終わらない" builder_gone "$builder_pid"
binary_is "$ROOT" now \
  || fail "go list の最中の builder が、その間に入った新しいバイナリを古い成果物で踏んだ (got: $(binary_mark "$ROOT"))"
ok "go list の最中の builder も、その間に入った新しいバイナリを踏まない"

printf '\n## lock を解放してよいのは持ち主だけ\n'
# 🚨 EXIT trap が所有権を見ずに rm -rf すると、timeout 超過で lock を奪われた builder が
# 「奪った側の lock」まで消す。以後その src は無施錠になり多重ビルドが漏れる。
ROOT="$(new_project lockown)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
gate_new lockown; GATE="$REPLY"
AUTOBUILD_ARGS=--async FAKE_GO_GATE="$GATE" FAKE_GO_MARK=slow run_tool "$ROOT" >/dev/null
wait_for "builder が lock を取らない" test -s "$ROOT/src/tool/.autobuild.lock/pid"   # -s: 作った直後の空を読むと、下の builder_gone が何も待たない
builder_pid="$(cat "$ROOT/src/tool/.autobuild.lock/pid")"
printf '%s\n' "$$" > "$ROOT/src/tool/.autobuild.lock/pid"  # 別の builder に奪われた状態にする
gate_release "$GATE"
wait_for "lock を奪われた builder が終わらない" builder_gone "$builder_pid"
[[ -f "$ROOT/src/tool/.autobuild.lock/pid" ]] \
  || fail "lock を奪われた builder が、奪った側の lock まで消した (以後この src は無施錠)"
ok "lock を奪われた builder は、奪った側の lock を消さない"
rm -rf "$ROOT/src/tool/.autobuild.lock"  # 奪った状態を残さない (末尾の残骸チェック用)

printf '\n## ビルド元の tree hash を記録する (診断用。判定には使わない)\n'
# 🚨 判定に使わない理由: tree hash はコミット済みの内容しか見ないので、未コミットの編集を
# 拾えない (= ソースを触りながら起動する開発ループが再ビルドされなくなる)。記録だけなら
# 嘘をつかないので、「古い版で動いています」を「動いているのは tree X / 今は Y」と言える。
ROOT="$(new_project rev)"
( cd "$ROOT" && git init -q && git add -A \
  && git -c user.email=t@t -c user.name=t commit -qm init ) >/dev/null 2>&1
FAKE_GO_MARK=v1 run_tool "$ROOT" >/dev/null
want="$(cd "$ROOT" && git rev-parse HEAD:src/tool 2>/dev/null)"
[[ -n "$want" ]] || fail "前提が崩れた: テスト用 repo の tree hash が取れない"
[[ "$(cat "$ROOT/src/tool/.autobuild.rev" 2>/dev/null)" == "$want" ]] \
  || fail "ビルド元の tree hash が記録されない (got: $(cat "$ROOT/src/tool/.autobuild.rev" 2>/dev/null))"
ok "ビルド元の tree hash を記録する"

printf 'package main\n' >> "$ROOT/src/tool/main.go"
FAKE_GO_MARK=v2 run_tool "$ROOT" >/dev/null
grep -q '+dirty' "$ROOT/src/tool/.autobuild.rev" \
  || fail "未コミットの状態から作ったのに +dirty が付かない (記録が嘘をつく)"
ok "未コミットの変更から作ったら +dirty を添える"

# 判定に使っていないことの確認: tree hash は変わっていないが、編集は拾われている
[[ "$(cd "$ROOT" && git rev-parse HEAD:src/tool)" == "$want" ]] \
  || fail "前提が崩れた: コミットしていないのに tree hash が変わった"
binary_is "$ROOT" v2 || fail "未コミットの編集で再ビルドされない (tree hash を判定に使ってしまっている)"
ok "tree hash が同じでも未コミットの編集は拾う (判定は指紋)"

# 🚨 まだ git add していない新規 .go も go build の入力に入る。追跡対象しか見ない判定だと
# 「コミットに存在しないコードで動いているのに clean な tree hash」を記録してしまう。
( cd "$ROOT" && git checkout -q -- src/tool/main.go )
printf 'package main\n\nfunc helper() {}\n' > "$ROOT/src/tool/newfile.go"   # untracked
FAKE_GO_MARK=v3 run_tool "$ROOT" >/dev/null
grep -q '+dirty' "$ROOT/src/tool/.autobuild.rev" \
  || fail "git add 前の新規 .go を含むのに clean な tree hash を記録した (診断が嘘をつく)"
ok "git add していない新規 .go も +dirty として数える"
rm -f "$ROOT/src/tool/newfile.go"

# 🚨 dirty の範囲は指紋の入力集合と揃える。*_test.go は go build の入力ではない (指紋も無視する)
# ので、それだけが変わっていても成果物はコミットの内容そのもの = clean。ここがズレると、
# テストを常時いじるこの repo では +dirty が出っぱなしになり、記録が何も言わなくなる。
( cd "$ROOT" && git add -A && git -c user.email=t@t -c user.name=t commit -qm addtest ) >/dev/null 2>&1
printf 'package sub\n\n// touched\n' > "$ROOT/src/tool/sub/sub_test.go"
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"   # 再ビルドを起こす (指紋を変えるのは本体側)
FAKE_GO_MARK=v4 run_tool "$ROOT" >/dev/null
grep -q '+dirty' "$ROOT/src/tool/.autobuild.rev" \
  && fail "*_test.go の変更だけで +dirty が付いた (指紋は無視するのに記録は dirty と言う)"
ok "*_test.go の変更は +dirty に数えない (指紋の入力集合と揃える)"

printf '\n## あとから始まった新しいビルドが、先に終わった古いビルドに負けない\n'
# 🚨 install ガードは「順序」を見る必要がある。内容一致だけで見ると「あとから完走した方が
# 無条件で降りる」になり、最新の入力でビルドした方が捨てられる。ここが効かないと、stale
# トーストが案内する復旧手順 (GO_AUTOBUILD_SYNC=1) が先行 builder に負けて旧版のまま起動する。
# 同期で起動するツール (出力を後段が読むもの) では「旧版の結果を新コードの結果と誤認させない」
# という設計意図そのものを破る。
ROOT="$(new_project order)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
printf 'package main\n\n// A\n' > "$ROOT/src/tool/main.go"
# 🚨 2 本を同時に走らせ、**完走の順を明示的に決める**。固定 sleep (A=1s / B=4s) で
# 「A が先に終わるはず」に賭けていた形を、ゲートの release 順に置き換えた。
gate_new orderA; GATE_A="$REPLY"
gate_new orderB; GATE_B="$REPLY"
( AUTOBUILD_ARGS=--async FAKE_GO_GATE="$GATE_A" FAKE_GO_MARK=A run_tool "$ROOT" >/dev/null 2>&1 ) &
A_PID=$!
wait_for "先行ビルドが動き出さない" has_workfile "$ROOT"   # A の started_at と指紋が確定してから B を入れる
wait_for "先行ビルドがゲートに入らない" gate_entered "$GATE_A"
printf 'package main\n\n// B\n' > "$ROOT/src/tool/main.go"   # あとから始まる方が新しい入力
( GO_AUTOBUILD_SYNC=1 FAKE_GO_GATE="$GATE_B" FAKE_GO_MARK=B run_tool "$ROOT" >/dev/null 2>&1 ) &
B_PID=$!
# B がゲートに入った = B の started_at は A より後。ここまでは 2 本とも走行中
wait_for "後発の同期ビルドがゲートに入らない" gate_entered "$GATE_B"
# 🚨 `wait "$A_PID"` では A の完走を待てない。--async のラッパーは builder を detach して
#    即座に exit するので、$A_PID は**とっくに死んでいる**。ここで B を開けると 2 本が
#    同時に走り出し、A が最後に install した回だけ `got: A` で落ちる (実測: 12 回に 1 回)。
#    待つべきは「A の成果物が入ったこと」そのもの。
# 🚨 成果物だけも待たない。A が記録 (.autobuild.built) を書く前に B を開けると、B は「記録は書き換わっていない」と読んで、順序を
#    比べずに install する (順序の比較を外す退行が通る)。A が lock を放すまで待つ (B は同期で、lock を取らない)。
gate_release "$GATE_A"   # 先に始まった A を先に install させる
wait_built "$ROOT" A "先行ビルド A が install されない"
wait "$A_PID" 2>/dev/null || true
gate_release "$GATE_B"
wait "$B_PID" 2>/dev/null || true
binary_is "$ROOT" B \
  || fail "あとから始まった新しい入力のビルドが捨てられた (got: $(binary_mark "$ROOT"))"
ok "あとから始まったビルドが勝つ (完走の順ではなく開始の順で決まる)"

printf '\n## 記録の時刻が未来でも、単独のビルドは捨てられない\n'
# 🚨 install ガードは「記録された絶対時刻」を今の時計と比べる。時計が巻き戻る (NTP の step /
# スリープ復帰 / 進んだ時計のホストで書かれた src_dir を rsync・バックアップ復元で持ってくる) と、
# 他に走っているビルドが 1 本も無くても「あとから始まったビルドが既に入っている」と誤判定する。
# しかも失敗ではないので .autobuild.failed を書かず backoff も効かない = 時計が追いつくまで
# 毎起動フルビルドして毎回捨てる。単独のビルドは時計に関係なく install できなければならない。
ROOT="$(new_project skew)"
FAKE_GO_MARK=v1 run_tool "$ROOT" >/dev/null
freeze "$ROOT"
skew_stamp() {  # 記録の 1 行目 (開始時刻) だけを未来へ差し替える
  local f="$1/src/tool/.autobuild.built" body
  body="$(tail -n +2 "$f")"
  { printf '%s\n' "99999999999.0"; printf '%s' "$body"; } > "$f"
}
skew_stamp "$ROOT"
bump "$ROOT/src/tool/main.go"
out="$(FAKE_GO_MARK=v2 run_tool "$ROOT")"
[[ "$out" == "v2" ]] \
  || fail "記録の時刻が未来だと、他に走っていなくても install が捨てられる (got: $out)"
ok "記録の時刻が未来でも、単独のビルドは install される"

# 🚨 さらに悪い派生: バイナリ不在の初回経路でも同じガードが発火する。install 中止は失敗では
# ない (return 0) ので go_autobuild_exec の `|| exit 1` が効かず、存在しないバイナリを exec して
# rc=127 で死ぬ。「旧版が動く」ですらなくツールが起動しない。stale トーストを見た人が
# 「バイナリを消して作り直させる」をやると踏む。
skew_stamp "$ROOT"
rm -f "$ROOT/src/tool/tool"
if ! out="$(FAKE_GO_MARK=v3 run_tool "$ROOT")"; then
  fail "記録の時刻が未来だとバイナリ不在から復旧できない (ツールが起動しない)"
fi
[[ "$out" == "v3" ]] || fail "バイナリを作り直したのに別の版が動いた (got: $out)"
ok "記録の時刻が未来でも、バイナリ不在なら必ず作り直す"

printf '\n## 走行中の builder の作業ファイルを、あとから来た builder が消さない\n'
# 🚨 同期ビルド (GO_AUTOBUILD_SYNC=1 / バイナリ不在の初回) は lock を取らないので、spawn が
# lock 取得直後に走らせる .autobuild.new.* の掃除と直列化されない。掃除が走行中の目印を消すと:
#   - install ガード [[ "$bin" -nt "$started" ]] は zsh の -nt が「参照先不在 = FALSE」に倒れて素通り
#   - touch -r "$started" も黙って失敗し、成果物の mtime が install 時刻のまま残る
# = 2 つの修正が同時に、ログにも痕跡を残さず OFF になる。glogx の stale トーストは復旧手順として
# GO_AUTOBUILD_SYNC=1 を案内するので「案内どおり同期ビルド中に popup を開く」だけで踏む。
ROOT="$(new_project sweep)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
gate_new sweep; GATE="$REPLY"
( GO_AUTOBUILD_SYNC=1 FAKE_GO_GATE="$GATE" FAKE_GO_MARK=sync run_tool "$ROOT" >/dev/null 2>&1 ) &
SYNC_PID=$!
wait_for "同期ビルドが始まらない" has_workfile "$ROOT"
wait_for "同期ビルドがゲートに入らない" gate_entered "$GATE"
marker="$(find "$ROOT/src/tool" -name '.autobuild.new.*' -print -quit)"
AUTOBUILD_ARGS=--async FAKE_GO_MARK=other run_tool "$ROOT" >/dev/null   # ← spawn の掃除が走る
# 掃除は spawn の中で lock 取得の直後・ビルドの前に走る。あとから来た builder の成果物が入った
# 時点で掃除は済んでいる (同期ビルドはゲートで走行中のまま)
wait_for "あとから来た builder が完走しない" binary_is "$ROOT" other
[[ -e "$marker" ]] \
  || fail "走行中の builder の作業ファイルを、あとから来た builder が消した: ${marker##*/}"
ok "走行中の builder の作業ファイルを、あとから来た builder が消さない"
gate_release "$GATE"
wait "$SYNC_PID" 2>/dev/null || true

printf '\n## 相対パスで呼ばれても一時ファイルの置き場所がずれない\n'
# 🚨 -C はビルド前に chdir するので、src_dir が相対だと -o の出力先が「移動後の cwd 基準」に
# なり、意図しない場所へ書く。_go_autobuild_build の ${1:a} 正規化がそれを潰している。
# 現在の呼び出しは全て ${0:A:h} 由来で絶対だが、-C を使う限りこれは前提であって偶然ではない。
ROOT="$(new_project relpath)"
FAKE_GO_MARK=v1 run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
( cd "$ROOT/bin" && PATH="$TMP_DIR/bin:$PATH" FAKE_GO_CALLS="$ROOT/calls" FAKE_GO_MARK=rel \
    zsh -c 'source ./lib/go_autobuild.zsh; _go_autobuild_build ../src/tool tool 1' >/dev/null 2>&1 )
binary_is "$ROOT" rel || fail "相対 src_dir で呼ぶと成果物が入らない (got: $(binary_mark "$ROOT"))"
stray="$(find "$ROOT/bin" -name '.autobuild.new.*' | head -3)"
[[ -z "$stray" ]] || fail "相対 src_dir で一時ファイルを cwd 側へ書いた: $stray"
grep -q zsh <<< "$(head -1 "$ROOT/bin/tool")" || fail "相対 src_dir で cwd 側の別ファイル (ラッパー) を成果物で上書きした"
ok "相対 src_dir でも成果物と一時ファイルが src 側に置かれる"

printf '\n## spawn したビルドは popup を閉じたときの HUP で死なない\n'
# 🚨 実害 (2026-08-01): tmux popup を閉じると process group へ HUP が飛び、裏で走っている
# go build が exit 129 (=128+SIGHUP) で死ぬ。失敗記録が残るので以後は TTL が切れるまで旧版に
# 固定され、「古い版で動いています」が出続けてビルドされない状態になった。
#
# ここで pin するのは「裏のシェルが立てた無視 (_go_autobuild_ignore_hangup) が、ビルドプロセスまで届いていること」。
ROOT="$(new_project hup)"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
PIDFILE="$ROOT/go.pid"
gate_new hup; GATE="$REPLY"
AUTOBUILD_ARGS=--async FAKE_GO_GATE="$GATE" FAKE_GO_MARK=survived FAKE_GO_PIDFILE="$PIDFILE" \
  run_tool "$ROOT" >/dev/null
wait_for "ビルドプロセスが起動しない" test -s "$PIDFILE"
wait_for "ビルドプロセスがゲートに入らない" gate_entered "$GATE"   # HUP は走行中に撃つ
kill -HUP "$(cat "$PIDFILE")" 2>/dev/null || fail "ビルドプロセスへ HUP を撃てない (既に死んでいる?)"
kill -TERM "$(cat "$ROOT/src/tool/.autobuild.lock/pid")" || fail "builder のシェルへ TERM を撃てない (既に死んでいる?)"
gate_release "$GATE"
wait_for "HUP でビルドが死んだ (popup を閉じるたびに再ビルドが失敗する)" \
  binary_is "$ROOT" survived
ok "走行中のビルドは、go への HUP と builder のシェルへの TERM を無視して完走する"
[[ -f "$ROOT/src/tool/.autobuild.failed" ]] && fail "HUP 死の失敗記録が残っている (TTL まで旧版に固定される)"
ok "HUP で失敗記録を残さない"

printf '\n## --pkg: 1 module に複数 main (指紋は module root、成果物は cmd/<name>/)\n'
# src/doctor の形: <root>/src/tool を module root、cmd/a と cmd/b を別 main にする。
# 見たいこと: (1) 成果物と .autobuild.* が cmd/a/ に置かれる (2) cmd/ の外 (sub/) の編集でも再ビルドされる
# (3) 別 main (cmd/b) をビルドしても a の記録が上書きされず a が stale にならない。
ROOT="$(new_project pkg)"
mkdir -p "$ROOT/src/tool/cmd/a" "$ROOT/src/tool/cmd/b"
printf 'package main\n' > "$ROOT/src/tool/cmd/a/main.go"
printf 'package main\n' > "$ROOT/src/tool/cmd/b/main.go"
cat > "$ROOT/bin/a" <<'EOS'
#!/usr/bin/env zsh
set -u
source "${0:A:h}/lib/go_autobuild.zsh"
go_autobuild_exec --pkg cmd/a "${0:A:h}/../src/tool" a -- "$@"
EOS
cat > "$ROOT/bin/b" <<'EOS'
#!/usr/bin/env zsh
set -u
source "${0:A:h}/lib/go_autobuild.zsh"
go_autobuild_exec --pkg cmd/b "${0:A:h}/../src/tool" b -- "$@"
EOS
chmod +x "$ROOT/bin/a" "$ROOT/bin/b"
# 指紋は mtime 秒精度。あとで書き換える sub.go は記録される前に過去へ置き、同秒の書き換えでも差が出るようにする
mtime_at 60 "$ROOT/src/tool/sub/sub.go"
run_pkg() {  # $1=root $2=bin name
  local root="$1" name="$2"; shift 2
  PATH="$TMP_DIR/bin:$PATH" FAKE_GO_CALLS="$root/calls" FAKE_GO_MARK="${FAKE_GO_MARK:-v1}" "$root/bin/$name" "$@" 2>>"$root/stderr"
}
out="$(FAKE_GO_MARK=a1 run_pkg "$ROOT" a)"
[[ "$out" == "a1" ]] || fail "--pkg の初回ビルドが走らない (got: $out)"
[[ -x "$ROOT/src/tool/cmd/a/a" && -f "$ROOT/src/tool/cmd/a/.autobuild.built" ]] || fail "--pkg の成果物 / 記録が cmd/a/ に置かれていない"
[[ ! -e "$ROOT/src/tool/a" && ! -e "$ROOT/src/tool/.autobuild.built" ]] || fail "--pkg なのに module root に成果物 / 記録を置いた"
grep -q "cmd/a/main.go" "$ROOT/src/tool/cmd/a/.autobuild.built" && grep -q "sub/sub.go" "$ROOT/src/tool/cmd/a/.autobuild.built" \
  || fail "--pkg の指紋が module root 全体を見ていない: $(cat "$ROOT/src/tool/cmd/a/.autobuild.built")"
ok "--pkg: 成果物と記録は cmd/a/、指紋は module root 全体"
# 偽 go が -C で移動した先 (module root) と build 対象 (./cmd/a) を確かめる
grep -q "build" "$ROOT/calls" || fail "ビルドが記録されていない"
n1="$(calls "$ROOT")"
out="$(FAKE_GO_MARK=a2 run_pkg "$ROOT" a)"
[[ "$out" == "a1" && "$(calls "$ROOT")" == "$n1" ]] || fail "--pkg: 入力が変わっていないのに再ビルドした"
ok "--pkg: 入力が同じなら再ビルドしない"
printf 'package sub\n// changed\n' > "$ROOT/src/tool/sub/sub.go"
out="$(FAKE_GO_MARK=a3 run_pkg "$ROOT" a)"
[[ "$out" == "a3" ]] || fail "--pkg: cmd/ の外 (sub/) の変更で再ビルドされない (got: $out)"
ok "--pkg: module root 配下の別パッケージの変更で再ビルドする"
out="$(FAKE_GO_MARK=b1 run_pkg "$ROOT" b)"
[[ "$out" == "b1" && -x "$ROOT/src/tool/cmd/b/b" ]] || fail "--pkg: 別 main (cmd/b) をビルドできない (got: $out)"
n2="$(calls "$ROOT")"
out="$(FAKE_GO_MARK=a4 run_pkg "$ROOT" a)"
[[ "$out" == "a3" && "$(calls "$ROOT")" == "$n2" ]] || fail "--pkg: 別 main のビルドで a の記録が壊れ、a が再ビルドされた (got: $out)"
ok "--pkg: 別 main のビルドが他の main の記録を上書きしない"

printf '\n## go.mod の replace 先 (相対パス) の変更で再ビルドする\n'
# glogx → ../doctor の形。取り込み先だけを直しても src_dir の下は変わらないので、指紋に replace 先を
# 含めないと旧バイナリを黙って exec する。
ROOT="$(new_project replace)"
mkdir -p "$ROOT/src/shared/pkg"
printf 'module shared\n\ngo 1.99\n' > "$ROOT/src/shared/go.mod"
printf 'package pkg\n' > "$ROOT/src/shared/pkg/p.go"
mtime_at 60 "$ROOT/src/shared/pkg/p.go"   # 指紋は mtime 秒精度。書き換え前に過去へ置く (--pkg 節と同じ)
printf 'module tool\n\ngo 1.99\n\nrequire shared v0.0.0\n\nreplace shared => ../shared\n' > "$ROOT/src/tool/go.mod"
out="$(FAKE_GO_MARK=r1 run_tool "$ROOT")"
[[ "$out" == "r1" ]] || fail "replace 付き module の初回ビルドが走らない (got: $out)"
grep -q "src/shared/pkg/p.go" "$ROOT/src/tool/.autobuild.built" || fail "指紋に replace 先が入っていない: $(cat "$ROOT/src/tool/.autobuild.built")"
n="$(calls "$ROOT")"
out="$(FAKE_GO_MARK=r2 run_tool "$ROOT")"
[[ "$out" == "r1" && "$(calls "$ROOT")" == "$n" ]] || fail "replace 先が不変なのに再ビルドした"
printf 'package pkg\n// changed\n' > "$ROOT/src/shared/pkg/p.go"
out="$(FAKE_GO_MARK=r3 run_tool "$ROOT")"
[[ "$out" == "r3" ]] || fail "replace 先の変更で再ビルドされない (got: $out)"
ok "replace 先 (../shared) の変更で再ビルドする"
# ブロック形式の replace も読む
printf 'module tool\n\ngo 1.99\n\nrequire shared v0.0.0\n\nreplace (\n\tshared => ../shared\n)\n' > "$ROOT/src/tool/go.mod"
mtime_at 60 "$ROOT/src/shared/pkg/p.go"   # r4 の記録に過去の mtime を載せ、直後の書き換えを差にする
FAKE_GO_MARK=r4 run_tool "$ROOT" >/dev/null
printf 'package pkg\n// changed again\n' > "$ROOT/src/shared/pkg/p.go"
out="$(FAKE_GO_MARK=r5 run_tool "$ROOT")"
[[ "$out" == "r5" ]] || fail "ブロック形式の replace 先の変更で再ビルドされない (got: $out)"
ok "ブロック形式 (replace ( ... )) の replace 先も見る"
# *_test.go は replace 先でも除外
printf 'package pkg\n' > "$ROOT/src/shared/pkg/p_test.go"
n="$(calls "$ROOT")"
out="$(FAKE_GO_MARK=r6 run_tool "$ROOT")"
[[ "$out" == "r5" && "$(calls "$ROOT")" == "$n" ]] || fail "replace 先の *_test.go で再ビルドした"
ok "replace 先の *_test.go では再ビルドしない"

printf '\n## --pkg 相当を外部呼び出し (go_autobuild_spawn_if_stale <cmd_dir>) でも再現する\n'
# glogx が走行中に呼ぶ形 (新プロセスなので module 変数が無い)。cmd/<name> を渡されたら上へ go.mod を
# 探して module root を見つけ、指紋が cmd 局所にならず、build も module root で走ること。
ROOT="$(new_project spawnpkg)"
mkdir -p "$ROOT/src/tool/cmd/a"
printf 'package main\n' > "$ROOT/src/tool/cmd/a/main.go"
cat > "$ROOT/bin/a" <<'EOS'
#!/usr/bin/env zsh
set -u
source "${0:A:h}/lib/go_autobuild.zsh"
go_autobuild_exec --pkg cmd/a "${0:A:h}/../src/tool" a -- "$@"
EOS
chmod +x "$ROOT/bin/a"
mtime_at 60 "$ROOT/src/tool/sub/sub.go"   # 指紋は mtime 秒精度。書き換え前に過去へ置く (--pkg 節と同じ)
PATH="$TMP_DIR/bin:$PATH" FAKE_GO_CALLS="$ROOT/calls" FAKE_GO_MARK=s1 "$ROOT/bin/a" >/dev/null 2>>"$ROOT/stderr"
# 入力が同じなら外部呼び出しも stale と見ない (cmd 局所の指紋で常に不一致になる形の検出)
if PATH="$TMP_DIR/bin:$PATH" FAKE_GO_CALLS="$ROOT/calls" zsh -c "source '$LIB'; go_autobuild_spawn_if_stale '$ROOT/src/tool/cmd/a' a" 2>>"$ROOT/stderr"; then
  fail "外部呼び出しが cmd 局所の指紋で stale と誤判定した"
fi
ok "外部呼び出しでも module root の指紋で判定する (同じ入力を stale と言わない)"
printf 'package sub\n// changed\n' > "$ROOT/src/tool/sub/sub.go"
PATH="$TMP_DIR/bin:$PATH" FAKE_GO_CALLS="$ROOT/calls" FAKE_GO_MARK=s2 zsh -c "source '$LIB'; go_autobuild_spawn_if_stale '$ROOT/src/tool/cmd/a' a" 2>>"$ROOT/stderr" \
  || fail "module root 配下 (sub/) の変更を外部呼び出しが拾わない"
# 🚨 lock の不在だけを完了の合図にしない: ビルドが始まらなかったとき・失敗したときにも真になる。
# 成果物の中身 (mark) が変わるのを待つ
wait_for "外部呼び出しの build が module root で走らなかった (mark が s2 にならない)" mark_at_is "$ROOT/src/tool/cmd/a/a" s2
wait_for "外部呼び出しの spawn が完走しない" builder_done_at "$ROOT/src/tool/cmd/a"
[[ ! -e "$ROOT/src/tool/cmd/a/.autobuild.failed" ]] || fail "外部呼び出しの build が失敗した (go.mod が見つからない形): $(cat "$ROOT/src/tool/cmd/a/.autobuild.log" 2>/dev/null)"
ok "外部呼び出しの spawn も module root で build する"

printf '\n## --pkg の値が無いと loud に止まる (無限ループしない)\n'
cat > "$ROOT/bin/broken" <<'EOS'
#!/usr/bin/env zsh
set -u
source "${0:A:h}/lib/go_autobuild.zsh"
go_autobuild_exec --pkg
EOS
chmod +x "$ROOT/bin/broken"
set +e
out="$(PATH="$TMP_DIR/bin:$PATH" "$RUNTIMEOUT" 5 "$ROOT/bin/broken" 2>&1)"; rc=$?
set -e
[[ "$rc" == 2 ]] || fail "--pkg の値欠落で exit 2 にならない (rc=$rc out=${out:0:200})"
ok "--pkg の値欠落は exit 2 で止まる"

printf '\n## go が PATH に無いなら、入れ方を案内して止まる (go build の 127 に任せない)\n'
# PATH を「zsh と awk だけ」の dir にして go 不在を作る (偽 go も見えない)。
# zsh は wrapper の #!/usr/bin/env が、awk は go.mod の要求版の読み出しが要る。
ROOT="$(new_project nogo)"
mkdir -p "$TMP_DIR/nogo-bin"
ln -sf "$(command -v zsh)" "$TMP_DIR/nogo-bin/zsh"
ln -sf "$(command -v awk)" "$TMP_DIR/nogo-bin/awk"
set +e
out="$(PATH="$TMP_DIR/nogo-bin" "$RUNTIMEOUT" 5 "$ROOT/bin/tool" </dev/null 2>&1)"; rc=$?
set -e
[[ "$rc" == 1 ]] || fail "go 不在で exit 1 にならない (rc=$rc out=${out:0:300})"
[[ "$out" == *"brew install go"* ]] || fail "go 不在の案内に brew install go が無い: ${out:0:300}"
[[ "$out" == *"goenv install 1.99"* ]] || fail "go 不在の案内に go.mod の要求版つき goenv が無い: ${out:0:300}"
[[ "$out" != *"command not found"* ]] || fail "go build の command not found が漏れている: ${out:0:300}"
[[ ! -e "$ROOT/src/tool/tool" ]] || fail "go 不在なのにバイナリができている"
ok "go 不在は brew / goenv の案内を出して exit 1 (stdin が端末でなければ待たない)"

printf '\n## 起動ごとに指紋を 2 回取らない (issue 319)\n'
# ビルド入力の走査 (glob + zstat) は 1 回 3.83ms かかり、**起動のたびに**払う。
# go_autobuild_exec が分岐の手前で無条件に指紋を取ると、--async (既定の経路) と
# 初回ビルドではその結果が一度も読まれないまま捨てられる (go_autobuild_spawn_if_stale と
# _go_autobuild_build がどちらも自分で取り直すため)。
#
# 🚨 数えるのは F (_go_autobuild_fingerprint) だけでなく I (_go_autobuild_inputs) も。
# 重いのは I の glob なので、入力の走査を指紋の外へ持ち上げる改修では F は 1 のまま I だけ
# 増える (F だけ数えると素通りする)。
# 🚨 stale でない状態で測る。stale だと builder が裏で走り、その指紋計算が trace に混ざって
# 非決定になる (この pin が数えたいのは exec 経路だけ)。
traced_wrapper() {  # $1=root — bin/tool を「指紋 / 入力の呼び出し回数を記録する版」に差し替える
  local root="$1"
  cat > "$root/bin/tool" <<EOS
#!/usr/bin/env zsh
set -u
source "\${0:A:h}/lib/go_autobuild.zsh"
# 実体を退避してから数える版で覆う (REPLY / reply はグローバルなので呼び出し側へそのまま伝わる)
functions -c _go_autobuild_fingerprint __fp_real
functions -c _go_autobuild_inputs __in_real
_go_autobuild_fingerprint() { print -n F >> "$root/fp-trace"; __fp_real "\$@" }
_go_autobuild_inputs() { print -n I >> "$root/fp-trace"; __in_real "\$@" }
go_autobuild_exec \${AUTOBUILD_ARGS:-} "\${0:A:h}/../src/tool" tool -- "\$@"
EOS
  chmod +x "$root/bin/tool"
  : > "$root/fp-trace"
}
fp_trace() { cat "$1/fp-trace" 2>/dev/null; }

ROOT="$(new_project fpcount)"
FAKE_GO_MARK="$PROBE_OLD" run_tool "$ROOT" >/dev/null   # 初回の同期ビルドで、--async-check の判定を待つ probe を作る
traced_wrapper "$ROOT"
freeze "$ROOT"                   # stale でない = 何も spawn しない
# 🚨 前提の pin: バイナリが実行可能でないと exec は「初回ビルド」の分岐へ落ち、下の 2 ケースは
# async / 同期のどちらも通らないまま緑になる (実際に一度そうなった。freeze の touch は
# 不在のファイルを非実行で作るので、初回ビルドを省くと気づけない)。
[[ -x "$ROOT/src/tool/tool" ]] || fail "前提が崩れている: 計数用プロジェクトのバイナリが実行可能でない"
: > "$ROOT/fp-trace"
AUTOBUILD_ARGS=--async run_tool "$ROOT" >/dev/null
[[ "$(fp_trace "$ROOT")" == "FI" ]] || \
  fail "--async の起動で指紋を 1 回より多く取っている (期待 FI / 実測 $(fp_trace "$ROOT"))"
ok "--async の起動でビルド入力を走査するのは 1 回だけ"

: > "$ROOT/fp-trace"
AUTOBUILD_ARGS=--async-check run_tool "$ROOT" >/dev/null
[[ "$(fp_trace "$ROOT")" == "FI" ]] || \
  fail "--async-check の起動で指紋を 1 回より多く取っている (期待 FI / 実測 $(fp_trace "$ROOT"))"
ok "--async-check の起動でも、ビルド入力を走査するのは判定の子の 1 回だけ"

: > "$ROOT/fp-trace"
AUTOBUILD_ARGS=--async GO_AUTOBUILD_SYNC=1 run_tool "$ROOT" >/dev/null
[[ "$(fp_trace "$ROOT")" == "FI" ]] || \
  fail "同期経路の起動で指紋を 1 回より多く取っている (期待 FI / 実測 $(fp_trace "$ROOT"))"
ok "同期経路の起動でもビルド入力を走査するのは 1 回だけ"

# 初回 (バイナリ不在) は同期ビルドへ入る。_go_autobuild_build が開始時点で取り直すので、
# 手前で取ってはいけないのは async と同じ。
ROOT="$(new_project fpcountfirst)"
traced_wrapper "$ROOT"
[[ ! -e "$ROOT/src/tool/tool" ]] || fail "前提が崩れている: 初回ビルドのはずがバイナリが既にある"
AUTOBUILD_ARGS=--async run_tool "$ROOT" >/dev/null
[[ "$(fp_trace "$ROOT")" == "FI" ]] || \
  fail "初回ビルドの起動で指紋を 1 回より多く取っている (期待 FI / 実測 $(fp_trace "$ROOT"))"
ok "初回ビルド (バイナリ不在) でもビルド入力を走査するのは 1 回だけ"

printf '\n## SDKROOT: go build に選択中の開発ディレクトリの SDK を渡す\n'
# 起源: macOS 27 / CLT 27 / Xcode 26.4 で、xcrun の既定 SDK (CLT 27) を Xcode 26.4 の ld が読めず
# cgo のリンクが全滅した (2026-09-27)。`--sdk macosx` の SDK は ld と同じ出どころなので、それを渡す。
SDK_DIR="$TMP_DIR/sdk/MacOSX99.0.sdk"
mkdir -p "$SDK_DIR"
sdk_case() {  # $1=プロジェクト名, 残り=NAME=VALUE → $REPLY に go build が受け取った SDKROOT (最後の 1 回)
  local root
  root="$(new_project "$1")"; shift
  (
    unset SDKROOT FAKE_SDK_DIR FAKE_NO_DEVTOOLS
    # 引数は NAME=VALUE の組なので、展開した中身を export するのが意図 (SC2163 は変数名を渡す誤用を想定している)
    # shellcheck disable=SC2163
    [[ $# -gt 0 ]] && export "$@"
    FAKE_GO_SDKLOG="$root/sdklog" FAKE_XCRUN_CALLS="$root/xcrun-calls" FAKE_BIN_SDKLOG="$root/bin-sdklog" \
      run_tool "$root" >/dev/null
  )
  SDK_ROOT_DIR="$root"
  [[ -s "$root/sdklog" ]] || fail "$root: go build が呼ばれていない (sdklog が空)"
  REPLY="$(tail -1 "$root/sdklog")"
}

sdk_case sdk-default "FAKE_SDK_DIR=$SDK_DIR"
[[ "$REPLY" == "$SDK_DIR" ]] || fail "SDKROOT 未設定のとき、選択中の開発ディレクトリの SDK が渡されない (got: $REPLY)"
grep -q -- 'sdk=MacOSX99.0.sdk)' "$SDK_ROOT_DIR/stderr" || fail "building の行にどの SDK を渡したかが出ない: $(cat "$SDK_ROOT_DIR/stderr")"
ok "SDKROOT 未設定なら xcrun --sdk macosx の SDK を go build に渡し、building の行に出す"
# 同期ビルドの後、ラッパーは同じシェルからツールを exec する。SDKROOT がそこへ漏れると、ツールと
# その子 (xcodebuild を含む) に macOS SDK が渡り、iOS のビルドを壊す (_go_autobuild_toolchain_sdk の doc)。
[[ -s "$SDK_ROOT_DIR/bin-sdklog" ]] || fail "前提が崩れている: ビルド後のツールが起動されていない"
[[ "$(tail -1 "$SDK_ROOT_DIR/bin-sdklog")" == "<unset>" ]] || \
  fail "go build に渡した SDKROOT が exec したツールへ漏れた (got: $(tail -1 "$SDK_ROOT_DIR/bin-sdklog"))"
ok "go build に渡した SDKROOT を、その後 exec するツールへ漏らさない"

sdk_case sdk-caller "FAKE_SDK_DIR=$SDK_DIR" "SDKROOT=/caller/MacOSX1.sdk"
[[ "$REPLY" == "/caller/MacOSX1.sdk" ]] || fail "呼び出し側の SDKROOT が上書きされた (got: $REPLY)"
[[ ! -s "$SDK_ROOT_DIR/xcrun-calls" ]] || fail "呼び出し側が SDKROOT を渡しているのに xcrun を呼んだ"
ok "呼び出し側の SDKROOT はそのまま使う (xcrun も呼ばない)"

sdk_case sdk-xcrun-fails
[[ "$REPLY" == "<unset>" ]] || fail "xcrun が失敗したのに SDKROOT が設定された (got: $REPLY)"
ok "xcrun が SDK を返さなければ SDKROOT に触らない"

sdk_case sdk-missing-dir "FAKE_SDK_DIR=$TMP_DIR/sdk/absent.sdk"
[[ "$REPLY" == "<unset>" ]] || fail "存在しない SDK のパスを SDKROOT に渡した (got: $REPLY)"
ok "xcrun が返したパスが存在しなければ SDKROOT に触らない"

sdk_case sdk-no-devtools "FAKE_SDK_DIR=$SDK_DIR" FAKE_NO_DEVTOOLS=1
[[ "$REPLY" == "<unset>" ]] || fail "開発ツールが無いのに SDKROOT が設定された (got: $REPLY)"
[[ ! -s "$SDK_ROOT_DIR/xcrun-calls" ]] || fail "開発ツールが無いのに xcrun を呼んだ (インストールのダイアログを起こす)"
ok "開発ツールが無ければ xcrun を呼ばない"

# 本番の glogx は --async の裏のビルド (_go_autobuild_spawn) で建つので、その経路でも渡ることを見る
sdk_case sdk-async "FAKE_SDK_DIR=$SDK_DIR"
freeze "$SDK_ROOT_DIR"
bump "$SDK_ROOT_DIR/src/tool/main.go"
(
  unset SDKROOT FAKE_NO_DEVTOOLS
  export FAKE_SDK_DIR="$SDK_DIR"
  AUTOBUILD_ARGS=--async FAKE_GO_MARK=v2 FAKE_GO_SDKLOG="$SDK_ROOT_DIR/sdklog" run_tool "$SDK_ROOT_DIR" >/dev/null
)
sdk_async_done() { [[ "$(wc -l < "$SDK_ROOT_DIR/sdklog" | tr -d ' ')" == 2 ]] && builder_done "$SDK_ROOT_DIR"; }
wait_for "--async の裏のビルドが終わらない" sdk_async_done
[[ "$(tail -1 "$SDK_ROOT_DIR/sdklog")" == "$SDK_DIR" ]] || fail "--async の裏のビルドに SDK が渡されない (got: $(tail -1 "$SDK_ROOT_DIR/sdklog"))"
ok "--async の裏のビルドにも SDK を渡す"

# popup を開いてすぐ閉じると、go のバージョンや SDK を聞いている最中に HUP が来る。死ぬと「go が無い」「SDK が無い」と読んで失敗記録が残り、
# TTL まで再ビルドが止まる。ビルドの後に git が死ぬと、どこから作ったかの記録が欠ける
ROOT="$(new_project hupasking)"
mkdir -p "$TMP_DIR/hupgit"
real_git="$(command -v git)"
[[ "$real_git" == /* ]] || fail "git の実体を絶対パスで引けない (got: $real_git)"
cat > "$TMP_DIR/hupgit/git" <<EOS
#!/bin/sh
for _s in \${FAKE_ASK_SELF_KILL:-}; do kill -"\$_s" \$\$; done
exec "$real_git" "\$@"
EOS
chmod +x "$TMP_DIR/hupgit/git"
FAKE_GO_MARK=old run_tool "$ROOT" >/dev/null
( cd "$ROOT" && git init -q && git add src/tool/main.go src/tool/go.mod src/tool/go.sum src/tool/sub \
  && git -c user.email=t@t -c user.name=t commit -qm init ) >/dev/null 2>&1
want="$(cd "$ROOT" && git rev-parse HEAD:src/tool) +dirty"
printf '// touched\n' >> "$ROOT/src/tool/main.go"
(
  unset SDKROOT FAKE_NO_DEVTOOLS
  export FAKE_SDK_DIR="$SDK_DIR" FAKE_GO_SDKLOG="$ROOT/sdklog"
  PATH="$TMP_DIR/hupgit:$PATH" AUTOBUILD_ARGS=--async FAKE_ASK_SELF_KILL="HUP INT" FAKE_GO_MARK=asked run_tool "$ROOT" >/dev/null
)
asked_settled() { [[ -f "$ROOT/src/tool/.autobuild.failed" ]] || binary_is "$ROOT" asked; }
wait_for "HUP を受けた裏のビルドが終わらない" asked_settled
binary_is "$ROOT" asked || fail "go のバージョンを聞いている最中のシグナルでビルドが止まった: $(tail -3 "$ROOT/src/tool/.autobuild.log")"
[[ "$(tail -1 "$ROOT/sdklog")" == "$SDK_DIR" ]] || fail "SDK を聞いている最中のシグナルで、SDK を渡さずにビルドした (got: $(tail -1 "$ROOT/sdklog"))"
wait_for "builder が lock を解放しない" builder_done "$ROOT"
[[ "$(cat "$ROOT/src/tool/.autobuild.rev" 2>/dev/null)" == "$want" ]] \
  || fail "git に聞いている最中のシグナルで、ビルド元の記録が欠けた (got: $(cat "$ROOT/src/tool/.autobuild.rev" 2>/dev/null) / want: $want)"
ok "裏のビルドは、go・SDK・git に聞いている最中の HUP と INT も無視する"

# 手前で待つビルドは、止めたら起こしたコマンドも止まる (裏と同じ無視を立てると、Ctrl-C の後に go だけが残る)
ROOT="$(new_project intasking)"
if FAKE_ASK_SELF_KILL=INT FAKE_GO_MARK=v1 run_tool "$ROOT" >/dev/null; then
  fail "手前で待つビルドで起こした go が INT を無視した (Ctrl-C で止めても残る)"
fi
ok "手前で待つビルドで起こした go は INT で止まる"

printf '\n## //go:embed のファイル (go list が出す pattern を記録して指紋に足す)\n'
ROOT="$(new_project embed)"
T="$ROOT/src/tool"
mkdir -p "$T/assets" "$T/data/.hid"
printf 'a\n' > "$T/assets/a.md"; printf 'x\n' > "$T/data/.hid/x"; printf 'n\n' > "$T/plain.md"
# 本物の go list の形 (`{{.Dir}}<TAB>pattern...`)。module の外 (標準ライブラリ・module cache) の行は記録で捨てる
printf '%s\t%s\t%s\n%s\t%s\n' "$T" 'assets/*.md' 'all:data' /usr/local/go/src/fakepkg 'x.txt' > "$ROOT/embeds"
embed_run() { FAKE_GO_EMBEDS="$ROOT/embeds" FAKE_GO_MARK="$1" run_tool "$ROOT"; }
out="$(embed_run v1)"
[[ "$out" == "v1" ]] || fail "embed: 初回ビルドされない (got: $out)"
grep -q 'assets/\*\.md' "$T/.autobuild.embeds" || fail "embed: pattern を記録しない ($(cat "$T/.autobuild.embeds" 2>/dev/null))"
grep -q fakepkg "$T/.autobuild.embeds" && fail "embed: module の外の package を記録した"
ok "ビルドの前に go list の pattern を記録する (module の外は捨てる)"
# 最初のビルドの指紋は記録が無いときに取ったものなので、記録を書いた次の起動で 1 回だけ作り直す (指紋は go list の前に取る)
before="$(calls "$ROOT")"
embed_run v2 >/dev/null
[[ "$(calls "$ROOT")" == "$((before + 1))" ]] || fail "embed: 記録を書いた次の起動で 1 回作り直さない (got: $(( $(calls "$ROOT") - before )) 回)"
before="$(calls "$ROOT")"
embed_run v3 >/dev/null
[[ "$(calls "$ROOT")" == "$before" ]] || fail "embed: 何も変えていないのに再ビルドし続ける (記録の書き方と指紋がずれている)"
ok "記録を書いた次の起動で 1 回だけ作り直し、その後は作り直さない"

embed_case() {  # $1=説明 $2=期待 (rebuild / keep)、残り=変更のコマンド
  local what="$1" want="$2"; shift 2
  freeze "$ROOT"
  before="$(calls "$ROOT")"
  "$@"
  embed_run "e$RANDOM" >/dev/null
  if [[ "$want" == rebuild ]]; then
    [[ "$(calls "$ROOT")" -gt "$before" ]] || fail "embed: $what で再ビルドしない"
  else
    [[ "$(calls "$ROOT")" == "$before" ]] || fail "embed: $what で再ビルドした"
  fi
  ok "embed: $what → $want"
}
embed_case "embed したファイルだけを直す" rebuild bump "$T/assets/a.md"
embed_case "embed していないファイルを直す" keep bump "$T/plain.md"
embed_case "embed した glob にファイルを足す (.go は触らない)" rebuild eval 'printf "b\n" > "$T/assets/b.md"'
embed_case "all: のディレクトリの下の dot ファイルを直す" rebuild bump "$T/data/.hid/x"
embed_case "embed したファイルを消す" rebuild rm "$T/assets/a.md"
# Go の embed は ( ) を字そのものとして通す。zsh のグループとして読むと別のファイルを拾って本物を見逃す
printf 'p\n' > "$T/assets/p(1).md"; printf 'q\n' > "$T/assets/p1.md"
printf '%s\t%s\t%s\n' "$T" 'assets/p(1).md' 'all:data' > "$ROOT/embeds"
bump "$T/main.go"; embed_run p0 >/dev/null
embed_case "名前に ( ) を含む embed したファイルを直す" rebuild bump "$T/assets/p(1).md"
embed_case "( ) の pattern がグループとして当たる別のファイルを直す" keep bump "$T/assets/p1.md"
printf '%s\t%s\t%s\n' "$T" 'assets/*.md' 'all:data' > "$ROOT/embeds"
bump "$T/main.go"; embed_run r0 >/dev/null   # 戻した pattern を記録させる (記録はビルドのときだけ書く)
# エディタのロック (.#x.md) のような壊れた symlink が glob に直接当たっても、指紋を取れなくしない (取れないと mtime の順序比較へ縮退する)
ln -s /nonexistent "$T/assets/.#lock.md"
fp_now() { zsh -c 'source "$1"; _go_autobuild_fingerprint "$2"; print -r -- "$REPLY"' zsh "$ROOT/bin/lib/go_autobuild.zsh" "$T"; }
[[ -n "$(fp_now)" ]] || fail "embed: 壊れた symlink で指紋が取れなくなった"
ok "embed: 壊れた symlink を拾わない (指紋が取れる)"
rm -f "$T/assets/.#lock.md"

# pattern の展開が Go の path.Match と同じ集合を返す (期待値は go1.26.0 の go list -f '{{.EmbedFiles}}' で取った。! で始まる名前は go が package のファイルとして拒むので置かない)
PM="$TMP_DIR/patmatch"; mkdir -p "$PM"
for f in a.txt ab.txt abc.txt b.txt c.txt 'x y.txt' ab; do : > "$PM/$f"; done
embed_expand() {  # $1=pattern $2=呼び出し側で先に打つコマンド (setopt・export。省略可) $3=fixture の dir (省略時 $PM) → 当たったファイル名を空白で並べる
  local dir="${3:-$PM}"
  printf '%s\t%s\n' "$dir" "$1" > "$dir/.autobuild.embeds"
  # 並べるのは外で LC_ALL=C の sort (zsh の (o) は locale で順が変わる: en_US.UTF-8 の CI では あ.txt が a.txt より先に来た)
  zsh -c 'eval "$3"; source "$1"; _go_autobuild_embed_files "$2"; print -rl -- "${reply[@]:t}"' zsh "$LIB" "$dir" "${2-}" | LC_ALL=C sort | paste -sd ' ' -
}
for c in '[^a]*.txt|b.txt c.txt x y.txt' '[!a]*.txt|a.txt ab.txt abc.txt' 'a\b|ab' '*\.txt|a.txt ab.txt abc.txt b.txt c.txt x y.txt' \
  'a\b*|ab ab.txt abc.txt' '\a*.txt|a.txt ab.txt abc.txt' 'a\b.tx?|ab.txt' '[a-b]*.txt|a.txt ab.txt abc.txt b.txt' \
  '[^a-b]*.txt|c.txt x y.txt' '[a!]b*|ab ab.txt abc.txt'; do
  got="$(embed_expand "${c%%|*}")"
  [[ "$got" == "${c#*|}" ]] || fail "embed: pattern ${c%%|*} の展開が Go と違う (got: $got)"
done
ok "embed: 否定のクラス ([^...] は否定 / [!...] の ! は字)・\ のエスケープ・範囲を Go と同じに展開する (10 件)"
# クラスの中のエスケープ・字としての [・マルチバイト (期待値は同じく go1.26.0 の go list で取った)
PM2="$TMP_DIR/patmatch2"; mkdir -p "$PM2"
mkdir -p "$PM2/s"
for f in x-y xay xby 'x[y' 'あ.txt' a.txt s/Zx 's/]x' 's/^x' s/ax; do : > "$PM2/$f"; done
for c in 'x[a\-z]y|x-y xay' 'x\[y|x[y' '?.txt|a.txt あ.txt' '[^a].txt|あ.txt' 's/[Z-^]x|Zx ]x ^x'; do
  got="$(embed_expand "${c%%|*}" '' "$PM2")"
  [[ "$got" == "${c#*|}" ]] || fail "embed: pattern ${c%%|*} の展開が Go と違う (got: $got)"
done
ok "embed: クラスの中の \- / 字としての \[ / マルチバイトの ? と否定のクラス / ^ を上端にした範囲を Go と同じに展開する"
# 呼び出し側の option と locale に左右されない
for c in 'setopt extendedglob|[^a]*.txt|b.txt c.txt x y.txt|' 'setopt shwordsplit|[^a]*.txt|b.txt c.txt x y.txt|' 'setopt shwordsplit|x *.txt|x y.txt|' \
  'export LC_ALL=C|?.txt|a.txt あ.txt|PM2'; do
  pre="${c%%|*}"; rest="${c#*|}"; pat="${rest%%|*}"; rest="${rest#*|}"; want="${rest%%|*}"; which="${rest#*|}"
  if [[ "$which" == PM2 ]]; then got="$(embed_expand "$pat" "$pre" "$PM2")"; else got="$(embed_expand "$pat" "$pre")"; fi
  [[ "$got" == "$want" ]] || fail "embed: 呼び出し側の $pre で $pat の展開が変わる (got: $got)"
done
ok "embed: 呼び出し側の extendedglob・shwordsplit・LC_ALL=C でも展開は変わらない"
printf '%s\t%s\n' "$PM2" 'none(1).md' > "$PM2/.autobuild.embeds"
got="$(zsh -c 'source "$1"; _go_autobuild_embed_files "$2"; print -rn -- "$#reply ${#_go_autobuild_embed_unresolved}"' zsh "$LIB" "$PM2")"
[[ "$got" == "0 1" ]] || fail "embed: 無いパスの pattern を 0 件として知らせない (got: 件数 未解決 = $got)"
ok "embed: グロブの文字の無い pattern が無いパスなら、0 件として知らせる"

# 走行中の道具から呼ぶ経路 (glogx) も同じ判定を通る
freeze "$ROOT"
bump "$T/assets/b.md"
FAKE_GO_EMBEDS="$ROOT/embeds" FAKE_GO_MARK=spawned spawn_if_stale "$ROOT" || fail "embed: md だけの変更で go_autobuild_spawn_if_stale が起動しない"
wait_for "embed: 起動したビルドの成果物が設置されない" binary_is "$ROOT" spawned
wait_for "embed: builder が lock を解放しない" builder_done "$ROOT"
ok "embed したファイルだけの変更で go_autobuild_spawn_if_stale も再ビルドする"

# 展開して 0 件 = こちらの展開の誤り。黙らずに起動のたびに知らせる。作り直し続けにはしない (backoff が効かなくなる)
printf '%s\t%s\n' "$T" 'nomatch/*.md' > "$ROOT/embeds"
bump "$T/main.go"
embed_run u1 >/dev/null
embed_run u1b >/dev/null   # 記録の中身が変わった次の起動は 1 回作り直す (設計どおり)
: > "$ROOT/stderr"
before="$(calls "$ROOT")"
embed_run u2 >/dev/null
grep -q 'pattern を展開できない' "$ROOT/stderr" || fail "embed: 展開できない pattern を起動のたびに知らせない"
[[ "$(calls "$ROOT")" == "$before" ]] || fail "embed: 展開できない pattern で作り直し続ける"
ok "展開して 0 件の pattern は起動のたびに stderr で知らせ、作り直し続けない"

# replace 先の module の embed も記録して入力に数える (glogx → ../doctor の形。module の外として捨てない)
ROOT="$(new_project embedreplace)"
mkdir -p "$ROOT/src/dep"
printf 'module dep\n\ngo 1.99\n' > "$ROOT/src/dep/go.mod"
printf 'package dep\n' > "$ROOT/src/dep/dep.go"
printf 'd\n' > "$ROOT/src/dep/asset.md"
printf 'module tool\n\ngo 1.99\n\nreplace dep => ../dep\n' > "$ROOT/src/tool/go.mod"
printf '%s\t%s\n' "$ROOT/src/dep" 'asset.md' > "$ROOT/embeds"
FAKE_GO_EMBEDS="$ROOT/embeds" FAKE_GO_MARK=v1 run_tool "$ROOT" >/dev/null
grep -q 'src/dep.*asset\.md' "$ROOT/src/tool/.autobuild.embeds" || fail "embed: replace 先の embed を記録しない ($(cat "$ROOT/src/tool/.autobuild.embeds"))"
mtime_at 60 "$ROOT/src/dep/go.mod" "$ROOT/src/dep/dep.go" "$ROOT/src/dep/asset.md"
freeze "$ROOT"
before="$(calls "$ROOT")"
bump "$ROOT/src/dep/asset.md"
FAKE_GO_EMBEDS="$ROOT/embeds" FAKE_GO_MARK=v2 run_tool "$ROOT" >/dev/null
[[ "$(calls "$ROOT")" -gt "$before" ]] || fail "embed: replace 先の embed したファイルだけの変更で再ビルドしない"
ok "replace 先の module の embed も記録し、そのファイルだけの変更で再ビルドする"

# go list が落ちたらビルドの失敗にする (記録の無いまま通すと「記録が無い」で指紋が落ち着き、embed したファイルの変更を以後見逃す)
ROOT="$(new_project embedlistfail)"
FAKE_GO_MARK=v1 run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
if FAKE_GO_LIST_FAIL=1 FAKE_GO_MARK=v2 run_tool "$ROOT" >/dev/null; then fail "embed: go list が落ちたのにビルドを成功として扱った"; fi
binary_is "$ROOT" v1 || fail "embed: go list が落ちたのに新しいバイナリを入れた"
[[ -e "$ROOT/src/tool/.autobuild.embeds" ]] || fail "embed: go list が落ちたら前の記録を消した (失敗記録の指紋から embed のファイルが外れる)"
grep -q 'go list で //go:embed の pattern を取れない (exit 1)' "$ROOT/stderr" || fail "embed: go list の失敗を exit code つきで知らせない"
FAKE_GO_MARK=v3 run_tool "$ROOT" >/dev/null || fail "embed: go list が直った後にビルドできない"
binary_is "$ROOT" v3 || fail "embed: go list が直った後に作り直さない"
[[ -f "$ROOT/src/tool/.autobuild.embeds" ]] || fail "embed: go list が直った後に記録を書かない"
ok "go list が落ちたらビルドの失敗にし (exit code を残し、前の記録は残す)、直れば作り直して記録を書く"

# go list が落ちた後 (embed したファイルが一時的に欠けた等)、embed したファイルを直せば TTL を待たずに再挑戦する
ROOT="$(new_project embedlistretry)"
mkdir -p "$ROOT/src/tool/assets"; printf 'a\n' > "$ROOT/src/tool/assets/a.md"
printf '%s\t%s\n' "$ROOT/src/tool" 'assets/a.md' > "$ROOT/embeds"
FAKE_GO_EMBEDS="$ROOT/embeds" FAKE_GO_MARK=v1 run_tool "$ROOT" >/dev/null
FAKE_GO_EMBEDS="$ROOT/embeds" FAKE_GO_MARK=v1b run_tool "$ROOT" >/dev/null   # 記録を書いた次の起動の 1 回
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
FAKE_GO_EMBEDS="$ROOT/embeds" FAKE_GO_LIST_FAIL=1 spawn_if_stale "$ROOT" || fail "embed: stale なのにビルドを起動しない"
wait_for "embed: 失敗記録が現れない" test -f "$ROOT/src/tool/.autobuild.failed"
wait_for "embed: builder が lock を解放しない" builder_done "$ROOT"
bump "$ROOT/src/tool/assets/a.md"
FAKE_GO_EMBEDS="$ROOT/embeds" FAKE_GO_MARK=retry spawn_if_stale "$ROOT" \
  || fail "embed: go list が落ちた後に embed したファイルを直しても再挑戦しない (TTL まで古いまま)"
wait_for "embed: 再挑戦の成果物が設置されない" binary_is "$ROOT" retry
wait_for "embed: builder が lock を解放しない" builder_done "$ROOT"
ok "go list が落ちた後も、embed したファイルを直せば TTL を待たずに再挑戦する"

# 記録の中身が変わらないビルドでは記録を書き直さない (mtime も指紋の入力。並行したビルドが互いを stale にしない)
rec="$ROOT/src/tool/.autobuild.embeds"
mtime_at 60 "$rec"
rec_before="$(stat -f %m "$rec")"
bump "$ROOT/src/tool/main.go"
FAKE_GO_EMBEDS="$ROOT/embeds" FAKE_GO_MARK=same run_tool "$ROOT" >/dev/null
binary_is "$ROOT" same || fail "embed: 前提が崩れた: 作り直していない"
[[ "$(stat -f %m "$rec")" == "$rec_before" ]] || fail "embed: 中身の同じ記録を書き直した (mtime が変わる)"
ok "記録の中身が変わらなければ書き直さない"

# go list の最中に .go が変わったら、次の起動で作り直す (指紋は go list の前に取る)
ROOT="$(new_project embedrace)"
FAKE_GO_MARK=v1 run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
gate_new embedrace; GATE="$REPLY"
AUTOBUILD_ARGS=--async FAKE_GO_LIST_GATE="$GATE" FAKE_GO_MARK=racy run_tool "$ROOT" >/dev/null
wait_for "embed: builder が go list に入らない" gate_entered "$GATE"
builder_pid="$(cat "$ROOT/src/tool/.autobuild.lock/pid")"
mtime_at 5 "$ROOT/src/tool/main.go"   # go list の最中の編集
gate_release "$GATE"
wait_for "embed: 走行中の builder が終わらない" builder_gone "$builder_pid"
binary_is "$ROOT" racy || fail "embed: 前提が崩れた: 裏のビルドが入っていない (got: $(binary_mark "$ROOT"))"
before="$(calls "$ROOT")"
FAKE_GO_MARK=after run_tool "$ROOT" >/dev/null
[[ "$(calls "$ROOT")" -gt "$before" ]] || fail "embed: go list の最中に変わった .go を、次の起動で作り直さない"
ok "go list の最中に .go が変わったら、次の起動で作り直す"

# 裏のビルド (popup を閉じると HUP が飛ぶ) でも go list は死なない (trap '' HUP が届く foreground で走らせる)
ROOT="$(new_project embedhup)"
FAKE_GO_MARK=v1 run_tool "$ROOT" >/dev/null
freeze "$ROOT"
bump "$ROOT/src/tool/main.go"
FAKE_GO_LIST_SELF_HUP=1 FAKE_GO_MARK=hup spawn_if_stale "$ROOT" || fail "embed: stale なのにビルドを起動しない"
wait_for "embed: HUP を受けた裏のビルドの成果物が設置されない" binary_is "$ROOT" hup
wait_for "embed: builder が lock を解放しない" builder_done "$ROOT"
[[ -f "$ROOT/src/tool/.autobuild.embeds" ]] || fail "embed: 裏のビルドで go list が HUP で死んだ (記録が無い)"
ok "裏のビルドの go list は HUP を無視する (記録を書いてから入れる)"

# この仕組みの前の版で作ったバイナリ (記録が無く、指紋に記録の有無の行も無い) は 1 回だけ作り直す
ROOT="$(new_project embedupgrade)"
FAKE_GO_MARK=v1 run_tool "$ROOT" >/dev/null
# 前の版の指紋 = 今の指紋から記録の有無の行を除いたもの (入力のファイルの行だけ)。git の前の版は CI の浅い checkout に無いので使わない
rm -f "$ROOT/src/tool/.autobuild.embeds"
record_built "$ROOT"
old_fp="$(cat "$ROOT/src/tool/.autobuild.built")"
grep -qx 'embeds: none' <<<"$old_fp" || fail "embed: 記録が無いときの指紋に記録の有無の行が無い"
printf %s "$(grep -vx 'embeds: none' <<<"$old_fp")" > "$ROOT/src/tool/.autobuild.built"
before="$(calls "$ROOT")"
FAKE_GO_MARK=v2 run_tool "$ROOT" >/dev/null
[[ "$(calls "$ROOT")" -gt "$before" ]] || fail "embed: 前の版で作ったバイナリを作り直さない (embed の記録が無いまま残る)"
[[ -f "$ROOT/src/tool/.autobuild.embeds" ]] || fail "embed: 作り直しで記録を書かない"
before="$(calls "$ROOT")"
FAKE_GO_MARK=v3 run_tool "$ROOT" >/dev/null
[[ "$(calls "$ROOT")" == "$before" ]] || fail "embed: 作り直した後も再ビルドが続く"
ok "前の版で作ったバイナリは 1 回だけ作り直して記録を書く"

# glogx 側の判定 (src/glogx/autobuild.go の autobuildSourceFile) は embed を見ない。glogx の木に embed が入ったら、そこも直すこと
glogx_embeds=""
for d in "$ROOT_DIR/src/glogx" $(zsh -c 'source "$1"; _go_autobuild_replace_dirs "$2"; print -l -- $reply' zsh "$LIB" "$ROOT_DIR/src/glogx"); do
  glogx_embeds+="$(grep -rlnE --include='*.go' '^[[:space:]]*//go:embed' "$d" 2>/dev/null || true)"   # 無マッチの rc=1 で set -e に落とされない
done
[[ -z "$glogx_embeds" ]] || fail "glogx の木に //go:embed が入った。src/glogx/autobuild.go の autobuildSourceFile も embed を見るよう直す: $glogx_embeds"
ok "glogx の木 (と replace 先) に //go:embed が無い (glogx 側の判定が embed を見ないことの前提)"

printf '\n## 指紋のファイルの並びは locale に依らない (issue 1193)\n'
# 照合順で並びが変わる名前を置く (C では x.go が先、en_US.UTF-8 では x_y.go が先)。
# LANG と LC_COLLATE が空の zsh 5.9 では、関数の中の local LC_ALL=en_US.UTF-8 が戻った後も照合順を残す。
# embed の展開がそれを持つので、ビルドの経路 (先に stale の判定で展開を通る) と --no-build (新しいプロセス) で glob の並びが変わる。
# 端末と CI は LANG があり並びが変わらないので、locale の変数を外して回す
LOC_ROOT="$(new_project locale-order)"
printf 'package main\n' > "$LOC_ROOT/src/tool/x.go"
printf 'package main\n' > "$LOC_ROOT/src/tool/x_y.go"
for f in a b c d e f; do printf 'package main\n' > "$LOC_ROOT/src/tool/$f.go"; done
no_locale() { env -u LANG -u LC_ALL -u LC_COLLATE -u LC_CTYPE "$@"; }
glob_order() {  # $1=呼び出し側で先に打つコマンド → src/tool の x*.go の並び
  no_locale zsh -c 'eval "$2"; cd "$1" && print -n -- x*.go' zsh "$LOC_ROOT/src/tool" "$1"
}
# 前提が崩れたら (漏れを直した zsh) 黙って通さずに落とす: 下の E2E がこの退行を見なくなるので、テストの作りを見直す合図にする
[[ "$(glob_order '')" != "$(glob_order 'leak() { local LC_ALL=en_US.UTF-8; :; }; leak')" ]] \
  || fail "前提: この zsh では local LC_ALL が照合順を漏らさない ($(zsh --version))。下の 2 つの検査はこの形の退行を見ない。漏れを作る別の手を探す"
ok "前提: local LC_ALL=en_US.UTF-8 から戻った後も glob の並びが変わる (この zsh で再現する)"

loc_fp() {  # $1=呼び出し側で先に打つコマンド → 指紋
  no_locale zsh -c 'eval "$3"; source "$1"; _go_autobuild_fingerprint "$2"; print -r -- "$REPLY"' zsh "$LIB" "$LOC_ROOT/src/tool" "$1"
}
loc_fp_plain="$(loc_fp '')"
[[ "$loc_fp_plain" == *"/x.go "* && "$loc_fp_plain" == *"/x_y.go "* ]] || fail "指紋に fixture の x.go と x_y.go が入っていない: $loc_fp_plain"
# バイト順であることも見る: 並べ直しが無い指紋はディレクトリが返す順に、漏れた後の locale で並べ直した指紋は UTF-8 の順になり、
# どの呼び方でも同じなので、下の一致だけでは区別できない
dir_order="$(no_locale zsh -c 'cd "$1" && print -l -- *.go(oN)' zsh "$LOC_ROOT/src/tool")"
[[ "$dir_order" != "$(LC_ALL=C sort <<<"$dir_order")" ]] \
  || fail "前提: ディレクトリが返す順がバイト順と同じ。下の検査は並べ直しの有無を見分けない。fixture のファイルを足す"
loc_files="$(grep -F '/src/tool/' <<<"$loc_fp_plain")"
[[ "$loc_files" == "$(LC_ALL=C sort <<<"$loc_files")" ]] || fail "指紋の並びがバイト順でない: $loc_fp_plain"
[[ "$(loc_fp 'leak() { local LC_ALL=en_US.UTF-8; :; }; leak')" == "$loc_fp_plain" ]] \
  || fail "照合順を漏らす関数を先に呼ぶと指紋が変わる"
[[ "$(loc_fp 'export LC_ALL=en_US.UTF-8')" == "$loc_fp_plain" ]] \
  || fail "呼び出し側の LC_ALL=en_US.UTF-8 で指紋が変わる"
[[ "$(loc_fp 'export LC_ALL=C')" == "$loc_fp_plain" ]] \
  || fail "呼び出し側の LC_ALL=C で指紋が変わる"
ok "指紋は、照合順の漏れと呼び出し側の locale で変わらない"

# 本番の形: ビルドした直後に --no-build で起こせる (hook は --no-build で起こし、古いと何もしない)
no_locale bash -c 'PATH="$1:$PATH" FAKE_GO_CALLS="$2/calls" FAKE_GO_MARK=v1 "$2/bin/tool" >/dev/null 2>>"$2/stderr"' bash "$TMP_DIR/bin" "$LOC_ROOT" \
  || fail "locale の無い環境で最初のビルドが通らない: $(tail -3 "$LOC_ROOT/stderr")"
# 2 回目は作り直しの経路 (先に stale の判定で embed の展開を通る) を踏ませる: 記録を消して stale にする
rm -f "$LOC_ROOT/src/tool/.autobuild.built"
no_locale bash -c 'PATH="$1:$PATH" FAKE_GO_CALLS="$2/calls" FAKE_GO_MARK=v2 "$2/bin/tool" >/dev/null 2>>"$2/stderr"' bash "$TMP_DIR/bin" "$LOC_ROOT" \
  || fail "locale の無い環境で作り直しのビルドが通らない: $(tail -3 "$LOC_ROOT/stderr")"
binary_is "$LOC_ROOT" v2 || fail "作り直しのビルドが入っていない (mark: $(binary_mark "$LOC_ROOT"))"
loc_before="$(calls "$LOC_ROOT")"
loc_out="$(no_locale bash -c 'PATH="$1:$PATH" FAKE_GO_CALLS="$2/calls" AUTOBUILD_ARGS=--no-build "$2/bin/tool" 2>>"$2/stderr"' bash "$TMP_DIR/bin" "$LOC_ROOT")" \
  || fail "locale の無い環境で、作り直した直後の --no-build が起こせない: $(tail -1 "$LOC_ROOT/stderr")"
[[ "$loc_out" == v2 ]] || fail "--no-build が作り直したバイナリを起こしていない: '$loc_out'"
[[ "$(calls "$LOC_ROOT")" == "$loc_before" ]] || fail "--no-build がビルドを起こした"
ok "locale の無い環境で、作り直した直後の --no-build がそのバイナリを起こす"

printf '\n## 作業ファイル / lock を残さない\n'
# 🚨 「いずれ消える」で判定する。builder は非同期なので、バイナリが入った瞬間にはまだ lock の
# 解放 (spawn subshell の EXIT trap) が済んでいないことがある。即時判定にすると spawn を使う
# テストの直後で偽陽性になる: 手元では 0ms で解放されるが CI の遅い runner で落ちた (2026-08-01)。
# 「残さない」の意味は「builder が終われば消える」であって「バイナリと同時に消える」ではない。
leftovers() { find "$TMP_DIR" \( -name '.autobuild.new.*' -o -name '.autobuild.list.*' -o -name 'nohup.out' -o -name '.autobuild.lock' \) | head -5; }
leftovers_gone() { leftover="$(leftovers)"; [[ -z "$leftover" ]]; }
tt_wait_until leftovers_gone || :
[[ -z "$leftover" ]] || fail "10 秒経っても作業ファイル / lock が残っている: $leftover"
ok "rename 前の一時ファイル・nohup.out・lock を残さない (builder 終了後に解放される)"

printf '\nAll go_autobuild tests passed successfully!\n'
