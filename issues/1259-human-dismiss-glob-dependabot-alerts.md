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

- lock の中: textlint 16.1.4・glob 13.0.7
- Dependabot の log (run 53088498488): `security_update_not_possible`。解決できる最新が 13.0.7 で、直った最低が 15.0.14。理由は `textlint@16.1.4 requires glob@^13.0.7`
- npm の今の値 (`npm view`): textlint の最新は 16.2.6 で、要求は `glob@^14.0.9`。glob は 13 系の最新が 13.0.7、14 系の最新が 14.0.9、全体の最新が 15.0.21
- textlint を 16.2.6 に上げても、glob は 14.0.9 までしか上がらない。2 件とも影響する範囲に残る
- `package.json` の `overrides` で glob 15 を強制する案は、1168 で採らないと決めた (1168 の案 C。textlint が想定しない major で動かすことになる)
- 下げる道はある。textlint 14.0.5 の要求は `glob@^7.2.3` で、glob 7 は 2 件の影響する範囲の外 (Dependabot の log もこの経路を出す)。
  この案は推さない。1168 で 15.8.0 から 16.1.4 へ上げた textlint を、2 つ前の major へ戻すことになる。
  14 で自作の規則と hook が動くか、glob 7 に別の advisory が無いかは確かめていない

### 影響の見立て

- advisory 40: `includeChildMatches: false` を渡したときに glob が作る無視のパターンに、dir の名前がそのまま入る。名前に `[`・`{`・`!(` を含む dir があると、その子が結果に出るか、隣の dir が結果から消える
  - textlint 16.1.4 が glob を呼ぶのは `lib/src/util/find-util.js` の `globSync` の 2 か所。渡すのは `cwd`・`absolute`・`nodir`・`dot`・`ignore` で、`includeChildMatches` は渡さない
  - 入っている glob 13.0.7 は、この値を渡されなければ子も結果に含める (`dist/commonjs/walker.js` の `opts.includeChildMatches !== false`)。advisory の条件に当たらない
- advisory 41: `ignore` に `childrenIgnored()` を持つ自作のオブジェクトを渡したとき、固定の文字列で始まるパターン (`secret/*` など) が除外を通り抜ける。文字列の `ignore` では、無視した dir も読みに行くだけだと advisory は書いている
  - textlint が渡す `ignore` は文字列の配列 (`**/.git/**`・`**/node_modules/**` と、ignore のファイルの行)。起きるのは余計な読み取り (遅さ)
- 1168 の見立て (起きうるのは手元の検査の誤りか遅さ) の範囲に収まると見ている
- 未確認
  - advisory の再現コードを glob 13.0.7 で動かしてはいない (advisory が確かめたのは 15.0.3 と 15.0.12)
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
   for n in 40 41; do gh api -X PATCH "repos/jiikko/dotfiles/dependabot/alerts/$n" -f state=dismissed -f dismissed_reason=tolerable_risk -f dismissed_comment='textlint 16.1.4 が glob ^13.0.7 を要求し上げられない。textlint は includeChildMatches を渡さず、ignore は文字列だけ (dotfiles issue 1259)' --jq '[.number, .state, .dismissed_reason] | @tsv'; done
   ```

   期待する出力は、40・dismissed・tolerable_risk の行と、41 の同じ行。
   このコマンドは Claude からは打っていない (未実行)。項目の名前と値は、1168 で閉じた alert 33 を読んだときのキーと値に合わせた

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
    textlint を上げる作業は、この issue では扱わない (2027-01-01 の時点で、その issue は無い)
  - 1168 で閉じた 4 件のうち、alert 37 は advisory が取り下げられた (`gh api` が 410 を返す)。33・34・36 は dismissed のまま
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
- ユーザーに聞いた (2027-01-01。答えはまだ): 1168 の再開の条件が満たされたので、textlint を 16.2.6 に上げる issue を起こすか

壊せなかったもの: alert 40・41 の値と件数・npm の値・失敗の run の時刻と本数・手順 1 と 3 のコマンドの出力・alert 37 の 410。
textlint が `includeChildMatches` を渡さず `ignore` が文字列であることと、glob を import するのが find-util.js だけであることも壊せなかった。
