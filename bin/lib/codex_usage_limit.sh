# shellcheck shell=bash
# codex の log から「利用上限で落ちた」を読む規則。codex-fanout (runs.tsv の cause 列) と codex-usage-limit (codex を直接起こす経路) の両方が使う。
# 実測の形 (2026-09-16 / 10-07 の実ログ 2 本): log の最後が codex 自身の "ERROR: You’ve hit your usage limit. ... try again at <時刻>." の行の連続で、
# その後に "tokens used" と数値の 2 行が付くことがある。アポストロフィは U+2019 と ASCII の両方を見たので、記号を含まない部分で照合する。
# log の途中の一致では読まない: プロンプトの echo・実行したコマンドの出力・応答の本文も同じ文言を引用しうる。

# codex_last_error_block <log> [<bytes>]: log の最後に連なる "ERROR: " の行を出す (無ければ何も出さない)。
# <bytes> を渡すと log の先頭からその長さまでだけを見る (codex の終了の後に追記された本文を判定に入れない)
codex_last_error_block() {
  local log="$1" bytes="${2:-}"
  [ -f "$log" ] || return 0
  if [ -n "$bytes" ]; then head -c "$bytes" "$log"; else cat "$log"; fi | tail -n 64 | awk '{ l[++n] = $0 }
    END {
      last = n
      if (last > 1 && l[last] ~ /^[0-9,]+$/ && l[last - 1] == "tokens used") last -= 2
      for (i = last; i > 0 && l[i] ~ /^ERROR: /; i--) ;
      for (j = i + 1; j <= last; j++) print l[j]
    }'
}

# codex_usage_limit_in_log <log> <rc> [<bytes>]: rc が時間切れ (124) でなく、log の最後の ERROR の塊が全部上限の行なら、その最後の行を出して rc=0
codex_usage_limit_in_log() {
  local log="$1" rc="$2" bytes="${3:-}" block
  [ "$rc" != 124 ] || return 1
  block="$(codex_last_error_block "$log" "$bytes")"
  [ -n "$block" ] || return 1
  ! printf '%s\n' "$block" | grep -v -q 'hit your usage limit' || return 1
  printf '%s\n' "$block" | tail -n 1
}
