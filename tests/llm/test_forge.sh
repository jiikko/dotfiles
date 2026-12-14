#!/usr/bin/env bash
set -euo pipefail
unset CDPATH
exec node --test "$(dirname "$(readlink -f "$0")")/forge.test.mjs"
