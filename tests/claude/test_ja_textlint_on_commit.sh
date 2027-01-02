#!/usr/bin/env bash
# _claude/hooks/ja-textlint-on-commit.sh (PostToolUse(Bash): いま作った commit のメッセージと、足した Markdown の行の避ける語を知らせる) の unit テスト。
#
# なぜ: 知らせが出なくなる退行は無音 (commit はそのまま通る)。前からある行・別の repo・古い commit で出る退行は、雑音になって読まれなくなる。
#
# textlint の置き場と語の一覧は、hook が起こす道具が読む。ここでは名指さないので、書かないと make test-unit がこのテストを選ばない
# test-scope: reads _claude/skills/ja-writing/textlint _claude/skills/ja-writing/words
#
# -e を付けない: 検査を `if` の外で落とすと、✗ を出す前にスクリプトごと終わる
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HOOK="$ROOT_DIR/_claude/hooks/ja-textlint-on-commit.sh"
# 本番の配線と同じ上限 (timeout に殺されると無出力 = 知らせが消える)
HOOK_TIMEOUT=15
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR" || exit 1
command -v jq >/dev/null 2>&1 || { echo "✗ jq が無い" >&2; exit 1; }

ok=0; fail=0
pass() { echo "✓ $1"; ok=$((ok+1)); }
ng() { echo "✗ $1"; fail=$((fail+1)); }

# commit の後に別のコマンドが落ちた Bash は PostToolUseFailure だけが走るので、両方に要る
for ev in PostToolUse PostToolUseFailure; do
  if jq -e --arg e "$ev" --argjson t "$HOOK_TIMEOUT" '.hooks[$e][] | select(.matcher == "Bash") | .hooks[] | select(.command == "~/dotfiles/_claude/hooks/ja-textlint-on-commit.sh" and .timeout == $t)' \
    "$ROOT_DIR/_claude/settings.json" >/dev/null; then pass "settings.json の $ev(Bash) に配線されている"; else ng "settings.json の $ev(Bash) に無い (timeout $HOOK_TIMEOUT)"; fi
done

if ! command -v npm >/dev/null; then
  [ "$fail" -eq 0 ] || exit 1
  echo "skipped: npm が無い (ja-textlint は初回に npm ci で textlint を入れる)"
  exit 77
fi

TMP_ROOT=$(cd "$(mktemp -d)" && pwd -P) || exit 1; trap 'rm -rf "$TMP_ROOT"' EXIT
# hook は依存を入れないので、先に手で 1 回打って入れておく (textlint は人の cache に入る。HOME を差し替える前に打つ)
printf 'x\n' > "$TMP_ROOT/warm.md"
"$ROOT_DIR/bin/ja-textlint" "$TMP_ROOT/warm.md" >/dev/null 2>&1 || true
# 印と記録は人のものに混ぜない。XDG_CACHE_HOME ごと差し替えると textlint が「入っていない」になるので、入れた分だけ link する
cache="$TMP_ROOT/cache"; mkdir -p "$cache"
ln -s "${XDG_CACHE_HOME:-$HOME/.cache}/ja-textlint" "$cache/ja-textlint"
export XDG_CACHE_HOME="$cache" JA_LINT_LOG="$TMP_ROOT/ja-lint.log"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMITTER_DATE GIT_AUTHOR_DATE

new_repo() {
  local r
  r=$(mktemp -d "$TMP_ROOT/repo.XXXXXX")
  ( cd "$r" && git init -q . && printf '# 試験\n\n前から黙って書いてある。\n\n終わり。\n' > a.md && git add -A && GIT_COMMITTER_DATE="$(date -v-10M '+%Y-%m-%dT%H:%M:%S%z')" git commit -q -m init ) >/dev/null
  printf '%s\n' "$r"
}
commit_all() { ( cd "$1" && git add -A && git commit -q --allow-empty -F - ) >/dev/null; } # メッセージは標準入力

session=0
run() { # run <cwd> <command> [event] [session] → $out
  local rc
  session=$((session + 1))
  : > "$JA_LINT_LOG"
  jq -n --arg c "$2" --arg cwd "$1" --arg e "${3:-PostToolUse}" --arg s "${4:-s$session}" \
    '{session_id:$s, cwd:$cwd, hook_event_name:$e, tool_name:"Bash", tool_input:{command:$c}}' |
    (cd "$1" && "$RUNTIMEOUT" "$HOOK_TIMEOUT" "$HOOK") > "$TMP_ROOT/out" 2> "$TMP_ROOT/err"
  rc=$?
  out=$(cat "$TMP_ROOT/out")
  # 知らせだけの hook は、どの入力でも rc=0・stderr は空
  if [ "$rc" -ne 0 ] || [ -s "$TMP_ROOT/err" ]; then ng "hook が rc=${rc}・stderr=$(head -c 200 "$TMP_ROOT/err")"; fi
}
ctx() { printf '%s' "$out" | jq -r '.hookSpecificOutput.additionalContext // ""' 2>/dev/null; }
# grep -F で照合しない: 改行を含む文字列は「どれか 1 行」の一致になり、見出しと指摘の組を確かめられない
has() { if [[ "$(ctx)" == *"$2"* ]]; then pass "$1"; else ng "$1: 「$2」が無い: $(ctx | head -c 400) $(cat "$JA_LINT_LOG")"; fi; }
hasnt() { if [[ "$(ctx)" == *"$2"* ]]; then ng "$1: 「$2」が出た: $(ctx | head -c 400)"; else pass "$1"; fi; }
quiet() { if [ -z "$out" ]; then pass "$1"; else ng "$1: 知らせが出た: $(ctx | head -c 400)"; fi; }

# --- メッセージ
r=$(new_repo)
printf '件名\n\n本文で黙って捨てる。\n' | commit_all "$r"
run "$r" "git commit -F - <<'M'"
has "メッセージの当たりを知らせる" "コミットメッセージ ($(git -C "$r" rev-parse --short=9 HEAD))"
has "メッセージの行の番号を出す" "3:4 「黙って」"
hasnt "メッセージだけの当たりでは、触っていない Markdown を出さない" "a.md"
run "$r" "git commit -F -; false" PostToolUseFailure
if printf '%s' "$out" | jq -e '.hookSpecificOutput.hookEventName == "PostToolUseFailure"' >/dev/null; then pass "失敗した Bash の commit も知らせ、イベントの名前を合わせる"; else ng "PostToolUseFailure の名前で返っていない: $out"; fi

# --- Markdown の足した行
r=$(new_repo)
python3 - "$r/a.md" <<'P'
import sys
p = sys.argv[1]
t = open(p).read().replace("終わり。\n", "ここは何も無い。\n\n足した行で潰す。\n")
open(p, "w").write(t)
P
printf '件名\n' | commit_all "$r"
run "$r" "git commit -m x" PostToolUse same
has "Bash で書いて commit した Markdown の行を知らせる" "7:"
has "ファイルの名前を出す" "a.md"
hasnt "前からある行は知らせない" "3:"
hasnt "当たりの無いメッセージの見出しを出さない" "コミットメッセージ ("
( cd "$r" && git commit -q --amend -m '直した件名' ) >/dev/null
run "$r" "git commit --amend -m x" PostToolUse same
quiet "メッセージだけを amend しても、同じ session で Markdown の同じ知らせを繰り返さない"
run "$r" "git commit --amend -m x" PostToolUse other
has "別の session では知らせる" "a.md"
( cd "$r" && git commit -q --amend -m '件名で黙って直す' ) >/dev/null
run "$r" "git commit --amend -m x" PostToolUse same
has "amend で当たりを足したメッセージは知らせる" "コミットメッセージ ("
hasnt "そのときも Markdown は繰り返さない" "a.md"

# 移動・名前・見ない dir
r=$(new_repo)
( cd "$r" && mkdir -p docs vendor/x testdata && git mv a.md "docs/日本 語.md" && printf '\n移して足した行で潰す。\n' >> "docs/日本 語.md" &&
  printf '黙って捨てる。\n' > vendor/x/v.md && printf '黙って捨てる。\n' > testdata/t.md && printf '黙って捨てる。\n' > code.txt ) >/dev/null
printf '件名\n' | commit_all "$r"
run "$r" "git commit -m x"
has "移して足した行を、日本語と空白を含むパスで知らせる" "docs/日本 語.md
7:"
hasnt "移しただけの行は知らせない" "3:"
hasnt "vendor/ の下は見ない" "v.md"
hasnt "testdata/ の下は見ない" "t.md"
hasnt "Markdown でないファイルは見ない" "code.txt"

# 最初の commit は全部の行
r=$(mktemp -d "$TMP_ROOT/repo.XXXXXX")
( cd "$r" && git init -q . && printf '黙って捨てる。\n' > first.md ); printf '件名\n' | commit_all "$r"
run "$r" "git commit -m x"
has "最初の commit の Markdown を知らせる" "first.md"

# 2 本以上: 指摘を取り違えない
r=$(new_repo)
printf 'x\n\n黙って捨てる。\n' > "$r/b1.md"; printf '既定の値。\n' > "$r/b2.md"
printf '件名\n' | commit_all "$r"
run "$r" "git commit -m x"
has "1 本目の指摘は 1 本目の名前の下に出る" "b1.md
3:1 「黙って」"
has "2 本目の指摘は 2 本目の名前の下に出る" "b2.md
1:1 「既定"

# ja-writing lint だけが拾う語 (textlint の一覧に無い)
r=$(new_repo)
printf '土台を作る。\n' > "$r/j.md"; printf '件名\n' | commit_all "$r"
run "$r" "git commit -m x"
has "ja-writing lint の指摘も知らせる" "ja-writing slop_vocabulary"

# --- 出さない場面
r=$(new_repo); other=$(new_repo)
printf '黙って捨てる\n' | commit_all "$r"
run "$r" "ls -la"; quiet "commit でないコマンドでは出さない"
run "$other" "echo commit"; quiet "commit の語があるだけでは出さない"
run "$r" "git -C $other log; git -C $TMP_ROOT commit -m x"; quiet "行き先が別の場所なら、cwd の新しい commit を出さない"
run "$other" "git -C $r commit -m x"; has "-C の行き先の commit を見る" "コミットメッセージ ("
( cd "$r" && GIT_COMMITTER_DATE="$(date -v-10M '+%Y-%m-%dT%H:%M:%S%z')" git commit -q --allow-empty -m '黙って捨てる' )
run "$r" "git commit -m x"; quiet "古い commit では出さない"
r=$(new_repo)
( cd "$r" && b=$(git symbolic-ref --short HEAD) && git checkout -q -b t && git commit -q --allow-empty -m t && git checkout -q "$b" && git commit -q --allow-empty -m m &&
  git merge -q --no-ff --no-commit t >/dev/null 2>&1; git commit -q -m '黙って合わせる' )
run "$r" "git commit -m x"; quiet "merge の commit では出さない"
( cd "$r" && git commit -q --amend -m '黙って合わせ直す' )
run "$r" "git commit --amend -m x"; quiet "merge の commit を amend しても出さない"
r=$(new_repo); printf '問題の無い件名\n' | commit_all "$r"
run "$r" "git commit -m x"; quiet "当たりが無ければ何も出さない"

# --- 1 本の Bash で続けて作った commit
r=$(new_repo)
printf '黙って一つ目\n' | commit_all "$r"; printf '黙って二つ目\n' | commit_all "$r"
run "$r" "git commit -m x && git commit -m y" PostToolUse twice
first=$(git -C "$r" rev-parse --short=9 HEAD^)
has "続けて作った 1 つ前の commit も知らせる" "コミットメッセージ ($first)"
has "最後の commit も知らせる" "コミットメッセージ ($(git -C "$r" rev-parse --short=9 HEAD))"
( cd "$r" && git commit -q --amend --allow-empty -m '黙って直した二つ目' )
run "$r" "git commit --amend -m y" PostToolUse amended
has "amend の後の commit を知らせる" "コミットメッセージ ($(git -C "$r" rev-parse --short=9 HEAD))"
if [ "$(ctx | grep -c '^コミットメッセージ (')" = 2 ]; then pass "amend の後に出る見出しは、今ある 2 本だけ (置き換えた前の commit は出さない)"; else ng "amend の後の見出しの数が違う: $(ctx)"; fi
# 後ろに rebase が続いた commit (reflog の先頭は commit ではない)
r=$(new_repo)
( cd "$r" && b=$(git symbolic-ref --short HEAD) && git checkout -q -b up && git commit -q --allow-empty -m up && git checkout -q "$b" ) >/dev/null 2>&1
printf 'x\n' > "$r/x.txt"; printf '黙って積む\n' | commit_all "$r"; git -C "$r" rebase -q up >/dev/null 2>&1
if git -C "$r" reflog -1 --format=%gs | grep '^commit' >/dev/null; then ng "前提: rebase が reflog の先頭に無い"; fi
run "$r" "git commit -m x && git pull --rebase"
has "commit の後に rebase が続いても知らせる" "コミットメッセージ ("

# --- 検査を終えられなかった中身は、同じ session の次の機会に検査し直す
fake="$TMP_ROOT/fake"; mkdir -p "$fake/bin" "$fake/src" "$fake/_claude/skills"
cp -R "$ROOT_DIR/_claude/hooks" "$fake/_claude/hooks"; cp -R "$ROOT_DIR/bin/lib" "$fake/bin/lib"
ln -s "$ROOT_DIR/bin/runtimeout" "$fake/bin/runtimeout"; ln -s "$ROOT_DIR/src/ja-writing" "$fake/src/ja-writing"
ln -s "$ROOT_DIR/_claude/skills/ja-writing" "$fake/_claude/skills/ja-writing"
stub() { printf '#!/bin/sh\n%s\n' "$1" > "$fake/bin/ja-textlint"; chmod +x "$fake/bin/ja-textlint"; }
HOOK_REAL=$HOOK; HOOK="$fake/_claude/hooks/ja-textlint-on-commit.sh"
r=$(new_repo); printf '黙って捨てる\n' | commit_all "$r"
stub 'exit 124'
run "$r" "git commit -m x" PostToolUse retry
if grep -q 'textlint	rc=124' "$JA_LINT_LOG"; then pass "時間切れを記録に残す"; else ng "時間切れが記録に無い: $(cat "$JA_LINT_LOG")"; fi
has "textlint が時間切れでも、ja-writing lint の指摘は知らせる" "1 ja-writing metaphor_verb"
stub 'echo "[{"; exit 1'
run "$r" "git commit --amend -m x" PostToolUse retry
if grep -q 'textlint-split	rc=' "$JA_LINT_LOG"; then pass "textlint の結果を読めないことを記録に残す"; else ng "textlint の結果を読めないことが記録に無い: $(cat "$JA_LINT_LOG")"; fi
stub "exec '$ROOT_DIR/bin/ja-textlint' \"\$@\""
run "$r" "git commit --amend -m x" PostToolUse retry
has "時間切れと読めない結果の後、同じ session でもう一度検査して知らせる" "「黙って」"
run "$r" "git commit --amend -m x" PostToolUse retry
quiet "検査を終えた後は繰り返さない"
# textlint を掛けられない (起動できない Node など) ときは、理由と cwd を記録し、検査を終えた扱いにする。時間切れと違い、同じ中身をもう一度掛けても
# 結果は変わらない。印を付けないと、掛けられない環境で続けて commit するたびに、手前の commit の ja-writing lint の知らせを出し直す
r=$(new_repo); printf '黙って捨てる\n' | commit_all "$r"
stub 'echo "ja-textlint: 掛けられない (fake)" >&2; exit 3'
run "$r" "git commit -m x" PostToolUse cannot
# 欄ごとに比べる (先頭は時刻、5 つ目は所要)。記録の全体を比べる: 1 回の検査で残すのは 1 行
if [ "$(cut -f2-4,6- "$JA_LINT_LOG")" = "warn	textlint	rc=3	cwd=$r	ja-textlint: 掛けられない (fake)" ]; then
  pass "textlint を掛けられない理由・rc・cwd を、記録に 1 行残す"
else
  ng "textlint を掛けられないことの記録が違う: $(cat "$JA_LINT_LOG")"
fi
has "textlint を掛けられなくても、ja-writing lint の指摘は知らせる" "1 ja-writing metaphor_verb"
stub "exec '$ROOT_DIR/bin/ja-textlint' \"\$@\""
run "$r" "git commit --amend -m x" PostToolUse cannot
quiet "textlint を掛けられずに終えた中身は、同じ session では繰り返さない"
# 検査を終えた扱いにするのは、掛けられない (rc 3) と依存が入っていない (rc 69) だけ。ほかの失敗 (textlint の異常終了など) は、時間切れと同じに
# 次の機会に検査し直す (もう一度掛ければ通りうる)
r=$(new_repo); printf '黙って捨てる\n' | commit_all "$r"
stub 'echo "textlint: 落ちた (fake)" >&2; exit 2'
run "$r" "git commit -m x" PostToolUse crashed
# textlint の行だけを比べる: 混んでいるときは ja-writing lint の時間切れの行も残る (ja-writing lint の知らせは、この後の出し直しで見る)
if [ "$(awk -F'\t' '$3 == "textlint"' "$JA_LINT_LOG" | cut -f2-4,6-)" = "warn	textlint	rc=2	cwd=$r	textlint: 落ちた (fake)" ]; then
  pass "textlint の異常終了の理由・rc・cwd を、記録に 1 行残す"
else
  ng "textlint の異常終了の記録が違う: $(cat "$JA_LINT_LOG")"
fi
stub "exec '$ROOT_DIR/bin/ja-textlint' \"\$@\""
run "$r" "git commit --amend -m x" PostToolUse crashed
has "textlint が異常終了した中身は、同じ session でもう一度検査して知らせる" "「黙って」"
# 依存が入っていないだけのときは記録せず、検査を終えた扱いにする (手で入れるまで続くので、同じ中身を commit のたびに知らせ直さない)
r=$(new_repo); printf '黙って捨てる\n' | commit_all "$r"
stub 'exit 69'
run "$r" "git commit -m x" PostToolUse absent
if [ ! -s "$JA_LINT_LOG" ]; then pass "依存が入っていないだけのときは記録しない"; else ng "依存が入っていないだけで記録した: $(cat "$JA_LINT_LOG")"; fi
has "依存が入っていなくても、ja-writing lint の指摘は知らせる" "1 ja-writing metaphor_verb"
stub "exec '$ROOT_DIR/bin/ja-textlint' \"\$@\""
run "$r" "git commit --amend -m x" PostToolUse absent
quiet "依存が入っていないだけで終えた中身は、同じ session では繰り返さない"
rm "$fake/src/ja-writing"; mkdir -p "$fake/src/ja-writing"
printf 'go_autobuild_exec() { return 134; }\n' > "$fake/bin/lib/go_autobuild.zsh"
run "$r" "git commit -m x" PostToolUse jwfail
if grep -q 'ja-writing	rc=134' "$JA_LINT_LOG"; then pass "ja-writing lint の異常終了を記録に残す"; else ng "ja-writing lint の異常終了が記録に無い: $(cat "$JA_LINT_LOG")"; fi
has "片方が異常終了しても、もう片方の指摘は知らせる" "「黙って」"
# ja-writing lint を終えられなかった中身にも、検査を終えた印を付けない (ja-writing lint が動くようになった後、同じ session でもう一度検査する)
cp "$ROOT_DIR/bin/lib/go_autobuild.zsh" "$fake/bin/lib/go_autobuild.zsh"
rmdir "$fake/src/ja-writing"; ln -s "$ROOT_DIR/src/ja-writing" "$fake/src/ja-writing"
run "$r" "git commit --amend -m x" PostToolUse jwfail
has "ja-writing lint が異常終了した中身は、同じ session でもう一度検査して知らせる" "「黙って」"
HOOK=$HOOK_REAL

# --- 大きいもの
r=$(new_repo)
for i in 1 2 3 4 5; do for _ in $(seq 12); do printf '黙って捨てる。\n\n'; done > "$r/c$i.md"; done
printf '件名\n' | commit_all "$r"
run "$r" "git commit -m x"
if [ "$(ctx | grep -c '^[0-9]*:')" = 30 ]; then pass "知らせる行は全部で 30 行まで"; else ng "知らせる行の数が 30 でない: $(ctx | grep -c '^[0-9]*:')"; fi
has "入り切らないファイルも名前と件数を出す" "c5.md
… ほか 12 件"
r=$(new_repo)
{ for _ in $(seq 3500); do echo '- 項目です'; done; echo '黙って捨てる。'; } > "$r/big.md"
printf '件名で黙って捨てる\n' | commit_all "$r"
run "$r" "git commit -m x"
has "大きすぎるファイルがあっても、メッセージは見る" "コミットメッセージ ("
hasnt "大きすぎるファイルは見ない" "big.md"
r=$(new_repo)
for i in $(seq 30); do printf '黙って捨てる %s。\n' "$i" > "$r/m$i.md"; done
printf '件名\n' | commit_all "$r"
run "$r" "git commit -m x"
has "Markdown の多い commit でも上限の内に終わり、知らせる" "m1.md"
hasnt "Markdown が 10 本を超えても、その指摘を当たりの無いメッセージの指摘と取り違えない" "コミットメッセージ ("
# ファイルごとに結果の全体を読み直すと、所要が本数と指摘の件数の積で伸びる。時間はマシンの混み具合で変わるので、読んだ回数を jq の代わりの script で数える
shim="$TMP_ROOT/shim"; mkdir -p "$shim"; reads="$TMP_ROOT/reads"; : > "$reads"
# shellcheck disable=SC2016  # 単一引用符の中は、書き出す script の変数
printf '#!/bin/sh\ncase " $* " in *"/textlint.json "*) echo x >> "%s" ;; esac\nexec "%s" "$@"\n' "$reads" "$(type -P jq)" > "$shim/jq"; chmod +x "$shim/jq"
r=$(new_repo)
for i in 1 2 3; do printf '黙って捨てる %s。\n' "$i" > "$r/s$i.md"; done
printf '件名\n' | commit_all "$r"
PATH="$shim:$PATH" run "$r" "git commit -m x"
has "jq を差し替えても、最後のファイルまで知らせる" "s3.md"
if [ "$(wc -l < "$reads" | tr -d ' ')" = 1 ]; then pass "ファイルが何本あっても、textlint の結果の全体を読むのは 1 回"; else ng "textlint の結果の全体を読んだ回数が 1 でない: $(wc -l < "$reads")"; fi

# --- 人の git の設定で差分の形が変わっても読める
r=$(new_repo)
( cd "$r" && git config diff.external /usr/bin/true && git config color.ui always && git config diff.noprefix true && printf '\n足して潰す。\n' >> a.md )
printf '件名\n' | commit_all "$r"
run "$r" "git commit -m x"
has "外部の diff・色の設定があっても足した行を読む" "7:"
r=$(new_repo)
( cd "$r" && git config diff.interHunkContext 5 && printf '# 変えた\n\n前から黙って書いてある。\n\n終わりで潰す。\n' > a.md )
printf '件名\n' | commit_all "$r"
run "$r" "git commit -m x"
has "離れた hunk をつなぐ設定があっても知らせる" "5:"
hasnt "つないだ hunk の間の、変えていない行は知らせない" "3:"
# 署名の行が log と reflog の頭に混ざるのは、署名つきの commit だけ
r=$(new_repo)
ssh-keygen -q -t ed25519 -N '' -f "$TMP_ROOT/key"
( cd "$r" && git config gpg.format ssh && git config user.signingkey "$TMP_ROOT/key.pub" && git config log.showSignature true && git commit -q -S --allow-empty -m '黙って署名する' )
case "$(git -C "$r" log -1 --format=%B 2>/dev/null)" in 黙って*) ng "前提: 署名の表示が log に混ざっていない" ;; esac
run "$r" "git commit -S -m x"
has "署名を表示する設定の、署名つきの commit も知らせる" "1:1 「黙って」"
r=$(new_repo)
printf '*.md -diff\n' > "$r/.gitattributes"; printf '\n足して潰す。\n' >> "$r/a.md"; printf '件名\n' | commit_all "$r"
run "$r" "git commit -m x"
has "差分を出さない属性の Markdown も見る" "7:"

echo "ja-textlint-on-commit: ok=$ok fail=$fail"
[ "$fail" -eq 0 ]
