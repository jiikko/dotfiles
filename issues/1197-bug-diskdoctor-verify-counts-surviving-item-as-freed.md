# 1197 (bug): diskdoctor の削除の後の確かめが、走査し直しに出なかった対象を、実体が残っていても「解放した」と数える

> 🚨 **担当中: M4Pro-MacBook-Pro (glogx)**（2026-12-20〜）

起票日: 2026-12-20

## 概要

diskdoctor (と glogx の doctor 画面) の削除は、実行の後に走査し直して、触った対象が候補に出てこなければ「消えた」と数える
(`src/doctor/disk/delete.go` の `verifyEntry`)。対象の実体が残っていても、走査が別の場所を見るようになっていると候補に出ず、
残った対象の大きさを「解放した」と報告する。issue 1196 の codex-review の r4-1 (確認の後に `~/go` の symlink を付け替えると、
`go clean -modcache` が付け替えた先を消し、同意した方は残るのに解放済みと数える) を、この仕組みの不具合として切り出した。

## 詳細

- `verifyEntry` は `Scan` で 1 行を走査し直し、`itemKey` (cli の ref つきは ref、それ以外はパス) で触った対象と突き合わせる。
  一致した分だけを `AfterSize` と `Remaining` に入れ、`Freed = min(BeforeSize - AfterSize, 触った分の合計)` にする
- 走査し直しに出なかった対象は、実体を見ずに「消えた」になる。glob の展開 (symlink の付け替え)・guard の判定が実行の前と後で変わると、
  実体が残っていても出てこない
- 再現: `TestDeleteVerifyCountsSurvivingItemAsRemaining` (go-modcache の行。`go clean -modcache` の偽の実行の中で `~/go` を A から B へ付け替え、
  B の `pkg/mod` を消す)。A が残ったまま `outcome=deleted`・`freed=16384` (A の大きさ) になった (2026-12-20)
- 付け替えが起きうる窓は、`planDelete` の走査し直し (同意した集合との突き合わせ `cliScopeMismatch`) から、`go` が GOMODCACHE を読むまでの間。
  `Delete` はエントリごとに走査し直し・実行・確かめを並べる (`planDelete` の直後に `execEntry`)。窓の幅は未実測

## 対応方針

- 走査し直しに出なかった対象のうち、走査の時の `(dev, ino)` を持つもの (`ItemOutcome` の `dev` / `ino`) を `Lstat` し、
  同じ実体がまだ在れば「残っている」(`Remaining`) に数える。無い・別の実体に変わったなら、今までどおり消えたと数える。
  `Lstat` が「無い」以外で失敗したら、消えたと言えないので残っている側に数える
- 残っている対象の大きさ (`AfterSize`) は、走査の時の値でなく、今の大きさを測り直して数える (`duSize`)。中身の一部だけが消えた dir を
  走査の時の大きさで数えると、解放した量を少なく報告する。測れなければ走査の時の値で数える (解放した量を多く言わない向き)
- 照合するのは、実行した対象 (結末が deleted・trashed・incomplete) だけ。`unmatchedItem` 由来の対象 (走査し直しで候補に出なかったもの) は
  `(dev, ino)` を持たないが、結末が failed / skipped で実行されない (cli の非 ref は failed が 1 件でもあれば `cliScopeMismatch` で止まる) ので、照合の対象に入らない
- `Remaining` は画面とコピーの記録には出ず、JSON の記録 (履歴) にだけ出る。画面には結末 (incomplete) と理由の文 (何件が残っているか) が出る。この表示の分け方は変えない
- `(dev, ino)` を持たない対象 (simctl のランタイム。走査が simctl の出力から作る) は今までどおり (パスに触らない)
- 規則は rm・ゴミ箱・cli の全部に当てる。rm は名前を変えてから消し、ゴミ箱は移すので、消えていればどちらも元のパスに実体は無い

## 再提起の条件 (採らなかった案)

- **`go clean -modcache` に、同意したパスを GOMODCACHE として固定して渡す** (付け替えられても同意した方を消す): runner
  (`src/doctor/runner` の `Runner`) は環境変数を渡せず、ref の口 (`<id>`) は `validateRef` が識別子の文字だけを通す (パスを通すにはこの検査を緩める)。
  付け替えた先 (B) が消えるのは同じ種類のキャッシュ (`go mod download` で取り直せる) で、誤った報告はこの issue で閉じる。窓の幅は未実測。
  付け替えた先が消えること自体を止めるには、runner に環境変数を渡す口を足す (`Runner` の形を変える) か、`env GOMODCACHE=<パス> go clean -modcache` の形で
  `env` を走らせる (cli で実行してよいコマンドの判断が要る) かのどちらか。再提起するなら、窓の中で付け替えが起きる手順と頻度の実測を添える
- **実行の直前にもう一度走査し直す**: 窓が縮むだけで 0 にならない (sandbox-real-destructive-test-apis の rule)

(反証レビュー 2026-12-20 codex: P2 3 件・P3 1 件。P2 の 1 件目 (残った dir の大きさ) と 3 件目 (窓の幅の根拠) を本文に入れた。2 件目 (`unmatchedItem` が `(dev, ino)` を持たない) は、その対象が実行されないので照合が要らないと判断して対応方針に理由を書いた。P3 (`Remaining` が画面に出ない) は今の表示の仕様として書いた)

## 関連ファイル

- `src/doctor/disk/delete.go` (`verifyEntry`・`planDelete`・`execCLI`・`statIdentity`)
- `src/doctor/disk/delete_test.go`
- issue 1196 (codex-review の r4-1)

## 進捗

- [x] `verifyEntry` で、走査し直しに出なかった対象の実体を確かめる (fix(doctor): 削除の後の確かめで、走査し直しに出なかった対象も実体が残っていれば「残っている」に数える)
- [x] テスト: `TestDeleteVerifyCountsSurvivingItemAsRemaining` (付け替えの再現)・`TestDeleteVerifyMeasuresSurvivingItemNow` (残りは今の大きさ)・
  `TestDeleteVerifyCountsReplacedItemAsGone` (別の実体に変わっていれば消えた)。実体が消えた普通の場合 (rm・ゴミ箱・cli) と `(dev, ino)` の無い simctl の行は、
  disk の既存のテストが緑のまま。`mutate-verify` で 3 本を当て、全部が赤になった (巻き添えで落ちた既存のテストは無い):
  - 実体の照合を止める (`CountsSurvivingItemAsRemaining`・`MeasuresSurvivingItemNow` が赤)
  - 残りの大きさに走査の時の値を使う (`MeasuresSurvivingItemNow` が赤)
  - 別の実体に変わったものも残っていると数える (`CountsReplacedItemAsGone` が赤)
- `(dev, ino)` の無い対象を照合から外す条件には変異を当てていない (テストの simctl の行はパスが実在しないので、外しても結果が変わらない)
