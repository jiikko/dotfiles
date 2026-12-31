#!/usr/bin/env bash
# _claude/hooks/issue-rules-inject.sh (issues/ を持つ repo にだけ issue 運用規約を注入する
# SessionStart hook) の unit テスト。
#
# なぜ: この hook の壊れ方は 2 つで、どちらも静かに起きる。
#   ① issues/ がある repo で注入しない → 規約なしで issue が書かれる (各 README から規約を抜いたため)
#   ② issues/ が無い repo (仕事の repo) で注入する → 無関係な規約が毎セッション読まれる
#   ③ issue-rules.d/ の rule が届かない → hook 1 本の注入は約 10k 字で末尾が黙って落ちる ので、
#     1 ファイル 1 呼び出しで settings.json に並べる。並べ漏れ・上限超えを固定する
#   ④ rules/ から注入する rule (paths: で条件ロードし、issues/ のある repo では起動時にも要るもの) に
#     frontmatter が混ざる / paths: が外れて常時読み込みと二重になる
# 同じ repo で issues/ の有無だけを変えた A-B で①②を固定する。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/issue-rules-inject.sh"
RULES="$ROOT_DIR/_claude/issue-rules.md"
RULES_D="$ROOT_DIR/_claude/issue-rules.d"
SETTINGS="$ROOT_DIR/_claude/settings.json"
# rules/ のうち、この hook が issues/ のある repo へ起動時にも注入するもの
INJECTED_RULES="rules/move-report-conclusions-to-issues.md"
fails=0

if ! command -v jq >/dev/null 2>&1; then
  echo "SKIP: jq が無い環境"
  exit 77
fi

WORK="$(mktemp -d "${TMPDIR:-/tmp}/issue-rules-inject.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT
repo="$WORK/repo"
mkdir -p "$repo/src"
git -C "$repo" init -q .

ctx() { # env ... を前置できる。cwd はサブディレクトリ (repo root 以外から起動しても解決できること)
  local out
  out=$(printf '{"cwd":"%s/src"}' "$repo" | "$@" "$HOOK")
  [ -n "$out" ] || return 0
  printf '%s' "$out" | jq -r '.hookSpecificOutput.additionalContext'
}

ng() { echo "NG: $1"; fails=$((fails + 1)); }

# ② issues/ が無い repo では何も出さない
got=$(ctx env)
[ -z "$got" ] || ng "issues/ が無い repo で注入した"

# ① issues/ がある repo では規約の本文を丸ごと注入する (見出しだけでなく本文全体を比較)
mkdir -p "$repo/issues"
got=$(ctx env)
want=$(cat "$RULES")
case "$got" in
  *"$want"*) ;;
  *) ng "issues/ がある repo で規約全文が注入されていない" ;;
esac
case "$got" in "🚨 この規約は"*) ng "issue-rules.md が注入の上限を超えている (節を issue-rules.d/ へ分けるか縮める)" ;; esac

# ③ issue-rules.d/ の各ファイルを引数で渡すと全文を注入し、上限の警告は出ない
nd=0
for f in "$RULES_D"/*.md; do
  [ -f "$f" ] || continue
  nd=$((nd + 1))
  rel="issue-rules.d/$(basename "$f")"
  got=$(printf '{"cwd":"%s/src"}' "$repo" | "$HOOK" "$rel" | jq -r '.hookSpecificOutput.additionalContext')
  want=$(cat "$f")
  case "$got" in *"$want"*) ;; *) ng "$rel の全文が注入されていない" ;; esac
  case "$got" in "🚨 この規約は"*) ng "$rel が注入の上限を超えている (分けるか縮める)" ;; esac
done
[ "$nd" -ge 1 ] || ng "issue-rules.d/ に rule が 1 本も無い (移動で消えていないか)"

# ④ rules/ から注入するものは、本文 (最初の見出しから後) を全部届け、frontmatter と paths: の注記は届けない
for rel in $INJECTED_RULES; do
  f="$ROOT_DIR/_claude/$rel"
  [ -f "$f" ] || { ng "$rel が無い"; continue; }
  [ "$(sed -n 1p "$f")" = "---" ] && grep -q '^paths:' <<< "$(sed -n '2,/^---$/p' "$f")" \
    || ng "$rel に paths: の frontmatter が無い (常時読み込みになり、hook の注入と二重になる)"
  got=$(printf '{"cwd":"%s/src"}' "$repo" | "$HOOK" "$rel" | jq -r '.hookSpecificOutput.additionalContext')
  # 1 行目の前置きの後が、最初の見出しから末尾までと完全に一致する (前に漏れた行も、欠けた行も赤)
  want=$(sed -n '/^# /,$p' "$f")
  [ "$(printf '%s\n' "$got" | sed 1d)" = "$want" ] || ng "$rel の注入が本文と一致しない (frontmatter・注記が混ざったか、本文が欠けた)"
  case "$got" in "🚨 この規約は"*) ng "$rel が注入の上限を超えている (分けるか縮める)" ;; esac
done

# ④ 剥がし方の境界: frontmatter の後の空行・複数行の注記・注記の連続・CRLF でも、本文だけが届く
fx() { # $1=名前 $2=printf の書式 $3=期待する本文 (printf の書式)
  printf -- "$2" > "$WORK/$1.md"
  local got want
  got=$(ctx env ISSUE_RULES_FILE="$WORK/$1.md" | sed 1d)
  want=$(printf -- "$3")
  [ "$got" = "$want" ] || ng "fixture $1: 本文だけが届いていない: [$got]"
}
fx blank_multi '---\npaths:\n  - "a"\n---\n\n<!-- c\nc2 -->\n# T\nbody\n' '# T\nbody'
fx two_notes '---\npaths:\n  - "a"\n---\n<!-- one -->\n<!-- two -->\n# T\nbody\n' '# T\nbody'
fx crlf '---\r\npaths:\r\n  - "a"\r\n---\r\n<!-- c -->\r\n# T\r\nbody\r\n' '# T\r\nbody\r'
# 本文の中の空行と注記は落とさない
fx inner '---\npaths:\n  - "a"\n---\n# T\n\n<!-- keep -->\nbody\n' '# T\n\n<!-- keep -->\nbody'

# ③ settings.json の SessionStart に、本体 + issue-rules.d/ の各ファイルがちょうど 1 本ずつ並ぶ
wired=$(jq -r '[.hooks.SessionStart[].hooks[].command | select(test("issue-rules-inject\\.sh"))
               | sub(".*issue-rules-inject\\.sh ?"; "")] | sort | .[]' "$SETTINGS")
expect=$( { echo ""; for f in "$RULES_D"/*.md; do [ -f "$f" ] && echo "issue-rules.d/$(basename "$f")"; done
            for rel in $INJECTED_RULES; do echo "$rel"; done; } | sort)
[ "$wired" = "$expect" ] || ng "settings.json の配線と issue-rules.d/ + INJECTED_RULES が食い違う: wired=[$wired] expect=[$expect]"

# 上限を超えたら、警告を先頭に置く (打ち切られるのは末尾)
got=$(ctx env ISSUE_RULES_INJECT_MAX=10)
case "$got" in
  "🚨 この規約は"*"上限"*) ;;
  *) ng "上限を超えたのに先頭に警告が出ない: [$(printf '%s' "$got" | head -1)]" ;;
esac

# 規約ファイルを読めないときは黙らずに警告する
got=$(ctx env ISSUE_RULES_FILE="$WORK/missing.md")
case "$got" in
  *"読めなかった"*) ;;
  *) ng "規約ファイルを読めないのに警告が出ない: [$got]" ;;
esac

# 入れ子 1 段 (<root>/macOS/issues/ のような形) でも注入する
rm -rf "$repo/issues"; mkdir -p "$repo/macOS/issues"
got=$(ctx env)
[ -n "$got" ] || ng "入れ子の <root>/*/issues で注入しない"

if [ "$fails" -eq 0 ]; then echo "OK: issue-rules-inject (issue-rules.d $nd 本を含む)"; else exit 1; fi
