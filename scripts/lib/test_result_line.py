"""Makefile の run_tests_parallel が、テスト 1 本ごとに出す結果の行 (`[ok] tests/x.sh (3s)`) を読む。

CI のログからこの行を読む道具 (ci_test_shard.py の refresh・ci_scope_miss.py) が import する (行の読み方を 2 つ持たない)。
この行を出すのは並列の腕だけで、直列の腕は出さない。

時刻の前置きの外し方 (各道具の STAMP) と `[並列]` の行の読み方は、ここへ寄せない。2 つの道具は別の形のログを読む:
ci_test_shard.py は生のログ (BOM と色のコードが残る)、ci_scope_miss.py は `gh run view --log-failed` が整えた行。
`[並列]` の行も、前者は行の全体を照合して対象の件数と組の番号を読み、後者は行の頭を照合して結果を報告した件数だけを読む。
"""
import re

# 行の頭に限らない: runner は skip したテスト・落ちたテストの出力を結果の行の後に流すので、
# その出力が改行で終わらないと、次の結果はその続きに出る
LINE = re.compile(r"\[(ok|skip|FAIL)\] (tests/\S+) \((\d+)s\)$")


def parse(line):
    """→ (結果 (ok・skip・FAIL), テスト, 所要の秒の数字の列)。結果の行でなければ None"""
    m = LINE.search(line)
    # 秒は数にせず返す。ここで int() にすると、秒を使わない道具 (ci_scope_miss.py) まで、
    # 数にできない桁数の行 (python 3.11 以降は 4301 桁から ValueError) で落ちる
    return m.groups() if m else None
