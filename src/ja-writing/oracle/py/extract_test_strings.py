"""本家の tests/test_*.py と conftest.py から、入力の集まり testdata/corpus/upstream-tests/ を作る。

usage: python3 -I extract_test_strings.py <本家の tests の dir> <書き出す dir>

pytest は動かさず、ファイルを ast で読んで、非 ASCII を含む 6 字以上の文字列の定数を出た順に集め (同じ文字列は 1 回だけ)、
ファイルごとに合計 12,000 字までを (足すと超える文字列は飛ばして) 空行で区切って <名前>.txt に書く。1 件も無いファイルは書かない。
書き出す dir にある、今回書かなかった .txt は消さずに名前を出す (本家から消えたテスト。消すかは人が決める)。
"""
import ast
import sys
from pathlib import Path

MAX_CHARS = 12000
MIN_CHARS = 6


def strings(source):
    seen = set()
    nodes = [n for n in ast.walk(ast.parse(source)) if isinstance(n, ast.Constant) and isinstance(n.value, str)]
    for node in nodes:
        value = node.value
        if any("\ud800" <= ch <= "\udfff" for ch in value):
            continue  # 単独のサロゲートは UTF-8 のファイルに書けない (入力の集まりは UTF-8 だけ)
        if len(value) >= MIN_CHARS and not value.isascii() and value not in seen:
            seen.add(value)
            yield value


def main():
    tests, out = Path(sys.argv[1]), Path(sys.argv[2])
    written = set()
    for path in sorted(tests.glob("test_*.py")) + [tests / "conftest.py"]:
        parts, total = [], 0
        for value in strings(path.read_text(encoding="utf-8")):
            if total + len(value) > MAX_CHARS:
                continue  # 止めずに飛ばす: 後ろにある短い文は入る
            parts.append(value)
            total += len(value)
        if parts:
            name = path.stem + ".txt"
            (out / name).write_bytes(("\n\n".join(parts) + "\n").encode("utf-8"))
            written.add(name)
    for old in sorted(p.name for p in out.glob("*.txt") if p.name not in written):
        print("今回の本家に無い:", old)
    print(len(written), "ファイルを書いた")


if __name__ == "__main__":
    main()
