# 1212 (feat): `make test` は変更に関係するテストだけを回し、全部は `make test-full` と CI に任せる

起票日: 2026-12-22

## 概要

`make test` は、1 つのツールを直しただけでも全部のツールのテストを回す。ツールごとにソースは分かれているので、無関係なテストは手元で回さない
(ユーザー決定 2026-12-22)。serial-run の列も 1 本が長いほど延び、軽い検査が 14 分待った例がある (issue 1211)。

## 実測 (2026-12-22 の 1 回。並列で走ったテスト 167 本の所要の合計 2,714 秒の内訳。同時に走る他のテストの負荷を含む)

tests/zshrc 998 / tests/bin 523 / tests/claude 465 / tests/devtool 213 / tests/issues 196 / tests/githooks 146 / ほか 173 (秒)。
別に src/ の Go の module 30 個の lint とテストも毎回通る。通しの段ごとの所要は未計測。

## 決めた形 (ユーザー決定 2026-12-22)

- `make test`: master との差から、変えたツールとそれを使う側のテストだけを選ぶ。repo 全体を見る lint は毎回回す
- `make test-full`: 今の `make test` と同じ全部入り。CI は今までどおり全体を回す
- 共通の部品 (Makefile・tests/lib・bin/lib など) を変えたとき・関係を決められないファイルがあるときは、全部に切り替える
- `bin/land` は、関係する分の `make test` が緑なら通す
- 受け入れる失敗: 関係を拾い損ねた赤が master に載り、push の後の CI で気づくことがある。
  これが成り立つのは CI がそのテストを起動するときだけなので、CI の `paths` にも無い依存は、先に `paths` へ足す (下の「反証レビュー」の 1)

## 過去の CI の赤での見逃し (2026-12-22 に集計。Fable のサブエージェントが数え、見逃し 2 件は git と dry-run で確かめ直した)

母集合: 2026-11-11〜12-22 の master への push の失敗 run 100 本から、`make test` に無い Bench 12 本を除いた 88 本。同じものが赤いまま続く run を 1 件に数えて 71 件。
内訳は本物 13・flaky 22・環境 (失敗した job が無い) 21・Go で原因が未分類 6 (どの表でも選ばれる)・抽出の誤り 6・今は `tests/selftest` にあるもの 3。11-10 以前は run の一覧が上限に当たり、数えていない。

| 選び方 | 本物 13 件のうち見逃し |
|---|---|
| 今の `test_changed.sh` の表だけ | 5 |
| 今の表 + `test-lint` を毎回 | 2 |
| 下の設計 | 0 (見逃しを見てから規則を足した結果。足す前は 1) |

見逃した 2 件:
- `src/ja-writing` の変更で `test-unused-excluding-tests` が赤 (6 run)。今の表は `src/` の変更で unused を選ばない
- `tests/issues/test_issue_links_awk.sh` を足したら `tests/githooks/test_pre_push.sh` が赤 (17 run。issue 1103)。このテストは `find tests/issues` でディレクトリの一覧を見るので、ファイル名の参照では辿れない

限界: 今の木の表とテストで過去の push を判定した近似。取り消された run の中の赤は数えていない。flaky のうち 6 テストは回数と前後の差だけで分け、失敗の文を読んでいない。

## 設計

- **差の起点**: `git merge-base HEAD origin/<push 先のブランチ>` (land の分岐点と同じ式)。そこから、未 commit・未追跡を含む作業ツリー全体の木まで (`verified_trees.sh tree` と同じ取り方)
- **依存の持ち方**: テスト 1 本の単位で、本文が名指すファイルを機械で導く (変えた道具を呼ぶ道具まで 1 段)。加えて少数の規則と、テストの中の 1 行の宣言
  - 規則: ディレクトリを数え上げるテストは、その中のファイルが変わったら回す / `src/<m>` は m と replace で m を使う module・unused・dupscan gate / `_claude/` は `tests/claude` 全部 / `issues/` は `tests/issues` 全部 /
    `zshlib/` と `tests/zshrc` は `tests/zshrc` を丸ごと / `vendor/tmux-plugins` は `tests/tmux`、`vendor/nvim-plugins` は `tests/nvim` /
    `_tmux.conf` が読み込みのときに起こす script (if-shell・run-shell) は、conf を読み込むテストまで辿る
  - Go の module が `src/` の外や別の module を読む依存は、`.github/workflows/src_<m>.yml` の `paths` を出典にする (手元と CI で一覧を 2 つ持たない)。
    `src/**/*_test.go` の `..` の参照のうち、module の外に実在するものが `paths` に無ければ lint で落とす
- **毎回回す**: `test-lint` 全部と `test-syntax` (本物の赤 13 件のうち 3 件が lint)
- **全部に切り替える**: 共通の部品 (Makefile・make/・tests/lib・bin/lib・runner と gate の道具・選び方の道具自身)・名指すテストが 0 本の道具・起点を決められないとき。理由を 1 行出す。直近 400 commit で 15 回。
  共通の部品の一覧は symlink の実体まで解決して照らす (`bin/lib/uint.sh` の実体は `devtool/lib/` にある)。選び方の道具・runner・`verified_trees.sh` を変えたときは `make test-self` も要る
- **選ぶ時点**: serial-run の列を抜け、木の指紋を取った後に選ぶ。列に並ぶ前に選ぶと、待つ間の編集が選択に入らないまま緑になる
- **一覧の渡し方**: 入口で一覧の変数を必ず消してから作る。`test` の label を書く直前にも、一覧で絞られていないことを確かめる (シェルに残った変数で、一部だけの run が全部と記録されるのを防ぐ)
- **走った証拠**: 選んだ一覧と、runner が結果を出した一覧を集合で突き合わせ、欠けたら赤。並列・直列・bats のどれも同じ。消したテストは一覧に入れない。選んだテストが全部 skip なら記録しない
- **差が空のとき**: lint だけを回し、「差が無い。全部は `make test-full`」と出す。設計の案は全部だったが、手元で全部を流さないという決定に合わせた。この run は `test-scope:` を記録しない
  (記録すると、続けて issues の md だけを commit した木が「文書だけの差」で通り、`tests/issues` が一度も回らない)
- **記録と land**: 部分の緑は `test-scope:<起点の木>` の label で書き、land は「push する木に、分岐点の木の label がある」で通す。選んだ木と記録する木が違えば記録しない。
  記録の木との差が文書だけで通す判定は、起点の木どうしの差も文書だけのときに限る。今の `test` の label で書くと、別の起点の緑を通してしまう
- **代わりの組は残す** (`make test` が別の理由で赤い日に、Go の module だけを確かめて land する口。消すかは切り替えの後に決める)
- **issues の md だけの差**: `make test` を 1 回回せば land できる (issue 1187 の症状は消える)。回さずに通す 1187 の案 A は、この issue では入れない

採らない案:
- 手書きの対応表を広げるだけ: ディレクトリの一覧に依存する形を、また CI の赤で知ることになる
- 名前の参照を最後まで辿る: 267 本中 257 本のテストに届き、絞れない
- テストが開いたファイルを実測で記録する: macOS に strace が無く、shell・Go・nvim をまたぐ道具を新しく作ることになる
- `origin/master` の先端や最後に緑だった木からの差: 他人の commit の逆向きが混ざる、または land が照合する範囲と食い違う

## 反証レビュー (2026-12-22、実装の前。opus 1 体)

P1 5 件・P2 7 件・P3 4 件。P1 は 5 件とも根拠をコードで確かめ、上の設計に入れた。

1. `src/` の外を読む Go のテストが選ばれない。`_tmux.conf`・`scripts/tmux_scratch_popup.sh` → `src/glogx/tui_actions_test.go` と、`src/lockman` → `src/pro-con/dispatcher/runlock_test.go` の 2 組は
   CI の `paths` にも無く、今は全部入りの `make test` だけが見ている
2. `zshlib/` は source が 2 段以上つながり、1 段の辿りでは本命のテストに届かない (`_concat_helpers.zsh` を壊して、選ばれない `test_concat_time_base.sh` が赤になるのを実測)
3. `tests/issues/test_issue_path_refs_not_stale.sh` は repo 全体を grep するのに、毎回回す宣言の一覧に無かった (README.md に 1 行足して赤になるのを実測)。宣言の lint は、このテストを必ず見つけられることを自分で確かめる
4. 一覧を環境変数で渡すと、残った変数で一部だけの run が `test` と記録される
5. 列に並ぶ前に選ぶと、待つ間の編集を見ない

P2 (差が空の run の記録・symlink の実体・`_tmux.conf` の if-shell・vendor・宣言を切り替えより後に回さない・0 件や一部だけの緑・道具を変えたときの `test-self`) も全部入れた。
P3 は、land が候補の木を集める所で `test-scope:` を拾うことと、試作と設計の食い違いの修正を実装のときに直す。`bin/` の変更は 50 本以上が選ばれて短くなりにくいが、絞ると見逃しが増えるので受け入れる。

壊せなかった所 (コードを読んだだけで、実験はしていない): rebase・amend・merge-base の移動・起点の木の一致・make の命令行での変数の上書きで、検査していない木が通る手順。

採らなかった案: 全部を dir 単位で選ぶ。`bin/` では差が小さい見込みだが `src/`・`_claude/`・`scripts/` の辿りは残るので、1 段の辿りで届かない `zshlib/` だけを dir 単位にした。

短縮の見込み (見積もり。実測ではない。レビューの反映の前の設計で数えた値で、`zshlib/` の変更ではこれより長くなる): 並列で走るテストの所要の合計が平均 618 秒 (全部の 23%)。直列のテスト・Go・lint・通しの時間は入っていない。

## 段階 1 の実装のレビュー (2026-12-22、main。実装は作業用の worktree にあり、まだ載せていない)

選ばれたものを、別の方法 (テストの本文に書かれたパスの照合・実際にファイルを消す) で数え直した。段階 4 の前に直す。

- [x] **P1 効果が出ない**: Go だけの変更でも shell のテストを多く選ぶ。2026-12-15 以降の commit 181 本 (issues だけを除く) のうち Go だけの 63 本で中央 56 本。
  ログの「長いテスト上位」にある 14 本の秒 (合計 947 秒) で数えると中央 436 秒 (直列の合計で、通しの所要ではない)。
  `src/<m>` の語を本文に含むだけの道具を「module を使う道具」に数え、それを名指すテストまで引くのが主な原因 (`src/glogx/tui.go` → `test_land.sh`)
- [x] **P2 選び漏れ (`.md`)**: 中身を読むテストがあっても `.md` の変更では選ばれない。`docs/agent-instructions.md` → `tests/setup/test_agent_instructions_link.sh` など 4 組
- [x] **P2 選び漏れ (削除)**: 消したファイルを basename で名指すテストが選ばれない。`mac/karabiner.json` で 2 本、`bin/pro-con` で 8 本、`devtool/bin/mutate-verify` で 5 本

指摘にしなかったもの: `docs/claude-fork-popup.md`・`scripts/CLAUDE.md` は、名指すテストがコメントと表示の文で触れるだけで中身を読まない。
`_claude` 以下の plugin.json の削除で `test_skill_eval.sh` が出ないのは、同じ名前の別のファイル。全部への切り替えは 181 本中 8 本で、多すぎない。

## 実装の後の数え直し (2026-12-22)

- 過去の CI の赤 71 件: 回す 45・見逃し 7・手で見る 19。本物の 13 件は全部「回す」。見逃しは負荷などで落ちた flaky に分類済みの赤
- 2026-12-15 以降の Go だけの commit 63 本: 選ぶテストの中央は 56 → 5 本、重いテスト 14 本の秒 (直列の合計) の中央は 436 → 0

## 実装の敵対的レビュー (2026-12-22、opus 1 体)

指摘 6 件のうち 5 件を直した。

- **P1 (直した)**: ほかのテストから使われるテストを変えても、使う側が選ばれなかった。`test_issue_numbers_unique.sh` を壊すと
  `test_issue_numbers_four_digits.sh` が赤になるのに、選ばれずに記録が残り、land の照合が通った
- **P2 (直した)**: issues だけの commit へ rebase すると、起点の木が変わって記録を数えなくなり、毎回回し直しになった
- **P3 (直した)**: 変えて戻した commit は `make test` を何度回しても land が通らない / `src/PACKAGES.md`・`src/README.md` だけで全部に切り替わる /
  pro-con の取り込みの係の手順書が、全部を回す場面で `make test` を案内していた
- **P3 (直さない)**: 直す前の `verified_trees.sh` は `test-scope:` の記録を読まない。land が止まるだけで、誤って通ることは無い。本体を pull すれば読める。
  再提起するなら、古い道具が新しい記録で**通ってしまう**入力を示す

壊せなかった向き: 走っていないのに記録される (`MAKEFLAGS=n`・`MAKEFLAGS=k`・起点の違う記録・差が空の run)・移行の窓で誤って通る形。

残した穴 (`scripts/test_scope.py --help` の「読まないもの」にも書いた): テストがパスを変数で組んで読むファイル・2 段以上の呼び出し・
`src/<m>` を読む shim 以外の道具を名指すテスト・PATH から素の名前で起こす shim。手元で選ばれなくても、push の後の CI は全部を回す。

## 進め方

どの段階も単独で緑になる。利用者の動きが変わるのは 4 だけ。4 は、3 が本体の checkout に入ってから出す (land は本体のものが動くので、先に 4 が入ると正しく検査した木も止まる)。

- [x] 過去の CI の赤で、見逃しを数える
- [x] 設計
- [x] 設計の反証レビュー
- [x] 0. CI の `paths` に無い 2 組を足し、`..` の参照と `paths` の食い違いを落とす lint を置く (`make test` を絞るかと関係なく要る)
- [x] 1. 選び方の道具 (選んだもの・選んだ理由を出す) とそのテスト。`make test-changed` もこれを通す。上の集計をこの道具でやり直す
- [x] 2. runner に対象の一覧を渡せるようにし、`make test-full` を足す
- [x] 3. `verified_trees.sh` と `bin/land` の照合
- [x] 4. `make test` の切り替え、repo 全体を見るテスト (10 本) に宣言が無ければ落とす lint、文書・rule・skill の直し。通しの所要を測る
- [x] 敵対的レビュー (「選ばれなかったのに緑」の向きを攻める)
- [x] 5. CI の赤のうち「手元では選ばれなかった」ものを知らせる道具: `scripts/ci_scope_miss.py` (2026-12-23)
  - 落ちた検査ごとに、同じ workflow が最後に緑だった commit の次から赤い commit までを 1 commit ずつ `test_scope.py` に渡し、
    漏れ候補 / 混在 / 不明 / 選択済み / 対象外 に分ける (意味と終了コードは `--help`)。入口は `scripts/CLAUDE.md`・`tests/CLAUDE.md`・`.claude/rules/use-ci-log-for-ci-inspection.md`
  - 過去の赤 10 run に当てた結果 (2026-12-23): 漏れ候補 1 (`tests/devtool/test_mutate.sh`、run 50492821647。範囲の差は skill の文書と audit の変更だけなので、差と関係のない失敗と見られる。原因は未確認)、
    混在 2、選択済み 5 (Karabiner を含む)、残りは不明 (始まっていない・手元に対応の無い job)。選び方の規則を足すべきものは、この 10 本では見つかっていない
  - 自己テストは `tests/selftest/test_ci_scope_miss.sh`。本物の Makefile の runner の出力も読ませるので、runner の文言を変えて読めなくなれば落ちる

### 段階 5 の敵対的レビュー (2026-12-23、opus 1 体で 2 周)

- 1 周目: 「漏れや判定不能なのに終了コード 0」を 5 通り再現 (結果を報告しなかったテスト・skip の見出しが混ざった一覧・名前を出さずに落ちた腕・範囲の 1 commit だけが選ぶ形・src の追加の job)。全部直した
- 2 周目: 同じ種類を 3 通り (始まる前の取り消し・signal で死んだ腕・前の出力の続きに付いた結果の行) と、雑音 3 通り (issues/ だけの commit で混在になる・途中で取り消された Bench・直列の腕の skip) を再現。全部直した
- 2 周目の後の直しは、変異と本物の run で確かめ、3 周目のレビューは回していない
- 残したもの: PR の run は base と合わせた木を読まない (`--help` の限界に書いた。赤い実例が無い) / 200 commit の上限と、中断のときの後始末は自己テストで固定していない (中断は手で TERM・HUP を時点を変えて送り、一時の worktree が残らないことを確かめた)

## 関連

- `scripts/test_changed.sh` (`make test-changed`。パス → 回すテストの対応表)・`scripts/verified_trees.sh`・`bin/land`
- issue 1187・1191 (land の照合の案内)・1211 (軽い lint を列に入れない)・262 (テストの高速化の計画)
