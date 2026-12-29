#!/usr/bin/env bash
# bin/repair-mp4-aac: 合成した MP4 の AAC パケットをゼロで潰して、診断と修復の結果を固定する。
# test-scope: reads bin/lib/repair_mp4.py
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TOOL="$ROOT_DIR/bin/repair-mp4-aac"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
fails=0

ok() { printf '✓ %s\n' "$1"; }
ng() {
  printf '✗ %s\n' "$1" >&2
  fails=$((fails + 1))
}
check() { # check <名前> <rc>
  if [ "$2" -eq 0 ]; then ok "$1"; else ng "$1"; fi
}
expect() { # expect <名前> <rc> <出力に含む語> <引数...>
  local name="$1" want="$2" word="$3" rc=0 out
  shift 3
  out="$("$TOOL" "$@" 2>&1)" || rc=$?
  if [ "$rc" -eq "$want" ] && [[ "$out" == *"$word"* ]]; then
    ok "$name"
  else
    ng "$name: rc=$rc (期待 $want / $word)
$out"
  fi
}

printf 'x\n' >"$work/text.mp4"
expect '引数なし' 64 'ファイルを指定'
expect '説明' 0 '終了コード' --help

if ! command -v ffmpeg >/dev/null || ! command -v ffprobe >/dev/null; then
  [ "$fails" -eq 0 ] || exit 1
  echo 'skip: ffmpeg が無いので修復の検査を飛ばす'
  exit 77
fi

make_movie() { # make_movie <出力> <ffmpeg の追加の引数...>
  local out="$1"
  shift
  ffmpeg -nostdin -v error -f lavfi -i testsrc=size=64x64:rate=10:duration=12 \
    -f lavfi -i sine=duration=12:sample_rate=48000 -c:v mpeg4 -c:a aac "$@" "$out"
}
make_movie "$work/base.mp4" -ac 2 &
make_movie "$work/mono.mp4" -ac 1 &
make_movie "$work/surround.mp4" -ac 6 &
make_movie "$work/two.mp4" -ac 2 -map 0:v -map 1:a -map 1:a &
make_movie "$work/base.mkv" -ac 2 &
make_movie "$work/front.mp4" -ac 2 -movflags +faststart &
wait

# damage <入力> <出力> <ストリーム> <開始秒> <終了秒>: その間に始まるパケットの中身をゼロにする
cat >"$work/damage.py" <<'PY'
import subprocess, sys

src, dst, stream, start, end = *sys.argv[1:4], float(sys.argv[4]), float(sys.argv[5])
data = bytearray(open(src, "rb").read())
rows = subprocess.run(
    ["ffprobe", "-v", "error", "-select_streams", stream, "-show_entries", "packet=dts_time,size,pos", "-of", "csv=p=0", src],
    capture_output=True, text=True, check=True).stdout.split()
hit = 0
for row in rows:
    time, size, pos = row.strip(",").split(",")[:3]
    if start <= float(time) < end:
        data[int(pos) : int(pos) + int(size)] = bytes(int(size))
        hit += 1
assert hit, "潰すパケットが無い"
open(dst, "wb").write(data)
PY
damage() { python3 -I "$work/damage.py" "$@"; }

damage "$work/base.mp4" "$work/hole.mp4" a:0 5 8
damage "$work/mono.mp4" "$work/mono_hole.mp4" a:0 5 8
damage "$work/surround.mp4" "$work/surround_hole.mp4" a:0 5 8
damage "$work/two.mp4" "$work/second.mp4" a:1 5 8
damage "$work/base.mp4" "$work/most.mp4" a:0 2 11
damage "$work/hole.mp4" "$work/both.mp4" v:0 5 6

expect 'MP4 でないファイル' 65 '対象外' --check "$work/text.mp4"
expect 'MKV は対象外' 65 '対象外: MP4/MOV ではない' --check "$work/base.mkv"
head -c $(($(wc -c <"$work/front.mp4") * 6 / 10)) "$work/front.mp4" >"$work/cut.mp4"
expect '途中で切れたファイルを正常と言わない' 65 '途中で切れている' --check "$work/cut.mp4"
python3 -I - "$work/front.mp4" "$work/no_packet.mp4" <<'PY'
import sys

data = open(sys.argv[1], "rb").read()
open(sys.argv[2], "wb").write(data[: data.index(b"mdat")])  # mdat の見出しの途中で切れた形
PY
expect 'パケットを 1 つも読めなければ正常と言わない' 65 '1 つも読めない' --check "$work/no_packet.mp4"
expect '健全なファイル' 0 '壊れたパケットなし' --check "$work/base.mp4"
expect '壊れた場所と長さを出す' 3 '0:00:05.0 から 2.99 秒 (140 パケット)' --check "$work/hole.mp4"
python3 -I - "$work/base.mp4" "$work/same_dts.mp4" <<'PY'
import struct, subprocess, sys

data = bytearray(open(sys.argv[1], "rb").read())
# 音声の stts は (563, 1024) (1, 端数) の 2 件。(562, 1024) (2, 0) に変えると、最後の 2 パケットの dts が同じになる
at = data.rindex(b"stts") + 8
count, first, delta, last, _ = struct.unpack_from(">5I", data, at)
assert (count, delta, last) == (2, 1024, 1), (count, delta, last)
struct.pack_into(">5I", data, at, 2, first - 1, 1024, 2, 0)
open(sys.argv[2], "wb").write(data)
rows = [r.split(",") for r in subprocess.run(
    ["ffprobe", "-v", "error", "-select_streams", "a:0", "-show_entries", "packet=dts,size,pos", "-of", "csv=p=0", sys.argv[2]],
    capture_output=True, text=True, check=True).stdout.split()]
assert rows[-1][0] == rows[-2][0], rows[-2:]
size, pos = int(rows[-2][1]), int(rows[-2][2])
data[pos : pos + size] = bytes(size)
open(sys.argv[2], "wb").write(data)
PY
expect '同じ dts のパケットがあっても見落とさない' 3 '1 パケット' --check "$work/same_dts.mp4"
expect '3 チャンネル以上は差し替えない' 65 '6 チャンネル' "$work/surround_hole.mp4"
expect '壊れていなければ 3 チャンネル以上でも正常' 0 '壊れたパケットなし' --check "$work/surround.mp4"
expect '半分以上が壊れていたら差し替えない' 65 '半分以上' "$work/most.mp4"
if compgen -G "$work/*_fixed*" >/dev/null; then ng '--check と対象外は書き込まない'; else ok '--check と対象外は書き込まない'; fi

before="$(shasum "$work/hole.mp4")"
expect '修復' 0 '出力:' "$work/hole.mp4"
expect 'モノラルの修復' 0 '出力:' "$work/mono_hole.mp4"
expect '2 本目の音声だけの修復' 0 'ストリーム 2' "$work/second.mp4"
expect '修復後は正常' 0 '壊れたパケットなし' --check "$work/hole_fixed.mp4" "$work/mono_hole_fixed.mp4" "$work/second_fixed.mp4"
rc=0; [ "$before" = "$(shasum "$work/hole.mp4")" ] || rc=1
check '元は変わらない' "$rc"

# 差し替えた 3 秒だけが無音になり、ほかは元の音のまま
rc=0
python3 -I - "$work/base.mp4" "$work/hole_fixed.mp4" <<'PY' || rc=$?
import array, subprocess, sys

def pcm(path):
    raw = subprocess.run(["ffmpeg", "-nostdin", "-v", "error", "-i", path, "-map", "0:a", "-ac", "1", "-f", "s16le", "-"],
                         capture_output=True, check=True).stdout
    return array.array("h", raw)

want, got, rate = pcm(sys.argv[1]), pcm(sys.argv[2]), 48000
assert len(want) == len(got), (len(want), len(got))
assert max(map(abs, want[rate * 6 : rate * 7])) > 1000, "元に音が無い"
assert max(map(abs, got[int(rate * 5.1) : int(rate * 7.9)])) == 0, "無音になっていない"
assert want[: int(rate * 4.9)] == got[: int(rate * 4.9)], "前の音が変わった"
assert want[int(rate * 8.1) :] == got[int(rate * 8.1) :], "後ろの音が変わった"
PY
check '壊れた区間だけが無音になる' "$rc"

rc=0; "$TOOL" "$work/both.mp4" >"$work/both.log" 2>&1 || rc=$?
rc2=0; [ "$rc" -eq 4 ] && [ -e "$work/both_fixed.mp4" ] || rc2=1
check '映像の破損が残れば rc=4 で知らせる' "$rc2"

# av1ify の印は、デコードエラーが無くなったときだけ外す
cp "$work/hole.mp4" "$work/a-check_ng-decode-error-enc.mp4"
cp "$work/hole.mp4" "$work/b-check_ng-decode-error2-enc.mp4"
cp "$work/hole.mp4" "$work/c-check_ng-avsync-enc.mp4"
cp "$work/both.mp4" "$work/d-check_ng-decode-error-enc.mp4"
expect 'decode-error の印を外す' 0 "$work/a-enc.mp4" "$work/a-check_ng-decode-error-enc.mp4"
expect '連番つきの印を外す' 0 "$work/b-enc.mp4" "$work/b-check_ng-decode-error2-enc.mp4"
expect 'ほかの理由の印は残す' 0 "$work/c-check_ng-avsync_fixed-enc.mp4" "$work/c-check_ng-avsync-enc.mp4"
expect 'デコードエラーが残れば印も残す' 4 "$work/d-check_ng-decode-error_fixed-enc.mp4" "$work/d-check_ng-decode-error-enc.mp4"

printf 'keep\n' >"$work/a-enc.mp4"
expect '出力先があれば止まる' 1 '既にある' "$work/a-check_ng-decode-error-enc.mp4"
rc=0; [ "$(cat "$work/a-enc.mp4")" = keep ] || rc=1
check '既存の出力先は変わらない' "$rc"
# デコードエラーが残ったときの名前は、検証の後に決まる
printf 'keep\n' >"$work/d-check_ng-decode-error_fixed-enc.mp4"
expect '検証の後に決まる出力先もあれば止まる' 1 '既にある' "$work/d-check_ng-decode-error-enc.mp4"
rc=0; [ "$(cat "$work/d-check_ng-decode-error_fixed-enc.mp4")" = keep ] || rc=1
check '検証の後に決まる既存の出力先も変わらない' "$rc"
if compgen -G "$work/.repair-aac-*" >/dev/null; then ng '一時ファイルが残らない'; else ok '一時ファイルが残らない'; fi

[ "$fails" -eq 0 ]
