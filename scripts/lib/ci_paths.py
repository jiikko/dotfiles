"""GitHub Actions の workflow の `on.<trigger>.paths` を読み、パスが覆われているかを答える。

scripts/check_go_test_outside_refs.sh・scripts/check_bench_paths.sh・scripts/test_scope.py・scripts/ci_scope_miss.py が import する (paths の読み方を 2 つ持たない)。
"""
import re

_KEY = re.compile(r"^(\s+)([A-Za-z_][A-Za-z_0-9-]*):")


def trigger_paths(text, trigger, key="paths"):
    """workflow の本文から、trigger (push / pull_request) の key (paths / paths-ignore) の項目を順に返す。

    YAML として解釈しない: lint の job に YAML の parser を足さないため。読むのは block の形 (`paths:` の下の `- x`) だけで、
    flow の形 (`paths: [a, b]`) と anchor は読まない (この repo の workflow には無い)。
    key でない方と jobs の下の同名のキーは読まない。
    """
    out = []
    in_on = False
    on_indent = 0
    in_trigger = False
    in_block = False
    for line in text.split("\n"):
        if re.match(r"^on:", line):
            in_on, on_indent, in_trigger, in_block = True, 0, False, False
            continue
        if re.match(r"^[^\s#]", line):
            in_on = in_trigger = in_block = False
            continue
        if not in_on:
            continue
        m = _KEY.match(line)
        if m:
            indent = len(m.group(1))
            if on_indent == 0:
                on_indent = indent
            # トリガーの名前を列挙しない: 知らない名前のトリガーで前のトリガーの判定が次へ漏れる
            if indent == on_indent:
                in_trigger = m.group(2) == trigger
                in_block = False
                continue
        m = re.match(r"^\s*(paths(?:-ignore)?):(\s*(?:#.*)?$)?", line)
        if m:
            in_block = in_trigger and m.group(1) == key and m.group(2) is not None
            continue
        if not in_block:
            continue
        if re.match(r"^\s*(#|$)", line):
            continue
        m = re.match(r"^\s*-\s*(.*)$", line)
        if not m:
            in_block = False
            continue
        item = m.group(1).strip()
        if item[:1] in ("'", '"'):
            end = item.find(item[0], 1)
            item = item[1:end] if end > 0 else item[1:]
        else:
            item = re.sub(r"\s+#.*$", "", item).strip()
        if item:
            out.append(item)
    return out


def _to_regex(pattern):
    out = []
    i = 0
    while i < len(pattern):
        c = pattern[i]
        if pattern.startswith("**/", i):
            out.append("(?:.*/)?")
            i += 3
        elif pattern.startswith("**", i):
            out.append(".*")
            i += 2
        elif c == "*":
            out.append("[^/]*")
            i += 1
        elif c == "?":
            out.append("[^/]")
            i += 1
        else:
            out.append(re.escape(c))
            i += 1
    return re.compile("^" + "".join(out) + "$")


def matches(patterns, path):
    """paths の項目の並びが path (repo の root からの相対) に当たるか。`!` の項目は後勝ちで外す。"""
    hit = False
    for p in patterns:
        negate = p.startswith("!")
        if _to_regex(p[1:] if negate else p).match(path):
            hit = not negate
    return hit


def push_starts(text, files):
    """files を変えた push で、workflow が起動するか。"""
    only, ignore = trigger_paths(text, "push"), trigger_paths(text, "push", "paths-ignore")
    if only:
        return any(matches(only, f) for f in files)
    return not ignore or any(not matches(ignore, f) for f in files)


def covers_dir(patterns, directory):
    """directory の下のどの深さのファイルにも当たるか。

    今あるファイルを 1 本ずつ当てない: `dir/*.sh` のような項目は今の中身には全部当たっても、後で足したファイルを落とす。
    """
    base = directory.rstrip("/")
    probe = "__probe__/__probe__.x"
    return matches(patterns, probe if base in ("", ".") else base + "/" + probe)
