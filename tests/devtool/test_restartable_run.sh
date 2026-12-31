#!/bin/bash
#
# devtool/bin/restartable-run の self-test。偽の go (go install で偽の restartable を置く) と偽の restartable (引数を記録する) で、
#   - 印が無い・違うバージョンなら go install して印を書き、同じなら go install しない
#   - go が無い・go install が落ちたら restartable を起こさずに rc 1
#   - 残りの引数を数・順序・区切りを変えずに restartable へ渡す (先頭の -- は外す)
#   - --bin-dir が無ければ rc 2
# を確かめる。各 app の bin/dev-fg-loop の配線は各 app の自己テストが見る。
set -uo pipefail
unset CDPATH  # export された CDPATH の下では、相対パスの cd が解決先を stdout に出し $(cd … && pwd) を壊す

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
TOOL="$ROOT_DIR/devtool/bin/restartable-run"
[ -x "$TOOL" ] || { echo "NG: devtool/bin/restartable-run が無い"; exit 1; }
VERSION="$(sed -n 's/^readonly RESTARTABLE_VERSION="\(.*\)"$/\1/p' "$TOOL")"
[ -n "$VERSION" ] || { echo "NG: RESTARTABLE_VERSION を読めない"; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
fails=0
ok() { echo "  ok   - $1"; }
ng() { echo "  NG   - $1"; fails=$((fails + 1)); }

mkdir -p "$work/fakebin"
cat > "$work/fakebin/go" <<'FAKE'
#!/bin/bash
if [ "${1:-} ${2:-}" = "version -m" ]; then
  built_version=$(sed -n 's/^version=//p' "$3")
  printf '\tmod\t%s\t%s\n' "${FAKE_GO_BUILT_MODULE:-github.com/jiikko/dotfiles/src/restartable}" "$built_version"
  exit 0
fi
printf 'GOBIN=%s arg=%s\n' "${GOBIN:-}" "$*" >> "$FAKE_GO_LOG"
[ "${FAKE_GO_RC:-0}" -eq 0 ] || exit "$FAKE_GO_RC"
{
  printf '#!/bin/bash\nversion=%q\n' "${FAKE_GO_BUILT_VERSION:-${2##*@}}"
  cat <<'R'
printf 'ARGC=%s\n' "$#" >> "$FAKE_RUN_LOG"
printf 'ARG=%s\n' "$@" >> "$FAKE_RUN_LOG"
printf '%s:%s\n' "$version" "${1:-}" >> "$FAKE_VERSION_LOG"
R
} > "$GOBIN/restartable"
chmod +x "$GOBIN/restartable"
if [ -n "${FAKE_GO_READY:-}" ]; then
  printf 'ready\n' > "$FAKE_GO_READY"
  read -r release < "$FAKE_GO_RELEASE"
  [ "$release" = run ] || exit 1
fi
exit "${FAKE_GO_FINISH_RC:-0}"
FAKE
chmod +x "$work/fakebin/go"
export FAKE_GO_LOG="$work/go.log" FAKE_RUN_LOG="$work/run.log" FAKE_VERSION_LOG="$work/version.log"
bin="$work/bin"
go_calls() { [ -f "$FAKE_GO_LOG" ] && wc -l < "$FAKE_GO_LOG" | tr -d ' ' || echo 0; }

echo "[test-restartable-run]"
PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" -- --build 'make x' -- run 'a b' > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 0 ] && [ "$(go_calls)" = 1 ] && grep -qxF "GOBIN=$bin arg=install github.com/jiikko/dotfiles/src/restartable@$VERSION" "$FAKE_GO_LOG" \
  && [ "$(cat "$bin/restartable.version")" = "$VERSION" ]; then
  ok "印が無ければ決めたバージョンを go install して印を書く"
else ng "初回の install (rc=$rc): $(cat "$work/out") / go: $(cat "$FAKE_GO_LOG" 2>/dev/null)"; fi
if [ "$(printf 'ARGC=5\nARG=--build\nARG=make x\nARG=--\nARG=run\nARG=a b')" = "$(cat "$FAKE_RUN_LOG")" ]; then
  ok "先頭の -- を外し、残りの引数を数・順序・区切りを変えずに渡す"
else ng "restartable に渡った引数: $(cat "$FAKE_RUN_LOG")"; fi

rm -f "$FAKE_GO_LOG" "$FAKE_RUN_LOG"
PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" status > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 0 ] && [ "$(go_calls)" = 0 ] && grep -qxF 'ARG=status' "$FAKE_RUN_LOG"; then ok "同じバージョンの印なら go install しない"
else ng "2 回目 (rc=$rc, go=$(go_calls)): $(cat "$work/out")"; fi

rm -f "$FAKE_GO_LOG" "$FAKE_RUN_LOG"
printf 'old\n' > "$bin/restartable.version"
PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" status > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 0 ] && [ "$(go_calls)" = 1 ] && [ "$(cat "$bin/restartable.version")" = "$VERSION" ]; then ok "印のバージョンが違えば go install し直す"
else ng "印の違い (rc=$rc, go=$(go_calls))"; fi

rm -f "$FAKE_GO_LOG" "$FAKE_RUN_LOG"
printf 'old\n' > "$bin/restartable.version"
# /usr/bin と /bin だけの PATH に go が無いことを先に確かめる (在ると、この検査は go のある経路を通って緑になる)
if PATH=/usr/bin:/bin command -v go >/dev/null 2>&1; then ng "前提: /usr/bin か /bin に go がある (go が無い経路を作れない)"; fi
PATH=/usr/bin:/bin "$TOOL" --bin-dir "$bin" status > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 1 ] && grep -qF 'Go をインストールしてから' "$work/out" && [ ! -f "$FAKE_RUN_LOG" ]; then ok "go が無ければ restartable を起こさずに rc 1"
else ng "go が無いとき (rc=$rc): $(cat "$work/out")"; fi

rm -f "$FAKE_GO_LOG" "$FAKE_RUN_LOG" "$bin/restartable"
printf 'old\n' > "$bin/restartable.version"
FAKE_GO_RC=1 PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" status > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 1 ] && [ ! -f "$FAKE_RUN_LOG" ] && [ "$(cat "$bin/restartable.version")" = old ]; then ok "go install が落ちたら起こさず、印も書き換えない"
else ng "go install の失敗 (rc=$rc): $(cat "$work/out")"; fi

"$TOOL" status > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 2 ]; then ok "--bin-dir が無ければ rc 2"; else ng "--bin-dir 無しで rc=$rc"; fi

pinned_version="v0.0.0-20260106070809-112233abcdef"
other_version="v1.2.3"
failed_version="v1.2.4"
cache="$bin/restartable-versions"
rm -f "$FAKE_GO_LOG" "$FAKE_VERSION_LOG"
PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" -- status > "$work/out" 2>&1
go_before=$(go_calls)
PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" --version "$pinned_version" -- pinned-first > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 0 ] && [ "$(go_calls)" -eq "$((go_before + 1))" ] \
  && grep -qxF "$pinned_version:pinned-first" "$FAKE_VERSION_LOG" \
  && [ "$(cat "$cache/$pinned_version/restartable.version")" = "$pinned_version" ] \
  && [ "$(cat "$bin/restartable.version")" = "$VERSION" ]; then
  ok "--version のキャッシュは既定の版と分かれる"
else ng "--version の初回 install (rc=$rc): $(cat "$work/out")"; fi

go_before=$(go_calls)
PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" --version "$pinned_version" -- pinned-again > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 0 ] && [ "$(go_calls)" -eq "$go_before" ] && grep -qxF "$pinned_version:pinned-again" "$FAKE_VERSION_LOG"; then
  ok "同じ固定版のキャッシュで status/restart 相当の引数も実行する"
else ng "固定版のキャッシュ再利用 (rc=$rc): $(cat "$work/out")"; fi

FAKE_GO_FINISH_RC=1 PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" --version "$failed_version" -- aborted > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 1 ] && [ ! -e "$cache/$failed_version/restartable" ] && [ ! -e "$cache/$failed_version/restartable.version" ] \
  && ! grep -qxF "$failed_version:aborted" "$FAKE_VERSION_LOG"; then
  PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" --version "$pinned_version" -- rollback > "$work/out" 2>&1
  if grep -qxF "$pinned_version:rollback" "$FAKE_VERSION_LOG"; then ok "固定版の失敗は完成品も印も出さず、前の版に戻せる"
  else ng "前の固定版へ戻せない"; fi
else ng "固定版失敗時に未完成品を公開した (rc=$rc): $(cat "$work/out")"; fi

go_before=$(go_calls)
PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" --version latest -- no-install > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 2 ] && [ "$(go_calls)" -eq "$go_before" ]; then ok "動く版指定は go を呼ぶ前に拒否する"
else ng "固定されていない版 (rc=$rc): $(cat "$work/out")"; fi

preview="v1.2.3-pre.1"
PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" --version "$preview" -- pinned-prerelease > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 0 ] && grep -qxF "$preview:pinned-prerelease" "$FAKE_VERSION_LOG"; then
  ok "完全指定のプレリリース版が実行ファイルの版と合えば受理する"
else ng "完全指定のプレリリース版 (rc=$rc): $(cat "$work/out")"; fi

upper="v1.2.3-PRE.1"
PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" --version "$upper" -- upper > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 0 ] && grep -qxF "$upper:upper" "$FAKE_VERSION_LOG" \
  && [ "$(cat "$cache/$preview/restartable.version")" = "$preview" ] \
  && [ -f "$cache/v1.2.3-!P!R!E.1/restartable" ]; then ok "大文字だけ異なる指定を別の場所に保存する"
else ng "大文字の保存先 (rc=$rc): $(cat "$work/out")"; fi

mkdir -p "$work/broken/restartable" || exit 1
printf '%s\n' "$VERSION" > "$work/broken/restartable.version"
go_before=$(go_calls)
PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$work/broken" -- broken > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 1 ] && [ "$(go_calls)" -eq "$go_before" ]; then ok "実行ファイルがディレクトリならインストールせず終了する"
else ng "壊れた保存先 (rc=$rc)"; fi

wrong_version="v1.2.6"
FAKE_GO_BUILT_VERSION="$preview" PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" --version "$wrong_version" -- wrong-module-version > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 1 ] && [ ! -e "$cache/$wrong_version/restartable" ] && [ ! -e "$cache/$wrong_version/restartable.version" ] \
  && ! grep -qxF "$preview:wrong-module-version" "$FAKE_VERSION_LOG"; then
  ok "完成品の実際の版が違えば印を書かず起動もしない"
else ng "完成品の版が違うのに続行した (rc=$rc): $(cat "$work/out")"; fi

expected_version="v1.2.7"
FAKE_GO_BUILT_MODULE=example.test/other-module PATH="$work/fakebin:$PATH" \
  "$TOOL" --bin-dir "$bin" --version "$expected_version" -- wrong-module-name > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 1 ] && [ ! -e "$cache/$expected_version/restartable" ] && [ ! -e "$cache/$expected_version/restartable.version" ] \
  && ! grep -qxF "$expected_version:wrong-module-name" "$FAKE_VERSION_LOG"; then
  ok "版が合っていてもGo moduleが違えば印を書かず起動もしない"
else ng "完成品のGo moduleが違うのに続行した (rc=$rc): $(cat "$work/out")"; fi

broken_version="v1.2.5"
mkdir -p "$cache/$broken_version/restartable.version" || exit 1
go_before=$(go_calls)
PATH="$work/fakebin:$PATH" "$TOOL" --bin-dir "$bin" --version "$broken_version" -- broken-marker > "$work/out" 2>&1; rc=$?
if [ "$rc" -eq 1 ] && [ "$(go_calls)" -eq "$go_before" ] && [ ! -e "$cache/$broken_version/restartable" ] \
  && ! grep -qxF "$broken_version:broken-marker" "$FAKE_VERSION_LOG"; then
  ok "固定版の印の位置がディレクトリなら入れ直しも起動もしない"
else ng "固定版の印がディレクトリなのに続行した (rc=$rc): $(cat "$work/out")"; fi

# 別版を準備中に、以前の固定版を起動し同じ別版のもう一つのインストールを完了させる。
# shellcheck source=bin/lib/runtimeout.sh
. "$ROOT_DIR/bin/lib/runtimeout.sh"
runtimeout_resolve "$ROOT_DIR" || exit 1
ready="$work/install-ready"
release="$work/install-release"
mkfifo "$ready" "$release" || exit 1
FAKE_GO_READY="$ready" FAKE_GO_RELEASE="$release" PATH="$work/fakebin:$PATH" \
  "$RUNTIMEOUT" 20 "$TOOL" --bin-dir "$bin" --version "$other_version" -- concurrent-first > "$work/first" 2>&1 &
first=$!
if [ "$("$RUNTIMEOUT" 5 /usr/bin/head -1 "$ready")" = ready ] && [ ! -e "$cache/$other_version/restartable" ]; then
  PATH="$work/fakebin:$PATH" "$RUNTIMEOUT" 5 "$TOOL" --bin-dir "$bin" --version "$pinned_version" -- during-install > "$work/previous" 2>&1; previous_rc=$?
  PATH="$work/fakebin:$PATH" "$RUNTIMEOUT" 5 "$TOOL" --bin-dir "$bin" --version "$other_version" -- concurrent-second > "$work/second" 2>&1; second_rc=$?
  "$RUNTIMEOUT" 5 /bin/bash -c 'printf "run\n" > "$1"' test "$release"; release_rc=$?
  wait "$first"; first_rc=$?
  if [ "$previous_rc:$second_rc:$release_rc:$first_rc" = "0:0:0:0" ] \
    && grep -qxF "$pinned_version:during-install" "$FAKE_VERSION_LOG" \
    && grep -qxF "$other_version:concurrent-first" "$FAKE_VERSION_LOG" \
    && grep -qxF "$other_version:concurrent-second" "$FAKE_VERSION_LOG" \
    && [ "$(cat "$cache/$other_version/restartable.version")" = "$other_version" ]; then
    ok "準備中の版を公開せず、並行する同じ固定版・別の固定版とも正しい実行ファイルを使う"
  else ng "固定版の並行実行: $previous_rc:$second_rc:$release_rc:$first_rc"; fi
else
  "$RUNTIMEOUT" 5 /bin/bash -c 'printf "run\n" > "$1"' test "$release" || true
  wait "$first" || true
  ng "並行インストールを隔離して待てないか、準備中の版を公開した"
fi

[ "$fails" -eq 0 ] || { echo "[test-restartable-run] $fails 件 NG"; exit 1; }
echo "[test-restartable-run] すべて ok"
