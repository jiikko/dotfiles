# 1245 (test): ビルドした実行ファイルを起こす Go のテストが、実行ファイルだけを壊したときに前回の緑を返す

起票日: 2026-12-29

## 概要

Go のテストの中で `go build` した実行ファイルを起こして確かめる箇所が 7 か所ある。どれも、実行ファイルの側だけを壊したときに、`go test` がテストを走らせずに前回の結果 `ok (cached)` を返し、緑のままになることがあった。
4 か所は `make -C src/<module> test` で見逃し、残る 3 か所は `-run` で 1 本に絞ると見逃した。

CI にも同じ穴があった。`actions/setup-go` が戻すキャッシュに、前の run のテストの結果が入っていることがある。module の外のファイルを読むテストまで、その結果を使い回していた (実際の変更を見逃した例は見つかっていない)。

起点は、ある private repo の CLI で、終了コードを壊してもテストが緑のままだったこと。

## 起きる仕組み

`go test` は、次の 2 つが前回と同じなら、テストを走らせずに前回の結果を返す (Go 1.26.0 の `cmd/go/internal/test/test.go` の `tryCacheWithID`・`computeTestInputsID`・`hashOpen`)。

- テストのバイナリと引数
- テストのプロセスが読んだ環境変数と、module・GOPATH・GOROOT の中のファイル。dir を開いたときは、中のファイルの名前・大きさ・更新時刻

テストが起こした `go build` の読むソースは、どちらにも入らない。

- 同じ package の `main`: テストは `main` を呼ばないので、`main` からしか届かないコードはテストのバイナリに入らない
- 別の module の実行ファイルと、`..` で読むファイル: module の外なので、変わっても比べない

全部を回すと落ちる 3 か所は、同じ package の別のテストがソースの dir を開いているため。serialrun と pro-con は `TestExecBoundary` が module の全部の `.go` を読み、zundamon-kaisetsu は `t.Chdir` が今の dir を開く。`-run` で絞ると、そのテストが外れる。

## 壊して確かめた結果

実行ファイルの側を 1 か所ずつ、行数を変えずに壊した (Go 1.26.0、2026-12-29)。「全部」は直す前が `go test -race ./...`、直した後が `make -C src/<module> test` (pro-con の本体だけは `go test -race .`)。「1 本」は `-run` で 1 本に絞ったもの。

| 実行ファイルを起こすテスト | 壊した所 | 直す前 | 直した後 |
|---|---|---|---|
| `src/runtimeout/main_test.go` | 子の終了コードを返す所で 0 を返す | 全部: 緑 (cached) | 全部: 4 本が落ちる |
| `src/codexevents/driver_test.go` | `main` の終了コードを 0 にする | 全部: 緑 (cached) | 全部: 3 本が落ちる |
| `src/serialrun/main_test.go` | 使い方の誤りで返す 125 を 0 にする | 全部: 3 本が落ちる / 1 本: 緑 (cached) | 全部: 3 本が落ちる / 1 本: 落ちる |
| `src/zundamon-kaisetsu/signal_test.go` | 受けたシグナルで自分を止めない | 全部: 1 本が落ちる / 1 本: 緑 (cached) | 全部: 1 本が落ちる / 1 本: 落ちる |
| `src/pro-con/dispupgrade_e2e_test.go` | `main` の終了コードを 0 にする | 全部: 1 本が落ちる / 1 本: 緑 (cached) | 全部: 1 本が落ちる / 1 本: 落ちる |
| `src/pro-con/dispatcher/` (別の module の lockman を起こす 6 本) | lockman の「取得できない」の終了コードを 121 から 120 にする | 全部: 緑 (cached) | 全部: 1 本が落ちる |
| `src/codexreview/review/` (別の module の runtimeout を起こす) | 1 行目と同じ所 | 全部: 緑 (cached) | 全部: 11 本が落ちる |

pro-con の 2 行は、このあとユーザーの指示で pro-con ごと repo から消した (2026-12-29。epic 415)。下の「対応方針」と「受け入れ条件」の pro-con の分も、今の木には無い。

`..` で module の外を読むテストも同じだった。`_claude/statusline-command.sh` の判定の 100 を 101 にすると、`src/ratelimit/usage` は緑 (cached) のままで、`-count=1` なら `TestPaceRulesMatchStatusline` が落ちる。

## CI で起きていたこと

setup-go は、runner の OS・Go のバージョン・go.sum などから鍵を作り、Go のビルドのキャッシュを保存する。保存は 1 つの鍵につき 1 回だけで、最初に終わった job が行う。go.sum が同じ module は鍵も同じなので、別の module の job が保存することもある (issue 885)。
保存したのが lint の job なら中にテストの結果は無く、test の job なら有る。使い回しが起きるかどうかは job の終わる順で決まる。

- 各 module の最後に成功した run (32 module、2026-12-29): `ok` の 188 行のうち 28 行が `(cached)` (tuikit 21/24・slack-bbs 5/8・mac-lan-manager 2/10)。この 3 つに、module の外を読むテストは無い
- `ratelimit/usage` は、12-19〜12-22 の 9 回の run で `(cached)`。この package は module の外の `_claude/statusline-command.sh` を読むので、`src_ratelimit.yml` の paths はこのファイルも挙げている。このファイルだけを変えて push しても、前の緑を返す状態だった。この間にこのファイルの変更は無い
  - 判定の突き合わせ (`TestPaceRulesMatchStatusline`) だけは、`tests/claude/test_statusline.sh` が Tests の workflow で `-count=1` を付けて別に回している。このファイルを読む残りのテストには、別の経路が無い

手元の `make test-unit` は、別の module や module の外のファイルだけを変えたとき、それを使う側の Go のテストを回さず CI に任せる (issue 1226)。CI が前の緑を返すと、`-count=1` で回す別の経路が無い限り、その変更はどこでも検査されない。

## 対応方針

1. **CI**: `_go-project.yml` と `doctor.yml` で、テストの前に `go clean -testcache` を打つ。捨てるのはテストの結果だけで、ビルドの結果は残る
2. **同じ package の `main`** (5 か所): テストに `var _ = fmt.Sprintf("%T", main)` を置き、`main` と、そこから届く関数をテストのバイナリに入れる
3. **別の module の実行ファイル** (2 か所): `make test` の中で `-count=1` を付けて回す。codexreview は module の全部、pro-con は名前の頭を `TestRealLockman` に揃えた 6 本だけ (`test-real-lockman`)。名前の決まりは、lockman をビルドする `buildLockman` が確かめる
4. **規約と道具**: checklist (`verify-execution-not-just-exit-code.md`) と `src/README.md` に直し方を書き、`mutate-verify` の使い方の例に `-count=1` を付ける

採らない案:

- CI の環境変数に `GOFLAGS=-count=1` を置く: テストが起こす go にも伝わる
- 共有の workflow で、module の外を読むテストを持つ module だけ結果を捨てる: どの module が当たるかは、テストを足すたびに変わる。使い回していた 3 module の Test の段が延びるのは 15〜48 秒 (別の日の run どうしの差)
- 手元の全部の module に `-count=1` を付ける: 関係しない package を使い回しで省く issue 1226 の決定を崩す
- `runtime.KeepAlive(main)`: 試したが、`main` がテストのバイナリに入らなかった

新しい箇所を止める検査 (`_test.go` の `go build` に、参照の 1 行か `-count=1` を求める) は足していない。今ある 7 か所は直した。同じ見逃しがもう 1 度見つかったら、`scripts/check_go_test_outside_refs.sh` の隣に足す。

## 残る制約

- module の外を `..` で読むテスト 34 か所のうち 27 か所 (codexevents・glogx・ratelimit・zundamon-kaisetsu) は、外のファイルだけを変えて手元で `make -C src/<module> test` を打つと、前回の緑を返しうる。CI では返さない。残る 7 か所 (codexreview 5・doctor 2) は、手元でも毎回回る
- serialrun の `seam_on.go` は、tag (`serialrun_testseam`) を付けたビルドにだけ入るので、参照の 1 行では入らない。前回の緑を返しうるのは `-run` で絞ったときだけ。このファイルだけを壊した `make -C src/serialrun test` が落ちることは確かめた (`TestExecBoundary` がこのファイルも読む)

## 受け入れ条件

- [x] 実行ファイルの側だけを壊すと、7 か所とも、手で `-count=1` を足さずに落ちる
- [x] 同じ package の `main` を起こす 5 か所のうち、全部を回せば落ちていた 3 か所は、`-run` で 1 本に絞っても落ちる
- [x] `TestRealLockman` で始まらないテストが lockman をビルドすると落ちる。`test-real-lockman` の `-run` が何にも当たらなくても落ちる

未確認: CI で `(cached)` が出なくなったこと。ユーザーの指示で CI の結果は待たない (2026-12-29)。手元では、同じ GOCACHE のまま `go clean -testcache` を打つと回り直すことを確かめた。

## レビュー

codex のレビュー (読む所の違う検出 2 本と、実装をわざと壊す実験 2 本) の指摘は 3 件だった。

- serialrun の `seam_on.go` は参照の 1 行では入らない: 正しいので、「残る制約」と `src/README.md` に書いた。指摘は「全部を回しても前回の緑が返る」とも言っていたが、壊して回すと落ちたので、そちらは採らない
- pro-con の `test-real-lockman` は、6 本のうち 1 本が通っただけでも緑になる: pro-con ごと消したので直していない
- codexreview の `-count=1` は実行ファイルを起こさない package も毎回回す: 採らない。module の全部で 0.22 秒が 1.56 秒になるだけで、package を選んで付けると、後から別の package に足したテストが漏れる

## 進捗

- 2026-12-29: 対応方針の 1〜4 を実装した。`tests/claude/test_statusline.sh` のコメントも、CI では前の緑が返らなくなったことに合わせた
- 2026-12-29: レビューの指摘に合わせて、直し方の書き分け (checklist・`src/README.md`) を直した
- 2026-12-29: pro-con を repo から消した。この issue で直した 7 か所のうち、pro-con の 2 か所も一緒に無くなった
