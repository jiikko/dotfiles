# 1168 (chore): ja-textlint の glob・minimatch の security update を Dependabot が毎回作れずに落ちる

> 🚨 **担当中: M4Pro-MacBook-Pro (glogx)**（2026-12-06〜）

起票日: 2026-12-06

## 概要

対象は `_claude/skills/ja-writing/textlint/` の依存 (bin/ja-textlint が `npm ci` で入れる)。
この中の glob と minimatch に、GitHub の脆弱性の alert が 5 件 open のまま残っている。
textlint が要求する範囲 (`glob@^13`・`minimatch@^10.2.2`) の中に、直ったバージョンが無い。
そのため Dependabot は security update の PR を作れず、Dependabot Updates の run が失敗で残る (2026-11-04 から 12 本)。
直すか、受け入れる (alert を閉じる) かを決める。

## 詳細 (2026-12-06 に確かめた値)

### open の alert (`gh api repos/jiikko/dotfiles/dependabot/alerts`)

| alert | パッケージ | advisory | 影響する範囲 | 直ったバージョン | 作られた日 |
|---|---|---|---|---|---|
| 33 | minimatch | GHSA-g3hv-75wg-m249 (globparts の増幅による DoS) | >= 7.0.0, < 11.0.1 | 11.0.1 | 2026-11-05 |
| 34 | glob | GHSA-qxr8-q827-836c (`ignore` に braceExpandMax の上限が無い) | >= 13.0.5, <= 14.0.5 | 14.0.6 | 2026-12-01 |
| 35 | glob | GHSA-3g3m-2fjr-6pw4 (AbortSignal の取り消しの後も走査が続く) | >= 9.0.0, < 13.0.7 | 13.0.7 | 2026-12-03 |
| 36 | minimatch | GHSA-c859-jr93-m5j4 (`minimatch.escape()` の出力が入力どおりに一致しない) | >= 7.4.0, <= 11.0.7 | 11.0.8 | 2026-12-03 |
| 37 | glob | GHSA-c6wh-w8c3-cv3g (root / cwd が波括弧を含むと絶対パスの `ignore` が無視される) | <= 14.0.5 | 14.0.6 | 2026-12-05 |

すべて medium。manifest はどれも `_claude/skills/ja-writing/textlint/package-lock.json`。open はこの 5 件だけで、閉じた alert が 25 件ある。

### lock と依存の範囲

- lock の中: textlint 15.8.0・glob 13.0.6・minimatch 10.2.6 (`package-lock.json` の `packages` を読んだ値)
- Dependabot の log (run 47536375467 の glob・47536374913 の minimatch): `security_update_not_possible`。
  glob は解決できる最新が 13.0.6 で、直った最低が 14.0.6。
  minimatch は解決できる最新が 10.2.6 で、直った最低が 11.0.10。
  log の理由は `textlint@15.8.0 requires minimatch@^10.2.2 via glob@13.0.6`
- npm の今の textlint は 16.1.4 で、要求は `glob@^13.0.7`。glob 13.0.7 の要求は `minimatch@^10.2.2` (`npm view`)。
  textlint を 16 に上げても直るのは alert 35 (glob 13.0.7) だけで、残り 4 件は textlint が glob 14 以上を使うまで直らない

### 失敗の run と、それが何に当たるか

- `gh run list --workflow 'Dependabot Updates' -L 50` で数えた (7 月まで遡り、打ち切られていない)。
  textlint の npm_and_yarn の失敗は、2026-11-04 から 12-05 までに 12 本 (glob 6・minimatch 6)。
  日ごとに 11-04・11-05・11-07・12-03・12-05 が glob と minimatch の各 1、11-09 が minimatch 1、12-01 が glob 1。同じ期間の github_actions の run は全部成功
- alert が作られたときに run が起きる (alert 37 は 15:28:09 に作られ、run 47536375467 は 15:28:13 に始まった。event は `dynamic`)。
  ただし 11-04 (alert 33 より前)・11-07・11-09 の run は、今の open の alert の作成日と合わない。閉じた alert によるものか、別の起点かは確かめていない。
  run はその時点の master の先端で走る。そのため、直前の push の先端が赤になる。
  2026-12-05 は、Stop hook の ci-pushed-tip-check が issue 1166 の push の先端 (7fbcadf46) の赤としてこれを拾った
- `.github/dependabot.yml` は github-actions の更新だけを持ち、npm の記述が無い。
  npm の security update は repo の設定 (Dependabot security updates) から来ている
- 別件で、どの run も submodule `git@github.com:jiikko/assets.git` の clone に失敗している。
  log は `Failed to request additional scope: 403` → `Cloning of submodule failed`。
  run はそのまま続いて npm の解決まで進むので、今回の失敗の原因ではない

### 影響の見立て (未確認を含む)

textlint は、bin/ja-textlint と ja-writing の hook が、手元で書いた文 (issue・コミットメッセージ・文書) に掛ける検査。
glob に渡る値は手で書いたものだけではない。
`bin/lib/ja_textlint_targets.cjs` は、対象のファイル名を `pathsToGlobPatterns` から `searchFiles` に渡す。
`_claude/hooks/ja-textlint-on-edit.sh` はどの repo のファイルにも掛かるので、他人の repo のファイル名と cwd のパスも入る。
波括弧を含む cwd は alert 37 の条件そのもの。
それでも、どの advisory で起きることも、手元の検査の誤り (別のファイルを読む・`ignore` が外れる) か遅さだと見ている。
検査の結果の外へ漏れる経路は無いと見ている (未確認: textlint が設定や plugin から読むパターンを全部は辿っていない)。

## 対応方針 (案。選ぶのはユーザー)

| 案 | 何が起きるか | 今から失うもの |
|---|---|---|
| A. textlint を 16.1.4 に上げる | alert 35 が閉じる。残り 4 件と run の失敗は続く | major の更新なので、自作の規則 (`textlint/rules/`) と設定が 16 で動くかを確かめる手間 |
| B. 残る alert を「受け入れる」で閉じる (dismiss) | 閉じた alert では security update の job が起きない見込み (未確認)。新しい advisory が出れば、また run が失敗する | GitHub の alert の一覧から消えるので、textlint が glob 14 に上がったときに気づく合図が無くなる (この issue の再開の条件に書いて補う) |
| C. `package.json` の `overrides` で glob >= 14.0.6・minimatch >= 11.0.8 を強制する (Dependabot の log が言う最低は minimatch 11.0.10) | 全部の alert が閉じる見込み | textlint が想定しない glob / minimatch の major で動かすことになり、壊れ方は ja-textlint のテストでしか見えない |
| D. `.github/dependabot.yml` に textlint の dir の npm のエントリを足し、glob と minimatch を `ignore` する (`open-pull-requests-limit: 0` と併せる) | ignore が security update に掛かるなら run の失敗が止まる (未確認) | alert は open のまま残る。B と同じく、直ったときの合図は別に要る |
| E. repo 全体の Dependabot security updates を止める (今は `dependabot_security_updates: enabled`) | 失敗の run が止まる | 他の依存の security update の自動 PR も止まる |
| F. 放っておく | 何も変わらない | push の先端に Dependabot の赤が付くたびに、ci-pushed-tip-check の報告に混ざる |

推奨は A と B を合わせる (16 に上げて直るものは直し、残る 4 件は理由を書いて閉じる)。再開の条件は「textlint の要求が glob >= 14.0.6・minimatch >= 11.0.8 に上がったとき」。
C は、検査の道具を想定外の依存で動かす割に守るものが小さいので採らない。

## 関連ファイル

- `_claude/skills/ja-writing/textlint/package.json` / `package-lock.json`
- `bin/ja-textlint` (`npm ci` で `~/.cache/ja-textlint/<lock の hash>/` に入れる)
- `_claude/skills/ja-writing/SKILL.md` (バージョンの上げ方)
- `.github/dependabot.yml`

## 進捗

### 起票時の反証レビュー (2026-12-06、sonnet 1 体)

直したもの:
- 失敗の run の本数 (15 本と書いたが 12 本)
- run の起点を alert の作成と言い切っていた (合わない日が 3 つある)
- alert 35 の影響範囲が空だった
- glob に渡る経路は無いと書いていた (他の repo のファイル名と cwd が渡る)
- 案に dependabot.yml の ignore と repo 全体の停止が無かった。案 C の下限が曖昧だった

壊せなかったもの: alert 33〜37 の値・lock のバージョン・textlint 16 で直るのは 35 だけ・Dependabot の log の値。
submodule の 403 と、dependabot.yml に npm が無いことも壊せなかった。

- [ ] 案を決める
- [ ] (A なら) textlint を上げて、ja-textlint のテストを回す
- [ ] (B なら) alert を理由つきで閉じる
