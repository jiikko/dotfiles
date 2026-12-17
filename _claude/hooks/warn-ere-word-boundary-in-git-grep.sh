#!/usr/bin/env bash

# PreToolUse(Bash): `git grep -E` の pattern に `\b` `\B` `\<` `\>` `\w` `\W` `\s` `\S` `\d` `\D` を書いたら知らせる (止めない)。
#
# なぜ: macOS の `git grep -E` では、これらが語の境界・文字の種類として効かず、エラーも出さずに文字そのものとして当たる
# (`foo\b` は foobar に、`foo\s` は foos に当たり、そういう行が無ければ 0 件)。読み手は結果を正しいと受け取る。
# `-G` (BRE) は全部を解し、`-P` は `\<` `\>` 以外を解する
#
# 判定:
#   - heredoc の本文を落とし、引用符の外の `;` `&&` `||` `|` 改行でコマンドに分け (lib/shell_split.py)、shlex で語に分ける
#   - 先頭の `if` `!` `{` `(` などの語・`VAR=x` の代入を外す。`$(…)`・バッククォート・`<(…)` の中身も同じように読む (二重引用符の中も読む。
#     単一引用符の中・`\$(`・コメントは bash が置換しないので読まない。入れ子は 2 段まで)。その後が `git` で、git のオプション (`-C <dir>`・`-c <k=v>` など) の後が `grep` のもの
#   - pattern の種類は、grep のオプション `-E` / `--extended-regexp`・`-G` / `--basic-regexp`・`-P` / `--perl-regexp`・`-F` / `--fixed-strings`
#     (曖昧でない省略形も。`--no-` を付けたものは指定を外し、grep.patternType を見ずに grep.extendedRegexp だけで決める) のうち最後に書いたもの (束ねた `-nE` も読む)。どれも無ければ `-c grep.patternType=<値>`、
#     それも無ければ `-c grep.extendedRegexp=<真>` で ERE。git もこの順で決める。値を取るオプション (`-A`・`--max-count` とその省略形) の値は pattern と読まない
#   - ERE のときだけ、`-e` の値を全部と、`-e` も `-f` も無ければ最初のオプションでない語 (`--` の直後を含む) を pattern として見る
#   - pattern の中で、エスケープされていないバックスラッシュの後に上の文字が続き、`[...]` の外にあれば知らせる。
#     `\\b` (バックスラッシュそのものを探す) と `[\s]` (括弧の中ではバックスラッシュも文字) は知らせない
#
# 検出しない形 (知らせが出ないだけで、今と同じく誤る。今より悪くはならない):
#   - pattern を変数に入れた形・引用符の外に書いた形 (シェルが `\` を落とすので、git には `\b` が届かない)・`$'…'` の引用・`-f <file>` の pattern
#   - `sh -c "git grep …"`・`xargs git grep`・`time git grep` のように git の前に別のコマンドがあるもの・エイリアス
#   - `git log -G` / `--pickaxe-regex`・設定ファイル (`.git/config`・`~/.gitconfig`)・環境変数 (`GIT_CONFIG_COUNT` と `GIT_CONFIG_KEY_<n>`)・
#     `git --config-env` で `grep.patternType` / `grep.extendedRegexp` を設定した形
#   - `\` で終わる行末のコメント (`cd . # dir \`) の次の行のコマンド (コメントの `\` は行継続にならない)
#   - `&` `|&` で区切った後ろのコマンド・`case … in x) git grep …` の枝・`$((git grep …))` (算術式と読む)・引用しない heredoc の本文の中の置換
#   - git grep 以外の `grep -E` (BSD grep の `-E` は `\b` を効かせる)
#   - python3 / jq が無い環境 (fail-open)。lib/shell_split.py が無いときは stderr に warn を出して何も知らせない
#
# 知らせが余分に出る形: コメントの中に `;` `&&` などがある行 (`echo x # y; git grep -E 'a\b'`) は、区切りの後ろも 1 つのコマンドとして読む
#   引用符の中の `\\` + 改行の後に b などが続く pattern (`'x\\` 改行 `b'`・`"x\\` 改行 `b"`) は、行継続を外した読み方で `\b` と読む。
#   行継続の次の行を字下げせずにモードのオプションで始めた形 (`git grep -E 'x\b' . \` 改行 `-G`) は、外さない読み方でそのオプションを読み落とす

set -uo pipefail
unset CDPATH

# shellcheck source=_claude/hooks/lib/hook_io.sh
. "$(dirname "$0")/lib/hook_io.sh" 2>/dev/null || exit 0
hook_read_bash_command || exit 0
command -v python3 >/dev/null 2>&1 || exit 0
cmd=$HOOK_CMD
# 毎回の Bash の待ちを増やさない: git grep とバックスラッシュの両方が無ければ python を起こさない
[[ "$cmd" == *grep* && "$cmd" == *git* && "$cmd" == *\\* ]] || exit 0
cmd=$(hook_strip_heredocs "$cmd")
hook_lib="$(cd "$(dirname "$(readlink -f "$0")")" && pwd -P)/lib"
[ -r "$hook_lib/shell_split.py" ] || { printf '⚠ %s: %s が無いので git grep の pattern を読めない\n' "$(basename "$0")" "$hook_lib/shell_split.py" >&2; exit 0; }

found=$(HOOK_LIB="$hook_lib" HOOK_CMD="$cmd" python3 -I - <<'PY' 2>/dev/null
import os, re, shlex, sys

sys.dont_write_bytecode = True  # hooks/lib に __pycache__ を作らない (python3 -I は PYTHONDONTWRITEBYTECODE を読まない)
sys.path.insert(0, os.environ['HOOK_LIB'])
from shell_split import SEPARATORS, split_shell

CLASS_ESCAPES = set('bB<>wWsSdD')
# git grep の値を取る長いオプション (次の語を pattern と読まない)。短いもの (-A -B -C -m) と -e -f は git_grep が読む
VALUE_LONG = ('--max-count', '--max-depth', '--threads', '--context', '--after-context', '--before-context')
MODE_LONG = {'--extended-regexp': 'E', '--basic-regexp': 'G', '--perl-regexp': 'P', '--fixed-strings': 'F'}
# コマンドの前に置かれても、後ろのコマンドをそのまま走らせる語
LEADING_WORDS = {'if', 'then', 'elif', 'else', 'while', 'until', 'do', '!', '{', 'command', 'exec'}
ASSIGNMENT = re.compile(r'[A-Za-z_][A-Za-z0-9_]*=.*', re.S)


def long_match(word, names):
    # git は曖昧でない省略形 (`--basic`・`--max-c`) も受け付けるので、names の 1 つだけに前方一致する語もそれと読む
    name = word.split('=', 1)[0]
    hits = [k for k in names if k == name] or [k for k in names if len(name) > 2 and k.startswith(name)]
    return hits[0] if len(hits) == 1 else None


def long_mode(word, mode):
    # 長いオプションからモードを決める
    negated = word.startswith('--no-')
    hit = long_match('--' + word[len('--no-'):] if negated else word, MODE_LONG)
    if hit is None:
        return mode
    # `--no-` は R (指定を外す)。git はこのとき grep.patternType を見ず、grep.extendedRegexp だけで決める (git_grep の末尾)
    return 'R' if negated else MODE_LONG[hit]


def git_true(value):
    # git の真偽値。`-c key` (= が無い) は真で、`-c key=` (空) は偽。整数は 16 進・符号・k m g の単位も読み、0 でなければ真
    if value is None:
        return True
    v = value.lstrip().lower()
    if v in ('true', 'yes', 'on'):
        return True
    m = re.fullmatch(r'[+-]?(0x[0-9a-f]+|[0-9]+)[kmg]?', v)
    return m is not None and re.search(r'[1-9a-f]', m.group(1)[2:] if m.group(1).startswith('0x') else m.group(1)) is not None


def command_words(words):
    # 先頭の `if` `!` などの語・`VAR=x` の代入・サブシェルの `(` を外した語の列
    head = list(words)
    while head:
        w = head[0]
        if w in LEADING_WORDS or ASSIGNMENT.fullmatch(w):
            head = head[1:]
        elif w.startswith('('):
            head = ([w[1:]] if w[1:] else []) + head[1:]
        else:
            break
    return head


def matching_close(text, i, close):
    # text[i] から読み、引用符・エスケープ・入れ子の `(` を飛ばして close の位置を返す。閉じていなければ len(text)
    depth, quote = 0, None
    while i < len(text):
        c = text[i]
        if quote == "'":
            if c == "'":
                quote = None
        elif c == '\\':
            i += 1
        elif quote == '"':
            if c == '"':
                quote = None
        elif c in '\'"':
            quote = c
        elif close == ')' and c == '(':
            depth += 1
        elif c == close:
            if depth == 0:
                return i
            depth -= 1
        i += 1
    return len(text)


def substitutions(text):
    # bash が置換として走らせる `$(…)`・バッククォート・`<(…)` `>(…)` の中身。単一引用符の中・エスケープした `\$(` は文字なので読まない。
    # 二重引用符の中の `$(…)` とバッククォートは bash も置換するので読む (`<(` は二重引用符の中では文字)
    found, i, quote = [], 0, None
    while i < len(text):
        c = text[i]
        if quote == "'":
            if c == "'":
                quote = None
        elif c == '\\':
            i += 2
            continue
        elif c == '"':
            quote = None if quote == '"' else '"'
        elif quote is None and text.startswith("$'", i):
            # $'…' の中では \' が単一引用符を閉じない
            end = i + 2
            while end < len(text) and text[end] != "'":
                end += 2 if text[end] == '\\' else 1
            i = end + 1
            continue
        elif quote is None and c == "'":
            quote = "'"
        elif quote is None and c == '#' and (i == 0 or text[i - 1] in ' \t\n'):
            break  # コメント
        elif c == '`':
            end = matching_close(text, i + 1, '`')
            found.append(text[i + 1:end])
            i = end + 1
            continue
        elif text.startswith('$((', i):
            i += 3  # 算術式
            continue
        elif text.startswith('$(', i) or (quote is None and text[i:i + 2] in ('<(', '>(')):
            end = matching_close(text, i + 2, ')')
            found.append(text[i + 2:end])
            i = end + 1
            continue
        i += 1
    return found


def commands(text, depth=0):
    # text の中で走るコマンドの語の列。置換の中も 2 段まで読む
    for seg in split_shell(text):
        if seg in SEPARATORS:
            continue
        try:
            yield command_words(shlex.split(seg, comments=True))
        except ValueError:
            pass  # `$(` の中の `|` で割れた片側など。置換の中身は下で読む
        if depth < 2:
            for inner in substitutions(seg):
                yield from commands(inner, depth + 1)


def ere_escapes(pattern):
    # 括弧の外で、エスケープされていないバックスラッシュの後に来た CLASS_ESCAPES の文字を返す
    hits, i, n = [], 0, len(pattern)
    while i < n:
        c = pattern[i]
        if c == '\\' and i + 1 < n:
            if pattern[i + 1] in CLASS_ESCAPES:
                hits.append('\\' + pattern[i + 1])
            i += 2
            continue
        if c == '[':
            # 括弧の式: 先頭の `^` と `]` は文字。`[:alpha:]` などの中の `]` で閉じない
            j = i + 1
            if j < n and pattern[j] == '^':
                j += 1
            if j < n and pattern[j] == ']':
                j += 1
            while j < n and pattern[j] != ']':
                if pattern[j] == '[' and j + 1 < n and pattern[j + 1] in ':.=':
                    close = pattern.find(pattern[j + 1] + ']', j + 2)
                    j = close + 2 if close != -1 else n
                    continue
                j += 1
            i = j + 1
            continue
        i += 1
    return hits


# dupscan の hook (suggest-dupscan-for-symbol-grep.sh の from_segment) も git grep の起動を別に読むが、1 つの関数に寄せない
# (ユーザー決定 2026-12-17)。どちらかの判定を直すときに、もう片方にも同じ穴が無いかを見る。3 つ目の hook が同じ判定を要るなら再評価する
def git_grep(words):
    # git grep の (pattern の種類, pattern の一覧)。git grep でなければ None
    if not words or os.path.basename(words[0]) != 'git':
        return None
    i = 1
    pattern_type, extended = None, False
    while i < len(words) and words[i].startswith('-'):
        w = words[i]
        if w == '-c' and i + 1 < len(words):
            key, eq, value = words[i + 1].partition('=')
            if key.lower() == 'grep.patterntype':
                pattern_type = {'extended': 'E', 'basic': 'G', 'perl': 'P', 'fixed': 'F'}.get(value.lower())
            elif key.lower() == 'grep.extendedregexp':
                extended = git_true(value if eq else None)
            i += 2
            continue
        i += 2 if w in ('-C', '--git-dir', '--work-tree', '--namespace', '--config-env', '--attr-source', '--super-prefix') else 1
    if i >= len(words) or words[i] != 'grep':
        return None
    mode = None
    patterns, positional = [], []
    pattern_file = False
    rest = words[i + 1:]
    k = 0
    while k < len(rest):
        w = rest[k]
        if w == '--':
            # pattern がまだ無ければ、git は `--` の直後の語を pattern として読む
            if not patterns and not positional and not pattern_file and k + 1 < len(rest):
                positional.append(rest[k + 1])
            break
        if w == '-e':
            if k + 1 < len(rest):
                patterns.append(rest[k + 1])
            k += 2
            continue
        if w == '-f':
            pattern_file = True
            k += 2
            continue
        if w.startswith('--') and '=' not in w and long_match(w, VALUE_LONG):
            k += 2
            continue
        if w.startswith('--'):
            mode = long_mode(w, mode)
        elif w.startswith('-') and len(w) > 1:
            # 束ねた短いオプション (`-nE`)。値を取る文字 (e A B C m f) の後ろは値なので読まない
            for ch in w[1:]:
                if ch in 'EGPF':
                    mode = ch
                elif ch == 'O':
                    break  # -O<pager> の後ろはページャの名前 (値は付けたときだけ取る)
                elif ch in 'eABCmf':
                    if ch == 'e':
                        value = w[w.index('e') + 1:]
                        if value:
                            patterns.append(value)
                        elif k + 1 < len(rest):
                            patterns.append(rest[k + 1])
                            k += 1
                    else:
                        pattern_file = pattern_file or ch == 'f'
                        if w.endswith(ch):
                            k += 1
                    break
        else:
            positional.append(w)
        k += 1
    # -f で pattern を渡したら、位置引数は pathspec になる
    if not patterns and positional and not pattern_file:
        patterns = [positional[0]]
    if mode == 'R':
        return ('E' if extended else 'G'), patterns
    return (mode or pattern_type or ('E' if extended else 'G')), patterns


hits = []
# 行継続 (`\` + 改行) は、外さずに読んだものと、全体から外して読んだものの両方を見る。引用符・コメント・`\\` を見分けて外す走査は、
# 引用の入れ子・`$'…'`・コメントの始まりで bash と食い違い、片方だけでは取りこぼす (どちらの読み方も、もう片方が取りこぼす形を拾う)
cmd = os.environ['HOOK_CMD']
for text in (cmd, cmd.replace('\\\n', '')):
    for words in commands(text):
        got = git_grep(words)
        if not got or got[0] != 'E':
            continue
        for p in got[1]:
            for h in ere_escapes(p):
                if h not in hits:
                    hits.append(h)
print(' '.join(hits))
PY
) || exit 0
[ -n "$found" ] || exit 0

msg="\`git grep -E\` の pattern に ${found} がある。macOS の git grep の ERE では語の境界・文字の種類として効かず、エラーも出さずに文字そのものとして当たる (\`foo\\b\` は foobar に、\`foo\\s\` は foos に当たり、そういう行が無ければ 0 件になる)。\
\`-w\` (語で一致)・\`-G\` (全部を解する)・\`-P\` (\`\\<\` \`\\>\` 以外を解する)・\`[[:alnum:]_]\` / \`[[:space:]]\` / \`[[:digit:]]\` に書き換える。この結果を不在や一致の根拠にしない (issue 1174)"
jq -n --arg c "$msg" '{hookSpecificOutput: {hookEventName: "PreToolUse", additionalContext: $c}}'
