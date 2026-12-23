#!/usr/bin/env python3
"""test_scope.py — 変えたファイルから、回すもの (テスト・Go の module・make の target) と選んだ理由を出す。実行はしない。

使い方:
  scripts/test_scope.py                      差を git から取る: merge-base(HEAD, origin/<push 先のブランチ>) から、
                                             未 commit・未追跡を含む作業ツリーの木まで
  scripts/test_scope.py --base <commit>      起点を名指しする (そこから作業ツリーの木まで)
  scripts/test_scope.py --paths <path>...    差を渡す (repo の root からの相対パス。無いパスは削除として扱う)
  scripts/test_scope.py --tsv ...            1 行 1 項目の `種類<TAB>名前<TAB>理由` で出す (scripts/test_changed.sh が読む)
  scripts/test_scope.py --root <repo> ...    別の checkout を読む (指定しないときは、この script のある repo)
  scripts/test_scope.py --unit --paths <path>...   渡したファイルに対応するテストだけを選ぶ (make test-unit の選び方。下の「--unit の選び方」)
  scripts/test_scope.py --suggest            git の差から、そのまま打てる `make test-unit PATHS="..."` を 1 行出す (差が無ければ何も出さない)
  scripts/test_scope.py --local-gate         git の差に共通の部品があるかを答える (serial-run の hook が、手元の make test を通すかの判定に使う。
                                             rc=0 = ある (1 行目に理由) / rc=3 = 無い (make test-unit の案内を出す))

出力の種類 (--tsv の 1 列目。指定しないときは同じ内容を見出しつきで出す):
  base      差の起点の commit
  tree      差を取った作業ツリーの木 (git から差を取ったときだけ。この木を見て選んだ)
  full      全部に切り替える (名前は `make test-full`)。理由は 3 列目。この行があるとき test / module / target は出さない
  empty     差が無い (毎回回すものだけ。全部は `make test-full`)
  always    差に関わらず毎回回す make の target (test-lint・test-syntax)
  test      回すテスト (tests/ の下の test_*.sh)
  target    回す make の target (test-bats・test-unused-excluding-tests・test-dupscan-gate)
  module    lint と test を回す Go の module (src/<名前>)
  selftest  差のファイルを名指す自己テスト (tests/selftest/。`make test` には入らず `make test-self` が回す)
  self      `make test-self` も要る (検査の仕組みを変えた)
  notest    対応するテストが無い差 (文書など。lint は毎回見る)
  --unit のときだけ出る種類:
  gopkg     package だけを回す Go の module (名前は module、理由に package)。lint は module 全体
  gorun     その module で打つ go test のコマンド (3 列目。module の Makefile の test の flag を写したもの)
  ci        回さずに CI に任せたもの (名前は種類と件数。指定しない選び方なら回すもの)
  for       渡したパスごとの、選んだテスト (3 列目に空白区切り。Go は go:<module>。1 本も無ければ空)

選び方:
  - テストの本文が名指すファイル (basename の一致)。変えた道具を呼ぶ道具までを 1 段辿る (Makefile・setup.sh・_zshrc・_tmux.conf・_claude/settings.json は辿らない)
    変えた・消したテストを、コメントでない行で名指すほかのテストも引く (fixture で起こす・中身を grep するテスト)。
    消したファイル (rename の旧パスを含む) も同じに引く。文書 (.md) は basename でなく、repo の root からのパスをコメントでない行に書いたテストを引く
  - ディレクトリを数え上げるテスト (コメントでない行で、中のファイルを名指さずに参照する) は、その中のファイルが変わったら回す。
    変数の下の dir (`$X/bin`) は、変数が自分の置き場から代入したもの (`$0`・BASH_SOURCE・--show-toplevel と、それを使って代入した変数) の
    ときと、テストの中で代入していない変数 (helper が入れる) のときに限る (一時の repo に作る bin/・src/ を数えない)。
    宣言でその下のパスを名指したテストは、祖先の dir の数え上げでは選ばない
  - テストの中の宣言: `# test-scope: always` (repo 全体を見る。差があれば毎回) / `# test-scope: reads <path>...` (名指さずに読むパス) /
    `# test-scope: local <理由>` (走査の語はあるがこの repo を走査しない。選び方は変えない。宣言の有無は scripts/check_test_scope_decl.sh が見る)
  - src/<m>/ と、src/ の外で Go のテストが読むファイル: .github/workflows/src_<m>.yml の push の paths が覆う module
    (replace で使う module もここから出る)。unused と dupscan gate も、それぞれの workflow の paths から
  - src/<m>/ の変更で回す shell のテスト: src/<m> をパスで読むもの・bin/ の shim (go_autobuild で src/<m> を名指す道具) を `bin/<名前>` で起こすもの・
    go_tool_resolve で <m> の道具を作るもの・それらを書いた tests/ の helper を読むもの。利用側の module (paths で広がった分) の shim を起こすテストは選ばない
    (利用側は Go の lint と test だけを回す)
  - _claude/・.claude/ → tests/claude 全部 / issues/ → tests/issues 全部 / zshlib/・tests/zshrc/ → tests/zshrc 全部 /
    vendor/tmux-plugins → tests/tmux 全部 / vendor/nvim-plugins・nvim/ → tests/nvim 全部 / devtool/ → tests/devtool 全部 / theme/ → tests/theme 全部 /
    _tmux.conf と、それが読み込みのときに起こす script (if-shell・run-shell の行) → tests/tmux 全部と _tmux.conf を名指すテスト
  - 削除 (rename の旧パスを含む) → 加えて tests/issues 全部
  - 全部に切り替える: 共通の部品 (Makefile・make/・tests/lib/・bin/lib/・.github/actions/・runner と gate の道具・この道具。symlink は実体のパスでも照らす)・
    src/ 直下のファイル (文書を除く)・名指すテストが 1 本も無い道具・起点を決められないとき

--unit の選び方 (--paths のファイルごと):
  - 回す: 変えたテスト自身 / そのファイルを直に名指すテスト (呼ぶ道具の 1 段は辿らない。自己テストも含む) / そのファイルそのものを書いた `test-scope: reads` のテスト /
    src/<m>/ の .go は、その package の go test と module の lint (testdata/ の下は testdata の親の package。.go でないファイルは、名前を書いた .go の package。
    どの .go も書いていない .md は回さない。go.mod などは module 全体)
  - package だけを回すのは、module の Makefile の test が `go test <flag> ./...` の 1 行だけのとき (flag をそのまま使う)。
    ほかの形 (prerequisite・2 本目のコマンド・export) の module は module 全体 (`make -C src/<m> test`) を回す
  - 回さない (ci の行に出す): dir ごと丸ごと・数え上げるテスト・`test-scope: always`・dir を書いた reads・呼ぶ道具の 1 段・module の binary を起こす shell のテスト・
    利用側の module・unused・dupscan gate・make test-self
  - 対応するテストが 1 本も無いファイルは notest に名前を出す (lint だけ)
  - パスの誤り (rc=64): 絶対パス・`..`・dir・ignore されたファイル・今も無く、HEAD にも push 先との merge-base にも無いパス (打ち間違い)。
    今は無く、HEAD か merge-base に在るパスは削除として受ける (名指していたテストを回す)

読まないもの: テストがパスを変数で組んで読むファイル (宣言で補う)・2 段以上の呼び出し (zshlib は丸ごとで補う)・
  src/<m> を読む道具 (shim 以外) を名指すテスト・PATH から素の名前で起こす shim。

終了コード: 0 = 選べた (full・empty を含む) / 64 = 使い方の誤り・--unit のパスの誤り / 1 = repo を読めない / 3 = --local-gate で共通の部品が無い
"""
import os
import re
import subprocess
import sys

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "lib"))
import ci_paths  # noqa: E402

# 起点と木を決める道具は、読む repo (--root) のものでなく、この script と同じ checkout のものを使う (--root の先に同じ道具があるとは限らない)
TOOLS = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ALWAYS = ("test-lint", "test-syntax")
HUBS = {"Makefile", "setup.sh", "_zshrc", "_tmux.conf", "_claude/settings.json"}
FULL_EXACT = {
    "Makefile", ".github/go-version", "global_go_version", ".tmux-version",
    "scripts/test_bare_bin_guard.sh", "scripts/run_make_targets_parallel.sh", "scripts/tree_fingerprint.sh",
    "scripts/verified_trees.sh", "scripts/discover_shell_scripts.sh", "scripts/lint_test_scripts.sh",
    "scripts/test_changed.sh", "scripts/test_scope.py", "scripts/lib/ci_paths.py",
}
FULL_PREFIX = ("make/", "tests/lib/", "bin/lib/", ".github/actions/")
SELF_EXACT = {
    "Makefile", "scripts/test_bare_bin_guard.sh", "scripts/run_make_targets_parallel.sh", "scripts/tree_fingerprint.sh",
    "scripts/verified_trees.sh", "scripts/test_changed.sh", "scripts/test_scope.py", "scripts/lib/ci_paths.py",
}
SELF_PREFIX = ("make/", "tests/selftest/", ".github/")
TARGET_WORKFLOWS = {"test-unused-excluding-tests": "unused.yml", "test-dupscan-gate": "dupscan-gate.yml"}
DIR_RULES = (
    (("_claude/", ".claude/"), "tests/claude"),
    (("issues/",), "tests/issues"),
    (("zshlib/", "tests/zshrc/"), "tests/zshrc"),
    (("vendor/tmux-plugins/",), "tests/tmux"),
    (("vendor/nvim-plugins/", "nvim/", "_nviminit.lua"), "tests/nvim"),
    (("devtool/",), "tests/devtool"),
    (("theme/",), "tests/theme"),
    (("_tmux.conf",), "tests/tmux"),
)
NOTEST = re.compile(
    r"(^|/)(LICENSE|README\.md|AGENTS\.md|CLAUDE\.md)$|\.md$|\.txt$|^docs/|^vendor/|^keyboards/|^\.gitignore$|^Brewfile$|^_pryrc$|^_gemrc$|^_rspec$"
    r"|^mac/|^\.envrc$|^gomi$|^etc_hosts$|^pre-commit-config\.yml$|^\.yamllint$|^\.dupscan\.json$|^\.gitmodules$|^_gitconfig$|^_codex/"
    r"|^global_node_version$|^_zshenv\.example$")
NO_GRAPH = ("src/", "issues/", "vendor/", "docs/", "keyboards/")
TOK = re.compile(r"[A-Za-z0-9_.\-]+")
CALL = re.compile(r"/([A-Za-z0-9_.\-]+)")
SEG = re.compile(r"[^\s\"'`)(;|&<>/]+")
DECL = re.compile(r"^#\s*test-scope:\s*(always\s*$|local\s+\S.*$|reads\s+(\S.*)$)", re.M)
CONF_LOAD = re.compile(r"^\s*(?:if-shell|run-shell|if|run)\s")
COMMENT = re.compile(r"^\s*#.*$", re.M)
ROOT_ASSIGN = re.compile(r"^\s*(?:local\s+|typeset\s+|export\s+|readonly\s+)?(\w+)=.*(?:\$0|BASH_SOURCE|\$\{0:|\$\{\(%\):|--show-toplevel)", re.M)
ASSIGN = re.compile(r"(?:^|[;&|(]|\bthen\b|\bdo\b)\s*(?:local\s+|typeset\s+|export\s+|readonly\s+)?(\w+)=([^;\n]*)", re.M)
VAR_BEFORE = re.compile(r"\$\{?(\w+)\}?\"?/$")
SHIM = re.compile(r"bin/[^/]+$")
CONF_SCRIPT = re.compile(r"/((?:scripts|bin)/[A-Za-z0-9_.\-]+)")


def common_part(p, full_real):
    """p が共通の部品 (変えたら全部を回すもの) なら理由を返す。違えば None。full_real は full_real_of の結果。"""
    if p in FULL_EXACT or p.startswith(FULL_PREFIX):
        return "共通の部品: %s" % p
    if p in full_real:
        return "共通の部品: %s (%s の実体)" % (p, full_real[p])
    return None


def full_real_of(root, files):
    """共通の部品が symlink なら、実体を変えても同じ部品が変わる → {実体のパス: 部品のパス}"""
    out = {}
    for f in files:
        if (f in FULL_EXACT or f.startswith(FULL_PREFIX)) and os.path.islink(os.path.join(root, f)):
            real = os.path.relpath(os.path.realpath(os.path.join(root, f)), os.path.realpath(root))
            out[real] = f
    return out


def is_test(path):
    base = os.path.basename(path)
    if path.startswith("tests/") and base.startswith("test_") and base.endswith(".sh") and "helper" not in base:
        return True
    return path.startswith("tests/") and path.count("/") == 1 and base.endswith(".bats")


def is_selftest(path):
    return path.startswith("tests/selftest/")


def rootvars(text):
    """自分の置き場から代入した変数と、それを使って代入した変数の名前。"""
    got = set(ROOT_ASSIGN.findall(text))
    grew = True
    while grew:
        grew = False
        for name, rhs in ASSIGN.findall(text):
            if name not in got and any(re.search(r"\$\{?%s\b" % re.escape(v), rhs) for v in got):
                got.add(name)
                grew = True
    return got


class Repo:
    """今の作業ツリーから、選択に使う索引を作る (追跡しているファイルと、ignore されていない未追跡)。"""

    def __init__(self, root):
        self.root = root
        out = subprocess.run(["git", "-C", root, "ls-files", "-co", "--exclude-standard", "-z"], capture_output=True)
        if out.returncode != 0:
            raise RuntimeError("git ls-files が失敗した: " + out.stderr.decode("utf-8", "replace").strip())
        files = [f for f in out.stdout.decode("utf-8", "replace").split("\0") if f and not f.endswith("/")]
        self.files = set(files)
        self.tree = set(files)
        for f in files:
            parts = f.split("/")
            for i in range(1, len(parts)):
                self.tree.add("/".join(parts[:i]))
        self.tests = sorted(f for f in files if is_test(f) and os.path.isfile(os.path.join(root, f)))
        self.cands = [f for f in files if not f.startswith(NO_GRAPH) and not is_test(f) and not f.endswith(".md")]
        self.candset = set(self.cands)
        self.text = {f: self._read(f) for f in self.cands + self.tests}
        self.code = {t: COMMENT.sub("", self.text[t]) for t in self.tests}
        self.rootvars = {t: rootvars(self.text[t]) for t in self.tests}
        self.assigned = {t: {n for n, _ in ASSIGN.findall(self.text[t])} for t in self.tests}
        self.names = {}    # basename → それを語として含むテスト
        self.tokens = {}   # テスト → 語
        for t in self.tests:
            toks = set(TOK.findall(self.text[t]))
            toks |= {x.rstrip(".") for x in toks}
            self.tokens[t] = toks
            for x in toks:
                self.names.setdefault(x, set()).add(t)
        self.callers = {}  # basename → それを `/<basename>` の形で呼ぶ道具
        for f in self.cands:
            for m in CALL.finditer(self.text[f]):
                self.callers.setdefault(m.group(1).rstrip("."), set()).add(f)
        self.always = []
        self.reads = []    # (テスト, パス)
        for t in self.tests:
            if is_selftest(t):
                continue
            for m in DECL.finditer(self.text[t]):
                if m.group(1).startswith("local"):
                    continue
                if m.group(2) is None:
                    self.always.append(t)
                else:
                    self.reads.extend((t, p.rstrip("/")) for p in m.group(2).split())
        self.modules = sorted(f.split("/")[1] for f in files if re.match(r"src/[^/]+/go\.mod$", f))
        self.module_paths = {}
        for m in self.modules:
            self.module_paths[m] = ci_paths.trigger_paths(self._read(".github/workflows/src_%s.yml" % m), "push")
        self.target_paths = {t: ci_paths.trigger_paths(self._read(".github/workflows/" + w), "push") for t, w in TARGET_WORKFLOWS.items()}
        self.full_real = full_real_of(root, files)
        self.conf_load = set()
        for line in self._read("_tmux.conf").split("\n"):
            if CONF_LOAD.match(line):
                self.conf_load |= set(CONF_SCRIPT.findall(line))

    def _read(self, f):
        try:
            with open(os.path.join(self.root, f), "rb") as fh:
                data = fh.read()
        except OSError:
            return ""
        return "" if b"\0" in data[:4096] else data.decode("utf-8", "replace")

    def under(self, d):
        return [t for t in self.tests if t.startswith(d + "/")]

    def naming(self, path, hops):
        """path を名指すテスト。hops=1 なら、path を呼ぶ道具を名指すテストも。"""
        if path.endswith(".md"):
            return self.reading(path)
        bases = {os.path.basename(path)}
        if hops:
            bases |= {os.path.basename(c) for c in self.callers.get(os.path.basename(path), ()) if c not in HUBS and c != path}
        out = set()
        for b in bases:
            out |= self.names.get(b, set())
        return out

    def naming_in_code(self, path):
        """path の basename を、コメントでない行に書いているテスト。1 本も無ければ、コメントで名指すテストまで広げる (0 本にしない)。"""
        got = self.naming(path, 0)
        pat = re.compile(r"(?<![\w.\-])" + re.escape(os.path.basename(path)) + r"(?![\w\-])")
        return {t for t in got if pat.search(self.code[t])} or got

    def reading(self, path):
        """path を repo の root からのパスで、コメントでない行に書いているテスト (同じ名前の多い文書を basename で引かない)。"""
        if "/" in path:
            pat = re.compile(r"(?<![\w.\-])" + re.escape(path) + r"(?![\w.\-/])")
        else:
            pat = re.compile(r"(?:\$\{?\w+\}?\"?/|(?<![\w./\-]))" + re.escape(path) + r"(?![\w.\-/])")
        return {t for t in self.tests if pat.search(self.code[t])}

    def using(self, path):
        """path (テスト) の名前を、コメントでない行に書いているほかのテスト (fixture で起こす・中身を grep する)。
        コメントは数えない: テストどうしは「〜は test_x.sh が見る」と名前を挙げ合うので、数えると関係の無いテストまで選ぶ。"""
        pat = re.compile(r"(?<![\w.\-])" + re.escape(os.path.basename(path)) + r"(?![\w.\-])")
        return {t for t in self.tests if t != path and pat.search(self.code[t])}

    def graphed(self, path):
        """名指しで引く対象か (今あるファイルと、消したファイル)。"""
        if path in self.candset:
            return True
        return path not in self.files and not path.startswith(NO_GRAPH) and not is_test(path)

    def scratch_var(self, test, name):
        # テストの中で代入していない変数 (helper・環境が入れる root) は、一時の dir と決めない
        return name in self.assigned[test] and name not in self.rootvars[test]

    def enumerates(self, test, d):
        """テストのコメントでない行が、ディレクトリ d を中のファイルを名指さずに参照しているか。"""
        txt = self.code[test]
        start = 0
        while True:
            i = txt.find(d, start)
            if i < 0:
                return False
            start = i + 1
            before = txt[max(0, i - 40):i]
            if "/" in d:
                if before[-1:] and re.match(r"[\w.\-]", before[-1:]):
                    continue
            elif not re.search(r"(?:\$\{?\w+\}?\"?/|\.\./|(?<![\w.])\./)$", before):
                continue
            elif VAR_BEFORE.search(before) and self.scratch_var(test, VAR_BEFORE.search(before).group(1)):
                # 一時の repo の中に作る dir (fixture の bin/・src/) を、この repo の dir の数え上げに数えない。
                # 変数の名前では決めない (ROOT を fixture に使うテストがある)。自分の置き場から代入した変数だけを root と読む
                continue
            rest = txt[i + len(d):]
            if not rest or not re.match(r"[\w.\-/]", rest[0]):
                return True
            if rest[0] != "/":
                continue
            m = SEG.match(rest[1:])
            seg = m.group(0) if m else ""
            if seg == "" or re.search(r"[*?$\[{]", seg) or (d + "/" + seg) not in self.tree:
                return True

    def enumerating(self, path):
        parts = path.split("/")
        out = {}
        for i in range(1, len(parts)):
            d = "/".join(parts[:i])
            if d.startswith(("vendor", "keyboards")):
                continue
            for t in self.tests:
                # 宣言でその下のパスを名指したテストは、祖先の dir の数え上げより宣言の方が狭く言っている
                if any(rt == t and rp.startswith(d + "/") for rt, rp in self.reads):
                    continue
                if t not in out and self.enumerates(t, d):
                    out[t] = d
        return out

    def module_tests(self, m):
        """module m の binary を起こすテストと、src/<m> をパスで読むテスト → {テスト: 理由}。

        src/<m> の語を本文に含むだけの道具までは辿らない (その道具を名指すテストの大半は binary を起こさない)。
        binary を起こす道具は、bin/ の shim (go_autobuild で src/<m> を名指すもの) から取る。"""
        pat = re.compile(r"src/" + re.escape(m) + r"(?![A-Za-z0-9_\-])")
        shims = {os.path.basename(f) for f in self.cands if SHIM.match(f) and "go_autobuild" in self.text[f] and pat.search(self.text[f])}
        out = {}
        call = re.compile(r"bin/(" + "|".join(re.escape(x) for x in sorted(shims)) + r")(?![\w.\-])") if shims else None
        tool = re.compile(r"go_tool_resolve\s+\S+\s+\S+\s+" + re.escape(m) + r"(?![\w\-])")
        def uses(txt):
            if pat.search(txt) or tool.search(txt):
                return "src/%s を読むテスト" % m
            hit = call.search(txt) if call else None
            return "bin/%s (src/%s の binary) を起こすテスト" % (hit.group(1), m) if hit else None

        helpers = {os.path.basename(f): uses(COMMENT.sub("", self.text[f])) for f in self.cands if f.startswith("tests/")}
        helpers = {b: w for b, w in helpers.items() if w}
        out = {}
        for t in self.tests:
            why = uses(self.code[t])
            if not why:
                via = sorted(b for b in helpers if re.search(r"/" + re.escape(b) + r"(?![\w.\-])", self.code[t]))
                why = "%s (テストの helper %s から)" % (helpers[via[0]], via[0]) if via else None
            if why:
                out[t] = why
        return out


class Plan:
    def __init__(self):
        self.full = None
        self.items = {}  # (種類, 名前) → 理由の並び
        self.order = []

    def add(self, kind, name, why):
        key = (kind, name)
        if key not in self.items:
            self.items[key] = []
            self.order.append(key)
        if why not in self.items[key]:
            self.items[key].append(why)

    def names(self, kind):
        return [n for k, n in self.order if k == kind]

    def rows(self):
        """(種類, 名前, 理由) を出す順に返す。"""
        out = []
        kinds = ("base", "tree", "full", "empty", "always", "self") if self.full else (
            "base", "tree", "empty", "always", "test", "target", "module", "gopkg", "gorun", "selftest", "self", "notest", "ci", "for")
        for kind in kinds:
            if kind == "full":
                out.append(("full", "make test-full", self.full))
                continue
            for k, n in sorted(self.order) if kind in ("test", "module", "gopkg", "gorun", "selftest") else self.order:
                if k == kind:
                    why = self.items[(k, n)]
                    out.append((k, n, why[0] + (" (ほか %d 件の理由)" % (len(why) - 1) if len(why) > 1 else "")))
        return out


def select(repo, changes):
    """changes: [(状態 (A・M・D など), パス)] → Plan"""
    plan = Plan()
    for t in ALWAYS:
        plan.add("always", t, "毎回回す")
    if not changes:
        plan.add("empty", "差が無い", "毎回回すものだけを回す。全部は make test-full")
        return plan

    def pick(tests, why):
        for t in tests:
            if is_selftest(t):
                plan.add("selftest", t, why)
                plan.add("self", "make test-self", "自己テストが名指すファイルを変えた: " + why)
            elif t.endswith(".bats"):
                plan.add("target", "test-bats", "%s ← %s" % (t, why))
            else:
                plan.add("test", t, why)

    def switch(why):
        if plan.full is None:
            plan.full = why

    for t in repo.always:
        pick([t], "repo 全体を見るテスト (test-scope: always)")
    for st, p in changes:
        handled = False
        for t, d in repo.enumerating(p).items():
            if not is_selftest(t):
                pick([t], "%s: %s/ を数え上げるテスト" % (p, d))
        for t, d in repo.reads:
            if p == d or p.startswith(d + "/"):
                pick([t], "%s: テストの宣言 (test-scope: reads %s)" % (p, d))
        if st[:1] in ("D", "R"):
            pick(repo.under("tests/issues"), "%s: 削除したパスを issue の本文が指していないかを見る" % p)
        if p in SELF_EXACT or p.startswith(SELF_PREFIX):
            plan.add("self", "make test-self", "%s: 検査の仕組み" % p)
        common = common_part(p, repo.full_real)
        if common:
            switch(common)
            continue
        mods = [m for m in repo.modules if ci_paths.matches(repo.module_paths[m], p)]
        for m in mods:
            plan.add("module", m, "%s: src_%s.yml の paths" % (p, m))
            handled = True
        for target, pats in repo.target_paths.items():
            if ci_paths.matches(pats, p):
                plan.add("target", target, "%s: %s の paths" % (p, TARGET_WORKFLOWS[target]))
        if p.startswith("src/"):
            seg = p.split("/")[1]
            if "/" not in p[4:]:
                pick(repo.naming(p, 0), "%s を名指すテスト" % p)
                if not handled and p.endswith(".md"):
                    plan.add("notest", p, "文書 (索引の照合は test-lint が毎回見る)")
                elif not handled:
                    switch("src/ 直下のファイル: %s" % p)
            elif seg not in repo.modules:
                switch("module でない src/ の dir: %s" % p)
            else:
                if seg not in mods:
                    switch("src_%s.yml の paths が自分の module を覆っていない: %s" % (seg, p))
                for t, why in repo.module_tests(seg).items():
                    pick([t], "%s: %s" % (p, why))
            continue
        if p.startswith(".github/"):
            continue
        if is_selftest(p):
            if is_test(p) and p in repo.files:
                plan.add("selftest", p, "変えた自己テスト")
            continue
        for prefixes, d in DIR_RULES:
            if any(p.startswith(x) if x.endswith("/") else p == x for x in prefixes):
                pick(repo.under(d), "%s: %s を丸ごと" % (p, d))
                handled = True
        if p.startswith("tests/"):
            if is_test(p) or (os.path.basename(p).startswith("test_") and p.endswith(".sh")):
                if p in repo.files:
                    pick([p], "変えたテスト")
                pick(repo.using(p), "%s を使うテスト" % p)
                continue
            got = repo.naming(p, 1)
            top = "/".join(p.split("/")[:2])
            pick(got, "%s を名指すテスト" % p)
            if not got and not handled:
                same = repo.under(top)
                pick(same, "%s: 名指すテストが無いので %s を丸ごと" % (p, top))
                if not same:
                    if NOTEST.search(p):
                        plan.add("notest", p, "文書")
                    else:
                        switch("tests/ の下で関係を決められない: %s" % p)
            continue
        if p in repo.conf_load:
            pick(repo.under("tests/tmux"), "%s: _tmux.conf が読み込みのときに起こす" % p)
            pick(repo.naming("_tmux.conf", 0), "%s: _tmux.conf が読み込みのときに起こす (conf を名指すテスト)" % p)
            handled = True
        if repo.graphed(p):
            got = repo.naming(p, 0 if p in HUBS else 1)
            pick(got, "%s を名指すテスト (呼ぶ道具までを含む)" % p)
            handled = handled or bool(got)
        elif p.endswith(".md"):
            got = repo.reading(p)
            pick(got, "%s を読むテスト" % p)
            handled = handled or bool(got)
        if handled:
            continue
        if NOTEST.search(p):
            plan.add("notest", p, "対応するテストが無い (lint は毎回見る)")
        else:
            switch("名指すテストが 1 本も無い: %s" % p)
    return plan


GO_TEST_ALL = re.compile(r"^go test (.*?)\s*\./\.\.\.$")
MAKE_ENV = re.compile(r"^(export|unexport|SHELL|\.SHELLFLAGS|GOFLAGS)\b", re.M)


def module_test_flags(text):
    """module の Makefile (text) の test が `go test <flag> ./...` の 1 行だけなら flag を返す。違えば None。

    None のときは package だけを回さない: 2 本目のコマンド・prerequisite・export した変数を、package だけの go test は落とす。"""
    lines = text.split("\n")
    if "test:" not in lines or MAKE_ENV.search(text):
        return None
    recipe = []
    for line in lines[lines.index("test:") + 1:]:
        if line.startswith("\t"):
            if not line.strip().startswith("#"):
                recipe.append(line.strip())
        elif line.strip() and not line.startswith("#"):
            # CI でだけ足す行は、手元の make test でも走らない
            if line.startswith("if") and line.strip() != "ifneq ($(CI),)":
                return None
            break
    m = GO_TEST_ALL.match(recipe[0]) if len(recipe) == 1 else None
    # make が展開する `$` を含む flag は、そのまま shell に渡すと別の意味になる
    return m.group(1) if m and "$" not in m.group(1) else None


def go_packages(repo, m, p):
    """src/<m>/ の下の p を変えたときに回す package (module からの `./<dir>` の並び)。module 全体なら None、回すものが無ければ []。"""
    mod = "src/%s/" % m
    rel = p[len(mod):]

    def pkg(d):
        return "./" + d if d else "."

    def has_go(d):
        return any(f.endswith(".go") and os.path.dirname(f) == (mod + d).rstrip("/") for f in repo.files)

    if rel.endswith(".go"):
        d = os.path.dirname(rel)
        return [pkg(d)] if has_go(d) else None
    parts = rel.split("/")
    if "testdata" in parts[:-1]:
        d = "/".join(parts[:parts.index("testdata")])
        return [pkg(d)] if has_go(d) else None
    pat = re.compile(r"(?<![\w.\-])" + re.escape(os.path.basename(rel)) + r"(?![\w\-])")
    dirs = sorted({os.path.dirname(f[len(mod):]) for f in repo.files if f.startswith(mod) and f.endswith(".go") and pat.search(repo._read(f))})
    if dirs:
        return [pkg(d) for d in dirs]
    return [] if rel.endswith(".md") else None


def select_unit(repo, changes):
    """changes: [(状態, パス)] → Plan。渡したファイルに対応するテストだけを選び、指定しない選び方 (select) との差を ci の行に出す。"""
    plan = Plan()
    for t in ALWAYS:
        plan.add("always", t, "毎回回す")
    chosen = set()
    per = {}
    gomods = {}  # module → package の集合 (None は module 全体)

    def pick(p, tests, why):
        for t in sorted(tests):
            chosen.add(t)
            per[p].append(t)
            if is_selftest(t):
                plan.add("selftest", t, why)
            elif t.endswith(".bats"):
                plan.add("target", "test-bats", "%s ← %s" % (t, why))
            else:
                plan.add("test", t, why)

    for st, p in changes:
        per[p] = []
        seg = p.split("/")[1] if p.startswith("src/") and p.count("/") >= 2 else None
        if seg in repo.modules:
            pkgs = go_packages(repo, seg, p)
            if pkgs is None:
                gomods[seg] = None
                plan.add("module", seg, "%s: package を決められないので module 全体" % p)
            elif pkgs and gomods.get(seg, set()) is not None:
                gomods.setdefault(seg, set()).update(pkgs)
            if pkgs is None or pkgs:
                per[p].append("go:" + seg)
        elif is_test(p) or (p.startswith("tests/") and os.path.basename(p).startswith("test_") and p.endswith(".sh")):
            if p in repo.files and is_test(p):
                pick(p, [p], "変えたテスト")
            pick(p, repo.using(p), "%s を使うテスト" % p)
        else:
            pick(p, repo.reading(p) if p.endswith(".md") else repo.naming_in_code(p), "%s を直に名指すテスト" % p)
        pick(p, [t for t, d in repo.reads if d == p], "%s: テストの宣言 (test-scope: reads)" % p)
        if not per[p]:
            plan.add("notest", p, "対応するテストが 0 本 (lint だけ)")
    for m in sorted(gomods):
        flags = module_test_flags(repo._read("src/%s/Makefile" % m))
        if gomods[m] is None:
            continue
        if flags is None:
            plan.add("module", m, "Makefile の test が `go test <flag> ./...` の 1 行でないので module 全体")
        else:
            pkgs = " ".join(sorted(gomods[m]))
            plan.add("gopkg", m, "lint は module 全体、test は %s" % pkgs)
            plan.add("gorun", m, ("go test %s %s" % (flags, pkgs)).replace("  ", " "))

    wide = select(repo, changes)
    if wide.full:
        plan.add("ci", "全部", "指定しない選び方なら全部に切り替わる差 (%s)" % wide.full)
    left = {}
    for kind, name in wide.order:
        if kind in ("test", "selftest") and name not in chosen:
            why = re.sub(r"^\S+: ", "", wide.items[(kind, name)][0])
            left[why] = left.get(why, 0) + 1
    for why in sorted(left, key=lambda w: (-left[w], w)):
        plan.add("ci", "テスト %d 本" % left[why], why)
    users = [m for m in wide.names("module") if m not in gomods]
    if users:
        plan.add("ci", "Go の module %d 個" % len(users), "利用側など (lint と test): " + " ".join(sorted(users)))
    for t in wide.names("target"):
        if t not in plan.names("target"):
            plan.add("ci", t, wide.items[("target", t)][0])
    if wide.names("self"):
        plan.add("ci", "make test-self", wide.items[("self", "make test-self")][0])
    for st, p in changes:
        plan.add("for", p, " ".join(per[p]))
    return plan


def unit_changes(repo, root, paths):
    """--unit の --paths を検査して [(状態, パス)] を返す。誤りがあれば (None, 理由)。"""
    known = None
    changes = []
    for p in paths:
        while p.startswith("./"):
            p = p[2:]
        if not p or p.startswith("/") or ".." in p.split("/"):
            return None, "repo の root からの相対パスで渡す: %s" % p
        full = os.path.join(root, p)
        if os.path.lexists(full):
            if os.path.isdir(full) and not os.path.islink(full):
                return None, "ディレクトリは渡せない (ファイルを 1 本ずつ渡す): %s" % p
            if p not in repo.files:
                return None, "git が ignore しているファイルは渡せない: %s" % p
            changes.append(("M", p))
            continue
        if known is None:
            known = set()
            revs = ["HEAD"]
            start, _, _ = changes_from_git(root, None, tree=False)
            if start:
                revs.append(start)
            for rev in revs:
                r = subprocess.run(["git", "-C", root, "-c", "core.quotePath=false", "ls-tree", "-r", "--name-only", "-z", rev], capture_output=True)
                if r.returncode == 0:
                    known |= set(r.stdout.decode("utf-8", "replace").split("\0"))
        if p not in known:
            return None, "無いパス (打ち間違いか。削除したファイルなら、HEAD か push 先との分岐点に在るパスを渡す): %s" % p
        changes.append(("D", p))
    return changes, None


def suggest(changes):
    """差から、そのまま打てる make test-unit のコマンドを返す (渡せるパスが無ければ空)。空白を含むパスは PATHS に渡せないので外す。"""
    paths = [p for _, p in changes if not re.search(r"\s", p)]
    return 'make test-unit PATHS="%s"' % " ".join(paths) if paths else ""


def local_gate(root):
    """手元の make test を通す差か。→ (rc, 文)"""
    start, got, changes = changes_from_git(root, None)
    if start is None:
        return 0, "起点を決められない (%s)" % got
    out = subprocess.run(["git", "-C", root, "ls-files", "-co", "--exclude-standard", "-z", "--"] + sorted(FULL_EXACT) + [d.rstrip("/") for d in FULL_PREFIX],
                         capture_output=True)
    real = full_real_of(root, [f for f in out.stdout.decode("utf-8", "replace").split("\0") if f]) if out.returncode == 0 else {}
    for _, p in changes:
        why = common_part(p, real)
        if why is None and p.startswith("src/") and "/" not in p[4:] and not p.endswith(".md"):
            why = "src/ 直下のファイル: %s" % p
        if why:
            return 0, why
    cmd = suggest(changes)
    lines = ["差に共通の部品 (Makefile・make/・tests/lib/・bin/lib/・Go のバージョンなど。scripts/test_scope.py の FULL_EXACT と FULL_PREFIX) が無い。"]
    if cmd:
        lines.append("変えたファイルに対応するテストだけを回す: %s" % cmd)
    else:
        lines.append("差が無い (push 先との分岐点から作業ツリーまで)。lint だけなら make test-lint")
    return 3, "\n".join(lines)


def changes_from_git(root, base, tree=True):
    """→ (起点の commit, 作業ツリーの木, [(状態, パス)]) か (None, 理由, None)。tree=False なら起点だけを決めて (起点, None, None)。"""
    def run(*cmd):
        return subprocess.run(cmd, cwd=root, capture_output=True, text=True)

    if base is None:
        lib = os.path.join(TOOLS, "bin/lib/origin_push.sh")
        r = run("bash", "-c", '. "$1" && origin_push_branch "$2"', "_", lib, root)
        branch = r.stdout.strip()
        if r.returncode != 0 or not branch:
            return None, "push 先のブランチを決められない", None
        r = run("git", "merge-base", "HEAD", "origin/" + branch)
        base = r.stdout.strip()
        if r.returncode != 0 or not base:
            return None, "HEAD と origin/%s の merge-base が無い" % branch, None
    else:
        r = run("git", "rev-parse", "--verify", "-q", base + "^{commit}")
        if r.returncode != 0:
            return None, "起点の commit が無い: %s" % base, None
        base = r.stdout.strip()
    if not tree:
        return base, None, None
    r = run(os.path.join(TOOLS, "scripts/verified_trees.sh"), "tree")
    tree = r.stdout.strip()
    if r.returncode != 0 or not tree:
        return None, "作業ツリーの木を作れない", None
    r = run("git", "-c", "core.quotePath=false", "diff", "--name-status", "--no-renames", base, tree)
    if r.returncode != 0:
        return None, "git diff が失敗した", None
    changes = []
    for line in r.stdout.split("\n"):
        if line:
            st, p = line.split("\t", 1)
            changes.append((st[:1], p))
    return base, tree, changes


def render(rows, changes):
    heads = {"base": "起点", "tree": "作業ツリーの木", "full": "🚨 全部に切り替える", "empty": "差が無い", "always": "毎回回す target", "test": "テスト", "target": "target",
             "module": "Go の module (lint と test)", "selftest": "自己テスト (make test-self の側)", "self": "make test-self も要る", "notest": "対応するテストが無い差",
             "gopkg": "Go の package (lint は module 全体)", "gorun": "go test のコマンド", "ci": "回さずに CI に任せたもの", "for": "パスごとの選んだテスト"}
    lines = ["[test-scope] 差 %d 本" % len(changes)]
    last = None
    for kind, name, why in rows:
        if kind != last:
            n = sum(1 for k, _, _ in rows if k == kind)
            lines.append("%s%s:" % (heads[kind], " %d 本" % n if kind in ("test", "module", "gopkg", "selftest") else ""))
            last = kind
        lines.append("  %s  ← %s" % (name, why))
    return "\n".join(lines)


def main(argv):
    root = TOOLS
    tsv = False
    base = None
    paths = None
    unit = False
    mode = None
    args = list(argv)
    while args:
        a = args.pop(0)
        if a in ("-h", "--help"):
            print(__doc__.strip())
            return 0
        if a == "--tsv":
            tsv = True
        elif a == "--unit":
            unit = True
        elif a in ("--suggest", "--local-gate"):
            mode = a
        elif a in ("--root", "--base"):
            if not args:
                print("test_scope: %s に値が無い" % a, file=sys.stderr)
                return 64
            if a == "--root":
                root = os.path.abspath(args.pop(0))
            else:
                base = args.pop(0)
        elif a == "--paths":
            paths = args
            args = []
        else:
            print("test_scope: 知らない引数: %s (--help で使い方)" % a, file=sys.stderr)
            return 64
    if paths is not None and base is not None:
        print("test_scope: --paths と --base は一緒に渡せない", file=sys.stderr)
        return 64
    if paths is not None and not paths:
        print("test_scope: --paths にパスが無い", file=sys.stderr)
        return 64
    if unit and paths is None:
        print("test_scope: --unit は --paths と一緒に渡す", file=sys.stderr)
        return 64
    if mode and (unit or paths is not None or base is not None):
        print("test_scope: %s はほかの選び方の引数と一緒に渡せない" % mode, file=sys.stderr)
        return 64
    if mode == "--local-gate":
        rc, text = local_gate(root)
        print(text)
        return rc
    if mode == "--suggest":
        start, _, changes = changes_from_git(root, None)
        cmd = suggest(changes) if start else ""
        if cmd:
            print(cmd)
        return 0
    try:
        repo = Repo(root)
    except RuntimeError as e:
        print("test_scope: %s" % e, file=sys.stderr)
        return 1
    if not repo.tests:
        print("test_scope: %s にテストが 1 本も見つからない" % root, file=sys.stderr)
        return 1
    start = None
    if unit:
        changes, bad = unit_changes(repo, root, paths)
        if changes is None:
            print("test_scope: %s" % bad, file=sys.stderr)
            return 64
        plan = select_unit(repo, changes)
    elif paths is not None:
        changes = []
        for p in paths:
            while p.startswith("./"):
                p = p[2:]
            if not p or p.startswith("/") or ".." in p.split("/"):
                print("test_scope: repo の root からの相対パスで渡す: %s" % p, file=sys.stderr)
                return 64
            changes.append(("M" if os.path.lexists(os.path.join(root, p)) else "D", p))
        plan = select(repo, changes)
    else:
        start, got, changes = changes_from_git(root, base)
        if start is None:
            changes = []
            plan = select(repo, [])
            plan.items.pop(("empty", "差が無い"))
            plan.order.remove(("empty", "差が無い"))
            plan.full = "起点を決められない: %s" % got
        else:
            plan = select(repo, changes)
            plan.add("base", start, "ここから作業ツリーの木までの差")
            plan.add("tree", got, "差を取った作業ツリーの木")
    rows = plan.rows()
    if tsv:
        for row in rows:
            print("\t".join(row))
    else:
        print(render(rows, changes))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
