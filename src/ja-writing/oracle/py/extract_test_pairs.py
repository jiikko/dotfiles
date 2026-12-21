"""本家のテストが diff に渡した (元の文, 書き直した文) の組を集め、testdata/diff-pairs.json を作る。

usage: python3 -I extract_test_pairs.py <本家の checkout> <書き出すファイル>

本家の checkout の写しを一時フォルダに作り、写しの yomiyasu_diff.py の _build_full_diff に「引数をファイルへ足す」行を差し込んで、yomiyasu_diff を読むテスト
(check・hook・性能・配布のものを除く) を unittest で動かす。テストが作る文 (f 文字列・繰り返し・乱数) と CLI の子プロセスに渡した文も入る。
合わせて MAX_CHARS 字を超える組と、UTF-8 に書けない組は入れない。組は中身の昇順に並べる (テストを動かす順で変わらない)。
落ちたテストの名前は出すが止めない: 写しに行を足したので、2 つの置き場のファイルが同じかを見るテストは落ちることがある。
"""
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

MAX_CHARS = 1500
SKIP = re.compile(r"check|hook|optimization|perf|infra|versions|recovery_skill|skill_package|pycache|lint_output|doc_type|input_paths|stdio")
HEAD = "def _build_full_diff(orig: str, rw: str, encoding_notes: Sequence[dict] | None) -> tuple:\n"
RECORD = '''    import json as _json, os as _os
    with open(_os.path.join(_os.environ["PAIRS_OUT"], str(_os.getpid()) + ".jsonl"), "a", encoding="ascii") as _out:
        _out.write(_json.dumps([orig, rw]) + "\\n")
'''


def run(tests, name, env):
    done = subprocess.run([sys.executable, "-m", "unittest", name], cwd=tests, env=env, stdin=subprocess.DEVNULL, capture_output=True)
    return name, done.returncode


def writable(text):
    return not any("\ud800" <= ch <= "\udfff" for ch in text)


def main():
    source, out = Path(sys.argv[1]), Path(sys.argv[2])
    with tempfile.TemporaryDirectory() as temp:
        copy, home, records = (Path(temp) / name for name in ("copy", "home", "records"))
        shutil.copytree(source, copy, ignore=shutil.ignore_patterns(".git"))
        home.mkdir()
        records.mkdir()
        patched = 0
        for script in copy.rglob("yomiyasu_diff.py"):
            text = script.read_text(encoding="utf-8")
            if text.count(HEAD) != 1:
                sys.exit("{}: _build_full_diff の定義の形が変わった".format(script))
            script.write_text(text.replace(HEAD, HEAD + RECORD), encoding="utf-8")
            patched += 1
        tests = copy / "tests"
        names = [p.stem for p in sorted(tests.glob("test_*.py")) if not SKIP.search(p.stem) and "yomiyasu_diff" in p.read_text(encoding="utf-8")]
        if not patched or not names:
            sys.exit("本家の yomiyasu_diff.py かテストが見つからない")
        env = dict(os.environ, HOME=str(home), PAIRS_OUT=str(records), PYTHONDONTWRITEBYTECODE="1")
        with ThreadPoolExecutor(max_workers=8) as pool:
            failed = [name for name, rc in pool.map(lambda n: run(tests, n, env), names) if rc != 0]
        pairs = {tuple(json.loads(line)) for path in records.glob("*.jsonl") for line in path.open(encoding="ascii")}
    kept = sorted(p for p in pairs if len(p[0]) + len(p[1]) <= MAX_CHARS and all(map(writable, p)))
    if not kept:
        sys.exit("組が 1 つも取れなかった")
    out.write_text("[\n" + ",\n".join(json.dumps(p, ensure_ascii=False) for p in kept) + "\n]\n", encoding="utf-8")
    print("テスト {} 本 (落ちた: {})・組 {} 件のうち {} 件を書いた".format(len(names), " ".join(failed) or "なし", len(pairs), len(kept)))


if __name__ == "__main__":
    main()
