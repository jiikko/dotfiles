#!/usr/bin/env bash
# 一時のテスト: 検査が手元のキャッシュへ書いたとき、CI の出力に path が出るかを確かめる (確かめたら消す)
set -euo pipefail
[ "${GITHUB_ACTIONS:-}" = true ] || { echo "skipped: CI の外では書かない"; exit 77; }
echo new > "$HOME/.cache/outside-files-probe-new"
echo 2 > "$HOME/.cache/outside-files-probe-existing"
