# 1163 (perf): codex-drive の既定を Luna max に戻し、難所だけ上位モデルへ切り替える

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-04〜）

起票日: 2026-12-04

## 概要

ユーザー決定 (2026-12-04): dotfiles と obaket の過去の issue のレビュー・反証・実装の記録を踏まえ、codex-drive の既定を Luna max に戻す。Astra は廃止せず、Luna で質を確保できない場合や重大なリスクの独立反証に使う。クレジットを使い切ることではなく、有効な指摘と検証済みの変更を、利用枠・時間・Claude の検閲コストあたりで最大化する。

## 詳細: 過去の運用と調査結果

### 現行の決定との関係

[_claude/skills/codex-drive/SKILL.md](../_claude/skills/codex-drive/SKILL.md) のモデル表では、読む・判断する run は gpt-6.2-sol / high、書く run と merger は gpt-6.2-astra / medium。2026-10-26 のユーザー決定で書く run が Luna max から Astra medium になった。今回の変更はこの決定の見直しであり、モデルの変更によって既存の品質ゲートを緩めるものではない。

[369](waiting/369-research-codex-drive-cut-wall-time-keep-quality.md) では Luna max の品質が低いマイルストーンだけ Astra へ上振れする方針が既にあった。今回はこの考え方に戻し、発動条件と記録方法を明確にする。369 の他の保留項目は本 issue で閉じない。

### Luna の有効性 (issue の記録からの抽出)

| 記録 | モデル・条件 | 評価 |
|---|---|---|
| [601](done/601-research-restartable-audit-2026-10-01.md) (dotfiles) | GPT-6 Luna max、6 lens | FD 継承による再起動不能・プロセス履歴の増大・終了コードの未検査など P2 4 件を個別 issue 化。Claude が裏取り。設計の反証 P3 2 件も採用 |
| obaket 826 (2026-09-15) | GPT-5.6 Luna max、4 lens | SFTP の cancel・timeout・actor 再入・リソース管理等を検出。採用 6 件、修正後の敵対レビューでも P2 2 件を採用。修正後の make test は 4393 件、failed 0、skipped 5 |
| obaket 758 (2026-09-09) | GPT-5.6 Luna max、3 lens | 帯域制限の整合性監査。重複除去後 13 件のうち 10 件を採用し 4 issue に分割。既存の追跡・却下・文書の訂正も記録 |
| obaket 729 (2026-09-16) | Luna max | 整数演算の安全性の設計反証 13 件、実装後にも有効な P2。実装・修正・敵対レビュー 2 周を完了 |
| obaket 1058・1096 (2026-10) | GPT-6 Luna max (実装) | 状態機械の抽出や WebDAV adapter の書き込み系の実装実績。レビューには別モデル・Claude を併用しているため Luna 単独の成績とはしない |

旧世代の Luna にも、複数の境界をまたぐバグや並行処理の欠陥を発見できた実績がある。通常の実装・発見型レビュー・敵対的レビューの既定として試す根拠になる。一方、Astra と同じ入力・同じ条件で比較した recall / precision は未測定であり、同等の品質が証明されたとは言わない。

### Luna の弱点と品質の下限

- obaket 573 (2026-08-24): GPT-5.6 Luna low は発散に使えたが、実装・収束では検閲コストが高かった。max への変更後は筋の通った実装に改善した例がある (別タスクとの比較、n=1)。自己申告とテストの検知力は max でも保証されない。
- obaket 578: max でも自己申告の誤りがあり、Claude が検証を再実行している。
- [597](done/597-bug-restartable-control-lock-fd-inherited-by-children.md): 敵対レビューの指摘 2 件をコード・変異による裏取りで却下。
- [150](done/150-codex-fanout-timeout-for-adversarial-lenses.md): Luna max の反証構築で timeout が複数回起きた。軽い単価が短い壁時計時間を意味するわけではない。
- obaket 1633 (2026-12-02): Sol high による反証で P1 2 件を反映した記録があり、上位モデルによる独立反証を残す理由になる。ただし Luna が同じ問題を見逃すかは未確認。

### 利用枠

obaket 1620 (2026-11-28) には、Astra medium の書く run 1 本で 5h 枠の 26〜47%、Sol high の読む run 1 本で 5〜10% を消費し、3 タスクを一枠で完了できなかった記録がある。現行 SKILL.md の別の集計でも書く run 15〜45%、読む run 3〜11% と記録される (並行 run の混入あり)。タスク・観測条件が異なるためモデル間の純粋な比較値にはしない。obaket 1003 (2026-09-30) でも Astra の長い run が枠切れで途中終了している。

ユーザーの観測: Luna は利用枠の消費が小さく、Astra 常用では減り方が速すぎる。今回の調査は issue の履歴と記録された消費率によるもので、同一タスクの請求クレジット比や現在のモデル単価はこの起票時点では再計測していない。

## 対応方針

### モデル表 (初期運用)

| run | 既定 | 例外 |
|---|---|---|
| 設計案の発散・通常の設計 | GPT-6 Luna / max | 難所の裁定・独立反証は Sol または Astra |
| 実装・修正・競作 | GPT-6 Luna / max | 品質不足のマイルストーンだけ Astra / medium |
| 発見型レビュー・敵対的レビュー・指摘の裏取り | GPT-6 Luna / max | 重大な不変条件の反証に Sol / high または Astra を追加 |
| merger・変更マップ | GPT-6 Luna / max | 重要な指摘の統合ができない場合は上位モデル |
| テスト強化・ミューテーション検証 | GPT-6 Luna / max | 実装・検証に難所がある場合に上振れ |

モデル ID は履歴で実績のある `gpt-6-luna` を第一候補とし、現行 CLI で利用できる ID と max effort の組を probe してから設定する。存在未確認の gpt-6.2-luna を決め打ちしない。Astra は現行の `gpt-6.2-astra` / medium、Sol は `gpt-6.2-sol` / high を候補とする。変更する前に明示的なユーザー指定が既定より優先されることを維持する。low へは落とさない。

### 上振れの発動条件

- Luna の実装が設計と食い違う、架空の API を使う、同じ型エラー・指摘・失敗を 2 往復しても解消できない場合: 3 回目を同条件で繰り返さず、既存の forge / cross-review への escalation と整合させて Astra などへ切り替える。
- 認証・credential の境界、データ消失や別の対象への副作用、暗号化、複雑な並行処理や状態遷移など、失敗の影響が大きくテストだけで保証できない不変条件: Luna の指摘の有無にかかわらず、上位モデルの独立した反証を検討し、採否の理由を残す。
- 指摘の発火条件が曖昧、複数の lens の結論が矛盾する、merger が重要な指摘を落とす場合: 生出力を確認し、必要な範囲だけ上位モデルへ回す。
- 重い run を起こす前に残量を見る。枠切れが原因なら、品質不足と区別する。残量が少ない場合は範囲を分けるか既存の代替手順を使い、品質ゲートを省かない。
- 実行回数の目安は Luna 80%、Sol 15%、Astra 5% から始められるが、固定配分・使用量の目標にはしない。実測で変える。

### 変更範囲

モデル表を正本とし、codex-drive 内の起動例・軽量パス・競作・レビュー・merger の既定と effort 整合検査をそろえる。単独の codex-review / codex-lead や issue 作成時の反証レビューにも同じ方針を適用するか、別の用途として Sol を維持するかを実装時に確認し、意図しないモデルの混在を残さない。今回は起票のみで、スキル・設定の変更は未着手。

## 検証・評価

- 既存の build / lint / test / CI、Claude の diff 精読・指摘の裏取り、変異が狙ったテストを落とす確認、必要な実機・実 provider の oracle を維持する。指摘ゼロだけを完了条件にしない。
- 台帳にモデル ID / effort / lens / phase / 対象 commit / wall time / usage (取れる場合はクレジット・tokens、5h 枠の前後差と並行 run の有無) / P1〜P3 の採否と理由 / 差し戻し回数を残す。生出力の結論は issue に移す。
- 既知の P1/P2 を含む過去の修正前 commit を dotfiles と obaket から層化抽出し、まず 20 件程度を予備評価の目安とする。既知の解答が入った issue・修正後コード・git 履歴等を見られない同じ入力で、Luna max / Sol high / Astra medium を比較する。read-only の隔離、同じ lens・時間予算、独立した run、モデル名を伏せた指摘の採否判定を使う。
- 既知の欠陥の recall、妥当な指摘の precision、P1/P2 の見逃し、各モデル独自の指摘、再現手順の正確さ、採用指摘あたりの消費量、Claude の検閲・差し戻し時間を比較する。新たな正しい指摘は既知の答えにないことだけで誤検出にしない。
- 初期評価で Luna が重大な既知の問題を見落とした場合は、その種別の上位モデル併用条件を見直す。検閲コストまで含めて逆転する作業種別も上振れ対象にする。比較結果が出るまでは「同等品質」とは主張しない。

## 関連ファイル

- `_claude/skills/codex-drive/SKILL.md`・`phases-1-2.md`・`phases-3-review.md`・`parallel-launch.md`・その他の起動例
- `bin/codex-fanout` (merger)・`bin/codex-run` (存在・既定値は着手時に確認)
- `tests/claude/test_codex_drive_effort_consistency.sh`・`tests/codex_fanout.bats`
- `_claude/skills/codex-review/SKILL.md`・`_claude/skills/codex-lead/SKILL.md`・`_claude/issue-rules.d/issue-creation-codex-review.md`
- 369 (既存の時短・上振れ方針)・150 (反証の timeout)・601 (Luna の監査実績)

## 進捗

- [x] 2026-12-04: 両 repo の issue の一覧・モデル名検索・代表的な本文・現行 skill を確認し、ユーザーが Luna max を既定に戻す方針を決定した。
- [ ] 本 issue の独立した反証レビューを行い、実績・引用・対応範囲・比較方法を訂正する (起票環境では codex CLI / 独立レビュアーを実行できないため、未反証の仕様として扱う)。
- [ ] 利用可能なモデル ID と effort を probe し、既定値・上振れ条件・例外の優先順位を更新する。
- [ ] 起動例・driver・merger・整合検査を更新し、対象の検査と repo の標準ゲートを通す。モデルの指定が無い場合に Luna max、明示指定や上振れ時に指定の組になることを検査する。
- [ ] 初期の実運用の計測と過去 issue による比較結果を記録し、上振れ条件を見直す。比較のための評価環境が本変更より大きくなる場合は別 issue に分ける。
