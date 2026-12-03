# 1152 (bug): glogx の doctor で削除した後も、削除前の走査結果が snapshot から戻る

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-03〜）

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

## 対応方針 (未決)

- 削除を実行した時点で snapshot を捨て、disk のキャッシュ (`doctor-disk.json`) から消したエントリの値を外す (または、
  消したエントリを再利用・引き継ぎの対象から外す印を残す) のが素直。snapshot・`doctorReuseFrom`・`doctorCacheFromReport` の引き継ぎ・
  起動時のトーストの 4 つが同じ値を持つので、どこで捨てるかを決めてから直す
- 削除が途中で失敗・中断したとき (一部だけ消えた) も同じ扱いにするかを決める

## 関連ファイル

- `src/glogx/internal/doctorview/doctor_view.go` (`start` / `maybeSaveSnapshot`)
- `src/glogx/internal/doctorview/doctor_cache.go` (`loadDoctorSnapshot` / `doctorReuseFrom` / `doctorCacheFromReport`)
- `src/glogx/internal/doctorview/doctor_delete.go` (`receiveDelete` / `handleDeleteKey`)

## 進捗

- [ ] 捨てる場所を決める
- [ ] 削除の後に閉じて開き直すテスト (削除の前の行が出ないこと) を書いて red を見る
