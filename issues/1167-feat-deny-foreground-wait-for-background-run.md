# 1167 (feat): 背景で起こした run の成果物を、前景の Bash のループで待つ形を PreToolUse(Bash) の hook で止める

起票日: 2026-12-05

## 概要

背景で起こした run (run_in_background の Bash・detach した検証) の終わりを、**前景の** Bash で `until [ -f <成果物> ]; do sleep 10; done` のように待つ形が繰り返し起きている。
前景で待つ間、手は他の作業に使えず、背景の run の完了の知らせも前景の Bash が返るまで届かない。2026-12-03 のユーザー決定 (`issues/done/1136-research-rules-repeatedly-broken-to-mechanize.md`:
道具の入力の字句で決まるものは文より先に機械化する) に従い、hook で止める。

規範の今の書き方は、待つ形を前景と背景で分けていない。`~/.claude/rules/verify-execution-not-just-exit-code.md` は「待つ対象は成果物にし (`until [ -f <outdir>/runs.tsv ]`)、
待機ループには上限を置く」と勧め、別の行で「張った待ちの完了通知が来るまで手動ポーリングを重ねない」と書く。上限つきの `until` を前景で打つと、前者を守ったまま後者を破る。
hook と同じ変更で、規範に「成果物を `until` で待つのは背景 (run_in_background) の中だけ。前景では待たず、完了の知らせを待つ」を足す。

## 事実 (issue 1166 の session-timeline で測った値)

- obaket の session d46fadd1 (2026-12-04 09:11 〜 12-05 23:08 JST、37h56m) で、前景で背景の結果を待つ Bash が 2h21m (範囲の 6.2%)。前景で長かった呼び出しの上位 10 本のうち 7 本がこの形で、
  どれも 9 分〜9 分 47 秒 (前景の Bash の上限 10 分の手前で待ちを切る形)
- この時間が全部縮むとは限らない。待っている間に並べてできる作業が無ければ、知らせを待つ時間に置き換わるだけ (未測定)。縮むのは、待ちの間に別の作業 (レビューを読む・別の issue を進める) ができた分

## 作るもの

- `_claude/hooks/` に PreToolUse(Bash) の hook を 1 本足し、`_claude/settings.json` に登録する
- 止める形 (全部を満たすもの):
  - `tool_input.run_in_background` が真でない (前景)
  - `until` / `while` のループの中に `sleep` があり、1 回の sleep が 5 秒以上 (数で書いたもの。変数は判定しない)
  - ループの条件がファイル・中身の有無 (`-f` / `-s` / `-e` / `grep -q`) を見る
- 止めない形 (command に現れるもの): `run_in_background` の Bash の中の待ち、`serial-run` の列の待ち (前景で並ぶのが設計)、`bin/ci-log -w` (CI を待つ正規の道具)、
  1 回の sleep が 5 秒未満の刻み、`sleep` の無いループ
- 止め方は deny にする。知らせだけの形 (additionalContext) は、規範の文が既にあって守られなかった形と同じで、効果が見込めない。
  急ぐ理由がある場合の逃げ道として、command の中の印のコメント (`# fg-wait-ok: <理由>`) を 1 つ用意する
- 検出しない形 (変数で組んだループ・関数に包んだ待ち・`sleep` の長さを変数で渡すもの) を hook の冒頭に書く

## 受け入れ条件

- [ ] 止める形・止めない形の各行をテストで固定する (`tests/claude/test_*.sh` の既存の形に合わせる)
- [ ] 検出の条件をわざと外して、テストが落ちることを確かめる
- [ ] `_claude/rules/verify-execution-not-just-exit-code.md` の待ち方の項に、前景と背景の区別と hook の名前を足す
- [ ] 入れた後の作業で、session-timeline の「Bash: 背景の結果を前景で待つ」が減ったかを測って本文に書く

## 関連

- issue 1166 (session-timeline。効果を測る道具)
- `issues/done/1136-research-rules-repeatedly-broken-to-mechanize.md` (機械化を先にするユーザー決定)
