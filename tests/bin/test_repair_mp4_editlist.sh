#!/usr/bin/env bash
# bin/repair-mp4-editlist: 合成した MP4 の edit list を差し替えて、診断と修復の結果を固定する。
# test-scope: reads bin/lib/repair_mp4.py
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TOOL="$ROOT_DIR/bin/repair-mp4-editlist"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
fails=0

ok() { printf '✓ %s\n' "$1"; }
ng() {
  printf '✗ %s\n' "$1" >&2
  fails=$((fails + 1))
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
expect '知らないオプション' 64 '知らないオプション' --bogus a
expect '説明' 0 '終了コード' --help
expect '無いファイル' 65 '通常のファイルではない' --check "$work/none.mp4"
expect 'MP4 でないファイル' 65 '対象外' --check "$work/text.mp4"

if ! command -v ffmpeg >/dev/null || ! command -v ffprobe >/dev/null; then
  [ "$fails" -eq 0 ] || exit 1
  echo 'skip: ffmpeg が無いので修復の検査を飛ばす'
  exit 77
fi

ffmpeg -nostdin -v error -f lavfi -i testsrc=size=64x64:rate=10:duration=12 \
  -f lavfi -i sine=duration=12 -c:v mpeg4 -c:a aac -shortest "$work/base.mp4"

# patch <出力> <トラック番号> <区間>...  区間は 開始秒:長さ秒[:rate] (開始 -1 は空白、rate 0 は静止)
cat >"$work/patch.py" <<'PY'
import struct, sys

src, dst, track = sys.argv[1], sys.argv[2], int(sys.argv[3])
segments = [tuple(map(float, s.split(":"))) for s in sys.argv[4:]]
data = open(src, "rb").read()


def boxes(buf):
    pos = 0
    while pos < len(buf):
        size, kind = struct.unpack_from(">I4s", buf, pos)
        yield kind, buf[pos + 8 : pos + size]
        pos += size


def box(kind, body):
    return struct.pack(">I4s", len(body) + 8, kind) + body


top = list(boxes(data))
assert top[-1][0] == b"moov", "moov が末尾でないと chunk offset がずれる"
moov = list(boxes(top[-1][1]))
movie_scale = struct.unpack_from(">I", dict(moov)[b"mvhd"], 12)[0]
number, out = 0, b""
for kind, body in moov:
    if kind == b"trak":
        number += 1
        if number == track:
            parts = [(k, b) for k, b in boxes(body) if k != b"edts"]
            media_scale = struct.unpack_from(">I", dict(boxes(dict(parts)[b"mdia"]))[b"mdhd"], 12)[0]
            entries = b"".join(
                struct.pack(">IiHH", round(d * movie_scale), -1 if s < 0 else round(s * media_scale), int(rate[0]) if rate else 1, 0)
                for s, d, *rate in segments
            )
            edts = box(b"edts", box(b"elst", struct.pack(">II", 0, len(segments)) + entries))
            body = parts[0] and box(*parts[0]) + edts + b"".join(box(k, b) for k, b in parts[1:])
    out += box(kind, body)
tail = len(top[-1][1]) + 8
open(dst, "wb").write(data[:-tail] + box(b"moov", out))
PY
patch() { python3 -I "$work/patch.py" "$work/base.mp4" "$@"; }

patch "$work/dup.mp4" 1 0:6 0:6 6:6
patch "$work/long.mp4" 1 0:12 12:5
patch "$work/trim.mp4" 1 2:4 8:2
patch "$work/delay.mp4" 2 -1:2 0:5 0:5
patch "$work/dwell.mp4" 1 0:12 3:30:0

expect '正常なファイル' 0 '異常なし' --check "$work/base.mp4"
expect 'カット編集は正常' 0 '異常なし' --check "$work/trim.mp4"
expect '静止区間は超過に数えない' 0 '異常なし' --check "$work/dwell.mp4"
expect '同じ区間の重複' 3 '重ねて再生' --check "$work/dup.mp4"
expect '再生時間の超過' 3 '秒長い' --check "$work/long.mp4"
if [ -e "$work/dup_fixed.mp4" ]; then ng '--check は書き込まない'; else ok '--check は書き込まない'; fi

# 音声の開始が 2 秒遅れるトラックは壊れていないので、映像を直すと音ズレする
python3 -I "$work/patch.py" "$work/dup.mp4" "$work/shift.mp4" 2 -1:2 0:10
expect '開始位置の調整があるトラックは修復しない' 65 '音ズレ' "$work/shift.mp4"
if [ -e "$work/shift_fixed.mp4" ]; then ng '断ったら出力を作らない'; else ok '断ったら出力を作らない'; fi
expect '壊れたトラック自身の開始遅延も修復しない' 65 '音ズレ' "$work/delay.mp4"

before="$(shasum "$work/dup.mp4")"
expect '修復' 0 '出力:' "$work/dup.mp4"
expect '修復後は正常' 0 '異常なし' --check "$work/dup_fixed.mp4"
[ "$before" = "$(shasum "$work/dup.mp4")" ] && ok '元は変わらない' || ng '元は変わらない'
duration="$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$work/dup_fixed.mp4")"
awk -v d="$duration" 'BEGIN{exit !(d > 11 && d < 13)}' && ok '長さが実データに戻る' || ng "長さ: $duration"

printf 'keep\n' >"$work/long_fixed.mp4"
expect '出力先があれば止まる' 1 '既にある' "$work/long.mp4"
[ "$(cat "$work/long_fixed.mp4")" = keep ] && ok '既存の出力先は変わらない' || ng '既存の出力先は変わらない'
if compgen -G "$work/.repair-editlist-*" >/dev/null; then ng '一時ファイルが残らない'; else ok '一時ファイルが残らない'; fi
expect '複数指定は重い方の終了コード' 65 '異常なし' --check "$work/base.mp4" "$work/dup.mp4" "$work/text.mp4"

[ "$fails" -eq 0 ]
