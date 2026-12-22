#!/usr/bin/env bash
# scripts/lint_karabiner.sh と、それを呼ぶ make test-karabiner・CI の workflow の契約。
# 本物の karabiner_cli が無い環境でも回るよう、置き場ごと偽物を置く。
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || exit 1
T=$(mktemp -d "${TMPDIR:-/tmp}/lint-karabiner-test.XXXXXX") || exit 1
trap 'rm -rf "$T"' EXIT
fails=0
check() { # check <名前> <期待する rc> <rc> <出力に在るはずの文字列> <出力>
  if [ "$2" = "$3" ] && [[ "$5" == *"$4"* ]]; then
    printf '✓ %s\n' "$1"
  else
    printf '✗ %s (rc=%s 期待 %s): %s\n' "$1" "$3" "$2" "$5"
    fails=$((fails + 1))
  fi
}
new="Applications/Karabiner-Elements.app/Contents/Helpers"
old="Library/Application Support/org.pqrs/Karabiner-Elements/bin"
put_cli() { # put_cli <root> <置き場> <名乗り>: 知らないキーがあれば rc=1 を返す偽物
  mkdir -p "$1/$2" || exit 1
  cat > "$1/$2/karabiner_cli" <<EOF
#!/bin/sh
[ "\$1" = --lint-complex-modifications ] || exit 9
echo "$3"
if grep -q no_such_key "\$2"; then echo "unknown key"; exit 1; fi
grep -q manipulators "\$2"
EOF
  chmod +x "$1/$2/karabiner_cli"
}
put_cli "$T/new" "$new" cli-new
put_cli "$T/old" "$old" cli-old
put_cli "$T/both" "$new" cli-new
put_cli "$T/both" "$old" cli-old
mkdir -p "$T/none"
good="$ROOT_DIR/mac/karabiner.json"
jq '.profiles[0].complex_modifications.rules[0].manipulators[0].from = {"no_such_key": 1}' "$good" > "$T/bad.json" || exit 1
jq '.profiles[0].complex_modifications.rules = []' "$good" > "$T/empty.json" || exit 1

lint() { env KARABINER_ROOT="$T/$1" KARABINER_JSON="$2" "$ROOT_DIR/scripts/lint_karabiner.sh" ${3:+"$3"} 2>&1; }
o=$(lint new "$good"); check "17 以降の置き場で動く" 0 $? cli-new "$o"
o=$(lint old "$good"); check "16 以前の置き場で動く" 0 $? cli-old "$o"
o=$(lint both "$good"); check "両方あれば新しい方" 0 $? cli-new "$o"
o=$(lint new "$T/bad.json"); check "誤りがあれば失敗" 1 $? "unknown key" "$o"
o=$(lint new "$T/empty.json"); check "rules が空なら失敗" 1 $? "取り出せない" "$o"
o=$(lint none "$good"); check "無ければ理由を出して飛ばす" 0 $? "skipping lint" "$o"
o=$(lint none "$good" --require); check "--require で無ければ失敗" 1 $? "見つからない" "$o"

o=$(cd "$ROOT_DIR" && env -u MAKEFLAGS -u MAKELEVEL KARABINER_ROOT="$T/new" KARABINER_JSON="$T/bad.json" make test-karabiner 2>&1)
check "make test-karabiner も誤りで失敗" 2 $? "unknown key" "$o"
grep -qE '^ +run: scripts/lint_karabiner\.sh --require$' "$ROOT_DIR/.github/workflows/karabiner.yml"
check "CI は --require で呼ぶ" 0 $? "" ""

if [ "$fails" -gt 0 ]; then
  printf '✗ %d 件失敗\n' "$fails"
  exit 1
fi
