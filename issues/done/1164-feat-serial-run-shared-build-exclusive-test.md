# 1164 (feat): serial-run の列でビルドは共有、テストの実行は排他にする

起票日: 2026-12-05

## 概要

同じ repo の重いコマンドは worktree をまたいで 1 本の列に並び、コンパイルだけの確認も前のテストの実行 (15 分超) を待つ。
2026-12-05 に obaket のセッションのサブエージェントが `swift build --target ObaketPresentation` の結果を、他のセッションの macOS テストの実行 (16 分走行中) の後ろで 4 番目に並んで待った。
ユーザー決定 (2026-12-05): 「ビルドは共有、テストは排他でいい気がする。一旦やってみよう」。
この変更が短くするのはビルドどうしの待ち。上の例 (走っているテストの後ろに来たビルド) は、テストの間はビルドも待つので短くならない。短くするには obaket の側でテストのビルドの段と実行の段を分ける (進捗の残り)。

## 決まっていること

- テストの実行は今までどおり排他 (1 本ずつ)。負荷でテストが不安定になるため
- ビルド (コンパイルだけ) どうしは並行してよい。テストの実行中はビルドも待つ (読み手と書き手の lock)
- 同じ checkout (worktree の toplevel) の中では排他を残す (`_claude/rules/no-concurrent-spm-build-during-xcodebuild.md`)。別の worktree は .build と DerivedData が別

## 対応方針 (実装したもの)

排他を約束するのは同じ列 (同じ `-l` の名前・同じ `SERIAL_RUN_STATE_DIR`) の中だけ (別の列は今までどおり互いを待たない)。
札に `kind` (build / test) と `checkout` (ビルドする checkout の実体 `dev:ino`) を書く (札の書式のバージョン 5)。規則の正本は `src/serialrun/README.md` の「ビルドは並行、テストの実行は 1 本ずつ」。

- 順番 (`src/serialrun/kind.go` の `blockers`): テストは前の札が全部止める (今までと同じ)。ビルドは、前のテストの札・種類の無い札 (古いバージョン)・同じ checkout の札・開けない / 読めない札が止める。
  前のビルドが上限の本数以上ならそれらも止める。待っている前の札も数えるので、テストの後ろに来たビルドはテストを追い越さない (書き手が飢えない)
- 排他の歯止め (`acquireRun`): テストは run.lock を LOCK_EX、ビルドは checkout の lock (`<置き場>/checkout/<hash>.lock`) を LOCK_EX で取ってから run.lock を LOCK_SH。
  札の順番の判定を誤っても、テストとビルド・同じ checkout の 2 本は flock で重ならない。checkout の lock を開けないビルドは run.lock を LOCK_EX で取る
- checkout (`checkoutOf`): ビルドする対象 (`swift build --package-path`・`xcodebuild -project` / `-workspace` の親。無ければ cwd) の git の toplevel の実体 `(dev, ino)`。
  git が時間切れ・失敗したとき、dir が無いときはビルドをテストとして並べる
- 待ち方: 止めている札の最後の 1 枚とビルドの札に blocking の flock をかけ、どれかが外れたら数え直す (上限で待つビルドは、どのビルドが先に終わっても起きる)。持ち主が死んだ・判定できない札には flock をかけず、保険の見直しで読み直す
- 入れ子 (`nestedAncestor` / `nestedRefusal`): 先頭の札だけでなく走っている全部の札の持ち主を祖先と照合する。祖先の札がビルドなら、素通しにするのは同じ checkout のビルドだけで、
  テスト・別の checkout のビルドは走らせずに 125 で断る (素通しにすると並んで走る別のビルドと重なり、列に並ぶと祖先を待って親子で止まる)
- `serial-run status`: `状態 種類 番号 pid 持ち主`。状態は 実行 / 先頭 / 待ち (実行は複数ありうる)
- `--kind build|test` で呼び出し側が種類を指定できる (別の repo の Makefile がビルドの入口を共有に出す口)。既知のテスト (`swift test`・テストの action の xcodebuild・`go test`) は `--kind build` でもテスト

### 分類

| コマンド | 種類 |
|---|---|
| `swift build` (`--build-tests` も) | ビルド |
| `xcodebuild` の `build` / `build-for-testing` / action 無し | ビルド |
| 成果物の置き場を指すビルド (`-derivedDataPath`・`-archivePath`・`--scratch-path`・`--build-path`・`-xcconfig`・`SYMROOT=`・`BUILT_PRODUCTS_DIR=` など)・`env -S` / `env -C` の後ろ | テスト (排他) |
| `swift test`・`xcodebuild test` / `archive` / `clean` / `-exportArchive`・`make test*`・`go test`・`mutate-verify`・`--kind` の無いそれ以外 | テスト (排他) |

- `xcodebuild` の action は、値を取るフラグ (`-scheme`・`-configuration`・`-destination` など) の次の語を除いて読む (`-scheme test build` はビルド)。一覧に無いフラグの値が偶然 `test` / `clean` ならテストに倒れる (排他の向き)
- `env -S` / `env -C` の後ろと既知のテスト (`swift test`・`go [-C dir] test`・テストの action の xcodebuild) は、`--kind build` を付けてもテストとして並べる
- **`swift test` / `xcodebuild test` をビルドの段 (共有) と実行の段 (排他) に分けることは今回しない**。shim で `swift build --build-tests` → `swift test --skip-build` に写すには、
  ビルドの成果物を変える引数 (`-c`・`--package-path`・`-Xswiftc`・`--triple` など) と実行だけの引数 (`--filter`・`--parallel` など) を写し分ける必要があり、写し損ねると
  `--skip-build` が別の構成の古い成果物を走らせる (テストは緑のまま古いコードを試す)。xcodebuild の `build-for-testing` → `test-without-building` も destination・DerivedData の揃えが要る。
  obaket の `macOS/Makefile`・`bin/test-shared` の側で 2 段に分けるのが確実で、そのときは `--kind build` を付けた段とテストの段を別に `serial-run` に通す (別の repo なので別の issue)

### 同時に走るビルドの上限

指定しないときは 2 本 (`SERIAL_RUN_MAX_BUILDS` で変える。0 は上限なし)。swift build・xcodebuild は 1 本でもコアを使い切るので、本数を増やしても全体は速くならず、メモリだけ増える (obaket の xcodebuild は 1 本で数 GB)。
上限は待ち手ごとに自分の環境の値で数える (列の設定ではない)。
待ちが減るのは、ビルドがビルドの後ろで待つ場面だけ。走っているテストの後ろのビルドは今までどおり待つ (2026-12-05 の obaket の場面 = 16 分走っているテストの後ろのビルドの待ちは、この変更では減らない)。

### 入れ替えの瞬間 (古いバージョンの serial-run が走っている・待っている間)

| 状況 | 起きること |
|---|---|
| 古いバージョンが走っている (run.lock を EX・札に kind が無い) ところへ新しいビルド | 種類の無い札はテスト扱いで順番が止め、run.lock の SH も EX に止められる |
| 新しいビルドが SH で走っているところへ古いバージョン | 古いバージョンは前の札が全部消えるのを待ってから EX を取る (今までどおり) |
| 古いバージョンが待っている後ろに新しいビルド | 種類の無い札が止める |
| 並んで走る新しいビルドの中から古いバージョンの serial-run を入れ子で打つ | 先頭でない札の中では、古いバージョンは祖先を見分けられずに待つ (待ちの上限で 125。`--max-wait 0` なら止まったまま)。先頭の札の中では素通しになり、ビルドの中のテストが並んで走る別のビルドと重なりうる。入れ子は `bin/serial-run` を通るので pull の後は新しいバージョンがビルドされて走る。古いバージョンが残るのは古い dotfiles の worktree の shim から打った形だけ |

`serial-run` は `bin/serial-run` が呼ばれるたびにソースから作り直すので、pull の後に起きた呼び出しは新しいバージョンになる。走っている古いバージョンのプロセスは上の表のとおり排他を破らない。

## 受け入れ条件

- [x] 作る前と後で、同じ 2 つのビルドを列で順に流したときと並行で流したときの壁時計の合計を測る
- [x] テストの排他・テストの実行中にビルドが走らないこと・同じ checkout の排他を、壊す確認で red にする自己テスト
- [x] `docs/tools/serial-run.md`・`src/serialrun/README.md`・`--help` に新しい列の説明
- [x] 入れ替えの瞬間の扱い (上の表)

## 関連ファイル

- `src/serialrun/kind.go` (分類・`blockers`・上限)、`src/serialrun/main.go` (`waitPredecessors`・`acquireRun`・入れ子・status)、`src/serialrun/queue.go` (札の書式・checkout の lock)
- `src/serialrun/kind_test.go`
- `docs/tools/serial-run.md`、`src/serialrun/README.md`

## 進捗

- 実装: 「serial-run のビルドを共有・テストを排他にする」と、レビューの指摘を直した commit (「レビューの指摘を直す (checkout の決め方・入れ子の範囲・分類・文書)」・「既知のテストは --kind build を付けてもテストとして並べる」・「codex の 2 周目の指摘を直す」・「codex の 3 周目の指摘を直す」・「条件付きの build setting … も置き場の指定として読む」)
- 統合: 6bdffca73 で master へ。CI (Tests・Lint・src/serialrun・dupscan gate・unused・Bench・Issues) は全部 success。手元の `make test` の赤 5 本は master の木でも赤く (issue 1165・1158)、`bin/land --untested` で通した
- 検証: `src/serialrun` の `go test -race` 緑・`make lint` 0 件・`make test-dupscan-gate` 新しい重複なし。実装を壊す書き換えは全部 red (下節)
- 残り (スコープ外): obaket の `macOS/Makefile`・`bin/test-shared` でビルドの段 (`--kind build`) とテストの実行の段を分ける (別の repo。分けるまでは obaket の「走っているテストの後ろにビルドが並ぶ」場面は良くならない)。大きなビルドでの並行の比とメモリは未実測

## 測定 (2026-12-05)

同じ git repo の 2 つの worktree (`swift build -c release` で数秒の小さなパッケージ。`.build` を毎回消す) で、2 本を同時に起こして両方が終わるまでの壁時計。
before は master の `bin/serial-run` (列の 1 本ずつ)、after はこの変更の `bin/serial-run`。後ろの 6 本は after と before を交互に流した (時間帯の揺れを揃えるため)。
置き場 (`SERIAL_RUN_STATE_DIR`) は label ごとに分けた。

| | 1 | 2 | 3 | 交互の後ろ 3 本 |
|---|---|---|---|---|
| before (直列) | 15.5 秒 | 14.6 秒 | 11.0 秒 | 10.2 / 11.5 / 10.0 秒 |
| after (並行) | | | | 8.1 / 6.1 / 6.8 秒 |

- 並んだことは history.log の待ちで確かめた: after は 2 本とも `wait=0.0s` (所要は各 6.0〜6.7 秒)、before は 2 本目が `wait=4.9〜5.3s` (所要は各 4.9〜6.2 秒)
- 1 本の所要は並行の方が長い (各 5 秒 → 6〜7 秒。コアを取り合う)。合計の短縮は 2 本で 3〜4 秒 (約 35%)
- 小さなパッケージでの値で、obaket のような大きなビルド (1 本で数 GB・数分) の比とメモリは未実測。大きなビルドは 1 本でもコアを使い切るので、並行の利得は小さくなる見込み (上限 2 にした理由)

## 実装をわざと壊して確かめたこと

実装を壊す書き換え (`bin/mutate-verify-list`) を当てると、全部でテストが落ちた (最後に回した一覧は 20 本。途中で当て直したものを含む)。主なもの:

| 壊し方 (戻した機構) | 落ちたテスト |
|---|---|
| 前のテストの札がビルドを止めない | TestTestWaitsForBuildsAndBlocksLaterBuilds |
| 上限を見ない / ビルドの札を見張らず最後の札だけで眠る | TestBuildCapAndWakeOnAnyBuild |
| テストが run.lock を共有で取る | TestTestWaitsForSharedRunLock |
| checkout の lock を共有で取る | TestBuildWaitsForCheckoutLock |
| checkout の lock を開けないとき共有のまま走る | TestBuildRunsExclusiveWhenCheckoutLockUnusable |
| 種類の無い札をビルドとして扱う | TestBuildWaitsForTicketWithoutKind |
| 入れ子を断らない (祖先が何でも素通し) / 別の列の祖先の照合を先頭だけにする | TestNestedTestUnderBuildIsRefused |
| held の照合を前の札の有無にする | TestHeldTokenOfSecondRunningBuildPassesThrough |
| 自分の列の祖先の照合を先頭だけにする | TestNestedBuildInSameCheckoutPassesThrough |
| checkout を cwd で決める / git の toplevel を使わない | TestCheckoutOf |
| git の失敗で dir に落とす | TestSettleRunFallsBackToTestWhenGitFails |
| checkout をパスの文字列で比べる | TestCheckoutOfIgnoresSpelling |
| env -S を見ない / xcodebuild の build 以外の action をビルドにする / 置き場の指定を見ない / `-xcconfig` を見ない / `-scheme` の値を action と読む / 条件付きの build setting の名前を読み違える | TestClassifyKind |
| --kind を省いたとき分類しない | TestParseArgsClassifiesKind |
| --kind build で既知のテスト・env -S の後ろをビルドにできる | TestSettleRunKeepsKnownTestExclusive |

テストで見ていないもの (壊しても緑のままになる形): blockers の番号順の並べ直し (先頭の持ち主の説明の文面だけが変わる)・消えた札を止める札に数えない (一覧と読みの間の一瞬の窓)・見張りが lock を閉じてから知らせる (順序の窓)。
どれも排他は flock が守り、外れても遅れ (保険の見直しの 2 分) か説明の文面にしか出ない。

## 反証レビューの結果

9824ace59 を Claude の read-only のサブエージェント 2 本 (①排他・順番 ②入れ替え・入れ子・テストの素通り) と codex 3 本 (厳しめ・敵対的 2) に通した。
①②とも「テストとビルドが同時に走る」「同じ checkout のビルドが同時に走る」を、cwd 以外の要因なしに起こす手順は見つけられなかった (札の順番と flock の 2 層が同じ結論を出す)。

採ったもの:

- checkout を cwd で決めていた (①②): `swift build --package-path <別の checkout>` / `xcodebuild -project <別の場所>` を worktree から打つと、同じ checkout の 2 本が別の checkout と読まれて並ぶ → 対象のパス (`--package-path`・`-project` / `-workspace`) から決める
- git が時間切れ・失敗のとき checkout が cwd に落ちる (①): 別の checkout と読まれうる → 決められないときはビルドをテストとして並べ (排他)、stderr に出す。git の外 (rc 128) だけ cwd の実パスにする
- checkout の lock を開けないと rc 125 (①) → run.lock を LOCK_EX で取って走らせる (排他に倒す)
- 入れ子の素通しの範囲 (②): 並んで走るビルド B2 の中から打ったテスト・別の checkout のビルドが、素通しで B1 と重なる (「テストの間はビルドも待つ」に反する。基点のコードでは入れ子は排他の 1 本の中でしか起きなかった) → 祖先の札がビルドなら、素通しにするのは同じ checkout のビルドだけにし、それ以外は待たずに rc 125 で断る (祖先を待つと親子で待ち合う)
- 入れ子の 3 つの判定を広げた変更を個別に守るテストが無い (②) / checkoutOf の git の枝を通るテストが無い (②) → テストを足す
- heldByAncestor に上限の本数を渡していない (②。値を手に入れる経路は無い) → 渡す

- (codex 厳しめ P1) worktree をまたいで同じ成果物の置き場 (`-derivedDataPath /shared`) を指す 2 本が並ぶ → 置き場を指すフラグ (`-derivedDataPath`・`-archivePath`・`-resultBundlePath`・`-clonedSourcePackagesDirPath`・`-packageCachePath`・`--scratch-path`・`--build-path`・`--cache-path`) のあるビルドはテストとして並べる
- (codex 厳しめ P1) `-exportArchive`・`clean`・`archive` などコンパイル以外の xcodebuild もビルドに分類していた → ビルドは `build` / `build-for-testing` / action 無しだけ
- (codex 厳しめ P2) `--kind` を省いたときの分類が引数の解釈から配線されていることをテストが見ていない → `TestParseArgsClassifiesKind`
- (codex 敵対) 大小文字を区別しない APFS で、同じ dir を綴りの違う PWD で指すと別の checkout と読む → checkout は実体 `(dev, ino)` で比べる
- (codex 敵対) `env -S 'sh -c "go test"' swift build` を `swift build` と読む → `env -S` / `env -C` の後ろはテストとして並べる
- (codex 敵対) 前の札が一覧を取った直後に終わると、読めない札を止める札に数え、走っている札の blockers が空でなくなる → 消えた札 (stateGone) は数えない
- (codex 敵対) テストが前の札を全部見張る (数百本並ぶと待ち手ごとに数百の fd と goroutine。fd が尽きると見張りを張れない)・見張りが lock を持ったまま知らせるので、起きた待ち手がその lock を生存と読む → 見張るのは止めている札の最後の 1 枚とビルドの札。lock を閉じてから知らせる
- (codex 敵対) 止めている札の並びが番号順でない (上限で止まるとビルドが後ろに足される) ので、先頭の持ち主の説明が別の札を指す → 番号順に並べ直す
- (codex 敵対 2) `--kind build -- swift test` で既知のテストをビルドとして並べられる → `swift test`・テストの action の xcodebuild・`go test` に `--kind build` を付けても、テストとして並べる (stderr に出す)

直した差分 (a72b24285 の後) を codex にもう 1 周通した (敵対)。通常の経路でテストとビルド・テストどうし・同じ checkout のビルドが重なる順序と、永久に起きない待ちは見つからなかった。採ったもの:

- repo の中でも git が rc 128 を返す (safe.directory で拒まれる) のに「git の外」と読み、同じ repo の 2 つのサブディレクトリを別の checkout にする → rc 128 のときは `.git` を上へ辿り、repo の中なら checkout を決めない (排他)
- `go -C dir test` に `--kind build` を付けるとビルドになる → `go -C` を読み飛ばしてから test を見る
- `SYMROOT=/shared` などの build setting で置き場を指す xcodebuild をビルドにする → `SYMROOT`・`OBJROOT`・`DSTROOT`・`CONFIGURATION_BUILD_DIR` などの代入もテストとして並べる
- `xcodebuild -downloadPlatform` などの管理操作をビルドにする → `-download`・`-runFirstLaunch`・`-license` などもテスト
- 置き場を開けず順番を待たずに走る経路 (runUnqueued) では、ビルドの札の中の入れ子を断る判定を通らない → SERIAL_RUN_HELD の値が指す置き場で祖先の札を探し、断る判定を通してから走らせる
- 入れ子を断るテストが、断らずに列に並んで待ちの上限 (3 秒) で 125 になっても緑 → stderr に断った理由が出て、待ちの上限が出ていないことを見る
- (未確認リスク) 同じ checkout のビルドが大量に並ぶと見張りが N² に増える → 見張るのは止めている札の最後の 1 枚と、別の checkout のビルドの札だけにした

直した差分 (82e893ee3) を codex にもう 1 周通した (敵対)。rc 128 の扱い・`go -C`・checkout の lock を開けないときの排他・見張りを減らしたことによる起き損ねは、反例が見つからなかった。採ったもの:

- `-xcconfig` で置き場 (`SYMROOT = /shared`) を変える xcodebuild をビルドにする・`BUILT_PRODUCTS_DIR=` / `TARGET_BUILD_DIR=` を見ていない → `-xcconfig` のある呼び出しはテスト (中身は読まない)。2 つの build setting も置き場の一覧に足した
- `xcodebuild -scheme test build` の `-scheme` の値を action と読み、同じ checkout の入れ子のビルドを 125 で断る → 値を取るフラグの次の語は action として読まない
- (未確認リスク) `--kind build -- env -S 'swift test'` がビルドになる → `env -S` / `env -C` も `--kind build` で上書きさせない

3 周目を直した差分 (f0c86a860) を codex にもう 1 周通した (敵対)。値を取らないフラグを `xcodeValueFlags` に入れて次の `test` を飛ばす形と、`--kind build -- env -S` は壊せなかった (一覧に無いフラグの値は action として残るので、排他を破る向きにはならない)。採ったもの:

- 条件付きの build setting (`CONFIGURATION_BUILD_DIR[sdk=iphonesimulator*]=/shared`) を最初の `=` で切り、名前を `CONFIGURATION_BUILD_DIR[sdk` と読んでビルドにする → `[` の前を名前として照合する

採らなかったもの:

- 「2 本目に走るビルドに長く持っている 🚨 が付かない」(①): `age()` は走っている札 (RunStart あり) では先頭かどうかを見ないので、2 本目にも付く
- 古いバージョンの serial-run を並んで走るビルドの中から入れ子で打つと待ちの上限 (1 時間) まで止まる (②): 起きるのは revert や古い base の worktree の shim から打ったときだけ。pull の後の `bin/serial-run` は新しいバージョンを作り直して走る (入れ替えの表の 4 行目)
- blockers の同じ checkout・空の checkout・開けない札の条件を消しても緑 (②): 排他は checkout の lock が守る (flock の層を壊すとテストが落ちる)。順番の層の重ねとして残す
- 札を書き直している途中に読むと、保険の見直し (2 分) まで走り出しが遅れる (②): 遅れるだけで排他は破れない
- 作業ツリーの外を指す置き場 (`-derivedDataPath` / `--scratch-path` を worktree どうしで同じにする) (①②): 文書に「`-l` で名指しするか `--kind test`」と書く
- `TEST_AFTER_BUILD=YES`・Run Script の phase でテストを走らせる xcodebuild の build (②。推測): 入れ子のテストは上の変更で断られる。build setting だけで走るテストは文書に書く
- (codex 厳しめ P2・敵対) 同時に走るビルドの上限は待ち手ごとの環境で数えるので、`SERIAL_RUN_MAX_BUILDS=0` の呼び出しが混ざると 2 本を超える: 上限は排他ではなくメモリの目安で、環境ごとに変えられることを仕様にした (文書に「全部の呼び出し元で揃える」と書いた)。札を消して上限を外す手順は札の改ざんで対象外
- (codex 敵対) 子の pid を札に書く前に serial-run だけを SIGKILL すると、次の 1 本が入る / 待ちの上限と flock の成功が同時に届くと成功を選ぶことがある / run.lock を開けないと順番を待たずに走る (fail-open) / seq の桁あふれ: どれも基点のコードから残る形で、この変更では変えていない。checkout の照会は待ちの上限のタイマーを張る前に動かした
- (codex 敵対) 同じ worktree の外のローカルパッケージを別の worktree の Xcode プロジェクトが参照する形: 引数から見えないので見分けられない。未確認リスク (Xcode・SwiftPM が自前の lock で待つのか止まるのかは未確認)
- (codex 敵対) テストの fixture の古いバージョンの札は新しいバイナリで出したもので、古いバイナリを同じ置き場で動かしてはいない: 古いバイナリとの混在は表の分析で確かめた。両方向のバイナリ混在のテストは置かない (基点のバイナリを作るのに worktree が要る)
- (codex 敵対 2) 別々の checkout の `.build` を同じ dir への symlink にした `swift build`: 引数から見えないので見分けられない。未確認リスクとして残す
- (codex 敵対 2) 古いバージョンの入れ子に `--max-wait 0` を付けると上限なしで止まる: 入れ替えの表に書いた (起きるのは古い worktree の shim から打ったときだけ。shim は `--max-wait` を渡さない)
- (codex 敵対 3) `SERIAL_RUN_HELD` を消し、置き場を開けない `SERIAL_RUN_STATE_DIR` を渡してビルドの中からテストを打つと、入れ子の判定を通らずに走る: 環境を 2 つともわざと書き換えたときだけ起きる (親の列を探す手がかりが無い)。置き場を開けないときに順番を待たずに走るのは基点のコードからの仕様 (fail-open)
- (codex 敵対 3) 別の checkout のビルドが多数並ぶと、上限で止まった待ち手が全部のビルドの札を見張る (fd と goroutine が並ぶ数に比例): 見張りが張れなくても保険の見直し (2 分) で読み直すので止まりはしない。上限 2 のもとで実際に何十本も並ぶ使い方は無い
- (issue のレビュー) 置き場を開けない経路の入れ子の判定は、祖先の札を呼び出し側の `SERIAL_RUN_MAX_BUILDS` で数え直すので、祖先と子で上限の値が違うと祖先を見つけられないことがある: 置き場を開けず、かつ上限の環境を親子で変えたときだけ起きる。上限を全部の呼び出し元で揃える前提 (上の上限の項) の外

## rule の候補 (足していない)

- 発動点「排他を共有へ緩める (lock を EX → SH にする・並行の上限を上げる)」で、排他が副次的に守っていた不変条件 (入れ子は排他の 1 本の中でしか起きない・同じ出力先へ 2 本が書かない) を列挙する。
  この変更で②の入れ子の指摘と codex の置き場の P1 がこの形だった。追記先は `_claude/rules/list-masked-failure-modes-before-removing-guard.md` の発動点の並び。
  常時読み込みの global 層の余裕が 8 字 (2026-12-05 の `make test-instruction-budget`: 110992 / 111000) で入らないので足していない。層を縮めたときに足す
