# 1259 (human): glob の Dependabot alert 2 件 (40・41) を、閉じるか決めて閉じる

起票日: 2027-01-01
期限: 2027-01-08

## 概要

`_claude/skills/ja-writing/textlint/` の依存の glob に、GitHub の脆弱性の alert が 2 件 open で残っている (2026-12-31 に作られた)。
[1168](done/1168-chore-dependabot-security-update-fails-on-textlint-glob.md) と同じ形で、textlint が要求する範囲の中に直ったバージョンが無い。
Dependabot は security update の PR を作れず、Dependabot Updates の run が失敗で残る (3 本)。
2 件を「受け入れる」で閉じるか、open のまま置くかを決めて、閉じるなら閉じる。

## 人が要る理由

- 閉じるのは「この危険を受け入れる」という判断で、決めるのはユーザー
- 閉じる操作は GitHub への書き込み。1168 のときは、Claude の `gh api -X PATCH` が Claude Code の権限で止められ、ユーザーが閉じた。今回、Claude は閉じる操作を打っていない
- Claude Code の権限でこの PATCH を許す案もある。ただ、決めるのはユーザーなので、下のコマンド 1 本をユーザーが打てば済む
- 機械で済ませたもの: 上げて直す道が無いことの確認と、影響の見立て (下の節)。閉じた後の確認 (手順 3) も Claude が打てる

## 確かめた値 (2027-01-01)

### open の alert (`gh api repos/jiikko/dotfiles/dependabot/alerts/<N>`)

| alert | advisory | 重さ | 影響する範囲 | 直ったバージョン |
|---|---|---|---|---|
| 40 | GHSA-ph72-6qx5-m2gq (CVE-2026-162270) | medium | >= 10.4.0, <= 15.0.4 | 15.0.5 |
| 41 | GHSA-w4g8-mp59-hhc3 (CVE-2026-162268) | low | >= 9.2.0, < 15.0.14 | 15.0.14 |

どちらもパッケージは glob で、manifest は `_claude/skills/ja-writing/textlint/package-lock.json`。作られたのは 2026-12-31T07:31:19Z。
open はこの 2 件だけ (ほかは dismissed 3・fixed 32)。

### 上げて直す道が無いこと

- lock の中: textlint 16.2.6・glob 14.0.9。起票の時点では 16.1.4・13.0.7 で、同じ日に上げた (進捗の「textlint を 16.2.6 に上げた」)
- npm の値 (`npm view`): textlint の最新は 16.2.6 で、要求は `glob@^14.0.9`。glob は 14 系の最新が 14.0.9、全体の最新が 15.0.21
- textlint を最新にしても、glob は 14.0.9 までしか上がらない。2 件とも影響する範囲に残る
- 上げる前の Dependabot の log (run 53088498488): `security_update_not_possible`。解決できる最新が 13.0.7 で、直った最低が 15.0.14。理由は `textlint@16.1.4 requires glob@^13.0.7`
- `package.json` の `overrides` で glob 15 を強制する案は、1168 で採らないと決めた (1168 の案 C。textlint が想定しない major で動かすことになる)
- 下げる道はある。textlint 14.0.5 の要求は `glob@^7.2.3` で、glob 7 は 2 件の影響する範囲の外 (Dependabot の log もこの経路を出す)。
  この案は推さない。16.2.6 まで上げた textlint を、2 つ前の major へ戻すことになる。
  14 で自作の規則と hook が動くか、glob 7 に別の advisory が無いかは確かめていない

### 影響の見立て

- advisory 40: `includeChildMatches: false` を渡したときに glob が作る無視のパターンに、dir の名前がそのまま入る。名前に `[`・`{`・`!(` を含む dir があると、その子が結果に出るか、隣の dir が結果から消える
  - textlint 16.2.6 が glob を呼ぶのは `lib/src/util/find-util.js` の `globSync` の 2 か所 (このファイルの中身は 16.1.4 と同じ)。渡すのは `cwd`・`absolute`・`nodir`・`dot`・`ignore` で、`includeChildMatches` は渡さない
  - 入っている glob 14.0.9 は、この値を渡されなければ子も結果に含める (`dist/commonjs/walker.js` の `opts.includeChildMatches !== false`。13.0.7 も同じ行を持つ)。advisory の条件に当たらない
- advisory 41: `ignore` に `childrenIgnored()` を持つ自作のオブジェクトを渡したとき、固定の文字列で始まるパターン (`secret/*` など) が除外を通り抜ける。文字列の `ignore` では、無視した dir も読みに行くだけだと advisory は書いている
  - textlint が渡す `ignore` は文字列の配列 (`**/.git/**`・`**/node_modules/**` と、ignore のファイルの行)。起きるのは余計な読み取り (遅さ)
- 1168 の見立て (起きうるのは手元の検査の誤りか遅さ) の範囲に収まると見ている
- 未確認
  - advisory の再現コードを、入っている glob (14.0.9。上げる前は 13.0.7) で動かしてはいない (advisory が確かめたのは 15.0.3 と 15.0.12)
  - 入っている依存の `.js`・`.mjs`・`.cjs` を `require("glob")`・`from "glob"` の形で探し、glob の外で当たったのは find-util.js の 1 つだった。この形に当たらない呼び方は見ていない

### 失敗の run (`gh run list --workflow 'Dependabot Updates' -L 60`)

| 始まった時刻 | run | 直前に起きたこと |
|---|---|---|
| 2026-12-31T07:31:23Z | 52924029539 | alert 40・41 が作られた (4 秒前) |
| 2027-01-01T01:31:50Z | 53069657736 | 分からない (新しい alert も lock の変更も無い) |
| 2027-01-01T04:28:26Z | 53088498488 | js-yaml を上げる PR 23 のマージ (14 秒前。lock が変わった) |

- どれも glob の security update の job。log を読んだのは 3 本目だけ
- 前回 alert を閉じた後 (2026-12-05T16:41Z) から 12-31 まで、textlint の npm の run は 0 本だった。同じ期間の github_actions の run は 4 本とも成功
- open の alert が無かったその間には、2 本目のような、きっかけの分からない run も無かった。ただ、閉じれば job が起きなくなるとまでは言えない
- run は master の先端で走るので、push の先端に赤が付く。2027-01-01 の `bin/ci-log` は、3 本目を「まだ緑になっていない workflow」に出している

## 選択肢

| 選択 | 何が起きるか | 今から失うもの |
|---|---|---|
| 1. 2 件を「受け入れる」で閉じる (推奨) | open の alert が 0 件になる。1168 と同じ扱い | GitHub の一覧から消えるので、textlint が glob 15.0.14 以上を使えるようになったときの合図が無くなる (下の「閉じた後」に書いて補う) |
| 2. open のまま置く | 何も変わらない | security update の job がまた失敗し、push の先端に赤が付く見込み (2 日で 3 本。2 本目はきっかけが分からず、3 本目は lock が変わった直後) |

推奨は 1。上げて直す道が無く、textlint の呼び方は 2 件の条件に当たらず、1168 と同じ判断になるため。
open のまま赤だけを止めたいなら、1168 の案 D がある (`.github/dependabot.yml` に textlint の dir を足して glob を ignore する。止まるかは未確認)。採るなら別の issue にする。

## 手順 (1 を選んだとき)

1. 閉じる前に、open の alert が 40 と 41 だけかを見る

   ```sh
   gh api 'repos/jiikko/dotfiles/dependabot/alerts?state=open&per_page=50' --jq '.[] | [.number, .security_advisory.ghsa_id, .dependency.package.name] | @tsv'
   ```

   期待する出力は、41・GHSA-w4g8-mp59-hhc3・glob の行と、40・GHSA-ph72-6qx5-m2gq・glob の行の 2 行 (タブ区切り)。
   行が増えていたら、増えた alert は閉じない。Claude へ知らせる (この issue が確かめたのは 40 と 41 だけ)

2. 閉じる。GitHub の画面 (repo の Security の中の Dependabot の alert) で 40 と 41 を閉じるか、次のコマンドを打つ。
   理由は「危険を許容できる」に当たるものを選ぶ (API の値は `tolerable_risk`。1168 と同じ)

   ```sh
   for n in 40 41; do gh api -X PATCH "repos/jiikko/dotfiles/dependabot/alerts/$n" -f state=dismissed -f dismissed_reason=tolerable_risk -f dismissed_comment='textlint の最新 16.2.6 が glob ^14.0.9 を要求し、直った 15 系へ上げられない。textlint は includeChildMatches を渡さず、ignore は文字列だけ (dotfiles issue 1259)' --jq '[.number, .state, .dismissed_reason] | @tsv'; done
   ```

   期待する出力は、40・dismissed・tolerable_risk の行と、41 の同じ行。
   このコマンドは Claude からは打っていない (未実行)。項目の名前と値は、1168 で閉じた alert 33 を読んだときのキーと値に合わせた
   (33 は 2027-01-01 に fixed へ変わり、今は `dismissed_reason` などが null になっている。見比べるなら、閉じた後の 40 か 41 を読む)

3. open が 0 件になったことを見る (Claude に頼んでもよい)

   ```sh
   gh api 'repos/jiikko/dotfiles/dependabot/alerts?state=open&per_page=50' --jq length
   ```

   期待する出力は `0` (閉じる前の 2027-01-01 は `2`)

4. この issue の進捗に閉じた日時を書き、`scripts/issue_done.sh 1259` で done へ移す

### 期待と違ったとき

- 閉じられない (権限のエラーなど): エラーの文を進捗に書き、この issue を open のまま残す
- 閉じた後、新しい alert が無いのに glob の security update の run がまた失敗する: 閉じても job は止まらないことになる。
  1168 の案 D と案 E (security updates を止める) を決める issue を、新しく起こす
- open に戻す issue は無い (コードの変更を確かめる確認ではない。1168 が決めたのは当時の alert の扱いで、done のまま)

## 閉じた後

- 再開の条件: textlint の要求が glob >= 15.0.14 に上がったら、textlint を上げて lock を作り直す
- 新しい advisory が出れば、また run が失敗で残る (閉じるのは今ある 2 件だけ)。2026-12 の 1 か月に、glob の alert は 5 件作られた (34・35・37・40・41)
- 失敗で残った 3 本の run は、閉じても失敗のまま残る。
  `bin/ci-log` は、GitHub が起こす run を対象ごとに見る。github_actions の更新の run が成功しても、glob の赤は緑にならない。
  「まだ緑になっていない」から消えるのは、直近 200 本の run の窓 (`bin/ci-log` の `red_window`) から出たとき。
  2027-01-01 の時点で、窓のいちばん古い run は 2026-12-29 のものだった

## 関連

- [1168](done/1168-chore-dependabot-security-update-fails-on-textlint-glob.md): 前回の同じ形。textlint を 16.1.4 に上げ、残る alert を閉じた
  - 1168 の再開の条件 (textlint の要求が glob >= 14.0.6・minimatch >= 11.0.8) は満たされた。
    textlint 16.2.6 は `glob@^14.0.9` を要求し、glob 14.0.9 は `minimatch@^11.0.8` を要求する。
    ユーザーの指示で、2027-01-01 に 16.2.6 へ上げた (進捗の「textlint を 16.2.6 に上げた」)
  - 1168 で閉じた 4 件のうち、alert 37 は advisory が取り下げられた (`gh api` が 410 を返す)。
    33・34・36 は起票の時点では dismissed だった。textlint を 16.2.6 に上げた push の後に、3 件とも fixed へ変わった (2027-01-01 19:05)
- `_claude/skills/ja-writing/textlint/package.json` / `package-lock.json`
- `.github/dependabot.yml` (github-actions の更新だけを持つ。npm の security update は repo の設定から来る)

## 進捗

- [ ] 1 か 2 を決める
- [ ] (1 なら) 40 と 41 を閉じ、open が 0 件になったことを見る

### 起票時の反証レビュー (2027-01-01、sonnet 1 体)

指摘は 5 件。4 件を本文に入れ、1 件はユーザーに聞いた。

- 直した: `bin/ci-log` から赤が消える条件。github_actions の run の成功で消えると書いていた。`bin/ci-log` は GitHub が起こす run を対象ごとに見るので、消えない。
  根拠にした 2026-12-05 の失敗 4 本は、直近 200 本の窓から出ただけだった
- 直した: 「直す道が無い」と書いていた。下げる道 (textlint 14.0.5) があるので「上げて直す道が無い」に直し、下げる案を推さない理由を書いた
- 直した: 選択肢 2 に「lock が変わるたびに失敗する」と書いていた。2 本目の run は、lock の変更が無いときに起きていた
- 足した: open のまま赤だけを止める手段として、1168 の案 D を選択肢の下に書いた
- ユーザーに聞いた (2027-01-01): 1168 の再開の条件が満たされたので、textlint を 16.2.6 に上げる issue を起こすか。
  答えは「今 16.2.6 に上げて」で、issue を起こさずに上げた

壊せなかったもの: alert 40・41 の値と件数・npm の値・失敗の run の時刻と本数・手順 1 と 3 のコマンドの出力・alert 37 の 410。
textlint が `includeChildMatches` を渡さず `ignore` が文字列であることと、glob を import するのが find-util.js だけであることも壊せなかった。

### textlint を 16.2.6 に上げた (2027-01-01)

ユーザーの指示で上げた。この issue の結論は変わらない。alert 40・41 は open のままで、閉じるかどうかもまだ決まっていない。

- 変えたもの: `package.json` の textlint (16.1.4 → 16.2.6) と lock。lock で変わったのは 34 パッケージ (バージョンが変わった 32・増えた 2)。
  textlint と `@textlint/*` が 16.2.6 になり、glob は 13.0.7 → 14.0.9、minimatch は 10.2.6 → 11.0.33。
  増えたのは `@isaacs/nonrecursive-glob-match` (minimatch が要求) と `@opentelemetry/api` (MCP の server が要求)
- 1168 で閉じた 33・34・36 は、入ったバージョンが影響する範囲の外に出た (33: minimatch < 11.0.1、34: glob <= 14.0.5、36: minimatch <= 11.0.7)。
  push の後、GitHub の上でも 3 件とも dismissed から fixed へ変わった (`fixed_at` は 2027-01-01T10:05:25Z。push の直後)
- 40・41 は直らない (glob 14.0.9 は 2 件の影響する範囲の中)。手順 2 のコマンドの理由の文は、上げた後のバージョンに書き直した。
  push の後も 2 件は open のままで、open の alert はこの 2 件だけ (`gh api` の一覧で 2027-01-01 19:09 に確かめた。全体は fixed 35・open 2)
- lint の指摘は変わらない。追跡している md のうち issues/ の外の 950 本に、上げる前と後の `ja-textlint -f json` を掛けて比べた。
  指摘はどちらも 9683 件 (21 規則) で、JSON の全体が一致した。所要は 519 秒と 521 秒。
  見本 46 本の表示 (7329 行)・標準入力の形・hook と同じ形 (自作の規則だけ。指摘 211 件) も一致した
- 変わった動きは 2 つ見つけた (どちらも、上げる前と後を同じ入力で動かして比べた)
  - 古い Node で起動しなくなった。このマシンに入っている Node 11 個で `ja-textlint -v` を打つと、16.16.0・16.20.2・18.16.0・18.17.1・19.3.0 の 5 個は rc 3 で終わる。
    16.1.4 は 11 個とも動いていた。glob 14.0.9 が `node:diagnostics_channel` の `tracingChannel` を呼び、この 5 個には無い。
    21.2.0・22.11.0・22.14.0・22.23.2・22.23.4・24.2.0 の 6 個は動く。20 系は入っていないので確かめていない。
    textlint が宣言する下限 (22.12.0) は、16.1.4 から変わっていない
  - `--stdin --stdin-filename x.md --fix` が、cwd の `x.md` を書き換えなくなった (16.1.4 は、直した文で上書きしていた)
- 古い Node を指す repo の中で Claude が Markdown を書くと、hook の textlint の知らせが記録なしで止まる (node は nodenv が cwd の `.node-version` で選ぶ)。
  Node 18.17.1 で hook を起こすと、知らせは上げる前が 4 件、上げた後が 1 件 (ja-writing lint の分) だった。依存が無いときと同じ出方になる。
  このマシンの `.node-version` (home から深さ 5 まで。9 個) に、起動しなくなる Node を指すものは無い
  - → [1267](done/1267-bug-ja-lint-hook-silent-when-textlint-cannot-start.md) に起こした (2027-01-02)。上の文は、入っていて 16.2.6 の動かない Node だけを数えていた。9 個のうち 2 個は、このマシンに入っていない Node を指していて、知らせは同じ出方になる
  - → 1267 で直した (2027-01-02)。hook の記録に 1 行残る (rc・cwd・理由)。知らせは今も出ない
- 動かしていない差: textlint 本体で中身が変わったのは 4 ファイル (`cli.js`・`createLinter.js`・`fixer/textlint-fixer.js`・`loader/TextlintrcLoader.js`)。
  上の `--fix` の差のほかに、コードの差分から読めるのは 3 つ。直す所が無いファイルを `--fix` が書き戻さない。
  cache の扱いが変わる (`--fix` は cache を使わず、`--quiet` の結果は別の鍵で持つ)。設定した plugin を、組み込みの plugin より先に並べる。
  `ja-textlint` は、cache の指定も plugin の設定も渡さない
- `bin/lib/ja_textlint_targets.cjs` が読む内部のファイル 5 つは、`TextlintrcLoader.js` だけが変わった (plugin を並べる順)。関数の名前と、`cli.js` の終え方の分岐は同じ
- pull したほかのマシンでは、依存を入れ直すまで hook の textlint の知らせが出ない → [1261](done/1261-human-run-ja-textlint-once-on-other-machines.md)
  - 1261 は done (2027-01-02)。手で打つ手順を、`setup.sh` の段とシェルの案内に置き換えた。pull の後に開いたシェルが `setup.sh` の再実行を促し、`setup.sh` が依存を入れる
- この節は、1261 と同じ反証レビュー (sonnet 1 体) に通した。Node の差と `--fix` の差は、そのレビューの指摘で足した (結果は 1261 の進捗)
- 手元の検査 (push の前): `make test-unit` に変えた 2 ファイルを渡すと、対応するテストは 0 本で、回ったのは lint と構文の検査だけだった (rc 0)。
  textlint を実際に動かすテスト 3 本 (`tests/bin/test_ja_textlint.sh`・`tests/claude/test_ja_textlint_on_edit.sh`・`tests/claude/test_ja_textlint_on_commit.sh`) は、
  上げた後の依存で別に回して通した。この 2 ファイルで CI が回すテストは 59 本で、残りの 56 本は push の後の CI で見る
  - → [1268](done/1268-test-unit-scope-misses-textlint-tests-for-lock-change.md) に起こした (2027-01-02)。今は lock を名指すテストが 2 本選ばれる。どちらも本物の textlint を起こさない
  - → 1268 で解消 (2027-01-02)。textlint の置き場のファイルを `make test-unit` に渡すと、textlint を動かすテスト 3 本が選ばれる
- CI の runner は `xcode-27-arm64` (2026-12-16 のイメージ) で、Node は 24.24.0 (イメージの README に書いてある値。手元では 24.2.0 で動いた)
- push の後の CI (先端の commit は「1259 に、textlint を上げた変更の手元の検査の結果を書く」): Tests (run 53123239961)・Lint・Issues とも成功した。
  textlint を動かす 3 本は CI でも [ok] だった。テストごとの結果の行は 222 行 (ok 216・skip 6・FAIL 0) で、上げる前の Tests の run (53101382117) と 1 行も違わなかった
- Dependabot の更新の run は、push から 10 分の時点 (2027-01-01 19:15) では新しく起きていない。最後の run は 2027-01-01 13:28 の失敗のまま (40・41 が open の間は、起きれば同じ理由で失敗する見込み)
