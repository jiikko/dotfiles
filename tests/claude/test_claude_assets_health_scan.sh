#!/usr/bin/env bash
# _claude/skills/claude-assets-health/scan.py (rule・skill・CLAUDE.md の機械の候補を出す) の契約を fixture の repo で固定する。
#
# 守るもの: 在るパス・rule のファイル名・issue 番号は候補に出さない / 無いものは出す (コードスパンの 2 語目・字下げした fence と ~~~ の fence・
# 相対リンク・skill の下の dir の補助ファイルも) / ~/.claude/ は repo の _claude/ だけで解決する (実際の ~/.claude にだけ在るものは出す) /
# issue 番号の欠番と最大番号より上を分ける / 別の repo の文脈の issue 番号は出さない / 発火語の同じ語・含む組と「」の語が無い skill を出す /
# prompt.md を持つケースの無い skill を出す / 対象の群が空なら rc=2 /
# 参照を 1 件も解決できない群か種類があれば rc=2 (抽出が空振りして「候補 0 件」の緑に見えるのを止める)。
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
  : > "$R/issues/0414-bug-y.md"
  mkdir -p "$R/_claude/skill-evals/alpha/fires" "$R/_claude/skill-evals/beta" "$R/docs" "$R/_claude/skills/alpha/_common" \
    "$R/_claude/skills/gamma" "$WORK/home/.claude/rules"
  : > "$R/_claude/skill-evals/alpha/fires/prompt.md"
  : > "$R/_claude/skill-evals/beta/.DS_Store"
  : > "$WORK/home/.claude/rules/only_home.md"
  : > "$R/docs/here.md"
  : > "$R/_claude/skills/alpha/_common/helper.md"
  printf '# root\n\n本体は `scripts/present.sh` を通す\n' > "$R/CLAUDE.md"
  printf '# global\n\n`_claude/rules/a.md` を読む\n' > "$R/_claude/CLAUDE.md"
  cat > "$R/_claude/rules/a.md" <<'EOF'
# a

- `scripts/present.sh` を使う。`scripts/gone.sh` は使わない
- 姉妹は `b.md`、消えたのは `ghost-rule.md`
- issue 412 で決めた。issue 413 は欠番。obaket retro 1161 の実例。Issue #2001 も見る
- `bash scripts/second_word_gone.sh` と `~/.claude/rules/b.md` と `~/.claude/rules/only_home.md`
- 相対リンクは [在る](../../docs/here.md) と [無い](../../docs/link_gone.md)

```sh
run scripts/fenced_gone.sh
```

1. 手順
   ```sh
   run scripts/indented_fence_gone.sh
   ```

~~~
run scripts/tilde_fence_gone.sh
~~~

````md
```sh
run scripts/nested_fence_gone.sh
```
````

本文の `scripts/present.sh`
EOF
  printf '```\r\nrun scripts/crlf_fence_gone.sh\r\n```\r\n' >> "$R/_claude/rules/a.md"
  printf '~~~~ 閉じ忘れの開き\n\n```\nrun scripts/after_unclosed_gone.sh\n```\n' >> "$R/_claude/rules/a.md"
  printf '# b\n\n- 🚨 **必ず** 確かめる\n' > "$R/_claude/rules/b.md"
  printf -- '---\nname: alpha\ndescription: 「差分を見直して」「alpha」で発火\n---\n\n`scripts/present.sh` と `helper.md`\n' > "$R/_claude/skills/alpha/SKILL.md"
  printf -- '---\nname: beta\ndescription: 「差分を見直して」「beta の差分を見直して」で発火\n---\n\n`scripts/present.sh`\n' > "$R/_claude/skills/beta/SKILL.md"
  printf -- '---\nname: gamma\ndescription: 鉤括弧の語が無い\n---\n\n`scripts/present.sh`\n' > "$R/_claude/skills/gamma/SKILL.md"
  mkdir -p "$R/_claude/skills/delta"
  printf -- '---\nname: delta\ndescription: 「差分を見直して」で発火\ndisable-model-invocation: true\n---\n\n`scripts/present.sh`\n' > "$R/_claude/skills/delta/SKILL.md"
  printf '\nThumbnailThumb の `bin/tt-external-gone` と `VLCMultiVideoPlayer/x/external_gone.swift`\n' >> "$R/_claude/rules/b.md"
  printf '\npro-con の `src/pro-con/in_repo_gone.go`\n' >> "$R/_claude/rules/a.md"
  printf '\nThumbnailThumb とは関係の無いこの repo の道具 `bin/far_gone.sh`\n' >> "$R/_claude/rules/a.md"
  printf '\n`pro-con/x/head_gone.go` と obaket の `~/dotfiles/bin/own_gone` と SnapTrim、`bin/comma_gone` と [obaket の手順](docs/link_ctx_gone.md)\n' >> "$R/_claude/rules/a.md"
  mkdir -p "$R/_claude/skills/epsilon"
  printf -- '---\nname: epsilon\ndescription: 「差分を見直して」で発火\n---\n\n本文の例:\n\ndisable-model-invocation: true\n' > "$R/_claude/skills/epsilon/SKILL.md"
}

# HOME を差し替え、実際の ~/.claude に在るものを repo の _claude/ に在ると読まないことを見る
run() { HOME="$WORK/home" python3 -I -B "$SCAN" --root "$@" >"$WORK/out" 2>"$WORK/err"; rc=$?; }

echo "[test-claude-assets-health-scan]"
new_repo base
run "$R"
[ "$rc" -eq 0 ] && ok "rc=0 で走り終える" || { bad "rc=$rc (stderr: $(cat "$WORK/err"))"; }
sec1=$(awk '/^## 1\./{f=1;next} /^## /{f=0} f' "$WORK/out")
grep -q 'scripts/gone.sh' <<<"$sec1" && ok "無いパスを候補に出す" || bad "無いパスが候補に無い"
grep -q 'scripts/present.sh' <<<"$sec1" && bad "在るパスを候補に出した" || ok "在るパスは候補に出さない"
grep -q 'ghost-rule.md' <<<"$sec1" && ok "無い rule のファイル名を出す" || bad "無い rule のファイル名が候補に無い"
grep -qw 'b.md' <<<"$sec1" && bad "在る rule のファイル名を出した" || ok "在る rule のファイル名は出さない"
grep -q '欠番.*issue 413' <<<"$sec1" && ok "欠番の issue 番号を欠番として出す" || bad "欠番の issue 番号が候補に無い"
grep -q 'issue 412' <<<"$sec1" && bad "在る issue 番号 (0 埋めのファイル名) を出した" || ok "在る issue 番号は出さない"
grep -q '1161' <<<"$sec1" && bad "別の repo の文脈の番号を出した" || ok "別の repo の文脈の番号は出さない"
for t in scripts/second_word_gone.sh only_home.md link_gone.md scripts/fenced_gone.sh scripts/indented_fence_gone.sh \
  scripts/tilde_fence_gone.sh scripts/nested_fence_gone.sh scripts/crlf_fence_gone.sh \
  scripts/after_unclosed_gone.sh 'Issue #2001'; do
  grep -qF "$t" <<<"$sec1" && ok "候補に出す: $t" || bad "候補に無い: $t"
done
for t in '~/.claude/rules/b.md' here.md helper.md; do
  grep -qF "$t" <<<"$sec1" && bad "在るのに候補に出した: $t" || ok "在るものは出さない: $t"
done
grep -q '最大番号より上.*Issue #2001' <<<"$sec1" && ok "最大番号より上の issue 番号を区別する" || bad "最大番号より上の区別が無い"
grep -qF '含む	「差分を見直して」⊂「beta の差分を見直して」	alpha ⊂ beta' "$WORK/out" && ok "片方の語を含む組を出す" || bad "含む組が無い"
grep -q '「」の語が無い: gamma$' "$WORK/out" && ok "「」の語が無い skill を出す" || bad "「」の語が無い skill が出ない"
grep -q '同じ語.*「差分を見直して」.*alpha, beta' "$WORK/out" && ok "2 つの skill の発火語の重なりを出す" || bad "発火語の重なりが無い"
grep -q 'delta' <<<"$(awk '/^## 3\./{f=1;next} /^## /{f=0} f' "$WORK/out")" && bad "disable-model-invocation の skill を発火語の重なりに出した" || ok "disable-model-invocation の skill は発火語の重なりに出さない"
for t in bin/tt-external-gone VLCMultiVideoPlayer/x/external_gone.swift; do
  grep -qF "$t" <<<"$sec1" && bad "別の repo のパスを候補に出した: $t" || ok "別の repo のパスは出さない: $t"
done
grep -qF 'src/pro-con/in_repo_gone.go' <<<"$sec1" && ok "repo の中にもある名前 (pro-con) の後の古いパスは出す" || bad "pro-con の後の古いパスを隠した"
for t in bin/far_gone.sh pro-con/x/head_gone.go '~/dotfiles/bin/own_gone' bin/comma_gone docs/link_ctx_gone.md; do
  grep -qF "$t" <<<"$sec1" && ok "この repo の古いパスは別の repo の名前の近くでも出す: $t" || bad "この repo の古いパスを隠した: $t"
done
grep -q 'epsilon' <<<"$(awk '/^## 3\./{f=1;next} /^## /{f=0} f' "$WORK/out")" && ok "本文に disable-model-invocation と書いた skill は発火語の重なりに出す" || bad "本文の disable-model-invocation で skill を外した"
sec4=$(awk '/^## 4\./{f=1;next} /^$/{f=0} f' "$WORK/out")
[ "$sec4" = "$(printf 'beta\ndelta\nepsilon\ngamma')" ] && ok "prompt.md のケースが無い skill だけを出す (prompt.md の無い dir を含む)" || bad "eval なしの節が想定と違う: [$sec4]"
grep -q '_claude/rules/b.md' "$WORK/out" && ok "強調の密度に rule を並べる" || bad "強調の密度に rule が無い"

new_repo empty_skills
rm -rf "$R/_claude/skills"
run "$R"
[ "$rc" -eq 2 ] && grep -q 'skills が空' "$WORK/err" && ok "対象の群が空なら rc=2" || bad "skills が空なのに rc=$rc"

new_repo none_resolved
printf -- '---\nname: alpha\ndescription: x\n---\n\n`scripts/gone.sh`\n' > "$R/_claude/skills/alpha/SKILL.md"
printf -- '---\nname: beta\ndescription: x\n---\n\n参照なし\n' > "$R/_claude/skills/beta/SKILL.md"
rm -r "$R/_claude/skills/gamma" "$R/_claude/skills/delta" "$R/_claude/skills/epsilon"
run "$R"
[ "$rc" -eq 2 ] && grep -q '群 skills で参照を 1 件も解決できなかった' "$WORK/err" && ok "解決 0 件の群があれば rc=2" || bad "解決 0 件なのに rc=$rc"

new_repo no_rule_name_resolved
sed -i '' 's/`b.md`/`gone-b.md`/' "$R/_claude/rules/a.md"
printf -- '---\nname: alpha\ndescription: x\n---\n\n`scripts/present.sh`\n' > "$R/_claude/skills/alpha/SKILL.md"
run "$R"
[ "$rc" -eq 2 ] && grep -q '種類 rule のファイル名 を 1 件も解決できなかった' "$WORK/err" && ok "解決 0 件の種類があれば rc=2" || bad "rule 名の解決 0 件なのに rc=$rc"

# _claude/ の無い repo (dotfiles 以外)。HOME の ~/.claude は、同じセッションに一緒に載る個人用の層
plain_repo() {
  R="$WORK/$1"
  mkdir -p "$R/.claude/rules/sub" "$R/.claude/skills/own" "$R/backend/app" "$WORK/home/.claude/skills/personal" \
    "$WORK/home/.claude/skills/personal2" "$WORK/home/dotfiles/bin"
  git -c init.defaultBranch=main init -q "$R"
  : > "$R/backend/app/present.go"
  : > "$WORK/home/dotfiles/bin/home_tool"
  printf '# p\n\n`app/present.go` と `app/gone.go` と `pp/present.go` と `~/.claude/rules/only_home.md` と `~/.claude/rules/home_gone.md` と `~/dotfiles/bin/home_tool`\n' > "$R/CLAUDE.md"
  printf '# local\n\n`scripts/local_gone.sh`\n' > "$R/CLAUDE.local.md"
  printf '# r\n\n`scripts/rule_gone.sh`\n' > "$R/.claude/rules/sub/r.md"
  printf -- '---\nname: own\ndescription: 「差分を見て」で発火\n---\n\n本文\n' > "$R/.claude/skills/own/SKILL.md"
  printf -- '---\nname: personal\ndescription: 「差分を見て」で発火\n---\n' > "$WORK/home/.claude/skills/personal/SKILL.md"
  printf -- '---\nname: personal2\ndescription: 「差分を見て」で発火\n---\n' > "$WORK/home/.claude/skills/personal2/SKILL.md"
}
plain_repo plain
# 消したがまだ index に残るファイル
: > "$R/backend/app/deleted.go"; git -C "$R" add backend/app/deleted.go; rm "$R/backend/app/deleted.go"
printf '\n`app/deleted.go`\n' >> "$R/CLAUDE.md"
run "$R"
[ "$rc" -eq 0 ] && ok "_claude/ の無い repo も rc=0 で走り終える" || bad "_claude/ の無い repo で rc=$rc (stderr: $(cat "$WORK/err"))"
sec1=$(awk '/^## 1\./{f=1;next} /^## /{f=0} f' "$WORK/out")
for t in app/gone.go pp/present.go app/deleted.go '~/.claude/rules/home_gone.md' scripts/local_gone.sh scripts/rule_gone.sh; do
  grep -qF "	$t" <<<"$sec1" && ok "_claude/ の無い repo で候補に出す: $t" || bad "_claude/ の無い repo で候補に無い: $t"
done
for t in app/present.go '~/.claude/rules/only_home.md' '~/dotfiles/bin/home_tool'; do
  grep -qF "	$t" <<<"$sec1" && bad "_claude/ の無い repo で、在るのに候補に出した: $t" || ok "_claude/ の無い repo で、在るものは出さない: $t"
done
grep -q '^⚠ 群 rules: 照合した 1 件' <<<"$sec1" && ok "_claude/ の無い repo の解決 0 件は ⚠ で出す" || bad "解決 0 件の ⚠ が無い"
sec3=$(awk '/^## 3\./{f=1;next} /^## /{f=0} f' "$WORK/out")
grep -q '同じ語.*own, personal$' <<<"$sec3" && ok "個人用の skill との発火語の重なりを出す" || bad "個人用の skill との重なりが無い"
grep -q 'personal, personal2' <<<"$sec3" && bad "個人用の skill どうしの重なりを出した" || ok "個人用の skill どうしの重なりは出さない"

grep -q "^# 配置: _claude/ の無い repo。.*/${WORK##*/}/home/.claude (skill 2 本)" "$WORK/out" && ok "見た配置と個人用の層の場所を出す" || bad "配置の行が無い"

# 個人用の層を、直した後の木から読む
T="$WORK/personal_tree"
mkdir -p "$T/_claude/rules" "$T/_claude/skills/personal" "$T/bin"
: > "$T/_claude/rules/home_gone.md"
printf -- '---\nname: personal\ndescription: 「別の語」で発火\n---\n' > "$T/_claude/skills/personal/SKILL.md"
run "$R" --personal "$T"
sec1=$(awk '/^## 1\./{f=1;next} /^## /{f=0} f' "$WORK/out")
[ "$rc" -eq 0 ] && ok "--personal を受ける" || bad "--personal で rc=$rc (stderr: $(cat "$WORK/err"))"
for t in '~/.claude/rules/only_home.md' '~/dotfiles/bin/home_tool'; do
  grep -qF "	$t" <<<"$sec1" && ok "--personal の木で消えたものは候補に出す: $t" || bad "--personal の木で消えたものが候補に無い: $t"
done
grep -qF '	~/.claude/rules/home_gone.md' <<<"$sec1" && bad "--personal の木に在るものを候補に出した" || ok "--personal の木に在るものは出さない"
grep -q '同じ語.*own, personal$' "$WORK/out" && bad "--personal なのに HOME の skill と比べた" || ok "--personal の木の skill と比べる"
run "$R" --personal "$WORK/home"
[ "$rc" -eq 2 ] && ok "_claude/ の無い木を --personal に渡すと rc=2" || bad "_claude/ の無い --personal で rc=$rc"

rm -rf "$R/.git"
GIT_CEILING_DIRECTORIES="$WORK" run "$R"
[ "$rc" -eq 0 ] && grep -q '^⚠ git の repo でない' "$WORK/out" && ok "git の repo でない dir は ⚠ を出して続ける" || bad "git の repo でない dir で rc=$rc か ⚠ が無い"

mkdir -p "$WORK/no_assets"
run "$WORK/no_assets"
[ "$rc" -eq 2 ] && grep -q 'どれも無い' "$WORK/err" && ok "指示の文が 1 つも無い dir は rc=2" || bad "指示の文が無いのに rc=$rc"

run "relative/path"
[ "$rc" -eq 2 ] && ok "相対パスの --root は rc=2" || bad "相対パスで rc=$rc"

[ "$fails" -eq 0 ] && { echo "OK"; exit 0; }
echo "FAIL: $fails 件" >&2
exit 1
