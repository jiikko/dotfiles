#!/usr/bin/env bash
# bin/land の検査。一時 dir に bare の origin・本体の clone (DOTFILES_DIR)・その worktree を作り、本物の git を通す。
# どこかの段で止まったら、後段 (push・本体の pull・worktree の削除) が走らず worktree が残ることを場面ごとに確かめる。
set -euo pipefail
unset CDPATH GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
LAND="$ROOT_DIR/bin/land"
[ -x "$LAND" ] || { printf '✗ bin/land が無い / 実行できない\n' >&2; exit 1; }

work="$(mktemp -d)"
# shellcheck source=tests/lib/mount_image.sh
. "$ROOT_DIR/tests/lib/mount_image.sh"
trap 'if tt_unmount_images; then rm -rf "$work"; fi' EXIT # 外せなければ、中身を消しに行かない
work="$(cd "$work" && pwd -P)"
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t
export GIT_CONFIG_GLOBAL=/dev/null
unset LAND_ATTEMPTS LAND_TEST_BEFORE_PUSH
# 本体の pull の lock は本物の lockman を使わない (初回にビルドが要る)。-- の後ろをそのまま実行する
cat >"$work/lockman" <<'S'
#!/bin/bash
while [ $# -gt 0 ] && [ "$1" != -- ]; do shift; done
shift
exec "$@"
S
chmod +x "$work/lockman"
export PULL_MAIN_LOCKMAN="$work/lockman"

FAILS=0
fail() { printf '✗ %s\n' "$1"; FAILS=$((FAILS + 1)); }
ok() { printf '✓ %s\n' "$1"; }

# setup <name>: $work/<name>/{origin.git, main (本体), other (別のセッションの clone), wt (本体の worktree)} を作り、wt に commit を 1 つ置く
setup() {
  local d="$work/$1" seed="$work/$1/seed"
  mkdir -p "$seed"
  printf 'a\n' >"$seed/a.txt"
  printf 'b\n' >"$seed/b.txt"
  git -C "$seed" init -q -b master
  git -C "$seed" add -A && git -C "$seed" commit -qm init
  git clone -q --bare "$seed" "$d/origin.git"
  git clone -q "$d/origin.git" "$d/main"
  git clone -q "$d/origin.git" "$d/other"
  git -C "$d/main" worktree add -q --detach "$d/wt" origin/master
  printf 'mine\n' >"$d/wt/mine.txt"
  git -C "$d/wt" add mine.txt && git -C "$d/wt" commit -qm mine
}
# verified <name>: wt の今の木を、緑で終わった make test が見た木として記録する (本物の記録の経路 = run を通す)
verified() { (cd "$work/$1/wt" && "$ROOT_DIR/scripts/verified_trees.sh" run test -- true); }
# advance <name> <file> <中身>: 別のセッションが origin を先へ進める
advance() {
  mkdir -p "$(dirname "$work/$1/other/$2")"
  printf '%s\n' "$3" >"$work/$1/other/$2"
  git -C "$work/$1/other" add "$2" && git -C "$work/$1/other" commit -qm "other $2"
  git -C "$work/$1/other" push -q origin HEAD:master
}
# land <name> [引数...]: wt の中で land を打ち、rc を RC に、出力を $work/<name>.log に置く
# 段 1.5 (検査の記録との照合) を見ない場面のため、打つ直前の木を検査済みとして記録する。照合そのものは land_raw で確かめる
land() {
  verified "$1"
  land_raw "$@"
}
land_raw() {
  local n=$1; shift
  RC=0
  (cd "$work/$n/wt" && DOTFILES_DIR="$work/$n/main" "$LAND" "$@") >"$work/$n.log" 2>&1 || RC=$?
}
origin_tip() { git -C "$work/$1/origin.git" rev-parse master; }
on_origin() { git -C "$work/$1/origin.git" merge-base --is-ancestor "$2" master 2>/dev/null; }
wt_alive() { [ -d "$work/$1/wt" ] && grep -qxF "worktree $work/$1/wt" <<<"$(git -C "$work/$1/main" worktree list --porcelain)"; }
kept() { [ -n "$(git -C "$work/$1/main" for-each-ref --contains "$2" refs/land)" ]; } # kept <name> <sha>: refs/land のどれかから辿れるか
n_kept() { git -C "$work/$1/main" for-each-ref refs/land | wc -l | tr -d ' '; }
main_head() { git -C "$work/$1/main" rev-parse HEAD; }
expect_rc() { # $1=説明 $2=名前 $3=期待の rc
  if [ "$RC" -eq "$3" ]; then ok "$1 (rc=$RC)"; else fail "$1: rc=$RC (期待 $3)"; sed 's/^/    /' "$work/$2.log"; fi
}

# --- 1. 正常系: push → 本体の pull → worktree の削除。取り込みが無いので --check は回らない ---
setup ok
tip="$(git -C "$work/ok/wt" rev-parse HEAD)"
land ok --check "touch $work/ok/checked"
expect_rc "正常系" ok 0
on_origin ok "$tip" || fail "正常系: origin に自分の commit が無い"
[ "$(main_head ok)" = "$(origin_tip ok)" ] || fail "正常系: 本体が origin に追い付いていない"
wt_alive ok && fail "正常系: worktree が残っている"
grep -qxF "land: pushed $tip to origin/master" "$work/ok.log" || fail "正常系: push した先端の行が無い"
[ ! -e "$work/ok/checked" ] || fail "正常系: 取り込みが無いのに --check を回した"

# --- 2. 未 commit の変更 (untracked) があると止まる ---
setup dirty
before="$(origin_tip dirty)"
printf 'x\n' >"$work/dirty/wt/untracked.txt"
land dirty
expect_rc "untracked があると止まる" dirty 1
[ "$(origin_tip dirty)" = "$before" ] || fail "untracked: origin が変わった"
wt_alive dirty || fail "untracked: worktree が消えた"

# --- 3. origin が先へ進んでいた (衝突なし): 取り込んで --check を回し、push する ---
setup incoming
advance incoming b.txt other
land incoming --check "touch $work/incoming/checked"
expect_rc "取り込みがあると --check を回して届ける" incoming 0
[ -e "$work/incoming/checked" ] || fail "取り込み: --check を回していない"
grep -q 'rebase で origin の commit を取り込んだ' "$work/incoming.log" || fail "取り込み: 取り込んだ commit を出していない"
[ "$(git -C "$work/incoming/origin.git" log -1 --format=%s master)" = mine ] || fail "取り込み: origin の先端が自分の commit ではない"

# --- 4. 取り込んだ後の --check が落ちると push しない ---
setup checkfail
advance checkfail b.txt other
before="$(origin_tip checkfail)"
land checkfail --check 'exit 7'
expect_rc "取り込んだ後の検査が落ちると止まる" checkfail 1
[ "$(origin_tip checkfail)" = "$before" ] || fail "検査の失敗: origin が変わった"
wt_alive checkfail || fail "検査の失敗: worktree が消えた"

# --- 5. rebase の衝突: rebase を開いたまま止まり、本体を pull しない ---
setup conflict
advance conflict mine.txt theirs
before="$(origin_tip conflict)"
main_before="$(main_head conflict)"
land conflict
expect_rc "rebase の衝突で止まる" conflict 1
[ "$(origin_tip conflict)" = "$before" ] || fail "衝突: origin が変わった"
[ "$(main_head conflict)" = "$main_before" ] || fail "衝突: 本体を pull した"
wt_alive conflict || fail "衝突: worktree が消えた"
[ -d "$(git -C "$work/conflict/wt" rev-parse --git-dir)/rebase-merge" ] || fail "衝突: rebase を閉じた (開いたまま止まる約束)"
land conflict
expect_rc "途中の rebase があると最初の段で止まる" conflict 1
grep -q '途中の rebase がある' "$work/conflict.log" || fail "途中の rebase: 理由が出ていない"

# --- 6. push の直前に origin が進んだ (拒否) → 取り込み直して再試行する ---
setup retry
LAND_TEST_BEFORE_PUSH="[ -e $work/retry/once ] || { touch $work/retry/once; printf 'r\n' >$work/retry/other/r.txt; git -C $work/retry/other add r.txt; git -C $work/retry/other commit -qm race; git -C $work/retry/other push -q origin HEAD:master; }" \
  land retry
expect_rc "push の拒否で取り込み直して届ける" retry 0
grep -q '先へ進んでいた' "$work/retry.log" || fail "再試行: 再試行した旨が出ていない"
[ "$(git -C "$work/retry/origin.git" log -1 --format=%s master)" = mine ] || fail "再試行: origin の先端が自分の commit ではない"
grep -qx race <<<"$(git -C "$work/retry/origin.git" log --format=%s master)" || fail "再試行: 割り込んだ commit が消えた"

# --- 7. 再試行の上限 ---
setup exhaust
before_ex="$(origin_tip exhaust)"
LAND_ATTEMPTS=1 LAND_TEST_BEFORE_PUSH="printf 'r\n' >>$work/exhaust/other/r.txt; git -C $work/exhaust/other add r.txt; git -C $work/exhaust/other commit -qm race; git -C $work/exhaust/other push -q origin HEAD:master" \
  land exhaust
expect_rc "再試行の上限で止まる" exhaust 1
on_origin exhaust "$(git -C "$work/exhaust/wt" rev-parse HEAD)" && fail "上限: 自分の commit が origin に入った"
[ "$(origin_tip exhaust)" != "$before_ex" ] || fail "上限: 割り込みが起きていない (場面が作れていない)"
wt_alive exhaust || fail "上限: worktree が消えた"

# --- 8. pre-push の失敗: 再試行せず止まる ---
setup prepush
before="$(origin_tip prepush)"
printf '#!/bin/sh\necho "pre-push: NG" >&2\nexit 1\n' >"$work/prepush/main/.git/hooks/pre-push"
chmod +x "$work/prepush/main/.git/hooks/pre-push"
land prepush
expect_rc "pre-push の失敗で止まる" prepush 1
[ "$(origin_tip prepush)" = "$before" ] || fail "pre-push: origin が変わった"
grep -q 'pre-push: NG' "$work/prepush.log" || fail "pre-push: hook の出力を出していない"
wt_alive prepush || fail "pre-push: worktree が消えた"

# --- 9. push は rc=0 なのに origin に入っていない (pushurl が別の repo) → rc=3、本体を pull しない ---
setup pushurl
git clone -q --bare "$work/pushurl/origin.git" "$work/pushurl/elsewhere.git"
git -C "$work/pushurl/main" config remote.origin.pushurl "$work/pushurl/elsewhere.git"
before="$(origin_tip pushurl)"
main_before="$(main_head pushurl)"
land pushurl
expect_rc "push は rc=0 でも origin に無ければ止まる" pushurl 3
[ "$(origin_tip pushurl)" = "$before" ] || fail "pushurl: origin が変わった (場面が作れていない)"
[ "$(main_head pushurl)" = "$main_before" ] || fail "pushurl: 本体を pull した"
wt_alive pushurl || fail "pushurl: worktree が消えた"

# --- 10. 本体の pull で止まる → rc=4、worktree は残る。打ち直すと push を飛ばして片付ける ---
setup pullfail
tip="$(git -C "$work/pullfail/wt" rev-parse HEAD)"
PULL_MAIN_LOCKMAN=false land pullfail
expect_rc "本体の pull で止まる" pullfail 4
on_origin pullfail "$tip" || fail "pull の失敗: push していない"
grep -qxF "land: pushed $tip to origin/master" "$work/pullfail.log" || fail "pull の失敗: push した先端の行が無い (後の段で止まっても出す)"
wt_alive pullfail || fail "pull の失敗: worktree が消えた"
land pullfail
expect_rc "打ち直すと残りを片付ける" pullfail 0
grep -q 'push するものが無い' "$work/pullfail.log" || fail "打ち直し: push を飛ばした旨が出ていない"
wt_alive pullfail && fail "打ち直し: worktree が残っている"

# --- 11. 対象外: 本体そのもの・dotfiles 以外の repo の worktree ---
setup scope
RC=0
(cd "$work/scope/main" && DOTFILES_DIR="$work/scope/main" "$LAND") >"$work/scope.log" 2>&1 || RC=$?
expect_rc "本体の checkout そのものでは打たない" scope 2
RC=0
(cd "$work/scope/wt" && DOTFILES_DIR="$work/scope/other" "$LAND") >"$work/scope.log" 2>&1 || RC=$?
expect_rc "dotfiles 以外の repo の worktree は扱わない" scope 2
wt_alive scope || fail "対象外: worktree が消えた"

# --- 12. 継承した GIT_DIR が別の repo を指していても、worktree の repo を扱う ---
setup gitdir
tip="$(git -C "$work/gitdir/wt" rev-parse HEAD)"
GIT_DIR="$work/scope/other/.git" GIT_WORK_TREE="$work/scope/other" land gitdir
expect_rc "継承した GIT_DIR を外す" gitdir 0
on_origin gitdir "$tip" || fail "GIT_DIR: origin に自分の commit が無い"

# --- 13. HEAD を古い commit へ戻した worktree: HEAD から外れた自分の commit を refs/land に残してから消す ---
setup detached
mine="$(git -C "$work/detached/wt" rev-parse HEAD)"
git -C "$work/detached/wt" checkout -q --detach HEAD~1
land detached
expect_rc "HEAD から外れた自分の commit を残して片付ける" detached 0
kept detached "$mine" || fail "外れた commit: refs/land に残していない"
grep -q "refs/land/$mine" "$work/detached.log" || fail "外れた commit: 残した ref を出していない"

# --- 13b. reflog の深い位置で外れた commit も残す。push した commit と、中身が origin にある commit は残さない ---
setup deep
lost="$(git -C "$work/deep/wt" rev-parse HEAD)"
git -C "$work/deep/wt" reset -q --hard HEAD~1
for f in y z; do printf '%s\n' "$f" >"$work/deep/wt/$f.txt"; git -C "$work/deep/wt" add "$f.txt"; git -C "$work/deep/wt" commit -qm "$f"; done
land deep
expect_rc "深い位置で外れた commit を残して届ける" deep 0
kept deep "$lost" || fail "深い位置: 外れた commit を残していない"
[ "$(n_kept deep)" = 1 ] || { fail "深い位置: 外れた commit の他も残した ($(n_kept deep) 件)"; git -C "$work/deep/main" for-each-ref refs/land; }

# --- 13c. origin が近い行を変えていて、段 2 の rebase で自分の commit の patch が変わる: 中身は origin にあるので残さない ---
setup near
printf '1\n2\n3\n4\n' >"$work/near/other/n.txt"; git -C "$work/near/other" add n.txt; git -C "$work/near/other" commit -qm n0; git -C "$work/near/other" push -q origin HEAD:master
git -C "$work/near/wt" fetch -q origin && git -C "$work/near/wt" rebase -q origin/master
printf '1\n2\n3\nmine\n' >"$work/near/wt/n.txt"; git -C "$work/near/wt" commit -qam near-mine
advance near n.txt "$(printf 'theirs\n2\n3\n4')"
land near
expect_rc "近い行の取り込みで patch が変わっても届ける" near 0
[ "$(n_kept near)" = 0 ] || { fail "近い行: 中身が origin にある commit を残した"; git -C "$work/near/main" for-each-ref refs/land; }

# --- 14. 本体の pull を待つ間に worktree へ commit が入った: 消さない ---
setup late
cat >"$work/late/lockman" <<S
#!/bin/bash
git -C "$work/late/wt" commit -q --allow-empty -m late
while [ \$# -gt 0 ] && [ "\$1" != -- ]; do shift; done
shift
exec "\$@"
S
chmod +x "$work/late/lockman"
PULL_MAIN_LOCKMAN="$work/late/lockman" land late
expect_rc "push の後に入った commit があると消さない" late 4
wt_alive late || fail "後から入った commit: worktree が消えた"
grep -q 'HEAD が動いた' "$work/late.log" || fail "後から入った commit: 理由が出ていない"

# --- 15. 手元の変更が git status に出ない形 (skip-worktree)・途中の bisect は最初の段で止まる ---
setup skip
before="$(origin_tip skip)"
git -C "$work/skip/wt" update-index --skip-worktree a.txt
printf 'local\n' >"$work/skip/wt/a.txt"
land skip
expect_rc "skip-worktree の印のファイルがあると止まる" skip 1
[ "$(origin_tip skip)" = "$before" ] || fail "skip-worktree: origin が変わった"
setup bisect
git -C "$work/bisect/wt" bisect start -q >/dev/null 2>&1 || git -C "$work/bisect/wt" bisect start >/dev/null 2>&1
land bisect
expect_rc "途中の bisect があると止まる" bisect 1

# --- 16. 取り込んだ後の --check が worktree を書き換えたら push しない ---
setup checkwrite
advance checkwrite b.txt other
before="$(origin_tip checkwrite)"
land checkwrite --check 'printf x >> a.txt'
expect_rc "検査が worktree を書き換えたら止まる" checkwrite 1
[ "$(origin_tip checkwrite)" = "$before" ] || fail "検査の書き換え: origin が変わった"

# --- 17. worktree と一緒に消える ignored のファイルを一覧で出す ---
setup ignored
printf 'tmp/\n' >>"$work/ignored/main/.git/info/exclude"
mkdir -p "$work/ignored/wt/tmp" && printf 'r\n' >"$work/ignored/wt/tmp/report.txt"
land ignored
expect_rc "ignored のファイルがあっても届ける" ignored 0
grep -q 'ignored のファイル (1 件)' "$work/ignored.log" && grep -q '  tmp/' "$work/ignored.log" || fail "ignored: 消えるファイルの一覧を出していない"

# --- 13d. 途中の commit (後の commit が同じ行を直した) は、rebase の前の写しが reflog に残っても残さない ---
setup chain
for v in c1 c2; do printf '%s\n' "$v" >"$work/chain/wt/f.txt"; git -C "$work/chain/wt" add f.txt; git -C "$work/chain/wt" commit -qm "$v"; done
advance chain b.txt other
land chain
expect_rc "途中の commit の写しを残さずに届ける" chain 0
[ "$(n_kept chain)" = 0 ] || { fail "途中の commit: rebase の前の写しを残した ($(n_kept chain) 件)"; git -C "$work/chain/main" for-each-ref refs/land; }

# --- 13e. バイナリの衝突 (merge-tree が rc=1 でも木が origin と同じになる) でも、外れた commit を残す ---
setup binary
printf 'B\0\1base' >"$work/binary/other/img.bin"; git -C "$work/binary/other" add img.bin; git -C "$work/binary/other" commit -qm img; git -C "$work/binary/other" push -q origin HEAD:master
git -C "$work/binary/wt" fetch -q origin && git -C "$work/binary/wt" rebase -q origin/master
printf 'B\0\1mine' >"$work/binary/wt/img.bin"; git -C "$work/binary/wt" commit -qam img-mine
lostb="$(git -C "$work/binary/wt" rev-parse HEAD)"
git -C "$work/binary/wt" reset -q --hard HEAD~1
printf 'B\0\1theirs' >"$work/binary/other/img.bin"; git -C "$work/binary/other" commit -qam img-theirs; git -C "$work/binary/other" push -q origin HEAD:master
land binary
expect_rc "バイナリの衝突でも片付ける" binary 0
kept binary "$lostb" || fail "バイナリの衝突: 外れた commit を残していない"

# --- 13f. 共通の祖先の無い commit (orphan) が reflog にあっても、残して片付ける ---
setup orphan
git -C "$work/orphan/wt" checkout -q --orphan tmp-orphan
git -C "$work/orphan/wt" commit -qm orphan
losto="$(git -C "$work/orphan/wt" rev-parse HEAD)"
git -C "$work/orphan/wt" checkout -q --detach "$(git -C "$work/orphan/wt" rev-parse 'HEAD@{2}')"
git -C "$work/orphan/wt" branch -q -D tmp-orphan
land orphan
expect_rc "orphan の commit を残して片付ける" orphan 0
kept orphan "$losto" || fail "orphan: 残していない"

# --- 13g. 残す ref を作れなければ worktree を消さない ---
setup refng
lostr="$(git -C "$work/refng/wt" rev-parse HEAD)"
git -C "$work/refng/wt" checkout -q --detach HEAD~1
mkdir -p "$work/refng/main/.git/refs/land" && : >"$work/refng/main/.git/refs/land/$lostr.lock" # 他の誰かが更新中の ref の lock
land refng
expect_rc "残す ref を作れなければ止まる" refng 4
wt_alive refng || fail "ref を作れない: worktree が消えた"

# --- 13h. merge の衝突を origin の側で解いて捨てた commit も残す (merge を挟む祖先は、後の commit に含まれても判定する) ---
setup mtheirs
printf 'MY WORK\n' >"$work/mtheirs/wt/a.txt"; git -C "$work/mtheirs/wt" commit -qam mine-a
lostm="$(git -C "$work/mtheirs/wt" rev-parse HEAD)"
advance mtheirs a.txt theirs
git -C "$work/mtheirs/wt" fetch -q origin
git -C "$work/mtheirs/wt" merge -q -X theirs -m merge origin/master >/dev/null
git -C "$work/mtheirs/wt" reset -q --hard origin/master
printf 'x\n' >"$work/mtheirs/wt/x.txt"; git -C "$work/mtheirs/wt" add x.txt; git -C "$work/mtheirs/wt" commit -qm other-work
land mtheirs
expect_rc "merge で捨てた commit を残して届ける" mtheirs 0
kept mtheirs "$lostm" || fail "merge の衝突を origin の側で解いた: 捨てた commit を残していない"

# --- 13j. merge を作らずに衝突を origin の側で解いて捨てた commit も残す (squash / cherry-pick の -X theirs) ---
for how in squash pick; do
  setup "t$how"
  printf 'MY WORK\n' >"$work/t$how/wt/a.txt"; git -C "$work/t$how/wt" commit -qam mine-a
  lostt="$(git -C "$work/t$how/wt" rev-parse HEAD)"
  advance "t$how" a.txt theirs
  git -C "$work/t$how/wt" fetch -q origin
  if [ "$how" = squash ]; then
    git -C "$work/t$how/wt" merge -q --squash -X theirs origin/master >/dev/null && git -C "$work/t$how/wt" commit -qm squashed
  else
    git -C "$work/t$how/wt" cherry-pick -X theirs origin/master >/dev/null
  fi
  git -C "$work/t$how/wt" reset -q --hard origin/master
  printf 'x\n' >"$work/t$how/wt/x.txt"; git -C "$work/t$how/wt" add x.txt; git -C "$work/t$how/wt" commit -qm other-work
  land "t$how"
  expect_rc "$how -X theirs で捨てた commit を残して届ける" "t$how" 0
  kept "t$how" "$lostt" || fail "$how -X theirs: 捨てた commit を残していない"
done

# --- 13k. 続けて外れた commit は先端だけ残す (祖先は先端から辿れる) ---
setup pair
for v in p1 p2; do printf '%s\n' "$v" >"$work/pair/wt/$v.txt"; git -C "$work/pair/wt" add "$v.txt"; git -C "$work/pair/wt" commit -qm "$v"; done
lostp="$(git -C "$work/pair/wt" rev-parse HEAD)"
git -C "$work/pair/wt" reset -q --hard HEAD~2
printf 'x\n' >"$work/pair/wt/x.txt"; git -C "$work/pair/wt" add x.txt; git -C "$work/pair/wt" commit -qm other-work
land pair
expect_rc "続けて外れた commit を残して届ける" pair 0
kept pair "$lostp" || fail "続けて外れた commit: 先端を残していない"
[ "$(n_kept pair)" = 1 ] || fail "続けて外れた commit: 先端の祖先まで残した ($(n_kept pair) 件)"

# --- 13l. patch が origin にある先端の、reflog に載らない祖先の中身も残す ---
setup anc
git -C "$work/anc/other" checkout -q -b feat
printf 'big\n' >"$work/anc/other/w.txt"; git -C "$work/anc/other" add w.txt; git -C "$work/anc/other" commit -qm A
losta="$(git -C "$work/anc/other" rev-parse HEAD)"
printf 'y\n' >"$work/anc/other/y.txt"; git -C "$work/anc/other" add y.txt; git -C "$work/anc/other" commit -qm B
git -C "$work/anc/other" checkout -q master
git -C "$work/anc/other" cherry-pick feat >/dev/null; git -C "$work/anc/other" push -q origin HEAD:master
git -C "$work/anc/wt" fetch -q "$work/anc/other" feat
git -C "$work/anc/wt" reset -q --hard FETCH_HEAD
git -C "$work/anc/wt" fetch -q origin; git -C "$work/anc/wt" reset -q --hard origin/master
printf 'x\n' >"$work/anc/wt/x.txt"; git -C "$work/anc/wt" add x.txt; git -C "$work/anc/wt" commit -qm other-work
land anc
expect_rc "patch が origin にある先端の祖先を残して届ける" anc 0
kept anc "$losta" || fail "reflog に載らない祖先: 残していない"

# --- 13m. 空白だけが違う変更 (YAML の字下げ) も、origin の変更と同じとみなさずに残す ---
setup ws
printf 'k:\n\tv: 1\n' >"$work/ws/other/y.yml"; git -C "$work/ws/other" add y.yml; git -C "$work/ws/other" commit -qm yml; git -C "$work/ws/other" push -q origin HEAD:master
git -C "$work/ws/wt" fetch -q origin; git -C "$work/ws/wt" rebase -q origin/master
printf 'k:\n  v: 1\n' >"$work/ws/wt/y.yml"; git -C "$work/ws/wt" commit -qam mine-2sp
lostw="$(git -C "$work/ws/wt" rev-parse HEAD)"
git -C "$work/ws/wt" reset -q --hard HEAD~1
git -C "$work/ws/other" pull -q --rebase origin master
printf 'k:\n    v: 1\n' >"$work/ws/other/y.yml"; git -C "$work/ws/other" commit -qam theirs-4sp; git -C "$work/ws/other" push -q origin HEAD:master
land ws
expect_rc "空白だけが違う変更を残して届ける" ws 0
kept ws "$lostw" || fail "空白だけが違う変更: 残していない"

# --- 13n. merge の中で足した変更 (evil merge) は、rebase で平らにして merge の外の patch が全部 origin に載っても残す ---
setup evil
printf 'a2\n' >"$work/evil/wt/b.txt"; git -C "$work/evil/wt" commit -qam mine-b
advance evil a.txt theirs
git -C "$work/evil/wt" fetch -q origin
git -C "$work/evil/wt" merge -q --no-commit origin/master >/dev/null
printf 'evil\n' >"$work/evil/wt/e.txt"; git -C "$work/evil/wt" add e.txt; git -C "$work/evil/wt" commit -qm merge-with-evil
loste="$(git -C "$work/evil/wt" rev-parse HEAD)"
git -C "$work/evil/wt" rebase -q origin/master
land evil
expect_rc "evil merge を平らにした後も届ける" evil 0
kept evil "$loste" || fail "evil merge: merge の中で足した変更を残していない"

# --- 13o. 同じ文脈が繰り返されるファイルで、origin が別の位置に同じ変更を入れても、自分の位置への変更を残す ---
setup rep
for _ in 1 2 3; do printf 's\nx=1\ny=2\nz=3\n'; done >"$work/rep/other/c.txt"
git -C "$work/rep/other" add c.txt; git -C "$work/rep/other" commit -qm base-c; git -C "$work/rep/other" push -q origin HEAD:master
git -C "$work/rep/wt" fetch -q origin; git -C "$work/rep/wt" rebase -q origin/master
awk 'NR==4 { print; print "w=4"; next } { print }' "$work/rep/wt/c.txt" >"$work/rep/c.new" && mv "$work/rep/c.new" "$work/rep/wt/c.txt"
git -C "$work/rep/wt" commit -qam first-block
lostr2="$(git -C "$work/rep/wt" rev-parse HEAD)"
git -C "$work/rep/wt" reset -q --hard HEAD~1
git -C "$work/rep/other" pull -q --rebase origin master
awk 'NR==8 { print; print "w=4"; next } { print }' "$work/rep/other/c.txt" >"$work/rep/c.new" && mv "$work/rep/c.new" "$work/rep/other/c.txt"
git -C "$work/rep/other" commit -qam second-block; git -C "$work/rep/other" push -q origin HEAD:master
land rep
expect_rc "別の位置の同じ変更があっても届ける" rep 0
kept rep "$lostr2" || fail "繰り返す文脈: 自分の位置への変更を残していない"

# --- 13p. 分岐点より前に origin が入れて revert した変更を当て直し、分岐点の後の origin と衝突する commit は、分岐点より前の patch と比べずに残す ---
setup prerev
printf 'feature=off\n' >"$work/prerev/other/f.txt"; git -C "$work/prerev/other" add f.txt; git -C "$work/prerev/other" commit -qm off
printf 'feature=on\n' >"$work/prerev/other/f.txt"; git -C "$work/prerev/other" commit -qam on
git -C "$work/prerev/other" revert --no-edit HEAD >/dev/null; git -C "$work/prerev/other" push -q origin HEAD:master
git -C "$work/prerev/wt" fetch -q origin; git -C "$work/prerev/wt" rebase -q origin/master
printf 'feature=on\n' >"$work/prerev/wt/f.txt"; git -C "$work/prerev/wt" commit -qam reapply
lostf="$(git -C "$work/prerev/wt" rev-parse HEAD)"
git -C "$work/prerev/wt" reset -q --hard HEAD~1
advance prerev f.txt feature=auto
land prerev
expect_rc "分岐点より前に revert された変更の当て直しを残して届ける" prerev 0
kept prerev "$lostf" || fail "分岐点より前の revert: 当て直した commit を残していない"

# --- 13i. reflog の commit の親が読めなければ、worktree を消さない ---
setup noparent
printf 'x1\n' >"$work/noparent/wt/x.txt"; git -C "$work/noparent/wt" add x.txt; git -C "$work/noparent/wt" commit -qm x1
x1="$(git -C "$work/noparent/wt" rev-parse HEAD)"
printf 'x2\n' >"$work/noparent/wt/x.txt"; git -C "$work/noparent/wt" commit -qam x2
git -C "$work/noparent/wt" checkout -q --detach HEAD~2
rm "$work/noparent/main/.git/objects/${x1:0:2}/${x1:2}"
land noparent
expect_rc "親が読めない commit があると止まる" noparent 4
wt_alive noparent || fail "親が読めない: worktree が消えた"

# --- 18. origin より先に merge commit がある: rebase が merge の中の変更を捨てるので止まる ---
setup merge
advance merge b.txt other
git -C "$work/merge/wt" fetch -q origin
git -C "$work/merge/wt" merge -q --no-edit origin/master >/dev/null
before="$(origin_tip merge)"
land merge
expect_rc "merge commit があると止まる" merge 1
[ "$(origin_tip merge)" = "$before" ] || fail "merge: origin が変わった"

# --- 19. 途中の操作 (merge / cherry-pick / revert / sequencer)・assume-unchanged・初期化した submodule は最初の段で止まる ---
for f in MERGE_HEAD CHERRY_PICK_HEAD REVERT_HEAD sequencer; do
  setup "op-$f"
  gd="$(git -C "$work/op-$f/wt" rev-parse --absolute-git-dir)"
  if [ "$f" = sequencer ]; then mkdir "$gd/sequencer"; else git -C "$work/op-$f/wt" rev-parse HEAD >"$gd/$f"; fi
  land "op-$f"
  expect_rc "途中の操作 ($f) があると止まる" "op-$f" 1
done
setup assume
git -C "$work/assume/wt" update-index --assume-unchanged a.txt
printf 'local\n' >"$work/assume/wt/a.txt"
land assume
expect_rc "assume-unchanged の印のファイルがあると止まる" assume 1
setup submod
git -C "$work/submod/wt" -c protocol.file.allow=always submodule add -q "$work/submod/origin.git" sub >/dev/null 2>&1
git -C "$work/submod/wt" commit -qm sub
land submod
expect_rc "初期化した submodule があると止まる" submod 1

# --- 20. 中断の合図 (INT) を受けたら、後段へ進まず 130 で止まる ---
setup sigint
before="$(origin_tip sigint)"
LAND_TEST_BEFORE_PUSH='kill -INT $PPID' land sigint
expect_rc "INT を受けたら止まる" sigint 130
[ "$(origin_tip sigint)" = "$before" ] || fail "INT: origin が変わった"
wt_alive sigint || fail "INT: worktree が消えた"

# --- 21. 段 1.5: push する木を、最後に緑で終わった検査が見ていたか ---
VT="$ROOT_DIR/scripts/verified_trees.sh"
vrun() { local n=$1; shift; (cd "$work/$n/wt" && "$VT" run "$@") >/dev/null 2>&1; } # vrun <name> <label> -- <cmd...>
# 21a. 未 commit のまま緑にした木を、後で全部 commit すると通る
setup vt_uncommitted
printf 'x\n' >"$work/vt_uncommitted/wt/later.sh"
vrun vt_uncommitted test -- true
git -C "$work/vt_uncommitted/wt" add later.sh && git -C "$work/vt_uncommitted/wt" commit -qm later
land_raw vt_uncommitted
expect_rc "未 commit で緑にした木を commit して届ける" vt_uncommitted 0
grep -q '検査済み: 全部のテストが緑だった木' "$work/vt_uncommitted.log" || fail "未 commit の木: 検査済みと出していない"

# 21b. 記録が無いと push の前で止まる
setup vt_none
before="$(origin_tip vt_none)"
land_raw vt_none
expect_rc "記録が無いと止まる" vt_none 1
[ "$(origin_tip vt_none)" = "$before" ] || fail "記録なし: origin が変わった"
wt_alive vt_none || fail "記録なし: worktree が消えた"

# 21c. 検査の後に .sh を 1 行変えて commit すると、差のファイルを出して止まる
setup vt_edited
vrun vt_edited test -- true
printf 'y\n' >"$work/vt_edited/wt/tool.sh"
git -C "$work/vt_edited/wt" add tool.sh && git -C "$work/vt_edited/wt" commit -qm tool
land_raw vt_edited
expect_rc "検査の後に .sh を変えると止まる" vt_edited 1
grep -q 'A	tool.sh' "$work/vt_edited.log" || fail "検査の後の変更: 差のファイル (tool.sh) を出していない"

# 21d. 記録の後に issues/ の md だけを足しても通る。_claude/rules の md は通らない
setup vt_docs
vrun vt_docs test -- true
mkdir -p "$work/vt_docs/wt/issues/done"
printf 'i\n' >"$work/vt_docs/wt/issues/1-x.md"
printf 'd\n' >"$work/vt_docs/wt/issues/done/2-y.md"
git -C "$work/vt_docs/wt" add issues && git -C "$work/vt_docs/wt" commit -qm docs
land_raw vt_docs
expect_rc "記録の後に文書だけを足すと通る" vt_docs 0
grep -q '差が文書だけ' "$work/vt_docs.log" || fail "文書だけ: 理由を出していない"
setup vt_rules
vrun vt_rules test -- true
mkdir -p "$work/vt_rules/wt/_claude/rules"
printf 'r\n' >"$work/vt_rules/wt/_claude/rules/x.md"
git -C "$work/vt_rules/wt" add _claude && git -C "$work/vt_rules/wt" commit -qm rule
land_raw vt_rules
expect_rc "記録の後に _claude/rules の md を変えると止まる" vt_rules 1
# docs/ の md と root の README.md (issue のパスの参照を make test が検査する)、issues/ の md 以外は文書に数えない
for p in docs/x.md README.md issues/x.sh; do
  n="vt_nondoc_${p//[\/.]/_}"
  setup "$n"
  vrun "$n" test -- true
  mkdir -p "$work/$n/wt/$(dirname "$p")"
  printf 'd\n' >"$work/$n/wt/$p"
  git -C "$work/$n/wt" add "$p" && git -C "$work/$n/wt" commit -qm nondoc
  land_raw "$n"
  expect_rc "記録の後に $p を足すと止まる" "$n" 1
done

# 21e. 代わりの組: test-lint・test-unused-excluding-tests・変えた module が同じ木で緑なら通る。module が欠けると止まる
setup vt_alt
git -C "$work/vt_alt/wt" push -q origin HEAD:master # setup の mine.txt (module の外) を自分の差から外す
mkdir -p "$work/vt_alt/wt/src/m"
printf 'module m\n' >"$work/vt_alt/wt/src/m/go.mod"
git -C "$work/vt_alt/wt" add src && git -C "$work/vt_alt/wt" commit -qm m
vrun vt_alt test-lint -- true
vrun vt_alt test-unused-excluding-tests -- true
vrun vt_alt test-dupscan-gate -- true
land_raw vt_alt
expect_rc "代わりの組で module が欠けると止まる" vt_alt 1
setup vt_alt_dup
git -C "$work/vt_alt_dup/wt" push -q origin HEAD:master
mkdir -p "$work/vt_alt_dup/wt/src/m"
printf 'module m\n' >"$work/vt_alt_dup/wt/src/m/go.mod"
git -C "$work/vt_alt_dup/wt" add src && git -C "$work/vt_alt_dup/wt" commit -qm m
for l in test-lint test-unused-excluding-tests module:src/m; do vrun vt_alt_dup "$l" -- true; done
land_raw vt_alt_dup
expect_rc "代わりの組で test-dupscan-gate が欠けると止まる" vt_alt_dup 1
vrun vt_alt module:src/m -- true
land_raw vt_alt
expect_rc "代わりの組が揃うと通る" vt_alt 0
# 変えた module を replace で使う module も要る。module の外の (文書でない) 変更があると代わりの組では通らない
setup vt_alt_use
mkdir -p "$work/vt_alt_use/wt/src/m" "$work/vt_alt_use/wt/src/c"
printf 'module m\n' >"$work/vt_alt_use/wt/src/m/go.mod"
printf 'module c\n\nreplace (\n\tx => ../x\n\tm => ../m\n)\n' >"$work/vt_alt_use/wt/src/c/go.mod"
git -C "$work/vt_alt_use/wt" add src && git -C "$work/vt_alt_use/wt" commit -qm base
git -C "$work/vt_alt_use/wt" push -q origin HEAD:master
printf 'module m // x\n' >"$work/vt_alt_use/wt/src/m/go.mod"
git -C "$work/vt_alt_use/wt" commit -qam m2
for l in test-lint test-unused-excluding-tests test-dupscan-gate module:src/m; do vrun vt_alt_use "$l" -- true; done
land_raw vt_alt_use
expect_rc "変えた module を使う module が欠けると止まる" vt_alt_use 1
vrun vt_alt_use module:src/c -- true
printf 'y\n' >"$work/vt_alt_use/wt/tool.sh"
git -C "$work/vt_alt_use/wt" add tool.sh && git -C "$work/vt_alt_use/wt" commit -qm tool
for l in test-lint test-unused-excluding-tests test-dupscan-gate module:src/m module:src/c; do vrun vt_alt_use "$l" -- true; done
land_raw vt_alt_use
expect_rc "module の外の変更があると代わりの組では止まる" vt_alt_use 1

# 21f. 赤だった検査・走っている間に作業ツリーが変わった run の木は記録しない
setup vt_red
vrun vt_red test -- false || true
land_raw vt_red
expect_rc "赤だった検査の木は記録しない" vt_red 1
# 走っている間に追跡済みのファイルを書き換え、後で元に戻す (記録の木は検査の前に取るので、元に戻した木と一致する。
# 検査は途中の中身を読んだかもしれないので、記録しないのが正しい)
vrun vt_red test -- sh -c 'printf z >"$0"' "$work/vt_red/wt/mine.txt"
git -C "$work/vt_red/wt" checkout -q -- mine.txt
land_raw vt_red
expect_rc "走っている間に作業ツリーが変わった run の木は記録しない" vt_red 1

# 21g. 差に関係するテストだけを回した run (run-scoped): cmd が書いた label で記録し、分岐点の木が同じ記録だけを数える
# vscoped <name> <sh の式>: wt で run-scoped を回す。式は VERIFIED_TREES_RECORD に書く (本物では scripts/test_scoped.sh が書く)
vscoped() { local n=$1; (cd "$work/$n/wt" && export VT && "$VT" run-scoped -- sh -c "$2") >"$work/$n.scoped.log" 2>&1; }
# shellcheck disable=SC2016 # sh -c の中で展開する
scope_line='printf "test-scope:%s\t%s\n" "$(git rev-parse "origin/master^{tree}")" "$("$VT" tree)" >"$VERIFIED_TREES_RECORD"'
setup vt_scope
printf 'x\n' >"$work/vt_scope/wt/later.sh"
vscoped vt_scope "$scope_line"
git -C "$work/vt_scope/wt" add later.sh && git -C "$work/vt_scope/wt" commit -qm later
land_raw vt_scope
expect_rc "分岐点からの差で選んだテストが緑だった木を届ける" vt_scope 0
grep -q '検査済み: 分岐点からの差に関係するテストが緑だった木' "$work/vt_scope.log" || fail "部分の記録: 検査済みと出していない"
# 記録の後に origin が進んでも、分岐点は同じなので通る
setup vt_scope_adv
vscoped vt_scope_adv "$scope_line"
advance vt_scope_adv theirs.txt theirs
land_raw vt_scope_adv
expect_rc "部分の記録の後に origin が進んでも届ける" vt_scope_adv 0
# 記録の後に issues/ の md だけを足しても通る
setup vt_scope_docs
vscoped vt_scope_docs "$scope_line"
mkdir -p "$work/vt_scope_docs/wt/issues"
printf 'i\n' >"$work/vt_scope_docs/wt/issues/1-x.md"
git -C "$work/vt_scope_docs/wt" add issues && git -C "$work/vt_scope_docs/wt" commit -qm docs
land_raw vt_scope_docs
expect_rc "部分の記録の後に文書だけを足すと通る" vt_scope_docs 0
# 記録の後に .sh を変えると止まる
setup vt_scope_edit
vscoped vt_scope_edit "$scope_line"
printf 'y\n' >"$work/vt_scope_edit/wt/tool.sh"
git -C "$work/vt_scope_edit/wt" add tool.sh && git -C "$work/vt_scope_edit/wt" commit -qm tool
land_raw vt_scope_edit
expect_rc "部分の記録の後に .sh を変えると止まる" vt_scope_edit 1
# 起点が分岐点と違う記録は数えない (別の差で選んだテスト)
setup vt_scope_base
# shellcheck disable=SC2016
vscoped vt_scope_base 'printf "test-scope:%s\t%s\n" "$(git rev-parse "HEAD^{tree}")" "$("$VT" tree)" >"$VERIFIED_TREES_RECORD"'
land_raw vt_scope_base
expect_rc "起点が分岐点と違う部分の記録では止まる" vt_scope_base 1
# rebase で分岐点が動いても、起点どうしの差が文書だけなら数える (issues だけの commit は頻繁に入る)
setup vt_scope_rebase
vscoped vt_scope_rebase "$scope_line"
advance vt_scope_rebase issues/9-theirs.md theirs
git -C "$work/vt_scope_rebase/wt" fetch -q origin && git -C "$work/vt_scope_rebase/wt" rebase -q origin/master
land_raw vt_scope_rebase
expect_rc "文書だけの commit へ rebase した後も、部分の記録で通る" vt_scope_rebase 0
setup vt_scope_rebase_sh
vscoped vt_scope_rebase_sh "$scope_line"
advance vt_scope_rebase_sh theirs.sh theirs
git -C "$work/vt_scope_rebase_sh/wt" fetch -q origin && git -C "$work/vt_scope_rebase_sh/wt" rebase -q origin/master
land_raw vt_scope_rebase_sh
expect_rc "文書でない commit へ rebase した後は止まる" vt_scope_rebase_sh 1
# 差し引き 0 の commit (変えて戻した) は、差が空なので記録が無くても通る
setup vt_scope_zero
git -C "$work/vt_scope_zero/wt" revert --no-edit HEAD >/dev/null
land_raw vt_scope_zero
expect_rc "分岐点と同じ木は記録が無くても通る" vt_scope_zero 0
# cmd が書かなかった run (差が空・全部 skip) は記録しない
setup vt_scope_none
vscoped vt_scope_none 'true'
land_raw vt_scope_none
expect_rc "cmd が label を書かなかった run は記録しない" vt_scope_none 1
# 選んだときの木が、検査の前に取った木と違う・書かれていない run は記録しない
setup vt_scope_tree
# shellcheck disable=SC2016
vscoped vt_scope_tree 'printf "test-scope:%s\t%s\n" "$(git rev-parse "origin/master^{tree}")" 1111111111111111111111111111111111111111 >"$VERIFIED_TREES_RECORD"'
land_raw vt_scope_tree
expect_rc "選んだときの木が違う run は記録しない" vt_scope_tree 1
grep -q '違うので、木を記録しない' "$work/vt_scope_tree.scoped.log" || fail "選んだときの木が違う: 理由を出していない"
setup vt_scope_notree
# shellcheck disable=SC2016
vscoped vt_scope_notree 'printf "test-scope:%s\n" "$(git rev-parse "origin/master^{tree}")" >"$VERIFIED_TREES_RECORD"'
land_raw vt_scope_notree
expect_rc "選んだときの木を書かなかった部分の run は記録しない" vt_scope_notree 1
# 赤で終わった run は、書いてあっても記録しない
setup vt_scope_red
vscoped vt_scope_red "$scope_line; exit 1" || true
land_raw vt_scope_red
expect_rc "赤で終わった部分の run は記録しない" vt_scope_red 1
# 全部に切り替えた run は label test で記録する
setup vt_scope_full
# shellcheck disable=SC2016
vscoped vt_scope_full 'printf "test\t%s\n" "$("$VT" tree)" >"$VERIFIED_TREES_RECORD"'
land_raw vt_scope_full
expect_rc "全部に切り替えた run の木を届ける" vt_scope_full 0
grep -q '検査済み: 全部のテストが緑だった木' "$work/vt_scope_full.log" || fail "全部に切り替えた run: label test で記録していない"
# 形の違う label は書かない。run (label を引数で渡す方) は、外から残った記録先へ cmd に書かせない
setup vt_scope_label
# shellcheck disable=SC2016
vscoped vt_scope_label 'printf "module:src/m\t%s\n" "$("$VT" tree)" >"$VERIFIED_TREES_RECORD"'
vt_log="$(git -C "$work/vt_scope_label/wt" rev-parse --path-format=absolute --git-common-dir)/verified-trees"
if [ -f "$vt_log" ] && grep -q 'module:src/m' "$vt_log"; then fail "形の違う label を記録した"; fi
# shellcheck disable=SC2016
(cd "$work/vt_scope_label/wt" && VERIFIED_TREES_RECORD="$work/vt_leak" "$VT" run test-lint -- sh -c '[ -z "$VERIFIED_TREES_RECORD" ] || echo leak >"$VERIFIED_TREES_RECORD"') >/dev/null 2>&1
[ ! -e "$work/vt_leak" ] || fail "run が、外から残った記録先を cmd に渡した"

# make のフラグ・命令行の変数の上書きで検査を回さないか範囲を絞った run は記録しない。M だけは label に入るので記録する。
# MAKEFLAGS の形は GNU Make 3.81 の実測。場面ごとに未追跡のファイルを 1 つ置いて木を変え、前の場面の記録を引き継がない
setup vt_flags
vt_base=$(git -C "$work/vt_flags/wt" rev-parse HEAD~1)
k=0
expect_recorded() { # expect_recorded <MAKEFLAGS> <期待の check の rc> <説明>
  k=$((k + 1))
  printf '%s\n' "$k" >"$work/vt_flags/wt/case.$k"
  (cd "$work/vt_flags/wt" && MAKEFLAGS="$1" "$VT" run test -- true) >/dev/null 2>&1
  RC=0; (cd "$work/vt_flags/wt" && "$VT" check "$("$VT" tree)" "$vt_base") >"$work/vt_flags.log" 2>&1 || RC=$?
  expect_rc "$3" vt_flags "$2"
}
for mf in 's -- TEST_SHARD=1/2' ' --no-print-directory -n' 'sn -- M=src/x' ' -ni' 'i' ' --no-print-directory -e' 's -- TEST_SHARD:=1/2' \
  'TEST_SHARD=1/2' 'GOFLAGS=-run=Foo M=src/x' 'DUPSCAN_GATE_FLAGS=-base\ HEAD' '--dry-run' '--dry' 's --ign' '--no-print-directory --tou' '--env'; do
  expect_recorded "$mf" 1 "MAKEFLAGS='$mf' の run の木は記録しない"
done
expect_recorded ' --no-print-directory - --jobserver-fds=3,4 -j' 0 "-j だけの run の木は記録する"
expect_recorded 'M:=src/x' 0 "M だけを渡した run の木は記録する"
expect_recorded 's -- M=src/x' 0 "-s と M だけの run の木は記録する"
# skip-worktree / assume-unchanged の印のファイルがある run は記録しない (印を外してから land を打つ)
setup vt_flagged
git -C "$work/vt_flagged/wt" update-index --assume-unchanged mine.txt
vrun vt_flagged test -- true
git -C "$work/vt_flagged/wt" update-index --no-assume-unchanged mine.txt
land_raw vt_flagged
expect_rc "assume-unchanged の印がある run の木は記録しない" vt_flagged 1
# git の外でも cmd は走り、rc を変えない
outside=$(mktemp -d "$work/outside.XXXXXX")
if git -C "$outside" rev-parse --git-dir >/dev/null 2>&1; then
  fail "git の外: $outside が git の中にある (TMPDIR を repo の外へ)"
else
  o_rc=0; (cd "$outside" && "$VT" run test -- sh -c 'touch ran; exit 3') >/dev/null 2>&1 || o_rc=$?
  [ "$o_rc" -eq 3 ] && [ -f "$outside/ran" ] || fail "git の外: cmd を走らせて rc を返していない (rc=$o_rc)"
  o_rc=0; (cd "$outside" && "$VT" run test -- true) >"$work/outside.log" 2>&1 || o_rc=$?
  [ "$o_rc" -eq 0 ] || fail "git の外: 緑の cmd の rc を変えた (rc=$o_rc)"
  grep -q 'git の作業ツリーの外' "$work/outside.log" || fail "git の外: 外の枝を通ったと出していない"
fi

# 21u. make test-unit の記録 (ファイルごと): 分岐点からの差の、文書以外のファイルが全部、その中身で緑だったなら通る
# urec <name> <path>...: wt の今のファイルを、make test-unit が緑だったものとして記録する (本物の記録の経路 = unit-keys → unit-record)
urec() {
  local n=$1; shift
  (cd "$work/$n/wt" && "$VT" unit-keys "$@" >"$work/$n.keys" && "$VT" unit-record "$work/$n.keys") >/dev/null 2>&1
}
wcommit() { git -C "$work/$1/wt" add -A && git -C "$work/$1/wt" commit -qm "$2"; } # wcommit <name> <message>
setup vu_ok
ln -s a.txt "$work/vu_ok/wt/link"
mkdir -p "$work/vu_ok/wt/issues"
printf 'i\n' >"$work/vu_ok/wt/issues/1-x.md"
wcommit vu_ok link
urec vu_ok mine.txt link
land_raw vu_ok
expect_rc "文書以外の変えたファイルが全部 make test-unit で緑なら通る (文書の記録は要らない)" vu_ok 0
grep -q '検査済み: 分岐点からの差の、文書以外のファイルが全部' "$work/vu_ok.log" || fail "ファイルごとの記録: 理由を出していない"
# 緑の後に編集したファイルは、中身が違うので当たらない。止まるときは、足りないファイルを並べたコマンドを出す
setup vu_edit
printf 't\n' >"$work/vu_edit/wt/tool.sh"
wcommit vu_edit tool
urec vu_edit mine.txt tool.sh
printf 'mine2\n' >"$work/vu_edit/wt/mine.txt"
wcommit vu_edit edit
land_raw vu_edit
expect_rc "緑の後に編集したファイルがあると止まる" vu_edit 1
grep -qxF '  make test-unit PATHS="mine.txt"' "$work/vu_edit.log" || fail "緑の後の編集: 編集したファイルだけを並べたコマンドを出していない"
urec vu_edit mine.txt
land_raw vu_edit
expect_rc "編集したファイルを回し直すと通る" vu_edit 0
# PATHS に入れなかったファイル
setup vu_missing
printf 't\n' >"$work/vu_missing/wt/tool.sh"
printf 'u\n' >"$work/vu_missing/wt/util.sh"
wcommit vu_missing tools
urec vu_missing mine.txt
land_raw vu_missing
expect_rc "PATHS に入れなかったファイルがあると止まる" vu_missing 1
grep -qxF '  make test-unit PATHS="tool.sh util.sh"' "$work/vu_missing.log" || fail "入れ忘れ: 足りないファイルを並べたコマンドを出していない"
# 空白を含むパスは PATHS に渡せない。混ざっていれば外して案内し、それだけなら空の PATHS のコマンドを出さない
setup vu_space
printf 's\n' >"$work/vu_space/wt/with space.txt"
wcommit vu_space space
land_raw vu_space
expect_rc "空白を含むパスの記録が無いと止まる" vu_space 1
grep -qxF '  make test-unit PATHS="mine.txt"' "$work/vu_space.log" || fail "空白を含むパス: 渡せるファイルだけのコマンドを出していない"
urec vu_space mine.txt
land_raw vu_space
expect_rc "空白を含むパスだけが足りなくても止まる" vu_space 1
grep -q '^  with space.txt$' "$work/vu_space.log" || fail "空白を含むパス: 足りないファイルを出していない"
grep -q '空白を含むパスは PATHS に渡せない' "$work/vu_space.log" || fail "空白を含むパス: 渡せないと知らせていない"
! grep -q 'make test-unit PATHS=' "$work/vu_space.log" || fail "空白を含むパスだけ: 打てないコマンドを出している"
# 削除と rename: 消したパス・rename の旧パスも記録が要る。モードだけの変更も別の鍵
setup vu_del
git -C "$work/vu_del/wt" mv a.txt c.txt
git -C "$work/vu_del/wt" rm -q b.txt
wcommit vu_del move
urec vu_del mine.txt c.txt b.txt
land_raw vu_del
expect_rc "rename の旧パスの記録が無いと止まる" vu_del 1
grep -qxF '  make test-unit PATHS="a.txt"' "$work/vu_del.log" || fail "rename: 旧パスを並べたコマンドを出していない"
urec vu_del a.txt
chmod +x "$work/vu_del/wt/mine.txt"
wcommit vu_del mode
land_raw vu_del
expect_rc "記録の後にモードだけを変えても止まる" vu_del 1
urec vu_del mine.txt
land_raw vu_del
expect_rc "消したパス・旧パス・モードの記録が揃うと通る" vu_del 0
# 走っている間に中身が変わったファイルは記録しない
setup vu_midrun
(cd "$work/vu_midrun/wt" && "$VT" unit-keys mine.txt >"$work/vu_midrun.keys")
printf 'during\n' >"$work/vu_midrun/wt/mine.txt"
(cd "$work/vu_midrun/wt" && "$VT" unit-record "$work/vu_midrun.keys") >"$work/vu_midrun.rec" 2>&1
grep -q '走っている間に中身が変わった' "$work/vu_midrun.rec" || fail "実行中の編集: 記録しないと知らせていない"
wcommit vu_midrun during
land_raw vu_midrun
expect_rc "走っている間に変わったファイルは記録しない" vu_midrun 1
# 別の worktree が同じパス・同じ中身で緑だった記録も数える
setup vu_other
printf 'mine\n' >"$work/vu_other/main/mine.txt"
(cd "$work/vu_other/main" && "$VT" unit-keys mine.txt >"$work/vu_other.keys" && "$VT" unit-record "$work/vu_other.keys") >/dev/null 2>&1
rm "$work/vu_other/main/mine.txt"
land_raw vu_other
expect_rc "別の worktree の、同じパス・同じ中身の記録は数える" vu_other 0
# origin の commit を取り込んでも、自分が変えたファイルの中身は同じなので記録は当たる
setup vu_rebase
urec vu_rebase mine.txt
advance vu_rebase other.sh o
land_raw vu_rebase
expect_rc "記録の後に origin が進んでも通る" vu_rebase 0
# 分岐点からの差が文書だけなら、どの検査の記録も無い origin の上でも通る。文書でない差が 1 本混ざると止まる
setup vu_docs
git -C "$work/vu_docs/wt" rm -q mine.txt
mkdir -p "$work/vu_docs/wt/issues"
printf 'i\n' >"$work/vu_docs/wt/issues/1-x.md"
wcommit vu_docs docs
advance vu_docs other.sh o
git -C "$work/vu_docs/wt" fetch -q origin && git -C "$work/vu_docs/wt" rebase -q origin/master
printf 't\n' >"$work/vu_docs/wt/tool.sh"
git -C "$work/vu_docs/wt" add tool.sh && git -C "$work/vu_docs/wt" commit -qm tool
land_raw vu_docs
expect_rc "文書だけの差に .sh を 1 本足すと、記録が無ければ止まる" vu_docs 1
git -C "$work/vu_docs/wt" rm -q tool.sh && git -C "$work/vu_docs/wt" commit -qm untool
land_raw vu_docs
expect_rc "分岐点からの差が文書だけなら、記録の無い origin の上でも通る" vu_docs 0
grep -q '分岐点からの差が文書だけ' "$work/vu_docs.log" || fail "文書だけの差: 理由を出していない"
# 消したファイルの記録は、消す前の中身 (分岐点の側) が同じときだけ当たる。別の中身を消した記録は使い回せない
setup vu_delkey
units="$(git -C "$work/vu_delkey/wt" rev-parse --path-format=absolute --git-common-dir)/verified-units"
git -C "$work/vu_delkey/wt" rm -q b.txt
wcommit vu_delkey del
urec vu_delkey mine.txt
printf 'deleted:%s\t000000\tb.txt\t1\t/x\ndeleted\t000000\tb.txt\t1\t/x\n' "$(printf 'ほかの中身\n' | git hash-object --stdin)" >>"$units"
land_raw vu_delkey
expect_rc "別の中身を消した記録・中身の無い削除の記録では通らない" vu_delkey 1
urec vu_delkey b.txt
land_raw vu_delkey
expect_rc "消す前の中身が同じ削除の記録なら通る" vu_delkey 0
# 共通の部品を変えた差は、ファイルごとの記録が揃っていても通さず、make test を案内する
setup vu_common
printf 'x:\n' >"$work/vu_common/wt/Makefile"
wcommit vu_common makefile
urec vu_common mine.txt Makefile
land_raw vu_common
expect_rc "共通の部品を変えた差は、ファイルごとの記録だけでは通らない" vu_common 1
grep -qxF '  Makefile' "$work/vu_common.log" || fail "共通の部品: 部品の名前を出していない"
grep -qxF '  make test' "$work/vu_common.log" || fail "共通の部品: make test を案内していない"
if grep -q 'make test-unit PATHS' "$work/vu_common.log"; then fail "共通の部品: make test-unit を案内した"; fi
# 共通の部品かを答える道具が落ちたら、ファイルごとの記録が揃っていても通さない
setup vu_noanswer
urec vu_noanswer mine.txt
mkdir -p "$work/vu_noanswer.bin"
printf '#!/bin/sh\nexit 1\n' >"$work/vu_noanswer.bin/python3" && chmod +x "$work/vu_noanswer.bin/python3"
RC=0
(cd "$work/vu_noanswer/wt" && PATH="$work/vu_noanswer.bin:$PATH" "$VT" check "$(git rev-parse 'HEAD^{tree}')" "$(git merge-base HEAD origin/master)") >"$work/vu_noanswer.log" 2>&1 || RC=$?
expect_rc "共通の部品かを答える道具が落ちたら通さない" vu_noanswer 1
land_raw vu_noanswer
expect_rc "道具が答えれば、同じ記録で通る" vu_noanswer 0
# submodule の参照 (mode 160000) は、指す commit を鍵にして受ける。指す先を進めたら当たらない
setup vu_gitlink
git init -q "$work/vu_gitlink.sub" && git -C "$work/vu_gitlink.sub" commit -q --allow-empty -m s1
if git -C "$work/vu_gitlink/wt" -c protocol.file.allow=always submodule add -q "$work/vu_gitlink.sub" sub >/dev/null 2>&1; then
  wcommit vu_gitlink sub
  urec vu_gitlink mine.txt sub .gitmodules
  git -C "$work/vu_gitlink/wt/sub" commit -q --allow-empty -m s2
  wcommit vu_gitlink bump
  # land は取り出した submodule のある worktree を段 1 で断るので、照合の道具を直に呼ぶ
  vcheck() { (cd "$work/vu_gitlink/wt" && "$VT" check "$(git rev-parse 'HEAD^{tree}')" "$(git merge-base HEAD origin/master)") >"$work/vu_gitlink.log" 2>&1; }
  vcheck || true
  if grep -qxF '  make test-unit PATHS="sub"' "$work/vu_gitlink.log"; then ok "submodule の指す先を進めたら、回し直しを求める"; else fail "submodule の指す先を進めても止まらない"; sed 's/^/    | /' "$work/vu_gitlink.log" | tail -12; fi
  urec vu_gitlink sub
  vcheck || true
  if grep -q '検査済み: 分岐点からの差の、文書以外のファイルが全部' "$work/vu_gitlink.log"; then ok "submodule の参照の記録が当たる"; else fail "submodule の参照: 記録が当たらない"; sed 's/^/    | /' "$work/vu_gitlink.log" | tail -12; fi
else
  fail "一時の repo に submodule を足せない"
fi

# 21g. --untested で通り、理由が出力に残る
setup vt_untested
land_raw vt_untested --untested 'gate が壊れていて直す push'
expect_rc "--untested で通る" vt_untested 0
grep -q -- '--untested): gate が壊れていて直す push' "$work/vt_untested.log" || fail "--untested: 理由を出力に残していない"

# 21h. 取り込みがあり --check が無いと、合わせた木が未検査だと出す (止めない)
setup vt_incoming
advance vt_incoming b.txt other
land vt_incoming
expect_rc "取り込みがあり --check が無くても届ける" vt_incoming 0
grep -q '誰も検査していない' "$work/vt_incoming.log" || fail "取り込み: 合わせた木が未検査だと出していない"

# 22. worktree の無視された dir の中に何かがマウントされていたら、届けた後に worktree を消さずに止まる
setup mounted
printf 'tmp/\n' >"$work/mounted/wt/.gitignore"
git -C "$work/mounted/wt" add .gitignore && git -C "$work/mounted/wt" commit -qm ignore
tip="$(git -C "$work/mounted/wt" rev-parse HEAD)"
if tt_mount_image "$work" "$work/mounted/wt/tmp/mnt"; then
  land mounted
  expect_rc "worktree の中のマウントで止まる" mounted 4
  on_origin mounted "$tip" || fail "マウント: origin に届いていない"
  wt_alive mounted || fail "マウント: worktree が消えた"
  [ -e "$work/mounted/wt/tmp/mnt/inside.txt" ] || fail "マウント: マウント先の中身が消えた"
  grep -q "中にマウントがある.*$work/mounted/wt/tmp/mnt " "$work/mounted.log" || fail "マウント: マウント先を出していない"
  # マウントの一覧を取れないときも消さない
  mkdir -p "$work/mounted.bin"
  printf '#!/bin/sh\nexit 1\n' >"$work/mounted.bin/mount" && chmod +x "$work/mounted.bin/mount"
  PATH="$work/mounted.bin:$PATH" land_raw mounted
  expect_rc "マウントの一覧を取れなければ止まる" mounted 4
  grep -q 'マウントがあるかを確かめられない' "$work/mounted.log" || fail "マウント: 確かめられない理由を出していない"
  tt_unmount_images || fail "マウント: テストのイメージを外せない"
  land_raw mounted
  expect_rc "外してから打ち直すと、worktree を消す" mounted 0
  wt_alive mounted && fail "マウント: 外した後も worktree が残っている"
else
  fail "テストのイメージをマウントできない"
fi

if [ "$FAILS" -ne 0 ]; then printf '✗ %d 件失敗\n' "$FAILS"; exit 1; fi
printf '✓ すべて通過\n'
