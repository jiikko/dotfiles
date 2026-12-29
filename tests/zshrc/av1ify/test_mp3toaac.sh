#!/usr/bin/env zsh
unset CDPATH
setopt err_exit no_unset pipe_fail

ROOT_DIR="${0:A:h}/../../.."
ROOT_DIR="${ROOT_DIR:A}"
TOOL="$ROOT_DIR/bin/mp3toaac"

for command_name in ffmpeg ffprobe python3; do
  if ! command -v "$command_name" >/dev/null 2>&1; then
    print -r -- "SKIP: $command_name が無い"
    exit 77
  fi
done

TEST_TMP="$(mktemp -d)"
typeset -gi FAIL_COUNT=0
cleanup() {
  local rc=$?
  rm -rf "$TEST_TMP"
  if (( FAIL_COUNT > 0 )); then exit 1; fi
  return $rc
}
trap cleanup EXIT

bad() {
  printf '✗ %s\n' "$1"
  FAIL_COUNT=$((FAIL_COUNT + 1))
}

check_eq() {
  local actual="$1" expected="$2" label="$3"
  if [[ "$actual" == "$expected" ]]; then
    printf '✓ %s\n' "$label"
  else
    bad "$label (got=$actual want=$expected)"
  fi
}

check_contains() {
  local actual="$1" expected="$2" label="$3"
  if [[ "$actual" == *"$expected"* ]]; then
    printf '✓ %s\n' "$label"
  else
    bad "$label (見つからない: $expected)"
  fi
}

check_file() {
  if [[ -f "$1" ]]; then
    printf '✓ %s\n' "$2"
  else
    bad "$2"
  fi
}

check_no_file() {
  if [[ ! -e "$1" ]]; then
    printf '✓ %s\n' "$2"
  else
    bad "$2"
  fi
}

stream_field() {
  ffprobe -v error -select_streams "$2" -show_entries "stream=$3" \
    -of default=noprint_wrappers=1:nokey=1 -- "$1" | head -n1
}

format_duration() {
  ffprobe -v error -show_entries format=duration \
    -of default=noprint_wrappers=1:nokey=1 -- "$1"
}

printf '\n=== mp3toaac tests ===\n\n'

help_output=$(COLUMNS=500 "$TOOL" --help 2>&1)
check_contains "$help_output" "96 kbps" "--help describes the bitrate limit"

source="$TEST_TMP/source.mp4"
output="$TEST_TMP/source-aac96k.mp4"
ffmpeg -nostdin -hide_banner -v error -y \
  -f lavfi -i 'testsrc2=size=160x120:rate=15:duration=3' \
  -f lavfi -i 'sine=frequency=440:sample_rate=44100:duration=3' \
  -map 0:v:0 -map 1:a:0 \
  -c:v mpeg4 -q:v 5 -c:a libmp3lame -b:a 128k -movflags +faststart "$source"

printf '\n## MP3 is converted and the output passes self-validation\n'
rc=0
conversion_log=$("$TOOL" "$source" --output "$output" 2>&1) || rc=$?
check_eq "$rc" "0" "MP3 input converts successfully"
check_file "$output" "AAC MP4 is published after validation"
check_contains "$conversion_log" "検証OK: AAC-LC" "AAC-LC is reported"
check_contains "$conversion_log" "検証OK: 映像・音声を全編デコード" "complete decode is reported"
check_contains "$conversion_log" "== サマリ: OK=1 / NG=0 / ALL=1" "a single file also gets a summary"
check_contains "${conversion_log##*== サマリ}" "✓ $source" "the summary names the converted input"
check_contains "${conversion_log##*== サマリ}" "source-aac96k.mp4 (音声 128." "the summary shows the output name and bitrates"
if [[ ! -f "$output" ]]; then
  printf '%s\n' "$conversion_log" >&2
  exit 1
fi

check_eq "$(stream_field "$output" a:0 codec_name)" "aac" "audio codec is AAC"
check_eq "$(stream_field "$output" a:0 profile)" "LC" "AAC profile is LC"
check_eq "$(stream_field "$output" a:0 sample_rate)" "44100" "audio sample rate is preserved"
check_eq "$(stream_field "$output" a:0 channels)" "1" "audio channel count is preserved"
audio_bitrate="$(stream_field "$output" a:0 bit_rate)"
if awk -v bitrate="$audio_bitrate" 'BEGIN { exit !(bitrate >= 86400 && bitrate <= 105600) }'; then
  printf '✓ AAC average bitrate is near 96 kbps (%s bps)\n' "$audio_bitrate"
else
  bad "AAC average bitrate is not near 96 kbps ($audio_bitrate bps)"
fi
check_eq "$(stream_field "$output" v:0 codec_name)" "$(stream_field "$source" v:0 codec_name)" "video codec is copied"
check_eq "$(stream_field "$output" v:0 nb_frames)" "$(stream_field "$source" v:0 nb_frames)" "video frame count is preserved"
duration_delta="$(awk -v source="$(format_duration "$source")" -v output="$(format_duration "$output")" \
  'BEGIN { d=output-source; if (d < 0) d=-d; printf "%.6f", d }')"
if awk -v delta="$duration_delta" 'BEGIN { exit !(delta <= 0.001) }'; then
  printf '✓ container duration is preserved (difference %s seconds)\n' "$duration_delta"
else
  bad "container duration changed by $duration_delta seconds"
fi

printf '\n## Existing output is not overwritten\n'
before_hash="$(shasum -a 256 "$output" | awk '{print $1}')"
rc=0
overwrite_log=$("$TOOL" "$source" --output "$output" 2>&1) || rc=$?
after_hash="$(shasum -a 256 "$output" | awk '{print $1}')"
check_eq "$rc" "1" "an existing destination is rejected"
check_contains "$overwrite_log" "すでにあります" "overwrite rejection is explained"
check_eq "$after_hash" "$before_hash" "existing output content remains unchanged"

printf '\n## Default output name replaces the trim-drops-audio mark with the AAC bitrate\n'
# 入力名は av1ify が実際に付ける名前を使い、出力名は av1ify の変換済み判定に通す。
source "$ROOT_DIR/zshlib/_av1ify.zsh"
naming_dir="$TEST_TMP/naming"
mkdir -p "$naming_dir"
check_default_name() {
  local input="$1" expected="$2"
  local -i rc=0
  local log
  log=$("$TOOL" "$input" 2>&1) || rc=$?
  check_eq "$rc" "0" "${input:t} converts without --output"
  check_file "$naming_dir/$expected" "${input:t} -> $expected"
  if (( rc != 0 )); then printf '%s\n' "$log" >&2; fi
}

cp "$source" "$naming_dir/movie-enc.mp4"
__av1ify_mark_issue "$naming_dir/movie-enc.mp4" "check_ng-trim-drops-audio"
marked="$REPLY"
check_default_name "$marked" "movie-aac96k-enc.mp4"
mv "$marked" "$TEST_TMP/first-mark.mp4"
if __av1ify_match_existing_variant "$naming_dir/movie.avi"; then
  check_eq "${REPLY:t}" "movie-aac96k-enc.mp4" "av1ify recognizes the output as already converted"
else
  bad "av1ify does not recognize the output as already converted"
fi

cp "$source" "$naming_dir/b-720p-enc.mp4"
: > "$naming_dir/b-720p-check_ng-trim-drops-audio-enc.mp4"
__av1ify_mark_issue "$naming_dir/b-720p-enc.mp4" "check_ng-trim-drops-audio"
check_default_name "$REPLY" "b-720p-aac96k-enc.mp4"

cp "$source" "$naming_dir/c-check_ng-avsync-enc.mp4"
check_default_name "$naming_dir/c-check_ng-avsync-enc.mp4" "c-check_ng-avsync-aac96k-enc.mp4"
cp "$source" "$naming_dir/plain.mp4"
check_default_name "$naming_dir/plain.mp4" "plain-aac96k.mp4"

printf '\n## A source below 96 kbps is not raised\n'
ffmpeg -nostdin -hide_banner -v error -y -i "$source" \
  -f lavfi -i 'anoisesrc=color=pink:sample_rate=24000:duration=3' \
  -map 0:v:0 -map 1:a:0 -c:v copy -c:a libmp3lame -b:a 56k "$naming_dir/low-enc.mp4"
source_kbps=$(( $(stream_field "$naming_dir/low-enc.mp4" a:0 bit_rate) * 98 / 100000 ))
check_default_name "$naming_dir/low-enc.mp4" "low-aac${source_kbps}k-enc.mp4"
low_bitrate="$(stream_field "$naming_dir/low-aac${source_kbps}k-enc.mp4" a:0 bit_rate)"
if (( source_kbps < 60 && low_bitrate > 0 && low_bitrate < 62000 )); then
  printf '✓ AAC bitrate stays near the source (%s kbps -> %s bps)\n' "$source_kbps" "$low_bitrate"
else
  bad "AAC bitrate was raised ($source_kbps kbps -> $low_bitrate bps)"
fi

printf '\n## The measured output bitrate never exceeds the source\n'
make_tone() {
  ffmpeg -nostdin -hide_banner -v error -y -i "$source" \
    -f lavfi -i "sine=frequency=440:sample_rate=$2:duration=3" \
    -map 0:v:0 -map 1:a:0 -c:v copy -c:a libmp3lame -b:a "$1k" -ac "$3" "$TEST_TMP/tone-$1.mp4"
}
make_tone 64 44100 2
rc=0
"$TOOL" "$TEST_TMP/tone-64.mp4" --output "$TEST_TMP/tone-64-out.mp4" >/dev/null 2>&1 || rc=$?
check_eq "$rc" "0" "a 64 kbps source converts"
source_bps="$(stream_field "$TEST_TMP/tone-64.mp4" a:0 bit_rate)"
output_bps="$(stream_field "$TEST_TMP/tone-64-out.mp4" a:0 bit_rate)"
if (( output_bps > 0 && output_bps <= source_bps )); then
  printf '✓ output bitrate does not exceed the source (%s -> %s bps)\n' "$source_bps" "$output_bps"
else
  bad "output bitrate exceeds the source ($source_bps -> $output_bps bps)"
fi
make_tone 8 16000 1
rc=0
exceed_log=$("$TOOL" "$TEST_TMP/tone-8.mp4" --output "$TEST_TMP/tone-8-out.mp4" 2>&1) || rc=$?
check_eq "$rc" "1" "an output the encoder cannot keep below the source is rejected"
check_contains "$exceed_log" "元のMP3を超えました" "the exceeded bitrate is explained"
check_no_file "$TEST_TMP/tone-8-out.mp4" "an exceeding output is not published"

printf '\n## Each audio track is limited by its own source bitrate\n'
ffmpeg -nostdin -hide_banner -v error -y -i "$source" -i "$naming_dir/low-enc.mp4" \
  -map 0:v:0 -map 0:a:0 -map 1:a:0 -c copy "$naming_dir/two-tracks.mp4"
check_default_name "$naming_dir/two-tracks.mp4" "two-tracks-aac96k.mp4"
second_bitrate="$(stream_field "$naming_dir/two-tracks-aac96k.mp4" a:1 bit_rate)"
if (( second_bitrate > 0 && second_bitrate < 62000 )); then
  printf '✓ the lower track is not raised (%s bps)\n' "$second_bitrate"
else
  bad "the lower track was raised ($second_bitrate bps)"
fi

printf '\n## Non-MP3 input is rejected without an output\n'
aac_source="$TEST_TMP/aac-source.mp4"
aac_output="$TEST_TMP/rejected-aac.mp4"
ffmpeg -nostdin -hide_banner -v error -y -i "$source" \
  -map 0:v:0 -map 0:a:0 -c:v copy -c:a aac -b:a 128k "$aac_source"
rc=0
reject_log=$("$TOOL" "$aac_source" --output "$aac_output" 2>&1) || rc=$?
check_eq "$rc" "1" "non-MP3 input is rejected"
check_contains "$reject_log" "すべての音声トラックがMP3ではありません" "codec rejection is explained"
check_no_file "$aac_output" "rejected input leaves no output"

printf '\n## Audio-only MP3 is rejected without creating a video output\n'
audio_only_source="$TEST_TMP/audio-only.mp3"
audio_only_output="$TEST_TMP/audio-only-output.mp4"
ffmpeg -nostdin -hide_banner -v error -y \
  -f lavfi -i 'sine=frequency=440:sample_rate=44100:duration=3' \
  -c:a libmp3lame -b:a 128k "$audio_only_source"
rc=0
audio_only_log=$("$TOOL" "$audio_only_source" --output "$audio_only_output" 2>&1) || rc=$?
check_eq "$rc" "1" "audio-only MP3 is rejected"
check_contains "$audio_only_log" "動画ストリームがありません" "missing video error is explained"
check_no_file "$audio_only_output" "audio-only input leaves no output"


printf '\n## Duration mismatch is rejected and temporary output is removed\n'
mock_probe_bin="$TEST_TMP/mock-probe-bin"
mkdir -p "$mock_probe_bin"
cat > "$mock_probe_bin/ffprobe" <<'PY'
#!/usr/bin/env python3
import json
import os
import subprocess
import sys
from pathlib import Path

result = subprocess.run([os.environ["REAL_FFPROBE"], *sys.argv[1:]], capture_output=True, text=True)
if result.returncode != 0:
    sys.stderr.write(result.stderr)
    raise SystemExit(result.returncode)

data = json.loads(result.stdout)
if os.environ.get("MARK_SOURCE_ATTACHED_PIC") == "1" and Path(sys.argv[-1]).name == "source.mp4":
    for stream in data.get("streams", []):
        if stream.get("codec_type") == "video":
            stream.setdefault("disposition", {})["attached_pic"] = 1
if Path(sys.argv[-1]).name.startswith(".duration-"):
    shift = float(os.environ.get("DURATION_SHIFT", "0.25"))
    for stream in data.get("streams", []):
        if stream.get("duration") not in (None, "N/A"):
            stream["duration"] = str(float(stream["duration"]) + shift)
    duration = data.get("format", {}).get("duration")
    if duration not in (None, "N/A"):
        data["format"]["duration"] = str(float(duration) + shift)
print(json.dumps(data))
PY
chmod +x "$mock_probe_bin/ffprobe"
duration_output="$TEST_TMP/duration-mismatch.mp4"
real_ffprobe="$(command -v ffprobe)"
printf '\n## An attached cover image alone is not treated as video\n'
attached_picture_output="$TEST_TMP/attached-picture-only.mp4"
rc=0
attached_picture_log=$(PATH="$mock_probe_bin:$PATH" REAL_FFPROBE="$real_ffprobe" \
  MARK_SOURCE_ATTACHED_PIC=1 "$TOOL" "$source" --output "$attached_picture_output" 2>&1) || rc=$?
check_eq "$rc" "1" "attached-picture-only input is rejected"
check_contains "$attached_picture_log" "動画ストリームがありません" "attached-picture rejection is explained"
check_no_file "$attached_picture_output" "attached-picture-only input leaves no output"

rc=0
duration_log=$(PATH="$mock_probe_bin:$PATH" REAL_FFPROBE="$real_ffprobe" \
  "$TOOL" "$source" --output "$duration_output" 2>&1) || rc=$?
check_eq "$rc" "1" "duration mismatch returns an error"
check_contains "$duration_log" "durationが変わりました" "duration error is explained"
check_no_file "$duration_output" "duration mismatch is not published"
leftover_count="$(find "$TEST_TMP" -name '.duration-mismatch.*.mp4' -type f | wc -l | tr -d ' ')"
check_eq "$leftover_count" "0" "temporary output is removed after duration failure"

printf '\n## Duration tolerance is 0.01 seconds\n'
for case in "0.005:0:accepted" "0.02:1:rejected"; do
  shift_seconds="${case%%:*}"; rest="${case#*:}"
  rc=0
  PATH="$mock_probe_bin:$PATH" REAL_FFPROBE="$real_ffprobe" DURATION_SHIFT="$shift_seconds" \
    "$TOOL" "$source" --output "$TEST_TMP/duration-shift-$shift_seconds.mp4" >/dev/null 2>&1 || rc=$?
  check_eq "$rc" "${rest%%:*}" "a $shift_seconds second difference is ${rest#*:}"
done

printf '\n## Decode failure is rejected and temporary output is removed\n'
mock_ffmpeg_bin="$TEST_TMP/mock-ffmpeg-bin"
mkdir -p "$mock_ffmpeg_bin"
cat > "$mock_ffmpeg_bin/ffmpeg" <<'PY'
#!/usr/bin/env python3
import os
import subprocess
import sys

args = sys.argv[1:]
is_output = "/.decode-failure." in args[args.index("-i") + 1]
if is_output and any(args[index:index + 2] == ["-f", "null"] for index in range(len(args) - 1)):
    print("injected decode failure", file=sys.stderr)
    raise SystemExit(1)
result = subprocess.run([os.environ["REAL_FFMPEG"], *args])
raise SystemExit(result.returncode)
PY
chmod +x "$mock_ffmpeg_bin/ffmpeg"
decode_output="$TEST_TMP/decode-failure.mp4"
real_ffmpeg="$(command -v ffmpeg)"
rc=0
decode_log=$(PATH="$mock_ffmpeg_bin:$PATH" REAL_FFMPEG="$real_ffmpeg" \
  "$TOOL" "$source" --output "$decode_output" 2>&1) || rc=$?
check_eq "$rc" "1" "decode failure returns an error"
check_contains "$decode_log" "全編デコードできませんでした" "decode error is explained"
check_no_file "$decode_output" "decode failure is not published"
leftover_count="$(find "$TEST_TMP" -name '.decode-failure.*.mp4' -type f | wc -l | tr -d ' ')"
check_eq "$leftover_count" "0" "temporary output is removed after decode failure"

printf '\n## A damaged MP3 source is rejected unless --allow-damaged-audio is given\n'
damaged_dir="$TEST_TMP/damaged"
mkdir -p "$damaged_dir"
ffmpeg -nostdin -hide_banner -v error -y -i "$source" -map 0:a:0 -c copy "$damaged_dir/clean.mp3"
python3 - "$damaged_dir/clean.mp3" "$damaged_dir/bad.mp3" <<'PY'
import sys

data = bytearray(open(sys.argv[1], "rb").read())
frames = []
position = data.index(b"\xff\xfb")
while position != -1 and position + 4 <= len(data):
    frames.append(position)
    position = data.find(b"\xff\xfb", position + 300)
for start in frames[40:43]:
    data[start + 4:start + 21] = b"\xff" * 17
open(sys.argv[2], "wb").write(data)
PY
ffmpeg -nostdin -hide_banner -v error -y -i "$source" -i "$damaged_dir/bad.mp3" \
  -map 0:v:0 -map 1:a:0 -c copy "$damaged_dir/bad.mp4"
ffmpeg -nostdin -hide_banner -v error -y -i "$source" -i "$damaged_dir/bad.mp3" \
  -map 0:v:0 -map 0:a:0 -map 1:a:0 -c copy "$damaged_dir/second-bad.mp4"
cp "$source" "$damaged_dir/good.mp4"

for name in bad second-bad; do
  rc=0
  damaged_log=$("$TOOL" "$damaged_dir/$name.mp4" 2>&1) || rc=$?
  check_eq "$rc" "1" "$name: damaged audio is rejected"
  check_contains "$damaged_log" "壊れた箇所があるため変換しません" "$name: the damage is explained"
  check_contains "$damaged_log" "--allow-damaged-audio" "$name: the error names the option"
done
leftover_count="$(find "$damaged_dir" -name '*aac*' | wc -l | tr -d ' ')"
check_eq "$leftover_count" "0" "rejected damaged input leaves no output"

rc=0
damaged_log=$("$TOOL" --allow-damaged-audio "$damaged_dir/bad.mp4" "$damaged_dir/good.mp4" 2>&1) || rc=$?
check_eq "$rc" "0" "--allow-damaged-audio converts damaged audio"
check_file "$damaged_dir/bad-aac96k.mp4" "the damaged input has an output"
check_contains "$damaged_log" "警告: 元のMP3音声に壊れた箇所があります" "the damage is still warned about"
check_contains "$damaged_log" "🚨 $damaged_dir/bad.mp4" "the summary names the damaged input"
if [[ "$damaged_log" == *"🚨 $damaged_dir/good.mp4"* ]]; then
  bad "an intact input is reported as damaged"
else
  printf '✓ an intact input is not reported as damaged\n'
fi

printf '\n## Multiple inputs: failures do not stop the rest\n'
multi_dir="$TEST_TMP/multi dir"
mkdir -p "$multi_dir/tree"
multi_dir="${multi_dir:A}"
cp "$source" "$multi_dir/a b.mp4"
cp "$source" "$multi_dir/c.mp4"
rc=0
multi_log=$("$TOOL" "$multi_dir/a b.mp4" "$multi_dir/missing.mp4" "$multi_dir/c.mp4" 2>&1) || rc=$?
check_eq "$rc" "1" "a batch with a failure returns 1"
check_file "$multi_dir/a b-aac96k.mp4" "the input before the failure is converted"
check_file "$multi_dir/c-aac96k.mp4" "the input after the failure is converted"
check_contains "$multi_log" "OK=2 / NG=1 / ALL=3" "the summary counts results"
check_contains "$multi_log" "✗ $multi_dir/missing.mp4" "the summary names the failed input"
rm -f "$multi_dir"/*-aac96k.mp4

rc=0
multi_log=$("$TOOL" "$multi_dir/a b.mp4" "$multi_dir/c.mp4" --output "$multi_dir/out.mp4" 2>&1) || rc=$?
check_eq "$rc" "2" "--output with multiple inputs is a usage error"
check_no_file "$multi_dir/out.mp4" "--output with multiple inputs writes nothing"

printf '\n## Interrupting still prints the summary\n'
interrupt_bin="$TEST_TMP/interrupt-bin"
mkdir -p "$interrupt_bin"
cat > "$interrupt_bin/ffmpeg" <<'PY'
#!/usr/bin/env python3
import os
import signal
import sys

if sys.argv[sys.argv.index("-i") + 1].endswith("/c.mp4"):
    os.kill(os.getppid(), signal.SIGINT)
    signal.pause()
os.execv(os.environ["REAL_FFMPEG"], sys.argv)
PY
chmod +x "$interrupt_bin/ffmpeg"
rc=0
interrupt_log=$(PATH="$interrupt_bin:$PATH" REAL_FFMPEG="$real_ffmpeg" \
  "$TOOL" "$multi_dir/a b.mp4" "$multi_dir/c.mp4" 2>&1) || rc=$?
check_eq "$rc" "130" "an interrupted batch returns 130"
check_contains "$interrupt_log" "== サマリ: OK=1 / NG=0 / 未処理=1 / ALL=2" "the summary counts the unprocessed input"
check_no_file "$multi_dir/c-aac96k.mp4" "the interrupted input leaves no output"
rm -f "$multi_dir"/*-aac96k.mp4

printf '\n## No arguments: files come from the clipboard\n'
clip_bin="$TEST_TMP/clip-bin"
mkdir -p "$clip_bin"
print -r -- '#!/bin/sh
printf "%s\n" "${MOCK_CLIPBOARD-}"' > "$clip_bin/pbpaste"
print -r -- '#!/bin/sh
[ -n "${MOCK_FILE_URLS-}" ] || exit 1
printf "%s\n" "$MOCK_FILE_URLS"' > "$clip_bin/osascript"
chmod +x "$clip_bin/pbpaste" "$clip_bin/osascript"
source "$ROOT_DIR/zshlib/_mp3toaac.zsh"

rc=0
clip_log=$(PATH="$clip_bin:$PATH" mp3toaac 2>&1 </dev/null) || rc=$?
check_eq "$rc" "2" "a non-interactive call without arguments is a usage error"

__av1ify_clipboard_mode_available() { return 0 }
run_clip() {
  rc=0
  clip_log=$(PATH="$clip_bin:$PATH" mp3toaac 2>&1 <<< "$1") || rc=$?
}

export MOCK_FILE_URLS="$multi_dir/a b.mp4"$'\n'"$multi_dir/c.mp4"
run_clip n
check_eq "$rc" "130" "declining the confirmation cancels"
check_no_file "$multi_dir/c-aac96k.mp4" "declining converts nothing"
run_clip y
check_eq "$rc" "0" "files copied in Finder are converted"
check_file "$multi_dir/a b-aac96k.mp4" "a copied file with a space in its name is converted"
check_file "$multi_dir/c-aac96k.mp4" "the second copied file is converted"
rm -f "$multi_dir"/*-aac96k.mp4
unset MOCK_FILE_URLS

export MOCK_CLIPBOARD="'$multi_dir/a b.mp4' ${(q)multi_dir}/c.mp4"
run_clip y
check_eq "$rc" "0" "quoted and escaped paths on one line are converted"
check_file "$multi_dir/a b-aac96k.mp4" "the quoted path is converted"
check_file "$multi_dir/c-aac96k.mp4" "the escaped path is converted"

cp "$damaged_dir/bad.mp4" "$multi_dir/bad.mp4"
export MOCK_CLIPBOARD="$multi_dir/bad.mp4"
run_clip y
check_eq "$rc" "1" "a damaged file from the clipboard is rejected without the option"
rc=0
clip_log=$(PATH="$clip_bin:$PATH" mp3toaac --allow-damaged-audio 2>&1 <<< y) || rc=$?
check_eq "$rc" "0" "the option alone still reads the clipboard and is passed on"
check_file "$multi_dir/bad-aac96k.mp4" "the damaged clipboard file is converted with the option"

rc=0
clip_log=$(PATH="$clip_bin:$PATH" mp3toaac --help 2>&1 <<< y) || rc=$?
check_eq "$rc" "0" "--help does not read the clipboard"
check_contains "$clip_log" "usage:" "--help shows the usage"

cp "$source" "$multi_dir/tree/d.mp4"
export MOCK_CLIPBOARD="$multi_dir/tree"
run_clip y
check_eq "$rc" "0" "a copied directory is accepted"
check_file "$multi_dir/tree/d-aac96k.mp4" "videos under a copied directory are converted"

export MOCK_CLIPBOARD=""
run_clip y
check_eq "$rc" "1" "an empty clipboard is an error"
check_contains "$clip_log" "mp3toaac --help" "the error points to the help of mp3toaac"
unset MOCK_CLIPBOARD

if (( FAIL_COUNT > 0 )); then
  printf '✗ mp3toaac-test: %d 件失敗\n' "$FAIL_COUNT" >&2
  exit 1
fi
printf '\nmp3toaac-test: all checks passed\n'
