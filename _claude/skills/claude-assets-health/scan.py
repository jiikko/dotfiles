#!/usr/bin/env python3
"""rule・skill・CLAUDE.md を読み取りだけで走査し、モデルに読ませる前の機械の候補を出す (claude-assets-health の Step 1)。

使い方: python3 -I scan.py --root <repo の絶対パス>
  対象 = <root>/CLAUDE.md・<root>/_claude/CLAUDE.md・<root>/_claude/rules/*.md・<root>/.claude/rules/*.md・
         <root>/_claude/skills/*/SKILL.md (在るものだけ。dotfiles の配置を前提にする)
出す節:
  1. 実在しない参照の候補: コードスパンと Markdown のリンクのうちパスの形をしたもの・裸の rule のファイル名・
     `issue NNN` / `retro NNN` / `epic NNN` の番号で、この repo に見つからないもの。別の repo のものも混ざるので候補であり、判定はモデルが行う
  2. 強調の密度: ファイルごとの 🚨・強い語 (必ず / 絶対 / 禁止 / MUST / NEVER)・太字の数を 1000 字あたりで並べる
  3. skill の発火語の重なり: description の「」の語のうち、2 つ以上の skill に出るもの
  4. skill-eval のケースが無い skill (<root>/_claude/skill-evals/<name>/ が無い)
rc: 0 = 走査を終えた (候補の有無は問わない。末尾の「候補の合計」を読む) /
    2 = 使い方の誤り・対象の群が空・参照を 1 件も解決できなかった群がある・解決の較正 (canary) が外れた
検出しないもの: 文の意味の古さ (消えた決定に依存した文)・規範どうしの矛盾・別の repo にある参照先の実在・
  コードスパンに入っていないパス・`~/.claude/` の下で dotfiles に実体を持たないもの (実際の ~/.claude で確かめる)
"""
import argparse
import os
import pathlib
import re
import sys

PATH_PREFIXES = ("~/dotfiles/", "~/.claude/", ".claude/", "_claude/", "scripts/", "bin/", "tests/",
                 "src/", "docs/", "issues/", "devtool/", "mac/")
UNRESOLVABLE = re.compile(r"[*<>{}$\[\]|…]|\.\.\.|NNN|YYYY|<|XXX")
# 別の repo の issue・retro を指す文脈。これに続く番号はこの repo で探さない
EXTERNAL_REPO = re.compile(r"(obaket|vlc-multi-video-player|my-products|SnapTrim|good-chrome-extensions|"
                           r"dropbox-multi-video-player|pro-con)[^\n。]{0,12}$")
ISSUE_REF = re.compile(r"(?<![\w-])(issue|retro|epic)[ /]?(\d{3,4})(?!\d)")
STRONG = re.compile(r"必ず|絶対|禁止|MUST|NEVER|CRITICAL")
QUOTED = re.compile(r"「([^」]{2,40})」")


def die(msg):
    print(f"scan.py: {msg}", file=sys.stderr)
    sys.exit(2)


def targets(root):
    groups = {
        "CLAUDE.md": [root / "CLAUDE.md", root / "_claude" / "CLAUDE.md"],
        "rules": sorted((root / "_claude" / "rules").glob("*.md")) + sorted((root / ".claude" / "rules").glob("*.md")),
        "skills": sorted((root / "_claude" / "skills").glob("*/SKILL.md")),
    }
    return {g: [p for p in ps if p.is_file()] for g, ps in groups.items()}


def resolve_path(token, src, root):
    """参照のパスを実体へ解決できれば True。~/.claude/ は dotfiles の _claude/ に link されている前提で読む。"""
    home = pathlib.Path.home()
    cands = []
    if token.startswith("~/dotfiles/"):
        cands.append(root / token[len("~/dotfiles/"):])
    elif token.startswith("~/.claude/"):
        rest = token[len("~/.claude/"):]
        cands += [root / "_claude" / rest, home / ".claude" / rest]
    else:
        cands += [root / token, src.parent / token]
    return any(c.exists() for c in cands)


def rule_file_index(root):
    names = set()
    for d in ("_claude/rules", "_claude/rules-rationale", "_claude/rules-checklists", "_claude/issue-rules.d",
              ".claude/rules", "_claude"):
        for p in (root / d).glob("*.md"):
            names.add(p.name)
    for p in list((root / "_claude" / "skills").glob("*/*.md")) + list((root / "_claude" / "agents").glob("*.md")):
        names.add(p.name)
    return names


def issue_index(root):
    nums = set()
    for p in (root / "issues").rglob("*"):
        m = re.match(r"(\d{3,4})(?:-|$)", p.name)
        if m:
            nums.add(int(m.group(1)))
    return nums


def path_tokens(text):
    for m in re.finditer(r"`([^`\n]+)`|\]\(([^)\s]+)\)", text):
        raw = (m.group(1) or m.group(2)).strip()
        yield m.start(), raw.split()[0] if raw else raw


def scan_refs(groups, root):
    rule_names = rule_file_index(root)
    issues = issue_index(root)
    found, checked, resolved = [], {}, {}
    for g, files in groups.items():
        checked[g] = resolved[g] = 0
        for f in files:
            text = f.read_text(encoding="utf-8")
            line_of = lambda pos: text.count("\n", 0, pos) + 1
            for pos, tok in path_tokens(text):
                tok = re.sub(r"[:#].*$", "", tok).rstrip(".,、。)")
                if not tok or UNRESOLVABLE.search(tok) or tok.startswith(("http", "-")):
                    continue
                if tok.startswith(PATH_PREFIXES):
                    checked[g] += 1
                    if resolve_path(tok, f, root):
                        resolved[g] += 1
                    else:
                        found.append((f, line_of(pos), "パス", tok))
                elif re.fullmatch(r"[a-z0-9][a-z0-9-]*\.md", tok) and tok not in ("CLAUDE.md", "SKILL.md", "README.md", "MEMORY.md"):
                    checked[g] += 1
                    if tok in rule_names:
                        resolved[g] += 1
                    else:
                        found.append((f, line_of(pos), "rule のファイル名", tok))
            if not (root / "issues").is_dir():
                continue
            for m in ISSUE_REF.finditer(text):
                if EXTERNAL_REPO.search(text[max(0, m.start() - 40):m.start()]):
                    continue
                checked[g] += 1
                if int(m.group(2)) in issues:
                    resolved[g] += 1
                else:
                    found.append((f, line_of(m.start()), "issue の番号", m.group(0)))
    return found, checked, resolved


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


def trigger_overlap(skills):
    by_phrase = {}
    for s in skills:
        for ph in set(QUOTED.findall(description(s))):
            by_phrase.setdefault(ph.strip(), set()).add(s.parent.name)
    return sorted((ph, sorted(names)) for ph, names in by_phrase.items() if len(names) > 1)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--root", required=True)
    a = ap.parse_args()
    root = pathlib.Path(a.root)
    if not root.is_absolute() or not root.is_dir():
        die(f"--root は在る dir の絶対パスで渡す: {a.root}")
    groups = targets(root)
    for g, files in groups.items():
        if not files:
            die(f"対象の群 {g} が空 (--root の取り違え?)")
    # 較正: 必ず在るパスが解決でき、無いパスが解決できないこと (同じ関数を通す)
    src = groups["CLAUDE.md"][0]
    if not resolve_path("_claude/CLAUDE.md", src, root) or resolve_path("_claude/__scan_canary_absent__", src, root):
        die("参照の解決の較正が外れた (resolve_path が壊れている)")

    rel = lambda p: os.path.relpath(p, root)
    found, checked, resolved = scan_refs(groups, root)
    for g in groups:
        if resolved[g] == 0:
            die(f"群 {g} で参照を 1 件も解決できなかった (照合 {checked[g]} 件。抽出か解決が壊れている)")

    print(f"# 対象: {', '.join(f'{g} {len(fs)} 本' for g, fs in groups.items())}")
    found = sorted(set(found), key=lambda r: (str(r[0]), r[1], r[3]))
    print(f"\n## 1. 実在しない参照の候補 ({len(found)} 件。照合 {sum(checked.values())} 件・解決 {sum(resolved.values())} 件)")
    for f, ln, kind, tok in found:
        print(f"{rel(f)}:{ln}\t{kind}\t{tok}")

    print("\n## 2. 強調の密度 (1000 字あたり。上位 15。字数 / 🚨 / 強い語 / 太字)")
    rows = emphasis(groups)
    for dens, f, n, al, st, bo in rows[:15]:
        print(f"{dens:5.1f}\t{rel(f)}\t{n} 字 / {al} / {st} / {bo}")
    tot = [sum(r[i] for r in rows) for i in (2, 3, 4, 5)]
    print(f"合計: {tot[0]} 字 / 🚨 {tot[1]} / 強い語 {tot[2]} / 太字 {tot[3]}")

    overlap = trigger_overlap(groups["skills"])
    print(f"\n## 3. skill の発火語の重なり ({len(overlap)} 件)")
    for ph, names in overlap:
        print(f"「{ph}」\t{', '.join(names)}")

    evals = root / "_claude" / "skill-evals"
    no_eval = [s.parent.name for s in groups["skills"] if not (evals / s.parent.name).is_dir()]
    print(f"\n## 4. skill-eval のケースが無い skill ({len(no_eval)} 本)")
    for n in no_eval:
        print(n)

    print(f"\n候補の合計: 参照 {len(found)} / 発火語の重なり {len(overlap)} / eval なし {len(no_eval)}")


if __name__ == "__main__":
    main()
