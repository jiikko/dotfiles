"""本家の 2 つのバージョンの module の定数 (正規表現・語の並び・数) を比べ、足された・変わった・消えたものを出す。本家のバージョンを上げるときに使う。

usage: python3 -B diff_constants.py <旧の scripts の dir> <新の scripts の dir> <module (yomiyasu_diff など)>

正規表現は、ソースの字面 (f 文字列や連結) でなく compile した後の pattern と flags を JSON の文字列で出す (Go の表へ手で写さずに取れる)。
関数とクラスは名前だけを、足された・消えたときに出す (中身の違いは diff で読む)。差が無ければ何も出さない。
"""
import importlib
import json
import sys
import types


def load(folder, name):
    for loaded in [m for m in sys.modules if m.startswith("yomiyasu_") or m == "markdown_visibility"]:
        del sys.modules[loaded]
    sys.path.insert(0, folder)
    try:
        module = importlib.import_module(name)
    finally:
        sys.path.pop(0)
    return {k: v for k, v in vars(module).items() if not k.startswith("__") and not isinstance(v, types.ModuleType)}


def plain(value):
    if hasattr(value, "pattern"):
        return {"pattern": value.pattern, "flags": value.flags}
    if callable(value):
        return "(関数かクラス)"
    if isinstance(value, (list, tuple)):
        return [plain(v) for v in value]
    if isinstance(value, (set, frozenset)):
        return sorted(repr(v) for v in value)
    if isinstance(value, dict):
        return {repr(k): plain(v) for k, v in value.items()}
    return value if isinstance(value, (str, int, float, bool, type(None))) else f"({type(value).__name__})"


def main():
    if len(sys.argv) != 4:
        sys.exit(__doc__)
    old, new = load(sys.argv[1], sys.argv[3]), load(sys.argv[2], sys.argv[3])
    if not old or not new:
        sys.exit(f"{sys.argv[3]} に定数が無い (dir を確かめる)")
    for name in sorted(old.keys() | new.keys()):
        if name not in new:
            print("消えた", name)
        elif name not in old:
            print("足された", name, json.dumps(plain(new[name]), ensure_ascii=False))
        elif plain(old[name]) != plain(new[name]):
            print("変わった", name, json.dumps(plain(new[name]), ensure_ascii=False))


main()
