#!/usr/bin/env bash
# 画面を占有する道具の main が、運用のログ (src/oplog) の書き先を決め、色付けの失敗をそこへつないでいることを固定する。
#
# なぜ静的に見るか: 書き先が決まるまで oplog は何も書かず、書けないことも知らせない。この 2 行が消えてもどのテストも利用者も気づかない。
# main は os.Exit で終わるので、Go のテストからは呼べない。
# 検出しない形: 呼び出しを main の中の届かない所 (os.Exit の後など) へ移す・行末か /* */ のコメントに残す・別名で import する。
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

fail=0 checked=0
for app in glogx treefiler pro-con; do
  body="$(sed -n '/^func main() {$/,/^}$/p' "$ROOT_DIR/src/$app/main.go")"
  if [ -z "$body" ]; then
    echo "✗ src/$app/main.go の main を読めない"
    fail=1
    continue
  fi
  for want in "oplog.Start(\"$app\")" 'highlight.SetFailure(oplog.Failure("'; do
    checked=$((checked + 1))
    case "$(printf '%s\n' "$body" | sed 's|^[[:space:]]*//.*||')" in
      *"$want"*) ;;
      *)
        echo "✗ src/$app/main.go の main に $want が無い (この道具の失敗が ~/Library/Logs/$app.log に残らない)"
        fail=1
        ;;
    esac
  done
done
[ "$fail" -eq 0 ] || exit 1
echo "✓ oplog の配線 $checked 件を確認"
