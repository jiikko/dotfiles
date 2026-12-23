"""scripts/check_bench_paths.sh の本体。説明・検出しない形・rc は check_bench_paths.sh の冒頭。"""
import os
import re
import subprocess
import sys

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import ci_paths  # noqa: E402

WORKFLOW = ".github/workflows/bench.yml"
RULE = ".claude/rules/bench-watch-after-push.md"

# bench が読むと分かっているもの。参照を辿る起点で、paths から消えたら落とす
ENTRIES = (
    WORKFLOW, "tests/run_bench.sh", "tests/bench_stats.sh", "tests/check_bench_budgets.sh",
    "tests/nvim/bench_nvim.sh", "tests/zshrc/bench_zsh.sh", "tests/tmux/bench_tmux.sh", "tests/glogx/bench_glogx.sh",
    "tests/nvim/bench_budgets.ci", "tests/zshrc/bench_budgets.ci", "tests/tmux/bench_budgets.ci", "tests/glogx/bench_budgets.ci",
    "_nviminit.lua", "_lazy-lock.json", "_zshrc", "_zlogin", "_tmux.conf",
)

# paths に入れない参照先 → 理由。参照が無くなったら消す (残っていれば落とす)
EXEMPT = {
    "_claude/skills": "起動時に裏で link の数を数えるだけ (~/.claude が無い bench では何もしない)",
    "_claude/workflows": "同上",
    "bin/glogx": "key を押したときの popup だけが起こす",
    "bin/mp3toaac": "シェルの関数の本体。起動時には呼ばない",
    "bin/schedkeys": "予約入力の popup だけが起こす",
    "bin/treefiler": "key を押したときの popup だけが起こす",
    "mac/karabiner.json": "起動時に裏で hash を取るだけで、中身は所要に関わらない",
    "scripts/lib": "tmux-toast が lib の置き場を変数に入れる行。読むファイルは scripts/lib/tmux_* で覆う",
    "setup.sh": "起動時に裏で hash を取るだけで、中身は所要に関わらない",
}

REF = re.compile(r"(?<![\w.-])((?:scripts|bin|zshlib|vendor|_claude|src|tests|mac|nvim)/[\w./-]*[\w-]|setup\.sh)")
NEAR = re.compile(r"/((?:lib/)?[\w-]+\.(?:sh|zsh|awk|py))\b")
SHELL = (".sh", ".zsh", ".conf")


def is_code(path, text):
    return path.endswith(SHELL) or path in ENTRIES or (path.startswith("bin/") and text.startswith("#!"))


def refs(path, text, tracked, dirs):
    """path のコメントでない行が指す、repo に在るファイルと dir。"""
    mark = "--" if path.endswith(".lua") else "#"
    here = os.path.dirname(path)
    out = set()
    for line in text.split("\n"):
        if line.lstrip().startswith(mark):
            continue
        cands = [m.group(1) for m in REF.finditer(line)] + [os.path.join(here, m.group(1)) for m in NEAR.finditer(line)]
        for c in map(os.path.normpath, cands):
            if c in tracked or (c in dirs and "/" in c):
                out.add(c)
    return out


def rule_globs(text):
    """rule の frontmatter の paths: の項目。"""
    head = text.split("---", 2)
    if len(head) < 3:
        return []
    return re.findall(r'^\s*-\s*"([^"]+)"\s*$', head[1], re.M)


def main(argv):
    root = argv[0]
    modules = argv[1:]  # bench がビルドする Go の module (replace を辿った後)
    out = subprocess.run(["git", "-C", root, "ls-files", "-z"], capture_output=True, check=True)
    tracked = {f for f in out.stdout.decode("utf-8", "replace").split("\0") if f}
    dirs = set()
    for f in tracked:
        d = os.path.dirname(f)
        while d:
            dirs.add(d)
            d = os.path.dirname(d)

    def read(path):
        try:
            with open(os.path.join(root, path), encoding="utf-8", errors="replace") as f:
                return f.read()
        except OSError:
            return ""  # 作業ツリーから消えているファイル・dir への symlink

    wf = read(WORKFLOW)
    push, pr = (ci_paths.trigger_paths(wf, t) for t in ("push", "pull_request"))
    bad = []
    if not push:
        bad.append("%s の push に paths が無い" % WORKFLOW)
    if push != pr:
        bad.append("%s の push と pull_request の paths が違う: %s" % (WORKFLOW, " ".join(sorted(set(push) ^ set(pr))) or "順番だけ"))
    for e in ENTRIES:
        if not ci_paths.matches(push, e):
            bad.append("bench が読む %s が paths に無い" % e)
    for m in modules:
        if not ci_paths.covers_dir(push, "src/" + m):
            bad.append("bench がビルドする Go の module が paths に無い。足す項目: src/%s/**" % m)

    used, scanned, seen = set(), 0, 0
    for path in sorted(f for f in tracked if ci_paths.matches(push, f) and not f.startswith(("src/", "vendor/"))):
        text = read(path)
        if not is_code(path, text):
            continue
        scanned += 1
        for r in sorted(refs(path, text, tracked, dirs)):
            seen += 1
            if ci_paths.covers_dir(push, r) if r in dirs else ci_paths.matches(push, r):
                continue
            if r in EXEMPT:
                used.add(r)
                continue
            bad.append("%s が参照する %s が paths に無い" % (path, r))
    for r in sorted(set(EXEMPT) - used):
        bad.append("例外の %s は、もう参照されていないか paths に入っている (EXEMPT から消す)" % r)

    globs = rule_globs(read(RULE))
    ruled = [f for f in sorted(tracked) if ci_paths.matches(globs, f)]
    for f in ruled:
        if not ci_paths.matches(push, f):
            bad.append("%s は %s が Bench を待てと言うのに、paths に無い (Bench が起動しない)" % (f, RULE))

    if not (modules and scanned and seen and ruled):
        bad.append("対象が 0 件: module %d / 読んだファイル %d / 参照 %d / rule の対象 %d" % (len(modules), scanned, seen, len(ruled)))
    if bad:
        for b in bad:
            print("✗ " + b)
        print("  bench の所要に関わるなら %s の paths (push と pull_request の両方) に足す。関わらないなら scripts/lib/bench_paths.py の EXEMPT に理由を書く" % WORKFLOW)
        return 1
    print("✓ Bench の paths: module %d 個 / %d ファイルの参照 %d 件 / rule の対象 %d ファイルを覆っている (例外 %d 件)" % (len(modules), scanned, seen, len(ruled), len(used)))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
