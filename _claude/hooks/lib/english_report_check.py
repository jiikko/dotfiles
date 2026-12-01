"""Stop hook の本体: 最後の応答が英語に崩れていたら止めて、日本語で書き直させる。

なぜ: 報告が英語に崩れ、「日本語にして」と言われることが続いた (直近 30 日の transcript で 13 セッション 30 回。
system prompt の言語の指示と auto memory reports-in-japanese を置いた後も起きた。issue 1122)。指示は書き手が読むかに任されるので、出口で機械が見る。

判定: 本文からコードブロック・インラインコード・引用 (`>` の行)・識別子らしい語 (パス・URL・ファイル名・フラグ・snake_case・camelCase) を除き、
残りの日本語の字 (かな・漢字) を J、ASCII の英字を A とする。次を全部満たすと英語とみなして止める:
J + A が MIN_LETTERS 以上 (「Done.」のような短い応答は見ない)、J / (J + A) が THRESHOLD 未満、
割合が FUNCTION_WORDS_FROM 以上なら英語の機能語 (the・to・and…) が MIN_FUNCTION_WORDS 語以上。
閾値の出典は issue 1122 の「計測」節 (本物の transcript の日本語の報告と、英語に崩れた報告で測った)。
識別子を除くのは、識別子の多い日本語の報告が英語に見えるのを防ぐため (除かないと日本語の報告 8 件が 0.11〜0.30 に落ちた)。
機能語の条件は、英語の用語 (Lint・Tests・success) が並ぶだけの短い日本語の報告を止めないため (字の割合だけでは 0.17〜0.24 になる)。

検出しないもの (承知の上): 日本語と英語が半々に混ざった応答、コードブロックの中だけで英語を書いた応答、
サブエージェントの応答 (SubagentStop には掛けない)、閉じない fence の後ろに書いた英文 (fence の後ろを全部コードとして除く)。
止めてしまうもの (承知の上): `>` を付けずに英語の文を貼った日本語の報告・英語の文を頼まれた応答・日本語の字がほとんど無い応答 (英語の項目だけの表・
日本語の見出し 1 行に英語の一覧や fence に入れないログが続く報告・英語以外の言語の応答・繰り返しの壊れた出力)。1 回だけ止まり、続きは stop_hook_active で通る。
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
FUNCTION_WORDS_FROM = 0.1
# 本物の応答の最長は 24833 字 (2026-12-01)。正規表現が想定の外の入力で長くかかっても 10 秒の上限に届かないよう、先頭だけを見る。
# fence の開きは連なりの最後で切る (`(?!`)`): 切らないと、閉じの無い長い backtick の行で開きの長さを 1 字ずつ試し直し、6 万字で 7.8 秒かかった
MAX_CHARS = 60000

# fence の開き・閉じの行。開きは連なりの最後で切る (`(?!`)`。切らないと長い backtick の行で長さを 1 字ずつ試し直す)
FENCE_MARK = re.compile(r"[ \t]*(`{3,}(?!`)|~{3,}(?!~))")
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
_JA_CHARS = r"\u3041-\u309f\u30a0-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uff66-\uff9f"
JA = re.compile(r"[" + _JA_CHARS + r"]")
LATIN = re.compile(r"[A-Za-z]")
# 直後に日本語の字が続く語 (A案・Iさん) は数えない。空白を挟む形 (A 案) は LABEL_BEFORE_JA で引く
FUNCTION_WORDS = re.compile(
    r"(?<![A-Za-z])(?:the|a|an|to|of|and|or|but|is|are|was|were|be|been|it|its|this|that|these|those|"
    r"in|on|for|with|from|by|as|at|not|no|so|if|then|I|I'm|I've|I'll|we|you|they|have|has|had|will|would|"
    r"can|could|should|there|which|what|when|now|still|also|just|all|only)(?![A-Za-z']|[" + _JA_CHARS + r"])",
    re.I,
)
# 日本語の報告の「A 案」「I の値」「No 3 件」の A・I・No (大文字で書いた記号)。機能語の数から引く。
# 空白を挟む形を全部の機能語で除かない: 「the 新着 tab」のように日本語の語を混ぜた英語の報告の冠詞まで消え、英語を素通しする
LABEL_BEFORE_JA = re.compile(r"(?<![A-Za-z])(?:A|I|No)[ \t]+[" + _JA_CHARS + r"]")


def strip_fences(text):
    """fence (``` / ~~~) の中を除く。閉じは開きと同じ字で、開き以上の長さの連なりだけの行。閉じない fence の後ろは全部除く。

    正規表現 (開き .*? 閉じ) で書かない: 閉じない開きの行が並ぶと、行ごとに入力の終わりまで閉じを探して 2 乗になる (6 万字で 4 秒)。
    """
    out = []
    opened = None
    for line in text.split("\n"):
        m = FENCE_MARK.match(line)
        if opened is None:
            # backtick の fence の info string は backtick を含まない (CommonMark)。含む行は行の頭のインラインコード (```make test```)
            if m and not (m.group(1)[0] == "`" and "`" in line[m.end():]):
                opened = m.group(1)
            else:
                out.append(line)
            continue
        mark = line.strip()
        if m and mark == m.group(1) and mark[0] == opened[0] and len(mark) >= len(opened):
            opened = None
    return "\n".join(out)


def strip_non_prose(text):
    text = strip_fences(text)
    text = INLINE_CODE.sub(" ", text)
    text = QUOTE_LINE.sub(" ", text)
    text = IDENT_TOKEN.sub(" ", text)
    return text


def measure(text):
    """(J, A, 機能語の数) を返す。"""
    prose = strip_non_prose(text[:MAX_CHARS])
    fw = len(FUNCTION_WORDS.findall(prose)) - len(LABEL_BEFORE_JA.findall(prose))
    return len(JA.findall(prose)), len(LATIN.findall(prose)), fw


def judge(text):
    """英語なら日本語の字の割合を、そうでなければ None を返す。"""
    j, a, fw = measure(text)
    if j + a < MIN_LETTERS:
        return None
    ratio = j / (j + a)
    # 機能語の条件は、日本語の字がある程度ある (FUNCTION_WORDS_FROM 以上) ときだけ見る。それより少ない応答は、
    # 機能語の少ない電報調 (「Fixed regex. Added tests. 完了」) でも英語
    if ratio >= FUNCTION_WORDS_FROM and fw < MIN_FUNCTION_WORDS:
        return None
    return ratio if ratio < THRESHOLD else None


def is_english(text):
    return judge(text) is not None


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
    "最後の応答が日本語になっていない (コードと引用を除いた本文の日本語の字の割合が {ratio:.0%})。"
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
    ratio = judge(text)
    if ratio is None:
        return 0
    print(json.dumps({"decision": "block", "reason": REASON.format(ratio=ratio)}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
