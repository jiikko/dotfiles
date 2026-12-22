"""いま作った commit のメッセージと、その commit が足した Markdown の行を、検査に渡すファイルに書き出す (ja-textlint-on-commit.sh が呼ぶ)。

起こし方: python3 -I -B ja_commit_text.py <この lib の dir> <書き出す dir> [commit の行き先の dir ...]。stdin に hook の JSON。
書き出すもの (検査する 1 件ごとに、番号 n で 5 つ。1 から順): n.md (中身の全体)・n.json (足した行の範囲。形は ja_lint.sh の ja_lint_notices)・
n.dir (検査を起こすフォルダ)・n.label (知らせに出す名前)・n.key (中身の印)。

同じ session で検査を終えた中身 (足した行と、その文) は繰り返さない。印は中身の hash に付ける: commit の hash に付けると、
メッセージだけを --amend で直すたびに、Markdown の同じ知らせがもう一度出る。
🚨 印はここで付けない。検査の前に付けると、時間切れで知らせられなかった中身が、同じ session で二度と検査されない (検査を終えた hook が付ける)。
"""
import hashlib
import json
import os
import sys
import time

START = time.monotonic()
BUDGET = 3.0
MAX_FILES = 20
MAX_ENTRIES = 10  # reflog を先頭から見る行の数 (pull --rebase は commit 1 本ごとに 1 行足す)
MARKS = "claude-ja-lint-commit.seen"
# 拡張子は ja-textlint-on-edit.sh と揃える
MARKDOWN = (".md", ".markdown", ".mdown", ".mkdn", ".mkd", ".mdwn", ".mkdown")
# 他人の文と、検査の入力 (わざと避ける語を書いたもの)
SKIP_DIRS = {"vendor", "third_party", "testdata", "node_modules"}

sys.path.insert(0, sys.argv[1])
import session_marks  # noqa: E402
from fresh_commit import changed_files, diff_lines, find, git_out  # noqa: E402


def left():
    return BUDGET - (time.monotonic() - START)


def texts(root, sha, parent):
    """(パス。メッセージなら None, フォルダ, 中身, 足した行。全部なら None) を順に返す。"""
    msg = git_out(["-C", root, "log", "-1", "--format=%B", sha])
    if msg and msg.strip():
        yield None, root, msg, None
    n = 0
    for path, old in changed_files(root, sha, parent):
        if not path.endswith(MARKDOWN) or SKIP_DIRS & set(path.split("/")[:-1]):
            continue
        n += 1
        if n > MAX_FILES or left() <= 0.3:
            return
        lines = set(diff_lines(root, sha, parent, path, old)[0]) if parent else None  # 最初の commit は全部
        if lines is not None and not lines:
            continue
        body = git_out(["-C", root, "show", "%s:%s" % (sha, path)])
        if body is None:
            continue
        d = os.path.dirname(os.path.join(root, path))
        yield path, (d if os.path.isdir(d) else root), body, lines


def main():
    d = json.load(sys.stdin)
    out_dir, dirs = sys.argv[2], sys.argv[3:]
    session = session_marks.safe_session(d.get("session_id"))
    marks = session_marks.path_of(MARKS)
    seen = {v for k, v in session_marks.load(marks, session) if k == "text"}
    n = 0
    for root, sha, parent in find(d.get("cwd") or os.getcwd(), dirs, left, MAX_ENTRIES):
        for path, folder, body, lines in texts(root, sha, parent):
            rows = body.split("\n")
            added = body if lines is None else "\n".join(rows[i - 1] for i in sorted(lines) if i <= len(rows))
            key = hashlib.sha256(((path or "") + "\0" + added).encode("utf-8", "surrogateescape")).hexdigest()[:24]
            if key in seen:
                continue
            seen.add(key)
            n += 1
            base = os.path.join(out_dir, str(n))
            label = path or "コミットメッセージ (%s)" % sha[:9]
            ranges = {"all": True} if lines is None else {"lines": {str(i): True for i in sorted(lines)}}
            for ext, content in ((".md", body), (".json", json.dumps(ranges)), (".dir", folder), (".label", label), (".key", key)):
                with open(base + ext, "wb") as f:
                    f.write(content.encode("utf-8", "surrogateescape"))


if __name__ == "__main__":
    main()
