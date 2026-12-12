# 1179 (chore): 常時読み込みの global 層が上限まで残り 1 字で、rule に 1 行足すと make test-lint が落ちる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-12〜）

起票日: 2026-12-10

## 概要

2026-12-10 の実測 (`make test-instruction-budget`) では、global 層 (`_claude/CLAUDE.md` と常時読み込みの rule 30 本) が 109499 字だった。
上限は 109500 字 (150000 から他の repo の層の分 40500 を引いた値。`scripts/check_instruction_budget.sh`) で、残りは 1 字しかない。
他の repo の層の最大は obaket (macOS で起動したとき) の 40473 字で (同じ実行が gh で他の repo を読んで測った値)、定数 40500 との差も 27 字しかない。

このままだと、global の rule・CLAUDE.md に 1 行足すだけで `make test-lint` の `test-instruction-budget` が落ちる。
issue 1178 では、rule に足した例外の一文 (約 110 字) で上限を超えた。一文を括弧書きに縮め、理由を rationale へ移して、ようやく収まった。
同じことが rule を足すたびに起きるので、そのたびに目の前の 1 文を削る作業になる。

## 対応方針

- skill `claude-md-compact` で global 層を縮め、上限までの余裕を取り戻す。規範は落とさず、実例・起源・言い換え・手順の詳細を `_claude/rules-rationale/` と `_claude/rules-checklists/` へ移す (issue 414 と同じ方法)
- 大きい順 (2026-12-10): `_claude/CLAUDE.md` 16975 / `verify-execution-not-just-exit-code.md` 11750 / `survey-receiver-guards-before-passing-new-values.md` 7715 /
  `mutation-verify-new-tests.md` 5908 / `subagent-model-tiering.md` 5429 / `commit-with-pathspec.md` 5376 (字。`.claude/rules/worktree-per-session.md` と root の `CLAUDE.md` は dotfiles の repo 層で、global 層ではない)
- どこまで余裕を取るかは着手時に決める。rule 1 本ぶん (数千字) を目安にする
- 定数 `OTHER_REPO_RESERVE` (40500) も同時に決める。他の repo の層は定数を 3 回超え、そのたびに定数を上げて global を縮めてきた (1044・1156・1169)。
  global だけを縮めても、obaket の rule が 28 字増えると定数の検査で再び赤になる。定数を据え置くか、測り直して余裕を込めた値にするかを書く

## 受け入れ条件

- [x] global 層が上限より十分下になる。他の repo の層と定数の差にも余裕がある (目標の値は着手時に決めて、ここに書く)
  - 目標 (2026-12-12 に決めた): global 層は上限まで rule 1 本ぶんの 3000 字以上、他の repo の層は定数まで 1000 字前後
  - 結果: global 層 109499 → 104736 字 (上限 108000、残り 3264 字)。他の repo の層の最大は obaket (macOS) の 40993 字で、定数を 40500 → 42000 にした (残り 1007 字)
- [ ] 移した規範が落ちていないことを、claude-md-compact の関門 (本体は `_claude/skills/claude-md-compact/fidelity.py`、契約の固定は `tests/claude/test_claude_md_compact_fidelity.sh`) で確かめた
- [ ] `make test-lint` が緑

## 関連ファイル

- `scripts/check_instruction_budget.sh` (上限と他の repo の層の定数) / `_claude/CLAUDE.md` / `_claude/rules/`
- issue 414・1130 (前に同じ形で global を縮めた) / 1044・1156・1169 (他の repo の層の定数を上げ直した) / 1178 (上限を超えたきっかけ)

## 進捗

- 2026-12-10: 起票した。反証レビュー (sonnet) で、rule の字数 (縮める前の 5540 → 5429)・関連の done issue・定数の扱い・関門の本体を直した。
  却下: 「40473 字は手元で再現できない」→ 同じ日の `make test-instruction-budget` が gh で他の repo を読んで出した値で、レビュアーの環境で gh が使えなかっただけ
- 2026-12-11: issue 1181 の skill `domain-review-on-session` を、予算の都合で `_claude/CLAUDE.md` のキーワード表に載せず `tests/claude/test_skill_trigger_table.sh` の `EXEMPT_SKILLS` に入れた。空きができたら表に 1 行足して EXEMPT から外す
- 2026-12-12: 縮めて定数を決めた (rules: 発動したときだけ要る詳細を checklist へ移し、他の repo の層の定数を 42000 にする)。
  - 移したもの (どれも `_claude/rules-checklists/` の同名のファイルへ。本文には発動点と「checklist の同じ見出しの節を Read する」の 1 行と目次を残した):
    `verify-execution-not-just-exit-code.md` の「非同期・background の完了も「成果物」で判定する」の手順の細目と、「「有無で結果が変わらない観測」を証拠に数えない」の箇条 /
    `survey-receiver-guards-before-passing-new-values.md` の「状態 × 読み手」の表の場面ごとの軸 (checklist の「状態 × 読み手の表の軸」) /
    `mutation-verify-new-tests.md` の手順 1.5 以降の補足 (checklist の「手順の補足」。この rule は変異を当てる前に checklist を Read する義務を既に持つ)
  - 見出しは rename していない (src/serialrun/background.go・codex-drive・audit が見出しを名前で引く)
  - 定数: 40500 のままでは obaket の 40993 字で赤のまま。global を縮めた分で定数を 1500 字上げ、他の repo の rule が少し増えても赤くならない余裕を取った
  - 関門 (`fidelity.py --base 30bcc8665`): 消えた部品 0 件 / 読む候補 1 件 (触っていない節の行で、括弧の実例つきで同じ行が残る)
  - 空きで、issue 1181 の skill `domain-review-on-session` をキーワード表に載せ、`EXEMPT_SKILLS` から外した (表は 37 件で検査が通る)
- 反証レビュー (opus、読み取りのみ、2026-12-12): 移されずに消えた規範は 0 件 (消えた行を全部 checklist で照合)。定数 42000 で見逃す退行も作れなかった (global の上限が同じだけ下がる)。
  採った 5 件: P2 案内の発動点が移した規範より狭い (ファイルを書き換えるスクリプトの置換の件数・実行環境の資源に依存するテスト。案内に足した) /
  P2 「検証の手順は `&&` で繋ぐ」は前景の Bash でも要り、hook `deny_edit_script_then_commit.py` が rule を引く (rule の本文に戻し checklist から外した) /
  P3 survey-receiver の案内が移した項を「表の軸」とだけ呼ぶ (表を作らない場面の規範も含むと書いた) / P3 定数の根拠のコメントが古い / P3 checklist の段落の崩れ。
  直した後の予算: global 層 104,827 字 (上限 108,000)
