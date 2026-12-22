#!/usr/bin/env bash
# test-scope: local 走査するのは一時の repo (git -C <一時 dir>)
# scripts/issue_done.sh の検査。
#
# 対象は「issue を done/ へ送る 4 手順を 1 本に寄せた道具」で、**自分で新設した安全機構**
# (着手前の baseline / 失敗時の rollback) を持つ。したがって正常系だけでなく
#   ① 手順を 1 つずつ外す変異で、対応する検査が赤くなり **元の状態へ戻る**
#   ② 着手前に既に赤いときは何も動かさない
#   ③ 書き換えロジックが壊れたら canary が触る前に落とす
# を実験で作って確かめる (_claude/rules/adversarial-review-own-safeguards.md §1 / §1.5)。
#
# ## 変異の当て方
#
# 変異は**使い捨ての fake root** で当てる (repo の scripts/ を書き換えない)。
#   $fake/scripts/issue_done.sh  = sed で 1 手順を潰したコピー
#   $fake/tests -> <repo>/tests  = 検査は本物を通す (stub にすると「検査が赤くなること」を
#                                  検査できず、変異検証が自己言及になる)
# 🚨 段ごとに 1 つずつ外す (全部同時に外すとどれか 1 つで赤くなり、残りが無検査でも見えない)。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT_DIR" || exit 1

SCRIPT="$ROOT_DIR/scripts/issue_done.sh"
[ -x "$SCRIPT" ] || { printf '✗ scripts/issue_done.sh が無い / 実行できない\n' >&2; exit 1; }

work="$(mktemp -d)"
trap 'chmod -R u+rwX "$work" 2>/dev/null || true; rm -rf "$work"' EXIT

fail() { printf '✗ %s\n' "$1" >&2; exit 1; }

# fixture: global issue 1 件 (347) / group issue 1 件 (901) / 参照元 2 本 / claim symlink 2 本
make_fixture() {
  local d="$1"
  mkdir -p "$d/issues/done" "$d/issues/next" "$d/issues/epic/900/done" "$d/issues/epic/900/next" \
           "$d/_claude/rules" "$d/docs"
  : > "$d/_claude/rules/x.md"
  : > "$d/docs/y.md"
  : > "$d/issues/done/311-b.md"
  # 冒頭の担当者バナーは done へ送ると外れる。フェンスの中と `## ` より後のバナーの書式は残る
  cat > "$d/issues/347-refactor-a.md" <<'EOF'
# a

> 🚨 **担当中: t**（2026-10-15〜）

- 上向き: [rule](../_claude/rules/x.md)
- 下向き: [old](done/311-b.md)
- アンカー: [doc](../docs/y.md#sec)
- インライン: `](path.md)` は書式の説明
```sh
[fenced](../_claude/rules/x.md)
**担当中: fenced**
```
## 経過
**担当中: later**
EOF
  cat > "$d/issues/345-retro-c.md" <<'EOF'
- [x](347-refactor-a.md) を起票
EOF
  cat > "$d/issues/done/310-d.md" <<'EOF'
- [x](../347-refactor-a.md) 参照
EOF
  cat > "$d/issues/epic/900/901-feat-e.md" <<'EOF'
- [rule](../../../_claude/rules/x.md)
EOF
  # issues/ の外からの参照 (ここを走査しないと黙って切れる)
  mkdir -p "$d/docs"
  cat > "$d/docs/g.md" <<'EOF'
外から: [x](../issues/347-refactor-a.md)
EOF
  # 🚨 repo root 直下からの参照。relbase が BASE_DIR 自身で絶対パスを返していたため、
  # ここだけ張り直されないのに「stale 0 件」で緑になっていた
  cat > "$d/README.md" <<'EOF'
root から: [x](issues/347-refactor-a.md)
EOF
  ln -s ../347-refactor-a.md "$d/issues/next/347-refactor-a.md"
  ln -s ../901-feat-e.md "$d/issues/epic/900/next/901-feat-e.md"
  git -C "$d" init -q
  git -C "$d" add -A
  git -C "$d" -c user.email=t@t -c user.name=t commit -qm init
}

# claim symlink を **追跡外**にした fixture (glogx の `n` が作る通常の状態)。
# git rm を無条件に打つと rc=128 で落ち、set -e で移動済みのまま死ぬ
make_fixture_untracked_claim() {
  local d="$1"
  make_fixture "$d"
  git -C "$d" rm -q --cached -- issues/next/347-refactor-a.md
  git -C "$d" -c user.email=t@t -c user.name=t commit -qm untrack
}

# 変異を当てた script を置いた fake root を作る ($1=作業名 $2=sed 式。空なら無変異)
make_fake_root() {
  # 🚨 `local a="$1" b="$work/$a"` と書かない。bash は local の引数を**先に全部展開**するので
  # $a はまだ未割り当てで、set -u の下では unbound で落ちる (呼び出し元に同名の local が
  # 在ると dynamic scope でたまたま通るため、テストの後段でだけ露出する)。
  # $3 (任意): 変異を当てる scripts/ からの相対パス (無ければ issue_done.sh)。リンクの規則は scripts/lib/issue_*.awk に置いてあるので、
  # そこへ当てるときは lib を写してから当てる (当てないときは本物への symlink)
  local name expr fake target src
  name="$1"; expr="$2"; target="${3:-issue_done.sh}"; fake="$work/$name"
  mkdir -p "$fake/scripts"
  ln -s "$ROOT_DIR/tests" "$fake/tests"
  ln -s "$ROOT_DIR/bin" "$fake/bin"                 # git_location_env.sh も本物を通す
  if [ "$target" = issue_done.sh ]; then
    ln -s "$ROOT_DIR/scripts/lib" "$fake/scripts/lib" # バナーの判定規則とリンクの規則は本物を通す
  else
    cp -R "$ROOT_DIR/scripts/lib" "$fake/scripts/lib"
  fi
  cp "$SCRIPT" "$fake/scripts/issue_done.sh"
  if [ -n "$expr" ]; then
    src="$ROOT_DIR/scripts/$target"
    sed "$expr" "$src" > "$fake/scripts/$target.mut" && mv "$fake/scripts/$target.mut" "$fake/scripts/$target"
    # 当て先が動くと sed は何も変えずに成功し、変異は黙って緑になる (リンクの規則を lib へ移したときに一度起きた)。
    # この関数は $(...) の中で呼ばれるので、fail はサブシェルを抜けるだけ。呼び出し側の `|| exit 1` で止める
    if cmp -s "$src" "$fake/scripts/$target"; then fail "変異 [$name] が $target に当たっていない (sed の当て先がずれた)"; fi
  fi
  chmod +x "$fake/scripts/issue_done.sh"
  printf '%s' "$fake"
}

# 戻ったことの判定は「fixture を作り直した直後との全ファイル差分ゼロ」で見る
# (ファイルの有無だけを見ると、本文だけ書き換わって戻っていない形を素通しする)
snapshot() {
  ( cd "$1" || exit 1
    find issues -print | sort | while IFS= read -r p; do
      if [ -L "$p" ]; then printf '%s|L|%s\n' "$p" "$(readlink "$p")"
      elif [ -f "$p" ]; then printf '%s|F|%s\n' "$p" "$(shasum -a 256 < "$p" | awk '{print $1}')"
      else printf '%s|D|\n' "$p"
      fi
    done )
}

# ---------------------------------------------------------------------------
# 1. 正常系: 4 手順すべてが効く (global / group)
# ---------------------------------------------------------------------------
d="$work/ok"; mkdir -p "$d"; make_fixture "$d"
ISSUES_DIR="$d/issues" "$SCRIPT" 347 901 > "$work/ok.log" 2>&1 ||
  { cat "$work/ok.log" >&2; fail "正常系が落ちた"; }

[ -f "$d/issues/done/347-refactor-a.md" ] || fail "① 347 が done/ へ移っていない"
[ ! -e "$d/issues/347-refactor-a.md" ] || fail "① 元の位置に残っている"
[ ! -e "$d/issues/next/347-refactor-a.md" ] || fail "② claim symlink が残っている"
[ -f "$d/issues/epic/900/done/901-feat-e.md" ] || fail "① group issue の移動先が違う"
[ ! -e "$d/issues/epic/900/next/901-feat-e.md" ] || fail "② group の claim symlink が残っている"

grep -qF '](../../_claude/rules/x.md)' "$d/issues/done/347-refactor-a.md" || fail "③ 上向きリンクが 1 段深くなっていない"
grep -qF '](311-b.md)' "$d/issues/done/347-refactor-a.md" || fail "③ 下向きリンク (done/311) が畳まれていない"
grep -qF '](../../docs/y.md#sec)' "$d/issues/done/347-refactor-a.md" || fail "③ アンカー付きが張り直されていない"
grep -qF '`](path.md)`' "$d/issues/done/347-refactor-a.md" || fail "③ インラインコードを書き換えている"
grep -qF '[fenced](../_claude/rules/x.md)' "$d/issues/done/347-refactor-a.md" || fail "③ フェンス内を書き換えている"
grep -qF '](done/347-refactor-a.md)' "$d/issues/345-retro-c.md" || fail "④ 直下からの参照が張り直されていない"
grep -qF '](347-refactor-a.md)' "$d/issues/done/310-d.md" || fail "④ done/ からの参照が張り直されていない"
grep -qF '](../../../../_claude/rules/x.md)' "$d/issues/epic/900/done/901-feat-e.md" || fail "③ group の深さ (4 段) が違う"
grep -qF '](../issues/done/347-refactor-a.md)' "$d/docs/g.md" || fail "④ issues/ の外 (docs/) からの参照が張り直されていない"
grep -qF '](issues/done/347-refactor-a.md)' "$d/README.md" || fail "④ repo root 直下 (README.md) からの参照が張り直されていない"
# 冒頭のバナーは外れ、直後の空行 1 つも消える。フェンスの中と `## ` より後は残る
banner_check() { # $1=done へ送った 347 の本文
  ! grep -qF '**担当中: t**' "$1" || return 1
  [ "$(sed -n 1,3p "$1")" = "$(printf '# a\n\n- 上向き: [rule](../../_claude/rules/x.md)')" ] || return 1
  grep -qxF '**担当中: fenced**' "$1" && grep -qxF '**担当中: later**' "$1"
}
banner_check "$d/issues/done/347-refactor-a.md" || { cat "$d/issues/done/347-refactor-a.md" >&2; fail "③ 冒頭の担当者バナーの外し方が違う"; }
grep -qF '担当者バナーを削除' "$work/ok.log" || fail "③ バナーを外したことが結果の行に出ていない"
"$ROOT_DIR/tests/issues/test_next_claims_have_banner.sh" "$d/issues" >/dev/null 2>&1 || fail "移動後にバナー検査が赤"

"$ROOT_DIR/tests/issues/test_issue_links_valid.sh" "$d/issues" >/dev/null 2>&1 || fail "移動後にリンク検査が赤"
"$ROOT_DIR/tests/issues/test_next_links_valid.sh" "$d/issues" >/dev/null 2>&1 || fail "移動後に next 検査が赤"

# ---------------------------------------------------------------------------
# 2. 実体が無い / 複数ある / done 済み は着手しない
# ---------------------------------------------------------------------------
d2="$work/missing"; mkdir -p "$d2"; make_fixture "$d2"
if ISSUES_DIR="$d2/issues" "$SCRIPT" 999 > "$work/missing.log" 2>&1; then fail "実体の無い番号を受け付けた"; fi
# 探した場所を出す (他の repo から呼んだとき、どの issues/ を見たかが分からないと取り違えに気づけない)。道具は物理パスで出す
grep -qF "探した場所: $(cd "$d2/issues" && pwd -P)" "$work/missing.log" ||
  { cat "$work/missing.log" >&2; fail "見つからないときに探した場所を出していない"; }
for bad_num in 12 3a1; do
  rc=0; ISSUES_DIR="$d2/issues" "$SCRIPT" "$bad_num" > "$work/badnum.log" 2>&1 || rc=$?
  [ "$rc" -eq 2 ] && grep -qF '3 桁以上の数字で指定する' "$work/badnum.log" || { cat "$work/badnum.log" >&2; fail "番号でない引数 $bad_num を断らない (rc=$rc)"; }
done

# 2.5 追跡外の claim symlink でも通る (glogx の `n` が作る通常の状態)
d25="$work/untracked"; mkdir -p "$d25"; make_fixture_untracked_claim "$d25"
ISSUES_DIR="$d25/issues" "$SCRIPT" 347 > "$work/untracked.log" 2>&1 ||
  { cat "$work/untracked.log" >&2; fail "追跡外の claim symlink で落ちた (git rm を無条件に打っている)"; }
[ -f "$d25/issues/done/347-refactor-a.md" ] || fail "追跡外 claim: 移動できていない"
[ ! -e "$d25/issues/next/347-refactor-a.md" ] || fail "追跡外 claim: symlink が残っている"

# 2.6 epic は固定 2 段。予約外の深い置き場は着手しない
d26="$work/deepepic"; mkdir -p "$d26/issues/epic/900/blocked"
printf '# a\n' > "$d26/issues/epic/900/blocked/347-a.md"
git -C "$d26" init -q; git -C "$d26" add -A
git -C "$d26" -c user.email=t@t -c user.name=t commit -qm init
if ISSUES_DIR="$d26/issues" "$SCRIPT" 347 >/dev/null 2>&1; then
  fail "epic/<name>/<予約外>/ の issue を動かした (契約に無い深さの done/ ができる)"
fi
[ -f "$d26/issues/epic/900/blocked/347-a.md" ] || fail "拒否したのに動かしていた"

# 2.7 `--help` は番号より先に効く (「347 を処理せず rc=0」= 成功に見える無操作を作らない)
d27="$work/help"; mkdir -p "$d27"; make_fixture "$d27"
ISSUES_DIR="$d27/issues" "$SCRIPT" 347 --help >/dev/null 2>&1 || fail "--help が rc≠0"
[ -f "$d27/issues/347-refactor-a.md" ] || fail "--help なのに移動した"

# 2.8 バナーを外すと本文のほかの部分も変わる (改行で終わらない最後の行に awk が改行を足す) なら、中止して元へ戻す
d28="$work/noeol"; mkdir -p "$d28"; make_fixture "$d28"
# 本文にリンクを置かない: リンクを書き換える手順 3 の前段 (rebase_file) は、書き換えたときに改行を足す (変更前からの挙動)
printf '# a\n\n> 🚨 **担当中: t**（2026-10-15〜）\n\n- 本文' > "$d28/issues/347-refactor-a.md"
git -C "$d28" -c user.email=t@t -c user.name=t commit -qam noeol
before28="$(shasum -a 256 < "$d28/issues/347-refactor-a.md")"
if ISSUES_DIR="$d28/issues" "$SCRIPT" 347 > "$work/noeol.log" 2>&1; then
  fail "改行で終わらない本文のバナーを、本文の書き換えを伴って外した"
fi
grep -q '本文のほかの部分も変わる' "$work/noeol.log" || { cat "$work/noeol.log" >&2; fail "改行で終わらない本文: 想定と違う理由で落ちた"; }
[ "$before28" = "$(shasum -a 256 < "$d28/issues/347-refactor-a.md" 2>/dev/null)" ] || fail "改行で終わらない本文: 中止したのに元へ戻っていない"
[ -L "$d28/issues/next/347-refactor-a.md" ] || fail "改行で終わらない本文: 中止したのに claim を消した"

# 2.9 本文に不正なバイトがあっても、UTF-8 のロケールで送れる (awk が止まると張り直しが黙って抜け、別の理由で落ちる)
d29="$work/badbytes"; mkdir -p "$d29"; make_fixture "$d29"
printf 'latin1: caf\xe9\n' >> "$d29/issues/347-refactor-a.md"
git -C "$d29" -c user.email=t@t -c user.name=t commit -qam badbytes
LANG=ja_JP.UTF-8 LC_ALL=ja_JP.UTF-8 ISSUES_DIR="$d29/issues" "$SCRIPT" 347 > "$work/badbytes.log" 2>&1 ||
  { cat "$work/badbytes.log" >&2; fail "不正なバイトを含む本文の issue を UTF-8 のロケールで送れない"; }
banner_check "$d29/issues/done/347-refactor-a.md" || fail "不正なバイトを含む本文: バナーの外し方が違う"

# 2.9 ISSUES_DIR を渡さないときは cwd の repo の issues/ を相手にする (他の repo から ~/dotfiles/scripts/issue_done.sh で呼ぶ形)。
#     🚨 道具は fake root (issues/ を持たない) から呼ぶ。既定が置き場の issues/ に戻る退行で、この checkout の issue を動かさないため
fake_cwd="$(make_fake_root root-cwd '')" || exit 1
dw="$work/cwd"; mkdir -p "$dw"; make_fixture "$dw"
( cd "$dw/docs" && env -u ISSUES_DIR "$fake_cwd/scripts/issue_done.sh" 347 ) > "$work/cwd.log" 2>&1 ||
  { cat "$work/cwd.log" >&2; fail "ISSUES_DIR なし: cwd の repo (サブディレクトリから) の issue を動かせない"; }
[ -f "$dw/issues/done/347-refactor-a.md" ] || fail "ISSUES_DIR なし: cwd の repo の issue が done に無い"

# repo の外では、何も動かさず理由を出して止まる
nogit="$work/nogit"; mkdir -p "$nogit"
if ( cd "$nogit" && env -u ISSUES_DIR "$fake_cwd/scripts/issue_done.sh" 347 ) > "$work/nogit.log" 2>&1; then
  fail "git の repo の外で ISSUES_DIR なしなのに成功した"
fi
grep -q 'git の repo の中で実行する' "$work/nogit.log" || { cat "$work/nogit.log" >&2; fail "repo の外: 理由が出ていない"; }

# 継承した GIT_DIR が別の repo を指していても、cwd の repo を動かし、GIT_DIR の repo には触らない (hook から呼ばれる形)
dg="$work/gitdir-cwd"; mkdir -p "$dg"; make_fixture "$dg"
do_="$work/gitdir-other"; mkdir -p "$do_"; make_fixture "$do_"
before_o="$(snapshot "$do_")"
( cd "$dg" && env -u ISSUES_DIR GIT_DIR="$do_/.git" "$fake_cwd/scripts/issue_done.sh" 347 ) > "$work/gitdir.log" 2>&1 ||
  { cat "$work/gitdir.log" >&2; fail "継承した GIT_DIR があると cwd の repo の issue を動かせない"; }
[ -f "$dg/issues/done/347-refactor-a.md" ] || fail "継承した GIT_DIR: cwd の repo の issue が done に無い"
[ "$before_o" = "$(snapshot "$do_")" ] || fail "継承した GIT_DIR の repo の issue を動かした"
[ -z "$(git -C "$do_" status --porcelain)" ] || fail "継承した GIT_DIR の repo の index / 作業ツリーを変えた"

# 2.10 repo の中に名前付きパイプ (FIFO) が在っても止まらずに送れる。参照探しの grep -r は FIFO を開くと
#      書き手が来るまで待ち続ける (検証の残骸が tmp/ に .md の名前で残っていた形)。
#      🚨 上限を付けて流す。退行すると grep が永久に待ち、上限が無いと suite ごと止まって赤にもならない
. "$ROOT_DIR/bin/lib/runtimeout.sh" && runtimeout_resolve "$ROOT_DIR" || fail "runtimeout を解決できない"
d210="$work/fifo"; mkdir -p "$d210"; make_fixture "$d210"
mkdir -p "$d210/tmp" && mkfifo "$d210/tmp/ff.md"
rc=0; ISSUES_DIR="$d210/issues" "$RUNTIMEOUT" 60 "$SCRIPT" 347 > "$work/fifo.log" 2>&1 || rc=$?
[ "$rc" -ne 124 ] || fail "repo の中の FIFO を開いて止まった (60 秒で時間切れ)"
[ "$rc" -eq 0 ] || { cat "$work/fifo.log" >&2; fail "repo の中に FIFO があると落ちる (rc=$rc)"; }
[ -f "$d210/issues/done/347-refactor-a.md" ] || fail "FIFO がある repo: 347 が done/ へ移っていない"
[ -p "$d210/tmp/ff.md" ] || fail "FIFO がある repo: FIFO を消した・置き換えた"
# ignore されていない場所 (docs/) の FIFO も同じ。git は未追跡の FIFO を ls-files に出さないので走査には渡らないが、
# tmp/ は開発機でだけ global の ignore に当たるので、手元と CI で同じ形になる場所にも 1 つ置く
d210b="$work/fifo-listed"; mkdir -p "$d210b"; make_fixture "$d210b"
mkfifo "$d210b/docs/ff.md"
rc=0; GIT_CONFIG_GLOBAL=/dev/null ISSUES_DIR="$d210b/issues" "$RUNTIMEOUT" 60 "$SCRIPT" 347 > "$work/fifo-listed.log" 2>&1 || rc=$?
[ "$rc" -ne 124 ] || fail "docs/ の FIFO を開いて止まった (60 秒で時間切れ)"
[ "$rc" -eq 0 ] || { cat "$work/fifo-listed.log" >&2; fail "docs/ に FIFO があると落ちる (rc=$rc)"; }

# 2.11 git の repo では、ignore されたファイルの中の参照は探さない (node_modules のような大きい dir を歩かない)。
#      ignore されていない未追跡のファイルの中の参照は張り直す。global の ignore は外して手元と CI を揃える
d211="$work/ignored"; mkdir -p "$d211"; make_fixture "$d211"
printf 'bigdeps/\n' > "$d211/.gitignore"
git -C "$d211" add .gitignore && git -C "$d211" -c user.email=t@t -c user.name=t commit -qm ignore
mkdir -p "$d211/bigdeps"
printf -- '- [x](../issues/347-refactor-a.md)\n' > "$d211/bigdeps/ref.md"
printf -- '- [x](../issues/347-refactor-a.md)\n' > "$d211/docs/untracked.md"
GIT_CONFIG_GLOBAL=/dev/null ISSUES_DIR="$d211/issues" "$SCRIPT" 347 > "$work/ignored.log" 2>&1 ||
  { cat "$work/ignored.log" >&2; fail "ignore された dir のある repo で done にできない"; }
grep -qF '](../issues/347-refactor-a.md)' "$d211/bigdeps/ref.md" || fail "ignore されたファイルの中の参照を書き換えた"
grep -qF '](../issues/done/347-refactor-a.md)' "$d211/docs/untracked.md" ||
  fail "ignore されていない未追跡のファイルの中の参照を張り直していない"

# 2.12 issues/ が ignore されている repo でも、issues/ の中は全部歩く (走査の一覧には載らない)。
#      一覧の最後の行を symlink (zz.md) にしておく。一覧を読む関数が最後の行で rc≠0 を返すと、set -e で issues/ の find まで届かない
d212="$work/issues-ignored"; mkdir -p "$d212"; make_fixture "$d212"
git -C "$d212" rm -rq --cached issues && printf 'issues/\n' > "$d212/.gitignore"
ln -s README.md "$d212/zz.md"
git -C "$d212" add .gitignore zz.md && git -C "$d212" -c user.email=t@t -c user.name=t commit -qm ignore-issues
last212="$(GIT_CONFIG_GLOBAL=/dev/null git -C "$d212" ls-files -z -co --exclude-standard | tr '\0' '\n' | tail -1)"
[ "$last212" = zz.md ] || fail "2.12 の前提: 一覧の最後の行が zz.md でない ($last212)"
GIT_CONFIG_GLOBAL=/dev/null ISSUES_DIR="$d212/issues" "$SCRIPT" 347 > "$work/issues-ignored.log" 2>&1 ||
  { cat "$work/issues-ignored.log" >&2; fail "issues/ が ignore された repo で done にできない"; }
grep -qF '](done/347-refactor-a.md)' "$d212/issues/345-retro-c.md" ||
  fail "issues/ が ignore された repo: issues/ の中の参照を張り直していない"

# 2.13 git の repo でない dir でも木を全部歩いて送れる
d213="$work/nogit"; mkdir -p "$d213"; make_fixture "$d213"; rm -rf "$d213/.git"
ISSUES_DIR="$d213/issues" "$SCRIPT" 347 > "$work/nogit.log" 2>&1 ||
  { cat "$work/nogit.log" >&2; fail "git の repo でない dir で done にできない"; }
grep -qF '](../issues/done/347-refactor-a.md)' "$d213/docs/g.md" ||
  fail "git の repo でない dir: issues/ の外の参照を張り直していない"

# 2.14 追跡された symlink は走査に渡さない。docs/0alias.md (docs/sub/z.md への link) を渡すと、z.md の中身を
#      docs/ から解いて書き込む。z.md の参照を docs/ から解くと移した issue を指す形にしておく
d214="$work/symlink"; mkdir -p "$d214/docs/sub"; make_fixture "$d214"
printf -- '- [x](../issues/347-refactor-a.md)\n' > "$d214/docs/sub/z.md"
ln -s sub/z.md "$d214/docs/0alias.md"
git -C "$d214" add docs && git -C "$d214" -c user.email=t@t -c user.name=t commit -qm alias
GIT_CONFIG_GLOBAL=/dev/null ISSUES_DIR="$d214/issues" "$SCRIPT" 347 > "$work/symlink.log" 2>&1 ||
  { cat "$work/symlink.log" >&2; fail "symlink のある repo で done にできない"; }
grep -qF '](../issues/347-refactor-a.md)' "$d214/docs/sub/z.md" ||
  fail "symlink 越しに、指す先のファイルを symlink の dir から解いて書き換えた"

# 2.15 ISSUES_DIR の親が、外側の repo の ignore された dir の中にある (repo の root でない) なら、木を全部歩く。
#      外側の repo の一覧を使うと、ls-files は rc=0 で空を返し、issues/ の外の参照を探さないまま緑になる
d215="$work/outer"; mkdir -p "$d215"; git -C "$d215" init -q; printf 'inner/\n' > "$d215/.gitignore"
mkdir -p "$d215/inner"; make_fixture "$d215/inner"; rm -rf "$d215/inner/.git"
GIT_CONFIG_GLOBAL=/dev/null ISSUES_DIR="$d215/inner/issues" "$SCRIPT" 347 > "$work/outer.log" 2>&1 ||
  { cat "$work/outer.log" >&2; fail "外側の repo の ignore された dir の中で done にできない"; }
grep -qF '](../issues/done/347-refactor-a.md)' "$d215/inner/docs/g.md" ||
  fail "外側の repo の ignore された dir の中: issues/ の外の参照を張り直していない"

# ---------------------------------------------------------------------------
# 3. 着手前に既に赤いなら何も動かさない (自分の変更のせいに見える赤を作らない)
# ---------------------------------------------------------------------------
d3="$work/redbase"; mkdir -p "$d3"; make_fixture "$d3"
printf -- '- [broken](../_claude/rules/nonexistent.md)\n' >> "$d3/issues/345-retro-c.md"
if ISSUES_DIR="$d3/issues" "$SCRIPT" 347 > "$work/redbase.log" 2>&1; then
  fail "baseline が赤なのに着手した"
fi
[ -f "$d3/issues/347-refactor-a.md" ] || fail "baseline 赤なのに移動していた"
[ -L "$d3/issues/next/347-refactor-a.md" ] || fail "baseline 赤なのに claim を消していた"

# ---------------------------------------------------------------------------
# 4. 変異: 手順を 1 つずつ外すと、対応する検査が赤くなり **元へ戻る**
# ---------------------------------------------------------------------------
check_mutant() {  # $1=名前 $2=sed 式 $3=赤くなるべき検査のキーワード
  local name expr want fake dm before after
  name="$1"; expr="$2"; want="$3"
  dm="$work/mut-$name"; mkdir -p "$dm"; make_fixture "$dm"
  before="$(snapshot "$dm")"
  fake="$(make_fake_root "root-$name" "$expr")" || exit 1
  # 🚨 変異が当たっていることを先に確かめる。当たっていない変異の緑を「守られていない」と
  # 読むと、効いている手順を作り替える方向に走る (mutation-verify-new-tests.md 手順 1.6)
  if diff -q "$SCRIPT" "$fake/scripts/issue_done.sh" >/dev/null; then
    fail "変異 [$name] が当たっていない (sed の当て先がずれた)"
  fi
  bash -n "$fake/scripts/issue_done.sh" 2>/dev/null ||
    fail "変異 [$name] が構文エラー (red でも green でもない。当て直すこと)"
  if ISSUES_DIR="$dm/issues" "$fake/scripts/issue_done.sh" 347 > "$work/mut-$name.log" 2>&1; then
    fail "変異 [$name] が緑のまま通った (この手順は誰も守っていない)"
  fi
  grep -q "$want" "$work/mut-$name.log" ||
    { cat "$work/mut-$name.log" >&2; fail "変異 [$name] は赤くなったが、想定した検査 ($want) ではない"; }
  after="$(snapshot "$dm")"
  [ "$before" = "$after" ] ||
    { diff <(printf '%s\n' "$before") <(printf '%s\n' "$after") >&2 || true
      fail "変異 [$name] で rollback が効いていない (半端な状態で終わった)"; }
}

# ② claim symlink の削除を外す → next の目印が dangling になる
check_mutant no-unclaim 's|^  if \[ -L "$claim" \]; then$|  if false; then|' \
  '目印の指す先が通常ファイルとして存在しない'
# ③ 移した本文の張り直しを外す → 本文の上向きリンクが 1 段足りない
check_mutant no-rebase-self 's|^\( *\)rebase_file "$dest" .*|\1:|' \
  'リンクが解決しない'
# ④ 他ファイルからの参照の張り直しを外す → 参照元のリンクが切れる
check_mutant no-rebase-inbound 's|if rebase_file "$other" .*; then|if false; then|' \
  'リンクが解決しない'
# ④ の走査を issues/ に狭める → issues/ の外 (docs/) の参照が切れるが、2 本のリンク検査は
#    そこを見ないので **事後条件だけが**これを捕まえる
check_mutant narrow-scan \
  "s|done < <(scan_candidates \"\$base\")|done < <(find \"\$ISSUES_DIR\" -type f -name '*.md' -print \| sort)|" \
  '移動前のパスを指したままの参照'
# 判定より前で異常終了する → trap が rollback を回す
check_mutant abort-before-verdict 's|^  verdict=0$|  exit 3|' \
  '判定の前に中断された'
# 母集合の走査を空にする → **触る前に** canary が落とす。
# 🚨 これが無いと、手順 4 も事後条件も「何もせず 0 件 = 緑」になる。オラクル側の awk にだけ
# canary があり、母集合の破損は誰も見ていなかった
check_mutant empty-scan 's|^  scan_files \| grep_files "$1"$|  return 0|' \
  '母集合の走査が壊れている'

# 一覧のパスの結合を壊す → 一覧の側だけで引く canary が **触る前に** 落とす (元の canary は src を issues/ の find から見つけて通る)
check_mutant list-join-broken \
  's|printf .%s\\0. "$BASE_DIR/$p"; done < "$scan_rel"|printf "%s\\0" "$BASE_DIR/x$p"; done < "$scan_rel"|' \
  '一覧の側で自分自身を見つけられない'

# ③ のバナー除去を外す → done/ にバナーが残る。issue_done.sh 自身の判定 (リンク検査) は見ないので緑のまま終わり、
#    捕まえるのは上の banner_check とバナー検査 (目印の無いバナー) の 2 つ
db="$work/mut-banner"; mkdir -p "$db"; make_fixture "$db"
fake_b="$(make_fake_root root-banner 's|^  awk -v mode=strip -f "$BANNER_AWK" "$dest" .*|  banner_rc=1|')" || exit 1
diff -q "$SCRIPT" "$fake_b/scripts/issue_done.sh" >/dev/null && fail "変異 [no-banner-strip] が当たっていない"
ISSUES_DIR="$db/issues" "$fake_b/scripts/issue_done.sh" 347 > "$work/mut-banner.log" 2>&1 ||
  { cat "$work/mut-banner.log" >&2; fail "変異 [no-banner-strip] が移動そのものを落とした (想定は緑のまま終わる)"; }
if banner_check "$db/issues/done/347-refactor-a.md"; then fail "変異 [no-banner-strip] を banner_check が捕まえない"; fi
if "$ROOT_DIR/tests/issues/test_next_claims_have_banner.sh" "$db/issues" >/dev/null 2>&1; then
  fail "変異 [no-banner-strip] をバナー検査 (目印の無いバナー) が捕まえない"
fi

# ---------------------------------------------------------------------------
# 5. 変異: 書き換えロジックそのものを壊すと canary が **触る前に** 落とす
# ---------------------------------------------------------------------------
dc="$work/mut-canary"; mkdir -p "$dc"; make_fixture "$dc"
before_c="$(snapshot "$dc")"
fake_c="$(make_fake_root root-canary 's|^  return nl frag$|  return lnk|' lib/issue_done_links.awk)" || exit 1
if ISSUES_DIR="$dc/issues" "$fake_c/scripts/issue_done.sh" 347 > "$work/mut-canary.log" 2>&1; then
  fail "変異 [canary] が緑のまま通った"
fi
grep -q '✗ canary' "$work/mut-canary.log" ||
  { cat "$work/mut-canary.log" >&2; fail "canary ではなく後段で落ちた (触る前に止まっていない)"; }
[ "$before_c" = "$(snapshot "$dc")" ] || fail "canary で落ちたのに fixture が変わっている"

# 4 桁の番号 (1000 番以降) も受ける
d4="$work/four"; mkdir -p "$d4"; make_fixture "$d4"
printf '# f\n' > "$d4/issues/1000-feat-f.md"
git -C "$d4" add -A; git -C "$d4" -c user.email=t@t -c user.name=t commit -qm four
ISSUES_DIR="$d4/issues" "$SCRIPT" 1000 > "$work/four.log" 2>&1 || { cat "$work/four.log" >&2; fail "4 桁の番号 1000 を done にできない"; }
[ -f "$d4/issues/done/1000-feat-f.md" ] || fail "1000 が done/ へ移っていない"

# 番号はゼロ埋めの有無を問わない (新規は 4 桁、既存の 3 桁はそのまま。316 で 0316-*.md を、0346 で 346-*.md を引く)。同じ数の 2 件は衝突として止まる
dz="$work/zeropad"; mkdir -p "$dz"; make_fixture "$dz"
printf '# 0316\n' > "$dz/issues/0316-bug-z.md"
printf '# 346\n' > "$dz/issues/346-bug-y.md"
git -C "$dz" add -A; git -C "$dz" -c user.email=t@t -c user.name=t commit -qm zeropad
ISSUES_DIR="$dz/issues" "$SCRIPT" 316 0346 > "$work/zeropad.log" 2>&1 || { cat "$work/zeropad.log" >&2; fail "ゼロ埋めの違う番号で done にできない"; }
[ -f "$dz/issues/done/0316-bug-z.md" ] && [ -f "$dz/issues/done/346-bug-y.md" ] || fail "ゼロ埋めの違う番号の issue が done/ へ移っていない"
dc2="$work/zeropad-dup"; mkdir -p "$dc2"; make_fixture "$dc2"
printf '# a\n' > "$dc2/issues/0316-bug-a.md"; printf '# b\n' > "$dc2/issues/316-bug-b.md"
git -C "$dc2" add -A; git -C "$dc2" -c user.email=t@t -c user.name=t commit -qm dup
if ISSUES_DIR="$dc2/issues" "$SCRIPT" 316 > "$work/zeropad-dup.log" 2>&1; then fail "同じ数の 2 件 (316 と 0316) を衝突として止めない"; fi
grep -qF '番号の衝突' "$work/zeropad-dup.log" || { cat "$work/zeropad-dup.log" >&2; fail "同じ数の 2 件で、衝突と出していない"; }

# 入れ子の issues/ (obaket の macOS/issues/) は扱わない。見つからない issue が入れ子にあれば場所を出し、別の repo (submodule) の dir は出さない
d5="$work/nested"; make_fixture "$d5"
mkdir -p "$d5/macOS/issues" "$d5/vendor"
printf '# 950 (feat): n\n' > "$d5/macOS/issues/950-feat-n.md"
printf '# 0951 (feat): p\n' > "$d5/macOS/issues/0951-feat-p.md"
git -C "$d5" add -A && git -C "$d5" -c user.email=t@t -c user.name=t commit -qm nested
git -C "$d5/vendor" init -q && mkdir -p "$d5/vendor/issues" && printf '# 950 (feat): v\n' > "$d5/vendor/issues/950-feat-v.md"
if ISSUES_DIR="$d5/issues" "$SCRIPT" 950 > "$work/nested.log" 2>&1; then fail "入れ子の issues/ にしか無い issue を受け付けた"; fi
grep -q '^macOS/issues/950-feat-n.md$' "$work/nested.log" || { cat "$work/nested.log" >&2; fail "入れ子の issue の場所を出していない"; }
! grep -q 'vendor/issues' "$work/nested.log" || { cat "$work/nested.log" >&2; fail "別の repo の issues/ の issue を出した"; }
[ -f "$d5/macOS/issues/950-feat-n.md" ] || fail "入れ子の issue を動かした"
if ISSUES_DIR="$d5/issues" "$SCRIPT" 951 > "$work/nested-pad.log" 2>&1; then fail "入れ子の issues/ にしか無い 0951 を受け付けた"; fi
grep -q '^macOS/issues/0951-feat-p.md$' "$work/nested-pad.log" || { cat "$work/nested-pad.log" >&2; fail "入れ子のゼロ埋めの issue の場所を 951 で出していない"; }

# repo が自分の完了の道具 (bin/issue-done) を持つなら、cwd から呼んだときはそれを案内して何も動かさない。ISSUES_DIR を指定したら案内しない
d6="$work/owntool"; make_fixture "$d6"
mkdir -p "$d6/bin" && printf '#!/bin/sh\n' > "$d6/bin/issue-done" && chmod +x "$d6/bin/issue-done"
rc=0; (cd "$d6" && "$SCRIPT" 347) > "$work/owntool.log" 2>&1 || rc=$?
[ "$rc" -eq 2 ] || { cat "$work/owntool.log" >&2; fail "自分の完了の道具を持つ repo で rc=$rc (2 を期待)"; }
grep -qF "$(cd "$d6" && pwd -P)/bin/issue-done を使う" "$work/owntool.log" || { cat "$work/owntool.log" >&2; fail "repo の完了の道具を案内していない"; }
[ -f "$d6/issues/347-refactor-a.md" ] && [ -L "$d6/issues/next/347-refactor-a.md" ] || fail "自分の完了の道具を持つ repo で issue を動かした"
(cd "$d6" && ISSUES_DIR="$d6/issues" "$SCRIPT" 347) > "$work/owntool-explicit.log" 2>&1 ||
  { cat "$work/owntool-explicit.log" >&2; fail "ISSUES_DIR を指定したのに repo の完了の道具へ案内した"; }
[ -f "$d6/issues/done/347-refactor-a.md" ] && [ ! -e "$d6/issues/347-refactor-a.md" ] || fail "ISSUES_DIR を指定したのに 347 を done/ へ移していない"

printf '✓ issue_done.sh: 正常系 (global / group / 4 桁の番号 / ゼロ埋めの有無を問わない番号と同じ数の衝突 / repo root からの参照 / 追跡外 claim / repo の中の FIFO で止まらない / 参照探しは git の一覧 (ignore を除き未追跡を含む・issues/ は全部・symlink を渡さない・git の外と repo の root でない dir は木を全部) / epic の深い置き場を拒否 / --help / ISSUES_DIR なしは cwd の repo・repo の外は拒否・継承した GIT_DIR を無視) / 入れ子の issues/ の案内 / repo の完了の道具への案内 / baseline 赤の拒否 / 変異 9 本 (claim 削除・本文の張り直し・参照の張り直し・走査範囲・判定前の中断・母集合の空振り・一覧の結合・canary・バナー除去) すべて red (バナー除去は検査側で red。それ以外は rollback 済み)\n'
