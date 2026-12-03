# 1146 (feat): bin/land が、push する木を最後に通った検査が見ていたかを確かめる

起票日: 2026-12-03

## 概要

retro で 5 回破られた「最後の編集の後に CI と同じ検査を回す」(と、検査の rc を見ずに push した 2 回) を道具に移す (1136 の調べ)。

## 背景 (1136 の調べ)

`verify-execution-not-just-exit-code.md` の「最後の編集の後に、変更したファイルを実際に検査する gate (CI と同じ lint・テスト) を回す」は、
番号 700 以上の retro で 5 回破られた (786・822・846・872・1004)。同じ形で、検査の rc を見ずに push した retro が 2 本ある (908・947)。どれも、検査を回していないか、回した後に編集・rebase した木を push し、master の CI を赤くした。

- 786: go.mod に replace を足して `make test-lint` を回さずに push
- 822: コメントだけの変更で `make test-lint` を回さず、PACKAGES.md が古いまま push
- 846: 新しい package の doc が無く `test-go-packages-index` が赤のまま push
- 872: rebase で他人の変更を取り込んだ後、検査を回し直さずに push
- 1004: module の lint・test だけを回し、root の `test-lint` を回さずに push
- 908・947: lint を回したが、その rc を見ずに push (`make lint > log; …; git push`)

push の入口は今は `bin/land` に寄っている (1133)。`bin/land` は push の前に検査を回すかを呼んだ側の `--check` に任せていて、何も渡さなければ検査なしで push する。
回した検査がどの木を見ていたかは、どこにも残らない。

## 対応方針

`bin/land` が push する前に、「自分の commit の木を、最後に通った検査が見ていたか」を確かめる。

- **記録する木**: 検査が緑で終わったとき、その run が見た作業ツリー全体の木 (tracked と untracked を、指紋と同じく `tmp/` と ignored を除いて、一時の index に書いた `git write-tree`) を、
  git の common dir の下の 1 か所に追記する (worktree をまたいで読めるように。どの worktree で・どの target で回したかも書く)。待ちの前後で指紋が変わった run は記録しない。
  memory の手順 (root の `make test` を緑にしてから commit する) では、検査の時点の木は未 commit だが、その後に全部を commit すれば `HEAD^{tree}` と同じ木になる
- **記録する検査**: root の `make test` と、memory が許す代わりの組 (module の lint / test に加えて `make test-lint test-unused-excluding-tests`) の両方。
  代わりの組は複数の target なので、全部が同じ木で緑になったときだけ記録する
- **照合する木**: rebase の前の自分の `HEAD^{tree}`。rebase で他人の commit を取り込んだら、取り込んだ後の木は記録と比べず、`--check` の扱い (取り込みがあったときだけ回す) に任せる。
  `--check` を渡さずに取り込みがあったときは、取り込んだ commit と自分の commit の組み合わせを誰も検査していないと出す (止めはしない。872 の形はこれで出る)
- **文書だけの例外**: 照合する木と記録の木の差が、文書だけ (memory の例外「README など文書だけ」) なら通す。
  `.md` 全部ではない。`_claude/rules`・`_claude/skills`・`agents` の md は make test の検査 (`test_agents_index.sh`・`test_claude_md_compact_fidelity.sh`・`test_claude_links_complete.sh` など) の対象なので例外に入れない。
  例外のパス (issues/・docs/・README.md など) の一覧は着手時に make test が読む md を数えてから決める
- 記録が無いときは、最後に緑になった木と自分の木の差 (ファイルの一覧) と、回すコマンドを出す
- 検査を回さずに push してよい場面 (検査そのものが壊れていて直すための push など) のために、理由を書かせる引数 (`--untested '<理由>'`) を用意し、理由を land の出力に残す

## 検出しないもの (意図的)

- `bin/land` を通らない push (手で打つ `git push`・取り込みの係)
- 緑だった検査が、CI の検査を全部含んでいるか (CI だけの workflow・paths filter の検査)。CI と手元の差は `use-ci-log-for-ci-inspection.md` の範囲
- 記録を書き換える・別の木の記録を写すような意図的な迂回

## 未決 (実装の前にユーザーに聞く)

- 記録が無いとき、push の前で止める (rc=1。worktree は残る) か、知らせるだけにするか
  - 止める: 7 回のどれも、検査を回していないか rc を見ていないので、赤い出力そのものが無い。知らせる文が出ても、読み飛ばす同じ形が残る
  - 知らせるだけ: memory `ci-cost-push-trigger-only.md` と 1134 は「CI の赤で作業や Stop を止める仕組みは作らず知らせるだけ」と書いている。文面は CI の話だが、「作業を止めない」の趣旨は手元の確かめにも当てはまりうる
  - どちらにするかはユーザーが決める

## 受け入れ条件

- [ ] 緑の `make test` の後に全部を commit して land すると通る (未 commit の木で記録しても、commit した木と照合して一致する)
- [ ] memory の代わりの組 (module の lint / test + `make test-lint test-unused-excluding-tests`) が全部緑の木でも通る
- [ ] README・issues/ だけを足して land しても通る。`_claude/rules` の md を変えたら通らない
- [ ] 検査の後に .go / .sh を 1 行変えて land すると、差のファイルが出る (止めるか知らせるかは未決の答えに従う)
- [ ] 赤だった検査・指紋が変わった run の木は記録されない
- [ ] rebase で取り込みがあり `--check` が無いとき、組み合わせが未検査だと出る
- [ ] `--untested '<理由>'` で通り、理由が出力に残る
- [ ] 記録の照合・文書だけの例外の判定を外す変異で、テストが赤になる
- [ ] `bin/land --help` と `.claude/rules/worktree-per-session.md` の land の行に、この確かめを書く
