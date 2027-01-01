#!/usr/bin/env python3
"""ci_test_shard.py — CI の rest の並列腕を複数の job に分けるとき、テストを所要で釣り合うように組へ振る。

使い方:
  scripts/ci_test_shard.py pick <k>/<n> <所要の一覧>   標準入力のテスト (1 行 1 本) を n 組に振り、k 組目を長い順に出す
                                                       (Makefile の test_shard_filter が TEST_SHARD=k/n のときに呼ぶ)
  scripts/ci_test_shard.py refresh [<run の ID>…]      CI のログから所要の一覧 (tests/ci_test_seconds.tsv) を作り直す
                                                       (ID を省くと、master で最後に成功した Tests の 5 本。gh が要る)

いつ作り直すか: rest・rest2・rest3 の job の所要が、直近 5 本の run の中央で 2 分以上ずれてきたとき。所要は次の 1 行で並ぶ:
  gh run list -w tests.yml -b master -s success -L 5 --json databaseId -q '.[].databaseId' | xargs -n1 gh run view | grep '(rest'
1 本の run では決めない (runner の速さの差だけで、釣り合った 3 job でも 4 割ほどの run で 2 分以上ずれる)。一覧を作り直す前の run は数えない。
job のログの [組 k/n] の行に、見込みと、一覧に無いテストの本数が出る。作り直さなくてもテストは抜けない (一覧に無いテストは
中央の値で振る)。作り直したら一覧を commit する。
組の数を変えるとき: tests.yml の matrix と一緒に、一覧の @ の行も 1〜n に揃える (足す組には、2 組目と同じ秒を書く)。refresh は組の数を
変えない。新しい組の数で成功した run ができてから、その ID を渡して打つ (省くと、組の数が違う前の run も読んで落ちる)。

所要の一覧の形 (<秒><TAB><名前>。# で始まる行は注釈):
  12<TAB>tests/bin/test_x.sh   そのテストの所要
  430<TAB>@1                   1 組目の job が、並列腕の外で使う時間 (job の準備・直列腕・bats)。組の数だけ要る
どの job も同じ checkout から同じ答えを計算するので、組は重ならず、欠けない。手元の並列度 (NPROC) では答えを変えない。

終了コード: 0 = 出せた・書けた / 1 = 振れない (テストか組が 0 件・一覧を読めない・@ の行が組の数と合わない)・CI のログを読めない / 2 = 使い方の誤り
環境変数 (テスト用): CI_TEST_SHARD_GH = gh の代わりに起こすコマンド
"""
import collections
import datetime
import json
import os
import re
import statistics
import subprocess
import sys

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "lib"))
import test_result_line  # noqa: E402

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SECONDS_FILE = "tests/ci_test_seconds.tsv"
RUNS = 5
SLOTS = 3  # CI の runner のコア数。Makefile の NPROC がこの数で並べる (refresh がログの並列度と突き合わせる)
FLOOR = 0.5  # ログの所要は秒で切り捨てなので、0 秒のテストも 0.5 秒と数える (0 のままだと、全部が 1 つの組に集まる)
ROW = re.compile(r"(\d+(?:\.\d+)?)\t(@[1-9]|[^@\s]\S*)")
STAMP = re.compile(r"^\ufeff?\S+Z |\x1b\[[0-9;]*m")
TOTAL = re.compile(r"\[並列\] 対象 (\d+) 件 / 結果を報告 \d+ 件 \(並列度 (\d+)、組 ([1-9])/([1-9])\)")


class Fail(Exception):
    pass


def read_seconds(path):
    """→ ({組の番号: 並列腕の外の秒}, {テスト: 秒})"""
    fixed, sec = {}, {}
    try:
        with open(path, encoding="utf-8") as f:
            lines = f.read().split("\n")
    except (OSError, UnicodeDecodeError) as e:
        raise Fail("所要の一覧を読めない: %s" % e) from e
    for n, line in enumerate(lines, 1):
        if not line or line.startswith("#"):
            continue
        m = ROW.fullmatch(line)
        if not m:
            raise Fail("%s:%d: <秒><TAB><名前> の形ではない: %r" % (path, n, line))
        if m[2].startswith("@"):
            fixed[int(m[2][1:])] = float(m[1])
        else:
            sec[m[2]] = float(m[1])
    if not sec:
        raise Fail("所要の一覧にテストが 1 本も無い: %s" % path)
    return fixed, sec


def assign(tests, fixed, sec):
    """tests を fixed の組に振る。長い順に、終わりがいちばん早い組へ入れる。→ (組ごとのテスト, 組ごとの見込みの秒)"""
    unknown = statistics.median(sec.values())
    weight = {t: max(sec.get(t, unknown), FLOOR) for t in tests}
    ends = [fixed[k] for k in sorted(fixed)]
    bins = [[] for _ in ends]
    for t in sorted(weight, key=lambda t: (-weight[t], t)):
        k = ends.index(min(ends))
        ends[k] += weight[t] / SLOTS
        bins[k].append(t)
    return bins, ends


def pick(shard, path, tests):
    """→ (k 組目のテスト, 振り分けの説明)"""
    m = re.fullmatch(r"([1-9])/([1-9])", shard)
    if not m:
        raise Fail("TEST_SHARD は k/n (1 桁の数) で渡す: %r" % shard)
    k, n = int(m[1]), int(m[2])
    if not tests:
        raise Fail("振るテストが 0 件")
    fixed, sec = read_seconds(path)
    if sorted(fixed) != list(range(1, n + 1)):
        raise Fail("%s の @ の行が 1〜%d と合わない (今: %s)。組の数を変えたら @ の行も揃える (--help の「組の数を変えるとき」)" % (
            path, n, " ".join("@%d" % key for key in sorted(fixed)) or "無し"))
    bins, ends = assign(tests, fixed, sec)
    if k > n or not bins[k - 1]:
        raise Fail("TEST_SHARD=%s の組が 0 件 (組の番号が組の数を超えているか、並列腕の外の時間が長すぎて 1 本も振れない)" % shard)
    return bins[k - 1], "[組 %s] %d 本のうち %d 本。job の所要の見込み %.1f 分。所要の一覧に無いテスト %d 本" % (
        shard, len(tests), len(bins[k - 1]), ends[k - 1] / 60, sum(t not in sec for t in tests))


def gh(*args):
    try:
        r = subprocess.run([os.environ.get("CI_TEST_SHARD_GH") or "gh", *args], cwd=ROOT, stdin=subprocess.DEVNULL, capture_output=True)
    except OSError as e:
        raise Fail("gh を起こせない: %s" % e) from e
    if r.returncode != 0:
        raise Fail("gh %s が rc=%d: %s" % (" ".join(args[:2]), r.returncode, r.stderr.decode("utf-8", "replace").strip()[:300]))
    return r.stdout.decode("utf-8", "replace")


def read_log(log, name):
    """job のログ → (組の番号, 組の数, {テスト: 秒})。組に分けていない job なら None"""
    lines = [STAMP.sub("", line).rstrip("\r") for line in log.split("\n")]
    totals = [m for m in map(TOTAL.fullmatch, lines) if m]
    if not totals:
        return None
    count, slots, k, n = map(int, totals[0].groups())
    results = [r for r in map(test_result_line.parse, lines) if r and r[0] in ("ok", "skip")]
    sec = {test: int(took) for _, test, took in results}
    if len(totals) != 1 or not len(results) == len(sec) == count:
        raise Fail("%s のログの結果の行は %d 行 (テスト %d 本) で、[並列] の行 (%d 行) の %d 件と合わない" % (
            name, len(results), len(sec), len(totals), count))
    if slots != SLOTS:
        raise Fail("%s の並列度は %d。%s の SLOTS (%d) を合わせてから打ち直す" % (name, slots, os.path.basename(__file__), SLOTS))
    return k, n, sec


def job_seconds(job):
    start, end = (datetime.datetime.strptime(job[key], "%Y-%m-%dT%H:%M:%SZ") for key in ("started_at", "completed_at"))
    return (end - start).total_seconds()


def read_run(run):
    """→ (組の数, {組の番号: 並列腕の外の秒}, {テスト: 秒})"""
    shards, fixed, sec = set(), {}, {}
    for job in json.loads(gh("api", "repos/{owner}/{repo}/actions/runs/%s/jobs?filter=latest&per_page=100" % run))["jobs"]:
        if job["conclusion"] != "success":
            raise Fail("run %s の %s は %s。全部の job が成功した run を渡す" % (run, job["name"], job["conclusion"]))
        log = gh("api", "--allow-escape-sequences", "repos/{owner}/{repo}/actions/jobs/%d/logs" % job["id"])
        got = read_log(log, "run %s の %s" % (run, job["name"]))
        if got:
            k, n, took = got
            shards.add(n)
            fixed[k] = max(job_seconds(job) - sum(took.values()) / SLOTS, 0)
            sec.update(took)
    if len(shards) != 1 or sorted(fixed) != list(range(1, max(shards) + 1)):
        raise Fail("run %s の組が揃っていない: 組の数 %s・番号 %s" % (run, sorted(shards), sorted(fixed)))
    return shards.pop(), fixed, sec


def medians(maps):
    values = collections.defaultdict(list)
    for m in maps:
        for key, v in m.items():
            values[key].append(v)
    return {key: statistics.median(v) for key, v in values.items()}


def refresh(runs):
    """→ (読んだ run, {組の番号: 並列腕の外の秒}, {テスト: 秒})"""
    shards = len(read_seconds(os.path.join(ROOT, SECONDS_FILE))[0])
    if not runs:
        rows = json.loads(gh("run", "list", "--workflow", "Tests", "--branch", "master", "--status", "success",
                             "--limit", str(RUNS), "--json", "databaseId"))
        runs = [str(r["databaseId"]) for r in rows]
    if not runs:
        raise Fail("成功した Tests の run が 1 本も無い")
    got = []
    for r in runs:
        n, fixed, sec = read_run(r)
        if n != shards:
            raise Fail("run %s は %d 組で、今の一覧の %d 組と違う。同じ組の数で成功した run の ID だけを渡す" % (r, n, shards))
        got.append((fixed, sec))
    return runs, medians(f for f, _ in got), medians(s for _, s in got)


def write_seconds(path, source, fixed, sec):
    with open(path, "w", encoding="utf-8") as f:
        f.write("# CI の rest の並列腕のテストの所要 (秒)。scripts/ci_test_shard.py refresh が作る。手で直すのは、組の数を変えるときの @ の行だけ (--help)\n")
        f.write("# 出典: %s\n" % source)
        for k in sorted(fixed):
            f.write("%d\t@%d\n" % (round(fixed[k]), k))
        for t in sorted(sec):
            f.write("%g\t%s\n" % (sec[t], t))


def main(argv):
    if argv[:1] in (["-h"], ["--help"]):
        print(__doc__.strip())
        return 0
    try:
        if len(argv) == 3 and argv[0] == "pick":
            picked, note = pick(argv[1], argv[2], [t for t in sys.stdin.read().split("\n") if t])
            print(note, file=sys.stderr)
            print("\n".join(picked))
            return 0
        if argv[:1] == ["refresh"] and all(re.fullmatch(r"\d+", a) for a in argv[1:]):
            runs, fixed, sec = refresh(argv[1:])
            sec = {t: s for t, s in sec.items() if os.path.exists(os.path.join(ROOT, t))}
            _, ends = assign(sec, fixed, sec)
            write_seconds(os.path.join(ROOT, SECONDS_FILE), "Tests の run %s の中央の値" % " ".join(runs), fixed, sec)
            print("%s: run %d 本から %d 本のテストの所要を書いた" % (SECONDS_FILE, len(runs), len(sec)))
            print("この一覧で振ったときの job の所要の見込み: " + " / ".join("%d 組目 %.1f 分" % (k, e / 60) for k, e in enumerate(ends, 1)))
            return 0
    except Fail as e:
        print("✗ %s" % e, file=sys.stderr)
        return 1
    print("usage: scripts/ci_test_shard.py pick <k>/<n> <所要の一覧> | refresh [<run の ID>…] (--help で説明)", file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
