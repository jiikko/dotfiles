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
- 止めるのは、この hook を呼んだ session が起こした run だけにする (札の `pid` から親を辿り、hook の親の claude の process と同じかで見る)。
  worktree を使わない repo (obaket など) では、別の session の検証の札で自分の編集が数分止まり、その run を `TaskStop` で止める手も無い。他の session の run の木への編集は、止めずにその run を名指しして知らせる
- 札が生きているかは serial-run の生死の確かめ (`queue.go` の probe・ChildPid の照合) を使う。落ちた run の札で編集が止まり続けないように
- deny の文に、走っている run (`serial-run status` と同じ「<cwd> の <コマンド> (<経過>)」) と、取れる手 (終わりを待つ・`TaskStop` で止めてから直す・別の worktree で直す) を書く
- serial-run が無い・札を読めない・git が答えないときは通す (この hook は事後の検出の前に置く網で、最後の網は 1041 の指紋)。通したことは hook のログに残す
- 札を読む口は今の serial-run に無い (`status` は人向けの文)。`serial-run status --json` か、hook が札を直接読む関数を `src/serialrun` に足す

## 検出しないもの (意図的)

- Bash の書き込み (`sed -i`・python・リダイレクト)。`deny-edit-in-main-checkout.sh` と同じく Edit / Write にしか掛からない
- serial-run を通らない検証 (obaket の lint-gates のように、別の repo の道具が自前で走らせるもの。1099 はこの形)
- 同じ木を「計測」する (検証中に別の計測を始める)。この hook は書き込みだけを見る

## 受け入れ条件

- [ ] 走っている run の木の中のファイルへの Edit / Write が deny され、文に run の cwd とコマンドが出る
- [ ] 待っているだけの札・死んだ札・別の worktree・別の repo・`tmp/` の下・他の session の run の木への Edit / Write は通る (他の session の run は知らせる)
- [ ] serial-run が無い・札が壊れている・git が失敗するときは通り、ログに理由が残る
- [ ] 走っている札の判定を外す変異・同じ木の判定を外す変異で、テストが赤になる
- [ ] `verify-execution-not-just-exit-code.md` の該当項に、この hook が止める範囲と止めない範囲を 1 行で書く
