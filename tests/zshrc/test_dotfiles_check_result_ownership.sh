#!/usr/bin/env zsh
# _zshrc の非同期 dotfiles check (_dotfiles_check_notify / _bg / _watch / _cleanup) が
# **シェルをまたいで result を取り違えない**ことのテスト。
#
# 検出したい失敗 (どれも 2026-09-09 に現行実装で実測した):
#   ① 消費側が他シェルの result を食う  … 1 件しか登録していないシェルが 2 件消費し pending=-1
#   ② 生成側が他シェルの未読を消す      … 新しいシェルの watch 登録で先行シェルの 2 本が消えた
#   ③ 食われた側は自己解除できない      … pending=1 のまま precmd hook が残る
#   ④ result の公開が非原子的           … create と write の隙間に拾うと空 = 「同期済み」と誤読
#
# 末尾の 2 節は別の失敗を見る:
#   節 8 … textlint の lock の監視の登録と、記録を書く scripts/ja_textlint_deps.sh とで state の名前か置き場がずれる
#           (lock が変わっても促さない。登録の文を _zshrc から抜き出し、本物の script と組で動かす)
#   節 9 … sha256 を取れなかったときを一致と扱う (state が新しくなり、監視ファイルがもう一度変わるまで比べない)
#
# 変異検証の都合で、検査対象の _zshrc は ZSHRC_UNDER_TEST で差し替えられる。
# 🚨 共有 working tree の _zshrc を書き換えずに変異を当てるための seam
# (_claude/rules/mutation-verify-new-tests.md「共有 working tree で変異を当てない」)。

set -euo pipefail
unset CDPATH

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/../.." && pwd)
ZSHRC=${ZSHRC_UNDER_TEST:-$ROOT_DIR/_zshrc}
print "[test-dotfiles-check-ownership] 検査対象: $ZSHRC"

TD=$(mktemp -d)
cleanup() { rm -rf "$TD" }
trap cleanup EXIT

fails=0
ok()   { print "✓ $1" }
bad()  { print -u2 "✗ $1"; fails=$(( fails + 1 )) }

# 関数は名前で抽出する (行番号 pin を避ける)。ブロックが `[[ -t 1 ]]` で囲われているため
# _zshrc を source する形は取れない。
extract_fn() {
  awk -v n="$1" 'index($0, "  " n "() {") == 1 { i = 1 }
                 i { print }
                 i && /^  \}$/ { exit }' "$ZSHRC"
}
FNS=""
for fn in _dotfiles_check_notify _dotfiles_check_cleanup _dotfiles_check_bg _dotfiles_check_watch; do
  body=$(extract_fn "$fn")
  if [[ -z "$body" ]]; then
    print -u2 "✗ $ZSHRC から $fn を抽出できない (rename した?)"
    exit 1
  fi
  FNS+="$body"$'\n'
done

export XDG_CACHE_HOME="$TD/cache" XDG_STATE_HOME="$TD/state"
CACHE="$XDG_CACHE_HOME/dotfiles"
mkdir -p "$TD/home/dotfiles/mac" "$XDG_STATE_HOME/dotfiles" "$CACHE"
print "setup v2" > "$TD/home/dotfiles/setup.sh"
print '{"v":2}'  > "$TD/home/dotfiles/mac/karabiner.json"
# state は「中身が違う」かつ「監視ファイルより古い」= watch が発火する条件
print deadbeef > "$XDG_STATE_HOME/dotfiles/setup-sh.sha256"
print deadbeef > "$XDG_STATE_HOME/dotfiles/karabiner-json.sha256"
touch -t 200001010000 "$XDG_STATE_HOME/dotfiles"/*.sha256

# 偽シェルを 1 つ起こす。$1 = 本体。$$ は起こしたシェルごとに違う (= 別シェルの模擬)。
runshell() {
  HOME="$TD/home" zsh -f -c "
    typeset -ga _dotfiles_check_files=()
    autoload -Uz add-zsh-hook
    $FNS
    # 条件のポーリング (壁時計 sleep で待たない)
    . \"$ROOT_DIR/tests/lib/wait_until.sh\"
    waitfor() { TT_WAIT_TICKS=200 TT_WAIT_TICK=0.05 tt_wait_until test -f \"\$1\" }
    w() { _dotfiles_check_watch \"\$HOME/dotfiles/\$1\" \"\$XDG_STATE_HOME/dotfiles/\$2\" \"\$3\" \"MSG-\$3\" '' }
    hooked() { add-zsh-hook -L precmd | grep -c _dotfiles_check_notify }
    $1
  "
}

reset_cache() { rm -rf "$CACHE"; mkdir -p "$CACHE" }
FOREIGN_PID=987654   # 他シェルの pid (自分のものと衝突しない値)

# --- 1/2. 自分の result だけ消費し、他シェルのぶんは残す。消費し切ったら hook を外す -------
reset_cache
print -r -- "MSG-他シェルの setup" > "$CACHE/setup-check.$FOREIGN_PID.result"
out=$(runshell '
  w setup.sh setup-sh.sha256 setup
  waitfor "${_dotfiles_check_files[1]}" || { print "HARNESS: bg が result を書かない"; exit 1 }
  print "HOOK-BEFORE=$(hooked)"
  _dotfiles_check_notify
  print "HOOK-AFTER=$(hooked) LEFT=${#_dotfiles_check_files}"
')
if [[ "$out" == *"MSG-setup"* ]]; then
  ok "自分の result は消費して表示する"
else
  bad "自分の result を表示できない: $out"
fi
if [[ -f "$CACHE/setup-check.$FOREIGN_PID.result" && "$out" != *"他シェルの setup"* ]]; then
  ok "他シェルの result は読まないし消さない (経路①)"
else
  bad "他シェルの result を食った (残存=$([[ -f $CACHE/setup-check.$FOREIGN_PID.result ]] && print yes || print no) 出力=$out)"
fi
if [[ "$out" == *"HOOK-BEFORE=1"* && "$out" == *"HOOK-AFTER=0 LEFT=0"* ]]; then
  ok "自分のぶんを受け取り切ったら、他シェルの未読が残っていても precmd hook を外す (経路③)"
else
  bad "hook の自己解除が効いていない: $out"
fi

# --- 3. bg がまだ書いていないうちは hook を持ち越す -------------------------------------
# (「result が 0 件なら解除」にすると起動直後に必ず解除され、通知が永久に出なくなる)
out=$(runshell '
  add-zsh-hook precmd _dotfiles_check_notify
  _dotfiles_check_files=("$XDG_CACHE_HOME/dotfiles/never-written-check.$$.result")
  _dotfiles_check_notify
  print "HOOK=$(hooked) LEFT=${#_dotfiles_check_files}"
')
if [[ "$out" == *"HOOK=1 LEFT=1"* ]]; then
  ok "未着の result があるうちは hook を持ち越す"
else
  bad "未着なのに hook を外した: $out"
fi

# --- 4. 後から起きたシェルの watch 登録が、先行シェルの未読を消さない (経路②) ------------
# 🚨 A は**生かしたまま**測る。終了させると A 自身の zshexit が未読を掃くので、
# 「B が消したのか A が自分で消したのか」が区別できない fixture になる。
reset_cache
a_log="$TD/a.log"; a_go="$TD/a.go"
runshell '
  w setup.sh setup-sh.sha256 setup
  w mac/karabiner.json karabiner-json.sha256 karabiner
  for f in "${_dotfiles_check_files[@]}"; do waitfor "$f" || { print "HARNESS: bg 未達"; exit 1 } done
  print "APID=$$"
  waitfor "'"$a_go"'"   # 測り終わるまで生きている
' > "$a_log" 2>&1 &
. "$ROOT_DIR/tests/lib/wait_until.sh"
a_pid_up() { grep -q "APID=" "$a_log" 2>/dev/null }
TT_WAIT_TICKS=200 TT_WAIT_TICK=0.05 tt_wait_until a_pid_up || :
a_pid=$(sed -n 's/^APID=//p' "$a_log")
if [[ -z "$a_pid" ]]; then
  print -u2 "✗ [ハーネス失敗] 先行シェル A が起き上がらない: $(cat "$a_log")"
  exit 1
fi
before=( "$CACHE"/*-check."$a_pid".result(N) )
if (( ${#before} == 2 )); then
  ok "先行シェル A が未読を 2 本残した (fixture の前提)"
else
  bad "fixture の前提が崩れている (A の未読 ${#before} 本): $(cat "$a_log")"
fi
runshell '
  w setup.sh setup-sh.sha256 setup
  w mac/karabiner.json karabiner-json.sha256 karabiner
' > /dev/null
after=( "$CACHE"/*-check."$a_pid".result(N) )
if (( ${#after} == 2 )); then
  ok "後から起きたシェル B の watch 登録は A の未読を消さない (経路②)"
else
  bad "B の登録で A の未読が ${#before} → ${#after} 本に減った"
fi
: > "$a_go"; wait   # A を解放して回収 (放置するとテスト終了後も残る)

# --- 5. zshexit で自分の未読と書きかけを掃く -------------------------------------------
reset_cache
b_out=$(runshell '
  w setup.sh setup-sh.sha256 setup
  w mac/karabiner.json karabiner-json.sha256 karabiner
  for f in "${_dotfiles_check_files[@]}"; do waitfor "$f" || { print "HARNESS: bg 未達"; exit 1 } done
  print -r -- partial > "${_dotfiles_check_files[1]}.partial"   # 書きかけで死んだ bg の模擬
  print "BPID=$$"
')
b_pid=${b_out#*BPID=}
leftover=( "$CACHE"/*-check."$b_pid".result(N) "$CACHE"/*-check."$b_pid".result.partial(N) )
if (( ${#leftover} == 0 )); then
  ok "シェル終了時に自分の未読と .partial を掃く (zshexit)"
else
  bad "終了後に残骸が ${#leftover} 件残った: ${leftover[*]}"
fi

# --- 6. 親シェルが先に終わっていたら bg は公開しない ------------------------------------
# zshexit が消せるのは「終了時点で在るもの」だけ。bg は disown 済み (&!) なので親より長生きしうる。
# 🚨 shim の sleep はハーネスの「待ち」ではなく**窓を作る入力**: shasum を親の終了までブロックさせて
#    「bg が親より遅れて書き終える」状況そのものを作っている (gate を置くまで止まる)。
reset_cache
mkdir -p "$TD/shim0"
gate="$TD/shasum.gate"
# sleep-ok: tick: gate を待つ偽 shasum の刻み
cat > "$TD/shim0/shasum" <<SHIM
#!/bin/sh
while [ ! -f "$gate" ]; do sleep 0.05; done
echo "cafebabe  -"
SHIM
chmod +x "$TD/shim0/shasum"
# rm を遅くして「bg が .partial を書いてから消すまで」の窓を広げる。固定の sleep で待つ実装なら
# この窓で必ず落ち、bg の終了を待つ実装なら通る (負荷任せの flaky を決定論にする)。
# 🚨 本物は絶対パスで呼ぶ (PATH 先頭の shim から素の rm を呼ぶと自分に戻る)
real_rm=$(command -v rm)
case "$real_rm" in
  /*) ;;
  *) print -u2 "✗ [ハーネス失敗] rm の実体を絶対パスで解決できない: $real_rm"; exit 1 ;;
esac
case "$real_rm" in "$TD"/*) print -u2 "✗ [ハーネス失敗] rm が shim 自身に解決した: $real_rm"; exit 1 ;; esac
# sleep-ok: window: 遅い rm を演じる shim
cat > "$TD/shim0/rm" <<SHIM
#!/bin/sh
sleep 0.5
exec "$real_rm" "\$@"
SHIM
chmod +x "$TD/shim0/rm"
c_log="$TD/c.log"
# 🚨 \$(...) で受けない: disown した bg が stdout を握ったままなので、コマンド置換が
#    bg の完了まで待ってしまい「親が先に終わる」窓が作れない。
HOME="$TD/home" PATH="$TD/shim0:$PATH" zsh -f -c "
  typeset -ga _dotfiles_check_files=()
  autoload -Uz add-zsh-hook
  $FNS
  _dotfiles_check_watch \"\$HOME/dotfiles/setup.sh\" \"\$XDG_STATE_HOME/dotfiles/setup-sh.sha256\" \\
    setup 'MSG-setup' ''
  print \"CPID=\$\$ BGPID=\$!\"
" > "$c_log" 2>&1
c_pid=$(sed -n 's/^CPID=\([0-9]*\) .*/\1/p' "$c_log")
bg_pid=$(sed -n 's/.* BGPID=\([0-9]*\)$/\1/p' "$c_log")
if [[ -z "$c_pid" || -z "$bg_pid" ]]; then
  print -u2 "✗ [ハーネス失敗] 親シェルが CPID / BGPID を出さない: $(cat "$c_log")"
  exit 1
fi
# bg_alive は bg のプロセスがまだ終わっていないか。🚨 kill -0 で見ない (ゾンビにも成功する)。ps の状態で
# 終了 (行が無い) とゾンビ (Z) を「終わった」に数える
bg_alive() { local st; st=$(ps -p "$bg_pid" -o stat= 2>/dev/null) || return 1; [[ -n "$st" && "$st" != Z* ]] }
# 窓ができていることを先に固定する: shasum が止めているので、親の終了時点で bg はまだ生きているはず。
# 生きていなければ「bg が親より遅れて書き終える」状況を作れていない (下の判定が素通りする)
if ! bg_alive; then
  print -u2 "✗ [ハーネス失敗] 親の終了時点で bg が既に終わっている (窓を作れていない): $(cat "$c_log")"
  exit 1
fi
: > "$gate"   # shasum を解放 = bg がここから書き始める (親はもう居ない)
# 🚨 待つのは「bg が終わった」そのもの。「.partial が在る間は待つ」にしない。解放の直後は
#    bg がまだ shim の中に居て .partial を書いていないので 1 回も回らず、実際には固定の sleep 0.3 で
#    待っていた。並列の負荷で bg が 0.3 秒のうちに rm まで届かず、書きかけの .partial を「公開した」と読んだ
bg_gone() { ! bg_alive }
TT_WAIT_TICKS=400 TT_WAIT_TICK=0.05 tt_wait_until bg_gone || :
if bg_alive; then
  print -u2 "✗ [ハーネス失敗] bg が 20 秒で終わらない (公開したかどうかは判定できない)"
  exit 1
fi
orphan=( "$CACHE"/*-check."$c_pid".result(N) "$CACHE"/*-check."$c_pid".result.partial(N) )
if (( ${#orphan} == 0 )); then
  ok "親が先に終わっていたら bg は公開せず捨てる (読み手のいない残骸を作らない)"
else
  bad "親の死後に ${#orphan} 件公開した: ${orphan[*]}"
fi

# --- 7. bg は最終パスへ直接書かない (書き切ってから rename) ------------------------------
# mv を失敗させると、原子的公開なら最終パスは 1 度も生えない。直接 `> "$f"` する実装なら生える。
reset_cache
mkdir -p "$TD/shim"
cat > "$TD/shim/mv" <<'SHIM'
#!/bin/sh
exit 1
SHIM
chmod +x "$TD/shim/mv"
target="$CACHE/atomic-check.$FOREIGN_PID.result"
HOME="$TD/home" PATH="$TD/shim:$PATH" zsh -f -c "
  $FNS
  _dotfiles_check_bg \"\$HOME/dotfiles/setup.sh\" \"\$XDG_STATE_HOME/dotfiles/setup-sh.sha256\" \\
    '$target' 'MSG-atomic' \$\$
" >/dev/null 2>&1 || true
if [[ ! -e "$target" && -f "$target.partial" ]]; then
  ok "bg は .partial に書き切ってから rename する (公開は原子的)"
else
  bad "最終パスへ直接書いている (result=$([[ -e $target ]] && print あり || print なし) partial=$([[ -e $target.partial ]] && print あり || print なし))"
fi

# --- 8. textlint の lock の監視は、scripts/ja_textlint_deps.sh の記録と対で動く ---------------
# 検査対象の _zshrc の登録の文をそのまま起こす (state の名前か lock のパスが script とずれると、促さないか、促し続ける)。
# 本物の bin/ja-textlint は起こさない (依存が無いと npm ci が走る)。差し替えた HOME の dotfiles に、起動できたと答える偽物を置く
LOCK_REL="_claude/skills/ja-writing/textlint/package-lock.json"
LOCK_WATCH=$(awk -v p="_dotfiles_check_watch \"\$HOME/dotfiles/$LOCK_REL\"" \
  'index($0, p) { on = 1 } on { print } on && !/\\$/ { exit }' "$ZSHRC")
if [[ -z "$LOCK_WATCH" ]]; then
  bad "$ZSHRC に textlint の lock の監視の登録が無い"
else
  reset_cache
  DEPS_ROOT="$TD/home/dotfiles"
  lock_file="$DEPS_ROOT/$LOCK_REL"
  lock_state="$XDG_STATE_HOME/dotfiles/ja-textlint-lock.sha256"
  mkdir -p "$DEPS_ROOT/bin" "${lock_file:h}"
  print -r -- $'#!/bin/sh\necho v0.0.0' > "$DEPS_ROOT/bin/ja-textlint"
  chmod +x "$DEPS_ROOT/bin/ja-textlint"
  print '{"lock":1}' > "$lock_file"
  # 登録の文を起こし、登録した件数と、出た案内を返す
  lock_watch() {
    runshell "
      $LOCK_WATCH
      print \"REGISTERED=\${#_dotfiles_check_files}\"
      for f in \"\${_dotfiles_check_files[@]}\"; do waitfor \"\$f\" || { print 'HARNESS: bg が result を書かない'; exit 1 } done
      _dotfiles_check_notify
    "
  }
  record_deps() { HOME="$TD/home" "$ROOT_DIR/scripts/ja_textlint_deps.sh" >/dev/null 2>"$TD/deps.err" }

  out=$(lock_watch) || :
  if [[ "$out" == "REGISTERED=0" ]]; then
    ok "記録が無いマシン (npm が無い・setup.sh をまだ回していない) では促さない"
  else
    bad "記録が無いのに監視を始めた: $out"
  fi

  if record_deps && [[ -s "$lock_state" ]]; then
    out=$(lock_watch) || :
    if [[ "$out" == "REGISTERED=0" ]]; then
      ok "script が記録した直後は促さない"
    else
      bad "記録した直後に促した: $out"
    fi
  else
    bad "script が記録を書けない (テストの前提): $(<"$TD/deps.err")"
  fi

  # pull が lock を書き換えた (中身が変わり、記録より新しい)
  print '{"lock":2}' > "$lock_file"
  touch -t 200001010000 "$lock_state"
  out=$(lock_watch) || :
  if [[ "$out" == *"REGISTERED=1"* && "$out" == *"ja-textlint の依存"* && "$out" == *"setup.sh"* ]]; then
    ok "lock が変わると setup.sh の再実行を促す"
  else
    bad "lock が変わったのに促さない: $out"
  fi

  if record_deps; then
    out=$(lock_watch) || :
    if [[ "$out" == "REGISTERED=0" ]]; then
      ok "script を回し直すと促さなくなる"
    else
      bad "回し直した後も促す: $out"
    fi
  else
    bad "script を回し直せない (テストの前提): $(<"$TD/deps.err")"
  fi

  # pull が同じ中身で書き直した (記録より新しいだけ)
  touch -t 200001010000 "$lock_state"
  out=$(lock_watch) || :
  if [[ "$out" == "REGISTERED=1" ]]; then
    ok "lock の時刻だけが新しいときは、中身を比べて促さない"
  else
    bad "中身が同じなのに促した (か、比べていない): $out"
  fi

  # XDG_STATE_HOME を設定していないマシン (ここまでは、差し替えた XDG_STATE_HOME の枝だけを通っている)。
  # script と登録が、同じ $HOME/.local/state を読み書きすることを見る
  home_state="$TD/home/.local/state/dotfiles/ja-textlint-lock.sha256"
  if (unset XDG_STATE_HOME; record_deps) && [[ -s "$home_state" ]]; then
    print '{"lock":3}' > "$lock_file"
    touch -t 200001010000 "$home_state"
    out=$(unset XDG_STATE_HOME; lock_watch) || :
    if [[ "$out" == *"REGISTERED=1"* && "$out" == *"ja-textlint の依存"* ]]; then
      ok "XDG_STATE_HOME が無いとき (本番の形) も、script の記録を監視が読む"
    else
      bad "XDG_STATE_HOME が無いと、script の記録と監視の state がずれる: $out"
    fi
  else
    bad "XDG_STATE_HOME が無いとき、script が \$HOME/.local/state に記録しない: $(<"$TD/deps.err")"
  fi
fi

# --- 9. sha256 を取れなかったら、一致と同じ扱いにしない -----------------------------------
# 一致の枝は state を touch する。取れなかったときにも touch すると、監視ファイルがもう一度変わるまで比べなくなる
reset_cache
mkdir -p "$TD/nosha"
print -r -- $'#!/bin/sh\nexit 1' > "$TD/nosha/shasum"
chmod +x "$TD/nosha/shasum"
print deadbeef > "$XDG_STATE_HOME/dotfiles/setup-sh.sha256"
touch -t 200001010000 "$XDG_STATE_HOME/dotfiles/setup-sh.sha256"
out=$(runshell '
  path=("'"$TD/nosha"'" $path)
  w setup.sh setup-sh.sha256 setup
  waitfor "${_dotfiles_check_files[1]}" || { print "HARNESS: bg が result を書かない"; exit 1 }
  _dotfiles_check_notify
  if [[ "$HOME/dotfiles/setup.sh" -nt "$XDG_STATE_HOME/dotfiles/setup-sh.sha256" ]]; then print "STATE=old"; else print "STATE=touched"; fi
') || :
if [[ "$out" == *"STATE=old"* ]]; then
  ok "sha256 を取れなかったら state を新しくしない (次のシェルで比べ直す)"
else
  bad "sha256 を取れないのに state を新しくした (以後は比べなくなる): $out"
fi
if [[ "$out" == *"sha256 を取れず"* && "$out" != *"MSG-setup"* ]]; then
  ok "sha256 を取れなかったことを、更新の案内とは別の文で知らせる"
else
  bad "sha256 を取れないのに、知らせないか、更新の案内を出した: $out"
fi

if (( fails > 0 )); then
  print -u2 "[test-dotfiles-check-ownership] $fails 件失敗"
  exit 1
fi
print "[test-dotfiles-check-ownership] すべて成功"
