"""Stop hook の本体: 自分の次の行動を言い切って終わろうとしたターンを 1 度だけ差し戻し、その 1 手目を今やらせる。

なぜ: 頼まれた作業を残したまま「次は〜に入ります」と書いてターンが終わると、利用者が気づくまで何時間も止まる。
規範 (~/.claude/CLAUDE.md の「「次はこれをやります」でターンを終えない」) を置いた後も起きたので、出口で機械が見る。

判定 (announced_step): 最後の段落が、条件なしに自分の次の行動を言い切って終わる。式は本物のターンの終わり 7,615 回に当てて絞った
(背景の仕事が動いていない終わりに限ると当たりは 14 回で、うち本物が 12 回。issue 1233 の「検査の条件の候補」節と issue 1234)。
語を足す・外すなら、変える前と後の式を ~/.claude/projects/*/*.jsonl のターンの終わり (stop_reason が end_turn の応答) に当てて、当たりと外れを比べる。
テストの文は、式の語の一部しか通らない。CLI の会話の記録は 30 日で消えるので、上の 7,615 回はもう揃わない。

差し戻さない:
- 背景の仕事が動いているか、予約 (cron) がある: ターンが終わっても、その完了か時刻でまた動く
- 同じ利用者の文の下で、もう差し戻した: 差し戻しの続き (stop_hook_active) も見るので、数えないと終われなくなる。
  ほかの Stop hook と同じ終わりを差し戻した回だけは数えない (それでも 2 度まで): どのみちターンは続いていて、Claude が
  ほかの hook の求めだけを済ませ、同じ予告でもう一度終わることがある
- 無人の `claude -p` (対話の会話を続けたものを含む): 差し戻すと、呼び出し元が読む最後の応答が差し替わる
- plan mode: 計画を書いて終わるのが正しい
- 環境変数 CLAUDE_NEXT_STEP_CHECK=off

検出しないもの (承知の上): 英語の予告・「確認します。」だけの文 (足すと外れが本物より多く増える)・残りの作業の一覧や空の応答で終わった停止・
終わらない背景の仕事 (開発サーバなど) が動いている間の予告・条件や待ちの語を別の意味で使った予告
(「次は、起動したときに落ちる不具合を直します。」「許可の一覧を直しました。次は B に着手します。」)。
差し戻してしまうもの (承知の上): 仕組みや手順の説明が「〜を行います」で終わる応答・質問の後に選択肢を並べた応答・「〜てから」で書いた条件。
1 ターン余計にかかる。

記録: 差し戻すと ${XDG_CACHE_HOME:-~/.cache}/claude-next-step-check.log へ JSON を 1 行足し (blocked)、その続きが終わると、続きで使った
道具の回数・途中で利用者が別の文を打ったか・また予告で終わったかを足す (continued)。CLI の会話の記録は 30 日で消えるので、これが無いと、この hook を残すかを後から数えられない。
判定に使う値が無くて差し戻さなかったときも、ここに残す (warn)。例外は session_marks の claude-hook-marks.log に残す。
🚨 どの失敗も Stop を止めない (exit 0)。記録を読めない・書けないときは差し戻さない (差し戻したことが残らず、何度も差し戻す)。
"""
import datetime
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import session_marks  # noqa: E402
from transcript_bash import result_text, rows, stop_blockers  # noqa: E402

NAME = "next-step-check.sh"
LOG_FILE = "claude-next-step-check.log"
MAX_SENTENCE = 200
FINISHED = ("completed", "failed", "killed")

_NEXT = r"(?:次は|次に、|続けて|続いて|これから|今から|いまから|では|このまま|引き続き|並行して|残りを?)"
_DO = (
    r"(?:入ります|着手します|取りかかります|とりかかります|取り掛かります|始めます|進めます|進みます|片付けます|調べます|直します|確かめます|確認します|回します|入れます|"
    r"済ませます|読みます|書きます|書き足します|作ります|実装します|対応します|判断します|行います|やります|見ます|出します|消します|送ります|潰します|起こします|足します|当てます|流します|測ります|"
    r"(?<!お任せ)(?<!お待ち)(?<!お渡し)(?<!残)します)"
)
# 予告の語で始まり、動作の言い切りで終わる節。最後の文でなくてもよい (後ろに補足の文が続くことがある)
STEP_CLAUSE = re.compile(r"(?:^|、|（|: ?|ので|ため)\s*" + _NEXT + r".{0,140}?" + _DO + r"(?:。|（|$)")
STEP_WORD = re.compile(r"次は|続けて|これから|残りは")
# 予告の語が無くても、最後の文がこの形なら予告と読む
LAST_ACT = re.compile(
    r"(?:[にへ]入ります|[にへ]進みます|に着手します|に取りかかります|に取り掛かります|[にへ]移ります|から始めます|を始めます|を進めます|進めておきます|を片付けます|を調べます|を直します|を確かめます|を確認します|"
    r"を回します|体に出します|に入れます|を起こします|を読みます|を書きます|を作ります|を実装します|を実行します|をやります|を行います|を当てます|を済ませます)。?$"
)
# 条件・待ち・先の時期を表す語を含む文は、言い切りに数えない。「〜てから」は足さない (本物の予告を落とす)
CONDITION = re.compile(
    r"たら|だら|なら(?!な)|れば|ければ|場合|とき|時に|[うくすつぬむるぐぶだ]と、|たびに|次第|しだい|後[、でにか]|あと[、で]|もらって|もらえ|いただ|指示|返事|承認|予定|思います|ください|ほしい|"
    r"待ち中|待って|することに(?:なり|し)|必要があり|できます|なります|このままに|このまま使|ままに|今後|以後|以降|これからは|次回|次から|次のセッション|明日|来週|再開時"
)
# 相手を待っていると書いた段落は、待ちと予告が別の文でも、言い切りに数えない
WAITING = re.compile(r"待ち(?:です|。|）|$)|お願いします|たら、|決めて(?:もら|くだ|いただ)|選んで|返事|回答|許可|承認", re.M)
QUESTION = re.compile(r"[?？]\s*$|ですか。?$|ますか|でしょうか|ください|判断をお願い|お知らせ|教えて", re.M)
WAKES_BY_ITSELF = re.compile(r"自動で|予約|\d{1,2}:\d{2} に")
# 自分の言葉ではない所: コードブロック・引用・文を丸ごと入れたコード
QUOTED = re.compile(r"^```.*?^```[^\n]*$|^[^\S\n]*>[^\n]*$|`[^`\n]*。`", re.M | re.S)


def announced_step(text):
    """最後の段落で、条件なしに言い切った自分の次の行動の文。無ければ None"""
    paragraphs = [p for p in re.split(r"\n\s*\n", QUOTED.sub("", text).strip()) if p.strip()]
    if not paragraphs:
        return None
    last = re.sub(r"[*`]", "", paragraphs[-1])
    if QUESTION.search(last) or WAITING.search(last):
        return None
    sentences = [re.sub(r"[*`🚨✅-]", "", s).strip() for s in re.findall(r"[^。\n]+(?:。|$|\n)", paragraphs[-1])]
    sentences = [s for s in sentences if s]
    if not sentences or WAKES_BY_ITSELF.search(sentences[-1]):
        return None
    if LAST_ACT.search(sentences[-1]) and not CONDITION.search(sentences[-1]):
        return sentences[-1]
    return next((s for s in sentences if STEP_CLAUSE.search(s) and STEP_WORD.search(s) and not CONDITION.search(s)), None)


def wakes_later(data):
    """ターンが終わっても、入力なしにまた動くか。背景の仕事の欄が無くて分からなければ None"""
    if data.get("session_crons"):
        return True
    tasks = data.get("background_tasks")
    if not isinstance(tasks, list):
        return None
    return any(isinstance(t, dict) and t.get("status") not in FINISHED for t in tasks)


def is_human(d):
    """利用者の文か。作業の途中で打った文は、attachment の行になる"""
    if d.get("type") == "attachment":
        d = d.get("attachment")
        if not isinstance(d, dict) or d.get("type") != "queued_command":
            return False
    elif d.get("type") != "user":
        return False
    origin = d.get("origin")
    return isinstance(origin, dict) and origin.get("kind") == "human"


def is_unattended(d):
    """無人の `claude -p` の文か。環境変数では、デスクトップアプリの環境を引き継いだ `claude -p` を見分けられない。promptSource の sdk は、
    デスクトップアプリで利用者が打った文にも付く。turnOrigin の sdk も、デスクトップアプリが足す知らせ (<system-reminder> の文) と、
    その知らせで始まったターンの中で作られた会話の要約の行には付く"""
    if d.get("type") != "user" or d.get("turnOrigin") != "sdk" or d.get("isCompactSummary"):
        return False
    message = d.get("message")
    return not result_text(message.get("content") if isinstance(message, dict) else None).lstrip().startswith("<system-reminder>")


def last_request(path):
    """最後の利用者の文の ID。その後に無人の `claude -p` が続けていれば ""、どちらの文も無ければ None"""
    found = None
    for d in rows(path, b'"human"', b'"sdk"'):
        if is_human(d):
            found = d.get("uuid")
        elif is_unattended(d):
            found = ""
    return found


def continuation(path, start):
    """start バイト目から次の利用者の文までに使った道具の回数 (tools) と、その文があったか (interrupted)。
    記録が start より短くなっていて数えられなければ、tools は None"""
    if os.path.getsize(path) < start:
        return {"tools": None, "interrupted": False}
    count = 0
    for d in rows(path, b'"human"', b'"tool_use"', start=start):
        if is_human(d):
            return {"tools": count, "interrupted": True}
        message = d.get("message")
        content = message.get("content") if isinstance(message, dict) else None
        if d.get("type") == "assistant" and isinstance(content, list):
            count += sum(1 for c in content if isinstance(c, dict) and c.get("type") == "tool_use")
    return {"tools": count, "interrupted": False}


class Log:
    """1 つの session から見た記録。読めない・書けないことは例外で伝える (呼び出し元が差し戻すのをやめる)"""

    def __init__(self, session):
        self.path = session_marks.path_of(LOG_FILE)
        self.session = session
        self.records = []
        try:
            with open(self.path, encoding="utf-8", errors="replace") as f:
                for line in f:
                    try:
                        d = json.loads(line)
                    except ValueError:
                        continue
                    if isinstance(d, dict) and d.get("session") == session:
                        self.records.append(d)
        except FileNotFoundError:
            os.makedirs(session_marks.cache_dir(), exist_ok=True)

    def _of(self, event):
        return [r for r in self.records if r.get("event") == event]

    def add(self, event, **fields):
        now = datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")
        record = {"at": now, "session": self.session, "event": event, **fields}
        # 応答の文が入るので、会話の記録と同じ 0600 で作る。行の頭の改行は、途中で切れた行に続けて書いても読めるようにするため
        with open(self.path, "a", encoding="utf-8", opener=lambda p, flags: os.open(p, flags, 0o600)) as f:
            f.write("\n" + json.dumps(record) + "\n")
        self.records.append(record)

    def warn(self, reason):
        """同じ理由は session ごとに 1 行"""
        if all(r.get("reason") != reason for r in self._of("warn")):
            self.add("warn", reason=reason)

    def blocks(self, human):
        return [r for r in self._of("blocked") if r.get("human") == human]

    def open_block(self):
        """続きの結果をまだ書いていない差し戻し"""
        done = {r.get("blocked_at") for r in self._of("continued")}
        waiting = [r for r in self._of("blocked") if r.get("at") not in done and isinstance(r.get("size"), int)]
        return waiting[-1] if waiting else None

    def shared(self, block):
        """ほかの Stop hook も同じ終わりを差し戻していたか"""
        return any(r.get("blocked_at") == block.get("at") and r.get("others") for r in self._of("continued"))


REASON = (
    "最後の段落が次の行動の予告で終わっている (「{step}」。Stop hook next-step-check)。背景の仕事も予約も無いので、このまま終えると、"
    "利用者が次に入力するまで何も動かない。頼まれた作業の残りで、返事なしに進められるなら、今その 1 手目を実行する "
    "(ほかの Stop hook の求めも届いていれば、それを済ませた後に、同じターンで)。"
    "返事・許可・時刻を待っているなら、何を待っているかを 1 行で書いて終える。作業の予告ではなかったなら、そう 1 行で書いて終える。"
)


def check(data):
    """差し戻す文。差し戻さないなら None"""
    path, text = data.get("transcript_path"), data.get("last_assistant_message")
    step = announced_step(text) if isinstance(text, str) else None
    log = Log(data.get("session_id"))
    block = log.open_block()
    if block:
        others = [h for h in stop_blockers(path, block["size"]) if h != NAME]
        log.add("continued", blocked_at=block["at"], again=step is not None, others=others, **continuation(path, block["size"]))
    if step is None or data.get("permission_mode") == "plan":
        return None
    wakes = wakes_later(data)
    if wakes is None:
        log.warn("Stop の入力に background_tasks が無いので差し戻さなかった")
    if wakes is not False:
        return None
    human = last_request(path)
    if human is None:
        log.warn("利用者の文が会話の記録に見つからないので差し戻さなかった")
    if not human:
        return None
    blocks = log.blocks(human)
    if len(blocks) > 1 or (blocks and not log.shared(blocks[0])):
        return None
    step = step[:MAX_SENTENCE].encode("utf-8", "replace").decode()  # 絵文字の片割れが残ると、記録を数える jq がその行を読めない
    log.add("blocked", human=human, step=step, size=os.path.getsize(path))
    if len(Log(log.session).blocks(human)) == len(blocks):
        raise OSError("差し戻したことが記録に残らない: " + log.path)
    return REASON.format(step=step)


def main():
    if os.environ.get("CLAUDE_NEXT_STEP_CHECK") == "off":
        return 0
    try:
        data = json.loads(sys.stdin.buffer.read())
    except ValueError:
        return 0
    if not isinstance(data, dict):
        return 0
    try:
        reason = check(data)
    except Exception as e:  # 想定外の失敗も Stop を止めない
        session_marks.warn("next-step-check: 差し戻すかを決められなかった: %r" % (e,))
        return 0
    if reason:
        print(json.dumps({"decision": "block", "reason": reason}))
    return 0


if __name__ == "__main__":
    sys.exit(main())
