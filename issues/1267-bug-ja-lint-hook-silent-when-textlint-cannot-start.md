# 1267 (bug): Markdown の hook が、textlint を起動できないときも記録を残さずに知らせを出さない

> 🚨 **担当中: kojiM3MBP (glogx)**（2027-01-02〜）

起票日: 2027-01-02

## 概要

hook は 2 つある。Markdown を書いた直後の `_claude/hooks/ja-textlint-on-edit.sh` と、commit の後の `_claude/hooks/ja-textlint-on-commit.sh`。
どちらも、textlint を起動できないと、textlint の知らせ (自作の 2 規則) を出さない。
起動できない形のうち、`bin/ja-textlint` が rc 3 で終わるものは、記録 (`~/.cache/claude-ja-lint.log`) にも何も残らない。
node が PATH に無い形だけは rc 127 で終わり、記録に残る。
`ja-writing lint` の知らせは今までどおり出るので、知らせが減ったことに気づく手がかりが無い。

起動できない形を 2 つ測った (2027-01-02)。cwd の `.node-version` が、textlint 16.2.6 の動かない古い Node を指す形と、マシンに入っていない Node を指す形。
どちらも知らせは 4 件から 1 件に減り、記録は 0 行だった。このマシンの `.node-version` 9 個のうち 2 個は、後の形に当たる。

hook が `bin/ja-textlint` の rc 3 を記録しないのは、[1220](done/1220-feat-ja-writing-check-commit-text.md) で決めた動き。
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
  [1259](1259-human-dismiss-glob-dependabot-alerts.md) の記録では、glob 14.0.9 の呼ぶ `tracingChannel` が、16.16.0・16.20.2・18.16.0・18.17.1・19.3.0 に無い。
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
- `setup.sh` の依存の段 ([1261](done/1261-human-run-ja-textlint-once-on-other-machines.md)) は、`~/dotfiles` を cwd にして起動を確かめる。
  古い Node を global にしたマシンでは、この段が WARN を出す。cwd ごとの `.node-version` は見ない

### 既にある決定

- 1220 の「設計」の 4:「依存やビルドが無いだけのとき (普段から起きる。`ja-textlint` の rc 3・`ja-writing lint` の rc 2) は残さない。同じ rc を返す別の失敗も記録に出ない」
- `ja_lint_textlint` のコメント:「rc=3 は記録しない。ja-textlint は「対象を決められない」ときも 3 を返すので、その失敗は記録に出ない」
- [1161](done/1161-test-ja-textlint-on-edit-crlf-silent-under-load.md) の進捗: 記録が無いときは、依存やビルドが無い扱いか、hook ごと殺されたかを疑う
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

- [ ] 対応方針を選ぶ
- [ ] 実装とテスト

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
