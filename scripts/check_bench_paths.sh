#!/usr/bin/env bash
# Bench (.github/workflows/bench.yml) の paths から、bench が読むファイルが漏れた形を落とす。
#
# 漏れると、そのファイルだけを変えた push では Bench が起動せず、遅くなっても次の Bench まで誰も気づかない。
#
# 見るもの:
#   - bench の入口 (bench の script・予算・設定ファイル) が paths にある
#   - bench がビルドする Go の module (glogx・runtimeout・tuikit) と、go.mod の replace を辿った先が丸ごと paths にある
#   - paths に入っている shell・conf・lua・awk と composite action が参照する repo の中のファイルが、paths か例外の一覧 (scripts/lib/bench_paths.py の EXEMPT) にある
#     (足した参照先も次から読まれるので、1 段ずつ辿れる)
#   - .claude/rules/bench-watch-after-push.md が「Bench を待て」と言うファイルで、Bench が起動する
#   - push と pull_request の paths が同じ
# 検出しない形 (レビューで見る):
#   - 変数だけで組んだパス・PATH から素の名前で呼ぶ bin/ の道具
#   - vendor/ と src/ の中からの参照 (Go の module は replace で見る)
#   - repo の root の 1 語だけのファイルのうち、`_` で始まらないもの (setup.sh は見る)
#   - workflow の paths の flow の形 (`paths: [a, b]`)
# 出力する文や、repo の外の置き場 (~/.local・brew・GOPATH 以外) にある同名の道具、key を押したときだけ起こす別名の中のパスも参照に数える (所要に関わらないなら EXEMPT に理由を書く)。行末のコメントは数えない
#
# 使い方: scripts/check_bench_paths.sh [--root <repo>]   (--root はテスト用)
# rc: 0 覆われている / 1 漏れがある・対象が 0 件・python3 が無い / 2 使い方の誤り
set -uo pipefail
unset CDPATH
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
case "${1:-}" in
  -h | --help) sed -n '2,/^set /{/^set /d;s/^# \{0,1\}//;p;}' "${BASH_SOURCE[0]}"; exit 0 ;;
esac
root="$HERE/.."
if [ "$#" -eq 2 ] && [ "$1" = --root ]; then root=$2
elif [ "$#" -ne 0 ]; then printf '使い方: %s [--root <repo>]\n' "$0" >&2; exit 2; fi
command -v python3 >/dev/null 2>&1 || { printf '✗ python3 が無い。検査できないので緑にしない\n'; exit 1; }
# shellcheck source=scripts/lib/go_mod_replace.sh
. "$HERE/lib/go_mod_replace.sh" || { printf '✗ scripts/lib/go_mod_replace.sh を読めない\n'; exit 1; }

entry=(glogx runtimeout tuikit)
for m in "${entry[@]}"; do
  [ -f "$root/src/$m/go.mod" ] || { printf '✗ src/%s/go.mod が無い (bench がビルドする module の一覧を直す)\n' "$m"; exit 1; }
done
deps=$(go_mod_replace_closure "$root/src" "${entry[@]}") || { printf '✗ go.mod の replace を辿れない\n'; exit 1; }
modules=("${entry[@]}")
while IFS= read -r m; do [ -z "$m" ] || modules+=("$m"); done <<<"$deps"
exec python3 "$HERE/lib/bench_paths.py" "$root" "${modules[@]}"
