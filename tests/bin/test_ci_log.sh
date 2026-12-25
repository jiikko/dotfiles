#!/usr/bin/env bash
# bin/ci-log の既定経路 (引数なし) が gh の失敗を「CI は緑」に化けさせないことを、偽の gh で固定する。
#
# 守るもの: `gh run list` が失敗したら非 0 で止まり「失敗した run はありません」と言わない (2 か所の gh のどちらでも) /
# 失敗した run があればその失敗ログを取りに行く / bash 3.2 (/bin/bash) でも動く (mapfile を使わない) /
# -i は commit を完全な SHA に展開して --commit に渡し、一覧の先頭ではなく headSha が一致する run の ID だけを返す。
# -w は run が終わるまで待ち、結論ごとに rc を分ける。gh の一時的な失敗 (502・止まった呼び出し) は上限まで読み直し、続けば判定不能 (rc=1) にして緑と読まない。
# 偽の gh は --jq を解釈しないので、絞り込み後の行を環境変数でそのまま返す。
set -euo pipefail
unset CDPATH
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
# 親が -w の設定を export していても、ケースが指定した値だけで動かす
unset CI_LOG_WAIT_INTERVAL CI_LOG_WAIT_TIMEOUT CI_LOG_WAIT_APPEAR CI_LOG_WAIT_GH_RETRIES CI_LOG_WAIT_GH_TIMEOUT

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SUT="$ROOT_DIR/bin/ci-log"
fails=0
passes=0
ok()   { printf '✓ %s\n' "$1"; passes=$((passes + 1)); }
fail() { printf '✗ %s\n' "$1" >&2; fails=$((fails + 1)); }

WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-ci-log.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

# ci-log は HEAD の sha を引くので、使い捨ての repo の中で走らせる
REPO="$WORK/repo"
git init -q "$REPO"
git -C "$REPO" -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m init

mkdir -p "$WORK/fakebin"
cat > "$WORK/fakebin/gh" <<'SH'
#!/bin/sh
echo "gh $*" >> "$GH_LOG"
case "$1 $2" in
  "run list")
    case "$*" in
      *"--branch"*)   # -w -f が後の run を探す。最初の GH_NEXT_FAIL_N 回は 502、続く GH_NEXT_ABSENT_N 回は空を返す
                      n=$(($(cat "$GH_LOG.nn" 2>/dev/null || echo 0) + 1)); echo "$n" > "$GH_LOG.nn"
                      [ "$n" -le "${GH_NEXT_FAIL_N:-0}" ] && { echo "HTTP 502: Server Error" >&2; exit 1; }
                      [ "$n" -le $((${GH_NEXT_FAIL_N:-0} + ${GH_NEXT_ABSENT_N:-0})) ] && exit 0
                      [ -n "${GH_NEXT_LATE_ROW:-}" ] && [ "$n" -gt "$GH_NEXT_LATE_N" ] && printf '%b\n' "$GH_NEXT_LATE_ROW"
                      [ -n "${GH_NEXT_ROWS:-}" ] && printf '%b\n' "$GH_NEXT_ROWS"; exit 0 ;;
      *"--workflow"*) [ -n "${GH_FAIL_ID:-}" ] && { echo "HTTP 401: Bad credentials" >&2; exit 1; }
                      # gh 2.101.0 の実測の文言
                      [ -n "${GH_NO_WF:-}" ] && { echo "could not find any workflows named ${GH_NO_WF}" >&2; exit 1; }
                      # -w の待ち: 最初の GH_ID_FAIL_N 回は 502、続く GH_ID_ABSENT_N 回は空を返す
                      n=$(($(cat "$GH_LOG.idn" 2>/dev/null || echo 0) + 1)); echo "$n" > "$GH_LOG.idn"
                      [ "$n" -le "${GH_ID_FAIL_N:-0}" ] && { echo "HTTP 502: Server Error" >&2; exit 1; }
                      [ "$n" -le $((${GH_ID_FAIL_N:-0} + ${GH_ID_ABSENT_N:-0})) ] && exit 0
                      [ -n "${GH_ID_ROWS:-}" ] && printf '%b\n' "$GH_ID_ROWS"; exit 0 ;;
      *"--limit 40"*) [ -n "${GH_FAIL_FIRST:-}" ] && { echo "HTTP 401: Bad credentials" >&2; exit 1; }
                      [ -n "${GH_HEAD_ROWS:-}" ] && printf '%b\n' "$GH_HEAD_ROWS"; exit 0 ;;
      *"--limit 200"*) [ -n "${GH_FAIL_SECOND:-}" ] && { echo "HTTP 401: Bad credentials" >&2; exit 1; }
                      printf '%b\n' "${GH_RECENT_ROWS:-1\t0\tsuccess\t1\t1\tTests}"; exit 0 ;;
      *) echo "(run 一覧)"; exit 0 ;;
    esac ;;
  "run view")
    case "$*" in
      *"--json headBranch,event"*) printf 'topic\tpush\n'; exit 0 ;;
      *"--json"*)   # -w が状態・結論・何回目の起動か (いつも 1) を読む。GH_VIEW_<ID> があれば、その run の状態と結論はいつもそれ。無ければ
        eval "fixed=\${GH_VIEW_$3:-}"
        [ -n "$fixed" ] && { printf '%s\t%s\t1\n' "${fixed%%:*}" "${fixed#*:}"; exit 0; }
        # GH_VIEW_SEQ の n 回目 ('|' 区切り。尽きたら最後を繰り返す) を返す
        # 本物の gh と同じく、ID が違えば別の run なので、そのケースの run (GH_VIEW_ID) 以外は答えない
        [ "$3" = "${GH_VIEW_ID:-555}" ] || { echo "HTTP 404: Not Found (run $3)" >&2; exit 1; }
        n=$(($(cat "$GH_LOG.vn" 2>/dev/null || echo 0) + 1)); echo "$n" > "$GH_LOG.vn"
        item=$(printf '%s\n' "$GH_VIEW_SEQ" | tr '|' '\n' | sed -n "${n}p")
        [ -n "$item" ] || item=$(printf '%s\n' "$GH_VIEW_SEQ" | tr '|' '\n' | tail -n 1)
        case "$item" in
          FAIL) echo "failed to get run: HTTP 502: Server Error" >&2; exit 1 ;;
          HANG) exec sleep 30 ;;  # sleep-ok: dummy: 止まった gh の呼び出しを演じる (CI_LOG_WAIT_GH_TIMEOUT で切られるのを見る)
          *) printf '%s\t%s\t1\n' "${item%%:*}" "${item#*:}"; exit 0 ;;
        esac ;;
      *) echo "失敗ログ of $3"; exit 0 ;;
    esac ;;
  # -w が赤い run の理由を聞く。ここの run は、どれも中身で落ちている (runner が付かなかった run は test_ci_log_rerun.sh)
  "api repos/{owner}/{repo}/actions/runs/"*"/jobs?"*)
    echo '{"total_count":1,"jobs":[{"id":1,"name":"job","status":"completed","conclusion":"failure","steps":[{"name":"run"}]}]}'; exit 0 ;;
  "api repos/{owner}/{repo}/actions/runs/"*)
    echo "{\"id\":${2##*/},\"name\":\"Tests\",\"workflow_id\":1,\"head_branch\":\"topic\",\"head_sha\":\"0\",\"event\":\"push\",\"run_number\":1,\"run_attempt\":1,\"status\":\"completed\",\"conclusion\":\"failure\"}"
    exit 0 ;;
  "api repos/{owner}/{repo}/compare/"*)   # 右側の commit が GH_CONTAINS (空白区切り) にあれば、左側の commit を含む
    [ -n "${GH_COMPARE_SEC:-}" ] && echo $(($(cat "$CLOCK") + GH_COMPARE_SEC)) > "$CLOCK"
    [ -n "${GH_COMPARE_FAIL:-}" ] && { echo "HTTP 502: Server Error" >&2; exit 1; }
    case " ${GH_CONTAINS:-} " in *" ${2##*...} "*) echo "${GH_CONTAINS_AS:-ahead}" ;; *) echo "${GH_NOT_CONTAINS-diverged}" ;; esac
    exit 0 ;;
  "api repos/{owner}/{repo}/commits/"*)   # -i が push 済みかを聞く。GH_API=missing / fail で GitHub に無い / 失敗を演じる
    case "${GH_API:-found}" in
      missing) echo '{"message":"No commit found"}'; echo "gh: No commit found for SHA: ${2##*/} (HTTP 422)" >&2; exit 1 ;;
      fail)    echo "error connecting to api.github.com" >&2; exit 1 ;;
      silent)  exit 124 ;;   # runtimeout が時間切れで切ったときの形 (何も出さずに rc=124)
      *)       echo "${2##*/}"; exit 0 ;;
    esac ;;
esac
exit 0
SH
chmod +x "$WORK/fakebin/gh"
# -w が読む間隔で sleep したかを見る (ほかのケースでは使わない。偽の gh の HANG は本物の sleep で止まる必要がある)
mkdir -p "$WORK/sleepbin"
# sleep-ok: stub: 待つのでなく、ci-log が渡した間隔の秒数を記録する偽物を置く
cat > "$WORK/sleepbin/sleep" <<'SH'
#!/bin/sh
echo "$*" >> "$SLEEP_LOG"
SH
chmod +x "$WORK/sleepbin/sleep"   # sleep-ok: stub: 上の偽物に実行の権限を付ける

for sh in bash /bin/bash; do
  # $1=名前、残り=ci-log の引数。環境は呼び出し側が渡す。RC / OUT / ERR / LOG
  run_case() {
    local name
    name="$1.$(basename "$sh")"; shift
    LOG="$WORK/$name.gh"; : > "$LOG"
    rm -f "$LOG.vn" "$LOG.idn" "$LOG.nn"   # 偽の gh の呼び出し回数 (bash と /bin/bash でケース名が同じになるので、前の回の数を持ち越さない)
    OUT="$WORK/$name.out"; ERR="$WORK/$name.err"
    RC=0
    (cd "$REPO" && GH_LOG="$LOG" PATH="$WORK/fakebin:$PATH" "$sh" "$SUT" "$@" > "$OUT" 2> "$ERR") || RC=$?
  }

  GH_FAIL_FIRST=1 run_case first_fail
  if [[ $RC -ne 0 ]] && ! grep -q 'ありません' "$ERR" && grep -q 'gh run list に失敗' "$ERR"; then
    ok "[$sh] 1 本目の gh の失敗で止まる"
  else
    fail "[$sh] 1 本目の gh の失敗: rc=$RC $(cat "$ERR")"
  fi

  GH_FAIL_SECOND=1 run_case second_fail
  if [[ $RC -ne 0 ]] && grep -q 'gh run list に失敗' "$ERR"; then
    ok "[$sh] 2 本目 (HEAD より前の赤の走査) の gh の失敗で止まる"
  else
    fail "[$sh] 2 本目の gh の失敗: rc=$RC $(cat "$ERR")"
  fi

  GH_HEAD_ROWS='111\tfailure\tLint\n222\tfailure\tTests' run_case has_failed
  if [[ $RC -eq 0 ]] && grep -qx '失敗ログ of 111' "$OUT" && grep -qx '失敗ログ of 222' "$OUT"; then
    ok "[$sh] 失敗した run を全部取りに行く"
  else
    fail "[$sh] 失敗した run: rc=$RC out=$(tr '\n' ' ' < "$OUT") err=$(cat "$ERR")"
  fi

  # HEAD より前の赤: 空白を含む workflow 名の最新 run が failure → 🚨 で名指しする。同じ workflow の古い success は見ない
  head_sha="$(git -C "$REPO" rev-parse HEAD)"
  GH_RECENT_ROWS="1\t$head_sha\tfailure\t1\t333\tsrc glogx lint\n1\t$head_sha\tsuccess\t1\t300\tsrc glogx lint" run_case stale_red
  if [[ $RC -eq 0 ]] && grep -q '🚨 まだ緑になっていない' "$ERR" && grep -q 'src glogx lint.*(ci-log 333)' "$ERR"; then
    ok "[$sh] HEAD より前の赤を名指しする"
  else
    fail "[$sh] HEAD より前の赤: rc=$RC $(cat "$ERR")"
  fi

  run_case all_green
  if [[ $RC -eq 0 ]] && grep -q '失敗した run はありません' "$ERR"; then
    ok "[$sh] 失敗が無ければそう言う"
  else
    fail "[$sh] 失敗なし: rc=$RC $(cat "$ERR")"
  fi
  if grep -q -- "--commit $head_sha --limit 40" "$LOG"; then
    ok "[$sh] HEAD の失敗 run を --commit (完全な SHA) で絞って取る"
  else
    fail "[$sh] 既定の経路が --commit で絞っていない: $(cat "$LOG")"
  fi

  # -i: 一覧の先頭が別の commit の古い run でも、headSha が一致する run の ID だけを返す
  other_sha=0123456789abcdef0123456789abcdef01234567
  GH_ID_ROWS="999\t$other_sha\n555\t$head_sha" run_case id_stale_first -i Tests
  if [[ $RC -eq 0 && "$(cat "$OUT")" == 555 ]]; then
    ok "[$sh] -i は先頭の別の commit の run を飛ばして一致する run の ID を返す"
  else
    fail "[$sh] -i の照合: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_ID_ROWS="555\t$head_sha" run_case id_short_sha -i Tests "$(git -C "$REPO" rev-parse --short HEAD)"
  if [[ $RC -eq 0 ]] && grep -q -- "--commit $head_sha --workflow Tests" "$LOG"; then
    ok "[$sh] -i は短縮 SHA を完全な SHA に展開して --commit に渡す"
  else
    fail "[$sh] -i の SHA の展開: rc=$RC $(cat "$LOG")"
  fi
  GH_ID_ROWS="999\t$other_sha" run_case id_none -i Tests
  if [[ $RC -eq 4 && ! -s "$OUT" ]] && grep -q 'run がまだありません' "$ERR"; then
    ok "[$sh] -i は push 済みの commit で一致する run が無ければ rc=4 で ID を出さない"
  else
    fail "[$sh] -i の該当なし: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_ID_ROWS="999\t$other_sha" GH_API=missing run_case id_unpushed -i Tests
  if [[ $RC -eq 5 && ! -s "$OUT" ]] && grep -q 'push していない' "$ERR"; then
    ok "[$sh] -i は GitHub に無い commit (HTTP 422) を rc=5 で分ける (待っても来ない)"
  else
    fail "[$sh] -i の push していない commit: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_ID_ROWS="999\t$other_sha" GH_API=fail run_case id_api_fail -i Tests
  if [[ $RC -eq 1 && ! -s "$OUT" ]] && grep -q 'gh run list に失敗' "$ERR" && ! grep -q 'push していない' "$ERR"; then
    ok "[$sh] -i は push 済みかを聞けなければ rc=1 (push していないとは言わない)"
  else
    fail "[$sh] -i の API の失敗: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_ID_ROWS="555\t$head_sha\n444\t$head_sha" run_case id_multi -i Tests
  if [[ $RC -eq 0 && "$(cat "$OUT")" == 555 ]] && grep -q '2 本' "$ERR"; then
    ok "[$sh] -i は同じ commit に複数あれば先頭 (作成が新しいもの) を返し、そう言う"
  else
    fail "[$sh] -i の複数: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  # 親が RUNTIMEOUT を export している環境 (make test・mutate-verify) でも、-i は上限つきの経路に入らない
  GH_ID_ROWS="555\t$head_sha" RUNTIMEOUT=/nonexistent/runtimeout run_case id_inherited_rt -i Tests
  if [[ $RC -eq 0 && "$(cat "$OUT")" == 555 ]]; then
    ok "[$sh] -i は継いだ RUNTIMEOUT に左右されない"
  else
    fail "[$sh] -i と継いだ RUNTIMEOUT: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_ID_ROWS="999\t$other_sha" GH_API=silent run_case id_api_silent -i Tests
  if [[ $RC -eq 1 && ! -s "$OUT" ]] && grep -q 'rc=124' "$ERR"; then
    ok "[$sh] -i は何も出さずに失敗した push 済みの問い合わせを rc=1 にする (run がまだ無いとは言わない)"
  else
    fail "[$sh] -i の出力なしの API の失敗: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_FAIL_ID=1 run_case id_gh_fail -i Tests
  if [[ $RC -eq 1 && ! -s "$OUT" ]] && grep -q 'gh run list に失敗' "$ERR"; then
    ok "[$sh] -i は gh の失敗で rc=1 (該当なしと区別する)"
  else
    fail "[$sh] -i の gh の失敗: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  run_case id_usage -i
  rc_usage=$RC
  run_case id_bad_commit -i Tests no-such-ref
  if [[ $rc_usage -eq 2 && $RC -eq 2 ]] && grep -q 'commit を解決できません' "$ERR"; then
    ok "[$sh] -i は workflow の名前が無いか commit を解決できなければ rc=2"
  else
    fail "[$sh] -i の引数の誤り: usage rc=$rc_usage / bad commit rc=$RC $(cat "$ERR")"
  fi

  # -w: 間隔 0 で回す。期限は秒で数えるので、期限 0 なら 1 回読んだところで判定する。
  # 期限を 20 秒に詰めておく (待ちが終わらない退行を、suite ごと止めずに rc=6 の赤にする。指定しないときの上限では 1 ケースが何時間も止まる)
  export CI_LOG_WAIT_INTERVAL=0 CI_LOG_WAIT_TIMEOUT=20
  w() { local name="$1"; shift; GH_ID_ROWS="${GH_ID_ROWS-555\t$head_sha}" run_case "$name" -w Tests "$@"; }

  GH_VIEW_SEQ='queued:|in_progress:|completed:success' w w_success
  if [[ $RC -eq 0 && "$(cat "$OUT")" == success ]] && grep -q 'run 555: in_progress' "$ERR" && grep -q 'run 555: completed' "$ERR"; then
    ok "[$sh] -w は run が終わるまで読み、success なら rc=0 で success を出す"
  else
    fail "[$sh] -w の success: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  # 待ちの途中で落ちても緑に見せない。bash 3.2 は set -e と EXIT trap があると、set -u で落ちても rc=0 で終わる
  mkdir -p "$WORK/dies/bin"
  ln -sfn "$ROOT_DIR/bin/lib" "$WORK/dies/bin/lib"
  # shellcheck disable=SC2016
  awk '/^  note_gh_fail\(\) \{$/ { print "  : \"$no_such_variable\"" } { print }' "$ROOT_DIR/bin/ci-log" > "$WORK/dies/bin/ci-log"
  sut_real="$SUT"; SUT="$WORK/dies/bin/ci-log"
  GH_VIEW_SEQ='completed:success' w w_dies
  SUT="$sut_real"
  if grep -q '^  : "$no_such_variable"$' "$WORK/dies/bin/ci-log" && [[ $RC -ne 0 && ! -s "$OUT" ]] && grep -q 'no_such_variable' "$ERR"; then
    ok "[$sh] -w は途中で落ちたら rc=0 にしない"
  else
    fail "[$sh] -w の途中で落ちたとき: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_VIEW_SEQ='FAIL|FAIL|completed:success' w w_transient
  if [[ $RC -eq 0 && "$(cat "$OUT")" == success ]] && grep -q 'gh の失敗 (2 回続けて' "$ERR"; then
    ok "[$sh] -w は gh の一時的な失敗 (502) を読み直して待ち続ける"
  else
    fail "[$sh] -w の一時的な失敗: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_VIEW_SEQ='FAIL|completed:success' CI_LOG_WAIT_GH_RETRIES=0 w w_retries0
  rc_r0=$RC
  GH_VIEW_SEQ='FAIL' CI_LOG_WAIT_GH_RETRIES=2 w w_fail_exceed
  if [[ $rc_r0 -eq 1 && $RC -eq 1 && ! -s "$OUT" ]] && grep -q '緑とは読まない' "$ERR" && [[ "$(cat "$LOG.vn")" == 3 ]]; then
    ok "[$sh] -w は gh の失敗が上限を超えて続けば rc=1 (判定不能) で、結論を出さない"
  else
    fail "[$sh] -w の失敗の上限: retries0 rc=$rc_r0 / rc=$RC out=$(cat "$OUT") 読んだ回数=$(cat "$LOG.vn" 2>/dev/null) err=$(cat "$ERR")"
  fi
  GH_VIEW_SEQ='in_progress:|completed:failure' w w_failure
  if [[ $RC -eq 3 && "$(cat "$OUT")" == failure ]] && grep -q 'ci-log 555' "$ERR"; then
    ok "[$sh] -w は failure なら rc=3 で、ログの見方を出す"
  else
    fail "[$sh] -w の failure: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_VIEW_SEQ='completed:cancelled' w w_cancelled
  if [[ $RC -eq 7 && "$(cat "$OUT")" == cancelled ]]; then
    ok "[$sh] -w は cancelled を rc=7 で分ける"
  else
    fail "[$sh] -w の cancelled: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  # -w -f: 取り消されたら、commit を含む後の run へ移る
  if ! grep -q -- '--branch' "$LOG"; then
    ok "[$sh] -w は -f が無ければ後の run を探さない"
  else
    fail "[$sh] -f なしで後の run を探した: $(cat "$LOG")"
  fi
  sha_a=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
  sha_b=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
  sha_c=cccccccccccccccccccccccccccccccccccccccc
  export GH_VIEW_555=completed:cancelled
  f() { local name="$1"; shift; w "$name" "$@" -f; }
  # 一覧は本物の gh と同じく新しい順に渡す。前の run (400)・取り消された run (600)・commit を含まない run (700) を飛ばし、含むもののうち古い方 (800) を待つ
  GH_NEXT_ROWS="900\t$sha_c\tsuccess\n800\t$sha_a\t\n700\t$sha_b\tsuccess\n600\t$sha_a\tcancelled\n555\t$head_sha\tcancelled\n400\t$sha_a\tsuccess" \
    GH_CONTAINS="$sha_a $sha_c" GH_VIEW_800=completed:failure f f_pick
  if [[ $RC -eq 3 && "$(cat "$OUT")" == failure ]] && grep -q 'run 800 へ移る.*aaaaaaaaa' "$ERR" \
       && grep -q -- '--workflow Tests --branch topic --event push' "$LOG"; then
    ok "[$sh] -w -f は同じブランチと event の、commit を含む後の run のうち、取り消されていない古いものへ移る"
  else
    fail "[$sh] -w -f の移る先: rc=$RC out=$(cat "$OUT") log=$(cat "$LOG") err=$(cat "$ERR")"
  fi
  # 移った先も取り消されたら、さらに後の run へ移る (一覧ではまだ走っていた run が、読んだときに取り消されている)
  GH_NEXT_ROWS="700\t$sha_c\t\n600\t$sha_a\t" GH_CONTAINS="$sha_a $sha_c" \
    GH_VIEW_600=completed:cancelled GH_VIEW_700=completed:success f f_twice
  if [[ $RC -eq 0 && "$(cat "$OUT")" == success ]] && grep -q 'run 600 へ移る' "$ERR" && grep -q 'run 700 へ移る' "$ERR"; then
    ok "[$sh] -w -f は移った先が取り消されたら、さらに後へ移る"
  else
    fail "[$sh] -w -f の 2 回目: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_NEXT_FAIL_N=1 GH_NEXT_ABSENT_N=2 GH_NEXT_ROWS="600\t$sha_a\t" GH_CONTAINS="$sha_a" GH_VIEW_600=completed:success f f_late
  if [[ $RC -eq 0 && "$(cat "$OUT")" == success ]] && grep -q 'HTTP 502\|gh の失敗 (1 回' "$ERR"; then
    ok "[$sh] -w -f は後の run が現れるまで待ち、一時的な gh の失敗を読み直す"
  else
    fail "[$sh] -w -f の現れるまでの待ち: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_NEXT_ROWS="600\t$sha_b\tsuccess" GH_NOT_CONTAINS=behind CI_LOG_WAIT_APPEAR=0 f f_none
  if [[ $RC -eq 7 && "$(cat "$OUT")" == cancelled ]] && grep -q '後の「Tests」の run を見つけられなかった' "$ERR"; then
    ok "[$sh] -w -f は commit を含む後の run が期限までに現れなければ rc=7"
  else
    fail "[$sh] -w -f の移る先なし: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_NEXT_ROWS="600\t$head_sha\t" GH_CONTAINS="$head_sha" GH_CONTAINS_AS=identical GH_VIEW_600=completed:success f f_identical
  if [[ $RC -eq 0 && "$(cat "$OUT")" == success ]]; then
    ok "[$sh] -w -f は同じ commit の後の run へも移る"
  else
    fail "[$sh] -w -f の同じ commit: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_NEXT_ROWS="600\t$sha_a\tsuccess" GH_NOT_CONTAINS='' CI_LOG_WAIT_GH_RETRIES=1 f f_empty_compare
  if [[ $RC -eq 1 && ! -s "$OUT" ]] && grep -q 'compare の答えを読めない' "$ERR"; then
    ok "[$sh] -w -f は compare の空の答えを「含まない」と読まず、続けば rc=1"
  else
    fail "[$sh] -w -f の空の compare: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  # 含まない run は 1 回しか聞かず、まだ無い間も読む間隔を空ける。偽の sleep は時計を進めないので、一覧を 3 回読んだ後に含む run を出す
  SLEEP_LOG="$WORK/follow.$(basename "$sh").log"; : > "$SLEEP_LOG"
  SLEEP_LOG="$SLEEP_LOG" PATH="$WORK/sleepbin:$PATH" CI_LOG_WAIT_INTERVAL=7 GH_NEXT_LATE_N=3 GH_NEXT_LATE_ROW="700\t$sha_a\t" \
    GH_NEXT_ROWS="600\t$sha_b\tsuccess" GH_CONTAINS="$sha_a" GH_VIEW_700=completed:success f f_poll
  if [[ $RC -eq 0 && "$(grep -c "compare/.*$sha_b" "$LOG")" -eq 1 && "$(tr '\n' ' ' < "$SLEEP_LOG")" == '7 7 7 ' ]]; then
    ok "[$sh] -w -f は後の run を待つ間も間隔を空け、含まないと分かった run を聞き直さない"
  else
    fail "[$sh] -w -f の間隔と聞き直し: rc=$RC 間隔=$(tr '\n' ' ' < "$SLEEP_LOG") log=$(cat "$LOG") err=$(cat "$ERR")"
  fi
  # 期限は偽の時計で見る (実時間で数えると、負荷で読み取りが遅れた日に落ちる)。写しの SECONDS を、偽の sleep が渡された秒数だけ進めるファイルに替える
  mkdir -p "$WORK/clock/bin" "$WORK/clockbin"
  ln -sfn "$ROOT_DIR/bin/lib" "$WORK/clock/bin/lib"
  # shellcheck disable=SC2016
  sed -e 's/=\$SECONDS/=$(cat "$CLOCK")/' -e 's/((SECONDS - /(($(cat "$CLOCK") - /g' "$ROOT_DIR/bin/ci-log" > "$WORK/clock/bin/ci-log"
  # sleep-ok: stub: 待たずに時計だけを進める偽物を置く
  printf '#!/bin/sh\necho $(($(cat "$CLOCK") + $1)) > "$CLOCK"\n' > "$WORK/clockbin/sleep"
  chmod +x "$WORK/clockbin/sleep"   # sleep-ok: stub: 上の偽物に実行の権限を付ける
  export CLOCK="$WORK/clock/now"
  sut_real="$SUT"; SUT="$WORK/clock/bin/ci-log"
  # 取り消しを読むのは 400 秒の時点。現れるまでの期限 (300 秒) を移るときに数え直さなければ、1 回目の探しで切れる
  echo 0 > "$CLOCK"
  PATH="$WORK/clockbin:$PATH" GH_VIEW_555='' GH_VIEW_SEQ='in_progress:|in_progress:|completed:cancelled' CI_LOG_WAIT_INTERVAL=200 CI_LOG_WAIT_APPEAR=300 \
    CI_LOG_WAIT_TIMEOUT=3600 GH_NEXT_ABSENT_N=1 GH_NEXT_ROWS="600\t$sha_a\t" GH_CONTAINS="$sha_a" GH_VIEW_600=completed:success f f_appear_reset
  rc_ar=$RC
  # 全体の上限 (500 秒) は 600 秒の時点の探しで切れる。移るときに数え直していれば、800 秒の時点の探しで見つけて success になる
  echo 0 > "$CLOCK"
  PATH="$WORK/clockbin:$PATH" GH_VIEW_555='' GH_VIEW_SEQ='in_progress:|in_progress:|completed:cancelled' CI_LOG_WAIT_INTERVAL=200 CI_LOG_WAIT_APPEAR=1000 \
    CI_LOG_WAIT_TIMEOUT=500 GH_NEXT_ABSENT_N=2 GH_NEXT_ROWS="600\t$sha_a\t" GH_CONTAINS="$sha_a" GH_VIEW_600=completed:success f f_total
  rc_to=$RC; out_to="$(cat "$OUT")"; err_to="$(cat "$ERR")"
  # 含まない run が並んでいても、期限 (300 秒) を過ぎたら残りを聞かない。1 本 200 秒かかるので 2 本で切れる
  echo 0 > "$CLOCK"
  PATH="$WORK/clockbin:$PATH" CI_LOG_WAIT_APPEAR=300 CI_LOG_WAIT_TIMEOUT=3600 GH_COMPARE_SEC=200 \
    GH_NEXT_ROWS="604\t$sha_b\t\n603\t$sha_b\t\n602\t$sha_b\t\n601\t$sha_b\t" f f_many
  if [[ $RC -eq 7 && "$(grep -c 'compare/' "$LOG")" -eq 2 ]] && grep -q 'run 603 から後ろは見ていない' "$ERR"; then
    ok "[$sh] -w -f は 1 本聞くごとに期限を見る"
  else
    fail "[$sh] -w -f の 1 本ごとの期限: rc=$RC compare=$(grep -c 'compare/' "$LOG") err=$(cat "$ERR")"
  fi
  # 後の run の一覧を読めないまま全体の上限が来たら、判定できない (rc=1)。run がまだ無いとは言わない
  echo 0 > "$CLOCK"
  PATH="$WORK/clockbin:$PATH" CI_LOG_WAIT_INTERVAL=200 CI_LOG_WAIT_APPEAR=1000 CI_LOG_WAIT_TIMEOUT=500 CI_LOG_WAIT_GH_RETRIES=99 GH_NEXT_FAIL_N=99 f f_fail_total
  if [[ $RC -eq 1 && ! -s "$OUT" ]] && grep -q '直前の読み取りが gh の失敗' "$ERR"; then
    ok "[$sh] -w -f は後の run を読めないまま全体の上限が来たら rc=1"
  else
    fail "[$sh] -w -f の読めないままの上限: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  SUT="$sut_real"
  if [[ $rc_ar -eq 0 && $rc_to -eq 6 && -z "$out_to" && "$err_to" == *"全体の上限 500 秒が来た"* ]] && ! grep -v '^ *#' "$WORK/clock/bin/ci-log" | grep SECONDS >/dev/null; then
    ok "[$sh] -w -f は、現れるまでの期限を移るたびに数え直し、全体の上限は数え直さない (rc=6)"
  else
    fail "[$sh] -w -f の期限: 現れるまで rc=$rc_ar / 全体 rc=$rc_to out=$out_to err=$err_to"
  fi
  GH_NEXT_ROWS="600\t$sha_a\tsuccess" GH_COMPARE_FAIL=1 CI_LOG_WAIT_GH_RETRIES=2 f f_gh_fail
  if [[ $RC -eq 1 && ! -s "$OUT" ]] && grep -q '緑とは読まない' "$ERR"; then
    ok "[$sh] -w -f は commit を含むかを聞けない失敗が続けば rc=1 で、結論を出さない"
  else
    fail "[$sh] -w -f の gh の失敗: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  unset GH_VIEW_555
  run_case f_alone -f Tests; rc_fa=$RC
  run_case f_with_id -i -f Tests
  if [[ $rc_fa -eq 2 && $RC -eq 2 ]] && [[ ! -s "$LOG" ]]; then
    ok "[$sh] -f は -w が無ければ rc=2"
  else
    fail "[$sh] -f だけ: rc=$rc_fa / -i と: rc=$RC $(cat "$ERR")"
  fi
  GH_VIEW_SEQ='completed:' CI_LOG_WAIT_GH_RETRIES=1 w w_empty_concl
  if [[ $RC -eq 1 && ! -s "$OUT" && "$(cat "$LOG.vn")" == 2 ]]; then
    ok "[$sh] -w は completed で結論が空なら緑と読まず、読み直しが尽きたら rc=1"
  else
    fail "[$sh] -w の空の結論: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_VIEW_SEQ='in_progress:' CI_LOG_WAIT_TIMEOUT=0 w w_timeout
  if [[ $RC -eq 6 && ! -s "$OUT" ]] && grep -q '最後の状態: in_progress' "$ERR"; then
    ok "[$sh] -w は期限までに終わらなければ rc=6"
  else
    fail "[$sh] -w の期限: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_ID_ABSENT_N=2 GH_VIEW_SEQ='completed:success' w w_appear
  if [[ $RC -eq 0 && "$(cat "$OUT")" == success && "$(grep -c 'run がまだありません' "$ERR")" -eq 1 ]]; then
    ok "[$sh] -w は run がまだ無ければ現れるまで待つ (まだ無いことは 1 回だけ言う)"
  else
    fail "[$sh] -w の現れるまでの待ち: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_ID_ROWS="999\t$other_sha" CI_LOG_WAIT_APPEAR=0 w w_never
  # 全体の期限 (20 秒) も同じ rc=4 で抜けるので、現れるまでの期限 (0 秒) で抜けたことを秒数で見る
  if [[ $RC -eq 4 && ! -s "$OUT" ]] && grep -q 'ci-log: 0 秒待っても .* run が現れない' "$ERR"; then
    ok "[$sh] -w は期限までに run が現れなければ rc=4"
  else
    fail "[$sh] -w の現れない run: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_ID_ROWS="999\t$other_sha" GH_API=missing w w_unpushed
  if [[ $RC -eq 5 && ! -s "$OUT" ]] && grep -q 'push していない' "$ERR"; then
    ok "[$sh] -w は GitHub に無い commit なら待たずに rc=5"
  else
    fail "[$sh] -w の push していない commit: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_ID_FAIL_N=1 GH_VIEW_SEQ='completed:success' w w_id_transient
  if [[ $RC -eq 0 && "$(cat "$OUT")" == success ]] && grep -q 'HTTP 502' "$ERR"; then
    ok "[$sh] -w は run の ID を引く gh の一時的な失敗も読み直す"
  else
    fail "[$sh] -w の ID の一時的な失敗: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_VIEW_SEQ='HANG|completed:success' CI_LOG_WAIT_GH_TIMEOUT=1 w w_hang
  if [[ $RC -eq 0 && "$(cat "$OUT")" == success ]] && grep -q 'gh の失敗 (1 回続けて' "$ERR"; then
    ok "[$sh] -w は止まった gh の呼び出しを CI_LOG_WAIT_GH_TIMEOUT で切って読み直す"
  else
    fail "[$sh] -w の止まった gh: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  # 一覧の先頭が別の commit の run でも、一致する run (555) を待つ。偽の gh は 555 以外の run view に 404 を返す
  GH_ID_ROWS="999\t$other_sha\n555\t$head_sha" GH_VIEW_SEQ='completed:success' w w_stale_first
  if [[ $RC -eq 0 && "$(cat "$OUT")" == success ]] && grep -q -- 'run view 555 --json status,conclusion,attempt' "$LOG"; then
    ok "[$sh] -w は先頭の別の commit の run を飛ばし、一致する run の状態と結論を読む"
  else
    fail "[$sh] -w の照合: rc=$RC out=$(cat "$OUT") log=$(cat "$LOG") err=$(cat "$ERR")"
  fi
  # 失敗の回数は「続けて」数える: 間に読めた回があれば 0 に戻る (上限 1 でも、離れた 2 回の失敗では抜けない)
  GH_VIEW_SEQ='FAIL|in_progress:|FAIL|completed:success' CI_LOG_WAIT_GH_RETRIES=1 w w_fail_apart
  if [[ $RC -eq 0 && "$(cat "$OUT")" == success ]]; then
    ok "[$sh] -w は読めた回を挟んだ失敗を続けた失敗と数えない"
  else
    fail "[$sh] -w の続けた失敗の数え方: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  # run の ID を引く gh が失敗し続けたまま現れるまでの期限が来たら、run が無い (rc=4) ではなく判定不能 (rc=1)
  # 失敗の上限 (指定しなければ 5 回) で抜けたのと区別するため、上限を上げて期限の文言を見る
  GH_ID_FAIL_N=99 CI_LOG_WAIT_APPEAR=0 CI_LOG_WAIT_GH_RETRIES=99 w w_id_fail_appear
  rc_ifa=$RC; err_ifa="$(cat "$ERR")"
  GH_ID_ROWS="999\t$other_sha" GH_API=silent CI_LOG_WAIT_APPEAR=0 CI_LOG_WAIT_GH_RETRIES=99 w w_api_silent
  if [[ $rc_ifa -eq 1 && $RC -eq 1 && ! -s "$OUT" ]] && grep -q '0 秒の期限が来たとき.*直前の読み取りが gh の失敗' "$ERR" \
       && [[ "$err_ifa" == *'0 秒の期限が来たとき'*'直前の読み取りが gh の失敗'* ]] && ! grep -q 'run が現れない' "$ERR"; then
    ok "[$sh] -w は run の ID を gh の失敗 (出力なしの時間切れを含む) で引けないまま期限が来たら rc=1 にし、run が無いとは言わない"
  else
    fail "[$sh] -w の ID を引けない期限: list の失敗 rc=$rc_ifa / api の時間切れ rc=$RC err=$(cat "$ERR")"
  fi
  # 一度失敗した後に run が無いと読めたら、期限では run が現れない (rc=4) と言う。期限を 2 秒にするのは、1 回目の (失敗の) 読み取りの
  # 直後の期限の判定に秒の境目で届かないため (1 秒だと境目をまたいだ瞬間に 1 回目の直後で判定し、rc=1 になりうる)
  GH_ID_FAIL_N=1 GH_ID_ROWS="999\t$other_sha" CI_LOG_WAIT_APPEAR=2 w w_fail_then_absent
  if [[ $RC -eq 4 && ! -s "$OUT" ]] && grep -q 'ci-log: 2 秒待っても .* run が現れない' "$ERR" && grep -q 'HTTP 502' "$ERR"; then
    ok "[$sh] -w は失敗の後に run が無いと読めていれば、期限で run が現れない (rc=4) と言う"
  else
    fail "[$sh] -w の失敗の後の現れない run: rc=$RC err=$(cat "$ERR")"
  fi
  GH_NO_WF=Tests w w_no_workflow
  if [[ $RC -eq 1 && "$(grep -c -- 'run list --commit' "$LOG")" -eq 1 ]] && grep -q 'workflow「Tests」が見つからない' "$ERR" && ! grep -q 'gh の失敗 (' "$ERR"; then
    ok "[$sh] -w は workflow の名前が無ければ読み直さずに rc=1"
  else
    fail "[$sh] -w の名前の誤り: rc=$RC err=$(cat "$ERR")"
  fi
  GH_VIEW_SEQ='completed:skipped' w w_skipped
  if [[ $RC -eq 3 && "$(cat "$OUT")" == skipped ]]; then
    ok "[$sh] -w は success 以外の結論 (skipped) を rc=3 にする"
  else
    fail "[$sh] -w の skipped: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
  fi
  GH_VIEW_SEQ=':' CI_LOG_WAIT_GH_RETRIES=1 w w_empty_status
  if [[ $RC -eq 1 && ! -s "$OUT" && "$(cat "$LOG.vn")" == 2 ]]; then
    ok "[$sh] -w は状態が空の応答を読めた回と数えず、続けば rc=1"
  else
    fail "[$sh] -w の空の状態: rc=$RC out=$(cat "$OUT") 読んだ回数=$(cat "$LOG.vn" 2>/dev/null) err=$(cat "$ERR")"
  fi
  # 読む間隔で sleep する (sleep を外して API を間隔なしで叩き続ける退行を見る)
  SLEEP_LOG="$WORK/interval.$(basename "$sh").log"; : > "$SLEEP_LOG"
  SLEEP_LOG="$SLEEP_LOG" PATH="$WORK/sleepbin:$PATH" CI_LOG_WAIT_INTERVAL=7 GH_VIEW_SEQ='in_progress:|in_progress:|completed:success' w w_interval
  if [[ $RC -eq 0 && "$(tr '\n' ' ' < "$SLEEP_LOG")" == '7 7 ' ]]; then
    ok "[$sh] -w は読むたびに CI_LOG_WAIT_INTERVAL 秒の間を空ける"
  else
    fail "[$sh] -w の間隔: rc=$RC 間隔の引数=$(tr '\n' ' ' < "$SLEEP_LOG") err=$(cat "$ERR")"
  fi
  CI_LOG_WAIT_INTERVAL='１' GH_VIEW_SEQ='completed:success' w w_bad_env
  rc_env=$RC
  CI_LOG_WAIT_TIMEOUT=abc GH_VIEW_SEQ='completed:success' w w_bad_timeout
  rc_bt=$RC
  CI_LOG_WAIT_GH_TIMEOUT=0 GH_VIEW_SEQ='completed:success' w w_zero_gh_timeout
  rc_zt=$RC
  run_case w_usage -w
  if [[ $rc_env -eq 2 && $rc_bt -eq 2 && $rc_zt -eq 2 && $RC -eq 2 ]]; then
    ok "[$sh] -w は環境変数が整数でない (全角の数字を含む)・gh の上限が 0・workflow の名前が無いなら rc=2"
  else
    fail "[$sh] -w の引数の誤り: interval rc=$rc_env / timeout rc=$rc_bt / gh_timeout=0 rc=$rc_zt / usage rc=$RC $(cat "$ERR")"
  fi
  unset CI_LOG_WAIT_INTERVAL CI_LOG_WAIT_TIMEOUT
done

if (( fails )); then
  echo "FAIL: $fails 件" >&2
  exit 1
fi
echo "OK ci-log ($passes 件)"
