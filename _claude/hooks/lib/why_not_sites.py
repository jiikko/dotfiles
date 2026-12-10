"""書いたコメントが識別子を禁じている (「`X` にしない」「`X` を付けないこと」) とき、X をコードで使う他の箇所を引いて注入する hook の本体。

起こし方: python3 -I -B why_not_sites.py <この lib の dir>。stdin に PostToolUse(Write / Edit) の hook の JSON。
🚨 止めない (additionalContext だけ)。どんな失敗も出力なしで終える (shell の側が rc を 0 にする)。

なぜ: 不具合を直した箇所に「`X` にしない」と Why not を書いて終えると、同じ X を使う他の箇所は直らず、禁止は 1 か所のコメントにしか残らない
(obaket 2026-12-10: Inspector の「省略中は `.textSelection(.enabled)` を付けないこと」を書いた日、ObaketKeyValueRow は同じ形のまま残った)。
禁止を書いた瞬間が、同じ失敗を他で探し、持ち主に寄せて lint で止めるかを決める時点になる。

検出しない形 (silent): Bash で書いたコメント・Write / Edit の入力に無い行・行頭が // # /* * でないコメント (行の途中のコメント・docstring)・
  禁止の形 (JP_AFTER / EN_BEFORE) の外の言い方 (backtick から離れた禁止・「〜するのはやめる」など)・backtick で囲まない識別子・
  空白や { を含む backtick (コードの断片)・名前に大文字と _ が無く 10 字に満たない識別子 (`sleep` `make` のような一般の語。点の付いた名前は点ごとで数える)・
  「存在しない」「依存しない」などの、禁止でない「〜しない」(JP_AFTER の除外の一覧の外は誤って拾う)・
  git の管理の外のファイル・git grep が読まないファイル (untracked)・テストのファイルの箇所・書いたファイルの中の他の箇所・
  他の箇所が 0 件の識別子・同じ session で一度出した (repo, 識別子)。
脅威モデル: 止めたいのは「禁止を書いた時点で、同じ失敗を他の箇所で一度も探さない」こと。知らせるだけなので、取りこぼしは今までどおり
  (commit の後の copied_knowledge とレビューが残る)、誤りは読んで無視すれば済む。
"""
import json, os, re, subprocess, sys

sys.dont_write_bytecode = True
try:
    sys.path.insert(0, sys.argv[1])
    import session_marks
except Exception:
    session_marks = None

CODE_EXTS = {".swift", ".go", ".sh", ".bash", ".zsh", ".py", ".rb", ".ts", ".tsx", ".js", ".kt", ".rs", ".c", ".h", ".m", ".mm"}
COMMENT = re.compile(r"^\s*(?://+|#+|/\*+|\*+)\s?(.*)$")
# 禁止は backtick の直後で節が終わる形だけを数える (「`X` にしない。」「`X` を付けてはいけない」)。後ろに名詞が続く連体の形
# (「`X` へ渡さない window」) と、間に別の述語が入る形 (「`X` が変わっても再読み込みしない」) は説明の文なので数えない
JP_AFTER = re.compile(r"^[ \t]*(?:を|に|は|で|へ|と|も)?[ \t]*(?:[^\s。、`]{0,6}?|[A-Za-z0-9_.]{1,16}[ \t]*に)"
                      r"(?<!存在|依存|一致|対応|変化|成立|該当|関係)(?:しない|使わない|呼ばない|付けない|渡さない|書かない|入れない|足さない|置かない|戻さない|頼らない|"
                      r"使うな|呼ぶな|付けるな|書くな|てはいけない|てはならない|禁止|避ける)"
                      r"(?:こと|でください|べき)?(?=$|\n|[。、,，;；:：!！)）—–]|[ \t]*[(（]|[ \t]+[-—])")
EN_BEFORE = re.compile(r"\b(?:never|do not|don't|must not|should not|avoid)\s+(?:[\w-]+\s+){0,4}$", re.I)
WINDOW = 120  # 禁止の形を探す、backtick の前後の字数 (長いコメントで文の全体を backtick ごとに走査すると 2 乗になる)
SENTENCE = re.compile(r"(?<=。)|(?<=\. )")
TICK = re.compile(r"`([^`\n]+)`")
TOKEN = re.compile(r"[A-Za-z_][A-Za-z0-9_]{3,}")


def tick_name(tick):
    """backtick の中の主な識別子。`(` より前の最後の `.` 区切りの名前 (`self.textSelection(.enabled)` → textSelection)。
    最後の名前が一般の語なら点ごと (`DispatchQueue.main.async`)。先頭の `@` `$` は外す。
    空白や `{` を含むのはコードの断片で、どれが主な名前か決められないので None。"""
    if re.search(r"[\s{}]", tick):
        return None
    head = tick.split("(", 1)[0].lstrip("@$").strip(".")
    parts = [p for p in head.split(".") if p]
    if not parts or not all(TOKEN.fullmatch(p) or p.isidentifier() for p in parts):
        return None
    last = parts[-1]
    if TOKEN.fullmatch(last) and notable(last):
        return last
    return head if len(parts) > 1 and notable(head) else None


def notable(name):
    """一般の語 (`sleep` `make`) でない名前: 大文字か _ を含むか、10 字以上。"""
    return bool(re.search(r"[A-Z_]", name)) or len(name) >= 10
TEST_PATH = re.compile(r"(^|/)[^/]*Tests?/|_test\.go$|Tests?\.swift$|(^|/)tests?/|_test\.py$|(^|/)test_[^/]*$")
MAX_NAMES = 3
MAX_SITES = 5


def git(args, timeout=3):
    r = subprocess.run(["git"] + args, capture_output=True, timeout=timeout)
    return r.stdout.decode("utf-8", "surrogateescape") if r.returncode == 0 else None


def comment_blocks(text):
    """連続するコメントの行をまとめた ((行全体, 記号を外した本文) の列) の列。"""
    blocks, cur = [], []
    for line in text.split("\n"):
        m = COMMENT.match(line)
        if m:
            cur.append((line.strip(), m.group(1)))
        elif cur:
            blocks.append(cur)
            cur = []
    if cur:
        blocks.append(cur)
    return blocks


def forbidden_names(new_text, old_text):
    """new_text で新しく書いたコメントのうち、禁止の形 (JP_AFTER / EN_BEFORE) で backtick が囲む識別子 (出現順・重複なし)。"""
    old = {l.strip() for l in old_text.split("\n")}
    names = []
    for block in comment_blocks(new_text):
        if all(whole in old for whole, _ in block):
            continue
        # 行は改行のままつなぐ: 行末で終わる禁止 (「`X` を使わない\n// 使うと…」) を、行の途中の連体の形 (「`X` へ渡さない window」) と分ける
        for sentence in SENTENCE.split("\n".join(body.strip() for _, body in block)):
            for m in TICK.finditer(sentence):
                after, before = sentence[m.end():m.end() + WINDOW], sentence[max(0, m.start() - WINDOW):m.start()]
                if not (JP_AFTER.match(after) or EN_BEFORE.search(before.replace("\n", " "))):
                    continue
                n = tick_name(m.group(1))
                if n and n not in names:
                    names.append(n)
    return names


def is_comment(text):
    s = text.strip()
    return s.startswith(("//", "#", "/*", "*"))


def main():
    d = json.load(sys.stdin)
    ti = d.get("tool_input") or {}
    path = ti.get("file_path") or ""
    if not os.path.isabs(path) or os.path.splitext(path)[1] not in CODE_EXTS or not os.path.isfile(path):
        return
    real = os.path.realpath(path)
    root = (git(["-C", os.path.dirname(real), "rev-parse", "--show-toplevel"]) or "").strip()
    if not root:
        return
    rel = os.path.relpath(real, root)
    if "new_string" in ti:
        new_text, old_text = ti.get("new_string") or "", ti.get("old_string") or ""
    else:
        new_text = ti.get("content") or ""
        old_text = git(["-C", root, "show", "HEAD:" + rel]) or ""
    names = forbidden_names(new_text, old_text)
    if not names:
        return
    session = re.sub(r"[^A-Za-z0-9_-]", "_", str(d.get("session_id") or "unknown"))
    marks_path = os.path.join(os.environ.get("XDG_CACHE_HOME") or os.path.expanduser("~/.cache"), "claude-why-not-sites.seen")
    seen = {k + "\t" + v for k, v in session_marks.load(marks_path, session)} if session_marks else set()
    globs = ["*" + e for e in sorted(CODE_EXTS)]
    out = []
    for n in names:
        key = "name\t%s:%s" % (root, n)
        if key in seen:
            continue
        hits = git(["-C", root, "grep", "-n", "-z", "-w", "-F", "-I", "-e", n, "--"] + globs) or ""
        sites = []
        for rec in hits.split("\n"):
            parts = rec.split("\0")
            if len(parts) < 3 or parts[0] == rel or TEST_PATH.search(parts[0]) or is_comment("\0".join(parts[2:])):
                continue
            sites.append("%s:%s" % (parts[0], parts[1]))
        if not sites:
            continue
        if session_marks:
            session_marks.put(marks_path, session, "name", "%s:%s" % (root, n))
        more = " ほか %d 件" % (len(sites) - MAX_SITES) if len(sites) > MAX_SITES else ""
        out.append("  - `%s` (%d 件): %s%s" % (n, len(sites), ", ".join(sites[:MAX_SITES]), more))
        if len(out) >= MAX_NAMES:
            break
    if out:
        msg = ("書いたコメントが識別子を禁じている。同じ識別子を他の箇所のコードが使っている。同じ失敗がそこにも無いかを見て、"
               "禁止を 1 か所 (知識の持ち主の関数・型・部品) に寄せ、迂回を lint の custom rule で止められないかを決める "
               "(コメントだけの禁止は、次に書く箇所に届かない。別の理由で使っているなら無視してよい):\n" + "\n".join(out))
        print(json.dumps({"hookSpecificOutput": {"hookEventName": "PostToolUse", "additionalContext": msg}}, ensure_ascii=False))


try:
    main()
except Exception:
    pass
