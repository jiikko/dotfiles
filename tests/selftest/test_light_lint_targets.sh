#!/usr/bin/env bash
# .serial-run-self-serialized で順番待ちから外した make の target が、軽い lint のままかを固定する。
#
# 守るもの: 宣言した target が Makefile に在り、recipe が scripts/check_*.sh 1 本だけで prerequisite を持たず、test-lint が回している。
#   target の改名 (宣言が効かなくなり、また列に並ぶ) と、重い処理や別の make を recipe に足すこと (列の外でテストと重なる) を落とす。
# 検出しない形: script 自身が遅くなること。足す・直すときは単独で測り、5 秒を超えるなら宣言から外す (issue 1211 の実測の表)。
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
fails=0
n=0
bad() { printf '  ✗ %s\n' "$1"; fails=$((fails + 1)); }

lint_line="$(awk '/^test-lint:/ { getline; print }' "$ROOT_DIR/Makefile")"
[[ "$lint_line" == *run_make_targets_parallel.sh* ]] || bad "Makefile の test-lint の一覧を読めない: $lint_line"

while read -r dir target rest; do
  [[ -z "$dir" || "$dir" == \#* ]] && continue
  n=$((n + 1))
  [[ "$dir" == . && -z "$rest" ]] || { bad "root の target 以外の宣言: $dir $target $rest"; continue; }
  # 同じ名前の規則を全部集める (別の行で prerequisite や recipe を足せるため)
  rule="$(awk -v t="$target" 'index($0, t ":") == 1 { on = 1; print; next } on && /^\t/ { print; next } { on = 0 }' "$ROOT_DIR/Makefile")"
  if [[ "$rule" =~ ^"$target:"$'\n\t@scripts/check_'[a-z0-9_]+'.sh'$ ]]; then
    [[ " $lint_line " == *" $target "* ]] || bad "$target を test-lint が回していない"
  else
    bad "$target の規則が「scripts/check_*.sh 1 本だけ」でない: ${rule:-(Makefile に無い)}"
  fi
done < "$ROOT_DIR/.serial-run-self-serialized"
[ "$n" -gt 0 ] || bad "宣言が 0 件 (ファイルの読み方の壊れ)"

if [ "$fails" -gt 0 ]; then printf '✗ %d 件失敗\n' "$fails"; exit 1; fi
printf '✓ 順番待ちから外した lint %d 本は、どれも軽い形のまま\n' "$n"
