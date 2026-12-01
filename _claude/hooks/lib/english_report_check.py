"""Stop hook の本体: 最後の応答が英語に崩れていたら止めて、日本語で書き直させる。

なぜ: 報告が英語に崩れ、「日本語にして」と言われることが続いた (直近 30 日の transcript で 13 セッション 30 回。
system prompt の言語の指示と auto memory reports-in-japanese を置いた後も起きた。issue 1122)。指示は書き手が読むかに任されるので、出口で機械が見る。

判定: 本文からコードブロック・インラインコード・引用 (`>` の行)・識別子らしい語 (パス・URL・ファイル名・フラグ・snake_case・camelCase) を除き、
残りの日本語の字 (かな・漢字) を J、ASCII の英字を A とする。次を全部満たすと英語とみなして止める:
J + A が MIN_LETTERS 以上 (「Done.」のような短い応答は見ない)、J / (J + A) が THRESHOLD 未満、J > 0 なら英語の機能語 (the・to・and…) が MIN_FUNCTION_WORDS 語以上。
閾値の出典は issue 1122 の「計測」節 (本物の transcript の日本語の報告と、英語に崩れた報告で測った)。
識別子を除くのは、識別子の多い日本語の報告が英語に見えるのを防ぐため (除かないと日本語の報告 8 件が 0.11〜0.30 に落ちた)。
機能語の条件は、英語の用語 (Lint・Tests・success) が並ぶだけの短い日本語の報告を止めないため (字の割合だけでは 0.17〜0.24 になる)。

検出しないもの (承知の上): 日本語と英語が半々に混ざった応答、コードブロックの中だけで英語を書いた応答、
サブエージェントの応答 (SubagentStop には掛けない)、閉じない fence の後ろに書いた英文 (fence の後ろを全部コードとして除く)。
止めてしまうもの (承知の上): `>` を付けずに英語の文を貼った日本語の報告・英語の文を頼まれた応答。1 回だけ止まり、続きは stop_hook_active で通る。
ハーネスが合成した応答 (API エラーの定型文) は、stdin の last_assistant_message では見分けられない (その後に Stop が発火するかは未確認)。
止めない: stop_hook_active (block からの続き。続きが英語のままでも止め直さない)、環境変数 CLAUDE_ENGLISH_REPORT_CHECK=off。
🚨 どの失敗も Stop を止めない (exit 0)。本文を取れないときは warn を stderr に出す (Claude Code の hook のログに残る)。
"""
import json
import os
import re
import sys

THRESHOLD = 0.3
MIN_LETTERS = 40
MIN_FUNCTION_WORDS = 3
# 本物の応答の最長は 24833 字 (2026-12-01)。正規表現が想定の外の入力で長くかかっても 10 秒の上限に届かないよう、先頭だけを見る。
# fence の開きは連なりの最後で切る (`(?!`)`): 切らないと、閉じの無い長い backtick の行で開きの長さを 1 字ずつ試し直し、6 万字で 7.8 秒かかった
MAX_CHARS = 60000

FENCE = re.compile(r"^[ \t]*(`{3,}(?!`)|~{3,}(?!~)).*?^[ \t]*\1[`~]*[ \t]*$", re.S | re.M)
UNCLOSED_FENCE = re.compile(r"^[ \t]*(`{3,}(?!`)|~{3,}(?!~)).*\Z", re.S | re.M)
INLINE_CODE = re.compile(r"`[^`\n]*`")
QUOTE_LINE = re.compile(r"^[ \t]*>.*$", re.M)
# 語の始まりは「直前が空白・日本語の字・文頭」。空白だけを切れ目にすると、日本語の字に続けて書いた識別子 (`a.goを直した`) が残る。
# 「直前が ASCII の英数字でない」にしない: 記号の連なり (`====`) のどの位置からでも始まり、長さの 2 乗の時間がかかる (6 万字で 10 秒の上限を超えた)
_NON_WORD = r"[^\s\u3000-\u30ff\u4e00-\u9fff\uff00-\uffef]"
IDENT_TOKEN = re.compile(
    r"(?<!" + _NON_WORD + r")" + _NON_WORD + r"*"
    r"(?:[/_.:=@#\\<>{}$|+][A-Za-z]|[0-9][A-Za-z]|[A-Za-z][0-9]|[a-z][A-Z]|(?<![A-Za-z0-9])-)"
    + _NON_WORD + r"*"
)
JA = re.compile(r"[\u3041-\u309f\u30a0-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uff66-\uff9f]")
LATIN = re.compile(r"[A-Za-z]")
FUNCTION_WORDS = re.compile(
    r"(?<![A-Za-z])(?:the|a|an|to|of|and|or|but|is|are|was|were|be|been|it|its|this|that|these|those|"
    r"in|on|for|with|from|by|as|at|not|no|so|if|then|I|I'm|I've|I'll|we|you|they|have|has|had|will|would|"
    r"can|could|should|there|which|what|when|now|still|also|just|all|only)(?![A-Za-z'\u3040-\u30ff\u4e00-\u9fff])",
    re.I,
)


def strip_non_prose(text):
    text = FENCE.sub(" ", text)
    text = UNCLOSED_FENCE.sub(" ", text)
    text = INLINE_CODE.sub(" ", text)
    text = QUOTE_LINE.sub(" ", text)
    text = IDENT_TOKEN.sub(" ", text)
    return text


def measure(text):
    """(J, A, 機能語の数) を返す。"""
    prose = strip_non_prose(text[:MAX_CHARS])
    return len(JA.findall(prose)), len(LATIN.findall(prose)), len(FUNCTION_WORDS.findall(prose))


def is_english(text):
    j, a, fw = measure(text)
    if j + a < MIN_LETTERS:
        return False
    # 機能語の条件は日本語の字があるときだけ見る。日本語の字が無い応答は、機能語の少ない電報調 (「Fixed regex. Added tests.」) でも英語
    if j > 0 and fw < MIN_FUNCTION_WORDS:
        return False
    return j / (j + a) < THRESHOLD


def last_text_from_transcript(path):
    """transcript の最後の assistant の行の text を返す。その行に text が無ければ "" (このターンには本文が無い)。

    読めない・assistant の行が無いときは None。最後の行がハーネスの合成した応答 (<synthetic>) なら "" (判定しない)。
    最後の行だけを見る: 前の行まで遡ると、thinking だけで終わったターンで前のターンの text を拾う。
    """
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
                if not isinstance(d, dict) or d.get("type") != "assistant":
                    continue
                message = d.get("message")
                if not isinstance(message, dict):
                    continue
                if message.get("model") == "<synthetic>":
                    # 合成の応答 (上限・API エラーの定型文) は書き手の応答ではない。遡ると前のターンの text を拾うので、本文が無いのと同じに扱う
                    last = ""
                    continue
                content = message.get("content")
                if not isinstance(content, list):
                    continue
                last = "\n".join(c.get("text", "") for c in content if isinstance(c, dict) and c.get("type") == "text")
    except OSError:
        return None
    return last


REASON = (
    "最後の応答が英語になっている (コードと引用を除いた本文の日本語の字の割合が {ratio:.0%})。"
    "ユーザーへの報告は日本語で書く。同じ内容を日本語で書き直して、もう\u4e00度報告する。"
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
        # Claude Code 2.1.333 はこの値を最後の assistant の行の text から作り、text が無いと載せない。
        # 載せない古いバージョンでも同じ判断になるよう、transcript の最後の行だけを読む
        tp = data.get("transcript_path")
        text = last_text_from_transcript(tp) if isinstance(tp, str) and tp else None
        if text is None:
            print("english-report-check: 最後の応答の本文を取れなかった (last_assistant_message も、transcript の assistant の行も無い)", file=sys.stderr)
            return 0
    if not is_english(text):
        return 0
    j, a, _ = measure(text)
    print(json.dumps({"decision": "block", "reason": REASON.format(ratio=j / (j + a))}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
