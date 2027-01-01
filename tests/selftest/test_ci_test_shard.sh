#!/usr/bin/env bash
# scripts/ci_test_shard.py の 2 つの仕事を固定する。
#   pick:    所要の一覧どおりに、テストを欠けなく重ならずに組へ振る (CI の job は組ごとに別の runner で同じ計算をする)
#   refresh: CI のログから所要の一覧を作る。読み違えたログ・揃っていない run からは書かない (前の一覧を残す)
# make の runner へ繋がっていることは test_test_shard.sh が、この repo の一覧で全部のテストを振れることは scripts/check_ci_test_shards.sh (make test-lint) が見る。
set -uo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || exit 1
# shellcheck source=tests/lib/cleanup_on_exit.sh
. "$ROOT_DIR/tests/lib/cleanup_on_exit.sh"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/ci-test-shard.XXXXXX")" || { echo "✗ 一時 dir を作れない"; exit 1; }
tt_cleanup_on_exit "$WORK"
fails=0
ok() { printf '  ✓ %s\n' "$1"; }
ng() { printf '  ✗ %s\n' "$1"; sed 's/^/      /' "$WORK/out" "$WORK/err" 2>/dev/null; fails=$((fails + 1)); }

# refresh は自分の置き場の repo に書くので、使い捨ての repo に写して起こす
F="$WORK/repo"
mkdir -p "$F/scripts" "$F/tests/bin" "$F/tests/selftest"
cp "$ROOT_DIR/scripts/ci_test_shard.py" "$F/scripts/" || exit 1
mkdir -p "$F/scripts/lib" || exit 1
cp "$ROOT_DIR/scripts/lib/test_result_line.py" "$F/scripts/lib/" || exit 1
TOOL="$F/scripts/ci_test_shard.py"
row() { printf '%s\t%s\n' "$1" "$2"; }
pick() {  # $1=k/n $2=一覧。標準入力のテストを振り、選ばれた名前を 1 行に並べて返す
  "$TOOL" pick "$1" "$2" > "$WORK/out" 2> "$WORK/err" || return $?
  tr '\n' ' ' < "$WORK/out"
}

echo "[pick: 所要の一覧どおりに振る]"
{ echo "# 注釈"; row 100 @1; row 10 @2; row 90 t/long; row 60 t/mid; row 30 t/b; row 30 t/a; row 0 t/zero; row 999 t/gone; } > "$WORK/sec.tsv"
printf '%s\n' t/a t/b t/long t/mid t/new t/zero > "$WORK/tests"
# 3 並列で流すので、秒 / 3 を足す。t/new は一覧の中央 (45 秒)。2 組目は 10 から始まり、1 組目 (100) を超えないので全部入る
got=$(pick 2/2 "$WORK/sec.tsv" < "$WORK/tests")
if [ "$got" = "t/long t/mid t/new t/a t/b t/zero " ]; then ok "長い順に、終わりが早い組へ入れる。一覧に無いテストは中央の値で数える"; else ng "2/2 の中身が違う: [$got]"; fi
if grep -qF '[組 2/2] 6 本のうち 6 本。job の所要の見込み 1.6 分。所要の一覧に無いテスト 1 本' "$WORK/err"; then ok "見込みと、一覧に無い本数を出す"; else ng "見込みの行が違う"; fi
pick 1/2 "$WORK/sec.tsv" < "$WORK/tests" > /dev/null; rc=$?
if [ "$rc" -eq 1 ] && [ ! -s "$WORK/out" ] && grep -qF '組が 0 件' "$WORK/err"; then ok "並列腕の外の時間が長くて 1 本も入らない組は落とす"; else ng "空の組: rc=$rc"; fi
{ row 40 @1; row 10 @2; row 90 t/long; row 60 t/mid; row 30 t/b; row 30 t/a; row 0 t/zero; } > "$WORK/sec2.tsv"
# t/new は 30 秒 (0・30・30・60・90 の中央)。long → 2 組目 (40)、mid → 1 組目 (60。同じ 40 なら番号の小さい組)、a → 2 組目 (50)、b → 2 組目 (60)、new → 1 組目 (70)、zero → 2 組目
a=$(pick 1/2 "$WORK/sec2.tsv" < "$WORK/tests"); b=$(pick 2/2 "$WORK/sec2.tsv" < "$WORK/tests")
if [ "$a|$b" = "t/mid t/new |t/long t/a t/b t/zero " ]; then ok "1 組目だけが持つ時間を引いて釣り合わせる"; else ng "釣り合わせ: [$a|$b]"; fi

echo "[pick: 渡し方と一覧の誤りは、理由を言って落とす]"
while IFS='|' read -r label shard file want; do
  pick "$shard" "$file" < "$WORK/tests" > /dev/null; rc=$?
  if [ "$rc" -eq 1 ] && [ ! -s "$WORK/out" ] && grep -qF "$want" "$WORK/err"; then ok "$label"; else ng "$label: rc=$rc"; fi
done <<EOT
組の番号が組の数を超える|3/2|$WORK/sec2.tsv|組が 0 件
0 組目|0/2|$WORK/sec2.tsv|k/n (1 桁の数) で渡す
2 桁の組の数|1/10|$WORK/sec2.tsv|k/n (1 桁の数) で渡す
一覧が無い|1/2|$WORK/none.tsv|所要の一覧を読めない
組を足したのに @ の行を足していない|1/3|$WORK/sec2.tsv|@ の行が 1〜3 と合わない (今: @1 @2)
組を減らしたのに @ の行が残っている|1/1|$WORK/sec2.tsv|@ の行が 1〜1 と合わない (今: @1 @2)
EOT
tab=$(printf '\t')
for bad in '12 t/a' "12$tab" "x${tab}t/a" "12$tab@0"; do
  { row 5 t/b; printf '%s\n' "$bad"; } > "$WORK/bad.tsv"
  pick 1/1 "$WORK/bad.tsv" < "$WORK/tests" > /dev/null; rc=$?
  if [ "$rc" -eq 1 ] && grep -qF 'bad.tsv:2: <秒><TAB><名前> の形ではない' "$WORK/err"; then ok "形の違う行 ($bad) は、行番号を言って落とす"; else ng "形の違う行 ($bad): rc=$rc"; fi
done
row 5 @1 > "$WORK/empty.tsv"
pick 1/1 "$WORK/empty.tsv" < "$WORK/tests" > /dev/null; rc=$?
if [ "$rc" -eq 1 ] && grep -qF 'テストが 1 本も無い' "$WORK/err"; then ok "テストの無い一覧は落とす"; else ng "テストの無い一覧: rc=$rc"; fi
pick 1/1 "$WORK/sec2.tsv" < /dev/null > /dev/null; rc=$?
if [ "$rc" -eq 1 ] && grep -qF '振るテストが 0 件' "$WORK/err"; then ok "振るテストが 0 件なら落とす"; else ng "振るテストが 0 件: rc=$rc"; fi
"$TOOL" pick 1/1 > "$WORK/out" 2> "$WORK/err"; rc=$?
if [ "$rc" -eq 2 ]; then ok "引数が足りなければ rc=2"; else ng "引数の不足: rc=$rc"; fi

echo "[refresh: CI のログから一覧を作る]"
# 偽の gh: 引数を記録し、$GHD の中のファイルを返す。無ければ失敗する。本物 (2.101.0) と同じく、エスケープ文字を含む応答は旗が無いと断る
export GHD="$WORK/gh" CI_TEST_SHARD_GH="$WORK/fake-gh"
cat > "$WORK/fake-gh" <<'GH'
#!/bin/sh
printf '%s\n' "$*" >> "$GHD/calls"
raw=0
[ "$1 $2" = "api --allow-escape-sequences" ] && { raw=1; shift 2; set -- api "$@"; }
case "$1 $2" in
  "run list") f=list ;;
  "api "*/runs/*/jobs*) f=$(printf '%s' "$2" | sed -E 's|.*/runs/([0-9]+)/jobs.*|run-\1|') ;;
  "api "*/jobs/*/logs) f=$(printf '%s' "$2" | sed -E 's|.*/jobs/([0-9]+)/logs|log-\1|') ;;
esac
[ -f "$GHD/$f" ] || { echo "HTTP 502" >&2; exit 1; }
if [ "$raw" -eq 0 ] && LC_ALL=C grep -q "$(printf '\033')" "$GHD/$f"; then
  echo "the response contains terminal escape sequences; pass --allow-escape-sequences to output it anyway" >&2; exit 1
fi
cat "$GHD/$f"
GH
chmod +x "$WORK/fake-gh"
for t in tests/bin/test_a.sh tests/bin/test_b.sh tests/selftest/test_c.sh; do : > "$F/$t"; done
raw_log() {  # $1=job の ID。標準入力の出力を CI のログの形にする: 先頭に BOM、各行の頭に時刻が付き、色の付いた行が混ざる
  local stamp=2026-12-29T10:00:00.1234567Z
  {
    printf '\xef\xbb\xbf%s Current runner version\n%s \033[36;1mmake test\033[0m\n' "$stamp" "$stamp"
    sed "s/^/$stamp /"
  } > "$GHD/log-$1"
}
log() {  # $1=job の ID $2=[並列] の行の中身 $3…=結果の行
  local id="$1" total="$2"; shift 2
  printf '%s\n' "$@" "[並列] $total" "  35 tests/bin/test_a.sh" | raw_log "$id"
}
jobs() {  # $1=run の ID $2…=<job の ID>:<所要の秒 (60 未満)>:<結論>
  local run="$1" id sec conclusion sep="" j; shift
  {
    printf '{"jobs":['
    for j in "$@"; do
      IFS=: read -r id sec conclusion <<< "$j"
      printf '%s{"id":%s,"name":"job-%s","conclusion":"%s","started_at":"2026-12-29T10:00:00Z","completed_at":"2026-12-29T10:00:%02dZ"}' "$sep" "$id" "$id" "$conclusion" "$sec"
      sep=,
    done
    printf ']}\n'
  } > "$GHD/run-$run"
}
before() {  # $1=組の数。その数の組を持つ前の一覧を置く
  { for k in $(seq 1 "$1"); do row 1 "@$k"; done; row 1 tests/bin/test_a.sh; } | tee "$WORK/before.tsv" > "$F/tests/ci_test_seconds.tsv"
}
fixture() {  # 2 本の run (組は 2 つ + 組に分けない heavy) と、前の一覧を作り直す
  rm -rf "$GHD"; mkdir -p "$GHD"
  echo '[{"databaseId":71},{"databaseId":72}]' > "$GHD/list"
  jobs 71 1:50:success 2:20:success 3:9:success
  jobs 72 4:40:success 5:30:success 6:9:success
  log 1 '対象 1 件 / 結果を報告 1 件 (並列度 3、組 1/2)' '[ok] tests/bin/test_a.sh (30s)'
  # 丸ごと skip したテストの出力 (「bats が無い」) が改行で終わらないと、次の結果はその続きに出る
  log 2 '対象 2 件 / 結果を報告 2 件 (並列度 3、組 2/2)' '[skip] tests/selftest/test_c.sh (0s)' 'bats が無い[ok] tests/bin/test_gone.sh (9s)'
  log 3 '対象 1 件 / 結果を報告 1 件 (並列度 3)' '[ok] tests/zshrc/av1ify/test_x.sh (8s)'
  log 4 '対象 2 件 / 結果を報告 2 件 (並列度 3、組 1/2)' '[ok] tests/bin/test_a.sh (15s)' '[ok] tests/bin/test_b.sh (6s)'
  log 5 '対象 1 件 / 結果を報告 1 件 (並列度 3、組 2/2)' '[ok] tests/selftest/test_c.sh (3s)'
  log 6 '対象 1 件 / 結果を報告 1 件 (並列度 3)' '[ok] tests/zshrc/av1ify/test_x.sh (8s)'
  before 2
}
fixture
"$TOOL" refresh > "$WORK/out" 2> "$WORK/err"; rc=$?
# 並列腕の外の秒: 1 組目は 50 - 30/3 = 40 と 40 - 21/3 = 33 の中央、2 組目は 20 - 9/3 = 17 と 30 - 3/3 = 29 の中央
want=$(row 36 @1; row 23 @2; row 22.5 tests/bin/test_a.sh; row 6 tests/bin/test_b.sh; row 1.5 tests/selftest/test_c.sh)
if [ "$rc" -eq 0 ] && [ "$(grep -v '^#' "$F/tests/ci_test_seconds.tsv")" = "$want" ]; then
  ok "run の間の中央の値を書く (組に分けない job と、今は無いテストは入れない)"
else
  cat "$F/tests/ci_test_seconds.tsv"; ng "一覧が違う: rc=$rc"
fi
if grep -qF 'run 71 72 ' "$F/tests/ci_test_seconds.tsv"; then ok "出典の run を書く"; else ng "出典の行が無い"; fi
if grep -qE '^run list .*--branch master --status success ' "$GHD/calls"; then ok "ID を省くと、master で成功した run を引く"; else ng "引く run が違う: $(cat "$GHD/calls")"; fi
echo tests/bin/test_a.sh > "$WORK/one"
pick 2/2 "$F/tests/ci_test_seconds.tsv" < "$WORK/one" > /dev/null; rc=$?
if [ "$rc" -eq 0 ]; then ok "書いた一覧を pick が読める"; else ng "書いた一覧を pick が読めない: rc=$rc"; fi

refused() {  # $1=説明 $2=理由の文言。直前に fixture を壊しておく
  "$TOOL" refresh 71 72 > "$WORK/out" 2> "$WORK/err"; rc=$?
  if [ "$rc" -eq 1 ] && grep -qF "$2" "$WORK/err" && cmp -s "$F/tests/ci_test_seconds.tsv" "$WORK/before.tsv"; then ok "$1 → 書かない"; else ng "$1: rc=$rc"; fi
}
fixture; jobs 72 4:40:success 5:30:failure 6:9:success
refused "成功していない job がある" '全部の job が成功した run を渡す'
fixture; log 4 '対象 3 件 / 結果を報告 3 件 (並列度 3、組 1/2)' '[ok] tests/bin/test_a.sh (15s)'
refused "ログから読めた本数が [並列] の行と違う" '結果の行は 1 行 (テスト 1 本) で、[並列] の行 (1 行) の 3 件と合わない'
fixture; log 4 '対象 2 件 / 結果を報告 2 件 (並列度 3、組 1/2)' '[ok] tests/bin/test_a.sh (15s)' '[FAIL] tests/bin/test_b.sh (6s)'
refused "落ちたテストの結果の行は所要に数えない" '結果の行は 1 行 (テスト 1 本) で、[並列] の行 (1 行) の 2 件と合わない'
fixture; log 5 '対象 1 件 / 結果を報告 1 件 (並列度 3、組 2/2)' '[skip] tests/selftest/test_c.sh (0s)' '前の記録は [ok] tests/selftest/test_c.sh (900s)'
refused "skip したテストの出力に、結果の行と同じ形の行がある" '結果の行は 2 行 (テスト 1 本) で'
fixture; log 4 '対象 1 件 / 結果を報告 1 件 (並列度 4、組 1/2)' '[ok] tests/bin/test_a.sh (15s)'
refused "runner の並列度が変わった" '並列度は 4'
fixture; jobs 72 4:40:success 6:9:success
refused "組が欠けている" '組が揃っていない'
fixture; jobs 72 3:9:success
refused "組に分けた job が無い" '組が揃っていない'
fixture; jobs 72 4:40:success; log 4 '対象 1 件 / 結果を報告 1 件 (並列度 3、組 1/1)' '[ok] tests/bin/test_a.sh (15s)'
refused "組の数が run の間で違う" 'run 72 は 1 組で、今の一覧の 2 組と違う'
fixture; before 3
refused "組を足した後に、足す前の run を渡した" 'run 71 は 2 組で、今の一覧の 3 組と違う'
fixture; rm "$GHD/log-5"
refused "gh が失敗した" 'HTTP 502'
fixture; echo '[]' > "$GHD/list"
"$TOOL" refresh > "$WORK/out" 2> "$WORK/err"; rc=$?
if [ "$rc" -eq 1 ] && grep -qF '成功した Tests の run が 1 本も無い' "$WORK/err"; then ok "成功した run が無ければ落とす"; else ng "run が 0 本: rc=$rc"; fi

echo "[refresh: 本物の runner の出力を読む (Makefile の文言を変えて読めなくなったら、ここで分かる)]"
R="$WORK/runner"
mkdir -p "$R/tests/bin"
for x in Makefile make scripts bin devtool; do ln -s "$ROOT_DIR/$x" "$R/$x"; done
printf '#!/bin/sh\nexit 0\n' > "$R/tests/bin/test_a.sh"
printf '#!/bin/sh\nprintf "bats が無い"; exit 77\n' > "$R/tests/bin/test_b.sh"
chmod +x "$R"/tests/bin/test_*.sh
fixture; before 1
(cd "$R" && env -u MAKEFLAGS -u MFLAGS -u MAKELEVEL TEST_FAIL_LEDGER='' TEST_FAILS_SUMMARY='' TEST_SKIPS_SUMMARY='' \
  make test-discovered-heavy CI_HEAVY_TEST_DIRS=tests/bin NPROC=3 TEST_SHARD=1/1 TEST_SHARD_SECONDS="$WORK/before.tsv") > "$WORK/real" 2>&1
raw_log 1 < "$WORK/real"
jobs 71 1:50:success
"$TOOL" refresh 71 > "$WORK/out" 2> "$WORK/err"; rc=$?
got=$(grep -v '^#' "$F/tests/ci_test_seconds.tsv" | cut -f2 | tr '\n' ' ')
if [ "$rc" -eq 0 ] && [ "$got" = "@1 tests/bin/test_a.sh tests/bin/test_b.sh " ]; then ok "緑と skip の所要を読む"; else ng "本物の出力を読めない: rc=$rc [$got] $(cat "$WORK/real")"; fi

[ "$fails" -eq 0 ] || { echo "✗ $fails 件"; exit 1; }
echo "✓ ci_test_shard"
tt_reached_end
