#!/usr/bin/env bash
# .serial-run-self-serialized で順番待ちから外した make の target が、軽い lint の形のままかを固定する。
#
# 守るもの: 宣言した target が Makefile に在り、recipe が scripts/check_*.sh 1 本だけで prerequisite を持たず、test-lint が回している。
#   target の改名 (宣言が効かなくなり、また列に並ぶ) と、重い処理や別の make を足すこと (列の外でテストと重なる) を落とす。
# 検出しない形: 所要の長さ。足す・直すときは単独で測り、5 秒を超えるなら宣言しない (測って超えたものは too_slow に書く)。
#   未追跡の GNUmakefile や make の引数の代入 (MAKEFILES=…) で足した規則。
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
too_slow=" test-trigger-log-writers test-go-packages-index "
fails=0
n=0
bad() { printf '  ✗ %s\n' "$1"; fails=$((fails + 1)); }

# Makefile を字面で読まない: 空行を挟んだ recipe・複数 target の規則・変数の target・include 先を取りこぼす。
# `make -n <target>` にもしない: `+` の付いた行を本当に走らせる。無い target を渡した -pq は、読み終えた規則を出すだけで何も走らせない
db="$(cd "$ROOT_DIR" && env -u MAKEFLAGS -u MFLAGS -u MAKEFILES -u MAKELEVEL make -pq __no_such_target__ 2>/dev/null)"
# rule_of <target>: 規則の先頭の行 (prerequisite つき) と recipe の行
rule_of() { awk -v t="$1" 'index($0, t ":") == 1 { on = 1; print; next } on && /^$/ { on = 0 } on && /^\t./ { print }' <<<"$db"; }

lint_rule="$(rule_of test-lint)"
[[ "$lint_rule" == *run_make_targets_parallel.sh* ]] || bad "make の規則の一覧から test-lint を読めない: $lint_rule"

while read -r dir target rest || [[ -n "$dir" ]]; do
  [[ -z "$dir" || "$dir" == \#* ]] && continue
  n=$((n + 1))
  [[ "$dir" == . && -z "$rest" ]] || { bad "root の target 以外の宣言: $dir $target $rest"; continue; }
  [[ "$too_slow" != *" $target "* ]] || bad "$target は単独で 5 秒を超えるので、列に残す"
  rule="$(rule_of "$target")"
  if [[ "$rule" =~ ^"$target:"$'\n\t@scripts/check_'[a-z0-9_]+'.sh'$ ]]; then
    [[ " ${lint_rule//$'\n'/ } " == *" $target "* ]] || bad "$target を test-lint が回していない"
  else
    bad "$target の規則が「scripts/check_*.sh 1 本だけ」でない: ${rule:-(Makefile に無い)}"
  fi
done < "$ROOT_DIR/.serial-run-self-serialized"
[ "$n" -gt 0 ] || bad "宣言が 0 件 (ファイルの読み方の壊れ)"

if [ "$fails" -gt 0 ]; then printf '✗ %d 件失敗\n' "$fails"; exit 1; fi
printf '✓ 順番待ちから外した lint %d 本は、どれも軽い lint の形のまま\n' "$n"
