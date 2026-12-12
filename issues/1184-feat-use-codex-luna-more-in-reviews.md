# 1184 (feat): codex (luna) を使う機会を増やす (codex-review の反証を 5 段に・opus のレビューを luna に・commit の後の自動レビュー)

起票日: 2026-12-13

## 概要

codex の枠が余っている (2026-12-13 の `ratelimit -source codex`: 5h 0% / weekly 2%、残り 6 日 13 時間)。luna を使う機会を増やす (ユーザー要望 2026-12-13)。

## 決めたこと (ユーザー決定 2026-12-13)

- codex-review の反証を、観点の違う 5 周にして毎回全部回す (R2 指摘の精度 / R3 見落とし / R4 回帰と仕様 / R5 状態・順序・環境 / R6 使い捨ての worktree での実験)。
  2026-12-10 の「反証 1〜2 周・3 周で打ち切り」を置き換えた。「同じ観点の run を並べない」は保つ
- このマシン (koji の開発機) では、codex はユーザーの指示があるときだけ使う (2026-12-02 の全面禁止を緩めた)
- luna の使用回数を増やして出力の品質を上げられる所があれば、ほかにも当てる

## 設計

- **codex が許可されている環境の定義を 1 か所にする**: `CLAUDE_CODEX` が空か `on` のマシン (知らない値は使わない側に倒す)。指示があるときだけ使うマシンは
  `~/.claude/settings.local.json` の env に置く (マシンごとの設定。dotfiles の settings.json には書かない)。正本は `_claude/CLAUDE.md`「レビュー方針」
- **Stop hook commit-followup-check**: 実装の commit なら、最初の段で codex-review を背景で起こす (`_claude/hooks/lib/commit_followup_check.py` の `codex_allowed`)。
  最初に置くのは、6 周の長い run を先に走らせ、その間に見直し・振り返り・rule-harvest を進めるため。md だけの commit では起こさない
- **R6 (実験の周)**: codex-run は read-only と review だけを扱うので、使い捨ての worktree (`<work>/exp`) で `codex exec -s workspace-write` を直接起こす。
  書いたものは `exp.patch` に残し、手順 6 で worktree ごと消して `git worktree prune` する
- **台帳**: 周ごとの結果を `ledger.md` に合わせ、次の周に貼る (前の周の本文だけを貼ると、それより前の周の却下の根拠が落ちる)
- **ほかに luna を当てた所**: rule-harvest の 5 観点の反証レビュー (観点ごとに `codex-run ro`)、skill を改修した後の 3 回の整合チェック (観点ごとに `codex-run ro`)

## 関連ファイル

- `_claude/skills/codex-review/SKILL.md` (手順 4〜6)
- `_claude/hooks/lib/commit_followup_check.py` / `tests/claude/test_commit_followup_check.sh`
- `_claude/CLAUDE.md`「レビュー方針」 / `_claude/skills/rule-harvest/SKILL.md` の 5 節 / `_claude/skills/codex-lead/SKILL.md` (周の数の参照)

## 進捗

- [x] Stop hook に codex-review の段 (wip(commit-followup-check): 実装の commit の最初の段で codex-review を背景で起こす)。
  `on-request` の判定を外す変異で、`CLAUDE_CODEX=on-request では codex-review の段を出さない` が落ちることを mutate-verify で確認 (rc=0)
- [x] このマシンの `~/.claude/settings.local.json` に `CLAUDE_CODEX=on-request` (repo の外。他の鍵は変えていないことを jq で比べた)
- [x] codex-review の 5 段の反証・rule-harvest・CLAUDE.md の判定 (wip(codex-review): 反証を観点の違う 5 周にし、rule-harvest と整合チェックも luna に回す)
- [x] 進め方に h ドメインの抽出・i 巨大化・j 性能・k 写しのメソッドを足し、R3〜R6 に割り当てた (2026-12-13 ユーザー要望。wip(codex-review): 反証レビューの指摘を直し、設計・性能・写しのメソッドの観点を足す)
- [ ] skill-eval・整合チェック 3 回・反証レビュー (このマシンでは codex を指示なしで使わないので opus のサブエージェント)

## 反証レビュー 1 本目 (opus。skill の中の整合・R6 のコマンド列・hook の判定) の結果

指摘 12 件・要確認 7 件。全部を同じ commit (wip(codex-review): 反証レビューの指摘を直し、…) で直した。却下はなし。

- 直した: R6 の「却下 (実験)」が採否の規則 (再現しないだけで却下しない) と矛盾 → 「再現せず (実験。入力 N 本)」にし、状態を変えない /
  R6 の変異に「変異の前に緑で走るか」が無い (sandbox の書き込みの拒否による赤を、変異の検出と数える) → 先に変異なしで走らせる /
  exp.patch に写した未コミット変更が混ざる → codex の前に write-tree で控えて差を取る / 未追跡だけの差分で git apply が落ちる → 空なら飛ばし、cpio で dir ごと写す /
  hook の codex 段と続く段が同じ tree を読み書きする → 読み取り用の worktree (`<work>/src`) を切って codex-run -C で読ませる /
  hook の文が 1 回で終わるように読める → 周の通知ごとに次の周を起こし、R6 まで終えてから報告すると書く /
  判定が hook と CLAUDE.md で別の値の集合 (0 / false) → 「空か on だけが許可」に揃え、知らない値は warn して使わない側に倒す (空白も strip) /
  テストの穴 (0・false・空白・番号の組み合わせ) → 1b に足した / ルール節と codex-lead の「コードを変更させない」と R6 の矛盾 → 例外を書いた /
  枠切れの後も次の周を起こす → 起こさない / 台帳に未確認リスクが無い・R6 が「指摘」を実験しない → 足した / gap の run が反証を通らない → 要確認で載せる /
  冒頭の説明 3 か所の追記漏れ
- 要確認を直した: `git -C <work>/exp` が本体の checkout に当たる経路 → toplevel を確かめてから add / `git worktree prune` が repo 全体に効く →
  使わず、捨てる commit を作ってから `worktree remove` / submodule の参照 → `--ignore-submodules` / chain の重複起動 → 走っていれば起こさない /
  複数の commit・任意の範囲 → repo ごとに「最も古い commit の親..最も新しい commit」を worktree で読む / codex が無いマシン → hook が PATH を見る・skill は疎通確認を 1 本
- 要確認のまま: `~/.claude/settings.local.json` の env が hook に届くか (このセッションは設定より前に起動したので測れない)。land の後に headless の新しい session で確かめる
- 変異 (mutate-verify。どれも rc=0 で狙った検査が落ちた): `on-request` の判定を外す / `shutil.which` の検査を外す / `strip()` を外す / 知らない値を許可の側に倒す
