# 1204 (perf): treefiler の `/` の絞り直しを速くする・性能とリソースリークの監査 (2026-12-22)

起票日: 2026-12-22

## 概要

ユーザーの依頼で `src/treefiler` の性能とリソースリークを調べた (調査と修正は fable のサブエージェント 1 体、検閲は main)。
直したのは性能 1 件。リソースリークは見つからなかった。

## 直したもの

`/` (root 以下を名前で探すポップアップ) は、語を打ち替えるたびに集めた全部のパスを `fuzzy` に 2 回 (名前・パスの全体) 通していた。
一致の位置を作らずに「語の文字が順に含まれるか」だけを見る `inOrder` (`filer/search.go`) を `finderState.match` の先頭に置き、含まないパスを先に落とす。
候補と並びは変わらない。

実測 (`BenchmarkFinderRefilter`。作りものの 10 万件のパス・1 打鍵 = `refilter` + `list`。Apple M3 Max。前後のテストバイナリを交互に 3 回ずつ):

| 語 | 前 | 後 |
|---|---|---|
| `t` (ほぼ全部が一致) | 16.2ms / 4.1MB | 16.2ms / 4.1MB |
| `tr` | 28.8ms / 7.3MB | 20.8ms / 7.2MB |
| `mdl` | 29.4ms / 8.7MB | 15.6ms / 5.6MB |
| `model` | 30.2ms / 8.2MB | 12.5ms / 4.1MB |
| `Model` | 28.8ms / 9.0MB | 6.9ms / 1.3MB |
| `zzzz` (0 件) | 28.9ms / 7.3MB | 5.9ms / 0MB |

未実測: 本物のディレクトリの 10 万件と、実物のバイナリでの打鍵 (`make -C src/treefiler perf`)。`/` が遅いと感じたら、そのディレクトリを `ROOT=` に渡して測る。

変異: `inOrder` の ASCII の小文字化を外すと `TestInOrderAgreesWithFuzzy` が red。ふるいを名前だけに掛けると `TestFinderRanksNameMatchesFirstThenShallow` が red。

## 見つけたが直さなかったもの

- `takeBackground` と `startGit` が、開いたフォルダの一覧を毎回作る (`filer/model.go`)。399 フォルダを開いた状態で打鍵の CPU の約 12%・確保の約 19%。
  その状態でも 1 打鍵の p50 は 1.75ms で、害を言えない。`watch.setDirs` は渡した slice を見張りの goroutine が読むので、入れ物の使い回しは競合になる。
  再提起には、数千フォルダを開いて 1 フレームが 16ms に近づく実測が要る
- `fuzzy` は呼ぶたびに 64 文字分の配列を消し、それより長い名前では確保する。一致の多い語 (`t`・`tr`) で 16〜21ms 残る。直すなら並びを決める本体の書き直しになる。
  再提起には、本物の 10 万件で 1 文字目の打鍵が遅い実測が要る
- 名前の側にも `inOrder` を掛ける案。`tr` が 21.0ms → 18.6ms で、分岐が増える割に小さいので採らなかった
- `Close` は `>` の展開 (`explodeJob`) を止めない。400 フォルダ / 6000 項目で終わり、probe の `busy-close` で goroutine は 83ms で元の数に戻った。リークではない

## 疑ったが違ったもの

- goroutine・fd・子プロセス: probe の 20 サイクルで 1 → 1・6 → 6・0 → 0
- ヒープの増え続け: 5 サイクルでは 1 サイクルに 78.5 個増えるように見えるが、9 サイクル目から約 10,040 個で頭打ち
- `finderHit.p` が、`append` で確保し直す前の配列を指し続ける: 走査の間だけで、`refilter` と `endFinder` が手放す
- 開発機に残っていた `!` のシェルの孤児 (2026-10-11 に起動・停止状態): issue 709 を直す途中の worktree で、端末の前面を確かめる処理が入る前の `waitIfQuick` が動いたもの。
  今の `TestBangGivesTerminalBackOnPTY` は同じ `trap - EXIT` の形を含み、3 周回しても孤児は増えなかった

## 調べた範囲

非テストの Go のファイルは、`tools/tfperf/main.go` と `gorules/` を除いて全部、本文まで読んだ。ホームを root にしたときの書き直し (issue 995 の残り) は調べていない。

## 進捗

- [x] `/` の絞り直しを直した。commit「perf(treefiler): / の候補の絞り直しで、語を含まないパスを fuzzy に通す前に落とす」
