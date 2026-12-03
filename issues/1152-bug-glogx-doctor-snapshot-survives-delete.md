# 1152 (bug): glogx の doctor で削除した後も、削除前の走査結果が snapshot から戻る

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-03〜）

起票日: 2026-12-03

## 概要

doctor で削除 (y) や brew / Docker のコマンドの実行 (x → y) をした後に画面を閉じて開き直すと、削除前の走査結果
(消したはずのキャッシュの大きさ) が出ることがある。1151 の深い監査で見つかり、workflow の反証 (opus) で反証されなかった。

## 詳細

- 削除の経路 (`doctor_delete.go` の `startDelete` / `startCmdRun`) は、`doctor-snapshot.json` に一度も触らない。
  snapshot を書くのは走査の完走時の `maybeSaveSnapshot` (`doctor_view.go`) だけ
- 削除の後の走査し直しが終わる前に閉じると、開き直したときに削除前の値が戻る
  - 5 分以内: `loadDoctorSnapshot` (`doctorSnapshotTTL`) が snapshot をそのまま復元する
  - 5 分を過ぎても: `doctorReuseFrom` が重いエントリの計測値を、計測から `doctorHeavyReuseTTL` (1 時間) の間は再利用する
- 起動時のトーストのキャッシュ (`doctor-disk.json`、`saveDoctorDiskCache`) も同じ形で、削除前の大きさを次の起動のトーストに出しうる

## 対応方針

- 実体を変える操作 (本番の削除・コマンドの実行) の前と後に、前回の走査結果を消す (`doctor_cache.go` の `forgetDoctorResults`)
  - snapshot は消す。起動トーストのキャッシュは、エントリを空にして既読時刻 (`LastNotifiedAt`) だけを残す (消すと次の起動で同じ通知が出る)
  - 呼ぶのは削除の goroutine の中 (`trackMutation`)。完了の Msg を受ける `receiveDelete` で呼ぶと、削除の途中で閉じたときに
    Msg が捨てられて呼ばれない (反証の P1)
  - 前で消すのは、走っている間に閉じて開き直したときのため。後でも消すのは、削除と並んで完走した走査が途中の状態を書くため
  - 下見 (DryRun) は何も消さないので呼ばない
- 消せなかったときは結果の画面に黄色の 1 行を出す (glogx には warn のログが無いので、画面に出す)

### 残る窓 (直さない)

- 「後で消す」の後に完走した走査は、削除の後の状態を書く (正しい値なので問題ない)。
  「後で消す」より前に走査が始まり、後に完走したときだけ、途中の状態が残りうる。削除の後の走査し直しが上書きするので、
  閉じずに待てば消える。再提起するなら、この順で途中の値が開き直しに出る再現手順を添える

## 状態 × 読み手

| 状態 | snapshot の復元 | 重いエントリの再利用 | 起動トースト |
|---|---|---|---|
| 下見だけ (DryRun) | 残す | 残す | 残す |
| 削除が走っている間に開き直す | 無い (前で消した) | 無い | 空 (既読時刻は残る) |
| 削除の完了の後、走査し直しの前に閉じる | 無い | 無い | 空 |
| 削除の途中で閉じる (Msg が届かない) | 無い (goroutine の中で消す) | 無い | 空 |
| 消せなかった | 残りうる | 残りうる | 残りうる → 結果の画面に黄色の 1 行 |

## 進捗

- [x] `forgetDoctorResults` と `trackMutation` を足し、`startDelete` (本番だけ) と `startCmdRun` から呼ぶ
- [x] 回帰テスト (`doctor_forget_test.go` の 4 本) と変異検証。次の 6 本の変異がどれも想定のテストで red (`mutate-verify`、2026-12-03):
  - `trackMutation` の前の消去を外す / 後の消去を外す → `TestDoctorDeleteForgetsResultsWhenClosedMidDelete`
  - 下見 (DryRun) でも消す → `TestDoctorDeleteForgetsPreviousResults`
  - 起動トーストのキャッシュで既読時刻を残さない → 同上 (他の 2 本も落ちる)
  - `startCmdRun` で消さない → `TestDoctorCmdRunForgetsPreviousResults`
  - 結果の画面に消せなかった行を足さない → `TestDoctorDeleteShowsForgetFailure` (root では権限で落とせないので skip。`skipAllowlist` に足した)
- [ ] 敵対的レビュー
