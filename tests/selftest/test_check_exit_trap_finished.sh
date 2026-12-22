#!/usr/bin/env bash
# scripts/check_exit_trap_finished.sh (bash 3.2 で途中で落ちると rc=0 で終わる形を落とす検査) の契約を fixture で固定する。
#
# 守るもの: 3.2 で動く shebang で set -e と EXIT trap があり目印の無いものを落とす / 目印・片方だけ・env bash・heredoc の中・allow は通す /
# 対象が少なすぎる・状態を見失ったら緑にしない / Makefile から配線されている / 落とす形が本物の 3.2 で rc=0 になり、直し方の形なら rc≠0 になる。
# shellcheck disable=SC2016
set -uo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CHECK="$ROOT_DIR/scripts/check_exit_trap_finished.sh"
fails=0
ok()  { printf '  ✓ %s\n' "$1"; }
bad() { printf '  ✗ %s\n' "$1"; fails=$((fails + 1)); }

if grep -qE '^	@scripts/check_exit_trap_finished\.sh$' "$ROOT_DIR/Makefile" \
  && grep -qE 'run_make_targets_parallel\.sh .*test-exit-trap-finished' "$ROOT_DIR/Makefile"; then
  ok "test-lint に配線されている"
else
  bad "Makefile の test-lint が check_exit_trap_finished.sh を回していない"
fi

WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-check-exit-trap.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT
# 対象外の fixture 1 本だけでは「対象 0 件」で落ちるので、shebang の合う無害なファイルを必ず添える (EXTRA を空にすると添えない)
printf '#!/bin/sh\n:\n' > "$WORK/companion"
run_check() { RC=0; OUT="$(CHECK_EXIT_TRAP_FILES="$1${EXTRA-$'\n'$WORK/companion}" "$CHECK" 2>&1)" || RC=$?; }
put() { printf '%b\n' "$2" > "$WORK/$1"; run_check "$WORK/$1"; }
red()   { put "$@"; if [ "$RC" -eq 1 ] && [[ "$OUT" == *"$WORK/$1:"* ]]; then ok "$1 は落とす"; else bad "$1 を落とさない (rc=$RC): $OUT"; fi; }
green() { put "$@"; if [ "$RC" -eq 0 ] && [[ "$OUT" == *"漏れなし"* ]]; then ok "$1 は通す"; else bad "$1 を通さない (rc=$RC): $OUT"; fi; }

T="trap 'rm -f /nonexistent-x' EXIT"
FN='finished=0\non_exit() { rc=$?; if [ "$rc" -eq 0 ] && [ "$finished" -ne 1 ]; then rc=1; fi; exit "$rc"; }\ntrap on_exit EXIT'
red   sh_eu        "#!/bin/sh\nset -eu\n$T\necho \"\$nope\""
red   bash_euo     "#!/bin/bash\nset -euo pipefail\n$T\necho \"\$nope\""
red   sh_param     "#!/bin/sh\nset -e\n$T\n: \"\${nope:?m}\""
red   env_sh       "#!/usr/bin/env sh\nset -eu\n$T"
red   shebang_opt  "#!/bin/bash -eu\n$T"
red   split_set    "#!/bin/sh\nset -u\nset -e\n$T"
red   errexit      "#!/bin/bash\nset -u -o errexit\n$T"
red   func_trap    "#!/bin/sh\nset -eu\nc() { :; }\ntrap c EXIT INT"
red   multi_line   "#!/bin/sh\nset -eu\ntrap '\n  :\n' EXIT"
red   only_assign  "#!/bin/sh\nset -eu\n$T\nfinished=1"
red   only_comment "#!/bin/sh\nset -eu\n$T\n# finished=1 \$finished"
red   allow_empty  "#!/bin/sh\nset -eu\n$T # exit-trap: allow "
red   signals      "#!/bin/sh\nset -eu\ntrap \"rm x\" INT EXIT TERM"
red   zero         "#!/bin/sh\nset -eu\ntrap -- 'rm x' 0"
red   lower_quoted "#! /bin/sh\nset -eu\ntrap : 'exit'"
red   same_line    "#!/bin/bash\nset -u; set -e\n$T"
red   tail_comment "#!/bin/sh\nset -eu\n$T\necho a # finished=1 \$finished"
red   heredoc_tab  "#!/bin/sh\nset -eu\ncat <<-E\n\tfinished=1 \$finished\n\tE\n$T"
red   numbers      "#!/bin/sh\nset -eu\ntrap 'rm x' 0 1 2 15"
red   numbers_last "#!/bin/sh\nset -eu\ntrap 'rm x' 1 2 15 0"
red   exit_numbers "#!/bin/sh\nset -eu\ntrap 'rm x' EXIT 1 2"
red   redirect     "#!/bin/sh\nset -eu\ntrap 'rm x' EXIT 2>/dev/null"
red   tail_nospace "#!/bin/sh\nset -eu\n$T\necho a #finished=1 \$finished"
green next_exit    "#!/bin/sh\nset -eu\ntrap 'rm x' INT TERM\nexit 0"
green next_lines   "#!/bin/sh\nset -eu\ntrap c INT\nmain\n\nexit"
green bare_hash    "#!/bin/sh\nset -eu\n$FN\necho a #\nfinished=1"
red   lib_same_line "#!/bin/bash\nset -eu\n. ./lib && wts_init a b"
red   lib_if       "#!/bin/bash\nset -eu\nif ! wts_init a b; then exit 1; fi"
red   lib_trap     "#!/bin/bash\nset -eu\nwts_init a b\necho"
red   lib_no_end   "#!/bin/bash\nset -eu\nWTS_FINISHED=0\nwts_init a b\necho"
green lib_ok       "#!/bin/bash\nset -eu\nWTS_FINISHED=0\nwts_init a b\necho\nWTS_FINISHED=1"
red   tt_no_end    "#!/bin/sh\nset -eu\ntt_cleanup_on_exit \"\$x\"\necho"
red   tt_end_comment "#!/bin/sh\nset -eu\ntt_cleanup_on_exit \"\$x\"\necho a # tt_reached_end"
green tt_ok        "#!/bin/sh\nset -eu\ntt_cleanup_on_exit \"\$x\"\necho\ntt_reached_end"
green exit_in_body "#!/bin/sh\nset -eu\ntrap 'rm x; exit' INT\ntrap 'exit 0' TERM"
green set_args     "#!/bin/sh\nset -- a -e\n$T"
green finished_sh  "#!/bin/sh\nset -eu\n$FN\necho \"\$nope\"\nfinished=1"
green finished_ar  "#!/bin/bash\nset -eu\nfinished=0\nc() { local rc=\$?; ((finished || rc)) || rc=1; exit \"\$rc\"; }\ntrap c EXIT\nfinished=1"
green env_bash     "#!/usr/bin/env bash\nset -eu\n$T"
green no_errexit   "#!/bin/bash\nset -uo pipefail\n$T"
green subshell_e   "#!/bin/bash\nset -u\n$T\n(\n  set -e\n  :\n)"
green no_trap      "#!/bin/sh\nset -eu\necho hi"
green untrap_only  "#!/bin/sh\nset -eu\n( trap - EXIT; : )"
green heredoc      "#!/bin/bash\nset -u\n$T\ncat > x <<'S'\nset -eu\nS"
green allow        "#!/bin/sh\nset -eu\n$T # exit-trap: allow 理由"

put lost "#!/bin/sh\nset -eu\n$T\ncat <<'NEVER'\nx"
if [ "$RC" -eq 1 ] && [[ "$OUT" == *"終わりが見つからない"* ]]; then ok "heredoc が閉じなければ緑にしない"; else bad "閉じない heredoc: rc=$RC $OUT"; fi
printf 'echo hi\n' > "$WORK/nobang"; EXTRA="" run_check "$WORK/nobang"
if [ "$RC" -eq 1 ] && [[ "$OUT" == *"件しかない"* ]]; then ok "対象が 0 件なら緑にしない"; else bad "0 件: rc=$RC $OUT"; fi

put unreadable "#!/bin/sh\n:"; chmod 000 "$WORK/unreadable"; run_check "$WORK/unreadable"
if [ "$RC" -eq 1 ] && [[ "$OUT" == *"走査に失敗"* ]]; then ok "読めないファイルがあれば緑にしない"; else bad "読めないファイル: rc=$RC $OUT"; fi

# 発見の経路 (差し替え口を使わない本番の走査) を、使い捨ての repo に置いた写しで通す
R="$WORK/repo"; mkdir -p "$R/scripts" "$R/deep/er"; cp "$CHECK" "$R/scripts/"
unset CHECK_EXIT_TRAP_FILES
run_repo() { RC=0; OUT="$("$R/scripts/check_exit_trap_finished.sh" 2>&1)" || RC=$?; }
expect() { if [ "$RC" -eq 1 ] && [[ "$OUT" == *"$2"* ]]; then ok "$1"; else bad "$1: rc=$RC $OUT"; fi; }
# shellcheck source=bin/lib/git_location_env.sh
. "$ROOT_DIR/bin/lib/git_location_env.sh"
git_location_env_unset || { echo "✗ git の場所の環境変数を外せない"; exit 1; }
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
export GIT_CEILING_DIRECTORIES="$WORK"
run_repo; expect "git の外なら緑にしない" "git ls-files が失敗"
git init -q "$R"
for ((i = 1; i <= 19; i++)); do printf '#!/bin/sh\n:\n' > "$R/deep/f$i"; done
run_repo; expect "ファイルが下限より少なければ緑にしない" "19 件しかない"
printf '#!/bin/sh\n:\n' > "$R/deep/f20"
run_repo; expect "対象が 0 件なら緑にしない" "持つものが 0 件"
printf '#!/bin/sh\nset -eu\n%s\n' "$T" > "$R/deep/er/untracked"
run_repo; expect "深い dir の未追跡のファイルも落とす" "deep/er/untracked:3"

# 本物の 3.2 との突き合わせ: 落とす形は途中で落ちても rc=0、直し方の形は rc≠0
for f in sh_eu bash_euo sh_param; do
  rc=0; /bin/bash "$WORK/$f" >/dev/null 2>&1 || rc=$?
  if [ "$rc" -eq 0 ]; then ok "/bin/bash で $f は落ちても rc=0 (検査が要る)"; else bad "/bin/bash で $f が rc=${rc}。前提が変わったので、この検査が要るかを見直す"; fi
done
rc=0; /bin/sh "$WORK/finished_sh" >/dev/null 2>&1 || rc=$?
if [ "$rc" -eq 1 ]; then ok "目印を見る形は、落ちたら rc=1"; else bad "目印を見る形: rc=$rc"; fi

if [ "$fails" -gt 0 ]; then printf '✗ %d 件失敗\n' "$fails"; exit 1; fi
printf '✓ check_exit_trap_finished.sh の契約\n'
