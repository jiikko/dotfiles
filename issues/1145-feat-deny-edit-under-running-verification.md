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
- 札の cwd が toplevel より下なら、その下だけを止める (`cd src/foo && go test` で issues/ まで止めない。`tmp/` の下で起こした使い捨ての実験の run も外の木を止めない)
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

## 実装の敵対的レビュー (opus 2 体を直列。観点: 止めすぎ・壊れ方 / 素通り・false green)

採ったもの (直してテストと変異で押さえた):
- probe の重なり (P2): probe は読むだけでも札に LOCK_EX を取るので、並列の Edit・他の session の Edit の probe と重なると、TaskStop した後の死んだ札・孤児の札が「生きた自分の run」に見えて deny する
  (`queue.go` の `stateOfMode` の `!dead` → `os.Open` 成功 → `stateAlive`)。生きて見えた札は持ち主の pid (`kill -0`) で確かめ直し、居なければ子の有無で孤児か死んだ札に戻す
- deny の文の「pid を kill」(P2): 同じ session の id を持つ subagent の run の pid を兄弟の agent が kill しうる。「自分の Bash で起こした run なら TaskStop」「別の agent の run の pid は kill しない」に直した
- 本番の列 (repo ごと) を拾う経路がテストに無い (P2): Go のテストは machine の列だけだった。shell のテストを repo ごとの列で回すようにした (変異「default の列だけを見る」で red)
- パスを文字列で比べる (P3。2 体とも): 大小違いの cwd・NFD/NFC で cwd の下・tmp/ の判定が外れる。祖先を上って (dev, ino) で比べる `relUnder` に寄せ、`covers` の `realPath(cwd)` (外しても緑だった) も要らなくなった
- check-ignore が `:x.md` を pathspec の magic として x.md と読む (P3): `./` を付けて渡す。`--literal-pathspecs` は check-ignore が受け付けず rc 128 になる (git 2.55.0 で実測) ので採らない
- 環境の値への fallback を戻しても緑・MultiEdit の欄を消しても緑 (P3): テストを足した
- hook.log の「札を開けない」は ps の失敗 (`orphanChild` の stateUnknown) でも出る (P3): 文言を直した

採らなかったもの (理由):
- 札の session が空のときに hook.log へ 1 行残す (P2): 人の端末の `make test` が走っている間、Edit のたびに 1 行増える。Claude Code が Bash へ session id を渡さなくなる退行は、land の後の確認 (本体の hook で止まるのを見る) と README の「検出しないもの」で受ける
- `[id]` のような glob の字を含むパスを check-ignore が文字クラスとして読む (P3): 再現しなかった。文字クラスなら当たる規則 (`app/i/`) を置いても、追跡済み・未追跡の `app/[id]/page.tsx` はどちらも ignore と読まれなかった (git 2.55.0)
- TaskStop の後も最大 30 秒 (`intGrace`) deny が続く (P3): 子が自分で終わるまでの間で、その間も run の結果は書き換えで無効になる
- Claude の Bash から起こした tmux サーバの global な環境に session id が残り、人のペインの run が自分の run と読まれる (P3。推測): 人がペインで打つ claude は自分の id で上書きする。素のシェルの run だけが当たり、その run は pid の kill で止められる
- `/clear` の後に Bash の環境の id と hook の入力の id がずれるか (P3。未実測): ずれたら知らせるだけになる (止め漏れの側)。ずれを見つけたら札の session の取り方を見直す
- `gitOutput` に WaitDelay が無い (P3): `core.fsmonitor=false` を付けており、孫が stdout を握る形が見つかっていない
- symlink 越しに hook を起動すると root が `$HOME` になって無効になる (P3): settings は実体のパスを指す。`serial-run-wrap.sh` と同じ書き方
- `run_start` の書き込みに失敗した run は終わるまで通る (P3): ディスクフル・EIO のときだけで、最後の網 (指紋・rc=9) が残る
- 自分の run と他の run が同じ木で重なる組のテスト (P3): `-l` の列と repo の列が重なるときだけ。deny の文の並びの変異は見た目の退行で、判定は変わらない

## 直した差分への敵対的レビュー (2 周目。opus 1 体。P1・P2 なし)

採ったもの:
- P3-1 (直した差分が入れた退行): `covers` から `realPath(cwd)` を外したため、札の cwd に repo の中の dir の symlink が挟まると、cwd を check-ignore に掛けたときに
  「beyond a symbolic link」(rc 128) で fail-open になり、hook.log にも残らなかった。cwd を check-ignore に掛ける分岐 (「cwd 自身が指紋の外の run は数えない」) ごと外した:
  cwd の下だけに絞った後は、cwd が tmp/ や ignore された dir の下なら書く先も指紋の外として先に通るので、残る効き目は「ignore された dir の中の追跡済みファイル」だけで、それは止める方が正しい。
  cwd と書く先は `relUnder` / `sameFile` が (dev, ino) で比べるので、`realPath(cwd)` も要らない
- P3-2: 持ち主の pid を確かめ直したときの子の判定を、重ならない経路と同じ `orphanChild` (開始時刻の照合) にした
- P3-3: 大小違いの `TMP/` は字面では tmp/ に当たらない。`root/tmp` と (dev, ino) でも比べる (まだ無い tmp/ の最初のファイルは字面で通す)
- P3-4: 大小違いの root・`TMP/`・symlink を挟んだ cwd・tmp/ の下で起こした run のテストを足した
- P3-5: nohup などで切り離した自分の run は TaskStop の対象でないので、deny の文に「上の pid を kill」を戻した (別の agent の run の pid は kill しない、は残す)
- P3-6: shell のテストの repo の `.gitignore` に `!tmp/` を書き、人の global の除外に tmp/ の判定を隠させない

採らなかったもの:
- 持ち主の pid の使い回し (札が残ったまま pid が一周し、かつ probe が重なったときだけ死んだ札が生きて見える): 開始時刻で見分けるには ps を Edit のたびに呼ぶことになる。重なりと一周が揃うときだけで、出ても 1 回の deny で、打ち直せば通る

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

- 実装の敵対的レビューの指摘を直した (上節)。変異は 15 本 (元の 9 本を今のコードに合わせて当て直し + probe の確かめ直し・`relUnder` を文字列の比べに戻す・`./` を外す・環境の値への fallback・MultiEdit の欄・default の列だけを見る)。
  `relUnder` を文字列の比べに戻す変異は 1 回目に緑だった (テストの子が親の PWD を継ぎ、札の cwd が getcwd の綴りに戻っていた)。子に PWD を渡して red を確かめた

- 2 周目の指摘を直した (上節)。変異: `TMP/` を (dev, ino) で見るのを外す / `relUnder` を文字列の比べに戻す (symlink を挟んだ cwd のテストでも red) / cwd の下に絞るのを外す / tmp/ の字面の判定を外す (shell のテストで red)

- root の `make test` で `tests/bin/test_go_autobuild_warmup.sh` が赤だった: edit-guard の `--async` の行が `"$src"` を渡していて、検査が行の字面から src dir を解けなかった。
  fix(serial-run): edit-guard の --async の行に src dir を字面で書く。直した後の `make test` の赤は `test-instruction-budget` だけ (別の repo の層が `OTHER_REPO_RESERVE` を 7 字超過。issue 1044。この変更は触れていない) なので、`bin/land --untested` で統合した
- land の後に本体の hook で観測した (2026-12-04): 使い捨ての repo で、このセッションの session id の `serial-run` の run を fifo で止めて Write を打つと deny され、文に run の cwd・コマンド・serial-run の pid が載った。
  run が終わった後の同じ Write は通った

残り: なし
