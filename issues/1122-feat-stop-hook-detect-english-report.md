# 1122 (feat): 最後の応答が英語に崩れたら Stop hook が日本語で書き直させる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-01〜）

起票日: 2026-11-28

- 由来: retro 1121 の提案 B

## 概要

ユーザーへの報告 (完了報告・途中経過) が英語に崩れ、「日本語にして」と言われることが繰り返し起きている。
retro 1031 (2026-11-04、同じセッションで 4 回) では auto memory `reports-in-japanese` (送る前に冒頭の 1 文の言語を見る) を置いたが、
2026-11-26 の issue 1110 のセッションでも、サブエージェントの報告を受けた後の数通が英語になり、同じことを言われた。
memory は読むかどうかが書き手に任されるので、Stop hook で最後の応答を機械で見て、英語なら書き直させる。

## 対応方針

- Stop hook を 1 本足す (`_claude/settings.json` の Stop に並べる。SubagentStop は対象にしない。サブエージェントの報告を受けた後の main の応答は Stop で見られる)。
  `issue-progress-check.sh` と同じく、`stop_hook_active` が true の続きでは何もしない (無限ループ防止)
- 既にある Stop hook `ja-writing-hook.sh` とは別物にする。あちらは `/yomiyasu` か `ja-writing check start` で登録した原稿だけを検査し、登録が無ければ何もしないので、
  登録の無い普段の報告の言語は誰も見ていない。統合するなら、登録の無い応答にも走る経路を ja-writing に足すことになり、検査の重さが毎回の Stop に乗る
- 同じ Stop で他の hook (`issue-progress-check.sh`・`rule-harvest-check.sh`) も block しうる。理由が同時に出たときの扱いと、
  block の続きの応答 (`stop_hook_active` が true) が英語のままでも止めないことの是非を、実装の前に決める
- 最後の assistant の応答の本文を取る。既存の `issue-progress-check.sh` は stdin の `transcript_path` から transcript を読んでいるので、同じ経路を使う。
  stdin に最後の応答の本文が直接載るかは、手元の claude (2.1.332) で未実測。載るならそちらを使う (実測してから決める)
- 判定: コードブロック・インラインコード・引用 (`>` の行)・URL・パスを除いた本文で、日本語の字 (かな・漢字) の割合が閾値より低ければ block し、
  「日本語で書き直す」を理由に返す。閾値と除く範囲は、本物の transcript の応答 (日本語の報告と、英語に崩れた報告の両方) で測ってから決める
  (識別子の多い日本語の報告と、サブエージェント・codex の英語の出力を引用した日本語の報告を、英語と誤判定しない値にする)
- 短い応答 (数十字以下) は判定しない (「Done.」のような 1 語の誤判定を避ける。この長さも実測で決める)
- 英語で答えるべき場面 (ユーザーが英語で書いた・英語の文を頼まれた) を誤って止めないかを確かめる。ユーザーの直前の発言が英語なら判定しない、を候補にする。
  transcript の user の行には tool_result も入るので、ユーザーが打った発言だけを取る (tool_result・hook の注入を除く) 方法を実測で確かめる

## テスト

- 日本語の報告 (識別子・コマンド・コードブロックが多いもの) は block しない
- 英語の報告は block する。`stop_hook_active` が true のときは block しない
- 実装をわざと壊して確かめる: 判定の閾値の比較を反転する / コードブロックを除く処理を外す で、それぞれテストが落ちる

## 関連ファイル

- `_claude/settings.json` (Stop の hooks)
- `_claude/hooks/issue-progress-check.sh` (transcript を読む Stop hook の前例)
- auto memory `reports-in-japanese` (hook が入ったら、memory から hook へ参照を足す)

## 方針の変更 (2026-12-01、ユーザーの「削ってやって」)

対応方針のうち次の 2 つは採らない。

- 「ユーザーの直前の発言が英語なら判定しない」の仕組み: ユーザーは日本語でしか書かない。ユーザーが打った発言だけを transcript から取り出す方法を実測する手間に見合わない。
  英語の文を頼まれた場面は、コードブロック・`>` の引用に入れれば判定から外れる。入れなければ 1 回止まり、理由の文の指示どおり日本語を 1 行添えれば続きは通る
- 他の Stop hook と同時に block したときの扱い: hook はそれぞれ理由を返す。`stop_hook_active` が true の続きでは何もしない (続きの応答が英語のままでも止め直さない)

## 計測 (2026-12-01、直近 30 日の `~/.claude/projects/*/*.jsonl`。main の行だけ)

- stdin の本文: Claude Code 2.1.333 の Stop の入力に `last_assistant_message` (optional) がある (バイナリのスキーマ「Text content of the last assistant message before stopping」)。
  値は最後の assistant の行の text から作られ、text が無い行 (thinking だけ) では載らない (敵対的レビューがバイナリで確認)。載らないときは transcript の最後の assistant の行だけを読む
- 「日本語にして」の類の発言は 13 セッション 30 回 (字面の照合)。その直前の応答 29 件の日本語の字の割合 (コードと識別子を除く) は全部 0.07 以下
- それ以外の応答 (次のユーザーの発言の直前) は約 5000 件。識別子を除かないと、日本語の報告 8 件が 0.11〜0.30 に落ちた (リンク先・fence に入れないコマンド・4 本の backtick の fence)。
  識別子と fence を直した後は日本語の報告の最小が 0.40
- 閾値: 割合 0.3 未満・字 40 以上・英語の機能語 3 語以上で止める。最終の判定で、直前の 29 件は全部止まり、それ以外で止まる 90 件は割合の高い方から見て全部英語の報告 (最大 0.16)。日本語の報告を止める件は 0
- 計測の script は `tmp/issue-1122-20261201/measure.py` (ignore されるので残らない。上の数値が結論)

## 進捗

- [x] hook 本体 (`_claude/hooks/english-report-check.sh` → `lib/english_report_check.py`)、settings の Stop への配線、テスト (`tests/claude/test_english_report_check.sh`)
  (commit `feat(claude-hooks): 最後の応答が英語なら Stop hook が日本語で書き直させる (1122)`)
- [x] 変異 7 本で red を確認 (閾値の反転・fence の除去・fence を 3 本固定・識別子の除去・stop_hook_active・MIN_LETTERS・<synthetic> の skip)
- [x] opus の敵対的レビュー 1 周目。指摘のうち再現した 3 件と P3 の一部を直した (commit `fix(claude-hooks): english-report-check の敵対的レビューの指摘を直す (1122)`):
  - 日本語の字に空白なしで続けた識別子が残り、短い日本語の報告を止めた (0.14) → 語の切れ目を「直前が ASCII の英数字でない」に。URL・PATH・リンク先の正規表現は識別子の除去に含まれるので消した
  - 英語の用語が並ぶだけの日本語の報告が止まった (0.17・0.21) → 機能語 3 語以上を条件に足した
  - thinking だけで終わったターンで、transcript から前のターンの英語を拾って止めた → 最後の assistant の行だけを見る
  - dict でない行で rc=1、開きより長い fence の閉じ、入力の長さの上限 (2 乗の正規表現。本物の最長は 24833 字なので上限 60000 字)
- [x] 変異を 15 本に増やして全部 red (機能語の条件・閉じの長さ・インラインコード・切れ目・dict・前の text の引き継ぎ・閾値 0.05 を追加)。
  機能語の条件を足した後、識別子の除去を外す変異が緑のまま通ったので、英単語でできた URL を日本語に続けて書いたテストを足した
- 受け入れた (直さない) 指摘: `>` を付けずに英語の文を貼った日本語の報告・英語を頼まれた場面は 1 回止まる (続きは通る)。
  stdin の経路では合成の応答 (API エラーの定型文) を見分けられない (その後に Stop が発火するかは未確認)。どちらも lib の docstring に書いた
