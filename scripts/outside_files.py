#!/usr/bin/env python3
"""outside_files.py — 検査が git の外に残した・書き換えたファイルを、前後の一覧の差で名指しする。

いつ使うか: 検査 (テスト・構文の確認・lint・計測) が、本人のキャッシュ・記録・設定の置き場へ書いていないかを見たいとき。
CI は、テスト・Go の検査・lint・計測の前後で毎回打つ (.github/actions/outside-files)。作業ツリーの中の変化は scripts/tree_fingerprint.sh が見る。

使い方:
  scripts/outside_files.py before <一覧のファイル>                      検査の前に打つ。置き場の中を数えて、一覧をファイルに書く
  scripts/outside_files.py after [--allow <ファイル>] <一覧のファイル>  検査の後に打つ。同じ置き場を数え直して、増えた・変わった・消えたものを出す

見る置き場: ~/.cache・~/.config・~/.local の中の全部 / ~/Library の Caches・Application Support・Preferences・LaunchAgents・Logs の中の全部 /
  ホームの直下 / 一時領域 ($TMPDIR と、macOS の mktemp が使う所) の直下 / /private/tmp の 2 段目まで (tmux の socket は tmux-<uid>/ の中に残る)
比べるもの: 種類・大きさ・更新時刻・ctime。ctime も見るのは、中身を戻して更新時刻まで揃えた書き換えを拾うため。dir は在るかどうかだけを比べる

書いてよいもの: scripts/outside_files_allow.txt の `<パス> # <理由>` の行。形の違う行は誤りとして止める。
  パスは出力に出る書き方 (~ と $TMPDIR) で書く。* と ? は / をまたがない。dir を書けば、その中も含む。
  ! で始めた行のパスは、ほかの行が許していても出す

検出しない形: 書いてよいものの行に当たる名前への書き込み (Caches・Application Support・Preferences の com.apple. で始まる名前は、
  macOS の常駐が書き続けるので、! の行に挙げたものしか出ない) /
  どの検査が書いたか (検査は並べて走るので、path しか出せない) / 前からある dir の、見ない深さへの書き込み (~/.npm の中など) /
  ~/Library のほかの dir への書き込み (macOS の常駐が書き続けるので、検査が書いたものと見分けられない) /
  打った人と持ち主の違うもの (root の常駐が /private/tmp に作る dir など。検査が sudo で書いても出ない) /
  後の一覧を取った後に書かれたもの / 書いた後で消したもの。
  検査と関係の無いプロセスが同じ間に書いたものも出る

終了コード: 0 = 書いてよいもののほかに変化が無い / 1 = ある / 3 = あるが、macOS の常駐も書く置き場 (一時領域と、~/Library の LaunchAgents のほか) の中だけ /
  2 = 比べられない (在る置き場を読めない・ホームの直下が空・前の一覧か、書いてよいものの行の誤り・途中で落ちた) / 64 = 使い方の誤り
  CI は 1 を赤にし、3 はログに出すだけにする
環境変数 (テスト用): OUTSIDE_FILES_USER_TMP・OUTSIDE_FILES_PRIVATE_TMP = macOS の mktemp が使う所・/private/tmp の代わりに見る dir
"""
import json
import os
import re
import stat
import subprocess
import sys
import time
import traceback

ALLOW_FILE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "outside_files_allow.txt")
FORMAT = 1
LIBRARY = ("Caches", "Application Support", "Preferences", "LaunchAgents", "Logs")
MAX_LINES = 200  # 名指しする行の上限。置き場と変わり方 (増えた・変わった・消えた) の組ごと。通しの上限にすると、多い置き場が使い切って、後の置き場が出ない
# 検査が走っていなければ、CI の runner では何も書かれない置き場。ほかの置き場は、macOS の常駐も書く
QUIET = ("~", "~/.cache", "~/.config", "~/.local", "~/Library/LaunchAgents", "/private/tmp")
KINDS = {stat.S_IFREG: "file", stat.S_IFLNK: "link", stat.S_IFSOCK: "socket", stat.S_IFIFO: "fifo"}
DIR = ["dir"]
ME = os.getuid()


class Fail(Exception):
    pass


def places(env):
    """見る置き場の (名前, 実際の path, 何段目まで見るか。None は全部)。名前は、出力と、書いてよいものの行で使う。"""
    home = env.get("HOME") or ""
    if not os.path.isabs(home):
        raise Fail("HOME が絶対パスでない: %r" % home)
    mktemp_dir = os.path.realpath(env.get("OUTSIDE_FILES_USER_TMP") or darwin_user_tmp())
    tmpdir = os.path.realpath(env.get("TMPDIR") or mktemp_dir)
    found = [("~/" + d, os.path.join(home, d), None) for d in (".cache", ".config", ".local", *("Library/" + d for d in LIBRARY))]
    found += [("~", home, 1), ("$TMPDIR", tmpdir, 1)]
    if tmpdir != mktemp_dir:
        found.append((mktemp_dir, mktemp_dir, 1))
    found.append(("/private/tmp", env.get("OUTSIDE_FILES_PRIVATE_TMP") or "/private/tmp", 2))
    return [(name, os.path.realpath(path), depth) for name, path, depth in found]


def darwin_user_tmp():
    """TMPDIR の環境変数を見ない mktemp が使う dir。"""
    r = subprocess.run(["getconf", "DARWIN_USER_TEMP_DIR"], capture_output=True, text=True)
    if r.returncode != 0 or not r.stdout.strip():
        raise Fail("getconf DARWIN_USER_TEMP_DIR が値を返さない (rc=%d)" % r.returncode)
    return r.stdout.strip()


def scan(root, depth, skip):
    """root の中の {相対 path: 値} と、読めなかった dir の相対 path (root 自身は空文字列)。skip の path は数えない。"""
    entries, unreadable = {}, []
    stack = [("", 1)]
    while stack:
        rel, level = stack.pop()
        try:
            with os.scandir(os.path.join(root, rel)) as it:
                for e in it:
                    if e.path in skip:
                        continue
                    child = rel + "/" + e.name if rel else e.name
                    try:
                        st = e.stat(follow_symlinks=False)
                    except FileNotFoundError:
                        continue  # 数えている間に消えた
                    if st.st_uid != ME:
                        continue
                    if stat.S_ISDIR(st.st_mode):
                        entries[child] = DIR
                        if depth is None or level < depth:
                            stack.append((child, level + 1))
                    else:
                        kind = KINDS.get(stat.S_IFMT(st.st_mode), "other")
                        entries[child] = [kind, st.st_size, st.st_mtime_ns, st.st_ctime_ns]
        except FileNotFoundError:
            continue
        except OSError:
            unreadable.append(rel)
    return entries, unreadable


def take(defs, listing):
    """置き場ごとの一覧と、比べられない理由。"""
    # 置き場が同じ名前のファイルや symlink に替わったら、数えないで済ませず、上の置き場の中身として出す
    skip = {path for _, path, _ in defs if os.path.isdir(path) and not os.path.islink(path)} | {os.path.realpath(listing)}
    snap, broken = [], []
    for name, path, depth in defs:
        entries, unreadable = scan(path, depth, skip) if os.path.isdir(path) else (None, [])
        if "" in unreadable:
            broken.append("%s を読めない" % name)
        elif name == "~" and not entries:
            broken.append("ホームの直下が空か、無い (HOME が違う所を指している: %s)" % path)
        snap.append({"name": name, "path": path, "depth": depth, "entries": entries, "unreadable": unreadable})
    return snap, broken


def matcher(patterns):
    """パスが patterns のどれかか、その中かを返す関数。"""
    rule = re.compile("(?:%s)(?:/.*)?" % "|".join(patterns), re.S) if patterns else None
    return lambda p: bool(rule and rule.fullmatch(p))


def load_allow(path):
    """書いてよいもののパスに当たるかを返す関数。"""
    allow, refuse = [], []
    try:
        with open(path, encoding="utf-8") as f:
            lines = f.read().split("\n")
    except OSError as e:
        raise Fail("書いてよいものの一覧を読めない: %s" % e)
    for n, line in enumerate(lines, 1):
        if not line.strip() or line.startswith("#"):
            continue
        pattern, _, reason = line.partition(" # ")
        pattern = pattern.strip().rstrip("/")
        into = refuse if pattern.startswith("!") else allow
        pattern = pattern.removeprefix("!")
        if not pattern.startswith(("~/", "$TMPDIR/", "/")) or not reason.strip():
            raise Fail("%s:%d: `<パス> # <理由>` の形でない (パスは ~/・$TMPDIR/・/ のどれかで始める): %s" % (path, n, line))
        into.append("".join({"*": "[^/]*", "?": "[^/]"}.get(c, re.escape(c)) for c in pattern))
    allowed, refused = matcher(allow), matcher(refuse)
    return lambda p: allowed(p) and not refused(p)


def contents(place):
    """置き場の中の {相対 path: 値}。空の置き場ができた・無くなったのも変化として出すため、置き場そのものを空文字列で足す。"""
    return {} if place["entries"] is None else {"": DIR, **place["entries"]}


def changes(old, new, unreadable):
    """置き場 1 つの (増えた, 変わった, 消えた) 相対 path。どちらかで読めなかった dir (unreadable) の中は比べない。"""
    if "" in unreadable:
        return [], [], []
    blind = tuple(u + "/" for u in unreadable)
    added = [r for r in new if r not in old and not r.startswith(blind)]
    removed = [r for r in old if r not in new and not r.startswith(blind)]
    return added, [r for r in new if r in old and old[r] != new[r]], removed


def leaves(rels, entries):
    """rels から、中身も rels にある dir を除く (中身の方で名指しする)。"""
    parents = {r.rpartition("/")[0] for r in rels if r}
    return [r for r in rels if not (entries[r] == DIR and r in parents)]


def at(name, rel):
    """置き場の名前から始まる path。"""
    return name + "/" + rel if rel else name


def grouped(rels, whole, entries, name, path):
    """名指しする行。丸ごと増えた (消えた) dir の中のものは、一番上の dir 1 行にまとめる。path は置き場の実際の path。"""
    groups = {}
    for r in sorted(rels):
        parts = r.split("/")
        tops = ("/".join(parts[:i]) for i in range(1, len(parts)))
        groups.setdefault(next((t for t in tops if t in whole), r), []).append(r)
    for top, members in groups.items():
        sizes = sum(entries[r][1] for r in members if entries[r] != DIR)
        if len(members) == 1:
            r = members[0]
            yield show(at(name, r)) + ("/" + peek(os.path.join(path, r)) if entries[r] == DIR else " (%s)" % size(sizes))
        else:
            yield "%s/ (中に %d 個・%s)" % (show(at(name, top)), len(members), size(sizes))


def peek(path):
    """中のものを名指ししていない dir の、中の名前を少しだけ。mktemp が付けた名前だけでは、どの検査が残したかが分からない。"""
    try:
        names = sorted(os.listdir(path))
    except OSError:
        return ""
    return " (中: %s%s)" % ("・".join(show(n) for n in names[:5]), " ほか %d 個" % (len(names) - 5) if len(names) > 5 else "") if names else ""


def show(path):
    """表示用の path。改行や端末の制御文字を、1 行で読める形にする。"""
    return "".join(c if c.isprintable() else c.encode("unicode_escape", "surrogatepass").decode() for c in path)


def size(n):
    for unit in ("B", "KB", "MB"):
        if n < 1024:
            return "%d %s" % (n, unit)
        n //= 1024
    return "%d GB" % n


def count(p):
    return "無い" if p["entries"] is None else "%d 個" % len(p["entries"])


def before(listing):
    start = time.monotonic()
    snap, broken = take(places(os.environ), listing)
    with open(listing, "w", encoding="utf-8") as f:
        json.dump({"format": FORMAT, "places": snap, "broken": broken}, f)
    print("検査の前に数えた (%.1f 秒):" % (time.monotonic() - start))
    for p in snap:
        print("  %s: %s%s" % (p["name"], count(p), blind_note(p)))
    return report_broken(broken)


def blind_note(p):
    return "・読めない dir %d 個" % len(p["unreadable"]) if p["unreadable"] else ""


def report_broken(broken):
    for b in broken:
        print("✗ 比べられない: %s" % b, file=sys.stderr)
    return 2 if broken else 0


def after(listing, allow_file):
    allowed = load_allow(allow_file)
    try:
        with open(listing, encoding="utf-8") as f:
            old = json.load(f)
        if old["format"] != FORMAT:
            raise ValueError("書式が %r" % old["format"])
    except (OSError, ValueError, KeyError, TypeError) as e:
        raise Fail("検査の前の一覧を読めない: %s" % e)
    start = time.monotonic()
    snap, broken = take([(p["name"], p["path"], p["depth"]) for p in old["places"]], listing)
    found = {"増えた": [], "変わった": [], "消えた": []}
    lines, total, quiet, skipped = [], 0, 0, 0
    for p, q in zip(old["places"], snap):
        name, was, now = p["name"], contents(p), contents(q)
        added, changed, removed = changes(was, now, p["unreadable"] + q["unreadable"])
        counts = tuple(len([r for r in rels if r]) for rels in (added, changed, removed))  # 置き場そのものは、数に入れない
        lines.append("  %s: %s → %s (増えた %d・変わった %d・消えた %d)%s" % (name, count(p), count(q), *counts, blind_note(q)))
        for label, rels, entries in (("増えた", added, now), ("変わった", changed, now), ("消えた", removed, was)):
            ends = leaves(rels, entries)
            named = [r for r in ends if not allowed(at(name, r))]
            skipped += len(ends) - len(named)
            total += len(named)
            quiet += len(named) if name in QUIET else 0
            if label == "変わった":
                rows = ["%s (%s)" % (show(at(name, r)), how(was[r], now[r])) for r in sorted(named)]
            else:
                rows = list(grouped(named, set(rels), entries, name, p["path"]))
            found[label] += rows[:MAX_LINES]
            if len(rows) > MAX_LINES:
                found[label].append("%s のほか %d 行は出していない" % (name, len(rows) - MAX_LINES))
    print("検査の前と後の数 (数え直しに %.1f 秒):" % (time.monotonic() - start))
    print("\n".join(lines))
    rc = report_broken(old["broken"] + broken)
    if not total:
        print("✓ 検査の間に、git の外で変わったものは無い (書いてよいもの %d 個を除く)" % skipped)
        return rc
    print("🚨 検査の間に、git の外で変わったものが %d 個ある (書いてよいもの %d 個を除く):" % (total, skipped))
    for label, named in found.items():
        for line in named:
            print("  %s: %s" % (label, line))
    print("検査が書いたものなら、書かないように直す。書いてよいものなら、理由を添えて %s に足す" % os.path.basename(allow_file))
    print("このうち、検査しか書かない置き場 (%s) の中は %d 個" % ("・".join(QUIET), quiet))
    return rc or (1 if quiet else 3)


def how(old, new):
    """変わり方。"""
    if DIR in (old, new) or old[0] != new[0]:
        return "%s → %s" % (old[0], new[0])
    if old[1] != new[1]:
        return "%s → %s" % (size(old[1]), size(new[1]))
    return "大きさは同じ %s" % size(new[1]) if old[2] != new[2] else "ctime だけ"


def main(args):
    sys.stdout.reconfigure(encoding="utf-8", errors="backslashreplace")
    sys.stderr.reconfigure(encoding="utf-8", errors="backslashreplace")
    if args and args[0] in ("-h", "--help"):
        print(__doc__.strip())
        return 0
    allow_file = ALLOW_FILE
    if args[:1] == ["after"] and args[1:2] == ["--allow"] and len(args) == 4:
        allow_file, args = args[2], ["after", args[3]]
    try:
        if len(args) == 2 and args[0] == "before":
            return before(args[1])
        if len(args) == 2 and args[0] == "after":
            return after(args[1], allow_file)
    except Fail as e:
        print("outside_files: %s" % e, file=sys.stderr)
        return 2
    except Exception:  # 捕まえないと Python が 1 を返し、変わったものがあるときと見分けられない
        traceback.print_exc()
        return 2
    print("outside_files: 引数の誤り (--help で使い方)", file=sys.stderr)
    return 64


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
