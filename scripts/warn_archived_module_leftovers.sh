#!/usr/bin/env bash
# warn_archived_module_leftovers.sh — src/archive/ へ移した module の元の dir (src/<name>/) が残っていたら知らせる (setup.sh から呼ぶ)。
#
# なぜ残るか: launcher (bin/lib/go_autobuild.zsh) が src/<name>/ に置いたバイナリと .autobuild.* は git の管理外で、
# module を src/archive/ へ移す commit を pull しても消えない。元の dir は成果物だけを持って残り、git status に出続ける。
#
# 読むだけで、消さない。残りが成果物だけかは名前からは決められず (利用者の置いたファイルも混ざりうる)、
# 消す操作は戻せないので、中身を並べて人に決めてもらう。
#
# 使い方: scripts/warn_archived_module_leftovers.sh <repo の root>
# 出力 (stdout): 残っている dir ごとに「WARN: <dir> に … (中身 N 件: …)。… rm -r <dir>」を 1 行。残りが無ければ何も出さない
#   残りと数えるもの: src/archive/<name>/go.mod が在り、src/<name>/ が dir で、そこに go.mod が無い
#   (go.mod が在るなら、戻したか同じ名前で作り直した module なので数えない)
# 終了コード: 0 = 調べた (残りの有無は出力で読む) / 2 = 使い方の誤り (root を渡していない・root に src/ が無い)
set -euo pipefail

usage() { sed -n '2,/^set -euo pipefail$/p' "$0" | sed -e '$d' -e 's/^# \{0,1\}//'; }

case "${1-}" in
-h | --help)
	usage
	exit 0
	;;
esac
if [ "$#" -ne 1 ] || [ ! -d "$1/src" ]; then
	echo "✗ repo の root を 1 つ渡す (src/ のある dir)。使い方は --help" >&2
	exit 2
fi
root=${1%/}

# 中身の名前を並べる上限 (成果物は 4〜5 個。それより多い dir は、件数を見て人が中を見る)
max_names=8

for mod in "$root"/src/archive/*/; do
	[ -f "${mod}go.mod" ] || continue
	name=${mod%/}
	name=${name##*/}
	old="$root/src/$name"
	if [ ! -d "$old" ] || [ -e "$old/go.mod" ]; then
		continue
	fi
	names="" n=0
	for f in "$old"/* "$old"/.[!.]* "$old"/..?*; do
		if [ ! -e "$f" ] && [ ! -L "$f" ]; then
			continue # 当たらなかった glob はパターンのまま残る
		fi
		n=$((n + 1))
		if [ "$n" -le "$max_names" ]; then
			names="$names ${f##*/}"
		fi
	done
	if [ "$n" -gt "$max_names" ]; then
		names="$names …"
	fi
	printf 'WARN: %s に、src/archive/ へ移した module の元の dir が残っている (中身 %d 件:%s)。launcher の成果物 (バイナリと .autobuild.*) だけなら消す: rm -r %q\n' \
		"$old" "$n" "$names" "$old"
done
