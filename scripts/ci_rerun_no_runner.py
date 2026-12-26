#!/usr/bin/env python3
"""ci_rerun_no_runner.py — GitHub の runner が付かずに始まらなかった job だけで赤い run を、起動し直す。

人が打つ入口は bin/ci-log (`-w`・`-r`・run の ID)。3 つとも、判定と起動し直しにこれを使う。

使い方 (環境変数が要る。終わりの「環境変数」を見る):
  scripts/ci_rerun_no_runner.py <run の ID>…           全部の run の結末が出るまで間隔を空けて読み、当てはまる run を起動し直す
  scripts/ci_rerun_no_runner.py --once <run の ID> <回>  その回で赤く終わった run を 1 回だけ判定し、当てはまれば起動し直す
  scripts/ci_rerun_no_runner.py --explain <run の ID>  起動し直さずに、成功していない job の理由を出す

起動し直すのは、次の 3 つが全部成り立つ run だけ:
  - 成功していない job が、どれも 1 step も始まっておらず、GitHub の記録が「not acquired by Runner」
  - 同じ workflow・同じブランチの、後から作られた run が無い (飛ばされて終わった run は数えない)。あるときに起動し直すと、走っている後の run が取り消される
    (workflow とブランチの組で concurrency と cancel-in-progress を指定した repo)
  - run を起動した回数が CI_LOG_RERUN_MAX より少ない

ほかの人が push した run も対象にする。始まらなかった job を起動するだけで、後の run の結果を消さない。
結末を待つ間は、run の本数に比例して読む間隔を空ける (何本渡しても、GitHub の API を読む頻度は 1 本のときと同じ)。

限界:
  - 後の run が無いことを確かめてから起動し直すまでの間 (数秒) に push が来ると、その run を取り消す (来たばかりの run が、GitHub の一覧に
    まだ載っていないときも)。後の run が cancelled で残っていたら `gh run rerun <その run の ID>` で戻す
  - concurrency の組に workflow の名前もブランチも入れていない repo では、別の workflow・別のブランチの run を取り消すことがある
  - workflow のファイルの名前を変えると、GitHub は別の workflow の ID を付ける。変える前の run を起動し直すと、変えた後の走っている run を
    取り消すことがある (concurrency の組は workflow の `name:` で決まり、ここでは ID で探す)
  - Dependabot のように GitHub が起こす run は、1 つの workflow の ID を別々の対象が共有する。どれと取り消し合うかが分からないので、
    別の対象の run でも、後の run があれば起動し直さない
  - 同じブランチの前の run を誰かが起動し直して、まだ走っている間に、後の run を起動し直すと、前の run が取り消される
  - runner が付いた後に落ちた job (runner との通信が切れたなど) は起動し直さない。テストがメモリを使い切って runner ごと落ちた形と見分けられない

出力:
  ID だけ・--explain: 結末か理由を stdout に、途中の経過を stderr に出す
  --once: 次に結論を読む回 (attempt) の番号を stdout に、したことか、しなかった理由を stderr に出す
    (GitHub が渡した回より古い記録を返したときは、その古い回の番号になる。間を空けて打ち直す)

終了コード:
  0  ID だけ: 赤い run が残っていない / --once: 起動し直したか、渡した回がもう今の赤ではない (stdout の回を待つ) / --explain: 理由を出した
  3  runner とは別の理由で落ちた job がある / --explain: 始まってから落ちた job がある (理由はログに在る)
  6  CI_LOG_RERUN_MAX 回起動しても runner が付かない / ID だけ: CI_LOG_WAIT_TIMEOUT 秒待っても結末が出ない run がある
     (上限は run ごとに数え、起動し直したら数え直す。ほかの人が起動し直したときも。打ち直せば続きから待つ)
  7  後の run があるので起動し直さない / ID だけ: 取り消された run がある
  1  gh の失敗が続いて判定できない (赤とも緑とも言わない)
  2  引数・環境変数の誤り
  ID が複数で結末が分かれたら、1・3・6・7 の順で先に当たるもの
環境変数 (9 桁までの整数。どれも要る。bin/ci-log から打てば、ci-log が渡す): CI_LOG_RERUN_MAX (0 なら起動し直さない)・CI_LOG_WAIT_INTERVAL・
  CI_LOG_WAIT_TIMEOUT・CI_LOG_WAIT_GH_RETRIES・CI_LOG_WAIT_GH_TIMEOUT。意味と、ci-log で指定しないときの値は `bin/ci-log --help`
"""
import functools
import json
import os
import re
import subprocess
import sys
import time
from urllib.parse import quote

sys.dont_write_bytecode = True
NO_RUNNER = "not acquired by Runner"
HEALED, OTHER, SPENT, LEFT = 0, 3, 6, 7
OK_JOBS = ("success", "skipped", "neutral")


class Fail(Exception):
    """gh の失敗か、読めない答え。赤とも緑とも言えない。"""


class Usage(Exception):
    pass


def setting(name):
    value = os.environ.get(name, "")
    if not re.fullmatch("[0-9]{1,9}", value):
        raise Usage("%s は 9 桁までの整数で指定する (指定: %s)" % (name, value or "なし。bin/ci-log から打てば、ci-log が渡す"))
    return int(value)


def say(text):
    print("ci-log: " + text, file=sys.stderr, flush=True)


def shaped(read):
    """GitHub の答えに要る欄が無ければ、欠けたまま判定せずに Fail にする。"""
    @functools.wraps(read)
    def checked(self, arg):
        try:
            return read(self, arg)
        except (KeyError, TypeError) as e:
            raise Fail("GitHub の答えの形が違う (%s: %s)" % (type(e).__name__, e)) from e
    return checked


class GitHub:
    def __init__(self, timeout):
        self.timeout = timeout

    def gh(self, *args):
        name = "gh " + " ".join(args[:2])
        try:
            r = subprocess.run(["gh", *args], stdin=subprocess.DEVNULL, capture_output=True, timeout=self.timeout)
        except subprocess.TimeoutExpired as e:
            raise Fail("%s が %d 秒で終わらない" % (name, self.timeout)) from e
        except OSError as e:
            raise Fail("gh を起こせない: %s" % e) from e
        if r.returncode:
            why = r.stderr.decode("utf-8", "replace").strip().splitlines()
            raise Fail("%s が rc=%d: %s" % (name, r.returncode, why[-1] if why else "理由が出ていない"))
        return r.stdout.decode("utf-8", "replace")

    def api(self, path):
        try:
            return json.loads(self.gh("api", "repos/{owner}/{repo}/" + path))
        except ValueError as e:
            raise Fail("%s の答えを読めない" % path) from e

    @shaped
    def run(self, run_id):
        got = self.api("actions/runs/%s" % run_id)
        run = {k: got[k] for k in ("id", "name", "workflow_id", "head_branch", "head_sha", "event", "run_number", "run_attempt", "status", "conclusion")}
        if run["status"] == "completed" and not run["conclusion"]:
            raise Fail("run は終わったのに、結論が空")
        return run

    @shaped
    def unsuccessful_jobs(self, run):
        """run の今の回で成功していない job を (名前, 結論, GitHub の記録) で返す。記録を読むのは、始まらなかった job だけ。"""
        jobs, page, total = [], 0, 1
        while len(jobs) < total:
            page += 1
            got = self.api("actions/runs/%d/attempts/%d/jobs?per_page=100&page=%d" % (run["id"], run["run_attempt"], page))
            jobs, total = jobs + got["jobs"], got["total_count"]
            if len(jobs) < total and not got["jobs"]:
                raise Fail("job が %d あるのに、%d までしか返らない" % (total, len(jobs)))
        found = []
        for job in jobs:
            if job["status"] != "completed":
                raise Fail("run は終わっているのに、job「%s」が %s" % (job["name"], job["status"]))
            if job["conclusion"] in OK_JOBS:
                continue
            started = bool(job.get("steps"))  # 始まらなかった job の steps は空の一覧。欄が無い答えも、記録の文で見分ける
            notes = [] if started else [a["message"] for a in self.api("check-runs/%d/annotations" % job["id"])]
            found.append((job["name"], job["conclusion"], None if started else " / ".join(notes)))
        return found

    @shaped
    def later_run(self, run):
        """run と同じ workflow・同じブランチの、後から作られた run (いちばん新しいもの)。無ければ None。"""
        rows = self.api("actions/workflows/%d/runs?per_page=50&branch=%s" % (run["workflow_id"], quote(run["head_branch"] or "", safe="")))["workflow_runs"]
        # PR の run は、head_branch が同じでも ref が違う (refs/pull/…) ので、push の run と取り消し合わない。
        # 飛ばされて終わった run は、取り消されることも、結論を代わりに出すことも無い
        pr = run["event"].startswith("pull_request")
        later = [r for r in rows if r["head_branch"] == run["head_branch"] and r["event"].startswith("pull_request") == pr
                 and r["run_number"] > run["run_number"] and r["conclusion"] not in ("skipped", "neutral")]
        if not later and run["id"] not in [r["id"] for r in rows]:
            raise Fail("後の run を探した一覧に run %d 自身が無い (一覧が古いか、途中で切れている)。後の run が無いとは言えない" % run["id"])
        return max(later, key=lambda r: r["run_number"], default=None)


def label(run):
    return "%s %s (run %d)" % (run["name"], run["head_sha"][:9], run["id"])


def left_cancelled(run):
    """取り消されたままの run の戻し方。取り消した理由は分からないので、起動し直すかは読んだ人が決める。"""
    # GitHub が起こす run には書かない。Dependabot は別の画面から起こし直すもので、gh run rerun が通るかは確かめていない
    return "" if run["event"] == "dynamic" else "。結論が要るなら gh run rerun %d" % run["id"]


def later_text(run, later):
    state = "取り消されたまま" + left_cancelled(later) if later["conclusion"] == "cancelled" else later["conclusion"] or later["status"]
    note = "。GitHub が起こす run (Dependabot など) なので、別の対象の run かもしれない" if run["event"] == "dynamic" else ""
    return "後の run %d (%s) がある%s" % (later["id"], state, note)


def no_jobs(run):
    if run["conclusion"] in OK_JOBS:
        return "失敗した job はありません (結論は %s)" % run["conclusion"]
    return "結論は %s だが、落ちた job が無い (workflow のファイルの誤り・承認待ちなど、job を作る前に止まった)" % run["conclusion"]


def heal(github, run, limit):
    """終わって赤い run を判定し、runner が付かなかっただけなら起動し直す。(終了コード, 説明, 次に結論を読んでよい回) を返す。"""
    jobs = github.unsuccessful_jobs(run)
    if not jobs:
        return OTHER, "%s: %s" % (label(run), no_jobs(run)), 0
    other = ["%s: %s" % (name, concl) for name, concl, note in jobs if note != "" and NO_RUNNER not in (note or "")]
    if other:
        return OTHER, "%s: runner とは別の理由で落ちた job がある (%s)" % (label(run), "、".join(other)), 0
    # GitHub が記録を付ける前に読むと、始まらなかった理由が分からない。別の理由と決めずに読み直させる
    unknown = [name for name, _, note in jobs if note == ""]
    if unknown:
        raise Fail("始まらなかった理由の記録がまだ無い job がある (%s)" % "、".join(unknown))
    names, attempt = "、".join(j[0] for j in jobs), run["run_attempt"]
    later = github.later_run(run)
    if later:
        return LEFT, "%s: runner が付かずに始まらなかった (%s)。起動し直さない: %s" % (label(run), names, later_text(run, later)), 0
    if attempt >= limit:
        return SPENT, "%s: %d 回起動して、まだ runner が付かない (%s)。上限の %d 回 (CI_LOG_RERUN_MAX) なので、もう起動し直さない" % (
            label(run), attempt, names, limit), 0
    try:
        github.gh("run", "rerun", str(run["id"]), "--failed")
    except Fail:
        # 同じ run を別のセッションが先に起動し直していると、GitHub は断る。その回を待てばよい。
        # 回が進んでいなければ、走っている途中と読めても、起動し直した人はいない (数秒古い記録が返っただけ)
        if github.run(run["id"])["run_attempt"] <= attempt:
            raise
        return HEALED, "%s: runner が付かずに始まらなかった (%s)。別の人が起動し直していた" % (label(run), names), attempt + 1
    return HEALED, "%s: runner が付かずに始まらなかった (%s)。起動し直した (%d 回目)" % (label(run), names, attempt + 1), attempt + 1


def once(github, run_id, attempt, limit):
    run = github.run(run_id)
    if run["run_attempt"] != attempt or run["status"] != "completed" or run["conclusion"] == "success":
        print(run["run_attempt"])
        return HEALED
    code, text, next_attempt = heal(github, run, limit)
    say(text)
    if code == HEALED:
        print(next_attempt)
    return code


def explain(github, run_id):
    run = github.run(run_id)
    if run["status"] != "completed":
        raise Fail("まだ終わっていない (%s)" % run["status"])
    jobs = github.unsuccessful_jobs(run)
    if not jobs:
        print(no_jobs(run))
        return 0
    if all(NO_RUNNER in (note or "") for _, _, note in jobs):
        print("runner が付かずに始まらなかった job: %s。中身は落ちていない" % "、".join(j[0] for j in jobs), flush=True)
        later = github.later_run(run)
        print(later_text(run, later) if later else "起動し直して待つ: ci-log -r %s" % run_id)
        return 0
    print("成功していない job:")
    for name, concl, note in jobs:
        print("  %s: %s%s" % (name, concl, " … " + note if note else ""))
    return OTHER if any(note is None and concl != "cancelled" for _, concl, note in jobs) else 0


class Watched:
    """結末を待っている run 1 本。"""

    def __init__(self, run_id):
        self.run_id, self.attempt, self.failures, self.told = run_id, 0, 0, None
        self.since = time.monotonic()  # 待ちの上限を数え始めた時刻

    def visit(self, github, limit):
        """1 回読む。結末が出たら (終了コード, 説明)、まだなら None。"""
        run = github.run(self.run_id)
        if run["run_attempt"] < self.attempt:  # 起動し直す前の回の記録がまだ返っている
            return None
        if run["run_attempt"] > self.attempt:  # ほかの人が起動し直したときも、待ちの上限を数え直す
            self.attempt, self.since = run["run_attempt"], time.monotonic()
        if run["status"] != "completed":
            if self.told != (run["run_attempt"], run["status"]):
                self.told = (run["run_attempt"], run["status"])
                say("%s: %s (%d 回目)" % (label(run), run["status"], run["run_attempt"]))
            return None
        if run["conclusion"] in OK_JOBS:
            return 0, "%s: %s (%d 回目)" % (label(run), run["conclusion"], run["run_attempt"])
        if run["conclusion"] == "cancelled":
            later = github.later_run(run)
            return LEFT, "%s: cancelled。%s" % (label(run), later_text(run, later) if later else "結論を出す後の run は無い" + left_cancelled(run))
        code, text, attempt = heal(github, run, limit)
        if code != HEALED:
            return code, text + ("。ログは ci-log %s" % self.run_id if code == OTHER else "")
        self.attempt, self.since = attempt, time.monotonic()
        say(text)
        return None


def watch(github, run_ids, limit, interval, timeout, retries):
    codes, waiting = set(), [Watched(i) for i in dict.fromkeys(run_ids)]
    while waiting:
        still = []
        for w in waiting:
            try:
                end = w.visit(github, limit)
                w.failures = 0
            except Fail as e:
                w.failures += 1
                end = (1, "run %s: gh の失敗が続いて判定できない (緑とは読まない): %s" % (w.run_id, e)) if w.failures > retries else None
                if not end:
                    say("⚠ run %s: 読み直す (%d 回続けて失敗。上限 %d 回): %s" % (w.run_id, w.failures, retries, e))
            if not end and time.monotonic() - w.since >= timeout:
                end = SPENT, "run %s: %d 秒待っても結末が出なかった。続きを待つなら ci-log -r %s" % (w.run_id, timeout, w.run_id)
            if end:
                codes.add(end[0])
                print(" ".join(end[1].split()), flush=True)  # 名前に改行のある run も、1 本を 1 行で出す
            else:
                still.append(w)
        waiting = still
        if waiting:
            time.sleep(interval * len(waiting))
    return next((c for c in (1, OTHER, SPENT, LEFT) if c in codes), 0)


def main(argv):
    if argv[:1] in (["-h"], ["--help"]):
        print(__doc__.strip())
        return 0
    try:
        mode = argv.pop(0) if argv[:1] in (["--once"], ["--explain"]) else ""
        exact = {"--once": 2, "--explain": 1}.get(mode)
        if not argv or (exact and len(argv) != exact) or not all(re.fullmatch("[0-9]{1,20}", a) for a in argv):
            raise Usage("run の ID (--once では回も) を数字で渡す (--help で使い方)")
        limit = setting("CI_LOG_RERUN_MAX")
        interval, timeout = setting("CI_LOG_WAIT_INTERVAL"), setting("CI_LOG_WAIT_TIMEOUT")
        retries, gh_timeout = setting("CI_LOG_WAIT_GH_RETRIES"), setting("CI_LOG_WAIT_GH_TIMEOUT")
        if not gh_timeout:
            raise Usage("CI_LOG_WAIT_GH_TIMEOUT は 1 以上で指定する")
    except Usage as e:
        say(str(e))
        return 2
    github = GitHub(min(gh_timeout, 10 ** 6))  # subprocess の timeout は、25 日ほどを超えると OverflowError になる
    if not mode:
        return watch(github, argv, limit, interval, timeout, retries)
    try:
        return once(github, argv[0], int(argv[1]), limit) if mode == "--once" else explain(github, argv[0])
    except Fail as e:
        say("run %s を判定できない: %s" % (argv[0], e))
        return 1


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except KeyboardInterrupt:
        sys.exit(130)
