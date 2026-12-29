#!/usr/bin/env bash
# GitHub の runner が付かずに始まらなかった job だけで赤い run を、bin/ci-log (-w・-r・run の ID) と scripts/ci_rerun_no_runner.py が
# 起動し直すことを、状態を持つ偽の gh で固定する。
#
# 守るもの: 起動し直すのは、始まらなかった job だけで赤い run だけ (中身で落ちた・後の run がある・上限に達した run には触らない) /
# 起動し直した直後に、前の回の結論を読まない / 理由を聞けないときに、赤とも緑とも決めない /
# 待ちは、run を起動し直すたびに数え直す上限で必ず終わる
set -euo pipefail
unset CDPATH
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
# 親が設定を export していても、ケースが指定した値だけで動かす
unset CI_LOG_WAIT_INTERVAL CI_LOG_WAIT_TIMEOUT CI_LOG_WAIT_APPEAR CI_LOG_WAIT_GH_RETRIES CI_LOG_WAIT_GH_TIMEOUT CI_LOG_RERUN_MAX

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CI_LOG="$ROOT_DIR/bin/ci-log"
RERUN="$ROOT_DIR/scripts/ci_rerun_no_runner.py"
fails=0
passes=0

# shellcheck source=tests/lib/cleanup_on_exit.sh
. "$ROOT_DIR/tests/lib/cleanup_on_exit.sh"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/test-ci-log-rerun.XXXXXX")"
tt_cleanup_on_exit "$WORK"

REPO="$WORK/repo"
git init -q "$REPO"
mkdir "$WORK/outside"   # git の repo の外
TREE="$(git -C "$REPO" mktree < /dev/null)"
# commit <題> [-p <親>]…: 中身の無い commit を作って SHA を出す
commit() { git -C "$REPO" -c user.name=t -c user.email=t@example.com commit-tree "$TREE" -m "$@"; }
BASE="$(commit base)"
OLD="$(commit old -p "$BASE")"
SIDE="$(commit side -p "$BASE")"   # HEAD が取り込んだ PR の先端。OLD を含まない
HEAD_SHA="$(commit head -p "$OLD" -p "$SIDE")"
AHEAD="$(commit ahead -p "$HEAD_SHA")"   # 手元の別のブランチに在るが、HEAD からは辿れない
git -C "$REPO" update-ref refs/heads/next "$AHEAD"
git -C "$REPO" update-ref HEAD "$HEAD_SHA"
: > "$REPO/HEAD"   # この名前のファイルがある repo でも、git に渡した HEAD をファイルと取り違えさせない
ABSENT=0123456789012345678901234567890123456789
# 親の commit が手元に無く、履歴を読めない commit
BROKEN="$(printf 'tree %s\nparent %s\nauthor t <t@example.com> 0 +0000\ncommitter t <t@example.com> 0 +0000\n\nbroken\n' "$TREE" "$ABSENT" \
  | git -C "$REPO" hash-object -t commit -w --stdin)"

# 偽の GitHub。run は $FAKE/runs の 1 行 (key=value の並び) に 1 本。rounds は起動の回を「|」で、回の中の状態を読まれる順に「,」で並べる
# (尽きたら最後を繰り返す)。title は run の名前 (_ は空白に、\n は改行にする。書かなければ workflow の名前)、wid は workflow の ID (書かなければ名前から作る)、
# other と taken は、ほかの人が起動し直すとき (偽の時計の秒と、1 回目の起動を読まれた回数)。
# 答えは本物と同じ欄の JSON で作り、呼び手が渡した --jq の式を本物の jq に通す。
# 記録の文 (NO・CANCEL)・「in progress」と「log not found」の文・終わっていない run の結論 (gh run は空文字、API は null) は、
# 本物の GitHub と gh 2.101.0 から写した。rerun を断る文・結論が timed_out の job・2 つ以上の記録・途中で切れるログは作った値
mkdir -p "$WORK/fakebin"
cat > "$WORK/fakebin/gh" <<'PY'
#!/usr/bin/env -S python3 -I -S
import json, os, re, subprocess, sys
from urllib.parse import parse_qs

F, args = os.environ["FAKE"], sys.argv[1:]
line = " ".join(args)
NO = "The job was not acquired by Runner of type hosted even after multiple attempts"
CANCEL = "Canceling since a higher priority waiting request for Tests-refs/heads/master exists"
CONCLUSIONS = {"success": "success", "skipped": "skipped", "cancelled": "cancelled", "blank": ""}
CONCLUSIONS.update(neutral="neutral", timedout="timed_out", startup="startup_failure")
CONCLUSIONS.update(dict.fromkeys(("lost", "afterlost", "twonotes", "partial", "nosteps", "fail", "mixed", "mixednote", "stopped", "nonote", "latenote", "unsettled", "nojobs", "many", "short"),
                                 "failure"))
# 回の結末ごとの job: (名前, 結論, step の数 (None なら欄が無い), 始まらなかった理由の記録)
JOBS = {"success": [("build", "success", 2, None)], "skipped": [("build", "skipped", 0, None)], "fail": [("test", "failure", 3, None)],
        "lost": [("build", "success", 2, None), ("lint", "cancelled", 0, NO)], "mixed": [("test", "failure", 3, None), ("lint", "cancelled", 0, NO)],
        "cancelled": [("test", "cancelled", 2, None), ("lint", "cancelled", 0, CANCEL)], "stopped": [("lint", "cancelled", 0, CANCEL)],
        "nonote": [("lint", "cancelled", 0, "")], "latenote": [("lint", "cancelled", 0, NO)], "unsettled": [("lint", None, 1, None)],
        "nojobs": [], "startup": [], "timedout": [("test", "timed_out", 3, None)], "nosteps": [("lint", "cancelled", None, NO)],
        "afterlost": [("lint", "cancelled", 0, NO), ("report", "skipped", 0, None)], "twonotes": [("lint", "cancelled", 0, "別の記録|" + NO)],
        "partial": [("test", "failure", 3, None), ("build", "failure", 2, None)],
        "mixednote": [("lint", "cancelled", 0, ""), ("test", "failure", 3, None)], "short": [("lint", "cancelled", 0, NO)],
        "many": [("lint", "cancelled", 0, NO)] + [("build", "success", 2, None)] * 99 + [("test", "failure", 3, None)]}


def note(name, text):
    with open(os.path.join(F, name), "a") as f:
        f.write(text + "\n")


def count(name):
    path = os.path.join(F, name)
    return int(open(path).read()) if os.path.exists(path) else 0


def put(name, n):
    with open(os.path.join(F, name), "w") as f:
        f.write(str(n))


def bump(name, write=True):
    n = count(name) + 1
    if write:
        put(name, n)
    return n


def die(text):
    print(text, file=sys.stderr)
    sys.exit(1)


def clock():
    return count("clock")


class Run(dict):
    def __init__(self, row):
        super().__init__(event="push", branch="master", lag="0")
        self.update(x.split("=", 1) for x in row.split())
        self.rounds = [r.split(",") for r in self["rounds"].split("|")]
        self.title = self.get("title", self["name"]).replace("_", " ").replace("\\n", "\n")
        self.workflow = int(self.get("wid", sum(map(ord, self["name"]))))

    @property
    def round(self):
        n = count("round." + self["id"]) or 1
        others = "other" in self and clock() >= int(self["other"]) or "taken" in self and count("read.%s.1" % self["id"]) >= int(self["taken"])
        return max(n, 2) if others else n

    def word(self, n):
        return self.rounds[min(n, len(self.rounds)) - 1][-1]

    def look(self, advance=True):
        """今の (回, 状態)。advance なら次に読まれる状態へ進める。lag があれば、起動し直した後の lag 回は、前の回の記録を返す。"""
        n = self.round
        if n > 1 and bump("lag.%s.%d" % (self["id"], n), advance) <= int(self["lag"]):
            return n - 1, self.word(n - 1)
        words = self.rounds[min(n, len(self.rounds)) - 1]
        return n, words[min(bump("read.%s.%d" % (self["id"], n), advance), len(words)) - 1]

    @property
    def running(self):
        return status(self.look(False)[1]) != "completed"

    def same_group(self, other):
        pr = self["event"].startswith("pull_request"), other["event"].startswith("pull_request")
        return (self["name"], self["branch"], pr[0]) == (other["name"], other["branch"], pr[1])


def status(word):
    return "completed" if word in CONCLUSIONS else word


with open(os.path.join(F, "runs")) as f:
    ALL = [Run(x) for x in f if x.strip()]
# after=<run の ID>.<回> の run は、その run がその回になってから現れる (待っている間に push が来た形)
RUNS = sorted((r for r in ALL if "after" not in r or any("%s.%d" % (o["id"], o.round) == r["after"] for o in ALL)), key=lambda r: -int(r["id"]))
note("calls", line)
if clock() > 100000:
    die("HTTP 502: 偽の時計が 10 万秒を過ぎた")  # 待ちが終わらない退行で、テストごと止まらないようにする
for name in ("FAKE_FAIL", "FAKE_HANG"):  # <正規表現>:<何回目かの並び>。当たった呼び出しのうち、その回 (0 ならいつも) を 502 か無応答にする
    if os.environ.get(name):
        pattern, times = os.environ[name].rsplit(":", 1)
        if re.search(pattern, line) and (times == "0" or str(bump(name)) in times.split(",")):
            if name == "FAKE_HANG":
                os.execvp("sleep", ["sleep", "30"])  # sleep-ok: dummy: 止まった gh の呼び出しを演じる (上限で切られるのを見る)
            die("HTTP 502: Server Error")


def find(run_id):
    return next((r for r in RUNS if r["id"] == str(run_id)), None) or die("HTTP 404: Not Found (run %s)" % run_id)


def option(name):
    return args[args.index(name) + 1] if name in args else None


def api(path):
    m = re.fullmatch(r"actions/runs/(\d+)", path)
    if m:
        r = find(m[1])
        n, word = r.look()
        return {"id": int(r["id"]), "name": r.title, "workflow_id": r.workflow, "head_branch": r["branch"], "head_sha": r["sha"], "event": r["event"],
                "run_number": int(r["number"]), "run_attempt": n, "status": status(word), "conclusion": CONCLUSIONS.get(word)}
    m = re.fullmatch(r"actions/runs/(\d+)/attempts/(\d+)/jobs\?per_page=100&page=(\d+)", path)
    if m:
        word = find(m[1]).word(int(m[2]))
        jobs = [{"id": int("%s%04d%03d" % (m[1], int(m[2]), i)), "name": j[0], "status": "completed" if j[1] else "in_progress", "conclusion": j[1],
                 **({} if j[2] is None else {"steps": [{"name": "s"}] * j[2]})} for i, j in enumerate(JOBS[word])]
        first = 100 * (int(m[3]) - 1)
        return {"total_count": len(jobs) + (word == "short"), "jobs": jobs[first:first + 100]}
    m = re.fullmatch(r"check-runs/(\d+)(\d{4})(\d{3})/annotations", path)
    if m:
        word = find(m[1]).word(int(m[2]))
        text = JOBS[word][int(m[3])][3]
        return [{"message": t} for t in text.split("|")] if text and not (word == "latenote" and bump("late") == 1) else []
    m = re.fullmatch(r"actions/workflows/(\d+)/runs\?(.*)", path)
    if m:
        branch = parse_qs(m[2])["branch"][0]
        missing = os.environ.get("FAKE_STALE", "").split(",")  # 古い一覧。ここに書いた ID の run が載っていない
        return {"workflow_runs": [{"id": int(r["id"]), "name": r.title, "head_branch": r["branch"], "event": r["event"], "run_number": int(r["number"]),
                                   "status": status(r.look(False)[1]), "conclusion": CONCLUSIONS.get(r.look(False)[1])}
                                  for r in RUNS if r.workflow == int(m[1]) and r["branch"] == branch and r["id"] not in missing]}
    if path.startswith("commits/"):
        return {"sha": path[8:]}
    if path.startswith("compare/"):
        return {"status": "ahead"}
    die("偽の gh が知らない API: " + path)


def rerun(r):
    n, word = r.round, r.word(r.round)
    if n > 20:
        die("HTTP 502: 起動し直しが 20 回を超えた")  # 上限の回数で止まらない退行で、テストごと止まらないようにする
    if status(word) != "completed":
        die("run %s cannot be rerun; This workflow is already running" % r["id"])
    if r.get("denied"):
        die("run %s cannot be rerun; Must have admin rights to Repository." % r["id"])
    put("round." + r["id"], n + 1)
    if r.get("rival") and n == 1:  # 別のセッションが先に起動し直していた
        die("run %s cannot be rerun; This workflow is already running" % r["id"])
    note("reruns", r["id"])
    for other in RUNS:  # cancel-in-progress: 起動し直した run が、同じ組の走っている run を取り消す
        if other["id"] != r["id"] and r.same_group(other) and other.running:
            note("cancelled", other["id"])


def show(answer):
    """--jq があれば本物の jq に通して、無ければ JSON のまま出す。"""
    pattern, _, key = os.environ.get("FAKE_DROP", "").rpartition(":")  # <正規表現>:<欄>。当たった答えから、その欄を抜く
    if pattern and re.search(pattern, line):
        del answer[key]
    if not option("--jq"):
        print(json.dumps(answer) if not re.search(os.environ.get("FAKE_GARBAGE", "^$"), line) else "<html>502 Bad Gateway</html>")
        return
    r = subprocess.run(["jq", "-r", option("--jq")], input=json.dumps(answer), capture_output=True, text=True)
    if r.returncode:
        die("jq: " + r.stderr)
    sys.stdout.write(r.stdout)


def fields(r, advance):
    """gh run の --json が返す欄のうち、頼まれたものだけ。"""
    n, word = r.look(advance)
    known = {"databaseId": int(r["id"]), "headSha": r["sha"], "headBranch": r["branch"], "event": r["event"], "name": r.title,
             "workflowName": r["name"], "workflowDatabaseId": r.workflow, "status": status(word), "conclusion": CONCLUSIONS.get(word, ""), "attempt": n, "createdAt": "2026-12-25T00:00:%02dZ" % int(r["id"])}
    return {k: known[k] for k in option("--json").split(",")}


if args[:1] == ["api"] and args[1].startswith("repos/{owner}/{repo}/"):
    show(api(args[1][len("repos/{owner}/{repo}/"):]))
elif args[:2] == ["run", "rerun"] and args[3:] == ["--failed"]:
    rerun(find(args[2]))
elif args[:2] == ["run", "view"]:
    r = find(args[2])
    if option("--json"):
        show(fields(r, "status" in option("--json")))
    elif "--log-failed" in args:
        if r.running:
            die("run %s is still in progress; logs will be available when it is complete" % r["id"])
        if r.word(r.round) in ("nojobs", "startup"):
            die("failed to get run log: log not found")
        if r.word(r.round) in ("fail", "mixed", "timedout", "partial"):
            print("失敗ログ of " + r["id"])
        if r.word(r.round) == "partial":  # 1 つ目の job のログを出した後で、2 つ目のログが無い
            die("log not found: 2")
    else:
        print("JOBS")
elif args[:2] == ["run", "list"]:
    if option("--workflow") and option("--workflow") not in [r["name"] for r in ALL]:
        die("could not find any workflows named " + option("--workflow"))
    rows = [r for r in RUNS if all(option(o) in (None, r[k]) for o, k in (("--workflow", "name"), ("--commit", "sha"), ("--branch", "branch"), ("--event", "event")))]
    if option("--json"):
        show([fields(r, False) for r in rows[:int(option("--limit"))]])
    else:
        print("(run 一覧)")
else:
    die("偽の gh が知らない呼び出し: " + line)
PY
chmod +x "$WORK/fakebin/gh"

# 待ちの上限を見るケースは、偽の時計で走らせる (実時間で数えると、負荷で読み取りが遅れた日に落ちる)。
# 時計を読む所と sleep を、$CLOCK のファイルの秒数を読む・進める形に替えた写しを使う
CLOCKED="$WORK/clocked"
mkdir -p "$CLOCKED/bin" "$CLOCKED/scripts" "$CLOCKED/fakebin"
ln -s "$ROOT_DIR/bin/lib" "$CLOCKED/bin/lib"
# shellcheck disable=SC2016 # 写しの中で展開させる
sed -e 's/=\$SECONDS/=$(cat "$CLOCK")/' -e 's/((SECONDS - /(($(cat "$CLOCK") - /g' "$CI_LOG" > "$CLOCKED/bin/ci-log"
# sleep-ok: stub: 写しの sleep を、下の偽物を呼ぶ形に替える
sed -e 's/time\.monotonic()/int(open(os.environ["CLOCK"]).read())/' -e 's/time\.sleep(\(.*\))$/subprocess.run(["sleep", str(\1)])/' "$RERUN" \
  > "$CLOCKED/scripts/ci_rerun_no_runner.py"
# sleep-ok: stub: 待たずに時計だけを進める偽物を置く
printf '#!/bin/sh\necho $(($(cat "$CLOCK") + $1)) > "$CLOCK"\n' > "$CLOCKED/fakebin/sleep"
chmod +x "$CLOCKED/bin/ci-log" "$CLOCKED/scripts/ci_rerun_no_runner.py" "$CLOCKED/fakebin/sleep"   # sleep-ok: stub: 上の偽物に実行の権限を付ける
if grep -v '^ *#' "$CLOCKED/bin/ci-log" | grep -n 'SECONDS'; then echo "FAIL: 写しの ci-log に、本物の時計が残っている" >&2; exit 1; fi
if grep -nE 'time\.[a-z]+\(' "$CLOCKED/scripts/ci_rerun_no_runner.py"; then echo "FAIL: 写しの道具に、本物の時計が残っている" >&2; exit 1; fi

# 待ちの間隔は空けない。上限を詰めておくと、待ちが終わらない退行が rc=6 の赤になる
export CI_LOG_WAIT_INTERVAL=0 CI_LOG_WAIT_TIMEOUT=60
export CI_LOG_WAIT_GH_RETRIES=5 CI_LOG_WAIT_GH_TIMEOUT=60 CI_LOG_RERUN_MAX=10   # 道具を直接打つケースのため。ci-log のケースの前に外す

scenes=0
# scene <run の行>…: 新しい偽の GitHub を用意する。sha を書かない run は HEAD のもの
scene() {
  local row
  scenes=$((scenes + 1))
  export FAKE="$WORK/gh.$scenes"
  mkdir "$FAKE"
  : > "$FAKE/reruns"
  for row in "$@"; do printf 'sha=%s name=Tests number=1 %s\n' "$HEAD_SHA" "$row"; done > "$FAKE/runs"
}
# run_it <コマンド>…: 使い捨ての repo の中で走らせ、RC と $FAKE/out・$FAKE/err に残す
run_it() {
  RC=0
  (cd "$REPO" && PATH="$WORK/fakebin:$PATH" "$@" > "$FAKE/out" 2> "$FAKE/err" < /dev/null) || RC=$?
}
# run_clocked <1 回の待ちで進む秒数> <待ちの上限> <コマンド>…: run_it と同じ。ただし偽の時計 (0 秒から) で走らせる
run_clocked() {
  local interval="$1" timeout="$2"
  shift 2
  echo 0 > "$FAKE/clock"
  CLOCK="$FAKE/clock" CI_LOG_WAIT_INTERVAL="$interval" CI_LOG_WAIT_TIMEOUT="$timeout" PATH="$CLOCKED/fakebin:$PATH" run_it "$@"
}
# miss <文>: 直前の check の場面を失敗に数える
miss() { printf '✗ %s: %s\n' "$checked" "$1" >&2; fails=$((fails + 1)); }
# check <名前> <rc> <起動し直した run の ID を順に> [<out か err に在るはずの文>…]
check() {
  local rc="$2" reruns="$3" got want all why=""
  checked="$1"
  shift 3
  got="$(tr '\n' ' ' < "$FAKE/reruns")"; got="${got% }"
  all="$(cat "$FAKE/out" "$FAKE/err")"
  [ "$RC" = "$rc" ] || why="$why / rc=$RC (期待 $rc)"
  [ "$got" = "$reruns" ] || why="$why / 起動し直した run は [$got] (期待 [$reruns])"
  [ ! -e "$FAKE/cancelled" ] || why="$why / 走っている後の run $(tr '\n' ' ' < "$FAKE/cancelled")を取り消した"
  for want in "$@"; do
    case "$all" in *"$want"*) ;; *) why="$why / 「${want}」が無い" ;; esac
  done
  if [ -z "$why" ]; then
    printf '✓ %s\n' "$checked"; passes=$((passes + 1))
  else
    miss "${why# / }"
    sed 's/^/      out: /' "$FAKE/out" >&2; sed 's/^/      err: /' "$FAKE/err" >&2
  fi
}
# check_out <期待する stdout の全体>: 直前の check と同じ run の stdout を見る
check_out() {
  [ "$(cat "$FAKE/out")" = "$1" ] || miss "stdout が「$(cat "$FAKE/out")」(期待「$1」)"
}
# check_not <文>: 直前の check と同じ run が、その文を出していないことを見る
check_not() {
  ! grep -qF -- "$1" "$FAKE/out" "$FAKE/err" || miss "「$1」と言った"
}
# check_asked <回数>: 直前の check と同じ run で、1 回目の起動の job を聞いた回数を見る
check_asked() {
  local n
  n="$(grep -c 'attempts/1/jobs' "$FAKE/calls")" || true
  [ "$n" -eq "$1" ] || miss "job を聞いた回数が $n (期待 $1)"
}
# check_clock <秒>: 直前の check と同じ run が終わったときの、偽の時計を見る
check_clock() {
  local t
  t="$(cat "$FAKE/clock")"
  [ "$t" -eq "$1" ] || miss "$t 秒で終わった (期待 $1 秒)"
}

# ---------- 起動し直す道具そのもの ----------
scene 'id=5 rounds=lost|queued,in_progress,lost|success'
run_it "$RERUN" 5
check "付くまで起動し直し、付いた回の結論で終わる" 0 "5 5" "success (3 回目)" "起動し直した (2 回目)" "lint"

scene 'id=5 rounds=fail|success'
run_it "$RERUN" 5
check "中身で落ちた run は起動し直さない" 3 "" "test: failure" "ログは ci-log 5"

scene 'id=5 rounds=afterlost|success'
run_it "$RERUN" 5
check "始まらなかった job を待っていて飛ばされた job があっても起動し直す" 0 "5" "success (2 回目)"
scene 'id=5 rounds=twonotes|success'
run_it "$RERUN" 5
check "理由の記録が 2 つ以上あれば、全部を見る" 0 "5" "success (2 回目)"
scene 'id=5 rounds=mixed|success'
run_it "$RERUN" 5
check "始まらなかった job があっても、中身で落ちた job が 1 つでもあれば起動し直さない" 3 "" "test: failure"

scene 'id=5 rounds=stopped|success'
run_it "$RERUN" 5
check "始まる前に別の理由で止められた job は、runner が付かなかったと数えない" 3 "" "lint: cancelled"

scene 'id=5 rounds=cancelled|success'
run_it "$RERUN" 5
check "取り消された run は起動し直さず、後の run が無ければ戻し方を出す" 7 "" "cancelled" "後の run は無い" "gh run rerun 5"
scene 'id=5 event=dynamic rounds=cancelled|success'
run_it "$RERUN" 5
check "GitHub が起こす run が取り消されたままでも、gh run rerun を勧めない" 7 "" "cancelled" "後の run は無い"
check_not 'gh run rerun'
scene 'id=5 number=1 rounds=cancelled' 'id=6 number=2 rounds=success'
run_it "$RERUN" 5
check "取り消された run に後の run があれば、そちらを案内する" 7 "" "cancelled" "後の run 6 (success) がある"
scene 'id=5 rounds=skipped'
run_it "$RERUN" 5
check "走る job の無かった run を、赤とは言わない" 0 "" "skipped (1 回目)"

scene 'id=5 rounds=nojobs|success'
run_it "$RERUN" 5
check "落ちた job が見当たらない赤は起動し直さない" 3 "" "落ちた job が無い"
scene 'id=5 rounds=in_progress'
run_it "$RERUN" --explain 5
check "--explain は、走っている run の赤の理由を言わない" 1 "" "まだ終わっていない"

scene 'id=5 number=1 rounds=lost|success' 'id=6 number=2 rounds=in_progress'
run_it "$RERUN" 5
check "後の run があれば起動し直さない" 7 "" "後の run 6 (in_progress) がある"
check_not '別の対象'
scene 'id=5 number=1 rounds=lost|success' 'id=6 number=2 rounds=cancelled'
run_it "$RERUN" 5
check "後の run が取り消されたままなら、起動し直さずに、その run の戻し方を出す" 7 "" "取り消されたまま" "gh run rerun 6"
scene 'id=5 number=1 rounds=lost|success' 'id=6 number=2 rounds=cancelled' 'id=7 number=3 rounds=success'
run_it "$RERUN" 5
check "後の run がいくつもあれば、いちばん新しいものを案内する" 7 "" "後の run 7 (success) がある"
for word in skipped neutral; do
  scene 'id=5 number=1 rounds=lost|success' "id=6 number=2 rounds=$word"
  run_it "$RERUN" 5
  check "後の run が何も確かめずに終わっていれば ($word)、起動し直す" 0 "5" "success (2 回目)"
done
scene 'id=5 number=1 rounds=lost|success' 'id=6 number=2 rounds=in_progress' 'id=7 number=3 rounds=skipped'
run_it "$RERUN" 5
check "いちばん新しい run が飛ばされていても、走っている後の run があれば起動し直さない" 7 "" "後の run 6 (in_progress) がある"
scene 'id=5 number=1 rounds=fail' 'id=6 number=2 rounds=in_progress'
run_it "$RERUN" 5
check "中身で落ちた run は、後の run があっても中身の赤と言う" 3 "" "test: failure" "ログは ci-log 5"
scene 'id=5 number=1 rounds=lost' 'id=6 number=2 rounds=in_progress'
CI_LOG_RERUN_MAX=1 run_it "$RERUN" 5
check "起動の回数が上限に達していても、後の run があればそちらを案内する" 7 "" "後の run 6 (in_progress) がある"
scene 'id=5 number=1 event=pull_request branch=topic rounds=lost|success' 'id=6 number=2 event=pull_request branch=topic rounds=in_progress'
run_it "$RERUN" 5
check "PR の run にも、後の PR の run があれば起動し直さない" 7 "" "後の run 6 (in_progress) がある"
scene 'id=5 number=1 rounds=lost|success' 'id=6 number=2 event=workflow_dispatch rounds=in_progress'
run_it "$RERUN" 5
check "手で起動した後の run も、後の run に数える" 7 "" "後の run 6 (in_progress) がある"
scene 'id=5 number=9 rounds=lost|success' 'id=6 number=2 rounds=success' 'id=7 number=10 branch=other rounds=in_progress' \
  'id=8 number=11 name=Lint rounds=in_progress' 'id=9 number=12 event=pull_request rounds=in_progress'
run_it "$RERUN" 5
check "前の run・別のブランチ・別の workflow・PR の run は、後の run に数えない" 0 "5" "success (2 回目)"
scene 'id=5 number=1 branch=a/b&c rounds=lost|success' 'id=6 number=2 branch=a/b&c rounds=in_progress'
run_it "$RERUN" 5
check "ブランチの名前に記号があっても、後の run を見つける" 7 "" "後の run 6 (in_progress) がある"

scene 'id=3 number=1 rounds=success' 'id=5 number=2 rounds=lost|success' 'id=6 number=3 rounds=in_progress'
FAKE_STALE=5,6 CI_LOG_WAIT_GH_RETRIES=1 run_it "$RERUN" 5
check "後の run を探した一覧に自分自身も載っていなければ、後の run が無いとは読まず、起動し直さない" 1 "" "run 5 自身が無い"
scene 'id=5 number=2 rounds=lost|success' 'id=6 number=3 rounds=in_progress' 'id=7 number=4 rounds=skipped'
FAKE_STALE=5,6 CI_LOG_WAIT_GH_RETRIES=1 run_it "$RERUN" 5
check "一覧に、飛ばされた後の run だけがあって自分自身が載っていなくても、起動し直さない" 1 "" "run 5 自身が無い"
FAKE_STALE=5 run_it "$RERUN" 5
check "後の run を探した一覧に自分自身が載っていなくても、後の run が載っていれば案内する" 7 "" "後の run 6 (in_progress) がある"

scene 'id=5 number=1 title=v1 rounds=lost|success' 'id=6 number=2 title=v2 rounds=in_progress'
run_it "$RERUN" 5
check "run ごとに名前の違う workflow でも、後の run があれば起動し直さない" 7 "" "後の run 6 (in_progress) がある"
# Dependabot など GitHub が起こす run は、1 つの workflow の ID を複数の対象が共有する
dependabot='name=Dependabot event=dynamic title=npm_and_yarn_in'
scene "id=5 number=1 $dependabot/a_-_Update_#11 rounds=lost|success" "id=6 number=2 $dependabot/b_-_Update_#12 rounds=in_progress"
run_it "$RERUN" 5
check "Dependabot の run は、別の対象のものでも、後の run があれば起動し直さず、そのことを言う" 7 "" "後の run 6 (in_progress) がある" "別の対象の run かもしれない"
scene "id=5 number=1 $dependabot/a_-_Update_#11 rounds=lost|success" "id=6 number=2 $dependabot/b_-_Update_#12 rounds=cancelled"
run_it "$RERUN" 5
check "Dependabot の後の run が取り消されたままでも、gh run rerun を勧めない" 7 "" "取り消されたまま" "別の対象の run かもしれない"
check_not 'gh run rerun'

scene 'id=5 rounds=lost'
CI_LOG_RERUN_MAX=3 run_it "$RERUN" 5
check "上限の回数まで起動しても付かなければやめる" 6 "5 5" "3 回起動して、まだ runner が付かない"
scene 'id=5 rounds=lost|success'
CI_LOG_RERUN_MAX=0 run_it "$RERUN" 5
check "上限が 0 なら起動し直さない" 6 ""

scene 'id=5 rounds=lost|success lag=4'
run_it "$RERUN" 5
check "起動し直した直後に返る、前の回の結論を読まない" 0 "5" "success (2 回目)"
scene 'id=5 rounds=lost|queued,queued,queued,success'
run_it "$RERUN" 5
check "同じ状態が続く間は、経過を 1 回だけ出す" 0 "5"
[ "$(grep -c 'queued (2 回目)' "$FAKE/err")" -eq 1 ] || miss "queued を 1 回だけ出していない"

scene 'id=5 rounds=latenote|success'
run_it "$RERUN" 5
check "始まらなかった理由の記録がまだ無ければ、読み直してから決める" 0 "5" "記録がまだ無い" "success (2 回目)"
scene 'id=5 rounds=nonote|success'
CI_LOG_WAIT_GH_RETRIES=2 run_it "$RERUN" 5
check "理由の記録が無いままなら、起動し直さずに判定できないと言う" 1 "" "判定できない"
scene 'id=5 rounds=unsettled|success'
CI_LOG_WAIT_GH_RETRIES=0 run_it "$RERUN" 5
check "終わっていない job が残る答えでは決めない" 1 "" "判定できない"
scene 'id=5 rounds=many|success'
run_it "$RERUN" 5
check "101 個目の job が中身で落ちた run は起動し直さない" 3 "" "test: failure"
scene 'id=5 rounds=short|success'
CI_LOG_WAIT_GH_RETRIES=0 run_it "$RERUN" 5
check "job を読み切れない run は起動し直さない" 1 "" "1 までしか返らない"
scene 'id=5 rounds=mixednote|success'
CI_LOG_WAIT_GH_RETRIES=0 run_it "$RERUN" 5
check "理由の記録が無い job が混ざっていても、中身で落ちた job があれば赤と言う" 3 "" "test: failure"
scene 'id=5 rounds=nosteps|success'
run_it "$RERUN" 5
check "step の欄が無い答えでも、始まらなかった理由の記録で見分ける" 0 "5" "success (2 回目)"
scene 'id=5 name=A rounds=lost|success' 'id=6 name=B rounds=success'
FAKE_DROP='/jobs:total_count' CI_LOG_WAIT_GH_RETRIES=1 run_it "$RERUN" 5 6
check "答えに要る欄が無ければ判定できないと言い、ほかの run の結末は出す" 1 "" "答えの形が違う" "(run 6): success"
scene 'id=5 rounds=blank'
CI_LOG_WAIT_GH_RETRIES=1 run_it "$RERUN" 5
check "終わったのに結論が空なら、緑とも赤とも言わない" 1 "" "結論が空"

scene 'id=5 rounds=lost|success'
FAKE_FAIL='attempts/1/jobs:1,2' run_it "$RERUN" 5
check "gh の一時的な失敗は読み直す" 0 "5" "HTTP 502" "2 回続けて失敗" "success (2 回目)"
scene 'id=5 rounds=in_progress,in_progress,success'
FAKE_FAIL='actions/runs/5$:1,3' CI_LOG_WAIT_GH_RETRIES=1 run_it "$RERUN" 5
check "読めた回を挟んだ失敗を、続けた失敗と数えない" 0 "" "HTTP 502"
scene 'id=5 rounds=lost|success'
FAKE_FAIL='attempts/1/jobs:0' CI_LOG_WAIT_GH_RETRIES=2 run_it "$RERUN" 5
check "gh の失敗が続けば判定できないと言う" 1 "" "緑とは読まない"
check_asked 3
scene 'id=5 rounds=lost|success'
FAKE_HANG='attempts/1/jobs:1' CI_LOG_WAIT_GH_TIMEOUT=1 CI_LOG_WAIT_GH_RETRIES=20 run_it "$RERUN" 5
check "答えない gh を切って読み直す" 0 "5" "1 秒で終わらない" "success (2 回目)"
scene 'id=5 rounds=lost|success'
CI_LOG_WAIT_GH_TIMEOUT=999999999 run_it "$RERUN" 5
check "gh の 1 回の呼び出しの上限に、いちばん大きい値を渡せる" 0 "5" "success (2 回目)"

scene 'id=5 rounds=lost|in_progress,success rival=1'
run_it "$RERUN" 5
check "別の人が先に起動し直していれば、その回を待つ" 0 "" "別の人が起動し直していた" "success (2 回目)"
scene 'id=5 rounds=lost,in_progress,lost|success'
FAKE_FAIL='^run rerun:1' run_clocked 1000 9000 "$CLOCKED/scripts/ci_rerun_no_runner.py" 5
check "起動し直しに失敗した直後に、まだ走っているという古い記録が返っても、別の人が起動し直したとは読まない" 0 "5" "HTTP 502" "success (2 回目)"
scene 'id=5 name=A rounds=success' 'id=6 name=B rounds=success'
FAKE_GARBAGE='actions/runs/5$' CI_LOG_WAIT_GH_RETRIES=1 run_it "$RERUN" 5 6
check "JSON でない答えは判定できないと言い、ほかの run の結末は出す" 1 "" "答えを読めない" "(run 6): success"
scene 'id=5 rounds=success'
# /usr/bin/python3 は、標準ライブラリの pyc を本人の ~/Library/Caches/com.apple.python に書く
CI_LOG_WAIT_GH_RETRIES=0 run_it env PATH=/usr/bin:/bin PYTHONDONTWRITEBYTECODE=1 "$RERUN" 5
check "gh を起こせなければ判定できないと言う" 1 "" "gh を起こせない"
scene 'id=5 rounds=lost|success denied=1'
CI_LOG_WAIT_GH_RETRIES=2 run_it "$RERUN" 5
check "起動し直しを断られ続けたら、理由を出してやめる" 1 "" "Must have admin rights"

scene 'id=5 rounds=in_progress'
run_clocked 1000 3000 "$CLOCKED/scripts/ci_rerun_no_runner.py" 5
check "待ちの上限までに結末が出なければ、続きの待ち方を出す" 6 "" "ci-log -r 5"
# 2500 秒ごとに読むと、1 回の起動に 5000 秒かかる
slow='in_progress,in_progress'
scene "id=5 rounds=$slow,lost|$slow,lost|$slow,success"
run_clocked 2500 7200 "$CLOCKED/scripts/ci_rerun_no_runner.py" 5
check "待ちの上限は、起動し直すたびに数え直す" 0 "5 5" "success (3 回目)"
scene 'id=5 rounds=in_progress|in_progress,in_progress,success other=4000'
run_clocked 2500 7200 "$CLOCKED/scripts/ci_rerun_no_runner.py" 5
check "待ちの上限は、ほかの人が起動し直したときも数え直す" 0 "" "success (2 回目)"
scene 'id=5 rounds=in_progress|in_progress other=4000'
run_clocked 2500 7200 "$CLOCKED/scripts/ci_rerun_no_runner.py" 5
check "ほかの人が起動し直した回が終わらなければ、その回の上限で終わる" 6 "" "7200 秒待っても結末が出なかった"
check_clock 12500
scene 'id=5 name=A rounds=in_progress' 'id=6 name=B rounds=in_progress,in_progress,lost|in_progress,success'
run_clocked 1000 3000 "$CLOCKED/scripts/ci_rerun_no_runner.py" 5 6
check "待ちの上限は run ごとに数える" 6 "6" "run 5: 3000 秒待っても結末が出なかった" "B $(cut -c1-9 <<< "$HEAD_SHA") (run 6): success (2 回目)"
scene 'id=5 name=A rounds=in_progress' 'id=6 name=B rounds=in_progress'
run_clocked 1000 3000 "$CLOCKED/scripts/ci_rerun_no_runner.py" 5 6
check "2 本を待つ間は、読む間隔を 2 倍にする" 6 ""
check_clock 4000
scene 'id=5 rounds=lost|in_progress'
run_clocked 1000 3000 "$CLOCKED/scripts/ci_rerun_no_runner.py" 5
check "起動し直した回が終わらなければ、その回の上限で終わる" 6 "5" "3000 秒待っても結末が出なかった" "ci-log -r 5"

scene 'id=5 name=A rounds=success' 'id=6 name=B rounds=lost|success' 'id=7 name=C rounds=fail' 'id=8 name=D rounds=lost' 'id=9 name=E rounds=cancelled'
CI_LOG_RERUN_MAX=2 run_it "$RERUN" 5 6 7 8 9 6
check "いくつ渡しても run ごとに結末を出し、いちばん見るべき rc で終わる" 3 "6 8" "A $(cut -c1-9 <<< "$HEAD_SHA") (run 5): success"
[ "$(wc -l < "$FAKE/out")" -eq 5 ] || miss "結末の行が 5 行でない"
scene 'id=5 title=fix\n\nbody rounds=fail'
run_it "$RERUN" 5
check "run の名前に改行があっても、結末を 1 行で出す" 3 ""
check_out "fix body $(cut -c1-9 <<< "$HEAD_SHA") (run 5): runner とは別の理由で落ちた job がある (test: failure)。ログは ci-log 5"
scene 'id=5 name=A rounds=fail' 'id=6 name=B rounds=nonote'
CI_LOG_WAIT_GH_RETRIES=0 run_it "$RERUN" 5 6
check "判定できない run があれば rc=1 を先に返す" 1 ""
scene 'id=5 name=A rounds=lost' 'id=6 name=B rounds=cancelled'
CI_LOG_RERUN_MAX=1 run_it "$RERUN" 6 5
check "付かないまま終わった run は、取り消された run より先に返す" 6 ""

scene 'id=5 rounds=lost|success'
run_it "$RERUN" --once 5 2
check "--once は、渡した回より古い記録が返ったら、判定せずにその回を返す" 0 ""
check_out 1
for bad in '' 'x' '--once' '--once 1' '--once 1 2 3' '１' '--explain' '--explain 1 2'; do
  scene 'id=5 rounds=lost'
  # shellcheck disable=SC2086 # 引数の並びに分ける
  run_it "$RERUN" $bad
  check "引数の誤り: [$bad]" 2 ""
done
for bad in CI_LOG_RERUN_MAX=１ CI_LOG_RERUN_MAX=1234567890 CI_LOG_WAIT_GH_TIMEOUT=0; do
  scene 'id=5 rounds=lost'
  run_it env "$bad" "$RERUN" 5
  check "環境変数の誤りを断る: $bad" 2 "" "${bad%%=*}"
done
without=()
for name in CI_LOG_WAIT_INTERVAL CI_LOG_WAIT_TIMEOUT CI_LOG_WAIT_GH_RETRIES CI_LOG_WAIT_GH_TIMEOUT CI_LOG_RERUN_MAX; do
  without+=(-u "$name")
  scene 'id=5 rounds=success'
  run_it env -u "$name" "$RERUN" 5
  check "渡されない設定があれば、値を決めて動かずに断る: $name" 2 "" "$name は" "ci-log が渡す"
done
scene 'id=5 rounds=lost'
run_it env "${without[@]}" "$RERUN" --help
check "--help は、設定を 1 つも渡さなくても、使い方と終了コードを出す" 0 "" "使い方" "終了コード:"

# ---------- bin/ci-log から使う ----------
unset CI_LOG_WAIT_GH_RETRIES CI_LOG_WAIT_GH_TIMEOUT CI_LOG_RERUN_MAX   # 残すと、ci-log が道具へ渡し忘れても緑になる
# 道具の代わりに、渡された設定を出すだけの偽物を置いた写し
SHOWN="$WORK/shown"
mkdir -p "$SHOWN/bin" "$SHOWN/scripts"
cp "$CI_LOG" "$SHOWN/bin/ci-log"
printf '#!/bin/sh\nenv | grep "^CI_LOG_" | LC_ALL=C sort\n' > "$SHOWN/scripts/ci_rerun_no_runner.py"
chmod +x "$SHOWN/scripts/ci_rerun_no_runner.py"
# 使い方が「<名前> (<説明>。<値>)」の形で書いている値
documented="$(PATH="$WORK/fakebin:$PATH" "$CI_LOG" --help | grep -oE 'CI_LOG_[A-Z_]+ \([^()]*[0-9]\)' | sed -E 's/ \(.*[^0-9]([0-9]+)\)$/=\1/' | LC_ALL=C sort)" || documented=""
[ "$(wc -l <<< "$documented")" -eq 6 ] || { echo "FAIL: ci-log の使い方から、設定の値を 6 つ読めない: $documented" >&2; exit 1; }
blank=()
while IFS='=' read -r name _; do blank+=("$name="); done <<< "$documented"
version() { "$1" -c 'echo "$BASH_VERSION"'; }
shells=(/bin/bash)
[ "$(version bash)" = "$(version /bin/bash)" ] || shells+=(bash)   # 同じバージョンなら 2 回回さない
for sh in "${shells[@]}"; do
  scene
  run_it env -u CI_LOG_WAIT_INTERVAL -u CI_LOG_WAIT_TIMEOUT "$sh" "$SHOWN/bin/ci-log" -r 5
  check "[$sh] 指定しない設定は、使い方に書いた値で道具へ渡す" 0 ""
  check_out "$documented"
  scene
  run_it env "${blank[@]}" "$sh" "$SHOWN/bin/ci-log" -r 5
  check "[$sh] 空文字の設定は、どれも、指定しないのと同じ値で道具へ渡す" 0 ""
  check_out "$documented"
  scene 'id=5 rounds=lost'
  run_it "$sh" "$CI_LOG" -r 5
  check "[$sh] -r は、上限を指定しなければ、10 回まで起動する" 6 "5 5 5 5 5 5 5 5 5" "10 回起動して"
  scene 'id=5 rounds=in_progress'
  run_clocked 1000 "" "$sh" "$CLOCKED/bin/ci-log" -r 5
  check "[$sh] -r は、待ちの上限を指定しなければ、7200 秒まで待つ" 6 "" "7200 秒待っても結末が出なかった"

  scene 'id=5 rounds=in_progress,lost|queued,success lag=2'
  run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は起動し直して待ち続け、付いた回の結論を返す" 0 "5" "起動し直した (2 回目)"
  check_out success
  scene 'id=5 rounds=lost|fail'
  run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、付いた回が中身で落ちたら赤で終わる" 3 "5" "test: failure" "失敗ログは ci-log 5"
  check_out failure
  scene 'id=5 rounds=mixed|success'
  run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、中身で落ちた run を起動し直さない" 3 ""
  check_out failure
  scene 'id=5 rounds=lost'
  CI_LOG_RERUN_MAX=2 run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、上限の回数まで起動しても付かなければ、中身の赤とは別の rc で終わり、理由を出す" 6 "5" "まだ runner が付かない"
  check_out failure
  scene 'id=5 rounds=lost|success'
  FAKE_FAIL='/jobs:1,2' run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、赤の理由を聞けない間は赤と決めずに聞き直す" 0 "5" "HTTP 502"
  check_out success
  scene 'id=5 rounds=lost|success'
  FAKE_FAIL='/jobs:0' CI_LOG_WAIT_GH_RETRIES=2 run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、赤の理由を聞けないまま上限を超えたら、赤のまま返す" 3 "" "判定できない"
  check_out failure
  check_asked 3
  scene 'id=5 rounds=fail'
  FAKE_DROP='run view:attempt' CI_LOG_WAIT_GH_RETRIES=1 run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、何回目の起動かを読めなければ、結論を読まない" 1 "" "状態が読めない"
  check_out ""
  scene 'id=5 rounds=in_progress'
  run_clocked 1000 "" "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w は、待ちの上限を指定しなければ、7200 秒まで待つ" 6 "" "7200 秒待っても run 5 が終わらない"
  scene 'id=5 rounds=fail'
  FAKE_FAIL='/jobs:1' CI_LOG_WAIT_TIMEOUT=0 run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、赤の理由を聞けなかった回に待ちの上限が来たら、まだ終わらないとは言わずに赤を返す" 3 "" "HTTP 502" "run 5 の結論は failure"
  check_out failure
  scene 'id=5 rounds=fail'
  FAKE_FAIL='/jobs|^run view 5:2,3' run_clocked 1000 1000 "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w は、赤を読んだ後の読み取りが失敗したまま上限が来ても、まだ終わらないとは言わずに赤を返す" 3 "" "run 5 の結論は failure"
  check_out failure
  scene 'id=5 rounds=fail'
  FAKE_FAIL='/jobs|^run view 5:2,3,4' CI_LOG_WAIT_GH_RETRIES=1 run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、赤を読んだ後に gh の失敗が続いたら、判定できないとは言わずに赤を返す" 3 "" "run 5 の結論は failure"
  check_out failure
  scene 'id=5 rounds=fail,fail,in_progress'
  FAKE_FAIL='/jobs:1' run_clocked 1000 1000 "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w は、赤を読んだ後に、同じ回がまだ走っているという古い記録が返っても、赤を忘れない" 3 "" "run 5 の結論は failure"
  check_out failure
  scene 'id=5 rounds=fail|in_progress other=500'
  FAKE_FAIL='/jobs:1' run_clocked 1000 1000 "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w は、ほかの人が起動し直した回が終わらないまま上限が来ても、前の回の赤を結論にしない" 6 "" "run 5 が終わらない"
  check_out ""
  check_clock 2000
  scene 'id=5 rounds=lost|in_progress'
  FAKE_FAIL='/jobs|^run view 5:2,5,6' run_clocked 1000 2000 "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w は、起動し直した後を読めないまま上限が来ても、前の回の赤を結論にしない" 6 "5" "run 5 が終わらない"
  check_out ""
  scene 'id=5 number=1 rounds=lost' "id=6 number=2 sha=$OLD rounds=in_progress"
  FAKE_FAIL='/jobs|^run view 6:1,3,4' run_clocked 1000 1500 "$sh" "$CLOCKED/bin/ci-log" -w -f Tests
  check "[$sh] -w -f は、移った先を読めないまま上限が来ても、前の run の赤を結論にしない" 6 "" "run 6 へ移る" "run 6 が終わらない"
  check_out ""
  scene 'id=5 rounds=lost|in_progress,lost|success other=500'
  FAKE_FAIL='/jobs:1,2' CI_LOG_WAIT_GH_RETRIES=1 run_clocked 1000 9000 "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w は、ほかの人が起動し直した回に進んだら、理由を聞けなかった回数を数え直す" 0 "5"
  scene 'id=5 rounds=lost|lost|success'
  FAKE_FAIL='/jobs:1,3' CI_LOG_WAIT_GH_RETRIES=1 run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、起動し直せたら、理由を聞けなかった回数を数え直す" 0 "5 5"
  scene 'id=5 rounds=lost,lost,in_progress,lost|success'
  FAKE_FAIL='actions/runs/5$:1,3' CI_LOG_WAIT_GH_RETRIES=1 run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、読めた回を挟んだ失敗を、続けた失敗と数えない" 0 "5"
  scene 'id=5 number=1 rounds=lost' "id=6 number=2 sha=$OLD rounds=lost|success"
  FAKE_FAIL='/jobs:1,3' CI_LOG_WAIT_GH_RETRIES=1 run_it "$sh" "$CI_LOG" -w -f Tests
  check "[$sh] -w -f は、後の run へ移ったら、理由を聞けなかった回数を数え直す" 0 "6" "run 6 へ移る"
  scene "id=5 rounds=$slow,lost|$slow,lost|$slow,success"
  run_clocked 2500 7200 "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w の待ちの上限は、起動し直すたびに数え直す" 0 "5 5"
  check_out success
  scene 'id=5 rounds=in_progress|in_progress,in_progress,success other=4000'
  run_clocked 2500 7200 "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w の待ちの上限は、ほかの人が起動し直したときも数え直す" 0 ""
  check_out success
  scene 'id=5 rounds=in_progress|in_progress other=4000'
  run_clocked 2500 7200 "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w は、ほかの人が起動し直した回が終わらなければ、その回の上限で終わる" 6 "" "7200 秒待っても run 5 が終わらない"
  check_clock 12500
  scene 'id=5 number=1 rounds=in_progress,lost' "id=6 number=2 sha=$OLD rounds=in_progress"
  run_clocked 1000 2500 "$sh" "$CLOCKED/bin/ci-log" -w -f Tests
  check "[$sh] -w -f は、移った先を読んでも、待ちの上限を数え直さない" 6 "" "run 6 へ移る" "run 6 が終わらない"
  check_clock 3000
  scene 'id=5 rounds=in_progress,lost|success'
  run_clocked 1000 500 "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w は、上限を過ぎてから赤を読んでも、起動し直した回の結論を待つ" 0 "5"
  check_out success
  scene 'id=5 rounds=lost|in_progress'
  run_clocked 1000 3000 "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w は、起動し直した回が終わらなければ、その回の上限で終わる" 6 "5" "3000 秒待っても run 5 が終わらない" "打ち直すと"
  check_out ""
  scene 'id=5 rounds=lost,in_progress,lost,in_progress,lost,in_progress,lost,in_progress,lost,in_progress'
  run_clocked 1000 3000 "$sh" "$CLOCKED/bin/ci-log" -w Tests
  check "[$sh] -w は、赤と走っている途中の記録が交互に返っても、同じ回の上限を数え直さない" 3 "" "run 5 の結論は failure"
  check_clock 3000

  scene 'id=5 rounds=in_progress'
  CI_LOG_RERUN_MAX=x CI_LOG_WAIT_TIMEOUT=0 run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、起動し直す上限が整数でなければ、待つ前に断る" 2 "" "CI_LOG_RERUN_MAX"

  scene 'id=5 number=1 rounds=lost|success' "id=6 number=2 sha=$OLD rounds=in_progress,success"
  run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、後の run があれば起動し直さず rc=7" 7 "" "後の run がある" "-f を付けると"
  check_out failure
  scene 'id=5 number=1 rounds=lost|success' "id=6 number=2 sha=$OLD rounds=in_progress,success"
  run_it "$sh" "$CI_LOG" -w -f Tests
  check "[$sh] -w -f は、後の run があれば起動し直さずにそちらへ移る" 0 "" "run 6 へ移る"
  check_out success
  scene 'id=5 number=1 rounds=lost|success' "id=6 number=2 sha=$OLD rounds=lost|success"
  run_it "$sh" "$CI_LOG" -w -f Tests
  check "[$sh] -w -f は、移った先も runner が付かなければ起動し直す" 0 "6" "run 6 へ移る" "起動し直した (2 回目)"
  check_out success
  scene 'id=5 number=1 rounds=lost|lost|success' "id=6 number=2 sha=$OLD after=5.2 rounds=in_progress,success"
  run_it "$sh" "$CI_LOG" -w -f Tests
  check "[$sh] -w -f は、起動し直した後に離れても、移った先の 1 回目の結論を読む" 0 "5" "run 6 へ移る"
  check_out success
  scene 'id=5 rounds=lost|queued,success taken=1'
  run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、赤を読んだ直後に別の人が起動し直していれば、それを待つ" 0 ""
  check_out success
  scene 'id=5 rounds=startup|cancelled taken=1'
  run_it "$sh" "$CI_LOG" -w Tests
  check "[$sh] -w は、赤を読んだ直後に別の人が起動し直した回がもう終わっていれば、その回の結論を返す" 7 "" "取り消された"
  check_out cancelled

  scene 'id=5 rounds=lost|success'
  run_it "$sh" "$CI_LOG" -r 5
  check "[$sh] -r は渡した run を起動し直して待つ" 0 "5" "success (2 回目)"
  scene "id=3 number=2 name=Head sha=$OLD rounds=lost" "id=4 number=1 name=Old sha=$OLD rounds=lost|success" "id=5 number=1 name=Fixed sha=$OLD rounds=lost" \
    'id=6 number=2 name=Fixed rounds=success' 'id=7 number=3 name=Head rounds=lost|success' \
    "id=8 number=4 name=Elsewhere sha=$AHEAD rounds=lost" "id=9 number=5 name=Absent sha=$ABSENT rounds=lost"
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は ID が無ければ、HEAD から辿れる commit でまだ赤い workflow の run を全部見る" 0 "7 4"
  [ "$(wc -l < "$FAKE/out")" -eq 2 ] || miss "赤い run だけを渡していない"
  scene 'id=5 rounds=success'
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は赤い run が無ければ、見た範囲と一緒にそう言って rc=0" 0 "" "直近 200 本の run の中に" "赤いままの workflow はありません"
  scene 'id=5 rounds=lost|queued,success'
  CI_LOG_WAIT_TIMEOUT=0 run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、待ちの上限までに結末が出なければ rc=6" 6 "5" "0 秒待っても結末が出なかった"
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r を ID なしで打ち直すと、走り直している run の続きを待つ" 0 "5" "(run 5): success (2 回目)"
  scene 'id=5 number=1 rounds=lost|success' 'id=6 number=2 rounds=in_progress,success' 'id=7 number=3 rounds=in_progress,success'
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、赤の後に始まった run がまだ走っていれば、いちばん新しいものの結末を待つ" 0 "" "(run 7): success"
  scene 'id=5 number=1 rounds=lost|success' 'id=6 number=2 rounds=cancelled'
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、赤の後の run が取り消されたままでも、赤が無いとは言わない" 7 "" "gh run rerun 6"
  scene 'id=5 number=1 rounds=success' 'id=6 number=2 rounds=cancelled'
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、取り消された run を赤に数えず、数えていないと言う" 0 "" "取り消されたままの run は、結論が無いので数えない"
  scene 'id=5 number=1 rounds=success' 'id=6 number=2 rounds=in_progress'
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、最後の結論が緑なら、走っている run があっても待たない" 0 "" "赤いままの workflow はありません"
  for word in skipped neutral; do
    scene "id=5 number=1 sha=$OLD rounds=fail" "id=6 number=2 rounds=$word"
    run_it "$sh" "$CI_LOG" -r
    check "[$sh] -r は、赤の後の run が何も確かめずに終わっていたら ($word)、赤が消えたとは言わない" 3 "" "(run 5)"
  done
  scene "id=5 number=1 sha=$OLD rounds=fail" "id=6 number=2 event=pull_request branch=topic sha=$SIDE rounds=success"
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、赤の commit を含まない PR の run が緑でも、赤を見落とさない" 3 "" "(run 5)"
  scene "id=5 number=1 sha=$OLD rounds=fail" "id=6 number=2 event=pull_request branch=topic sha=$SIDE rounds=in_progress,success"
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、赤の commit を含まない PR の run が走っていても、赤の代わりにしない" 3 "" "(run 5)"
  scene "id=5 number=1 sha=$OLD rounds=fail" "id=6 number=2 event=pull_request branch=topic sha=$SIDE rounds=in_progress,success" \
    'id=7 number=3 rounds=in_progress,success' "id=8 number=4 event=pull_request branch=topic sha=$SIDE rounds=in_progress,success"
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、PR を取り込んだ後の run が走っていれば、その結末を待つ" 0 "" "(run 7): success"
  scene "id=5 number=1 sha=$OLD rounds=fail" "id=6 number=2 event=pull_request branch=topic sha=$SIDE rounds=lost|success"
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、同じ workflow に別々の赤が 2 つあれば、どちらの結末も出す" 3 "6" "(run 5)" "(run 6): success (2 回目)"
  scene "id=5 number=1 sha=$OLD rounds=fail" "id=6 number=2 event=pull_request branch=topic sha=$SIDE rounds=fail" 'id=7 number=3 rounds=in_progress'
  run_it "$sh" "$CI_LOG"
  check "[$sh] 引数なし: 別々の赤を 1 つの走っている run が確かめているなら、その run を 1 回だけ出す" 0 "" "head  (走っている途中。待つなら ci-log -r 7)"
  [ "$(grep -c '(.*ci-log' "$FAKE/err")" -eq 1 ] || miss "2 行以上出した"
  scene "id=5 number=1 event=pull_request branch=topic sha=$SIDE rounds=fail" 'id=6 number=2 rounds=success'
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、PR の赤を、取り込んだ後の run が緑なら赤に数えない" 0 "" "赤いままの workflow はありません"
  scene "id=5 number=1 sha=$OLD rounds=fail" "id=6 number=2 sha=$AHEAD rounds=success"
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、HEAD からは辿れない commit の run が緑でも、赤を見落とさない" 3 "" "(run 5)"
  scene "id=5 number=1 sha=$OLD rounds=fail" "id=6 number=2 sha=$AHEAD rounds=in_progress,success"
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、HEAD からは辿れない commit の run が走っていても、赤の代わりにしない" 3 "" "(run 5)"
  scene "id=5 sha=$AHEAD rounds=fail"
  run_it "$sh" "$CI_LOG"
  check "[$sh] 引数なし: HEAD から辿れる commit の run が無ければ、赤い workflow があるとは言わない" 0 "" "に失敗した run はありません"
  check_not 'まだ緑になっていない'
  scene "id=5 sha=$OLD rounds=fail"
  git -C "$REPO" update-ref HEAD "$BROKEN"
  run_it "$sh" "$CI_LOG" -r
  git -C "$REPO" update-ref HEAD "$HEAD_SHA"
  check "[$sh] -r は、HEAD の履歴を読めなければ、赤い run が無いとは言わない" 1 "" "$ABSENT"
  check_not '赤いままの workflow はありません'
  scene "id=5 number=1 name=Deploy event=workflow_dispatch title=v1 sha=$OLD rounds=fail" 'id=6 number=2 name=Deploy event=workflow_dispatch title=v2 rounds=success'
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、run ごとに名前の違う workflow でも、後の run が緑なら赤に数えない" 0 "" "赤いままの workflow はありません"
  scene "id=5 name=Same wid=1 sha=$OLD rounds=fail" 'id=6 name=Same wid=2 rounds=success'
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、同じ名前の別の workflow が緑でも、赤を見落とさない" 3 "" "(run 5)"
  scene "id=5 number=1 $dependabot/a_#11 sha=$OLD rounds=fail" "id=6 number=2 $dependabot/a|b_#12 rounds=success"
  run_it "$sh" "$CI_LOG"
  check "[$sh] 引数なし: Dependabot の赤は、別の対象が緑でも、対象の名前で出す" 0 "" "まだ緑になっていない" "npm and yarn in/a #11 "
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、Dependabot の別の対象が緑でも、赤を見落とさない" 3 "" "(run 5)"
  scene "id=5 number=1 $dependabot/a_#1_-_Update_#11 rounds=fail" "id=6 number=2 $dependabot/a_#1_-_Update_#12 rounds=success"
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、Dependabot の同じ対象の後の run が緑なら赤に数えない" 0 "" "赤いままの workflow はありません"
  for name in CodeQL CodeQL-Code-Quality; do
    scene "id=5 number=1 name=$name event=dynamic title=Scheduled sha=$OLD rounds=fail" "id=6 number=2 name=$name event=dynamic title=Push_on_master rounds=success"
    run_it "$sh" "$CI_LOG" -r
    check "[$sh] -r は、$name の後の run が緑なら、起動のきっかけが違っても赤に数えない" 0 "" "赤いままの workflow はありません"
  done
  scene
  run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、run の一覧が空なら、赤い run が無いとは言わない" 1 "" "一覧が空"
  run_it "$sh" "$CI_LOG"
  check "[$sh] 引数なし: run の一覧が空なら、失敗した run が無いとは言わない" 1 "" "一覧が空"
  check_not '失敗した run はありません'
  for word in timedout startup; do
    scene "id=5 rounds=$word"
    run_it "$sh" "$CI_LOG" -r
    check "[$sh] -r は、failure でない赤 ($word) も赤に数える" 3 ""
    run_it "$sh" "$CI_LOG"
    check "[$sh] 引数なし: failure でない赤 ($word) も失敗した run に数える" 0 "" "FAILED: Tests (run 5)"
  done
  scene "id=5 name=A sha=$OLD rounds=fail" 'id=7 name=B rounds=lost|success'
  run_it "$sh" "$CI_LOG" 5 -r
  check "[$sh] -r より先に書いた ID も受け取る" 3 "" "test: failure"
  for bad in '-l -r' '-a -r 5' '-r --once 5 1' '-r -h' '5 6' '5 6 -r'; do
    scene 'id=5 rounds=lost|success' 'id=6 name=B rounds=lost|success'
    # shellcheck disable=SC2086 # 引数の並びに分ける
    run_it "$sh" "$CI_LOG" $bad
    check "[$sh] 読み捨てることになる引数の並びを断る: ci-log $bad" 2 ""
  done
  scene 'id=5 rounds=lost'
  GIT_CEILING_DIRECTORIES="$WORK" REPO="$WORK/outside" run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は、git の repo の外では、赤い run が無いとは言わない" 1 "" "git リポジトリではありません"
  scene 'id=5 rounds=lost'
  FAKE_FAIL='^run list:0' run_it "$sh" "$CI_LOG" -r
  check "[$sh] -r は一覧を読めなければ、赤い run が無いとは言わない" 1 "" "gh run list に失敗"

  scene 'id=5 rounds=lost'
  run_it "$sh" "$CI_LOG" 5
  check "[$sh] run の ID: runner が付かなかった run では、そう言って -r を案内する" 0 "" "runner が付かずに始まらなかった job: lint" "ci-log -r 5"
  check_out ""
  check_not '失敗した job はありません'
  scene 'id=5 rounds=lost'
  FAKE_FAIL='actions/workflows:0' run_it "$sh" "$CI_LOG" 5
  check "[$sh] run の ID: 後の run があるかを聞けなくても、分かっている理由は出す" 1 "" "runner が付かずに始まらなかった job: lint" "HTTP 502"
  scene 'id=5 number=1 rounds=lost' 'id=6 number=2 rounds=success'
  run_it "$sh" "$CI_LOG" 5
  check "[$sh] run の ID: 後の run があれば、起動し直しでなくそちらを案内する" 0 "" "後の run 6 (success) がある"
  scene 'id=5 rounds=fail'
  run_it "$sh" "$CI_LOG" 5
  check "[$sh] run の ID: 中身で落ちた run はログを出す" 0 ""
  check_out "失敗ログ of 5"
  scene 'id=5 rounds=cancelled'
  run_it "$sh" "$CI_LOG" 5
  check "[$sh] run の ID: 取り消された run は、止められた理由を出す" 0 "" "Canceling since"
  scene 'id=5 rounds=success'
  run_it "$sh" "$CI_LOG" 5
  check "[$sh] run の ID: 成功した run には失敗した job が無いと言う" 0 "" "失敗した job はありません"
  scene 'id=5 rounds=nojobs'
  run_it "$sh" "$CI_LOG" 5
  check "[$sh] run の ID: job を作る前に落ちた run に、失敗した job が無いとだけ言わない" 0 "" "結論は failure だが、落ちた job が無い"
  scene 'id=5 rounds=partial'
  run_it "$sh" "$CI_LOG" 5
  check "[$sh] run の ID: 途中の job でログが切れたら、取れた分を出して rc で知らせる" 1 "" "log not found: 2"
  check_out "失敗ログ of 5"
  scene 'id=5 rounds=in_progress'
  run_it "$sh" "$CI_LOG" 5
  check "[$sh] run の ID: まだ走っている run に、失敗した job が無いとは言わない" 1 "" "still in progress"

  scene 'id=5 name=A rounds=lost' 'id=6 name=B rounds=fail'
  run_it "$sh" "$CI_LOG"
  check "[$sh] 引数なし: runner が付かなかった run の理由と、中身で落ちた run のログを両方出す" 0 "" "ci-log -r 5" "失敗ログ of 6"
  scene "id=4 name=Red sha=$OLD rounds=lost" "id=5 number=1 name=Again sha=$OLD rounds=lost|in_progress" "id=6 number=1 name=Next sha=$OLD rounds=fail" \
    'id=7 number=2 name=Next rounds=in_progress' "id=8 name=Green sha=$OLD rounds=success"
  printf 2 > "$FAKE/round.5"
  run_it "$sh" "$CI_LOG"
  check "[$sh] 引数なし: 緑になっていない workflow を、走っている途中のものも含めて出す" 0 "" "まだ緑になっていない" "old  (ci-log 4)" "old  (走っている途中。待つなら ci-log -r 5)" "head  (走っている途中。待つなら ci-log -r 7)"
  check_not Green
  scene 'id=5 name=A rounds=skipped' 'id=6 name=B rounds=cancelled' 'id=7 name=C rounds=in_progress' 'id=8 name=D rounds=success'
  run_it "$sh" "$CI_LOG"
  check "[$sh] 引数なし: 飛ばされた・取り消された・まだ走っている run を、失敗した run に数えない" 0 "" "に失敗した run はありません"
  check_not 'まだ緑になっていない'
  scene 'id=5 title= rounds=fail'
  run_it "$sh" "$CI_LOG"
  check "[$sh] 引数なし: 名前が空の run の赤も見落とさず、結論を名前と取り違えない" 0 "" "FAILED:  (run 5)" "失敗ログ of 5"
  scene 'id=5 name=A title=fix\n\nbody rounds=fail' 'id=6 name=B title=ok\n\nbody rounds=success'
  run_it "$sh" "$CI_LOG"
  check "[$sh] 引数なし: 名前に改行のある run を、別の run と取り違えない" 0 "" "FAILED: fix body (run 5)" "失敗ログ of 5"
  scene 'id=5 name=A rounds=fail' 'id=6 name=B rounds=fail'
  FAKE_FAIL='run view 6 --log-failed:0' run_it "$sh" "$CI_LOG"
  check "[$sh] 引数なし: 1 本のログを読めなくても、残りの run のログを出して rc で知らせる" 1 "" "失敗ログ of 5"
done

if (( fails )); then
  echo "FAIL: $fails 件" >&2
  exit 1
fi
echo "OK ci-log の起動し直し ($passes 件。bash $(for sh in "${shells[@]}"; do version "$sh"; done | paste -sd ' ' -))"
tt_reached_end
