#!/usr/bin/env bash
# scripts/outside_files.py (検査の前後で、git の外に残ったファイルを名指しする) の unit テスト。
#
# なぜ: 見落としの退行は無音で、「変わったものは無い」と出たまま CI が緑になる。置き場ごとに 1 つずつ書いて、その path が出ることを確かめる。
# 本物の HOME と一時領域は見ない (置き場を全部 fixture に差し替える)。
# shellcheck disable=SC2088  # ここの ~ は道具が出す字そのもので、展開させない
set -euo pipefail
unset CDPATH
export GIT_CONFIG_GLOBAL=/dev/null # git grep の出力に、本人の color.ui などを混ぜない

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TOOL="$ROOT_DIR/scripts/outside_files.py"
# shellcheck source=tests/lib/cleanup_on_exit.sh
. "$ROOT_DIR/tests/lib/cleanup_on_exit.sh"
WORK=$(mktemp -d)
tt_cleanup_on_exit "$WORK"

ok=0; fail=0
check() { # $1=説明 $2=rc (0 なら ok)
  if [ "$2" = 0 ]; then echo "✓ $1"; ok=$((ok+1)); else echo "✗ $1"; fail=$((fail+1)); fi
}

library=(Caches "Application Support" Preferences LaunchAgents Logs)
# fresh は、どの置き場にも 1 つずつファイルがある fixture を作る
fresh() {
  F="$WORK/$1"
  mkdir -p "$F/home/.cache/old" "$F/home/.config" "$F/home/.local/share" "$F/tmp" "$F/mktemp" "$F/private/tmux-501"
  local f
  for f in home/.cache/old/a home/.config/a home/.local/share/a home/.zshrc tmp/a mktemp/a private/a private/tmux-501/default; do
    echo old > "$F/$f"
  done
  for f in "${library[@]}" Biome; do mkdir -p "$F/home/Library/$f"; echo old > "$F/home/Library/$f/a"; done
}
tool() { # 置き場を fixture に差し替えて道具を起こす。出力は $WORK/out、rc は RC
  RC=0
  # /usr/bin/python3 は、標準ライブラリの pyc を HOME の中に書く
  env PYTHONDONTWRITEBYTECODE=1 HOME="$F/home" TMPDIR="$F/tmp" OUTSIDE_FILES_USER_TMP="$F/mktemp" OUTSIDE_FILES_PRIVATE_TMP="$F/private" "$TOOL" "$@" > "$WORK/out" 2>&1 || RC=$?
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
for d in "${library[@]}"; do
  want=3; [ "$d" != LaunchAgents ] || want=1
  expect "~/Library/$d に増えたファイル" "$want" "増えた: ~/Library/$d/new (4 B)" 'echo new > "$F/home/Library/$d/new"'
done
expect '~/Library のほかの dir (常駐が書き続ける) は見ない' 0 "✓" 'echo new > "$F/home/Library/Biome/new"'
expect "ホームの直下に増えたファイル" 1 "増えた: ~/.viminfo (4 B)" 'echo new > "$F/home/.viminfo"'
expect "TMPDIR の直下に増えた dir" 3 '増えた: $TMPDIR/tmp.x/' 'mkdir "$F/tmp/tmp.x"'
expect "中を見ない深さの dir は、中の名前を少しだけ添える" 3 '増えた: $TMPDIR/tmp.x/ (中: 1・2・3・4・5 ほか 1 個)' 'mkdir "$F/tmp/tmp.x"; touch "$F"/tmp/tmp.x/{1,2,3,4,5,6}'
expect "mktemp が使う所の直下に増えた dir" 3 "/tmp.y/" 'mkdir "$F/mktemp/tmp.y"'
expect "/private/tmp の 2 段目に増えた socket" 1 "増えた: /private/tmp/tmux-501/leak" \
  'python3 -c "import os,socket,sys; os.chdir(sys.argv[1]); socket.socket(socket.AF_UNIX).bind(\"leak\")" "$F/private/tmux-501"'
expect "常駐も書く置き場と、検査しか書かない置き場の両方に増えたら、rc=1" 1 "の中は 1 個" 'mkdir "$F/tmp/tmp.x"; echo new > "$F/home/.viminfo"'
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

fresh empty-place; mv "$F/home/.config" "$F/moved"; : > "$F/allow"; before; mkdir "$F/home/.config"; after
r=0; { [ "$RC" = 1 ] && says "増えた: ~/.config/" && says "~/.config: 無い → 0 個 (増えた 0"; } || { r=1; cat "$WORK/out"; }
check "空のままできた置き場も出す" "$r"
tool before "$F/list.json"; mv "$F/home/.config" "$F/moved2"; after
r=0; { [ "$RC" = 1 ] && says "消えた: ~/.config/"; } || { r=1; cat "$WORK/out"; }; check "空の置き場が消えても出す" "$r"
fresh file-place; mv "$F/home/.config" "$F/moved"; : > "$F/allow"; before; echo new > "$F/home/.config"; after
r=0; { [ "$RC" = 1 ] && says "増えた: ~/.config (4 B)"; } || { r=1; cat "$WORK/out"; }; check "置き場と同じ名前のファイルができても出す" "$r"
expect "置き場が、中身の同じ dir への symlink に替わっても出す" 1 "増えた: ~/.config (" \
  'mv "$F/home/.config" "$F/moved"; ln -s "$F/moved" "$F/home/.config"'

expect "置き場の最後の 1 つが消えても出す" 1 "消えた: ~/.config/a (4 B)" 'rm "$F/home/.config/a"'

fresh empty-private; mv "$F/private" "$F/moved"; mkdir "$F/private"; : > "$F/allow"; before
echo new > "$F/private/leak"; after
r=0; { [ "$RC" = 1 ] && says "増えた: /private/tmp/leak (4 B)"; } || r=1; check "検査の前に空だった置き場に増えたものも出す" "$r"

fresh others; mv "$F/private" "$F/moved"; ln -s /usr/share "$F/private"; tool before "$F/list.json" # /usr/share の中は root のもの
r=0; { [ "$RC" = 0 ] && says "/private/tmp: 0 個"; } || { r=1; cat "$WORK/out"; }; check "打った人と持ち主の違うものは数えない" "$r"

fresh empty-home; mv "$F/home" "$F/moved"; mkdir "$F/home"; tool before "$F/list.json"
r=0; { [ "$RC" = 2 ] && says "ホームの直下が空か、無い"; } || r=1; check "ホームの直下が空なら、HOME の取り違えとして止める" "$r"

max=$(sed -n 's/^MAX_LINES = \([0-9]*\).*/\1/p' "$TOOL")
fresh many; : > "$F/allow"; before
(cd "$F/home/.cache/old" && seq "$((max + 3))" | sed 's/^/n/' | xargs touch); mkdir "$F/tmp/tmp.last"; after
r=0; { [ "$RC" = 1 ] && says "~/.cache のほか 3 行は出していない" && says '増えた: $TMPDIR/tmp.last/'; } || r=1
check "1 つの置き場の行が上限を超えても、ほかの置き場の名前を出す" "$r"

expect "在る置き場を読めなければ、比べられないとして止める" 2 "~/.config を読めない" 'chmod 000 "$F/home/.config"'
chmod 755 "$F/home/.config"
expect "読めない置き場とほかの変化が重なったら、名指しもして、比べられないとして止める" 2 "増えた: ~/.cache/old/new (4 B)" \
  'chmod 000 "$F/home/.config"; echo new > "$F/home/.cache/old/new"'
chmod 755 "$F/home/.config"

fresh unreadable-before; : > "$F/allow"; chmod 000 "$F/home/.config"; tool before "$F/list.json"; r=0; [ "$RC" = 2 ] || r=1
check "検査の前に読めない置き場があれば、その時点で rc=2" "$r"
chmod 755 "$F/home/.config"; after; r=0; { [ "$RC" = 2 ] && says "~/.config を読めない"; } || r=1
check "検査の前に読めなかったことを、検査の後にも止める" "$r"

fresh blind; : > "$F/allow"; mkdir "$F/home/.cache/locked"; echo old > "$F/home/.cache/locked/a"; before
chmod 000 "$F/home/.cache/locked"; after; chmod 755 "$F/home/.cache/locked"
r=0; { [ "$RC" = 0 ] && says "読めない dir 1 個"; } || r=1; check "途中の dir が読めなくなったら、消えたと読まずに数を出す" "$r"

# 書いてよいもの
allow() { # $1=説明 $2=期待の rc $3=書いてよいものの行 $4=出力にあってはならない語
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
allow "! の行は、ほかの行が許していても出す" 1 $'~/.cache/tool # 理由\n!~/.cache/tool/y # 理由' 'deep'
allow "理由の無い行は、誤りとして止める" 2 '~/.cache/tool' ''
allow "! とパスの間が空いた行は、誤りとして止める" 2 $'~/.cache/tool # 理由\n! ~/.cache/tool/y # 理由' ''
allow "コメントと空行は読み飛ばす" 1 $'# コメント\n' ''

fresh real-allow; before; tool after "$F/list.json"
r=0; [ "$RC" = 0 ] || { r=1; cat "$WORK/out"; }; check "repo の一覧 (scripts/outside_files_allow.txt) は、全部の行が決まった形で書かれている" "$r"

# repo の一覧が、テストの書いたものまで隠していないか。置き場ごとに 1 つずつ書いて、全部が名指しされることを見る
fresh real-list; before
left=()
leave() { mkdir -p "$(dirname "$F/home/$1")"; echo new > "$F/home/$1"; left+=("増えた: ~/$1 (4 B)"); }
leave .zz
for d in .cache .config .local "${library[@]/#/Library/}"; do leave "$d/zz"; done
for d in tmp mktemp private private/tmux-501; do echo new > "$F/$d/zz"; done
left+=('増えた: $TMPDIR/zz (4 B)' "増えた: $(cd "$F/mktemp" && pwd -P)/zz (4 B)" "増えた: /private/tmp/zz (4 B)" "増えた: /private/tmp/tmux-501/zz (4 B)")
leave Library/LaunchAgents/com.apple.zz.plist
leave Library/Caches/com.apple.python/zz
# defaults には HOME の差し替えが効かない。この repo の scripts が書く設定は、テストが本物を書き換えたら分かるようにしておく
r=0; n=0
while read -r _ verb domain extra; do
  n=$((n+1))
  case "$verb:$domain" in
    -*) r=1; echo "  ByHost の行が隠すか、読めない書き方: defaults $verb $domain $extra"; continue ;;
    *:-g | *:NSGlobalDomain) domain=.GlobalPreferences ;;
    *:-* | *:*[!A-Za-z0-9._-]*) r=1; echo "  domain を読めない: defaults $verb $domain"; continue ;;
  esac
  leave "Library/Preferences/$domain.plist"
done < <(git -C "$ROOT_DIR" grep -hoE 'defaults[[:space:]]+(-[^[:space:]]+[[:space:]]+)*(write|import|delete|rename)[[:space:]]+[^[:space:]]+' -- ':!*.md' ':!issues' ':!docs' ':!tests')
[ "$n" -gt 0 ] || { r=1; echo "  defaults で書く所が 1 つも見つからない (探し方が壊れている)"; }
tool after "$F/list.json"
for line in "${left[@]}"; do says "$line" || { r=1; echo "  出ない: $line"; }; done
check "repo の一覧は、どの置き場の知らない名前も、この repo が defaults で書く設定 ($n か所) も隠さない" "$r"

fresh broken-list; : > "$F/allow"; echo '{' > "$F/list.json"; after; r=0; [ "$RC" = 2 ] || r=1; check "壊れた前の一覧は rc=2" "$r"
rm "$F/list.json"; after; r=0; [ "$RC" = 2 ] || r=1; check "前の一覧が無ければ rc=2" "$r"
tool before "$F/none/list.json"; r=0; [ "$RC" = 2 ] || r=1; check "途中で落ちたら、変わったものがあるとき (1) と分けて rc=2" "$r"
tool; r=0; [ "$RC" = 64 ] || r=1; check "引数が無ければ rc=64" "$r"
tool --help; r=0; { [ "$RC" = 0 ] && says "終了コード"; } || r=1; check "--help は使い方と rc を出す" "$r"

# CI の step (.github/actions/outside-files) が、道具の rc を job の成否へ写す所
step="$WORK/step"; mkdir -p "$step/scripts"
awk '/^ *run: \|$/ { on = 1; next } on' "$ROOT_DIR/.github/actions/outside-files/action.yml" > "$step/run.sh"
printf '#!/bin/sh\nexit "$FAKE_RC"\n' > "$step/scripts/outside_files.py"; chmod +x "$step/scripts/outside_files.py"
while read -r when tool_rc want why; do
  RC=0; (cd "$step" && WHEN="$when" FAKE_RC="$tool_rc" RUNNER_TEMP="$step" bash --noprofile --norc -eo pipefail run.sh) || RC=$?
  r=0; [ "$RC" = "$want" ] || { r=1; echo "  rc=$RC (want $want)"; }
  check "CI の step: $when が $tool_rc を返したら $want ($why)" "$r"
done <<'EOF'
before 0 0 検査へ進む
before 2 0 前の一覧を取れなくても、検査は回す
before 64 64 使い方の誤りは落とす
after 0 0 変わったものが無い
after 1 1 検査しか書かない置き場に残したら落とす
after 3 0 常駐も書く置き場の中だけなら知らせるだけ
after 2 2 比べられなければ落とす
after 64 64 使い方の誤りは落とす
EOF

# CI の配線。後の step が抜けても、間に検査が無くなっても job は緑のままなので、どこで何を挟むかを固定する
(cd "$ROOT_DIR" && git grep -lF ./.github/actions/outside-files -- .github | xargs ruby -ryaml -e '
  ARGV.sort.each do |file|
    doc = YAML.safe_load(File.read(file), aliases: true)
    (doc["runs"] ? { "action" => doc["runs"] } : doc["jobs"]).each do |job, body|
      steps = (body["steps"] || []).map do |s|
        ours = s["uses"] == "./.github/actions/outside-files"
        label = ours ? s["with"]["when"] : s["name"] || s["uses"] || s["run"].lines.first.chomp
        label = [label, *%w[if continue-on-error].select { |k| s.key?(k) }.map { |k| "#{k} #{s[k]}" }].join(" ")
        ours ? "[#{label}]" : label
      end
      first, last = [:index, :rindex].map { |find| steps.public_send(find) { |s| s.start_with?("[") } }
      puts "#{file} #{job}: #{steps[first..last].join(" -> ")}" if first
    end
  end') > "$WORK/wiring" 2>&1 || echo "rc≠0" >> "$WORK/wiring"
cat > "$WORK/wiring.want" <<'EOF'
.github/actions/run-bench/action.yml action: [before] -> Bench ${{ inputs.name }} (budget check) -> Save bench stats for next run -> [after if ${{ !cancelled() }}]
.github/workflows/_go-project.yml lint: [before] -> Lint -> [after if ${{ !cancelled() }}]
.github/workflows/_go-project.yml test: [before] -> Test -> [after if ${{ !cancelled() }}]
.github/workflows/lint.yml dotfiles-lint: [before] -> Run lint suite -> [after if ${{ !cancelled() }}]
.github/workflows/src_pro-con.yml e2e: [before] -> e2e -> [after if ${{ !cancelled() }}]
.github/workflows/tests.yml dotfiles-tests: [before] -> Run dotfiles test suite (${{ matrix.group }}) -> [after if ${{ !cancelled() }}]
EOF
r=0; diff "$WORK/wiring.want" "$WORK/wiring" || r=1
check "CI の配線: 前と後の step が対で、間の検査は必ず走り、落ちたら赤になる" "$r"

echo "ok=$ok fail=$fail"
[ "$fail" = 0 ] || exit 1
tt_reached_end
