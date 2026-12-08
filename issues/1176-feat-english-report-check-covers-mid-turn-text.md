# 1176 (feat): 英語の報告の検査を、最後の応答だけでなくターンの途中の文にも掛ける

起票日: 2026-12-08

- 由来: obaket retro 1797 の項目 2

## 概要

Stop hook `_claude/hooks/english-report-check.sh` ([1122](done/1122-feat-stop-hook-detect-english-report.md)) は、stdin の `last_assistant_message` (最後の応答) だけを見る。
ツールを呼ぶ前に書く 1 行の経過報告もユーザーの画面に出るが、検査されない。

2026-12-08 の obaket のセッションで、ターンの途中の文が 4 回英語になり、どれも止まらなかった:
- 「Run the tests in the background.」
- 「Probably expects a repo-root-relative path; rerun from the repo root.」
- 「The rebase brought in only changes to Core tests, which don't touch the IA adapter, the IA tests, or the translations. Push.」
- 「Another session pushed at the same moment. I'll rebase again, check what the new commit touches, and push.」

同じセッションの前半 (obaket retro 1792 の項目 6) では、最後の応答の英語を hook が止めていた。そのため retro 1792 は「hook が既に止める」として却下した。

## 対応方針

- Stop の stdin の `transcript_path` から、最後のユーザーの発言より後の assistant の text block を全部取り、1 本ずつ同じ判定に掛ける。
  英語の block があれば、その block の冒頭を理由に添えて block する
- 途中の文は 1 文と短いことが多い。今の閾値 (`lib/english_report_check.py`) が短い文で誤検出・見逃しをしないかを、本物の transcript の短い経過報告 (日本語と英語の両方) で測ってから決める
- 途中の文は書き直せない (既に画面に出ている)。block の理由は「途中の文が英語だった。以後の報告を日本語で書く」にして、最後の応答を書き直させない形にするかを決める
- `stop_hook_active` の続きでは何もしない (1122 と同じ)

## 受け入れ条件

- [ ] 上の 4 文が入った transcript の fixture で block し、日本語の短い経過報告 (「テストの結果を待っています。」など) では block しない
- [ ] 最後の応答だけが英語の既存の fixture の結果が変わらない

## 関連ファイル

- `_claude/hooks/english-report-check.sh` / `_claude/hooks/lib/english_report_check.py`
