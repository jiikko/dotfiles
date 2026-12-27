"""Stop hook の本体: このセッションの commit を 1 回だけ止めて、skill refresh-on-session (md だけの commit も) と、実装の commit なら skill codex-review (codex が許可されているマシンだけ)・skill domain-review-on-session・skill rule-harvest を促す。

なぜ: 実装に埋め込んだ決定 (状態の網羅の仕組み・待ちの契約・ユーザー決定) は、次にその領域を変える人が知らないとデグレする。
コンパイラ・lint・テストが止めない部分は rule に書かないと残らないが、作業を終えた時点では書く動機が無い
(2026-11-20 ユーザー指示。vlc-multi-video-player の issue 580 の仕組みは、聞かれるまで rule にしていなかった)。
何を rule にするか・既存の rule との比較・5 つの観点のレビューは skill rule-harvest の手順で、この hook は出口で促すだけ。
同じ block で、rule-harvest の前に skill refresh-on-session (session) も促す (2026-12-01 ユーザー指示: タスクの粒度の作業が終わるたびに差分を見直す。
md だけの commit も見直す。ただし rule-harvest は促さない: rule を足す commit で rule-harvest を止め直さないため)。
別の Stop hook に分けない: 同じ commit の判定を 2 本持つことになり、2 本が同じ Stop で止めたときの順も決められない
(複数の block の reason は全部届く)。順は見直しが先 (見直しで直した後の差分から rule を探す)。CLAUDE_REFRESH_ON_SESSION=off で見直しの段だけを外す。
実装の commit では、見直しと rule-harvest の間に skill domain-review-on-session (判定を持ち主に置いたか・写していないか) も促す (2026-12-11 ユーザー要望。issue 1181)。
この段は報告だけでコードを書き換えない (続きの turn で書き換えると、見直しの段の未 commit の修正と混ざり、統合済みの worktree・テストを回せない repo・無人の session で
コードの commit を作る)。rule-harvest より前に置くのは、写しが生まれた経路を rule の候補の材料にするため。
CLAUDE_DOMAIN_REVIEW=off でこの段だけを外す。手順の番号は有効な段だけで振る (段が 1 つなら番号を付けない)。
実装の commit では、最初の段で skill codex-review を背景で起こす (2026-12-13 ユーザー要望。issue 1184: codex の枠が余っているので luna を使う機会を増やす)。
最初に置くのは、並列の検出と変異、裏取りと実験で長くかかる run を先に走らせ、その間に後の段を進めるため。後の段が同じ tree を編集するので、読ませるのは対象の commit で切った
読み取り用の worktree (skill の手順 2)。ラベルだけの変更は 1 周の簡易で済ませる (2026-12-21 ユーザー指示。条件は skill の手順 1.5)。段を出すのは bin/codex-allowed が許可と答えたときだけ (値の読み方と判定はそちらの冒頭。
codex をユーザーの指示があるときだけ使うマシンは ~/.claude/settings.local.json の env に CLAUDE_CODEX=on-request を置く。マシンごとの設定なので dotfiles の settings.json には書かない)。

数える commit: このセッションの transcript で、Bash の tool_use の入力が `git commit` を含み、失敗しなかったもの。sha は 2 通りで取る:
結果に出た `[branch sha]` の行と、そのコマンドの dir の HEAD の reflog のうち、コマンドを打った時刻から結果が返った時刻までの `commit` の行
(`-q` や出力のリダイレクトで `[branch sha]` の行が出ない commit が大半なので。2026-11-20 に直近 40 の transcript で数えると 248 件中 191 件が `-q`)。
そのうち、変えたファイルが md (issue・rule・skill・文書)・tmp/ の下・submodule の参照 (mode 160000) だけの commit は実装の commit に数えない
(rule を足す commit 自身で止め直さないため。issue の目印の symlink も .md の名前。dir の名前で issues を外すと、`Sources/issues/` のようなコードも外す)。
その中で、issue の置き場 (root と入れ子 1 段の issues/・issue/) と root の tmp/ の外の md を変えた commit は、見直しだけの commit に数える
(issue の置き場は claim・進捗・done への移動の commit で毎回止まるので外す)。merge は 1 つ目の親との差で見る。
commit の repo が分からない sha (worktree を消した等) は、中身を見られないので数える (止める側に倒す。手間は「候補なし」の 1 行)。

検出しないもの (承知の上): サブエージェント・workflow・別の道具 (bin/bump-submodule・issue_done.sh) が作った commit、未 commit の変更、
`git commit` を変数や別名・絶対パスの git で打った commit、cherry-pick・merge・revert・rebase が作った commit、
`-q` で打ち、その dir を `cd $VAR` のように変数で指した commit と、reflog ごと消えた worktree で `-q` で打った commit。

止める: 実装の commit か、見直しが有効なときの見直しだけの commit が、新しい sha で 1 つでもあれば {"decision":"block","reason":...}。同じ sha では 1 セッション 1 回 (印は session_marks)。
止めない: 環境変数 CLAUDE_COMMIT_FOLLOWUP=off (無人で回す session で止めたいとき。見直しの段も止める。前の名前の CLAUDE_RULE_HARVEST=off も同じに読む:
外で無人の claude -p に渡している起動元を確かめていないため。issue 1128)。stop_hook_active (block からの続き) では印だけを書く:
この skill の続きで足した lint・テストの commit を、次の turn にもう一度報告しないため (続きで作った実装の commit は報告されない。受け入れた。
ほかの Stop hook (issue-progress-check) の block の続きで作った commit も同じく報告されない)。
ただし next-step-check が (この hook と一緒にでも) block した続きは、頼まれた作業の本体なので、ふつうの turn と同じに報告する。一緒に block した続きでは、
この skill の続きで足した commit も混ざる (どちらの求めで作ったかは見分けられない)。余分に促すのは 2 度まで: next-step-check が同じ利用者の文では 2 度までしか block しない。
印は判定を終えて出力した後に書く (10 秒の上限で切られたとき、報告していない sha に印が残らない)。
git は repo ごとにまとめて呼ぶ (sha ごと・dir ごとに呼ぶと、commit が 90 件・dir が 40 の transcript で 10 秒の上限に届いた)。
🚨 どの失敗も hook を止めない (exit 0)。transcript を読めたのに assistant の行が 1 つも無いときは、形式が変わった疑いとして warn を残す
(黙って死ぬのを見えるようにする。session_marks の claude-hook-marks.log)。
"""
import json
import os
import re
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import session_marks  # noqa: E402
import transcript_bash  # noqa: E402
from transcript_bash import git, repos_of  # noqa: E402

# hook の前の名前のまま。変えると走っている session の印が空になり、報告済みの sha が全部もう 1 回 block に並ぶ
MARKS = "claude-rule-harvest.marks"
KIND = "sha"
COMMIT_CMD = re.compile(r"(^|[\s;&|(])git(\s+-[Cc]\s+\S+)*\s+commit\b")
COMMIT_LINE = re.compile(r"^\[[^\]\n]*?\s([0-9a-f]{7,40})\]\s", re.M)
REFLOG_SLACK = 2  # 秒。transcript の時刻と reflog の時刻 (秒の単位) の丸めの差
MAX_LISTED = 10
IMPL, DOC = "impl", "doc"
ISSUE_DIRS = ("issues", "issue")
NEXT_STEP_HOOK = "next-step-check.sh"


def read_transcript(path):
    """(commit のコマンドの列, transcript に出た全部の dir, assistant の行の数)。読めなければ None。
    commit のコマンドは (出力の sha の列, そのコマンドを打った所の dir の列, 打った時刻, 結果が返った時刻)"""
    read = transcript_bash.bash_calls(path)
    if read is None:
        return None
    calls, all_dirs, assistants = read
    # 通知の来ていない背景の commit は窓を今まで広げない (t1=None で数えない): 広げると、走っている間に同じ checkout で他人が作った commit を自分の commit と数える
    commits = [(COMMIT_LINE.findall(c.text), c.dirs, c.t0, c.t1) for c in calls if not c.is_error and COMMIT_CMD.search(c.cmd)]
    return commits, all_dirs, assistants


_REFLOG = {}


def reflog_commits(d, t0, t1):
    """dir の HEAD の reflog のうち、t0〜t1 (秒) の commit の行の完全な sha。dir ごとに 1 回だけ git を呼ぶ"""
    if t0 is None or t1 is None or not os.path.isdir(d):
        return []
    if d not in _REFLOG:
        out = git(d, ["log", "-g", "-n", "500", "--date=unix", "--format=%H%x09%gd%x09%gs", "HEAD"]) or ""
        rows = []
        for line in out.splitlines():
            parts = line.split("\t", 2)
            m = re.search(r"@\{(\d+)\}$", parts[1]) if len(parts) == 3 else None
            if m and parts[2].startswith("commit"):
                rows.append((parts[0], int(m.group(1))))
        _REFLOG[d] = rows
    return [h for h, t in _REFLOG[d] if t0 - REFLOG_SLACK <= t <= t1 + REFLOG_SLACK]


def lookup(rep, shas):
    """repo の中で引ける sha → 完全な sha。1 回の cat-file で引く"""
    out = git(rep, ["cat-file", "--batch-check=%(objectname) %(objecttype)"], "".join(s + "\n" for s in shas)) or ""
    found = {}
    for sha, line in zip(shas, out.splitlines()):
        parts = line.split()
        if len(parts) == 2 and parts[1] == "commit":
            found[sha] = parts[0]
    return found


def is_doc_path(path):
    return path.endswith(".md") or path.split("/")[0] == "tmp"


def is_review_doc_path(path):
    # issue の置き場 (root と入れ子 1 段の issues/・issue/。done/・next/・epic/ も) と root の tmp/ の下を外す
    # (claim・進捗・done への移動の commit で毎回止めないため)。置き場の深さと名前は lib/issue-hooks.sh の issue_hook_resolve_dir に揃える
    # (root だけにすると、obaket の macOS/issues/ で claim のたびに止まる)。依存の dir (node_modules 等) を飛ばす扱いは写さない:
    # md だけの commit がそこへ入るのはまれで、写すと除外の一覧を 2 か所で持つ
    if not path.endswith(".md"):
        return False
    parts = path.split("/")
    if parts[0] == "tmp" or parts[0] in ISSUE_DIRS:
        return False
    return not (len(parts) > 2 and parts[1] in ISSUE_DIRS)


def summaries(rep, fulls):
    """完全な sha → (subject, 種類)。種類は IMPL / DOC (見直しだけの md) / None (数えない)。1 回の git log で引く"""
    # 区切りは NUL (件名に入りえない)。件名に入りうる字で区切ると、件名の途中で commit が分かれて実装の commit を数え損ねる
    out = git(rep, ["log", "--no-walk=unsorted", "--raw", "--no-renames", "--diff-merges=first-parent", "--format=%x00%H%x00%s", *fulls])
    result = {}
    if out is None:
        return result
    tokens = out.split("\x00")[1:]
    for full, rest in zip(tokens[0::2], tokens[1::2]):
        subject, _, body = rest.partition("\n")
        kind = None
        for line in body.splitlines():
            if not line.startswith(":"):
                continue
            meta, _, path = line.partition("\t")
            if "160000" in meta[1:].split()[:2]:
                continue
            if not is_doc_path(path):
                kind = IMPL
            elif kind is None and is_review_doc_path(path):
                kind = DOC
        result[full] = (subject, kind)
    return result


def turned_off(*names):
    return any(os.environ.get(v, "").lower() in ("off", "0", "false") for v in names)


def listed(rows):
    """rows: (ref, 行) の組。ref は「repo:短い sha」か、repo を特定できなかった短い sha"""
    out = [text for _, text in rows[:MAX_LISTED]]
    if len(rows) > MAX_LISTED:
        # 打ち切った commit にも印を書くので二度と並ばない。後の段が対象を拾えるよう、repo と短い sha だけは全部出す。
        # 表示の行から sha を取り直さない: repo を特定できない sha は桁数が決まらず、repo の名前も sha の形をとりうる
        rest = [ref for ref, _ in rows[MAX_LISTED:]]
        out.append("- ほか %d 件: %s" % (len(rest), " ".join(rest)))
    return "\n".join(out)


CODEX_ALLOWED = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "..", "bin", "codex-allowed")


def codex_allowed():
    """判定は bin/codex-allowed だけが持つ。呼べない・判定できないときは codex を使わない側に倒す"""
    try:
        r = subprocess.run([sys.executable, "-I", CODEX_ALLOWED], capture_output=True, text=True, timeout=3)
    except (OSError, subprocess.SubprocessError) as e:
        session_marks.warn("commit-followup-check: codex-allowed を呼べないので、codex を使わない側に倒す: %r" % (e,))
        return False
    if r.stderr.strip():
        session_marks.warn("commit-followup-check: " + r.stderr.strip())
    return r.returncode == 0


def block_reason(lines, docs, refresh, domain, codex):
    """lines: 実装を変えた commit (codex-review + 見直し + 振り返り + rule-harvest)。docs: md だけの commit (見直しだけ)。どちらも listed の (ref, 行) の組"""
    steps = []
    if lines and codex:
        steps.append(
            "skill codex-review を、下の実装の commit を対象に起こす (repo ごとに 1 本ずつ直列に、その repo の最も古い commit の親から最も新しい commit まで。"
            "続く段が同じ tree を編集するので、skill の手順 2 の読み取り用の worktree を切って読ませる。commit を作った worktree が統合されて既に消えていれば、本体の checkout を対象の tree にする)。"
            "対象の差分が画面のラベル・文言だけなら、skill の手順 1.5 の簡易で回す (背景の 1 周だけ。結果を待たずに次の段へ進み、終わったら本文を読んで報告する。この場合、次の文の周の進め方と集約は当てはまらない)。"
            "それ以外は、検出の周 (s1〜s3。本数は skill の手順 1) と変異の周 (m1) を背景で同時に起こし、結果を待たずに次の段へ進む。"
            "周の完了の通知のたびに skill の手順 5 の 1〜3 で rc と本文の有無だけを見て (周の本文は読まない)、検出が揃ったら e1 を起こし (skill の手順 4 の「テストが取り合う repo」だけは、m1 の終わりも待ってから)、e1 と m1 の後の集約の run と ID の照合 (手順 5 の 4) まで終えてから、台帳の指摘を裏取りして報告する。"
            "このセッションで codex-review が既に走っていれば新しく起こさず、それが終わった後に、まだ見ていない commit を対象に起こす。"
            "codex-review の指摘を直しただけの commit では起こさない (直した差分は、その報告の中で確かめる)。"
            "codex の枠 (skill の冒頭) か疎通確認が通らなければ、ユーザーの答えを待たずにこの段を飛ばし、飛ばした理由を報告に書いて次の段へ進む。"
        )
    if refresh:
        steps.append(
            "skill refresh-on-session を session で回し、このセッションの差分の用語の揺れ・古いコメント・追従し損ねた実装を直す"
            "(直すものが無ければ「見直しの指摘なし」と 1 行述べる)。"
        )
    if lines and domain:
        steps.append(
            "skill domain-review-on-session で、下の実装の commit が新しく書いた判定・規則が知識の持ち主に置かれているか・既にある実装を写していないかを確かめて報告する"
            "(この段ではコードを書き換えない。候補があれば寄せるかをユーザーに聞き、答えを待たずに次の段へ進む。判定の無い差分なら「判定の無い差分」と理由を 1 行述べる)。"
        )
    if lines:
        steps.append(
            "skill rule-harvest の手順で、今後の改修でデグレさせないための恒久的な決定事項を rule に落とせないかを検討する。"
            "既存の rule と比べ (追記を先に考える。既存の規範・ユーザー決定と衝突する候補は足さずに聞く)、"
            "5 つの観点の反証レビューを通った候補だけを足す。候補が無ければ「rule 候補なし」と理由を 1 行述べる。"
        )
    parts = ["このセッションで commit がある (Stop hook commit-followup-check)。"]
    if len(steps) > 1:
        parts.append("次の順に回す:\n" + "\n".join("%d. %s" % (i, s) for i, s in enumerate(steps, 1)))
    else:
        parts.extend(steps)
    if lines:
        parts.append("\n実装・仕組みを変えた commit:\n" + listed(lines) + "\n")
    if docs:
        parts.append("\nmd だけの commit (見直しだけ。rule-harvest は実装の commit だけ):\n" + listed(docs) + "\n")
    parts.append(
        "\nこの hook は commit の有無と変えたファイルの種類しか見ない (issues/・issue/ (root と入れ子 1 段) の下の md・tmp/ の下・submodule の参照だけの commit は数えない。"
        "サブエージェントや別の道具が作った commit と、未 commit の変更は数えない)。"
    )
    return "".join(parts)


def main():
    if turned_off("CLAUDE_COMMIT_FOLLOWUP", "CLAUDE_RULE_HARVEST"):
        return 0
    try:
        data = json.load(sys.stdin)
    except ValueError:
        return 0
    if not isinstance(data, dict):
        return 0
    session = session_marks.safe_session(data.get("session_id"))
    transcript = data.get("transcript_path") or ""
    if not transcript or not os.path.isfile(transcript):
        return 0
    read = read_transcript(transcript)
    if read is None:
        return 0
    commits, all_dirs, assistants = read
    if assistants == 0:
        session_marks.warn("commit-followup-check: transcript に assistant の行が無い (形式が変わった疑い): %s" % transcript)
        return 0
    marks_path = session_marks.path_of(MARKS)
    seen = {v for k, v in session_marks.load(marks_path, session) if k == KIND}
    home = {}
    for printed, dirs, t0, t1 in commits:
        for d in dirs:
            for full in reflog_commits(d, t0, t1):
                home.setdefault(full, []).append(d)
        for sha in printed:
            home.setdefault(sha, []).extend(dirs)
    shas = [s for s in home if s not in seen]
    if not shas:
        return 0
    repos = repos_of(list(dict.fromkeys(sum((home[s] for s in shas), []) + ([data["cwd"]] if data.get("cwd") else []) + all_dirs)))
    # sha ごとに、その commit を打った所の repo を先に当てる (短い sha が別の repo の commit と重なっても、打った所を正にする)
    home_repos = {s: list(repos_of(home[s]).keys()) for s in shas}
    found_in = {common: lookup(rep, shas) for common, rep in repos.items()}
    resolved, unresolved = {}, []
    for sha in shas:
        order = home_repos[sha] + [c for c in repos if c not in home_repos[sha]]
        hit = next((c for c in order if sha in found_in.get(c, {})), None)
        if hit is None:
            unresolved.append(sha)
        else:
            resolved.setdefault(hit, []).append((sha, found_in[hit][sha]))
    lines, docs, marks, done = [], [], [], set()
    for common, pairs in resolved.items():
        rep = repos[common]
        info = summaries(rep, [full for _, full in pairs])
        top = (git(rep, ["rev-parse", "--show-toplevel"]) or rep).strip()
        for sha, full in pairs:
            if full in seen or full in done:
                continue  # 報告済み。印を書き足さない (書き足すと印のファイルが Stop のたびに伸び、上限で他の session の印を押し出す)
            done.add(full)  # 出力の短い sha と reflog の完全な sha は同じ commit を指しうる
            marks.append(full)
            subject, kind = info.get(full, ("", IMPL))
            name = os.path.basename(top)
            row = ("%s:%s" % (name, full[:9]), "- %s %s %s" % (name, full[:9], subject))
            if kind == IMPL:
                lines.append(row)
            elif kind == DOC:
                docs.append(row)
    for sha in unresolved:
        marks.append(sha)
        lines.append((sha[:9], "- %s (repo を特定できなかった。中身は git show で確かめる)" % sha[:9]))
    refresh = not turned_off("CLAUDE_REFRESH_ON_SESSION")
    domain = not turned_off("CLAUDE_DOMAIN_REVIEW")
    if not refresh:
        docs = []
    if (lines or docs) and (data.get("stop_hook_active") is not True or NEXT_STEP_HOOK in transcript_bash.stop_blockers(transcript)):
        print(json.dumps({"decision": "block", "reason": block_reason(lines, docs, refresh, domain, codex_allowed())}, ensure_ascii=False))
        sys.stdout.flush()
    for m in dict.fromkeys(marks):
        session_marks.put(marks_path, session, KIND, m)
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as e:  # 想定外の失敗も Stop を止めない
        session_marks.warn("commit-followup-check: 想定外の失敗: %r" % (e,))
        sys.exit(0)
