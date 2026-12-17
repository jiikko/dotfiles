#!/usr/bin/env bash
# bin/video-health-blockdetect: 入力の断りと、合成した映像に対する判定 (終了コード) を固定する。
set -euo pipefail
unset CDPATH

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TOOL="$ROOT_DIR/bin/video-health-blockdetect"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
fails=0

expect() { # expect <名前> <rc> <出力に含む語> <引数...>
  local name="$1" want="$2" word="$3" rc=0 out
  shift 3
  out="$("$TOOL" "$@" 2>&1)" || rc=$?
  if [ "$rc" -eq "$want" ] && [[ "$out" == *"$word"* ]]; then
    printf '✓ %s\n' "$name"
  else
    printf '✗ %s: rc=%s (期待 %s / %s)\n%s\n' "$name" "$rc" "$want" "$word" "$out" >&2
    fails=$((fails + 1))
  fi
}

: >"$work/empty.avi"
printf 'x\n' >"$work/text.avi"
expect '引数なし' 64 '1 つ指定'
expect 'ファイルが 2 つ' 64 '1 つ指定' a b
expect '知らないオプション' 64 '知らないオプション' --bogus a
expect '区間の数が 0' 64 '--samples' --samples 0 a
expect '区間の数が全角' 64 '--samples' --samples '５' a
expect '秒数が上限超え' 64 '--seconds' --seconds 31 a
expect '値の無いオプション' 64 '--seconds' --seconds
expect '無いファイル' 65 'ありません' "$work/none.avi"
expect 'ディレクトリ' 65 '通常のファイルではありません' "$work"
expect '空のファイル' 65 '空のファイル' "$work/empty.avi"

if ! command -v ffmpeg >/dev/null || ! command -v ffprobe >/dev/null; then
  [ "$fails" -eq 0 ] || exit 1
  echo 'skip: ffmpeg が無いので判定の検査を飛ばす'
  exit 77
fi

ff() { ffmpeg -nostdin -hide_banner -loglevel error -y "$@"; }
src='mandelbrot=s=320x240:r=25'
ff -f lavfi -i "$src" -t 3 -c:v mpeg4 -q:v 1 "$work/clean.avi"
ff -f lavfi -i "$src" -t 3 -c:v wmv2 -q:v 20 "$work/noisy.wmv"
ff -f lavfi -i 'testsrc2=s=320x240:r=25' -t 3 -c:v mjpeg -q:v 2 "$work/grid.avi"
ff -f lavfi -i "$src" -t 2 -c:v ffv1 "$work/ffv1.mkv"
ff -f lavfi -i 'sine=duration=2' "$work/audio.mp4"
ff -f lavfi -i 'mandelbrot=s=32x32:r=25' -t 2 -c:v mpeg4 "$work/tiny.avi"
printf "ffconcat version 1.0\nfile 'clean.avi'\n" >"$work/list.avi"
cp "$work/noisy.wmv" "$work/a:b 'c'.wmv"

expect '動画でない中身' 65 '読めません' "$work/text.avi"
expect '再生リストは読まない' 65 '読めません' "$work/list.avi"
expect '対応外のコーデック' 65 '対応していない映像コーデック' "$work/ffv1.mkv"
expect '映像なし' 65 '映像ストリームがありません' "$work/audio.mp4"
expect '小さすぎる解像度' 65 '対応していない解像度' "$work/tiny.avi"
expect '圧縮の弱い映像' 0 '目立つブロックノイズはありません' "$work/clean.avi"
expect '強く圧縮した映像' 1 '軽減できます' "$work/noisy.wmv"
expect '格子模様の映像' 2 'フィルタでは下がりません' "$work/grid.avi"
expect 'コロンと引用符と空白の名前' 1 '軽減するコマンド' "$work/a:b 'c'.wmv"

# 案内したコマンドがそのまま動き、出力が「軽減できる」側に残らないこと
command_line="$("$TOOL" "$work/a:b 'c'.wmv" | tail -n 1)" || true
if (eval "$command_line -loglevel error" </dev/null) && [ -s "$work/a:b 'c'_deblock.mkv" ]; then
  echo '✓ 案内したコマンドで出力ができる'
else
  echo "✗ 案内したコマンドが失敗: $command_line" >&2
  fails=$((fails + 1))
fi
expect '軽減した出力' 0 '目立つブロックノイズはありません' "$work/a:b 'c'_deblock.mkv"

[ "$fails" -eq 0 ]
