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
expect 'コロンと引用符と空白の名前' 1 '--repair を付けて' "$work/a:b 'c'.wmv"

check() { # check <名前> <条件...>
  local name="$1"
  shift
  if "$@"; then printf '✓ %s\n' "$name"; else printf '✗ %s\n' "$name" >&2; fails=$((fails + 1)); fi
}
no_leftover() { [ -z "$(find "$work" -name '.deblock-*' -o -name "$1")" ]; }

src_file="$work/a:b 'c'.wmv"
out_file="$work/a:b 'c'_deblock.mkv"
before="$(cksum <"$src_file")"
expect '--repair で軽減した動画を作る' 0 '作りました' --repair "$src_file"
check '出力がある' test -s "$out_file"
check '元のファイルは変わらない' test "$(cksum <"$src_file")" = "$before"
check '一時ファイルが残らない' no_leftover '.deblock-*'
expect '軽減した出力' 0 '目立つブロックノイズはありません' "$out_file"

printf 'keep\n' >"$out_file"
expect '既にある出力は上書きしない' 73 '出力先が既にあります' --repair "$src_file"
check '既にある出力の中身が変わらない' test "$(cat "$out_file")" = keep

expect 'ノイズが無ければ作らない' 0 '目立つブロックノイズはありません' --repair "$work/clean.avi"
check 'ノイズの無い映像の出力は無い' test ! -e "$work/clean_deblock.mkv"

# 変換の段だけ差し替える ffmpeg。実体は PATH を書き換える前に絶対パスで解決する
real_ffmpeg="$(command -v ffmpeg)"
mkdir "$work/shim"
# sleep-ok: stub: 中断される変換の役。道具が止める
cat >"$work/shim/ffmpeg" <<SHIM
#!/usr/bin/env bash
case " \$* " in
*" libx264 "*)
  case "\$SHIM_MODE" in
  fail) exit 1 ;;
  short) exec "$real_ffmpeg" "\${@:1:\$#-1}" -frames:v 5 "\${!#}" ;;
  term) kill -TERM "\$PPID"; exec sleep 5 ;;
  esac
  ;;
esac
exec "$real_ffmpeg" "\$@"
SHIM
chmod +x "$work/shim/ffmpeg"
cp "$work/noisy.wmv" "$work/broken.wmv"
real_path="$PATH"
PATH="$work/shim:$PATH"
for case_ in 'fail 70 変換に失敗' 'short 70 フレーム数が合いません' 'term 130 中断しました'; do
  read -r mode rc_want word <<<"$case_"
  SHIM_MODE="$mode" expect "変換の異常: $mode" "$rc_want" "$word" --repair "$work/broken.wmv"
  check "変換の異常: $mode で出力も一時ファイルも残らない" no_leftover 'broken_deblock.mkv'
done
PATH="$real_path"

[ "$fails" -eq 0 ]
