# 1157 (test): serialrun の外部コマンドの起動口に WaitDelay と起動口の検査が無い

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-04〜）

起票日: 2026-12-04

## 概要

`src/serialrun` は subproc を import している (`scripts/go_module_consumers.sh subproc` の「本番コードで import」に載る) のに、外部コマンドを `os/exec` で直接起こす 3 か所のどれも `WaitDelay` を張らず、
起動口の検査 (`subproc/boundarycheck` を呼ぶ `exec_boundary_test.go`) も持たない。同じく subproc を使う module のうち、境界検査を持たないのは serialrun と slack-bbs だけで、
slack-bbs は非テストの .go に `exec.Command` が 0 件 (2026-12-04 に `git grep` で数えた)。

## 詳細

起動口 (2026-12-04 の origin/master):

| 場所 | 起こすもの | 出力の受け方 | 上限 |
|---|---|---|---|
| `src/serialrun/proc.go` `psFieldEnv` | `ps -o <field>= -p <pid>` | `cmd.Output()` (パイプ) | `psTimeout` (2 秒) の context |
| `src/serialrun/scope.go` `gitOutput` | `git -C <dir> ...` | `cmd.Output()` (パイプ) | `gitTimeout` (2 秒) の context |
| `src/serialrun/main.go` `runChild` | 利用者のコマンド (serial-run が直列にする本体) | 端末を直結 (`os.Stdin` / `os.Stdout` / `os.Stderr`) | なし (シグナルと猶予で止める) |

- `WaitDelay` が無いと、context の上限で子を kill しても、孫がパイプを握っていれば `Output()` の Wait が孫の終了まで戻らない (boundarycheck の冒頭の脅威モデルと同じ形)。
  ps と `git rev-parse` 系が実際に孫を残す経路は**未確認**で、今これで止まった記録も見つけていない (`gitOutput` は `subproc.GitArgs` を通すので `-c core.fsmonitor=false` が付く。`src/subproc/subproc.go` の `gitHarden`)。
  issue 1145 の「採らなかったもの」は `gitOutput` の WaitDelay を、孫が stdout を握る形が見つかっていないことを理由に見送った。この issue はその判断を覆すものではなく、
  理由が別 (今の起動口の危険ではなく、新しい起動口を足したときの張り忘れを機械で止める) なので取り上げ直す
- `runChild` はパイプを使わないので `WaitDelay` は要らない形 (boundarycheck の注記 `MarkerNoWaitDelay` の対象)。同じグループに置く・fd を渡さない、の 🚨 コメントがあり、
  `subproc.CommandContext` へ寄せるときはそれを崩さないこと

## 対応方針

- `psFieldEnv` は `subproc.CommandContext` (WaitDelay を張る。`src/subproc/subproc_test.go` の `TestCommandContextSetsWaitDelay` が固定) へ、
  `gitOutput` は `subproc.GitCommand(ctx, "-C", dir, args...)` へ寄せる。保つもの: `gitOutput` が組み立てる `cmd.Env` (`subproc.IsGitLocationEnv` の変数を外す)・
  `psFieldEnv` の `LC_ALL=C` / `TZ=UTC`・`psBin()` の差し替え口 (テストの `SERIAL_RUN_TEST_PS`)
- `runChild` は 2 案: (a) `subproc.Command` へ寄せる (doc が前景で端末に直結する起動を用途に挙げる。注記が要らない)。
  `exec.ErrDot` を握りつぶす `cmd.Err = nil` は保つ。(b) `exec.Command(` と同じ行に `MarkerNoWaitDelay` の注記と理由を書く (`hasExemption` は同じ行しか見ない)。
  3 か所とも寄せると、段 A (WaitDelay の代入を消す退行) が見る箇所が 0 件になる。main.go は `exec.LookPath`・`exec.ErrDot` のために os/exec を import し続けるので `NoOsExec` にはできず、
  Cmd を作るファイルを `Allow` で縛る段 B が残る
- `src/serialrun/exec_boundary_test.go` を足し、`boundarycheck.Run` に `Allow` (Cmd を作るファイル) を渡す
- 変異: `exec_boundary_test.go` を足した後に、`gitOutput` を `exec.CommandContext` 直呼びに戻すと赤になることを確かめる

## 関連ファイル

- `src/serialrun/proc.go`・`src/serialrun/scope.go`・`src/serialrun/main.go`
- `src/subproc/boundarycheck/boundarycheck.go` (検査の本体と脅威モデル)・`src/tmpclean/exec_boundary_test.go` (呼び方の例)

## 進捗

- [x] psFieldEnv を `subproc.CommandContext`、gitOutput を `subproc.GitCommand` へ寄せた (commit「test(serialrun): 外部コマンドの起動口を subproc に寄せ、起動口の検査を足す (issue 1157)」)
- [x] runChild は案 (a) の `subproc.Command` へ寄せた (注記は要らない。`cmd.Err = nil` の ErrDot の扱いは残した)。Cmd を自分で作るファイルが 0 件になったので `Allow` は空
- [x] `src/serialrun/exec_boundary_test.go`。変異 (mutate-verify-list) で 3 か所をそれぞれ元の exec 直呼びに戻し、3 本とも `TestExecBoundary` が赤になった
- 検査: `make -C src/serialrun test` (`go test -race`) 緑
- 敵対レビュー (opus 1 体): P1・P2 なし。壊せなかった観点: runChild の WaitDelay (stdio が全部 `*os.File` で pipe の goroutine が無く、ctx も無いので Wait は前と同じ)・
  psFieldEnv (打ち切りで ErrWaitDelay になっても known=false で「居ない」の判定は変わらない)・gitOutput (引数の順と Env は同じ)・検査の素通り (go list と件数を突き合わせる)
- 範囲の外 (レビューの P3): serial-run は `proctree.Target.Stop` を通じて `src/proctree/tree.go` の `listProcs` で `ps -Ao` を WaitDelay なしで起こす。
  proctree は別の module で、serialrun の検査の根の外 (boundarycheck の脅威モデル (e))。`ps -Ao` は孫を残さないので、今止まる経路は無い。
  ほかに Allow が空で下限が 0 のため、字句の検出が壊れても serialrun の検査は緑のまま (字句の走査は boundarycheck 自身のテストが守る)

## 反証レビュー (2026-12-04、opus 1 体)

P1 なし。採ったもの: issue 1145 の見送りとの関係を書く (P2)・`gitOutput` は `exec.ErrDot` を扱っていない (扱うのは `runChild` と `execDirect`。P2)・
`subproc.GitCommand` / `subproc.Command` の案 (P3)。反証できなかった主張: 起動口 3 か所と上限・境界検査を持たないのが serialrun と slack-bbs だけ・CI (`src_serialrun.yml`) で走ること。
