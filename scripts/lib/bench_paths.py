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
    "_zshenv.example": "未設定のときの案内の文に出るだけ",
    "_claude/skills": "起動時に裏で link の数を数えるだけ (~/.claude が無い bench では何もしない)",
    "_claude/workflows": "同上",
    "_claude/skills/ja-writing/textlint/package-lock.json": "起動時に裏で hash を取るだけで、中身は所要に関わらない",
    "bin/glogx": "key を押したときの popup だけが起こす",
    "bin/mp3toaac": "シェルの関数の本体。起動時には呼ばない",
    "bin/schedkeys": "予約入力の popup だけが起こす",
    "bin/treefiler": "key を押したときの popup だけが起こす",
    "mac/karabiner.json": "起動時に裏で hash を取るだけで、中身は所要に関わらない",
    "scripts/lib": "tmux-toast が lib の置き場を変数に入れる行。読むファイルは scripts/lib/tmux_* で覆う",
    "scripts/outside_files.py": "計測の前と後に git の外のファイルを数えるだけで、計測の間は動かない",
    "setup.sh": "起動時に裏で hash を取るだけで、中身は所要に関わらない",
}

# 行の中のパスらしい語。`$HOME/dotfiles/bin/x` は HOME から、`${DIR}/bin/x` は /bin から始まる
TOKEN = re.compile(r"/?[\w.@+-]+(?:/[\w.@+-]+)*")
# /bin は入れない: `"$ROOT_DIR"/bin/x` の語も /bin から始まり、区別できない (本物の /bin/sh などと同名のファイルは repo に無い)
SYSTEM = re.compile(r"/(?:opt|usr|sbin|etc|var|tmp|private|dev|System|Library|Applications)(?:/|$)")
# 語の直前がこの形なら、repo の外の置き場 (`${HOMEBREW_PREFIX}/bin/tmux`・`$(brew --prefix)/bin/tmux`)
OUTSIDE = re.compile(r"""(?:\$\{?\w*(?:brew|gopath)\w*\}?|\$\([^()]*brew --prefix[^()]*\)|:/)["']?$""", re.I)
OUTSIDE_VAR = re.compile(r"\w*(?:brew|gopath)\w*$", re.I)
HOME = re.compile(r"""(?:~|\$HOME|\$\{HOME\})["']?$""")
CODE = (".sh", ".zsh", ".conf", ".lua", ".awk")


def is_code(path, text):
    return (path.endswith(CODE) or path in ENTRIES and not path.endswith((".ci", ".json"))
            or path.startswith(".github/actions/") or (path.startswith("bin/") and text.startswith("#!")))


def strip_comment(path, line):
    """行全体か行末のコメントを落とす。引用符が閉じていない所の印と、tmux の書式 (`#{` `#[` `#(`) は残す。"""
    mark = "--" if path.endswith(".lua") else r"#(?![{\[(])"
    for m in re.finditer(r"(?:^|\s)" + mark, line):
        head = line[:m.start()]
        if head.count('"') % 2 == 0 and head.count("'") % 2 == 0:
            return head
    return line


def refs(path, text, tracked, dirs):
    """path のコメントでない所が指す、repo に在るファイルと dir。"""
    here = os.path.dirname(path)
    out = set()

    def add(p, near=False):
        p = os.path.normpath(p)
        if p in tracked or (not near and p in dirs and "/" in p):
            out.add(p)
            return True
        return False

    for line in text.split("\n"):
        line = strip_comment(path, line)
        for m in TOKEN.finditer(line):
            tok, before = m.group(0), line[:m.start()][-1:]
            after_var = tok.startswith("/") and before in tuple("})\"'`")
            parts = tok.strip("/").split("/")
            if OUTSIDE.search(line[:m.start()]) or before in ("$", "{") and OUTSIDE_VAR.match(parts[0]):
                continue
            in_home = before in ("$", "{") and parts[0] == "HOME" and parts.pop(0)
            if (in_home or tok.startswith("/") and HOME.search(line[:m.start()])) and parts[:1] != ["dotfiles"]:
                continue
            # repo の bin/ には tmux・swift など同名の shim がある。実体の絶対パスを shim への参照と読まない
            if SYSTEM.match(tok) and before not in ("}", ")"):
                continue
            # 置き場の変数からの相対 (`$SCRIPT_DIR/lib/x.sh`・`${0%/*}/x`)
            if after_var:
                add(os.path.join(here, *parts), near=True)
            elif parts[0] == ".":
                add(os.path.join(here, *parts), near=True)
            elif len(parts) > 1 and before in ("$", "{"):
                add(os.path.join(here, *parts[1:]), near=True)
            for i in range(len(parts)):
                # 1 語だけの名前は、この repo の設定ファイルの形 (`_zshrc`) で、前に dir があるときだけ
                if i == len(parts) - 1 and not ((i or after_var) and (parts[i].startswith("_") or parts[i] == "setup.sh")):
                    break
                if add("/".join(parts[i:])):
                    break
    return out


def rule_globs(text):
    """rule の frontmatter の paths: の項目。読めない行があれば None。"""
    head = text.split("---", 2)
    out = []
    for line in head[1].split("\n") if len(head) == 3 else []:
        if not re.match(r"\s*-\s", line):
            continue
        m = re.match(r"""\s*-\s+(?:"([^"]+)"|'([^']+)'|([^\s"'#]+))\s*(?:#.*)?$""", line)
        if not m:
            return None
        out.append(m.group(1) or m.group(2) or m.group(3))
    return out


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
    if globs is None:
        bad.append("%s の frontmatter の paths に読めない項目がある" % RULE)
        globs = []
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
