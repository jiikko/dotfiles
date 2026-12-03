# 1152 (bug): glogx の doctor で削除した後も、削除前の走査結果が snapshot から戻る

起票日: 2026-12-03

## 概要

doctor (`D`) で削除した後、削除の前の走査結果 (消したエントリとその大きさ) が戻る。画面では snapshot から最大 5 分、
重いエントリの計測値の再利用で最大 1 時間。起動時のトースト (`doctorStartupToast`) には時間の上限が無いので、次に走査が
完走するまで「X GB 解放できます」が消したエントリの分を含んだまま出続けうる。削除は走査していない行 (`FromSnapshot` / `Reused`) を
受け付けないので、戻った行から誤って消すことはない。1151 の深い監査 (doctorview と issues の並行性の読み手) で見つかった。

## 詳細

起こる順 (経路 1: 削除の結果のパネルを出したまま終了する。いちばん自然に踏む形):

1. doctor で削除し、結果のパネルが出る
2. そのまま glogx を終える (Ctrl-G / popup を閉じる)。結果のパネルの間は `blocking()` (`preparing || running`) が偽なので、
   終了を止めない。`cancelAll` は `doctorOv.Stop()` だけを呼び、パネルの閉じ (`handleDeleteKey` の「どのキーでも閉じる → DoctorRescan」) を
   通らないので、削除の後の走査は始まらない。`close()` も走らず、`doctor-disk.json` は削除の前の完全な結果のまま残る
3. 次の起動で、出したまま終えた画面の記憶 (`RememberScreen`) が doctor を開き直す。`open()` = `start(false)` が削除の前の snapshot を出す。
   起動時のトーストも削除の前の `doctor-disk.json` から作られる

経路 2: 削除の後の走査を待たずに閉じる:

1. doctor を開いて走査が終わる。`maybeSaveSnapshot` (`internal/doctorview/doctor_view.go`) が disk / svc / brew の揃った結果を `doctor-snapshot.json` に書く
2. 行を選んで削除する。結果のパネルを閉じると `DoctorRescan` → `Rescan()` = `start(true)` で走査し直す
3. その走査が終わる前に doctor を閉じる (`close()` は disk の partial を `saveCache` に書くが、snapshot は書かない)
4. 5 分以内に開き直す。`start(false)` が `loadDoctorSnapshot` で手順 1 の snapshot を読み、削除の前の行がそのまま出る

5 分を過ぎても、`start(false)` は `doctorReuseFrom` に同じ snapshot を渡す。走査に 2 秒以上かかったエントリ (`doctorHeavyElapsed`) は
`MeasuredAt` から 1 時間 (`doctorHeavyReuseTTL`) 前回の計測値を引き継ぐので、消したエントリの大きさが削除の前の値で出る。

削除の後の走査が最後まで終われば、新しい snapshot が書かれて上の窓は閉じる。
経路 2 の `close()` は disk の partial を `saveCache` に書くが、`doctorCacheFromReport` の `rep.Partial` の枝は、走査が届かなかったエントリの
前回の値を `carryFresh` (24 時間、`doctorCarryTTL`) で重ねるので、消したエントリの古い大きさはキャッシュ (とトースト) に残る。

snapshot から復元した画面が snapshot を新しい時刻で書き直して窓を延ばす経路は、1151 の修正 (`maybeSaveSnapshot` が復元した画面では書かない) で無くなった。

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

## 関連ファイル

- `src/glogx/internal/doctorview/doctor_view.go` (`start` / `maybeSaveSnapshot`)
- `src/glogx/internal/doctorview/doctor_cache.go` (`loadDoctorSnapshot` / `doctorReuseFrom` / `doctorCacheFromReport`)
- `src/glogx/internal/doctorview/doctor_delete.go` (`receiveDelete` / `handleDeleteKey`)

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
