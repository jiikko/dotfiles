# 1147 (feat): 検査の出力を保存せずに head / tail / grep で削る Bash を hook で知らせる

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-03〜）

起票日: 2026-12-03

## 概要

retro で 4 回破られた「検証コマンドの出力を削って読まない」を機械に移す (1136 の調べ)。

## 背景 (1136 の調べ)

`verify-execution-not-just-exit-code.md` の「検証コマンドの出力を `tail` / `head` / `grep` で削って読まない。ファイルへ落としてから読む」は、
番号 700 以上の retro で 4 回破られた (784・831・845・875。2026-10-14〜10-22)。この hook で捕まるのは、検査のコマンドを直接パイプに通した 831・845・875 の 3 回。784 は保存したログを `grep | head` で読んだ形で、下の「検出しないもの」に入る。どれも、削った出力では赤の原因が見えず、再実行で緑になって原因を失うか、赤を見落として push した。

- 784: `make test` のログを `grep … | head` で読み、`head` が別の行で埋まって go-lint の赤が切れた
- 831: 赤いテストの出力を `| tail -3` で読み、どのテストが落ちたかを失った (13 回回して再現せず、原因は未解明)
- 845: `mutate-verify` の rc=2 の理由を grep で絞って読み、2 回空振りした
- 875: 予算のテストの赤を `| tail -1` で読み、原因を失った

同じ時期の 831 の `make lint 2>&1 | tail -1 && git commit` は `deny-piped-push-then-destroy.sh` が止めるようになった (`&&` で commit / push へ繋ぐ形だけ)。
削って読むだけの形 (後ろに commit / push が無い) は、今は何も止めない。

2026-10-22 の後の retro には、この形で原因を失ったという記録は無い。少ないのは守れているからか、retro に書かれていないだけかは分からない。

## 対応方針

PreToolUse (Bash) の hook で、検査のコマンドの出力を、ファイルへ保存せずに `head` / `tail` / `grep` / `sed -n` へ流す形を見つけたら、deny ではなく知らせる (additionalContext)。

- 検査のコマンドの語彙を新しく書かない。今ある一覧は 2 つで、`deny-piped-push-then-destroy.sh` の `CHECK` (shell。golangci-lint・shellcheck・bats・pytest など) と、serial-run の Go の `isHeavy` (`src/serialrun/hook.go`。重いコマンドを包む判定) で、中身が揃っていない。
  この hook は shell の hook なので `CHECK` を `_claude/hooks/lib/` へ出して共有するのを第一案にする。isHeavy と 1 つにするかは着手時に決める (isHeavy は Go の hook の中にあり、shell から読めない)
- 保存している形 (`… > log 2>&1` の後で別のコマンドとして読む・`| tee <file> |`) は知らせない
- 知らせる文は「`> <tmp の作業 dir>/x.log 2>&1; rc=$?` で保存してから読む」の 1 行と、出力の置き場の規約 (CLAUDE.md「一時ファイルの配置」) を指す
- 字句の判定は `_claude/hooks/lib/git_cmd_detect.sh` と同じく heredoc の本文を落とした文字の上で行う

deny にしない理由: 検査の出力を `grep -c` で数えるだけ・短い出力を `head` で見るだけの正当な使い方がある。止めると、回避の書き方 (変数に入れて echo) を誘う。

## 検出しないもの (意図的)

- 検査のコマンドを変数・関数・別のスクリプトの中から呼ぶ形
- 保存した後のログを読む `grep` / `tail` (これは規範どおり)
- 1089 のように、検査ではないコマンドの出力を `cut` / `head` で切って数える形 (数える側の誤りで、この項の範囲の外)

## 受け入れ条件

- [x] `make test 2>&1 | tail -3`・`go test ./... | grep FAIL` で知らせが出る
- [x] `make test > log 2>&1; rc=$?`・`make test 2>&1 | tee log | tail -3`・`git log | head` では出ない
- [x] 検査の語彙の一覧を `deny-piped-push-then-destroy.sh` と共有していることを、片方だけに語を足す変異で確かめる
- [x] `verify-execution-not-just-exit-code.md` の該当項に、この hook が知らせる範囲を 1 行で書く

## 進捗

- 実装 (commit「feat(hooks): 検査の出力を保存せずに削る Bash を知らせる (1147)」):
  - `_claude/hooks/warn-truncated-verification-output.sh` (PreToolUse(Bash)、additionalContext だけで止めない) を足し、settings.json の deny-piped の次に配線した
  - 検査の語と前置きを `_claude/hooks/lib/check_cmd_vocab.sh` に出し、deny-piped-push-then-destroy.sh もそこから読む (語彙の写しは置かない)。
    共有のついでに `mutate-verify` / `mutate-verify-list` と前置きの `serial-run [-l <名>] [--]` を足した (deny-piped にも効く)
  - 検査の語で始まるが検査でないもの (`go version` / `go env` / `go list` / `make -n` / `npm ls` など) は最初の引数で外す
- テスト `tests/claude/test_warn_truncated_verification_output.sh`: 知らせる 13 件 / 知らせない 14 件、すべて緑
- 変異 (mutate-verify。3 本とも rc=0 で、想定どおりのケースが赤になった):
  1. lib の `CHECK_CMD_WORDS` から `go` を外す → 新しいテストの go の 4 件と、deny-piped のテストの go の 5 件が両方赤 (語彙を共有している証拠。
     一覧を 1 つにしたので、受け入れ条件の「片方だけに足す」変異は作れない。代わりに共有の一覧を変えて両方が動くことを見た)
  2. 検査でないものを外す判定 (NONCHECK) を無効にする → `go version` など 5 件が赤
  3. パイプの先を削る道具に限らず何でも当てる → `tee で保存`・`less`・`jq` の 3 件が赤
- 補足 (取りこぼし): 1136 の調べのとおり 784 の形 (検査でないコマンドの出力を数える) は範囲の外
