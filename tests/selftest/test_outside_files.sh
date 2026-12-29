#!/usr/bin/env bash
# scripts/outside_files.py (検査の前後で、git の外に残ったファイルを名指しする) の unit テスト。
#
# なぜ: 見落としの退行は無音で、「変わったものは無い」と出たまま CI が緑になる。置き場ごとに 1 つずつ書いて、その path が出ることを確かめる。
# 本物の HOME と一時領域は見ない (置き場を全部 fixture に差し替える)。
# shellcheck disable=SC2088  # ここの ~ は道具が出す字そのもので、展開させない
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TOOL="$ROOT_DIR/scripts/outside_files.py"
# shellcheck source=tests/lib/cleanup_on_exit.sh
. "$ROOT_DIR/tests/lib/cleanup_on_exit.sh"
WORK=$(mktemp -d)
tt_cleanup_on_exit "$WORK"
unset GITHUB_ACTIONS

ok=0; fail=0
check() { # $1=説明 $2=rc (0 なら ok)
  if [ "$2" = 0 ]; then echo "✓ $1"; ok=$((ok+1)); else echo "✗ $1"; fail=$((fail+1)); fi
}

# fresh は、どの置き場にも 1 つずつファイルがある fixture を作り、前の一覧を取る
fresh() {
  F="$WORK/$1"
  mkdir -p "$F/home/.cache/old" "$F/home/.config" "$F/home/.local/share" "$F/home/Library/Caches" "$F/tmp" "$F/mktemp" "$F/private/tmux-501"
  local f
  for f in home/.cache/old/a home/.config/a home/.local/share/a home/Library/Caches/a home/.zshrc tmp/a mktemp/a private/a private/tmux-501/default; do
    echo old > "$F/$f"
  done
}
tool() { # 置き場を fixture に差し替えて道具を起こす。出力は $WORK/out、rc は RC
  RC=0
  env HOME="$F/home" TMPDIR="$F/tmp" OUTSIDE_FILES_USER_TMP="$F/mktemp" OUTSIDE_FILES_PRIVATE_TMP="$F/private" "$TOOL" "$@" > "$WORK/out" 2>&1 || RC=$?
}
before() { tool before "$F/list.json"; [ "$RC" = 0 ] || { echo "✗ 前の一覧を取れない (rc=$RC)"; cat "$WORK/out"; exit 1; }; }
after() { tool after --allow "$F/allow" "$F/list.json"; }
says() { grep -qF -- "$1" "$WORK/out"; }

expect() { # $1=説明 $2=期待の rc $3=出るはずの行 (空なら見ない) $4=置き場に加える変更
  local r=0
  fresh "case$((ok+fail))"; : > "$F/allow"; before
  eval "$4"
  after
  [ "$RC" = "$2" ] || { r=1; echo "  rc=$RC (want $2)"; }
  [ -z "$3" ] || says "$3" || { r=1; echo "  出ない: $3"; sed 's/^/  | /' "$WORK/out"; }
  check "$1" "$r"
}

expect "何も変えなければ rc=0" 0 "✓ 検査の間に、git の外で変わったものは無い" ':'
expect '~/.cache に増えたファイル' 1 "増えた: ~/.cache/old/new (4 B)" 'echo new > "$F/home/.cache/old/new"'
expect '~/.config に増えたファイル' 1 "増えた: ~/.config/new (4 B)" 'echo new > "$F/home/.config/new"'
expect '~/.local に増えたファイル' 1 "増えた: ~/.local/share/new (4 B)" 'echo new > "$F/home/.local/share/new"'
expect '~/Library に増えたファイル' 1 "増えた: ~/Library/Caches/new (4 B)" 'echo new > "$F/home/Library/Caches/new"'
expect "ホームの直下に増えたファイル" 1 "増えた: ~/.viminfo (4 B)" 'echo new > "$F/home/.viminfo"'
expect "TMPDIR の直下に増えた dir" 1 '増えた: $TMPDIR/tmp.x/' 'mkdir "$F/tmp/tmp.x"'
expect "mktemp が使う所の直下に増えた dir" 1 "/tmp.y/" 'mkdir "$F/mktemp/tmp.y"'
expect "/private/tmp の 2 段目に増えた socket" 1 "増えた: /private/tmp/tmux-501/leak" \
  'python3 -c "import os,socket,sys; os.chdir(sys.argv[1]); socket.socket(socket.AF_UNIX).bind(\"leak\")" "$F/private/tmux-501"'
expect "同じ大きさの上書き" 1 "変わった: ~/.cache/old/a (大きさは同じ 4 B)" 'echo NEW > "$F/home/.cache/old/a"'
expect "中身と更新時刻を戻した書き換え" 1 "変わった: ~/.config/a (ctime だけ)" \
  'cp -p "$F/home/.config/a" "$F/keep"; echo tmp > "$F/home/.config/a"; cp -p "$F/keep" "$F/home/.config/a"'
expect "消えたファイル" 1 "消えた: ~/.cache/old/a (4 B)" 'rm "$F/home/.cache/old/a"'
expect "丸ごと増えた dir は 1 行にまとめ、数と大きさを出す" 1 "増えた: ~/.cache/new/ (中に 2 個・8 B)" \
  'mkdir -p "$F/home/.cache/new/deep"; echo new > "$F/home/.cache/new/a"; echo new > "$F/home/.cache/new/deep/b"'
expect "空の dir だけが増えても出す" 1 "増えた: ~/.local/share/empty/" 'mkdir "$F/home/.local/share/empty"'
expect "名前の改行を、1 行で出す" 1 '増えた: ~/.cache/x\ny (4 B)' 'n=$(printf "x\ny"); echo new > "$F/home/.cache/$n"'

fresh absent; rm -r "$F/home/.config"; : > "$F/allow"; before
r=0; says "~/.config: 無い" || r=1; check "検査の前に無い置き場は「無い」と出す" "$r"
mkdir "$F/home/.config"; echo new > "$F/home/.config/new"; after
r=0; { [ "$RC" = 1 ] && says "増えた: ~/.config/new"; } || r=1; check "検査の間にできた置き場の中身も出す" "$r"

expect "在る置き場が空になったら、比べられないとして止める" 2 "~/.config は在るのに 0 個" 'rm "$F/home/.config/a"'
expect "在る置き場を読めなければ、比べられないとして止める" 2 "~/.config を読めない" 'chmod 000 "$F/home/.config"'
chmod 755 "$F/home/.config"

fresh unreadable-before; : > "$F/allow"; chmod 000 "$F/home/.config"; tool before "$F/list.json"; r=0; [ "$RC" = 2 ] || r=1
check "検査の前に読めない置き場があれば、その時点で rc=2" "$r"
chmod 755 "$F/home/.config"; after; r=0; { [ "$RC" = 2 ] && says "~/.config を読めない"; } || r=1
check "検査の前に読めなかったことを、検査の後にも止める" "$r"

fresh blind; : > "$F/allow"; mkdir "$F/home/Library/locked"; echo old > "$F/home/Library/locked/a"; before
chmod 000 "$F/home/Library/locked"; after; chmod 755 "$F/home/Library/locked"
r=0; { [ "$RC" = 0 ] && says "読めない dir 1 個"; } || r=1; check "途中の dir が読めなくなったら、消えたと読まずに数を出す" "$r"

# 書いてよいもの
allow() { # $1=説明 $2=期待の rc $3=許す行 $4=出力にあってはならない語
  local r=0
  fresh "allow$((ok+fail))"; printf '%s\n' "$3" > "$F/allow"; before
  mkdir -p "$F/home/.cache/tool/deep"; echo new > "$F/home/.cache/tool/deep/x"; echo new > "$F/home/.cache/tool/y"
  after
  [ "$RC" = "$2" ] || { r=1; echo "  rc=$RC (want $2)"; sed 's/^/  | /' "$WORK/out"; }
  if [ -n "$4" ] && says "$4"; then r=1; echo "  出ている: $4"; fi
  check "$1" "$r"
}
allow "dir を書けば、その中も許す" 0 '~/.cache/tool # 理由' '🚨'
allow "* は 1 段の中のどの名前にも当たる" 0 '~/.cache/to*/* # 理由' '🚨'
allow "* は / をまたがない" 1 $'~/.cache/*x # 理由\n~/.cache/*y # 理由' ''
allow "名前の前方だけが同じものは許さない" 1 '~/.cache/too # 理由' ''
allow "理由の無い行は、誤りとして止める" 2 '~/.cache/tool' ''
allow "コメントと空行は読み飛ばす" 1 $'# コメント\n' ''

fresh real-allow; before; tool after "$F/list.json"
r=0; [ "$RC" = 0 ] || { r=1; cat "$WORK/out"; }; check "repo の一覧 (scripts/outside_files_allow.txt) は、全部の行に理由がある" "$r"

fresh broken-list; : > "$F/allow"; echo '{' > "$F/list.json"; after; r=0; [ "$RC" = 2 ] || r=1; check "壊れた前の一覧は rc=2" "$r"
rm "$F/list.json"; after; r=0; [ "$RC" = 2 ] || r=1; check "前の一覧が無ければ rc=2" "$r"
tool; r=0; [ "$RC" = 64 ] || r=1; check "引数が無ければ rc=64" "$r"
tool --help; r=0; { [ "$RC" = 0 ] && says "終了コード"; } || r=1; check "--help は使い方と rc を出す" "$r"

echo "ok=$ok fail=$fail"
[ "$fail" = 0 ] || exit 1
tt_reached_end
