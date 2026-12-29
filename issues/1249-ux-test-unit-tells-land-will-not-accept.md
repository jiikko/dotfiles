# 1249 (ux): make test-unit は、bin/land が記録を受け付けない差なら、列に並ぶ前にそう知らせる

起票日: 2026-12-30

## 概要

共通の部品 (`Makefile`・`tests/lib/`・`.github/actions/` など) を変えた差では、`make test-unit` が緑でも `bin/land` は通さない。回し終わってから分かる。
[1246](done/1246-retro-lsof-ja-and-outside-files-2026-12-29.md) の 9 から (ユーザーの承認 2026-12-30)。

## 詳細

- 差に共通の部品があると、`scripts/verified_trees.sh` の判定 2.5 はファイルごとの記録では通さず、`make test` の記録を求める
- `make test-unit` は、その差でも最後まで回して緑を出す。画面には「指定しない選び方なら全部に切り替わる差 (共通の部品: …)」と出るが、`bin/land` が受け付けないとは書いていない
- その行は、順番が来るまで出ない。列に並ばせるものが 2 つある
  - Claude の Bash: hook (`_claude/hooks/serial-run-wrap.sh`) が、コマンドを `serial-run -- make test-unit …` に書き換える。**make が始まる前に並ぶ**ので、recipe の中で先に判定しても遅い。`DRY_RUN=1` を付けても包む
  - 人の端末: `Makefile` の `test-unit` が、`scripts/test_unit.sh` を `serial-run` に包んで起こす
- 1246 の作業では 23 分 (うち 14 分は順番待ち) の後に land で断られ、`make test` を回し直した。Claude の Bash から打った形

## 対応方針

- 判定は `PATHS` ではなく、git の差で行う (`scripts/test_scope.py --local-gate`)。land は分岐点からの差の全体を見るので、`PATHS` だけを見ると 2 通りにずれる
  - 差に `Makefile` があって `PATHS` に入れ忘れた run は、知らされずに最後まで回り、land で断られる
  - `PATHS` にあって差に無いと、案内した `make test` を hook が止める
- 置き場は 2 つ。どちらも同じ判定を呼ぶ
  - hook: `make test` を通すかを `--local-gate` で決めている所 (`src/serialrun/localban.go`) と同じ段で、`test-unit` も見る。向きは逆で、共通の部品が**ある**ときに知らせる
  - 人の端末: `Makefile` の `test-unit` の recipe で、`serial-run` に入る前に判定する
- 共通の部品があったときの動きは 2 案。
  - A: 列に並ぶ前に「bin/land はこの差を `make test` の記録でしか通さない」と出して、そのまま続ける。背景で回すと終わるまで読まれないので、1246 の形は防げない
  - B (推奨): 同じ文を出して、何も回さずに止まる。続けたいとき (速く一部だけを見たい) は理由を渡す。hook の `make test` で使っている `MAKE_TEST_REASON` に揃える。失うもの: 今は何も付けずに回せる一部だけの検査に、理由が 1 つ要る
- 止めずに文だけを出す場面: `DRY_RUN=1` と `make -n`
- 案内の文に、変えたファイルが自己テストの対象なら `make test-self` も要ると添える。`make test-unit` は変えたファイルを名指す自己テストも回すが、`make test` は回さない

## 受け入れ条件

- [ ] `Makefile` を変えた木で、hook を通して `make test-unit PATHS="Makefile"` を打つと、順番待ちに入る前に上の文が出る
- [ ] 同じ木で、人の端末から打っても、順番待ちに入る前に出る
- [ ] `Makefile` を変えて、`PATHS` に入れ忘れても出る
- [ ] 差に共通の部品が無ければ、今と出力も rc も変わらない
- [ ] 案内した `make test` を、同じ木で hook が通す
- [ ] 止まるときの rc を決めて `scripts/test_unit.sh --help` に書く

## 関連

- [1191](1191-bug-land-suggests-substitute-checks-that-cannot-pass.md): `bin/land` が、認めない検査を案内する。こちらは、認めない検査を回す前に知らせる
- [1226](done/1226-feat-ban-local-make-test-add-test-unit.md): `make test-unit` と、`make test` を止める hook を入れた issue
