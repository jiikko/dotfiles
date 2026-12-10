"""fix / ux の commit で足した行のうち、repo の別の箇所 (同じファイルの別の行を含む) が既に使っている識別子を引く。

dupscan_inject.commit_main が、今の commit と判定した (root, sha, parent, 変わったファイル) を渡して呼ぶ。今の commit の見つけ方と
1 commit 1 回の印は commit_main のものを使い、ここでは写さない。

なぜ: 不具合を「正しく動いている箇所の設定・API の使い方を、壊れている箇所へ写す」形で直すと、同じ知識が 2 か所目になり、
次に足す 3 か所目がまた忘れる。関数の名前の近さを見る dupscan では、写した設定の組 (定数のキー・API の呼び方) は見えない。
fix / ux の commit に限るのは、写して直す形がそこで起きるから (feat で同じ API を使い始めるのは普通の使い方で、出すと雑音になる)。

検出しない形 (silent): Go / Swift 以外のファイル・テストのファイル (dir 名が Test / Tests、名前が _test.go / Tests.swift)・
  12 字より短い識別子・同じ commit の削除の行にもある識別子 (置き換えただけ)・repo に宣言がある識別子 (自前の関数・型・変数。宣言の形は decl_pattern)・
  別の箇所が MAX_FILES を超えるファイルにある識別子 (広く使う API。写しではなく普通の使い方)・commit の件名が fix / ux で始まらない commit・
  最初の commit・行の単位で外す近似を外れる文字列とコメント (複数行の文字列・行の途中で閉じる /* */)・2000 字を超える行。
分かっていて受ける雑音: 宣言の形が 1 行に収まらない自前の名前 (複数行に折った引数の並び・Swift の複数行の型の中の stored property でない名前) と、写しではなく、たまたま同じ framework の API (SwiftUI の view・modifier) を使い始めた fix も出す
  (2026-12-10 の実測で、ある Swift の app の repo の fix / ux の 30 commit 中 9 件で出て、写しは 2 件。名前だけでは写しと普通の使用を分けられない)。
脅威モデル: 止めたいのは「写して直したことを、push の前に一度も知らせない」こと。知らせるだけなので、取りこぼしは今までどおり
  (レビューと定期の監査が残る)、誤りは読んで無視すれば済む。
"""
import os, re

SUBJECT = re.compile(r"^(fix|ux)(\([^)]*\))?!?:")
IDENT = re.compile(r"\b[A-Za-z_][A-Za-z0-9_]{11,}\b")
STRING = re.compile(r'"(?:[^"\\\n]|\\.)*"')
TEST_PATH = re.compile(r"(^|/)[^/]*Tests?/|_test\.go$|Tests?\.swift$")
HUNK = re.compile(r"^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@")
EXTS = (".go", ".swift")
MAX_FILES = 10
MAX_NAMES = 5
MAX_SITES = 3


def decl_pattern(name, go):
    """name を宣言する行の形。宣言のある名前は自前のもので、外の知識の写しではない。
    関数の引数 (Swift の `label name: 型`・Go の `name 型`) も宣言に数える。行頭の `name 型` / `name =` (Go の struct の field と
    const / var の block) は Go のファイルだけで見る (Swift の複数行の辞書の `kSecAttrX as String: true` が同じ形になる)。"""
    n = re.escape(name)
    common = (r"\b(?:func|class|struct|actor|enum|protocol|typealias|let|var|case|type|const)\s+" + n + r"\b|\b" + n + r"\s*:="
              r"|\bfunc\s*\([^)]*\)\s*" + n + r"\b")
    if go:
        return re.compile(common + r"|\bfunc\b.*[(,]\s*" + n + r"\s+[\*\[\]A-Za-z_]|^\s*" + n + r"(?!\s+as\b)(?:\s+[\*\[\]A-Za-z_]|\s*=[^=])")
    return re.compile(common + r"|\b(?:func|init|subscript)\b.*[(,]\s*(?:\w+\s+)?" + n + r"\s*:")


def code_of(line):
    """行から文字列とコメントを外した残り (行の単位の近似)。"""
    s = line.strip()
    if s.startswith(("//", "/*", "*")):
        return ""
    line = STRING.sub('""', line)
    i = line.find("//")
    return line if i < 0 else line[:i]


def diff_lines(git_out, root, parent, sha, rel, old_rel):
    """(足した行 {新しい行番号: 本文}, 削除した行の本文の列)。"""
    paths = [old_rel, rel] if old_rel != rel else [rel]
    out = git_out(["-C", root, "diff", "-U0", "-M", "--no-color", "--no-ext-diff", parent, sha, "--"] + paths)
    plus, minus, at = {}, [], None
    for line in (out or "").split("\n"):
        m = HUNK.match(line)
        if m:
            at = int(m.group(1))
            continue
        if at is None or line.startswith(("+++", "---")):
            continue
        if line.startswith("+"):
            plus[at] = line[1:]
            at += 1
        elif line.startswith("-"):
            minus.append(line[1:])
    return plus, minus


def find(git_out, root, sha, parent, rows, left):
    """段落の行の列 (無ければ空)。rows は (今のパス, 親でのパス)。"""
    if not parent:
        return []
    subject = (git_out(["-C", root, "log", "-1", "--format=%s", sha]) or "").strip()
    if not SUBJECT.match(subject):
        return []
    added = {}  # 名前 → {パス: 足した行番号の集合}
    for rel, old_rel in rows:
        if os.path.splitext(rel)[1] not in EXTS or TEST_PATH.search(rel) or left() <= 1.0:
            continue
        plus, minus = diff_lines(git_out, root, parent, sha, rel, old_rel)
        removed = set(IDENT.findall("\n".join(code_of(t) for t in minus)))
        for ln, text in plus.items():
            for name in set(IDENT.findall(code_of(text))) - removed:
                added.setdefault(name, {}).setdefault(rel, set()).add(ln)
    if not added or left() <= 1.0:
        return []
    names = sorted(added)[:200]
    args = ["-C", root, "grep", "-n", "-z", "-w", "-F", "-I"]
    for n in names:
        args += ["-e", n]
    out = git_out(args + [sha, "--", "*.go", "*.swift"])
    declared, sites = set(), {}
    prefix = sha + ":"
    for rec in (out or "").split("\n"):
        parts = rec.split("\0")
        if len(parts) < 3:
            continue
        path, ln, text = parts[0], parts[1], "\0".join(parts[2:])
        if path.startswith(prefix):
            path = path[len(prefix):]
        if not ln.isdigit() or len(text) > 2000:
            continue
        code = code_of(text)
        for n in names:
            if n in declared or not re.search(r"\b" + re.escape(n) + r"\b", code):
                continue
            if decl_pattern(n, path.endswith(".go")).search(code):
                declared.add(n)
                continue
            if TEST_PATH.search(path) or int(ln) in added[n].get(path, ()):
                continue
            sites.setdefault(n, []).append("%s:%s" % (path, ln))
    found = []
    for n, s in sites.items():
        if n in declared:
            continue
        files = {x.rsplit(":", 1)[0] for x in s}
        if len(files) <= MAX_FILES:
            found.append((len(files), n, s))
    found.sort()
    lines = []
    for _, n, s in found[:MAX_NAMES]:
        more = " (+%d)" % (len(s) - MAX_SITES) if len(s) > MAX_SITES else ""
        lines.append("  - %s: %s%s" % (n, ", ".join(s[:MAX_SITES]), more))
    return lines


HEADER = ("fix / ux の commit で足した行が、repo の別の箇所で既に使っている識別子を含む。動いている箇所の設定・API の使い方を写して直していないか。"
          "写したなら、その知識の持ち主 (関数・型・target) を 1 つに決めて両方から呼び、迂回を lint で止める (~/.claude/CLAUDE.md の「重複コード」)。"
          "たまたま同じ API を使うだけなら無視してよい:")
