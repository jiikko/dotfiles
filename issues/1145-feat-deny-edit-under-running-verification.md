# 1145 (feat): 検証が serial-run で走っている作業ツリーのファイルの Edit / Write を hook で止める

> 🚨 **担当中: kojiM3MBP (glogx)**（2026-12-04〜）

起票日: 2026-12-03

## 概要

retro で 6 回破られた「検証が背景で走っている間は同じ対象を編集しない」を機械に移す (1136 の調べ)。

## 背景 (1136 の調べ)

`verify-execution-not-just-exit-code.md` の「検証・計測がバックグラウンドで走っている間は、止めるか終了を見届けるまで同じ対象を編集・計測しない」は、
番号 700 以上の retro で 6 回破られた (1038・1040・1049・1064・1099・1100)。どれも、レビューの結果や指摘が届いたのを見て、背景の検証が終わる前に同じ木を直した形。

既にある守りは事後の検出だけ:
- `make test` は待ちの後と本体の後で作業ツリーの指紋 (`scripts/tree_fingerprint.sh`) を比べ、変わっていたら赤にする (1041。2026-11-06〜)
- `mutate-verify` は元の作業ツリーが run の間に変わったら rc=9 で止まる

どちらも、編集してから「その run は無効」と分かるだけで、run をやり直す分の時間は戻らない。1041 の後も 4 回 (1049・1064・1099・1100) 起きた。

## 対応方針

PreToolUse (Edit / Write / NotebookEdit) の hook で、書く先のファイルが「serial-run の札を持って走っている run」の作業ツリーの中なら deny する。

- 走っている run は serial-run の札 (`src/serialrun/queue.go` の ticket。`cwd`・`cmd`・`pid`・`run_start`) で分かる。待っているだけの札は対象にしない
  (`make test` は待ちの後に指紋を取るので、待っている間の編集は検査に混ざる。止めると、列が長いときに編集できない時間が延びる)
- 同じ木かは、書く先のファイルと札の `cwd` の `git rev-parse --show-toplevel` を比べる (実体で比べる。symlink 越しの `~/.claude/...` は実体の repo で見る)。
  指紋 (`scripts/tree_fingerprint.sh`) が見ないファイル (`tmp/` の下・ignored) への書き込みは止めない (検査に混ざらない。走っている間に報告やログを書くのは正当)
- 止めるのは、この hook を呼んだ session が起こした run だけにする。serial-run が起動時の `CLAUDE_CODE_SESSION_ID` を札の `session` に書き (札の v 4)、hook の入力の `session_id` と比べる
  (着手時にプロセスの親を辿る案から変えた: Bash の環境の値と hook の入力の値は同じで、子の `claude -p` は継いだ値を自分の id で上書きする。2.1.335 で実測)。
  入力に `session_id` が無ければ「他」と扱う (環境の値へは落とさない。継いだ値を拾う経路になる)。subagent・workflow は親と同じ id なので、互いの run で止め合う。
  worktree を使わない repo (obaket など) では、別の session の検証の札で自分の編集が数分止まり、その run を `TaskStop` で止める手も無い。他の session の run の木への編集は、止めずにその run を名指しして知らせる
- 孤児 (持ち主の serial-run が死に、子だけが走っている札) は、自分の session の札でも知らせるだけにする (Bash の task が終わっていて `TaskStop` の対象が無く、開始時刻を確かめられない札は最長 6 時間孤児と読まれる)
- 札の cwd が toplevel より下なら、その下だけを止める。cwd 自身が `tmp/` の下・ignore された dir の run は数えない (`cd src/foo && go test` で issues/ まで止めない。使い捨ての実験の dir の run が外の木を止めない)
- 札が生きているかは serial-run の生死の確かめ (`queue.go` の probe・ChildPid の照合) を使う。落ちた run の札で編集が止まり続けないように
- deny の文に、走っている run (`serial-run status` と同じ「<cwd> の <コマンド> (<経過>)」) と、取れる手 (終わりを待つ・`TaskStop` で止めてから直す・別の worktree で直す) を書く
- serial-run が無い・札を読めない・git が答えないときは通す (この hook は事後の検出の前に置く網で、最後の網は 1041 の指紋)。通したことは hook のログに残す
- 札を読む口は今の serial-run に無い (`status` は人向けの文)。`serial-run edit-guard` (hook の入力を stdin で受け、判断の JSON を返す) を `src/serialrun/edit_guard.go` に足す
- `bin/serial-run` は `edit-guard` だけ古いバイナリで走らせ、ビルドを裏に回す (pull の直後の最初の Edit が go build を待ち、並行する session が各自でビルドするのを避ける)

## 検出しないもの (意図的)

- Bash の書き込み (`sed -i`・python・リダイレクト)。`deny-edit-in-main-checkout.sh` と同じく Edit / Write にしか掛からない
- serial-run を通らない検証 (obaket の lint-gates のように、別の repo の道具が自前で走らせるもの。1099 はこの形)
- 同じ木を「計測」する (検証中に別の計測を始める)。この hook は書き込みだけを見る
- hook (`serial-run-wrap.sh`) が包まず、Makefile も自分で包まない重いコマンド (heredoc・解析できない形で見送った `go test`、`make -C src/x test` など)。札が無いので通る
- 包まれずに走った `mutate-verify` (中の `make test` の札の cwd は使い捨ての worktree で、元の木ではない)。mutate-verify が自分を serial-run で包めば止められるが、devtool の変更になるので別にする
- `make -C <dir> test`・`go -C <dir> test` の札の cwd は shell の cwd で、検証する木と違うことがある
- submodule の中・`.git/` の下 (toplevel が submodule になる / rev-parse が答えない)。親の指紋は変わる
- 列を使えずに札なしで走った run (`runUnqueued`)・v 3 以前の札 (session が無いので知らせるだけ)

## 設計の反証レビュー (opus 2 体を直列。観点: 止めすぎ・壊れ方 / false green と迂回)

採ったもの:
- Edit のたびの同期ビルド (P1) → edit-guard だけ `go_autobuild_exec --async`。札が 1 枚も無ければ git を呼ばずに返す
- 札の session と hook の session の出所 (P2) → 実測で同じ値と確かめ、入力に無いときの環境への fallback を外した (継いだ id で別の claude の run を自分のものと読む経路を消す)
- 孤児・開始時刻を確かめられない札で止まり続ける (P2) → 孤児は知らせるだけ。deny の文に pid と kill の手を出す
- 重いコマンド全部で木の全体を止める (P2) → 札の cwd の下だけ・cwd が指紋の外の run は数えない
- 手で組んだ札だけのテストでは「札に session を書き忘れる」退行が見えない (P1) → 本物のテストバイナリの serial-run で札を出すテストと、shell から本物の `bin/serial-run` で止まるのを見るテストを置いた
- 孤児・死んだ札・tmp の外の ignored・空の session どうしを一致としない、をテストに入れた
- root を文字列で比べる → `os.SameFile`。hook.log に書くのは deny と判定を諦めた理由だけ。deny の文に「Bash で書いても run は無効になる」を出す

採らなかったもの (理由):
- session の中から使える抜け道 (札を外す口・印のファイル): 止まるのは自分の生きた run の木だけで、その run は `TaskStop` か pid の kill で止められる。孤児は知らせるだけにしたので、止まり続ける経路が残っていない
- 他の session の run の知らせを札ごとに 1 回へ間引く: 状態を持つ分だけ複雑になる。知らせは worktree を使わない repo で他の session が検証している間だけ出る。うるさいと分かったら間引く
- mutate-verify の snapshot は `tmp/` を除かない (tmp/ が ignore されていない repo では、hook が通した tmp/ への書き込みで rc=9 になる): 止め漏れの側で、最後の網 (rc=9) は残る
- 同じ id の claude を 2 つ開くと互いに止め合う (`--resume` を 2 つの端末で): 同じ session の run なので rule の上では止めるのが正しい。止められた側は pid の kill で抜けられる
- 死んだ札の probe が Edit のたびに ps を呼ぶ費用: 壊れず、待ち手が来るまでの間だけ

## 受け入れ条件

- [x] 走っている run の木の中のファイルへの Edit / Write が deny され、文に run の cwd とコマンドが出る
- [x] 待っているだけの札・死んだ札・別の worktree・別の repo・`tmp/` の下・他の session の run の木への Edit / Write は通る (他の session の run は知らせる)
- [x] serial-run が無い・札が壊れている・git が失敗するときは通り、ログに理由が残る
- [x] 走っている札の判定を外す変異・同じ木の判定を外す変異で、テストが赤になる
- [x] `verify-execution-not-just-exit-code.md` の該当項に、この hook が止める範囲と止めない範囲を 1 行で書く

## 進捗

- refactor(serialrun): git の呼び出しと hook.log への 1 行の書き込みを関数に切り出す
- feat(serialrun): 検証が走っている作業ツリーへの Write / Edit を止める hook — 札に session (v 4)・`serial-run edit-guard`・hook と settings の配線・Go のテスト 7 本・shell のテスト (本物の `bin/serial-run` で札を出して止まるのを見る)
- 変異 (`mutate-verify-list`、9 本すべて red): 待っている札を数える / toplevel の比べを外す / session の比べを外す / 札に session を書かない (本物の serial-run を通すテストで red) / check-ignore を外す / 孤児を自分の run に数える / cwd の下だけに絞るのを外す / tmp/ の除外を外す / ファイルの symlink を辿らない
  - 1 回目は 3 本が緑だった。toplevel の比べは「repo の dir の中の worktree」(dotfiles の `.claude/worktrees/` の形) でしか効かず、tmp/ の除外は手元の global の gitignore に隠れ、
    dir の symlink は git が cwd で解くので `realPath` はファイルの symlink でしか効かない。この 3 つをテストに足し (git には人の global の設定を読ませない)、9 本とも red を確かめた
- 文書: `verify-execution-not-just-exit-code.md` の該当項・`src/serialrun/README.md` の節・`docs/tools/serial-run.md`・`docs/README.md`

残り: 実装の敵対的レビュー・root の `make test`・land・land の後に本体の hook で止まるのを見る (未着手)
