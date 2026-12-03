# 1151 (research): glogx の深い監査 (error-handling・false-green・concurrency・resource-leaks)

起票日: 2026-12-03

## 概要

1148 (全 23 タイプ・844 以降の差分が重点) では浅かったので、観点を 4 つに絞り、src/glogx のテストでない .go を全部本文まで読む。
母集合: 111 ファイル・30,499 行 (起点の commit 3f33c955d)。3 つの束 (root 直下 29 / doctorview と issues 23 / その他 59) × 2 組の観点を、読み取りだけの opus のサブエージェント 1 体ずつ直列で読ませ、直すのは main が行う。

## 結果 (2026-12-03)

読み手は 6 体 (3 束 × 2 組の観点、opus、1 体ずつ直列)。各読み手はファイルごとに「読んだ / 一部 / 未読」と候補の数を返した。
候補は main が実コードで裏を取り、直すものは回帰テストを書いて `mutate-verify` で red を確かめてから commit した。

全数勘定: 候補 30 件 → 直した 14 件 (commit 12 本)・起票 2 件 (1152・1153)・却下 10 件・未確認 4 件。

### 束 A (src/glogx 直下 29 ファイル)

concurrency・resource-leaks (29 ファイル全部を読んだ。候補 4):
- 直した: CI の job 詳細のキャッシュがパネルの位置に結ばれ、再実行・並べ替えで別の job の詳細を出す → 「fix(glogx): CI の job 詳細のキャッシュを、パネルの位置ではなく job そのものに結ぶ」
- 却下: push の後の再取得 (`refetchAfterPush`) が `ciPollGen` を進めない。push で状態が変わるのは tip だけで、tip は awaitCI の間 `settleAwaitCI` が消し直す。他の SHA の古い poll の結果は同じ観測
- 却下: pull の後に届く `detailMsg` / `basisMsg` が世代を持たない。pull で同じ SHA の CI のデータは変わらないので、遅れて届いても正しい
- 却下: `cancelAll` が `filerV` を Close しない。treefiler の監視はポーリング (`treefiler/filer/watch.go`) で、exec に引き継がれる fd を持たない

error-handling・false-green (一部しか読まなかった: browse_anim / browse_view / hint_surfaces / render / zoom はエラーと状態の表示の部分だけ、fullscreen_id は grep だけ。候補 4):
- 直した: ETA の補充取得 (`onBasis`) が失敗したコミットを「Check はありません」で確定させる → 「fix(glogx): ETA の補充取得が失敗したコミットを「Check はありません」で確定させない」
- 直した: 終了の演出中に届いた、取り消した CI の取得の結果を負キャッシュに入れる → 「fix(glogx): 終了の演出中に届いた、取り消した CI の取得の結果を負キャッシュに入れない」
- 直した: C / X の自己更新で CLI を起動できないと失敗の理由が空になる → 「fix(glogx): C / X の自己更新で CLI を起動できないとき、失敗の理由を空にしない」
- 却下: CI の待ちを諦めた後もスピナーが残る。`awaitCI=nil` の後に届く poll の結果が StateNone を当て、`settleAwaitCI` は何もしないので戻る。残るのは最後の取得も失敗したときだけで、そのときは ghErr の警告が出る

### 束 C (internal/doctorview 14 ファイル + issues/ 9 ファイル)

concurrency・resource-leaks (23 ファイル全部。候補 3):
- 起票: 削除の後も削除の前の走査結果が snapshot・キャッシュ・起動時のトーストから戻る → [1152](1152-bug-glogx-doctor-snapshot-survives-delete.md)
- 直した: issue を状態ディレクトリへ移す rename が宛先を上書きしうる (Stat から Rename までの窓) → 「fix(glogx): issue を状態ディレクトリへ移すとき、宛先を上書きしない rename にする」
- 直した: `WaitDoctorCleanup` の doc と待ちの文言が、ctx で止まらない削除 (`os.RemoveAll`) の待ちを言っていない → 「docs(glogx): WaitDoctorCleanup の待ちが削除にも掛かることを doc と待ちの文言に書く」

error-handling・false-green (doctortest だけ一部。候補 6 + 小 1):
- 直した: サービスのタブ行が、診断できない (launchctl の失敗・読めない dir・中断) のに壊れた登録 0 件なら「0」を出す。直した commit は「fix(glogx): doctor のサービスのタブ行と、brew の無い snapshot の復元で「問題なし」に見せない」。
  同じ commit で、snapshot に復元できる brew の結果が無いとゼロ値を「警告 0 件」と出す件も直した。直す途中で、復元した画面が取り直した brew を受けて snapshot を新しい時刻で書き直す経路が見えたので、それも塞いだ
- 直した: brew の非推奨の警告で、読めない名前を落とした件数が後ろの marker の 0 件で上書きされる → 「fix(glogx): brew の非推奨の警告で、読めない名前を落とした件数が後ろの marker で 0 に戻らないようにする」
- 起票: 一時領域のタブが読めなかった項目 (`Unreadable`) と数えなかった $TMPDIR を ✅ ok に畳む → [1153](1153-bug-glogx-doctor-tmp-tab-hides-uncounted.md)
- 却下: HOME が取れないとサービスの走査対象が空になる。見出しに「(0 件を走査)」と出るので、0 件が走査の結果でないことは画面から読める。HOME が空の起動は稀
- 未確認: 削除の実行記録 (`y` でコピーする log) から、`OnCommand` の送り (`select default`、容量 16) が溢れたコマンドの記録を落としうる。確かめ方: fake の Run を即 err にして `cli:` の Item を 50 件渡し、log の `$ ` の行が 50 本あるか
- 未確認 (小): ディスクのタブ行は解放できる量の合計だけで、走査に失敗したエントリがあっても印が付かない。中の行には ❓ が出る

### 束 D (internal の他・cmd・tools・gorules 59 ファイル)

concurrency・resource-leaks (一部: gitlog.go は並行の部分と grep、issues_view.go は非同期の範囲、status_view.go は描画を除く。テスト用の部品・tools・gorules は未読。候補 3):
- 直した: status viewer で、stage / discard / pull の後の読み込みが、走っていた poll の読み込みに取りこぼされ、変える前の一覧が当たる (discard の同期の取り直しも上書きされる)。2 件は同じ根 → 「fix(glogx): status viewer で、木を変える前に始まった読み込みの結果を当てずに読み直す」
- 未確認: pull の `Reset` の前に始まった diff の取得のエラーが、開き直した同じ SHA の diff overlay を閉じる。窓が狭く、もう一度開けば直る
- 却下: `usage_overlay` の `inFlight` が残って取得が止まる。捨てる場所は終了の経路 (`quitWith`) だけで、閉じる演出から戻る経路は無い
- 却下: status viewer の root が空のまま discard へ進む。`askDiscard` が root "" を断る
- 却下: issues viewer の `markNext` の確認中の古い *Issue。`MoveToSubdir` が実行の時点で Lstat と rename で確かめ直す

error-handling・false-green (issues_view.go・status_view.go は全部。候補 4 + 取り下げ 2):
- 直した: status viewer の全画面 diff が、開いている間に同じファイルの XY が変わると閉じるまで「(diff はありません)」になる → 「fix(glogx): status viewer の全画面 diff を、開いている間に XY が変わった同じファイルへ張り直す」
  (ファイルが丸ごと stage されて Unstaged から消えた変種は、そのファイルに unstaged の diff が無いのは事実なので却下)
- 直した: issues viewer で、移動と同時に中身も変わった issue の本文が移動前のまま残る → 「fix(glogx): issues viewer で、移動と同時に中身も変わった issue の本文を移動先から読み直す」
- 直した: CI の job 詳細の取得に失敗しても popup が開いたまま「(詳細なし)」を出す → 「fix(glogx): CI の job 詳細の取得に失敗したら popup を閉じる」
- 未確認 (低): issues の一括移動が途中で失敗すると、移動済みの件数を出さない。一覧の走査し直しで実際の状態は見える
- 却下 (読み手が取り下げ): usage で codex だけ失敗すると古い codex の枠が出る。`usage.Snapshot.With` の doc が「codex の失敗は付加情報の欠けとして黙る」と決めている
- 却下 (読み手が取り下げ): job 詳細の取得の成功が CI の一括取得の失敗の警告を消す。ghErr の「成功で下ろす」の契約どおりで、一覧の「?」は残る

### 攻めたが見つからなかった範囲

fswatch の札と世代・linecache の札・CleanupLatch・gitexec と extcmd の Wait / WaitDelay・filer と lan の channel・ratelimit のキャッシュのキー・ScreenMemory・
issues/ の move と banner の部分失敗の戻し・doctor の brew / docker / ssd の Unavailable・doctor の削除の失敗の報告 (`HistoryError`)。

### 監査の外で直したもの

- `DoctorRescan` の定数のコメントが「open() で起こす」と書いていた (実装は `Rescan()`)。1152 の反証レビューが見つけた → 「docs(glogx): DoctorRescan の説明を、browseModel が呼ぶ Rescan() に合わせる」

## 残り

- 1152・1153 (起票済み)。未確認の 4 件は上に確かめ方を添えた。この issue の残課題は無いので done へ送る
