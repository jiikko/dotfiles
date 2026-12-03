# 1146 (feat): bin/land が、push する木を最後に通った検査が見ていたかを確かめる

起票日: 2026-12-03

## 概要

retro で 7 回破られた「最後の編集の後に CI と同じ検査を回す」を道具に移す (1136 の調べ)。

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

`bin/land` が push する前に、「push する木を、最後に通った `make test` が見ていたか」を確かめる。

- root の `make test` が緑で終わったとき、その run が見た木 (待ちの前後で指紋が同じで、作業ツリーに未 commit の変更が無いときの `git rev-parse HEAD^{tree}`) を
  git の common dir の下の 1 か所に追記する (worktree をまたいで読めるように。どの worktree で回したかも書く)。未 commit の変更があった run は記録しない
- `bin/land` は rebase の後、push する `HEAD^{tree}` が記録にあるかを見る。無ければ、記録にある木のうち push する木との差が md だけのものがあるかを見る
  (md だけの変更は `make test` を回さない運用。memory「make lint/test before commit」)。どちらも無ければ push の前で止める (rc=1。worktree は残る)
- 止めたときは、最後に緑になった木と push する木の差 (ファイルの一覧) と、回すコマンドを出す
- 検査を回さずに push してよい場面 (検査そのものが壊れていて直すための push 等) のために、理由を書かせる引数 (`--untested '<理由>'`) を用意する。理由は land の出力と commit の push の記録に残す
- rebase で他人の commit を取り込んだときは、今の `--check` の扱い (取り込みがあったときだけ回す) をそのまま使い、取り込みの後の木を記録と比べない
  (取り込んだ commit は他人が検査済み。2 つの組み合わせの検査は `--check` の役目)

## 検出しないもの (意図的)

- `bin/land` を通らない push (手で打つ `git push`・取り込みの係)
- 緑だった `make test` が、CI の検査を全部含んでいるか (CI だけの workflow・paths filter の検査)。CI と手元の差は `use-ci-log-for-ci-inspection.md` の範囲
- 記録を書き換える・別の木の記録を写すような意図的な迂回

## 未決 (実装の前に決める)

- 止める (rc=1) か知らせるだけか。推奨は止める: 7 回のどれも、知らせる文が出ていたら止まったかを確かめられず (検査を回していない場面では、検査の赤も出ていない)、
  知らせるだけでは「回していない」を見落とす同じ形が残る。ただし memory「CI の赤で止める仕組みは作らず知らせるだけ」は CI の話で、手元の push の前の確かめとは別と読んでいる。ユーザーに確かめる

## 受け入れ条件

- [ ] 緑の `make test` の後に何も変えずに land すると通る。md だけを足して land しても通る
- [ ] `make test` の後に .go / .sh を 1 行変えて land すると、push の前に止まり、差のファイルが出る
- [ ] `make test` が赤だった木・未 commit の変更があった run の木では通らない
- [ ] `--untested '<理由>'` で通り、理由が出力に残る
- [ ] 記録の判定・md だけの例外の判定を外す変異で、テストが赤になる
- [ ] `bin/land --help` と `.claude/rules/worktree-per-session.md` の land の行に、この確かめを書く
