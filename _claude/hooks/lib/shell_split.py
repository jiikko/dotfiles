"""Bash の hook がコマンド文字列をコマンドごとに分ける。PreToolUse(Bash) の hook の python から import する。

使う側は `sys.path.insert(0, <この dir>)` してから `from shell_split import split_shell` する (hook は `python3 -I` で起こすので、
スクリプトの dir も cwd も import の検索に入らない)。
"""
import re


def split_shell(cmd):
    """`||` `&&` `;` 改行 `|` で、引用符とバックスラッシュの外にあるものだけで分ける (引用符の中の `|` で割らない)。区切りも要素として残す"""
    parts, buf, quote, i = [], [], None, 0
    while i < len(cmd):
        c = cmd[i]
        if quote:
            buf.append(c)
            if c == '\\' and quote == '"' and i + 1 < len(cmd):
                buf.append(cmd[i + 1])
                i += 1
            elif c == quote:
                quote = None
        elif c == '\\' and i + 1 < len(cmd):
            buf.append(c)
            buf.append(cmd[i + 1])
            i += 1
        elif c in '\'"':
            quote = c
            buf.append(c)
        else:
            op = next((o for o in ('||', '&&', ';', '\n', '|') if cmd.startswith(o, i)), None)
            if op:
                parts.append(''.join(buf))
                parts.append(op)
                buf = []
                i += len(op)
                continue
            buf.append(c)
        i += 1
    if quote:
        # 引用が閉じない: `# it's` のコメントや `$'it\'s'` を引用と取り違えている。後ろのコマンドを落とさないよう単純な分割に倒す
        return re.split(r'(\|\||&&|;|\n|\|)', cmd)
    parts.append(''.join(buf))
    return parts


SEPARATORS = ('||', '&&', ';', '\n', '|')
