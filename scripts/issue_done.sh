#!/usr/bin/env bash
# issue_done.sh — issue を done/ へ送る 4 手順を 1 コマンドに寄せる。
#
#   scripts/issue_done.sh <NNN> [<NNN>...]   (他の repo でも、その repo の中から ~/dotfiles/scripts/issue_done.sh で呼べる)
#
# ## なぜ 1 本に寄せるか
#
# done/ へ移すには複数の操作が要るのに、**どれも人が覚えているだけ**だった。実測 2026-09-09
#: 1 セッションで 12 件を送り、**4 回**取りこぼした (claim symlink の消し忘れ 2 回 /
# 相対リンクの depth 調整 2 回)。うち 1 回は CI の Tests を赤くした。
# 検査 (tests/issues/test_*.sh) は「落とした後」にしか気づかせてくれない。
#
# ## やること (4 つ。実測すると 4 つ目が要る)
#
#   1. 実体を見つけて対応する done/ へ `git mv`
#      (global issue → issues/done/ / group issue → issues/epic/<name>/done/)
#   2. `next/` の claim symlink があれば `git rm` (残すと dangling で test_next_links_valid.sh が赤)
#   3. 移した本文の相対リンクを**新しい位置から**張り直す (issues/ 起点で書かれているので 1 段ずれる)。
#      あわせて本文冒頭の担当者バナー (`> 🚨 **担当中: …**`) を外す (規則は scripts/lib/claim_banner.awk)
#   4. 🚨 **他の issue から張られている「この issue へのリンク」も張り直す**。
#      実測すると必要 (例: issues/345 が `](347-….md)` で参照しており、347 を動かすと
#      その 1 本が切れて test_issue_links_valid.sh が赤くなる)。3 だけでは CI は緑にならない
#
# ## 3 と 4 は同じ計算の裏表なので 1 つの awk に寄せた
#
# 「ファイル F の中のリンク L」は dir(F) からの相対。やることは常に
#   ① L を **解決前のディレクトリ**で絶対化して指し先 T を出す
#   ② T が今回動かす issue そのものなら移動後のパスへ差し替える
#   ③ **解決後のディレクトリ**から T への相対に書き直す
# だけで、移動した当人 (①と③のディレクトリが違う) と他のファイル (同じ) を同じコードが扱う。
# 素朴に「`](../` を `](../../` へ置換」にすると、`](done/312-x.md)` のような**下向きの
# リンク**を落とす (実在する形。issues/340 が done/312 を指している)。
#
# ## 検出しない形 (意図的。ここに該当するものは review の責務)
#
#   - **URL エンコードされたリンク** (`](../issues/%33%34%37-x.md)`)。書き換えも検出もしない。
#     `test_issue_links_valid.sh` の抽出も同じく見ないので**一貫**しており、人が書く形でもない
#     (実測 2026-09-10: rc=0 で旧パスのまま残る)
#   - **`](…)` の形をしていない裸のパス** (`` `issues/226-x.md` `` のような散文・インラインコード)。
#     テストの fixture (`issues/030-feat-a.md` 等) が同じ形をしているので機械置換は誤検出する。
#     現存ぶんは手で直した (2026-09-10)
#   - **本文が binary と判定される issue** (先頭行に NUL 等)。母集合の canary が
#     「自分自身を見つけられない」で **fail-closed** して着手しない。md に NUL が入っている
#     時点で異常なので、止める側で正しい
#
# ## 安全機構 (adversarial-review-own-safeguards.md)
#
#   - **canary**: 本走査と同じ awk に既知の入力を通し、既知の答えが出ることを**触る前に**固定する。
#     抽出が空を返すと「1 件も書き換えないまま成功」になるので、そこを塞ぐ
#   - **baseline**: 触る前にリンク検査を回し、**既に赤いなら着手しない** (判定不能を緑に畳まない)
#   - **rollback**: 移動後の検査が赤なら、やった操作を逆順に戻す (半端な状態で終わらせない)。
#     戻しは `git checkout --` を使わず**逆操作を明示**する (並行セッションの未コミット変更を
#     巻き込まないため。mutation-verify-new-tests.md「復元の作法」)
#
# ## 手順 4 の走査は **repo 全体**
#
# `issues/` の中だけを走査していたら、`docs/nvim-ruby-lsp.md` のように**外から issue を指す
# 参照**が黙って切れた (実測: 332 を done へ送ったときに切れたリンクが現存していた)。
# しかも 2 本のリンク検査は `issues/` しか見ないので **rc=0 の ✓ のまま壊れる**。
# よって走査は repo 全体へ広げ、**「移動前のパスを指す参照が repo に 0 件」**を移動後の
# 事後条件として自前で確かめる (検査側の射程は issues/ に閉じたまま)。
# git の repo では ignore されたファイル (node_modules・tmp/ など) は歩かない (`SCAN_LIST` の注記)。
#
# ## 塞いだ 2 件 (2026-09-10)
#
#   relbase が repo root 直下のファイルで絶対パスを返し、そこからの参照だけが
#        書き換えられないまま「stale 0 件」で緑になっていた
#   scan_candidates (母集合) に canary が無く、走査が空振りしても緑だった。
#        オラクル側の awk にだけ canary があり、母集合の破損は誰も見ていなかった
#
# ## 変異検証で red を確認した箇所 (2026-09-10)
#
#   手順 2 を外す → test_next_links_valid.sh が red / 手順 3 を外す・手順 4 を外す →
#   test_issue_links_valid.sh が red / 手順 4 の走査を issues/ に狭める → 事後条件が red。
#   詳細は tests/issues/test_issue_done.sh。
#
# 検査対象ディレクトリは第 1 引数ではなく **ISSUES_DIR** で差し替える (テスト・変異検証用)。
# ISSUES_DIR を repo 外の fixture へ向けると、その fixture の git repo に対して操作する。
set -euo pipefail
unset CDPATH
# 🚨 awk (リンクの張り直し・担当者バナーの除去) は UTF-8 のロケールだと、不正なバイトを含む本文で止まる (rc=2)。張り直しの awk が止まると
# `|| true` で握り潰されて「リンクが解決しない」という別の理由で落ちる。判定はどれもバイト列の一致なので C で読む
export LC_ALL=C

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)" # 道具の置き場 (dotfiles)。操作する repo ではない
# shellcheck source=scripts/lib/repo_issue_tools.sh
. "$ROOT_DIR/scripts/lib/repo_issue_tools.sh" || { echo "issue_done: scripts/lib/repo_issue_tools.sh を読めない" >&2; exit 2; }
BANNER_AWK="$ROOT_DIR/scripts/lib/claim_banner.awk" # 担当者バナーの判定規則 (tests/issues/test_next_claims_have_banner.sh と共用)
# 🚨 hook などから継承した GIT_DIR / GIT_WORK_TREE は `git -C` より優先され、repo の解決も移動も別の repo に向く
# shellcheck source=bin/lib/git_location_env.sh
. "$ROOT_DIR/bin/lib/git_location_env.sh" ||
  { echo "issue_done: bin/lib/git_location_env.sh を読めない" >&2; exit 2; }
git_location_env_unset || { echo "issue_done: 継承した git の場所の環境変数 (GIT_DIR など) を外せない" >&2; exit 2; }

usage() {
  cat >&2 <<'USAGE'
usage: scripts/issue_done.sh <NNN> [<NNN>...]

  issue を done/ へ送る (移動 / claim symlink の削除 / 本文リンクの張り直しと担当者バナーの削除 /
  他 issue からの参照の張り直し) を 1 コマンドで行い、リンク検査が落ちたら移動を戻す。
  参照は repo 全体から探す。git の repo では ignore されたファイル (node_modules・tmp/ など) の中の参照は張り直さない
  (issues/ は ignore されていても全部探す)。
  <NNN> はゼロ埋めの有無を問わない (316 で 0316-*.md も 316-*.md も引く。両方あれば番号の衝突として止まる)。

  ISSUES_DIR=<dir>   検査・操作の対象ディレクトリ (未設定なら cwd の git repo の root の issues)

  ISSUES_DIR を指定せずに呼んで、repo が bin/issue-done を持つなら、それを案内して何もせずに止まる (rc=2)。
  入れ子の issues/ (obaket の macOS/issues/ など) は扱わない。見つからない issue が入れ子にあれば場所を出す
USAGE
}

# リンク書き換えの本体。canary と本走査と事後条件のオラクルが**全部**この awk を通る。
# 読み方 (どのリンクを対象にするか) は scripts/lib/issue_links.awk、張り直しの規則は scripts/lib/issue_done_links.awk
# (obaket の bin/issue-done・bin/issue-resolve-link-conflicts も同じ 2 本を読む)。
#   -v old_base / -v new_base / -v moved_old / -v moved_new / -v report=1 -v want=<repo 相対> の意味は issue_done_links.awk の冒頭
AWK_LINKS=(-f "$ROOT_DIR/scripts/lib/issue_links.awk" -f "$ROOT_DIR/scripts/lib/issue_done_links.awk")
for f in "$ROOT_DIR/scripts/lib/issue_links.awk" "$ROOT_DIR/scripts/lib/issue_done_links.awk"; do
  [ -r "$f" ] || { echo "issue_done: $f を読めない" >&2; exit 2; }
done

# rebase_file <file> <old_base> <new_base> <moved_old> <moved_new>
# 書き換えたら 0、変化が無ければ 1 を返す。書き込みは一時ファイル経由 (途中で死んでも半端に残さない)
rebase_file() {
  local f="$1" old_base="$2" new_base="$3" moved_old="$4" moved_new="$5" tmp rc=0
  tmp="$(mktemp "${TMPDIR:-/tmp}/issue_done.XXXXXX")"
  awk -v old_base="$old_base" -v new_base="$new_base" \
      -v moved_old="$moved_old" -v moved_new="$moved_new" \
      "${AWK_LINKS[@]}" "$f" > "$tmp" 2>"$tmp.err" || { rm -f "$tmp" "$tmp.err"; return 2; }
  if grep -q '^REWROTE ' "$tmp.err" 2>/dev/null; then
    cat "$tmp" > "$f"
  else
    rc=1
  fi
  rm -f "$tmp" "$tmp.err"
  return "$rc"
}

# ---------------------------------------------------------------------------
# canary — 本走査と同じ awk に既知の入力を通し、既知の答えが出ることを触る前に固定する。
# 🚨 式をコピーして別に書かないこと (コピーすると本走査の破損を検出しない)。
# ---------------------------------------------------------------------------
canary() {
  local got want
  # shellcheck disable=SC2016  # canary の入力。バッククォート内の `](path.md)` を
  #   リテラルで渡すのが主眼 (展開させると検査対象の形が変わる)
  got="$(printf '%s\n' \
    '上向き: [rule](../_claude/rules/x.md)' \
    '下向き: [old](done/312-x.md)' \
    '当人へ: [self](345-retro.md)' \
    'アンカー: [a](../docs/y.md#sec)' \
    '外部: [u](https://example.com/z.md)' \
    'インライン: `](path.md)` は書式の説明' \
    '```sh' \
    'フェンス内: [f](../_claude/rules/x.md)' \
    '```' \
    '~~~' \
    'チルダフェンス内: [t](../_claude/rules/x.md)' \
    '~~~' \
    | awk -v old_base="issues" -v new_base="issues/done" \
          -v moved_old="issues/345-retro.md" -v moved_new="issues/done/345-retro.md" \
          "${AWK_LINKS[@]}" 2>/dev/null)"
  # shellcheck disable=SC2016  # fixture の期待値。リテラルとして比較する
  want='上向き: [rule](../../_claude/rules/x.md)
下向き: [old](312-x.md)
当人へ: [self](345-retro.md)
アンカー: [a](../../docs/y.md#sec)
外部: [u](https://example.com/z.md)
インライン: `](path.md)` は書式の説明
```sh
フェンス内: [f](../_claude/rules/x.md)
```
~~~
チルダフェンス内: [t](../_claude/rules/x.md)
~~~'
  if [ "$got" != "$want" ]; then
    printf '✗ canary: リンク書き換えの結果が想定と違う (書き換えロジックが壊れている)\n' >&2
    diff <(printf '%s\n' "$want") <(printf '%s\n' "$got") >&2 || true
    return 1
  fi
  # 逆向き (動かした当人以外のファイルから、動いた issue を指す) も同じ awk で固定する
  got="$(printf '%s\n' '参照: [x](347-x.md) と [y](340-y.md)' \
    | awk -v old_base="issues" -v new_base="issues" \
          -v moved_old="issues/347-x.md" -v moved_new="issues/done/347-x.md" \
          "${AWK_LINKS[@]}" 2>/dev/null)"
  if [ "$got" != '参照: [x](done/347-x.md) と [y](340-y.md)' ]; then
    printf '✗ canary: 他ファイルからの参照の張り直しが想定と違う: %s\n' "$got" >&2
    return 1
  fi
  # 動かした issue と無関係なリンクは、冗長な書き方 (`./` 入り) でも触らない。
  # 触ると移動と無関係な差分が commit に混ざる
  got="$(printf '%s\n' '無関係: [z](./done/311-b.md)' \
    | awk -v old_base="issues" -v new_base="issues" \
          -v moved_old="issues/347-x.md" -v moved_new="issues/done/347-x.md" \
          "${AWK_LINKS[@]}" 2>/dev/null)"
  if [ "$got" != '無関係: [z](./done/311-b.md)' ]; then
    printf '✗ canary: 無関係なリンクを書き換えている: %s\n' "$got" >&2
    return 1
  fi
  # report モード (事後条件のオラクル) も同じ awk で固定する
  got="$(printf '%s\n' '[a](347-x.md) [b](done/311-b.md)' \
    | awk -v old_base="issues" -v new_base="issues" -v report=1 -v want="issues/347-x.md" \
          "${AWK_LINKS[@]}" 2>/dev/null)"
  if [ "$got" != 'HIT 347-x.md' ]; then
    printf '✗ canary: report モードが想定と違う: %s\n' "$got" >&2
    return 1
  fi
  return 0
}

# banner_only_removed <元> <除去後>: 差が「元からの 1〜2 行の削除」だけなら 0 (バナー行と直後の空行)
banner_only_removed() {
  local d
  d="$(diff -- "$1" "$2")" && return 1 # 差が無いのに外したと言っている
  [ "$(grep -c '^>' <<< "$d")" -eq 0 ] || return 1
  ! grep -q '^\\ No newline' <<< "$d" || return 1
  case "$(grep -c '^<' <<< "$d")" in 1 | 2) return 0 ;; *) return 1 ;; esac
}

# 追跡されているか (追跡外へ git mv / git rm を打つと rc=128 で落ちる)
tracked() { git "${GIT_DIR_ARG[@]}" ls-files --error-unmatch -- "$1" >/dev/null 2>&1; }

# repo 相対のディレクトリ名 (awk の old_base / new_base に渡す形)。
# 🚨 末尾スラッシュ付きの prefix で剥がさない。**そのファイルが repo root 直下**だと
# d == BASE_DIR で `${d#"$BASE_DIR/"}` は一致せず、絶対パスがそのまま old_base に入る。
# すると normalize が `Users/koji/dotfiles/issues/347-x.md` を作って moved_old と一致せず、
# **書き換えも HIT 判定も起きないのに「stale 0 件」で緑**になる (
# 実測: repo root の README.md からの参照だけが張り直されず rc=0 だった)。
# 🚨 **前提: 引数は BASE_DIR 配下のパスであること。** `${d#"$BASE_DIR"}` は
# `BASE_DIR=/a/b` に対して `/a/bc/x` を渡すと `c/x` を返す (別パスの接頭辞になる形)。
# 今の呼び出し元は 2 つとも `scan_candidates` の出力 = `$BASE_DIR` を歩いた結果なので
# 構造的に到達しない。**別の呼び出し元をここへ足すなら、この前提を先に確かめること**
# (到達不能だが、到達不能である理由が呼び出し側にしか無い)。
relbase() {
  local d
  d="$(cd "$(dirname "$1")" && pwd -P)"
  d="${d#"$BASE_DIR"}"
  printf '%s' "${d#/}"
}

# 手順 4 / 事後条件の母集合: repo の中の「そのファイル名を含むテキストファイル」。
# 歩く範囲は scan_files。issues/ は移動でファイルが動くので毎回 find で歩き直し、それ以外は起動時に控えた一覧 ($SCAN_LIST) を使う
scan_candidates() {
  scan_files | grep_files "$1"
}

# 名指ししたファイル (NUL 区切り) のうち $1 を含むテキストファイル
grep_files() {
  xargs -0 grep -lF --binary-files=without-match -D skip -- "$1" 2>/dev/null | sort -u || true
}

# 🚨 symlink を渡さない。grep は引数に名指ししたファイルの symlink をたどるので、指す先の中身が symlink の
# パスで候補に入り、手順 4 が相対リンクを symlink の置き場の dir から解いて、指す先へ書き込む (指す先自身は別に候補に入る)。
# FIFO・device も `-f` で外す (grep は FIFO を開くと書き手が来るまで待ち続ける)
scan_files() {
  if [ -n "$SCAN_LIST" ]; then
    scan_list_files
    find "$ISSUES_DIR" -type f -print0
  else
    find "$BASE_DIR" -path "$BASE_DIR/.git" -prune -o -type f -print0
  fi
}

# 起動時に控えた一覧のうち、今在る通常ファイル (symlink を除く)。消えたファイル・submodule や入れ子の repo の dir の行もここで落ちる
# 🚨 `[ … ] && printf` で書かない。最後の行が通常ファイルでないと関数が rc=1 で終わり、`< <(scan_candidates …)` の中
# (set -e を引き継ぐ) で scan_files がそこで止まって、後ろの issues/ の find が走らない
scan_list_files() {
  local p
  while IFS= read -r -d '' p; do
    if [ -f "$p" ] && [ ! -L "$p" ]; then printf '%s\0' "$p"; fi
  done < "$SCAN_LIST"
}

# $1 (BASE_DIR の下の絶対パス) が git の一覧に載っているか。結合する前の一覧 (BASE_DIR 相対) と比べる。
# 結合した方 ($SCAN_LIST) と比べると、結合の誤りでこの判定も外れ、一覧の側の canary が黙って飛ばされる
in_scan_list() {
  local p rel="${1#"$BASE_DIR/"}"
  while IFS= read -r -d '' p; do [ "$p" != "$rel" ] || return 0; done < "$scan_rel"
  return 1
}

# 事後条件のオラクル: want (repo 相対) を指す参照がまだ残っていれば列挙する。
# 判定は本走査と同じ awk (report モード) を通す — 式をコピーすると本走査の破損を検出しない
stale_ref_report() {
  local needle="$1" want="$2" f hit
  while IFS= read -r f; do
    [ -n "$f" ] || continue
    while IFS= read -r hit; do
      [ -n "$hit" ] || continue
      printf '%s: %s\n' "${f#"$BASE_DIR/"}" "${hit#HIT }"
    done < <(awk -v old_base="$(relbase "$f")" -v new_base="$(relbase "$f")" \
                 -v report=1 -v want="$want" "${AWK_LINKS[@]}" "$f" 2>/dev/null)
  done < <(scan_candidates "$needle")
}

run_link_tests() {
  local out rc=0
  out="$("$ROOT_DIR/tests/issues/test_issue_links_valid.sh" "$ISSUES_DIR" 2>&1)" || rc=1
  printf '%s\n' "$out" > "$TESTLOG/links.txt"
  out="$("$ROOT_DIR/tests/issues/test_next_links_valid.sh" "$ISSUES_DIR" 2>&1)" || rc=1
  printf '%s\n' "$out" > "$TESTLOG/next.txt"
  return "$rc"
}

[ $# -gt 0 ] || { usage; exit 2; }
# 🚨 --help は番号検証より先に見る。後ろに置くと `issue_done.sh 347 --help` が
# 「347 を処理せず rc=0」= 成功に見える無操作になる
for n in "$@"; do
  case "$n" in -h|--help) usage; exit 0 ;; esac
done
for n in "$@"; do
  [[ "$n" =~ ^[0-9]{3,}$ ]] || { printf '✗ issue 番号は 3 桁以上の数字で指定する: %s\n' "$n" >&2; exit 2; }
done
# ISSUES_DIR が未設定なら cwd の repo の issues/ (issue_claim.sh と同じ決め方)。スクリプトの置き場から決めない:
# ~/dotfiles/scripts/issue_done.sh を他の repo から呼ぶと dotfiles の issues/ を探し、同じ番号が dotfiles にもあれば
# そちらを done へ動かす。dotfiles の worktree から本体の実体パスで呼んだときも、本体の checkout を動かす
if [ -z "${ISSUES_DIR:-}" ]; then
  repo="$(git rev-parse --show-toplevel 2>/dev/null)" ||
    { printf '✗ git の repo の中で実行するか、ISSUES_DIR を指定する (何も動かしていない)\n' >&2; exit 2; }
  ISSUES_DIR="$repo/issues"
  # repo が自分の完了の道具を持つなら、そちらが repo の決まり (入れ子の issues/・repo だけの検査) を知っている。dotfiles の手順では動かさない
  if own="$(repo_issue_tool_owned "$repo" issue-done)"; then
    printf '✗ この repo は自分の完了の道具を持つ。%s を使う (何も動かしていない)\n' "$own" >&2; exit 2
  fi
fi
while [ "${ISSUES_DIR%/}" != "$ISSUES_DIR" ]; do ISSUES_DIR="${ISSUES_DIR%/}"; done
[ -d "$ISSUES_DIR" ] || { printf '✗ 対象ディレクトリが無い: %s\n' "$ISSUES_DIR" >&2; exit 1; }
# 🚨 物理パスへ揃える。BASE_DIR は `pwd -P` で物理、find / scan_candidates の出力もここから
# 派生するので、片方だけ論理パス (macOS の /var -> /private/var 等) だと
# `$other != $dest` の比較や prefix 剥がしが静かに外れる
ISSUES_DIR="$(cd "$ISSUES_DIR" && pwd -P)"

# 規則のファイルが無いと、移動の後でバナーの判定が rc=2 になって rollback する。触る前に止める
[ -f "$BANNER_AWK" ] || { printf '✗ 担当者バナーの判定規則が無い: %s (何も動かしていない)\n' "$BANNER_AWK" >&2; exit 1; }
canary || exit 1

TESTLOG="$(mktemp -d "${TMPDIR:-/tmp}/issue_done_log.XXXXXX")"

# in_flight は「移動してから判定を通るまで」の間だけ 1。この窓で異常終了 (git の rc=128 /
# Ctrl+C / kill) すると、rollback を通らずに**半端な状態 + バックアップ消滅**で終わっていた。
# 判定の else 節だけでなく trap からも
# 同じ rollback を呼ぶ。
in_flight=0
undo_mv=0
undo_claim=0
claim_tracked=0

# 🚨 逆操作は `&&` で繋がない。`set -e` の下では AND リストの最後の要素にだけ errexit が
# 効くので、途中の 1 つ (例: 既に在る symlink への ln) が落ちると**残りの戻しが走らない**。
# 実測 2026-09-10: 変異 [no-unclaim] で「claim は消えていないのに戻そうとして ln が失敗 →
# git mv の戻しに到達せず、done/ に置き去り」が出た。各手順を独立した if で回し、
# 失敗しても次へ進んで最後に報告する。
rollback() {
  local rb_fail=0 bak_idx other
  while IFS=$'\t' read -r bak_idx other; do
    [ -n "$other" ] || continue
    cp -- "$TESTLOG/bak.$bak_idx" "$other" || rb_fail=1
  done < "$TESTLOG/touched.txt"
  [ ! -f "$TESTLOG/moved.bak" ] || cp -- "$TESTLOG/moved.bak" "$dest" || rb_fail=1
  if [ "$undo_claim" -eq 1 ] && [ ! -e "$claim" ]; then
    mkdir -p "$(dirname "$claim")" || rb_fail=1   # git rm は空になった next/ ごと消す
    if ln -s "../$base" "$claim"; then
      [ "$claim_tracked" -eq 0 ] || git "${GIT_DIR_ARG[@]}" add -- "$claim" || rb_fail=1
    else
      rb_fail=1
    fi
  fi
  if [ "$undo_mv" -eq 1 ] && [ -e "$dest" ]; then
    if tracked "$dest"; then git "${GIT_DIR_ARG[@]}" mv -f -- "$dest" "$src" || rb_fail=1
    else mv -f -- "$dest" "$src" || rb_fail=1; fi
  fi
  in_flight=0
  if [ "$rb_fail" -ne 0 ]; then
    printf '🚨 rollback が完全には戻せなかった。git status を見て手で直すこと\n' >&2
    return 1
  fi
  return 0
}

on_exit() {
  local rc=$?
  if [ "$in_flight" -eq 1 ]; then
    printf '\n🚨 判定の前に中断された (rc=%s)。移動を戻す (issue %s)\n' "$rc" "${num:-?}" >&2
    rollback || true
  fi
  rm -rf "$TESTLOG"
}
trap on_exit EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# repo 相対のパスを組み立てるための起点 (ISSUES_DIR が repo 外の fixture でも動くように、
# 「ISSUES_DIR の親」を repo root と見なす)
BASE_DIR="$(cd "$ISSUES_DIR/.." && pwd -P)"
ISSUES_REL="$(basename "$ISSUES_DIR")"
GIT_DIR_ARG=(-C "$BASE_DIR")

# 参照探しの歩く範囲。git の作業ツリーなら「追跡されているもの + ignore されていない未追跡のもの」に絞る
# (node_modules のような ignore された dir まで歩くと、大きい repo で 1 回の走査に 35 秒かかった)。
# ignore されたファイルの中の参照は張り直さない。issues/ は ignore されていても scan_files が全部歩く。
# git の外と、BASE_DIR が repo の root でないときは、木を全部歩く (SCAN_LIST を空にする)。
# 🚨 一覧を取れなかったら止める。空の一覧で続けると issues/ の外の参照を探さず、事後条件も同じ一覧を見るので緑になる
# 🚨 一覧を使うのは BASE_DIR が repo の root のときだけ。外側の repo の ignore された dir (tmp/ の下の fixture など) では
# ls-files が rc=0 で空を返し、issues/ の外を探さないまま緑になる。repo の root でなければ木を全部歩く
SCAN_LIST=""
scan_top="$(git "${GIT_DIR_ARG[@]}" rev-parse --show-toplevel 2>/dev/null || true)"
if [ -n "$scan_top" ] && [ "$(cd "$scan_top" && pwd -P)" = "$BASE_DIR" ]; then
  SCAN_LIST="$TESTLOG/scan_list"
  scan_rel="$TESTLOG/scan_list.rel"
  if ! git "${GIT_DIR_ARG[@]}" ls-files -z -co --exclude-standard > "$scan_rel"; then
    printf '✗ 参照を探すファイルの一覧 (git ls-files) を取れない (何も動かしていない)\n' >&2
    exit 1
  fi
  while IFS= read -r -d '' p; do printf '%s\0' "$BASE_DIR/$p"; done < "$scan_rel" > "$SCAN_LIST"
fi

# --- baseline: 触る前に赤いなら着手しない (自分の変更のせいに見える赤を作らない) -----------
if ! run_link_tests; then
  printf '✗ 着手前のリンク検査が既に赤い。先にそちらを直すこと (何も動かしていない)\n' >&2
  cat "$TESTLOG/links.txt" "$TESTLOG/next.txt" >&2
  exit 1
fi

for num in "$@"; do
  case "$num" in "" | ? | ?? | *[!0123456789]*) printf '✗ issue の番号は 3 桁以上の数字で指定する: %s (何も動かしていない)\n' "$num" >&2; exit 2 ;; esac
done
for num in "$@"; do
  # --- 実体を 1 件に確定させる (done/ に在るものは対象外) ---------------------------------
  # 🚨 `grep -v '/done/'` を絶対パスに当てない。**repo の置き場所**に /done/ が含まれていると
  # 実体を全部落として「見つからない」になる。判定は ISSUES_DIR からの相対で行う
  matches="$(issue_find_by_number "$ISSUES_DIR" "$num" |
    while IFS= read -r m; do
      rel="${m#"$ISSUES_DIR"/}"
      case "/$rel" in */done/*) continue ;; esac
      printf '%s\n' "$m"
    done | sort || true)"
  count="$(printf '%s' "$matches" | grep -c . || true)"
  if [ "$count" -eq 0 ]; then
    printf '✗ issue %s の実体が見つからない (探した場所: %s。既に done/ に在る?)\n' "$num" "$ISSUES_DIR" >&2
    if nested="$(repo_issue_nested_matches "$BASE_DIR" "$num")"; then
      printf '  入れ子の issues/ にある (この道具は repo 直下の issues/ だけを扱う。その repo の issues/README の完了の手順に従う):\n%s\n' "$nested" >&2
    fi
    exit 1
  fi
  if [ "$count" -ne 1 ]; then
    printf '✗ issue %s の実体が %d 件ある (番号の衝突):\n%s\n' "$num" "$count" "$matches" >&2; exit 1
  fi
  src="$matches"
  base="$(basename "$src")"
  srcdir="$(dirname "$src")"

  # group root = ISSUES_DIR か ISSUES_DIR/epic/<name>。done は必ずその直下
  rel_srcdir="${srcdir#"$ISSUES_DIR"}"; rel_srcdir="${rel_srcdir#/}"
  # 🚨 `epic/*)` は `epic/900/blocked` にも一致する。そのまま group_root にすると
  # `epic/900/blocked/done/` という**契約に無い 1 段深い done** へ黙って入る。
  # epic は固定 2 段 (issues/README.md) なので、段数まで見て弾く
  case "$rel_srcdir" in
    '' | pending | waiting | next) group_root="$ISSUES_DIR" ;;
    epic/*/pending | epic/*/waiting | epic/*/next)
      group_root="$ISSUES_DIR/$(printf '%s' "$rel_srcdir" | cut -d/ -f1,2)" ;;
    epic/*/*) printf '✗ issue %s: epic は固定 2 段。予約外の深い置き場は手で直すこと: %s\n' "$num" "$srcdir" >&2; exit 1 ;;
    epic/*) group_root="$ISSUES_DIR/$rel_srcdir" ;;
    *) printf '✗ issue %s の置き場所を解釈できない: %s\n' "$num" "$srcdir" >&2; exit 1 ;;
  esac
  destdir="$group_root/done"
  dest="$destdir/$base"
  [ ! -e "$dest" ] || { printf '✗ 移動先に同名が既に在る: %s\n' "$dest" >&2; exit 1; }

  old_base="$ISSUES_REL${srcdir#"$ISSUES_DIR"}"
  new_base="$ISSUES_REL${destdir#"$ISSUES_DIR"}"
  moved_old="$old_base/$base"
  moved_new="$new_base/$base"

  # --- 母集合の canary: 走査が空振りしていないことを**触る前に**確かめる -------------------
  # 🚨 `scan_candidates` が空を返すと、手順 4 も事後条件も「何もせず 0 件 = 緑」になる。
  # awk (report モード) には canary があったが、**母集合の作り方には無かった** ので、
  # 足したオラクルが走査と同じ壊れ方をしていた (
  # scan_candidates を空にする変異が、参照が issues/ の外だけにある fixture で緑になった)。
  # 既知の入力 = 動かす issue 自身の本文の 1 行。それで引いて自分が出なければ**判定不能**。
  needle="$(grep -m1 -v '^[[:space:]]*$' "$src" 2>/dev/null || true)"
  if [ -z "$needle" ]; then
    printf '✗ issue %s の本文が空で走査の canary を張れない。手で移すこと\n' "$num" >&2
    exit 1
  fi
  # 🚨 パイプで `grep -Fxq` へ渡さない。`-q` は一致した時点で抜けるので、上流がまだ書いている
  # 最中なら SIGPIPE で死に、`set -o pipefail` の下ではパイプライン全体が非 0 になる。
  # すると `if !` が真に転んで **正常なのに「母集合の走査が壊れている」で着手拒否**する
  # (scripts/check_pipefail_grep_q.sh が落とす形)。判定は <<< に寄せる。
  if ! grep -Fxq "$src" <<< "$(scan_candidates "$needle")"; then
    printf '✗ 母集合の走査が壊れている (自分自身を見つけられない): %s\n' "$src" >&2
    printf '  手順 4 と事後条件が空振りするので着手しない (何も動かしていない)\n' >&2
    exit 1
  fi
  # 一覧の側 (scan_list_files) は上の canary を通らずに壊れうる (src は issues/ の find からも見つかる)。
  # src が一覧に載っていれば、一覧の側だけで引いても自分が出ることを確かめる。issues/ が ignore された repo では src が一覧に載らないので、この確かめはできない
  if [ -n "$SCAN_LIST" ] && in_scan_list "$src" &&
     ! grep -Fxq "$src" <<< "$(scan_list_files | grep_files "$needle")"; then
    printf '✗ 母集合の走査が壊れている (git の一覧の側で自分自身を見つけられない): %s\n' "$src" >&2
    printf '  手順 4 と事後条件が空振りするので着手しない (何も動かしていない)\n' >&2
    exit 1
  fi

  # --- 手順 1: 移動 ------------------------------------------------------------------------
  # ここから判定を通るまでが「半端な状態になりうる窓」。trap もこのフラグを見る
  : > "$TESTLOG/touched.txt"; rm -f "$TESTLOG/moved.bak"
  undo_mv=0; undo_claim=0; claim_tracked=0
  in_flight=1
  mkdir -p "$destdir"
  if tracked "$src"; then git "${GIT_DIR_ARG[@]}" mv -- "$src" "$dest"; else mv -- "$src" "$dest"; fi
  undo_mv=1

  # --- 手順 2: claim symlink の削除 ---------------------------------------------------------
  # 🚨 claim は **追跡外であるのが通常**。glogx の issues viewer の `n` (src/glogx/issues/move.go
  # の placeNextLink) は os.Symlink するだけで git add しない。追跡外へ `git rm` を打つと
  # rc=128 で落ち、set -e でそのまま死んで **移動済みのまま dangling claim が残る**
  # (実測で再現)。追跡の有無で分ける
  claim="$group_root/next/$base"
  undo_claim=0
  if [ -L "$claim" ]; then
    claim_tracked=0
    if tracked "$claim"; then git "${GIT_DIR_ARG[@]}" rm -q --force -- "$claim"; claim_tracked=1
    else rm -f -- "$claim"; fi
    undo_claim=1
  fi

  # --- 手順 3: 移した本文のリンクを新しい位置から張り直し、冒頭の担当者バナーを外す ---------------
  # 🚨 バナーの除去は moved.bak を取った後に行う。判定が落ちたときの rollback は moved.bak から本文を戻すので、
  # 先に外すとバナーだけ戻らない。バナーは next にいる間だけの表示 (glogx の viewer も next から出すときに外す)
  cp -- "$dest" "$TESTLOG/moved.bak"
  rebase_file "$dest" "$old_base" "$new_base" "$moved_old" "$moved_new" || true
  banner_removed=0
  banner_rc=0
  awk -v mode=strip -f "$BANNER_AWK" "$dest" > "$TESTLOG/unbannered" || banner_rc=$?
  case "$banner_rc" in
    0)
      # 🚨 書き戻す前に「バナー行 (と直後の空行) を消しただけ」かを確かめる。awk は改行で終わらない最後の行に改行を足し、
      # NUL を含む行を切り詰める。それ以外の差があれば本文を書き換えずに中止する (trap が rollback する)
      if ! banner_only_removed "$dest" "$TESTLOG/unbannered"; then
        printf '✗ issue %s: 担当者バナーを外すと本文のほかの部分も変わる (改行で終わらない / NUL を含む等)。手で外すこと\n' "$num" >&2
        exit 1
      fi
      cat -- "$TESTLOG/unbannered" > "$dest"; banner_removed=1 ;; # cat で書く: inode と mode を保つ
    1) ;;
    *) printf '✗ issue %s の担当者バナーの判定に失敗した (rc=%s)\n' "$num" "$banner_rc" >&2; exit 1 ;; # trap が rollback する
  esac

  # --- 手順 4: 他の md からの「この issue への参照」を張り直す --------------------------------
  # 🚨 走査は **repo 全体** (ignore されたファイルを除く)。issues/ に閉じると、外から issue を指す参照 (docs/ など) が
  # 黙って切れる (実測: docs/nvim-ruby-lsp.md が 332 の移動で切れていた)。
  # 母集合は「ファイル名を含むファイル」に絞る (awk は `](…)` の形しか書き換えないので、
  # コメント等に名前が出るだけのファイルを通しても無害)
  idx=0
  while IFS= read -r other; do
    [ -n "$other" ] || continue
    [ "$other" != "$dest" ] || continue
    other_base="$(relbase "$other")"
    idx=$((idx + 1))
    cp -- "$other" "$TESTLOG/bak.$idx"
    if rebase_file "$other" "$other_base" "$other_base" "$moved_old" "$moved_new"; then
      printf '%s\t%s\n' "$idx" "$other" >> "$TESTLOG/touched.txt"
    else
      rm -f -- "$TESTLOG/bak.$idx"
    fi
  done < <(scan_candidates "$base")

  # --- 検査。落ちたら逆順に戻す -------------------------------------------------------------
  # 事後条件を 2 つ持つ:
  #   ① 2 本のリンク検査 (issues/ の中。合格判定の正本)
  #   ② **移動前のパスを指す参照が repo に 1 件も残っていない** — 検査は issues/ しか見ないので、
  #      手順 4 を repo 全体へ広げたぶんのオラクルは自前で持つ
  verdict=0
  run_link_tests || verdict=1
  stale_ref_report "$base" "$moved_old" > "$TESTLOG/stale.txt" || true
  [ ! -s "$TESTLOG/stale.txt" ] || verdict=1

  if [ "$verdict" -eq 0 ]; then
    in_flight=0
    touched="$(grep -c . "$TESTLOG/touched.txt" || true)"
    printf '✓ issue %s -> %s' "$num" "${dest#"$BASE_DIR/"}"
    [ "$undo_claim" -eq 1 ] && printf ' / claim symlink を削除'
    [ "$banner_removed" -eq 1 ] && printf ' / 担当者バナーを削除'
    [ "$touched" -gt 0 ] && printf ' / 参照を張り直したファイル %s 本' "$touched"
    printf '\n'
  else
    printf '✗ 事後条件が満たされないので移動を戻す (issue %s)\n' "$num" >&2
    cat "$TESTLOG/links.txt" "$TESTLOG/next.txt" >&2
    [ ! -s "$TESTLOG/stale.txt" ] ||
      { printf '✗ 移動前のパスを指したままの参照:\n' >&2; cat "$TESTLOG/stale.txt" >&2; }
    rollback
    exit 1
  fi
done
