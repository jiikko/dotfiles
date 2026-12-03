"""Stop hook が transcript の Bash の呼び出しを読み、git でその repo を引くための部品 (commit_followup_check.py・ci_pushed_tip_check.py が使う)。

なぜ 1 か所に置くか: tool_use と tool_result の対応・コマンドの dir の拾い方・worktree をまとめる repo の解決を hook ごとに写すと、
transcript の形が変わったときに片方だけが黙って空振りする。
"""
import collections
import datetime
import json
import os
import re
import subprocess

DIR_IN_CMD = re.compile(r"(?:\bcd|\bgit\s+-C|\bwt\s+-C)\s+[\"']?(~?/[^\s\"';&|)]+)")

# cmd: コマンドの文字列 / dirs: コマンドに書いた dir と、打った所の cwd / t0, t1: 打った時刻と結果が返った時刻 (秒。無ければ None) /
# text: 結果の文字列 / is_error: 結果が失敗だったか
BashCall = collections.namedtuple("BashCall", "cmd dirs t0 t1 text is_error")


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


def bash_calls(path):
    """(結果の返った Bash の呼び出しの列, transcript に出た全部の dir, assistant の行の数)。読めなければ None"""
    commands, all_dirs, calls, assistants = {}, [], [], 0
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
        if not isinstance(content, list):
            continue
        if entry.get("type") == "assistant":
            assistants += 1
            for c in content:
                if isinstance(c, dict) and c.get("type") == "tool_use" and c.get("name") == "Bash":
                    cmd = str((c.get("input") or {}).get("command", ""))
                    here = [os.path.expanduser(d) for d in DIR_IN_CMD.findall(cmd)]
                    all_dirs.extend(here)
                    commands[c.get("id")] = (cmd, here + ([cwd] if cwd else []), epoch(entry.get("timestamp")))
        elif entry.get("type") == "user":
            for c in content:
                if not (isinstance(c, dict) and c.get("type") == "tool_result"):
                    continue
                found = commands.get(c.get("tool_use_id"))
                if found is None:
                    continue
                calls.append(BashCall(found[0], found[1], found[2], epoch(entry.get("timestamp")),
                                      result_text(c.get("content")), bool(c.get("is_error"))))
    return calls, all_dirs, assistants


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
