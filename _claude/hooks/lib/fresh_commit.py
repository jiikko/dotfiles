"""commit の後に走る hook が、いま作った commit と、それが変えたファイルを読む。

commit の前 (PreToolUse) に対象を決めない: commit の種類 (stage・pathspec・-a・-i・-p) ごとに読む木が違い、`git add … && git commit` では
まだ揃っていない時点を読む。commit の後に HEAD の commit の差分 (実際に入った中身) を読む。
見ない commit: merge・commit 以外で HEAD を作る操作 (cherry-pick・rebase・am)・FRESH_SECONDS より前のもの。
"""
import os
import re
import subprocess
import time

# reflog の先頭が commit で、この秒数より新しいときだけ「今の commit」とみなす (heredoc の本文の `git -C … commit` が行き先を足しても、
# その repo で今 commit していなければ何もしない)
FRESH_SECONDS = 120


def git_out(args, timeout=3):
    """git の stdout (rc≠0 なら None)。バイトで受けて surrogateescape で読む: text モードは UTF-8 でないパスで例外を出して全体を黙らせ、
    パスの CR を LF に変える。読んだパスはそのまま git の引数に戻せる (subprocess が同じ形でバイトに戻す)。"""
    # 署名の表示を切る: log.showSignature があると、log と reflog の出力の頭に署名の行が混ざる
    r = subprocess.run(["git", "-c", "log.showSignature=false"] + args, capture_output=True, timeout=timeout)
    return r.stdout.decode("utf-8", "surrogateescape") if r.returncode == 0 else None


def find(cwd, dirs, left, entries=1):
    """dirs (commit の呼び出しの行き先。cwd は `.`) のうち、今 commit した repo を (root, sha, 親の sha か None) で順に返す。left() は残りの秒。
    entries は reflog を先頭から何行見るか。1 なら HEAD の commit だけ。増やすと、1 本の Bash で続けて作った commit と、後ろに pull --rebase が
    続いた commit も新しい順に返す (sha は rebase の前のもの)。前の Bash の commit も FRESH_SECONDS の間は入るので、呼び出し側が印で除く。"""
    roots, seen_dirs = [], set()
    for x in dirs:
        if not x:
            continue
        x = os.path.normpath(x if os.path.isabs(x) else os.path.join(cwd, x))
        # 同じ行き先を何度も問い合わせない (heredoc の本文に git commit の行を並べると、行の数だけ rev-parse を打って時間の上限を使い切る)
        if x in seen_dirs or not os.path.isdir(x) or left() <= 0.5:
            continue
        seen_dirs.add(x)
        r = (git_out(["-C", x, "rev-parse", "--show-toplevel"]) or "").strip()
        if r and r not in roots:
            roots.append(r)
    for root in roots:
        if left() <= 0.5:
            return
        log = git_out(["-C", root, "reflog", "-%d" % entries, "--date=unix", "--format=%H%x09%gd%x09%gs"]) or ""
        replaced = False  # 次に見る (1 つ前の) commit は、後の --amend が置き換えたものか
        for entry in log.split("\n"):
            m = re.match(r"([0-9a-f]+)\tHEAD@\{(\d+)\}\t(?:commit(?: \((amend|initial)\))?:)?", entry)
            # 未来の時刻 (GIT_COMMITTER_DATE を先の日付にした commit) も今の commit と読まない。数秒の時計のずれは許す
            if not m or not -5 <= time.time() - int(m.group(2)) <= FRESH_SECONDS or left() <= 0.5:
                break
            if not m.group(0).endswith(":"):  # commit でない操作 (rebase・checkout など)
                continue
            skip, replaced = replaced, m.group(3) == "amend"
            if skip:
                continue
            info = (git_out(["-C", root, "rev-list", "--parents", "-n", "1", m.group(1)]) or "").split()
            if not info or len(info) > 2:  # merge の commit は見ない
                continue
            yield root, info[0], (info[1] if len(info) == 2 else None)


def changed_files(root, sha, parent):
    """commit が足した・変えたファイルを [(今のパス, 移動元のパス。移動でなければ今のパス)] で返す (消したものは出さない)。"""
    # 移動したファイルは移動元と比べる (-M。比べないと、移しただけの中身を足したものと読む)。
    # -z で受け取る: 日本語・タブ・引用符を含むパスは、-z が無いと引用符で囲まれて出て、移動元を引けない
    args = ["-C", root, "diff-tree", "-r", "-M", "-z", "--no-commit-id", "--name-status", "--diff-filter=AMR"]
    fields = (git_out(args + ([parent, sha] if parent else ["--root", sha])) or "").split("\0")
    rows, i = [], 0
    while i < len(fields) and fields[i]:
        status = fields[i]
        if status.startswith("R") and i + 2 < len(fields):
            rows.append((fields[i + 2], fields[i + 1]))
            i += 3
        elif i + 1 < len(fields):
            rows.append((fields[i + 1], fields[i + 1]))
            i += 2
        else:
            break
    return rows
