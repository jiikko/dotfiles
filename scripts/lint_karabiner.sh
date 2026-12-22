#!/usr/bin/env bash
# lint_karabiner.sh — mac/karabiner.json の complex modifications を karabiner_cli で意味レベル lint する (make test-karabiner)。
#
#   scripts/lint_karabiner.sh             # karabiner_cli が無ければ、理由を出して飛ばす (rc=0)
#   scripts/lint_karabiner.sh --require   # 無ければ rc=1 (CI。飛ばしたのを緑にしない)
#
# test-json の jq は構文しか見ない。こちらは知らないキー・型の違いを見つける。誤りがあれば karabiner_cli の rc で終わる。
# テスト用: KARABINER_ROOT (置き場の前に付ける dir)・KARABINER_JSON (検査する設定の絶対パス)
set -euo pipefail
unset CDPATH
cd "$(dirname "$0")/.." || exit 1

require=0
case "${1:-}" in
  '') ;;
  --require) require=1 ;;
  -h | --help) sed -n '2,/^set -euo/p' "$0" | sed '$d; s/^# \{0,1\}//'; exit 0 ;;
  *) echo "lint_karabiner: 知らない引数: $1 (--help)" >&2; exit 2 ;;
esac

# 1 つ目が 17.0.0 以降、2 つ目が 16 以前の置き場
cli=""
for p in "/Applications/Karabiner-Elements.app/Contents/Helpers/karabiner_cli" \
  "/Library/Application Support/org.pqrs/Karabiner-Elements/bin/karabiner_cli"; do
  if [ -x "${KARABINER_ROOT:-}$p" ]; then cli="${KARABINER_ROOT:-}$p"; break; fi
done
if [ -z "$cli" ]; then
  if [ "$require" -eq 1 ]; then
    echo "✗ [karabiner] karabiner_cli が見つからない (Karabiner-Elements が入っていないか、置き場が変わった)" >&2
    exit 1
  fi
  echo "[karabiner] karabiner_cli not found; skipping lint"
  exit 0
fi

out=$(mktemp -d "${TMPDIR:-/tmp}/lint-karabiner.XXXXXX")
trap 'rm -rf "$out"' EXIT
# karabiner_cli は asset の形 ({title, rules}) を受け取る
jq -e '{title: "dotfiles karabiner rules", rules: .profiles[0].complex_modifications.rules} | select(.rules | length > 0)' \
  "${KARABINER_JSON:-mac/karabiner.json}" > "$out/rules.json" || { echo "✗ [karabiner] 設定から rules を取り出せない" >&2; exit 1; }
"$cli" --lint-complex-modifications "$out/rules.json"
