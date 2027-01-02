# 1261 (human): textlint を 16.2.6 に上げた後、ほかのマシンで ja-textlint を 1 回打つ

起票日: 2027-01-01
期限: 2027-01-08

## 概要

2027-01-01 に textlint を 16.1.4 から 16.2.6 に上げ、`_claude/skills/ja-writing/textlint/package-lock.json` が変わった。
textlint の依存は、lock の中身から決まる名前の dir (`~/.cache/ja-textlint/<lock の hash>/`) に、マシンごとに入れる。
dotfiles を pull しただけのマシンには、新しい lock の依存が無い。
Markdown を書いたときの hook と、commit の後の hook は依存を入れない。入れるまで、textlint の 2 規則の知らせが出ない。

起票したときの手順は「マシンごとに、pull の後で `ja-textlint -v` を 1 回打つ」だった。
同じ日に、この手順を `setup.sh` の段と、シェルを開いたときの案内に置き換えた (下の「決着」)。今の手順は「案内が出たら `setup.sh` を打つ」。

## 人が要る理由 (起票時)

- 上げたセッションからは、ほかのマシンに届かない。どのマシンで dotfiles を使っているかも、このセッションからは分からない
- 機械で済ませたもの: 上げたマシンには入れた (2027-01-01)。依存が無いときに何が出なくなるかは、下のとおり測った

## 確かめた値 (2027-01-01。起票時)

- lock の hash (`shasum -a 256 <lock> | cut -c1-16`): 上げる前は `84e7cd27282d4c59`、上げた後は `aaf3e8dff46f817e`
- 新しい lock の依存が無い状態を作り、Markdown を書いたときの hook を 1 回起こした (依存の置き場だけを、空の dir に向けた)。
  書いたのは `既定値を潰す。` の行と、表示されない太字の行の 2 つ
  - 依存がある: 知らせは 4 件 (`既定`・`潰す`・太字が 2 件)
  - 依存が無い: 知らせは 1 件 (ja-writing lint の太字)。`既定`・`潰す` の知らせは出ない。
    標準エラーと記録 (`~/.cache/claude-ja-lint.log`) のどちらにも何も出ず、依存も入らない
- 出なくなるのは、textlint の自作の 2 規則 (`ja-ai-vocabulary`・`ja-bold-not-rendered`) の知らせ。ja-writing lint の知らせは続く
- hook が依存を入れないのは、もとからの決まり (`_claude/hooks/lib/ja_lint.sh` の冒頭。編集のたびに npm を走らせないため)。
  `tests/claude/test_ja_textlint_on_edit.sh` が「依存が未導入なら textlint の知らせを出さない」「依存が未導入でも入れない」を見ている

## 手順 (マシンごと)

1. dotfiles を最新にする

   ```sh
   ~/dotfiles/scripts/pull_main_checkout.sh
   ```

2. 端末で新しいシェルを開く。`setup.sh` の再実行を促す文が出る (下の「シェルに出る文」の 1 行目。`setup.sh` を一度も打っていないマシンでは 2 行目)。
   `setup.sh` に段を足したために出る、前からある案内。照合は裏で走り、結果は次のプロンプトで出る。出なければ Enter を 1 回押す

3. 案内のとおり `setup.sh` を打つ。終わりの近くに次の行が出れば、依存が入り、記録もできている

   ```
   ja-textlint: textlint v16.2.6
   ```

   初めて入れるマシンでは、その上に `ja-textlint: textlint を入れる (…/ja-textlint/aaf3e8dff46f817e)` と npm の行 (`added 347 packages`) が出る

シェルに出る文は次の 3 つ。1 行目は `setup.sh` が変わったとき (今回) に、2 行目は `setup.sh` を一度も打っていないマシンで出る。
3 行目は、次に lock が変わったときに出る。どれも `setup.sh` を打つ。

```
[dotfiles] setup.sh が更新されています。'sh ~/dotfiles/setup.sh' を再実行してね。
[dotfiles] setup.sh を未実行のようです。'sh ~/dotfiles/setup.sh' を実行してね。
[dotfiles] ja-textlint の依存 (textlint) が更新されています。'sh ~/dotfiles/setup.sh' を再実行してね。
```

### 期待と違ったとき

- 手順 1 が `error: cannot rebase: You have unstaged changes.` で止まったら、`git -C ~/dotfiles status --short` で変わっているファイルを見る。
  `_claude/settings.json` だけなら、Claude Code が `/model` などの選択を書き込んだ差。人が `make -C ~/dotfiles pull` を打つ
  (その選択を `~/.claude/settings.local.json` へ移してから pull する道具。移すと、そこにある前の選択は上書きされる)。
  ほかのファイルが変わっていたら、`git reset` はせず、Claude へ知らせる。`make pull` でも同じ形で止まったときも知らせる (移されないキーが変わっている)。
  上げたマシンでも、2027-01-01 にこの形で止まった (別のセッションで `/model` の選択を保存した後だった)。
  取り込む差分に関係の無い変更で止まらないようにする変更は、[1248](../1248-feat-pull-main-checkout-tries-fast-forward-first.md) にある (未着手)
- 手順 3 で `WARN: ja-textlint の依存を入れて起動を確かめられなかった` と出たら、その上の行に理由が出ている。
  `~/dotfiles/scripts/ja_textlint_deps.sh` を単体で打つと、その段だけをやり直せる (`--help` に結果の読み方がある)
  - `ja-textlint: npm が無い (node を入れる)`: node と npm を入れてから打ち直す
  - `ja_textlint_targets: (0 , t.tracingChannel) is not a function` の行と長いコードの行: Node が古い。
    16.2.6 は、16・18・19 系の古い Node では起動しない (16.1.4 は動いていた。確かめたバージョンは 1259 の進捗の「textlint を 16.2.6 に上げた」)。
    `cd ~/dotfiles && node --version` を見て、22.12.0 以上 (textlint が宣言する下限) にする。
    Node を上げられないマシンでは、hook の textlint の知らせは出ないままになる (ja-writing lint の知らせは続く)。Claude へ知らせる
  - `ja-textlint: npm ci に失敗した`: npm の出力を Claude へ知らせる
- 手順 3 で `ja-textlint: textlint v…` の行と上の WARN のどちらも出なければ、古い dotfiles の `setup.sh` を打っている (この段を足す前のもの)。手順 1 からやり直す
- 上のどれにも当たらないときと、上のとおりにしても直らないときは、Claude へ知らせる。
  この issue は done に移してある。Claude はこの issue を open に戻し (`issues/` の直下へ)、出た文と打ったコマンドを進捗に書く

## 関連

- [1259](../1259-human-dismiss-glob-dependabot-alerts.md): textlint を上げた経緯 (進捗の「textlint を 16.2.6 に上げた」)
- `scripts/ja_textlint_deps.sh` (依存を入れて起動を確かめ、lock の sha256 を記録する。`setup.sh` が呼ぶ)
- `_zshrc` の「適用スクリプトの実行漏れ検出」の節 (lock と記録を比べ、`setup.sh` の再実行を促す)
- `bin/ja-textlint` (`ensure_textlint`。lock の hash の dir に `npm ci` で入れる)
- `_claude/hooks/lib/ja_lint.sh` (`ja_lint_textlint`。`JA_TEXTLINT_NO_INSTALL` を付けて起こす)
- lock が変わるたびに同じことが起きる。2027-01-01 の js-yaml の更新でも、hash は `3a4a1154f847a56c` から `84e7cd27282d4c59` に変わった

## 進捗

- [x] 上げたマシン (1 台目): 2027-01-01 に入れた
- ほかのマシン: 台数を数えて追うのをやめた。pull の後のシェルの案内が、マシンごとに `setup.sh` を促す (下の「決着」)
- [x] 統合の後の確認: 2027-01-02 に済んだ (末尾の「統合の後」)。同じ日に done へ移した

### 起票時の反証レビュー (2027-01-01、sonnet 1 体)

指摘は 6 件 (1259 に足した節の分を含む)。実物で確かめて、6 件とも本文に入れた。

- 直した (P1): 「textlint 16 は Node 22.12.0 以上が要る (16.1.4 のときから同じ)」と書いていた。宣言は同じでも、16.2.6 は古い Node で起動しなくなっていた。
  入っている Node 11 個で測り、1259 の進捗に書いた。この issue の「期待と違ったとき」は、実際に出る文に直した
- 直した (P2): `npm ci に失敗した` のときに Node を見る、と書いていた。古い Node で出るのは別の文 (`tracingChannel is not a function`) だった
- 直した (P2。1259): 「動きが変わらないことは確かめた」は広すぎた。比べたのは lint の出力で、`--fix` の経路には差があった
- 直した (P3。1259): 手順 2 の理由の文の「直った 15.0.14」は、alert 41 だけの値だった (40 は 15.0.5)
- 直した (P3): 手順 3 の、依存が無いときの出力は 2 行だった
- 直した (P3): 終える条件の「マシンの全部」は、台数がどこにも無く判定できなかった。台数をユーザーが書く、と足した

壊せなかったもの: hook に依存を入れる経路が無いこと・pull の後に入れ直す仕組みが無いこと・hook の知らせの 4 件と 1 件・hash の 3 つ・手順の文言。
1259 の数 (34 パッケージ・950 本・9683 件・21 規則・7329 行・211 件・4 ファイル・内部の 5 ファイル) と、alert 33・34・36・40・41 の範囲も壊せなかった。
既にある issue と決定は、語で探した範囲では見つからなかった (当たった行を見ただけで、各 issue の本文は読んでいない)。

### 決着 (2027-01-01): 手で打つ手順を、setup.sh の段とシェルの案内に置き換えた

ユーザーから「`setup.sh` でカバーできないのか」と聞かれ、次の形にした。マシンごとの進み具合を人が追わなくてよくなったので、統合の後の確認 (末尾の「統合の後」) が済んだ 2027-01-02 に、この issue を done へ移した。

- `setup.sh` が `scripts/ja_textlint_deps.sh` を呼ぶ。この script は `~/dotfiles` の lock の依存を入れ、`ja-textlint --version` で起動を確かめる。
  起動できたら、その lock の sha256 を `~/.local/state/dotfiles/ja-textlint-lock.sha256` に記録する
- `_zshrc` の「適用スクリプトの実行漏れ検出」に、lock とこの記録の組を登録した (`setup.sh` と `mac/karabiner.json` に前からある仕組みに、1 件足した)。
  記録があり、lock の中身が記録と違えば、シェルを開いたときに `setup.sh` の再実行を促す
- 監視の 3 件が通る関数 (`_zshrc` の `_dotfiles_check_bg`) は、sha256 を取れなかったときを「lock と記録が同じ」と同じに扱っていた。
  そのとき記録の時刻を新しくするので、監視の対象がもう一度変わるまで比べなくなる。
  取れなかったときは記録に触らず、更新の案内とは別の文を出す形に直した (`[dotfiles] <パス> の sha256 を取れず、更新を確かめられませんでした …`)。
  前からある 2 件の監視 (`setup.sh`・`mac/karabiner.json`) も同じ動きになる
- 起票時に「壊せなかったもの」に数えた「pull の後に入れ直す仕組みが無いこと」は、この変更で変わった

状態ごとの動き:

| 記録 | 依存 | `setup.sh` の段 | シェルを開いたとき (lock の案内) | hook の textlint の知らせ |
|---|---|---|---|---|
| 無い | 無い (初めてのマシン) | 入れて確かめ、記録する。失敗したら WARN を出し、記録しない | 何も出ない | 出ない |
| 無い | ある (手で入れただけ) | 確かめて記録する | 何も出ない | 出る |
| lock と同じ | ある | 確かめて、同じ記録を書き直す | 何も出ない | 出る |
| lock と同じ | 無い (依存の dir を消した) | 入れ直す | 何も出ない | 出ない |
| lock と違う (pull の後) | 無い | 入れて確かめ、記録を更新する | `setup.sh` の再実行を促す | 出ない |
| lock と違う | ある (手で `ja-textlint` を打った) | 確かめて記録を更新する | 促し続ける (`setup.sh` を打つまで) | 出る |

確かめた値 (2027-01-01。上げたマシン):

- 本物の `bin/ja-textlint` と npm で、`scripts/ja_textlint_deps.sh` を 3 通りに打った。依存の置き場と記録の置き場は、使い捨ての dir に向けた
  (本物の `~/.cache/ja-textlint/` と `~/.local/state/dotfiles/` には書いていない)

  | 状態 | rc | 標準出力 | 標準エラー | 記録 |
  |---|---|---|---|---|
  | 依存が無い | 0 (2 秒) | `ja-textlint: textlint v16.2.6` | `ja-textlint: textlint を入れる (…/ja-textlint/aaf3e8dff46f817e)` と `added 347 packages in 1s` | lock の sha256 と同じ |
  | node と npm が PATH に無い | 1 | 無し | `ja-textlint: npm が無い (node を入れる)`、`ja-textlint: textlint が無いので引数を読めず、ja-writing lint は掛けない (--version)`、`ja_textlint_deps: ja-textlint を起動できない (rc=3。理由は上の行)` | 作らない |
  | 依存がある | 0 (0〜1 秒) | `ja-textlint: textlint v16.2.6` | 0 行 | lock の sha256 と同じ |

  所要は整数の秒の差で、2 回測った。「依存が無い」の 2 秒は、npm が tarball を手元に持っている状態の値。初めてのマシンでは、取りに行く分だけ長い (入った依存は 136MB)
- テスト
  - `tests/scripts/test_ja_textlint_deps.sh` (17 件)
  - `tests/zshrc/test_dotfiles_check_result_ownership.sh` の節 8・9 (8 件)
  - `tests/setup/test_setup.sh` (段を飛ばした行が出ること)
- 実装をわざと壊して、狙った検査が落ちることを 28 通りで確かめた (`bin/mutate-verify-list`)。内訳は script が 16、`_zshrc` が 6、`setup.sh` が 6。一覧は commit message にある
- 統合の後に、本体の checkout から script を打った結果は、末尾の「統合の後」に書いた

確かめていないこと:

- ほかのマシンで案内が出て、依存が入ること (このセッションからは届かない)
- 本物のシェルで lock の案内が出ること。次に lock が変わるまで起きない。
  `_zshrc` の登録の文を抜き出し、本物の script と組で動かすテスト (`tests/zshrc/test_dotfiles_check_result_ownership.sh` の節 8) で確かめた範囲に留まる

残る制約 (案内と実際がずれる形。上の 3 つは `scripts/ja_textlint_deps.sh --help` にも書いた。起動に失敗し続ける形は、`--help` の rc 1 の説明にある):

- 促されない: 記録の後に依存の dir (`~/.cache/ja-textlint/<lock の hash>/`) を消したとき。
  一度も記録していないマシン (npm が無い・初回の段が失敗した) も促されない。`setup.sh` の出力に WARN が出るだけになる。
  `setup.sh` は自分の記録を書き終えるので、`setup.sh` の案内も出なくなる
- 促され続ける: lock が変わった後に、手で `ja-textlint` を打って依存を入れただけのとき (`setup.sh` を打つと消える)。
  前の記録があるマシンで、起動に失敗し続けるとき (Node が古いなど。`setup.sh` の WARN の上の行に理由が出る)
- 入らない: 依存の dir が、textlint を起動できない形で残っているとき。`bin/ja-textlint` (`ensure_textlint`) は、dir が在ると、入れ直したものを使わずに捨てる。
  段は rc 1 と WARN になる。その dir を消してから打ち直す (`bin-links=false` で入れたなら、先にその設定を外す。残っていると同じ dir ができる)。
  この形になる経路を 2 つ確かめた。`bin/ja-textlint` は直していない
  - dir の中身を消した: 一時の置き場に空の dir を置き、偽の npm で 2 回打った。2 回とも npm を起こし、dir は空のままだった
  - npm の `bin-links=false` (`~/.npmrc` か環境変数 `npm_config_bin_links`) で入れた: 本物の npm で確かめた。`npm ci` は rc 0 で `added 347 packages` と出るが、
    `node_modules/.bin/textlint` ができない。その dir が公開され、変数を外した 2 回目も入れ直さなかった (上げたマシンの設定は `bin-links=true`)
  - → [1269](../1269-bug-ja-textlint-keeps-broken-deps-dir.md) に起こした (2027-01-02。`bin/ja-textlint` の側を直す案)
  - → 1269 で直した (2027-01-02)。依存のフォルダの中の textlint の実行ファイルを実行できないときは、入れ直さずに、消すフォルダのパスを出して rc 3 で終わる。`bin-links=false` で入れたものは公開しない (入れかけを消して rc 3 で終わる。設定を外して打ち直すと入る)
- 見逃す: script が lock の sha256 を 2 回目に取った後から、記録を書き終えるまでの間に、pull が lock を変えたとき。
  古い sha256 が新しい時刻で残り、時刻の比較で止まる。
  1 回目から起動の間に変わった分は、2 回目と比べて検出する。
  `_zshrc` が、lock と記録が同じときに記録の時刻を新しくする所にも同じ窓がある。前からある 2 件の監視 (`setup.sh`・`mac/karabiner.json`) も同じ形。
  pull と重なって案内が出なかった実例が出たら、記録の時刻を lock の時刻に揃える
- 止まる: `npm ci` に時間の上限は無い。npm が返らないと、`setup.sh` はこの段で止まる。Ctrl-C で抜けると、lock の記録も、`setup.sh` が最後に書く自分の記録も書かれない。
  次のシェルで、打つきっかけになった案内がもう一度出る。上限を付けない理由は `setup.sh` のコメントに書いた。
  上限 3 秒で `bin/ja-textlint --version` を止めると、キャッシュに入れかけの `.staging.*` が残った
- 知らせが出ないのに促されない: 古い Node を指す repo の中で Markdown を書いたとき (nodenv は cwd の `.node-version` で Node を選ぶ)。
  hook は cwd の Node で textlint を起こすので起動に失敗し、記録なしで知らせが出ない。script は `~/dotfiles` へ移ってから起こす。
  そこで選ばれる Node が新しければ、script は成功して記録し、案内も出ない。
  [1259](../1259-human-dismiss-glob-dependabot-alerts.md) の進捗に同じ事実がある。この変更では扱っていない
  - → [1267](../1267-bug-ja-lint-hook-silent-when-textlint-cannot-start.md) に起こした (2027-01-02。マシンに入っていない Node を指す `.node-version` でも同じ出方になる)
  - → 1267 で直した (2027-01-02)。hook の記録に 1 行残る (rc・cwd・理由)。知らせは今も出ない (1267 の案 2・3 は採っていない)

### 敵対的レビュー (2027-01-01、opus の読み取りだけのサブエージェント 1 体を 2 周)

指摘は、実物で裏を取ってから採るかを決めた。

1 周目 (script・`setup.sh` の段・`_zshrc` の登録・テスト): P1 は 0 件、P2 が 4 件、P3 が 5 件。直したのは 6 件、採らなかったのは 3 件。

- 直した (P2): `_dotfiles_check_bg` が、sha256 を取れなかったときを「同じ」と扱い、記録の時刻を新しくする。失敗する偽の `shasum` で再現した (上の「決着」の 3 つ目)
- 直した (P2): テストが `XDG_STATE_HOME` を必ず設定していて、設定していないときの置き場 (`~/.local/state`) を一度も通らない。
  直す前のテストに、置き場の文字列を変える壊し方を当てて、緑のままなのを確かめた。設定を外した形の検査を 2 本足した
- 直した (P2): `setup.sh` の段が常に飛ばされる退行を、どのテストも通す (呼ぶ行が在るかを字面で見ていた)。
  段を抜き出し、偽の script と組で起こす検査に替えた (呼ぶ・飛ばす・失敗しても続ける)
- 直した (P3): Bench の paths の例外に足した行の位置で、隣の行の「同上」の指す先が変わっていた
- 直した (P3): 節 8 の補助の関数が途中で抜けると、テストは理由を出さずに止まる
- 直した (P3): この issue の「pull の後に入れ直す仕組みは無い」が古くなる (この書き直しで直した)
- 採らなかった (P2): `bin/ja-textlint` の `ensure_textlint` が、依存の dir が在って textlint が無いと、入れ直したものを捨てる。再現した。
  前からある動きで、この変更の範囲 (`setup.sh` の段と案内) の外にある。上の「残る制約」の「入らない」に書いた
- 採らなかった (P3): sha256 を取った後から記録を書き終えるまでの窓と、記録を直接書くこと (途中の失敗で、前の記録が空で新しい時刻のファイルになる)。
  窓は「残る制約」の「見逃す」のとおり。直接書くことは、1 度は別の名前で書いて改名する形に直したが、2 周目の指摘で戻した (下)
- 採らなかった (P3): `npm ci` に時間の上限を付ける。「残る制約」の「止まる」のとおり

2 周目 (1 周目の直しの差分): P1・P2 は 0 件、P3 が 3 件。直したのは 2 件、採らなかったのは 1 件。

- 直した (P3): 改名の形だと、記録のパスが dir のときに `mv` がその中へ移して成功し、書けていないのに rc 0 になる。再現した (直接書く形は rc 1)。直接書く形に戻した。
  途中の失敗で前の記録が空になっても、そこに来るのは今の lock の依存を入れて起動を確かめた後なので、案内が出ないのは正しい。次に lock が変われば、空の記録とは違うので案内が出る (script のコメントに書いた)
- 直した (P3): 改名の理由のコメントが、害の無い場面を害として書いていた。上と一緒に消した
- 採らなかった (P3): npm の `bin-links=false` で入れると、起動できない dir が公開される。本物の npm で再現した。1 周目の「入らない」と同じ場所の前からある動きで、
  人が中身を消さなくても起きる経路が分かった。「残る制約」の「入らない」に足した

3 周目は回していない。2 周目の後の直しは、判定の処理を足していない (改名をやめて、1 周目で読まれた直接書く形に戻した)。
記録のパスが dir のときの rc と、改名の形に戻すとテストが落ちることは、実物で確かめた。

壊せなかったもの (2 周の合計):

- script と記録: lock のパスと記録の名前の一致・worktree の写しから打つ形・lock を元に戻す形・同時に 2 本打つ形・`/bin/bash` 3.2・`--help` の文と rc
- シェルの監視: 記録が無いときと lock が古いときに子プロセスを起こさないこと・端末の無い起動と bench の環境・案内の文のパスの縮め方 (zsh のオプション 7 通りと HOME 5 通りの組)
- `setup.sh` とテスト: 段の失敗の後も最後まで進むこと・テストが本物の HOME や npm に出ないこと・足したテストの抜き出し・偽の `shasum` が監視の処理に届くこと

### 書き直しの反証レビュー (2027-01-02、sonnet 1 体)

指摘は 13 件 (P1 が 2・P2 が 7・P3 が 4)。実物で確かめて、12 件を直した。残る 1 件 (一覧は commit message にある) は、統合の commit で満たす。

- 直した (P1): 「`ja-textlint: textlint v16.1.4` と出たら dotfiles が古い」の枝は起こりえない。この形の行を出すのは新しい script だけで、script を持つ checkout の lock は 16.2.6 以降。
  「行と WARN のどちらも出なければ古い」に直した
- 直した (P1): `bin-links=false` で入れた dir は、設定を外さずに消すと、同じ形でもう一度できる。issue と script の `--help` に、先に設定を外すと書いた
- 直した (P2): Ctrl-C の後に出るのは、打つきっかけになった案内 (`setup.sh` の案内とは限らない)
- 直した (P2): 「促され続ける」の起動に失敗し続ける形は、前の記録があるマシンだけ。記録の無いマシンで失敗すると「促されない」になる
- 直した (P2): 残る制約に 6 つ目 (古い Node を指す repo の中では、知らせが出ないのに促されない) を足した
- 直した (P2): 手順 2 の文は、開いた直後に出ないことがある (Enter を 1 回押す)。`setup.sh` を一度も打っていないマシンの文も並べた
- 直した (P2): 「統合の後」の節が無かった (下に置いた)
- 直した (P2): 「この issue を閉じる」と書いたのに、閉じる段取りが無かった (統合の後の確認が済んだら done へ移す、と書いた)。
  題は起票時のまま残した (ファイル名と揃う。手順を置き換えたことは概要に書いてある)
- 確かめた (P2): 「一覧は commit message にある」は、統合する commit の message に入れてから push する
- 直した (P3): `make pull` は `~/dotfiles` の外から打てない (`make -C ~/dotfiles pull`)。それでも止まる形 (移されないキーが変わっている) を足した
- 直した (P3): 「見逃す」の窓は、sha256 を 2 回目に取った後から
- 直した (P3): `--help` の「促され続ける」は手で打った形だけ (起動に失敗し続ける形は rc 1 の説明にある、と書いた)
- 直した (P3): Node を上げられないマシンの扱いが、書き直しで消えていた (戻した)

反証できなかったもの: 決着の 4 項・状態の表の 6 行・確かめた値の表の標準エラーの文・テストの件数 (17 件・8 件)・レビューの全数。
日付・バージョン・hash と、private な情報の混入も反証できなかった。

### 統合の後 (2027-01-02)

統合した commit は「feat(setup): setup.sh が ja-textlint の依存を入れ、lock の変更を zshrc が知らせる」。origin/master と、上げたマシンの本体の checkout に入った。

上げたマシンで、本体の checkout から `~/dotfiles/scripts/ja_textlint_deps.sh` を 1 回打った。本物の置き場 (`~/.cache/ja-textlint/` と `~/.local/state/dotfiles/`) に書く形で、`setup.sh` を丸ごとは打っていない。

| 見たもの | 値 |
|---|---|
| rc と所要 | 0 (1 秒) |
| 標準出力 | `ja-textlint: textlint v16.2.6` |
| 標準エラー | 0 行 |
| 記録 (`~/.local/state/dotfiles/ja-textlint-lock.sha256`) | lock の sha256 と同じ。先頭 16 桁の `aaf3e8dff46f817e` は、依存の dir の名前と合う |
| 依存の dir (`~/.cache/ja-textlint/` の下) | 4 つのまま。増えも減りもしていない (依存は前の日に入れてあった) |
| hook と同じ起こし方 (`JA_TEXTLINT_NO_INSTALL=1 bin/ja-textlint --version`) | rc 0、`v16.2.6`、標準エラー 0 行 |

上げたマシンでも、`setup.sh` の記録 (`~/.local/state/dotfiles/setup-sh.sha256`) は今の `setup.sh` と違う。先頭 16 桁は、記録が `a07cdd6a33f5d83e`、今の `setup.sh` が `568cd6afb1521b26`。
`setup.sh` は記録より新しく、中身も違う。手順 2 の「setup.sh が更新されています」を新しいシェルに出す条件はそろっている (実際のシェルでは見ていない)。
人が `sh ~/dotfiles/setup.sh` を打つと、`setup.sh` が自分の記録を書き直し、出なくなる。
依存と lock の記録は上のとおりそろっているので、打つまでの間も hook の textlint の知らせは出る。

CI (GitHub Actions) の、統合した commit の run の結論は次のとおり。

- Tests: success (run 53212444061 の 3 回目)。runner が付かずに始まらなかった job があり、`bin/ci-log -w` が 2 回起動し直した
- Lint: success (run 53212444028)
- Bench: 統合した commit の run (53212444071) は取り消された。後の push の run (53220457317) ができた 2 秒後で、`bench.yml` は同じブランチの前の run を取り消す設定 (`cancel-in-progress`)。
  後の run は統合した commit を含み、1 回目の結論が success。間に入った commit は nvim の変更と文書で、zsh の計測に関わるパス (`_zshrc`・`zshlib/`・`tests/zshrc/`・ベンチの道具) を変えていない。
  結論の 1 分後に、この run の nvim の job だけが起動し直された (2 回目)。このセッションの操作ではない。
  1 回目の nvim の job は、環境の比が 0.75 で `trusted=no` だった。
  zsh の job は 1 回目の結果のままで、下の値もそこから取った

Bench の zsh の job の値は次のとおり (単位は ms。`gh run view <run> --log` の `metric=` の行から取った)。

| run | startup | first_command | prompt_lag |
|---|---|---|---|
| 前 (直近の成功 5 run。古い順) | 35.8 / 34.1 / 40.6 / 38.6 / 43.3 | 168.0 / 159.4 / 201.5 / 184.2 / 196.9 | 28.7 / 20.5 / 21.7 / 18.8 / 21.4 |
| 後 (run 53220457317 の 1 回目) | 40.7 | 187.0 | 21.5 |
| 予算 (`tests/zshrc/bench_budgets.ci`) | 55 | 300 | 35 |

3 つとも、前の 5 run の最小と最大の間にある。前の 5 run は 52463921009・52489166480・52567658822・53069526226・53134874605。
zsh の job には較正器が無い (`bench_env_shift` の行が出ない) ので、判定は予算だけになる。
この計器が見つけるのは 1.6 倍ほどの退行で、数 ms の差は run ごとの揺れと見分けられない (予算のファイルの冒頭)。「遅くなっていない」と言えるのは、その粗さまで。

確かめていないことは、上の「確かめていないこと」の 2 つのまま: ほかのマシンで案内が出て依存が入ること・本物のシェルで lock の案内が出ること。
