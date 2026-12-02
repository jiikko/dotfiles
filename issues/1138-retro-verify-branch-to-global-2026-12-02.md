# 1138 (retro): ブランチの動作確認の skill を repo の 1 本から global の 3 段へ分けた振り返り

起票日: 2026-12-02

対象は 2026-12-02 の作業。
- ubiregi-server の repo の skill を global にできるかと聞かれた。PUBLIC の dotfiles へは方法だけを置き、repo の値は repo に残す分け方を提案した
- 骨子を出した後に、対象が 2 回足された。1 回目は obaket（Swift のアプリ）、2 回目は pj_energy_matching（monorepo・docker compose の Go）
- 最後の形は 2 つに分かれる
  - global の `verify-branch`: `SKILL.md` と、種類のファイル `rails.md` / `go-server.md` / `swift-app.md`
  - repo ごとの値: 各 repo の中に置く（dotfiles には置かない）
  - commit は「feat(skills): ブランチの動作確認の skill verify-branch を global に足す」

## どこで踏んだか

- **共通部の骨子を、移す元の 1 repo だけを見て出した**。
  - 最初の骨子は Rails のサーバを前提にしていた（Web サーバのログ・SQL・ジョブのキュー・curl、ログの位置はバイト）
  - obaket が足されて、「入口の種類と動かし方」を丸ごと値の側へ移した
  - pj_energy_matching が足されて、種類を決める単位を repo の root からファイルのパスごとへ変えた。ログの位置は時刻でも控えられるようにした
  - 骨子は 3 回出し直した。最初に使う予定の repo を聞いていれば、出し直しは減った見込みがある。
    ただし、ユーザーが最初から全部を挙げられたかは確かめていない（聞く費用は質問 1 つ）
  - 1045 の却下（「最初の 1 本を作る時点で、他の repo でも使うかを問う」は先回りの抽象を招く）とは場面が違う。今回は分けることが決まった後だった

## 改善の提案

- 採用（ユーザーの「retro 書いておいて対応して」で実施）: `_claude/rules/claude-md-maintenance.md` の「書き方」に項を足した。
  - 中身: 1 つの repo の手順・skill を共通部と repo ごとの値に分けるとき、骨子を出す前に使う予定の repo を聞き、実物を読んで共通部の前提を確かめる。読めない repo に依る前提は「未確認」と印を付ける
  - 新しい rule にしない理由: 同じ rule の「同じ規約を複数の場所へ配るとき」の項と対になるため。あちらは配り方を、こちらは配る先を数える時点を言う。
    子の項でなく独立した項にした。発動点（分けるとき）が親の項（配るとき）と完全には重ならないため
- 切り出し: obaket の値のファイルを作り、`swift-app.md` を obaket の実物で直す → 1140
- 切り出し: repo の skill を薄くした分を esa の記事に貼る → 1139（human）

## 残り

なし（採用 1 件は rule に反映済み、残る作業は 1139・1140 に切り出した）。
