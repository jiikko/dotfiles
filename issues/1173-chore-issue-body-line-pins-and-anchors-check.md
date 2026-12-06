# 1173 (chore): issue 本文の行番号での位置の固定と、アンカー付きリンクの見出しの実在を検査する

起票日: 2026-12-07

## 概要

issue 本文の参照のうち、今の検査が見ない 2 つの形を機械で見つける道具を足す。

1. 行番号で位置を固定した参照 (`Foo.swift:123`・`L123`)。`_claude/rules/claude-md-maintenance.md`「書き方」は issue にも行番号で pin しないことを求めるが、検出する検査は無い
2. アンカー付きのリンク (`x.md#見出し`) の見出しの実在。`tests/issues/test_issue_links_valid.sh` はアンカーを落としてファイルの実在だけを見る (冒頭の「検出しない形」)

## 背景

swift-smbee の retro 248 (2026-12-05 の 23 タイプの監査の振り返り) で分かったこと。監査が書いた issue 本文に行番号の参照と、散文で「記録 N」と書いた参照が残り、反証レビューで直した。
opus の反証レビュー (2026-12-07) で、retro が提案した「他の repo の issue 本文を検査する道具」の大半は既にあると分かった:

- 相対リンク: swift-smbee は自前の `bin/ci/test-issue-conventions` を CI (`.github/workflows/issues.yml`) で回している
- 避ける語 (ユーザーが決めた禁止語): dotfiles の `bin/ja-textlint` (rule `ja-ai-vocabulary.js`) はどの repo のファイルにも掛けられる。hook `ja-textlint-on-edit.sh` も Write / Edit のたびに走る。retro 248 ですり抜けたのは道具の不在ではない。本文を python で書き換えたので hook が走らなかった

新しく要るのは上の 2 つだけ。「記録 N」のような散文の参照は機械で照合できないので、参照はアンカー付きのリンクで書く形に寄せ、2 で見出しを検査する。

本文の事実は、opus の反証レビューの指摘を実物 (grep・ファイル) で確かめたもの。この issue 本文そのものは反証レビューに通していない。

## 対応方針 (未決)

- 置き場: `tests/issues/test_issue_links_valid.sh` に足すか、別の検査にするか
- 行番号の検出の範囲: 実測の引用 (ログの行・`sed -n 10,20p` のようなコマンド) は対象外にする必要がある。`_claude/hooks/issue-progress-check.sh` の注記 (行番号と数字の照合の誤り) も読む
- 既存の issue に当たる件数を先に数え、done/ を対象にするか (過去の記録は書き換えない) を決める
- 他の repo から呼ぶときの穴: `test_issue_links_valid.sh` は dotfiles の root へ cd するので、相対パスの引数は dotfiles 基準になる。件数の下限の検査は dotfiles 自身の issues/ のときしか働かない。他の repo から呼べることの案内も `issues/README.md` に無い。同じ道具に足すなら、この 3 点も合わせて直す

## 関連ファイル

- `tests/issues/test_issue_links_valid.sh`
- `_claude/rules/claude-md-maintenance.md` (「書き方」の行番号の項)
- `_claude/hooks/issue-progress-check.sh`

## 進捗

- [ ] 既存の issue に当たる件数を数える
- [ ] 置き場と範囲を決める
- [ ] 検査を足し、検査をわざと壊して落ちることを確かめる
