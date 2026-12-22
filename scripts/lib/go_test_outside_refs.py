#!/usr/bin/env python3
"""scripts/check_go_test_outside_refs.sh の本体。使い方と検出しない形は、その冒頭。"""
import os
import re
import sys

sys.dont_write_bytecode = True  # scripts/lib に __pycache__ を作らない
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import ci_paths  # noqa: E402

MARK = re.compile(r"outside-ref:\s*allow\s+(\S.*)")
TOKEN = re.compile(
    r"""(?P<lc>//[^\n]*)|(?P<bc>/\*.*?\*/)|(?P<s>"(?:\\.|[^"\\\n])*")|(?P<raw>`[^`]*`)|(?P<ch>'(?:\\.|[^'\\\n])+')"""
    r"""|(?P<id>[A-Za-z_]\w*)|(?P<ws>\s+)|(?P<p>.)""",
    re.S,
)
# この字を含む区切りから後ろは、実行時に決まる名前 (glob・書式・展開) として落とす。
# `[` と `%` 単独は入れない: テストデータの `a%1b[31m.md` のような名前を「親の dir を読む」と数えてしまう
DYNAMIC = re.compile(r"[*?$]|%[sdvq]")


def lex(src):
    """Go のソースを (種類, 値, 行) の並びにする。コメントは行ごとの本文として別に返す。"""
    toks = []
    comments = {}
    line = 1
    for m in TOKEN.finditer(src):
        kind = m.lastgroup
        text = m.group()
        if kind in ("lc", "bc"):
            comments[line] = comments.get(line, "") + text
        elif kind in ("s", "raw"):
            toks.append(("str", text[1:-1], line))
        elif kind == "id":
            toks.append(("id", text, line))
        elif kind == "p":
            toks.append(("p", text, line))
        line += text.count("\n")
    return toks, comments


def dotdot_refs(src):
    """`..` で始まるパスの字面を (パス, 行) で返す。

    読む形は 2 つ: 文字列 1 つ ("../../x") と、Join の先頭から並ぶ文字列の引数 (Join("..", "..", "x"))。
    Join の引数が途中から変数なら、そこまでを返す (解決した先は dir になる)。
    """
    toks, comments = lex(src)
    out = []
    used = set()
    for i, (kind, val, line) in enumerate(toks):
        if kind != "id" or val != "Join" or i + 1 >= len(toks) or toks[i + 1][:2] != ("p", "("):
            continue
        parts = []
        j = i + 2
        while j < len(toks) and toks[j][0] == "str":
            parts.append(j)
            j += 1
            if j >= len(toks) or toks[j][:2] != ("p", ","):
                break
            j += 1
        # 先頭が変数の Join の中の ".." は cwd からの相対ではないので、引数の文字列は単独の字面として数えない
        depth = 1
        k = i + 2
        while k < len(toks) and depth > 0:
            if toks[k][:2] == ("p", "("):
                depth += 1
            elif toks[k][:2] == ("p", ")"):
                depth -= 1
            elif toks[k][0] == "str" and depth == 1:
                used.add(k)
            k += 1
        if parts and toks[parts[0]][1].split("/")[0] == "..":
            out.append(("/".join(toks[k][1] for k in parts), line))
    for i, (kind, val, line) in enumerate(toks):
        # ".." だけの字面は数えない: 不正な名前の入力として並べたテストデータがほとんどで、module の直下のテストでは src/ に解決してしまう
        if kind == "str" and i not in used and val.split("/")[0] == ".." and val != "..":
            out.append((val, line))
    out.sort(key=lambda r: r[1])
    return out, comments


def resolve(root, module, test_file, literal):
    """字面を repo の root からの相対に直す。module の中・repo の外・実在しないものは None。→ (相対パス, dir か)"""
    segs = literal.split("/")
    cut = next((k for k, s in enumerate(segs) if DYNAMIC.search(s)), None)
    if cut is not None:
        segs = segs[:cut]
    base = os.path.dirname(os.path.join(root, test_file))
    target = os.path.normpath(os.path.join(base, *segs))
    rel = os.path.relpath(target, root)
    if rel == ".." or rel.startswith("../"):
        return None
    mod_dir = "src/" + module
    if rel == mod_dir or rel.startswith(mod_dir + "/"):
        return None
    # テストデータの中の `../../etc/passwd` のような字面は、repo の中に実在しないことで外す
    if not os.path.lexists(target):
        return None
    return rel, os.path.isdir(target)


def test_files(root):
    """src/<module>/ の下の *_test.go。module は go.mod を持つ dir。"""
    out = []
    src = os.path.join(root, "src")
    for module in sorted(os.listdir(src)) if os.path.isdir(src) else []:
        if not os.path.isfile(os.path.join(src, module, "go.mod")):
            continue
        for dirpath, dirnames, filenames in os.walk(os.path.join(src, module)):
            dirnames[:] = sorted(d for d in dirnames if d not in ("testdata", "vendor", ".git", "node_modules"))
            for name in sorted(filenames):
                if name.endswith("_test.go"):
                    out.append((module, os.path.relpath(os.path.join(dirpath, name), root)))
    return out


def outside_refs(root):
    """→ [(module, テストのファイル, 行, 相対パス, dir か, 例外の理由 or None)] と、読んだファイルの数"""
    found = []
    files = test_files(root)
    for module, path in files:
        with open(os.path.join(root, path), encoding="utf-8", errors="replace") as f:
            refs, comments = dotdot_refs(f.read())
        for literal, line in refs:
            got = resolve(root, module, path, literal)
            if got is None:
                continue
            m = MARK.search(comments.get(line, ""))
            found.append((module, path, line, got[0], got[1], m.group(1).strip() if m else None))
    return found, len(files)


def uncovered_triggers(root, module, rel, is_dir):
    """rel を覆っていないトリガーの名前。workflow が無ければ両方。"""
    wf = os.path.join(root, ".github", "workflows", "src_%s.yml" % module)
    try:
        with open(wf, encoding="utf-8") as f:
            text = f.read()
    except OSError:
        return ["push", "pull_request"]
    bad = []
    for trig in ("push", "pull_request"):
        pats = ci_paths.trigger_paths(text, trig)
        ok = ci_paths.covers_dir(pats, rel) if is_dir else ci_paths.matches(pats, rel)
        if not ok:
            bad.append(trig)
    return bad


CANARY_SRC = '''package x
// コメントの中の "../../c1" は読まない
var a = "../../s1/file.txt"
var b = filepath.Join("..", "..", "j1", "f.go")
var c = filepath.Join("..", "..", name) // outside-ref: allow 理由の文
var d = `../raw1`
var e = "x ../../mid"
var f = filepath.Join(root, "..", "notfirst")
var g = "../../g/*.json"
var h = []string{"", ".", ".."}
var i = "../../a%1b[31m.md"
'''
CANARY_WANT = [("../../s1/file.txt", 3), ("../../j1/f.go", 4), ("../..", 5), ("../raw1", 6), ("../../g/*.json", 9), ("../../a%1b[31m.md", 11)]


def canary():
    refs, comments = dotdot_refs(CANARY_SRC)
    if refs != CANARY_WANT:
        return "字面の抽出が壊れている: got=%r" % (refs,)
    m = MARK.search(comments.get(5, ""))
    if not m or m.group(1).strip() != "理由の文":
        return "例外の印の読み取りが壊れている: %r" % (comments.get(5),)
    wf = "on:\n  push:\n    paths:\n      - 'a/**'  # c\n      - b/x.sh\n  pull_request:\n    paths:\n      - c/**\njobs:\n  j:\n    paths:\n      - z/**\n"
    if ci_paths.trigger_paths(wf, "push") != ["a/**", "b/x.sh"] or ci_paths.trigger_paths(wf, "pull_request") != ["c/**"]:
        return "workflow の paths の読み取りが壊れている"
    pats = ["a/**", "b/x.sh", "d/*"]
    checks = [
        ci_paths.matches(pats, "a/p/q.go"), ci_paths.matches(pats, "b/x.sh"), not ci_paths.matches(pats, "b/x.sh.bak"),
        not ci_paths.matches(pats, "z/q"), ci_paths.covers_dir(pats, "a/p"), not ci_paths.covers_dir(pats, "b"),
        not ci_paths.covers_dir(pats, "d"), not ci_paths.matches(pats + ["!a/p/**"], "a/p/q.go"),
    ]
    if not all(checks):
        return "paths の照合が壊れている: %r" % (checks,)
    return None


def main(argv):
    root = None
    args = argv[1:]
    while args:
        a = args.pop(0)
        if a == "--root" and args:
            root = args.pop(0)
        else:
            sys.stderr.write("✗ 知らない引数: %s\n" % a)
            return 2
    if root is None:
        root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    broken = canary()
    if broken:
        print("✗ canary: " + broken)
        return 1
    found, n_files = outside_refs(root)
    if n_files == 0:
        print("✗ src/*/ の *_test.go が 1 本も見つからない (発見の仕方が壊れている)")
        return 1
    if not found:
        print("✗ module の外を `..` で読むテストが 1 件も見つからない (%d 本を読んだ。抽出が壊れている)" % n_files)
        return 1
    bad = 0
    allowed = 0
    for module, path, line, rel, is_dir, reason in found:
        if reason is not None:
            allowed += 1
            continue
        for trig in uncovered_triggers(root, module, rel, is_dir):
            bad += 1
            want = rel.rstrip("/") + "/**" if is_dir else rel
            if rel == ".":
                want = "**"
            print("✗ %s:%d: module の外の %s を読むが、.github/workflows/src_%s.yml の %s.paths が覆っていない (足す項目: %s)"
                  % (path, line, rel + ("/" if is_dir and rel != "." else ""), module, trig, want))
    if bad:
        print("  直し方: workflow の push と pull_request の paths に上の項目を足す (足さないと、そのファイルだけを変えた push でこのテストが CI で走らない)。")
        print("  CI を起こさないと決めた参照は、同じ行のコメントに `outside-ref: allow <理由>` を書く")
        return 1
    print("✓ *_test.go %d 本のうち、module の外を `..` で読む参照 %d 件は、どれも workflow の paths が覆っている (例外の印 %d 件)"
          % (n_files, len(found), allowed))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
