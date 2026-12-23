#!/usr/bin/env bash
# scripts/test_scope.py (変えたファイルから回すものを選ぶ) と、それを実行する scripts/test_changed.sh の入口を固定する。
# 前半は使い捨ての repo (--root) で規則を 1 つずつ、後半はこの repo の実物で、選ばれないと見逃しになる組を確かめる。
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || exit 1
SCOPE="$ROOT_DIR/scripts/test_scope.py"
TC="$ROOT_DIR/scripts/test_changed.sh"
# shellcheck source=tests/lib/cleanup_on_exit.sh
. "$ROOT_DIR/tests/lib/cleanup_on_exit.sh"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-scope.XXXXXX")" || { echo "✗ 一時 dir を作れない"; exit 1; }
tt_cleanup_on_exit "$WORK"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
fails=0
ok() { printf '  ✓ %s\n' "$1"; }
ng() { printf '  ✗ %s\n' "$1"; fails=$((fails + 1)); }
tab=$'\t'

# 選択の結果は $out に入れ、行 (種類・名前) の有無で確かめる
out=""
scope() { # scope <repo> <test_scope.py の引数>...
  local r=$1 rc=0
  shift
  out=$("$SCOPE" --tsv --root "$r" "$@" 2>&1) || rc=$?
  [ "$rc" -eq 0 ] || out="rc=$rc${tab}${out}"
}
row() { awk -F'\t' -v k="$1" -v n="$2" '$1 == k && $2 == n { f = 1 } END { exit !f }' <<<"$out"; }
count() { awk -F'\t' -v k="$1" '$1 == k { n++ } END { print n + 0 }' <<<"$out"; }
has() { # has <説明> <種類> <名前>
  if row "$2" "$3"; then ok "$1"; else ng "$1: $2 $3 が無い"; printf '%s\n' "$out" | sed 's/^/      /'; fi
}
hasnt() {
  if row "$2" "$3"; then ng "$1: $2 $3 が在る"; printf '%s\n' "$out" | sed 's/^/      /'; else ok "$1"; fi
}
no_kind() { # no_kind <説明> <種類>
  if [ "$(count "$2")" -eq 0 ]; then ok "$1"; else ng "$1: $2 の行が在る"; printf '%s\n' "$out" | sed 's/^/      /'; fi
}
why() { # why <説明> <種類> <理由に含む語>
  if awk -F'\t' -v k="$2" -v w="$3" '$1 == k && index($3, w) { f = 1 } END { exit !f }' <<<"$out"; then ok "$1"; else ng "$1: $2 の理由に「$3」が無い"; printf '%s\n' "$out" | sed 's/^/      /'; fi
}

# ---------- 使い捨ての repo ----------
F="$WORK/repo"
mkdir -p "$F"/{bin/lib,scripts,conf,ext,devtool/lib,zshlib,docs,issues,vendor/tmux-plugins/p,vendor/nvim-plugins/q,.github/workflows} \
  "$F"/src/{m1,m2,m3} "$F"/tests/{bin,tmux,nvim,issues,zshrc/a,zshrc/b,selftest,lib,misc}
t() { printf '#!/bin/sh\n%s\n' "$2" > "$F/$1"; }
: > "$F/Makefile"
: > "$F/README.md"
: > "$F/docs/guide.md"
: > "$F/issues/0001-bug-x.md"
: > "$F/vendor/tmux-plugins/p/save.sh"
: > "$F/vendor/nvim-plugins/q/init.lua"
: > "$F/bin/tool"
: > "$F/bin/orphan"
: > "$F/bin/hubbed"
: > "$F/bin/gate"
: > "$F/bin/m1run"
printf 'source "${0:A:h}/lib/go_autobuild.zsh"\ngo_autobuild_exec "${0:A:h}/../src/m1" m1run -- "$@"\n' > "$F/bin/m1run"
printf 'source "${0:A:h}/lib/go_autobuild.zsh"\ngo_autobuild_exec "${0:A:h}/../src/m2" m2run -- "$@"\n' > "$F/bin/m2run"
printf 'echo "src/m1 の一覧"\n' > "$F/scripts/m1note.sh"
printf '"$ROOT/bin/m1run" x\n' > "$F/tests/nvim/m1_helper.sh"
: > "$F/docs/read.md"
: > "$F/docs/README.md"
printf '"$ROOT/bin/tool" x\n' > "$F/scripts/wrap.sh"
printf '"$ROOT/bin/hubbed" x\n' > "$F/setup.sh"
: > "$F/scripts/boot.sh"
: > "$F/scripts/key.sh"
: > "$F/conf/a.sh"
: > "$F/conf/b.sh"
: > "$F/ext/data.txt"
: > "$F/devtool/lib/u.sh"
ln -s ../../devtool/lib/u.sh "$F/bin/lib/u.sh"
: > "$F/zshlib/deep.zsh"
: > "$F/tests/lib/helper.sh"
: > "$F/tests/zshrc/a/setup_helper.sh"
: > "$F/tests/misc/data.json"
printf "run-shell '\${D}/scripts/boot.sh'\nbind x run-shell '\${D}/scripts/key.sh'\n" > "$F/_tmux.conf"
for m in m1 m2 m3; do printf 'module %s\n' "$m" > "$F/src/$m/go.mod"; : > "$F/src/$m/main.go"; done
printf 'on:\n  push:\n    paths:\n      - src/m1/**\n      - ext/data.txt\n' > "$F/.github/workflows/src_m1.yml"
printf 'on:\n  push:\n    paths:\n      - src/m2/**\n      - src/m1/**\n' > "$F/.github/workflows/src_m2.yml"
printf 'on:\n  push:\n    paths:\n      - src/**\n' > "$F/.github/workflows/unused.yml"
printf 'on:\n  push:\n    paths:\n      - src/**\n      - .dupscan.json\n' > "$F/.github/workflows/dupscan-gate.yml"
t tests/bin/test_wrap.sh '"$ROOT/scripts/wrap.sh"'
t tests/bin/test_setup.sh 'sh "$ROOT/setup.sh"'
t tests/bin/test_gate.sh '"$ROOT/bin/gate"'
t tests/bin/test_enum.sh 'for f in "$ROOT/conf"/*.sh; do sh -n "$f"; done'
t tests/bin/test_one.sh 'sh -n "$ROOT/conf/a.sh"'
t tests/bin/test_b.sh '"$ROOT/conf/b.sh"'
t tests/bin/test_all.sh "# test-scope: always"
t tests/bin/test_reads.sh "# test-scope: reads ext docs/guide.md"
t tests/bin/test_m1.sh '"$ROOT/bin/m1run"'
t tests/bin/test_m2.sh '"$ROOT/bin/m2run"'
t tests/bin/test_m1note.sh '"$ROOT/scripts/m1note.sh"'
t tests/bin/test_m1comment.sh '# bin/m1run と src/m1 のことを書いただけ
true'
t tests/bin/test_m1path.sh '(cd "$ROOT/src/m1" && go vet ./...)'
t tests/bin/test_m1tool.sh 'go_tool_resolve M1 "$ROOT" m1/cmd/x x help'
t tests/nvim/test_via.sh '. "$D/m1_helper.sh"'
t tests/bin/test_fixture_bin.sh 'd=$(mktemp -d); mkdir -p "$d/bin"; PATH="$d/bin:$PATH" true'
t tests/bin/test_binscan.sh 'HERE=$(cd "$(dirname "$0")" && pwd)
TOP="$HERE/../.."
ls "$TOP/bin"'
t tests/bin/test_binenv.sh '. ./helper.sh
ls "$DOTFILES_DIR/bin"'
t tests/bin/test_fixture_src.sh 'd=$(mktemp -d); mkdir -p "$d/src/x"; ROOT=$d; ls "$ROOT/src"'
t tests/bin/test_srcscan.sh 'TOP=$(cd "$(dirname "$0")/../.." && pwd)
find "$TOP/src" -name "*.go"'
t tests/bin/test_srclink.sh '# test-scope: reads src/m2
TOP=$(cd "$(dirname "$0")/../.." && pwd)
ln -s "$TOP/src" "$d/src"'
t tests/bin/test_md.sh 'cat "$ROOT/docs/read.md"'
t tests/bin/test_mdcomment.sh '# docs/read.md を見よ
true'
t tests/bin/test_readme.sh 'cat "$ROOT/docs/README.md"'
t tests/bin/test_gone.sh '"$ROOT/bin/gone" x'
t tests/bin/test_key.sh '"$ROOT/scripts/key.sh"'
t tests/tmux/test_load.sh 'tmux -f "$ROOT/_tmux.conf" start'
t tests/tmux/test_other.sh 'true'
t tests/nvim/test_n.sh 'true'
t tests/issues/test_i.sh 'true'
t tests/zshrc/a/test_za.sh '. "$D/setup_helper.sh"'
t tests/zshrc/b/test_zb.sh 'true'
t tests/misc/test_misc.sh 'true'
t tests/selftest/test_self_gate.sh '"$ROOT/bin/gate"'
git -C "$F" init -q -b master
git -C "$F" add -A
git -C "$F" -c user.name=t -c user.email=t@example.com commit -q -m init || { echo "✗ fixture の commit に失敗"; exit 1; }

echo "[毎回回すもの・名指し]"
scope "$F" --paths bin/gate
has "test-lint は毎回" always test-lint
has "test-syntax は毎回" always test-syntax
has "変えた道具を名指すテスト" test tests/bin/test_gate.sh
hasnt "名指さないテストは選ばない" test tests/bin/test_wrap.sh
has "自己テストが名指す → 自己テストとして出す" selftest tests/selftest/test_self_gate.sh
has "自己テストが名指す → make test-self も要る" self "make test-self"
hasnt "自己テストを make test の側のテストに混ぜない" test tests/selftest/test_self_gate.sh
no_kind "選べたときは全部に切り替えない" full

echo "[呼ぶ道具までの 1 段]"
scope "$F" --paths bin/tool
has "変えた道具を呼ぶ道具を名指すテスト" test tests/bin/test_wrap.sh
scope "$F" --paths bin/hubbed
hasnt "setup.sh は辿らない" test tests/bin/test_setup.sh
why "辿った先が無ければ全部に切り替える" full "名指すテストが 1 本も無い: bin/hubbed"
scope "$F" --paths bin/orphan
has "名指すテストが無い道具は全部に切り替える" full "make test-full"
no_kind "切り替えたらテストの行は出さない" test
has "切り替えても毎回の target は出す" always test-lint

echo "[数え上げ・宣言]"
scope "$F" --paths conf/b.sh
has "ディレクトリを数え上げるテスト" test tests/bin/test_enum.sh
hasnt "中のファイルを 1 本だけ名指すテストは、別のファイルの変更で選ばない" test tests/bin/test_one.sh
has "always の宣言は差があれば選ぶ" test tests/bin/test_all.sh
hasnt "reads の宣言は、外のパスでは選ばない" test tests/bin/test_reads.sh
scope "$F" --paths ext/new.txt bin/gate
has "reads の宣言 (dir の下)" test tests/bin/test_reads.sh
scope "$F" --paths docs/guide.md
has "reads の宣言 (ファイル)" test tests/bin/test_reads.sh
has "文書は notest" notest docs/guide.md
no_kind "文書だけなら切り替えない" full
scope "$F" --paths extra/new.txt
hasnt "reads は前方一致で読まない" test tests/bin/test_reads.sh

echo "[ディレクトリの規則]"
scope "$F" --paths zshlib/deep.zsh
has "zshlib → tests/zshrc を丸ごと (a)" test tests/zshrc/a/test_za.sh
has "zshlib → tests/zshrc を丸ごと (b)" test tests/zshrc/b/test_zb.sh
scope "$F" --paths tests/zshrc/a/setup_helper.sh
has "tests/zshrc の helper → 別の dir のテストも" test tests/zshrc/b/test_zb.sh
scope "$F" --paths vendor/tmux-plugins/p/save.sh
has "vendor/tmux-plugins → tests/tmux" test tests/tmux/test_other.sh
hasnt "vendor/tmux-plugins で tests/nvim は選ばない" test tests/nvim/test_n.sh
scope "$F" --paths vendor/nvim-plugins/q/init.lua
has "vendor/nvim-plugins → tests/nvim" test tests/nvim/test_n.sh
scope "$F" --paths issues/0001-bug-x.md
has "issues → tests/issues" test tests/issues/test_i.sh
scope "$F" --paths scripts/boot.sh
has "_tmux.conf が読み込みのときに起こす script → tests/tmux" test tests/tmux/test_other.sh
scope "$F" --paths scripts/key.sh
hasnt "bind の中の script は読み込みのときに起きない" test tests/tmux/test_other.sh
has "bind の中の script は名指しで選ぶ" test tests/bin/test_key.sh
scope "$F" --paths _tmux.conf
has "_tmux.conf → tests/tmux" test tests/tmux/test_other.sh

echo "[テストと tests/ の下]"
scope "$F" --paths tests/bin/test_one.sh
has "変えたテスト自身" test tests/bin/test_one.sh
hasnt "同じ dir の他のテストは選ばない" test tests/bin/test_gate.sh
scope "$F" --paths tests/misc/data.json
has "名指すテストの無い tests/ のファイルは、同じ dir を丸ごと" test tests/misc/test_misc.sh
scope "$F" --paths tests/selftest/test_self_gate.sh
has "変えた自己テスト" selftest tests/selftest/test_self_gate.sh
has "自己テストを変えたら make test-self" self "make test-self"
no_kind "自己テストだけなら切り替えない" full

echo "[削除]"
scope "$F" --paths docs/gone.md
has "無いパスは削除として tests/issues を選ぶ" test tests/issues/test_i.sh
scope "$F" --paths bin/gone
has "消した道具を名指すテスト" test tests/bin/test_gone.sh
no_kind "消した道具を名指すテストがあれば切り替えない" full
scope "$F" --paths bin/vanished
why "消した道具を名指すテストが無ければ切り替える" full "名指すテストが 1 本も無い: bin/vanished"

echo "[文書を読むテスト]"
scope "$F" --paths docs/read.md
has "文書を root からのパスで読むテスト" test tests/bin/test_md.sh
hasnt "コメントで名指すだけのテストは選ばない" test tests/bin/test_mdcomment.sh
no_kind "読むテストがある文書は notest にしない" notest
scope "$F" --paths README.md
hasnt "別の dir の同名の文書を読むテストは選ばない" test tests/bin/test_readme.sh
scope "$F" --paths docs/README.md
has "dir つきの同名の文書を読むテスト" test tests/bin/test_readme.sh
scope "$F" --paths docs/read-gone.md
hasnt "消した文書でも basename では引かない" test tests/bin/test_md.sh
scope "$F" --paths docs/guide.md
hasnt "在る文書の変更では tests/issues を選ばない" test tests/issues/test_i.sh

echo "[Go の module]"
scope "$F" --paths src/m1/main.go
has "変えた module" module m1
has "paths で m1 を覆う module" module m2
hasnt "paths に無い module は選ばない" module m3
has "unused の target" target test-unused-excluding-tests
has "dupscan gate の target" target test-dupscan-gate
has "module の shim をパスで起こすテスト" test tests/bin/test_m1.sh
why "shim から選んだ理由を出す" test "bin/m1run (src/m1 の binary) を起こすテスト"
has "module の dir をパスで読むテスト" test tests/bin/test_m1path.sh
has "go_tool_resolve で module の道具を作るテスト" test tests/bin/test_m1tool.sh
has "shim を起こす helper を読むテスト" test tests/nvim/test_via.sh
hasnt "src/<m> の語を含むだけの道具を名指すテストは選ばない" test tests/bin/test_m1note.sh
hasnt "コメントで shim を名指すだけのテストは選ばない" test tests/bin/test_m1comment.sh
hasnt "paths で広がった利用側の module の shim を起こすテストは選ばない" test tests/bin/test_m2.sh
hasnt "一時の repo の src/ を作るテストは選ばない" test tests/bin/test_fixture_src.sh
scope "$F" --paths bin/m1run
hasnt "一時の dir に作る bin/ を、この repo の bin/ の数え上げに数えない" test tests/bin/test_fixture_bin.sh
has "テストの中で代入していない変数 (helper が入れる root) の下の bin/ は数える" test tests/bin/test_binenv.sh
has "自分の置き場から辿った変数の下の bin/ は数える" test tests/bin/test_binscan.sh
scope "$F" --paths src/m1/main.go
has "この repo の src/ を走査するテスト" test tests/bin/test_srcscan.sh
hasnt "宣言で src/ の下を名指したテストは、src/ 全体の数え上げで選ばない" test tests/bin/test_srclink.sh
scope "$F" --paths src/m2/main.go
has "宣言で名指した module の変更では選ぶ" test tests/bin/test_srclink.sh
has "利用側の module 自身の変更では、その shim を起こすテストを選ぶ" test tests/bin/test_m2.sh
scope "$F" --paths ext/data.txt
has "src/ の外のファイルは workflow の paths から module を選ぶ" module m1
hasnt "src/ の外のファイルで他の module は選ばない" module m2
no_kind "module を選べたら切り替えない" full
no_kind "src/ の外のファイルで unused は回さない" target
scope "$F" --paths src/m3/main.go
why "workflow の無い module は切り替える" full "src_m3.yml"
scope "$F" --paths src/new.go
why "src/ 直下のファイルは切り替える" full "src/ 直下"
scope "$F" --paths src/INDEX.md
no_kind "src/ 直下の文書では切り替えない" full

echo "[ほかのテストから使われるテスト]"
t tests/misc/test_used.sh 'echo used'
t tests/misc/test_user.sh 'sh "$(dirname "$0")/test_used.sh"'
t tests/misc/test_mention.sh '# この形は test_used.sh が見る'
scope "$F" --paths tests/misc/test_used.sh
has "変えたテストを回す" test tests/misc/test_used.sh
has "変えたテストを起こすテストも回す" test tests/misc/test_user.sh
hasnt "コメントで名前を挙げただけのテストは回さない" test tests/misc/test_mention.sh
rm "$F/tests/misc/test_used.sh"
scope "$F" --paths tests/misc/test_used.sh
has "消したテストを起こしていたテストを回す" test tests/misc/test_user.sh
hasnt "消したテスト自身は選ばない" test tests/misc/test_used.sh
rm "$F/tests/misc/test_user.sh" "$F/tests/misc/test_mention.sh"

echo "[全部に切り替える共通の部品]"
for p in Makefile tests/lib/helper.sh bin/lib/new.sh .github/actions/x/action.yml scripts/test_scope.py scripts/verified_trees.sh; do
  scope "$F" --paths "$p"
  why "$p は共通の部品" full "共通の部品: $p"
done
scope "$F" --paths devtool/lib/u.sh
why "symlink の実体を変えても共通の部品" full "bin/lib/u.sh の実体"
scope "$F" --paths scripts/test_scope.py
has "選び方の道具を変えたら make test-self も" self "make test-self"
scope "$F" --paths .github/workflows/src_m1.yml
has ".github は make test-self" self "make test-self"
no_kind ".github だけなら切り替えない" full

echo "[差を git から取る]"
scope "$F" --base HEAD
has "差が無ければ empty" empty "差が無い"
no_kind "差が無ければ always の宣言も選ばない" test
has "差が無くても毎回の target は出す" always test-lint
printf 'x\n' >> "$F/bin/gate"
t tests/bin/test_new.sh 'true'
git -C "$F" rm -q docs/guide.md
scope "$F" --base HEAD
has "未 commit の変更を読む" test tests/bin/test_gate.sh
has "未追跡のテストを読む" test tests/bin/test_new.sh
has "削除は tests/issues を選ぶ" test tests/issues/test_i.sh
has "起点を出す" base "$(git -C "$F" rev-parse HEAD)"
has "差を取った作業ツリーの木を出す" tree "$(cd "$F" && "$ROOT_DIR/scripts/verified_trees.sh" tree)"
scope "$F"
why "origin が無ければ切り替える" full "起点を決められない"
has "起点を決められなくても毎回の target は出す" always test-lint
git init -q --bare "$WORK/origin.git"
git -C "$F" remote add origin "$WORK/origin.git"
git -C "$F" push -q origin master 2>/dev/null || ng "fixture の push に失敗"
git -C "$F" remote set-head origin master
base=$(git -C "$F" rev-parse HEAD)
git -C "$F" add -A
git -C "$F" -c user.name=t -c user.email=t@example.com commit -q -m second
printf 'y\n' >> "$F/scripts/key.sh"
scope "$F"
has "起点は origin の push 先との merge-base" base "$base"
has "commit 済みの差を読む" test tests/bin/test_gate.sh
has "commit 後の未 commit の差も読む" test tests/bin/test_key.sh

echo "[手元の make test を通す差か (--local-gate) と、差から組むコマンド (--suggest)]"
gate() { gate_rc=0; gate_out=$("$SCOPE" --root "$F" --local-gate 2>&1) || gate_rc=$?; }
gate
if [ "$gate_rc" -eq 3 ]; then ok "共通の部品が無い差は rc=3"; else ng "共通の部品が無い差で rc=$gate_rc: $gate_out"; fi
want='make test-unit PATHS="bin/gate docs/guide.md scripts/key.sh tests/bin/test_new.sh"'
if grep -qF -- "$want" <<<"$gate_out"; then ok "止めるときは、差のファイルを並べたコマンドを出す"; else ng "コマンドが無い: $gate_out"; fi
sug=$("$SCOPE" --root "$F" --suggest 2>&1)
if [ "$sug" = "$want" ]; then ok "--suggest は差のファイルを並べたコマンドだけを出す"; else ng "--suggest: $sug"; fi
sug=$("$SCOPE" --root "$F" --suggest a.txt "b c.txt" d.sh 2>&1)
if [ "$sug" = 'make test-unit PATHS="a.txt d.sh"' ]; then ok "--suggest にパスを渡すと、差でなく渡したパスのコマンドを出す (空白を含むパスは外す)"; else ng "--suggest <path>...: $sug"; fi
sug=$("$SCOPE" --root "$F" --suggest "b c.txt" 2>&1)
if [ -z "$sug" ]; then ok "--suggest に渡せるパスが無ければ何も出さない"; else ng "渡せるパスが無い --suggest: $sug"; fi
printf 'x:\n' >> "$F/Makefile"
gate
if [ "$gate_rc" -eq 0 ] && grep -qF '共通の部品: Makefile' <<<"$gate_out"; then ok "共通の部品のある差は rc=0 で理由を出す"; else ng "共通の部品のある差で rc=$gate_rc: $gate_out"; fi
git -C "$F" checkout -q -- Makefile
printf 'x\n' >> "$F/devtool/lib/u.sh"
gate
if [ "$gate_rc" -eq 0 ]; then ok "共通の部品の symlink の実体を変えた差も rc=0"; else ng "symlink の実体で rc=$gate_rc: $gate_out"; fi
git -C "$F" checkout -q -- devtool/lib/u.sh
: > "$F/src/shared.yml"
gate
if [ "$gate_rc" -eq 0 ]; then ok "src/ 直下のファイルの差は rc=0"; else ng "src/ 直下で rc=$gate_rc: $gate_out"; fi
rm "$F/src/shared.yml"
gate_rc=0
gate_out=$("$SCOPE" --root "$WORK" --local-gate 2>&1) || gate_rc=$?
if [ "$gate_rc" -ne 3 ]; then ok "git の外では止めない (rc=$gate_rc)"; else ng "git の外で rc=3"; fi

echo "[渡したファイルに対応するものだけ (--unit)]"
unit() { scope "$F" --unit --paths "$@"; }
unit bin/gate
has "直に名指すテスト" test tests/bin/test_gate.sh
has "直に名指す自己テストも回す" selftest tests/selftest/test_self_gate.sh
has "毎回の target" always test-lint
has "パスごとの選んだテストを出す" for bin/gate
why "パスごとの行にテストの名前を並べる" for "tests/bin/test_gate.sh tests/selftest/test_self_gate.sh"
no_kind "全部には切り替えない" full
unit conf/a.sh
has "名指すテスト" test tests/bin/test_one.sh
hasnt "数え上げるテストは回さない" test tests/bin/test_enum.sh
why "回さなかったものを ci の行に出す" ci "数え上げる"
unit tests/bin/test_b.sh
has "変えたテスト自身" test tests/bin/test_b.sh
[ "$(count test)" -eq 1 ] && ok "同じ dir のほかのテストは回さない" || ng "変えたテスト以外も選んだ: $(count test) 本"
unit tests/zshrc/a/setup_helper.sh
has "helper を使うテスト" test tests/zshrc/a/test_za.sh
unit tests/lib/helper.sh
no_kind "共通の部品でも全部には切り替えない" full
why "全部に切り替わる差だと ci の行に出す" ci "全部に切り替わる"
unit bin/orphan
has "対応するテストが無いファイルは notest" notest bin/orphan
[ "$(count test)" -eq 0 ] && ok "対応するテストが無ければ 0 本のまま" || ng "テストを選んだ: $(count test) 本"
unit docs/guide.md ext/data.txt
has "消したファイルも受ける (宣言でそのパスを名指すテスト)" test tests/bin/test_reads.sh
unit bin/m1run
has "コードで名指すテスト" test tests/bin/test_m1.sh
hasnt "コメントで名指すだけのテストは回さない" test tests/bin/test_m1comment.sh
unit docs/read.md
has ".md は読むテスト" test tests/bin/test_md.sh
hasnt ".md をコメントで名指すだけのテストは回さない" test tests/bin/test_mdcomment.sh

mkdir -p "$F/src/m1/sub/testdata" "$F/src/m1/notests"
printf 'package sub\n' > "$F/src/m1/sub/x.go"
printf 'package notests\n' > "$F/src/m1/notests/y.go"
: > "$F/src/m1/sub/testdata/in.txt"
: > "$F/src/m1/NOTE.md"
: > "$F/src/m1/Makefile"
# src/<m>/ の下は、何を渡しても module 全体 (テストの無い package・go.mod・Makefile・埋め込む文書で、検査が 0 本のまま緑にならない)
for f in src/m1/main.go src/m1/notests/y.go src/m1/sub/testdata/in.txt src/m1/go.mod src/m1/Makefile src/m1/NOTE.md; do
  unit "$f"
  has "module 全体を回す: $f" module m1
  why "パスごとの行に module を出す: $f" for "go:m1"
  no_kind "テストが 0 本のファイルにしない: $f" notest
done
unit src/m1/main.go
why "利用側の module は ci の行に名前を出す" ci "m2"
why "unused と dupscan gate は ci の行" ci "unused.yml"
hasnt "利用側の module は回さない" module m2

echo "[--unit: dir を書いた宣言・パスの綴り・submodule の参照]"
unit ext/data.txt
has "dir を読む宣言のテストも回す" test tests/bin/test_reads.sh
unit ./bin//gate
has "綴りを揃えたパスを for の行に出す (記録の鍵と land の差のパスを合わせる)" for bin/gate
[ "$(count for)" -eq 1 ] || ng "for の行が 1 本でない: $(count for)"
unit bin/gate ./bin/gate
[ "$(count for)" -eq 1 ] && ok "同じファイルを 2 度渡しても 1 本" || ng "同じファイルの for の行が $(count for) 本"
git init -q "$WORK/subsrc" && git -C "$WORK/subsrc" -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m s
if git -C "$F" -c protocol.file.allow=always submodule add -q "$WORK/subsrc" ext/sub >/dev/null 2>&1; then
  unit ext/sub .gitmodules
  has "submodule の参照 (dir) を 1 本の差として受ける" for ext/sub
  git -C "$F" rm -qf ext/sub .gitmodules && rm -rf "$F/.git/modules/ext"
else
  ng "一時の repo に submodule を足せない"
fi

echo "[共通の部品の問い合わせ (--common) と、test-self だけを通す差 (--local-gate test-self)]"
got=$("$SCOPE" --root "$F" --common Makefile bin/gate tests/lib/helper.sh src/shared.yml src/README.md 2>&1 | cut -f1 | tr '\n' ' ')
if [ "$got" = "Makefile tests/lib/helper.sh src/shared.yml " ]; then ok "--common は共通の部品だけを出す"; else ng "--common: $got"; fi
got=$("$SCOPE" --root "$F" --common bin/gate 2>&1); rc=$?
if [ "$rc" -eq 0 ] && [ -z "$got" ]; then ok "--common は共通の部品が無ければ何も出さず rc=0"; else ng "--common (無い): rc=$rc $got"; fi
gate_self() { gate_rc=0; gate_out=$("$SCOPE" --root "$F" --local-gate "$@" 2>&1) || gate_rc=$?; }
gate_self test-self
if [ "$gate_rc" -eq 3 ]; then ok "検査の仕組みを変えていない差では test-self も rc=3"; else ng "test-self: rc=$gate_rc $gate_out"; fi
: > "$F/.github/workflows/new.yml"
gate_self test-self
if [ "$gate_rc" -eq 0 ] && grep -qF '検査の仕組み' <<<"$gate_out"; then ok "検査の仕組みを変えた差では test-self を通す"; else ng "仕組みの差の test-self: rc=$gate_rc $gate_out"; fi
gate
if [ "$gate_rc" -eq 3 ]; then ok "target を渡さない問い合わせは、検査の仕組みを変えた差でも rc=3"; else ng "target なし: rc=$gate_rc"; fi
gate_self test
if [ "$gate_rc" -eq 3 ]; then ok "検査の仕組みを変えた差でも make test は rc=3"; else ng "仕組みの差の test: rc=$gate_rc"; fi
gate_self test-self test
if [ "$gate_rc" -eq 3 ]; then ok "test-self とほかの target を並べたら rc=3"; else ng "test-self test: rc=$gate_rc"; fi
rm "$F/.github/workflows/new.yml"

for args in "--unit" "--unit --paths nosuch.sh" "--unit --paths bin" "--unit --paths /etc/passwd" "--unit --paths ../x" "--unit --base HEAD --paths bin/gate" \
  "--suggest --paths bin/gate" "--local-gate --unit"; do
  rc=0
  # shellcheck disable=SC2086 # 引数の並びを空白で分けて渡す
  "$SCOPE" --root "$F" $args >/dev/null 2>&1 || rc=$?
  if [ "$rc" -eq 64 ]; then ok "rc=64: $args"; else ng "rc=$rc (期待 64): $args"; fi
done

echo "[使い方の誤り]"
for args in "--paths" "--paths ../x" "--paths /etc/passwd" "--nosuch" "--base HEAD --paths x"; do
  rc=0
  # shellcheck disable=SC2086 # 引数の並びを空白で分けて渡す
  "$SCOPE" --root "$F" $args >/dev/null 2>&1 || rc=$?
  if [ "$rc" -eq 64 ]; then ok "rc=64: $args"; else ng "rc=$rc (期待 64): $args"; fi
done
rc=0
"$SCOPE" --tsv --root "$WORK" --paths x >/dev/null 2>&1 || rc=$?
if [ "$rc" -eq 1 ]; then ok "git の repo でなければ rc=1"; else ng "git の repo でないのに rc=$rc"; fi

# ---------- この repo の実物 ----------
R="$ROOT_DIR"
all_in() { find "$R/$1" -type f -name 'test_*.sh' ! -name '*helper*' | wc -l | tr -d ' '; }
selected_in() { awk -F'\t' -v d="$1/" '$1 == "test" && index($2, d) == 1 { n++ } END { print n + 0 }' <<<"$out"; }
whole() { # whole <説明> <dir>
  local a s
  a=$(all_in "$2"); s=$(selected_in "$2")
  if [ "$a" -ge 1 ] && [ "$a" = "$s" ]; then ok "$1 ($s 本)"; else ng "$1: $2 に ${a} 本あるのに ${s} 本を選んだ"; fi
}

echo "[実物: src/ の外を読む Go のテスト]"
scope "$R" --paths _tmux.conf
has "_tmux.conf → glogx" module glogx
whole "_tmux.conf → tests/tmux を丸ごと" tests/tmux
scope "$R" --paths scripts/tmux_scratch_popup.sh
has "scripts/tmux_scratch_popup.sh → glogx" module glogx
no_kind "scripts/tmux_scratch_popup.sh で切り替えない" full
scope "$R" --paths src/glogx/main.go
hasnt "src/glogx → land のテストは選ばない (src/glogx の語を含むだけの道具を名指す)" test tests/bin/test_land.sh
hasnt "src/glogx → HEAD を写して hook を通すテストは選ばない" test tests/githooks/test_pre_push.sh
hasnt "src/glogx → src/ を symlink するが ja-writing だけを起こすテストは選ばない" test tests/bin/test_ja_textlint.sh
has "src/glogx → issue-claim を作るテスト" test tests/issues/test_issue_claim.sh
has "src/glogx → repo の src/ を走査するテスト" test tests/scripts/test_git_calls_hardened.sh
scope "$R" --paths src/pro-con/main.go
has "src/pro-con → helper から binary を起こす e2e" test tests/pro-con/test_e2e_multi_screen.sh
scope "$R" --paths docs/agent-instructions.md
has "テストが読む文書 → そのテスト" test tests/setup/test_agent_instructions_link.sh
scope "$R" --paths githooks/pre-push
has "hook → HEAD を写して hook を通すテスト" test tests/githooks/test_pre_push.sh
scope "$R" --paths src/lockman/lock.go
has "src/lockman → lockman" module lockman
has "src/lockman → pro-con (replace でなく build して使う)" module pro-con
scope "$R" --paths src/subproc/subproc.go
has "src/subproc → replace で使う glogx" module glogx
has "src/subproc → glogx 経由の pro-con" module pro-con
scope "$R" --paths theme/colors.yml
has "theme → glogx" module glogx
whole "theme → tests/theme を丸ごと" tests/theme

echo "[実物: zshlib の 2 段以上の source]"
[ -f "$R/tests/zshrc/concat/test_concat_time_base.sh" ] || ng "前提が崩れた: tests/zshrc/concat/test_concat_time_base.sh が無い"
scope "$R" --paths zshlib/_concat_helpers.zsh
has "zshlib/_concat_helpers.zsh → test_concat_time_base.sh" test tests/zshrc/concat/test_concat_time_base.sh
whole "zshlib → tests/zshrc を丸ごと" tests/zshrc

echo "[実物: repo 全体を見るテスト]"
scope "$R" --paths README.md
has "README.md → issue の本文が指すパスの検査" test tests/issues/test_issue_path_refs_not_stale.sh
has "README.md → root から下を走査する検査" test tests/tmux/test_confirm_default_gate.sh
has "README.md → HEAD を写して回す検査" test tests/githooks/test_pre_push.sh
no_kind "README.md で切り替えない" full
scope "$R" --paths githooks/pre-push
has "githooks を数え上げるテスト (宣言)" test tests/bin/test_git_location_env.sh

echo "[実物: symlink・conf・vendor・dir]"
scope "$R" --paths devtool/lib/uint.sh
why "devtool/lib/uint.sh は bin/lib/uint.sh の実体" full "bin/lib/uint.sh の実体"
scope "$R" --paths scripts/tmux_version_gte.sh
whole "if-shell の script → tests/tmux を丸ごと" tests/tmux
scope "$R" --paths vendor/tmux-plugins/tmux-resurrect/scripts/save.sh
whole "vendor/tmux-plugins → tests/tmux を丸ごと" tests/tmux
scope "$R" --paths vendor/nvim-plugins/x/init.lua
whole "vendor/nvim-plugins → tests/nvim を丸ごと" tests/nvim
scope "$R" --paths _claude/rules/commit-with-pathspec.md
whole "_claude → tests/claude を丸ごと" tests/claude
scope "$R" --paths issues/9999-bug-synthetic-example.md
whole "issues → tests/issues を丸ごと" tests/issues
scope "$R" --paths scripts/check_go_test_outside_refs.sh
has "lint の検査 → それを名指す自己テスト" selftest tests/selftest/test_check_go_test_outside_refs.sh
scope "$R" --paths tests/codex_fanout.bats
has ".bats → test-bats" target test-bats
scope "$R" --paths Makefile
why "Makefile は切り替える" full "共通の部品: Makefile"
has "Makefile は make test-self も" self "make test-self"

echo "[入口: scripts/test_changed.sh]"
mkdir -p "$WORK/fake"
printf '#!/bin/sh\necho "$*" >> "%s"\n' "$WORK/calls" > "$WORK/fake/make"
chmod +x "$WORK/fake/make"
run_tc() { : > "$WORK/calls"; tc_rc=0; tc_out=$(PATH="$WORK/fake:$PATH" "$TC" "$@" 2>&1) || tc_rc=$?; }
called() { if grep -qE -- "$2" "$WORK/calls"; then ok "$1"; else ng "$1: make の呼び出しに $2 が無い"; sed 's/^/      /' "$WORK/calls"; fi; }
not_called() { if grep -qE -- "$2" "$WORK/calls"; then ng "$1: make を $2 で呼んだ"; else ok "$1"; fi; }
run_tc --dry-run src/lockman/lock.go
[ "$tc_rc" -eq 0 ] && [ ! -s "$WORK/calls" ] && ok "--dry-run は make を呼ばない" || ng "--dry-run が make を呼んだ (rc=$tc_rc)"
grep -q "dry-run: テストは実行していません" <<<"$tc_out" && ok "--dry-run は実行していないと出す" || ng "--dry-run の文が無い"
grep -q "module *pro-con" <<<"$tc_out" && ok "選んだものと理由を出す" || ng "選んだものが出ない: $tc_out"
run_tc src/lockman/lock.go scripts/check_go_test_outside_refs.sh
called "毎回の target を回す" '^test-lint$'
called "選んだ target を回す" '^test-dupscan-gate$'
called "選んだテストを test-dir に渡す" '^test-dir DIR=tests/(bin|claude|githooks)/'
called "module の lint" '^-C src/pro-con lint$'
called "module の test" '^-C src/pro-con test$'
called "名指す自己テストを回す" '^test-dir DIR=tests/selftest/.*test_check_go_test_outside_refs\.sh'
not_called "選べたときは全部を回さない" '^test(-full)?$'
grep -q "make test-self も回すこと" <<<"$tc_out" && ok "make test-self が要ると出す" || ng "make test-self の案内が無い"
run_tc Makefile
called "切り替えたら make test-full" '^test-full$'
called "切り替えて仕組みも変えていたら make test-self" '^test-self$'
not_called "切り替えたら test-dir は呼ばない" '^test-dir'
run_tc
[ "$tc_rc" -eq 1 ] && ok "パスが無ければ rc=1" || ng "パスなしで rc=$tc_rc"
run_tc ../x
[ "$tc_rc" -eq 64 ] && [ ! -s "$WORK/calls" ] && ok "形の誤ったパスは rc=64 で何も回さない" || ng "形の誤ったパスで rc=$tc_rc"

if [ "$fails" -ne 0 ]; then
  printf '✗ test_scope のテスト: %d 件失敗\n' "$fails"
  exit 1
fi
printf '=== test_scope のテスト: すべて成功 ===\n'
tt_reached_end
