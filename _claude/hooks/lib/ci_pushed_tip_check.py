"""Stop hook の本体: このセッションが push した先端の commit の CI を引き、赤なら 1 run につき 1 回だけ止めて完了の報告に書かせる。

なぜ: 「CI を待たずに push を重ね、完了の報告の前に ci-log を 1 回打つ」の 1 回を忘れ、赤いまま完了を報告した (retro 814・1015・689)。
知らせ方はユーザー決定 (2026-12-04): 赤は block、走っている・取り消し・判定できないは systemMessage でユーザーにだけ出す。
対象は有効化のファイル (.claude/ci-check-on-stop) を commit した repo だけ (CI が赤いのが普通の repo で毎回知らせると読まれなくなる)。

拾う push: このセッションの Bash の呼び出しのうち push しうるコマンド (PUSH_CMD) を打ってから終わるまでの時刻の窓に入る、
remote-tracking の ref の reflog の「update by push」の行 (transcript に出ない push も拾うため。bin/land は出力を変え、push をログへ落とす作法もある)。
そのうち、push の出力の形 (PUSHED_SHA: `land: pushed <sha>`・issue_claim の「push した (<sha>」・git push の `<old>..<new> … ->`・--porcelain の行) で
新しい側に sha が出た先端だけを自分の push と読む。窓に入った他のセッションの push は、自分の出力では古い側 (old..) か取り込みの行にしか出ない。
読む出力は Bash の結果と、push のコマンドの結果が指すハーネスの出力のファイル (背景のコマンド・大きすぎて先頭だけ載せた出力) の末尾。
背景のコマンドの窓は完了の通知まで (transcript_bash.end_of)。
窓に入る自分の先端は全部、新しい順に見る (後の push が issues/ だけで CI を起動しないと、前の先端の赤が最後の先端に出ない。
時間の上限で打ち切るときは古い先端から落ちる)。run は branch の一覧 (1 回) から取り、一覧が push の時刻まで届いていなければ同じ branch と commit で引く。
push から PENDING_SEC を過ぎ、全部の run が終わり、判定できない・最後の先端の取り消しが無い先端は、緑の workflow を印 (KIND_DONE) に残して
次の Stop から gh を引かない (赤は run の印で知らせ済みになる)。同じ sha でも push 先によって起動する workflow が違うので、終わりの印は push 先ごとに持つ。
判定 (先端ごと・workflow ごとに、その commit の最後の run):
  赤 (failure・timed_out・startup_failure) → block。印は run の ID で、同じ run は 1 セッション 1 回 (block の続きの Stop でも止める。
    印があるので同じ赤で繰り返さない。印を書けないときは繰り返さないよう止めずに systemMessage に出す)。同じ branch の自分の後の先端で同じ workflow が緑になっていれば黙る (直した後の赤で止めない)
  走っている → systemMessage。印は付けない (次の Stop でもう一度見る)
  取り消し (branch ごとに最後の自分の先端だけ) → 同じ branch の後の run のうち、先端を祖先に持つ commit の run を見る。緑なら黙る。
    赤なら他人の commit が原因かもしれないので block せず「判定できない」と systemMessage。まだ無い・走っているなら「後の run を待っている」。
    時間の上限が近く見られなければ「判定できない」。
    前の先端の取り消しは、自分の後の push で取り消されたものが大半なので黙る
  action_required・stale → 「判定できない」と systemMessage
  緑 → 黙る。run が 1 本も無い → push から PENDING_SEC 以内なら「run がまだ無い」と systemMessage、過ぎたら黙る (paths filter で起動しない push)

検出しないもの (承知の上): 窓に入った他のセッションの push で、その sha が push の出力の形で自分の出力に出たもの (他人の push のログを cat した等) を
自分の push と読む / push の出力を出さない push (-q・出力をログへ落として読まない・ハーネスの出力のファイルが消えた後) と、新しい branch への push
(出力に sha が出ない) / reflog を残さない設定 (core.logAllRefUpdates=false・reftable) の repo / transcript に dir の出ない repo
(cwd が repo の外で、push の後に worktree を消した等) への push / サブエージェントが打った push / PUSH_CMD に当たらない push (関数・alias・別名のスクリプトの中) /
同じ commit の後の run が緑になると前の赤 (再実行で消えた赤) を見ない / 他人の commit を fetch していない手元では、取り消しの後の run の commit を祖先と
判定できず「後の run を待っている」が出続ける。
PUSH_CMD は広く取る (cat bin/land も当たる): push でないコマンドの窓は短く、そこに入った先端も push の出力の照合で落ちるので、取りこぼしより安い。
止めない: 環境変数 CLAUDE_STOP_CI_CHECK=off・有効化のファイルの無い repo・GitHub でない remote・push していないセッション。
gh が無い・失敗した・時間の上限を越えたときは warn を残して黙る (session_marks の claude-hook-marks.log)。
🚨 どの失敗も hook を止めない (exit 0)。
"""
import json
import os
import re
import subprocess
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import session_marks  # noqa: E402
import transcript_bash  # noqa: E402
from transcript_bash import git, repos_of  # noqa: E402

MARKS = "claude-ci-pushed-tip.marks"
KIND = "run"
KIND_DONE = "done"  # 値は [GitHub の repo, remote, branch, sha, 緑の workflow の列] の JSON
MARKER = os.path.join(".claude", "ci-check-on-stop")
# コマンドの位置に限らない (for ... do git push・if ! git push・bash scripts/issue_claim.sh・引用符を含む git -c の値を取りこぼさない)
PUSH_CMD = re.compile(r"\bgit\b(?:[^\n]|\\\n)*\bpush\b|\bland\b|issue_claim")  # \ で継いだ行もまたぐ
# 新しい側の sha (bin/land・scripts/issue_claim.sh の出力の文面と、git push の出力)
PUSHED_SHA = re.compile(r"land: pushed ([0-9a-f]{7,40})|を claim して \S+ へ push した \(([0-9a-f]{7,40})"
                        r"|[0-9a-f]{7,40}\.\.\.?([0-9a-f]{7,40})[ \t]+\S+[ \t]+->[ \t]|:refs/heads/\S+\t[0-9a-f]{7,40}\.\.\.?([0-9a-f]{7,40})")
GITHUB_SLUG = re.compile(r"github\.com(?:-[\w.-]+)?[:/]+([^/\s]+/[^/\s]+?)(?:\.git)?/?$")  # github.com-<別名> (ssh の Host) も
REFLOG_SLACK = 2  # 秒。transcript の時刻と reflog の時刻 (秒の単位) の丸めの差
PENDING_SEC = 300
CLOCK_SKEW_SEC = 60  # 手元の時計 (reflog) と GitHub の時計 (createdAt) のずれの見込み
# settings の timeout (30 秒) より短く置き、越えたら残りを見ずに出せるものを出す。環境変数はテストが上限を短くするため
BUDGET_SEC = float(os.environ.get("CLAUDE_STOP_CI_BUDGET_SEC") or 20)
BRANCH_LIMIT = 100
RED = ("failure", "timed_out", "startup_failure")
UNKNOWN = ("action_required", "stale")


def push_windows(calls, now):
    """push しうる呼び出しの (打った時刻, 終わった時刻)"""
    out = []
    for c in calls:
        t1 = transcript_bash.end_of(c, now)
        if c.t0 is not None and t1 is not None and PUSH_CMD.search(c.cmd):
            out.append((c.t0, t1))
    return out


def own_shas(calls):
    """自分の push の出力に新しい側として出た sha の先頭 7 字"""
    texts = [c.text for c in calls]
    texts += [transcript_bash.read_tail(p) for c in calls if PUSH_CMD.search(c.cmd) for p in transcript_bash.output_files(c.text)]
    return {g[:7] for t in texts for m in PUSHED_SHA.findall(t) for g in m if g}


def pushed_tips(common, windows, own):
    """repo の remote-tracking の reflog のうち、窓に入る「update by push」の行で sha が own (own_shas) にあるもの
    → [(remote, branch, 時刻, sha)] (新しい順。同じ先端は最後の 1 つ)"""
    base = os.path.join(common, "logs", "refs", "remotes")
    tips = []
    for d, _, files in os.walk(base):
        for name in files:
            path = os.path.join(d, name)
            ref = os.path.relpath(path, base)
            remote, _, branch = ref.partition(os.sep)
            if not branch:
                continue
            try:
                with open(path, encoding="utf-8", errors="replace") as f:
                    lines = f.read().splitlines()
            except OSError:
                continue
            for line in lines:
                head, _, msg = line.partition("\t")
                parts = head.split()
                if msg != "update by push" or len(parts) < 4:
                    continue
                try:
                    ts = int(parts[-2])
                except ValueError:
                    continue
                if parts[1][:7] in own and any(t0 - REFLOG_SLACK <= ts <= t1 + REFLOG_SLACK for t0, t1 in windows):
                    tips.append((remote, branch.replace(os.sep, "/"), ts, parts[1]))
    last = {}
    for t in tips:
        if (t[0], t[1], t[3]) not in last or t[2] > last[(t[0], t[1], t[3])][2]:
            last[(t[0], t[1], t[3])] = t
    return sorted(last.values(), key=lambda t: -t[2])


STARTED = time.monotonic()


class Budget:
    """上限はプロセスの起動から数える (transcript・出力のファイルの読み込みも settings の timeout の内側で走る)"""

    def __init__(self, sec):
        self.end = STARTED + sec

    def left(self):
        return self.end - time.monotonic()


def gh_runs(rep, slug, args, budget):
    """gh run list の結果の列。失敗・時間切れは None (warn を残す)。-R で repo を名指しする (gh の既定の repo の設定に頼らない)"""
    left = budget.left()
    if left <= 1:
        session_marks.warn("ci-pushed-tip-check: 時間の上限で gh を呼ばずに終えた: %s" % rep)
        return None
    gh = os.environ.get("CLAUDE_STOP_CI_GH") or "gh"
    try:
        p = subprocess.run([gh, "run", "list", "-R", slug, *args, "--json", "databaseId,workflowName,status,conclusion,headSha,createdAt"],
                           cwd=rep, capture_output=True, text=True, timeout=min(10, left))
    except (OSError, subprocess.SubprocessError) as e:
        session_marks.warn("ci-pushed-tip-check: gh を呼べない (%r): %s" % (e, rep))
        return None
    if p.returncode != 0:
        session_marks.warn("ci-pushed-tip-check: gh run list が rc=%d (%s): %s" % (p.returncode, p.stderr.strip()[:200], rep))
        return None
    try:
        runs = json.loads(p.stdout)
    except ValueError:
        session_marks.warn("ci-pushed-tip-check: gh run list の出力が JSON でない: %s" % rep)
        return None
    return [r for r in runs if isinstance(r, dict)] if isinstance(runs, list) else None


def latest_per_workflow(runs):
    last = {}
    for r in runs:
        w = r.get("workflowName") or "?"
        if w not in last or str(r.get("createdAt")) > str(last[w].get("createdAt")):
            last[w] = r
    return last


def descends(rep, sha, head):
    return git(rep, ["merge-base", "--is-ancestor", sha, head]) is not None


class Branch:
    """1 つの repo・branch への自分の push。branch の run の一覧は要るときに 1 回だけ引く"""

    def __init__(self, rep, slug, branch, budget):
        self.rep, self.slug, self.branch, self.budget = rep, slug, branch, budget
        self._runs, self._got = None, False

    def runs(self):
        if not self._got:
            self._runs, self._got = gh_runs(self.rep, self.slug, ["--branch", self.branch, "--limit", str(BRANCH_LIMIT)], self.budget), True
        return self._runs

    def commit_runs(self, sha, pushed_at):
        """先端の run の列。branch の一覧が push の時刻まで届いていなければ (一覧に一部の run しか無いことがある) commit で引く。gh が使えなければ None"""
        listed = self.runs()
        if listed is not None:
            created = [transcript_bash.epoch(r.get("createdAt")) for r in listed]
            # 時刻を読めない run があれば届いたかを決めない。pushed_at は手元の時計なので、GitHub の時計とのずれを CLOCK_SKEW_SEC だけ見込む
            reached = None not in created and min(created, default=0) < pushed_at - CLOCK_SKEW_SEC
            if len(listed) < BRANCH_LIMIT or reached:
                return [r for r in listed if r.get("headSha") == sha]
        return gh_runs(self.rep, self.slug, ["--branch", self.branch, "--commit", sha, "--limit", "100"], self.budget)


def judge(br, sha, pushed_at, newest):
    """(赤の run の列 [(workflow, ID)], systemMessage の行の列, workflow → 最後の run)。gh が使えなければ None。
    newest: branch の最後の自分の先端か (取り消しはそれだけで見る)"""
    runs = br.commit_runs(sha, pushed_at)
    if runs is None:
        return None
    if not runs:
        return [], (["run がまだ無い (push から %d 秒)" % (time.time() - pushed_at)] if time.time() - pushed_at < PENDING_SEC else []), {}
    last = latest_per_workflow(runs)
    red, running, cancelled, unknown = [], [], [], []
    for w, r in sorted(last.items()):
        if r.get("status") != "completed":
            running.append(w)
        elif r.get("conclusion") in RED:
            red.append((w, r.get("databaseId")))
        elif r.get("conclusion") in UNKNOWN:
            unknown.append("%s (%s。run %s)" % (w, r.get("conclusion"), r.get("databaseId")))
        elif r.get("conclusion") == "cancelled" and newest:
            cancelled.append((w, str(r.get("createdAt"))))
    notes = []
    if running:
        notes.append("走っている: " + ", ".join(running))
    waiting = []
    for w, created in cancelled:
        later = br.runs()
        if later is None:
            unknown.append(w + " (後の run を引けない)")
            continue
        if br.budget.left() <= 5:  # descends の git (上限 4 秒) を呼べない
            unknown.append(w + " (時間の上限で後の run を見ていない)")
            continue
        cands = [r for r in later if r.get("workflowName") == w and str(r.get("createdAt")) > created
                 and r.get("headSha") and r.get("headSha") != sha and descends(br.rep, sha, r["headSha"])]
        done = [r for r in cands if r.get("status") == "completed" and r.get("conclusion") != "cancelled"]
        if done:
            after = max(done, key=lambda r: str(r.get("createdAt")))
            if after.get("conclusion") in RED:
                unknown.append("%s (後の commit %s の run %s が赤。自分の変更が原因かは分からない)" % (w, after["headSha"][:9], after.get("databaseId")))
        else:
            waiting.append(w)
    if waiting:
        notes.append("取り消し (後の run を待っている): " + ", ".join(waiting))
    if unknown:
        notes.append("判定できない: " + "; ".join(unknown))
    return red, notes, last


def settled(runs_last, pushed_at, newest):
    """もう変わらない先端か: push から PENDING_SEC を過ぎ、全部の run が終わり、判定できないが無い。
    run があっても時間を待つ: workflow ごとに run が作られる時刻はずれ、一部の workflow の run だけが先に一覧に出る。
    取り消しは、最後の先端では後の run を待つので終わりと見ない (前の先端の取り消しは judge が見ない)"""
    if time.time() - pushed_at < PENDING_SEC:
        return False
    pending = UNKNOWN + (("cancelled",) if newest else ())
    return all(r.get("status") == "completed" and r.get("conclusion") not in pending for r in runs_last.values())


def github_slug(rep, remote):
    url = (git(rep, ["remote", "get-url", remote]) or "").strip()
    m = GITHUB_SLUG.search(url)
    if not m and "github" in url:
        session_marks.warn("ci-pushed-tip-check: GitHub らしい remote から repo を取れない (%s): %s" % (url, rep))
    return m.group(1) if m else None


def main():
    if os.environ.get("CLAUDE_STOP_CI_CHECK", "").lower() in ("off", "0", "false"):
        return 0
    try:
        data = json.load(sys.stdin)
    except ValueError:
        return 0
    if not isinstance(data, dict):
        return 0
    transcript = data.get("transcript_path") or ""
    if not transcript or not os.path.isfile(transcript):
        return 0
    read = transcript_bash.bash_calls(transcript)
    if read is None:
        return 0
    calls, all_dirs, assistants = read
    if assistants == 0:
        session_marks.warn("ci-pushed-tip-check: transcript に assistant の行が無い (形式が変わった疑い): %s" % transcript)
        return 0
    windows = push_windows(calls, time.time())
    if not windows:
        return 0
    own = own_shas(calls)
    session = session_marks.safe_session(data.get("session_id"))
    marks_path = session_marks.path_of(MARKS)
    marks = session_marks.load(marks_path, session)
    seen = {v for k, v in marks if k == KIND}
    done = {}
    for k, v in marks:
        if k == KIND_DONE:
            try:
                # 旧版の [sha, greens] は push 先を復元できないので、印が無いものとして引き直す。
                slug, remote, branch, sha, greens = json.loads(v)
                done[slug, remote, branch, sha] = {w: {"status": "completed", "conclusion": "success"} for w in greens}
            except (ValueError, TypeError):
                continue
    new_done = []
    budget = Budget(BUDGET_SEC)
    blocks, notes, fresh_ids = [], [], []
    dirs = ([data["cwd"]] if data.get("cwd") else []) + all_dirs
    for common, rep in repos_of(list(dict.fromkeys(dirs))).items():
        if budget.left() <= 0:  # 残りの repo の git (各 4 秒まで) を足すと、印を書いて出す前に settings の timeout で切られうる
            session_marks.warn("ci-pushed-tip-check: 時間の上限で残りの repo を見ずに終えた: %s" % rep)
            break
        tips = pushed_tips(common, windows, own)
        if not tips:
            continue
        top = (git(rep, ["rev-parse", "--show-toplevel"]) or rep).strip()
        if not os.path.isfile(os.path.join(top, MARKER)):
            continue
        name = os.path.basename(top)
        branches = {}
        for remote, branch, _, sha in tips:
            if (remote, branch) not in branches:
                slug = github_slug(rep, remote)
                branches[(remote, branch)] = Branch(rep, slug, branch, budget) if slug else None
        judged = []  # (remote, branch, sha, 赤, workflow → 最後の run)。新しい順
        visited = set()
        for remote, branch, ts, sha in tips:
            br = branches[(remote, branch)]
            newest = (remote, branch) not in visited
            visited.add((remote, branch))
            if br is None:
                continue
            key = (br.slug, remote, branch, sha)
            if key in done:  # 前の Stop で終わりを見た先端。緑の workflow だけを、前の赤を黙らせる材料に残す
                judged.append((remote, branch, sha, [], done[key]))
                continue
            got = judge(br, sha, ts, newest)
            if got is None:
                continue
            red, extra, last = got
            judged.append((remote, branch, sha, red, last))
            if settled(last, ts, newest):
                greens = sorted(w for w, r in last.items() if r.get("conclusion") == "success")
                new_done.append(json.dumps([*key, greens], ensure_ascii=False))
            if extra:
                notes.append("%s %s (%s/%s): %s" % (name, sha[:9], remote, branch, " / ".join(extra)))
        for i, (remote, branch, sha, red, _) in enumerate(judged):
            later = [j[4] for j in judged[:i] if (j[0], j[1]) == (remote, branch)]
            fixed = {w for last in later for w, r in last.items() if r.get("status") == "completed" and r.get("conclusion") == "success"}
            fresh = [(w, rid) for w, rid in red if str(rid) not in seen and w not in fixed]
            if fresh:
                fresh_ids.extend(str(rid) for _, rid in fresh)
                blocks.append("%s %s (%s/%s):\n" % (name, sha[:9], remote, branch) + "\n".join("- %s: run %s" % (w, rid) for w, rid in fresh))
    out = {}
    # 止める前に印を書き、書けたときだけ止める (書けないまま止めると、続きの Stop でも同じ赤で止め続ける)。
    # 書けるかを先に試す形にしない: 開けても lock・ENOSPC で put が失敗する
    # 印から出力までの間で切られると、知らせていない run に印が残る。上限 (BUDGET_SEC) を起動から数え、過ぎたら gh と残りの repo を見ずにここへ来る
    # (settings の timeout との差は、上限を過ぎた後に 1 回走りうる git (各 4 秒まで) の分)
    failed = [i for i in dict.fromkeys(fresh_ids)
              if not session_marks.put(marks_path, session, KIND, i, on_warn=lambda m: session_marks.warn("ci-pushed-tip-check: " + m))]
    blocking = bool(blocks) and not failed
    if blocks and not blocking:
        notes.append("赤 (印を書けないので止めない): " + " | ".join(b.replace("\n", " ") for b in blocks))
    if notes:
        out["systemMessage"] = "CI (このセッションが push した先端): " + " | ".join(notes)
    if blocking:
        out["decision"] = "block"
        out["reason"] = (
            "このセッションが push した先端の commit で CI が赤い (Stop hook ci-pushed-tip-check)。\n" + "\n".join(blocks) + "\n"
            "完了の報告にこの赤を書く。原因は `ci-log <run の ID>` で読む。GitHub の runner が付かずに始まらなかっただけなら、`ci-log -r <run の ID>` で起動し直して待つ。"
            "自分の変更が原因なら直すかをユーザーに聞く。同じ run ではもう止めない。"
        )
    if out:
        print(json.dumps(out, ensure_ascii=False))
        sys.stdout.flush()
    for v in new_done:
        session_marks.put(marks_path, session, KIND_DONE, v)
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as e:  # 想定外の失敗も Stop を止めない
        session_marks.warn("ci-pushed-tip-check: 想定外の失敗: %r" % (e,))
        sys.exit(0)
