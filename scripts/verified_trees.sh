#!/usr/bin/env bash
# verified_trees.sh — 検査が緑で終わったときに、その run が見ていた作業ツリー全体の木を記録し、bin/land が push する木と照合する。
#
#   verified_trees.sh run <label> -- <cmd...>   # cmd を回す。rc=0 で、走っている間に作業ツリーが変わっていなければ木を記録する。rc は cmd の rc
#   verified_trees.sh run-scoped -- <cmd...>    # cmd を回す。label は cmd が決める (下の「label を cmd が決める run」)。rc は cmd の rc
#   verified_trees.sh tree                      # 今の作業ツリー全体の木 (tracked と untracked。tmp/ と ignored を除く) を出す
#   verified_trees.sh check <tree> <base>       # <tree> が検査済みかを判定する (bin/land が使う。下の「判定」)。rc=0 = 検査済み / 1 = 未検査 / 2 = 判定できない
#   verified_trees.sh unit-keys <path>...       # 作業ツリーの今のファイルごとの鍵を「<blob><TAB><mode><TAB><path>」で出す (scripts/test_unit.sh が検査の前に控える)
#   verified_trees.sh unit-record <鍵のファイル> # 控えた鍵のうち、今も同じ中身のファイルを「make test-unit が緑だった」と記録する。rc=0 = 書いた / 1 = 書けない
#   verified_trees.sh narrowed [--norun] [<許す変数の名前>...]  # 今の MAKEFLAGS のうち、検査を回さないか範囲を絞りうるフラグと変数の上書きを出す (無ければ空)。
#                                               # --norun はレシピを走らせないフラグ (-n・-t・-q) だけを出す。scripts/test_unit.sh が、記録するか・回すかの判定に使う
#
# いつ使う: 直接打つことは無い。root の Makefile (test-full・test-lint・test-unused-excluding-tests・test-dupscan-gate・test-module) が run で、
#   test (差に関係するテストだけ) が run-scoped で包み、bin/land が check を呼ぶ。
#
# label を cmd が決める run (run-scoped): 何を回したかは cmd (scripts/test_scoped.sh) が走ってから決まるので、cmd が
#   環境変数 VERIFIED_TREES_RECORD のファイルに「<label><TAB><選んだときの木>」を 1 行書く。label は `test-scope:<起点の木>`
#   (起点からその木までの差に関係するテストが緑) か `test` (全部を回した)。記録しないもの: cmd が何も書かなかった run (差が空・
#   選んだテストが全部 skip)・形の違う label・`test-scope:` なのに木が書かれていないか、検査の前に取った木と違う run。
#
# 記録の置き場: git の共通 dir の verified-trees (worktree をまたいで読む)。1 行 = <tree>\t<label>\t<epoch>\t<worktree>。
#   古い行は 4000 行を超えたら後ろの 2000 行に詰める。記録を書けなくても、git の外で回しても、cmd の rc は変えない (warn を出す)。
#
# ファイルごとの記録 (make test-unit): git の共通 dir の verified-units に 1 行 = <blob>\t<mode>\t<path>\t<epoch>\t<worktree>。
#   鍵はパスと中身 (blob) とモード (100644・100755・120000)。submodule の参照は、指す commit と mode 160000。
#   消したファイルは blob が `deleted:<消す前の blob>` (push 先との分岐点の側の中身。決められなければ HEAD の側)、mode が 000000。木は見ない:
#   - 緑の後に編集したファイルは blob が変わるので、記録に当たらない。PATHS に入れなかったファイルは記録が無い
#   - origin の commit を取り込む rebase では、自分が変えたファイルの中身は変わらないので、記録はそのまま当たる
#   - 別の worktree が同じパス・同じ中身で緑だった記録も当たる (記録は worktree をまたいで読む。周りのファイルの違いは見ない)
#   - 対応するテストが 1 本も無いファイルも、lint が緑なら記録する (test_unit.sh が名前を出す)。選んだテストが全部 skip したファイルは記録しない
#   - 走っている間に中身が変わったファイルは記録しない (検査の前に控えた鍵と、後の鍵が違う)
#   - 消したファイルの記録は、origin がそのファイルを変えた後の rebase では当たらない (消す前の中身が違う。回し直す)
#   見ないもの: 別々の回の記録を混ぜた組 (a を変えて緑・b を変えて緑で、a と b を一緒に回していなくても通る。同じ Go の module の中の 2 ファイルでも同じ)。
#   ファイルの組み合わせで初めて壊れる変更は、push の後の CI で分かる
#
# 木の取り方: 検査の前の指紋 (scripts/tree_fingerprint.sh) を取った直後に、本物の index を写した一時の index へ `git add -A` して write-tree する
#   (本物の index と HEAD は動かさない)。検査の後に指紋が同じときだけ、前に取った木を記録する (後で木を取ると、指紋を比べた後の編集が記録に入る)。
#   tmp/ は足した後で HEAD に戻し、ignored は add が足さない (指紋と同じ範囲)。検査の時点で未 commit でも、その後に全部を commit すれば
#   HEAD^{tree} と同じ木になる。skip-worktree / assume-unchanged の印のファイルがあると記録しない (add も指紋もその中身を見ない)。
#   継承した GIT_DIR などは外す (cmd にも渡さない。渡すと検査も別の repo を見る)。
#
# 判定 (check):
#   1. <tree> に label `test` の記録がある → 検査済み
#   1.5 <tree> に label `test-scope:<base の木>` の記録がある → 検査済み (<base> からの差に関係するテストを、その木で回して緑だった)。
#      起点の木が <base> と違う記録は、2 つの起点の差が文書だけのときに限って数える (origin に issues だけの commit が入った後の rebase。
#      ほかの差があると、別の起点からの差で選んだテストは、この差に関係するテストと同じとは限らない)
#   1.6 <tree> が <base> の木と同じ → 検査済み (push しても中身は変わらない。差が空の run は記録を書かないので、記録では通せない)
#   1.7 <base> から <tree> までの差が文書だけ → 検査済み (記録は要らない)。make test-unit は木の記録を残さないので、記録を求めると issue だけの push が毎回止まる。
#      issues/ の md を読む検査 (リンク・番号) は、issues/ を触る push で githooks/pre-push が回し、CI の Issues も回す。分岐点の木が赤いかは見ない
#   2. 代わりの組 (memory の「root の make test が重いときの組」): <base> からの差に Go の module (src/<m>/go.mod を持つ dir) の変更が 1 つ以上あり、
#      module の外の差が文書だけで、<tree> に `test-lint`・`test-unused-excluding-tests`・`test-dupscan-gate` と、要る module ごとの `module:src/<m>` が全部ある → 検査済み。
#      test-runtime の中で Go を動かすテスト (tests/glogx/・tests/pro-con/ の e2e など) はこの組では回らない (make test でだけ見る。memory が許した組の射程)
#      要る module = 変えた module と、go.mod の replace (`=> ../<m>`) でそれを使う module (辿った先も)。消した module の中の差は module の外の差に数える
#   2.5 <base> からの差の、文書以外のファイルが 1 本以上あり、全部にファイルごとの記録 (make test-unit) がある → 検査済み。
#      組み合わせて初めて壊れる変更・離れた場所への影響は見ない (push の後に CI で分かる)。
#      差に共通の部品 (scripts/test_scope.py --common が答える。Makefile・make/・tests/lib/ など) があるときは、この判定では通さない
#      (共通の部品を名指すテストは、それを使うテストのごく一部。1・1.5 の make test の記録を求める)
#   3. 1・1.5・2 のどれかを満たす記録の木 R のどれか (新しい方から 50 本) と <tree> の差が文書だけ → 検査済み
#   どれも無ければ、最後に 1 を満たした木との差のファイルと、ファイルごとの記録が無いファイルを並べた make test-unit のコマンド
#   (共通の部品のある差では make test) を出して rc=1。
#
# 文書だけとみなすパス (DOC_RE): issues/ の md・.keep・audit-log (pre-push と CI の Issues が見る。md 以外は issues.yml が落とす形と揃える)。
#   docs/ と root の README.md は入れない (issue のパスの参照を tests/issues/test_issue_path_refs_not_stale.sh が repo 全体で検査し、
#   pre-push は issues/ を触らない push ではそれを回さず、CI の Tests だけが赤くなる)。
#   `_claude/` の md・agents の md・各 dir の README.md / CLAUDE.md も入れない (make test の検査 test_agents_index.sh・
#   test_claude_md_compact_fidelity.sh・test_claude_links_complete.sh・常時読み込みの予算などが読む)。
#
# 検出しないもの: 記録の手書き・別の木の記録の写し (意図的な迂回) / 緑の検査が CI の検査を全部含んでいるか (paths filter の workflow) /
#   `run` を通さずに回した検査 (`make -C src/x test` を直に打った等。記録が無いので land は止まる。偽の赤の向き) /
#   別の worktree と同時に詰めたときに消えた記録 (偽の赤の向き) / 印を付けて検査し、印を外して元に戻した中身 (land の段 1 が印を止める) /
#   `-e` を付けずに環境変数で範囲を変えた run (`DUPSCAN_GATE_FLAGS='-base HEAD' make test-dupscan-gate`・GOFLAGS。make の命令行に出ないので見分けられない) /
#   命令行の `MAKEOVERRIDES=` で変数の上書きを MAKEFLAGS から消した run (`make GOFLAGS=-run=X MAKEOVERRIDES= test-module …`。わざと書かないと起きない)
set -uo pipefail
unset CDPATH

DOC_RE='^(issues/.*\.md|issues/(.*/)?\.keep|issues/audit-log)$'
MAX_LINES=4000
KEEP_LINES=2000

die() { printf 'verified_trees: %s\n' "$1" >&2; exit "${2:-2}"; }
warn() { printf '⚠ verified_trees: %s\n' "$1" >&2; }

orig=$PWD
self_dir=$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")" && pwd -P)
# shellcheck source=bin/lib/git_location_env.sh
. "$self_dir/../bin/lib/git_location_env.sh" || die "bin/lib/git_location_env.sh を読めない"
git_location_env_unset || die "継承した git の場所の環境変数を外せない"

# repo_init: repo の root へ移り、記録の置き場を決める。git の外なら rc=1
repo_init() {
  top=$(git rev-parse --show-toplevel 2>/dev/null) || return 1
  cd "$top" || return 1
  common=$(git rev-parse --path-format=absolute --git-common-dir) || return 1
  log="$common/verified-trees"
  units="$common/verified-units"
}

# worktree_tree: 一時の index で作業ツリー全体の木を作って出す
worktree_tree() {
  local idx real rc=0 t
  idx=$(mktemp "${TMPDIR:-/tmp}/verified-trees-index.XXXXXX") || return 1
  real=$(git rev-parse --path-format=absolute --git-path index) || { rm -f "$idx"; return 1; }
  if [ -f "$real" ]; then cp "$real" "$idx" || rc=1; else rm -f "$idx"; fi
  if [ "$rc" -eq 0 ]; then
    # tmp/ は add の pathspec で除かず、足した後で HEAD に戻す (ignored の tmp/ を除外の pathspec で名指すと add が rc=1 になる)
    GIT_INDEX_FILE=$idx git add -A >/dev/null 2>&1 || rc=1
    [ "$rc" -ne 0 ] || GIT_INDEX_FILE=$idx git reset -q HEAD -- tmp >/dev/null 2>&1 || rc=1
  fi
  if [ "$rc" -eq 0 ]; then t=$(GIT_INDEX_FILE=$idx git write-tree) || rc=1; fi
  rm -f "$idx"
  [ "$rc" -eq 0 ] || return 1
  printf '%s\n' "$t"
}

append() { # append <tree> <label>
  local n
  printf '%s\t%s\t%s\t%s\n' "$1" "$2" "$(date +%s)" "$top" >>"$log" || return 1
  n=$(wc -l <"$log" | tr -d ' ')
  if [ "${n:-0}" -gt "$MAX_LINES" ]; then
    tail -n "$KEEP_LINES" "$log" >"$log.tmp.$$" && mv "$log.tmp.$$" "$log"
  fi
  return 0
}

# trees_with <label>: その label の記録の木を新しい順に重複なく出す
trees_with() {
  [ -f "$log" ] || return 0
  awk -F'\t' -v l="$1" '$2 == l { print $1 }' "$log" | tail -r | awk '!seen[$0]++'
}
# trees_scoped: 起点を問わず、test-scope の記録の木を新しい順に重複なく出す
trees_scoped() {
  [ -f "$log" ] || return 0
  awk -F'\t' '$2 ~ /^test-scope:/ { print $1 }' "$log" | tail -r | awk '!seen[$0]++'
}
has() { [ -f "$log" ] && awk -F'\t' -v t="$1" -v l="$2" '$1 == t && $2 == l { f = 1 } END { exit !f }' "$log"; }

# changed_files <from> <to>: 差のファイル (rename は旧と新の両方。日本語のパスをクォートしない)
changed_files() { git -c core.quotePath=false diff --name-only --no-renames "$1" "$2"; }

# module_of <path> <tree>: path が入っている Go の module の dir (src/<m>。<tree> に go.mod があるもの) を出す。無ければ空
module_of() {
  local m
  case "$1" in
    src/*/*) m=$(printf '%s' "$1" | cut -d/ -f1-2); if git cat-file -e "$2:$m/go.mod" 2>/dev/null; then printf '%s\n' "$m"; fi ;;
  esac
  return 0
}

# consumers <tree> <module...>: replace で <module> を使う module を、辿った先まで含めて出す (引数の module も含む)
consumers() {
  local tree=$1; shift
  local want=" $* " m c added=1 gomods name gomod
  gomods=$(git ls-tree -r --name-only "$tree" -- src | grep -E '^src/[^/]+/go\.mod$')
  while [ "$added" -eq 1 ]; do
    added=0
    for c in $gomods; do
      c=${c%/go.mod}
      case "$want" in *" $c "*) continue ;; esac
      gomod=$(git cat-file -p "$tree:$c/go.mod" 2>/dev/null) || continue
      for m in $want; do
        name=${m#src/}
        if grep -qE "=>[[:space:]]*\\.\\./$name/?([[:space:]]|\$)" <<<"$gomod"; then
          want="$want$c "; added=1; break
        fi
      done
    done
  done
  # shellcheck disable=SC2086 # want は空白区切りの module の一覧
  printf '%s\n' $want
}

# alt_ok <tree> <base>: 代わりの組が <tree> に揃っているか
alt_ok() {
  local f m mods="" need
  has "$1" test-lint && has "$1" test-unused-excluding-tests && has "$1" test-dupscan-gate || return 1
  while IFS= read -r f; do
    [ -n "$f" ] || continue
    m=$(module_of "$f" "$1")
    if [ -n "$m" ]; then
      case " $mods " in *" $m "*) ;; *) mods="$mods $m" ;; esac
    elif ! grep -qE "$DOC_RE" <<<"$f"; then
      return 1 # module の外の、文書でない変更 (shell・hook・Makefile・消した module) は make test でしか見ない
    fi
  done < <(changed_files "$2" "$1")
  [ -n "$mods" ] || return 1
  # shellcheck disable=SC2086 # mods は空白区切りの module の一覧
  for need in $(consumers "$1" $mods); do has "$1" "module:$need" || return 1; done
  return 0
}

# doc_only <from> <to>: 差が文書だけか (差が空でも真)
doc_only() {
  local files
  files=$(changed_files "$1" "$2" 2>/dev/null) || return 1
  [ -z "$files" ] && return 0
  ! grep -qvE "$DOC_RE" <<<"$files"
}

# scope_ok <tree> <base>: <tree> に、<base> と同じか文書だけが違う起点からの test-scope の記録があるか
scope_ok() {
  local b
  [ -f "$log" ] || return 1
  while IFS= read -r b; do
    git cat-file -e "$b^{tree}" 2>/dev/null || continue
    if doc_only "$b" "$2"; then return 0; fi
  done < <(awk -F'\t' -v t="$1" '$1 == t && sub(/^test-scope:/, "", $2) && !seen[$2]++ { print $2 }' "$log")
  return 1
}

# unit_base: 消したファイルの「消す前の中身」を引く commit を出す (push 先との分岐点。決められなければ HEAD)
unit_base() {
  local b base=""
  # shellcheck source=bin/lib/origin_push.sh
  b=$(. "$self_dir/../bin/lib/origin_push.sh" 2>/dev/null && origin_push_branch "$top" 2>/dev/null) || b=""
  [ -z "$b" ] || base=$(git merge-base HEAD "origin/$b" 2>/dev/null) || base=""
  printf '%s\n' "${base:-HEAD}"
}

# unit_key <path> [<消す前の中身を引く commit>]: 作業ツリーの今のファイルの鍵「<blob><TAB><mode>」を出す。
# 無いファイルは「deleted:<消す前の blob><TAB>000000」、submodule の参照は「<指す commit><TAB>160000」。ほかの dir などは rc=1
unit_key() {
  local blob entry
  if [ -L "$1" ]; then
    blob=$(printf '%s' "$(readlink "$1")" | git hash-object --stdin) || return 1
    printf '%s\t120000\n' "$blob"
  elif [ -f "$1" ]; then
    blob=$(git hash-object -- "$1") || return 1
    if [ -x "$1" ]; then printf '%s\t100755\n' "$blob"; else printf '%s\t100644\n' "$blob"; fi
  elif [ -d "$1" ]; then
    entry=$(git ls-files -s -- "$1" | head -1)
    [ "${entry%% *}" = 160000 ] || return 1
    # 取り出していない submodule の dir で rev-parse すると、親の repo の HEAD が返る
    if [ "$(git -C "$1" rev-parse --show-toplevel 2>/dev/null)" = "$top/$1" ]; then
      blob=$(git -C "$1" rev-parse --verify -q HEAD) || return 1
    else
      blob=$(awk '{ print $2 }' <<<"$entry")
    fi
    printf '%s\t160000\n' "$blob"
  elif [ ! -e "$1" ]; then
    blob=$(git rev-parse --verify -q "${2:-HEAD}:$1" 2>/dev/null) || blob=$(git rev-parse --verify -q "HEAD:$1" 2>/dev/null) || blob=none
    printf 'deleted:%s\t000000\n' "$blob"
  else
    return 1
  fi
}

# unit_keys_of <path>...: パスごとの鍵を「<blob><TAB><mode><TAB><path>」で出す。鍵を取れないパスは名前を stderr に出して rc=1
unit_keys_of() {
  local p k ubase=""
  for p in "$@"; do
    if [ ! -e "$p" ] && [ ! -L "$p" ] && [ -z "$ubase" ]; then ubase=$(unit_base); fi
    k=$(unit_key "$p" "$ubase") || { printf '%s\n' "$p" >&2; return 1; }
    printf '%s\t%s\n' "$k" "$p"
  done
}

# common_in_diff <tree> <base>: 差のファイルのうち共通の部品を 1 行ずつ出す (表は scripts/test_scope.py だけが持つ)。答えを得られなければ rc=1
common_in_diff() {
  local files
  files=$(changed_files "$2" "$1") || return 1
  [ -n "$files" ] || return 0
  printf '%s\n' "$files" | tr '\n' '\0' | xargs -0 python3 "$self_dir/test_scope.py" --root "$top" --common | cut -f1
  [ "${PIPESTATUS[2]}" -eq 0 ]
}

# narrowed_flags <all|norun> <許す変数の名前の ERE>: MAKEFLAGS のうち、検査を回さないか範囲を絞りうる語を空白区切りで出す。
# make が検査を回さずに緑を返すフラグ (-n・-t・-q は `+` の行だけを走らせ、-i は失敗を無視する。-e は環境の値で変数を上書きする) と、
# 命令行で変数を上書きした make (TEST_SHARD=1/2・GO_PROJECT_DIRS:=…・GOFLAGS=-run=X) を数える。norun は -n・-t・-q だけ。
# GNU Make 3.81 の MAKEFLAGS は `sn -- M=x` / ` -ni` / ` - --jobserver-fds=3,4 -j` / (フラグが無いと `--` も無く) `M=x X=1` の形。
# 命令行で `MAKEFLAGS=--dry-run` と書くと長い形のまま入り、make は途中までの綴り (`--dry`・`--ign`・`--env`) も受け付けるので、名前の前方一致で数える。語の位置でなく形で判定する (変数の値が空白で割れた残りは、1 語目でなければ読まない)
narrowed_flags() {
  printf '%s\n' "${MAKEFLAGS:-}" | awk -v kind="$1" -v allow="^($2):{0,2}=" '{
    letters = (kind == "norun") ? "[^ntq]" : "[^ntqie]"
    for (i = 1; i <= NF; i++) {
      w = $i
      if (w == "--") continue
      if (w ~ /^--/) {
        o = substr(w, 3); sub(/=.*/, "", o)
        if (index("dry-run", o) == 1 || index("just-print", o) == 1 || index("recon", o) == 1 || index("touch", o) == 1 || index("question", o) == 1 || \
            (kind != "norun" && (index("ignore-errors", o) == 1 || index("environment-overrides", o) == 1))) out = out " " w
        continue
      }
      if (w ~ /^[A-Za-z_][A-Za-z0-9_.]*:{0,2}=/) { if (kind != "norun" && w !~ allow) out = out " " w; continue }
      if (w ~ /^-/ || i == 1) { f = w; gsub(letters, "", f); if (f != "") out = out " -" f }
    }
  } END { sub(/^ /, "", out); print out }'
}

has_unit() { # has_unit <blob> <mode> <path>
  [ -f "$units" ] && awk -F'\t' -v b="$1" -v m="$2" -v p="$3" '$1 == b && $2 == m && $3 == p { f = 1 } END { exit !f }' "$units"
}

# unit_missing <tree> <base>: 差の文書以外のファイルのうち、ファイルごとの記録が無いものを 1 行ずつ出す。
# 文書以外の差が 1 本も無ければ rc=1 (記録で通す対象が無い)
unit_missing() {
  local meta path mode blob st n=0
  while IFS=$'\t' read -r meta path; do
    [ -n "$path" ] || continue
    grep -qE "$DOC_RE" <<<"$path" && continue
    n=$((n + 1))
    read -r _ mode old blob st <<<"$meta"
    if [ "$st" = D ]; then blob="deleted:$old"; mode=000000; fi
    has_unit "$blob" "$mode" "$path" || printf '%s\n' "$path"
  done < <(git -c core.quotePath=false diff --raw --no-renames --no-abbrev "$2" "$1")
  [ "$n" -gt 0 ]
}

case "${1:-}" in
  unit-keys)
    shift
    [ $# -ge 1 ] || die "使い方: verified_trees.sh unit-keys <path>..." 64
    repo_init || die "git の作業ツリーの外 ($orig)"
    unit_keys_of "$@" 2>/dev/null || die "ファイルの鍵を取れない (dir か、読めない): $(unit_keys_of "$@" 2>&1 >/dev/null)"
    ;;
  narrowed)
    shift
    kind=all
    if [ "${1:-}" = --norun ]; then kind=norun; shift; fi
    allow=$(IFS='|'; printf '%s' "$*")
    narrowed_flags "$kind" "${allow:-M}"
    ;;
  unit-record)
    [ -n "${2:-}" ] && [ -f "$2" ] || die "使い方: verified_trees.sh unit-record <鍵のファイル>" 64
    case "$2" in /*) keys=$2 ;; *) keys="$orig/$2" ;; esac
    repo_init || die "git の作業ツリーの外 ($orig)"
    n=0
    while IFS=$'\t' read -r blob mode path; do
      [ -n "$path" ] || continue
      if [ "$(unit_keys_of "$path" 2>/dev/null)" != "$blob"$'\t'"$mode"$'\t'"$path" ]; then
        warn "$path は緑だが、走っている間に中身が変わったので記録しない"
        continue
      fi
      printf '%s\t%s\t%s\t%s\t%s\n' "$blob" "$mode" "$path" "$(date +%s)" "$top" >>"$units" || die "記録を書けない ($units)" 1
      n=$((n + 1))
    done <"$keys"
    lines=$(wc -l <"$units" 2>/dev/null | tr -d ' ')
    if [ "${lines:-0}" -gt "$MAX_LINES" ]; then
      tail -n "$KEEP_LINES" "$units" >"$units.tmp.$$" && mv "$units.tmp.$$" "$units"
    fi
    echo "[test-unit] 記録した: ${n} 本 (bin/land が、push する差のファイルの中身と照合する)"
    ;;
  run | run-scoped)
    mode=$1
    rec=""
    if [ "$mode" = run ]; then
      label=${2:-}
      [ -n "$label" ] && [ "${3:-}" = -- ] && [ $# -ge 4 ] || die "使い方: verified_trees.sh run <label> -- <cmd...>" 64
      shift 3
    else
      [ "${2:-}" = -- ] && [ $# -ge 3 ] || die "使い方: verified_trees.sh run-scoped -- <cmd...>" 64
      shift 2
      label="差に関係するテスト"
      rec=$(mktemp "${TMPDIR:-/tmp}/verified-trees-record.XXXXXX") || rec=""
      trap '[ -z "$rec" ] || rm -f "$rec"' EXIT
    fi
    before="" pre=""
    if (repo_init); then
      before=$("$self_dir/tree_fingerprint.sh" print 2>/dev/null) || before=""
      if [ -n "$before" ]; then pre=$(repo_init && worktree_tree) || pre=""; fi
      # 指紋を取ってから木を取るまでの編集を、木を取った後の指紋で見る
      if [ -n "$pre" ] && ! "$self_dir/tree_fingerprint.sh" check "$before" >/dev/null 2>&1; then pre=""; fi
    fi
    rc=0
    # run のときは空で渡す (外から残った値のファイルへ、包まれた cmd が書かないように)
    (cd "$orig" && export VERIFIED_TREES_RECORD="$rec" && "$@") || rc=$?
    [ "$rc" -eq 0 ] || exit "$rc"
    want_tree=""
    if [ "$mode" = run-scoped ]; then
      wrote=""
      [ -z "$rec" ] || wrote=$(head -1 "$rec" 2>/dev/null) || wrote=""
      # 書かなかった run は、cmd が記録しないと決めた run (理由は cmd が出している)
      [ -n "$wrote" ] || exit 0
      label=${wrote%%$'\t'*}
      case "$wrote" in *$'\t'*) want_tree=${wrote#*$'\t'} ;; esac
      if ! grep -qE '^(test|test-scope:[0123456789abcdef]{40,64})$' <<<"$label"; then
        warn "緑だが、cmd が書いた label の形が違う ($label) ので、木を記録しない"
        exit 0
      fi
      if [ "$label" != test ] && [ -z "$want_tree" ]; then
        warn "$label は緑だが、テストを選んだときの木が書かれていないので、木を記録しない"
        exit 0
      fi
    fi
    narrowed=$(narrowed_flags all M)
    if [ -n "$narrowed" ]; then
      warn "$label は緑だが、make のフラグか命令行の変数の上書き ($narrowed) で検査を回さないか範囲を絞りうるので、木を記録しない"
      exit 0
    fi
    if ! repo_init; then
      warn "$label は緑だが、git の作業ツリーの外なので木を記録しない"
      exit 0
    fi
    if lsv=$(git ls-files -v) && grep -qE '^([a-z]|S) ' <<<"$lsv"; then
      warn "$label は緑だが、skip-worktree / assume-unchanged の印のファイルがある (中身を木に取れない) ので記録しない"
      exit 0
    fi
    if [ -z "$before" ] || [ -z "$pre" ] || ! "$self_dir/tree_fingerprint.sh" check "$before" >/dev/null 2>&1; then
      warn "$label は緑だが、走っている間に作業ツリーが変わったか、前の木か指紋を取れなかったので、木を記録しない"
      exit 0
    fi
    if [ -n "$want_tree" ] && [ "$want_tree" != "$pre" ]; then
      warn "$label は緑だが、テストを選んだときの木 (${want_tree:0:9}) が検査の前に取った木 (${pre:0:9}) と違うので、木を記録しない"
      exit 0
    fi
    append "$pre" "$label" || warn "$label は緑だが、木を記録できなかった ($log)。bin/land はこの木を未検査とみなす"
    exit 0
    ;;
  tree)
    repo_init || die "git の作業ツリーの外 ($orig)"
    worktree_tree || die "作業ツリーの木を作れない"
    ;;
  check)
    tree=${2:-}
    base=${3:-}
    [ -n "$tree" ] && [ -n "$base" ] || die "使い方: verified_trees.sh check <tree> <base>" 64
    repo_init || die "git の作業ツリーの外 ($orig)"
    git cat-file -e "$tree^{tree}" 2>/dev/null || die "木が無い: $tree"
    git cat-file -e "$base^{tree}" 2>/dev/null || die "基点が無い: $base"
    if has "$tree" test; then echo "検査済み: 全部のテストが緑だった木"; exit 0; fi
    if [ "$(git rev-parse "$tree^{tree}")" = "$(git rev-parse "$base^{tree}")" ]; then echo "検査済み: 分岐点の木と同じ (差が無い)"; exit 0; fi
    if doc_only "$base" "$tree"; then echo "検査済み: 分岐点からの差が文書だけ"; exit 0; fi
    if scope_ok "$tree" "$base"; then echo "検査済み: 分岐点からの差に関係するテストが緑だった木"; exit 0; fi
    if alt_ok "$tree" "$base"; then echo "検査済み: 代わりの組 (test-lint・test-unused-excluding-tests・test-dupscan-gate・変えた module とそれを使う module) が緑だった木"; exit 0; fi
    # 共通の部品のある差は、ファイルごとの記録では通さない。答えを得られないときも通さない
    common=$(common_in_diff "$tree" "$base") || common="(scripts/test_scope.py --common が答えない)"
    if miss=$(unit_missing "$tree" "$base") && [ -z "$miss" ] && [ -z "$common" ]; then
      echo "検査済み: 分岐点からの差の、文書以外のファイルが全部、その中身で make test-unit が緑だった"
      exit 0
    fi
    # 緑の記録のある木との差が文書だけか。新しい順に 50 本まで見る (記録の木は gc で消えうるので、読めないものは飛ばす)
    n=0
    while IFS= read -r r; do
      [ -n "$r" ] || continue
      n=$((n + 1)); [ "$n" -le 50 ] || break
      git cat-file -e "$r^{tree}" 2>/dev/null || continue
      if { has "$r" test || scope_ok "$r" "$base" || alt_ok "$r" "$base"; } && doc_only "$r" "$tree"; then
        echo "検査済み: 緑だった木 (${r:0:9}) との差が文書だけ"
        exit 0
      fi
    done < <({ trees_with test; trees_scoped; trees_with test-lint; } | awk '!seen[$0]++')
    last=$(trees_with test | while IFS= read -r r; do git cat-file -e "$r^{tree}" 2>/dev/null && { echo "$r"; break; }; done)
    if [ -n "$last" ]; then
      echo "未検査: 最後に検査が緑だった木 (${last:0:9}) との差 (文書だけではない):"
      git -c core.quotePath=false diff --name-status --no-renames "$last" "$tree" | sed 's/^/  /' | head -30
    else
      echo "未検査: 検査が緑だった木の記録が無い ($log)"
    fi
    if [ -n "$common" ]; then
      echo "差に共通の部品がある (ファイルごとの make test-unit の記録では通さない):"
      printf '%s\n' "$common" | sed 's/^/  /'
      echo "回すコマンド (worktree の root で。この差では hook が通す。hook が止めたら、共通の部品の表が古いので、push 先へ rebase してから打つ):"
      echo "  make test"
    elif [ -n "$miss" ]; then
      echo "make test-unit の緑の記録が無いファイル ($(grep -c . <<<"$miss") 本。文書を除く。緑の後に編集したファイル・PATHS に入れなかったファイルもここに出る):"
      printf '%s\n' "$miss" | sed 's/^/  /'
      if ! cmd=$(printf '%s\n' "$miss" | tr '\n' '\0' | xargs -0 python3 "$self_dir/test_scope.py" --root "$top" --suggest); then
        echo "回すコマンドを組めない (scripts/test_scope.py --suggest が答えない)。上のファイルを make test-unit の PATHS に渡す"
      elif [ -n "$cmd" ]; then
        echo "回すコマンド (worktree の root で):"
        echo "  $cmd"
      fi
      if grep -q '[[:space:]]' <<<"$miss"; then echo "  (空白を含むパスは PATHS に渡せない。そのファイルは make test の記録か --untested で通す)"; fi
    fi
    exit 1
    ;;
  -h | --help)
    sed -n '2,/^set -uo/p' "${BASH_SOURCE[0]}" | sed '$d; s/^# \{0,1\}//'
    ;;
  *)
    die "使い方: verified_trees.sh run <label> -- <cmd...> | run-scoped -- <cmd...> | tree | check <tree> <base> | unit-keys <path>... | unit-record <鍵のファイル> (--help)" 64
    ;;
esac
