# 1225 (chore): CI の待ち時間を減らす (macOS の runner が付くまでの待ちと、変更と無関係に走る Bench)

起票日: 2026-12-23

## 概要

ユーザーの依頼 (2026-12-23): CI の待ち時間が長い。src の dir に変更が無いならテストを飛ばせないか。
調べた結果、src の dir ごとの絞り込みは既に働いている。待ちの主な原因は、GitHub の macOS runner がなかなか付かないこと。
A と C を採った (ユーザー決定 2026-12-23)。B は、2 月末に待ちを測り直してから決める (ユーザー了承 2026-12-31。見積もりは [1252](waiting/1252-perf-ci-speedup-options.md))。D は決めていない。

## 事実 (2026-12-23 に GitHub の API の記録を集計。直近 300 run = 2026-12-20〜22)

- 走った job の順番待ちの合計は 3,967 分、実行の合計は 1,252 分
- 1 step も始まらずに取り消された job は 373 本。runner が付かなかったものが 129 本 (どれも 15 分以上待った)、後の push の取り消しが 244 本
- 12-22 が特に悪い。Lint の job の待ちの中央は、10-29〜12-21 の平日が 0.2 分 (55 日分の 432 本)、12-22 は 10.1 分。12-02・12-16・12-17 も長い待ちがあった
- 自分の同時実行の上限が原因ではない。dotfiles の job が待っていた 1,150 分のうち、同じ持ち主の job が上限の 5 本走っていたのは 45 分だけ
- ubuntu の runner は、同じ日も待ちの中央が 0.1 分 (ほかの repo の job)
- src を変えていない 75 push で起動した src 系の run は 5 本だけで、理由は Makefile と bin/codex-* の変更
- Bench は 203 job のうち 141 本が、測る対象に触れない push で起動していた (対象の範囲は粗く決めた。範囲に _claude/hooks を含めていないので、141 本は多めの数)
- 未確認: runner が付かない原因が GitHub 全体の不足か、このアカウントへの制限か
  - → GitHub の担当者が、利用が増えて Mac が足りないと説明していた。1 月に増やす予定 (2026-12-31 に確認。[1252](waiting/1252-perf-ci-speedup-options.md))

## 案

| 案 | 減る量 (過去 300 run に当てはめ) | 失うもの・決定との関係 |
|---|---|---|
| A. Bench を、測る対象が変わった push だけで走らせる | 最大 141 job (19%) | 対象の一覧から漏れたファイルで遅くなっても、次の Bench まで気づかない |
| B. job をまとめる (Bench 4 → 2、Tests の heavy と self、Go の lint と test) | 約 220 job (30%。概算) | 片方だけの再実行ができない。続けて測ったときの Bench の揺れは未実測 |
| C. issues の検査 (Issues) を ubuntu へ移す | 79 job が macOS の順番待ちから外れる | 「CI は macOS だけ」(issue 133) の見直し。BSD の書き方に頼る検査は直しが要る |
| D. master への push では前の run を取り消さない | job は減らない。取り消しで捨てた待ちは 244 本・3,872 分 | 取り消しを許容した決定 (issue 1000) の見直し |

A と B は、待ちの無い普段の日の所要をほとんど変えない (Tests は中央 11.8 分で、ほとんどが実行の時間)。

## 採らない案と理由

- **Tests と Lint を paths で絞る**: 今の対応表では、テストを 1 本も選ばない push が無かった (最小 6 本)
- **CI の Tests も差に関係するテストだけにする**: CI は手元で選ばれなかったテストを見る最後の網 (issue 1212)。絞ると `scripts/ci_scope_miss.py` が見る赤が出なくなる
- **runner の label を macos-26 に変える**: 12-22 はほかの repo の macos-26 も待ちの中央が 10.3 分で、同じくらい遅い。macos-15 は 0.3 分だが 21 本しか無く、時間帯も偏るので判断できない
- **self-hosted の runner**: GitHub は public の repo での使用を勧めていない
- **Bench の paths-ignore に `_claude/**` を丸ごと足す**: `_tmux.conf` の after-select-window の hook が `_claude/hooks/tmux-mark-seen.sh` を実行し、bench-tmux がその切り替えを測っている。外すならこの script を対象に残す

## 進捗

- [x] 原因の調査と案の比較
- [x] 採る案の決定: A と C (ユーザー決定 2026-12-23)
- [x] A: Bench の `paths-ignore` を `paths` に替えた。一覧の漏れは `make test-bench-paths` (`scripts/check_bench_paths.sh`) が落とす
  - 過去 300 run に当てはめると、Bench 45 run のうち 30 run (156 job、全体の約 18%) が起動しなくなる。
    上の表の「最大 141 job」とは数え方が違う (あちらは走った 203 job のうち対象の外だけだった数、こちらは取り消しを含む全 845 job に新しい `paths` を当てた数)
  - `paths` に当たるファイルだけの木で bench_zsh・bench_tmux・bench_glogx が通った。nvim の bench はこの形では確かめていない
- [x] C: Issues を `ubuntu-24.04` へ移した。issue 133 の「CI は macOS」の例外で、対象の platform は macOS のまま
  - ubuntu 24.04 のコンテナで検査 6 本を回すと 1 本落ちた。原因は `scripts/lib/claim_banner.awk` の正規表現 `^ {0,3}(...)` で mawk が異常終了すること。書き換えて 6 本とも通った
- [x] push の後の CI (2026-12-23 10:23〜12:25 の記録)
  - C: Issues は ubuntu の runner で検査 6 本とも緑。land の push を含む 8 run が、作成から 9〜17 秒で全部終わった
  - A: land の後に Tests が起動した push 8 回のうち、Bench が起動したのは 2 回
  - Bench は zsh と glogx が緑 (開始までの待ちは 36 分と 53 分)。nvim と tmux は runner が付かないまま約 55 分で打ち切られた
    (GitHub の記録は「The job was not acquired by Runner of type hosted even after multiple attempts」)
  - Tests は land の push を含む 9 run のうち 8 run が、次の push で取り消された (残る 1 run は順番待ち)。最後の success は 12-23 00:25 の push で、A と C の変更はまだ CI の Tests を通っていない。
    手元では make test-self が緑、make test は issue 1210 の時間切れの 4 本だけが赤 (単独では緑)
- [x] CI の Tests が、A と C を含む commit で緑になることを見る (2026-12-23 14:02 に push した `02b7299c1` が最初)
  - A と C の後に、取り消されずに終わった Tests は 6 本 (2026-12-24 00:40 の push まで) で、success 4・failure 2。failure の 2 本にテストの失敗は無く、
    runner の付かない job が打ち切られた (`98cf2a584` で 1 つ、`c1efc2573` で 3 つ)。`78b464715` の Lint も同じ形で赤になった
- [x] 2026-12-24 07:40 の push (`f02d815f7`) の CI の記録。取り消しは無かったのに、runner が付かずに落ちた
  - macOS の 9 job のうち 8 つが、1 度も走らないまま 20〜35 分で打ち切られた。走ったのは dupscan gate だけ
  - 失敗した job だけを 3 回起動し直した (08:17・08:45・09:11)。緑になった job は 3・2・1 と減り、Tests の self と unused は最後まで runner が付かなかった。中身で落ちた job は無い
  - 08:17 の少し後に見た GitHub の状態ページに、Actions の障害は出ていなかった
  - 次の push が来なくても落ちたので、D (取り消さない) を入れてもこの形は減らない
  - runner が付かなかった job の起動し直しは、[1230](done/1230-feat-ci-log-rerun-jobs-without-runner.md) で `ci-log` に持たせた (2026-12-25。待ちそのものは減らない)
  - 2026-12-25 23:00〜12-26 01:26 の Lint と Tests (3 run) では、job を起動した 24 回のうち runner が付いたのは 8 回。5〜7 秒で付いたのが 6 回で、
    15 回は 15 分待っても付かずに打ち切られた (残る 1 回は、次の push の取り消し)
- [x] CI の Bench の nvim が、A と C を含む commit で緑になることを見る。zsh と glogx は `5f91e9339`、tmux は `98cf2a584` の run で緑。nvim は 2 回とも runner が付かずに打ち切られた
  - 2026-12-25 に `b6500e858` の run (51606153102) で緑を見た。1 回目は 4 つの job のどれにも runner が付かず、起動し直した 2 回目に nvim を含む 4 つとも緑になった
- [ ] B をどうするか (ユーザー)。GitHub が 1 月に Mac を増やすと答えているので、2 月末に待ちを測り直してから決める。測り方と案ごとの見積もりは [1252](waiting/1252-perf-ci-speedup-options.md)。Bench をまとめるなら、1 つの job で続けて測ったときの揺れを先に測る
- [ ] D をどうするか (ユーザー)。取り消しを許容する今の決まり ([1000](done/1000-chore-ci-tests-bench-never-complete-under-push-traffic.md)) を変える案なので、同じ 2 月末の値を見てから決める

## レビューの結果 (2026-12-23。敵対的レビュー 2 周)

`paths` の一覧からの漏れは見つからなかった。指摘は 1 周目が 6 件、2 周目が 5 件で、どれも検査の素通り・誤検出か文書の食い違い。1 周目の 2 件を除いて直した。直さなかったもの:

- 出力する文や別名の中のパスも参照に数える: 数えないと、同じ形の本物の参照も落とす。所要に関わらないなら `scripts/lib/bench_paths.py` の `EXEMPT` に理由を書く
- `scripts/lib/ci_paths.py` の `?` の意味が GitHub と違う: どの workflow も `?` を使っていない。使うときに直す
- 2 周目の指摘を直した commit は、3 周目のレビューには通していない (指摘の形はテストに足した)

## runner のスペックを上げる案

採らない。大きい runner は GitHub の Team / Enterprise Cloud の組織向けで、個人のアカウントの repo では使えない。Issues の検査は 1 秒前後で終わるので、使えても待ちは変わらない。
- 本文の反証レビューはしていない (調査は 1 体のサブエージェントが行い、主な数字と Bench の前提だけを元の記録と照らした)
