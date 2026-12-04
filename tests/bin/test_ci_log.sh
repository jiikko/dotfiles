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
      *"--workflow"*) [ -n "${GH_FAIL_ID:-}" ] && { echo "HTTP 401: Bad credentials" >&2; exit 1; }
                      # -w の待ち: 最初の GH_ID_FAIL_N 回は 502、続く GH_ID_ABSENT_N 回は空を返す
                      n=$(($(cat "$GH_LOG.idn" 2>/dev/null || echo 0) + 1)); echo "$n" > "$GH_LOG.idn"
                      [ "$n" -le "${GH_ID_FAIL_N:-0}" ] && { echo "HTTP 502: Server Error" >&2; exit 1; }
                      [ "$n" -le $((${GH_ID_FAIL_N:-0} + ${GH_ID_ABSENT_N:-0})) ] && exit 0
                      [ -n "${GH_ID_ROWS:-}" ] && printf '%b\n' "$GH_ID_ROWS"; exit 0 ;;
      *"--limit 40"*) [ -n "${GH_FAIL_FIRST:-}" ] && { echo "HTTP 401: Bad credentials" >&2; exit 1; }
                      [ -n "${GH_FAILED_ROWS:-}" ] && printf '%b\n' "$GH_FAILED_ROWS"; exit 0 ;;
      *"--limit 60"*) [ -n "${GH_FAIL_SECOND:-}" ] && { echo "HTTP 401: Bad credentials" >&2; exit 1; }
                      [ -n "${GH_RECENT_ROWS:-}" ] && printf '%b\n' "$GH_RECENT_ROWS"; exit 0 ;;
      *) echo "(run 一覧)"; exit 0 ;;
    esac ;;
  "run view")
    case "$*" in
      *"--json"*)   # -w が状態を読む。GH_VIEW_SEQ の n 回目 ('|' 区切り。尽きたら最後を繰り返す) を返す
        n=$(($(cat "$GH_LOG.vn" 2>/dev/null || echo 0) + 1)); echo "$n" > "$GH_LOG.vn"
        item=$(printf '%s\n' "$GH_VIEW_SEQ" | tr '|' '\n' | sed -n "${n}p")
        [ -n "$item" ] || item=$(printf '%s\n' "$GH_VIEW_SEQ" | tr '|' '\n' | tail -n 1)
        case "$item" in
          FAIL) echo "failed to get run: HTTP 502: Server Error" >&2; exit 1 ;;
          HANG) exec sleep 30 ;;  # sleep-ok: dummy: 止まった gh の呼び出しを演じる (CI_LOG_WAIT_GH_TIMEOUT で切られるのを見る)
          *) printf '%s\t%s\n' "${item%%:*}" "${item#*:}"; exit 0 ;;
        esac ;;
      *) echo "失敗ログ of $3"; exit 0 ;;
    esac ;;
  "api repos/{owner}/{repo}/commits/"*)   # -i が push 済みかを聞く。GH_API=missing / fail で GitHub に無い / 失敗を演じる
    case "${GH_API:-found}" in
      missing) echo '{"message":"No commit found"}'; echo "gh: No commit found for SHA: ${2##*/} (HTTP 422)" >&2; exit 1 ;;
      fail)    echo "error connecting to api.github.com" >&2; exit 1 ;;
      *)       echo "${2##*/}"; exit 0 ;;
    esac ;;
esac
exit 0
SH
chmod +x "$WORK/fakebin/gh"

for sh in bash /bin/bash; do
  # $1=名前、残り=ci-log の引数。環境は呼び出し側が渡す。RC / OUT / ERR / LOG
  run_case() {
    local name
    name="$1.$(basename "$sh")"; shift
    LOG="$WORK/$name.gh"; : > "$LOG"
    rm -f "$LOG.vn" "$LOG.idn"   # 偽の gh の呼び出し回数 (bash と /bin/bash でケース名が同じになるので、前の回の数を持ち越さない)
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

  GH_FAILED_ROWS='111\tLint\n222\tTests' run_case has_failed
  if [[ $RC -eq 0 ]] && grep -qx '失敗ログ of 111' "$OUT" && grep -qx '失敗ログ of 222' "$OUT"; then
    ok "[$sh] 失敗した run を全部取りに行く"
  else
    fail "[$sh] 失敗した run: rc=$RC out=$(tr '\n' ' ' < "$OUT") err=$(cat "$ERR")"
  fi

  # HEAD より前の赤: 空白を含む workflow 名の最新 run が failure → 🚨 で名指しする。同じ workflow の古い success は見ない
  head_sha="$(git -C "$REPO" rev-parse HEAD)"
  GH_RECENT_ROWS="src glogx lint\t$head_sha\tfailure\t333\nsrc glogx lint\t$head_sha\tsuccess\t300" run_case stale_red
  if [[ $RC -eq 0 ]] && grep -q '🚨 HEAD より前に' "$ERR" && grep -q 'src glogx lint.*(ci-log 333)' "$ERR"; then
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
  # 期限を 20 秒に詰めておく (待ちが終わらない退行を、suite ごと止めずに rc=6 の赤にする。指定しないときの 3600 秒では 1 ケースが 1 時間止まる)
  export CI_LOG_WAIT_INTERVAL=0 CI_LOG_WAIT_TIMEOUT=20
  w() { local name="$1"; shift; GH_ID_ROWS="${GH_ID_ROWS-555\t$head_sha}" run_case "$name" -w Tests "$@"; }

  GH_VIEW_SEQ='queued:|in_progress:|completed:success' w w_success
  if [[ $RC -eq 0 && "$(cat "$OUT")" == success ]] && grep -q 'run 555: in_progress' "$ERR" && grep -q 'run 555: completed' "$ERR"; then
    ok "[$sh] -w は run が終わるまで読み、success なら rc=0 で success を出す"
  else
    fail "[$sh] -w の success: rc=$RC out=$(cat "$OUT") err=$(cat "$ERR")"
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
  GH_VIEW_SEQ='completed:' CI_LOG_WAIT_GH_RETRIES=1 w w_empty_concl
  if [[ $RC -eq 1 && ! -s "$OUT" ]]; then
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
  if [[ $RC -eq 4 && ! -s "$OUT" ]] && grep -q 'run が現れない' "$ERR"; then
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
  CI_LOG_WAIT_INTERVAL='１' GH_VIEW_SEQ='completed:success' w w_bad_env
  rc_env=$RC
  run_case w_usage -w
  if [[ $rc_env -eq 2 && $RC -eq 2 ]]; then
    ok "[$sh] -w は環境変数が整数でない (全角の数字を含む) か workflow の名前が無ければ rc=2"
  else
    fail "[$sh] -w の引数の誤り: env rc=$rc_env / usage rc=$RC $(cat "$ERR")"
  fi
  unset CI_LOG_WAIT_INTERVAL CI_LOG_WAIT_TIMEOUT
done

if (( fails )); then
  echo "FAIL: $fails 件" >&2
  exit 1
fi
echo "OK ci-log ($passes 件)"
