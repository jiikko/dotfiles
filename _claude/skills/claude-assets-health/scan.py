#!/usr/bin/env python3
"""rule・skill・CLAUDE.md を読み取りだけで走査し、モデルに読ませる前の機械の候補を出す (claude-assets-health の Step 1)。

使い方: python3 -I -B scan.py --root <repo の絶対パス> [--personal <dotfiles の木の絶対パス>]
  対象 = <root>/CLAUDE.md・<root>/_claude/CLAUDE.md・<root>/_claude/rules/*.md・<root>/_claude/rules-checklists/*.md
         (rule が「Read する」と指す規範)・<root>/.claude/rules/*.md・<root>/_claude/skills/*/SKILL.md (在るものだけ)
  <root>/_claude/ が無い repo (dotfiles 以外) では、<root>/CLAUDE.md・CLAUDE.local.md・.claude/CLAUDE.md・.claude/rules/**/*.md・.claude/skills/*/SKILL.md。
         ~/.claude/ と ~/dotfiles/ の参照は個人用の層で解決し、発火語も個人用の skill と比べる (同じセッションに一緒に載るため)。
         個人用の層は HOME の下から読む。dotfiles の worktree で直した後の中身と比べるなら、その木を --personal で渡す
出す節:
  1. 実在しない参照の候補: コードスパン (全部の語)・fence の中の語・Markdown のリンクのうちパスの形をしたもの、裸の rule のファイル名、
     `issue NNN` / `retro NNN` / `epic NNN` の番号で、この repo に見つからないもの。別の repo のもの・例・出力のファイル名も混ざるので候補であり、
     判定はモデルが行う
  2. 強調の密度: ファイルごとの 🚨・強い語 (必ず / 絶対 / 禁止 / MUST / NEVER / CRITICAL)・太字の数を 1000 字あたりで並べる
  3. skill の発火語: description の「」の語が 2 つ以上の skill に出る・片方の語を含む組と、「」の語を持たない skill
  4. skill-eval のケースが無い skill (<root>/_claude/skill-evals/<name>/<case>/prompt.md が無い。bin/skill-eval は case.yaml と深い段も数えるが、
     今の skill-evals はすべてこの形)。_claude/ の無い repo では数えない
rc: 0 = 走査を終えた (候補の有無は問わない。末尾の「候補の合計」を読む) /
    2 = 使い方の誤り・対象の群が空・参照を 1 件も解決できなかった群か種類がある・抽出か解決の較正 (canary) が外れた。
        _claude/ の無い repo は小さく、群が無い・参照が 1 件だけで切れている、が普通に起きるので、群が全部空のときだけ 2 にし、解決 0 件は ⚠ の行で出す
検出しないもの:
  - 文の意味の古さ (消えた決定に依存した文)・規範どうしの矛盾 (SKILL.md の観点でモデルが読む)
  - 別の repo にある参照先の実在。`~/.claude/` は repo の `_claude/` だけで解決する (実際の ~/.claude は本体の checkout を指すので、
    worktree で消したものも在ると読んでしまう)。~/.claude にだけ在るものは候補に出る
  - issue 番号は「最大番号以下で欠番」か「最大番号より上」しか見分けられない (番号はほぼ詰まっている。別の repo の番号も在ると読む)
  - 照合する語の形は 3 つだけ: 接頭辞 (PATH_PREFIXES) で始まる / スラッシュを含み拡張子が FILE_EXT にある / 小文字・数字・- だけの裸の md 名。
    スラッシュの無い md 以外のファイル名 (`check.sh`)・FILE_EXT に無い拡張子 (`.lua`・`.tsx`)・拡張子の無いパス・大文字や _ を含む裸の md 名は照合しない
    (例と別の repo の名前が大半で、照合すると候補が雑音で埋まる)
  - 1 語の中で UNRESOLVABLE の字 (`=` `$` `>` `|` など) に接したパスは、語ごと捨てる (`x=scripts/a.sh`・`$HOME/dotfiles/...`)
  - _claude/ の無い repo では、途中の dir を省いた書き方 (backend/app/x.go を app/x.go) を在ると読むため、末尾が同じ別のファイルが残っていれば、
    消えたファイルへの参照も候補に出ない。git の repo でない dir では末尾の照合をせず、⚠ の行を出す
  - EXTERNAL_REPO_NAMES に載っている repo 自身を --root にしたとき、その名前の直後にある参照 (別の repo のものと読んで出さない)
  - 入れ子の CLAUDE.md・skill の補助の md (claude-md-refresh と各 skill の担当)
  - 強調の数は目安: 行をまたぐ太字は数えず、コードスパンの中の強い語も数える
"""
import argparse
import functools
import os
import pathlib
import re
import subprocess
import sys

PATH_PREFIXES = ("~/dotfiles/", "~/.claude/", ".claude/", "_claude/", "scripts/", "bin/", "tests/",
                 "src/", "docs/", "issues/", "devtool/", "mac/")
FILE_EXT = re.compile(r"\.(md|sh|py|go|yml|yaml|json|toml|zsh|rb|swift|js|ts)$")
UNRESOLVABLE = re.compile(r"[*<>{}$\[\]|…\"'=]|\.\.\.|NNN|YYYY|XXX")
# 別の repo を指す文脈。これに続く issue の番号とパスはこの repo で探さない
EXTERNAL_REPO_NAMES = ("obaket", "vlc-multi-video-player", "VLCMultiVideoPlayer", "my-products", "SnapTrim",
                       "good-chrome-extensions", "dropbox-multi-video-player", "pro-con", "ThumbnailThumb")
# 名前と参照のあいだを句読点・リンクの閉じで切る。切らないと「SnapTrim、`bin/x`」「[obaket の手順](docs/x.md)」の dotfiles のパスまで隠れる
CONTEXT_GAP = r"[^\n。、,.\]]{0,12}$"
EXTERNAL_REPO = re.compile(r"(" + "|".join(EXTERNAL_REPO_NAMES) + r")" + CONTEXT_GAP)
# dotfiles の中にも同じ名前の dir があった (src/pro-con。2026-12-29 に消した)。パスの判定に使うと、その dir の古いパスを隠す
IN_REPO_NAMES = ("pro-con",)
EXTERNAL_PATH_CONTEXT = re.compile(r"(" + "|".join(n for n in EXTERNAL_REPO_NAMES if n not in IN_REPO_NAMES) + r")" + CONTEXT_GAP)
# この repo を名指すパスは、直前の文脈に関わらず dotfiles のもの
OWN_REPO_PREFIXES = ("~/dotfiles/", "~/.claude/", "_claude/")
ISSUE_REF = re.compile(r"(?<![\w-])(issue|retro|epic)[ /#-]{0,2}(\d{3,4})(?!\d)", re.I)
STRONG = re.compile(r"必ず|絶対|禁止|MUST|NEVER|CRITICAL")
QUOTED = re.compile(r"「([^」]{2,40})」")
IGNORED_NAMES = ("CLAUDE.md", "SKILL.md", "README.md", "MEMORY.md")
KINDS = ("パス", "rule のファイル名", "issue の番号")


def die(msg):
    print(f"scan.py: {msg}", file=sys.stderr)
    sys.exit(2)


class Personal:
    """dotfiles 以外の repo を見るときに一緒に載る、個人用の層の置き場。"""
    claude = pathlib.Path.home() / ".claude"
    dotfiles = pathlib.Path.home() / "dotfiles"


def has_global_layout(root):
    """dotfiles の配置 (個人用の層の実体の _claude/) を持つ repo か。"""
    return (root / "_claude").is_dir()


def targets(root):
    if not has_global_layout(root):
        groups = {
            "CLAUDE.md": [root / "CLAUDE.md", root / "CLAUDE.local.md", root / ".claude" / "CLAUDE.md"],
            "rules": sorted((root / ".claude" / "rules").rglob("*.md")),
            "skills": sorted((root / ".claude" / "skills").glob("*/SKILL.md")),
        }
        return {g: [p for p in ps if p.is_file()] for g, ps in groups.items()}
    groups = {
        "CLAUDE.md": [root / "CLAUDE.md", root / "_claude" / "CLAUDE.md"],
        "rules": sorted((root / "_claude" / "rules").glob("*.md")) + sorted((root / "_claude" / "rules-checklists").glob("*.md"))
        + sorted((root / ".claude" / "rules").glob("*.md")),
        "skills": sorted((root / "_claude" / "skills").glob("*/SKILL.md")),
    }
    return {g: [p for p in ps if p.is_file()] for g, ps in groups.items()}


@functools.lru_cache(maxsize=None)
def repo_paths(root):
    """repo の中のファイルと dir (ignore されたものを除く) の相対パス。先頭に / を付け、末尾の一致を dir の境目で比べられるようにする。"""
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    r = subprocess.run(["git", "-C", str(root), "ls-files", "-coz", "--exclude-standard"], capture_output=True, env=env)
    if r.returncode != 0:
        return None
    out = set()
    for name in r.stdout.decode("utf-8", "surrogateescape").split("\0"):
        # 消したがまだ index に残るファイルは、在ると数えない
        if name and (root / name).exists():
            p = pathlib.PurePosixPath(name)
            out.add("/" + name)
            out.update("/" + str(d) for d in p.parents if str(d) != ".")
    return frozenset(out)


def resolve_tail(token, root):
    """途中の dir を省いた参照を、末尾の一致で探す。dotfiles の配置では使わない (省かない書き方が規約で、使うと古いパスを隠す)。"""
    if has_global_layout(root) or token.startswith(("~", ".")):
        return False
    tail = "/" + token.rstrip("/")
    return any(p.endswith(tail) for p in repo_paths(root) or ())


def resolve_path(token, src, root):
    """参照のパスを repo の中の実体へ解決できれば True。~/.claude/ は dotfiles の _claude/ に link されている前提で読む。"""
    if token.startswith(("~/dotfiles/", "~/.claude/")) and not has_global_layout(root):
        head, rest = token[2:].split("/", 1)
        cands = [(Personal.claude if head == ".claude" else Personal.dotfiles) / rest]
    elif token.startswith("~/dotfiles/"):
        cands = [root / token[len("~/dotfiles/"):]]
    elif token.startswith("~/.claude/"):
        cands = [root / "_claude" / token[len("~/.claude/"):]]
    else:
        cands = [root / token, src.parent / token, root / "_claude" / token]
    return any(c.exists() for c in cands) or resolve_tail(token, root)


def resolve_rule_name(name, src, root):
    """裸の md のファイル名を、rule の置き場と参照元と同じ dir で探す (rationale は rule と同じ名前なので数えない)。"""
    dirs = [root / "_claude" / "rules", root / "_claude" / "rules-checklists", root / "_claude" / "issue-rules.d",
            root / ".claude" / "rules", root / "_claude" / "agents", root / "_claude", src.parent]
    if not has_global_layout(root):
        dirs += [Personal.claude / "rules"]
    if any((d / name).is_file() for d in dirs) or resolve_tail(name, root):
        return True
    # skill は補助のファイルを下の dir (forge の _common/ など) に置き、短い名前で呼ぶ
    return src.name == "SKILL.md" and any(p.is_file() for p in src.parent.rglob(name))


def issue_index(root):
    nums = set()
    for p in (root / "issues").rglob("*.md"):
        m = re.match(r"(\d{3,4})-", p.name)
        if m:
            nums.add(int(m.group(1)))
    return nums


def classify(tok):
    """語を照合の種類に分ける。照合しない語は None。"""
    tok = re.sub(r"[:#].*$", "", tok).rstrip(".,、。)")
    if not tok or UNRESOLVABLE.search(tok) or tok.startswith(("http", "-", "/")):
        return None, tok
    if tok.startswith(PATH_PREFIXES) or ("/" in tok and FILE_EXT.search(tok)):
        return "パス", tok
    if re.fullmatch(r"[a-z0-9][a-z0-9-]*\.md", tok) and tok not in IGNORED_NAMES:
        return "rule のファイル名", tok
    return None, tok


def fence_blocks(text):
    """fence の (開始, 終わり) の位置を返す。CommonMark と同じく、開きの印 (``` か ~~~ の 3 つ以上) と同じ字で、開きの長さ以上の行で閉じる。
    字下げは開きと閉じで揃っていなくてよく (箇条書きの中の fence)、行末の CR も許す。行は \\n でだけ切る (U+2028 などで切らない)。
    閉じの無い開きは fence として扱わず、次の行から読み直す (後ろの fence を見落とさない。文書の終わりまでを照合すると散文が雑音になる)。"""
    lines = text.split("\n")
    offs, p = [], 0
    for line in lines:
        offs.append(p)
        p += len(line) + 1
    marks = []  # 各行が印だけの行なら (字, 長さ)
    for line in lines:
        m = re.fullmatch(r"[ \t]*(`{3,}|~{3,})[ \t]*", line.rstrip("\r"))
        marks.append((m.group(1)[0], len(m.group(1))) if m else None)
    # longest[ch][k] = k 行目より後ろにある印だけの行の、最も長い印。閉じが無いと分かる開きでは探しに行かない (閉じの無い開きが続く入力で 2 乗にしない)
    longest = {c: [0] * (len(lines) + 1) for c in "`~"}
    for k in range(len(lines) - 1, -1, -1):
        for c in "`~":
            longest[c][k] = max(longest[c][k + 1], marks[k][1] if marks[k] and marks[k][0] == c else 0)
    blocks, i = [], 0
    while i < len(lines):
        m = re.match(r"[ \t]*(`{3,}|~{3,})", lines[i].rstrip("\r"))
        if m and not (m.group(1)[0] == "`" and "`" in lines[i][m.end():]):
            ch, n = m.group(1)[0], len(m.group(1))
            j = None
            if longest[ch][i + 1] >= n:
                j = next(k for k in range(i + 1, len(lines)) if marks[k] and marks[k][0] == ch and marks[k][1] >= n)
            if j is not None:
                blocks.append((offs[i], min(offs[j] + len(lines[j]) + 1, len(text))))
                i = j + 1
                continue
        i += 1
    return blocks


def ref_tokens(text):
    """(位置, 語) を返す: コードスパンの全部の語・fence の中の全部の語・リンクの先。"""
    blocks = fence_blocks(text)
    spans = [(a, text[a:b]) for a, b in blocks]
    body = text
    for a, b in blocks:
        body = body[:a] + " " * (b - a) + body[b:]
    spans += [(m.start(), m.group(1)) for m in re.finditer(r"`([^`\n]+)`", body)]
    for start, s in spans:
        # 日本語の文に続けて書いたパスもあるので、空白で切った語ではなく ASCII のパスの字の並びを取る
        for w in re.finditer(r"[A-Za-z0-9_.~/@+$<>{}*\[\]|=-]+", s):
            yield start + w.start(), w.group(0)
    for m in re.finditer(r"\]\(([^)\s]+)\)", body):
        yield m.start(1), m.group(1)


def canary(root, src):
    """抽出と解決が既知の入力で既知の答えを返すこと (本走査と同じ関数を通す)。"""
    probe = ("a `bash scripts/x.sh` b [l](../y.md) `z-rule.md`\n```\nrun bin/w\n```\n"
             "1. x\n   ```sh\n   run bin/v\n  ```\n~~~\nrun bin/u\n~~~\n````md\n```sh\nrun bin/t\n```\n````\r\n"
             "```\r\nrun bin/s\r\n```\r\n~~~~ 閉じ忘れ\n```\nrun bin/r\n```\nissue 977, Issue #978")
    toks = [t for _, t in ref_tokens(probe)]
    kinds = {classify(t)[1]: classify(t)[0] for t in toks}
    want = {"scripts/x.sh": "パス", "../y.md": "パス", "z-rule.md": "rule のファイル名", "bin/w": "パス", "bin/v": "パス",
            "bin/u": "パス", "bin/t": "パス", "bin/s": "パス", "bin/r": "パス"}
    issues = [int(m.group(2)) for m in ISSUE_REF.finditer(probe)]
    return (all(kinds.get(k) == v for k, v in want.items()) and issues == [977, 978]
            and resolve_path(src.relative_to(root).as_posix(), src, root) and not resolve_path("_claude/__scan_canary_absent__", src, root))


def external(text, pos, tok):
    """別の repo を指す参照か: 直前に repo の名前がある (「ThumbnailThumb の `bin/tt-crash-log`」) か、パスが repo の名前で始まる。"""
    if not tok:
        return bool(EXTERNAL_REPO.search(text[max(0, pos - 40):pos]))
    if tok.startswith(OWN_REPO_PREFIXES):
        return False
    head = tok.split("/", 1)[0]
    return bool(EXTERNAL_PATH_CONTEXT.search(text[max(0, pos - 40):pos])) or (head in EXTERNAL_REPO_NAMES and head not in IN_REPO_NAMES)


def scan_refs(groups, root):
    has_issues = (root / "issues").is_dir()
    issues = issue_index(root) if has_issues else set()
    top = max(issues) if issues else 0
    found = []
    checked = {(g, k): 0 for g in groups for k in KINDS}
    resolved = dict(checked)
    for g, files in groups.items():
        for f in files:
            text = f.read_text(encoding="utf-8")
            line_of = lambda pos: text.count("\n", 0, pos) + 1
            for pos, raw in ref_tokens(text):
                kind, tok = classify(raw)
                if kind is None or external(text, pos, tok):
                    continue
                checked[g, kind] += 1
                ok = resolve_path(tok, f, root) if kind == "パス" else resolve_rule_name(tok, f, root)
                if ok:
                    resolved[g, kind] += 1
                else:
                    found.append((f, line_of(pos), kind, tok))
            if not has_issues:
                continue
            for m in ISSUE_REF.finditer(text):
                if external(text, m.start(), ""):
                    continue
                n = int(m.group(2))
                checked[g, "issue の番号"] += 1
                if n in issues:
                    resolved[g, "issue の番号"] += 1
                else:
                    why = "最大番号より上" if n > top else "欠番"
                    found.append((f, line_of(m.start()), f"issue の番号 ({why})", m.group(0)))
    return found, checked, resolved, has_issues


def emphasis(groups):
    rows = []
    for files in groups.values():
        for f in files:
            text = f.read_text(encoding="utf-8")
            n = max(len(text), 1)
            alarm, strong, bold = text.count("🚨"), len(STRONG.findall(text)), len(re.findall(r"\*\*[^*\n]+\*\*", text))
            rows.append(((alarm + strong + bold) * 1000 / n, f, n, alarm, strong, bold))
    return sorted(rows, key=lambda r: r[0], reverse=True)


def description(skill_md):
    m = re.search(r"^description:\s*(.+)$", skill_md.read_text(encoding="utf-8"), re.M)
    return m.group(1) if m else ""


def model_invocable(skill_md):
    """frontmatter に disable-model-invocation: true が無いか (有れば利用者が名指したときだけ起動し、発火語は競合しない)。"""
    m = re.match(r"---\n(.*?)\n---\n", skill_md.read_text(encoding="utf-8"), re.S)
    return not (m and re.search(r"^disable-model-invocation:\s*true\s*$", m.group(1), re.M))


def trigger_overlap(skills, others=()):
    """others (一緒に載る別の層の skill) とは、skills の側が片方に入る組だけを出す。同じ名前なら skills の側を採る。"""
    own = {s.parent.name for s in skills}
    skills = list(skills) + [s for s in others if s.parent.name not in own]
    phrases = {s.parent.name: {p.strip() for p in QUOTED.findall(description(s))} for s in skills if model_invocable(s)}
    rows = set()
    for a, pa in phrases.items():
        for b, pb in phrases.items():
            if a >= b or not (a in own or b in own):
                continue
            for x in pa:
                for y in pb:
                    if x == y:
                        rows.add(("同じ語", f"「{x}」", f"{a}, {b}"))
                    elif len(x) >= 3 and x in y:
                        rows.add(("含む", f"「{x}」⊂「{y}」", f"{a} ⊂ {b}"))
                    elif len(y) >= 3 and y in x:
                        rows.add(("含む", f"「{y}」⊂「{x}」", f"{b} ⊂ {a}"))
    no_phrase = sorted(n for n, p in phrases.items() if not p and n in own)
    return sorted(rows), no_phrase


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--root", required=True)
    ap.add_argument("--personal")
    a = ap.parse_args()
    root = pathlib.Path(a.root)
    if not root.is_absolute() or not root.is_dir():
        die(f"--root は在る dir の絶対パスで渡す: {a.root}")
    strict = has_global_layout(root)
    if a.personal:
        tree = pathlib.Path(a.personal)
        if strict or not tree.is_absolute() or not has_global_layout(tree):
            die(f"--personal は、_claude/ の無い repo を見るときに、_claude/ を持つ木の絶対パスで渡す: {a.personal}")
        Personal.claude, Personal.dotfiles = tree / "_claude", tree
    groups = targets(root)
    for g, files in groups.items():
        if strict and not files:
            die(f"対象の群 {g} が空 (--root の取り違え?)")
    everything = [f for files in groups.values() for f in files]
    if not everything:
        die("CLAUDE.md・.claude/rules・.claude/skills がどれも無い (--root の取り違え?)")
    if not canary(root, everything[0]):
        die("抽出か解決の較正が外れた (ref_tokens / classify / ISSUE_REF / resolve_path が壊れている)")

    rel = lambda p: os.path.relpath(p, root)
    found, checked, resolved, has_issues = scan_refs(groups, root)
    warnings = []
    if not strict and repo_paths(root) is None:
        warnings.append("⚠ git の repo でないので、途中の dir を省いた参照は照合していない (在るものも候補に出る)")
    for g in groups:
        if sum(resolved[g, k] for k in KINDS) == 0:
            n = sum(checked[g, k] for k in KINDS)
            if strict:
                die(f"群 {g} で参照を 1 件も解決できなかった (照合 {n} 件。抽出か解決が壊れている)")
            if n:
                warnings.append(f"⚠ 群 {g}: 照合した {n} 件を 1 件も解決できなかった (全部古いか、パスの書き方がこの道具と合っていない)")
    for k in KINDS if strict else ():
        if k == "issue の番号" and not has_issues:
            continue
        if sum(resolved[g, k] for g in groups) == 0:
            die(f"種類 {k} を 1 件も解決できなかった (照合 {sum(checked[g, k] for g in groups)} 件。抽出か解決が壊れている)")

    found = sorted(set(found), key=lambda r: (str(r[0]), r[1], r[3]))
    print(f"# 対象: {', '.join(f'{g} {len(fs)} 本' for g, fs in groups.items())}")
    if not strict:
        n = len(list((Personal.claude / "skills").glob("*/SKILL.md")))
        print(f"# 配置: _claude/ の無い repo。突き合わせる個人用の層: {Personal.claude} (skill {n} 本)")
    per_kind = " / ".join(f"{k} {sum(checked[g, k] for g in groups)}→{sum(resolved[g, k] for g in groups)}" for k in KINDS)
    print(f"\n## 1. 実在しない参照の候補 ({len(found)} 件。照合→解決: {per_kind})")
    for w in warnings:
        print(w)
    if not has_issues:
        print("(issues/ が無いので issue の番号は照合していない)")
    for f, ln, kind, tok in found:
        print(f"{rel(f)}:{ln}\t{kind}\t{tok}")

    print("\n## 2. 強調の密度 (1000 字あたり。上位 15。字数 / 🚨 / 強い語 / 太字)")
    rows = emphasis(groups)
    for dens, f, n, al, st, bo in rows[:15]:
        print(f"{dens:5.1f}\t{rel(f)}\t{n} 字 / {al} / {st} / {bo}")
    tot = [sum(r[i] for r in rows) for i in (2, 3, 4, 5)]
    print(f"合計: {tot[0]} 字 / 🚨 {tot[1]} / 強い語 {tot[2]} / 太字 {tot[3]}")

    others = [] if strict else sorted((Personal.claude / "skills").glob("*/SKILL.md"))
    overlap, no_phrase = trigger_overlap(groups["skills"], others)
    print(f"\n## 3. skill の発火語 (重なり {len(overlap)} 件 / 「」の語が無い skill {len(no_phrase)} 本)")
    for kind, ph, names in overlap:
        print(f"{kind}\t{ph}\t{names}")
    if no_phrase:
        print(f"「」の語が無い: {', '.join(no_phrase)}")

    no_eval = []
    if strict:
        evals = root / "_claude" / "skill-evals"
        no_eval = [s.parent.name for s in groups["skills"]
                   if not any((evals / s.parent.name).glob("*/prompt.md"))]
        print(f"\n## 4. skill-eval のケースが無い skill ({len(no_eval)} 本)")
        for n in no_eval:
            print(n)
    else:
        print("\n## 4. skill-eval のケースが無い skill (_claude/ の無い repo なので数えない)")

    print(f"\n候補の合計: 参照 {len(found)} / 発火語の重なり {len(overlap)} / eval なし {len(no_eval)}")


if __name__ == "__main__":
    main()
