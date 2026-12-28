#!/usr/bin/env zsh
# tests/nvim のテストと計測、scripts/check_syntax.zsh が起こす nvim が、手元の undo・shada・キャッシュ・lazy-lock.json に書かず、この checkout の設定を読むことのテスト。
# test-scope: reads tests/nvim
#
# nvim の代わりに、渡された環境と cwd を確かめて終わるだけのものを起こさせる。見ないもの:
#   - 本物の nvim の出力を確かめて先へ進むテストの、その後の起動 (代わりのものは OK としか出さないので、そこで落ちる)
#   - check.lua が起こす子の nvim (親の環境を受け継ぐ)

set -euo pipefail
unset CDPATH

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)

work=$(mktemp -d "${TMPDIR:-/tmp}/nvim-sandbox.XXXXXX")
trap 'rm -rf "$work"' EXIT
fail() { print -u2 "FAIL: $1"; exit 1; }

export TT_OUT="$work" TT_ROOT=${SCRIPT_DIR:h:h} NVIM="$work/nvim"
export PATH="$work:$PATH" # check_syntax.zsh は NVIM を見ない
# 手元の置き場の身代わり。ここを指したまま起こされた nvim は、普段なら手元に書く
export XDG_STATE_HOME="$work/mine/state" XDG_CACHE_HOME="$work/mine/cache" XDG_CONFIG_HOME="$work/mine/config" NVIM_LOG_FILE="$work/mine/log"
cat >"$NVIM" <<'NVIM'
#!/bin/sh
echo started >>"$TT_OUT/started"
{
  for path in "$XDG_STATE_HOME" "$XDG_CACHE_HOME" "$XDG_CONFIG_HOME" "$NVIM_LOG_FILE"; do
    case $path in "${TT_NVIM_SANDBOX:-none}"/*) ;; *) echo "手元の置き場に書く: $path" ;; esac
  done
  [ -s "$XDG_STATE_HOME/nvim/lazy/state.json" ] || echo "lazy が全プラグインの git fetch を始める"
  cmp -s "$TT_ROOT/_lazy-lock.json" "$XDG_CONFIG_HOME/nvim/lazy-lock.json" || echo "lazy-lock.json の写しが無い"
  [ "$PWD" -ef "$TT_ROOT" ] || echo "repo の root で走っていない: $PWD"
} >>"$TT_OUT/faults"
echo OK
NVIM
chmod +x "$NVIM"

print "[test-sandbox] verifying every test starts nvim away from the user's own state"
cd "$work" || exit 1
count=0
for script in "$SCRIPT_DIR"/{test,bench}_*.sh "$TT_ROOT/scripts/check_syntax.zsh"; do
  name=${script:t}
  [[ $name == ${0:t} ]] && continue
  : >started >faults
  "$script" >out 2>&1 || true # 起こすのは本物の nvim ではないので、テスト自体は落ちてよい
  [ -s started ] || { cat out >&2; fail "$name: NVIM で渡した nvim を起こさない"; }
  [ ! -s faults ] || { sort -u faults >&2; fail "$name: nvim を起こす前に tt_nvim_enter_sandbox (lib/sandbox.sh) を通っていない"; }
  count=$((count + 1))
done
print "[test-sandbox] OK $count 本"
