# 1163 (perf): codex-drive の既定を Luna max に戻し、難所だけ上位モデルへ切り替える

起票日: 2026-12-04

> **2026-12-04: ユーザーの指示で done にした**。skill・driver・検査の変更は済んでいる。次の 2 点は確かめないまま閉じた (進捗の未チェックの 2 行)。codex を次に使う run で当たったら、新しい issue に起こす。
> ① `codex exec -m gpt-6-luna -c model_reasoning_effort="max"` が通ること (最初の run の rc と本文)。通らなければ、モデル ID を一覧から選び直してこの issue を open に戻す。
> ② luna-max の 1 本あたりの 5h 枠の消費と、切り替え (sol-high / astra-mid) の回数・理由の記録。溜まったら「検証・評価」の比較と切り替える条件の見直しに使う。

## 概要

ユーザー決定 (2026-12-04): dotfiles と obaket の過去の issue のレビュー・反証・実装の記録を踏まえ、codex-drive の既定を Luna max に戻す。Astra は廃止せず、Luna で質を確保できない場合や重大なリスクの独立反証に使う。クレジットを使い切ることではなく、有効な指摘と検証済みの変更を、利用枠・時間・Claude の検閲コストあたりで最大化する。

## 詳細: 過去の運用と調査結果

### 現行の決定との関係

[_claude/skills/codex-drive/SKILL.md](../../_claude/skills/codex-drive/SKILL.md) のモデル表では (着手前)、読む・判断する run は gpt-6.2-sol / high、書く run と merger は gpt-6.2-astra / medium。2026-10-26 のユーザー決定で書く run が Luna max から Astra medium になった。今回の変更はこの決定の見直しであり、モデルの変更によって既存の品質ゲートを緩めるものではない。

[369](../waiting/369-research-codex-drive-cut-wall-time-keep-quality.md) では Luna max の品質が低いマイルストーンだけ Astra へ上振れする方針が既にあった。今回はこの考え方に戻し、発動条件と記録方法を明確にする。369 の他の保留項目は本 issue で閉じない。

### Luna の有効性 (issue の記録からの抽出)

| 記録 | モデル・条件 | 評価 |
|---|---|---|
| [601](601-research-restartable-audit-2026-10-01.md) (dotfiles) | GPT-6 Luna max、6 lens | FD 継承による再起動不能・プロセス履歴の増大・終了コードの未検査など P2 4 件を個別 issue 化。Claude が裏取り。設計の反証 P3 2 件も採用 |
| obaket 826 (2026-09-15) | GPT-5.6 Luna max、4 lens | SFTP の cancel・timeout・actor 再入・リソース管理等を検出。採用 6 件、修正後の敵対レビューでも P2 2 件を採用。修正後の make test は 4393 件、failed 0、skipped 5 |
| obaket 758 (2026-09-09) | GPT-5.6 Luna max、3 lens | 帯域制限の整合性監査。重複除去後 13 件のうち 10 件を採用し 4 issue に分割。既存の追跡・却下・文書の訂正も記録 |
| obaket 729 (2026-09-16) | Luna max | 整数演算の安全性の設計反証 13 件、実装後にも有効な P2。実装・修正・敵対レビュー 2 周を完了 |
| obaket 1058・1096 (2026-10) | GPT-6 Luna max (実装) | 状態機械の抽出や WebDAV adapter の書き込み系の実装実績。レビューには別モデル・Claude を併用しているため Luna 単独の成績とはしない |

旧世代の Luna にも、複数の境界をまたぐバグや並行処理の欠陥を発見できた実績がある。通常の実装・発見型レビュー・敵対的レビューの既定として試す根拠になる。一方、Astra と同じ入力・同じ条件で比較した recall / precision は未測定であり、同等の品質が証明されたとは言わない。

### Luna の弱点と品質の下限

- obaket 573 (2026-08-24): GPT-5.6 Luna low は発散に使えたが、実装・収束では検閲コストが高かった。max への変更後は筋の通った実装に改善した例がある (別タスクとの比較、n=1)。自己申告とテストの検知力は max でも保証されない。
- obaket 578: max でも自己申告の誤りがあり、Claude が検証を再実行している。
- [597](597-bug-restartable-control-lock-fd-inherited-by-children.md): 敵対レビューの指摘 2 件をコード・変異による裏取りで却下。ただし 597 の本文が Luna と書いているのは設計の反証 (指摘なし) だけで、却下した 2 件を出した敵対レビューのモデルは記録が無い。Luna の弱点の根拠には数えない (下の「裏取りの結果」)。
- [150](150-codex-fanout-timeout-for-adversarial-lenses.md): Luna max の反証構築で timeout が複数回起きた。軽い単価が短い壁時計時間を意味するわけではない。
- obaket 1633 (2026-12-02): Sol high による反証で P1 2 件を反映した記録があり、上位モデルによる独立反証を残す理由になる。ただし Luna が同じ問題を見逃すかは未確認。

### 利用枠

obaket 1620 (2026-11-28) には、Astra medium の書く run 1 本で 5h 枠の 26〜47%、Sol high の読む run 1 本で 5〜10% を消費し、3 タスクを一枠で完了できなかった記録がある。着手前の SKILL.md の別の集計でも書く run 15〜45%、読む run 3〜11% と記録される (並行 run の混入あり)。タスク・観測条件が異なるためモデル間の純粋な比較値にはしない。obaket 1003 (2026-09-30) でも Astra の長い run が枠切れで途中終了している。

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

モデル ID は `gpt-6-luna` にした (下の「裏取りの結果」: 手元の codex のモデル一覧に `max` つきで在る。`gpt-6.1-luna` / `gpt-6.2-luna` は一覧に無い)。Astra は現行の `gpt-6.2-astra` / medium、Sol は `gpt-6.2-sol` / high を候補とする。変更する前に明示的なユーザー指定が既定より優先されることを維持する。low へは落とさない。

### 上振れの発動条件

- Luna の実装が設計と食い違う、架空の API を使う、同じ型エラー・指摘・失敗を 2 往復しても解消できない場合: 3 回目を同条件で繰り返さず、既存の forge / cross-review への escalation と整合させて Astra などへ切り替える。
- 認証・credential の境界、データ消失や別の対象への副作用、暗号化、複雑な並行処理や状態遷移など、失敗の影響が大きくテストだけで保証できない不変条件: Luna の指摘の有無にかかわらず、上位モデルの独立した反証を検討し、採否の理由を残す。
- 指摘の発火条件が曖昧、複数の lens の結論が矛盾する、merger が重要な指摘を落とす場合: 生出力を確認し、必要な範囲だけ上位モデルへ回す。
- 重い run を起こす前に残量を見る。枠切れが原因なら、品質不足と区別する。残量が少ない場合は範囲を分けるか既存の代替手順を使い、品質ゲートを省かない。
- 実行回数の目安は Luna 80%、Sol 15%、Astra 5% から始められるが、固定配分・使用量の目標にはしない。実測で変える。skill には数字を目標にしないことだけを書いた。

### 変更範囲

モデル表を正本とし、codex-drive 内の起動例・軽量パス・競作・レビュー・merger の既定と effort 整合検査をそろえる。単独の codex-review / codex-lead や issue 作成時の反証レビューにも同じ方針を適用するか、別の用途として Sol を維持するかを実装時に確認し、意図しないモデルの混在を残さない。→ ユーザーの依頼 (2026-12-04「codex-drive, codex-review などが修正対象になるはず」) に従い、codex-review・codex-lead・forge の codex レビュー・code-reviewer agent・issue 起票の反証レビューの起動例も Luna max に揃えた。Sol high は切り替え先としてだけ残した。

## 検証・評価

- 既存の build / lint / test / CI、Claude の diff 精読・指摘の裏取り、変異が狙ったテストを落とす確認、必要な実機・実 provider の oracle を維持する。指摘ゼロだけを完了条件にしない。
- 台帳にモデル ID / effort / lens / phase / 対象 commit / wall time / usage (取れる場合はクレジット・tokens、5h 枠の前後差と並行 run の有無) / P1〜P3 の採否と理由 / 差し戻し回数を残す。生出力の結論は issue に移す。
- 既知の P1/P2 を含む過去の修正前 commit を dotfiles と obaket から層化抽出し、まず 20 件程度を予備評価の目安とする。既知の解答が入った issue・修正後コード・git 履歴等を見られない同じ入力で、Luna max / Sol high / Astra medium を比較する。read-only の隔離、同じ lens・時間予算、独立した run、モデル名を伏せた指摘の採否判定を使う。
- 既知の欠陥の recall、妥当な指摘の precision、P1/P2 の見逃し、各モデル独自の指摘、再現手順の正確さ、採用指摘あたりの消費量、Claude の検閲・差し戻し時間を比較する。新たな正しい指摘は既知の答えにないことだけで誤検出にしない。
- 初期評価で Luna が重大な既知の問題を見落とした場合は、その種別の上位モデル併用条件を見直す。検閲コストまで含めて逆転する作業種別も上振れ対象にする。比較結果が出るまでは「同等品質」とは主張しない。

## 裏取りの結果 (2026-12-04、実装の前に確かめた)

確かめたもの:

- **モデル ID**: `~/.codex/models_cache.json` (codex-cli 0.174.0 が 2026-12-04 に取得) に `gpt-6-luna` があり、effort は low / medium / high / xhigh / max (`ultra` は無い)。Luna は他に `gpt-5.6-luna` だけで、`gpt-6.1-luna` / `gpt-6.2-luna` は無い。`gpt-6.2-sol`・`gpt-6.2-astra` も一覧に在る。
  **`codex exec` を実際に打つ probe は未実施** (このマシンでは codex を起動しないというユーザー指示 2026-12-02 のため)。一覧に載ることは exec が通ることの証明ではない。次に codex を使う最初の run の rc と本文で確かめる (skill にもそう書いた)。`gpt-6-luna` + `max` は 2026-10-26 まで skill が実際に使っていた組 (commit「書く run と集約役の既定を luna-max から astra-mid へ変える」の削除行)
- **現行の決定との関係**: 着手前の SKILL.md のモデル表は本文の記述どおり (読む run = `gpt-6.2-sol` + high、書く run と merger = `gpt-6.2-astra` + medium)。2026-10-26 の切り替えも同じ commit で確認した
- **369**: 1-3 は「luna max の質が低いマイルストーンだけ astra へ」(2026-09-13) で、本文の記述どおり。ただし上振れ先はその後 2026-09-30 に sol へ変わっており (コストが理由)、着手前の skill では sol-high だった。369 の 1-3 の上振れ先は `gpt-6-astra` + max で、astra-mid ではない。今回、書く run の上振れ先を astra-mid (`gpt-6.2-astra` + medium) にしたのは本 issue のユーザー決定 (概要の「Astra は Luna で質を確保できない場合に使う」) による
- **601**: gpt-6-luna・max・6 本・P2 4 件 (597〜600) を個別 issue 化・設計の反証 P3 2 件を採用、すべて本文どおり
- **150**: luna-max の反証を組み立てる lens が 3〜4 回 rc=143 で落ちた、本文どおり。単発の再実行では毎回完走したと 150 にあり、時間の問題でモデルの質の問題ではない。150 の起票は 2026-09-01 で、当時のモデルは `gpt-5.6-luna` (`gpt-6-luna` へは 2026-09-24)。`gpt-6-luna` + max の所要は記録が無い
- **SKILL.md の消費の実測** (書く run 15〜45%、読む run 3〜11%): 着手前の SKILL.md に同じ数字がある。出典は obaket 1610・1602・1613 と書かれている

訂正したもの:

- **597**: 上の「Luna の弱点」の項に書き足したとおり、却下した 2 件を Luna の指摘とする根拠は 597 に無い

確かめられなかったもの (未確認):

- **obaket の issue の引用すべて** (826・758・729・1058・1096・573・578・1633・1620・1003): このマシンに obaket の checkout が無い。件数・モデル・日付は起票時の記述のままで、裏を取っていない。
  dotfiles の中の記録と食い違う点が 2 つある: 「Luna low は実装・収束で検閲のコストが高い」の出典を本文は obaket 573 (2026-08-24) とするが、SKILL.md は同じ日付・同じ内容を obaket 541 としている。
  枠の消費の出典を本文は obaket 1620 (Astra 26〜47%・Sol 5〜10%) とするが、SKILL.md は obaket 1610・1602・1613 (15〜45%・3〜11%) としている。別の計測なのか番号の取り違えなのかは obaket を読める環境で確かめる
- **Luna max の 1 本あたりの 5h 枠の消費**: 記録が無い (SKILL.md の数字は sol / astra で回したときのもの)。「Luna は消費が小さい」はユーザーの観測のまま
- **Luna max / Sol high / Astra medium の質の比較**: 未測定 (下の「検証・評価」)

## 実装したこと (2026-12-04)

- `_claude/skills/codex-drive/` (SKILL.md と Phase のファイル 5 本): 指定が無いときの組を全フェーズ `gpt-6-luna` + `max` にし、モデル表に切り替え先 2 組 (sol-high = 読む run、astra-mid = 書く run) と切り替える条件 3 つを書いた。枠切れ・時間切れを質の不足に数えないこと、ユーザーの指定が表より優先することも書いた
- `bin/codex-run` (モデルを渡さないとき) と `bin/codex-fanout` (merger) を `gpt-6-luna` + `max` にした。`-m` / `-e` と `CODEX_FANOUT_MERGER_MODEL` / `_EFFORT` を渡せばその組で起動するのは前と同じ (merger の env は `tests/codex_fanout.bats` の既存のケース、codex-run の `-m` / `-e` は今回 `tests/codex_run.bats` に足したケースが見る)
- `tests/claude/test_codex_drive_effort_consistency.sh`: 「書く run と読む run の 2 組」の分類を畳み、「driver 2 本が同じ組・起動例は全部その組・散文に現れるモデルと effort はその組か切り替え先」を見る形にした。加えて、SKILL.md のモデル表に 3 つの組が載っていることと、codex-drive の外の 5 つの文書の起動例が同じ組であることも見るようにした (前はどちらも見ていなかった)。`tests/codex_fanout.bats`・`tests/codex_run.bats` の pin も luna / max にした
- codex-review・codex-lead・forge の `phases-5-completion.md`・`agents/code-reviewer.md`・`issue-rules.d/issue-creation-codex-review.md` の起動例を同じ組にした

## 反証レビューの結果 (2026-12-04)

codex は使わず、opus の read-only サブエージェント 1 本に 4 つの攻め口 (追随漏れ・skill の中の矛盾・検査の素通り・issue の事実) で反証させた。指摘 16 件、採用 13 件、記録だけ 3 件。追随漏れ (渡さないときの組として sol / astra を前提にした記述の残り) は見つからなかった。

採用して直したもの:

- 切り替える条件 1 の理由の一覧が SKILL.md と `phases-1-2.md` で食い違っていた → 「同じ種類の差し戻しが 2 往復しても直らない」に揃えた
- astra-mid に切り替えた後、forge へ escalate するまでの回数が書かれていなかった (前の「2 往復で forge」より緩む) → 切り替え先では 1 回だけ試すと書いた。読む run (条件 3) も同じ
- sol / astra の effort を固定すると書いた直後に「比較して変える」が続いていた → run ごとには変えず、組そのものを変える提案のときだけ比較する、に直した
- 履歴の誤り: 「2026-10-02 より前は全フェーズ luna-max」→ luna-max は 2026-08-25 から、`gpt-6-luna` は 2026-09-24 から。369 の上振れ先は astra + max (astra-mid に「戻した」は誤り)。150 の timeout は `gpt-5.6-luna` の記録
- 整合検査がモデル表 (正本) と codex-drive の外の起動例を見ていなかった → 両方を検査に足した。codex-run の `-m` / `-e` を見る bats が無かった → 足した
- `bin/codex-run` の usage が、codex-run では起こさない書く run の切り替え先 (astra) に触れていた → sol-high だけにした
- issue の「現行」→「着手前」

記録だけ (直していない):

- `_claude/agents/code-reviewer.md` の「タイムアウトは 300 秒」: 起動例が luna-max になり、超えやすくなるかもしれない。所要の実測が無いので値は変えていない。再提起するなら、code-reviewer の codex レビューが 300 秒で切れた run の記録を添える
- merger は行ごとの timeout を持たず `CODEX_FANOUT_TIMEOUT` (渡さなければ 1200 秒) で走る。luna-max の merger が時間切れになるかは未実測 (2026-10-26 までは luna-max の merger で回していた)。時間切れ (rc=124) が出たら `CODEX_FANOUT_TIMEOUT` を伸ばす
- 整合検査は read / write の種類ごとの照合を持たなくなった (組が 1 つなので照合先が同じ)。codex-drive の散文でモデルと effort の組を取り違える形も見ない。どちらも検査の冒頭の「検出しないと決めた形」に書いた

2 周目 (1 周目の指摘を直した差分だけを対象。opus 1 本): 指摘 6 件、採用 5 件、記録だけ 1 件。3 周目は回していない (Claude の 5h 枠が 85% だったため。2 周目の後に直したのは下の 5 件だけ)。

- 採用 (P1): 足した「codex-drive の外の起動例」の検査が、切り替え先の組なら起動例でも通していた。codex-review の起動例を sol-high に戻す退行 (今回の変更の追随漏れそのもの) を見逃す → `codex exec` を含む行は基準の組だけを許し、切り替え先を許すのは散文の行だけにした。sol-high に戻す変異で赤を確かめた
- 採用 (P2 2 件): 書く run の上振れの条件が `phases-1-2.md` で 2 通りに読めた / 読む run を切り替える時点が箇条で違った → 文を揃えた (書く run は 2 往復の後に切り替え、読む run は条件 3 に当たれば 2 往復を待たない)
- 採用 (P3 2 件): 検査が数えない書き方 (`-m "gpt-…"`・`--model`・1 行に 2 本) を「検出しないと決めた形」に書いた
- 記録だけ (P3): 書く run は luna-max 2 回 + astra-mid 1 回を試してから forge へ escalate するので、`escalate-to-forge-after-failed-tries.md` の「3 回目を試す前に forge」と回数が違う。モデルを変えた 1 回を挟むのは本 issue のユーザー決定 (対応方針の「3 回目を同条件で繰り返さず…Astra などへ切り替える」) なので変えていない

検査の確認 (変異): driver の片方だけ sol に戻す / `[2]` の起動例を astra-mid に戻す / D1 の起動例のモデルだけ sol に戻す / 散文に一覧に無いモデル / merger の effort だけ medium / モデル表の luna の行を sol-high に / 表の astra の effort を high に / codex-review・code-reviewer・issue 起票の rule の起動例を別の組に、の 10 本で整合検査が赤。codex-run が `-m` を無視する変異で、足した bats のケースだけが赤。

## 関連ファイル

- `_claude/skills/codex-drive/SKILL.md`・`phases-1-2.md`・`phases-3-review.md`・`parallel-launch.md`・その他の起動例
- `bin/codex-fanout` (merger)・`bin/codex-run` (存在・既定値は着手時に確認)
- `tests/claude/test_codex_drive_effort_consistency.sh`・`tests/codex_fanout.bats`
- `_claude/skills/codex-review/SKILL.md`・`_claude/skills/codex-lead/SKILL.md`・`_claude/issue-rules.d/issue-creation-codex-review.md`
- 369 (既存の時短・上振れ方針)・150 (反証の timeout)・601 (Luna の監査実績)

## 進捗

- [x] 2026-12-04: 両 repo の issue の一覧・モデル名検索・代表的な本文・現行 skill を確認し、ユーザーが Luna max を既定に戻す方針を決定した。
- [x] 2026-12-04: 実績・引用を実コードと git 履歴で裏取りし、「裏取りの結果」に書いた (obaket の引用は未確認のまま)。
- [x] 2026-12-04: モデル ID と effort を codex のモデル一覧で確かめ、skill の値・上振れ条件・指定の優先を更新した (`codex exec` での probe は未実施)。
- [x] 2026-12-04: 起動例・driver・merger・整合検査を更新した (「実装したこと」)。
- [x] 2026-12-04: 反証レビュー (opus のサブエージェント。codex は不使用) を通し、訂正した (「反証レビューの結果」)。obaket の引用は反証の対象に入っていない。
- [ ] `codex exec -m gpt-6-luna -c model_reasoning_effort="max"` が通ることを、次に codex を使う最初の run で確かめる。
- [ ] 初期の実運用の計測と過去 issue による比較結果を記録し、上振れ条件を見直す。比較のための評価環境が本変更より大きくなる場合は別 issue に分ける。
