# 1198 (bug): 削除の後に残っていると数えた対象の項目の結末が「削除した」のまま残る

起票日: 2026-12-20

## 概要

diskdoctor の削除の後の確かめ (`src/doctor/disk/delete.go` の `verifyEntry`) が「残っている」と数えて `EntryOutcome.Remaining` に入れた対象でも、
項目の結末 (`ItemOutcome.Outcome`) は実行の時の値 (`Deleted` / `Trashed`) のまま残る。Entry は `Incomplete` になるのに、項目は「削除した」と記録される。

1197 の codex-review の r5-1 で見つかった。1197 が足した「走査し直しに出なかった残り」(`verifyUnlisted`) だけでなく、
走査し直しに出た残り (`verifyEntry` の listed のループ) でも前から同じ形。

## 詳細

- 再現: cli の行でコマンドが rc=0 を返し、対象が残る (`TestDeleteCLIDoesNotRemovePath` の形)。Entry は `Incomplete`・`Remaining` に 1 件・`Freed` 0 になるが、`Items[0].Outcome` は `Deleted`
- 期待: `OutcomeDeleted` の定義は「再走査で消えたことを確認した」(`delete.go` の `Outcome` の定数)。確かめで消えたと言えない項目は `Incomplete` にし、理由 (`Reason`) を書く:
  - 同じ実体が残っていた (走査し直しに出た残り・出なかった残り・rm の一時名に残ったもの)
  - 残りの今の大きさを測れなかった (1197 の `sizeUnknown`。消えたか分からない)
  - 走査し直しが `StatusOK` でない・途中で終わった (Entry を `Incomplete` にして早く戻る経路。消えたか分からない)
- 期待しないこと: 同じパスに別の実体が作り直されていた (走査し直しの `(Dev, Ino)` が項目の `(dev, ino)` と違う) ときは、元の項目は消えているので `Deleted` / `Trashed` のまま。
  Entry の `Remaining` はこれまでどおりパスで数える (`TestDeleteRmResidueIsIncomplete` の形。この issue では変えない)

### 項目の結末と理由を読む箇所 (2026-12-20 に rg で挙げ、反証レビューで足した)

| 読み手 | 読むもの | 変えた後 |
|---|---|---|
| glogx のコピー用のログ (`src/glogx/internal/doctorview/doctor_delete.go` の結果の記録。項目ごとに `doctorOutcomeWord(it.Outcome)` とパス・理由を出す) | 項目の結末と理由 | 残った項目が「🚨 未完了」と理由で出る (今は「✅ 削除した」) |
| 削除の記録の JSON (`hist.write` が `DeleteReport` を `json.MarshalIndent` で書く) | 項目の結末と理由 | 同上 |
| `src/doctor/disk/display.go` の表示用の写し (項目の `Reason` を無害化して写す) | 項目の理由 | 足した理由の文も同じ無害化を通る |
| `verifyEntry` の集計 (`touched`・`partial`・`touchedSize`・`Trashed`) と Entry の結末・理由の文 | 項目の結末 | **変えない** (下の方針) |
| `verifyUnlisted` (`executedOutcome(it.Outcome)` で実行した項目を選ぶ) | 項目の結末 | 書き換えはこれより後に行う |
| glogx の結果画面の数字 (`deleteResultSize`) と結末の語 | Entry の結末 | 変わらない |
| `planDelete` の下見の集計・`ConsentedTargets`・glogx の `plannedItems` / `droppedNote` | 実行の前の項目 (Planned と下見で落ちたもの) | 確かめは実行の後なので関係しない |

diskdoctor の CLI は `disk.Delete` を呼ばない (呼び出し元は glogx の `doctor_delete.go` だけ)。
テストの期待: Entry の理由の文 (「1 件が残っています」) を見るのは glogx の `TestDoctorDeleteRunsAndShowsResult` (結果画面)。項目の結末を見る既存のテストは
`TestDeleteCLICancelledIsIncompleteNotFailed`・`TestDeleteHandlesMixedItemOutcomes`・`TestDeleteAlreadyGoneIsSkipped`・`TestDeletePartialSelectionCountsOnlySelected` など、
項目の理由を見るのは glogx の `TestDeleteResultCopiesCommandOutput`。残った項目を `Deleted` と期待する assert は見当たらない (反証レビューの rg)。

## 対応方針

- 確かめで消えたと言えない項目の印を `verifyEntry` の中で集め、**集計と Entry の結末・理由を決めた後で**項目の結末を `Incomplete` にする。
  集計の前に書き換えると `partial` が増え、Entry の理由が「N 件が完了しませんでした。N 件が残っています」と同じ項目を 2 度数える文に変わる
- 走査し直しに出た残りは、項目の `(dev, ino)` と走査し直しの `(Dev, Ino)` が同じときだけ印を付ける。項目が `(dev, ino)` を持たない (simctl の ref の行) ときは ref で照合済みなので印を付ける
- 走査し直しが確かめられない経路 (早く戻る 2 つ) では、実行した `Deleted` / `Trashed` の項目に「確かめられなかった」印を付ける
- 実行の時に既に `Incomplete` の項目 (rm の RemoveAll の途中の失敗・CLI の中断など) は、その理由を残す
- `Trashed` の項目が同じ実体のまま残っていたときも `Incomplete` にする (移動先 `Dest` は残す)

## 関連ファイル

- `src/doctor/disk/delete.go` (`verifyEntry`・`verifyUnlisted`)
- `src/doctor/disk/delete_test.go`
- `src/glogx/internal/doctorview/doctor_delete.go` (コピー用のログ)

## 進捗

- [x] 消えたと確かめられなかった項目の結末を `Incomplete` にする (fix(doctor): 削除の後に消えたと確かめられなかった項目の結末を「削除した」のまま残さない)。印は `verifyEntry` が集め、`markUnconfirmed` が集計の後に書く
- [x] テスト: 既存の 6 本に項目の結末と理由の assert を足し (`TestDeleteCLIDoesNotRemovePath` は Entry の理由の文も固定)、`TestMarkUnconfirmedRewritesOnlyClaimedItems` を足した。
  `mutate-verify` で 7 本を当て、全部が赤になった:
  - 集計の前に書き換える (`TestDeleteCLIDoesNotRemovePath` が Entry の理由の文で赤)
  - 走査し直しに出た残りに印を付けない (`TestDeleteCLIDoesNotRemovePath`)
  - 同一性を照合しない (`TestDeleteRmResidueIsIncomplete`)
  - 走査し直しに出なかった残りに印を付けない (`TestDeleteVerifyCountsSurvivingItemAsRemaining`)
  - 測れない残りに印を付けない (`TestDeleteVerifyReportsNoFreedWhenSurvivorUnmeasurable`)
  - 走査し直しが ok でないときに印を付けない (`TestDeleteBlockedRescanIsIncomplete`)
  - 実行の時の Incomplete の理由も上書きする (`TestMarkUnconfirmedRewritesOnlyClaimedItems`・`TestDeleteCLICancelledIsIncompleteNotFailed`)
- 変異を当てていないもの: 走査し直しが途中で終わった (`rep.Partial`) 経路の印 (ok でない経路と同じ 1 行で、作り分けるテストが無い)
- [x] 本文の反証レビュー (codex luna-max): P2 2 件 (パスだけの照合で作り直しを残りと読む・確かめられない経路が範囲の外)・P3 1 件 (読み手とテストの一覧) を全部入れた。中心の不具合と呼び出し元の記述は反証できなかった
- [x] worktree の `make test`: 1 回目は `tests/tmux/test_tmux.sh` が「terminal-features does not grow on conf reload」の検査でメッセージを出さずに落ちた (rc=2)。
  この変更は Go の doctor のコードだけで `_tmux.conf` に触れない。単独で 2 回 (zsh) は緑、`make test` の 2 回目も緑 (2026-12-20)。既知の issue は無い (`terminal-features` で issues/ を探した)
  codex-review の指摘を直した後の木でも、3 回目は同じ赤、4 回目は緑。黙って抜けるのは `tf_count` の `grep -c .` が 0 件で rc=1 になり、`set -euo pipefail` の下で代入の行ごと終わるため (`show -s terminal-features` が空を返している)。この issue の外の問題
- [x] codex-review (luna-max。検出 1 周 + 反証 5 周 + 集約。対象は 49b05365d..8581844b8)。台帳は 5 件 (P2 1・P3 4)、却下 0。全部を直した
  (fix(doctor): codex-review の指摘どおり、カタログが引けない経路でも項目を「削除した」のまま残さず、確かめの書き換えをテストで守る / test(glogx): コピー用のログのテストに消えた項目を混ぜ、項目の結末を Entry の結末で塗る退行を捕まえる):
  - r1-1 (P2) カタログに無い ID で走査し直せない経路で項目が `Deleted` のまま → 実行した項目に「確かめられなかった」印を付ける (Entry は今までどおり `Failed`)
  - r3-1 走査し直しが途中で終わった経路の印をテストが守らない → ok でない経路と `markUnverifiable` にまとめ、片方だけ印を落とす形をなくした (テストは ok でない経路の `TestDeleteBlockedRescanIsIncomplete`)
  - r3-2 削除の記録の JSON に書き換えた後の項目が残ることを確かめていない → `TestDeleteCLIDoesNotRemovePath` で記録を読んで確かめる
  - r6-1 glogx のコピー用のログの未完了の項目の行 → `TestDeleteResultCopiesIncompleteItemWithReason` (同じ Entry に消えた項目を混ぜ、項目の結末を Entry の結末で塗る退行を捕まえる)
  - r6-2 `(dev, ino)` を持たない行の照合 → `TestSameOrUnknownIdentity`
  - 変異 4 本 (カタログの経路の印を外す・`markUnverifiable` の印を外す・照合できない側を「違う」に倒す・コピー用のログで項目の結末の代わりに Entry の結末を出す) は全部が狙ったテストで赤。
    最後の変異は、テストの Entry と項目がどちらも未完了だった最初の形では緑のまま通ったので、テストに消えた項目を混ぜて直した
