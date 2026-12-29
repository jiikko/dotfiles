# 1246 (retro): lsof と ps の日本語名 (1238) と、git の外に残るファイル (1241) を直した作業の振り返り

起票日: 2026-12-29

## 概要

[1237](done/1237-retro-nvim-input-gone-sources-2026-12-28.md) から起こした [1238](done/1238-bug-lsof-ps-readers-miss-japanese-names-without-lang.md) と
[1241](done/1241-test-report-files-tests-leave-outside-git.md) を直した。踏んだ所だけを書く。
commit の前に反証レビュー (opus 1 体) に通し、16 件の指摘 (P1 4・P2 7・P3 5) を反映した。出典を「tmp」と書いた数は、作業のログを片付けると裏が取れなくなる。

## どこで踏んだか

### 1. 「対象 0 件は失敗」の rule のとおりに書いたら、本当に 0 個の置き場に当たった

- `_claude/rules/verify-execution-not-just-exit-code.md` は、「在るが見た対象が 0 件」を入力ごとに失敗にするよう求めている。そのとおり「在る置き場が 0 個なら rc=2」にした
- CI の runner の `/private/tmp` は本当に 0 個で、1 回目の CI の job が全部この判定に当たった (落とさない形で入れていたので、job は緑)
- 置き場ごとに何個あるかを、本番の環境で 1 度も数えずに決めていた。数えてから、ホームの直下が空のときだけ止める形にした

### 2. 許す一覧の広い行が、テストの書いた 43 個を隠していた

- 1 回目の CI の記録に許す一覧を当てて、残ったものは全部読んだ。隠れたものは件数しか見なかった。`~/Library/*/com.apple.*` の中に、テストが `/usr/bin/python3` を起こして書いたキャッシュがあり、反証レビューが見つけた
- 同じ規範は既にある (`_claude/rules-checklists/adversarial-review-own-safeguards.md` の 0-B の「検出を減らす変更は、旧で検出され新で消える入力を探す」)。守っていなかった

### 3. 一時ファイルを「後始末が消す dir」へ移したら、後始末の後に読むプロセスが居た

- 並列の runner の受け皿を、runner が最後に丸ごと消す dir の中へ移した。残る形は無くなったが、Ctrl-C では runner が先に終わって dir を消し、その後に落ちたテストの出力が読めなくなった (反証レビューが見つけた)
- 直すために runner を読み直すと、前からある一覧にも同じ形があった。消した後に path で追記すると、共用の一時領域に作り直される

### 4. 直す前の実装と比べた数を、比べ方を見ずに採った

- 1238 の 3 周目のレビュアーが、直す前と後の答えを乱数の 160,000 組で比べ、「直す前だけが正しい組は 0 件」と報告した。自分はこの数を、そのまま commit の文に書いた (push の前に直した)
- 比べる側は、直す前の関数だけを同じ package に写していた。中で呼ぶ関数は、直した後のものだった
- 4 周目のレビュアーが呼ぶ関数ごと写し、別の 400,000 組で比べると、3 件あった

### 5. 変えたファイルの lint が、全体の検査の終わりに出た

- 2 回。`make test-unit` の最後に golangci-lint の `intrange` (commit の作り直しと、全体の検査の回し直し)、`make test-lint` で shellcheck の SC2034 (約 1 分の回し直し)。どちらも 1 行の直し
- コメントの経緯と日本語の検査は、書いた直後に hook が知らせる。Go の整形は hook が書き換える。lint だけが、書いた直後に出ない

### 6. 書いているテストを探すのに、対象の一覧が欠けたまま、方法を 3 つ替えた

| 方法 | 回したテスト | 結果 |
|---|---|---|
| PATH の先頭に tmux の包みを置き、打たれた引数を記録する | 142 本 | 無い |
| `TMUX_TMPDIR` をテストごとの空の dir に替える | 同じ 142 本 | 無い |
| 本番の socket を断る sandbox の中で回す | 44 本 | 無い |
| `HOME` と `TMUX_TMPDIR` をテストごとの空の dir に替える | 69 本 (直列の組を含む) | 4 本とも出た (70 秒) |

- 当たった 4 本は、142 本の一覧に 1 本も入っていなかった (並列の組だけを並べ、直列の組を落としていた)。最初の 2 つは、方法が正しくても見つからない
- sandbox では、探していたテストが「この tmux には機能が無い」と skip した。断られた接続が原因だったのに、tmux のバージョンの差と読んで、CI と同じバージョンを取り寄せて調べ始めた
- 本数と時間の出典は tmp

### 7. 赤にする判定の根拠を、ログのある job だけから取った

- 「検査しか書かない置き場」は、CI の 29 job で「出たものは全部、検査が書いたものだった」ことと、検査をしない 60 秒で何も出ないことから決めた。runner が付かずに走っていない job は、この 29 に入っていない
- 入っていなかった pro-con のテストは、緑でも毎回 2 個残していた。push していれば、pro-con の test が毎回赤くなっていた (反証レビューが見つけた)
- 手元の `/private/tmp` には、同じ名前の残骸が 12 個あった (出典は tmp)。手元の置き場を先に見ていれば、分かった

### 8. 共有の部品に依存を足し、使う側の job にその道具が在るかを見なかった

- tmux の後始末の部品に時間の上限を付けるため、Go でビルドする `runtimeout` を使った。部品は計測 (`tests/tmux/bench_tmux.sh`) も使っていて、その job には Go が無い。push の後に `bench-tmux` が赤くなった
- 手元の全体のテストは緑だった (手元には Go がある。計測は全体のテストに入っていない)。計測の workflow の `paths:` に道具が入っていることは見たが、job に Go が在るかは見なかった
- 同じ規範は既にある (`_claude/rules/verify-execution-not-just-exit-code.md` の「既存の物に足す依存」。checklist を読むよう求めている)。守っていなかった

### 9. 局所 (切り出さない)

- 本体の pull が 2 回止まり、land が rc=4 になった。本体に無関係な未 commit の変更があり、取り込む差分はそのファイルに触れていなかった。どちらも早送りで済んだ。
  同じ形は [370](done/370-retro-codex-drive-sandbox-and-ledger-2026-09-13.md) の反省 1 にもあり、「次に同じ形を踏んだら追記を再検討する」で閉じている。その条件を満たしたので、下の「別の issue にする案」に挙げる
- 共通の部品を変えた差で `make test-unit PATHS=…` を回し (23 分。うち 14 分は列の待ち。出典は tmp)、land に「この記録では通さない」と断られて、`make test` を回し直した。
  `test-unit` は「全部に切り替わる差 (共通の部品)」と出すが、列の待ちの後で、land が受け付けないことは書いていない

## 提案

- **P-1 (1 から)**: `_claude/rules/verify-execution-not-just-exit-code.md` の「収集 0 件 / 対象 0 件は失敗扱いにする」に、例外を 1 句足す。案の文: 「正しく 0 件になる入力 (空の一時領域など) は、判定を入れる前に本番の環境で数えて除く」。
  checklist にだけ足すと、毎回読まれる本文が逆の指示のまま残る。機械で止められるか: 文
- **P-2 (7 から)**: 同名の checklist に足す。案の文: 「知らせるだけの検査を赤にするときは、その検査が走る job の一覧と、根拠にした run の job の一覧を比べ、1 度も観測していない job を先に回す」。
  runner が付かなかった job を「検証していない」と数える項の隣。機械で止められるか: 文
- **P-3 (3 から)**: `_claude/rules-checklists/adversarial-review-own-safeguards.md` の 0-A に足す。案の文: 「残骸を出さないために、物を『後始末が丸ごと消す dir』へ移すときは、
  消した後にも読む・書くプロセス (中断で生き残った子・背景の子) を挙げる。居るなら、先に開いた番号で持たせる。path で開き直すと、出力が失われるか、消したものを作り直す」。機械で止められるか: 文
- **P-4 (4 から)**: 同じ文書の 0-B。「`git show HEAD:<旧実装>` を一時ファイルに出せば呼べる」の文に、条件を足す。案の文: 「旧実装が呼ぶ関数も一緒に出す。1 本だけを新しい木へ写すと、中で呼ぶ関数は直した後のものになる。
  決まらなければ、直す前の commit を別の dir に丸ごと出して走らせる」。機械で止められるか: 文
- **P-5 (5 から)**: 新規 issue。shell のスクリプトを Edit / Write した直後に、そのファイルだけへ shellcheck を掛けて知らせる PostToolUse の hook。手本は `_claude/hooks/comment-provenance-on-edit.sh` (知らせる形)。
  対象の選び方と severity は `make test-lint` と同じものを使う (`bin/` の拡張子の無いスクリプトも入る)。Go の lint は対象外なので、`intrange` の形は残る。機械で止められるか: hook
- **P-6 (6 から)**: `_claude/rules/instrument-before-second-fix.md` に足す。案の文: 「犯人を総当たりで探して『無い』と出たら、方法を替える前に、回した対象の一覧が母集合の全部を覆うかを数える」。機械で止められるか: 文
  (書いたテストの探し方そのものは、`tests/CLAUDE.md` の「検査が git の外に残したもの」に足した)

別の issue にする案 (局所。9 から):

- `scripts/pull_main_checkout.sh` は、rebase の前に早送りを試す。lock の中で fetch した後の `git merge --ff-only @{upstream}` にし、だめなら今の rebase へ進む (370 の再検討)
- `make test-unit` は、land が受け付けない差なら、列に並ぶ前にそう言う。隣の問題が [1191](1191-bug-land-suggests-substitute-checks-that-cannot-pass.md) にある

## 決着 (2026-12-30)

ユーザーの承認 (2026-12-30) を受けて、全部を規範への追記か issue にした。issue の実装はしていない。

| 提案 | 行き先 |
|---|---|
| P-1 | `_claude/rules/verify-execution-not-just-exit-code.md` に追記 |
| P-2 | 同名の checklist に追記 |
| P-3・P-4 | `_claude/rules-checklists/adversarial-review-own-safeguards.md` の 0-A と 0-B に追記 |
| P-5 | [1247](1247-feat-shellcheck-hook-on-edit.md) |
| P-6 | `_claude/rules/instrument-before-second-fix.md` の「観測後の判断」に追記 |
| 本体の pull の早送り | [1248](1248-feat-pull-main-checkout-tries-fast-forward-first.md) |
| `make test-unit` の知らせ | [1249](1249-ux-test-unit-tells-land-will-not-accept.md) |

追記の文は、反証レビュー (opus 1 体) の後に案から 3 か所直した。P-1 は「数えて除く」だと検査から丸ごと外すと読めたので、「0 件」の失敗だけを外すと書いた。P-4 の例は、比べた入力も違ったことを足した。P-6 は置く節を替えた。
