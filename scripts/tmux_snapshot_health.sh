#!/usr/bin/env bash
# スナップショット機構の健全性チェック。「保存/復元が静かに壊れている」を検出する。
#
# なぜ必要か (2026-07-30 の一次事実):
#   周期スナップショット保存が「設定されていただけで一度も動いていなかった」のに 17 日以上
#   誰も気づかなかった。原因は失敗が完全に silent だったこと。手動復元が 29 セッション中 22 で
#   途中死したのも無記録だった。個別のバグは直したが、同型の再発を防ぐには
#   「壊れていることが見える」機構自体が要る。それが本スクリプト。
#
# 判定項目 (どれか 1 つでも NG なら exit 1。NG が無く、保存の途中で 3 の判定を見送っただけなら exit 3):
#   1. last スナップショットの鮮度 — 保存間隔の 2 倍 (最低 30 分) を超えて古ければ NG。
#      保存経路が全部死んでいる / ガードで恒久 reject されている等をまとめて捕まえる。
#   2. 常駐プロセスの生存 — 周期保存と watchdog が居るか (lock の owner pid で判定)。
#   3. last と pane_contents.tar.gz の世代整合 — layout より archive が極端に古ければ、
#      復元しても pane 内容が別世代になる (window は出るのに中身が無い silent な喪失)。
#   4. 保存内容と現状の乖離 — last に載っているセッション数と実セッション数の差を報告する
#      (live > saved = 未保存の作業がある / saved > live = 未復元のセッションがある)。
#      差自体は正常な場合もあるので NG にはせず、常に数値を出す。
#
# 使い方:
#   scripts/tmux_snapshot_health.sh          人間向けに全項目を表示 (exit 0/1/3)
#   scripts/tmux_snapshot_health.sh --quiet  NG のときだけ 1 行出力 (自動チェック用)
#
# 呼び出し元: watchdog の定期チェック (scripts/tmux_server_watchdog.sh) と手動。
# default socket のサーバ以外では判定対象外として exit 0 (隔離テストサーバを NG にしない)。
set -uo pipefail
unset CDPATH

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
# shellcheck source=scripts/lib/tmux_resurrect_guards.sh
. "$SCRIPT_DIR/lib/tmux_resurrect_guards.sh"

TT_WATCHDOG_DIR="${TT_WATCHDOG_DIR:-$HOME/.cache/tt-watchdog}"
TT_PERIODIC_STATE_DIR="${TT_PERIODIC_STATE_DIR:-$HOME/.cache/tt-periodic-save}"
# 鮮度 NG の下限 (秒)。保存間隔が短く設定されていても、これより厳しくは判定しない
TT_HEALTH_MIN_STALE_SECONDS="${TT_HEALTH_MIN_STALE_SECONDS:-1800}"
# archive が layout より古く、vendor が pane の中身を集める dir が空でないとき、layout の書き込みからこの秒数のうちは
# 保存の途中とみなす (下の 3 節)。保存が途中で殺されると dir は空にならないので、時間の上限を外さない
TT_HEALTH_ARCHIVE_SKEW_SECONDS="${TT_HEALTH_ARCHIVE_SKEW_SECONDS:-600}"
# archive の最後の書き込みからこの秒数のうちは、中身の検査が落ちても保存の途中とみなす (下の 3 節)
TT_HEALTH_ARCHIVE_WRITING_SECONDS="${TT_HEALTH_ARCHIVE_WRITING_SECONDS:-30}"

quiet=0
[ "${1:-}" = "--quiet" ] && quiet=1

if ! tt_on_default_server; then
  [ "$quiet" -eq 1 ] || printf 'default socket のサーバではないので、判定しない\n'
  exit 0
fi

problems=()
lines=()

# mtime 取得は guards.sh の tt_mtime_of に集約 (GNU / BSD の stat 方言差の罠はあちらに記録)

rdir="$(tt_resurrect_dir 2>/dev/null)"
last_link="$rdir/last"
now="$(date +%s)"

# --- 1. last の鮮度 --------------------------------------------------------------------
interval_min="$(tt_save_interval_minutes)"
threshold=$(( interval_min * 60 * 2 ))
[ "$threshold" -lt "$TT_HEALTH_MIN_STALE_SECONDS" ] && threshold="$TT_HEALTH_MIN_STALE_SECONDS"

last_target="$(readlink "$last_link" 2>/dev/null || true)"
archive="$rdir/pane_contents.tar.gz"
if [ -z "$last_target" ] || [ ! -f "$rdir/$last_target" ]; then
  problems+=("last スナップショットが無い (保存が一度も成功していない)")
  lines+=("last: なし")
  have_last=0
else
  # last の有無は経過秒の符号で持たない: last の mtime が未来 (時計の巻き戻し) だと経過秒が負になり、last が無いのと
  # 区別できず、下の pane の照合とセッション数の集計を飛ばす
  have_last=1
  last_mtime="$(tt_mtime_of "$rdir/$last_target")"
  # 🚨 鮮度の入力は「last の mtime」だけにしないこと。upstream は状態無変化のとき新 layout を
  #   捨てて last を据え置く (dedup) ため、保存が成功していても last の mtime は前進しない。
  #   構成変化のない夜間・週末に「保存経路が止まっている」と誤検知する。
  #   保存が走ったことは archive の mtime に現れるので、両者の新しい方を「最後に保存が成功した
  #   時刻」として使う。
  fresh_mtime="${last_mtime:-0}"
  # 未来の mtime (時計の巻き戻し) の archive は採らない。採ると、ずれた秒数のあいだ鮮度の NG が出ない
  if [ -f "$archive" ]; then
    a_m="$(tt_mtime_of "$archive")"
    [ "${a_m:-0}" -gt "$fresh_mtime" ] && [ "${a_m:-0}" -le "$now" ] && fresh_mtime="$a_m"
  fi
  last_age=$(( now - fresh_mtime ))
  lines+=("last: $last_target (最後の保存 $(( last_age / 60 )) 分前 / 閾値 $(( threshold / 60 )) 分)")
  if [ "$last_age" -gt "$threshold" ]; then
    problems+=("最後の保存が $(( last_age / 60 )) 分前で古い (保存間隔 ${interval_min} 分の 2 倍超) — 保存経路が止まっている疑い")
  fi
fi

# --- 2. 常駐プロセスの生存 --------------------------------------------------------------
daemon_alive() {  # $1=state dir, $2=表示名
  local d found=0
  for d in "$1"/*.lock; do
    [ -d "$d" ] || continue
    # 🚨 owner ファイルを自分で読んで kill -0 に渡さないこと。書式 ("pid<TAB>lstart") を
    # 知っているのは guards.sh 側だけで、tab 以降が混ざると kill が illegal pid で必ず失敗し、
    # 常駐プロセスが生きていても「不在」と誤報する (実測 2026-08-20)。判定は書き手と対の
    # tt_lock_owner_alive に委ねる (pid 再利用の照合もそちらが持つ)。
    if tt_lock_owner_alive "$d"; then found=1; fi
  done
  if [ "$found" -eq 1 ]; then
    lines+=("$2: 稼働中")
  else
    problems+=("$2 が居ない")
    lines+=("$2: 不在")
  fi
}
daemon_alive "$TT_PERIODIC_STATE_DIR" "周期保存"
daemon_alive "$TT_WATCHDOG_DIR" "watchdog"

# --- 3. archive の中身の健全性 (mtime ではなく実際に読めるかで判定) ---------------------
# 🚨 mtime 比較では今回の破損を検出できない。truncate された archive は mtime が新しくなるため
#   「archive の方が新しい = OK」に見えてしまう (レビューで実証 2026-07-30: 200 byte の壊れた
#   archive でも mtime 判定は OK を返した)。中身を読んで last の pane 集合を包含しているかだけが
#   唯一この破損を捕まえる検査。壊れていれば「window は復元されるのに全 pane の scrollback が
#   空」という silent なデータ喪失が確定している状態。
# 🚨 vendor の保存は同じ archive へ `tar | gzip >` で上書きするので、書き込みの途中を読むと壊れている・空に見える
#   (watchdog は 300 秒ごとにここを呼ぶ)。読んでいる間に archive が変わったか、最後の書き込みが
#   TT_HEALTH_ARCHIVE_WRITING_SECONDS 以内なら、この回は判定を見送る。本当に壊れていれば次の回 (書き込みが止まった後) に出る。
#   vendor の save_all は layout を書いて last を進めてから、pane の中身を $rdir/save/pane_contents/ に集め、archive を
#   書き、その dir を空にする。その間は archive が前の世代のままで、新しい last の pane が「入っていない」に見えるので、
#   archive が last より古く、その dir が空でなく、last の書き込みが TT_HEALTH_ARCHIVE_SKEW_SECONDS 以内のときも見送る。
#   dir を見ずに時間だけで見送らない: archive の書き込みに失敗した保存 (wrapper が前の archive を戻す) も archive が
#   last より古く残るので、保存が 10 分に 1 回より多いと毎回見送り、壊れた状態を一度も報告しない
#   未来の mtime (時計の巻き戻し) は「書き込みの直後」に数えない。数えると壊れた archive の報告が、ずれた秒数のあいだ止まる
#   保存の lock は見ない (書式を知っているのは tmux_resurrect_save.sh だけで、ここで読むと書式を 2 か所に持つ)
arch_problems=()
arch_deferred=0
arch_fp() { [ -f "$archive" ] && printf '%s:%s' "$(tt_mtime_of "$archive")" "$(wc -c < "$archive" 2>/dev/null | tr -d ' ')"; }
if tt_capture_contents_on; then
  arch_fp_before="$(arch_fp)"
  if [ ! -f "$archive" ]; then
    arch_problems+=("pane_contents.tar.gz が無い (capture-pane-contents on なのに pane 内容が復元できない)")
    lines+=("archive: なし")
  elif ! gzip -t "$archive" 2>/dev/null; then
    arch_problems+=("pane_contents.tar.gz が壊れている (gzip として読めない) — 復元すると全 pane の scrollback が失われる")
    lines+=("archive: 破損 ($(wc -c < "$archive" | tr -d ' ') bytes)")
  else
    entries="$(tar tzf "$archive" 2>/dev/null | grep -c 'pane-' || true)"
    lines+=("archive: entry $entries 個")
    if [ "${entries:-0}" -eq 0 ]; then
      arch_problems+=("pane_contents.tar.gz に pane が 1 つも入っていない — scrollback が復元されない")
    elif [ "$have_last" -eq 1 ]; then
      # last の pane 行が archive の entry に含まれているか (世代不一致・部分欠落の検出)
      want="$(awk -F'\t' '$1=="pane"{printf "pane-%s:%s.%s\n", $2, $3, $6}' "$rdir/$last_target" 2>/dev/null | sort -u)"
      have="$(tar tzf "$archive" 2>/dev/null | sed -E 's|^\./pane_contents/||' | sort -u)"
      miss="$(comm -23 <(printf '%s\n' "$want") <(printf '%s\n' "$have") 2>/dev/null | grep -c . || true)"
      lines+=("archive: last の pane のうち未収録 $miss 個")
      if [ "${miss:-0}" -gt 0 ]; then
        arch_problems+=("archive に last の pane が $miss 個入っていない — その pane は復元しても中身が空になる")
      fi
    fi
  fi
  if [ "${#arch_problems[@]}" -gt 0 ]; then
    arch_fp_after="$(arch_fp)"
    a_m="$(tt_mtime_of "$archive" 2>/dev/null)"
    a_age=-1; [ -n "$a_m" ] && a_age=$(( $(date +%s) - a_m ))
    l_age=-1; [ -n "${last_mtime:-}" ] && l_age=$(( $(date +%s) - last_mtime ))
    if [ "$arch_fp_after" != "$arch_fp_before" ] \
      || { [ "$a_age" -ge 0 ] && [ "$a_age" -le "$TT_HEALTH_ARCHIVE_WRITING_SECONDS" ]; } \
      || { [ -n "$a_m" ] && [ "$l_age" -ge 0 ] && [ "$a_m" -lt "$last_mtime" ] && [ "$l_age" -le "$TT_HEALTH_ARCHIVE_SKEW_SECONDS" ] \
             && [ -n "$(ls -A "$rdir/save/pane_contents" 2>/dev/null)" ]; }; then
      lines+=("archive: 書き込み中に見えるので、この回は判定を見送り")
      arch_problems=()
      arch_deferred=1
    fi
  fi
fi
[ "${#arch_problems[@]}" -gt 0 ] && problems+=("${arch_problems[@]}")

# --- 4. 保存内容と現状の乖離 (報告のみ) -------------------------------------------------
live=0
if sessions="$(tmux list-sessions -F '#{session_name}' 2>/dev/null)"; then
  live="$(printf '%s\n' "$sessions" | grep -cv "^${TT_HOLD_PREFIX}" || true)"
fi
saved=0
if [ "$have_last" -eq 1 ]; then
  saved="$(awk -F'\t' '$1=="pane"{s[$2]=1} END{n=0; for(k in s) n++; print n}' "$rdir/$last_target" 2>/dev/null || echo 0)"
fi
lines+=("セッション数: 実 $live / last に $saved")
if [ "$saved" -gt 0 ] && [ "$live" -gt 0 ] && [ "$saved" -gt "$live" ]; then
  lines+=("  ※ last の方が多い = 未復元のセッションがある可能性 (復元の途中死を疑う)")
fi

# --- 出力 -------------------------------------------------------------------------------
# 見送っただけの回は 0 (ok) と別の値で返す。0 に畳むと watchdog が「回復した」と読み、続いている異常の ng と ok を
# 保存のたびに行き来する
if [ "${#problems[@]}" -eq 0 ]; then
  if [ "$quiet" -eq 0 ]; then
    if [ "$arch_deferred" -eq 1 ]; then
      printf 'スナップショット機構: 判定を見送り (保存の途中に見える。少し後にもう一度確かめる)\n'
    else
      printf 'スナップショット機構: OK\n'
    fi
    printf '  %s\n' "${lines[@]}"
  fi
  [ "$arch_deferred" -eq 1 ] && exit 3
  exit 0
fi

if [ "$quiet" -eq 1 ]; then
  printf 'スナップショット異常: %s\n' "$(printf '%s / ' "${problems[@]}" | sed 's| / $||')"
else
  printf 'スナップショット機構: 異常 (%s 件)\n' "${#problems[@]}"
  printf '  ✗ %s\n' "${problems[@]}"
  printf '  --- 詳細 ---\n'
  printf '  %s\n' "${lines[@]}"
fi
exit 1
