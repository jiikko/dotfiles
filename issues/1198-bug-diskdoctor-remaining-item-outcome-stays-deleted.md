# 1198 (bug): 削除の後に残っていると数えた対象の項目の結末が「削除した」のまま残る

> 🚨 **担当中: M4Pro-MacBook-Pro (glogx)**（2026-12-20〜）

起票日: 2026-12-20

## 概要

diskdoctor の削除の後の確かめ (`src/doctor/disk/delete.go` の `verifyEntry`) が「残っている」と数えて `EntryOutcome.Remaining` に入れた対象でも、
項目の結末 (`ItemOutcome.Outcome`) は実行の時の値 (`Deleted` / `Trashed`) のまま残る。Entry は `Incomplete` になるのに、項目は「削除した」と記録される。

1197 の codex-review の r5-1 で見つかった。1197 が足した「走査し直しに出なかった残り」(`verifyUnlisted`) だけでなく、
走査し直しに出た残り (`verifyEntry` の listed のループ) でも前から同じ形。

## 詳細

- 再現: cli の行でコマンドが rc=0 を返し、対象が残る (`TestDeleteCLIDoesNotRemovePath` の形)。Entry は `Incomplete`・`Remaining` に 1 件・`Freed` 0 になるが、`Items[0].Outcome` は `Deleted`
- 期待: 残っていると数えた項目の結末は `Incomplete` にし、理由 (`Reason`) に「削除の後に残っていた」ことを書く。今の大きさを測れなかった残り (1197 の `sizeUnknown`) は「消えたか分からない」と書き分ける

### 項目の結末を読む箇所 (2026-12-20 に grep で挙げた)

| 読み手 | 読むもの | 変えた後 |
|---|---|---|
| glogx のコピー用のログ (`src/glogx/internal/doctorview/doctor_delete.go` の結果の記録。項目ごとに `doctorOutcomeWord(it.Outcome)` とパス・理由を出す) | 項目の結末と理由 | 残った項目が「🚨 未完了」と理由で出る (今は「✅ 削除した」) |
| 履歴の JSON (`hist.write`) | 項目の結末と理由 | 同上 |
| `verifyEntry` の集計 (`touched`・`partial`・`touchedSize`) と Entry の理由の文 | 項目の結末 | **変えない** (下の方針) |
| glogx の結果画面の数字 (`deleteResultSize`) と結末の語 | Entry の結末 | 変わらない |
| `doctor_delete.go` の `plannedItems` 系 (`it.Outcome == OutcomePlanned`) | 下見の Planned だけ | 関係しない |

diskdoctor の CLI は `disk.Delete` を呼ばない (呼び出し元は glogx の `doctor_delete.go` だけ)。
テストの期待: Entry の理由の文 (「1 件が残っています」) を見るのは `doctor_delete_test.go` のコピー用のログのテスト。項目の結末を見るのは `delete_test.go` の `TestDeleteCLICancelledIsIncompleteNotFailed` (実行の時に Incomplete になる項目) で、どちらも方針どおりなら変わらない。

## 対応方針

- 残っていると数えた項目の印を `verifyEntry` の中で集め、**集計と Entry の結末・理由を決めた後で**項目の結末を `Incomplete` にする。
  集計の前に書き換えると `partial` が増え、Entry の理由が「N 件が完了しませんでした。N 件が残っています」と同じ項目を 2 度数える文に変わる
- 実行の時に既に `Incomplete` の項目 (rm の RemoveAll の途中の失敗など) は、その理由を残す
- `Trashed` の項目が残っていたときも `Incomplete` にする (移動先 `Dest` は残す)

## 関連ファイル

- `src/doctor/disk/delete.go` (`verifyEntry`・`verifyUnlisted`)
- `src/doctor/disk/delete_test.go`
- `src/glogx/internal/doctorview/doctor_delete.go` (コピー用のログ)

## 進捗

- [ ] 残っていると数えた項目の結末を `Incomplete` にする
- [ ] テスト (listed の残り・走査し直しに出なかった残り・測れない残り・Entry の理由の文が変わらない) と変異
