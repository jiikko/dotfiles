#!/usr/bin/env bats

# bin/codex-usage-limit (codex を直接起こした run の log から利用上限を読む) の判定。

setup() {
  CMD="$BATS_TEST_DIRNAME/../bin/codex-usage-limit"
  LOG="$BATS_TEST_TMPDIR/review.log"
  LIMIT='ERROR: You’ve hit your usage limit. Upgrade to Pro or try again at Oct 10th, 2026 7:29 AM.'
}

@test "log の最後が上限の行なら rc=0 で上限の行を出す。tokens used の 2 行が後に付いても同じ" {
  printf 'user\nprompt\n%s\n' "$LIMIT" >"$LOG"
  run "$CMD" "$LOG" 1
  [ "$status" -eq 0 ]
  [ "$output" = "$LIMIT" ]
  printf 'user\nprompt\n%s\ntokens used\n96,277\n' "$LIMIT" >"$LOG"
  run "$CMD" "$LOG" 1
  [ "$status" -eq 0 ]
  [ "$output" = "$LIMIT" ]
}

@test "プロンプトの echo やコマンドの出力にだけ上限の行がある run は上限にしない" {
  printf 'user\n%s\nexec\nrg ok\nERROR: stream disconnected before completion\n' "$LIMIT" >"$LOG"
  run "$CMD" "$LOG" 1
  [ "$status" -eq 1 ]
  [ -z "$output" ]
  printf 'user\n%s\nfinal answer\n' "$LIMIT" >"$LOG"
  run "$CMD" "$LOG" 1
  [ "$status" -eq 1 ]
}

@test "最後の ERROR の塊に上限以外の行が混ざる run は上限にしない" {
  printf 'codex\n%s\nERROR: stream disconnected before completion\n' "$LIMIT" >"$LOG"
  run "$CMD" "$LOG" 1
  [ "$status" -eq 1 ]
}

@test "時間切れ (rc=124) と成功 (rc=0) は log が上限の行で終わっていても上限にしない" {
  printf '%s\n' "$LIMIT" >"$LOG"
  run "$CMD" "$LOG" 124
  [ "$status" -eq 1 ]
  run "$CMD" "$LOG" 0
  [ "$status" -eq 1 ]
}

@test "log が無ければ rc=1、引数の誤りは rc=2。--help は使い方を出して rc=0" {
  run "$CMD" "$BATS_TEST_TMPDIR/missing.log" 1
  [ "$status" -eq 1 ]
  [[ "$output" == *"log が無い"* ]]
  printf '%s\n' "$LIMIT" >"$LOG"
  run "$CMD" "$LOG" "１"
  [ "$status" -eq 2 ]
  run "$CMD" "$LOG" "rc=1"
  [ "$status" -eq 2 ]
  run "$CMD" "$LOG"
  [ "$status" -eq 2 ]
  run "$CMD" --help
  [ "$status" -eq 0 ]
  [[ "$output" == *"出力と rc"* ]]
}
