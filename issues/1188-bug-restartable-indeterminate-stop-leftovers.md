# 1188 (bug): restartable の停止の「結果不明」コードの残り (子の異常終了が rc 0 に畳まれる・停止コマンドの子孫・テストの穴)

起票日: 2026-12-17

## 概要

`--stop-cmd-indeterminate-code` と `restartable-run --version` (75eb184ed〜287c879dd の 6 commit。dropbox-multi-video-player-electron の GH issue #121 のため) を
codex で敵対的にレビューした (検出 1 周 + 反証 5 周。最後の周は使い捨ての worktree で実験)。確定したが、この変更では直さなかった項目を残す。
指定しない呼び出し (obaket・vlc-multi-video-player の開発ループ) に関わるのは 2 と 5 だけで、どちらも前から同じ。

## 項目

1. **P2: 結果不明のコードで子の終了を待つ間に、子が異常終了すると runner が rc 0 で終わる**
   - 発火条件: `--stop-cmd-indeterminate-code 4` で再起動を要求し、停止コマンドが 4 を返す。待っている間に、監督中の子が rc 7 で終わる
   - 経路: `actor.go` の `stopDoneEvent` で、停止コマンドが失敗し `childResult` がある → `model.go` の `StopCommandFailEvent` の `ChildExited` → `finishStopping` が `ExitCode = 0` で `Exiting` にする
   - 前からの経路: 指定しない呼び出しでも、停止コマンドが rc≠0 で終わる前に子が異常終了すれば同じく rc 0 になる。今回の変更は、子の終了を待つ分だけこの経路に入る場合を増やした
   - R6 の実験 (headless の actor で、停止のコード 4 と子の rc 7) で `retCode=0` を確かめた
   - 直す向き: 子の終了コードを `finishStopping` の終了コードへ渡す (停止の失敗と子の異常終了を、正常の終了と分ける)
2. **P3: 停止コマンドが子プロセスを残して終わると、その子孫が残ったまま次の起動へ進む**
   - コード 4 を受けた後に子が正常に終わった場合と、期限が来たときに停止コマンドの本体 (leader) が既に終わっていた場合の 2 つで、停止コマンドのプロセスグループが残った (R6 の実験)
   - 停止コマンドが rc 0 で終わる今までの経路も、停止コマンドの子孫を片付けない。dropbox-multi-video-player-electron の停止コマンド (`bin/app-cdp quit`) は node 1 本で子孫を作らないので、今の利用者では起きない
3. **P3: 大文字と小文字だけが違う `--version` が、同じ置き場を共有する**
   - 大文字小文字を区別しない APFS で `v1.2.3-RC.1` と `v1.2.3-rc.1` を並行で入れると、要求と違うバージョンが起動した (R6 の実験。偽の go を使った)
   - そういう 2 つの tag が実在するかは確かめていない
4. **P3: `--version` を付けない呼び出しで、実行ファイルの置き場がディレクトリに壊れていると、終了コードが 126 から 1 に変わる**
   - 今は `-f` を見るので、壊れた置き場を入れ直そうとし、go が無ければ rc 1 で止まる。壊れた置き場でしか起きない
5. **P3: テストの穴 (実装をわざと壊しても、テストが落ちない)**
   - `main.go` の `runCommand` で `Config.StopCommandIndeterminateCode` への代入を消しても、`TestStopIndeterminateCodeRequiresExplicitValidStopCommand` は緑 (不正値の拒否だけを見ている)
   - `process_unix.go` の `startProcess` で `reapedAt` を記録しないようにしても、既存のテストは緑 (境界のテストは `reapedAt` を直接置く)
   - `restartable-run` の、`--version` を付けないときの `-f "$restartable_bin"` を外しても、`tests/devtool/test_restartable_run.sh` は緑

## 採らなかった指摘

- **結果不明の待ちの間に Esc を押しても再起動が取り消されない**: Esc で取り消せるのは、停止が受理された後 (`StopAccepted`) だけという約束 (`model.go` の `Stopping` の分岐)。
  停止コマンドが走っている間の Esc は前から無視し、画面の案内も「Ctrl-C で強制終了」だけ。コード 4 の待ちはこの間に入るので、約束と食い違わない。
  変わるのは、Esc を無視する時間が最大で `--stop-cmd-timeout` (5 秒) まで延びること。この間の取り消しが要るという場面が出たら再評価する
- **ホストと違う `GOARCH` で固定したバージョンを入れられない**: `GOBIN` を付けた cross compile の `go install` を go 自身が拒む。`--version` を付けない今までの経路も `GOBIN` を付けるので、前から同じ

## 進捗

- [ ] 1
- [ ] 2
- [ ] 3
- [ ] 4
- [ ] 5
