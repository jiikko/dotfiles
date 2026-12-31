#!/usr/bin/env bash
# lint の対象を探す script (scripts/discover_*.sh) は、一覧を使う target でだけ走り、make を起こしただけでは走らない。
# 走ると、target ごとに make を起こす所 (test-lint・自己テスト) の所要が、起こした回数だけ延びる。
# make の $(shell …) は SHELL の指すプログラムを通るので、渡された文字列を書き残す SHELL に差し替えて見る。
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || exit 1
cd "$ROOT_DIR" || exit 1
T=$(mktemp -d "${TMPDIR:-/tmp}/make-startup.XXXXXX") || exit 1
trap 'rm -rf "$T"' EXIT
fails=0

cat > "$T/sh" <<EOF
#!/bin/sh
printf '%s\n' "\$*" >> "$T/calls"
exec /bin/sh "\$@"
EOF
chmod +x "$T/sh"

# expect <名前> <target> <走るはずの発見の script (空なら 1 本も走らない)>
expect() {
  local name=$1 target=$2 want=$3 got rc
  : > "$T/calls"
  env -u MAKEFLAGS -u MAKELEVEL make -n "$target" SHELL="$T/sh" > "$T/out" 2>&1
  rc=$?
  got=$(grep -oE 'scripts/discover_[a-z_]+\.sh' "$T/calls" | sort -u | tr '\n' ' ')
  if [ "$rc" -eq 0 ] && [ "${got% }" = "$want" ]; then
    printf '✓ %s\n' "$name"
  else
    printf '✗ %s (rc=%s 走った script [%s] 期待 [%s])\n' "$name" "$rc" "${got% }" "$want"
    fails=$((fails + 1))
  fi
}

# 使う target で走ることが、下の「走らない」が見落としでない証拠になる
expect "test-shellcheck は shell script を探す" test-shellcheck scripts/discover_shell_scripts.sh
expect "test-yaml は YAML を探す" test-yaml scripts/discover_yaml_files.sh
expect "一覧を使わない target では探さない (test-zsh-syntax)" test-zsh-syntax ""
expect "一覧を使わない target では探さない (test-json)" test-json ""

if [ "$fails" -gt 0 ]; then
  printf '✗ %d 件失敗\n' "$fails"
  exit 1
fi
