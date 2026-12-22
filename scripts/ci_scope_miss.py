#!/usr/bin/env python3
"""ci_scope_miss.py — CI で落ちた検査のうち、手元の `make test` が選ばなかったものを知らせる。

いつ使うか: master の CI が赤いとき (`bin/ci-log` が失敗した run を出したとき)。

使い方:
  scripts/ci_scope_miss.py [<commit>]     その commit (省くと HEAD) の、緑でない run を全部見る
  scripts/ci_scope_miss.py --run <id>...  run を名指しする

見方: 落ちた検査ごとに、同じ workflow が最後に緑だった commit の次から、赤い commit までの commit を 1 つずつ test_scope.py に渡す。
  漏れ候補  どの commit の差でも選ばれない。落ちた原因がその範囲の差なら、test_scope.py の規則かテストの `# test-scope:` の宣言を足す。
            差と関係なく落ちた (flaky・runner の環境) なら、選び方は直さない。どちらかはログ (`bin/ci-log <run の ID>`) を読んで決める
  混在      範囲の一部の commit だけが選ぶ (差だけではその workflow が起動しない commit は、選ばない側に数えない)。落とした commit が選ばない側なら漏れ。選ばない commit を並べるので、ログと差を読んで決める
  不明      落ちた検査の名前か、緑だった起点が分からない。漏れが無いとは言えない
  選択済み  範囲のどの commit も選ぶ。回さずに push した・手元と CI の環境の差・flaky のどれか
  対象外    手元の `make test` に無い検査 (Bench など)

限界: PR の run は base と合わせた木を検査するが、この道具は PR の側の commit の木で読む。選び方は、赤い commit の木を「今の」test_scope.py で判定する (push した時点の選択の再現ではない)。
  自己テスト (tests/selftest) は `make test` では回らないので、選び方が `make test-self` を案内する差なら選ぶ側に数える。

終了コード: 0 = 漏れ候補も混在も不明も無い / 3 = 漏れ候補がある / 1 = 混在か不明がある・gh か git の失敗 / 64 = 使い方の誤り
環境変数 (テスト用): CI_SCOPE_MISS_GH = gh の代わりに起こすコマンド
"""
import contextlib
import json
import os
import re
import signal
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor

sys.dont_write_bytecode = True
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path[:0] = [HERE, os.path.join(HERE, "lib")]
import ci_paths  # noqa: E402
import test_scope  # noqa: E402

SCOPE = os.path.join(HERE, "test_scope.py")
GH = os.environ.get("CI_SCOPE_MISS_GH") or "gh"
MAX_COMMITS = 200
STOPS = (signal.SIGTERM, signal.SIGINT, signal.SIGHUP)
TARGET_WORKFLOWS = {wf: target for target, wf in test_scope.TARGET_WORKFLOWS.items()}
# 手元の `make test` に対応するものが無い workflow。ここにも checks_of にも無い workflow は「不明」にする
# (新しい workflow を対象外に数えると、漏れが無いように見える)
OUTSIDE_WORKFLOWS = {"bench.yml": "make test に無い",
                     "doctor.yml": "偽の xcrun・brew での smoke は make test に無い。go test の方は src_doctor.yml と src_glogx.yml も回す"}
# 並列の runner がテスト 1 本ごとに 1 行で出す結果。一覧と違って途中に別の行が混ざらない (直列の runner は出さない)。
# 行の頭に限らない: 前のテストの出力が改行で終わらないと、その続きに出る
VERDICT = re.compile(r"\[(ok|skip|FAIL)\] (tests/\S+) \(\d+s\)$")
# 一覧の見出し。一覧は stderr、skip の一覧と所要の表は stdout に出て、CI のログでは 2 つが行ごとに混ざる。
# 見出しと make の行のほかで一覧を閉じると、続きの名前を読み落とす
FAIL_HEAD = re.compile(r"^✗ (?:全腕合計: )?失敗したテスト(?: \d+ 件)?:$")
REPORTED = re.compile(r"^\[並列\] 対象 \d+ 件 / 結果を報告 (\d+) 件")
SKIP_HEAD = re.compile(r"^\[skip\] (?:全腕合計: )?丸ごと skip したテスト ")
MISS_HEAD = re.compile(r"^✗ 結果を報告しなかったテスト (\d+) 件")
TOTAL_HEAD = re.compile(r"^✗ 全腕合計: 失敗したテスト (\d+) 件:$")  # 報告しなかったテストも数に入る
LISTED_NAME = re.compile(r"^  (tests/\S+)$")
BATS_HEAD = re.compile(r"^✗ 失敗した bats:$")
ISSUES_LINE = re.compile(r"^(?:##\[error\]|::error::)落ちた検査:\s*(\S.*)$")  # .github/workflows/issues.yml
TARGET_LINE = re.compile(r"^✗ 失敗したターゲット:\s*(\S.*)$")
MAKE_ERROR = re.compile(r"^make(?:\[\d+\])?: \*\*\* \[(?:[^\]]*: )?([\w-]+)\] ")  # signal で死ぬと Error でなく「Killed: 9」などが続く
# 名前の一覧を自分で出す腕 (落ちたテストの名前で見る) と、それを束ねる target
LISTED_TARGETS = re.compile(r"^test-(?:discovered|runtime)")
STAMP = re.compile(r"^\ufeff?\d{4}-\d\d-\d\dT[\d:.]+Z ")


class Fail(Exception):
    pass


def out(cmd, cwd=None):
    try:
        r = subprocess.run(cmd, cwd=cwd, capture_output=True)
    except OSError as e:
        raise Fail("%s を起こせない: %s" % (cmd[0], e)) from e
    if r.returncode != 0:
        raise Fail("%s が rc=%d: %s" % (" ".join(cmd[:4]), r.returncode, r.stderr.decode("utf-8", "replace").strip()[:300]))
    return r.stdout.decode("utf-8", "replace")


def gh(*args):
    return out([GH, *args])


class JobLog:
    """1 つの job のログから、落ちた検査を読む。読み切れたと言えない所は unknown を足す。"""

    def __init__(self):
        self.verdict, self.listed, self.items, self.closed = {}, [], [], set()
        self.mode, self.told, self.total, self.missing, self.reported = None, False, 0, 0, 0

    def add(self, kind, name, note=""):
        if (kind, name, note) not in self.items:
            self.items.append((kind, name, note))

    def feed(self, line):
        m = VERDICT.search(line)
        if m:
            self.verdict[m.group(2)] = m.group(1)
            return
        m = LISTED_NAME.match(line)
        if m:
            name = m.group(1)
            if self.verdict.get(name, "FAIL" if self.mode == "fail" else "") == "FAIL":
                self.listed.append(name)
                self.told = True
            return
        if FAIL_HEAD.match(line):
            self.mode = "fail"
            m = TOTAL_HEAD.match(line)
            self.total = max(self.total, int(m.group(1)) if m else 0)
        elif REPORTED.match(line):
            self.reported += int(REPORTED.match(line).group(1))
        elif SKIP_HEAD.match(line):
            self.mode = "skip"
        elif MISS_HEAD.match(line):
            count = int(MISS_HEAD.match(line).group(1))
            self.mode, self.told, self.missing = "miss", True, self.missing + count
            self.add("unknown", "tests/", "結果を報告しなかったテストが %d 件ある" % count)
        elif BATS_HEAD.match(line):
            self.add("target", "test-bats")
        elif ISSUES_LINE.match(line):
            for name in ISSUES_LINE.match(line).group(1).split():
                self.listed.append("tests/issues/%s.sh" % name)
        elif TARGET_LINE.match(line):
            self.told = True
            for t in TARGET_LINE.match(line).group(1).split():
                if not LISTED_TARGETS.match(t):
                    self.add("always" if t in test_scope.ALWAYS else "target", t)
                elif t not in self.closed:
                    self.add("unknown", t, "どう終わったかを log から読めない")
        elif MAKE_ERROR.match(line):
            t = MAKE_ERROR.match(line).group(1)
            self.mode = None
            if LISTED_TARGETS.match(t):
                self.closed.add(t)
                if not self.told:
                    self.add("unknown", t, "落ちたテストの名前を出さずに終わった")
                self.told = False

    def checks(self, tests, targets):
        """tests・targets は赤い commit の木に在る名前。落ちたテストの出力に出る fixture の名前を、本物と読まない。"""
        names = [n for n in dict.fromkeys([n for n, v in self.verdict.items() if v == "FAIL"] + self.listed) if n in tests]
        # 直列の腕のテストは結果の行が無く、一覧に混ざった skip の名前と見分けられない。合計より多く読めたら、混ざっている
        mixed = self.total and len(names) + self.missing > self.total
        got = [("unknown", n, "skip の一覧の名前が混ざっていて、落ちたと言えない") if mixed and n not in self.verdict else ("test", n, "") for n in names]
        got += [i for i in self.items if i[0] != "target" or i[1] in targets]
        if len(names) + self.missing < self.total:
            got.append(("unknown", "tests/", "落ちたテスト %d 件のうち %d 件しか名前を読めない" % (self.total, len(names) + self.missing)))
        ran = sum(n in tests for n in self.verdict)
        if ran < self.reported:
            got.append(("unknown", "tests/", "結果を報告したテスト %d 件のうち %d 件しか結果を読めない" % (self.reported, ran)))
        return got


def failed_checks(log, tests, targets):
    """`gh run view --log-failed` の本文から、job ごとに落ちた検査を読む。→ {job の名前: [(種類, 名前, 補足)]}"""
    jobs = {}
    for raw in log.split("\n"):
        cols = raw.split("\t", 2)
        if len(cols) == 3:
            jobs.setdefault(cols[0], JobLog()).feed(STAMP.sub("", cols[2]).rstrip("\r"))
    return {name: j.checks(tests, targets) for name, j in jobs.items()}


def names_in_tree(root, sha):
    """→ (tests/ の下のファイル, Makefile の target)"""
    files = out(["git", "-c", "core.quotePath=false", "ls-tree", "-r", "--name-only", sha, "tests/"], root).split("\n")
    return set(files), set(re.findall(r"^([\w-]+):", out(["git", "show", sha + ":Makefile"], root), re.M))


def checks_of(root, run):
    """→ [(種類, 名前, 補足)]。種類は test / module / target / always / outside / unknown。"""
    wf = os.path.basename(run["path"].split("@")[0])
    if run["path"].startswith("dynamic/"):
        return [("outside", wf, "GitHub が起こす workflow")]
    if wf in OUTSIDE_WORKFLOWS:
        return [("outside", wf, OUTSIDE_WORKFLOWS[wf])]
    jobs = json.loads(gh("run", "view", str(run["id"]), "--json", "jobs"))["jobs"]
    got, ran = [], {}
    for j in jobs:
        steps = j.get("steps") or []
        if j["conclusion"] in ("success", "skipped", "neutral"):
            continue
        bad = [st.get("name", "") for st in steps if st.get("conclusion") == "failure"]
        if bad:
            ran[j["name"]] = "落ちた手順: " + ", ".join(bad)
        elif not steps:
            got.append(("unknown", j["name"], "始まっていない (%s)" % j["conclusion"]))
        else:
            got.append(("unknown", j["name"], "落ちた手順が無いまま終わった (%s。時間切れか取り消し)" % j["conclusion"]))
    if not ran:
        return got or [("unknown", wf, "落ちた job が無い (%s)" % run["conclusion"])]
    m = re.match(r"^src_(.+)\.yml$", wf)
    if m:
        for job, note in ran.items():
            # 手元の make test が module ごとに回すのは _go-project.yml の lint と test だけ
            if re.search(r" / (?:lint|test)$", job):
                got.append(("module", m.group(1), note))
            else:
                got.append(("unknown", job, "手元の make test に対応する検査をこの道具が知らない"))
    elif wf in TARGET_WORKFLOWS:
        got += [("target", TARGET_WORKFLOWS[wf], note) for note in ran.values()]
    elif wf == "lint.yml":
        got.append(("always", "test-lint", ""))
    elif wf == "karabiner.yml":
        got.append(("always", "test-karabiner", ""))
    elif wf in ("tests.yml", "issues.yml"):
        found = failed_checks(gh("run", "view", str(run["id"]), "--log-failed"), *names_in_tree(root, run["head_sha"]))
        for job, note in ran.items():
            got += found.get(job) or [("unknown", job, "落ちた検査の名前を log から読めない (%s)" % note)]
    else:
        got.append(("unknown", ", ".join(ran), "%s に対応する検査をこの道具が知らない" % wf))
    return list(dict.fromkeys(got))


def last_green(root, run):
    """同じ workflow が緑だった、赤い commit のいちばん近い祖先。無ければ None。"""
    rows = json.loads(gh("run", "list", "--workflow", str(run["workflow_id"]), "--branch", run["head_branch"],
                         "--status", "success", "--created", "<=" + run["created_at"], "--limit", "100", "--json", "headSha"))
    green = {r["headSha"] for r in rows}
    for sha in out(["git", "rev-list", run["head_sha"] + "^"], root).split():
        if sha in green:
            return sha
    return None


@contextlib.contextmanager
def held():
    """一時の worktree を作る間と消す間、中断を保留する。途中で止めると、git の子がファイルを書き続ける横で消すことになり、dir か登録が残る"""
    before = signal.pthread_sigmask(signal.SIG_BLOCK, STOPS)
    try:
        yield
    finally:
        signal.pthread_sigmask(signal.SIG_SETMASK, before)


class Scope:
    """赤い commit の木を一時の worktree に出し、commit ごとの差が選ぶものを引く。"""

    def __init__(self, root, sha):
        self.root, self.sha, self.memo, self.files = root, sha, {}, {}
        self.tmp = tempfile.TemporaryDirectory(prefix="ci-scope-miss.")
        self.wt = os.path.join(self.tmp.name, "wt")

    def open(self):
        with held():
            out(["git", "worktree", "add", "-q", "--detach", self.wt, self.sha], self.root)

    def close(self):
        with held():
            subprocess.run(["git", "worktree", "remove", "--force", self.wt], cwd=self.root, capture_output=True)
            self.tmp.cleanup()
            subprocess.run(["git", "worktree", "prune"], cwd=self.root, capture_output=True)

    def load(self, commits):
        with ThreadPoolExecutor(min(6, os.cpu_count() or 1)) as pool:
            list(pool.map(self.rows, commits))

    def rows(self, commit):
        if commit not in self.memo:
            names = out(["git", "-c", "core.quotePath=false", "diff", "--name-only", "--no-renames", commit + "^", commit], self.root)
            paths = [p for p in names.split("\n") if p]
            self.files[commit] = paths
            text = out([sys.executable, SCOPE, "--root", self.wt, "--tsv", "--paths", *paths]) if paths else ""
            self.memo[commit] = [ln.split("\t") for ln in text.split("\n") if ln]
        return self.memo[commit]

    def starts(self, commit, path):
        """commit の差だけで、赤い commit の木の workflow (path) が起動するか。"""
        try:
            f = open(os.path.join(self.wt, path.split("@")[0]), encoding="utf-8")
        except FileNotFoundError:
            return True  # 分からないので、選ばない側から外さない
        with f:
            return ci_paths.push_starts(f.read(), self.files[commit])

    def why(self, commit, kind, name):
        # full は make test-full への切り替えで、自己テストは含まない
        want = ((kind, name), ("full", "make test-full"))
        if name.startswith("tests/selftest/"):
            want = (("selftest", name), ("self", "make test-self"))
        for row in self.rows(commit):
            if (row[0], row[1]) in want:
                return row[2]
        return None


def judge(root, run, scope_of):
    sha = run["head_sha"]
    if subprocess.run(["git", "cat-file", "-e", sha + "^{commit}"], cwd=root, capture_output=True).returncode:
        raise Fail("commit %s が手元に無い (git fetch してから回す)" % sha[:9])
    label = "%s (run %s)" % (run["name"], run["id"])
    result, commits = [], None
    for kind, name, note in checks_of(root, run):
        if kind == "always":
            result.append(("選択済み", label, name, "毎回回す"))
        elif kind in ("outside", "unknown"):
            result.append(("対象外" if kind == "outside" else "不明", label, name, note))
        else:
            if commits is None:
                base = last_green(root, run)
                commits = out(["git", "rev-list", "%s..%s" % (base, sha)], root).split() if base else []
                span = "%s..%s" % (base[:9], sha[:9]) if base else ""
            if not commits:
                result.append(("不明", label, name, "赤い run より前の緑 100 本の中に、祖先の commit が無い"))
                continue
            if len(commits) > MAX_COMMITS:
                result.append(("不明", label, name, "緑だった commit から %d 個離れている (上限 %d)" % (len(commits), MAX_COMMITS)))
                continue
            scope = scope_of(sha)
            scope.load(commits)
            hits = [(c, w) for c in commits for w in [scope.why(c, kind, name)] if w is not None]
            chosen = {c for c, _ in hits}
            rest = [c for c in commits if c not in chosen]
            others = [c[:9] for c in rest if scope.starts(c, run["path"])]
            if not hits:
                state, why = "漏れ候補", "%s の %d 個のどれも選ばない" % (span, len(commits))
            else:
                state = "混在" if others else "選択済み"
                why = "%s ← %s (%s の %d 個のうち %d 個が選ぶ)" % (hits[-1][0][:9], hits[-1][1], span, len(commits), len(hits))
                if others:
                    why += "。選ばない commit: " + " ".join(others[:10]) + (" ほか %d 個" % (len(others) - 10) if len(others) > 10 else "")
                if len(rest) > len(others):
                    why += "。ほかに、差だけでは起動しない commit が %d 個" % (len(rest) - len(others))
            result.append((state, label, name, why + ("。" + note if note else "")))
    return result


def main(argv):
    if argv[:1] in (["-h"], ["--help"]):
        print(__doc__.strip())
        return 0
    ids = argv[1:] if argv[:1] == ["--run"] else []
    if (argv[:1] == ["--run"] and not ids) or any(not i.isdigit() for i in ids) or (not ids and (len(argv) > 1 or argv[:1] and argv[0].startswith("-"))):
        print("ci_scope_miss: 引数の誤り (--help で使い方)", file=sys.stderr)
        return 64
    for s in (signal.SIGTERM, signal.SIGHUP):  # 素のままだと finally が走らず、一時の worktree が残る
        if signal.getsignal(s) != signal.SIG_IGN:  # nohup で起こされたら、HUP で止まらないままにする
            signal.signal(s, lambda n, _: sys.exit(128 + n))
    try:
        root = out(["git", "rev-parse", "--show-toplevel"]).strip()
        if not ids:
            sha = out(["git", "rev-parse", "--verify", (argv[0] if argv else "HEAD") + "^{commit}"], root).strip()
            rows = json.loads(gh("run", "list", "--commit", sha, "--limit", "100", "--json", "databaseId,status,conclusion"))
            if not rows:
                raise Fail("%s の run が 1 本も無い (push していないか、paths で起動していない)" % sha[:9])
            red = [r for r in rows if r["conclusion"] not in ("success", "skipped", "neutral")]
            count = {k: sum(r["conclusion"] == k for r in red) for k in ("failure", "cancelled")}
            going = sum(r["status"] != "completed" for r in rows)
            ids = [r["databaseId"] for r in red]
            print("[ci-scope-miss] %s: run %d 本のうち緑でないもの %d 本 (失敗 %d・取り消し %d・未完了 %d)" % (sha[:9], len(rows), len(red), count["failure"], count["cancelled"], going))
        found, scopes = [], {}

        def scope_of(sha):
            if sha not in scopes:
                scopes[sha] = Scope(root, sha)  # 作る前に登録する (保留していた中断は open の終わりに届く)
                scopes[sha].open()
            return scopes[sha]

        try:
            for i in ids:
                try:
                    run = json.loads(gh("api", "repos/{owner}/{repo}/actions/runs/%s" % i))
                    if run["status"] != "completed":
                        raise Fail("まだ終わっていない (%s)" % run["status"])
                    found += judge(root, run, scope_of)
                except Fail as e:  # 1 本の失敗で、ほかの run の判定を捨てない
                    found.append(("不明", "run %s" % i, "判定できない", str(e)))
        finally:
            for s in scopes.values():
                s.close()
    except Fail as e:
        print("ci_scope_miss: %s" % e, file=sys.stderr)
        return 1
    for state in ("漏れ候補", "混在", "不明", "選択済み", "対象外"):
        for st, label, name, why in found:
            if st == state:
                print("%s  %s  %s%s" % (state, label, name, "  … " + why if why else ""))
    states = {f[0] for f in found}
    return 3 if "漏れ候補" in states else 1 if states & {"混在", "不明"} else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
