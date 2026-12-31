# 1188 (bug): restartable の停止の「結果不明」コードの残り (子の異常終了が rc 0 に畳まれる・停止コマンドの子孫・テストの穴)

起票日: 2026-12-17

## 概要

`--stop-cmd-indeterminate-code` と `restartable-run --version` (75eb184ed〜287c879dd の 6 commit。dropbox-multi-video-player-electron の GH issue #121 のため) を
codex で敵対的にレビューした (検出 1 周 + 反証 5 周。最後の周は使い捨ての worktree で実験)。確定したが、この変更では直さなかった項目を残す。
指定しない呼び出し (obaket・vlc-multi-video-player の開発ループ) に関わるのは 2 と 5 だけで、どちらも前から同じ。

## 項目

1. **P2 (636 の決定の見直しの提案): 結果不明のコードで子の終了を待つ間に、子が異常終了すると runner が rc 0 で終わる**
   - 発火条件: `--stop-cmd-indeterminate-code 4` で再起動を要求し、停止コマンドが 4 を返す。待っている間に、監督中の子が rc 7 で終わる
   - 経路: `actor.go` の `stopDoneEvent` で、停止コマンドが失敗し `childResult` がある → `model.go` の `StopCommandFailEvent` の `ChildExited` → `finishStopping` が `ExitCode = 0` で `Exiting` にする
   - この経路は issue 636 の「採らなかった指摘」で、採らないと決めてある (停止を頼んでいる最中の終了は、子の rc が停止の結果か自滅かを区別できない)。
     `TestStopCommandFailureAfterChildExitExitsAndFailsRestart` が rc 0 を意図して固定している
   - 見直す理由: コード 4 の待ちは、アプリが終了の要求を受けたこと自体は分からないまま、同じ子の終わり方を見て判定するためのもの。そこで子が rc≠0 で終わったなら、
     少なくとも「正常に止まった」ではないことは分かっている。今回の変更で、この経路に入る場合が増えた (R6 の実験で、headless の actor で停止のコード 4 と子の rc 7 から `retCode=0`)
   - 見直すなら、636 の決定と上のテストをどう変えるか (コード 4 の場合だけ子の rc を `finishStopping` に渡すか) を決めてから実装する。決めないまま子の rc を渡すと、636 の決定とテストの両方に反する
2. **P3: 停止コマンドが子プロセスを残して終わると、その子孫が残ったまま次の起動へ進む**
   - コード 4 を受けた後に子が正常に終わった場合と、期限が来たときに停止コマンドの本体 (leader) が既に終わっていた場合の 2 つで、停止コマンドのプロセスグループが残った (R6 の実験)
   - 停止コマンドが rc 0 で終わる今までの経路も、停止コマンドの子孫を片付けない。issue 586・636 の「自然終了で子孫を消さない」方針は監督中の子の子孫についてのもので、停止コマンドの子孫はその対象の外。dropbox-multi-video-player-electron の停止コマンド (`bin/app-cdp quit`) は node 1 本で子孫を作らないので、今の利用者では起きない
3. **P3: 大文字と小文字だけが違う `--version` が、同じ置き場を共有する**
   - 大文字小文字を区別しない APFS で `v1.2.3-RC.1` と `v1.2.3-rc.1` を並行で入れると、要求と違うバージョンが起動した (R6 の実験。偽の go を使った)
   - そういう 2 つの tag が実在するかは確かめていない
4. **P3: `--version` を付けない呼び出しで、実行ファイルの置き場がディレクトリに壊れていると、終了コードが 126 から 1 に変わる**
   - 今は `-f` を見るので、壊れた置き場を入れ直そうとし、go の有無に関わらず rc 1 で止まる (ディレクトリの置き場へは入れられない)。壊れた置き場でしか起きない
   - どちらの終了コードを望むか (126 / 1) は決めていない。項目 5 の `restartable-run` のテストは、決めた方を固定する
5. **P3: テストの穴 (実装をわざと壊しても、テストが落ちない)**
   - `main.go` の `runCommand` で `Config.StopCommandIndeterminateCode` への代入を消しても、`TestStopIndeterminateCodeRequiresExplicitValidStopCommand` は緑 (不正値の拒否だけを見ている)
   - `restartable-run` の、`--version` を付けないときの `-f "$restartable_bin"` を外しても、`tests/devtool/test_restartable_run.sh` は緑
   - R6 が「落ちない」と報告した `process_unix.go` の `reapedAt` の記録は、外して `mutate-verify` で確かめると、本物のプロセスを起こす `TestStopCommandIndeterminateRequiresCleanExitOfSupervisedChild` の `clean_exit` が赤になった (R6 は sandbox で Unix socket を作れず、この結合テストを回せていなかった)。穴ではないので項目から外した

## 採らなかった指摘

- **結果不明の待ちの間に Esc を押しても再起動が取り消されない**: Esc で取り消せるのは、停止が受理された後 (`StopAccepted`) だけという約束 (`model.go` の `Stopping` の分岐)。
  停止コマンドが走っている間の Esc は前から無視し、画面の案内も「Ctrl-C で強制終了」だけ。コード 4 の待ちはこの間に入るので、約束と食い違わない。
  変わるのは、Esc を無視する時間が最大で `--stop-cmd-timeout` (5 秒) まで延びること。この間の取り消しが要るという場面が出たら再評価する
- **ホストと違う `GOARCH` で固定したバージョンを入れられない**: `GOBIN` を付けた cross compile の `go install` を go 自身が拒む。`--version` を付けない今までの経路も `GOBIN` を付けるので、前から同じ

## 進捗

2027-01-01

- [x] 1. 保留コードを受けて正常終了を確認できず、子が異常終了していた場合に子の終了コードを返す。通常の拒否は issue 636 の扱いを維持する。子が 7 で終了する例で修正前は 0、修正後は 7 を確認した。
- [x] 2. 停止コマンドのグループに残る子孫を TERM と猶予後の KILL で片付ける。通常成功、拒否、保留中の正常終了・異常終了・期限切れを検査する。強制終了時に親を回収済みのグループも片付けるテストにはビルドの子孫を使う。
- [x] 3. キャッシュのパスだけ大文字の直前に ! を付ける。タグの指定と Go module の照合は元の文字列を使う。
- [x] 4. 指定の有無にかかわらず、実行ファイルの場所がディレクトリなら go を起動せず rc 1 で止める。
- [x] 5. 有効な引数を渡したときの runner.Config と、バージョン指定なしで壊れた保存先を使う場合を回帰テストに追加した。

Go の build、vet、全パッケージの race テストを通した。停止・強制終了・制御接続の切断のテストはさらに 3 回ずつ通した。切断テストは TERM を受け取る準備ができてから再起動を要求するようにした。
