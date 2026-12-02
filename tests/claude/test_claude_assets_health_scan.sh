#!/usr/bin/env bash
# _claude/skills/claude-assets-health/scan.py (rule・skill・CLAUDE.md の機械の候補を出す) の契約を fixture の repo で固定する。
#
# 守るもの: 在るパス・rule のファイル名・issue 番号は候補に出さない / 無いものは出す / 別の repo の文脈の issue 番号は出さない /
# 2 つの skill の description に出る「」の語を重なりに出す / eval の無い skill を出す / 対象の群が空なら rc=2 /
# 参照を 1 件も解決できない群があれば rc=2 (抽出が空振りして「候補 0 件」の緑に見えるのを止める)。
# shellcheck disable=SC2016,SC2088  # バッククォートと ~ は Markdown の字で、展開させない
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SCAN="$ROOT_DIR/_claude/skills/claude-assets-health/scan.py"
fails=0
ok()  { printf '  ✓ %s\n' "$1"; }
bad() { printf '  ✗ %s\n' "$1"; fails=$((fails + 1)); }

WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-claude-assets-health-scan.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

new_repo() {
  R="$WORK/$1"
  mkdir -p "$R/_claude/rules" "$R/_claude/skills/alpha" "$R/_claude/skills/beta" "$R/_claude/skill-evals/alpha" \
    "$R/scripts" "$R/issues/done"
  : > "$R/scripts/present.sh"
  : > "$R/issues/done/0412-docs-x.md"
  : > "$R/_claude/skill-evals/alpha/case.md"
  mkdir -p "$R/_claude/skill-evals/beta" "$R/docs" "$R/_claude/skills/alpha/_common"
  : > "$R/docs/here.md"
  : > "$R/_claude/skills/alpha/_common/helper.md"
  printf '# root\n\n本体は `scripts/present.sh` を通す\n' > "$R/CLAUDE.md"
  printf '# global\n\n`_claude/rules/a.md` を読む\n' > "$R/_claude/CLAUDE.md"
  cat > "$R/_claude/rules/a.md" <<'EOF'
# a

- `scripts/present.sh` を使う。`scripts/gone.sh` は使わない
- 姉妹は `b.md`、消えたのは `ghost-rule.md`
- issue 412 で決めた。issue 977 で直す。obaket retro 1161 の実例。Issue #2001 も見る
- `bash scripts/second_word_gone.sh` と `~/.claude/rules/b.md` と `~/.claude/rules/home_gone.md`
- 相対リンクは [在る](../../docs/here.md) と [無い](../../docs/link_gone.md)

```sh
run scripts/fenced_gone.sh
```
EOF
  printf '# b\n\n- 🚨 **必ず** 確かめる\n' > "$R/_claude/rules/b.md"
  printf -- '---\nname: alpha\ndescription: 「差分を見直して」「alpha」で発火\n---\n\n`scripts/present.sh` と `helper.md`\n' > "$R/_claude/skills/alpha/SKILL.md"
  printf -- '---\nname: beta\ndescription: 「差分を見直して」「beta」で発火\n---\n\n`scripts/present.sh`\n' > "$R/_claude/skills/beta/SKILL.md"
}

run() { python3 -I "$SCAN" --root "$1" >"$WORK/out" 2>"$WORK/err"; rc=$?; }

echo "[test-claude-assets-health-scan]"
new_repo base
run "$R"
[ "$rc" -eq 0 ] && ok "rc=0 で走り終える" || { bad "rc=$rc (stderr: $(cat "$WORK/err"))"; }
sec1=$(awk '/^## 1\./{f=1;next} /^## /{f=0} f' "$WORK/out")
grep -q 'scripts/gone.sh' <<<"$sec1" && ok "無いパスを候補に出す" || bad "無いパスが候補に無い"
grep -q 'scripts/present.sh' <<<"$sec1" && bad "在るパスを候補に出した" || ok "在るパスは候補に出さない"
grep -q 'ghost-rule.md' <<<"$sec1" && ok "無い rule のファイル名を出す" || bad "無い rule のファイル名が候補に無い"
grep -qw 'b.md' <<<"$sec1" && bad "在る rule のファイル名を出した" || ok "在る rule のファイル名は出さない"
grep -q 'issue 977' <<<"$sec1" && ok "無い issue 番号を出す" || bad "無い issue 番号が候補に無い"
grep -q 'issue 412' <<<"$sec1" && bad "在る issue 番号 (0 埋めのファイル名) を出した" || ok "在る issue 番号は出さない"
grep -q '1161' <<<"$sec1" && bad "別の repo の文脈の番号を出した" || ok "別の repo の文脈の番号は出さない"
for t in scripts/second_word_gone.sh home_gone.md link_gone.md scripts/fenced_gone.sh 'Issue #2001'; do
  grep -qF "$t" <<<"$sec1" && ok "候補に出す: $t" || bad "候補に無い: $t"
done
for t in '~/.claude/rules/b.md' here.md helper.md; do
  grep -qF "$t" <<<"$sec1" && bad "在るのに候補に出した: $t" || ok "在るものは出さない: $t"
done
grep -q '最大番号より上' <<<"$sec1" && ok "最大番号より上の issue 番号を区別する" || bad "最大番号より上の区別が無い"
grep -q '同じ語.*「差分を見直して」.*alpha, beta' "$WORK/out" && ok "2 つの skill の発火語の重なりを出す" || bad "発火語の重なりが無い"
sec4=$(awk '/^## 4\./{f=1;next} /^$/{f=0} f' "$WORK/out")
[ "$sec4" = "beta" ] && ok "eval の無い skill (空の dir を含む) だけを出す" || bad "eval なしの節が想定と違う: [$sec4]"
grep -q '_claude/rules/b.md' "$WORK/out" && ok "強調の密度に rule を並べる" || bad "強調の密度に rule が無い"

new_repo empty_skills
rm -rf "$R/_claude/skills"
run "$R"
[ "$rc" -eq 2 ] && grep -q 'skills が空' "$WORK/err" && ok "対象の群が空なら rc=2" || bad "skills が空なのに rc=$rc"

new_repo none_resolved
printf -- '---\nname: alpha\ndescription: x\n---\n\n`scripts/gone.sh`\n' > "$R/_claude/skills/alpha/SKILL.md"
printf -- '---\nname: beta\ndescription: x\n---\n\n参照なし\n' > "$R/_claude/skills/beta/SKILL.md"
run "$R"
[ "$rc" -eq 2 ] && grep -q '群 skills で参照を 1 件も解決できなかった' "$WORK/err" && ok "解決 0 件の群があれば rc=2" || bad "解決 0 件なのに rc=$rc"

new_repo no_rule_name_resolved
sed -i '' 's/`b.md`/`gone-b.md`/' "$R/_claude/rules/a.md"
printf -- '---\nname: alpha\ndescription: x\n---\n\n`scripts/present.sh`\n' > "$R/_claude/skills/alpha/SKILL.md"
run "$R"
[ "$rc" -eq 2 ] && grep -q '種類 rule のファイル名 を 1 件も解決できなかった' "$WORK/err" && ok "解決 0 件の種類があれば rc=2" || bad "rule 名の解決 0 件なのに rc=$rc"

run "relative/path"
[ "$rc" -eq 2 ] && ok "相対パスの --root は rc=2" || bad "相対パスで rc=$rc"

[ "$fails" -eq 0 ] && { echo "OK"; exit 0; }
echo "FAIL: $fails 件" >&2
exit 1
