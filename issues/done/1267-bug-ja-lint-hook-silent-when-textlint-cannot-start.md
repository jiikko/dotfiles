# 1267 (bug): Markdown の hook が、textlint を起動できないときも記録を残さずに知らせを出さない

起票日: 2027-01-02

## 概要

hook は 2 つある。Markdown を書いた直後の `_claude/hooks/ja-textlint-on-edit.sh` と、commit の後の `_claude/hooks/ja-textlint-on-commit.sh`。
どちらも、textlint を起動できないと、textlint の知らせ (自作の 2 規則) を出さない。
起動できない形のうち、`bin/ja-textlint` が rc 3 で終わるものは、記録 (`~/.cache/claude-ja-lint.log`) にも何も残らない。
node が PATH に無い形だけは rc 127 で終わり、記録に残る。
`ja-writing lint` の知らせは今までどおり出るので、知らせが減ったことに気づく手がかりが無い。

起動できない形を 2 つ測った (2027-01-02)。cwd の `.node-version` が、textlint 16.2.6 の動かない古い Node を指す形と、マシンに入っていない Node を指す形。
どちらも知らせは 4 件から 1 件に減り、記録は 0 行だった。このマシンの `.node-version` 9 個のうち 2 個は、後の形に当たる。

hook が `bin/ja-textlint` の rc 3 を記録しないのは、[1220](1220-feat-ja-writing-check-commit-text.md) で決めた動き。
依存が入っていないだけのとき (普段から起きる) に記録を増やさないためで、同じ rc を返す別の失敗が記録に出ないことも 1220 に書いてある。
この issue は、その「別の失敗」を記録に出すよう見直す提案。

## 詳細

### 仕組み

- 2 つの hook は `_claude/hooks/lib/ja_lint.sh` の `ja_lint_textlint` で `bin/ja-textlint` を起こす。依存を入れない指定 (`JA_TEXTLINT_NO_INSTALL=1`) を付け、標準エラーは捨てる
- `ja_lint_textlint` は、rc が 3 なら記録 (`ja_lint_warn`) を書かずに戻る。rc が 2 か 4 以上 (時間切れの 124 など) なら 1 行記録する
- `bin/ja-textlint` は、textlint の側の次の 3 種類の場面で rc 3 を返す
  - 依存を入れない指定が付いていて、依存のフォルダに textlint が無い (`ensure_textlint`)。hook が「普段から起きる」と想定している場面
  - 依存はあるが、引数から対象を決める補助 (`bin/lib/ja_textlint_targets.cjs`) が失敗した。このときは textlint だけを掛け、その rc が 3 以上ならその rc で、3 未満なら 3 で終わる。
    node が古くて依存の中のコードが動かないときと、nodenv の shim が「そのバージョンは入っていない」と断るときは、rc 3 になる (下の実測)
  - 設定か lock のファイルが無い。`npm ci` の失敗と、npm が見つからないときも同じ (この 2 つは、依存を入れる起動でだけ起きる)
- node が PATH に無いときは、rc 3 にならない。補助と textlint がどちらも rc 127 で終わり、`bin/ja-textlint` は 127 を返す。hook は今でも `rc=127` を記録する (下の実測)
- `ja-writing lint` の側にも rc 3 が 2 つある (`bin/ja-textlint` の冒頭の終了コード)。ビルドが無い・ビルドできないとき (`jw lint --version` の失敗) と、検査の前に終わったとき (`lint_one`)。
  hook は `-f json` を付けて起こすので、textlint だけを掛ける分岐に入る。この 2 つには届かない
- textlint (node) を起こす経路では、hook と `bin/ja-textlint` のどちらも、`cd` で置き場を移さない。使う Node の指定もしない。
  `cd` が在るのは 3 種類の所で、どれもサブシェルの中 (2 つの hook・lib・`bin/ja-textlint` の `cd` を grep して読んだ)。
  `ja-writing lint` を起こす所 (`ja_lint_jw`・`jw_in`)、`npm ci` を起こす所、hook が自分の repo を決める所。
  node は PATH の先頭のものが起きる。nodenv の shim は、プロセスの cwd から上の `.node-version` でバージョンを選ぶ

### 実測 (2027-01-02)

避ける語 2 つと、表示されない太字 1 組を書いた 3 行の Markdown を用意した。`.node-version` だけを置いた一時の dir を cwd にして、`ja-textlint-on-edit.sh` に Write の入力を渡した。
記録の置き場は `JA_LINT_LOG` で一時のファイルに向けた。依存 (`~/.cache/ja-textlint/<lock の hash>/`) は入っている。

| cwd の `.node-version` | hook の rc | 知らせ | hook の標準エラー | 記録 | 同じ cwd で手で打った `ja-textlint -v` |
|---|---|---|---|---|---|
| 22.14.0 (入っている。動く) | 0 | 4 件 (textlint の `ja-ai-vocabulary` 2・`ja-bold-not-rendered` 2) | 0 バイト | 0 行 | 打っていない |
| 18.17.1 (入っている。古い) | 0 | 1 件 (`ja-writing lint` の `bold_not_rendered`) | 0 バイト | 0 行 | rc 3。標準エラーの 1 行目は `ja_textlint_targets: (0 , t.tracingChannel) is not a function` |
| 20.14.0 (入っていない) | 0 | 1 件 (同じ) | 0 バイト | 0 行 | rc 3。標準エラーの 1 行目は ``nodenv: version `20.14.0' is not installed (set by …/.node-version)`` |

- 下の 2 行では、避ける語 2 件の知らせが消えた。太字は `ja-writing lint` が 1 件にまとめて出した
- `.node-version` を置く代わりに、環境変数 `NODENV_VERSION` で同じ 3 つを指しても、同じ結果だった。
  hook と同じ引数で `bin/ja-textlint` を直に起こすと、22.14.0 は rc 1 (指摘あり)、ほかの 2 つは rc 3 で、標準出力は 0 バイトだった
- node を PATH から外した形も測った (node の在る dir を PATH から全部外し、同じ入力で hook を起こした)。知らせは同じ 1 件で、記録に `warn textlint rc=127` の 1 行が残った。
  同じ PATH で、hook と同じ引数の `bin/ja-textlint` を直に起こすと rc 127 で、標準エラーの 1 行目は `node: command not found` だった。この形は、今でも記録から気づける
- 古い Node の形は、2027-01-01 に textlint を 16.1.4 から 16.2.6 に上げてから起きる。
  [1259](../1259-human-dismiss-glob-dependabot-alerts.md) の記録では、glob 14.0.9 の呼ぶ `tracingChannel` が、16.16.0・16.20.2・18.16.0・18.17.1・19.3.0 に無い。
  入っていない Node の形は、node そのものが起動しないので、上げる前からあったと見られる (上げる前の依存では測っていない)
- このマシンの `.node-version` は 9 個 (home から深さ 5 まで。`node_modules` と `~/Library` の下を除く)。
  22.14.0 を指すものが 2 個・22.23.4 が 2 個・24.2.0 が 3 個で、この 7 個の Node は入っていて `tracingChannel` を持つ。
  残りは 20.14.0 が 1 個・24.13.0 が 1 個で、この 2 つの Node は入っていない。
  この 2 個の dir の中では、上の表の 3 行目と同じ出方になる (その dir では起こしていない。同じ中身の `.node-version` を置いた一時の dir で測った)
- 1259 は「このマシンの `.node-version` に、起動しなくなる Node を指すものは無い」と書いた。
  それは、入っていて 16.2.6 が動かない Node の話で、入っていないバージョンを指す 2 個は数えていなかった

### 確かめていないこと

- Claude Code が hook を起こすときの、プロセスの cwd。hook の入力 (JSON) の `cwd` はセッションの cwd だが、プロセスの cwd が同じかは測っていない。上の実測は、hook を手で起こした値
- nodenv のほかの道具 (asdf・mise・volta など) で node を選ぶマシンでの動き
- commit の後の hook (`ja-textlint-on-commit.sh`) を同じ形で起こした値。`ja_lint_textlint` は 2 つの hook が共有するので、同じ出方になると読んだ

### 影響

- 当たる dir の中では、避ける語 (textlint の `ja-ai-vocabulary`) の知らせが、書いた直後にも commit の後にも出ない。
  `ja-writing lint` は避ける語の一部しか拾わない (skill ja-writing の「ja-textlint の中身」)
- 気づく経路が無い。hook の出力は形が同じで、記録は 0 行、標準エラーは捨てている。同じ cwd で `ja-textlint` を手で打てば理由が出るが、打つきっかけが無い
- skill ja-writing は、知らせが出ないときに疑う先を「依存が未導入」(手で 1 回打てば入る) と「時間切れなど」(記録に残る) の 2 つと書いている。この形はどちらにも当たらない
- `setup.sh` の依存の段 ([1261](1261-human-run-ja-textlint-once-on-other-machines.md)) は、`~/dotfiles` を cwd にして起動を確かめる。
  古い Node を global にしたマシンでは、この段が WARN を出す。cwd ごとの `.node-version` は見ない

### 既にある決定

- 1220 の「設計」の 4:「依存やビルドが無いだけのとき (普段から起きる。`ja-textlint` の rc 3・`ja-writing lint` の rc 2) は残さない。同じ rc を返す別の失敗も記録に出ない」
- `ja_lint_textlint` のコメント:「rc=3 は記録しない。ja-textlint は「対象を決められない」ときも 3 を返すので、その失敗は記録に出ない」
- [1161](1161-test-ja-textlint-on-edit-crlf-silent-under-load.md) の進捗: 記録が無いときは、依存やビルドが無い扱いか、hook ごと殺されたかを疑う
- `~/.claude/rules/warn-log-on-unexpected-behavior.md`: 想定外の動作は warn に出す。正常に起きる分岐は warn にしない

1220 は、この「別の失敗」がどのくらい起きるかを書いていない。textlint を上げた後は、古い Node を指す dir の中で毎回そこに入る。

## 対応方針 (案。選ぶのは着手する人)

1. **記録する**: `bin/ja-textlint` が、「依存を入れない指定で、textlint が入っていない」と、それ以外の「検査を掛けられない」を別の rc で返す。
   hook は前の方だけを記録なしで扱い、後の方は `ja_lint_warn` で残す
   - rc を読む呼び出し元は 4 種類ある
     - hook の lib (`ja_lint_textlint`)
     - `scripts/ja_textlint_deps.sh` (0 以外を失敗として、rc を文に出すだけ)
     - テスト (`tests/bin/test_ja_textlint.sh` などの rc 3 の assert)
     - rc の説明 (`bin/ja-textlint` の冒頭と skill ja-writing)
   - どちらに新しい値を割り当てるかは実装で決める。依存を入れない指定を付けるのは hook とテストだけなので、そちらに新しい値を割り当てると、手で打つ人の rc は変わらない
   - rc 3 を返す場面は、上の「仕組み」の 5 つ (textlint の側 3 種類・`ja-writing lint` の側 2 つ)。分けた後の rc を、5 つ全部について決める
   - 依存のフォルダが在って textlint が無い形 ([1269](1269-bug-ja-textlint-keeps-broken-deps-dir.md)) は、今は「依存を入れない指定で、textlint が入っていない」と同じ分岐に入る。
     この案だけでは、その形は記録なしのまま残る。記録する側に入れるには、1269 の案 2 の見分けが要る
   - commit の後の hook は、`ja_lint_textlint` が 1 を返した回には、検査を終えた印 (`seen`) を付けない。今の rc 3 では印が付く。
     新しい rc を「記録して 1 を返す」形にすると、当たる dir では印が付かなくなる。同じ中身 (amend したメッセージなど) が次の commit でもう一度検査され、`ja-writing lint` の知らせがもう一度出る。
     印を付けるかどうかは、記録するかどうかと分けて決める
   - 記録に理由も残すなら、標準エラーの 1 行目を足す。古い Node のときの標準エラーは 19 行・11527 バイトあり、3 行目からは依存の中のコードの出力なので、全部は残さない
2. **起動できるようにする**: `bin/ja-textlint` が使う Node を、cwd の dir の指定と無関係に決める
   - skill ja-writing は、`ja-textlint` を「PATH から呼べる (どの repo の中からでも同じ)」と書いている。呼び方の説明で、起きる Node が cwd で変わることは書いていない
   - nodenv なら、起こすときの環境変数で決められる見込み (`NODENV_VERSION` が使えることは、上の実測で見た。`NODENV_DIR` は測っていない)
   - どのバージョンにするか (nodenv の global・dotfiles が名指すバージョン) で、ほかのマシンに入れておく物が変わる。nodenv のほかの道具は仕組みが別。ここはユーザーに聞く
   - 1 と両立する。2 は `.node-version` の形を無くす。global の Node が古い形は残り、1 の記録と `setup.sh` の WARN で分かる。
     node が PATH に無い形も残る。こちらは今でも rc 127 で記録される
3. **知らせに出す**: 1 の rc を受けて、hook の知らせに「textlint を起動できなかった」を 1 行足す。記録は人が開かないと読まれないが、知らせは書いた直後に Claude が読む
   - 書くたびに同じ行が出ないよう、同じ session では 1 回に絞る仕組みが要る

推奨は、1 を先に入れる (小さく、`warn-log-on-unexpected-behavior.md` に合う)。2 は、どの Node を使うかを決めてから。3 は、1 の記録だけで足りるかを見てから決める。

受け入れ条件 (1 を採るとき):

- [ ] textlint を起動できない形 (古い Node・入っていない Node) で hook を起こすと、記録に 1 行残る
- [ ] 依存が入っていないだけのときは、今までどおり記録が増えない
- [ ] rc 3 を返していた 5 つの場面について、分けた後の rc を一覧にし、rc を読む呼び出し元とテストを合わせる
- [ ] commit の後の hook が、記録した回に印 (`seen`) を付けるかどうかを決め、テストで固定する
- [ ] 1220 の設計の 4 に当たる文 (`ja_lint_textlint` のコメント・skill ja-writing・`ja-textlint-on-edit.sh` の「片方の知らせだけが出ない形」) を、変えた動きに合わせる

## 関連ファイル

- `_claude/hooks/lib/ja_lint.sh` (`ja_lint_textlint`・`ja_lint_warn`)
- `_claude/hooks/ja-textlint-on-edit.sh`・`_claude/hooks/ja-textlint-on-commit.sh`
- `bin/ja-textlint` (`ensure_textlint` と、対象を決める補助が失敗したときの終え方)・`bin/lib/ja_textlint_targets.cjs`
- `scripts/ja_textlint_deps.sh`・`tests/bin/test_ja_textlint.sh`・`tests/claude/test_ja_textlint_on_edit.sh`・`tests/claude/test_ja_textlint_on_commit.sh`
- `_claude/skills/ja-writing/SKILL.md`
- 関連 issue: 1220 (記録の決定)・1259 (textlint を上げた記録)・1261 (`setup.sh` の依存の段)・
  [1269](1269-bug-ja-textlint-keeps-broken-deps-dir.md) (依存のフォルダが壊れた形。hook からは同じ出方になる。案 1 だけでは記録されない)

## 進捗

- [x] 対応方針を選ぶ: 案 1 (2027-01-02。ユーザーの承認)。案 2 (textlint を起動できる形へ直す)・案 3 (知らせで伝える) は採っていない
- [x] 実装とテスト

### 起票時の反証レビュー (2027-01-02、sonnet の読み取りだけのサブエージェント 1 体。本文の commit の前)

この issue への指摘は 7 件 (P2 が 4・P3 が 3。P2 の 1 件は 1269 への指摘でもある)。実物で確かめて、7 件とも反映した。

- 直した (P2。共通の指摘): 案 1 に加えて 1269 の推奨の案を入れても、依存のフォルダが壊れた形は記録されない。
  hook からは「依存を入れない指定で、textlint が入っていない」の分岐 (`ensure_textlint`) に入る。1269 の案 2 に rc の分け方を書き、案 1 と関連の欄にも書いた
- 直した (P2): 「node を起動できないときは rc 3」は、node が PATH に無い形では誤りだった。測ると rc 127 で、記録に 1 行残った。概要・仕組み・実測・案 2 を直した
- 直した (P2): rc 3 の場面に、`ja-writing lint` の側の 2 つが抜けていた。仕組みと案 1 に足した
- 直した (P2): 「`cd` で置き場を移さない」は事実と違った (`ja-writing lint` を起こす所などに在る)。textlint を起こす経路に限って書き直した
- 直した (P3): 1220 の引用の出所は「対応方針」でなく「設計」の 4
- 直した (P3): skill ja-writing の「どの repo の中からでも同じ」は、呼び方の説明だった。動きが同じだと書いているようには引かない形にした
- 直した (P3): 案 1 の、commit の後の hook の印 (`seen`) への影響が無かった。案 1 と受け入れ条件に足した

同じレビューは、3 本の issue (1267・1268・1269) と、1259・1261 に足した案内の行を見た。指摘は全部で 13 件 (P1 は 0・P2 が 5・P3 が 8)。
上の 7 件のほかは 6 件で、内訳は 1268: 2 件・1269: 3 件・1261: 1 件 (共通の 1 件は上の 7 件に数えた)。1259 に足した 2 行には指摘が無かった。
1261 の 1 件 (P3) は、「知らせが出ないのに促されない」の項からこの issue への案内が無い、というもの。1261 に 1 行足した。

反証できなかったもの (レビューがコードと文書で照らした範囲):

- `ja_lint_textlint` が記録する rc の範囲
- 依存を入れない指定を付けるのは、hook とテストだけであること
- 1220・`ja_lint.sh` のコメント・1161 からの引用
- 1259 にある Node のバージョンの並び

レビューが確かめていないもの: 実測の表の値 (知らせの件数・標準エラーの大きさ) と、`.node-version` の 9 個の内訳。worktree の外は見ない指示だった。

### 2027-01-02: 実装 (案 1)

commit (件名):

- 「fix(ja-textlint): Markdown の hook が、textlint を起動できないときも記録を残す (issue 1267)」
- 「fix(ja-textlint): hook の記録の理由の欄・印・上限・1 行の大きさを、敵対的レビューの指摘で直す (issue 1267)」
- 「docs(ja-writing): skill に、textlint を起動できないときの記録の読み方と、次に打つものを足す (issue 1267・1269)」

変えた動き:

- `bin/ja-textlint`: 依存を入れない指定で依存のフォルダが無いときの rc を 69 に分けた。掛けられないときは 3 のまま
- `ja_lint_textlint` (`_claude/hooks/lib/ja_lint.sh`): 記録しないのは rc 69 だけにした
- 記録の行に欄を 2 つ足した。hook を起こした cwd (`cwd=…`) と、標準エラーの空でない最初の行 (理由)。
  `bin/ja-textlint` が `-f json` のたびに出す「…は textlint だけを掛け…」の行は理由に採らない
- 欄はバイトで切る (cwd は 300 バイト、理由は 600 バイト。切った欄は終わりを「…」にする)。1 行は、改行を入れて 1024 バイトに収まる
- 欄は、制御文字を空白へ置き換える前に、上限 + 1 字へ切る (置き換えを行の全体へ掛けると、長い行で hook ごと時間の上限で止められる)
- 記録の上限 (65536 バイト) を超えたら、新しい方の 32768 バイトを残す (行の数で残す形をやめた)

受け入れ条件の照合:

- [x] textlint を起動できない形で hook を起こすと、記録に 1 行残る (下の「直した後の実測」)
- [x] 依存が入っていないだけのときは、記録が増えない (`tests/claude/test_ja_textlint_on_edit.sh` の「依存が未導入」の組。rc 69)
- [x] rc の一覧 (下の表)。rc を読む呼び出し元 4 種類を合わせた: hook の lib・`scripts/ja_textlint_deps.sh` の説明の文・テストの rc の assert・rc の説明 (`bin/ja-textlint` の冒頭と skill ja-writing)
- [x] 印の扱いを決めて、テストで固定した (下の表の右の列。`tests/claude/test_ja_textlint_on_commit.sh`)
- [x] 1220 の設計の 4 に当たる文を合わせた: `ja_lint_textlint` のコメント・skill ja-writing の「書いた後に確かめること」・2 つの hook の冒頭の説明

| 場面 (「仕組み」の 5 つ) | 前の rc | 今の rc | hook の記録 | commit の後の hook の印 |
|---|---|---|---|---|
| 依存を入れない指定で、依存のフォルダが無い | 3 | 69 | 残さない | 付ける |
| 同じ指定で、依存のフォルダは在るが textlint を実行できない ([1269](1269-bug-ja-textlint-keeps-broken-deps-dir.md)) | 3 | 3 | 残す | 付ける |
| 対象を決める補助が失敗した (古い Node・入っていない Node) | 3 (textlint の rc が 3 より大きければ、その rc) | 同じ | 残す | rc 3 なら付ける。3 より大きい rc なら付けない |
| 設定か lock が無い・`npm ci` の失敗・npm が無い | 3 | 3 | 残す (hook から届くのは、設定か lock が無いときだけ。残りの 2 つは、依存を入れる起動でだけ起きる) | 付ける |
| `ja-writing lint` のビルドが無い・ビルドできない、検査の前に終わった | 3 | 3 | hook からは届かない (`-f json` は textlint だけを掛ける) | 対象外 |

印の決まり (`ja_lint_textlint` の戻り値で決まる):

- rc 69 (依存が入っていないだけ): 記録せず、印を付ける (前からの動き)
- rc 3 (掛けられない): 記録して、印を付ける。環境を直すまで、同じ中身をもう一度掛けても変わらないため。
  印を付けない形 (この issue の 1 本目の commit) は、掛けられない環境で続けて commit・amend すると、手前の commit の `ja-writing lint` の知らせを commit のたびに出し直した
  (直前 120 秒の commit も検査の対象に入り、印の有無で除くため)。敵対的レビューの指摘で決め直した
- ほかの失敗 (時間切れの 124・textlint の異常終了の 2・126・127): 記録して、印を付けない (次の機会に検査し直す。前からの動き)
- 受け入れたこと: 掛けられない環境を直した後に同じ中身を amend しても、その session では textlint の知らせが出ない (記録には残る)

### 直した後の実測 (2027-01-02)

Markdown を書いた直後の hook (`_claude/hooks/ja-textlint-on-edit.sh`) を、`.node-version` が 3 通りのフォルダで起こした。
直す前の中身 (origin/master) と最終の中身を、続けて測った。記録の置き場は、環境変数 `JA_LINT_LOG` で一時のフォルダへ向けた。

| `.node-version` | 直す前の知らせ | 直す前の記録 | 最終の知らせ | 最終の記録 |
|---|---|---|---|---|
| 22.14.0 (textlint が動く) | textlint の 4 件 | 0 行 | textlint の 4 件 | 0 行 |
| 18.17.1 (入っている。textlint 16.2.6 が動かない) | `ja-writing lint` の 2 件 | 0 行 | `ja-writing lint` の 2 件 | 1 行 |
| 20.14.0 (入っていない) | `ja-writing lint` の 2 件 | 0 行 | `ja-writing lint` の 2 件 | 1 行 |

最終の記録の行 (時刻の欄を除き、欄の区切りのタブを ` / ` で書く。`<フォルダ>` は cwd にした一時のフォルダ):

- 18.17.1: `warn / textlint / rc=3 / 0s / cwd=<フォルダ> / ja_textlint_targets: (0 , t.tracingChannel) is not a function`
- 20.14.0: ``warn / textlint / rc=3 / 1s / cwd=<フォルダ> / nodenv: version `20.14.0' is not installed (set by <フォルダ>/.node-version)``

6 回とも hook の rc は 0 で、標準エラーは 0 バイトだった。本物の記録 (`~/.cache/claude-ja-lint.log`) は、測る前後で時刻と大きさが変わらなかった。
1 本目の commit の時点でも同じ組を測り、同じ結果だった。

手で打つ形も測った (skill ja-writing に足した案内の裏付け)。`.node-version` が 18.17.1 か 20.14.0 のフォルダの中で、`ja-textlint a.md` と `ja-textlint --version` を打った。
どちらも rc 3 で、標準エラーの最初の行に上と同じ理由が出た。別のフォルダ (動く Node が選ばれる) からファイルを絶対パスで渡す形と、
同じフォルダの中で `NODENV_VERSION=22.14.0` を付ける形は、どちらも指摘が出た

記録の 1 行の大きさ (敵対的レビュー 3 体目の指摘で測った):

- bash の `printf … >> file` を 8 本同時に、300 行ずつ足した。1 行が改行を入れて 1024 バイトまでなら、分かれた行・混ざった行は 0 (2400 行のうち)。
  1025 バイトでは 1772 行 (bash 5.3.20) と 1765 行 (`/bin/bash` 3.2.57) が分かれるか混ざった。2500 バイトでは 2362 行と 2214 行
- 欄を字数 (300 字) で切っていた形では、日本語の cwd と理由で 1 行が 1,800 バイトを超えうる。欄を足す前の行は 60 バイトほどだった。
  欄をバイトで切り、1 行を 1024 バイトに収めた
- jq の `gsub` は、当たりの数の 2 乗で遅くなる。制御文字が 1 万個ある 100KB の 1 行で 3.9 秒 (jq 1.8.2 と `/usr/bin/jq` 1.7.1)。同じ形の 1MB は 5 分たっても終わらなかった。
  先に上限 + 1 字へ切ってから置き換える形は、同じ 1MB の行で 0.03 秒。15 通りの入力 (ASCII と 3・4 バイトの字の混在・ちょうど上限・制御文字) で、先に切らない形と出力が一致した (2 つの jq)
- 欄の区切りのタブは、`/bin/bash` 3.2.57 でも Homebrew の 5.3.20 でも同じに出る (4 つ目の引数があればタブと値、無ければ空)
- hook が受け取る環境には `XDG_CACHE_HOME` が無い (Claude Code の process の環境を読んだ)。記録の置き場は `~/.cache/claude-ja-lint.log` になる

textlint の設定を壊して textlint そのものを失敗させる形は、テストに使えなかった。textlint 16.2.6 は、`--config` の指すファイルが壊れている・無い・
無い規則を名指していても、エラーを出さずに rc 0 で進んだ (Node 22.14.0)。テストは、textlint の起動だけを落とす偽の node を使う

### 検査

- `make test-unit PATHS=…` が rc 0 (最終の中身。変えた 9 ファイルを渡した。テスト 8 本と自己テスト 1 本が回り、全体は 108 秒。textlint を動かす 3 本は、`tests/bin/test_ja_textlint.sh` が 43 秒、`tests/claude/test_ja_textlint_on_edit.sh` が 35 秒、`tests/claude/test_ja_textlint_on_commit.sh` が 34 秒。`tests/claude` のほかのテストと `make test-self` は、push の後の CI で見る)
- skill ja-writing の説明: 最終の文で `bin/skill-eval ja-writing` が PASS (`score=1 delta=1 cases=2/2`)。整合チェック (観点を変えて 3 回と、直した後の文に 1 周。sonnet を 1 体ずつ) の指摘 14 件を、実物で確かめて全部入れた。
  内訳は skill の commit の message にある
- 変異 (実装をわざと壊して、狙った assert が落ちることを `bin/mutate-verify-list` で確かめた): 1 本目の commit の時点で 9 本。敵対的レビューの指摘を直した後、最終の中身で 22 本を回し直した。
  どれも狙った assert で落ちた (`mutate-verify-list` の表で rc≠0 が 0 本)。22 本の内訳:
  - 理由の欄 7 本: 案内の行をそのまま採る・cwd を生で書く・字数で切る・切った欄に印を付けない・1 字を 4 バイトとみなす・比で切る・置き換えを切る前に掛ける
  - 記録の上限 6 本: 行の数で残す・途中から始まる行を残す・空の行だけを捨てる・残す分を小さく / 大きくする・上限を小さくする
  - 記録の置き場 4 本: `/dev/null` にする・`.cache` の綴りを変える・`XDG_CACHE_HOME` を見ない・追記の失敗を包まない
  - 印と件数 5 本: 掛けられないときに「終えられなかった」を返す・時間切れのほかは全部印を付ける・`ja-writing lint` の失敗でも印を付ける・記録を 2 行残す (2 か所)

### 敵対的レビュー (2027-01-02。opus の読み取りだけのサブエージェントを、観点を変えて 1 体ずつ、4 体)

この issue の分 (hook の側)。`bin/ja-textlint` の側は 1269 に書いた。

4 体の指摘は合わせて 37 件 (8・14・8・7)。hook の側が 23 件、`bin/ja-textlint` の側が 14 件。ここには hook の側を書く。
指摘は実物 (コードの確認・再現・実測) で確かめてから扱いを決めた。37 件のうち、事実と違っていたものは無かった。

| 周 | 指摘 | 扱い |
|---|---|---|
| 1 (壊す) | 理由の欄が、textlint を起こした後の失敗 (時間切れ・異常終了) では、いつも起こす前の案内の行になる | 直した。案内の行 (「…は textlint だけを掛け…」) を飛ばす。テストは本物の `bin/ja-textlint` を通す |
| 1 | 掛けられない環境で、commit の後の hook が印を付けず、続けた commit と amend で、手前の commit の知らせを出し直す | 直した (決め直し)。rc 3 は記録したうえで印を付ける |
| 1 | 記録の切り詰めが行の数 (200) なので、長い行が続くと上限を下回らない | 直した。新しい方の 32768 バイトを残す |
| 1 | 300 字で切った欄は、パスが途中で切れていても見分けられない | 直した。切った欄は終わりを「…」にする (3 体目の指摘で、字数でなくバイトで切る形にした) |
| 2 (素通り) | 記録の置き場を指定しない形 (本番の形) を、どのテストも通らない | 直した (テスト) |
| 2 | 印を「時間切れのほかは全部付ける」に変えても通る | 直した (テスト。textlint の異常終了の後で検査し直すこと) |
| 2 | `ja-writing lint` を終えられなかった回に印を付けても通る | 直した (テスト) |
| 2 | 記録を書けないとき、標準エラーへ漏れても通る | 直した (テスト) |
| 2 | 記録の上限の数 (65536・32768) を確かめていない | 直した (テスト) |
| 2 | 理由の欄の、端の形を見ていない (cwd の制御文字・ちょうど上限・時間切れの空の理由) | cwd の制御文字は直した (テスト)。残りの 2 つは却下 (下) |
| 2 | commit の後の hook の rc 3 の記録は、件数を見ていない | 直した (テスト。記録の全体を比べる) |
| 2 | CI でテストが走るのは、runner に npm が入っているから (無くなると、textlint のテスト 3 本は skip で緑のまま) | 範囲の外 (前からの形)。`Makefile` の `CI_COMMANDS_REST` に node・npm は無く、workflow に Node を入れる step も無い |
| 3 (並行と中断) | commit の後の hook は、印を付けた後に知らせを出す。その間に時間の上限で止められると、知らせが出ずに印だけが残る | 範囲の外 (前からの順番。この issue は、印を付ける条件だけを変えた)。直すなら、知らせを先に出して印を後に付ける |
| 3 | 記録の書き直しが 2 つ重なると、記録の全部を失いうる。書き直しの最中の追記で、行の断片が残りうる (2 件) | 受け入れ (下) |
| 3 | 長い行の追記は、2 回以上の書き込みに分かれうる | 直した。実測で当たった (上の「直した後の実測」)。欄をバイトで切り、1 行を 1024 バイトに収めた |
| 3 | すぐ直る形の rc 3・69 (フォルダを消している最中など) でも印が付く | 受け入れ (下) |
| 4 (直した差分) | 置き場を指定しない形のテストが、本番で通る枝 (`$HOME/.cache`) を通らない | 直した (テスト)。hook が受け取る環境には `XDG_CACHE_HOME` が無い (Claude Code の process の環境を読んだ) |
| 4 | 記録の全体を 1 行と比べる assert が、混んでいるときに落ちる (`ja-writing lint` の時間切れの行が残る) | 直した (テスト。2 か所を textlint の行だけの比較にした) |
| 4 | 欄の大きさの assert が、字の途中で切った欄を通す | 直した (テスト。理由の欄を文字列ごと比べる) |
| 4 | 記録の切り詰めの fixture で、途中から始まる行が改行 1 バイトだけ | 直した (テスト。途中から始まる行が 367 バイトになる大きさにした) |
| 4 | 一時フォルダのパスが約 280 バイトを超えると、cwd を丸ごと比べる assert が落ちる | 受け入れ (下) |
| 4 | テストのコメントの数が違う (655 バイト。正しくは 654) | 直した (数を書くのをやめた) |

却下・受け入れの理由と、再提起に要るもの:

- 理由の欄の「ちょうど上限」(2 体目): 却下。比較を 1 つずらしても、切れていない欄の終わりが「…」になるだけで、切れたパスを丸ごとのパスと読ませない、という目的は保たれる。
  再提起に要るもの: 1 字のずれで読み誤りが起きる実例
- 「時間切れで理由が空になることを見ていない」(2 体目): 却下。2 つのケースの合成で守られている。案内の行を飛ばすことは、本物の bin を通すケース (textlint の起動だけを落とす偽の node) が見る。
  採る行が無いとき、理由は空で cwd だけが残る。これは、終わらない `ja-textlint` のケース (標準エラーは空) で見ている。
  再提起に要るもの: 2 つのケースがどちらも緑のまま、本物の時間切れの記録だけが崩れる退行の行
- 記録の書き直しの重なり (3 体目の 2 件): 受け入れ。記録は人が読む診断用で、失っても検査の結果は変わらない。重なるのは、上限を越えた追記から書き直しが終わるまでの間に、
  別の hook も記録を足したときだけ。全部を止めるには、lock か、別名で書いて名前を変える形が要る。理由は `ja_lint_warn` のコメントに書いた。
  再提起に要るもの: 実際に空になった・断片が残った記録
- すぐ直る形の rc 3・69 でも印が付く (3 体目): 受け入れ。印を付けない形は、掛けられない環境で続けて commit するたびに知らせを出し直す (1 体目の指摘)。記録には残る。
  `ja_lint_textlint` のコメントに、すぐ直る形も入ることを書いた
- 長い一時フォルダ (4 体目): 受け入れ。macOS の一時フォルダのパスは 70 バイトほど。再提起に要るもの: 一時フォルダのパスが 280 バイトを超える実行環境の実例

4 体目は、欄の切り方 (jq の `field`・`shrink`) を壊す入力を見つけられなかった (上限を超える出力・先に切る形と切らない形の違い・タブと改行の残り・遅くなる入力・jq 1.7.1 と 1.8 の違い)。
4 体目が「確かめていない」と挙げた、bash 3.2 での欄の区切りは測った: `/bin/bash` 3.2.57 と Homebrew の 5.3.20 のどちらも、4 つ目の引数があればタブと値、無ければ空になる。
4 体目が読まなかった範囲: `tests/claude/test_ja_textlint_on_edit.sh` と `test_ja_textlint_on_commit.sh` の、差分に入っていない節の一部。

### 統合の後の確認 (2027-01-02)

- 8 本の commit を master へ統合した。本体の checkout (`~/dotfiles`) は origin と同じ commit になった
- 本体の checkout の hook (`~/dotfiles/_claude/hooks/ja-textlint-on-edit.sh`。Claude Code が起こす実体のパス) を、「直した後の実測」と同じ 3 通りのフォルダで直に起こした。
  22.14.0 は textlint の知らせ 4 件で、記録は 0 行。18.17.1 と 20.14.0 は `ja-writing lint` の知らせ 2 件で、記録は 1 行 (rc=3 と理由)。
  本物の記録 (`~/.cache/claude-ja-lint.log`) は、測る前後で時刻と大きさが変わらなかった
- CI: 統合した先端の commit (`docs(issues): 1267・1268・1269 の実装・検査・敵対的レビューの結果を進捗に書く`) の run で、Tests・Lint・Issues が success。Tests と Lint は、GitHub の runner が付かずに始まらなかった job が 1 つずつあり、起動し直した 2 回目で通った (中身の失敗ではない)
- 見ていないもの: Claude Code の session が起こした hook で、失敗の経路が起きたときの記録 (この session の cwd では textlint が動く)。
  次に起きたときの記録の cwd の欄を読めば、下の「確かめていないこと」の 1 つ目が決まる

### 確かめていないこと (起票の時から残るもの)

- Claude Code が hook を起こすときの、プロセスの cwd。記録に cwd が残るようになったので、次に起きたときの記録で確かめられる
- nodenv のほかの道具 (asdf・mise・volta など) で node を選ぶマシンでの動き
- commit の後の hook を、実機の古い Node で起こした値。テストは、rc を返す偽の `bin/ja-textlint` で確かめている

### 残り

- 案 2・3 は採っていない。古い Node を指す dir の中では、今も textlint の知らせは出ない。出ないことが記録から分かるようになった
- この直しから rule を足した (2027-01-03): `.claude/rules/shell-append-one-write-per-line.md` (複数の process が追記するファイルへ shell で書く行の大きさ)。
  実測は `docs/shell-append-write-unit-2027-01-02.md`。経過は issue 1281
