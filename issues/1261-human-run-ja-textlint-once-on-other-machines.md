# 1261 (human): textlint を 16.2.6 に上げた後、ほかのマシンで ja-textlint を 1 回打つ

起票日: 2027-01-01
期限: 2027-01-08

## 概要

2027-01-01 に textlint を 16.1.4 から 16.2.6 に上げ、`_claude/skills/ja-writing/textlint/package-lock.json` が変わった。
textlint の依存は、lock の中身から決まる名前の dir (`~/.cache/ja-textlint/<lock の hash>/`) に、マシンごとに入れる。
dotfiles を pull しただけのマシンには、新しい lock の依存が無い。
Markdown を書いたときの hook と、commit の後の hook は依存を入れない。入れるまで、textlint の 2 規則の知らせが出ない。
dotfiles を使うマシンごとに、pull の後で `ja-textlint -v` を 1 回打つ。

## 人が要る理由

- 上げたセッションからは、ほかのマシンに届かない。どのマシンで dotfiles を使っているかも、このセッションからは分からない
- 打つのは人でなくてもよい。そのマシンの Claude のセッションに頼めば済む (打つコマンドは 1 本で、`~/.cache` に依存を入れるだけ。消すものは無い)
- 機械で済ませたもの: 上げたマシンには入れた (2027-01-01)。依存が無いときに何が出なくなるかは、下のとおり測った

## 確かめた値 (2027-01-01)

- lock の hash (`shasum -a 256 <lock> | cut -c1-16`): 上げる前は `84e7cd27282d4c59`、上げた後は `aaf3e8dff46f817e`
- 新しい lock の依存が無い状態を作り、Markdown を書いたときの hook を 1 回起こした (依存の置き場だけを、空の dir に向けた)。
  書いたのは `既定値を潰す。` の行と、表示されない太字の行の 2 つ
  - 依存がある: 知らせは 4 件 (`既定`・`潰す`・太字が 2 件)
  - 依存が無い: 知らせは 1 件 (ja-writing lint の太字)。`既定`・`潰す` の知らせは出ない。
    標準エラーと記録 (`~/.cache/claude-ja-lint.log`) のどちらにも何も出ず、依存も入らない
- 出なくなるのは、textlint の自作の 2 規則 (`ja-ai-vocabulary`・`ja-bold-not-rendered`) の知らせ。ja-writing lint の知らせは続く
- 手で `ja-textlint <ファイル>` を打てば、そのときに依存が入る。放っておいても、そのマシンのセッションか人が 1 回打てば、知らせは戻る
- hook が依存を入れないのは、もとからの決まり (`_claude/hooks/lib/ja_lint.sh` の冒頭。編集のたびに npm を走らせないため)。
  `tests/claude/test_ja_textlint_on_edit.sh` が「依存が未導入なら textlint の知らせを出さない」「依存が未導入でも入れない」を見ている

## 手順 (マシンごと)

1. dotfiles を最新にする

   ```sh
   ~/dotfiles/scripts/pull_main_checkout.sh
   ```

2. 依存を入れる。`~/dotfiles` の中で打つ (nodenv は cwd の `.node-version` で Node を選ぶ。古い Node を指す repo の中で打つと、下の「期待と違ったとき」の形で落ちる)

   ```sh
   cd ~/dotfiles && ja-textlint -v
   ```

   期待する出力: 初めは、標準エラーに `ja-textlint: textlint を入れる (…/ja-textlint/aaf3e8dff46f817e)` と npm の行 (上げたマシンでは `added 347 packages`) が出て、標準出力に `v16.2.6` が出る。
   依存がもう入っていれば、`v16.2.6` だけが出る。
   dir の名前は 2027-01-01 の lock のもの。その後に lock が変わっていれば、別の名前になる

3. 入ったことを見る

   ```sh
   cd ~/dotfiles && JA_TEXTLINT_NO_INSTALL=1 ja-textlint -v; echo "rc=$?"
   ```

   期待する出力は `v16.2.6` と `rc=0`。
   依存が無いと、`ja-textlint: textlint が入っていない (JA_TEXTLINT_NO_INSTALL なので入れない)` の行と、
   `ja-textlint: textlint が無いので引数を読めず、ja-writing lint は掛けない (-v)` の行が出て、`rc=3` になる

4. この issue の進捗に、済んだマシンを 1 行足す。マシンの名前は書かず、「2 台目」のように数える (この repo は公開されている)

### 期待と違ったとき

- 手順 1 が `error: cannot rebase: You have unstaged changes.` で止まったら、`git -C ~/dotfiles status --short` で変わっているファイルを見る。
  `_claude/settings.json` だけなら、Claude Code が `/model` などの選択を書き込んだ差。人が `make pull` を打つ
  (その選択を `~/.claude/settings.local.json` へ移してから pull する道具。移すと、そこにある前の選択は上書きされる)。
  ほかのファイルが変わっていたら、`git reset` はせず、進捗に書いて Claude へ知らせる。
  上げたマシンでも、2027-01-01 にこの形で止まった (別のセッションで `/model` の選択を保存した後だった)。
  取り込む差分に関係の無い変更で止まらないようにする変更は、[1248](1248-feat-pull-main-checkout-tries-fast-forward-first.md) にある (未着手)
- `v16.1.4` と出たら、dotfiles が古い。手順 1 からやり直す。
  `git -C ~/dotfiles log --oneline -3 -- _claude/skills/ja-writing/textlint/package.json` で、textlint を 16.2.6 に上げた commit が入っているかを見る
- `ja_textlint_targets: (0 , t.tracingChannel) is not a function` の行と長いコードの行が出て、`rc=3` になったら、Node が古い。
  16.2.6 は、16・18・19 系の古い Node では起動しない (16.1.4 は動いていた。確かめたバージョンは 1259 の進捗の「textlint を 16.2.6 に上げた」)。
  `node --version` を見て、22.12.0 以上 (textlint が宣言する下限) にする。Node を上げられないマシンなら、進捗に書いて Claude へ知らせる
- `ja-textlint: npm ci に失敗した` と `rc=3` が出たら、npm の出力を進捗に貼って Claude へ知らせる
- open に戻す issue は無い (コードの変更を確かめる確認ではない)

## 終える条件

dotfiles を使うマシンの全部で手順 3 が `rc=0` になったら、`scripts/issue_done.sh 1261` で done へ移す。
マシンの台数は、起票したセッションには分からない。ユーザーが進捗に書く。
期限を過ぎても残ったマシンでは、手で `ja-textlint` を打ったときに依存が入る。

## 関連

- [1259](1259-human-dismiss-glob-dependabot-alerts.md): textlint を上げた経緯 (進捗の「textlint を 16.2.6 に上げた」)
- `bin/ja-textlint` (`ensure_textlint`。lock の hash の dir に `npm ci` で入れる)
- `_claude/hooks/lib/ja_lint.sh` (`ja_lint_textlint`。`JA_TEXTLINT_NO_INSTALL` を付けて起こす)
- lock が変わるたびに同じことが起きる。2027-01-01 の js-yaml の更新でも、hash は `3a4a1154f847a56c` から `84e7cd27282d4c59` に変わった。
  pull の後に依存を機械で入れ直す仕組みは無い

## 進捗

- [x] 上げたマシン (1 台目): 2027-01-01 に入れた
- [ ] ほかのマシン (台数: ユーザーが書く)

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
