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
- 消すだけでは足りない (敵対的レビューの P1、3 体が独立に指摘・再現テストつき): 削除の後に遅れて届いた走査の結果
  (brew doctor は最長 60 秒、svc、x → y の後に完走したディスク) を受けると、`maybeSaveSnapshot` と `saveCache` が
  削除の前に測ったメモリの値で snapshot と起動トーストを書き直す。そこで、実体を変える操作の前と後で世代
  (`doctorMutationGen`) を進め、走査を始めた時点 (`start` が `scanMutationGen` に控える) から世代が変わっていたら
  2 つとも書かない (`DoctorView.resultsPredateMutation`)。走査し直し (`start`) で揃うので、削除の後に始めた走査の結果は書く
  - 後でも世代を進めて消すのは、削除の最中に始まって完走した走査が途中の状態を書くため
  - 「世代を確かめてから書く」と「世代を進めてから消す」は package の mutex (`doctorResultsMu`) で互いに割り込ませない
    (2 周目のレビューの P3: 確かめた後、書き終わる前に削除が丸ごと走ると、消した後に削除前の値が着地する)。
    実体を変える処理 (数分) の間は持たない。この窓は保存の関数の中に差し込み口が無いと決定的に作れないので、テストは置いていない
- 消せなかったときは結果の画面 (削除の結果・削除できなかった・実行の結果) に黄色の 1 行を出す (glogx には warn のログが無いので、画面に出す)

### 残る窓 (直さない)

- 別の glogx のプロセスの書き込みは防がない (世代はプロセスの中だけ)。例: 別のペインの glogx の起動トーストが既読時刻を
  書き戻す (`markDoctorNotified` の load → save) と、空にしたキャッシュへ削除前のエントリが戻りうる。レビューでも再現はしていない
  (confidence low)。再提起するなら、2 つのプロセスでこの順になる再現手順を添える
- 起動トーストのキャッシュはエントリを全部空にするので、削除しなかった大きなエントリと「診断できず」の件数の引き継ぎ
  (`doctorCacheFromReport` の carry-forward、`doctorCarryTTL` の 24 時間) も、次に完走するまで消える。削除の後に途中で
  中断した走査だけでは戻らない。削除した ID だけを外す形は、コマンドの実行 (brew / Docker) が消すエントリを名指せないので採らない。
  損は「次の完走までトーストが黙る」だけで、削除前の値を出す誤りより軽い

## 状態 × 読み手

| 状態 | snapshot の復元 | 重いエントリの再利用 | 起動トースト |
|---|---|---|---|
| 下見だけ (DryRun) | 残す | 残す | 残す |
| 削除が走っている間に開き直す | 無い (前で消した) | 無い | 空 (既読時刻は残る) |
| 削除の完了の後、走査し直しの前に閉じる | 無い | 無い | 空 |
| 削除の途中で閉じる (Msg が届かない) | 無い (goroutine の中で消す) | 無い | 空 |
| 削除の後に、削除より前に始めた走査の結果が届く | 書かない (世代が違う) | 無い | 書かない |
| 削除の後に始めた走査が完走する | 書く | 書いた分から | 書く |
| 消せなかった | 残りうる | 残りうる | 残りうる → 結果の画面に黄色の 1 行 |

## 進捗

- [x] `forgetDoctorResults` と `trackMutation` を足し、`startDelete` (本番だけ) と `startCmdRun` から呼ぶ
- [x] 回帰テスト (`doctor_forget_test.go` の 4 本) と変異検証。次の 6 本の変異がどれも想定のテストで red (`mutate-verify`、2026-12-03):
  - `trackMutation` の前の消去を外す / 後の消去を外す → `TestDoctorDeleteForgetsResultsWhenClosedMidDelete`
  - 下見 (DryRun) でも消す → `TestDoctorDeleteForgetsPreviousResults`
  - 起動トーストのキャッシュで既読時刻を残さない → 同上 (他の 2 本も落ちる)
  - `startCmdRun` で消さない → `TestDoctorCmdRunForgetsPreviousResults`
  - 結果の画面に消せなかった行を足さない → `TestDoctorDeleteShowsForgetFailure` (root では権限で落とせないので skip。`skipAllowlist` に足した)
- [x] 敵対的レビュー (opus 3 体、観点: 壊す / 素通り / 回帰、2026-12-03)。全数: 重複を除いて 8 件 → 直した 6 / 記録 2
  - 直した: 遅れて届いた走査が削除前の値を書く (P1、上の世代) / x → y の後のディスクの走査が書く (P1、同じ直し方) /
    実行の結果・削除できなかったの画面の消せなかった行がテストに無い / snapshot だけを消せないときを区別できない
    (`TestDoctorDeleteShowsSnapshotOnlyForgetFailure`) / 再利用の assert が常に成り立っていた (seed に重いエントリを入れ、
    再利用できることを前提として確かめる) / 1153 の repo の tmp/ の読めなかった件数がプロンプトに無い
  - 記録 (直さない): プロセスをまたぐ書き手 / トーストの引き継ぎが消える (どちらも上の「残る窓」)
  - 直した後の変異 7 本がどれも想定のテストで red: `maybeSaveSnapshot` の世代の確認を外す / `saveCache` の確認を外す /
    `trackMutation` で世代を進めない / `start` で世代を控えない (削除の後に始めた走査を書いていない assert で落ちる) /
    repo のプロンプトの件数を外す / snapshot の消去の誤りを捨てる / 実行の結果の画面の行を外す
  - 2 周目 (opus 1 体、直した差分): 2 件 → 2 件とも直した。上の mutex と、skip を helper の中に置いて skipAllowlist に
    helper の名前を載せていた形 (呼ぶテストを足しても ratchet が止めない) を、各テストが skip して allowlist に載る形に戻した。
    壊せなかったもの: `start` を通らずに保存する経路 (無い)、世代を進める位置と消す順、`-race` と `-shuffle=on`
