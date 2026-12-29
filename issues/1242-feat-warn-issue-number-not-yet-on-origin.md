# 1242 (feat): commit が書いた issue の番号が、まだ origin に無いか、別の issue に取られていれば知らせる

起票日: 2026-12-29
関連: [624](pending/624-feat-issue-numbering-push-in-one-step.md) (採番と push を 1 コマンドにする案。pending)・[1108](1108-feat-issue-progress-check-flags-skeleton-marker.md) (「commit が番号を名指しし、issue の外を変えた」の判定が重なる)

## 概要

採番した issue の番号は、origin に載るまで issue の外 (コードのコメント・文書・commit message) へ書かない
(`_claude/issue-rules.md`「ファイル名」の NNN の項)。書いた後で他のセッションが同じ番号を先に push すると、書いた所を全部直すことになる。
origin に出した commit message は直せず、別の issue の番号を名乗ったまま残る。
この規約を破った commit を、commit の直後 (push の前) に知らせる hook を足す。

## 起きたこと

- **書いたが、取られなかった** (swift-smbee retro 0354 の 4): 採番した後に骨組みを push せず、文書 2 か所・done の issue 6 本・commit message に番号を書いた。最初に書いた commit から push まで 2 時間 40 分あった
- **取られた** (dotfiles、2026-12-22): 1204 を手元で使い始めた 1 分後に、別のセッションが 1204 を push した。ファイルは 1205 へ振り直したが (`6db7b8f54`)、先に作った 2 本の commit (`3fbd2b988`・`348423de4`) の message は、今も別の issue の番号 1204 を名乗っている
- **取られた** (swift-smbee、2026-12-17、別の機械からの push): 288 → 289 (`36e7f007`)、289 → 292 (`2de65c6c`) と振り直した。`630c9de6` の件名は、今も別の issue の番号 288 を名乗っている
- **他人の未公開の番号を書いた** (swift-smbee、2026-12-04): 別の作業者がまだ commit していない issue 120 を、コードのコメントと文書に書いて push した (`99635563`)。7 時間後に外した (`c68ae595`)
- 規約の元になった例 (private repo) では、手元だけで取った番号を origin が先に使い、35 か所と commit message を振り直した

## どのくらい起きるか

この機械から push した commit だけを数えた (2026-12-29)。

| repo | 期間 | push / commit | `issues/` の外を変えた commit で、番号が origin に無かったもの | そのうち push まで 10 分を超えたもの |
|---|---|---|---|---|
| swift-smbee | 60 日 | 481 / 1,024 | 10 (issue 8 件) | 6 (issue 5 件) |
| dotfiles | 21 日 | 189 / 522 | 0 | 0 |

- 数え方: 追跡ブランチの reflog の `update by push` ごとに、その push で出た commit の message と、`issues/` の外に足した行から番号を拾った。数えたのは、その push で初めて origin の `issues/` に載った番号。別の機械から push した commit は、いつ origin に載ったかが reflog に無いので数えていない
- 少なめに出る。番号が origin に載らなかったもの (120)・他のセッションが先に載せたもの (1204)・番号だけを別の push で先に載せたものは入らない

## 対応方針

`ja-textlint-on-commit.sh` と同じ形の PostToolUse / PostToolUseFailure(Bash) の hook にする。止めずに知らせるだけにする。
commit の見つけ方は `_claude/hooks/lib/fresh_commit.sh` と `fresh_commit.py`、同じ commit を 2 度知らせないための印は `session_marks.py` を使い、新しく書かない。

- **見る所**:
  - ① commit message
  - ② `issues/` の外のファイルへ足した行
  - ③ origin に既に在る issue へ足した行
- **拾う番号**: ①では、前後が英数字でない 3〜5 桁の数字を全部拾う。実例の書き方が `(288)`・`117・120`・`1204 に…` と揃っていないため。下の条件で絞った後に残ったもの (上の表の 10 commit) は、全部 issue の番号だった。
  ②と③では、`issue NNN`・`issues/…/NNN-`・`retro NNN`・`(NNN)` と、それに続く列挙 (`・` `,` `〜`) だけを拾う (数字だけで拾うと、Go の表の数字に当たった。`be85aac01`)
- **知らせる条件** (どちらか):
  1. その番号の issue が手元 (commit のツリーか作業ツリー。未追跡のファイルも含む) に在り、origin に無い → 骨組みだけを先に push するよう促す
  2. 手元と origin で、同じ番号のファイル名が違う → 番号を取られたと知らせ、振り直しを促す
- **出さない commit**: 新しい issue を起こすだけの commit (`issues/` の下だけを変え、③に当たる行も無い) では、条件 1 を知らせない。message に自分の番号を書くのが普通だから。条件 2 は、この commit でも知らせる (1204 の例がこの形)
- **origin の見方**: `scripts/lib/issue_numbers.sh` の `issue_default_ref` が返す ref のツリーを読む。ref が無い repo では何もしない (「空」と読むと、全部の番号で出る)。
  fetch はしない。同じ機械の他のセッションの push は追跡ブランチに載るので見える (1204 の例では、2 本目の commit の 15 分前に載っていた)。別の機械の push は、次に fetch するまで見えない
- **見る dir**: 入れ子の `issues/` を持つ repo がある。root の直下だけを見ず、`_claude/hooks/lib/issue-hooks.sh` の `issue_hook_resolve_dir` と同じ範囲にする
- **番号の照合**: 先頭の 0 を除いて比べる (0354 と 354 は同じ)。`scripts/lib/issue_numbers.sh` の `issue_find_by_number` は dir を `find` する関数で、git のツリーには使えない。規則が分かれないよう、テストに `src/glogx/issues/testdata/number_match.tsv` を読ませる
- **文面**: 番号・書いた場所・次にすること (手順は `_claude/issue-rules.md`) を 1 件 1 行で出す

採らない案:

- **pre-push で見る**: issue のファイルも同じ push に入っていると、番号と、番号を書いた commit が同時に origin へ載り、知らせても直すものが無い。入っていないとき (120 の例) は push の前でも間に合うが、commit の直後に見ればどちらも拾える。
  番号の重複は `tests/issues/test_issue_numbers_unique.sh` が pre-push で既に止める (dotfiles だけ)
- **PreToolUse で commit を止める**: 残してよい形 (issue と実装を続けて commit し、すぐに 1 回で push する) があり、止めると作業が増える

## 624 と、どちらを作るか

624 は、番号を書く前に issue を origin へ載せる。番号を取られた 3 件は、624 を使っていれば起きない。
この hook は起きた後に早く気づかせるだけで、番号を取られる前に書いた commit には「origin に無い」としか言えない (1204 の 1 本目の commit)。
**どちらか 1 つを作るなら 624**。624 があっても hook が要るのは、624 を使わずに採番したときと、他人の未公開の番号を書いたとき (120) になる。

624 は 2026-10-03 のユーザーの判断で pending になった。再開の条件は次の 2 つで、どちらかが起きたら出す。

- pre-push があっても、番号の衝突が 1 か月に 2 回以上起きる。12 月は、番号の重複を pre-push で見る dotfiles で 1 回、見ない swift-smbee で 2 回だった。dotfiles だけで数えると、満たさない
- 並行して採番する session が増え、衝突による振り直しが目立つ。3 回を「目立つ」とみるかは、ユーザーの判断になる

## 受け入れ条件

- [ ] 一時の repo で上の実例と同じ形を作ると、知らせが出る: 件名の `(288)`・`117・120` (120 は未追跡のファイル)・`issues/` だけの commit の message の 1204 (origin の 1204 は別の issue)・origin に既に在る issue へ足した行
- [ ] 骨組みを push した後の commit・新しい issue を起こすだけの commit・別の repo の番号・origin に在る番号・origin の ref が無い repo では出ない
- [ ] 同じ commit で 2 度出ない。入れ子の `issues/` を持つ repo でも出る
- [ ] 知らせが出なくなる向きに実装を崩すと (条件を外す・追跡ブランチの代わりに手元を見る)、テストが落ちる
- [ ] settings.json の PostToolUse と PostToolUseFailure の両方に配線されている (commit の後に別のコマンドが落ちた Bash は、後者だけが走る)

## 関連ファイル

- `_claude/hooks/ja-textlint-on-commit.sh` / `_claude/hooks/lib/fresh_commit.sh` / `_claude/hooks/lib/fresh_commit.py` / `_claude/hooks/lib/session_marks.py`
- `_claude/hooks/lib/issue-hooks.sh` / `scripts/lib/issue_numbers.sh`
- `tests/claude/test_ja_textlint_on_commit.sh` (同じ形の hook のテスト)

## 進捗

- 2026-12-29: 起票。着手するかは未決
- 2026-12-29: 反証レビュー (opus)。最初の下書きの「番号を取られて書き直したことは無い」は誤りで (1204・288・289)、実例に方針を当てると 1 件も知らせが出ないことも分かった。
  番号の書き方・③・条件 2・作業ツリー・入れ子の dir・印を足して書き直した。件数も、拾う書き方を広げて数え直した (7 → 10 commit)
