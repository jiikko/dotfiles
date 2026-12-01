"""Stop hook の本体: 最後の応答が英語に崩れていたら止めて、日本語で書き直させる。

なぜ: 報告が英語に崩れ、「日本語にして」と言われることが続いた (直近 30 日の transcript で 13 セッション 30 回。
system prompt の言語の指示と auto memory reports-in-japanese を置いた後も起きた。issue 1122)。指示は書き手が読むかに任されるので、出口で機械が見る。

判定: 本文からコードブロック・インラインコード・引用 (`>` の行)・URL・パスを除き、残りの日本語の字 (かな・漢字) を J、ASCII の英字を A として、
J + A が MIN_LETTERS 未満なら判定しない (「Done.」のような短い応答)。J / (J + A) が THRESHOLD 未満なら英語とみなして止める。
閾値の出典は issue 1122 の「計測」節 (本物の transcript の日本語の報告と、英語に崩れた報告で測った)。
コードとパス・識別子らしい語 (IDENT_TOKEN) を除くのは、識別子の多い日本語の報告が英語に見えるのを防ぐため (除かないと日本語の報告 8 件が 0.11〜0.30 に落ちた)。

検出しないもの (承知の上): 日本語と英語が半々に混ざった応答、コードブロックの中だけで英語を書いた応答、
サブエージェントの応答 (SubagentStop には掛けない)。
止めない: stop_hook_active (block からの続き。続きが英語のままでも止め直さない)、環境変数 CLAUDE_ENGLISH_REPORT_CHECK=off。
🚨 どの失敗も Stop を止めない (exit 0)。本文を取れないときは warn を stderr に出す (Claude Code の hook のログに残る)。
"""
import json
import os
import re
import sys

THRESHOLD = 0.3
MIN_LETTERS = 40

FENCE = re.compile(r"^[ \t]*(`{3,}|~{3,}).*?^[ \t]*\1[ \t]*$", re.S | re.M)
UNCLOSED_FENCE = re.compile(r"^[ \t]*(`{3,}|~{3,}).*\Z", re.S | re.M)
INLINE_CODE = re.compile(r"`[^`\n]*`")
QUOTE_LINE = re.compile(r"^[ \t]*>.*$", re.M)
URL = re.compile(r"[a-zA-Z][a-zA-Z0-9+.-]*://\S+")
PATH = re.compile(r"(?<![\w])(?:~|\.{1,2})?(?:/[\w.@%+-]+){2,}/?")
MD_LINK_TARGET = re.compile(r"\]\([^)\s]*\)")
# 識別子らしい語 (パス・ファイル名・フラグ・コマンドの引数・camelCase・数字の混ざった語)。日本語の報告に多く、英語の本文の判定には要らない
IDENT_TOKEN = re.compile(
    r"(?<!\S)[^\s\u3000-\u30ff\u4e00-\u9fff\uff00-\uffef]*"
    r"(?:[/_.:=@#\\<>{}$|+][A-Za-z]|[0-9][A-Za-z]|[A-Za-z][0-9]|[a-z][A-Z]|^-|(?<=\s)-)"
    r"[^\s\u3000-\u30ff\u4e00-\u9fff\uff00-\uffef]*"
)
JA = re.compile(r"[ぁ-ゟ゠-ヿ㐀-䶿一-鿿ｦ-ﾟ]")
LATIN = re.compile(r"[A-Za-z]")


def strip_non_prose(text):
    text = FENCE.sub(" ", text)
    text = UNCLOSED_FENCE.sub(" ", text)
    text = INLINE_CODE.sub(" ", text)
    text = QUOTE_LINE.sub(" ", text)
    text = URL.sub(" ", text)
    text = PATH.sub(" ", text)
    text = MD_LINK_TARGET.sub("] ", text)
    text = IDENT_TOKEN.sub(" ", text)
    return text


def measure(text):
    """(J, A) を返す。"""
    prose = strip_non_prose(text)
    return len(JA.findall(prose)), len(LATIN.findall(prose))


def is_english(text):
    j, a = measure(text)
    if j + a < MIN_LETTERS:
        return False
    return j / (j + a) < THRESHOLD


def last_text_from_transcript(path):
    """transcript の最後の assistant の行の text を返す。取れなければ None。"""
    last = None
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for line in f:
                if '"assistant"' not in line:
                    continue
                try:
                    d = json.loads(line)
                except ValueError:
                    continue
                if d.get("type") != "assistant":
                    continue
                message = d.get("message") or {}
                # ハーネスが合成した応答 (上限・API エラーの定型文) は書き手の応答ではない
                if message.get("model") == "<synthetic>":
                    continue
                content = message.get("content")
                if not isinstance(content, list):
                    continue
                texts = [c.get("text", "") for c in content if isinstance(c, dict) and c.get("type") == "text"]
                if texts:
                    last = "\n".join(texts)
    except OSError:
        return None
    return last


REASON = (
    "最後の応答が英語になっている (コードと引用を除いた本文の日本語の字の割合が {ratio:.0%})。"
    "ユーザーへの報告は日本語で書く。同じ内容を日本語で書き直して、もう一度報告する。"
    "英語で書くよう頼まれていたなら、その旨を日本語で 1 行添えて英語の文はそのまま残してよい。"
)


def main():
    if os.environ.get("CLAUDE_ENGLISH_REPORT_CHECK") == "off":
        return 0
    try:
        data = json.loads(sys.stdin.read() or "{}")
    except ValueError:
        return 0
    if not isinstance(data, dict) or data.get("stop_hook_active") is True:
        return 0
    text = data.get("last_assistant_message")
    if not isinstance(text, str):
        tp = data.get("transcript_path")
        text = last_text_from_transcript(tp) if isinstance(tp, str) and tp else None
        if text is None:
            print("english-report-check: 最後の応答の本文を取れなかった (last_assistant_message も transcript も無い)", file=sys.stderr)
            return 0
    if not is_english(text):
        return 0
    j, a = measure(text)
    print(json.dumps({"decision": "block", "reason": REASON.format(ratio=j / (j + a))}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
