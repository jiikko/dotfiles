#!/usr/bin/env bash
# HOME を差し替えるテストの隔離 (tests/lib/pin_go_caches.sh) が、go の module cache と build cache を
# 差し替えた HOME の下へ移さないことを見る。
#
# 検出しない形: ここに挙げていないテストが自分で HOME を差し替え、go の道具のビルドに届く形
# (静的には決まらない。届くかは、そのテストが起こすスクリプトの中身による)。
set -uo pipefail
unset CDPATH

ROOT_DIR=$(cd "$(dirname "$0")/../.." && pwd)
PIN="$ROOT_DIR/tests/lib/pin_go_caches.sh"
ISO="$ROOT_DIR/tests/tmux/lib/isolate_env.sh"
fails=0
bad() { printf '✗ %s\n' "$1" >&2; fails=$((fails + 1)); }
ok() { printf '✓ %s\n' "$1"; }

command -v go >/dev/null 2>&1 || { echo "skipped: go が無い (cache の場所を go env で確かめられない)"; exit 77; }

work=$(mktemp -d "${TMPDIR:-/tmp}/pin-go-caches.XXXXXX") || exit 1
trap 'rm -rf "$work"' EXIT

# 親が cache の場所を環境変数で決めていると、HOME を変えても場所が動かず、固定の有無を見分けられない
unset GOMODCACHE GOCACHE

real=$(go env GOMODCACHE GOCACHE) || { bad "前提: go env が落ちた"; exit 1; }

# 負の対照: 固定しなければ、HOME を変えると cache の場所が動く。動かない環境では何も検査できない
mkdir -p "$work/ctl"
moved=$(HOME="$work/ctl" go env GOMODCACHE GOCACHE) || { bad "前提: HOME を変えた go env が落ちた"; exit 1; }
if [ "$moved" = "$real" ]; then
  echo "skipped: この環境では HOME を変えても go の cache の場所が動かない"
  exit 77
fi
ok "前提: 固定しなければ、HOME を変えると go の cache の場所が動く"

# isolate_env.sh を source した後の go が見る cache の場所 (1 行目 = 差し替えた後の HOME、2・3 行目 = go env)
probe='
set -eu
TMUX_TMPDIR=$1; ROOT_DIR=$2
. "$3"
printf "%s\n" "$HOME"
go env GOMODCACHE GOCACHE
'
for sh in bash zsh; do
  command -v "$sh" >/dev/null 2>&1 || { bad "$sh が無い"; continue; }
  mkdir -p "$work/$sh"
  rc=0
  out=$("$sh" -c "$probe" probe "$work/$sh" "$ROOT_DIR" "$ISO" 2>"$work/$sh.err") || rc=$?
  if [ "$rc" -ne 0 ]; then
    bad "$sh: isolate_env.sh を source した probe が落ちた (rc=${rc}): $(cat "$work/$sh.err")"
    continue
  fi
  home_after=$(sed -n 1p <<< "$out")
  caches_after=$(sed -n '2,3p' <<< "$out")
  if [ "$home_after" = "$work/$sh/home" ]; then
    ok "$sh: 前提: isolate_env.sh は HOME を差し替えている"
  else
    bad "$sh: isolate_env.sh が HOME を差し替えていない ('$home_after')。下の検査は何も見ていない"
  fi
  if [ "$caches_after" = "$real" ]; then
    ok "$sh: isolate_env.sh の後も go の cache は実の場所のまま"
  else
    bad "$sh: isolate_env.sh の後に go の cache の場所が動いた: $(tr '\n' ' ' <<< "$caches_after") (実の場所: $(tr '\n' ' ' <<< "$real"))"
  fi
done

# 親が決めた値は上書きしない
got=$(GOMODCACHE="$work/preset" bash -c '. "$1"; printf "%s" "$GOMODCACHE"' probe "$PIN")
if [ "$got" = "$work/preset" ]; then
  ok "親が決めた GOMODCACHE は上書きしない"
else
  bad "親が決めた GOMODCACHE を上書きした ('$got')"
fi

# go が無い環境では何もせずに通る (set -eu の下で source するテストを落とさない)
mkdir -p "$work/nogo"
rc=0
got=$(PATH="$work/nogo" /bin/bash -c 'set -eu; . "$1"; printf "%s|%s" "${GOMODCACHE-unset}" "${GOCACHE-unset}"' probe "$PIN" 2>&1) || rc=$?
if [ "$rc" -eq 0 ] && [ "$got" = "unset|unset" ]; then
  ok "go が無ければ何も固定せずに通る"
else
  bad "go が無い環境で rc=${rc} / '$got'"
fi

# 自分で HOME を差し替えるテストは、差し替える前に固定している (後だと、差し替えた HOME の下を固定する)
for f in tests/tmux/lib/isolate_env.sh tests/tmux/test_schedule_keys.sh tests/tmux/test_fork_scratch.sh; do
  pin_line=$(grep -n '^\. "\$ROOT_DIR/tests/lib/pin_go_caches\.sh"' "$ROOT_DIR/$f" | head -1 | cut -d: -f1) || true
  home_line=$(grep -n '^export HOME=' "$ROOT_DIR/$f" | head -1 | cut -d: -f1) || true
  if [ -z "$home_line" ]; then
    bad "$f: export HOME= の行が見つからない (検査の対象が変わった)"
  elif [ -z "$pin_line" ]; then
    bad "$f: HOME を差し替えるのに tests/lib/pin_go_caches.sh を source していない"
  elif [ "$pin_line" -lt "$home_line" ]; then
    ok "$f: HOME を差し替える前に go の cache を固定している"
  else
    bad "$f: go の cache の固定 (${pin_line} 行目) が HOME の差し替え (${home_line} 行目) の後にある"
  fi
done

if [ "$fails" -gt 0 ]; then
  printf '\n✗ %d 件の失敗\n' "$fails" >&2
  exit 1
fi
printf '✓ すべて通過\n'
