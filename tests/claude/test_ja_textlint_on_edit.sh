#!/usr/bin/env bash
# _claude/hooks/ja-textlint-on-edit.sh (PostToolUse(Write / Edit): 書いた Markdown の行に出た自作の規則の指摘を知らせる) の unit テスト。
#
# なぜ: 知らせが出なくなる退行は無音 (書き込みはそのまま通る)。前からある指摘まで出す退行は、知らせが積もって読まれなくなる形で効いてくる。
# 依存が無いときに npm を走らせる退行は、編集のたびに数十秒止まる形で出る。
#
# textlint の置き場と語の一覧は、hook が起こす道具が読む。ここでは名指さないので、書かないと make test-unit がこのテストを選ばない
# test-scope: reads _claude/skills/ja-writing/textlint _claude/skills/ja-writing/words
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/ja-textlint-on-edit.sh"
# 本番の配線と同じ上限 (timeout に殺されると無出力 = 知らせが消える)
HOOK_TIMEOUT=15
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR" || exit 1
command -v jq >/dev/null 2>&1 || { echo "✗ jq が無い。hook は jq 前提なので検査できない" >&2; exit 1; }

# 配線: settings.json の PostToolUse の Write|Edit から、上と同じ上限で呼ばれていること
jq -e --argjson t "$HOOK_TIMEOUT" '.hooks.PostToolUse[] | select(.matcher == "Write|Edit") | .hooks[] | select(.command == "~/dotfiles/_claude/hooks/ja-textlint-on-edit.sh" and .timeout == $t)' \
  "$ROOT_DIR/_claude/settings.json" >/dev/null || { echo "✗ settings.json の PostToolUse(Write|Edit) に hook が無いか、上限が $HOOK_TIMEOUT 秒でない"; exit 1; }

if ! command -v npm >/dev/null; then
  echo "skipped: npm が無い (ja-textlint は初回に npm ci で textlint を入れる)"
  exit 77
fi

ok=0; fail=0
# 実パスで持つ: /var は /private/var への symlink で、textlint は cwd を実パスで持つ。論理パスのファイルは cwd の
# .textlintignore の照合から外れ、「ignore に消されない」の検査が何も確かめなくなる
TMP_ROOT=$(cd "$(mktemp -d)" && pwd -P) || exit 1; trap 'rm -rf "$TMP_ROOT"' EXIT

# 検査を終えられなかった理由の記録 (lib/ja_lint.sh の ja_lint_warn)。人の記録に混ぜず、知らせが出なかったときにここで読む
export JA_LINT_LOG="$TMP_ROOT/ja-lint.log"
why() { # $1=stdout。落ちた項目に、hook が残した理由を出す (知らせが出ていても、片方の検査だけが止められていることがある)
  if [ -s "$JA_LINT_LOG" ]; then
    echo "  hook の記録:"; sed 's/^/    /' "$JA_LINT_LOG"
  elif [ -z "$1" ]; then
    echo "  hook の記録: なし (依存やビルドが無い扱いか、hook ごと殺されたかを疑う)"
  fi
}

# hook は依存を入れないので、先に手で 1 回打って入れておく (本番も同じ: 一度手で打てば入る)
printf 'x\n' > "$TMP_ROOT/warm.md"
"$ROOT_DIR/bin/ja-textlint" "$TMP_ROOT/warm.md" >/dev/null 2>&1 || true

# 🚨 rc と stderr を捨てない: 知らせだけの hook は、どの入力でも rc=0・stderr は空でなければならない
run() { # $1=hook への入力の JSON → stdout
  local rc
  : > "$JA_LINT_LOG"
  printf '%s' "$1" | "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$HOOK" > "$TMP_ROOT/out" 2> "$TMP_ROOT/err"
  rc=$?
  if [ "$rc" -ne 0 ] || [ -s "$TMP_ROOT/err" ]; then
    printf 'HOOK-FAILED rc=%s stderr=%s\n' "$rc" "$(head -c 200 "$TMP_ROOT/err")"
    return 0
  fi
  cat "$TMP_ROOT/out"
}
edit_input() { # $1=file $2=new_string
  jq -n --arg f "$1" --arg s "$2" '{tool_name: "Edit", tool_input: {file_path: $f, old_string: "x", new_string: $s}}'
}
write_input() { # $1=file
  jq -n --arg f "$1" '{tool_name: "Write", tool_input: {file_path: $f}}'
}
# 知らせの指摘の行番号を、並べた 1 行で返す ("3 5" のように)。知らせが無ければ空
lines_of() { # $1=stdout
  printf '%s' "$1" | jq -r '.hookSpecificOutput.additionalContext' 2>/dev/null |
    sed -n 's/^\([0-9][0-9]*\):[0-9][0-9]* .*/\1/p' | tr '\n' ' ' | sed 's/ $//'
}
expect_lines() { # $1=説明 $2=stdout $3=期待する行番号の並び (空なら知らせが無いこと)
  case "$2" in HOOK-FAILED*) echo "✗ hook が rc≠0 か stderr を出した: $1: $2"; why "$2"; fail=$((fail+1)); return ;; esac
  if [ -z "$3" ]; then
    if [ -z "$2" ]; then echo "✓ ${1}"; ok=$((ok+1)); else echo "✗ ${1}: 知らせが出た: $2"; fail=$((fail+1)); fi
    return
  fi
  if ! printf '%s' "$2" | jq -e '.hookSpecificOutput.hookEventName == "PostToolUse"' >/dev/null 2>&1; then
    echo "✗ ${1}: PostToolUse の知らせになっていない: $2"; why "$2"; fail=$((fail+1)); return
  fi
  local got; got=$(lines_of "$2")
  if [ "$got" = "$3" ]; then echo "✓ ${1}"; ok=$((ok+1)); else echo "✗ ${1}: 行が「${got}」(期待「${3}」)"; why "$2"; fail=$((fail+1)); fi
}

f="$TMP_ROOT/a.md"
printf '# 試験\n\n前から黙って書いてある。\n\nここは何も無い。\n\n新しく潰す行。\n' > "$f"

expect_lines "Write はファイル全体の指摘を知らせる" "$(run "$(write_input "$f")")" "3 7"
expect_lines "Edit は書いた行だけを知らせ、前からある指摘は出さない" "$(run "$(edit_input "$f" "新しく潰す行。")")" "7"
expect_lines "Edit の書いた行に指摘が無ければ何も出さない" "$(run "$(edit_input "$f" "ここは何も無い。")")" ""
expect_lines "Edit の new_string が空 (削除だけ) なら何も出さない" "$(run "$(edit_input "$f" "")")" ""

# 複数行の new_string は、その全部の行を見る (先頭の行だけで判定しない)
expect_lines "複数行の new_string の 2 行目の指摘も知らせる" "$(run "$(edit_input "$f" "ここは何も無い。

新しく潰す行。")")" "7"

# replace_all のように同じ文が複数の場所にあれば、全部の出現を見る。日本語の前置きでも行を数え違えない (位置はコードポイント)
g="$TMP_ROOT/b.md"
printf '日本語の前置き。\n同じ行で効く。\n間の行。\n同じ行で効く。\n' > "$g"
expect_lines "同じ new_string の全部の出現の行を知らせる" "$(run "$(edit_input "$g" "同じ行で効く。")")" "2 4"

# new_string の中の書き換えていない文脈の行 (old_string にある行) の指摘は出さない
edit_ctx_input() { # $1=file $2=old_string $3=new_string
  jq -n --arg f "$1" --arg o "$2" --arg s "$3" '{tool_name: "Edit", tool_input: {file_path: $f, old_string: $o, new_string: $s}}'
}
k="$TMP_ROOT/ctx.md"
printf '一行目。\n前から黙って書いてある。\n追加で潰す行。\n' > "$k"
expect_lines "文脈の行 (old_string にある行) の指摘は出さず、足した行だけを知らせる" \
  "$(run "$(edit_ctx_input "$k" "前から黙って書いてある。" "前から黙って書いてある。
追加で潰す行。")")" "3"

# ファイルの先頭 (位置 0) に書いた行も 1 行目として数える
top="$TMP_ROOT/top.md"
printf '先頭で潰す行。\n二行目。\n' > "$top"
expect_lines "ファイルの先頭に書いた行の指摘を知らせる" "$(run "$(edit_input "$top" "先頭で潰す行。")")" "1"

# old_string にある行を写して増やした分は、書いた行として知らせる (old_string にある元の行は出さない)
cp_f="$TMP_ROOT/copy.md"
printf '黙って捨てる。\n間。\n黙って捨てる。\n' > "$cp_f"
expect_lines "old_string の行を写して増やした行を知らせる" "$(run "$(edit_ctx_input "$cp_f" "黙って捨てる。
間。" "黙って捨てる。
間。
黙って捨てる。")")" "3"

# 出現の多い短い new_string (1 字の replace_all) でも上限の内に終わる (出現ごとに先頭から改行を数え直すと、出現の数の 2 乗で伸びる)。
# 大きさは 1000 行・3000 回: 実測で hook 全体は 0.6 秒、数え直す形の jq だけで 800 行 17 秒・1200 行 55 秒
many="$TMP_ROOT/many.md"
{ for _ in $(seq 1000); do printf 'ここにあるのはの、の、の。\n'; done; printf '最後の行で潰す。\n'; } > "$many"
expect_lines "出現の多い 1 字の new_string でも上限の内に終わり、書いた行を知らせる" "$(run "$(edit_input "$many" "の")")" "1001"

# 知らせに文字列が含まれることを見る (件数の多いケース用)
expect_contains() { # $1=説明 $2=stdout $3=知らせに含むべき文字列
  case "$2" in HOOK-FAILED*) echo "✗ hook が rc≠0 か stderr を出した: $1: $2"; why "$2"; fail=$((fail+1)); return ;; esac
  if printf '%s' "$2" | jq -e --arg l "$3" '.hookSpecificOutput.additionalContext | contains($l)' >/dev/null 2>&1; then
    echo "✓ ${1}"; ok=$((ok+1))
  else
    echo "✗ ${1}: 知らせに「${3}」が無い: $(printf '%s' "$2" | head -c 200)"; why "$2"; fail=$((fail+1))
  fi
}

# 3000 行を超えるファイルは見ない
manyl="$TMP_ROOT/manyl.md"
{ printf '黙って捨てる。\n'; for _ in $(seq 4000); do printf -- '- 項目です\n'; done; } > "$manyl"
expect_lines "3000 行を超えるファイルは見ない" "$(run "$(write_input "$manyl")")" ""

# 行の多い new_string でも上限の内に終わる (行ごとに前を数え直すと、行の数の 2 乗で伸びる)。
# 1000 行にするのは、負荷の高い日でも hook の上限に余裕を残すため (普段は hook 全体で 0.6 秒)
biged="$TMP_ROOT/biged.md"
{ for n in $(seq 1000); do printf '行 %s で潰す。\n' "$n"; done; } > "$biged"
expect_contains "1000 行の new_string でも上限の内に終わり、知らせる" "$(run "$(edit_input "$biged" "$(cat "$biged")")")" "ほか 980 件"

# 同じ行の多い new_string で範囲が大きくなっても、知らせが消えない (範囲を引数で渡すと argument list too long で jq が起動できない)。
# 「黙って捨てる。」には ja-writing lint (metaphor_verb) も当たるが、textlint と同じ行には重ねないので知らせは 1000 件
same="$TMP_ROOT/same.md"
{ for _ in $(seq 1000); do printf '黙って捨てる。\n'; done; } > "$same"
block=$(for _ in $(seq 500); do printf '黙って捨てる。\n'; done)
expect_contains "同じ行の多い new_string でも知らせる" "$(run "$(edit_input "$same" "$block")")" "ほか 980 件"

# 行の区切りを textlint に揃える: 行の中の U+2028 (LS)・U+2029 (PS) で textlint は行を分けない。hook が分けると行の番号が食い違って知らせが消える
# 区切りの字は書いた行より前に置く (書いた行の中に置くと、hook が分けても分けなくても当たる行が書いた行に入り、違いが出ない)
ls_f="$TMP_ROOT/ls.md"
printf '一行目。\n前置き\xe2\x80\xa8後ろ。\n黙って捨てる。\n' > "$ls_f"
expect_lines "U+2028 を含む行より後ろの行も正しい行で知らせる" "$(run "$(edit_input "$ls_f" "黙って捨てる。")")" "3"
ps_f="$TMP_ROOT/ps.md"
printf '一行目。\n前置き\xe2\x80\xa9後ろ。\n黙って捨てる。\n' > "$ps_f"
expect_lines "U+2029 を含む行より後ろの行も正しい行で知らせる" "$(run "$(edit_input "$ps_f" "黙って捨てる。")")" "3"

# CR だけで改行したファイルでも、textlint と同じ行の番号で知らせる
cr_f="$TMP_ROOT/cr.md"
printf '一。\r二。\r黙って捨てる。\r' > "$cr_f"
expect_lines "CR だけで改行したファイルでも正しい行で知らせる" "$(run "$(edit_input "$cr_f" "黙って捨てる。")")" "3"

# 読めないファイルでは何も出さず、stderr にも出さない
ro="$TMP_ROOT/ro.md"
printf '黙って捨てる。\n' > "$ro"
chmod 000 "$ro"
expect_lines "読めないファイルは見ず、stderr にも出さない" "$(run "$(write_input "$ro")")" ""
chmod 600 "$ro"

# new_string が改行で終わっても、次の行 (書いていない行) は見ない
m="$TMP_ROOT/nl.md"
printf '足した行。\n前から黙って書いてある。\n' > "$m"
expect_lines "new_string の末尾の改行で、次の行の指摘を出さない" "$(run "$(edit_input "$m" "足した行。
")")" ""

# CRLF のファイルでも、LF で届く複数行の new_string の位置を見つける
c="$TMP_ROOT/crlf.md"
printf '前置き\r\nここは何も無い。\r\n新しく潰す行。\r\n' > "$c"
expect_lines "CRLF のファイルで複数行の Edit の指摘を知らせる" "$(run "$(edit_input "$c" "ここは何も無い。
新しく潰す行。")")" "3"

# session の cwd の .textlintignore で知らせを消さない
ig="$TMP_ROOT/ig"
mkdir -p "$ig"
printf '*.md\n' > "$ig/.textlintignore"
printf '黙って捨てる。\n' > "$ig/x.md"
expect_lines "cwd の .textlintignore があっても知らせる" "$(cd "$ig" && run "$(write_input "$ig/x.md")")" "1"

# 160KB を超えるファイルは見ない
big="$TMP_ROOT/big.md"
{ printf '黙って捨てる。\n'; for _ in $(seq 6000); do printf 'これは三十字ほどの、指摘の出ない普通の文の行です。\n'; done; } > "$big"
expect_lines "160KB を超えるファイルは見ない" "$(run "$(write_input "$big")")" ""

# 表示されない太字も知らせる
h="$TMP_ROOT/c.md"
printf 'ただし**「x」**と書く。\n' > "$h"
expect_lines "表示されない太字を知らせる" "$(run "$(write_input "$h")")" "1 1"

# preset の指摘 (文の長さ) は知らせない
long="$TMP_ROOT/d.md"
{ printf 'これは'; for _ in $(seq 40); do printf 'とても長い文で'; done; printf 'ある。\n'; } > "$long"
expect_lines "preset の指摘 (文の長さ) は知らせない" "$(run "$(write_input "$long")")" ""

# preset は、指摘を捨てるだけでなく走らせない (走らせると、形によっては時間の上限で止められて知らせが消える。lib/ja_lint.sh の冒頭)
printf '\nただし**「x」**を黙って捨てる。\n' >> "$long"
rules_of() { jq -r '[.[].messages[].ruleId] | unique | join(" ")' "$1" 2>/dev/null; }
"$ROOT_DIR/bin/ja-textlint" -f json "$long" > "$TMP_ROOT/full.json" 2>/dev/null || true
case "$(rules_of "$TMP_ROOT/full.json")" in
  *ja-technical-writing/*) echo "✓ (対照) 手で打つ ja-textlint は、同じ文に preset の指摘を出す"; ok=$((ok+1)) ;;
  *) echo "✗ (対照) 手で打つ ja-textlint に preset の指摘が無い: $(rules_of "$TMP_ROOT/full.json")"; fail=$((fail+1)) ;;
esac
# shellcheck source=_claude/hooks/lib/ja_lint.sh
( . "$ROOT_DIR/_claude/hooks/lib/ja_lint.sh" && ja_lint_init "$ROOT_DIR" && ja_lint_textlint "$HOOK_TIMEOUT" "$TMP_ROOT/own.json" "$long" ) || true
got=$(rules_of "$TMP_ROOT/own.json")
if [ "$got" = "ja-ai-vocabulary ja-bold-not-rendered" ]; then
  echo "✓ hook が textlint に掛けるのは自作の規則だけ"; ok=$((ok+1))
else
  echo "✗ hook が textlint に掛けた規則が違う: 「${got}」"; why "$got"; fail=$((fail+1))
fi

# 無効化のコメントで囲んだ範囲は知らせない
dis="$TMP_ROOT/dis.md"
printf '黙って残す。\n\n<!-- textlint-disable ja-ai-vocabulary -->\n\n潰すの用例。\n\n<!-- textlint-enable ja-ai-vocabulary -->\n\n黙って残す。\n' > "$dis"
expect_lines "無効化のコメントで囲んだ行は知らせない" "$(run "$(write_input "$dis")")" "1 9"

# hook の設定の rules は空。上の標本の文に当たらない規則だけを足しても、preset は走って時間がかかる (指摘の有無では見分けられない)
hook_conf="$ROOT_DIR/_claude/hooks/lib/ja_textlintrc.json"
if jq -e '.rules == {}' "$hook_conf" >/dev/null 2>&1; then
  echo "✓ hook の textlint の設定の rules は空"; ok=$((ok+1))
else
  echo "✗ hook の textlint の設定 (${hook_conf#"$ROOT_DIR"/}) の rules が空でない: $(jq -c '.rules' "$hook_conf" 2>&1)"; fail=$((fail+1))
fi

# hook の設定は、rules のほかは手で打つときの設定と同じ (片方にだけ filter を足すと、知らせと手で打った結果が食い違う)
settings_but_rules() { jq -S 'del(.rules)' "$1" 2>/dev/null; }
full_rc=$(settings_but_rules "$ROOT_DIR/_claude/skills/ja-writing/textlint/textlintrc.json") || full_rc=""
hook_rc=$(settings_but_rules "$hook_conf") || hook_rc=""
if [ -n "$full_rc" ] && [ "$full_rc" = "$hook_rc" ]; then
  echo "✓ hook の textlint の設定は、rules のほかは textlintrc.json と同じ"; ok=$((ok+1))
else
  echo "✗ hook の textlint の設定 (${hook_conf#"$ROOT_DIR"/}) が、rules のほかで textlintrc.json と違う: 「${hook_rc}」と「${full_rc}」"; fail=$((fail+1))
fi

# Markdown 以外の拡張子は見ない
t="$TMP_ROOT/e.txt"
printf '黙って捨てる。\n' > "$t"
expect_lines ".txt は見ない" "$(run "$(write_input "$t")")" ""
expect_lines "相対パスは見ない" "$(run "$(write_input "e.md")")" ""
expect_lines "無いファイルは見ない" "$(run "$(write_input "$TMP_ROOT/none.md")")" ""

# 依存が入っていなければ、入れずに何も出さない (編集のたびに npm を走らせない)
empty_cache="$TMP_ROOT/cache"
mkdir -p "$empty_cache"
out=$(XDG_CACHE_HOME="$empty_cache" run "$(write_input "$f")")
expect_lines "依存が未導入なら textlint の知らせを出さない" "$out" ""
if [ -z "$(ls -A "$empty_cache")" ]; then
  echo "✓ 依存が未導入でも入れない (キャッシュの dir は空のまま)"; ok=$((ok+1))
else
  echo "✗ 依存が未導入のとき、hook が入れ始めた: $(ls -A "$empty_cache")"; fail=$((fail+1))
fi
# 未導入は、手で 1 回打つまで編集のたびに続く。記録すると、ほかの失敗の行が埋もれる
if [ ! -s "$JA_LINT_LOG" ]; then echo "✓ 依存が未導入なだけのときは記録しない"; ok=$((ok+1)); else echo "✗ 依存が未導入なだけで記録した: $(cat "$JA_LINT_LOG")"; fail=$((fail+1)); fi

# --- ja-writing lint の知らせ ---
# 知らせの ja-writing の行を「行 規則」の並びで返す ("3 slop_vocabulary 5 metaphor_verb" のように)
jw_of() { # $1=stdout
  printf '%s' "$1" | jq -r '.hookSpecificOutput.additionalContext' 2>/dev/null |
    sed -n 's/^\([0-9][0-9]*\) ja-writing \([a-z_]*\): .*/\1 \2/p' | tr '\n' ' ' | sed 's/ $//'
}
expect_jw() { # $1=説明 $2=stdout $3=期待する「行 規則」の並び (空なら ja-writing の知らせが無いこと)
  case "$2" in HOOK-FAILED*) echo "✗ hook が rc≠0 か stderr を出した: $1: $2"; why "$2"; fail=$((fail+1)); return ;; esac
  local got; got=$(jw_of "$2")
  if [ "$got" = "$3" ]; then echo "✓ ${1}"; ok=$((ok+1)); else echo "✗ ${1}: 「${got}」(期待「${3}」)"; why "$2"; fail=$((fail+1)); fi
}
# 3 行目: 定義していない組み込みの語 (土台)。5 行目: dotfiles で定義した用語 (一覧で外れる)。7 行目: 🚨 (外した規則)。9 行目: 表示されない太字 (error)
jwf="$TMP_ROOT/jw.md"
printf '# 試験\n\n土台を作る。\n\n正本とゲートを読む。\n\n🚨 止めない。\n\nただし**「拡張しやすい」は買わない**と書く。\n' > "$jwf"
# 9 行目の太字は textlint も知らせるので、ja-writing の知らせは重ねない
expect_jw "Write は ja-writing lint の残す規則の指摘を知らせ、定義した用語・外した規則・textlint と同じ行は出さない" "$(run "$(write_input "$jwf")")" \
  "3 slop_vocabulary"
expect_jw "Edit は書いた行の ja-writing lint の指摘だけを知らせる" "$(run "$(edit_input "$jwf" "🚨 止めない。")")" ""
expect_jw "Edit で書いた行に当たれば知らせる" "$(run "$(edit_input "$jwf" "土台を作る。")")" "3 slop_vocabulary"

# 書いたファイルの repo の一覧を、symlink のフォルダの中のファイルでも使う (bin/ja-textlint と同じ答え)。repo の allow.txt に「土台」を入れ、
# 知らせが出ないことを見る。symlink の置き場のパス (論理のパス) から探すと一覧が見つからず、dotfiles の一覧が渡って「土台」を知らせる
mkdir -p "$TMP_ROOT/syr/repo/.git" "$TMP_ROOT/syr/repo/.yomiyasu-words" "$TMP_ROOT/syr/repo/doc" "$TMP_ROOT/syl"
printf '土台\n' > "$TMP_ROOT/syr/repo/.yomiyasu-words/allow.txt"
ln -s "$TMP_ROOT/syr/repo/doc" "$TMP_ROOT/syl/link"
printf '# 試験\n\n土台を作る。\n' > "$TMP_ROOT/syr/repo/doc/jw.md"
expect_jw "symlink のフォルダの中のファイルにも、実体の repo の一覧を使う" "$(run "$(write_input "$TMP_ROOT/syl/link/jw.md")")" ""

# 片方の道具が使えない・時間切れのときは、もう片方の知らせだけを出す。hook を写した偽の repo で起こす (hook は自分の置き場の ../.. を repo とみなす)
# 本物を使う道具だけを名指しで link する。偽物に替える道具は link しない (link の先へ書くと本物を書き換える)
fake_repo() { # $1=置き場 $2...=link する道具 (repo の root からのパス)
  local d="$1" t
  shift
  mkdir -p "$d/_claude/hooks" "$d/bin/lib" "$d/src"
  cp "$HOOK" "$d/_claude/hooks/"; cp -R "$ROOT_DIR/_claude/hooks/lib" "$d/_claude/hooks/lib"
  for t in bin/runtimeout "$@"; do ln -s "$ROOT_DIR/$t" "$d/$t"; done
  # 本物を link していなければ、go.mod の無い空のフォルダにして、ビルドの無い状態を作る
  [ -e "$d/src/ja-writing" ] || mkdir "$d/src/ja-writing"
}
fake="$TMP_ROOT/fake"
fake_repo "$fake" bin/ja-textlint bin/lib/go_autobuild.zsh
both="$TMP_ROOT/both.md"
printf '# 試験\n\n新しい版では直っている。\n\n土台を作る。\n' > "$both"
fake_run() { # $1=偽の repo $2=hook への入力の JSON → stdout (偽の repo の hook)
  local rc
  : > "$JA_LINT_LOG"
  printf '%s' "$2" | "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$1/_claude/hooks/ja-textlint-on-edit.sh" > "$TMP_ROOT/out" 2> "$TMP_ROOT/err"
  rc=$?
  if [ "$rc" -ne 0 ] || [ -s "$TMP_ROOT/err" ]; then printf 'HOOK-FAILED rc=%s stderr=%s\n' "$rc" "$(head -c 200 "$TMP_ROOT/err")"; return 0; fi
  cat "$TMP_ROOT/out"
}
out=$(run "$(write_input "$both")")
expect_jw "(対照) 本物の repo では ja-writing の知らせが出る (3 行目の版は textlint と同じ行なので重ねない)" "$out" "5 slop_vocabulary"
expect_lines "(対照) 3 行目の版は textlint が知らせる" "$out" "3"
out=$(fake_run "$fake" "$(write_input "$both")")
expect_lines "ja-writing lint のビルドが無いときも textlint の知らせは出す" "$out" "3"
expect_jw "ja-writing lint のビルドが無いときは ja-writing の知らせを出さない" "$out" ""
if [ ! -s "$JA_LINT_LOG" ]; then echo "✓ ビルドが無いだけのときは記録しない"; ok=$((ok+1)); else echo "✗ ビルドが無いだけで記録した: $(cat "$JA_LINT_LOG")"; fail=$((fail+1)); fi
# 時間切れ: 偽の repo の go_autobuild.zsh を、終わらない go_autobuild_exec にする (hook は 1 秒で止め、textlint の知らせだけを出す)。
# PATH の zsh を偽物にしない: bin/runtimeout 自身が zsh で動くので、hook の全体が止まる
slow="$TMP_ROOT/slow"
fake_repo "$slow" bin/ja-textlint
printf 'go_autobuild_exec() { sleep 60; } # sleep-ok: stub: hook の時間の上限に止めさせる、終わらない ja-writing の代わり\n' > "$slow/bin/lib/go_autobuild.zsh"
out=$(fake_run "$slow" "$(write_input "$both")")
expect_lines "ja-writing lint が時間切れでも textlint の知らせは出す" "$out" "3"
if grep -qE '	warn	ja-writing	rc=124	[0-9]+s$' "$JA_LINT_LOG"; then echo "✓ 時間切れの理由・rc・所要を記録に残す"; ok=$((ok+1)); else echo "✗ 時間切れの記録が無い: $(cat "$JA_LINT_LOG")"; fail=$((fail+1)); fi
expect_jw "ja-writing lint が時間切れなら ja-writing の知らせを出さない" "$out" ""
# 終わらない textlint: hook は 10 秒で止め、上限 (15 秒) の内に ja-writing の知らせだけを出す
stuck="$TMP_ROOT/stuck"
fake_repo "$stuck" bin/lib/go_autobuild.zsh src/ja-writing _claude/skills
printf '#!/bin/sh\nsleep 60 # sleep-ok: stub: hook の時間の上限に止めさせる、終わらない ja-textlint の代わり\n' > "$stuck/bin/ja-textlint"
chmod +x "$stuck/bin/ja-textlint"
out=$(fake_run "$stuck" "$(write_input "$both")")
expect_jw "textlint が時間切れでも、上限の内に ja-writing の知らせは出す" "$out" "3 translated_term 5 slop_vocabulary"
if grep -qE '	warn	textlint	rc=124	[0-9]+s	cwd=/' "$JA_LINT_LOG"; then echo "✓ textlint の時間切れの理由・rc・所要・cwd を記録に残す"; ok=$((ok+1)); else echo "✗ textlint の時間切れの記録が無い: $(cat "$JA_LINT_LOG")"; fail=$((fail+1)); fi

# textlint を起動できない: cwd の .node-version が、入っていない Node や textlint の動かない古い Node を指すと、bin/ja-textlint は検査を掛けられずに終わる。
# 知らせは ja-writing の分だけになり、形は変わらない。記録が無いと、textlint の知らせが減ったことに気づけない。
# 本物の bin/ja-textlint を、落ちる偽の node で起こす (nodenv の shim が、入っていないバージョンを断るときと同じ終わり方)。
# 偽の node の標準エラーは、空の行から始め、タブを挟み、日本語で長くする。cwd も日本語の長い名前にする: 記録は 1 行 1 件・タブ区切りなので、
# 理由の欄は空でない最初の行を、タブを空白にしたものになる。cwd と理由の欄は長ければ切り、切ったときは終わりを「…」にする
# (パスが途中で切れた行を、切れていない行と読ませない)。
# 1 行は、改行を入れて 1024 バイトまで: 超えると追記が 2 回以上の書き込みに分かれ、同時に足した別の session の行が間に入る。字数で切ると、日本語では超える
nonode="$TMP_ROOT/nonode"
nonode_cwd="$nonode/$(printf 'あ%.0s' $(seq 1 60))/$(printf 'い%.0s' $(seq 1 60))"
mkdir -p "$nonode/bin" "$nonode_cwd"
node_msg="nodenv:	version 0.0.0 is not installed (fake) $(printf 'う%.0s' $(seq 1 300))"
printf '#!/bin/sh\necho >&2\nprintf "%%s\\n" "%s" >&2\nexit 1\n' "$node_msg" > "$nonode/bin/node"
chmod +x "$nonode/bin/node"
out=$(cd "$nonode_cwd" && PATH="$nonode/bin:$PATH" run "$(write_input "$both")")
got=$(lines_of "$out")
if [ -z "$got" ]; then echo "✓ textlint を起動できないときは textlint の知らせが出ない"; ok=$((ok+1)); else echo "✗ textlint を起動できないのに textlint の知らせが出た: 行「${got}」"; fail=$((fail+1)); fi
expect_jw "textlint を起動できなくても ja-writing の知らせは出す" "$out" "3 translated_term 5 slop_vocabulary"
# 欄ごとに比べる (一時フォルダのパスを正規表現に混ぜない)。先頭は時刻、5 つ目は所要、6 つ目は cwd、7 つ目は理由
rec_lines=$(wc -l < "$JA_LINT_LOG" | tr -d ' ')
rec_bytes=$(wc -c < "$JA_LINT_LOG" | tr -d ' ')
rec_fields=$(awk -F'\t' '{ print NF }' "$JA_LINT_LOG" | tr '\n' ' ')
rec_cwd=$(cut -f6 "$JA_LINT_LOG")
rec_why=$(cut -f7 "$JA_LINT_LOG")
# 理由の欄は丸ごと比べる (字の途中で切った欄を通さない)。上限の 600 バイトに入るのは、前の 46 バイトと「う」183 字と「…」まで
why_want="nodenv: version 0.0.0 is not installed (fake) $(printf 'う%.0s' $(seq 1 183))…"
if [ "$rec_lines" -eq 1 ] && [ "$rec_fields" = "7 " ] && [ "$(cut -f2-4 "$JA_LINT_LOG")" = "warn	textlint	rc=3" ] \
  && [[ "$rec_cwd" == "cwd=$nonode/ああ"*"…" ]] && [ "$rec_why" = "$why_want" ]; then
  echo "✓ textlint を起動できない理由・rc・cwd を、記録に 1 行残す (長い欄は切って「…」を付ける)"; ok=$((ok+1))
else
  echo "✗ textlint を起動できないことの記録が違う: $rec_lines 行・欄の数 ${rec_fields}: $(cat "$JA_LINT_LOG")"; fail=$((fail+1))
fi
# 切った cwd の欄は、上限 (300 バイト) の手前の字の区切りまで残す (終わりは 3 バイトの字なので、欠けるのは 2 バイトまで。どこで切れるかは一時フォルダのパスの長さで変わる)
cwd_bytes=$(printf '%s' "${rec_cwd#cwd=}" | wc -c | tr -d ' ')
if [ "$rec_bytes" -le 1024 ] && [ "$cwd_bytes" -ge 298 ] && [ "$cwd_bytes" -le 300 ]; then
  echo "✓ 日本語の長い cwd と理由でも、記録の 1 行は 1024 バイトに収まり、欄は上限の手前まで残る"; ok=$((ok+1))
else
  echo "✗ 記録の 1 行の大きさ: $rec_bytes バイト (期待 1024 以下)・cwd の欄 $cwd_bytes バイト (期待 298〜300)"; fail=$((fail+1))
fi

# 標準エラーの最初の行が長く、制御文字が多くても、記録を残す。制御文字の置き換えを行の全体に掛けると、当たりの数の 2 乗で遅くなり、
# hook ごと上限で止められて記録が残らない (下の 1MB・制御文字 10 万個の行なら、数分かかる)
ctl="$TMP_ROOT/ctl"
mkdir -p "$ctl/bin" "$ctl/proj"
awk 'BEGIN { for (i = 0; i < 100000; i++) printf "abcdefghi\001"; printf "\n" }' > "$ctl/line"
printf '#!/bin/sh\ncat "%s" >&2\nexit 1\n' "$ctl/line" > "$ctl/bin/node"
chmod +x "$ctl/bin/node"
out=$(cd "$ctl/proj" && PATH="$ctl/bin:$PATH" run "$(write_input "$both")")
expect_jw "標準エラーの最初の行が長くても ja-writing の知らせは出す" "$out" "3 translated_term 5 slop_vocabulary"
if [ "$(cut -f2-4,6 "$JA_LINT_LOG")" = "warn	textlint	rc=3	cwd=$ctl/proj" ] && [[ "$(cut -f7 "$JA_LINT_LOG")" == "abcdefghi abcdefghi "*"…" ]]; then
  echo "✓ 標準エラーの最初の行が長く、制御文字が多くても、記録を残す"; ok=$((ok+1))
else
  echo "✗ 長い行の記録が違う: $(cut -c1-300 "$JA_LINT_LOG")"; fail=$((fail+1))
fi

# textlint を起こした後の失敗: bin/ja-textlint は -f json のとき、textlint を起こす前に「…は textlint だけを掛け…」の 1 行を標準エラーへ出す。
# 理由の欄には、その行でなく、後に続く失敗の行を残す (その行を残すと、起こした後の失敗がどれも同じ理由に見える)。
# 対象を決める補助 (ja_textlint_targets.cjs) は本物の node で動かし、textlint の起動だけを落とす。本物の node は PATH を変える前に絶対パスで決める。
# cwd の名前にはタブを入れる: cwd の欄も理由の欄と同じに、タブを空白にして残す (1 行 1 件・タブ区切りの形を崩さない)
real_node=$(command -v node || true)
latefail="$TMP_ROOT/latefail"
latefail_cwd="$latefail/pro"$'\t'"j"
mkdir -p "$latefail/bin" "$latefail_cwd"
case "$real_node" in
  /*)
    printf '#!/bin/sh\ncase "$1" in */ja_textlint_targets.cjs) exec "%s" "$@" ;; esac\necho "textlint: 起動の途中で落ちた (fake)" >&2\nexit 2\n' "$real_node" > "$latefail/bin/node"
    chmod +x "$latefail/bin/node"
    out=$(cd "$latefail_cwd" && PATH="$latefail/bin:$PATH" run "$(write_input "$both")")
    expect_jw "textlint が起こした後に落ちても ja-writing の知らせは出す" "$out" "3 translated_term 5 slop_vocabulary"
    got=$(cut -f2-4,6- "$JA_LINT_LOG")
    if [ "$got" = "warn	textlint	rc=2	cwd=$latefail/pro j	textlint: 起動の途中で落ちた (fake)" ]; then
      echo "✓ textlint を起こした後の失敗は、起こす前の 1 行でなく失敗の行を記録に残す"; ok=$((ok+1))
    else
      echo "✗ textlint を起こした後の失敗の記録が違う: $(cat "$JA_LINT_LOG")"; fail=$((fail+1))
    fi
    ;;
  *) echo "✗ 前提: node の絶対パスを決められない (${real_node})"; fail=$((fail+1)) ;;
esac

# 記録の上限: 上限を超えたら、新しい方を残して上限の内へ戻す。行の数で残すと、長い行 (cwd と理由の付く textlint の行) が続いたときに上限を下回らず、
# それ以降は書くたびに全体を書き直す。残した先頭に、途中から始まる行を置かない
# 用意する行には通し番号を入れる (残ったのが新しい方の続きの行かを、行ごとに比べる)。
# 行の大きさは、残す分の切れ目が行の途中に来るように選ぶ (行の終わりに重なると、途中から始まる行が改行だけになり、それを捨てる所を確かめられない)
cap_log="$TMP_ROOT/cap.log"
cap_orig="$TMP_ROOT/cap.orig"
for i in $(seq 1 120); do printf '2027-01-01T00:00:00+0900\twarn\ttextlint\trc=3\t0s\tcwd=/%0300d\t%0280d\n' "$i" 0; done > "$cap_orig"
cap_add() { JA_LINT_LOG="$cap_log" bash -c '. "$1" && ja_lint_warn textlint 3 "$SECONDS" "cwd=/x	最後の行"' _ "$ROOT_DIR/_claude/hooks/lib/ja_lint.sh"; }
cap_last_ok() { [ "$(tail -n 1 "$cap_log" | cut -f2-4,6-)" = "warn	textlint	rc=3	cwd=/x	最後の行" ]; }
cp "$cap_orig" "$cap_log"
if [ "$(wc -c < "$cap_log")" -le 65536 ]; then echo "✗ 前提: 上限を超える記録を用意できていない ($(wc -c < "$cap_log") バイト)"; fail=$((fail+1)); fi
cap_add
cap_bytes=$(wc -c < "$cap_log" | tr -d ' ')
cap_lines=$(wc -l < "$cap_log" | tr -d ' ')
cap_cut=$(( (32768 - $(tail -n 1 "$cap_log" | wc -c)) % $(head -n 1 "$cap_orig" | wc -c) ))
if [ "$cap_cut" -lt 100 ]; then echo "✗ 前提: 残す分の切れ目が行の途中に来ていない (途中から始まる行が $cap_cut バイト)"; fail=$((fail+1)); fi
# 残るのは、新しい方の 32768 バイトから、途中で切れた先頭の行 (700 バイト未満) を除いた分。前からの行は、元の記録の終わりの続きと行ごとに一致する
if [ "$cap_bytes" -le 32768 ] && [ "$cap_bytes" -gt $((32768 - 700)) ] && cap_last_ok \
  && [ "$(sed '$d' "$cap_log")" = "$(tail -n "$((cap_lines - 1))" "$cap_orig")" ]; then
  echo "✓ 上限を超えた記録は、新しい方の 32768 バイトに収まる続きの行だけを残す"; ok=$((ok+1))
else
  echo "✗ 記録の上限: $cap_bytes バイト (期待 32068 より大きく 32768 以下)・$cap_lines 行・最初の行「$(head -n 1 "$cap_log" | cut -c1-120)」・最後の行「$(tail -n 1 "$cap_log" | cut -c1-120)」"; fail=$((fail+1))
fi
# 上限の手前の記録 (90 行) には、1 行足すだけで何も捨てない
head -n 90 "$cap_orig" > "$cap_log"
cap_add
if [ "$(wc -l < "$cap_log" | tr -d ' ')" -eq 91 ] && cap_last_ok && [ "$(sed '$d' "$cap_log")" = "$(head -n 90 "$cap_orig")" ]; then
  echo "✓ 上限の手前の記録には 1 行足すだけで、前からの行を捨てない"; ok=$((ok+1))
else
  echo "✗ 上限の手前の記録: $(wc -c < "$cap_log" | tr -d ' ') バイト・$(wc -l < "$cap_log" | tr -d ' ') 行 (期待 91 行)・最後の行「$(tail -n 1 "$cap_log" | cut -c1-120)」"; fail=$((fail+1))
fi
# 記録を書けない置き場 (無いフォルダの下) でも、rc 0 で何も出さない (hook は rc 0・標準エラーなしの約束)。
# 追記の失敗は、リダイレクトごと包まないと bash が標準エラーへ出す
warn_rc=0
JA_LINT_LOG="$TMP_ROOT/no-such-dir/x.log" bash -c '. "$1" && ja_lint_warn textlint 3 "$SECONDS" "cwd=/x	y"' _ "$ROOT_DIR/_claude/hooks/lib/ja_lint.sh" \
  > "$TMP_ROOT/warn.out" 2> "$TMP_ROOT/warn.err" || warn_rc=$?
if [ "$warn_rc" -eq 0 ] && [ ! -s "$TMP_ROOT/warn.out" ] && [ ! -s "$TMP_ROOT/warn.err" ]; then
  echo "✓ 記録を書けない置き場でも、rc 0 で何も出さない"; ok=$((ok+1))
else
  echo "✗ 記録を書けない置き場: rc=$warn_rc (期待 0) 出力「$(head -c 200 "$TMP_ROOT/warn.out" "$TMP_ROOT/warn.err")」"; fail=$((fail+1))
fi

# 依存のフォルダが壊れている (在って textlint を実行できない): 未導入と違い、手で打っても入らないので記録に残す。
# フォルダの名前は bin/ja-textlint と同じ式で作る (式がずれると「未導入」になって記録が出ず、ここが落ちる)
broken_cache="$TMP_ROOT/broken-cache"
broken_dir="$broken_cache/ja-textlint/$(shasum -a 256 "$ROOT_DIR/_claude/skills/ja-writing/textlint/package-lock.json" | cut -c1-16)"
mkdir -p "$broken_dir"
out=$(XDG_CACHE_HOME="$broken_cache" run "$(write_input "$both")")
expect_jw "依存のフォルダが壊れていても ja-writing の知らせは出す" "$out" "3 translated_term 5 slop_vocabulary"
case "$(cut -f2-4,7 "$JA_LINT_LOG")" in
  "warn	textlint	rc=3	"*"消してから打ち直す: $broken_dir") echo "✓ 依存のフォルダが壊れているときは、消すフォルダを記録に残す"; ok=$((ok+1)) ;;
  *) echo "✗ 壊れた依存のフォルダの記録が違う: $(cat "$JA_LINT_LOG")"; fail=$((fail+1)) ;;
esac
if [ -z "$(ls -A "$broken_dir")" ]; then echo "✓ 壊れた依存のフォルダには何も入れない"; ok=$((ok+1)); else echo "✗ 壊れた依存のフォルダに入れ始めた: $(ls -A "$broken_dir")"; fail=$((fail+1)); fi
# 記録の置き場を指定しないとき (本番の形) は、キャッシュの置き場の claude-ja-lint.log に残す。
# ほかのケースは JA_LINT_LOG で置き場を差し替えているので、指定しないときの置き場を通るのはここだけ。
# hook が本番で受け取る環境には XDG_CACHE_HOME が無く、置き場は ~/.cache になる。
# どちらの形でも HOME を一時フォルダにする (置き場の式が壊れたときに、人の ~/.cache の記録へ足さない)
prod_home="$TMP_ROOT/prod-home"
mkdir -p "$prod_home/.cache/ja-textlint/${broken_dir##*/}"
prod_log() { # $1=置き場の呼び名 $2=記録が残るはずのファイル $3...=env に渡す引数
  local name="$1" log="$2" prod_rc=0
  shift 2
  printf '%s' "$(write_input "$both")" | env -u JA_LINT_LOG "$@" "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$HOOK" > /dev/null 2> "$TMP_ROOT/err" || prod_rc=$?
  # textlint の行だけを比べる: 混んでいるときは ja-writing lint の時間切れの行も残り、置き場の確認と関係なく落ちる
  if [ "$prod_rc" -eq 0 ] && [ ! -s "$TMP_ROOT/err" ] && [ "$(awk -F'\t' '$3 == "textlint"' "$log" 2> /dev/null | cut -f2-4)" = "warn	textlint	rc=3" ]; then
    echo "✓ 記録の置き場を指定しないとき: ${name} に残す"; ok=$((ok+1))
  else
    echo "✗ 指定しないときの記録の置き場 (${name}): rc=$prod_rc (期待 0)・$(cat "$log" "$TMP_ROOT/err" 2>&1 | head -c 300)"; fail=$((fail+1))
  fi
}
prod_log "XDG_CACHE_HOME があれば、その下の claude-ja-lint.log" "$broken_cache/claude-ja-lint.log" XDG_CACHE_HOME="$broken_cache" HOME="$prod_home"
prod_log "XDG_CACHE_HOME が無ければ ~/.cache/claude-ja-lint.log" "$prod_home/.cache/claude-ja-lint.log" -u XDG_CACHE_HOME HOME="$prod_home"

# 両方の道具の指摘が多くても上限の内に終わり、知らせる (知らせを組む jq の所要が指摘の件数の積で伸びると、hook ごと上限で止められて何も出ない)。
# 道具は決まった出力を返す偽物にする。4 万件ずつ: 実測で hook 全体は 1 秒、件数の積で伸びる形は 1 万件ずつで 4 秒・2 万件ずつで 16 秒。
# ja-writing の指摘は 2001 行目の 1 件のほかは textlint と同じ行なので、知らせは 40001 件
dense="$TMP_ROOT/dense"
fake_repo "$dense"
jq -nc '[{messages: [range(40000) | {ruleId: "ja-ai-vocabulary", line: (. % 2000 + 1), column: 1, message: "x"}]}]' > "$dense/textlint.json"
jq -nc '{findings: [(range(40000) | . % 2000 + 1), 2001 | {rule: "metaphor_verb", line: ., message: "y。"}]}' > "$dense/ja-writing.json"
printf '#!/bin/sh\ncat "%s"\nexit 1\n' "$dense/textlint.json" > "$dense/bin/ja-textlint"
chmod +x "$dense/bin/ja-textlint"
printf 'go_autobuild_exec() { cat "%s"; }\n' "$dense/ja-writing.json" > "$dense/bin/lib/go_autobuild.zsh"
expect_contains "両方の道具の指摘が 4 万件ずつでも上限の内に終わり、知らせる" "$(fake_run "$dense" "$(write_input "$both")")" "ほか 39981 件"

echo "ja-textlint-on-edit: ok=$ok fail=$fail"
[ "$fail" -eq 0 ] || exit 1
