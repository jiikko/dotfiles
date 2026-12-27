#!/usr/bin/env zsh
unset CDPATH
# shellcheck shell=bash
# av1ify バックグラウンド先読み (prefetch) テスト
#
# 検証対象:
#   - __av1ify_prefetch: ファイル指定で bg を spawn し PID を track する。
#     不存在 / 空 / dry-run では spawn しない。
#   - __av1ify_kill_prefetches: PID 配列をクリアする (重複 kill しても安全)。
#   - __av1ify_run_batch: 複数ファイル時、次ファイルを prefetch する。
#     最後のファイル / 単一ファイル invocation では呼ばない。

source "${0:A:h}/test_helper.sh"

# 🚨 アサーションの失敗は exit code に出す。ランナー (Makefile の run_tests) は
# rc しか見ないので、`✗` を printf するだけの分岐は **失敗しても [ok] に集計される**。
# 失敗は bad() で報告してカウントし、末尾でまとめて非 0 を返す (最初の 1 件で止めず、
# 落ちた assert を全部出すため)。書式と引数は printf と同じ。
typeset -gi FAIL_COUNT=0
bad() { printf "$@"; FAIL_COUNT=$(( FAIL_COUNT + 1 )); }

printf '\n=== av1ify Prefetch Tests ===\n\n'

# ----------------------------------------------------------------------
# Test 1: __av1ify_prefetch がファイル指定で bg を spawn し PID を track する
# ----------------------------------------------------------------------
printf '## Test 1: __av1ify_prefetch spawns bg job and tracks PID\n'
TEST_DIR="$TEST_TMP/prefetch_test1"
mkdir -p "$TEST_DIR"
echo "video content" > "$TEST_DIR/a.avi"
__AV1IFY_PREFETCH_PIDS=()
__AV1IFY_DRY_RUN=0
__av1ify_prefetch "$TEST_DIR/a.avi"
count=${#__AV1IFY_PREFETCH_PIDS[@]}
if (( count == 1 )); then
  printf '✓ One PID tracked after prefetch (count=%d)\n' "$count"
else
  bad '✗ Expected 1 PID tracked, got %d\n' "$count"
fi
# spawn された bg head -c 1 は即終了するが、テスト終了まで wait する必要は無い
__av1ify_kill_prefetches

# ----------------------------------------------------------------------
# Test 2: 不存在ファイルでは spawn しない
# ----------------------------------------------------------------------
printf '\n## Test 2: missing file -> no spawn\n'
__AV1IFY_PREFETCH_PIDS=()
__av1ify_prefetch "$TEST_TMP/does_not_exist.avi"
count=${#__AV1IFY_PREFETCH_PIDS[@]}
if (( count == 0 )); then
  printf '✓ No PID tracked for missing file\n'
else
  bad '✗ Expected 0 PIDs, got %d\n' "$count"
fi

# ----------------------------------------------------------------------
# Test 3: 空文字でも spawn しない
# ----------------------------------------------------------------------
printf '\n## Test 3: empty path -> no spawn\n'
__AV1IFY_PREFETCH_PIDS=()
__av1ify_prefetch ""
count=${#__AV1IFY_PREFETCH_PIDS[@]}
if (( count == 0 )); then
  printf '✓ No PID tracked for empty path\n'
else
  bad '✗ Expected 0 PIDs, got %d\n' "$count"
fi

# ----------------------------------------------------------------------
# Test 4: dry-run では spawn しない
# ----------------------------------------------------------------------
printf '\n## Test 4: dry-run -> no spawn\n'
TEST_DIR="$TEST_TMP/prefetch_test4"
mkdir -p "$TEST_DIR"
echo "video content" > "$TEST_DIR/b.avi"
__AV1IFY_PREFETCH_PIDS=()
__AV1IFY_DRY_RUN=1
__av1ify_prefetch "$TEST_DIR/b.avi"
count=${#__AV1IFY_PREFETCH_PIDS[@]}
if (( count == 0 )); then
  printf '✓ No PID tracked under dry-run\n'
else
  bad '✗ Expected 0 PIDs under dry-run, got %d\n' "$count"
fi
__AV1IFY_DRY_RUN=0

# ----------------------------------------------------------------------
# Test 5: __av1ify_kill_prefetches で PID 配列が空になる
# ----------------------------------------------------------------------
printf '\n## Test 5: __av1ify_kill_prefetches clears PID list\n'
TEST_DIR="$TEST_TMP/prefetch_test5"
mkdir -p "$TEST_DIR"
echo "v" > "$TEST_DIR/a.avi"
echo "v" > "$TEST_DIR/b.avi"
# 1 本目が終わっていると、2 本目を起こすときに一覧から外れる。本物の head -c 1 はすぐ終わるので、kill されるまで走るものに替える
head() { exec sleep 120 }  # sleep-ok: dummy: kill される前提の常駐プロセス
__AV1IFY_PREFETCH_PIDS=()
__av1ify_prefetch "$TEST_DIR/a.avi"
__av1ify_prefetch "$TEST_DIR/b.avi"
unfunction head
before=${#__AV1IFY_PREFETCH_PIDS[@]}
__av1ify_kill_prefetches
after=${#__AV1IFY_PREFETCH_PIDS[@]}
if (( before == 2 && after == 0 )); then
  printf '✓ kill_prefetches clears array (before=%d, after=%d)\n' "$before" "$after"
else
  bad '✗ Expected before=2, after=0; got before=%d, after=%d\n' "$before" "$after"
fi

# ----------------------------------------------------------------------
# Test 6: 既に exit した PID への kill でも __av1ify_kill_prefetches は失敗しない
# (err_exit 環境下でも安全に呼べることの担保)
# ----------------------------------------------------------------------
printf '\n## Test 6: kill_prefetches safe for already-exited PIDs\n'
# 即終了する短命 bg を spawn し、確実に exit させてから kill
( true ) &
dead_pid=$!
wait "$dead_pid" 2>/dev/null || true
__AV1IFY_PREFETCH_PIDS=("$dead_pid")
# err_exit 状態で kill -> 失敗しても script が死なないことを確認
if __av1ify_kill_prefetches; then
  printf '✓ kill_prefetches returns OK even when PID has exited\n'
else
  bad '✗ kill_prefetches failed on dead PID (would crash err_exit harness)\n'
fi

# ----------------------------------------------------------------------
# Test 7: 統合: __av1ify_run_batch が次ファイルを順に prefetch する
# 本物の __av1ify_prefetch を spy 版に差し替えて呼び出し順を検証する。
# ----------------------------------------------------------------------
printf '\n## Test 7: __av1ify_run_batch invokes prefetch for next file in order\n'
TEST_DIR="$TEST_TMP/prefetch_test7"
mkdir -p "$TEST_DIR"
echo "video content data" > "$TEST_DIR/one.avi"
echo "video content data" > "$TEST_DIR/two.mkv"
echo "video content data" > "$TEST_DIR/three.wmv"

SPY_LOG="$TEST_DIR/prefetch_calls.log"
: > "$SPY_LOG"

# spy 版で差し替え (本物は bg spawn するがテストでは呼び出し履歴だけ取りたい)
__av1ify_prefetch() {
  printf '%s\n' "$1" >> "$SPY_LOG"
}

cd "$TEST_DIR" || exit 1
unsetopt err_exit
av1ify "$TEST_DIR/one.avi" "$TEST_DIR/two.mkv" "$TEST_DIR/three.wmv" > /dev/null 2>&1 || true
setopt err_exit

# 期待: 3 ファイル中、最後を除く各反復で次を prefetch → 2 回呼ばれる
#   iter 1 (one)   -> prefetch two
#   iter 2 (two)   -> prefetch three
#   iter 3 (three) -> next が空なので spawn しない
calls=$(wc -l < "$SPY_LOG" | tr -d ' ')
if (( calls == 2 )); then
  printf '✓ prefetch called twice for 3-file batch\n'
else
  bad '✗ Expected 2 prefetch calls, got %d\n' "$calls"
fi

line1=$(sed -n 1p "$SPY_LOG")
line2=$(sed -n 2p "$SPY_LOG")
if [[ "$line1" == "$TEST_DIR/two.mkv" ]]; then
  printf '✓ 1st prefetch target = two.mkv\n'
else
  bad '✗ Expected 1st prefetch=%s, got=%s\n' "$TEST_DIR/two.mkv" "$line1"
fi
if [[ "$line2" == "$TEST_DIR/three.wmv" ]]; then
  printf '✓ 2nd prefetch target = three.wmv\n'
else
  bad '✗ Expected 2nd prefetch=%s, got=%s\n' "$TEST_DIR/three.wmv" "$line2"
fi

# ----------------------------------------------------------------------
# Test 8: 単一ファイル invocation では prefetch されない (run_batch を通らない)
# ----------------------------------------------------------------------
printf '\n## Test 8: single-file invocation does NOT prefetch\n'
TEST_DIR="$TEST_TMP/prefetch_test8"
mkdir -p "$TEST_DIR"
echo "video content data" > "$TEST_DIR/solo.avi"

SPY_LOG="$TEST_DIR/prefetch_calls.log"
: > "$SPY_LOG"
# spy は Test 7 で定義済み

cd "$TEST_DIR" || exit 1
unsetopt err_exit
av1ify "$TEST_DIR/solo.avi" > /dev/null 2>&1 || true
setopt err_exit

calls=$(wc -l < "$SPY_LOG" | tr -d ' ')
if (( calls == 0 )); then
  printf '✓ no prefetch for single-file invocation\n'
else
  bad '✗ Expected 0 prefetch calls, got %d\n' "$calls"
fi

# ----------------------------------------------------------------------
# Test 9: -f モード (リストファイル) でも prefetch が走る
# ----------------------------------------------------------------------
printf '\n## Test 9: -f mode also prefetches next file\n'
TEST_DIR="$TEST_TMP/prefetch_test9"
mkdir -p "$TEST_DIR"
echo "video content data" > "$TEST_DIR/p.avi"
echo "video content data" > "$TEST_DIR/q.mkv"
cat > "$TEST_DIR/list.txt" <<LISTEOF
$TEST_DIR/p.avi
$TEST_DIR/q.mkv
LISTEOF

SPY_LOG="$TEST_DIR/prefetch_calls.log"
: > "$SPY_LOG"

cd "$TEST_DIR" || exit 1
unsetopt err_exit
av1ify -f "$TEST_DIR/list.txt" > /dev/null 2>&1 || true
setopt err_exit

calls=$(wc -l < "$SPY_LOG" | tr -d ' ')
if (( calls == 1 )); then
  printf '✓ -f mode prefetched once (next-of-first file)\n'
else
  bad '✗ Expected 1 prefetch call for -f, got %d\n' "$calls"
fi

line1=$(sed -n 1p "$SPY_LOG")
if [[ "$line1" == "$TEST_DIR/q.mkv" ]]; then
  printf '✓ -f mode prefetch target = q.mkv\n'
else
  bad '✗ Expected -f prefetch=%s, got=%s\n' "$TEST_DIR/q.mkv" "$line1"
fi

# ----------------------------------------------------------------------
# Test 10: __av1ify_skip_by_name の単体動作
# ファイル名/ローカル glob のみで SKIP 判定でき、ファイル本体は読まない。
# ----------------------------------------------------------------------
printf '\n## Test 10: __av1ify_skip_by_name predicate\n'
TEST_DIR="$TEST_TMP/prefetch_test10"
mkdir -p "$TEST_DIR"
# 入力自体が -enc.mp4 → SKIP
if __av1ify_skip_by_name "$TEST_DIR/foo-enc.mp4"; then
  printf '✓ -enc.mp4 suffix → skip\n'
else
  bad '✗ -enc.mp4 suffix should be skipped\n'
fi
# encoded. パターン → SKIP
if __av1ify_skip_by_name "$TEST_DIR/bar-encoded.mp4"; then
  printf '✓ encoded. suffix → skip\n'
else
  bad '✗ encoded. suffix should be skipped\n'
fi
# 既定出力が存在 → SKIP
echo "v" > "$TEST_DIR/baz.avi"
echo "out" > "$TEST_DIR/baz-enc.mp4"
if __av1ify_skip_by_name "$TEST_DIR/baz.avi"; then
  printf '✓ existing default output → skip\n'
else
  bad '✗ default output should trigger skip\n'
fi
# バリアント出力が存在 → SKIP
echo "v" > "$TEST_DIR/qux.avi"
echo "out" > "$TEST_DIR/qux-720p-enc.mp4"
if __av1ify_skip_by_name "$TEST_DIR/qux.avi"; then
  printf '✓ existing variant output → skip\n'
else
  bad '✗ variant output should trigger skip\n'
fi
# 既存出力なし → 処理候補 (skip しない)
echo "v" > "$TEST_DIR/fresh.avi"
if ! __av1ify_skip_by_name "$TEST_DIR/fresh.avi"; then
  printf '✓ no existing output → not skipped (prefetch candidate)\n'
else
  bad '✗ fresh file should NOT be skipped\n'
fi
# 命名規則に合わないバリアントは SKIP しない (誤一致防止)
echo "v" > "$TEST_DIR/weird.avi"
echo "out" > "$TEST_DIR/weird-junk-enc.mp4"
if ! __av1ify_skip_by_name "$TEST_DIR/weird.avi"; then
  printf '✓ non-conforming variant tag → not skipped\n'
else
  bad '✗ non-conforming variant should NOT trigger skip\n'
fi
# 空文字 → SKIP (prefetch 不要)
if __av1ify_skip_by_name ""; then
  printf '✓ empty input → skip\n'
else
  bad '✗ empty input should be treated as skip\n'
fi

# ----------------------------------------------------------------------
# Test 11: __av1ify_run_batch は SKIP 対象に対しては prefetch しない
# ディレクトリ指定で大量の既変換ファイルが含まれていても全 materialize しない、
# というのが本来の意図 (バグ修正の本丸)。
# ----------------------------------------------------------------------
printf '\n## Test 11: run_batch skips prefetch for already-converted next file\n'
TEST_DIR="$TEST_TMP/prefetch_test11"
mkdir -p "$TEST_DIR"
# a.avi は未変換, b.avi は b-enc.mp4 が既にある, c.avi は未変換
echo "v" > "$TEST_DIR/a.avi"
echo "v" > "$TEST_DIR/b.avi"
echo "out" > "$TEST_DIR/b-enc.mp4"
echo "v" > "$TEST_DIR/c.avi"

SPY_LOG="$TEST_DIR/prefetch_calls.log"
: > "$SPY_LOG"
# Test 7 で spy 化済み: __av1ify_prefetch は SPY_LOG にパスを記録するだけ

cd "$TEST_DIR" || exit 1
unsetopt err_exit
av1ify "$TEST_DIR/a.avi" "$TEST_DIR/b.avi" "$TEST_DIR/c.avi" > /dev/null 2>&1 || true
setopt err_exit

# 期待:
#   iter 1 (a.avi): next=b.avi → b-enc.mp4 が既存なので skip_by_name → prefetch しない
#   iter 2 (b.avi): next=c.avi → c-enc.mp4 は無い → prefetch する
#   iter 3 (c.avi): next 無し → prefetch しない
calls=$(wc -l < "$SPY_LOG" | tr -d ' ')
if (( calls == 1 )); then
  printf '✓ prefetch called only for non-skippable next (count=1)\n'
else
  bad '✗ Expected 1 prefetch call, got %d\n' "$calls"
fi
line1=$(sed -n 1p "$SPY_LOG")
if [[ "$line1" == "$TEST_DIR/c.avi" ]]; then
  printf '✓ prefetch target = c.avi (b.avi was correctly skipped)\n'
else
  bad '✗ Expected prefetch=%s, got=%s\n' "$TEST_DIR/c.avi" "$line1"
fi

# ----------------------------------------------------------------------
# Test 12: 次ファイルが -enc.mp4 自体の場合も prefetch しない
# ディレクトリ列挙で foo.avi と foo-enc.mp4 が同時に拾われるケースを想定。
# ----------------------------------------------------------------------
printf '\n## Test 12: prefetch skipped when next is *-enc.mp4 itself\n'
TEST_DIR="$TEST_TMP/prefetch_test12"
mkdir -p "$TEST_DIR"
echo "v" > "$TEST_DIR/x.avi"
echo "out" > "$TEST_DIR/x-enc.mp4"

SPY_LOG="$TEST_DIR/prefetch_calls.log"
: > "$SPY_LOG"

cd "$TEST_DIR" || exit 1
unsetopt err_exit
# 並び順: x.avi → x-enc.mp4 を batch に渡す
av1ify "$TEST_DIR/x.avi" "$TEST_DIR/x-enc.mp4" > /dev/null 2>&1 || true
setopt err_exit

# 期待:
#   iter 1 (x.avi): next=x-enc.mp4 → suffix match で skip_by_name → prefetch しない
#   iter 2 (x-enc.mp4): next 無し
calls=$(wc -l < "$SPY_LOG" | tr -d ' ')
if (( calls == 0 )); then
  printf '✓ no prefetch when next is -enc.mp4\n'
else
  bad '✗ Expected 0 prefetch calls, got %d\n' "$calls"
fi

# ----------------------------------------------------------------------
# Test 13: __av1ify_input_is_encoded_form (suffix check sub-predicate)
# ----------------------------------------------------------------------
printf '\n## Test 13: __av1ify_input_is_encoded_form\n'
# 正例
for s in foo-enc.mp4 path/to/bar-enc.mp4 baz-encoded.mp4 qux-encoded.mkv; do
  if __av1ify_input_is_encoded_form "$s"; then
    printf '✓ matches encoded form: %s\n' "$s"
  else
    bad '✗ should match encoded form: %s\n' "$s"
  fi
done
# 反例
for s in foo.avi bar.mp4 baz-encoder.txt enc.mp4-suffixed.avi; do
  if ! __av1ify_input_is_encoded_form "$s"; then
    printf '✓ not encoded form: %s\n' "$s"
  else
    bad '✗ should NOT match encoded form: %s\n' "$s"
  fi
done

# ----------------------------------------------------------------------
# Test 14: __av1ify_default_output_exists (default output existence sub-predicate)
# ----------------------------------------------------------------------
printf '\n## Test 14: __av1ify_default_output_exists\n'
TEST_DIR="$TEST_TMP/test_default_out"
mkdir -p "$TEST_DIR"
echo "in" > "$TEST_DIR/a.avi"
echo "out" > "$TEST_DIR/a-enc.mp4"
if __av1ify_default_output_exists "$TEST_DIR/a.avi"; then
  if [[ "$REPLY" == "$TEST_DIR/a-enc.mp4" ]]; then
    printf '✓ existing default → return 0, REPLY=%s\n' "$REPLY"
  else
    bad '✗ REPLY should be %s, got %s\n' "$TEST_DIR/a-enc.mp4" "$REPLY"
  fi
else
  bad '✗ should detect existing default output\n'
fi
echo "in" > "$TEST_DIR/b.avi"
if ! __av1ify_default_output_exists "$TEST_DIR/b.avi"; then
  if [[ -z "$REPLY" ]]; then
    printf '✓ no default output → return 1, REPLY=""\n'
  else
    bad '✗ REPLY should be empty when not found, got %s\n' "$REPLY"
  fi
else
  bad '✗ should NOT detect output for b.avi\n'
fi

# ----------------------------------------------------------------------
# Test 15: __av1ify_is_valid_variant_tag (タグ命名規則の Single Source of Truth)
# ----------------------------------------------------------------------
printf '\n## Test 15: __av1ify_is_valid_variant_tag positive cases\n'
# resolution: NNNp / 4k
for tag in 480p 720p 1080p 1440p 540p 16p 8640p 4k; do
  if __av1ify_is_valid_variant_tag "$tag"; then
    printf '✓ valid: %s\n' "$tag"
  else
    bad '✗ should be valid: %s\n' "$tag"
  fi
done
# fps: NN[.N]fps
for tag in 24fps 30fps 60fps 23.976fps 29.97fps; do
  if __av1ify_is_valid_variant_tag "$tag"; then
    printf '✓ valid: %s\n' "$tag"
  else
    bad '✗ should be valid: %s\n' "$tag"
  fi
done
# dnN: 生成はしないが、変換済みファイルの名前として認識し続ける
for tag in dn1 dn2 dn3; do
  if __av1ify_is_valid_variant_tag "$tag"; then
    printf '✓ valid: %s\n' "$tag"
  else
    bad '✗ should be valid: %s\n' "$tag"
  fi
done
# aac bitrate: aacNNk
for tag in aac32k aac96k aac128k aac256k; do
  if __av1ify_is_valid_variant_tag "$tag"; then
    printf '✓ valid: %s\n' "$tag"
  else
    bad '✗ should be valid: %s\n' "$tag"
  fi
done
# audio param error literal
if __av1ify_is_valid_variant_tag "auderr"; then
  printf '✓ valid: auderr\n'
else
  bad '✗ should be valid: auderr\n'
fi

printf '\n## Test 15: __av1ify_is_valid_variant_tag negative cases\n'
# 無効タグ (誤検出防止)
for tag in junk foo "" 720 4 abc-def 30 fps aac aac96 dn p 4k.mp4 96kaac; do
  if ! __av1ify_is_valid_variant_tag "$tag"; then
    printf '✓ rejected: "%s"\n' "$tag"
  else
    bad '✗ should be rejected: "%s"\n' "$tag"
  fi
done

# ----------------------------------------------------------------------
# Test 16: Builder → Validator round-trip
# __av1ify_build_final_out が生成するタグは全て __av1ify_is_valid_variant_tag に通る、
# という不変条件を検証する。Builder 側に新タグが追加された場合、Validator も同期
# 更新しないとこのテストが落ちる (= 「変換済みなのに再変換」事故を未然に検出)。
# ----------------------------------------------------------------------
printf '\n## Test 16: build_final_out → is_valid_variant_tag round-trip\n'

verify_roundtrip() {
  local stem="$1" out_name="$2"
  local tags_part="${out_name#${stem}}"
  tags_part="${tags_part%-enc.mp4}"
  # 先頭の "-" を除去
  tags_part="${tags_part#-}"
  if [[ -z "$tags_part" ]]; then
    printf '  (no tags, base form: %s)\n' "$out_name"
    return 0
  fi
  local tag fail=0
  # zsh の "-" 分割
  for tag in ${(s:-:)tags_part}; do
    if __av1ify_is_valid_variant_tag "$tag"; then
      printf '  ✓ %s\n' "$tag"
    else
      bad '  ✗ builder produced tag rejected by validator: %s (in %s)\n' "$tag" "$out_name"
      fail=1
    fi
  done
  return $fail
}

# ケース 1: 何も指定なし → 基本形 (タグ無し)
__av1ify_build_final_out "stem" "" "" "0" "" "0"
printf '%s\n' "$REPLY"
verify_roundtrip "stem" "$REPLY"

# ケース 2: 解像度のみ
__av1ify_build_final_out "stem" "720p" "" "0" "" "0"
printf '%s\n' "$REPLY"
verify_roundtrip "stem" "$REPLY"

# ケース 3: 4k
__av1ify_build_final_out "stem" "4k" "" "0" "" "0"
printf '%s\n' "$REPLY"
verify_roundtrip "stem" "$REPLY"

# ケース 4: fps のみ
__av1ify_build_final_out "stem" "" "30fps" "0" "" "0"
printf '%s\n' "$REPLY"
verify_roundtrip "stem" "$REPLY"

# ケース 5: 非整数 fps (23.976)
__av1ify_build_final_out "stem" "" "23.976fps" "0" "" "0"
printf '%s\n' "$REPLY"
verify_roundtrip "stem" "$REPLY"

# ケース 6: AAC ビットレート (did_aac=1)
__av1ify_build_final_out "stem" "" "" "1" "96k" "0"
printf '%s\n' "$REPLY"
verify_roundtrip "stem" "$REPLY"

# ケース 7: auderr フラグ
__av1ify_build_final_out "stem" "" "" "0" "" "1"
printf '%s\n' "$REPLY"
verify_roundtrip "stem" "$REPLY"

# ケース 8: フルセット (resolution + fps + aac + auderr)
__av1ify_build_final_out "stem" "1080p" "60fps" "1" "128k" "1"
printf '%s\n' "$REPLY"
verify_roundtrip "stem" "$REPLY"

# ケース 9: compact プリセット相当 (720p + 30fps + aac96k)
__av1ify_build_final_out "stem" "720p" "30fps" "1" "96k" "0"
printf '%s\n' "$REPLY"
verify_roundtrip "stem" "$REPLY"

# ----------------------------------------------------------------------
# Test 17: __av1ify_one の 3 種類の SKIP メッセージが正しく出力される
# (sub-predicate に抽出したリファクタの動作確認)
# ----------------------------------------------------------------------
printf '\n## Test 17: __av1ify_one preserves 3 distinct SKIP messages\n'
TEST_DIR="$TEST_TMP/skip_messages"
mkdir -p "$TEST_DIR"

# 17a: 入力自体が -enc.mp4
echo "x" > "$TEST_DIR/a-enc.mp4"
cd "$TEST_DIR" || exit 1
unsetopt err_exit
out_self=$(__AV1IFY_INTERNAL_CALL=1 av1ify "$TEST_DIR/a-enc.mp4" 2>&1 || true)
setopt err_exit
if [[ "$out_self" == *"既に出力ファイル形式です"* ]]; then
  printf '✓ "既に出力ファイル形式" message for -enc.mp4 input\n'
else
  bad '✗ Expected "既に出力ファイル形式" message, got: %s\n' "$out_self"
fi

# 17b: 既定出力が存在
echo "in" > "$TEST_DIR/b.avi"
echo "out" > "$TEST_DIR/b-enc.mp4"
unsetopt err_exit
out_default=$(__AV1IFY_INTERNAL_CALL=1 av1ify "$TEST_DIR/b.avi" 2>&1 || true)
setopt err_exit
if [[ "$out_default" == *"SKIP 既存:"* ]] && [[ "$out_default" != *"別バリアント"* ]]; then
  printf '✓ "SKIP 既存:" message for existing default output\n'
else
  bad '✗ Expected "SKIP 既存:" message (not 別バリアント), got: %s\n' "$out_default"
fi

# 17c: バリアント出力が存在
echo "in" > "$TEST_DIR/c.avi"
echo "out" > "$TEST_DIR/c-720p-enc.mp4"
unsetopt err_exit
out_variant=$(__AV1IFY_INTERNAL_CALL=1 av1ify "$TEST_DIR/c.avi" 2>&1 || true)
setopt err_exit
if [[ "$out_variant" == *"別バリアント"* ]]; then
  printf '✓ "別バリアント" message for existing variant output\n'
else
  bad '✗ Expected "別バリアント" message, got: %s\n' "$out_variant"
fi

# ----------------------------------------------------------------------
# Test 17d: 検証 NG で check_ng 注記が付いた出力も「変換済み」として SKIP する
# 入力名は __av1ify_mark_issue が実際に作る名前を使う (注記の語彙を手で写さない)。
# 注記は理由をハイフンで連ねる (trim-drops-audio) ので、バリアントタグ単位の
# 検証では通らない。再実行のたびに再エンコードが走り、衝突回避で
# check_ng-...-audio2-enc.mp4 のような出力が増えていた。
# ----------------------------------------------------------------------
printf '\n## Test 17d: check_ng annotated output counts as existing output\n'
TEST_DIR="$TEST_TMP/skip_check_ng"
mkdir -p "$TEST_DIR"

echo "in" > "$TEST_DIR/d.avi"
echo "out" > "$TEST_DIR/d-enc.mp4"
__av1ify_mark_issue "$TEST_DIR/d-enc.mp4" "check_ng-trim-drops-audio"
ng_first="$REPLY"
echo "out" > "$TEST_DIR/d-enc.mp4"
__av1ify_mark_issue "$TEST_DIR/d-enc.mp4" "check_ng-trim-drops-audio"
ng_second="$REPLY"
rm -f "$ng_second"   # 2 世代目の衝突名 (…audio2) を消し、1 世代目だけ残した状態も見る
for state in first-only both; do
  if [[ "$state" == both ]]; then echo "out" > "$ng_second"; fi
  if __av1ify_match_existing_variant "$TEST_DIR/d.avi" && [[ "$REPLY" == "$ng_first" || "$REPLY" == "$ng_second" ]]; then
    printf '✓ [%s] match_existing_variant finds check_ng output: %s\n' "$state" "${REPLY:t}"
  else
    bad '✗ [%s] check_ng output not recognized as existing (ng_first=%s)\n' "$state" "${ng_first:t}"
  fi
  if __av1ify_skip_by_name "$TEST_DIR/d.avi"; then
    printf '✓ [%s] skip_by_name skips input with check_ng output\n' "$state"
  else
    bad '✗ [%s] skip_by_name did not skip (prefetch/再エンコードが走る)\n' "$state"
  fi
done

# 番号付き注記 (check_ng2) 単独と、バリアントタグ併用 (720p の後ろに注記)
echo "in" > "$TEST_DIR/e.avi"
echo "out" > "$TEST_DIR/e-720p-check_ng-duration-enc.mp4"
if __av1ify_match_existing_variant "$TEST_DIR/e.avi"; then
  printf '✓ variant tag + check_ng note recognized\n'
else
  bad '✗ 720p + check_ng note not recognized\n'
fi
echo "in" > "$TEST_DIR/f.avi"
echo "out" > "$TEST_DIR/f-check_ng2-enc.mp4"
if __av1ify_match_existing_variant "$TEST_DIR/f.avi"; then
  printf '✓ bare check_ng2 note recognized\n'
else
  bad '✗ bare check_ng2 note not recognized\n'
fi

# 偽陽性: check_ng より前に未知のタグがあるものは従来どおり別物 (無関係な派生ファイル)
echo "in" > "$TEST_DIR/g.avi"
echo "out" > "$TEST_DIR/g-unknown-check_ng-enc.mp4"
if __av1ify_match_existing_variant "$TEST_DIR/g.avi"; then
  bad '✗ unknown tag before check_ng must stay unrecognized\n'
else
  printf '✓ unknown tag before check_ng stays unrecognized\n'
fi

# 17e: __av1ify_one 経由で SKIP メッセージが出る (再エンコードに入らない)
cd "$TEST_DIR" || exit 1
unsetopt err_exit
out_ng=$(__AV1IFY_INTERNAL_CALL=1 av1ify "$TEST_DIR/d.avi" 2>&1 || true)
setopt err_exit
if [[ "$out_ng" == *"別バリアント"* && "$out_ng" != *"ファイル取得中"* ]]; then
  printf '✓ av1ify skips input whose earlier output was marked check_ng\n'
else
  bad '✗ expected SKIP for check_ng output, got: %s\n' "$out_ng"
fi

# ----------------------------------------------------------------------
# Test 17f: validate-mp4 --mark が付けた .broken(...) / .correct 注記の出力も SKIP する
# 名前は __validate_mp4_mark_path が実際に作るものを使う。ドット区切りなので
# <stem>-*-enc.mp4 の glob には当たらない (再実行で再エンコードが走っていた)。
# ----------------------------------------------------------------------
printf '\n## Test 17f: validate-mp4 --mark annotated output counts as existing output\n'
TEST_DIR="$TEST_TMP/skip_marked"
mkdir -p "$TEST_DIR"
for pair in "h:h-enc.mp4:broken(trim-drops-audio)" "i:i-720p-enc.mp4:broken(decode-error)" "j:j-check_ng-duration-enc.mp4:broken(truncated)" "k:k-enc.mp4:correct"; do
  stem_name="${pair%%:*}"; rest="${pair#*:}"; src_out="${rest%%:*}"; label="${rest#*:}"
  echo "in" > "$TEST_DIR/$stem_name.avi"
  marked=$(__validate_mp4_mark_path "$TEST_DIR/$src_out" "$label")
  echo "out" > "$marked"
  if __av1ify_match_existing_variant "$TEST_DIR/$stem_name.avi" && [[ "$REPLY" == "$marked" ]]; then
    printf '✓ marked output recognized: %s\n' "${marked:t}"
  else
    bad '✗ marked output not recognized as existing: %s\n' "${marked:t}"
  fi
done

# ----------------------------------------------------------------------
# Test 18: 正常終了 (全件 OK / NG あり) でも prefetch を看取る
# 🚨 これが無いと「中断パスでだけ kill する」実装が緑のまま通り、正常終了のたびに
#    追跡不能なプロセスが残る。判定は壁時計でなく kill -0 の成否を上限つきポーリング。
# ----------------------------------------------------------------------
printf '\n## Test 18: run_batch kills prefetches on normal exit (issue 306)\n'
TEST_DIR="$TEST_TMP/prefetch_test18"
mkdir -p "$TEST_DIR"
echo "video content data" > "$TEST_DIR/a.avi"
echo "video content data" > "$TEST_DIR/b.avi"

# 長く走る prefetch に差し替える (本物は head -c 1 で即終了するので、看取りの有無が観測できない)
typeset -ga SPAWNED_PIDS=()
__av1ify_prefetch() {
  ( exec sleep 120 ) &  # sleep-ok: dummy: kill される前提の常駐プロセス
  __AV1IFY_PREFETCH_PIDS+=("$!")
  SPAWNED_PIDS+=("$!")   # 本体がクリアしても、テスト側は起こした pid を覚えておく
}
__AV1IFY_PREFETCH_PIDS=()

cd "$TEST_DIR" || exit 1
unsetopt err_exit
av1ify "$TEST_DIR/a.avi" "$TEST_DIR/b.avi" > /dev/null 2>&1 || true
setopt err_exit

# 起こした prefetch が全部死んでいること (上限つきポーリング)
. "$ROOT_DIR/tests/lib/wait_until.sh"
_prefetch_pid_gone() { ! kill -0 "$1" 2>/dev/null }
leaked=0
# 前提が崩れているときだけは即 exit する (prefetch が 1 つも起きていないなら、この後の
# 「全部死んだか」は何も検査しないまま緑になる)。判定した結果の失敗は bad() で数える。
if (( ${#SPAWNED_PIDS[@]} == 0 )); then
  bad '✗ prefetch が 1 つも起きていない (前提が崩れている)\n'; exit 1
fi
for _pid in "${SPAWNED_PIDS[@]:-}"; do
  TT_WAIT_TICKS=200 TT_WAIT_TICK=0.05 tt_wait_until _prefetch_pid_gone "$_pid" || :
  if kill -0 "$_pid" 2>/dev/null; then leaked=$((leaked+1)); kill "$_pid" 2>/dev/null; fi
done
if (( leaked == 0 )); then
  printf '✓ 正常終了後に prefetch が 1 つも残っていない\n'
else
  bad '✗ 正常終了後に prefetch が %s 個残った (issue 306)\n' "$leaked"
fi

printf '\n=== Prefetch Tests Completed ===\n'

if (( FAIL_COUNT > 0 )); then
  printf '✗ 失敗 %d 件 (このファイルは fail カウンタ方式。issue 327)\n' "$FAIL_COUNT"
  exit 1
fi
