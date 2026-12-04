"""PreToolUse(Bash): ファイルを書き換えるスクリプトの後ろに、その成否を見ずに git commit / push を並べた Bash を deny する。

なぜ: `python3 - "$f" <<'P' … P` の後ろに改行や `;` で `git add; git commit; git push` を並べると、置換の assert で python が止まっても
commit と push が走り、検証もレビューもしていない中身が origin に載る。規範
(_claude/rules/verify-execution-not-just-exit-code.md の「検証の手順は `&&` で繋ぎ、`;` で繋がない」) だけでは長いワンライナーの中で守れない。
Bash ツールに直接打ったコマンドでは `set -e` が効かない (errexit が on のまま後ろが走る) ので、`set -e` は成否を見ている形として通さない。

## 脅威モデル (adversarial-review-own-safeguards.md §8)

守るのは「Claude が **1 本の Bash** の中で、書き換えの命令の後ろに、その失敗で止まらない形で git commit / push を置く」うっかりだけ。
コマンドを単純コマンドとその後ろの区切り (改行 ; & && || |) に分け (引用符・`$( )`・バッククォートの中の区切りは区切りとして見ない。
heredoc の本文とコメントは落とす。`$( )` の中と、二重引用符の中の `$( )` の中の heredoc も落とす)、書き換えの命令 E より後ろで、
E が失敗しても走る位置に git commit / push があれば deny する。
  - 書き換えの命令: python が標準入力 (`-`・heredoc・`<`) か `-c` から読む形 / perl・ruby が `-e`・`-i`・標準入力 / node が `-e`・`--eval`・`-p`・標準入力 /
    `sed -i` (`gsed`・`-i.bak`・`-Ei`・`--in-place`) / `git … apply` / `patch`。前置き (env・sudo・xargs・`find … -exec`・runtimeout・nice・serial-run・time・command) は剥ぐ。
    インタプリタのオプションはスクリプトの名前 (最初のオプションでない引数) より前だけを見る (`python3 gen.py -c x`・`python3 gen.py </dev/null`・
    `perl -Ilib x.pl` は書き換えに数えない。`/dev/stdin` と、`--` の後ろに名前が無い形は標準入力から読む)。case の分岐 (`pat)`) の中のコマンドも見る。
    素の `((` は閉じの `))` が隣り合うときだけ算術式と読み、ほかは入れ子の subshell と読む (bash と同じ)
  - E が失敗しても走る位置: E の後ろが ; 改行 & / E をパイプに通した後ろ (rc は終端のもの) / `E && …` の列が ; 改行 & で終わった後ろ /
    `E || <exit・return でないもの>` の後ろ / `if E; then …; fi` (while・until も) の条件の E で、if の中に exit・return が無いときの fi の後ろ
  - 成否を見ている形として通すもの: `E && … git commit` (同じ && の列の中) / `E || exit …` / `E || return …` / `E || { …; exit …; }` /
    `E && x || exit …` / group の最後の E の後ろの `} || exit …` (リダイレクトが挟まってもよい) / `! E && exit …` /
    `if ! E; then …; exit 1; fi` (if の中のどこかに exit・return がある)

## 検出しない形 (review で見る責務の側。迂回の指摘がここに当たるなら採用せず記録する)
  - 変数・関数・alias・eval・スクリプトの中の commit / push、`bin/land` などの道具が中で打つ push
  - 書き換えと commit / push を別々の Bash 呼び出しに分けた形 (別の呼び出しでは rc を見る機会がある)
  - `tee`・`cp`・`mv`・リダイレクト (`>`) での書き換え、ファイルを引数に取る `python3 x.py` (書き換えの語として広すぎ、普通の作業を止めすぎる)
  - `$( )`・バッククォートの中の書き換え、`( … )` の subshell の中の `exit` (subshell を抜けるだけだが、成否を見ている形として通す)
  - exit が条件付きの形 (`E || { if …; then exit 1; fi; echo; }`・if の then だけで exit して else で commit する形)。if の中の exit は場所を問わず数える
  - if / while の条件の E と同じ if の else・then の中の commit (fi の後ろだけを見る)
  - 閉じていない引用符・`$( )` の後ろ (その中と読む)。語は shlex で分け、分けられなければ空白で分ける
  - 10 秒の上限に当たる大きさの入力 (deny を出さずに終わる)。処理はおおむね区切りの数に比例し、区切り 2 万個で 1 秒かからない。
    閉じていない素の `((` を数千個並べた入力だけは、算術式の閉じを探す走査が `((` ごとに終わりまで走り、数の 2 乗で伸びる (1 万個で数秒)

## 分かっていて受ける偽陽性
  - 読むだけのスクリプト (`python3 -c 'print(…)'`・`perl -ne`) も書き換えの命令に数える。直し方 (`|| exit 1` を付ける・呼び出しを分ける) が安い
  - 書き換えの後ろで、成否を `$?` で自分で見てから commit する形 (`E; rc=$?; [ $rc -eq 0 ] && git commit`)
  - `E && { …; git commit; }` (commit が && の右の group の中)、`case … esac || exit 1`・`if …; fi || exit 1` (case・if の rc で成否を見る形)。
    group・case・if の中は列の外として読む。E の直後に `|| exit 1` を付ければ通る
  - `((sed -i …))` のような算術式の中の命令の名前 (bash では書き換えは起きない)

入力: PreToolUse の hook JSON (stdin)。.tool_input.command を見る。出力: 違反のときだけ permissionDecision=deny の JSON。
"""

import json
import os
import re
import shlex
import sys

# 速い経路: 止める形は必ず git の commit か push と、書き換えの命令の語を含む
FAST_GIT = re.compile(r"\bgit\b")
FAST_COMMIT = re.compile(r"\b(?:commit|push)\b")
FAST_EDIT = re.compile(r"python|perl|ruby|node|sed\b|\bpatch\b|\bapply\b")

HEREDOC = re.compile(r"<<(-?)[ \t]*\\?(['\"]?)([^\s'\";&|<>()]+)\2")
WORD_START = (" ", "\t", "\n", ";", "&", "|", "(")


def split_list(cmd):
    """cmd を単純コマンドの字面とその後ろの区切りの組の列にする ([(text, sep), …]。最後の sep は "")。

    文脈 (一番外 / 二重引用符 / `$( )`) を積んで読み、区切りは一番外のものだけを見る。heredoc の本文とコメントは落とす。
    `( … )` と `{ … }` の括弧は字面に残す (中の区切りは区切りとして見る)。
    """
    out = []
    cur = []
    heredocs = []  # 次の改行の後ろに本文が続く heredoc の (区切り語, タブを剥ぐか, 登録したときの文脈の深さ)
    hmax = [0]  # heredocs の深さの最大 (改行のたびに数え直さない)
    stack = ["top"]  # top / dq (二重引用符) / sub ($( ) <( ) >( ) と、その中の ( ))
    i = 0
    n = len(cmd)

    def emit(sep):
        out.append(("".join(cur), sep))
        cur.clear()

    def skip_heredoc_bodies(pos, depth):
        # pos は改行の直後。深さ depth 以上の文脈で登録した heredoc の本文を順に落とし、本文の後ろの位置を返す
        # (本文は、heredoc を登録した文脈と同じか外側の改行の後ろから始まる。引用符・内側の $( ) の中の改行では始まらない)
        keep = []
        for h in heredocs:
            if h[2] < depth:
                keep.append(h)
                continue
            delim, strip_tabs, _ = h
            while pos < n:
                end = cmd.find("\n", pos)
                line = cmd[pos:] if end < 0 else cmd[pos:end]
                pos = n if end < 0 else end + 1
                if (line.lstrip("\t") if strip_tabs else line) == delim:
                    break
        heredocs[:] = keep
        hmax[0] = max((h[2] for h in keep), default=0)
        return pos

    def at_word_start():
        return not cur or cur[-1][-1:] in WORD_START

    while i < n:
        c = cmd[i]
        ctx = stack[-1]
        if c == "\\" and i + 1 < n:
            cur.append(" " if cmd[i + 1] == "\n" else cmd[i : i + 2])  # バックスラッシュ + 改行は行の続き
            i += 2
            continue
        if c == "\n":
            if ctx == "top":
                emit("\n")
            else:
                cur.append(c)
            i = skip_heredoc_bodies(i + 1, len(stack)) if heredocs and hmax[0] >= len(stack) else i + 1
            continue
        if ctx == "dq":
            if c == '"':
                stack.pop()
            elif cmd.startswith("$(", i) and not cmd.startswith("$((", i):
                stack.append("sub")
                cur.append("$(")
                i += 2
                continue
            cur.append(c)
            i += 1
            continue
        # top か sub
        if c == "#" and at_word_start():
            end = cmd.find("\n", i)
            i = n if end < 0 else end
            continue
        if c == "'":
            ansi = i > 0 and cmd[i - 1] == "$"
            j = i + 1
            while j < n and cmd[j] != "'":
                j += 2 if (ansi and cmd[j] == "\\") else 1
            cur.append(cmd[i : j + 1])
            i = j + 1
            continue
        if c == '"':
            stack.append("dq")
            cur.append(c)
            i += 1
            continue
        if c == "`":
            j = cmd.find("`", i + 1)
            j = n - 1 if j < 0 else j
            cur.append(cmd[i : j + 1])
            i = j + 1
            continue
        if cmd.startswith("$((", i) or (cmd.startswith("((", i) and at_word_start()):  # 算術式 (中の << は heredoc でない)
            depth = 0
            inner_close = -1  # 素の (( の 2 つ目の ( を閉じた位置
            j = i if c == "(" else i + 1
            while j < n:
                if cmd[j] == "(":
                    depth += 1
                elif cmd[j] == ")":
                    depth -= 1
                    if depth == 1 and inner_close < 0:
                        inner_close = j
                    if depth == 0:
                        break
                j += 1
            body = cmd[i : j + 1]
            # 素の (( は、閉じの )) が隣り合うときだけ算術式。`((cd x; f); g)`・`((f) )` は入れ子の subshell (bash 5.3 で実測)
            if c == "$" or inner_close + 1 == j:
                cur.append(body)
                i = j + 1
                continue
        if c in "$<>" and cmd.startswith("(", i + 1):
            stack.append("sub")
            cur.append(cmd[i : i + 2])
            i += 2
            continue
        if cmd.startswith("<<", i) and not cmd.startswith("<<<", i):
            m = HEREDOC.match(cmd, i)
            if m:
                heredocs.append((m.group(3), m.group(1) == "-", len(stack)))
                hmax[0] = max(hmax[0], len(stack))
                cur.append(m.group(0))
                i = m.end()
                continue
        if ctx == "sub":
            if c == "(":
                stack.append("sub")
            elif c == ")":
                stack.pop()
            cur.append(c)
            i += 1
            continue
        # top: 区切り
        if c == ";":
            if cmd.startswith(";;", i) or cmd.startswith(";&", i):  # case の分岐の終わり (;; ;& ;;&)
                emit(";;")
                i += 3 if cmd.startswith(";;&", i) else 2
                continue
            emit(";")
            i += 1
            continue
        if c == "&":
            if cmd.startswith("&&", i):
                emit("&&")
                i += 2
                continue
            if cmd.startswith("&>", i) or (cur and cur[-1][-1:] in (">", "<")):  # リダイレクトの &
                cur.append(c)
                i += 1
                continue
            emit("&")
            i += 1
            continue
        if c == "|":
            if cmd.startswith("||", i):
                emit("||")
                i += 2
                continue
            emit("|")
            i += 2 if cmd.startswith("|&", i) else 1
            continue
        cur.append(c)
        i += 1
    emit("")
    return out


ASSIGN = re.compile(r"[A-Za-z_][A-Za-z0-9_]*=")
COND_WORDS = ("if", "elif", "while", "until")
LEAD_WORDS = ("then", "do", "else", "!", "time", "command", "exec", "nohup")
BLOCK_OPEN = ("if", "while", "until", "for", "select", "case")
BLOCK_CLOSE = ("fi", "done", "esac")
XARGS_VALUE_OPTS = ("-I", "-J", "-L", "-n", "-P", "-R", "-S", "-s", "-E", "-d")


def tokens(text):
    try:
        return shlex.split(text)
    except ValueError:
        return text.split()


def name(w):
    return os.path.basename(w.lstrip("\\"))


def words_of(text, in_case=False):
    """単純コマンドの語 (前置きと括弧を剥いだもの) と、先頭の予約語 (if / then / fi …) の組を返す。

    in_case: case の分岐の頭 (`case … in` か `;;` の直後) の要素か。そのときだけ先頭の `pat)` / `pat )` を剥ぐ。
    """
    pat_ok = in_case
    ws = []
    for t in tokens(text):
        if t in ("(", "{", ")", "}"):
            ws.append(t)
        elif t.startswith("(") and not t.startswith("$("):
            ws.extend(["(", t.lstrip("(")] if t.lstrip("(") else ["("])
        elif t.rstrip(")") in BLOCK_CLOSE:  # `fi)` は fi と閉じ括弧
            ws.extend([t.rstrip(")"), ")"] if t != t.rstrip(")") else [t])
        else:
            ws.append(t)
    kws = []
    while ws:
        w = ws[0]
        if w in ("(", "{", ")", "}"):
            ws.pop(0)
        elif w in COND_WORDS or w in LEAD_WORDS or w in ("for", "select", "case"):
            kws.append(w)
            ws.pop(0)
            if w == "time":
                while ws and ws[0] == "-p":
                    ws.pop(0)
            elif w in ("for", "select"):  # 語の並び (for i in …) はコマンドでない
                ws.clear()
            elif w == "case":  # case <語> in の後ろに分岐 (pat) …) が続く
                del ws[: ws.index("in") + 1 if "in" in ws else len(ws)]
                pat_ok = True
        elif pat_ok and w.endswith(")") and "(" not in w and w not in BLOCK_CLOSE:  # case の分岐の `pat)`
            ws.pop(0)
            pat_ok = False
        elif pat_ok and len(ws) > 1 and ws[1] == ")" and w not in BLOCK_CLOSE:  # case の分岐の `pat )`
            del ws[:2]
            pat_ok = False
        elif ASSIGN.match(w):
            ws.pop(0)
        elif name(w) == "env":
            ws.pop(0)
            while ws and (ws[0].startswith("-") or ASSIGN.match(ws[0])):
                del ws[: 2 if ws[0] in ("-u", "-P", "-C", "-S") else 1]
        elif name(w) == "sudo":
            ws.pop(0)
            while ws and ws[0].startswith("-"):
                del ws[: 2 if ws[0] in ("-u", "-g", "-C") else 1]
        elif name(w) == "xargs":
            ws.pop(0)
            while ws and ws[0].startswith("-"):
                del ws[: 2 if ws[0] in XARGS_VALUE_OPTS else 1]
        elif name(w) == "find":
            ks = [k for k, a in enumerate(ws) if a in ("-exec", "-execdir", "-ok", "-okdir")]
            if not ks:
                break
            bounds = ks + [len(ws)]
            segs = [ws[k + 1 : bounds[x + 1]] for x, k in enumerate(ks)]
            ws[:] = next((sg for sg in segs if is_edit(sg, "")), segs[-1])  # 書き換えの -exec があればそれを見る
        elif name(w) == "runtimeout" and len(ws) > 1:
            del ws[:2]
        elif name(w) == "nice":
            ws.pop(0)
            while ws and (ws[0].startswith("-") or ws[0].isdigit()):
                ws.pop(0)
        elif name(w) == "serial-run":
            ws.pop(0)
            while ws and ws[0].startswith("-"):
                del ws[: 2 if ws[0] == "-l" else 1]
        else:
            break
    while ws and ws[-1] in (")", "}"):
        ws.pop()
    return ws, kws


def leading_opts(args, value_opts=()):
    """スクリプトの名前 (最初のオプションでない引数) より前のオプションと、その位置で止まった理由 ("-" / "script" / "")。"""
    opts = []
    k = 0
    while k < len(args):
        a = args[k]
        if a in ("-", "/dev/stdin", "/dev/fd/0"):
            return opts, "-"
        if a == "--":  # -- の後ろの (リダイレクトでない) 最初の語がスクリプトの名前。無ければ標準入力から読む
            rest = [x for x in args[k + 1 :] if not x.startswith(("<", ">")) and not re.match(r"\d+[<>]", x)]
            if not rest:
                return opts, ""
            return opts, "-" if rest[0] in ("-", "/dev/stdin", "/dev/fd/0") else "script"
        if a.startswith(("<", ">")) or re.match(r"\d+[<>]", a):
            break
        if not a.startswith("-"):
            return opts, "script"
        opts.append(a)
        k += 2 if a in value_opts else 1
    return opts, ""


def reads_stdin(args, text):
    return "<" in args or "<<" in text or re.search(r"(^|\s)<\s*[^<(]", text) is not None


def interp_reads_code(args, text, code_flag, value_opts=()):
    """インタプリタがファイルでなく、コードの引数・標準入力からスクリプトを読むか。"""
    opts, stop = leading_opts(args, value_opts)
    if any(code_flag(o) for o in opts) or stop == "-":
        return True
    return stop != "script" and reads_stdin(args, text)


def git_sub(ws):
    """git の副コマンド (オプションとその値を飛ばした最初の語)。git でなければ None。"""
    if not ws or name(ws[0]) != "git":
        return None
    k = 1
    while k < len(ws) and ws[k].startswith("-"):
        k += 2 if ws[k] in ("-C", "-c", "--git-dir", "--work-tree", "--namespace") else 1
    return ws[k] if k < len(ws) else None


def is_edit(ws, text):
    if not ws:
        return False
    w0 = name(ws[0])
    args = ws[1:]
    if re.fullmatch(r"python[0-9.]*", w0):
        if any(o.startswith("-m") for o in leading_opts(args, ("-W", "-X"))[0]):  # python3 -m pytest などは書き換えに数えない
            return False
        return interp_reads_code(args, text, lambda o: o[1:2] != "-" and o.endswith("c"), ("-W", "-X"))
    if w0 in ("perl", "ruby"):
        # -I / -M / -m / -x は値を語の中に持つ (perl -Ilib の i を -i と読まない)
        return interp_reads_code(args, text, lambda o: o[1:2] not in "-IMmxC" and any(f in o[1:] for f in "eiE"))
    if w0 == "node":
        return interp_reads_code(args, text, lambda o: o in ("-e", "--eval", "-p", "--print"))
    if re.fullmatch(r"g?sed", w0):
        return any(re.match(r"-[A-Za-z]*i", a) or a.startswith("--in-place") for a in args)
    if w0 == "patch":
        return True
    return git_sub(ws) == "apply"


def is_commit(ws):
    return git_sub(ws) in ("commit", "push")


def is_exit(ws):
    return bool(ws) and ws[0] in ("exit", "return")


REDIRECT = re.compile(r"\d*(?:>>?|<|>&|<&|&>>?)(.*)")


def closers_only(text):
    """`}` / `)` と、その後ろのリダイレクトだけの要素か (group の閉じ)。"""
    ws = text.split()
    if not ws or ws[0] not in ("}", ")"):
        return False
    k = 1
    while k < len(ws):
        if ws[k] in ("}", ")"):
            k += 1
            continue
        m = REDIRECT.fullmatch(ws[k])
        if not m:
            return False
        k += 1 if m.group(1) else 2
    return True


def blocks(parsed):
    """if / while / until ごとに、条件の位置の要素 → (開いた要素, 閉じた要素 (fi / done。無ければ None)) を返す。"""
    cond_of = {}
    stack = []  # [開いた要素, 条件の中か]
    for k, (ws, kws) in enumerate(parsed):
        for kw in kws:
            if kw in BLOCK_OPEN:
                stack.append([k, kw in ("if", "while", "until"), None])
            elif kw in ("then", "do") and stack:
                stack[-1][1] = False
            elif kw == "elif" and stack:
                stack[-1][1] = True
        if stack and stack[-1][1]:
            cond_of[k] = stack[-1]
        if ws and ws[0] in BLOCK_CLOSE and stack:
            stack.pop()[2] = k
    return {k: (b[0], b[2]) for k, b in cond_of.items()}


def find_violation(cmd):
    elems = split_list(cmd)
    parsed = []
    prev = -1  # 直前の空でない要素か `;;` で終わる要素。`;;` の後の改行・コメントは空の要素になり、分岐の頭との間に挟まる
    for k, (t, _) in enumerate(elems):
        in_case = prev >= 0 and (elems[prev][1] == ";;" or "case" in parsed[prev][1])
        parsed.append(words_of(t, in_case))
        if t.strip() or elems[k][1] == ";;":
            prev = k
    n = len(elems)
    # 区切りの数に比例する前計算: 位置 k 以降の最初の commit / push、k から続く && と | の列の終わり、| の列の終わり
    next_commit = [None] * (n + 1)
    chain_end = list(range(n))
    pipe_end = list(range(n))
    for k in range(n - 1, -1, -1):
        next_commit[k] = k if is_commit(parsed[k][0]) else next_commit[k + 1]
        if k + 1 < n and elems[k][1] in ("&&", "|"):
            chain_end[k] = chain_end[k + 1]
        if k + 1 < n and elems[k][1] == "|":
            pipe_end[k] = pipe_end[k + 1]
    conds = blocks(parsed)
    exits_before = [0] * (n + 1)  # 位置 k より前の exit / return の数
    next_exit = [n] * (n + 1)
    next_close = [n] * (n + 1)  # 位置 k 以降で最初に } で終わる要素
    for k in range(n):
        exits_before[k + 1] = exits_before[k] + is_exit(parsed[k][0])
    for k in range(n - 1, -1, -1):
        next_exit[k] = k if is_exit(parsed[k][0]) else next_exit[k + 1]
        next_close[k] = k if elems[k][0].rstrip().endswith("}") else next_close[k + 1]

    def exit_guarded(k):
        """elems[k] から始まる `|| ` の右側が、exit / return で抜ける形か (`exit …` か `{ …; exit …; }`)。"""
        if k >= n:
            return False
        if not elems[k][0].strip().startswith("{"):
            return is_exit(parsed[k][0])
        return next_exit[k] <= next_close[k] and next_exit[k] < n

    def unguarded_from(idx):
        """elems[idx] の書き換えが失敗しても走る最初の位置。失敗で止まる (成否を見ている) なら None。"""
        if idx in conds:
            start, end = conds[idx]
            if end is None or exits_before[end + 1] > exits_before[start]:
                return None
            return end + 1
        j = idx
        while elems[j][1] in (";", "\n", ";;") and j + 1 < n and closers_only(elems[j + 1][0]):  # group の最後の E: group の後ろの区切りで決まる
            j += 1
        sep = elems[j][1]
        if "!" in parsed[idx][1] and sep != "|":  # ! E: E の失敗で && の右が走り、|| の右は走らない
            if sep == "&&":
                return None if exit_guarded(j + 1) else j + 1
            if sep == "||":  # || の右 (group ならその閉じまで) の後ろから
                return next_close[j + 1] + 1 if j + 1 < n and elems[j + 1][0].strip().startswith("{") else j + 2
            return j + 1
        if sep == "|":  # パイプの rc は終端のもの: パイプの後ろは成否に関係なく走る
            return pipe_end[j] + 1
        if sep == "&&":  # 同じ && の列の中は守られる。列が ; 改行 & で終わった後ろは守られない
            j = chain_end[j]
            if elems[j][1] == "||":
                return None if exit_guarded(j + 1) else j + 1
            return j + 1
        if sep == "||":
            return None if exit_guarded(j + 1) else j + 1
        return j + 1

    for idx in range(n):
        if not is_edit(parsed[idx][0], elems[idx][0]):
            continue
        start = unguarded_from(idx)
        if start is not None and start < n and next_commit[start] is not None:
            return elems[idx][0].strip(), elems[next_commit[start]][0].strip()
    return None


def main():
    try:
        data = json.load(sys.stdin)
    except (ValueError, RecursionError):
        return 0
    tool_input = data.get("tool_input") if isinstance(data, dict) else None
    cmd = tool_input.get("command") if isinstance(tool_input, dict) else None
    if not isinstance(cmd, str):
        return 0
    if not (FAST_GIT.search(cmd) and FAST_COMMIT.search(cmd) and FAST_EDIT.search(cmd)):
        return 0
    hit = find_violation(cmd)
    if hit is None:
        return 0
    edit, commit = (" ".join(s.split())[:120] for s in hit)
    reason = (
        f"ファイルを書き換える命令 ({edit}) の後ろに、その成否を見ずに {commit} を並べています。書き換えが途中で止まっても commit / push が走り、"
        "検証していない中身が載ります (Bash ツールでは set -e が効かない)。書き換えの直後に `|| exit 1` を付けるか、"
        "書き換えと commit / push を別の Bash 呼び出しに分けてください (`&&` で同じ列に繋いでもよい)。"
        "規範: _claude/rules/verify-execution-not-just-exit-code.md。判定と検出しない形は _claude/hooks/lib/deny_edit_script_then_commit.py の冒頭"
    )
    json.dump(
        {"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": reason}},
        sys.stdout,
        ensure_ascii=False,
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
