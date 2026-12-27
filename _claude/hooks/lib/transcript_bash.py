"""Stop hook が transcript から Bash の呼び出しと差し戻した hook の名前を読み、git で repo を引くための部品
(commit_followup_check.py・ci_pushed_tip_check.py・next_step_check.py が使う)。

なぜ 1 か所に置くか: tool_use と tool_result の対応・コマンドの dir の拾い方・差し戻しの行の形・worktree をまとめる repo の解決を hook ごとに写すと、
transcript の形が変わったときに片方だけが黙って空振りする。
"""
import collections
import datetime
import json
import os
import re
import subprocess

DIR_IN_CMD = re.compile(r"(?:\bcd|\bgit\s+-C|\bwt\s+-C)\s+[\"']?(~?/[^\s\"';&|)]+)")

# cmd: コマンドの文字列 / dirs: コマンドに書いた dir と、打った所の cwd / t0, t1: 打った時刻と終わった時刻 (秒。無ければ None) /
# text: 結果の文字列 / is_error: 結果が失敗だったか / background: 背景で走ったか
# 背景のコマンドは結果が起動の直後に返るので、t1 は完了の通知 (task-notification) の時刻にする。まだ通知が無ければ None (end_of で読む)。
# 背景には run_in_background で起こしたものと、前景の timeout・Ctrl-B で回されたもの (結果に MOVED の行がある・通知が来る) がある
BashCall = collections.namedtuple("BashCall", "cmd dirs t0 t1 text is_error background")
NOTIFIED_ID = re.compile(r"<task-notification>.*?<tool-use-id>([^<\s]+)</tool-use-id>", re.S)
# 途中まで出力してから回されたコマンドは、出力の後の行にこの文が来るので、行頭・ID・出力のファイルまで照合する
# (grep -n の出力・件名に含む commit は行の途中か ID の無い形で出るので背景と読まない。cat・sed -n でこの文を含むファイルを出すと背景と読み、
# 窓が伸びるが、他人の push は自分の push の出力の照合で落ちる)
# 形は 2 つ: timeout で回された形と、時間がかかって自動で回された形 (… (ID: x) after running for 180s.)
MOVED = re.compile(r"(?m)^\s*Command (?:did not complete within its \d+s timeout and was moved to the background \(ID: \w+\)"
                   r"|was moved to the background \(ID: \w+\) after running for \d+s)\. Output is being written to: ")
# 結果が transcript に載らず、ハーネスがファイルに書いた出力 (背景のコマンドの出力・大きすぎて先頭だけを載せた出力)
OUTPUT_FILE = re.compile(r"Output is being written to: (\S+?\.output)\b|Full output saved to: (\S+)")
OUTPUT_TAIL_BYTES = 1 << 20
# 通知が載る行の種類。assistant の行 (自分のコマンドが通知の文を引用する) と時刻の無い api-request-blob は数えない
NOTICE_TYPES = ("user", "attachment", "queue-operation")
BG_CAP_SEC = 7200  # 通知の無い背景のコマンドの窓の上限 (serial-run の待ちの上限 1 時間 + 長い検査)。上限が無いと窓が閉じない


def result_text(content):
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "\n".join(c.get("text", "") for c in content if isinstance(c, dict))
    return ""


def epoch(ts):
    try:
        return datetime.datetime.fromisoformat(str(ts).replace("Z", "+00:00")).timestamp()
    except ValueError:
        return None


def rows(path, *marks, start=0):
    """start バイト目から後の行のうち、marks (bytes) のどれかを含むものを辞書で返す。読めなければ OSError。
    transcript は数百 MB になるので、JSON として読む行を先に絞る"""
    with open(path, "rb") as f:
        f.seek(start)
        for line in f:
            if not any(m in line for m in marks):
                continue
            try:
                d = json.loads(line.decode("utf-8", "replace"))
            except (ValueError, RecursionError):
                continue
            if isinstance(d, dict):
                yield d


def stop_blockers(path, start=0):
    """start バイト目より後で最後に差し戻された終わりを、差し戻した Stop hook の名前 (basename)。
    hook は並んで走り、1 つの終わりを 2 本以上が差し戻すことがある。その行は toolUseID が揃う"""
    stop, names = None, []
    for d in rows(path, b'"hook_blocking_error"', start=start):
        a = d.get("attachment")
        if not isinstance(a, dict) or a.get("type") != "hook_blocking_error" or a.get("hookEvent") != "Stop":
            continue
        if a.get("toolUseID") != stop:
            stop, names = a.get("toolUseID"), []
        error = a.get("blockingError")
        command = str(error.get("command") or "").split() if isinstance(error, dict) else []
        names.append(os.path.basename(command[0]) if command else "")
    return names


def bash_calls(path):
    """(結果の返った Bash の呼び出しの列, transcript に出た全部の dir, assistant の行の数)。読めなければ None"""
    commands, all_dirs, calls, assistants, notified = {}, [], [], 0, {}
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            lines = f.readlines()
    except OSError:
        return None
    for line in lines:
        try:
            entry = json.loads(line)
        except ValueError:
            continue  # 書き込み途中の最終行
        if not isinstance(entry, dict):
            continue
        cwd = entry.get("cwd")
        if cwd:
            all_dirs.append(cwd)
        message = entry.get("message") or {}
        content = message.get("content") if isinstance(message, dict) else None
        if entry.get("type") in NOTICE_TYPES and "<task-notification>" in line:
            at = epoch(entry.get("timestamp"))
            if at is not None:
                for tid in NOTIFIED_ID.findall(json.dumps(entry, ensure_ascii=False)):
                    notified[tid] = min(at, notified.get(tid, at))
        if not isinstance(content, list):
            continue
        if entry.get("type") == "assistant":
            assistants += 1
            for c in content:
                if isinstance(c, dict) and c.get("type") == "tool_use" and c.get("name") == "Bash":
                    inp = c.get("input") or {}
                    cmd = str(inp.get("command", ""))
                    here = [os.path.expanduser(d) for d in DIR_IN_CMD.findall(cmd)]
                    all_dirs.extend(here)
                    commands[c.get("id")] = (cmd, here + ([cwd] if cwd else []), epoch(entry.get("timestamp")), inp.get("run_in_background") is True)
        elif entry.get("type") == "user":
            for c in content:
                if not (isinstance(c, dict) and c.get("type") == "tool_result"):
                    continue
                found = commands.get(c.get("tool_use_id"))
                if found is None:
                    continue
                calls.append((c.get("tool_use_id"), BashCall(found[0], found[1], found[2], epoch(entry.get("timestamp")),
                                                             result_text(c.get("content")), bool(c.get("is_error")), found[3])))
    out = []
    for tid, call in calls:
        if call.background or tid in notified or MOVED.search(call.text):
            call = call._replace(t1=notified.get(tid), background=True)
        out.append(call)
    return out, all_dirs, assistants


def output_files(text):
    """結果の文が指す、ハーネスが出力を書いたファイルのパス"""
    return [a or b for a, b in OUTPUT_FILE.findall(text)]


def read_tail(path):
    """ファイルの末尾 (OUTPUT_TAIL_BYTES まで)。通常のファイルでなければ・読めなければ空"""
    try:
        if not os.path.isfile(path):  # /dev/zero・FIFO は終わりが無く、読み切らずに hook の timeout まで止まる
            return ""
        with open(path, "rb") as f:
            f.seek(0, os.SEEK_END)
            f.seek(max(0, f.tell() - OUTPUT_TAIL_BYTES))
            return f.read(OUTPUT_TAIL_BYTES).decode("utf-8", "replace")
    except OSError:
        return ""


def end_of(call, now):
    """呼び出しが終わった時刻。背景で通知がまだ無ければ今まで (起動から BG_CAP_SEC まで)。前景で結果が無ければ None"""
    if call.t1 is not None:
        return call.t1
    if call.background and call.t0 is not None:
        return min(now, call.t0 + BG_CAP_SEC)
    return None


def git(d, args, stdin=None):
    try:
        # quotepath を外す: 外さないと日本語名のパスが引用符と 8 進で出て、.md の判定から外れる
        p = subprocess.run(["git", "-c", "core.quotepath=off", "-C", d, *args], input=stdin, capture_output=True, text=True, timeout=4)
    except (OSError, subprocess.SubprocessError):
        return None
    return p.stdout if p.returncode == 0 else None


_COMMON = {}


def common_dir(d):
    """dir の repo の共通の git dir (同じ repo の worktree は同じ値)。repo でなければ None。dir ごとに 1 回だけ git を呼ぶ"""
    if d not in _COMMON:
        out = git(d, ["rev-parse", "--path-format=absolute", "--git-common-dir"]) if os.path.isdir(d) else None
        _COMMON[d] = out.strip() if out else None
    return _COMMON[d]


def repos_of(dirs):
    """dir の列を、在る repo の (共通の git dir → 代表の dir) にまとめる (順を保つ)"""
    repos = {}
    for d in dirs:
        common = common_dir(d)
        if common and common not in repos:
            repos[common] = d
    return repos
